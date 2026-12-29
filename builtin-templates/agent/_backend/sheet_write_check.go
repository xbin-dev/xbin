// sheet_write_check.go — what is wrong with a formula that was written
// (sheet_write). A formula without a result here is one of two things: right,
// and only Excel calculates it, or a mistake, which the model can mend when
// it is told what it is: no formula at all, a sheet or a function there
// isn't, a word that should be a text.
//
// Nothing is called a mistake that isn't certainly one. What the parser
// doesn't take though Excel does (another workbook's cells, a LAMBDA called
// where it stands) is said to be not calculated, no more.
package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// formulaCheck looks at the formulas of one workbook.
type formulaCheck struct {
	b     *viewBook
	names *sheetNames
	known map[[3]int]string // what is wrong with a cell's, by its sheet, column and row
	steps int               // cells that may still be followed

	circles bool // none is wrong for reading its own cell
}

func newFormulaCheck(ctx context.Context, b *viewBook, data []byte) *formulaCheck {
	k := &sheetCalc{b: b, ctx: ctx, data: data, look: 1 << 30}
	return &formulaCheck{b: b, names: k.named(), known: map[[3]int]string{}, steps: 200_000}
}

// wrong is what is wrong with the formula in a cell ("": nothing that is
// certain).
func (k *formulaCheck) wrong(sheet, col, row int, c *viewCell) string {
	at := [3]int{sheet, col, row}
	if is, ok := k.known[at]; ok {
		return is
	}
	f := &k.b.sheets[sheet].data.formulas[c.f-1]
	is := k.mistakes(f.text, sheet)
	if is == "" && c.kind == cellNone && !k.circles && k.readsItself(sheet, col, row, c) {
		is = "it reads its own cell, a circular reference"
	}
	k.known[at] = is
	return is
}

// mistakes are those of a formula wherever it stands.
func (k *formulaCheck) mistakes(text string, sheet int) string {
	if len(text) > formulaMost && utf8.RuneCountInString(text) > formulaMost {
		return "it is longer than the 8,192 characters Excel takes"
	}
	for _, s := range k.b.sheets { // (Price list!A1 reads as a name and a sheet)
		if needsQuotes(s.Name) && namedUnquoted(text, s.Name) {
			return "not a formula: the sheet's name has to stand in quotes, " + sheetPrefix(s.Name, "") + "A1"
		}
	}
	p := splitFormula(text)
	if s := k.sheetOfWords(p); s != "" {
		return fmt.Sprintf("not a formula: a sheet's name of several words has to stand in quotes, %sA1, and there is none of that name (sheets: %s)", sheetPrefix(s, ""), k.sheetNames())
	}
	tree := parseFormula(text)
	if tree == nil {
		if tree = parseFormula(withoutOthers(p)); tree == nil {
			return notAFormula(p)
		}
	}
	var out []string
	say := func(format string, args ...any) {
		if s := fmt.Sprintf(format, args...); !slices.Contains(out, s) && len(out) < 3 {
			out = append(out, s)
		}
	}
	own := ownNames(p)
	for i, x := range p {
		switch x.kind {
		case ftSheet:
			first, last, ok := sheetsOf(x.s)
			for _, n := range []string{first, last} {
				if ok && n != "" && k.sheet(n) < 0 {
					say("there is no sheet %q (sheets: %s)", n, k.sheetNames())
				}
			}
		case ftCall:
			name := strings.ToUpper(plainName(x.s))
			if !inExcel(name) && !own[strings.ToUpper(x.s)] && !own[name] && !marked(x.s) && k.names.defs[strings.ToLower(name)] == nil {
				k.noFunction(say, plainName(x.s))
			}
		case ftName:
			k.name(say, p, i, own)
		case ftTable:
			k.table(say, x.s)
		}
	}
	argumentsWrong(say, tree)
	return strings.Join(out, "; ")
}

// marked: a program has marked a name as none of Excel's: _xludf.F, _xll.F,
// and __xludf.DUMMYFUNCTION for what only Google Sheets has, with the result
// it had there beside it.
func marked(name string) bool {
	return strings.HasPrefix(strings.TrimLeft(name, "_"), "x") && name[0] == '_'
}

