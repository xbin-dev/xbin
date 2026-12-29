// docproc_ops.go — what is asked of the process that has a document
// (docproc.go), and by whom: the agent's tools (docs.go) and the viewer of
// workbooks (sheet_http.go).
package main

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

type docTextArgs struct {
	Args map[string]any `json:"args"`
	Calc bool           `json:"calc"`
}

type docSheetArgs struct {
	Ops  json.RawMessage `json:"ops,omitempty"`
	Calc bool            `json:"calc"`
}

// docTry asks op about a document; where its reader ended over it, once more
// without calculating formulas, which is what ends one.
func docTry(ctx context.Context, f docFile, op string, args func(calc bool) any, blob []byte, out any) ([]byte, error) {
	file, err := docOnce(ctx, f, op, args(true), blob, out)
	if errors.Is(err, errDocStopped) && docKind(f.Name, f.Mime, nil) == "xlsx" {
		file, err = docOnce(ctx, f, op, args(false), blob, out)
	}
	return file, err
}

func docOpText(ctx context.Context, d *docHand, raw json.RawMessage, _ []byte, _ func(any) error) (any, []byte, error) {
	var a docTextArgs
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, nil, err
	}
	docNoCalc = !a.Calc
	out, err := readDocumentHere(ctx, d.Name, d.Mime, d.data, a.Args)
	return out, nil, err
}

func docOpSheetWrite(_ context.Context, d *docHand, raw json.RawMessage, _ []byte, _ func(any) error) (any, []byte, error) {
	var a docSheetArgs
	var ops []sheetOp
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, nil, err
	}
	if err := json.Unmarshal(a.Ops, &ops); err != nil {
		return nil, nil, err
	}
	docNoCalc = !a.Calc
	out, res, err := writeSheet(d.data, ops)
	return res, out, err
}

func docOpSheetHTML(_ context.Context, d *docHand, raw json.RawMessage, _ []byte, _ func(any) error) (any, []byte, error) {
	var a docSheetArgs
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, nil, err
	}
	docNoCalc = !a.Calc
	out, err := xlsxPreviewHTML(d.data, d.Name)
	return out, nil, err
}

// --- a workbook looked at -----------------------------------------------------------

// sheetAsk is a question about a workbook to look at.
type sheetAsk struct {
	Kind    string `json:"kind"`    // xlsx, csv
	Version int    `json:"version"` // of the file, for the answer to name
	Sheet   int    `json:"sheet"`   // -1: the one it opens at
	From    int    `json:"from"`    // the first row
	C       int    `json:"c,omitempty"`
	R       int    `json:"r,omitempty"` // one cell instead
	// what was calculated for the sheet, once that was asked for
	Calculated bool        `json:"calculated,omitempty"`
	Found      []foundCell `json:"found,omitempty"`
}

// sheetSaid is the answer: a page or a cell, as the route answers it; or
// that the sheet's formulas have to be calculated first (Calc).
type sheetSaid struct {
	Answer json.RawMessage `json:"answer,omitempty"`
	Sheet  int             `json:"sheet"`
	Calc   bool            `json:"calc,omitempty"`
	Size   int             `json:"size"` // about what the workbook takes in memory now
}

// open reads what the workbook is made of, once.
func (d *docHand) open(ctx context.Context, kind string) (err error) {
	switch {
	case d.book != nil:
	case kind == "csv":
		d.book, err = openTable(ctx, d.data, d.Name)
	default:
		d.book, err = openSheets(ctx, d.data)
	}
	return err
}

func docOpSheet(ctx context.Context, d *docHand, raw json.RawMessage, _ []byte, _ func(any) error) (any, []byte, error) {
	var q sheetAsk
	if err := json.Unmarshal(raw, &q); err != nil {
		return nil, nil, err
	}
	if err := d.open(ctx, q.Kind); err != nil {
		return nil, nil, err
	}
	b := d.book
	if q.Sheet < 0 {
		q.Sheet = b.active
	}
	if q.Sheet >= len(b.sheets) {
		return nil, nil, errSheetNone
	}
	said := sheetSaid{Sheet: q.Sheet}
	sh := b.sheets[q.Sheet]
	if err := b.readSheet(ctx, d.data, sh); err != nil {
		return nil, nil, err
	}
	if !sh.data.calcDone {
		at, _ := b.wants(sh.data)
		if len(at) > 0 && b.xmlSize <= calcMaxXML && !q.Calculated {
			said.Calc = true
			return said, nil, nil
		}
		b.calculated(sh.data, q.Found)
	}
	var v any
	var err error
	if q.C > 0 {
		v = b.whole(q.Sheet, q.C, q.R)
	} else {
		var p *sheetPage
		if p, err = b.page(ctx, q.Sheet, q.From); err == nil {
			p.Version, v = q.Version, p
		}
	}
	if err != nil {
		return nil, nil, err
	}
	said.Size = b.held(q.Sheet)
	said.Answer, err = json.Marshal(v)
	return said, nil, err
}

func docOpSheetCalc(ctx context.Context, d *docHand, raw json.RawMessage, _ []byte, say func(any) error) (any, []byte, error) {
	var i int
	if err := json.Unmarshal(raw, &i); err != nil {
		return nil, nil, err
	}
	if err := d.open(ctx, "xlsx"); err != nil {
		return nil, nil, err
	}
	if i < 0 || i >= len(d.book.sheets) {
		return nil, nil, errSheetNone
	}
	if err := d.book.readSheet(ctx, d.data, d.book.sheets[i]); err != nil {
		return nil, nil, err
	}
	var some []foundCell
	last := time.Now()
	err := d.book.calcSheet(d.data, i, func(f foundCell) error {
		if some = append(some, f); len(some) < 500 && time.Since(last) < 50*time.Millisecond {
			return nil
		}
		err := say(some)
		some, last = some[:0], time.Now()
		return err
	})
	return some, nil, err
}

// sheetResults are the results sheet i of a workbook has none of, as many as
// are found in calcBudget.
func sheetResults(ctx context.Context, f docFile, i int) []foundCell {
	ctx, cancel := context.WithTimeout(ctx, calcBudget)
	defer cancel()
	select {
	case docProcs <- struct{}{}:
		defer func() { <-docProcs }()
	case <-ctx.Done():
		return nil
	}
	p, err := startDoc(ctx, f)
	if err != nil {
		return nil
	}
	defer p.close()
	var found, last []foundCell
	if _, err := p.ask(ctx, "sheetCalc", i, nil, &last, func(raw json.RawMessage) {
		var some []foundCell
		if json.Unmarshal(raw, &some) == nil {
			found = append(found, some...)
		}
	}); err != nil {
		return found // what it had until its time was up, or until it ended
	}
	return append(found, last...)
}
