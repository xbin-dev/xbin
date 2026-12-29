// sheet_write_cells.go — what is in cells changed (sheet_write): set,
// formula, clear and merge.
//
// A cell that gets something else has nothing left of what it was: neither
// its value beside a new formula, nor what an array formula in it has filled
// the cells around it with. And the cells that only share its formula keep
// theirs, which excelize takes from them (prepare).
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/xuri/excelize/v2"
)

// sheetState is what a sheet has that a change to some of its cells touches.
type sheetState struct {
	part   string // ("": it was added)
	arrays []sheetArray
	merged []xlsxRange
	tables []*bookTable
	rich   map[[2]int]bool // cells with a value that stands in another part: a picture, an error with its reason
	filter xlsxRange       // where a filter is that hides rows
}

// sheetArray is a formula that fills several cells.
type sheetArray struct {
	c, r int // the cell it stands in
	xlsxRange
}

func (r xlsxRange) has(c, row int) bool { return c >= r.c1 && c <= r.c2 && row >= r.r1 && row <= r.r2 }
func (r xlsxRange) cells() int          { return (r.c2 - r.c1 + 1) * (r.r2 - r.r1 + 1) }
func (r xlsxRange) meets(o xlsxRange) bool {
	return r.c1 <= o.c2 && r.c2 >= o.c1 && r.r1 <= o.r2 && r.r2 >= o.r1
}
func (r xlsxRange) covers(o xlsxRange) bool { return r.has(o.c1, o.r1) && r.has(o.c2, o.r2) }
func (r xlsxRange) with(o xlsxRange) xlsxRange {
	return xlsxRange{min(r.c1, o.c1), min(r.r1, o.r1), max(r.c2, o.c2), max(r.r2, o.r2)}
}

// fixed is it as a chart and a workbook's name have it: $A$1:$B$2.
func (r xlsxRange) fixed() string {
	return fmt.Sprintf("$%s$%d:$%s$%d", colName(r.c1), r.r1, colName(r.c2), r.r2)
}
func (r xlsxRange) name() string {
	if r.c1 == r.c2 && r.r1 == r.r2 {
		return cellName(r.c1, r.r1)
	}
	return cellName(r.c1, r.r1) + ":" + cellName(r.c2, r.r2)
}

// targets are the cells the ops write to, on whatever sheet.
func (w *sheetWriter) targets() (out []xlsxRange) {
	for i := range w.ops {
		op := &w.ops[i]
		var at xlsxRange
		err := errTooManyCells
		switch strings.ToLower(op.Op) {
		case "set":
			at, _, err = op.block()
		case "formula":
			at, err = parseRange(op.Cell)
		case "clear", "merge":
			at, err = parseRange(orStr(op.Range, op.Cell))
		}
		if err == nil {
			out = append(out, at)
		}
	}
	return out
}

// block is where a set writes, and what.
func (op *sheetOp) block() (at xlsxRange, rows [][]any, err error) {
	if at, err = parseRange(orStr(op.Cell, orStr(op.Range, "A1"))); err != nil {
		return at, nil, err
	}
	if rows = op.Values; rows == nil && len(op.Value) > 0 {
		var v any
		d := json.NewDecoder(bytes.NewReader(op.Value))
		if d.UseNumber(); d.Decode(&v) != nil {
			return at, nil, fmt.Errorf("value: %s is no value", clip(string(op.Value), 80))
		}
		if rows = listsOf(v); rows == nil {
			rows = [][]any{{v}}
		}
	}
	wide := 0
	for _, r := range rows {
		wide = max(wide, len(r))
	}
	if wide == 0 && rows == nil {
		return at, nil, fmt.Errorf(`set needs values, like [["a",1],["b",2]], or value`)
	}
	at.c2, at.r2 = at.c1+wide-1, at.r1+len(rows)-1
	return at, rows, nil
}

// listsOf is v as rows of values, if that is what it is (nil: it isn't).
func listsOf(v any) (rows [][]any) {
	all, _ := v.([]any)
	for _, x := range all {
		row, ok := x.([]any)
		if !ok {
			return nil
		}
		rows = append(rows, row)
	}
	return rows
}

