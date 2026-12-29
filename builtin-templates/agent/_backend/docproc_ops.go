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

func docOpText(ctx context.Context, d *docHand, raw json.RawMessage, _ []byte) (any, []byte, error) {
	var a docTextArgs
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, nil, err
	}
	docNoCalc = !a.Calc
	out, err := readDocumentHere(ctx, d.Name, d.Mime, d.data, a.Args)
	return out, nil, err
}

func docOpSheetWrite(_ context.Context, d *docHand, raw json.RawMessage, _ []byte) (any, []byte, error) {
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

func docOpSheetHTML(_ context.Context, d *docHand, raw json.RawMessage, _ []byte) (any, []byte, error) {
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
}

// sheetSaid is the answer: a page or a cell, as the route answers it.
type sheetSaid struct {
	Answer json.RawMessage `json:"answer"`
	Late   bool            `json:"late,omitempty"` // it isn't the last word: formulas are still to be calculated
	Size   int             `json:"size"`           // about what the workbook takes in memory now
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

func docOpSheet(ctx context.Context, d *docHand, raw json.RawMessage, _ []byte) (any, []byte, error) {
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
	said := sheetSaid{}
	sh := b.sheets[q.Sheet]
	if err := b.readSheet(ctx, d.data, sh); err != nil {
		return nil, nil, err
	}
	if !sh.data.calcDone {
		said.Late = !b.calculate(ctx, d.data, q.Sheet, time.Now().Add(calcBudget))
	}
	var v any
	var err error
	if q.C > 0 {
		v = b.whole(q.Sheet, q.C, q.R)
	} else {
		var p *sheetPage
		if p, err = b.page(ctx, q.Sheet, q.From); err == nil {
			p.Version, p.Late, v = q.Version, said.Late, p
		}
	}
	if err != nil {
		return nil, nil, err
	}
	said.Size = b.held(q.Sheet)
	said.Answer, err = json.Marshal(v)
	return said, nil, err
}
