// sheet_formula_tree.go — the tree of a formula, which sheet_calc_eval.go
// calculates (D442): made of the pieces sheet_formula.go takes one apart into,
// or not at all where a formula isn't understood.
package main

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// What a part of a formula is.
const (
	foNumber byte = iota // n (r1: with more digits than Excel reads)
	foText               // s
	foBool               // n: 1 or 0
	foError              // s
	foGap                // an argument left empty
	foArea               // cells: c1 r1 c2 r2 of the sheet `on` ("": the formula's own)
	foSheets             // the same cells of all sheets from `on` to s
	foName               // s, of the sheet `on` or of the workbook
	foTable              // s: Sales[Amount]
	foCall               // the function s of in; on: the mark the file has before its name
	foArray              // {1,2;3,4}: in, c1 to a row
	foParen
	foPlus
	foMinus
	foPercent
	foRange // from one reference to another: A1:INDEX(…)
	foUnion // (A1,B2)
	foCross // A1:B2 B1:C2
	foAdd
	foSub
	foMul
	foDiv
	foPow
	foJoin // &
	foEq
	foNe
	foLt
	foLe
	foGt
	foGe
)

// The bits of formulaNode.fix: what of an area stays when it is copied.
const (
	fixC1 byte = 1 << iota
	fixR1
	fixC2
	fixR2
)

type formulaNode struct {
	op             byte
	fix            byte
	c1, r1, c2, r2 int32
	n              float64
	s, on          string
	in             []*formulaNode

	// what the calculator found out once (a tree belongs to one workbook)
	sheet int32       // the number of the sheet `on`, plus one
	fn    *calcFunc   // the function s
	list  *calcArray  // the values of an array
	table *sheetTable // the table s names
	field tableField  // and the part of it
}

type formulaParser struct {
	in     []formulaPiece
	deep   int
	bad    bool
	spaced bool // spaces stood before the piece that is next
}

// parseFormula is nil where a formula isn't understood.
func parseFormula(f string) *formulaNode {
	if len(f) > formulaMost && utf8.RuneCountInString(f) > formulaMost {
		return nil
	}
	p := &formulaParser{in: splitFormula(strings.TrimPrefix(f, "="))}
	n := p.expr(0)
	if p.peek(); p.bad || len(p.in) > 0 {
		return nil
	}
	return n
}

// peek is the piece that comes next, spaces left out.
func (p *formulaParser) peek() (t formulaPiece) {
	if len(p.in) > 0 && p.in[0].kind == ftSpace {
		p.in, p.spaced = p.in[1:], true
	}
	if len(p.in) > 0 {
		t = p.in[0]
	}
	return t
}

func (p *formulaParser) take() formulaPiece {
	t := p.peek()
	if len(p.in) > 0 {
		p.in = p.in[1:]
	}
	p.spaced = false
	return t
}

func (p *formulaParser) is(s string) bool {
	t := p.peek()
	return t.kind == ftOther && t.s == s
}

func (p *formulaParser) need(s string) {
	if !p.is(s) {
		p.bad = true
		return
	}
	p.take()
}

func (p *formulaParser) fail() *formulaNode {
	p.bad = true
	return &formulaNode{op: foGap}
}

var formulaOps = map[string]struct{ op, level byte }{
	"=": {foEq, 1}, "<>": {foNe, 1}, "<": {foLt, 1}, "<=": {foLe, 1}, ">": {foGt, 1}, ">=": {foGe, 1},
	"&": {foJoin, 2}, "+": {foAdd, 3}, "-": {foSub, 3}, "*": {foMul, 4}, "/": {foDiv, 4}, "^": {foPow, 5},
}

