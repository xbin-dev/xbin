// sheet_read.go — a sheet of a workbook (.xlsx) read to be looked at (D442):
// every cell as the file holds it, with the layout a person knows it by
// (widths, heights, what is hidden, merged, frozen). The workbook around it is
// sheet_open.go's.
//
// excelize, which writes workbooks for the agent (docs_xlsx.go), holds a sheet
// as a tree: a hundred thousand rows of ten take it eight seconds and 600 MB.
// This reads the sheet's XML as it is inflated, in one pass, into a flat list
// of cells: a second and 50 MB. What a cell looks like (its number format, its
// colours) is still excelize's to say, a page of rows at a time
// (sheet_look.go).
//
// Nothing here trusts the file: a sheet keeps at most viewMaxCells cells,
// viewMaxRows rows and viewMaxCols columns (what is past them is said to be
// missing: `cut`; the model is told more of it, sheet_past.go), and the read
// stops when its context does.
package main

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
)

const (
	viewMaxPart     = 256 << 20 // a sheet's XML, inflated: read as it comes, never held
	viewMaxShapes   = 200_000   // elements of a sheet's tables and drawings that are gone through
	viewMaxRows     = 800_000   // (a taller grid is more than a browser's page can be)
	viewMaxCols     = 1024
	viewMaxText     = 32_767 // what Excel lets one cell hold
	viewMaxMerges   = 5000
	viewMaxFormulas = 1 << 20
	viewMaxFilled   = 50_000 // cells one array formula may fill
)

// viewMaxCells is how many cells of a sheet are kept: 56 bytes each. (A
// variable for the test.)
var viewMaxCells = 1_500_000

// richValue is said of a cell whose value older programs don't know: a picture
// placed in it (IMAGE too), a share or a country with its data, an error that
// came after 2007. The file has #VALUE! for them there, which Excel doesn't
// show.
const richValue = "(not read here: a picture, linked data, or an error like #SPILL!)"

// The kinds a cell's value has.
const (
	cellText byte = iota
	cellNumber
	cellBool
	cellError
	cellNone   // a formula the file has no result of
	cellFigure // a number as a text file writes it
)

type viewCell struct {
	c, s, f int32 // its column (1: A), its style, its formula (an index into formulas + 1; 0: none)
	kind    byte
	how     byte   // where a formula's result is from: fromFile, fromCalc, fromBefore
	tried   bool   // its formula was calculated here, with a result or without
	hollow  bool   // a text without characters, which isn't an empty cell to every function; one that isn't the cell's value (a date kept as a text, richValue)
	v       string // as the file holds it (a shared string: its text)
}

// Where a formula's result is from.
const (
	fromFile   byte = iota
	fromCalc        // calculated here: the file has none, or none to believe
	fromBefore      // the file's, which says itself that it may be an old one; it couldn't be calculated here
)

type viewRow struct {
	r, s  int32 // which row (1-based), and the style all of it has (0: none of its own)
	at, n int32 // its cells: sheetData.cells[at : at+n]
	h     int32 // how tall it is, in pixels; 0: hidden, -1: the file doesn't say
}

// viewFormula is a cell's formula. One copied down a column is kept once,
// where it was written, and the copies as how far they are from there.
type viewFormula struct {
	text   string
	dc, dr int32
}

// span is a value for the rows, or columns, from a to b.
type span [3]int

