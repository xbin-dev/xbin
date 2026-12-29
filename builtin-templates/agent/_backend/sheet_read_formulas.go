// sheet_read_formulas.go — a sheet's formulas as sheet_read.go meets them
// (D442): which cells have one, and what the results beside them are worth.
//
// Most cells with a formula have it themselves, or share the one of a cell
// above. An array formula, or a what-if table, stands in one cell and fills
// others: those are given it too, so that a result nobody calculated isn't
// taken for a number somebody typed.
package main

import (
	"maps"
	"slices"
	"strings"
	"unicode/utf8"
)

// believe decides what the file's result for a formula is worth. Without a
// value there is none, but for an empty text (t="str" and an empty <v>), and
// 0.0 is what Apache POI puts beside a formula nobody calculated: Excel writes
// 0. In a workbook that is to be calculated when it is opened, a 0 is what
// others put there, and anything else may be from before a change.
func (r *sheetReader) believe(c *viewCell) {
	none := c.v == "" && !(r.cellType == "str" && r.hasValue) || c.kind == cellNumber && c.v == "0.0"
	if r.b.recalc && !none {
		c.how = fromBefore
		none = c.kind == cellNumber && xmlFloat(c.v) == 0
	}
	if none {
		c.kind, c.v, c.how = cellNone, "", fromFile
	}
}

// filled gives a cell the formula that fills it from another one.
func (r *sheetReader) filled(c *viewCell) {
	r.filling = slices.DeleteFunc(r.filling, func(f int32) bool { return r.row > r.d.arrays[f][3] })
	for _, f := range r.filling {
		if m := r.d.arrays[f]; int(c.c) >= m[0] && int(c.c) <= m[2] && r.row >= m[1] {
			c.f = f
		}
	}
}

// fillArrays adds the cells an array formula fills and the file doesn't
// have: a library writes the first of them alone. Where that one has no
// result, no other has one to believe.
func (r *sheetReader) fillArrays() {
	d := r.d
	type at struct{ r, c int32 }
	more := map[at]int32{}
	for _, f := range slices.Sorted(maps.Keys(d.arrays)) { // (where two fill the same cell, always the same of them has it)
		m := d.arrays[f]
		if (m[2]-m[0]+1)*(m[3]-m[1]+1) > viewMaxFilled || len(more) > viewMaxFilled {
			d.holes = append(d.holes, m)
			continue
		}
		first := true
		none := false
		for y := m[1]; y <= m[3]; y++ {
			var cells []viewCell
			if row := d.row(y); row != nil {
				cells = d.cellsOf(row)
			}
			for x := m[0]; x <= m[2]; x++ {
				i, ok := slices.BinarySearchFunc(cells, int32(x), func(c viewCell, x int32) int { return int(c.c - x) })
				switch {
				case !ok:
					more[at{int32(y), int32(x)}] = f
				case cells[i].f == f && first:
					first, none = false, cells[i].kind == cellNone
				case cells[i].f == f && none:
					cells[i].kind, cells[i].v, cells[i].how = cellNone, "", fromFile
				}
			}
		}
	}
	if len(more) == 0 {
		return
	}
	rows := map[int32][]viewCell{}
	for p, f := range more {
		rows[p.r] = append(rows[p.r], viewCell{c: p.c, f: f, kind: cellNone})
		r.lastRow, r.lastCol = max(r.lastRow, int(p.r)), max(r.lastCol, int(p.c))
	}
	cells := make([]viewCell, 0, len(d.cells)+len(more))
	for i := range d.rows {
		row := &d.rows[i]
		all := append(rows[row.r], d.cellsOf(row)...)
		delete(rows, row.r)
		slices.SortStableFunc(all, func(a, b viewCell) int { return int(a.c - b.c) })
		row.at, row.n = int32(len(cells)), int32(len(all))
		cells = append(cells, all...)
	}
	for y, all := range rows {
		slices.SortFunc(all, func(a, b viewCell) int { return int(a.c - b.c) })
		d.rows = append(d.rows, viewRow{r: y, at: int32(len(cells)), n: int32(len(all)), h: -1})
		cells = append(cells, all...)
	}
	d.cells = cells
	slices.SortFunc(d.rows, func(a, b viewRow) int { return int(a.r - b.r) })
}

func (r *sheetReader) addFormula(c *viewCell) {
	text := strings.TrimSpace(r.formula.String())
	if len(text) > formulaMost && utf8.RuneCountInString(text) > formulaMost {
		text = string([]rune(text)[:formulaMost]) + "…" // (which has no meaning: it is shown, not calculated)
	}
	f := viewFormula{text: text}
	if r.fShared != "" {
		if text != "" && r.fRef != "" && len(r.shared) < viewMaxFormulas {
			r.shared[r.fShared] = sharedFormula{text, c.c, int32(r.row)}
		} else if m, ok := r.shared[r.fShared]; ok {
			f = viewFormula{m.text, c.c - m.c, int32(r.row) - m.r}
		}
	}
	if f.text == "" {
		if c.v != "" {
			return
		}
		f.text = "…" // (a copy of a formula the file doesn't have: what it comes to isn't known, and it is no empty cell)
	}
	m := rect{int(c.c), r.row, int(c.c), r.row} // the cells it fills
	fills := r.fKind == "array" || r.fKind == "dataTable"
	if fills {
		if all, ok := rangeRef(r.fRef); ok && all.has(int(c.c), r.row) {
			_, cols := r.b.most()
			m = rect{all[0], all[1], min(all[2], cols), all[3]}
		}
	}
	if r.only != nil {
		if r.lastRow, r.lastCol = max(r.lastRow, m[3]), max(r.lastCol, m[2]); !r.only.meets(m) {
			c.f = -1 // it has one, which isn't kept
			return
		}
	}
	r.d.formulas = append(r.d.formulas, f)
	c.f = int32(len(r.d.formulas))
	if fills {
		if r.d.arrays == nil {
			r.d.arrays = map[int32]rect{}
		}
		r.d.arrays[c.f] = m
		if r.dynamic {
			r.d.dynamic = append(r.d.dynamic, c.f)
		}
		if m[0] != m[2] || m[1] != m[3] {
			r.filling = append(r.filling, c.f)
		}
	}
}
