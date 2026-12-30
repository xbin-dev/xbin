// sheet_write.go — sheet_write: a workbook changed in place, or made, by a
// list of operations (D201), which keeps everything they don't touch.
//
// Cells, looks and charts are excelize's to write (BSD-3, pure Go; its unzip
// limits bound what a hostile workbook can make it read). What it can't, or
// would lose, is done in the text of the parts (sheet_tags.go): so the
// workbook is open in one of two ways at a time, and goes from one to the
// other where the ops ask for it.
//
//	sheet_write_cells.go   set, formula, clear, merge
//	sheet_write_state.go   what is on a sheet before that
//	sheet_write_style.go   style, width, height, freeze, filter
//	sheet_write_chart.go   chart
//	sheet_write_sheets.go  add_sheet, rename_sheet, delete_sheet
//	sheet_write_delete.go  what goes with a sheet
//	sheet_write_pivots.go  pivot tables, which nothing here makes anew
//	sheet_write_links.go   what names a sheet, wherever it is
//	sheet_write_kept.go    what excelize would lose
//	sheet_write_tables.go  what a table's columns are called
//	sheet_write_array.go   which of the formulas go through whole ranges,
//	sheet_write_marks.go   and how that is marked in the file
//	sheet_store.go         what the formulas come to then, in the file and
//	                       for the answer
//	sheet_write_reach.go   which results the change reaches
//	sheet_store_charts.go  what charts and text boxes keep of the cells
//	sheet_write_check.go   what is wrong with the formulas that were written
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/xuri/excelize/v2"
)

const xlsxMaxCells = 200_000 // cells one sheet_write may touch

