// sheet_store.go — what formulas come to, written into the workbook they are
// in (sheet_write). excelize writes a formula without its result, and Excel
// calculates it when it opens the file; but a phone's preview, a mail
// program's, and whatever reads a file without calculating show what is
// stored: a workbook of ours had no totals there, and one that was changed
// kept the old ones.
//
// No result is stored that isn't certain (sheet_calc.go), and none that
// contradicts another. A formula whose result can't be told here keeps the
// one it has where the change doesn't reach it (sheet_write_reach.go), and
// has none where it does, or may: Excel gives it one when it opens the
// workbook, which is marked for that.
//
// Only those cells' type and value are replaced, in the text of the sheet as
// it is: everything else, of whatever program, stays byte for byte.
package main

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// finish is the workbook as bytes, with the results its formulas have after
// the ops; what they come to is in w.res.
func (w *sheetWriter) finish() ([]byte, error) {
	p, err := w.asParts()
	if err != nil {
		return nil, err
	}
	data, err := p.bytes()
	if err != nil {
		return nil, err
	}
	b, err := w.again(data)
	if err != nil {
		return nil, err
	}
	named, err := w.renameColumns(w.ctx, b, p, data)
	if err != nil {
		return nil, err
	}
	if marked, err := w.markArrays(b, p, data); err != nil {
		return nil, err
	} else if marked || named {
		if data, err = p.bytes(); err != nil {
			return nil, err
		}
		if b, err = w.again(data); err != nil {
			return nil, err
		}
	}
	if err := w.results(b, p, data); err != nil {
		return nil, err
	}
	return p.bytes()
}

// again opens the workbook as it was written.
func (w *sheetWriter) again(data []byte) (*viewBook, error) {
	b, err := openSheets(w.ctx, data)
	if err == nil && len(b.sheets) == 0 {
		err = errSheetNot
	}
	if err != nil && w.ctx.Err() != nil {
		return nil, w.ctx.Err()
	}
	if err != nil {
		return nil, fmt.Errorf("the changed workbook can't be opened again (%v), so nothing was stored", err)
	}
	return b, nil
}

// What becomes of the value a formula's cell has in the file.
const (
	fateStays byte = iota
	fatePut        // it is another now
	fateGoes       // it isn't certain any more, and what it is now can't be told here
)

// heldValue is what a file has for a formula, before it is calculated here.
type heldValue struct {
	kind byte
	v    string
}

func (h heldValue) is(c *viewCell) bool {
	if h.kind != c.kind || h.kind == cellNone {
		return false
	}
	if h.kind != cellNumber || h.v == c.v {
		return h.v == c.v
	}
	a, b := xmlFloat(h.v), xmlFloat(c.v)
	return math.Abs(a-b) <= 1e-13*max(math.Abs(a), math.Abs(b)) // (17 digits by another program, 15 here)
}