// prepare looks at a sheet before its cells are changed, and makes it ready
// for excelize. The cells of a shared formula whose first cell is among them
// (targets) get each its own: the formula stands in that cell alone, and the
// others would lose it. And a cell without a look keeps that where its row or
// its column has one (plainStyle).
func (b *bookParts) prepare(part string, targets []xlsxRange) (*sheetState, error) {
	src, other, err := b.load(part)
	if err != nil {
		return nil, err
	}
	if other { // (which excelize doesn't read)
		b.put(b.key(part), src)
	}
	target := func(c, r int) bool {
		return slices.ContainsFunc(targets, func(t xlsxRange) bool { return t.has(c, r) })
	}
	type group struct {
		text []formulaPiece
		c, r int
		part bool // it has to be taken apart
	}
	shared := map[string]*group{}
	st := &sheetState{part: b.key(part), rich: map[[2]int]bool{}}
	s, p := &cellTags{tagScan: tagScan{b: src}}, &partPatch{b: src}
	looks := make([]int, sheetMostCol+2) // how many looks of their own columns have, by where they begin and end
	row := false                         // and this row has one
	var filter xlsxRange                 // the sheet's filter
	for s.next() {
		c, r := s.c, s.r
		switch {
		case s.is("col"):
			if k, _ := strconv.Atoi(s.value("style")); k > 0 {
				from, _ := strconv.Atoi(s.value("min"))
				to, _ := strconv.Atoi(s.value("max"))
				looks[min(max(from, 1), sheetMostCol+1)]++
				looks[min(max(to+1, from, 1), sheetMostCol+1)]--
			}
		case s.is("sheetData"):
			for i := 1; i < len(looks); i++ {
				looks[i] += looks[i-1]
			}
		case s.is("row"):
			k, _ := strconv.Atoi(s.value("s"))
			row = k > 0
		case s.is("c"):
			if k, _ := strconv.Atoi(s.value("s")); k == 0 && (row || c <= sheetMostCol && looks[c] > 0) {
				plain, err := b.plainStyle()
				if err != nil {
					return nil, err
				}
				if plain > 0 {
					s.set(p, "s", strconv.Itoa(plain))
				}
			}
			if _, to := s.attr("vm"); to > 0 && target(c, r) {
				st.rich[[2]int{c, r}] = true
			}
		case s.is("f") && s.end-s.at > len("<f>")+len(s.prefix):
			at, name := s.at, string(s.prefix)+"f>"
			switch s.value("t") {
			case "array", "dataTable":
				if m, ok := rangeRef(s.value("ref")); ok && (m[0] != m[2] || m[1] != m[3]) {
					st.arrays = append(st.arrays, sheetArray{c, r, xlsxRange{m[0], m[1], m[2], m[3]}})
				}
			case "shared":
				si, ref := s.value("si"), s.value("ref")
				from, to := s.content()
				if text := strings.TrimSpace(xmlPlain(src[from:to])); text != "" && ref != "" {
					shared[si] = &group{splitFormula(text), c, r, target(c, r)}
				}
				if g := shared[si]; g != nil && g.part {
					p.put(at, s.end, "<"+name+xmlTextMarks.Replace(movedFiled(g.text, c-g.c, r-g.r))+"</"+name)
				}
			}
		case s.is("autoFilter"):
			if m, ok := rangeRef(s.value("ref")); ok {
				filter = xlsxRange{m[0], m[1], m[2], m[3]}
			}
		case s.is("filterColumn"):
			st.filter = filter
		case s.is("mergeCell"):
			if m, ok := rangeRef(s.value("ref")); ok {
				st.merged = append(st.merged, xlsxRange{m[0], m[1], m[2], m[3]})
			}
		case s.is("customSheetViews"), s.is("extLst"):
			s.content()
		}
	}
	if p.kept > 0 {
		b.put(b.key(part), p.bytes())
	}
	st.tables = b.tables(part)
	return st, nil
}

// movedFiled is a formula as a file has it, dc columns and dr rows on, with
// the marks it has there.
func movedFiled(p []formulaPiece, dc, dr int) string {
	var out strings.Builder
	for _, x := range p {
		switch x.kind {
		case ftCell, ftCols, ftRows:
			out.WriteString(joinFormula([]formulaPiece{x}, dc, dr, math.MaxInt))
		default:
			out.WriteString(x.s)
		}
	}
	return out.String()
}

func (w *sheetWriter) state(sheet string) *sheetState {
	low := strings.ToLower(sheet)
	if w.states[low] == nil {
		if w.states == nil {
			w.states = map[string]*sheetState{}
		}
		w.states[low] = &sheetState{} // (one that was added)
	}
	return w.states[low]
}

