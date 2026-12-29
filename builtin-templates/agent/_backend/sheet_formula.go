// sheet_formula.go — a workbook's formulas as text (D442): how one reads in
// the cell it stands in, and the tree sheet_calc.go calculates it by.
//
// A file writes a formula as it is typed in English, with commas between the
// arguments. One that was copied down a column is often there once, for the
// first of its cells, and what it refers to moves with each copy, but for the
// parts a $ holds. So a formula is taken apart into its pieces (splitFormula):
// put together again they are its text elsewhere, and the parser reads them.
//
// Nothing here trusts the file: a formula is at most formulaMost characters,
// brackets go at most formulaDeep into each other, and what isn't understood
// has no tree, so it has no result either.
package main

import (
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	formulaMost  = 8192 // characters, as in Excel; a longer one is cut and never calculated
	formulaShown = 4096 // bytes of one that an answer has: a copy isn't put together further than that
	formulaDeep  = 160  // brackets and signs in each other (Excel: 64 functions)
	sheetMostRow = 1 << 20
	sheetMostCol = 1 << 14
)

// The pieces of a formula.
const (
	ftOther  byte = iota // an operator, a bracket, or what is none of the others
	ftSpace              // spaces and line ends
	ftNumber             // 12.5E-3
	ftText               // "a ""b"""
	ftError              // #N/A
	ftCell               // $A$1
	ftCols               // A:$C
	ftRows               // 1:$3
	ftSheet              // Sheet1!  'My sheet'!  Jan:Mar!  [1]Sheet1!
	ftCall               // the name of a function, before its (
	ftName               // TRUE, or a name somebody gave
	ftTable              // Sales[[#All],[Amount]]
)

type formulaPiece struct {
	kind byte
	s    string
}

func splitFormula(f string) []formulaPiece {
	out := make([]formulaPiece, 0, 4+len(f)/3)
	for len(f) > 0 {
		kind, n := nextPiece(f)
		out = append(out, formulaPiece{kind, f[:n]})
		f = f[n:]
	}
	return out
}

var formulaErrors = []string{"#NULL!", "#DIV/0!", "#VALUE!", "#REF!", "#NAME?", "#NUM!", "#N/A", "#SPILL!", "#CALC!", "#GETTING_DATA"}

// nextPiece says what f begins with, and how many bytes that is.
func nextPiece(f string) (kind byte, n int) {
	c := f[0]
	switch {
	case isFormulaSpace(c):
		for n = 1; n < len(f) && isFormulaSpace(f[n]); n++ {
		}
		return ftSpace, n
	case c == '"':
		return ftText, quotedLen(f)
	case c == '\'':
		if n = quotedLen(f); n < len(f) && f[n] == '!' {
			return ftSheet, n + 1
		}
		return ftOther, n
	case c == '#':
		for _, e := range formulaErrors {
			if strings.HasPrefix(f, e) {
				return ftError, len(e)
			}
		}
		return ftOther, 1
	case c == '[': // [1]Sheet1!A1 is another workbook's
		n = bracketLen(f)
		if m := n + wordLen(f[n:]); m < len(f) && f[m] == '!' {
			return ftSheet, m + 1
		}
		return ftOther, n
	case isDigit(c) || c == '.' && len(f) > 1 && isDigit(f[1]):
		if n = rowsLen(f); n > 0 {
			return ftRows, n
		}
		return ftNumber, numberLen(f)
	case !isWordByte(c) && c != '$':
		if len(f) > 1 && (c == '<' && (f[1] == '=' || f[1] == '>') || c == '>' && f[1] == '=') {
			return ftOther, 2
		}
		return ftOther, 1
	}
	if n = colsLen(f); n > 0 {
		return ftCols, n
	}
	if n = rowsLen(f); n > 0 {
		return ftRows, n
	}
	n = max(1, wordLen(f))
	next := byte(0)
	if n < len(f) {
		next = f[n]
	}
	_, isCell := readCellAt(f[:n])
	switch {
	case next == '(':
		return ftCall, n
	case next == '!':
		return ftSheet, n + 1
	case next == '[':
		return ftTable, n + bracketLen(f[n:])
	case isCell:
		return ftCell, n
	case next == ':': // Jan:Mar!A1
		if m := n + 1 + wordLen(f[n+1:]); m > n+1 && m < len(f) && f[m] == '!' {
			return ftSheet, m + 1
		}
	}
	return ftName, n
}