type sheetData struct {
	cells    []viewCell
	rows     []viewRow // those that have cells or a style, by r
	formulas []viewFormula

	Rows    int    `json:"rows"`
	Cols    int    `json:"cols"`
	More    string `json:"cut,omitempty"`    // what there is more of than is read (more): rows, cols, texts
	Page    int    `json:"page"`             // how many rows one answer has
	Width   int    `json:"width"`            // of a column, in Excel's pixels (a digit is 7 wide)
	Widths  []span `json:"widths,omitempty"` // those of another width; 0: hidden
	Height  int    `json:"height"`
	Heights []span `json:"heights,omitempty"`
	Freeze  []int  `json:"freeze,omitempty"` // columns, rows that stay in sight
	NoLines bool   `json:"noLines,omitempty"`
	Head    int    `json:"head,omitempty"` // the row that says what the columns are, where others stand over it: it stays in sight once it is reached
	Merges  []rect `json:"merges,omitempty"`
	Filter  bool   `json:"filter,omitempty"` // a filter is on, and leaves rows out: they are hidden
	// what is on the sheet and isn't drawn
	Charts   int `json:"charts,omitempty"`
	Pictures int `json:"pictures,omitempty"`
	Shapes   int `json:"shapes,omitempty"`
	Comments int `json:"comments,omitempty"`

	// it has more than was read, so that no sum over it is certain; and of what
	Cut                        bool `json:"-"`
	cutRows, cutCols, cutTexts bool

	colStyles []int32 // by column (none: no column has one)
	heads     []rect  // the header rows of its tables, which have their look by the table's style alone
	noRows    bool    // rows the file doesn't mention are hidden
	filtered  bool    // a filter hides some of its rows
	lotus     bool    // its formulas are calculated by the rules of Lotus 1-2-3
	fitted    bool    // Widths and Heights are complete (sheet_fit.go)
	given     []span  // the widths the file has, before they were
	calcDone  bool    // its formulas have what results there are to have (sheet_calc.go)

	arrays    map[int32]rect      // of the formulas that fill several cells, or are array formulas: which ones they fill
	dynamic   []int32             // those of them that fill as many cells as they have values
	grow      map[int32]spillRoom // and the cells they may fill, where that isn't known (sheet_spill.go)
	holes     []rect              // cells such a formula fills that aren't in cells: there are too many
	mayFill   []rect              // cells that one may fill whose values only Excel counts (sheet_spill.go): they are no part of the sheet yet
	off       []float32           // for each cell, how far Excel's result may be from the one calculated here (nil: nowhere)
	split     map[string][]formulaPiece
	splitSize int
}

type rect [4]int // columns and rows: c1, r1, c2, r2

func (m rect) has(c, r int) bool { return m.meets(rect{c, r, c, r}) }

func (m rect) meets(o rect) bool {
	return m[0] <= o[2] && o[0] <= m[2] && m[1] <= o[3] && o[1] <= m[3]
}

// cellRef reads "AB12" into its column and row (0, 0: it is none).
func cellRef(s string) (c, r int) {
	i := 0
	for ; i < len(s) && i < 4; i++ {
		ch := s[i] &^ 0x20
		if ch < 'A' || ch > 'Z' {
			break
		}
		c = c*26 + int(ch-'A') + 1
	}
	if i == 0 || i == len(s) {
		return 0, 0
	}
	r, err := strconv.Atoi(s[i:])
	if err != nil || r < 1 || c > 16384 || r > 1<<20 {
		return 0, 0
	}
	return c, r
}

// rangeRef reads "A1:B9", or "A1", into its corners.
func rangeRef(s string) (rect, bool) {
	a, b, ok := strings.Cut(strings.ReplaceAll(s, "$", ""), ":")
	if !ok {
		b = a
	}
	c1, r1 := cellRef(a)
	c2, r2 := cellRef(b)
	if c1 == 0 || c2 == 0 {
		return rect{}, false
	}
	return rect{min(c1, c2), min(r1, r2), max(c1, c2), max(r1, r2)}, true
}

// Excel's units as pixels: a width is in digits of the standard font (7
// pixels) with 5 of padding, a height in points.
func widthPx(chars float64) int {
	return int((256*min(max(chars, 0), 255) + 18) / 256 * 7)
}
func heightPx(points float64) int { return int(min(max(points, 0), 409)*4/3 + 0.5) }

