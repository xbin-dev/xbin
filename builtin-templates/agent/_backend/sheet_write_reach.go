// sheet_write_reach.go — how far a change goes (sheet_write). A formula whose
// result can't be told here keeps the one the file has, unless something it
// reads is another now: a cell that was written, a result that came out
// different, or another such formula that may have. What it reads is found in
// its pieces (sheet_formula.go), so also of one that is none to the
// calculator; the workbook's names are followed, and its tables. Where that
// doesn't tell (INDIRECT names its cells as it goes), it may be anything.
//
// The work has a bound. What is not known when it is spent counts as
// reached: no result is less than an old one beside new ones.
package main

import (
	"slices"
	"strings"
)

const (
	reachWork  = 60_000_000 // looks at a cell, a column or a rectangle, all in all
	reachNames = 8          // names of names of names
)

// anyCells are the functions that read cells their formula doesn't name, or
// ask how the workbook is made, or what time it is: another formula that does
// has a new result now.
var anyCells = strings.Fields("INDIRECT OFFSET CELL INFO SHEET SHEETS TABLE EVALUATE CALL REGISTER.ID TODAY NOW")

// sheetPlace is a rectangle of cells on a sheet, by its number.
type sheetPlace struct {
	sheet int
	xlsxRange
}

// sheetReach is the walk over what was changed.
type sheetReach struct {
	b      *viewBook
	names  *sheetNames
	byName map[string]int
	wrote  [][]xlsxRange     // by sheet: the cells that were written
	other  []map[int]*rowSet // by sheet and column: those whose result is another now, or may be
	moved  bool              // sheets came or went
	told   bool              // or one has another name
	short  map[string]bool   // the workbook's names that go through fewer sheets
	walk   *rangeWalk
	left   int                   // of reachWork
	named  map[string]*reachName // what a name reads
}

type reachName struct {
	at    []sheetPlace
	known bool
}

// reachWaits is a formula without a certain result, or one whose result is
// words that aren't those in the file.
type reachWaits struct {
	sheet, j, c, r int
	at             []sheetPlace
	words          *heldValue
}

// reach decides what becomes of the results that are in the file and weren't
// calculated here.
func (w *sheetWriter) reach(b *viewBook, p *bookParts, data []byte, fates [][]byte, held [][]heldValue) *sheetReach {
	r := &sheetReach{b: b, byName: map[string]int{}, wrote: make([][]xlsxRange, len(b.sheets)), other: make([]map[int]*rowSet, len(b.sheets)),
		moved: w.regrouped, told: w.told, short: w.short.names, left: reachWork, named: map[string]*reachName{}}
	r.names = (&sheetCalc{b: b, ctx: w.ctx, data: data, look: 1 << 30}).named()
	r.walk = &rangeWalk{b: b, names: r.names}
	for i, sh := range b.sheets {
		r.byName[strings.ToLower(sh.Name)] = i
		r.other[i] = map[int]*rowSet{}
	}
	for _, a := range w.wrote {
		if i, ok := r.byName[strings.ToLower(a.sheet)]; ok {
			r.wrote[i] = append(r.wrote[i], a.xlsxRange)
		}
	}
	for i, sh := range b.sheets {
		if sh.data != nil && sh.data.Cut {
			if on, ok := p.pastRead(sh); ok { // (formulas there have no result any more: putResults)
				r.wrote[i] = append(r.wrote[i], on)
			}
		}
	}
	var open []reachWaits
	for i, sh := range b.sheets {
		if held[i] == nil {
			continue
		}
		d := sh.data
		for k := range d.rows {
			row := &d.rows[k]
			for j := int(row.at); j < int(row.at+row.n); j++ {
				c := &d.cells[j]
				if c.f == 0 {
					continue
				}
				if c.how == fromCalc {
					if fates[i][j] != fatePut {
						continue
					}
					if h := &held[i][j]; h.kind == cellText && c.kind == cellText {
						f := &d.formulas[c.f-1]
						if at, known := r.reads(f.text, int(f.dc), int(f.dr), i, int(row.r), 0); known {
							open = append(open, reachWaits{i, j, int(c.c), int(row.r), at, h})
							continue
						}
					}
					r.change(i, int(c.c), int(row.r))
					continue
				}
				was := held[i][j].kind
				if was == cellNone {
					fates[i][j] = fateGoes // (one the reader doesn't believe is none to leave there)
				}
				if slices.ContainsFunc(r.wrote[i], func(w xlsxRange) bool { return w.has(int(c.c), int(row.r)) }) {
					r.grows(i, c.f)
				}
				f := &d.formulas[c.f-1]
				at, known := r.reads(f.text, int(f.dc), int(f.dr), i, int(row.r), 0)
				if m := d.grow[c.f]; m.known && m.tight && was != cellNone && was != cellError {
					known = false // (Excel shows #SPILL! there)
				}
				known = known && !slices.ContainsFunc(w.short.cells, func(a sheetArea) bool { return a.sheet == sh.Name && a.has(int(c.c), int(row.r)) })
				if !known {
					r.change(i, int(c.c), int(row.r))
					r.grows(i, c.f)
					fates[i][j] = fateGoes
					continue
				}
				open = append(open, reachWaits{i, j, int(c.c), int(row.r), at, nil})
			}
		}
	}
	r.spread(open, fates)
	for i := range fates {
		for j, f := range fates[i] {
			if c := &b.sheets[i].data.cells[j]; f == fateGoes {
				c.kind, c.v, c.how = cellNone, "", fromFile
			}
		}
	}
	return r
}

