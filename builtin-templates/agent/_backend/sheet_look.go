// sheet_look.go — what the cells sheet_read.go read look like (D442): the text
// a number is shown as, a cell's colours and edges, the widths of columns
// nobody set, and the results a workbook doesn't hold.
//
// Formats and colours are excelize's (docs_xlsx.go), asked of a workbook that
// has the file's styles and theme and one cell: a cell to be shown is put
// there, and read back as text. Only what is shown is asked for, a page of
// rows at a time.
//
// A workbook that no spreadsheet program has saved (openpyxl's, our own
// sheet_write's) has formulas and no results; one that says its results are
// to be calculated again (fullCalcOnLoad: xlsxwriter puts 0 for each) has
// none to believe. Those are calculated by excelize when the sheet is first
// read, within calcBudget and on a workbook of at most calcMaxXML; a formula
// that got no result is shown as itself.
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
	"sync"
	"time"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
)

const (
	calcBudget  = 4 * time.Second
	calcMaxXML  = 16 << 20 // what the sheets' parts take inflated: ten times that once loaded
	calcMaxDeep = 20_000   // formulas to calculate: each may wait for the one before it, on one stack
	cellMaxSent = 600      // bytes of a cell's text in a page; the whole of it is asked for by itself
	fitMin      = 40       // a fitted column, in Excel's pixels
	fitMax      = 320
)

// sheetLooks answers for the styles of one workbook.
type sheetLooks struct {
	f     *excelize.File
	d1904 bool
	known map[int]*styleLook
}

