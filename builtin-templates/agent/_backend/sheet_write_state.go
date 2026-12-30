// sheet_write_state.go — what is on a sheet before an op changes its cells
// (sheet_write): the merged cells, tables and filters among them, what array
// formulas fill, and what is made ready for excelize.
package main

import (
	"math"
	"slices"
	"strconv"
	"strings"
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

// filled is the array formula that fills this cell (nil: none does).
func (st *sheetState) filled(c, r int) *sheetArray {
	for i := range st.arrays {
		if st.arrays[i].has(c, r) {
			return &st.arrays[i]
		}
	}
	return nil
}