// expr reads operators of a level above min. All of them go from left to
// right, 2^3^2 too, and a sign belongs to its number before a power does:
// -2^2 is 4.
func (p *formulaParser) expr(min byte) *formulaNode {
	if p.deep++; p.deep > formulaDeep {
		return p.fail()
	}
	defer func() { p.deep-- }()
	l := p.signed()
	for !p.bad {
		t := p.peek()
		o, ok := formulaOps[t.s]
		if t.kind != ftOther || !ok || o.level <= min {
			break
		}
		p.take()
		l = &formulaNode{op: o.op, in: []*formulaNode{l, p.expr(o.level)}}
	}
	return l
}

func (p *formulaParser) signed() *formulaNode {
	for _, o := range []struct {
		s  string
		op byte
	}{{"-", foMinus}, {"+", foPlus}} {
		if p.is(o.s) {
			p.take()
			if p.deep++; p.deep > formulaDeep {
				return p.fail()
			}
			n := &formulaNode{op: o.op, in: []*formulaNode{p.signed()}}
			p.deep--
			return n
		}
	}
	n := p.crossed()
	for !p.bad && p.is("%") {
		p.take()
		n = &formulaNode{op: foPercent, in: []*formulaNode{n}}
	}
	return n
}

// crossed reads what two references have in common: they stand beside each
// other with nothing but a space between them.
func (p *formulaParser) crossed() *formulaNode {
	n := p.ranged()
	for !p.bad {
		t := p.peek()
		if !p.spaced || !(t.kind >= ftCell || t.kind == ftOther && t.s == "(") {
			break
		}
		n = &formulaNode{op: foCross, in: []*formulaNode{n, p.ranged()}}
	}
	return n
}

func (p *formulaParser) ranged() *formulaNode {
	n := p.operand()
	for !p.bad && p.is(":") {
		p.take()
		n = spanned(n, p.operand())
	}
	return n
}

func spanned(a, b *formulaNode) *formulaNode {
	single := func(n *formulaNode) bool { return n.c1 == n.c2 && n.r1 == n.r2 }
	if (a.op == foArea || a.op == foSheets) && b.op == foArea && single(a) && single(b) && (b.on == "" || b.on == a.on) {
		n := *a
		n.c2, n.r2, n.fix = b.c2, b.r2, a.fix&(fixC1|fixR1)|b.fix&(fixC2|fixR2)
		return &n
	}
	return &formulaNode{op: foRange, in: []*formulaNode{a, b}}
}

func (p *formulaParser) operand() *formulaNode {
	t := p.take()
	switch t.kind {
	case ftNumber:
		n, err := strconv.ParseFloat(t.s, 64)
		if err != nil {
			return p.fail()
		}
		long := int32(0)
		if countSignificant(t.s) > 15 {
			long = 1
		}
		return &formulaNode{op: foNumber, n: n, r1: long}
	case ftText:
		if len(t.s) < 2 || t.s[len(t.s)-1] != '"' {
			return p.fail()
		}
		return &formulaNode{op: foText, s: strings.ReplaceAll(t.s[1:len(t.s)-1], `""`, `"`)}
	case ftError:
		return &formulaNode{op: foError, s: t.s}
	case ftCell, ftCols, ftRows:
		return placeNode(t)
	case ftSheet:
		return p.onSheet(t.s)
	case ftTable:
		return &formulaNode{op: foTable, s: t.s}
	case ftCall:
		return p.call(t.s)
	case ftName:
		switch strings.ToUpper(t.s) {
		case "TRUE":
			return &formulaNode{op: foBool, n: 1}
		case "FALSE":
			return &formulaNode{op: foBool}
		}
		return &formulaNode{op: foName, s: t.s}
	}
	switch t.s {
	case "(":
		n := p.expr(0)
		if p.is(",") {
			n = &formulaNode{op: foUnion, in: []*formulaNode{n}}
			for !p.bad && p.is(",") {
				p.take()
				n.in = append(n.in, p.expr(0))
			}
		}
		p.need(")")
		return &formulaNode{op: foParen, in: []*formulaNode{n}}
	case "{":
		return p.array()
	}
	return p.fail()
}