// results calculates the formulas of b, which is the workbook that p has the
// parts of, and puts what they come to into the parts.
func (w *sheetWriter) results(b *viewBook, p *bookParts, data []byte) (err error) {
	changed := len(w.wrote) > 0 || w.regrouped || w.told
	held := make([][]heldValue, len(b.sheets))
	for i, sh := range b.sheets {
		if sh.Chart {
			continue
		}
		if err := b.readSheet(w.ctx, data, sh); err != nil {
			if w.ctx.Err() != nil {
				return w.ctx.Err()
			}
			if slices.ContainsFunc(w.wrote, func(a sheetArea) bool { return strings.EqualFold(a.sheet, sh.Name) }) {
				return fmt.Errorf("sheet %s can't be read after the change (%v), so nothing was stored", sh.Name, err)
			}
			continue
		}
		d := sh.data
		if len(d.formulas) == 0 {
			continue
		}
		if changed {
			b.mayGrow(w.ctx, data, sh, true)
		}
		held[i] = make([]heldValue, len(d.cells))
		for j := range d.cells {
			if c := &d.cells[j]; c.f > 0 {
				held[i][j] = heldValue{c.kind, c.v}
				if changed && c.kind != cellNone {
					c.how = fromBefore // (to be calculated anew)
				}
			}
		}
	}
	until := time.Now().Add(xlsxCalcTime)
	for i := range b.sheets {
		if held[i] != nil {
			b.calculate(w.ctx, data, i, until)
		}
	}
	if err := w.ctx.Err(); err != nil {
		return err
	}
	fates := make([][]byte, len(b.sheets))
	for i, sh := range b.sheets {
		if held[i] == nil {
			continue
		}
		fates[i] = make([]byte, len(sh.data.cells))
		for j := range sh.data.cells {
			if c := &sh.data.cells[j]; c.f > 0 && c.how == fromCalc && !held[i][j].is(c) {
				fates[i][j] = fatePut
			}
		}
	}
	var reach *sheetReach
	if changed {
		reach = w.reach(b, p, data, fates, held)
	}
	for i, sh := range b.sheets {
		if sh.Chart || sh.data == nil {
			continue
		}
		var wrote []xlsxRange
		for _, a := range w.wrote {
			if strings.EqualFold(a.sheet, sh.Name) {
				wrote = append(wrote, a.xlsxRange)
			}
		}
		if fates[i] == nil && len(wrote) == 0 {
			continue
		}
		was, err := p.read(sh.part)
		if err != nil {
			return err
		}
		is, err := putResults(was, sh.data, fates[i], wrote, changed)
		if err != nil && len(wrote) == 0 { // (it is damaged, and was before)
			continue
		} else if err != nil {
			return fmt.Errorf("sheet %s: %v", sh.Name, err)
		}
		if len(is) != len(was) || string(is) != string(was) {
			p.put(p.key(sh.part), is)
		}
	}
	if changed || slices.ContainsFunc(w.ops, func(op sheetOp) bool { return strings.EqualFold(op.Op, "chart") }) {
		if err := p.drawnCells(w.ctx, b, data, reach); err != nil {
			return err
		}
	}
	if changed {
		if w.circles, err = p.recalculates(); err != nil {
			return err
		}
		if err := p.unlink(func(_, kind string) bool { return strings.HasSuffix(kind, calcChain) }); err != nil {
			return err
		}
		w.pivotsBehind(p, reach)
	}
	w.report(b, data)
	return nil
}

// recalculates marks the workbook to be calculated when it is opened: Excel
// does it then, whatever results are stored. circles: its formulas may read
// themselves (iterative calculation is on).
func (b *bookParts) recalculates() (circles bool, err error) {
	src, err := b.read(b.main)
	if err != nil {
		return false, err
	}
	s, p := &tagScan{b: src}, &partPatch{b: src}
	after, prefix := 0, ""
	for s.next() {
		if s.is("calcPr") {
			circles = xmlTrue(s.value("iterate"))
			s.set(p, "fullCalcOnLoad", "1")
			b.put(b.main, p.bytes())
			return circles, nil
		}
		if s.closes || s.alone {
			switch string(s.name) { // (what may stand before it)
			case "sheets", "functionGroups", "externalReferences", "definedNames":
				after, prefix = s.end, string(s.prefix)
			}
		}
	}
	if after > 0 {
		p.put(after, after, "<"+prefix+`calcPr fullCalcOnLoad="1"/>`)
		b.put(b.main, p.bytes())
	}
	return false, nil
}

var (
	cellType = regexp.MustCompile(`\st\s*=\s*("[^"]*"|'[^']*')`)
	cellMeta = regexp.MustCompile(`\s[cv]m\s*=\s*("[^"]*"|'[^']*')`)
)

var errBreaksOff = errors.New("it breaks off")