// sheetOfWords is Price list where a formula has Price list!A1, which reads as
// a name beside a sheet called list ("": it has nothing of the kind).
func (k *formulaCheck) sheetOfWords(p []formulaPiece) string {
	for i := 2; i < len(p); i++ {
		if p[i].kind != ftSheet || strings.ContainsAny(p[i].s, "'[") {
			continue
		}
		from := i
		for from > 1 && p[from-1].kind == ftSpace && (p[from-2].kind == ftName || p[from-2].kind == ftNumber) {
			from -= 2
		}
		if low := strings.ToLower(p[from].s); from < i && k.names.defs[low] == nil && k.names.tables[low] == nil {
			return strings.TrimSuffix(joinFormula(p[from:i+1], 0, 0, 200), "!")
		}
	}
	return ""
}

func (k *formulaCheck) sheet(name string) int {
	return slices.IndexFunc(k.b.sheets, func(s *viewSheet) bool { return strings.EqualFold(s.Name, name) })
}

func (k *formulaCheck) sheetNames() string {
	var l []string
	for _, s := range k.b.sheets {
		l = append(l, s.Name)
	}
	return clip(strings.Join(l, ", "), 300)
}

func (k *formulaCheck) noFunction(say func(string, ...any), name string) {
	up := strings.ToUpper(name)
	switch near := nearestFunction(up); {
	case near == "":
		say("Excel has no function %s", name)
	case calledElsewhere()[up] != "":
		say("Excel has no function %s in a file, where they have their English names: %s", name, near)
	default:
		say("Excel has no function %s: %s?", name, near)
	}
}

// name looks at piece i, a name.
func (k *formulaCheck) name(say func(string, ...any), p []formulaPiece, i int, own map[string]bool) {
	s := p[i].s
	low := strings.ToLower(s)
	if low == "true" || low == "false" || own[strings.ToUpper(s)] || marked(s) || k.names.defs[low] != nil || k.names.tables[low] != nil || len(k.b.names) >= viewMaxNames {
		return
	}
	if i > 0 && p[i-1].kind == ftSheet {
		if _, _, ok := sheetsOf(p[i-1].s); ok { // (another workbook's may be there)
			say("there is no name %s", p[i-1].s+s)
		}
		return
	}
	if col, n := readCol(strings.TrimPrefix(s, "$")); i > 1 && p[i-1].s == ":" && p[i-2].kind == ftCell && col > 0 && n == len(strings.TrimPrefix(s, "$")) {
		from := p[i-2].s
		_, digits := readCol(strings.TrimPrefix(from, "$"))
		say("%s:%s has no end: %s:%s%d, or whole columns, %s:%s", from, s, from, s, 1000, strings.TrimPrefix(from, "$")[:digits], s)
		return
	}
	switch {
	case strings.ContainsAny(s, "“”„‘’«»"):
		say("its quotation marks have to be straight ones, \"…\"")
	case strings.ContainsAny(s, otherSigns):
		say("its signs have to be * / - <= >= and <>")
	case inExcel(strings.ToUpper(s)):
		say("%s is a function: it has brackets after it, %s()", s, strings.ToUpper(s))
	case k.sheet(s) >= 0:
		say("%s is a sheet: a cell of it is %sA1", s, sheetPrefix(k.b.sheets[k.sheet(s)].Name, ""))
	default:
		say("there is no name %s: a text stands in quotation marks, %q", s, s)
	}
}

const otherSigns = "×÷−–≤≥≠"

func (k *formulaCheck) table(say func(string, ...any), s string) {
	name, inner, _ := strings.Cut(s, "[")
	t := k.names.tables[strings.ToLower(name)]
	if t == nil {
		say("there is no table %s", name)
		return
	}
	inner = strings.TrimSuffix(inner, "]")
	if inner == "" || strings.ContainsAny(inner, "[]#@") {
		return
	}
	if col := unquoteField(inner); !containsFold(t.cols, col) {
		say("the table %s has no column %q (columns: %s)", name, col, clip(strings.Join(t.cols, ", "), 300))
	}
}