// readSheet reads a sheet's cells and layout into sh.data.
func (b *viewBook) readSheet(ctx context.Context, data []byte, sh *viewSheet) error {
	if sh.data != nil {
		return nil
	}
	p, err := openOOX(ctx, data)
	if err != nil {
		return errSheetNot
	}
	d := &sheetData{Width: 64, Height: 20}
	if sh.Chart {
		d.Charts = 1
		d.Page = 200
		sh.data = d
		return nil
	}
	dec, done, err := p.partXML(sh.part, viewMaxPart)
	if err != nil {
		return fmt.Errorf("the workbook has no %q any more", sh.Name)
	}
	defer done()
	r := sheetReader{b: b, d: d, shared: map[string]sharedFormula{}}
	if f := p.find(sh.part); f != nil && f.UncompressedSize64 > 0 {
		r.part = func() float64 { return float64(dec.InputOffset()) / float64(f.UncompressedSize64) }
	}
	if err := r.read(ctx, dec); err != nil {
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case !errors.Is(err, errSheetBig) && len(d.rows) == 0:
			return errSheetNot
		}
		d.lacks(&d.cutRows) // what was read before it broke off, said to be a part
	}
	if r.inData { // (it ended before its rows did)
		d.lacks(&d.cutRows)
	}
	r.finish()
	if n := len(d.cells); cap(d.cells) > n+n/2 { // (most sheets have fewer than there was room for)
		d.cells = append(make([]viewCell, 0, n), d.cells...)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	b.readBeside(ctx, p, sh, d)
	sh.data = d
	b.mayGrow(ctx, data, sh, b.recalc)
	sh.outdate()
	return nil
}

// read goes through the sheet's XML, to its end or until no more is kept.
func (r *sheetReader) read(ctx context.Context, dec *xml.Decoder) error {
	for n := 0; !r.full; n++ {
		if n&0xFFF == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		tk, err := dec.RawToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		switch t := tk.(type) {
		case xml.StartElement:
			r.start(t)
		case xml.EndElement:
			r.end(t)
		case xml.CharData:
			if r.into != nil {
				r.into.Write(t)
			}
		}
	}
	return nil
}

// most is the last row and the last column of a sheet that are kept: for a
// grid fewer than there can be.
func (b *viewBook) most() (row, col int) {
	if b.forModel {
		return 1 << 20, 1 << 14
	}
	return viewMaxRows, viewMaxCols
}

type sharedFormula struct {
	text string
	c, r int32
}

// sheetReader is the state of one pass over a sheet's XML.
type sheetReader struct {
	b    *viewBook
	d    *sheetData
	only *rect          // the cells that are kept, where the others are counted (sheet_past.go); nil: all
	part func() float64 // how much of the sheet has been read (nil: nobody knows)

	inData, inRow, inCell bool
	full                  bool // no more of its rows are kept, so none is read
	cols                  int  // <col>s read
	row, col              int
	rowStyle              int32
	cell                  viewCell
	cellType              string
	rich                  bool // what it shows stands elsewhere in the file
	hasValue              bool
	value, formula, text  strings.Builder
	into                  *strings.Builder // where the characters being read go (nil: nowhere)
	inReading             bool
	fShared, fRef         string
	fKind                 string // shared, array, dataTable
	dynamic               bool   // the cell's formula fills others by itself, if it is an array formula
	hasFormula            bool
	filling               []int32 // the formulas that fill cells further down, or right, too
	shared                map[string]sharedFormula
	unsorted              bool
	lastRow, lastCol      int // of the last cell with something in it
	lookRow, lookCol      int // of the last one that only looks like something
	topRow, topCol        int
	views                 int
}