// styleLook is one of a workbook's cell styles.
type styleLook struct {
	out   cellLook
	shows bool     // an empty cell of it can be seen: a fill, an edge
	code  string   // its number format; "" is General
	date  bool     // which is a date's or a time's
	onTxt bool     // which has something to say to a text too
	parts []string // the format's sections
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
	l := &sheetLooks{d1904: d1904, known: map[int]*styleLook{}}
	if len(styles) > 0 {
		l.f = lookBook(styles, theme, d1904)
	}
	if l.f == nil { // without styles, or with some that don't read: the plain look
		l.f = excelize.NewFile()
		_ = l.f.SetSheetName("Sheet1", lookSheet)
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
		// what a computer's own settings decide in Excel: the same for everybody here
		ShortDatePattern: "yyyy-mm-dd", LongDatePattern: "d mmmm yyyy", LongTimePattern: "hh:mm:ss",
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
func (l *sheetLooks) isDate(s int) bool { return l.of(s).date }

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
	switch {
	case st.CustomNumFmt != nil:
		k.code = *st.CustomNumFmt
	case st.NumFmt != 0:
		k.code = "#" + strconv.Itoa(st.NumFmt)
	}
	if strings.EqualFold(k.code, "general") {
		k.code = ""
	}
	k.date = dateFormat(k.code)
	k.parts = sections(k.code)
	k.onTxt = len(k.parts) > 3 || len(k.parts) > 0 && strings.Contains(k.code, "@") && strings.TrimSpace(k.code) != "@"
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

// --- number formats ------------------------------------------------------------

// sections splits a number format at its semicolons: for a number above
// nothing, below it, nothing itself, and a text.
func sections(code string) []string {
	if code == "" || code[0] == '#' && builtinCode(code) {
		return nil
	}
	var out []string
	var quoted bool
	at := 0
	for i := 0; i < len(code); i++ {
		switch c := code[i]; {
		case c == '\\' && !quoted:
			i++
		case c == '"':
			quoted = !quoted
		case c == ';' && !quoted:
			out = append(out, code[at:i])
			at = i + 1
		}
	}
	return append(out, code[at:])
}

// builtinCode: "#14" is how styleLook writes a format that has a number and no text.
func builtinCode(code string) bool {
	return len(code) > 1 && strings.Trim(code[1:], "0123456789") == ""
}

var (
	formatNoise = regexp.MustCompile(`"[^"]*"|\\.|_.|\*.|\[(?:[^hmsHMS\]][^\]]*|[hmsHMS]+[^hmsHMS\]][^\]]*)\]`)
	formatNamed = regexp.MustCompile(`(?i)\[(black|white|red|green|blue|yellow|magenta|cyan)\]`)
	namedInk    = map[string]string{"white": "#FFFFFF", "red": "#FF0000", "green": "#00FF00", "blue": "#0000FF", "yellow": "#FFFF00", "magenta": "#FF00FF", "cyan": "#00FFFF"}
)

// dateFormat: the format is a date's or a time's.
func dateFormat(code string) bool {
	if code == "" {
		return false
	}
	if code[0] == '#' && builtinCode(code) {
		n, _ := strconv.Atoi(code[1:])
		return n >= 14 && n <= 22 || n >= 27 && n <= 36 || n >= 45 && n <= 47 || n >= 50 && n <= 58
	}
	return strings.ContainsAny(strings.ToLower(formatNoise.ReplaceAllString(code, "")), "ymdhs")
}

// text is what a cell shows, and the ink its number format has for it.
func (l *sheetLooks) text(c viewCell) (text, ink string) {
	k := l.of(int(c.s))
	switch c.kind {
	case cellNumber:
		if len(k.parts) > 0 {
			f, _ := strconv.ParseFloat(c.v, 64)
			i := 0
			if f < 0 && len(k.parts) > 1 {
				i = 1
			} else if f == 0 && len(k.parts) > 2 {
				i = 2
			}
			if m := formatNamed.FindStringSubmatch(k.parts[i]); m != nil {
				ink = namedInk[strings.ToLower(m[1])]
			}
		}
		if k.code == "" {
			return generalText(c.v), ink
		}
	case cellText:
		if !k.onTxt || c.v == "" {
			return c.v, ""
		}
	default:
		return c.v, ""
	}
	return l.formatted(c), ink
}

// formatted is a value as excelize formats it.
func (l *sheetLooks) formatted(c viewCell) (out string) {
	defer func() {
		if recover() != nil {
			out = c.v
		}
	}()
	var err error
	if c.kind == cellText {
		err = l.f.SetCellStr(lookSheet, "A1", c.v)
	} else {
		err = l.f.SetCellDefault(lookSheet, "A1", c.v)
	}
	if err == nil {
		err = l.f.SetCellStyle(lookSheet, "A1", "A1", int(c.s))
	}
	if err == nil {
		out, err = l.f.GetCellValue(lookSheet, "A1")
	}
	if err != nil {
		return c.v
	}
	return out
}

// generalText is a number without a format: whole ones as they are, others
// with up to ten digits, as Excel does in a cell that is wide enough.
func generalText(v string) string {
	f, err := strconv.ParseFloat(v, 64)
	a := math.Abs(f)
	switch {
	case err != nil:
		return v
	case f == 0:
		return "0"
	case f == math.Trunc(f) && a < 1e15:
		return strconv.FormatFloat(f, 'f', -1, 64)
	case a >= 1e15 || a < 1e-9:
		s := strconv.FormatFloat(f, 'E', 5, 64)
		m, e, _ := strings.Cut(s, "E")
		if strings.Contains(m, ".") {
			m = strings.TrimRight(strings.TrimRight(m, "0"), ".")
		}
		return m + "E" + e
	}
	digits := 10
	if whole := len(strconv.FormatFloat(math.Trunc(a), 'f', 0, 64)); whole >= digits {
		digits = whole + 1
	}
	g, _ := strconv.ParseFloat(strconv.FormatFloat(f, 'g', digits, 64), 64)
	return strconv.FormatFloat(g, 'f', -1, 64)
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
	out := ""
	if l.isDate(int(c.s)) {
		t, err := excelize.ExcelDateToTime(f, l.d1904)
		switch {
		case err != nil || f >= 2958466: // (past the year 9999)
			return ""
		case f < 1:
			out = t.Format("15:04:05")
		case f == math.Trunc(f):
			out = t.Format("2006-01-02")
		default:
			out = t.Round(time.Second).Format("2006-01-02 15:04:05")
		}
	} else {
		out = strconv.FormatFloat(f, 'g', 15, 64)
		if g, err := strconv.ParseFloat(out, 64); err == nil && math.Abs(g) < 1e15 && math.Abs(g) >= 1e-6 || f == 0 {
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
}

// page is d.Page rows of sheet i from row `from` on.
func (b *viewBook) page(ctx context.Context, i, from int) (*sheetPage, error) {
	sh := b.sheets[i]
	d := sh.data
	b.fit(d)
	p := &sheetPage{Sheets: b.sheets, Sheet: i, From: from, Cells: [][]*pageCell{}, Styles: map[string]cellLook{}}
	if from == 1 {
		p.Layout = d
	}
	for r := from; r < from+d.Page && r <= d.Rows; r++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		p.Cells = append(p.Cells, b.pageRow(d, r, p.Styles))
	}
	return p, nil
}

// colStyle is the look a column gives the cells it doesn't have ("0": none).
func (b *viewBook) colStyle(d *sheetData, c int) int32 {
	for _, s := range d.colStyles {
		if c >= s[0] && c <= s[1] && b.looks.shows(s[2]) {
			return int32(s[2])
		}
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
	for c, at := 1, 0; c <= d.Cols; c++ {
		for at < len(cells) && int(cells[at].c) < c {
			at++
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
		if pc != nil {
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
		}
	}
	switch c.kind {
	case cellNumber:
		pc.Kind = "n"
		pc.Exact = b.looks.exact(c, pc.Text)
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

// --- widths ------------------------------------------------------------------------

// fit gives the columns nobody gave a width one that shows what they hold (a
// text up to fitMax), and widens the others where a number would be cut off,
// which Excel shows as ####. A row of one text is a title: it runs over the
// columns beside it and counts for none. A row whose height the file doesn't
// say has room for the lines its wrapped texts take.
func (b *viewBook) fit(d *sheetData) {
	if d.fitted {
		return
	}
	d.fitted = true
	type colFit struct {
		text int
		nums []viewCell // the longest number of each style
	}
	fits := make([]colFit, d.Cols+1)
	merged := map[[2]int]bool{}
	for _, m := range d.Merges {
		merged[[2]int{m[0], m[1]}] = true
	}
	for i := range d.rows {
		row := &d.rows[i]
		cells := d.cellsOf(row)
		filled := 0
		for _, c := range cells {
			if c.v != "" || c.f > 0 {
				filled++
			}
		}
		for _, c := range cells {
			if c.v == "" || int(c.c) > d.Cols || merged[[2]int{int(c.c), int(row.r)}] {
				continue
			}
			ft := &fits[c.c]
			if c.kind != cellNumber {
				switch n := runeLen(c.v); {
				case b.looks.of(int(c.s)).out.Wrap:
					ft.text = max(ft.text, min(n, 36))
				case filled > 1 || c.kind != cellText:
					ft.text = max(ft.text, n)
				}
				continue
			}
			j := slices.IndexFunc(ft.nums, func(n viewCell) bool { return n.s == c.s })
			switch {
			case j < 0 && len(ft.nums) < 12:
				ft.nums = append(ft.nums, c)
			case j >= 0 && (len(c.v) > len(ft.nums[j].v) || len(c.v) == len(ft.nums[j].v) && c.v > ft.nums[j].v):
				ft.nums[j] = c
			}
		}
	}
	width := make([]int, d.Cols+1)
	for _, w := range d.Widths {
		for c := w[0]; c <= min(w[1], d.Cols); c++ {
			width[c] = w[2]
			if w[2] == 0 {
				width[c] = -1
			}
		}
	}
	d.Widths = nil
	for c := 1; c <= d.Cols; c++ {
		num := 0
		for _, n := range fits[c].nums {
			t, _ := b.looks.text(n)
			num = max(num, runeLen(t))
		}
		switch w := width[c]; {
		case w < 0:
			width[c] = 0
		case w == 0 && num == 0 && fits[c].text == 0:
			width[c] = d.Width
		case w == 0:
			width[c] = min(fitMax, max(fitMin, 7*max(num, fits[c].text)+14))
		default:
			width[c] = max(w, min(fitMax, 7*num+10))
		}
		if width[c] != d.Width {
			d.Widths = addSpan(d.Widths, c, width[c])
		}
	}
	next := 1
	for i := range d.rows {
		row := &d.rows[i]
		r, h := int(row.r), int(row.h)
		if r > d.Rows {
			break
		}
		if h < 0 {
			h = d.Height
			for _, c := range d.cellsOf(row) {
				if c.v == "" || int(c.c) > d.Cols || !b.looks.of(int(c.s)).out.Wrap || merged[[2]int{int(c.c), r}] {
					continue
				}
				h = max(h, 20*min(12, wrapped(c.v, max(1, (width[c.c]-8)/7))))
			}
		}
		if d.noRows && r > next {
			d.Heights = append(d.Heights, span{next, r - 1, 0})
		}
		if next = r + 1; h != d.Height {
			d.Heights = addSpan(d.Heights, r, h)
		}
	}
	if d.noRows && next <= d.Rows {
		d.Heights = append(d.Heights, span{next, d.Rows, 0})
	}
	if len(d.Heights) > 4000 { // (each row its own: only which are hidden)
		d.Heights = slices.DeleteFunc(d.Heights, func(h span) bool { return h[2] != 0 })
		d.Heights = d.Heights[:min(len(d.Heights), 4000)]
	}
}

// addSpan adds one more row or column to spans in order.
func addSpan(l []span, at, v int) []span {
	if k := len(l) - 1; k >= 0 && l[k][1] == at-1 && l[k][2] == v {
		l[k][1] = at
		return l
	}
	return append(l, span{at, at, v})
}

// wrapped is about how many lines a text takes in a cell this many characters wide.
func wrapped(s string, wide int) int {
	n := 0
	for _, l := range strings.Split(clip(s, 4096), "\n") {
		n += 1 + max(0, utf8.RuneCountInString(l)-1)/wide
	}
	return n
}

// --- formulas ------------------------------------------------------------------------

var (
	newNames  = regexp.MustCompile(`_xlfn\.|_xlws\.|_xlpm\.|_xludf\.`) // how a file writes the functions that came after 2007
	formulaRE = regexp.MustCompile(`"(?:[^"]|"")*"|'(?:[^']|'')*'|\[[^\]]*\]|\$?[A-Za-z]{1,3}\$?[0-9]{1,7}|[A-Za-z_\\][\w.\\?]*|[0-9.]+(?:[eE][+-]?[0-9]+)?`)
	refRE     = regexp.MustCompile(`^(\$?)([A-Za-z]{1,3})(\$?)([0-9]{1,7})$`)
)

// formula is a cell's, as it would be read in that cell.
func (d *sheetData) formula(c viewCell) string {
	f := d.formulas[c.f-1]
	return newNames.ReplaceAllString(moved(f.text, int(f.dc), int(f.dr)), "")
}

// moved is a formula copied dc columns and dr rows on: what it refers to
// moves with it, but for the parts a $ holds.
func moved(f string, dc, dr int) string {
	if dc == 0 && dr == 0 {
		return f
	}
	var b strings.Builder
	at := 0
	for _, m := range formulaRE.FindAllStringIndex(f, -1) {
		word := f[m[0]:m[1]]
		r := refRE.FindStringSubmatch(word)
		if r == nil || m[1] < len(f) && strings.IndexByte("(!_.", f[m[1]]) >= 0 || m[1] < len(f) && isWordByte(f[m[1]]) || m[0] > 0 && isWordByte(f[m[0]-1]) {
			continue // a text, a function (LOG10), a sheet of that name, a longer name
		}
		c, row := cellRef(r[2] + r[4])
		if c == 0 {
			continue
		}
		if r[1] == "" {
			c += dc
		}
		if r[3] == "" {
			row += dr
		}
		b.WriteString(f[at:m[0]])
		if c < 1 || row < 1 || c > 16384 || row > 1<<20 {
			b.WriteString("#REF!")
		} else {
			b.WriteString(r[1] + colName(c) + r[3] + strconv.Itoa(row))
		}
		at = m[1]
	}
	b.WriteString(f[at:])
	return b.String()
}

func isWordByte(c byte) bool {
	return c == '_' || c == '\\' || c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= 0x80
}

// calcSem: how many calculations run at once. One that outlasts its budget
// keeps its place until it ends, since nothing can stop it.
var calcSem = make(chan struct{}, 2)

// calculate finds the results sheet i doesn't hold. What it can't find in
// its time stays without one.
func (b *viewBook) calculate(ctx context.Context, data []byte, i int) {
	d := b.sheets[i].data
	type need struct {
		at   int
		name string
	}
	var needs []need
	for k := range d.rows {
		row := &d.rows[k]
		for j := row.at; j < row.at+row.n; j++ {
			if c := &d.cells[j]; c.f > 0 && (b.recalc || c.kind == cellNone) {
				needs = append(needs, need{int(j), cellName(int(c.c), int(row.r))})
			}
		}
	}
	if len(needs) == 0 {
		return
	}
	found := map[int]viewCell{}
	var mu sync.Mutex // found's: a calculation that outlasts its time goes on beside us
	if b.xmlSize <= calcMaxXML && len(needs) <= calcMaxDeep {
		wait, stop := context.WithTimeout(ctx, calcBudget)
		defer stop()
		select {
		case <-wait.Done():
		case calcSem <- struct{}{}:
			done := make(chan struct{})
			name := b.sheets[i].Name
			go func() {
				defer func() { _ = recover(); <-calcSem; close(done) }()
				f, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{UnzipSizeLimit: docMaxUnzipped, UnzipXMLSizeLimit: docMaxPart, RawCellValue: true})
				if err != nil {
					return
				}
				defer f.Close()
				for _, n := range needs {
					if wait.Err() != nil {
						return
					}
					if v, ok := calcCell(f, name, n.name); ok {
						mu.Lock()
						found[n.at] = v
						mu.Unlock()
					}
				}
			}()
			select {
			case <-done:
			case <-wait.Done():
			}
		}
	}
	mu.Lock()
	defer mu.Unlock()
	for _, n := range needs {
		c := &d.cells[n.at]
		if v, ok := found[n.at]; ok {
			c.v, c.kind = v.v, v.kind
		} else if c.v == "" || c.v == "0" {
			c.v, c.kind = "", cellNone // (a 0 not to be believed is what a program writes that calculates nothing)
		}
	}
}

func calcCell(f *excelize.File, sheet, name string) (out viewCell, ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	v, err := f.CalcCellValue(sheet, name, excelize.Options{RawCellValue: true})
	switch {
	case strings.HasPrefix(v, "#"):
		return viewCell{v: v, kind: cellError}, true
	case err != nil:
		return viewCell{}, false
	case v == "TRUE" || v == "FALSE":
		return viewCell{v: v, kind: cellBool}, true
	}
	// (a number comes back as this writes one; "007" is a text)
	if n, err := strconv.ParseFloat(v, 64); err == nil && isNumber(v) &&
		(v == strconv.FormatFloat(n, 'f', -1, 64) || v == strconv.FormatFloat(n, 'G', 15, 64)) {
		return viewCell{v: v, kind: cellNumber}, true
	}
	return viewCell{v: v}, true
}