// argumentsWrong says of which functions there are too few or too many of them.
func argumentsWrong(say func(string, ...any), n *formulaNode) {
	if n.op == foCall {
		if f, ok := excelFuncs()[n.s]; ok && f.most >= 0 && (len(n.in) < f.least || len(n.in) > f.most) {
			takes := sheetCount(f.least, "argument", "arguments")
			switch {
			case f.most == 255:
				takes = "at least " + takes
			case f.most > f.least:
				takes = fmt.Sprintf("%d to %d arguments", f.least, f.most)
			}
			say("%s takes %s, and has %d", n.s, takes, len(n.in))
		} else if ok && f.least <= len(n.in) {
			switch n.s {
			case "SUMIFS", "AVERAGEIFS", "MAXIFS", "MINIFS":
				if len(n.in)%2 == 0 {
					say("%s takes a range and then pairs, of a range and its condition: one of them lacks its other half", n.s)
				}
			case "COUNTIFS", "IFS":
				if len(n.in)%2 == 1 {
					say("%s takes its arguments in pairs: one lacks its other half", n.s)
				}
			}
		}
	}
	for _, x := range n.in {
		argumentsWrong(say, x)
	}
}

// namedUnquoted: a formula names a sheet that has to be in quotes without them.
func namedUnquoted(text, sheet string) bool {
	low, name := strings.ToLower(text), strings.ToLower(sheet)+"!"
	for from := 0; ; {
		i := strings.Index(low[from:], name)
		if i < 0 {
			return false
		}
		at := from + i
		if strings.Count(low[:at], `"`)%2 == 0 && strings.Count(low[:at], "'")%2 == 0 && (at == 0 || !isWordByte(low[at-1]) && !strings.ContainsRune("$]:.", rune(low[at-1]))) {
			return true
		}
		from = at + len(name)
	}
}

// withoutOthers is a formula with an empty text for each cell of another
// workbook, which is no mistake.
func withoutOthers(p []formulaPiece) string {
	var out strings.Builder
	for i := 0; i < len(p); i++ {
		if x := p[i]; x.kind == ftSheet && strings.Contains(x.s, "[") && i+1 < len(p) {
			if i++; i+2 < len(p) && p[i+1].s == ":" && p[i+2].kind == ftCell {
				i += 2
			}
			out.WriteString(`""`)
			continue
		}
		out.WriteString(p[i].s)
	}
	return out.String()
}

// notAFormula says what is likely wrong with what isn't understood.
func notAFormula(p []formulaPiece) string {
	open, deepest, braces, semicolons := 0, 0, 0, 0
	at := func(i int) string {
		if i < 0 || i >= len(p) {
			return ""
		}
		return p[i].s
	}
	var signs, called, others bool
	for i, x := range p {
		two := x.s + at(i+1)
		switch {
		case x.kind == ftText && (len(x.s) < 2 || !strings.HasSuffix(x.s, `"`)):
			return "not a formula: a quotation mark is missing"
		case columnAlone(x):
			return fmt.Sprintf("not a formula: %s needs the name of its table where it isn't in the table itself, Sales%s; a cell is written as B2", clip(x.s, 60), clip(x.s, 60))
		case x.kind == ftOther && strings.HasPrefix(x.s, "'"):
			return "not a formula: a text stands in \"…\", and ' is only for a sheet's name, 'My sheet'!A1"
		case x.kind == ftName && strings.ContainsAny(x.s, "“”„‘’«»"):
			return "not a formula: its quotation marks have to be straight ones, \"…\""
		case x.kind == ftName && strings.ContainsAny(x.s, otherSigns):
			signs = true
		case two == "!=":
			return "not a formula: “is not” is <>"
		case two == "==":
			return "not a formula: “is” is a single ="
		case two == "&&" || two == "||":
			return "not a formula: conditions are joined by AND(…) and OR(…)"
		case x.kind == ftOther && x.s == "!":
			return "not a formula: a sheet's name that isn't a plain word has to stand in quotes, 'My sheet'!A1"
		}
		switch x.s {
		case "(":
			open++
			called = called || at(i-1) == ")"
			deepest = max(deepest, open)
		case ")":
			if open--; open < 0 {
				return "not a formula: it has a closing bracket too many"
			}
		case "{":
			braces++
		case "}":
			braces--
		case ";":
			if braces == 0 {
				semicolons++
			}
		case "@", "#":
			others = true
		}
	}
	switch {
	case semicolons > 0:
		return "not a formula: arguments are parted by commas, not by semicolons"
	case open == 1:
		return "not a formula: a closing bracket is missing"
	case open > 1:
		return fmt.Sprintf("not a formula: %d closing brackets are missing", open)
	case signs:
		return "not a formula: its signs have to be * / - <= >= and <>"
	case called || others || deepest > 60:
		return "" // (Excel takes some of those)
	}
	// where it stops making sense
	t := &formulaParser{in: slices.Clone(p)}
	t.expr(0)
	rest := strings.TrimSpace(joinFormula(t.in, 0, 0, 200))
	switch {
	case rest == "":
		return "not a formula: it ends in the middle"
	case !t.bad && strings.HasPrefix(rest, ","):
		return "not a formula: a comma only stands between arguments, and a number is written with a point, 1234.5"
	}
	return fmt.Sprintf("not a formula: it makes no sense from %q on", clip(rest, 60))
}