// near is what of it these cells touch: most of a sheet's merged cells and
// tables are elsewhere, and each cell asks for its own.
func (st *sheetState) near(at xlsxRange) *sheetState {
	is := &sheetState{part: st.part, rich: st.rich, filter: st.filter}
	for _, a := range st.arrays {
		if a.meets(at) {
			is.arrays = append(is.arrays, a)
		}
	}
	for _, m := range st.merged {
		if m.meets(at) {
			is.merged = append(is.merged, m)
		}
	}
	for _, t := range st.tables {
		if t.on.meets(at) {
			is.tables = append(is.tables, t)
		}
	}
	return is
}

// under is the merged cell that hides this one (nil: none does).
func (st *sheetState) under(c, r int) *xlsxRange {
	for i := range st.merged {
		if m := &st.merged[i]; m.has(c, r) && (c != m.c1 || r != m.r1) {
			return m
		}
	}
	return nil
}

// takes makes way for something else in the cells that written says yes to:
// where the formula of an array is among them, all that it filled goes.
func (w *sheetWriter) takes(f *excelize.File, sheet string, written func(c, r int) bool) error {
	st := w.state(sheet)
	for i := 0; i < len(st.arrays); i++ {
		a := st.arrays[i]
		if !written(a.c, a.r) {
			continue
		}
		for r := a.r1; r <= a.r2; r++ {
			for c := a.c1; c <= a.c2; c++ {
				if w.touched++; w.touched > xlsxMaxCells {
					return errTooManyCells
				}
				if err := w.empty(f, sheet, c, r); err != nil {
					return err
				}
			}
		}
		w.wrote = append(w.wrote, sheetArea{sheet, a.xlsxRange})
		st.arrays = slices.Delete(st.arrays, i, i+1)
		i--
	}
	return nil
}

var errTooManyCells = fmt.Errorf("at most %d cells per call", xlsxMaxCells)

// filled is the array formula that fills this cell (nil: none does).
func (st *sheetState) filled(c, r int) *sheetArray {
	for i := range st.arrays {
		if st.arrays[i].has(c, r) {
			return &st.arrays[i]
		}
	}
	return nil
}

// empty leaves nothing of a cell but its look.
func (w *sheetWriter) empty(f *excelize.File, sheet string, c, r int) error {
	name := cellName(c, r)
	if w.state(sheet).rich[[2]int{c, r}] {
		if err := f.SetCellFormula(sheet, name, ""); err != nil { // (excelize leaves such a cell its formula)
			return err
		}
	}
	return f.SetCellValue(sheet, name, nil)
}

func (w *sheetWriter) set(f *excelize.File, sheet string, op *sheetOp) error {
	at, rows, err := op.block()
	if err != nil {
		return err
	}
	if at.c2 < at.c1 || at.r2 < at.r1 { // (a list that came out empty)
		w.say("set %s!%s: there was nothing to write", sheet, cellName(at.c1, at.r1))
		return nil
	}
	if at.c2 > sheetMostCol || at.r2 > sheetMostRow {
		return fmt.Errorf("a sheet ends at %s: the values from %s on go further", cellName(sheetMostCol, sheetMostRow), cellName(at.c1, at.r1))
	}
	if err := w.takes(f, sheet, func(c, r int) bool { return at.has(c, r) && c-at.c1 < len(rows[r-at.r1]) }); err != nil {
		return err
	}
	st := w.state(sheet).near(at)
	var hidden, long, cut, heads []string // cells there is something to say about
	for dr, row := range rows {
		for dc, v := range row {
			if w.touched++; w.touched > xlsxMaxCells {
				return errTooManyCells
			}
			if v == "" {
				v = nil // (it clears the cell: an empty text isn't an empty cell to a formula)
			}
			c, r := at.c1+dc, at.r1+dr
			name := cellName(c, r)
			if st.under(c, r) != nil {
				if v != nil {
					hidden = append(hidden, name)
				}
				continue
			}
			if a := st.filled(c, r); a != nil {
				if v != nil {
					return a.refuses(name)
				}
				continue
			}
			if t := st.headOf(c, r); t != nil && v == nil {
				heads = append(heads, name)
				continue
			} else if t != nil {
				head, err := t.headGiven(name, v)
				if err != nil {
					return err
				}
				v = head
			}
			if err := w.empty(f, sheet, c, r); err != nil {
				return err
			}
			var err error
			switch x := v.(type) {
			case nil:
			case bool:
				err = f.SetCellBool(sheet, name, x)
			case float64:
				err = setNumber(f, sheet, name, strconv.FormatFloat(x, 'g', -1, 64))
			case json.Number:
				if longWhole(string(x)) {
					long = append(long, name)
					err = f.SetCellStr(sheet, name, string(x))
				} else {
					err = setNumber(f, sheet, name, string(x))
				}
			case string:
				if fx := formulaGiven(x); fx != "" {
					err = w.give(f, sheet, c, r, fx)
					break
				}
				if len(x) > viewMaxText && len(utf16.Encode([]rune(x))) > viewMaxText {
					cut = append(cut, name)
				}
				err = f.SetCellStr(sheet, name, filedText(strings.ReplaceAll(x, "\r\n", "\n")))
			default: // (a list, an object)
				j, _ := json.Marshal(x)
				err = f.SetCellStr(sheet, name, string(j))
			}
			if err != nil {
				return err
			}
		}
	}
	w.wrote = append(w.wrote, sheetArea{sheet, at})
	said := ""
	for _, x := range []struct {
		cells []string
		what  string
	}{
		{long, "stored as text, since Excel keeps 15 digits of a number"},
		{cut, "cut: a cell holds 32,767 characters"},
		{hidden, "not written: another cell is merged over it"},
		{heads, staysHead},
	} {
		if len(x.cells) > 0 {
			said += "; " + cellsNamed(x.cells) + " " + x.what
		}
	}
	if t := w.state(sheet).below(at); t != nil && slices.ContainsFunc(rows, func(row []any) bool { return slices.ContainsFunc(row, func(v any) bool { return v != nil && v != "" }) }) {
		said += fmt.Sprintf("; that is below the table %s (%s), which doesn't grow by itself here: what goes by its name doesn't count it", t.name, t.on.name())
	}
	w.say("set %s!%s:%s%s", sheet, cellName(at.c1, at.r1), cellName(at.c2, at.r2), said)
	return nil
}