// pastRead is where the formulas of a sheet are that has more than is read of
// it (sheet_read.go).
func (b *bookParts) pastRead(sh *viewSheet) (on xlsxRange, ok bool) {
	src, err := b.read(sh.part)
	if err != nil {
		return on, false
	}
	for s := (&cellTags{tagScan: tagScan{b: src}}); s.next() && !s.ends("sheetData"); {
		if s.is("f") && sh.data.place(s.c, s.r) < 0 {
			if !ok {
				on, ok = xlsxRange{s.c, s.r, s.c, s.r}, true
			}
			on = xlsxRange{min(on.c1, s.c), min(on.r1, s.r), max(on.c2, s.c), max(on.r2, s.r)}
		}
	}
	return on, ok
}

// spread goes from one to the next, until none is reached any more; down and
// up in turns, since most read what stands above them and some what is below.
func (r *sheetReach) spread(open []reachWaits, fates [][]byte) {
	for more := true; more && r.left > 0; {
		more = false
		open = slices.DeleteFunc(open, func(x reachWaits) bool {
			if r.left <= 0 || !r.reached(x.at) {
				return false
			}
			if r.change(x.sheet, x.c, x.r); x.words == nil {
				r.grows(x.sheet, r.b.sheets[x.sheet].data.cells[x.j].f)
				fates[x.sheet][x.j] = fateGoes
			}
			more = true
			return true
		})
		slices.Reverse(open)
	}
	for _, x := range open {
		switch {
		case r.left <= 0 && x.words == nil:
			fates[x.sheet][x.j] = fateGoes
		case r.left > 0 && x.words != nil: // (nothing it reads is another: an Excel in another language says styczeń for January)
			c := &r.b.sheets[x.sheet].data.cells[x.j]
			fates[x.sheet][x.j], c.v, c.how = fateStays, x.words.v, fromBefore
		}
	}
}

// grows: the formula may fill other cells now than it did (sheet_spill.go).
func (r *sheetReach) grows(sheet int, f int32) {
	if m, ok := r.b.sheets[sheet].data.grow[f]; ok {
		if on := (xlsxRange{m.rect[0], m.rect[1], m.rect[2], m.rect[3]}); !slices.Contains(r.wrote[sheet], on) {
			r.wrote[sheet] = append(r.wrote[sheet], on)
		}
	}
}

func (r *sheetReach) change(sheet, c, row int) {
	s := r.other[sheet][c]
	if s == nil {
		s = &rowSet{}
		r.other[sheet][c] = s
	}
	s.add(row)
}

