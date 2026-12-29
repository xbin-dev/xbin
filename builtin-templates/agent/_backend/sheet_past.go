// sheet_past.go — what lies past the cells that are kept of a sheet
// (sheet_read.go), for the model (doc_read). A grid says that there is more,
// and shows none of it. The model is asked how many rows an export has and
// what is in the last ones, so a sheet that was cut is gone through once more
// for it, to its end: every cell is looked at and let go of, but for those of
// the part that is asked for.
//
// Formulas are calculated among the cells that are kept. In a part past them a
// result is the file's, and where the file has none it is said that there is
// none here.
package main

import (
	"context"
	"errors"
	"math"
	"time"
)

const (
	pastMost = 20 * time.Second        // for all sheets of a workbook: a reading has other things to do, and somebody may wait for it (readFair)
	textLost = "(its text is missing)" // of a cell whose text is after where the shared ones break off
)

// sheetPart is some of a sheet's cells, and how far all of it goes.
type sheetPart struct {
	*sheetData
	cols, rows int    // its last column and its last row that say something
	open       string // why there may be more after them ("": there isn't)
}

// part is what sh has in the cells at, wherever they are, among others.
func (b *viewBook) part(ctx context.Context, data []byte, sh *viewSheet, at rect) sheetPart {
	d := sh.data
	cols, rows := d.filled()
	if !d.Cut {
		return sheetPart{d, cols, rows, ""}
	}
	begun := time.Now()
	in, cancel := context.WithTimeout(ctx, pastMost-b.pastTook)
	defer cancel()
	r := sheetReader{b: b, d: &sheetData{}, only: &at, shared: map[string]sharedFormula{}}
	err := b.readPast(in, data, sh, &r)
	b.pastTook += time.Since(begun)
	p := sheetPart{r.d, r.lastCol, r.lastRow, ""}
	switch {
	case errors.Is(err, errSheetBig), in.Err() != nil, r.full:
		p.open = "and there is more"
	case err != nil, r.inData:
		p.open = "where the file breaks off"
	}
	if p.open != "" && p.rows < rows { // (there was no time to come as far as the first reading did)
		return sheetPart{d, max(cols, p.cols), rows, p.open}
	}
	for _, row := range p.sheetData.rows {
		for j := row.at; j < row.at+row.n; j++ {
			c := &p.cells[j]
			if !c.wantsResult() {
				continue
			}
			if x := d.at(int(c.c), int(row.r)); x != nil && x.how == fromCalc { // (where it was kept)
				c.kind, c.v, c.how = x.kind, x.v, x.how
			}
		}
	}
	return p
}

// readPast goes through all of a sheet with r.
func (b *viewBook) readPast(ctx context.Context, data []byte, sh *viewSheet, r *sheetReader) error {
	p, err := openOOX(ctx, data)
	if err != nil {
		return err
	}
	dec, done, err := p.partXML(sh.part, math.MaxInt64)
	if err != nil {
		return err
	}
	defer done()
	err = r.read(ctx, dec)
	r.finish()
	return err
}