// sheetOp is one operation of sheet_write.
type sheetOp struct {
	Op      string          `json:"op"`
	Sheet   string          `json:"sheet"`
	Cell    string          `json:"cell"`
	Range   string          `json:"range"`
	Values  [][]any         `json:"values"`
	Value   json.RawMessage `json:"value,omitempty"`
	Formula string          `json:"formula"`
	// style
	Bold   *bool   `json:"bold"`
	Italic *bool   `json:"italic"`
	Color  string  `json:"color"`
	Fill   string  `json:"fill"`
	NumFmt string  `json:"numFmt"`
	Align  string  `json:"align"`
	Wrap   *bool   `json:"wrap"`
	Border *bool   `json:"border"`
	Size   float64 `json:"size"`
	// layout
	Cols   string  `json:"cols"`
	Rows   string  `json:"rows"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
	Name   string  `json:"name"`
	From   string  `json:"from"`
	To     string  `json:"to"`
	// chart
	Type       string        `json:"type"`
	Title      string        `json:"title"`
	Categories string        `json:"categories"`
	Series     []chartSeries `json:"series"`
}

type chartSeries struct {
	Name   string `json:"name"`
	Values string `json:"values"`
}

// UnmarshalJSON keeps the numbers of an op as they are written: an order's or
// a card's has more digits than a float64.
func (op *sheetOp) UnmarshalJSON(b []byte) error {
	type plain sheetOp
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	return d.Decode((*plain)(op))
}

// sheetResult is what sheet_write reports.
type sheetResult struct {
	Wrong   []string `json:"wrong,omitempty"` // formulas with a mistake
	Done    []string `json:"done"`            // one line per op
	Results []string `json:"results"`         // what the formulas it wrote come to
}

// words is the answer: what is wrong comes first, then what was written.
func (r *sheetResult) words(what string) string {
	var b strings.Builder
	list := func(head string, lines []string) {
		if len(lines) == 0 {
			return
		}
		b.WriteString(head + "\n")
		for _, l := range lines {
			b.WriteString("- " + l + "\n")
		}
	}
	list("WRONG, to be mended: these formulas are in the file as they are, and Excel shows an error or 0 for them, or calls the workbook damaged.", r.Wrong)
	b.WriteString(what + "\n")
	for _, l := range r.Done {
		b.WriteString("- " + l + "\n")
	}
	list("Computed:", r.Results)
	return strings.TrimSpace(b.String())
}

// sheetWriter is a workbook while the ops are done to it.
type sheetWriter struct {
	ctx   context.Context
	data  []byte         // it as it was when it was last opened (nil: a new one)
	f     *excelize.File // open in excelize,
	parts *bookParts     // or as its parts
	ops   []sheetOp
	did   excelizeDid // what they have changed of f

	cur       string                 // the sheet the op before used
	unasked   bool                   // a new workbook's one sheet has neither a name somebody gave it nor anything on it
	first     string                 // what that one was called, before it had the first name that was given to another
	states    map[string]*sheetState // the sheets of f, by their names in small letters (sheet_write_state.go)
	touched   int                    // cells set or cleared
	wrote     []sheetArea            // what this call has changed of the cells
	formulas  []sheetCell            // those it gave a formula, in their order
	full      map[sheetCell]string   // of these, what is in the way of its values (sheet_write_marks.go)
	regrouped bool                   // sheets came or went
	short     shortened              // and formulas go through fewer of them
	told      bool                   // or one has another name, which changes what some formulas come to
	circles   bool                   // the workbook's formulas may read themselves
	res       sheetResult
}

// sheetArea is a rectangle of cells on a sheet, sheetCell one of them.
type sheetArea struct {
	sheet string
	xlsxRange
}

type sheetCell struct {
	sheet string
	c, r  int
	one   bool // its formula says itself that it takes one value of several (@)
}

// writeSheet applies ops to the workbook (nil data: a new one) and returns
// its bytes.
func writeSheet(ctx context.Context, data []byte, ops []sheetOp) (out []byte, res sheetResult, err error) {
	w := &sheetWriter{ctx: ctx, data: data, ops: ops}
	defer func() {
		if r := recover(); r != nil {
			out, err = nil, fmt.Errorf("the change failed inside the spreadsheet library: %v", r)
		}
		if w.f != nil {
			w.f.Close()
		}
	}()
	if err := w.open(); err != nil {
		return nil, res, err
	}
	for i := range ops {
		if err := ctx.Err(); err != nil {
			return nil, w.res, err
		}
		if err := w.do(&ops[i]); err != nil {
			return nil, w.res, fmt.Errorf("op %d (%s): %v", i+1, ops[i].Op, err)
		}
	}
	if out, err = w.finish(); err != nil {
		return nil, w.res, err
	}
	return out, w.res, nil
}

func (w *sheetWriter) open() (err error) {
	if w.data == nil {
		w.f, w.unasked = excelize.NewFile(), true
		w.cur = w.f.GetSheetName(0)
		return nil
	}
	if e := notSheets(w.data); errors.Is(e, errSheetLocked) || errors.Is(e, errSheetOld) {
		return e
	}
	if w.parts, err = openParts(w.ctx, w.data); errors.Is(err, errSheetStrict) {
		return err
	} else if err != nil {
		return fmt.Errorf("the workbook doesn't open: %w", err)
	}
	size := uint64(0)
	for _, f := range w.parts.p.files {
		size += min(f.UncompressedSize64, 1<<40)
	}
	switch {
	case size > docMaxUnzipped:
		return fmt.Errorf("the workbook is too large to be changed here: %d MB of content, and %d MB is the most", size>>20, docMaxUnzipped>>20)
	case len(w.parts.sheets) == 0:
		return errSheetNot
	}
	w.cur = w.parts.sheets[w.parts.opens].name
	return nil
}

// excel is the workbook in excelize. On the way there the parts are made
// ready for it (prepare).
func (w *sheetWriter) excel() (*excelize.File, error) {
	if w.f != nil {
		return w.f, nil
	}
	w.states = map[string]*sheetState{}
	for _, s := range w.parts.sheets {
		if !s.cells || !w.names(s.name) {
			continue
		}
		st, err := w.parts.prepare(s.part, w.targets())
		if err != nil {
			return nil, err
		}
		w.states[strings.ToLower(s.name)] = st
	}
	if slices.ContainsFunc(w.ops, func(op sheetOp) bool { return strings.EqualFold(op.Op, "style") }) {
		if err := w.parts.haveStyles(); err != nil {
			return nil, err
		}
	}
	data, err := w.parts.bytes()
	if err != nil {
		return nil, err
	}
	w.data, w.parts = data, nil // (they are as large as the sheets are)
	w.f, err = openXlsx(data)
	return w.f, err
}

// names: an op may mean this sheet.
func (w *sheetWriter) names(sheet string) bool {
	return strings.EqualFold(sheet, w.cur) || slices.ContainsFunc(w.ops, func(op sheetOp) bool {
		return strings.EqualFold(sheet, op.Sheet) || strings.EqualFold(sheet, op.Name) || strings.EqualFold(sheet, op.To)
	})
}

// asParts is the workbook as its parts, with what excelize was told so far.
func (w *sheetWriter) asParts() (*bookParts, error) {
	if w.f == nil {
		return w.parts, nil
	}
	buf, err := w.f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	was, did := w.data, w.did
	w.f.Close()
	w.f, w.parts, w.states, w.data, w.did = nil, nil, nil, buf.Bytes(), excelizeDid{}
	if w.parts, err = openParts(w.ctx, w.data); err == nil && was != nil {
		err = w.parts.keep(w.ctx, was, &did)
	}
	return w.parts, err
}

// sheets are the names of the workbook's sheets as they are now.
func (w *sheetWriter) sheets() []string {
	if w.f != nil {
		return w.f.GetSheetList()
	}
	return w.parts.names()
}

// named is a sheet's own name for one in another case ("": there is none).
func (w *sheetWriter) named(name string) string {
	for _, s := range w.sheets() {
		if strings.EqualFold(s, name) {
			return s
		}
	}
	return ""
}

func (w *sheetWriter) say(format string, args ...any) {
	w.res.Done = append(w.res.Done, fmt.Sprintf(format, args...))
}

// cellOps are the ops about what is on one sheet.
var cellOps = map[string]func(w *sheetWriter, f *excelize.File, sheet string, op *sheetOp) error{
	"set": (*sheetWriter).set, "formula": (*sheetWriter).formula, "clear": (*sheetWriter).clear, "merge": (*sheetWriter).merge,
	"style": (*sheetWriter).style, "width": (*sheetWriter).width, "height": (*sheetWriter).height, "freeze": (*sheetWriter).freeze, "filter": (*sheetWriter).filter,
	"chart": (*sheetWriter).chart,
}

func (w *sheetWriter) do(op *sheetOp) error {
	kind := strings.ToLower(op.Op)
	switch kind {
	case "add_sheet":
		return w.addSheet(op)
	case "rename_sheet":
		return w.renameSheet(op)
	case "delete_sheet":
		return w.deleteSheet(op)
	}
	do := cellOps[kind]
	if do == nil {
		return fmt.Errorf("unknown op (set, formula, style, width, height, freeze, merge, clear, filter, add_sheet, rename_sheet, delete_sheet, chart)")
	}
	if op.Sheet != "" {
		if have := w.named(op.Sheet); have != "" {
			w.cur, w.unasked = have, false
		} else if named, err := w.newSheet(op.Sheet); err != nil {
			return err
		} else if !named {
			w.say("added sheet %s", op.Sheet)
		}
	}
	if kind == "set" || kind == "formula" {
		w.unasked = false
	}
	f, err := w.excel()
	if err != nil {
		return err
	}
	if err := do(w, f, w.cur, op); err != nil {
		return err
	}
	w.did.done(kind, w.cur)
	return nil
}
