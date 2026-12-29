// sheet_read.go — a workbook (.xlsx) read to be looked at (D442): its sheets,
// and of one of them every cell as the file holds it, with the layout a
// person knows it by (widths, heights, what is hidden, merged, frozen).
//
// The agent's own tools read a workbook through excelize (docs_xlsx.go),
// which holds a sheet as a tree: a hundred thousand rows of ten take it eight
// seconds and 600 MB. This reads the sheet's XML as it is inflated, in one
// pass, into a flat list of cells: a second and 50 MB. What a cell looks like
// (its number format, its colours) is still excelize's to say, a page of rows
// at a time (sheet_look.go).
//
// Nothing here trusts the file: a part is counted while it is inflated, a
// sheet keeps at most viewMaxCells cells, viewMaxRows rows and viewMaxCols
// columns (what is past them is said to be missing: `cut`), and the read
// stops when its context does.
package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	viewMaxPart     = 256 << 20 // a sheet's XML, inflated: read as it comes, never held
	viewMaxStrings  = 64 << 20  // the shared strings' XML
	viewMaxCells    = 1_500_000
	viewMaxRows     = 800_000 // (a taller grid is more than a browser's page can be)
	viewMaxCols     = 1024
	viewMaxText     = 32_767 // what Excel lets one cell hold
	viewMaxMerges   = 5000
	viewMaxFormulas = 1 << 20
	viewMaxNames    = 10_000
	viewMaxFilled   = 50_000 // cells one array formula may fill
)

var (
	errSheetLocked = errors.New("protected by a password")
	errSheetOld    = errors.New("an older .xls workbook: save it as .xlsx to see it here")
	errSheetNot    = errors.New("not an Excel workbook")
	errSheetBig    = errors.New("too large to show")
)

// viewBook is a workbook opened to be looked at. Its methods are not for
// several goroutines at once (sheet_http.go holds its lock).
type viewBook struct {
	calcTook time.Duration // what its calculations took together (sheet_calc.go)
	sheets   []*viewSheet
	active   int
	d1904    bool     // its dates count from 1904
	recalc   bool     // the results it holds for its formulas are not to be believed
	asShown  bool     // it calculates with its numbers as they are shown, rounded
	strings  []string // the shared strings
	textSize int      // what they take together
	xmlSize  uint64   // what the sheets' parts say they are inflated: how much a calculation has to load
	looks    *sheetLooks

	names []definedName
	calc  *sheetCalc // the calculation that isn't done yet (sheet_calc.go)
	now   time.Time  // what NOW() is: the same for all of its formulas
}

// definedName is a name the workbook gives to cells, a value or a formula.
type definedName struct {
	name, text string
	sheet      int // the only one it is known on (-1: all)
}

type viewSheet struct {
	Name   string `json:"name"`
	Hidden bool   `json:"hidden,omitempty"`
	Chart  bool   `json:"chart,omitempty"` // a chart alone, no cells
	part   string
	data   *sheetData // nil until it is read
}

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
	hollow  bool   // a text without characters, which isn't an empty cell to every function; a date kept as a text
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
	Cut     bool   `json:"cut,omitempty"`    // it has more than was read
	Page    int    `json:"page"`             // how many rows one answer has
	Width   int    `json:"width"`            // of a column, in Excel's pixels (a digit is 7 wide)
	Widths  []span `json:"widths,omitempty"` // those of another width; 0: hidden
	Height  int    `json:"height"`
	Heights []span `json:"heights,omitempty"`
	Freeze  []int  `json:"freeze,omitempty"` // columns, rows that stay in sight
	NoLines bool   `json:"noLines,omitempty"`
	Merges  []rect `json:"merges,omitempty"`
	// what is on the sheet and isn't drawn
	Charts   int `json:"charts,omitempty"`
	Pictures int `json:"pictures,omitempty"`
	Shapes   int `json:"shapes,omitempty"`

	colStyles []span
	heads     []rect // the header rows of its tables, which have their look by the table's style alone
	noRows    bool   // rows the file doesn't mention are hidden
	filtered  bool   // a filter hides some of its rows
	lotus     bool   // its formulas are calculated by the rules of Lotus 1-2-3
	fitted    bool   // Widths and Heights are complete (sheet_look.go fit)
	given     []span // the widths the file has, before they were
	calcDone  bool   // its formulas have what results there are to have (sheet_calc.go)

	arrays    map[int32]rect // of the formulas that fill several cells, or are array formulas: which ones they fill
	holes     []rect         // cells such a formula fills that aren't in cells: there are too many
	off       []float32      // for each cell, how far Excel's result may be from the one calculated here (nil: nowhere)
	split     map[string][]formulaPiece
	splitSize int
}