// putResults is a sheet's text with the results of its formulas in it, as d
// has them and fates says. wrote: the cells ops have changed. changed: some
// are, anywhere: a formula past what d has of the sheet has no result then.
func putResults(part []byte, d *sheetData, fates []byte, wrote []xlsxRange, changed bool) ([]byte, error) {
	s, p := &tagScan{b: part}, &partPatch{b: part}
	for s.next() && !s.is("sheetData") {
		if s.is("dimension") && len(wrote) > 0 {
			if m, ok := rangeRef(s.value("ref")); ok { // (some programs read no cell outside it)
				s.set(p, "ref", d.extent(xlsxRange{m[0], m[1], m[2], m[3]}, wrote).name())
			}
		}
	}
	if s.name == nil || s.alone {
		return part, nil
	}
	f := &arrayFill{d: d, fates: fates, prefix: string(s.prefix)}
	f.list()
	row, col := 0, 0
	for s.next() {
		switch {
		case s.ends("sheetData"):
			f.rows(p, s.at, sheetMostRow+1)
			return p.bytes(), nil
		case s.is("row"):
			n, _ := strconv.Atoi(s.value("r"))
			if n < 1 {
				n = row + 1
			}
			f.rows(p, s.at, n)
			row, col = n, 0
			if s.alone && f.waits(row) {
				p.put(s.end-2, s.end, ">")
				f.cells(p, s.end, row, sheetMostCol+1)
				p.put(s.end, s.end, "</"+f.prefix+"row>")
			}
		case s.ends("row"):
			f.cells(p, s.at, row, sheetMostCol+1)
		case s.is("c"):
			col++
			from, to := s.attr("r")
			if c, r := cellRef(string(part[from:to])); c > 0 {
				row, col = r, c
			}
			f.cells(p, s.at, row, col)
			f.here(row, col)
			ours := slices.ContainsFunc(wrote, func(w xlsxRange) bool { return w.has(col, row) })
			putResult(s, p, d, fates, col, row, ours, changed)
		}
	}
	return nil, errBreaksOff
}

// extent is on with all the cells the sheet has now, wrote among them.
func (d *sheetData) extent(on xlsxRange, wrote []xlsxRange) xlsxRange {
	for i := range d.rows {
		if row := &d.rows[i]; row.n > 0 {
			on = on.with(xlsxRange{int(d.cells[row.at].c), int(row.r), int(d.cells[row.at+row.n-1].c), int(row.r)})
		}
	}
	if d.Cut { // (which has more than is read)
		for _, w := range wrote {
			on = on.with(w)
		}
	}
	return on
}

// place is where the cell in column c of row r is among d's (-1: it has none).
func (d *sheetData) place(c, r int) int {
	row := d.row(r)
	if row == nil {
		return -1
	}
	i, ok := slices.BinarySearchFunc(d.cellsOf(row), int32(c), func(x viewCell, c int32) int { return int(x.c - c) })
	if !ok {
		return -1
	}
	return int(row.at) + i
}

// putResult does it for the cell s has just begun, and reads on to its end.
func putResult(s *tagScan, p *partPatch, d *sheetData, fates []byte, col, row int, ours, changed bool) {
	at, end, alone, prefix := s.at, s.end, s.alone, string(s.prefix)
	formula, value, valueEnd := 0, 0, 0 // where its formula ends; its value
	if !alone {
		for s.next() && !s.ends("c") {
			from := s.at
			switch {
			case s.is("f"):
				s.content()
				formula = s.end
			case s.is("v") && value == 0, s.is("is"):
				s.content()
				value, valueEnd = from, s.end
			case s.is("extLst"):
				s.content()
			}
		}
	}
	fate := fateStays
	var c *viewCell
	if j := d.place(col, row); j >= 0 {
		if c = &d.cells[j]; j < len(fates) {
			fate = fates[j]
		}
	} else if formula > 0 && changed {
		fate = fateGoes // (more than was read of the sheet)
	}
	own := p.b[at:end]
	if ours && cellMeta.Match(own) { // what stood here before had a part of its value elsewhere, or filled other cells
		if formula == 0 || !strings.Contains(string(p.b[end:formula]), "array") {
			own = cellMeta.ReplaceAll(own, nil)
		}
	}
	if fate == fateStays {
		if len(own) != end-at {
			p.put(at, end, string(own))
		}
		return
	}
	own = cellType.ReplaceAll(cellMeta.ReplaceAllFunc(own, func(m []byte) []byte {
		if m[1] == 'v' { // (of the value that goes)
			return nil
		}
		return m
	}), nil)
	open := strings.TrimSuffix(strings.TrimSuffix(string(own), ">"), "/")
	v := ""
	if fate == fatePut {
		kind, is := storedAs(*c)
		if kind != "" {
			open += ` t="` + kind + `"`
		}
		v = "<" + prefix + "v>" + xmlTextMarks.Replace(filedText(is)) + "</" + prefix + "v>"
	}
	switch {
	case alone && v == "":
		p.put(at, end, open+"/>")
	case alone:
		p.put(at, end, open+">"+v+"</"+prefix+"c>")
	default:
		p.put(at, end, open+">")
		if value == 0 {
			value = max(formula, end)
			valueEnd = value
		}
		p.put(value, valueEnd, v)
	}
}