func (r *sheetReader) start(t xml.StartElement) {
	switch t.Name.Local {
	case "row":
		if r.inData {
			r.startRow(t)
		}
	case "c":
		if r.inData && r.inRow {
			r.startCell(t)
		}
	case "v":
		if r.inCell && !r.hasValue { // (a second is an alternative to the first)
			r.hasValue = true
			r.into = &r.value
		}
	case "f":
		if r.inCell {
			r.hasFormula = true
			r.fShared, r.fRef, r.fKind = "", attr(t, "ref"), attr(t, "t")
			switch r.fKind {
			case "shared":
				r.fShared = attr(t, "si")
			case "dataTable": // it has no text; Excel shows it as this
				r.formula.WriteString("TABLE(" + attr(t, "r1") + "," + attr(t, "r2") + ")")
			}
			r.into = &r.formula
		}
	case "rPh":
		r.inReading = true
	case "t":
		if r.inCell && !r.inReading {
			r.into = &r.text
		}
	case "sheetData":
		r.inData = true
	case "sheetView":
		if r.views++; r.views == 1 {
			r.d.NoLines = attr(t, "showGridLines") != "" && !xmlTrue(attr(t, "showGridLines"))
			if c, row := cellRef(attr(t, "topLeftCell")); c > 0 {
				r.topCol, r.topRow = c, row
			}
		}
	case "pane":
		if r.views == 1 && strings.HasPrefix(attr(t, "state"), "frozen") {
			// (scrolled when they were frozen: what stays in sight isn't the first rows)
			c, row := 0, 0
			if r.topCol <= 1 {
				c = int(xmlFloat(attr(t, "xSplit")))
			}
			if r.topRow <= 1 {
				row = int(xmlFloat(attr(t, "ySplit")))
			}
			if c > 0 && c <= viewMaxCols || row > 0 {
				r.d.Freeze = []int{max(0, min(c, viewMaxCols)), max(0, min(row, viewMaxRows))}
			}
		}
	case "sheetFormatPr":
		if h := heightPx(xmlFloat(attr(t, "defaultRowHeight"))); h > 0 {
			r.d.Height = h
		}
		r.d.noRows = xmlTrue(attr(t, "zeroHeight"))
		if w := widthPx(xmlFloat(attr(t, "defaultColWidth"))); w > 0 {
			r.d.Width = w
		}
	case "col":
		r.startCol(t)
	case "filterColumn":
		r.d.filtered = true
	case "sheetPr":
		r.d.lotus = xmlTrue(attr(t, "transitionEvaluation"))
	case "mergeCell":
		_, cols := r.b.most()
		if m, ok := rangeRef(attr(t, "ref")); ok && len(r.d.Merges) < viewMaxMerges && (m[0] != m[2] || m[1] != m[3]) && m[0] <= cols {
			m[2] = min(m[2], cols)
			r.d.Merges = append(r.d.Merges, m)
		}
	}
}

func xmlFloat(s string) float64 {
	if !isNumber(s) {
		return 0
	}
	f, _ := strconv.ParseFloat(s, 64)
	return f
}

// isNumber: a decimal number, as a workbook writes one ("NaN", "0x1p4" and
// what else ParseFloat takes are texts).
func isNumber(s string) bool {
	if s == "" || strings.Trim(s, "0123456789+-.eE") != "" {
		return false
	}
	f, err := strconv.ParseFloat(s, 64)
	return err == nil && !math.IsInf(f, 0)
}

func (r *sheetReader) startCol(t xml.StartElement) {
	a, _ := strconv.Atoi(attr(t, "min"))
	z, _ := strconv.Atoi(attr(t, "max"))
	if a < 1 || a > viewMaxCols || z < a {
		return
	}
	if r.cols++; r.cols > 2*viewMaxCols { // (a file has one for a column at the most)
		return
	}
	z = min(z, viewMaxCols)
	w := widthPx(xmlFloat(attr(t, "width")))
	switch {
	case xmlTrue(attr(t, "hidden")), w == 0 && attr(t, "width") != "":
		r.d.Widths = append(r.d.Widths, span{a, z, 0})
	case w > 0 && (xmlTrue(attr(t, "customWidth")) || w != r.d.Width):
		r.d.Widths = append(r.d.Widths, span{a, z, w})
	}
	if s, _ := strconv.Atoi(attr(t, "style")); s > 0 {
		if r.d.colStyles == nil {
			r.d.colStyles = make([]int32, viewMaxCols+1)
		}
		for c := a; c <= z; c++ {
			r.d.colStyles[c] = int32(s)
		}
	}
}