type rect [4]int // columns and rows: c1, r1, c2, r2

// openSheets reads what a workbook is made of: its sheets by name, its
// shared strings and its styles. The cells are readSheet's. (All of it runs in
// a process of its own: docproc.go.)
func openSheets(ctx context.Context, data []byte) (*viewBook, error) {
	if !bytes.HasPrefix(data, []byte("PK")) {
		return nil, notSheets(data)
	}
	p, err := openOOX(ctx, data)
	if errors.Is(err, errDocTooBig) {
		return nil, errSheetBig
	}
	if err != nil {
		return nil, errSheetNot
	}
	main := "xl/workbook.xml"
	for _, r := range p.rels("") {
		if strings.HasSuffix(r.Type, "/officeDocument") && !r.External {
			main = r.Target
		}
	}
	src, err := p.read(main)
	if err != nil {
		if errors.Is(err, errDocTooBig) {
			return nil, errSheetBig
		}
		return nil, errSheetNot
	}
	rels := p.rels(main)
	b := &viewBook{}
	var order []int // for each sheet the workbook counts, which one it is here (-1: left out)
	var name *definedName
	err = walkXML(ctx, xmlText(src), func(w *xmlWalk, se xml.StartElement) error {
		switch se.Name.Local {
		case "definedName":
			if name = nil; len(b.names) < viewMaxNames {
				b.names = append(b.names, definedName{name: attr(se, "name"), sheet: -1})
				name = &b.names[len(b.names)-1]
				if s := attr(se, "localSheetId"); s != "" {
					if n, err := strconv.Atoi(s); err != nil || n < 0 || n >= len(order) || order[n] < 0 {
						name.name = "" // (of a sheet that isn't shown)
					} else {
						name.sheet = order[n]
					}
				}
			}
		case "workbookPr":
			b.d1904 = xmlTrue(attr(se, "date1904"))
		case "calcPr":
			b.recalc = xmlTrue(attr(se, "fullCalcOnLoad"))
			b.asShown = attr(se, "fullPrecision") != "" && !xmlTrue(attr(se, "fullPrecision"))
		case "workbookView":
			b.active, _ = strconv.Atoi(attr(se, "activeTab"))
		case "sheet":
			if !w.in("sheets") {
				return nil
			}
			order = append(order, -1)
			r, ok := rels[relID(se)]
			if !ok || r.External {
				return nil
			}
			state := attr(se, "state")
			sh := &viewSheet{Name: attr(se, "name"), Hidden: state == "hidden" || state == "veryHidden", part: r.Target}
			switch {
			case strings.HasSuffix(r.Type, "/worksheet"):
				if f := p.find(r.Target); f != nil {
					b.xmlSize += f.UncompressedSize64
				}
			case strings.HasSuffix(r.Type, "/chartsheet"):
				sh.Chart = true
			default: // a macro sheet, a dialog
				return nil
			}
			order[len(order)-1] = len(b.sheets)
			b.sheets = append(b.sheets, sh)
		}
		return nil
	}, nil, func(w *xmlWalk, t []byte) error {
		if name != nil && len(w.stack) > 0 && w.stack[len(w.stack)-1] == "definedName" && len(name.text)+len(t) <= formulaMost {
			name.text += string(t)
		}
		return nil
	})
	if err != nil || len(b.sheets) == 0 {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errSheetNot
	}
	if b.active < 0 || b.active >= len(b.sheets) || b.sheets[b.active].Hidden || b.sheets[b.active].Chart {
		b.active = max(0, slices.IndexFunc(b.sheets, func(s *viewSheet) bool { return !s.Hidden && !s.Chart }))
	}
	var styles, theme []byte
	for _, r := range rels {
		switch {
		case r.External:
		case strings.HasSuffix(r.Type, "/sharedStrings"):
			if err := b.readStrings(ctx, p, r.Target); err != nil {
				return nil, err
			}
		case strings.HasSuffix(r.Type, "/styles"):
			styles, _ = p.read(r.Target)
		case strings.HasSuffix(r.Type, "/theme"):
			theme, _ = p.read(r.Target)
		}
	}
	b.looks = newSheetLooks(xmlText(styles), xmlText(theme), b.d1904)
	return b, nil
}

