// sheet_spill.go — formulas that fill as many cells as they have values
// (UNIQUE, FILTER). How many that is only Excel says, where such a formula
// isn't calculated here: the cells below one, empty in the file, may have
// something in them once it is, and nothing is certain that counts on them.
// Where there is no room for all its values it shows #SPILL! and none of
// them; so one that may have no room has no value that is certain either.
package main

import (
	"context"
	"slices"
	"strings"
)

const (
	spillWork = 30_000_000 // cells of a sheet looked at for what stands in the way
	spillMost = 3_000      // such formulas on a sheet that are looked at one with the other
)

// spillRoom are the cells a formula may fill.
type spillRoom struct {
	rect
	tight bool // it may have more values than there is room for
	known bool // or has, since how many it has is known
}

// mayGrow notes these cells for the formulas of a sheet that have no result to
// believe (all: none has).
func (b *viewBook) mayGrow(ctx context.Context, data []byte, sh *viewSheet, all bool) {
	d := sh.data
	if len(d.dynamic) == 0 {
		return
	}
	w := &rangeWalk{b: b, names: (&sheetCalc{b: b, ctx: ctx, data: data, look: 1 << 30}).named(), sheet: slices.Index(b.sheets, sh)}
	left := spillWork
	var grown []int32
	for _, f := range d.dynamic {
		m := d.arrays[f]
		first := d.at(m[0], m[1])
		if _, done := d.grow[f]; done || first == nil || !all && first.kind != cellNone {
			continue
		}
		e := valueExtent{}
		if t := parseFormula(d.formulas[f-1].text); t != nil {
			w.deep = 0
			e = w.of(t, useOne)
		}
		if e.rows > 0 && e.cols > 0 && (m[0] != m[2] || m[1] != m[3] || e == oneValue) {
			continue // (it fills what the file says: that was Excel's to count)
		}
		on, other := w.room(d, f, m, e, &left)
		if d.grow == nil {
			d.grow = map[int32]spillRoom{}
		}
		d.grow[f] = spillRoom{on, other != "", e.rows > 0 && e.cols > 0}
		d.holes = append(d.holes, on)
		grown = append(grown, f)
	}
	for i, f := range grown {
		x := d.grow[f]
		for k := 0; k < i && !x.tight && len(grown) <= spillMost; k++ { // (which of two comes first is Excel's to say)
			if y := d.grow[grown[k]]; y.rect[0] <= x.rect[2] && y.rect[2] >= x.rect[0] && y.rect[1] <= x.rect[3] && y.rect[3] >= x.rect[1] {
				x.tight, y.tight, x.known, y.known = true, true, false, false
				d.grow[grown[k]] = y
			}
		}
		x.tight = x.tight || len(grown) > spillMost
		d.grow[f] = x
	}
	for _, f := range grown {
		if d.grow[f].tight {
			m := d.arrays[f]
			d.at(m[0], m[1]).tried = true // (nothing to calculate: its first value isn't what is shown)
		}
	}
}

// room is where the values of formula f may go that has e of them, and what is
// in the way of others ("": nothing is). m: the cells it fills in the file.
func (w *rangeWalk) room(d *sheetData, f int32, m rect, e valueExtent, left *int) (on rect, other string) {
	if e.cols == 0 {
		e.cols = sheetMostCol
	}
	if e.rows == 0 {
		e.rows = sheetMostRow
	}
	on = rect{m[0], m[1], m[0] + e.cols - 1, m[1] + e.rows - 1}
	if on == m {
		return on, ""
	}
	if on[2] > sheetMostCol || on[3] > sheetMostRow {
		on[2], on[3] = min(on[2], sheetMostCol), min(on[3], sheetMostRow)
		if e.cols < sheetMostCol && e.rows < sheetMostRow {
			other = "the sheet ends there"
		}
	}
	for _, t := range w.names.tables {
		if t.sheet == w.sheet && m[0] >= t.at[0] && m[0] <= t.at[2] && m[1] >= t.at[1] && m[1] <= t.at[3] {
			return m, "it stands in a table, where a formula has one value"
		}
	}
	for _, x := range d.Merges {
		if x := (xlsxRange{x[0], x[1], x[2], x[3]}); x.meets(xlsxRange{on[0], on[1], on[2], on[3]}) {
			switch other = x.name() + " is a merged cell"; {
			case x.r1 > m[3]:
				on[3] = x.r1 - 1
			case x.c1 > m[2]:
				on[2] = x.c1 - 1
			default:
				return m, other
			}
		}
	}
	// it goes no further than to the next cell with something in it
	is := func(c viewCell, r int32) bool {
		if c.v == "" && c.f == 0 || c.f == f || int(c.c) == m[0] && int(r) == m[1] || int(c.c) < on[0] || int(c.c) > on[2] {
			return false
		}
		other = orStr(other, cellName(int(c.c), int(r))+" isn't empty")
		return true
	}
	from, _ := slices.BinarySearchFunc(d.rows, int32(m[1]), func(r viewRow, n int32) int { return int(r.r - n) })
	for _, row := range d.rows[from:] {
		if int(row.r) > on[3] {
			break
		}
		if *left -= 1 + int(row.n); *left < 0 {
			return m, "there is too much on the sheet"
		}
		for _, c := range d.cellsOf(&row) {
			if int(row.r) == m[1] && int(c.c) > m[2] && is(c, row.r) {
				on[2] = int(c.c) - 1
				break
			} else if int(row.r) > m[3] && is(c, row.r) {
				on[3] = int(row.r) - 1
				return on, other
			}
		}
	}
	return on, other
}

// said is what a formula that wasn't calculated here does in Excel then. now:
// the cells it fills in the file.
func (r spillRoom) said(now rect) string {
	at := xlsxRange{r.rect[0], r.rect[1], r.rect[2], r.rect[3]}
	switch {
	case r.tight && r.rect == now:
		return "; it shows #SPILL! if it has more than one value, since the cells around it aren't empty"
	case r.tight:
		return ", and fills the cells below and beside it then, up to " + strings.TrimPrefix(at.name(), cellName(at.c1, at.r1)+":") + ": it shows #SPILL! if it has more values"
	}
	return ", and fills the cells below and beside it then"
}