func placeNode(t formulaPiece) *formulaNode {
	n := &formulaNode{op: foArea}
	if t.kind == ftCell {
		a, _ := readCellAt(t.s)
		n.c1, n.r1 = int32(a.c), int32(a.r)
		n.c2, n.r2 = n.c1, n.r1
		if a.fixC {
			n.fix |= fixC1 | fixC2
		}
		if a.fixR {
			n.fix |= fixR1 | fixR2
		}
		return n
	}
	a, b, _ := strings.Cut(t.s, ":")
	fixA, fixB := a[0] == '$', b[0] == '$'
	a, b = strings.TrimPrefix(a, "$"), strings.TrimPrefix(b, "$")
	if t.kind == ftCols {
		x, _ := readCol(a)
		y, _ := readCol(b)
		n.c1, n.c2, n.r1, n.r2, n.fix = int32(x), int32(y), 1, sheetMostRow, fixR1|fixR2
		if fixA {
			n.fix |= fixC1
		}
		if fixB {
			n.fix |= fixC2
		}
		return n
	}
	x, _ := strconv.Atoi(a)
	y, _ := strconv.Atoi(b)
	n.r1, n.r2, n.c1, n.c2, n.fix = int32(x), int32(y), 1, sheetMostCol, fixC1|fixC2
	if fixA {
		n.fix |= fixR1
	}
	if fixB {
		n.fix |= fixR2
	}
	return n
}

// onSheet reads what comes after a sheet's name and its !.
func (p *formulaParser) onSheet(on string) *formulaNode {
	on = on[:len(on)-1]
	if strings.HasPrefix(on, "'") {
		on = strings.ReplaceAll(on[1:len(on)-1], "''", "'")
	}
	t := p.take()
	if strings.ContainsAny(on, "[]") { // another workbook's
		return p.fail()
	}
	if on == "#REF" && t.kind >= ftCell { // (of a sheet that was deleted)
		return &formulaNode{op: foError, s: "#REF!"}
	}
	first, last, several := strings.Cut(on, ":")
	switch t.kind {
	case ftCell, ftCols, ftRows:
		n := placeNode(t)
		if n.on = first; several {
			n.op, n.s = foSheets, last
		}
		return n
	case ftError:
		return &formulaNode{op: foError, s: t.s}
	case ftName:
		if !several {
			return &formulaNode{op: foName, s: t.s, on: on}
		}
	}
	return p.fail()
}

func (p *formulaParser) call(name string) *formulaNode {
	plain := plainName(name)
	n := &formulaNode{op: foCall, s: strings.ToUpper(plain), on: name[:len(name)-len(plain)]}
	p.need("(")
	if p.is(")") {
		p.take()
		return n
	}
	for !p.bad {
		if p.is(",") || p.is(")") {
			n.in = append(n.in, &formulaNode{op: foGap})
		} else {
			n.in = append(n.in, p.expr(0))
		}
		if !p.is(",") {
			break
		}
		p.take()
	}
	p.need(")")
	return n
}

// array reads {1,2;3,4}: numbers, texts, TRUE and FALSE, errors.
func (p *formulaParser) array() *formulaNode {
	n := &formulaNode{op: foArray}
	for row := 0; !p.bad; {
		minus := p.is("-")
		if minus || p.is("+") {
			p.take()
		}
		x := p.operand()
		if x.op > foError || minus && x.op != foNumber {
			return p.fail()
		}
		if minus {
			x.n = -x.n
		}
		n.in = append(n.in, x)
		row++
		if p.is(",") {
			p.take()
			continue
		}
		if n.c1 == 0 {
			n.c1 = int32(row)
		}
		if row != int(n.c1) {
			return p.fail()
		}
		if !p.is(";") {
			break
		}
		p.take()
		row = 0
	}
	p.need("}")
	return n
}

// countSignificant counts the digits of a number that say something.
func countSignificant(s string) int {
	s, _, _ = strings.Cut(strings.ToLower(s), "e")
	s = strings.TrimLeft(strings.Replace(s, ".", "", 1), "0+-")
	return len(strings.TrimRight(s, "0"))
}
