// sheet_look.go — what the cells sheet_read.go read look like (D442): the text
// a number is shown as, a cell's colours and edges, and the page of rows that
// is answered. How wide the columns are is sheet_fit.go's.
//
// Colours and edges are excelize's to say (docs_xlsx.go), asked of a workbook
// that has the file's styles and theme and one empty sheet; numbers are
// sheet_format.go's. Only what is shown is asked for, a page of rows at a
// time.
//
// What a formula comes to where the file doesn't say is sheet_calc.go's.
package main

import (
	"archive/zip"
	"bytes"
	"context"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

const cellMaxSent = 600 // bytes of a cell's text in a page; the whole of it is asked for by itself

// sheetLooks answers for the styles of one workbook.
type sheetLooks struct {
	f       *excelize.File
	d1904   bool
	known   map[int]*styleLook
	formats map[int]string // the file's own number formats
}

// styleLook is one of a workbook's cell styles.
type styleLook struct {
	out   cellLook
	shows bool       // an empty cell of it can be seen: a fill, an edge
	num   *numFormat // its number format (nil: General)
}

// cellLook is how cells of a style are drawn, on the wire.
type cellLook struct {
	Bold    bool    `json:"b,omitempty"`
	Italic  bool    `json:"i,omitempty"`
	Under   bool    `json:"u,omitempty"`
	Struck  bool    `json:"x,omitempty"`
	Ink     string  `json:"c,omitempty"`  // #RRGGBB
	Fill    string  `json:"bg,omitempty"` // #RRGGBB
	Size    float64 `json:"z,omitempty"`  // in points, where it isn't about the usual 11
	Across  string  `json:"h,omitempty"`  // left, center, right (without: a number right, the rest by its kind)
	Down    string  `json:"v,omitempty"`  // top, center (without: at the foot)
	Wrap    bool    `json:"w,omitempty"`
	Indent  int     `json:"n,omitempty"`
	Edges   string  `json:"e,omitempty"` // t r b l: thin ones; T R B L: heavy
	Heading bool    `json:"t,omitempty"` // the header of a table that has its look from the table's style
}

const lookSheet = "S"

// newSheetLooks opens a workbook of one empty sheet with these styles.
func newSheetLooks(styles, theme []byte, d1904 bool) *sheetLooks {
	l := &sheetLooks{d1904: d1904, known: map[int]*styleLook{}, formats: map[int]string{}}
	if len(styles) > 0 {
		l.f = lookBook(styles, theme, d1904)
	}
	if l.f == nil { // without styles, or with some that don't read: the plain look
		l.f = excelize.NewFile()
		_ = l.f.SetSheetName("Sheet1", lookSheet)
	}
	if s := l.f.Styles; s != nil && s.NumFmts != nil {
		for _, n := range s.NumFmts.NumFmt {
			l.formats[n.NumFmtID] = n.FormatCode
		}
		s.NumFmts = nil // (excelize goes through all of them for each style it is asked for)
	}
	return l
}

const ooxMain, ooxRels = "http://schemas.openxmlformats.org/spreadsheetml/2006/main", "http://schemas.openxmlformats.org/officeDocument/2006/relationships"

func lookBook(styles, theme []byte, d1904 bool) (f *excelize.File) {
	defer func() {
		if recover() != nil {
			f = nil
		}
	}()
	if len(theme) == 0 {
		nf := excelize.NewFile()
		if v, ok := nf.Pkg.Load("xl/theme/theme1.xml"); ok {
			theme, _ = v.([]byte)
		}
	}
	since := ""
	if d1904 {
		since = `<workbookPr date1904="1"/>`
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, p := range [][2]string{
		{"[Content_Types].xml", `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/></Types>`},
		{"_rels/.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="` + ooxRels + `/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
		{"xl/workbook.xml", `<workbook xmlns="` + ooxMain + `" xmlns:r="` + ooxRels + `">` + since + `<sheets><sheet name="` + lookSheet + `" sheetId="1" r:id="rId1"/></sheets></workbook>`},
		{"xl/_rels/workbook.xml.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="` + ooxRels + `/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="` + ooxRels + `/styles" Target="styles.xml"/><Relationship Id="rId3" Type="` + ooxRels + `/theme" Target="theme/theme1.xml"/></Relationships>`},
		{"xl/worksheets/sheet1.xml", `<worksheet xmlns="` + ooxMain + `"><sheetData/></worksheet>`},
		{"xl/styles.xml", string(styles)},
		{"xl/theme/theme1.xml", string(theme)},
	} {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: p[0], Method: zip.Store})
		if err != nil {
			return nil
		}
		_, _ = w.Write([]byte(p[1]))
	}
	if zw.Close() != nil {
		return nil
	}
	f, err := excelize.OpenReader(bytes.NewReader(buf.Bytes()), excelize.Options{
		UnzipSizeLimit: docMaxUnzipped, UnzipXMLSizeLimit: docMaxPart,
	})
	if err != nil {
		return nil
	}
	if _, err := f.GetStyle(0); err != nil {
		return nil
	}
	return f
}

// of is style s of the workbook.
func (l *sheetLooks) of(s int) *styleLook {
	if k, ok := l.known[s]; ok {
		return k
	}
	k := l.read(s)
	l.known[s] = k
	return k
}

func (l *sheetLooks) shows(s int) bool  { return l.of(s).shows }
func (l *sheetLooks) isDate(s int) bool { n := l.of(s).num; return n != nil && n.date }

func (l *sheetLooks) read(s int) (k *styleLook) {
	k = &styleLook{}
	defer func() {
		if recover() != nil {
			k = &styleLook{}
		}
	}()
	st, err := l.f.GetStyle(s)
	if err != nil || st == nil {
		return k
	}
	if ft := st.Font; ft != nil {
		k.out.Bold, k.out.Italic, k.out.Struck = ft.Bold, ft.Italic, ft.Strike
		k.out.Under = ft.Underline != "" && ft.Underline != "none"
		if ft.Size > 0 && (ft.Size < 9 || ft.Size > 12) {
			k.out.Size = ft.Size
		}
		// black is what a cell has without a colour: whoever draws it picks one that reads
		if c := l.colour(ft.Color, ft.ColorIndexed, ft.ColorTheme, ft.ColorTint); c != "#000000" {
			k.out.Ink = c
		}
	}
	if st.Fill.Pattern > 0 || st.Fill.Type == "gradient" {
		if len(st.Fill.Color) > 0 {
			k.out.Fill = hexColour(st.Fill.Color[0])
		}
	}
	for _, e := range st.Border {
		i := slices.Index([]string{"top", "right", "bottom", "left"}, e.Type)
		if i < 0 || e.Style <= 0 {
			continue
		}
		if heavy := slices.Contains([]int{2, 5, 6, 8, 10, 12, 13}, e.Style); heavy {
			k.out.Edges += "TRBL"[i : i+1]
		} else {
			k.out.Edges += "trbl"[i : i+1]
		}
	}
	if a := st.Alignment; a != nil {
		switch a.Horizontal {
		case "left", "right", "center":
			k.out.Across = a.Horizontal
		case "centerContinuous", "distributed":
			k.out.Across = "center"
		}
		switch a.Vertical {
		case "top", "center":
			k.out.Down = a.Vertical
		case "justify", "distributed":
			k.out.Down = "center"
		}
		k.out.Wrap, k.out.Indent = a.WrapText, min(max(a.Indent, 0), 15)
	}
	k.shows = k.out.Fill != "" || k.out.Edges != ""
	if c := l.f.Styles.CellXfs; c != nil && s < len(c.Xf) && c.Xf[s].NumFmtID != nil {
		if code := formatCode(*c.Xf[s].NumFmtID, l.formats); code != "" {
			k.num = parseFormat(code)
		}
	}
	return k
}

// colour is a font's colour as #RRGGBB ("" none, or one that isn't known).
func (l *sheetLooks) colour(rgb string, indexed int, theme *int, tint float64) string {
	if theme != nil && (*theme == 10 || *theme == 11) { // links, which excelize has no colour for
		return []string{"#0563C1", "#954F72"}[*theme-10]
	}
	base := l.f.GetBaseColor(rgb, indexed, theme)
	if len(base) != 6 {
		return hexColour(base)
	}
	return hexColour(excelize.ThemeColor(strings.ToUpper(base), tint))
}

var colourRE = regexp.MustCompile(`^#?(?:[0-9A-Fa-f]{2})?([0-9A-Fa-f]{6})$`)

func hexColour(s string) string {
	if m := colourRE.FindStringSubmatch(s); m != nil {
		return "#" + strings.ToUpper(m[1])
	}
	return ""
}

// --- values --------------------------------------------------------------------

// text is what a cell shows, and the ink its number format has for it.
func (l *sheetLooks) text(c viewCell) (text, ink string) {
	num := l.of(int(c.s)).num
	if unseen := func(r rune) bool { return r < ' ' && r != '\n' && r != '\t' }; c.kind == cellText && strings.IndexFunc(c.v, unseen) >= 0 {
		c.v = strings.Map(func(r rune) rune { // (the carriage returns of a text from Windows)
			if unseen(r) {
				return -1
			}
			return r
		}, c.v)
	}
	switch {
	case c.kind == cellNumber && num == nil:
		return orStr(longWhole(c), generalText(c.v)), ""
	case c.kind == cellNumber && len(c.v) > 15 && num.saysNothing(c.v) && longWhole(c) != "":
		return longWhole(c), ""
	case c.kind == cellNumber:
		f, _ := strconv.ParseFloat(c.v, 64)
		return num.number(f, l.d1904)
	case c.kind == cellText && num != nil && c.v != "":
		return num.words(c.v), ""
	}
	return c.v, ""
}

// saysNothing: the format leaves open how the number v is to be shown. There
// is none, or it is @, which a column of long numbers has so that they stay as
// they are, or it only says General.
func (f *numFormat) saysNothing(v string) bool {
	if f == nil {
		return true
	}
	n := xmlFloat(v)
	s := f.pick(n)
	if s == nil {
		return false
	}
	open := false
	for _, p := range s.parts {
		switch {
		case (p.kind == fpGeneral || p.kind == fpText) && !open:
			open = true
		case p.kind != fpLiteral || strings.TrimSpace(p.s) != "" && (n >= 0 || p.s != "-"):
			return false
		}
	}
	return open
}

// longWhole is a whole number with more than the 15 digits Excel shows ("" it
// is another): the number of an order or a card, which is no other one for
// being shown shorter. The file's own are all in a double as far as 2^53; of
// what was calculated here the last may be off by some.
func longWhole(x viewCell) string {
	f, err := strconv.ParseFloat(x.v, 64)
	if a := math.Abs(f); err != nil || f != math.Trunc(f) || a < 1e15 || a >= 1<<53 || x.how == fromCalc {
		return ""
	}
	return strconv.FormatFloat(f, 'f', 0, 64)
}

// exact is the value behind what a number shows, where that says less: a
// date with its time, a number with all its digits ("" where it says it all).
func (l *sheetLooks) exact(c viewCell, shown string) string {
	if c.kind != cellNumber {
		return ""
	}
	f, err := strconv.ParseFloat(c.v, 64)
	if err != nil {
		return ""
	}
	if math.Abs(f) < 0x1p-1022 { // (so small a number is 0 to Excel, and so is the -0 that Python writes)
		f = 0
	}
	out := ""
	if num := l.of(int(c.s)).num; num != nil && num.showsDate(f) {
		var ok bool
		if out, ok = exactMoment(f, l.d1904); !ok {
			return c.v
		}
	} else if out = longWhole(c); out == "" {
		out = strconv.FormatFloat(f, 'G', 15, 64)
		if g, err := strconv.ParseFloat(out, 64); err == nil && (g == 0 || math.Abs(g) < 1e15 && math.Abs(g) >= 1e-6) {
			out = strconv.FormatFloat(g, 'f', -1, 64)
		}
	}
	if out == shown {
		return ""
	}
	return out
}

// --- one answer ------------------------------------------------------------------

// sheetPage is what GET /runs/{id}/sheet answers.
type sheetPage struct {
	Version int                 `json:"version"`
	Sheets  []*viewSheet        `json:"sheets"`
	Sheet   int                 `json:"sheet"`
	Layout  *sheetData          `json:"layout,omitempty"` // with the first rows
	From    int                 `json:"from"`
	Cells   [][]*pageCell       `json:"cells"`
	Late    bool                `json:"late,omitempty"` // not all formulas were calculated in time: the same question again says more
	Styles  map[string]cellLook `json:"styles"`
}

// pageCell is a cell of a page (null: empty).
type pageCell struct {
	Text  string `json:"t"`
	Kind  string `json:"k,omitempty"` // n: a number; c: true, false or an error, which stand in the middle
	Style string `json:"s,omitempty"` // in styles
	Ink   string `json:"c,omitempty"` // its number format's own
	Form  string `json:"f,omitempty"` // its formula, without the =
	Exact string `json:"v,omitempty"` // the value, where the text shows less of it
	More  bool   `json:"m,omitempty"` // the text is cut: the whole of it by ?cell=
	None  bool   `json:"q,omitempty"` // it has a formula and no result: the text is the formula
	How   string `json:"e,omitempty"` // of a result: c: calculated here, the file has none; o: the file's, which may be an old one
}

// page is d.Page rows of sheet i from row `from` on.
func (b *viewBook) page(ctx context.Context, i, from int) (*sheetPage, error) {
	sh := b.sheets[i]
	d := sh.data
	b.fit(d)
	p := &sheetPage{Sheets: b.sheets, Sheet: i, From: from, Cells: [][]*pageCell{}, Styles: map[string]cellLook{}}
	if from == 1 {
		p.Layout, d.More = d, d.more()
		d.Filter = d.filtered && slices.ContainsFunc(d.rows, func(r viewRow) bool { return r.h == 0 })
	}
	for r := from; r < from+d.Page && r <= d.Rows; r++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		p.Cells = append(p.Cells, b.pageRow(d, r, p.Styles))
	}
	return p, nil
}

// colStyle is the look a column gives the cells it doesn't have (0: none).
func (b *viewBook) colStyle(d *sheetData, c int) int32 {
	if c < len(d.colStyles) && b.looks.shows(int(d.colStyles[c])) {
		return d.colStyles[c]
	}
	return 0
}

func (b *viewBook) pageRow(d *sheetData, r int, styles map[string]cellLook) []*pageCell {
	row := d.row(r)
	var cells []viewCell
	var rowStyle int32
	if row != nil {
		cells, rowStyle = d.cellsOf(row), row.s
	}
	if len(cells) == 0 && rowStyle == 0 && len(d.colStyles) == 0 && !d.heading(0, r) {
		return []*pageCell{}
	}
	out := make([]*pageCell, d.Cols)
	last := 0
	var over []rect // merged cells that reach into this row
	for _, m := range d.Merges {
		if r >= m[1] && r <= m[3] {
			over = append(over, m)
		}
	}
	for c, at := 1, 0; c <= d.Cols; c++ {
		for at < len(cells) && int(cells[at].c) < c {
			at++
		}
		if slices.ContainsFunc(over, func(m rect) bool { return c >= m[0] && c <= m[2] && (c != m[0] || r != m[1]) }) {
			continue // under a merged cell: what the file still has there isn't shown
		}
		var pc *pageCell
		head := d.heading(c, r)
		if at < len(cells) && int(cells[at].c) == c {
			pc = b.pageCell(d, cells[at], head, styles, cellMaxSent)
		} else if s := rowStyle; s != 0 || head {
			pc = b.pageCell(d, viewCell{c: int32(c), s: s}, head, styles, cellMaxSent)
		} else if s := b.colStyle(d, c); s != 0 {
			pc = b.pageCell(d, viewCell{c: int32(c), s: s}, false, styles, cellMaxSent)
		}
		if pc != nil && *pc != (pageCell{}) {
			out[c-1], last = pc, c
		}
	}
	return out[:last]
}

// heading: the cell is in the header row of a table (c 0: some cell of row r is).
func (d *sheetData) heading(c, r int) bool {
	for _, h := range d.heads {
		if r == h[1] && (c == 0 || c >= h[0] && c <= h[2]) {
			return true
		}
	}
	return false
}

func (b *viewBook) pageCell(d *sheetData, c viewCell, head bool, styles map[string]cellLook, most int) *pageCell {
	pc := &pageCell{}
	pc.Text, pc.Ink = b.looks.text(c)
	if c.f > 0 {
		pc.Form = clip(d.formula(c), 4096)
		if c.kind == cellNone {
			pc.Text, pc.None = "="+pc.Form, true
		} else {
			pc.How = []string{"", "c", "o"}[c.how]
		}
	}
	switch c.kind {
	case cellNumber:
		pc.Kind = "n"
		pc.Exact = b.looks.exact(c, pc.Text)
	case cellFigure:
		pc.Kind = "n"
	case cellBool, cellError:
		pc.Kind = "c"
	}
	if len(pc.Text) > most {
		pc.Text, pc.More = clip(pc.Text, most), true
	}
	look := b.looks.of(int(c.s)).out
	id := ""
	if look != (cellLook{}) {
		id = strconv.Itoa(int(c.s))
	}
	if head && look.Fill == "" {
		look.Heading, id = true, strconv.Itoa(int(c.s))+"t"
	}
	if pc.Style = id; id != "" {
		styles[id] = look
	}
	return pc
}

// whole is one cell with all of its text.
func (b *viewBook) whole(i, c, r int) *pageCell {
	d := b.sheets[i].data
	if row := d.row(r); row != nil {
		for _, x := range d.cellsOf(row) {
			if int(x.c) == c {
				return b.pageCell(d, x, false, map[string]cellLook{}, math.MaxInt)
			}
		}
	}
	return &pageCell{}
}