// notSheets says what bytes that are no zip package are.
func notSheets(data []byte) error {
	if !bytes.HasPrefix(data, []byte{0xD0, 0xCF, 0x11, 0xE0}) {
		return errSheetNot
	}
	// the older container: an encrypted .xlsx is kept in one, and so is an .xls
	if bytes.Contains(data, utf16le("EncryptedPackage")) {
		return errSheetLocked
	}
	if bytes.Contains(data, utf16le("Workbook")) || bytes.Contains(data, utf16le("Book")) {
		return errSheetOld
	}
	return errSheetNot
}

func utf16le(s string) []byte {
	var out []byte
	for _, u := range utf16.Encode([]rune(s)) {
		out = binary.LittleEndian.AppendUint16(out, u)
	}
	return out
}

// xmlText is a part's XML as UTF-8 (a few programs write UTF-16).
func xmlText(b []byte) []byte {
	b = bytes.TrimPrefix(b, []byte("\xEF\xBB\xBF"))
	var order binary.ByteOrder
	switch {
	case bytes.HasPrefix(b, []byte{0xFF, 0xFE}):
		order = binary.LittleEndian
	case bytes.HasPrefix(b, []byte{0xFE, 0xFF}):
		order = binary.BigEndian
	default:
		return b
	}
	u := make([]uint16, 0, len(b)/2)
	for i := 2; i+1 < len(b); i += 2 {
		u = append(u, order.Uint16(b[i:]))
	}
	out := []byte(string(utf16.Decode(u)))
	if i := bytes.Index(out, []byte("?>")); i > 0 && bytes.HasPrefix(out, []byte("<?xml")) {
		out = out[i+2:] // (its declaration names the encoding it no longer has)
	}
	return out
}

// partXML opens a part to be read as it is inflated, at most limit bytes.
func (p *ooxPkg) partXML(name string, limit int64) (*xml.Decoder, func(), error) {
	f := p.find(name)
	if f == nil {
		return nil, nil, fmt.Errorf("the workbook has no %s", name)
	}
	rc, err := f.Open()
	if err != nil {
		return nil, nil, err
	}
	in := &boundReader{r: rc, left: limit}
	var src io.Reader = in
	var bom [3]byte
	n, _ := io.ReadFull(in, bom[:])
	if n >= 2 && (bom[0] == 0xFF && bom[1] == 0xFE || bom[0] == 0xFE && bom[1] == 0xFF) {
		in.left = min(in.left, docMaxPart) // (held whole to be turned into UTF-8)
		rest, err := io.ReadAll(in)
		if err != nil {
			rc.Close()
			return nil, nil, err
		}
		src = bytes.NewReader(xmlText(append(bom[:n:n], rest...)))
	} else if n > 0 && string(bom[:n]) != "\xEF\xBB\xBF" {
		src = io.MultiReader(bytes.NewReader(bom[:n]), in)
	}
	d := xml.NewDecoder(src)
	d.Strict = false
	d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	return d, func() { rc.Close() }, nil
}

// boundReader stops a read that inflates past its limit.
type boundReader struct {
	r    io.Reader
	left int64
}

func (b *boundReader) Read(p []byte) (int, error) {
	if b.left <= 0 {
		return 0, errSheetBig
	}
	if int64(len(p)) > b.left {
		p = p[:b.left]
	}
	n, err := b.r.Read(p)
	b.left -= int64(n)
	return n, err
}

func xmlTrue(s string) bool { return s == "1" || s == "true" || s == "on" }

// _x000D_ is how a workbook writes a character XML can't hold, and _x005F_
// the underscore of a text that looks like one.
var escapedRE = regexp.MustCompile(`_x([0-9A-Fa-f]{4})_`)

func cellString(s string) string {
	if strings.Contains(s, "_x") {
		s = escapedRE.ReplaceAllStringFunc(s, func(m string) string {
			n, _ := strconv.ParseUint(m[2:6], 16, 32)
			return string(rune(n)) // (one that nobody sees is counted by LEN: sheet_look.go leaves it out)
		})
	}
	if len(s) > 4*viewMaxText {
		s = clip(s, 4*viewMaxText)
	}
	return s
}