// arrayFill puts the cells into a sheet that an array formula fills and that
// the file doesn't have: a library writes the first of them alone.
type arrayFill struct {
	d      *sheetData
	fates  []byte
	prefix string
	left   []sheetCell // those that have a result, in their order: the ones not met yet
	at     []int       // where each is among d's cells
	last   [2]int
}

func (f *arrayFill) list() {
	if len(f.d.arrays) == 0 {
		return
	}
	for _, row := range f.d.rows {
		for j := row.at; j < row.at+row.n; j++ {
			if c := &f.d.cells[j]; c.f > 0 && int(j) < len(f.fates) && f.fates[j] == fatePut {
				if m, ok := f.d.arrays[c.f]; ok && (m[0] != m[2] || m[1] != m[3]) {
					f.left, f.at = append(f.left, sheetCell{c: int(c.c), r: int(row.r)}), append(f.at, int(j))
				}
			}
		}
	}
}

func (f *arrayFill) waits(row int) bool { return len(f.left) > 0 && f.left[0].r == row }

// here: the file has this cell. (One whose cells are in no order gets none.)
func (f *arrayFill) here(r, c int) {
	if len(f.left) == 0 {
		return
	}
	if now := [2]int{r, c}; slices.Compare(now[:], f.last[:]) <= 0 {
		f.left = nil
	} else if f.last = now; len(f.left) > 0 && f.left[0].r == r && f.left[0].c == c {
		f.left, f.at = f.left[1:], f.at[1:]
	}
}

// cells writes those of a row that stand before column c.
func (f *arrayFill) cells(p *partPatch, at, row, c int) {
	for len(f.left) > 0 && f.left[0].r == row && f.left[0].c < c {
		kind, v := storedAs(f.d.cells[f.at[0]])
		if kind != "" {
			kind = ` t="` + kind + `"`
		}
		p.put(at, at, "<"+f.prefix+`c r="`+cellName(f.left[0].c, row)+`"`+kind+"><"+f.prefix+"v>"+xmlTextMarks.Replace(filedText(v))+"</"+f.prefix+"v></"+f.prefix+"c>")
		f.left, f.at = f.left[1:], f.at[1:]
	}
}

// rows writes the rows above row r that the file doesn't have.
func (f *arrayFill) rows(p *partPatch, at, r int) {
	for len(f.left) > 0 && f.left[0].r < r {
		row := f.left[0].r
		p.put(at, at, "<"+f.prefix+`row r="`+strconv.Itoa(row)+`">`)
		f.cells(p, at, row, sheetMostCol+1)
		p.put(at, at, "</"+f.prefix+"row>")
	}
}

// storedAs is a result as a file holds it: the cell's type and its value.
func storedAs(c viewCell) (kind, v string) {
	switch c.kind {
	case cellNumber, cellFigure:
		return "", c.v
	case cellBool:
		if c.v == "TRUE" {
			return "b", "1"
		}
		return "b", "0"
	case cellError:
		return "e", c.v
	}
	return "str", c.v
}

// filedText is a text as a cell has it: a character XML has no place for as
// _x0007_, and a text that looks like one with its first _ so (cellString).
func filedText(s string) string {
	if strings.Contains(s, "_x") {
		s = escapedRE.ReplaceAllString(s, "_x005F_x${1}_")
	}
	if strings.IndexFunc(s, noXML) < 0 {
		return s
	}
	var out strings.Builder
	for _, r := range s {
		if noXML(r) {
			fmt.Fprintf(&out, "_x%04X_", r)
		} else {
			out.WriteRune(r)
		}
	}
	return out.String()
}

func noXML(r rune) bool {
	return r < ' ' && r != '\t' && r != '\n' && r != '\r' || r == 0xFFFE || r == 0xFFFF
}

// An answer has a hundred results: the first of them, and those written last,
// since a summary comes at the end.
const reportedFirst, reportedLast = 30, 70

