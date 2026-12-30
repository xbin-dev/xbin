// sheet_write_marks.go — the mark that a formula which goes through ranges has
// in a file (sheet_write), and the cells it fills. Which they are is
// sheet_write_array.go's to find out.
package main

import (
	"slices"
	"strconv"
	"strings"
)

// arrayMark is a formula that is to be an array formula, and the cells it fills.
type arrayMark struct {
	on     xlsxRange
	spills bool
}

// cellsTaken are the cells that values go to, by their sheet: whose they are.
type cellsTaken map[[3]int][2]int

// take gives cells to the formula in by. Where another has one of them already
// they stay as they are: it is that one.
func (t cellsTaken) take(sheet int, on xlsxRange, by [2]int) [2]int {
	for pass := range 2 {
		for r := on.r1; r <= on.r2; r++ {
			for c := on.c1; c <= on.c2; c++ {
				at := [3]int{sheet, c, r}
				if has, ok := t[at]; ok && pass == 0 {
					return has
				} else if pass == 1 {
					t[at] = by
				}
			}
		}
	}
	return by
}

// markArrays gives those of the formulas that were written the mark they need.
// (true: the parts have changed.)
func (w *sheetWriter) markArrays(b *viewBook, p *bookParts, data []byte) (bool, error) {
	w.full = map[sheetCell]string{}
	walk := &rangeWalk{b: b, names: (&sheetCalc{b: b, ctx: w.ctx, data: data, look: 1 << 30}).named()}
	left := spillWork
	of, taken := w.outgrown(b, data), cellsTaken{}
	for i := range of {
		for at, m := range of[i] {
			taken.take(i, m.on, at)
		}
	}
	for _, x := range w.formulas {
		if x.one {
			continue
		}
		i := p.sheet(x.sheet)
		if i >= 0 {
			i = slices.IndexFunc(b.sheets, func(s *viewSheet) bool { return strings.EqualFold(s.Name, x.sheet) })
		}
		if i < 0 || b.sheets[i].Chart || b.readSheet(w.ctx, data, b.sheets[i]) != nil {
			continue
		}
		d := b.sheets[i].data
		c := d.at(x.c, x.r)
		if c == nil || c.f == 0 {
			continue
		}
		t := parseFormula(d.formulas[c.f-1].text)
		if t == nil {
			continue
		}
		e := walk.formula(t, i)
		if e == oneValue && !walk.need || e.rows >= sheetMostRow || e.cols >= sheetMostCol { // (whole columns: nobody means a million values)
			continue
		}
		if of[i] == nil {
			of[i] = map[[2]int]arrayMark{}
		}
		m := arrayMark{xlsxRange{x.c, x.r, x.c + max(e.cols, 1) - 1, x.r + max(e.rows, 1) - 1}, e != oneValue}
		if e != oneValue {
			on, other := walk.room(d, c.f, rect{x.c, x.r, x.c, x.r}, e, &left)
			fits := on[2] >= m.on.c2 && on[3] >= m.on.r2
			if fits && m.on.cells() <= viewMaxFilled {
				if o := taken.take(i, m.on, [2]int{x.c, x.r}); o != [2]int{x.c, x.r} {
					other, fits = "those of "+cellName(o[0], o[1])+" go there too", false
				}
			}
			if !fits {
				values := strconv.Itoa(m.on.cells())
				if e.rows == 0 || e.cols == 0 {
					values = "at least " + values
				}
				w.full[x] = "it has " + values + " values, for " + m.on.name() + ", and " + other + ": Excel shows #SPILL!"
			}
			if !fits || m.on.cells() > viewMaxFilled {
				m.on = xlsxRange{x.c, x.r, x.c, x.r}
			}
		}
		of[i][[2]int{x.c, x.r}] = m
	}
	any := false
	for i, m := range of {
		if m == nil {
			continue
		}
		src, err := p.read(b.sheets[i].part)
		if err != nil {
			return false, err
		}
		mark := 0
		for _, x := range m {
			if x.spills && mark == 0 {
				if mark, err = p.dynamicMark(); err != nil {
					return false, err
				}
			}
		}
		p.put(p.key(b.sheets[i].part), markArrayCells(src, m, mark))
		any = true
	}
	return any, nil
}