// reached: one of these cells is another now, or may be.
func (r *sheetReach) reached(at []sheetPlace) bool {
	for _, a := range at {
		r.left -= 1 + len(r.wrote[a.sheet])
		for _, w := range r.wrote[a.sheet] {
			if a.meets(w) {
				return true
			}
		}
		cols := r.other[a.sheet]
		if n := a.c2 - a.c1 + 1; n < len(cols) {
			r.left -= n
			for c := a.c1; c <= a.c2; c++ {
				if s := cols[c]; s != nil && s.any(a.r1, a.r2) {
					return true
				}
			}
			continue
		}
		r.left -= len(cols)
		for c, s := range cols {
			if c >= a.c1 && c <= a.c2 && s.any(a.r1, a.r2) {
				return true
			}
		}
	}
	return false
}

// reads are the cells a formula names that stands in a row of a sheet, dc and
// dr from where it was written. known false: it may read others.
func (r *sheetReach) reads(text string, dc, dr, sheet, row, deep int) (at []sheetPlace, known bool) {
	p := splitFormula(text)
	r.left -= len(p)
	own := ownNames(p)
	for i := 0; i < len(p); i++ {
		x := p[i]
		on := []int{sheet}
		if x.kind == ftSheet {
			first, last, ok := sheetsOf(x.s)
			a, is := r.byName[strings.ToLower(first)]
			b, too := a, true
			if last != "" {
				b, too = r.byName[strings.ToLower(last)]
			}
			if r.moved && (!ok && x.s == "#REF!" || ok && (!is || !too || last != "")) {
				return nil, false // (it may be there since, or be there no more)
			}
			on = nil
			for k := min(a, b); ok && is && too && k <= max(a, b); k++ {
				on = append(on, k)
			}
			if i++; i == len(p) {
				break
			}
			x = p[i]
		}
		switch x.kind {
		case ftCell, ftCols, ftRows:
			n := placeNode(x)
			if i+2 < len(p) && x.kind == ftCell && p[i+1].s == ":" && p[i+2].kind == ftCell {
				n = spanned(n, placeNode(p[i+2]))
				i += 2
			}
			if deep > 0 && n.fix != fixC1|fixR1|fixC2|fixR2 {
				return nil, false // (a name that moves with the cell it is used in)
			}
			m := movedBy(n, dc, dr)
			for _, k := range on {
				at = append(at, sheetPlace{k, m})
			}
		case ftTable:
			name, _, _ := strings.Cut(x.s, "[")
			t := r.names.tables[strings.ToLower(name)]
			if t == nil {
				return nil, false
			}
			at = append(at, sheetPlace{t.sheet, xlsxRange{t.at[0], t.at[1], t.at[2], t.at[3]}})
		case ftName, ftCall:
			name := strings.ToUpper(plainName(x.s))
			if own[strings.ToUpper(x.s)] || own[name] || strings.HasPrefix(x.s, "_xlpm.") {
				continue
			}
			if x.kind == ftCall && (slices.Contains(anyCells, name) || r.told && name == "FORMULATEXT") {
				return nil, false
			}
			if x.kind == ftCall && (name == "SUMIF" || name == "AVERAGEIF") && r.addsMore(text, sheet) {
				return nil, false
			}
			if x.kind == ftCall && name == "ANCHORARRAY" { // (E2#: what E2 fills. E2 itself comes next)
				m, known := r.filled(p[i+1:], sheet, dc, dr)
				if !known {
					return nil, false
				}
				at = append(at, m...)
			}
			for _, k := range on {
				m := r.name(name, k, deep+1)
				if !m.known {
					return nil, false
				}
				at = append(at, m.at...)
			}
			if t := r.names.tables[strings.ToLower(name)]; t != nil {
				at = append(at, sheetPlace{t.sheet, xlsxRange{t.at[0], t.at[1], t.at[2], t.at[3]}})
			}
		case ftError:
			if r.moved && x.s == "#REF!" { // (of a table that went with its sheet)
				return nil, false
			}
		case ftOther:
			if x.s == ":" { // from a cell to one a function finds
				return nil, false
			}
		}
	}
	return at, true
}

// addsMore: a formula has SUMIF(A1:A9,"x",B1), which adds up as many cells from
// B1 on as it looks at.
func (r *sheetReach) addsMore(text string, sheet int) bool {
	var more func(n *formulaNode) bool
	more = func(n *formulaNode) bool {
		if n.op == foCall && (n.s == "SUMIF" || n.s == "AVERAGEIF") && len(n.in) > 2 && r.walk.formula(n.in[0], sheet) != r.walk.formula(n.in[2], sheet) {
			return true
		}
		return slices.ContainsFunc(n.in, more)
	}
	t := parseFormula(text)
	return t == nil || more(t)
}