// --- what a formula reads ------------------------------------------------------------

// placesOnly are functions that ask where cells are, not what is in them.
var placesOnly = strings.Fields("ROW COLUMN ROWS COLUMNS AREAS SHEET ISFORMULA FORMULATEXT CELL OFFSET INDIRECT ADDRESS")

// cellsRead gives f the areas a formula reads, by the sheet they are on.
func (k *formulaCheck) cellsRead(n *formulaNode, sheet, dc, dr int, f func(on int, at xlsxRange)) {
	if n.op == foCall && slices.Contains(placesOnly, n.s) {
		return
	}
	if n.op == foArea {
		on := sheet
		if n.on != "" {
			on = k.sheet(n.on)
		}
		if on >= 0 {
			f(on, movedBy(n, dc, dr))
		}
	}
	for _, x := range n.in {
		k.cellsRead(x, sheet, dc, dr, f)
	}
}

// follow gives f each cell without a result that this one reads, through
// others too, until f answers false.
func (k *formulaCheck) follow(sheet int, c *viewCell, f func(sheet, col, row int, c *viewCell) bool) {
	type cell struct {
		sheet int
		c     *viewCell
	}
	seen := map[*viewCell]bool{}
	for next := []cell{{sheet, c}}; len(next) > 0; {
		x := next[0]
		next = next[1:]
		m := &k.b.sheets[x.sheet].data.formulas[x.c.f-1]
		t := parseFormula(m.text)
		if t == nil {
			continue
		}
		more := true
		k.cellsRead(t, x.sheet, int(m.dc), int(m.dr), func(on int, at xlsxRange) {
			d := k.b.sheets[on].data
			if d == nil || !more {
				return
			}
			from, _ := slices.BinarySearchFunc(d.rows, int32(at.r1), func(r viewRow, n int32) int { return int(r.r - n) })
			for _, row := range d.rows[from:] {
				if int(row.r) > at.r2 || k.steps < 0 {
					return
				}
				for j := row.at; j < row.at+row.n; j++ {
					k.steps--
					y := &d.cells[j]
					if y.f == 0 || y.kind != cellNone || int(y.c) < at.c1 || int(y.c) > at.c2 {
						continue
					}
					if more = f(on, int(y.c), int(row.r), y); !more {
						return
					}
					if !seen[y] {
						seen[y] = true
						next = append(next, cell{on, y})
					}
				}
			}
		})
		if !more {
			return
		}
	}
}

func (k *formulaCheck) readsItself(sheet, col, row int, c *viewCell) (is bool) {
	k.follow(sheet, c, func(s, x, y int, _ *viewCell) bool {
		is = s == sheet && x == col && y == row
		return !is
	})
	return is
}

// why says why a formula that is right has no result here.
func (k *formulaCheck) why(sheet int, c *viewCell) string {
	is := notCalculated
	if text := k.b.sheets[sheet].data.formulas[c.f-1].text; strings.Contains(text, "[") && slices.ContainsFunc(splitFormula(text), func(p formulaPiece) bool { return p.kind == ftSheet && strings.Contains(p.s, "[") }) {
		return "not calculated here: it reads another workbook, which has to be where it says when Excel opens this one"
	}
	k.follow(sheet, c, func(s, x, y int, other *viewCell) bool {
		if k.wrong(s, x, y, other) != "" {
			is = fmt.Sprintf("not calculated here, as it reads %s%s, which is wrong", sheetPrefix(k.b.sheets[s].Name, ""), cellName(x, y))
			return false
		}
		return true
	})
	return is
}