func (r *sheetReader) startRow(t xml.StartElement) {
	n, err := strconv.Atoi(attr(t, "r"))
	if err != nil || n < 1 {
		n = r.row + 1
	}
	if n <= r.row {
		r.unsorted = true
	}
	r.row, r.col = n, 0
	if rows, _ := r.b.most(); n > rows || r.only == nil && len(r.d.cells) >= viewMaxCells {
		r.d.lacks(&r.d.cutRows)
		r.full, r.inData = true, false
		return
	}
	r.inRow, r.rowStyle = true, 0
	if s, _ := strconv.Atoi(attr(t, "s")); s > 0 && xmlTrue(attr(t, "customFormat")) && r.b.looks.shows(s) {
		r.rowStyle = int32(s)
	}
	h := -1
	if ht := attr(t, "ht"); xmlTrue(attr(t, "hidden")) {
		h = 0
	} else if ht != "" {
		h = heightPx(xmlFloat(ht))
	}
	r.d.rows = append(r.d.rows, viewRow{r: int32(n), s: r.rowStyle, at: int32(len(r.d.cells)), h: int32(h)})
}

func (r *sheetReader) startCell(t xml.StartElement) {
	c, row := cellRef(attr(t, "r"))
	if c == 0 {
		c = r.col + 1
	}
	rows, _ := r.b.most()
	if k := len(r.d.rows) - 1; row > 0 && row != r.row && r.col == 0 && k >= 0 && row <= rows {
		// (a row need not say which it is: its first cell does)
		r.unsorted = r.unsorted || k > 0 && int(r.d.rows[k-1].r) >= row
		r.row, r.d.rows[k].r = row, int32(row)
	}
	if c < r.col {
		r.unsorted = true
	}
	r.col = c
	s, _ := strconv.Atoi(attr(t, "s"))
	r.cell = viewCell{c: int32(c), s: int32(max(s, 0))}
	r.cellType, r.dynamic = attr(t, "t"), attr(t, "cm") != ""
	r.rich = r.cellType == "e" && attr(t, "vm") != ""
	r.value.Reset()
	r.formula.Reset()
	r.text.Reset()
	r.inCell, r.hasValue, r.hasFormula, r.fShared, r.fRef = true, false, false, "", ""
}

func (r *sheetReader) end(t xml.EndElement) {
	switch t.Name.Local {
	case "v", "f", "t":
		r.into = nil
	case "rPh":
		r.inReading = false
	case "c":
		if r.inCell {
			r.endCell()
		}
	case "row":
		r.inRow = false
		if k := len(r.d.rows) - 1; r.inData && k >= 0 {
			row := &r.d.rows[k]
			row.n = int32(len(r.d.cells)) - row.at
			if r.only != nil && row.n == 0 && !(int(row.r) >= r.only[1] && int(row.r) <= r.only[3]) { // (one of those asked for says whether it is hidden)
				r.d.rows = r.d.rows[:k]
			}
		}
	case "sheetData":
		r.inData = false
	}
}

// keep adds a cell. A list that is left to grow leaves its earlier selves
// behind, three times what it takes: here there is room for as many as the
// sheet has if it goes on as it began.
func (r *sheetReader) keep(c viewCell) {
	if n := len(r.d.cells); n == cap(r.d.cells) {
		room := 2 * n
		if r.part != nil {
			room = int(min(1.05*float64(n)/max(r.part(), 1e-6), 1e9))
		}
		room = max(n+1, min(max(room, n+n/4)+1024, viewMaxCells))
		r.d.cells = append(r.b.roomFor(room), r.d.cells...)
	}
	r.d.cells = append(r.d.cells, c)
}