// filled are the cells that the array formula in a cell fills, given what
// follows a function that takes that cell: (Sheet1!E2).
func (r *sheetReach) filled(p []formulaPiece, sheet, dc, dr int) (at []sheetPlace, known bool) {
	if len(p) > 1 && p[1].kind == ftSheet {
		first, last, _ := sheetsOf(p[1].s)
		i, is := r.byName[strings.ToLower(first)]
		if !is || last != "" {
			return nil, false
		}
		sheet, p = i, p[1:]
	}
	d := r.b.sheets[sheet].data
	if d == nil || len(p) < 2 || p[1].kind != ftCell {
		return nil, false
	}
	m := movedBy(placeNode(p[1]), dc, dr)
	if c := d.at(m.c1, m.r1); c != nil && c.f > 0 {
		for _, on := range []rect{d.arrays[c.f], d.grow[c.f].rect} {
			if on[0] > 0 {
				at = append(at, sheetPlace{sheet, xlsxRange{on[0], on[1], on[2], on[3]}})
			}
		}
	}
	return at, true
}

// movedBy is where a reference is dc columns and dr rows from where it was
// written.
func movedBy(n *formulaNode, dc, dr int) xlsxRange {
	m := xlsxRange{int(n.c1), int(n.r1), int(n.c2), int(n.r2)}
	for _, e := range []struct {
		at  *int
		fix byte
		by  int
	}{{&m.c1, fixC1, dc}, {&m.c2, fixC2, dc}, {&m.r1, fixR1, dr}, {&m.r2, fixR2, dr}} {
		if n.fix&e.fix == 0 {
			*e.at += e.by
		}
	}
	return xlsxRange{min(m.c1, m.c2), min(m.r1, m.r2), max(m.c1, m.c2), max(m.r1, m.r2)}
}

// name is what a name of the workbook reads, or of sheet k alone. (One that
// nobody gave reads nothing.)
func (r *sheetReach) name(name string, k, deep int) *reachName {
	low := strings.ToLower(name)
	var def *definedName
	for _, d := range r.names.defs[low] {
		if d.sheet == k || d.sheet < 0 && def == nil {
			def = d
		}
	}
	if def == nil {
		return &reachName{known: true}
	}
	key := low
	if def.sheet >= 0 {
		key += "!" + r.b.sheets[def.sheet].Name
	}
	if is := r.named[key]; is != nil {
		return is
	}
	is := &reachName{} // (one that names itself isn't known)
	r.named[key] = is
	if deep <= reachNames && !r.short[low] {
		sheet := max(def.sheet, 0)
		is.at, is.known = r.reads(strings.TrimPrefix(def.text, "="), 0, 0, sheet, 0, deep)
	}
	return is
}

// rowSet is a set of rows that is asked for any between two.
type rowSet struct {
	bits []uint64 // a bit for a row
	full []uint64 // and one for each of those that isn't 0
}

func (s *rowSet) add(r int) {
	w := r >> 6
	for len(s.bits) <= w {
		s.bits = append(s.bits, make([]uint64, len(s.bits)+16)...)
	}
	for len(s.full) <= w>>6 {
		s.full = append(s.full, 0)
	}
	s.bits[w] |= 1 << (r & 63)
	s.full[w>>6] |= 1 << (w & 63)
}

func (s *rowSet) any(a, b int) bool {
	if b = min(b, len(s.bits)<<6-1); a > b {
		return false
	}
	x, y := a>>6, b>>6
	first, last := ^uint64(0)<<(a&63), ^uint64(0)>>(63-b&63)
	if x == y {
		return s.bits[x]&first&last != 0
	}
	if s.bits[x]&first != 0 || s.bits[y]&last != 0 {
		return true
	}
	for w := x + 1; w < y; {
		if k := w >> 6; k >= len(s.full) || s.full[k] == 0 {
			w = (k + 1) << 6
		} else if s.bits[w] != 0 {
			return true
		} else {
			w++
		}
	}
	return false
}