func isFormulaSpace(c byte) bool { return c == ' ' || c == '\n' || c == '\r' || c == '\t' }
func isDigit(c byte) bool        { return c >= '0' && c <= '9' }

func isWordByte(c byte) bool {
	return c == '_' || c == '\\' || isDigit(c) || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= 0x80
}

func wordLen(f string) (n int) {
	for n < len(f) && (isWordByte(f[n]) || f[n] == '.' || f[n] == '?' || f[n] == '$') {
		n++
	}
	return n
}

// quotedLen: f begins with a quote; one that is meant itself is doubled.
func quotedLen(f string) int {
	for i := 1; i < len(f); i++ {
		if f[i] != f[0] {
			continue
		}
		if i+1 < len(f) && f[i+1] == f[0] {
			i++
			continue
		}
		return i + 1
	}
	return len(f)
}

// bracketLen: f begins with a [; a ' before a bracket in a column's name
// says that it is none.
func bracketLen(f string) int {
	deep := 0
	for i := 0; i < len(f); i++ {
		switch f[i] {
		case '\'':
			i++
		case '[':
			deep++
		case ']':
			if deep--; deep == 0 {
				return i + 1
			}
		}
	}
	return len(f)
}

func numberLen(f string) (n int) {
	digits := func() {
		for n < len(f) && isDigit(f[n]) {
			n++
		}
	}
	digits()
	if n < len(f) && f[n] == '.' {
		n++
		digits()
	}
	if n < len(f) && f[n]|0x20 == 'e' {
		was := n
		if n++; n < len(f) && (f[n] == '+' || f[n] == '-') {
			n++
		}
		from := n
		if digits(); n == from {
			n = was
		}
	}
	return n
}

// colsLen is how much of f is whole columns (A:$C), rowsLen whole rows.
func colsLen(f string) int {
	return spanLen(f, func(s string) int { c, n := readCol(s); return n * min(c, 1) })
}

func rowsLen(f string) int {
	return spanLen(f, func(s string) (n int) {
		for n < len(s) && isDigit(s[n]) {
			n++
		}
		if r, _ := strconv.Atoi(s[:n]); n > 7 || r < 1 || r > sheetMostRow {
			return 0
		}
		return n
	})
}

func spanLen(f string, end func(string) int) int {
	n := 0
	for i := range 2 {
		if n < len(f) && f[n] == '$' {
			n++
		}
		k := end(f[n:])
		if n += k; k == 0 || i == 0 && (n >= len(f) || f[n] != ':') {
			return 0
		}
		n += 1 - i
	}
	if n < len(f) && (isWordByte(f[n]) || strings.IndexByte(".(!$[?", f[n]) >= 0) {
		return 0 // the beginning of a longer name, or of two sheets'
	}
	return n
}

// readCol reads a column's letters, at most three: which it is (0: none), and
// how many they are.
func readCol(s string) (c, n int) {
	for ; n < len(s) && n < 3; n++ {
		ch := s[n] &^ 0x20
		if ch < 'A' || ch > 'Z' {
			break
		}
		c = c*26 + int(ch-'A') + 1
	}
	if c > sheetMostCol {
		return 0, 0
	}
	return c, n
}

// cellAt is a cell as a formula names it. A part a $ holds stays when the
// formula is copied.
type cellAt struct {
	c, r       int
	fixC, fixR bool
}