func (r *sheetReader) endCell() {
	r.inCell, r.into = false, nil
	if len(r.d.rows) == 0 {
		return
	}
	_, cols := r.b.most()
	if past := int(r.cell.c) > cols; past || r.only == nil && len(r.d.cells) >= viewMaxCells {
		switch {
		case !r.hasValue && !r.hasFormula && r.text.Len() == 0:
		case past:
			r.d.lacks(&r.d.cutCols)
		default:
			r.d.lacks(&r.d.cutRows)
		}
		return
	}
	c := &r.cell
	v := r.value.String()
	switch r.cellType {
	case "s":
		if i, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && i >= 0 && i < len(r.b.strings) {
			c.v = r.b.strings[i]
		} else if err == nil && r.b.lost {
			if r.d.lacks(&r.d.cutTexts); r.only != nil {
				c.v = textLost
			}
		}
	case "inlineStr":
		c.v = cellString(r.text.String())
	case "str":
		c.v = cellString(v)
	case "b":
		c.kind, c.v = cellBool, "FALSE"
		if xmlTrue(strings.ToLower(strings.TrimSpace(v))) {
			c.v = "TRUE"
		} else if !r.hasValue {
			c.v = ""
		}
	case "e":
		if c.kind, c.v = cellError, strings.TrimSpace(v); r.rich {
			c.kind, c.v, c.hollow = cellText, richValue, true
		}
	case "d":
		if n, ok := isoSerial(strings.TrimSpace(v), r.b.d1904); ok && r.b.looks.isDate(int(c.s)) {
			c.kind, c.v = cellNumber, n
		} else {
			c.v, c.hollow = v, true
		}
	default:
		if c.v = strings.TrimSpace(v); isNumber(c.v) {
			c.kind = cellNumber
		} else {
			c.v = cellString(v)
		}
	}
	if r.hasFormula && len(r.d.formulas) < viewMaxFormulas {
		r.addFormula(c)
	} else if r.hasFormula {
		r.d.Cut = true // (no sum over it is certain)
	} else if len(r.filling) > 0 {
		r.filled(c)
	}
	if c.f > 0 {
		r.believe(c)
	}
	c.hollow = c.hollow || c.v == "" && c.f == 0 && (r.hasValue && (r.cellType == "s" || r.cellType == "str") || r.cellType == "inlineStr")
	// an empty cell counts where it can be seen: by its fill, its edges, or as
	// the one without them in a row or a column that has some
	switch {
	case c.v != "" || c.f != 0:
		if r.lastRow, r.lastCol = max(r.lastRow, r.row), max(r.lastCol, int(c.c)); r.only != nil && !r.only.has(int(c.c), r.row) && !(r.hasFormula && c.f > 0) {
			return
		}
	case r.only != nil:
		return
	case r.b.looks.shows(int(c.s)):
		r.lookRow, r.lookCol = max(r.lookRow, r.row), max(r.lookCol, int(c.c))
	case !c.hollow && r.rowStyle == 0 && r.b.colStyle(r.d, int(c.c)) == 0:
		return
	}
	r.keep(*c)
}

// finish puts what was read in order and says how large the sheet is.
func (r *sheetReader) finish() {
	d := r.d
	if k := len(d.rows) - 1; r.inData && k >= 0 { // (it broke off within a row)
		d.rows[k].n = int32(len(d.cells)) - d.rows[k].at
	}
	if r.unsorted {
		slices.SortStableFunc(d.rows, func(a, b viewRow) int { return int(a.r - b.r) })
		cells, rows := make([]viewCell, 0, len(d.cells)), d.rows[:0]
		for _, row := range d.rows {
			own := d.cellsOf(&row)
			if k := len(rows) - 1; k >= 0 && rows[k].r == row.r { // (the file has it in two parts)
				rows[k].n += row.n
			} else {
				row.at = int32(len(cells))
				rows = append(rows, row)
			}
			cells = append(cells, own...)
		}
		for _, row := range rows {
			slices.SortStableFunc(cells[row.at:row.at+row.n], func(a, b viewCell) int { return int(a.c - b.c) })
		}
		d.cells, d.rows = cells, rows
	}
	r.fillArrays()
	if r.only != nil {
		return // (nobody lays these out)
	}
	// a sheet formatted far past what it holds (a Google Sheets export has a
	// thousand rows) ends soon after its last value
	d.Rows = max(r.lastRow, min(r.lookRow, r.lastRow+60))
	d.Cols = max(r.lastCol, min(r.lookCol, r.lastCol+12))
	for _, m := range d.Merges {
		if m[0] <= r.lastCol && m[1] <= r.lastRow {
			d.Cols, d.Rows = max(d.Cols, m[2]), max(d.Rows, min(m[3], r.lastRow+60))
		}
	}
	d.Page = pageRows(d.Cols)
}