func (a *sheetArray) refuses(cell string) error {
	at := cellName(a.c, a.r)
	return fmt.Errorf("%s is filled by the array formula in %s (%s), which would write over it: change %s, or clear %s first", cell, at, a.name(), at, a.name())
}

// cellsNamed names cells: "A1, A2, A3 and 7 more".
func cellsNamed(l []string) string {
	const most = 5
	if len(l) > most+1 {
		return fmt.Sprintf("%s and %d more", strings.Join(l[:most], ", "), len(l)-most)
	}
	return strings.Join(l, ", ")
}

var wholeNumber = regexp.MustCompile(`^-?[0-9]+$`)

// longWhole: a whole number with more digits than Excel keeps, as an order or
// a card has: those after the fifteenth would become zeros.
func longWhole(s string) bool {
	return wholeNumber.MatchString(s) && len(strings.TrimRight(strings.TrimLeft(s, "-0"), "0")) > 15
}

const mostNumber = 9.99999999999999e307 // that Excel takes

func setNumber(f *excelize.File, sheet, cell, s string) error {
	n, err := strconv.ParseFloat(s, 64)
	if err != nil || math.Abs(n) > mostNumber {
		return fmt.Errorf("%s: %s is no number Excel can hold", cell, clip(s, 40))
	}
	if n == math.Trunc(n) && math.Abs(n) < 1e15 {
		return f.SetCellInt(sheet, cell, int64(n))
	}
	return f.SetCellFloat(sheet, cell, n, -1, 64)
}

// formulaGiven is the formula a text is, without its = ("": it is a text).
func formulaGiven(s string) string {
	if !strings.HasPrefix(s, "=") {
		return ""
	}
	return strings.TrimLeft(strings.TrimSpace(s), "= \t\r\n") // (==B3, = B3)
}

// give gives a cell, which is empty, a formula.
func (w *sheetWriter) give(f *excelize.File, sheet string, c, r int, fx string) error {
	fx = w.state(sheet).ownTable(c, r, fx)
	if err := f.SetCellFormula(sheet, cellName(c, r), filedFormula(fx)); err != nil {
		return err
	}
	x := sheetCell{sheet: sheet, c: c, r: r}
	if strings.Contains(fx, "@") {
		for _, single := range oneSigns(splitFormula(fx)) {
			x.one = x.one || !single
		}
	}
	w.formulas = append(w.formulas, x)
	return nil
}