func readCellAt(s string) (a cellAt, ok bool) {
	if a.fixC = strings.HasPrefix(s, "$"); a.fixC {
		s = s[1:]
	}
	c, n := readCol(s)
	if a.c, s = c, s[n:]; c == 0 {
		return a, false
	}
	if a.fixR = strings.HasPrefix(s, "$"); a.fixR {
		s = s[1:]
	}
	if len(s) == 0 || len(s) > 7 || strings.Trim(s, "0123456789") != "" {
		return a, false
	}
	a.r, _ = strconv.Atoi(s)
	return a, a.r >= 1 && a.r <= sheetMostRow
}

func appendCol(b []byte, c int) []byte {
	if c > 26 {
		b = appendCol(b, (c-1)/26)
	}
	return append(b, byte('A'+(c-1)%26))
}

// formula is a cell's, as it would be read in that cell.
func (d *sheetData) formula(c viewCell) string {
	f := d.formulas[c.f-1]
	p := d.split[f.text]
	if p == nil {
		p = splitFormula(f.text)
		if f.dc != 0 || f.dr != 0 { // (one with copies: it will be asked for again)
			if d.split == nil || d.splitSize > 1<<18 {
				d.split, d.splitSize = map[string][]formulaPiece{}, 0
			}
			d.split[f.text] = p
			d.splitSize += len(p)
		}
	}
	return joinFormula(p, int(f.dc), int(f.dr), formulaShown)
}

// moved is a formula copied dc columns and dr rows on.
func moved(f string, dc, dr int) string {
	return joinFormula(splitFormula(f), dc, dr, math.MaxInt)
}

// joinFormula puts a formula together for the cell dc columns and dr rows on.
// The functions that came after 2007 lose the mark a file puts before them.
// It stops after most bytes.
func joinFormula(p []formulaPiece, dc, dr, most int) string {
	n := 0
	for _, x := range p {
		n += len(x.s) + 1
	}
	b := make([]byte, 0, min(n, 2*formulaMost))
	for _, x := range p {
		if len(b) > most {
			break
		}
		switch x.kind {
		case ftCall, ftName:
			b = append(b, plainName(x.s)...)
		case ftCell:
			a, _ := readCellAt(x.s)
			b = a.append(b, dc, dr)
		case ftCols, ftRows:
			for i, s := range strings.SplitN(x.s, ":", 2) {
				if i == 1 {
					b = append(b, ':')
				}
				var a cellAt
				if x.kind == ftCols {
					a.fixC = s[0] == '$'
					a.c, _ = readCol(strings.TrimPrefix(s, "$"))
				} else {
					a.fixR = s[0] == '$'
					a.r, _ = strconv.Atoi(strings.TrimPrefix(s, "$"))
				}
				b = a.append(b, dc, dr)
			}
		default:
			b = append(b, x.s...)
		}
	}
	return string(b)
}

// append writes a cell moved by dc and dr; one without a column, or without
// a row, is an end of whole rows, or columns.
func (a cellAt) append(b []byte, dc, dr int) []byte {
	from := len(b)
	if a.c > 0 {
		if a.fixC {
			b = append(b, '$')
		} else if a.c += dc; a.c < 1 || a.c > sheetMostCol {
			return append(b[:from], "#REF!"...)
		}
		b = appendCol(b, a.c)
	}
	if a.r > 0 {
		if a.fixR {
			b = append(b, '$')
		} else if a.r += dr; a.r < 1 || a.r > sheetMostRow {
			return append(b[:from], "#REF!"...)
		}
		b = strconv.AppendInt(b, int64(a.r), 10)
	}
	return b
}

// plainName is a function's name without what a file marks the newer ones by.
func plainName(s string) string {
	for strings.HasPrefix(s, "_xl") {
		switch {
		case strings.HasPrefix(s, "_xlfn."), strings.HasPrefix(s, "_xlws."), strings.HasPrefix(s, "_xlpm."):
			s = s[6:]
		case strings.HasPrefix(s, "_xludf."):
			s = s[7:]
		default:
			return s
		}
	}
	return s
}

// --- the tree -------------------------------------------------------------------------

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