// outgrown are the formulas of before that fill more cells now than the file
// says: there was no room for their values, or a library wrote the first cell
// alone. (One that has a value there is Excel's, which knows how many it has.)
func (w *sheetWriter) outgrown(b *viewBook, data []byte) []map[[2]int]arrayMark {
	of := make([]map[[2]int]arrayMark, len(b.sheets))
	for i, sh := range b.sheets {
		if len(w.wrote) == 0 || sh.Chart || b.readSheet(w.ctx, data, sh) != nil {
			continue
		}
		for f, m := range sh.data.grow {
			at := sh.data.arrays[f]
			on := xlsxRange{m.rect[0], m.rect[1], m.rect[2], m.rect[3]}
			if c := sh.data.at(at[0], at[1]); !m.known || m.tight || on.cells() > viewMaxFilled || c.kind != cellNone && c.kind != cellError {
				continue
			}
			if of[i] == nil {
				of[i] = map[[2]int]arrayMark{}
			}
			of[i][[2]int{at[0], at[1]}] = arrayMark{on, true}
		}
	}
	return of
}

// markArrayCells is a sheet's text with these formulas as array formulas; mark:
// what cm says of those that fill cells by themselves (0: the workbook has no
// such mark).
func markArrayCells(src []byte, m map[[2]int]arrayMark, mark int) []byte {
	s, p := &tagScan{b: src}, &partPatch{b: src}
	var is arrayMark
	ok := false
	for s.next() && !s.ends("sheetData") {
		switch {
		case s.is("c"):
			from, to := s.attr("r")
			c, r := cellRef(string(src[from:to]))
			if is, ok = m[[2]int{c, r}]; ok && is.spills && mark > 0 {
				s.set(p, "cm", strconv.Itoa(mark))
			}
		case s.is("f") && ok:
			s.set(p, "t", "array", "ref", is.on.name())
			ok = false
		}
	}
	return p.bytes()
}

const (
	metadataType = `<metadataType name="XLDAPR" minSupportedVersion="120000" copy="1" pasteAll="1" pasteValues="1" merge="1" splitFirst="1" rowColShift="1" clearFormats="1" clearComments="1" assign="1" coerce="1" cellMeta="1"/>`
	metadataPart = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n" + `<metadata xmlns="` + ooxMain + `" xmlns:xda="http://schemas.microsoft.com/office/spreadsheetml/2017/dynamicarray"><metadataTypes count="1">` + metadataType + `</metadataTypes>` +
		`<futureMetadata name="XLDAPR" count="1"><bk><extLst><ext uri="{bdbb8cdc-fa1e-496e-a857-3c3f30c029c3}"><xda:dynamicArrayProperties fDynamic="1" fCollapsed="0"/></ext></extLst></bk></futureMetadata>` +
		`<cellMetadata count="1"><bk><rc t="1" v="0"/></bk></cellMetadata></metadata>`
)

// dynamicMark is the number cells have for a formula that fills others by
// itself; the workbook gets the part that says so where it has none. (0: it
// has one that says other things alone. The formula shows its first value.)
func (b *bookParts) dynamicMark() (int, error) {
	for _, r := range b.rels(b.main) {
		if !strings.HasSuffix(r.Type, "/sheetMetadata") || r.External {
			continue
		}
		src, err := b.read(r.Target)
		if err != nil {
			return 0, err
		}
		kind, of, n, in := 0, 0, 0, false
		for s := (&tagScan{b: src}); s.next(); {
			switch {
			case s.is("metadataType"):
				if kind++; s.value("name") == "XLDAPR" {
					of = kind
				}
			case string(s.name) == "cellMetadata":
				in = !s.closes
			case in && s.is("bk"):
				n++
			case in && s.is("rc") && s.value("t") == strconv.Itoa(of) && of > 0:
				return n, nil
			}
		}
		return 0, nil
	}
	_, err := b.add("xl/metadata.xml", "/sheetMetadata", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheetMetadata+xml", []byte(metadataPart))
	return 1, err
}