func (w *sheetWriter) formula(f *excelize.File, sheet string, op *sheetOp) error {
	fx := formulaGiven("=" + op.Formula)
	if fx == "" || op.Cell == "" {
		return fmt.Errorf("formula needs cell and formula")
	}
	at, err := parseRange(op.Cell)
	if err != nil {
		return err
	}
	c, r := at.c1, at.r1
	if c != at.c2 || r != at.r2 {
		return fmt.Errorf("formula is for one cell: set gives each of several its own")
	}
	name := cellName(c, r)
	if m := w.state(sheet).under(c, r); m != nil {
		return fmt.Errorf("%s isn't seen: %s is merged over it", name, m.name())
	}
	if err := w.takes(f, sheet, func(x, y int) bool { return x == c && y == r }); err != nil {
		return err
	}
	if a := w.state(sheet).filled(c, r); a != nil {
		return a.refuses(name)
	}
	if t := w.state(sheet).headOf(c, r); t != nil {
		_, err := t.headGiven(name, "="+fx)
		return err
	}
	if err := w.empty(f, sheet, c, r); err != nil {
		return err
	}
	if err := w.give(f, sheet, c, r, fx); err != nil {
		return err
	}
	w.wrote = append(w.wrote, sheetArea{sheet, xlsxRange{c, r, c, r}})
	w.say("formula %s!%s =%s", sheet, name, clip(fx, 300))
	return nil
}

func (w *sheetWriter) clear(f *excelize.File, sheet string, op *sheetOp) error {
	at, err := parseRange(orStr(op.Range, op.Cell))
	if err != nil {
		return err
	}
	if at.cells() > xlsxMaxCells {
		return errTooManyCells
	}
	if err := w.takes(f, sheet, at.has); err != nil {
		return err
	}
	st := w.state(sheet).near(at)
	var heads []string
	for r := at.r1; r <= at.r2; r++ {
		for c := at.c1; c <= at.c2; c++ {
			if a := st.filled(c, r); a != nil {
				return a.refuses(cellName(c, r))
			}
			if st.under(c, r) != nil {
				continue // (excelize would empty the one over it)
			}
			if st.headOf(c, r) != nil {
				heads = append(heads, cellName(c, r))
				continue
			}
			if err := w.empty(f, sheet, c, r); err != nil {
				return err
			}
		}
	}
	w.wrote = append(w.wrote, sheetArea{sheet, at})
	said := ""
	if len(heads) > 0 {
		said = "; " + cellsNamed(heads) + " " + staysHead
	}
	w.say("cleared %s%s", orStr(op.Range, op.Cell), said)
	return nil
}

const staysHead = "not cleared: it names a column of a table"

// merge makes one cell of several, which has what the first of them has.
func (w *sheetWriter) merge(f *excelize.File, sheet string, op *sheetOp) error {
	at, err := parseRange(op.Range)
	if err != nil {
		return err
	}
	if at.cells() == 1 { // (Excel takes that for damage)
		return fmt.Errorf("%s is one cell: merge needs several, like A1:D1", at.name())
	}
	// (a part of a merged cell can't be merged with others: all of it is)
	st, asked := w.state(sheet), at
	for i := 0; i < len(st.merged); i++ {
		if m := st.merged[i]; m.meets(at) && !at.covers(m) {
			at, i = at.with(m), -1
		}
	}
	if err := w.fits(at); err != nil {
		return err
	}
	if t := st.tableWith(at); t != nil {
		return fmt.Errorf("%s is part of the table %s (%s), and a table has no merged cells", at.name(), t.name, t.on.name())
	}
	rest := func(c, r int) bool { return at.has(c, r) && (c != at.c1 || r != at.r1) }
	had := st.near(at)
	var lost []string
	for r := at.r1; r <= at.r2; r++ {
		for c := at.c1; c <= at.c2; c++ {
			if !rest(c, r) || had.under(c, r) != nil {
				continue
			}
			name := cellName(c, r)
			v, _ := f.GetCellValue(sheet, name)
			if fx, _ := f.GetCellFormula(sheet, name); v != "" || fx != "" {
				lost = append(lost, name)
			}
		}
	}
	if err := w.takes(f, sheet, rest); err != nil {
		return err
	}
	for _, a := range st.arrays { // (the one in the first cell, or one from outside)
		if a.meets(at) {
			return fmt.Errorf("the array formula in %s fills %s, and a merged cell can't have a part of that: clear %s first", cellName(a.c, a.r), a.name(), a.name())
		}
	}
	if err := f.MergeCell(sheet, cellName(at.c1, at.r1), cellName(at.c2, at.r2)); err != nil {
		return err
	}
	st.merged = append(slices.DeleteFunc(st.merged, at.covers), at)
	w.wrote = append(w.wrote, sheetArea{sheet, at})
	said := ""
	if at != asked {
		said = ", since " + asked.name() + " cuts through a merged cell"
	}
	if len(lost) > 0 {
		said += "; what " + cellsNamed(lost) + " had is gone, since a merged cell has what its first one has"
	}
	w.say("merged %s%s", at.name(), said)
	return nil
}