// pageRows: how many rows of a sheet this wide one answer has.
func pageRows(cols int) int { return min(200, max(20, 12_000/max(cols, 1))) }

// readBeside reads what lies beside a sheet: its tables' header rows, and how
// many charts, pictures, shapes and comments are on it.
func (b *viewBook) readBeside(ctx context.Context, p *ooxPkg, sh *viewSheet, d *sheetData) {
	seen := map[string]bool{} // (a file can name the same part again and again)
	left := viewMaxShapes     // elements of all of them
	for _, r := range p.rels(sh.part) {
		if r.External || seen[r.Target] {
			continue
		}
		seen[r.Target] = true
		switch {
		case strings.HasSuffix(r.Type, "/table"):
			src, _ := p.small(r.Target, 1<<20)
			_ = walkXML(ctx, src, func(w *xmlWalk, se xml.StartElement) error {
				if left--; left < 0 {
					return io.EOF
				}
				if se.Name.Local == "filterColumn" {
					d.filtered = true
				}
				if se.Name.Local != "table" || len(w.stack) > 1 {
					return nil
				}
				if m, ok := rangeRef(attr(se, "ref")); ok && attr(se, "headerRowCount") != "0" {
					d.heads = append(d.heads, rect{m[0], m[1], m[2], m[1]})
				}
				return nil
			}, nil, nil)
		case strings.HasSuffix(r.Type, "/comments"): // (a thread has one there too, for programs that know no threads)
			src, _ := p.small(r.Target, 1<<20)
			_ = walkXML(ctx, src, func(w *xmlWalk, se xml.StartElement) error {
				if left--; left < 0 {
					return io.EOF
				}
				if se.Name.Local == "comment" {
					d.Comments++
				}
				return nil
			}, nil, nil)
		case strings.HasSuffix(r.Type, "/drawing"):
			src, _ := p.small(r.Target, 1<<20)
			_ = walkXML(ctx, src, func(w *xmlWalk, se xml.StartElement) error {
				if left--; left < 0 {
					return io.EOF
				}
				if w.in("Fallback") { // (the same again, for a program that can't draw the first)
					return nil
				}
				switch se.Name.Local {
				case "graphicFrame":
					d.Charts++
				case "pic":
					d.Pictures++
				case "sp":
					d.Shapes++
				}
				return nil
			}, nil, nil)
		}
	}
}

// lacks: the sheet has more of this (cutRows, cutCols, cutTexts) than is read.
func (d *sheetData) lacks(of *bool) { *of, d.Cut = true, true }

// more is what it has more of.
func (d *sheetData) more() string {
	var of []string
	for _, x := range []struct {
		cut  bool
		what string
	}{{d.cutRows, "rows"}, {d.cutCols, "cols"}, {d.cutTexts, "texts"}} {
		if x.cut {
			of = append(of, x.what)
		}
	}
	return strings.Join(of, " ")
}

// row is the row r of the sheet (nil: nothing is in it).
func (d *sheetData) row(r int) *viewRow {
	i := sort.Search(len(d.rows), func(i int) bool { return int(d.rows[i].r) >= r })
	if i == len(d.rows) || int(d.rows[i].r) != r {
		return nil
	}
	return &d.rows[i]
}

func (d *sheetData) cellsOf(r *viewRow) []viewCell { return d.cells[r.at : r.at+r.n] }

// at is the cell in column c of row r (nil: nothing is there).
func (d *sheetData) at(c, r int) *viewCell {
	row := d.row(r)
	if row == nil {
		return nil
	}
	cells := d.cellsOf(row)
	i := sort.Search(len(cells), func(i int) bool { return int(cells[i].c) >= c })
	if i == len(cells) || int(cells[i].c) != c {
		return nil
	}
	return &cells[i]
}

// size is about what the sheet takes in memory.
func (d *sheetData) size() int {
	return len(d.cells)*cellHeld + len(d.rows)*20 + len(d.formulas)*48
}