// And fifty mistakes, each once with the cells that have it.
const reportedWrong = 50

// sheetAnswer is a formula that was written, for the answer.
type sheetAnswer struct {
	sheet, c, r int
	name        string
}

// report says what the formulas that were written come to, those with a
// mistake first of all.
func (w *sheetWriter) report(b *viewBook, data []byte) {
	var cells []sheetAnswer
	seen := map[[3]int]bool{}
	for _, x := range slices.Backward(w.formulas) { // (one that was written over since is the last one's)
		i := slices.IndexFunc(b.sheets, func(s *viewSheet) bool { return strings.EqualFold(s.Name, x.sheet) })
		if i < 0 || b.sheets[i].data == nil || seen[[3]int{i, x.c, x.r}] {
			continue
		}
		seen[[3]int{i, x.c, x.r}] = true
		if c := b.sheets[i].data.at(x.c, x.r); c != nil && c.f == 0 || c == nil && !b.sheets[i].data.Cut {
			continue // (it has no formula any more)
		}
		cells = append(cells, sheetAnswer{i, x.c, x.r, x.sheet + "!" + cellName(x.c, x.r)})
	}
	slices.Reverse(cells)
	check := newFormulaCheck(w.ctx, b, data)
	check.circles = w.circles
	for x, why := range w.full {
		if i := check.sheet(x.sheet); i >= 0 {
			check.known[[3]int{i, x.c, x.r}] = why
		}
	}
	until := time.Now().Add(2 * time.Second)
	also := map[string][]string{} // by what is wrong: the first formula, and the other cells with the same
	var wrongs []string
	for k, x := range cells {
		// (one with a result is seldom wrong: ROUND(A1), which Excel doesn't take)
		is, wrong := check.comesTo(x, k < 1000 || time.Now().Before(until))
		if wrong != "" {
			is = "wrong, see above"
			if d := b.sheets[x.sheet].data; also[wrong] == nil {
				wrongs = append(wrongs, wrong)
				also[wrong] = []string{fmt.Sprintf("%s =%s: %s", x.name, clip(d.formula(*d.at(x.c, x.r)), 200), wrong)}
			} else {
				also[wrong] = append(also[wrong], x.name)
			}
		}
		if k < reportedFirst || k >= len(cells)-reportedLast {
			w.res.Results = append(w.res.Results, x.name+" → "+is)
		} else if k == reportedFirst {
			w.res.Results = append(w.res.Results, fmt.Sprintf("… %d more, which doc_read shows (sheet, range) …", len(cells)-reportedFirst-reportedLast))
		}
	}
	for i, wrong := range wrongs {
		if i == reportedWrong {
			w.res.Wrong = append(w.res.Wrong, fmt.Sprintf("… and %s", sheetCount(len(wrongs)-i, "other mistake", "other mistakes")))
			break
		}
		l := also[wrong]
		if len(l) > 1 {
			l[0] += " (also in " + cellsNamed(l[1:]) + ")"
		}
		w.res.Wrong = append(w.res.Wrong, l[0])
	}
}

const notCalculated = "not calculated here: Excel does when it opens the workbook"

// comesTo is what a formula comes to, or what is wrong with it. all: one that
// has a result is looked at too.
func (k *formulaCheck) comesTo(x sheetAnswer, all bool) (is, wrong string) {
	d := k.b.sheets[x.sheet].data
	c := d.at(x.c, x.r)
	if c == nil {
		return notCalculated, "" // (further down than the sheet is read)
	}
	if has := c.how == fromCalc && c.kind != cellNone; !has || all || c.kind == cellError {
		wrong = k.wrong(x.sheet, x.c, x.r, c)
	}
	if wrong != "" {
		return "", wrong
	}
	if c.how == fromCalc && c.kind != cellNone {
		is = clip(strings.ReplaceAll(k.b.cellSaid(*c), "\n", " "), 200)
	} else {
		is = k.why(x.sheet, c)
	}
	m := d.arrays[c.f]
	if on, grows := d.grow[c.f]; grows {
		is += on.said(m)
	} else if m[0] != m[2] || m[1] != m[3] {
		is += " (it fills " + xlsxRange{m[0], m[1], m[2], m[3]}.name() + ")"
	}
	return is, ""
}
