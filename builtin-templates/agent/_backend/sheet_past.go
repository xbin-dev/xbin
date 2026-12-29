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
	"bufio"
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
	r, err := b.readPast(in, data, sh, at)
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
	clock := sh.clock != nil && len(sh.clock.cols) > 0
	for _, row := range p.sheetData.rows {
		for j := row.at; j < row.at+row.n; j++ {
			c := &p.cells[j]
			if c.f == 0 {
				continue
			}
			if x := d.at(int(c.c), int(row.r)); x != nil && x.how != fromFile { // (where it was kept)
				c.kind, c.v, c.how = x.kind, x.v, x.how
			} else if clock && x == nil && c.how == fromFile && c.kind != cellNone { // (whether it counts on the clock isn't known)
				c.how = fromBefore
			}
		}
	}
	return p
}

// readPast goes through all of a sheet, and keeps the cells in only.
func (b *viewBook) readPast(ctx context.Context, data []byte, sh *viewSheet, only rect) (r *sheetReader, err error) {
	for _, sieved := range []bool{true, false} {
		r = &sheetReader{b: b, d: &sheetData{}, only: &only, shared: map[string]sharedFormula{}}
		if err = r.past(ctx, data, sh, sieved); err == nil && !r.full || errors.Is(err, errSheetBig) || ctx.Err() != nil {
			break
		}
		// (it stopped at something, and the sieve may have counted rows after that)
	}
	return r, err
}

func (r *sheetReader) past(ctx context.Context, data []byte, sh *viewSheet, sieved bool) error {
	p, err := openOOX(ctx, data)
	if err != nil {
		return err
	}
	x, done, err := p.partStream(sh.part, math.MaxInt64)
	if err != nil {
		return err
	}
	defer done()
	s := &rowSieve{ctx: ctx, in: x.in, only: *r.only, texts: r.b.strings}
	if sieved {
		x.in = bufio.NewReaderSize(s, 64<<10)
	}
	err = r.read(ctx, x.decoder())
	r.finish()
	r.lastRow, r.lastCol = max(r.lastRow, s.rows), max(r.lastCol, s.cols)
	return err
}