// readStrings reads the texts the sheets share: each the runs of one entry,
// without the reading a Japanese text may carry (rPh).
func (b *viewBook) readStrings(ctx context.Context, p *ooxPkg, name string) error {
	d, done, err := p.partXML(name, viewMaxStrings)
	if err != nil {
		return nil // named and not there: the cells say what they hold
	}
	defer done()
	var text strings.Builder
	var inText, inReading bool
	for n := 0; ; n++ {
		if n&0xFFF == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		tk, err := d.RawToken()
		if err != nil {
			if errors.Is(err, errSheetBig) {
				return err
			}
			return nil // (its end, or a break: what came before it)
		}
		switch t := tk.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "si":
				text.Reset()
			case "rPh":
				inReading = true
			case "t":
				inText = !inReading
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "si":
				s := cellString(text.String())
				b.strings = append(b.strings, s)
				b.textSize += len(s) + 16
			case "rPh":
				inReading = false
			case "t":
				inText = false
			}
		case xml.CharData:
			if inText {
				text.Write(t)
			}
		}
	}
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
	for n := 0; !r.full; n++ {
		if n&0xFFF == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		tk, err := dec.RawToken()
		if err != nil {
			if err == io.EOF {
				break
			}
			if errors.Is(err, errSheetBig) || len(d.rows) > 0 {
				d.Cut = true // what was read before it broke off, said to be a part
				break
			}
			return errSheetNot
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
	r.finish()
	if err := ctx.Err(); err != nil {
		return err
	}
	b.readBeside(ctx, p, sh, d)
	sh.data = d
	return nil
}

type sharedFormula struct {
	text string
	c, r int32
}

// sheetReader is the state of one pass over a sheet's XML.
type sheetReader struct {
	b *viewBook
	d *sheetData

	inData, inCell, full bool // full: no more of its rows are kept, so none is read
	row, col             int
	rowStyle             int32
	cell                 viewCell
	cellType             string
	hasValue             bool
	value, formula, text strings.Builder
	into                 *strings.Builder // where the characters being read go (nil: nowhere)
	inReading            bool
	fShared, fRef        string
	fKind                string // shared, array, dataTable
	hasFormula           bool
	filling              []int32 // the formulas that fill cells further down, or right, too
	shared               map[string]sharedFormula
	unsorted             bool
	lastRow, lastCol     int // of the last cell with something in it
	lookRow, lookCol     int // of the last one that only looks like something
	topRow, topCol       int
	views                int
}

func (r *sheetReader) start(t xml.StartElement) {
	switch t.Name.Local {
	case "row":
		if r.inData {
			r.startRow(t)
		}
	case "c":
		if r.inData {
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
		if m, ok := rangeRef(attr(t, "ref")); ok && len(r.d.Merges) < viewMaxMerges && (m[0] != m[2] || m[1] != m[3]) && m[0] <= viewMaxCols {
			m[2] = min(m[2], viewMaxCols)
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
	if a < 1 || a > viewMaxCols || z < a || len(r.d.Widths) > 2*viewMaxCols {
		return
	}
	z = min(z, viewMaxCols)
	w := widthPx(xmlFloat(attr(t, "width")))
	switch {
	case xmlTrue(attr(t, "hidden")):
		r.d.Widths = append(r.d.Widths, span{a, z, 0})
	case w > 0 && (xmlTrue(attr(t, "customWidth")) || w != r.d.Width):
		r.d.Widths = append(r.d.Widths, span{a, z, w})
	}
	if s, _ := strconv.Atoi(attr(t, "style")); s > 0 {
		r.d.colStyles = append(r.d.colStyles, span{a, z, s})
	}
}

func (r *sheetReader) startRow(t xml.StartElement) {
	n, err := strconv.Atoi(attr(t, "r"))
	if err != nil || n < 1 {
		n = r.row + 1
	}
	if n < r.row {
		r.unsorted = true
	}
	r.row, r.col = n, 0
	if n > viewMaxRows || len(r.d.cells) >= viewMaxCells {
		r.d.Cut, r.full, r.inData = true, true, false
		return
	}
	r.rowStyle = 0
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
	c, _ := cellRef(attr(t, "r"))
	if c == 0 {
		c = r.col + 1
	}
	if c < r.col {
		r.unsorted = true
	}
	r.col = c
	s, _ := strconv.Atoi(attr(t, "s"))
	r.cell = viewCell{c: int32(c), s: int32(max(s, 0))}
	r.cellType = attr(t, "t")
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
		if k := len(r.d.rows) - 1; r.inData && k >= 0 {
			r.d.rows[k].n = int32(len(r.d.cells)) - r.d.rows[k].at
		}
	case "sheetData":
		r.inData = false
	}
}

func (r *sheetReader) endCell() {
	r.inCell, r.into = false, nil
	if len(r.d.rows) == 0 {
		return
	}
	if r.cell.c > viewMaxCols {
		r.d.Cut = r.d.Cut || r.hasValue || r.hasFormula || r.text.Len() > 0
		return
	}
	c := &r.cell
	v := r.value.String()
	switch r.cellType {
	case "s":
		if i, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && i >= 0 && i < len(r.b.strings) {
			c.v = r.b.strings[i]
		}
	case "inlineStr":
		c.v = cellString(r.text.String())
	case "str":
		c.v = cellString(v)
	case "b":
		c.kind, c.v = cellBool, "FALSE"
		if xmlTrue(strings.TrimSpace(v)) {
			c.v = "TRUE"
		} else if !r.hasValue {
			c.v = ""
		}
	case "e":
		c.kind, c.v = cellError, strings.TrimSpace(v)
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
	if c.v == "" && c.f == 0 && !c.hollow {
		// an empty cell counts where it can be seen: by its fill, its edges
		if c.s == 0 || !r.b.looks.shows(int(c.s)) {
			return
		}
		r.lookRow, r.lookCol = max(r.lookRow, r.row), max(r.lookCol, int(c.c))
	} else if c.v != "" || c.f > 0 {
		r.lastRow, r.lastCol = max(r.lastRow, r.row), max(r.lastCol, int(c.c))
	}
	r.d.cells = append(r.d.cells, *c)
}

// finish puts what was read in order and says how large the sheet is.
func (r *sheetReader) finish() {
	d := r.d
	if r.unsorted {
		for _, row := range d.rows {
			sort.SliceStable(d.cells[row.at:row.at+row.n], func(i, j int) bool { return d.cells[int(row.at)+i].c < d.cells[int(row.at)+j].c })
		}
		sort.SliceStable(d.rows, func(i, j int) bool { return d.rows[i].r < d.rows[j].r })
	}
	r.fillArrays()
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
// many charts, pictures and shapes are on it.
func (b *viewBook) readBeside(ctx context.Context, p *ooxPkg, sh *viewSheet, d *sheetData) {
	for _, r := range p.rels(sh.part) {
		switch {
		case r.External:
		case strings.HasSuffix(r.Type, "/table"):
			src, err := p.read(r.Target)
			if err != nil {
				continue
			}
			_ = walkXML(ctx, xmlText(src), func(w *xmlWalk, se xml.StartElement) error {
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
		case strings.HasSuffix(r.Type, "/drawing"):
			src, err := p.read(r.Target)
			if err != nil {
				continue
			}
			_ = walkXML(ctx, xmlText(src), func(w *xmlWalk, se xml.StartElement) error {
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

// row is the row r of the sheet (nil: nothing is in it).
func (d *sheetData) row(r int) *viewRow {
	i := sort.Search(len(d.rows), func(i int) bool { return int(d.rows[i].r) >= r })
	if i == len(d.rows) || int(d.rows[i].r) != r {
		return nil
	}
	return &d.rows[i]
}

func (d *sheetData) cellsOf(r *viewRow) []viewCell { return d.cells[r.at : r.at+r.n] }

// size is about what the sheet takes in memory.
func (d *sheetData) size() int {
	return len(d.cells)*56 + len(d.rows)*20 + len(d.formulas)*48
}

// isoSerial is an ISO 8601 date as the number a workbook counts dates by.
func isoSerial(s string, d1904 bool) (string, bool) {
	for _, l := range []string{"2006-01-02T15:04:05Z07:00", "2006-01-02T15:04:05.999", "2006-01-02T15:04", "2006-01-02"} {
		if t, err := time.Parse(l, s); err == nil {
			from := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
			if d1904 {
				from = time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC)
			}
			return strconv.FormatFloat(t.UTC().Sub(from).Hours()/24, 'f', -1, 64), true
		}
	}
	return "", false
}

// runeLen counts the characters of a text's longest line.
func runeLen(s string) int {
	n := 0
	for len(s) > 0 {
		l, rest, ok := strings.Cut(s, "\n")
		n = max(n, utf8.RuneCountInString(l))
		if !ok {
			break
		}
		s = rest
	}
	return n
}
