// docproc_ops.go — what is asked of the process that has a document
// (docproc.go), and by whom: the agent's tools (docs.go), the viewer of
// workbooks (sheet_http.go) and of drawn documents (drawn_http.go).
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path"
	"runtime/debug"
	"slices"
	"strings"
	"time"
)

func docOpText(ctx context.Context, d *docHand, raw json.RawMessage) (any, []byte, error) {
	var args map[string]any
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil, nil, err
	}
	out, err := readDocumentHere(ctx, d.Name, d.Mime, d.data, args)
	return out, nil, err
}

// sheetMade is what sheet_write made beside the workbook itself.
type sheetMade struct {
	sheetResult
	Preview string `json:"preview"` // the snapshot the chat's line falls back on ("" none)
}

// docOpSheetWrite changes the document, or makes a new one where it is empty.
func docOpSheetWrite(ctx context.Context, d *docHand, raw json.RawMessage) (any, []byte, error) {
	var ops []sheetOp
	if err := json.Unmarshal(raw, &ops); err != nil {
		return nil, nil, err
	}
	out, res, err := writeSheet(ctx, d.data, ops)
	if err != nil {
		return nil, nil, err
	}
	made := sheetMade{sheetResult: res}
	made.Preview, _ = xlsxPreviewHTML(ctx, out, d.Name)
	return made, out, nil
}

// drawnSaid is what is said of a drawn page beside the page.
type drawnSaid struct {
	Count int  `json:"count,omitempty"` // a deck's slides
	Late  bool `json:"late,omitempty"`  // something was left out because there was no time for it: the same question again may say more
}

// docOpDrawn draws a Word document or a deck as a page. (It leaves out what
// its deadline has no time for.)
func docOpDrawn(ctx context.Context, d *docHand, _ json.RawMessage) (any, []byte, error) {
	var said drawnSaid
	var page string
	var err error
	if name := path.Base(d.Name); docKind(d.Name, d.Mime, nil) == "pptx" {
		page, said, err = pptxDrawn(ctx, d.data, name)
	} else {
		page, said, err = drawDocx(ctx, d.data, name)
	}
	if errors.Is(err, errDocTooBig) {
		err = errDrawnBig
	}
	return said, []byte(page), whyNot(ctx, d.docFile, err)
}

// whyNot is what is to be told of a file that can't be read as what its name
// says (err): that there is nothing in it; that it is damaged, where it begins
// as the package such a document is (most often it was cut off on its way
// here). A package of other things is no such document, as err says. What is
// in an .xls or a .doc may be a web page, RTF or a text (a bank's program
// writes one, a wiki's), and it is a workbook or a letter to whoever opens it
// in Office: they are told what to do, not that it is none.
func whyNot(ctx context.Context, f docFile, err error) error {
	of, is := "", "" // where such a package has its parts, and what it is
	switch err {
	case errSheetNot:
		of, is = "xl/", "an .xlsx"
	case errWdNot:
		of, is = "word/", "a .docx"
	case errDeckNot:
		of, is = "ppt/", "a .pptx"
	default:
		return err
	}
	switch {
	case len(f.data) == 0:
		return errDocEmpty
	case bytes.HasPrefix(f.data, []byte("PK")):
	case readKind(f.Name, f.Mime, nil) == "":
		return errors.New("not " + is + ": save it as one to see it here")
	default:
		return err
	}
	p, broken := openOOX(ctx, f.data)
	if broken == nil && !slices.ContainsFunc(docKeys(p.files), func(name string) bool { return strings.HasPrefix(name, of) }) {
		return err
	}
	return errDocBroken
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
	Late   bool            `json:"late,omitempty"`  // it isn't the last word: formulas are still to be calculated
	Clock  bool            `json:"clock,omitempty"` // some of it is what the clock says (TODAY)
	Sheet  int             `json:"sheet"`           // which one it is about
	Read   []int           `json:"read"`            // the sheets that are read now: a page of one costs next to nothing
	Size   int             `json:"size"`            // about what they take in memory
}

// open reads what the workbook is made of, once.
func (d *docHand) open(ctx context.Context, kind string) (err error) {
	switch {
	case d.book != nil:
	case len(d.data) == 0:
		return errDocEmpty
	case kind == "csv":
		d.book, err = openTable(ctx, d.data, d.Name)
	default:
		d.book, err = openSheets(ctx, d.data)
	}
	return whyNot(ctx, d.docFile, err)
}

func docOpSheet(ctx context.Context, d *docHand, raw json.RawMessage) (any, []byte, error) {
	var q sheetAsk
	if err := json.Unmarshal(raw, &q); err != nil {
		return nil, nil, err
	}
	if err := d.open(ctx, q.Kind); err != nil {
		return nil, nil, err
	}
	b := d.book
	if y, m, day := time.Now().Date(); b.clocked && time.Date(y, m, day, 0, 0, 0, 0, time.Local).After(b.now) {
		b.newDay()
	}
	if q.Sheet < 0 {
		q.Sheet = b.active
	}
	if q.Sheet >= len(b.sheets) {
		return nil, nil, errSheetNone
	}
	said := sheetSaid{Sheet: q.Sheet}
	sh := b.sheets[q.Sheet]
	if sh.data == nil {
		// (what the reading itself took is the tile's again, and little is
		// piled up while its pages are asked for)
		defer func() { debug.SetGCPercent(25); debug.FreeOSMemory() }()
		debug.SetGCPercent(100)
	}
	if err := b.readSheet(ctx, d.data, sh); err != nil {
		return nil, nil, whyNot(ctx, d.docFile, err)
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
	said.Size, said.Clock = b.held(q.Sheet), b.clocked
	for i, x := range b.sheets {
		if x.data != nil {
			said.Read = append(said.Read, i)
		}
	}
	said.Answer, err = json.Marshal(v)
	return said, nil, err
}
