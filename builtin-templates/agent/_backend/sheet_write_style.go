// sheet_write_style.go — how cells look (sheet_write): style, width, height,
// freeze and filter.
//
// A style is laid over what each cell has: a total made bold stays the amount
// of money it was. excelize gives a cell one style or another, and its own
// reading of a style loses some of it (a theme's colours, the name it goes
// by). So a new one is made of the old one's own parts here: the number
// format, the font, the fill, the edges, the alignment, each as it was or as
// it was given.
package main

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/xuri/excelize/v2"
)

// fits: one op may give so many cells a look, or merge them. What a cell takes
// that has nothing but that is a hundred times what it is in the file, and a
// larger workbook has more room (sheetWriteMem).
func (w *sheetWriter) fits(at xlsxRange) error {
	if most := min(1_000_000, xlsxMaxCells+len(w.data)/8); at.cells() > most {
		return fmt.Errorf("%s has too many cells for one op: at most %d", at.name(), most)
	}
	return nil
}

// styleNone is how a style takes something away.
func styleNone(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "none", "no", "false", "transparent", "auto", "automatic":
		return true
	}
	return false
}

// hexOf is a colour as a workbook has it ("": it is none).
func hexOf(s string) string {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) == 3 { // (#FC0, as in CSS)
		s = s[:1] + s[:1] + s[1:2] + s[1:2] + s[2:] + s[2:]
	}
	if hexColorRE.MatchString(s) {
		return strings.ToUpper(s)
	}
	return ""
}

// alignOf is where a text stands across its cell, as a workbook has it ("": it
// says nothing of the kind, and Excel would call the workbook damaged).
func alignOf(s string) string {
	switch s = strings.ToLower(strings.TrimSpace(s)); s {
	case "left", "center", "right", "justify", "fill", "general", "distributed":
		return s
	case "centre", "middle":
		return "center"
	case "centercontinuous":
		return "centerContinuous"
	}
	return ""
}

var (
	formatAside  = regexp.MustCompile(`"[^"]*"?|\[[^\]]*\]|[\\_*].`)
	formatWords  = regexp.MustCompile(`[A-Za-z]+`)
	formatOfDate = regexp.MustCompile(`^(?i:[ymdhs]+|general)$`)
)

// formatOf is a number format as a workbook has it ("": it is none).
func formatOf(s string) string {
	is := soundFormat(strings.TrimSpace(s))
	rest := formatAside.ReplaceAllString(is, "")
	said := formatAside.ReplaceAllString(s, "")
	words := formatWords.FindAllString(said, -1)
	switch {
	case strings.Count(rest, ";") > 3, strings.ContainsAny(rest, "[]\\_*"), len(utf16.Encode([]rune(is))) > 255:
		return ""
	case len(words) > 0 && !strings.ContainsAny(said, "0#?@") && !slices.ContainsFunc(words, formatOfDate.MatchString):
		return "" // (currency, percent: that would be all the cell shows)
	}
	return is
}

func (w *sheetWriter) style(f *excelize.File, sheet string, op *sheetOp) error {
	at, err := parseRange(orStr(op.Range, op.Cell))
	if err != nil {
		return err
	}
	if err := w.fits(at); err != nil {
		return err
	}
	over, err := newStyleLayer(f, op)
	if err != nil {
		return err
	}
	for r := at.r1; r <= at.r2; r++ {
		for c := at.c1; c <= at.c2; {
			has, err := f.GetCellStyle(sheet, cellName(c, r))
			if err != nil {
				return err
			}
			to := c + 1 // (those beside it that have the same)
			for ; to <= at.c2; to++ {
				if s, err := f.GetCellStyle(sheet, cellName(to, r)); err != nil || s != has {
					break
				}
			}
			is, err := over.over(has)
			if err != nil {
				return err
			}
			if err := f.SetCellStyle(sheet, cellName(c, r), cellName(to-1, r), is); err != nil {
				return err
			}
			c = to
		}
	}
	said := ""
	for _, x := range []struct {
		what, given, is, like string
	}{
		{"color", op.Color, hexOf(op.Color), "write it as #RRGGBB"}, {"fill", op.Fill, hexOf(op.Fill), "write it as #RRGGBB"},
		{"align", op.Align, alignOf(op.Align), "there are left, center, right and justify"},
		{"numFmt", op.NumFmt, formatOf(op.NumFmt), "write one like #,##0.00, 0.0% or yyyy-mm-dd"},
	} {
		if x.given != "" && x.is == "" && (x.what == "numFmt" || !styleNone(x.given)) {
			said += fmt.Sprintf("; without its %s: %q is none, %s", x.what, x.given, x.like)
		}
	}
	w.say("styled %s!%s:%s%s", sheet, cellName(at.c1, at.r1), cellName(at.c2, at.r2), said)
	return nil
}

// styleLayer is what a style op gives, as a style of the workbook that has that
// alone (from), and for each style it was laid over what came of it.
type styleLayer struct {
	f     *excelize.File
	op    *sheetOp
	from  int
	made  map[int]int
	fonts map[int]int // the same for fonts, which many styles share
}

// haveStyles gives a workbook without any styles the plain ones.
func (b *bookParts) haveStyles() error {
	for _, r := range b.rels(b.main) {
		if strings.HasSuffix(r.Type, "/styles") && !r.External && b.key(r.Target) != "" {
			return nil
		}
	}
	v, _ := excelize.NewFile().Pkg.Load("xl/styles.xml")
	plain, _ := v.([]byte)
	_, err := b.add("xl/styles.xml", "/styles", "application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml", plain)
	return err
}

func newStyleLayer(f *excelize.File, op *sheetOp) (*styleLayer, error) {
	if s := f.Styles; s != nil { // (some programs leave out what they don't use)
		plain := excelize.NewFile().Styles
		if s.Fonts == nil || len(s.Fonts.Font) == 0 {
			s.Fonts = plain.Fonts
		}
		if s.Fills == nil || len(s.Fills.Fill) == 0 {
			s.Fills = plain.Fills
		}
		if s.Borders == nil || len(s.Borders.Border) == 0 {
			s.Borders = plain.Borders
		}
		if s.CellStyleXfs == nil || len(s.CellStyleXfs.Xf) == 0 {
			s.CellStyleXfs = plain.CellStyleXfs
		}
		if s.CellXfs == nil || len(s.CellXfs.Xf) == 0 {
			s.CellXfs = plain.CellXfs
		}
	}
	st := &excelize.Style{Font: &excelize.Font{Color: hexOf(op.Color), Size: min(max(op.Size, 1), 96)}, Alignment: &excelize.Alignment{Horizontal: alignOf(op.Align)}}
	st.Font.Bold, st.Font.Italic = op.Bold != nil && *op.Bold, op.Italic != nil && *op.Italic
	st.Alignment.WrapText = op.Wrap != nil && *op.Wrap
	if h := hexOf(op.Fill); h != "" {
		st.Fill = excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{h}}
	}
	if nf := formatOf(op.NumFmt); nf != "" {
		st.CustomNumFmt = &nf
	}
	if op.Border != nil && *op.Border {
		for _, side := range []string{"left", "right", "top", "bottom"} {
			st.Border = append(st.Border, excelize.Border{Type: side, Color: "CDD0D8", Style: 1})
		}
	}
	id, err := f.NewStyle(st)
	return &styleLayer{f: f, op: op, from: id, made: map[int]int{}, fonts: map[int]int{}}, err
}

// over is the style that has what the op gives, and the rest of style has.
func (l *styleLayer) over(has int) (int, error) {
	if is, ok := l.made[has]; ok {
		return is, nil
	}
	s, op := l.f.Styles, l.op
	if has < 0 || has >= len(s.CellXfs.Xf) {
		has = 0 // (one the workbook doesn't have)
	}
	x, from := s.CellXfs.Xf[has], s.CellXfs.Xf[l.from] // (copies)
	yes := true
	if op.Bold != nil || op.Italic != nil || op.Color != "" || op.Size > 0 {
		x.FontID, x.ApplyFont = l.font(x.FontID, *from.FontID), &yes
	}
	if op.Fill != "" && (styleNone(op.Fill) || hexOf(op.Fill) != "") {
		n := 0 // (which is no fill, in every workbook)
		if !styleNone(op.Fill) {
			n = *from.FillID
		}
		x.FillID, x.ApplyFill = &n, &yes
	}
	if formatOf(op.NumFmt) != "" {
		x.NumFmtID, x.ApplyNumberFormat = from.NumFmtID, &yes
	}
	if op.Border != nil {
		n := 0
		if *op.Border {
			n = *from.BorderID
		}
		x.BorderID, x.ApplyBorder = &n, &yes
	}
	if op.Align != "" || op.Wrap != nil {
		al := *from.Alignment
		if x.Alignment != nil {
			al = *x.Alignment
		}
		if styleNone(op.Align) || alignOf(op.Align) != "" {
			al.Horizontal = from.Alignment.Horizontal
		}
		if op.Wrap != nil {
			al.WrapText = *op.Wrap
		}
		x.Alignment, x.ApplyAlignment = &al, &yes
	}
	if len(s.CellXfs.Xf) >= excelize.MaxCellStyles {
		return 0, excelize.ErrCellStyles
	}
	s.CellXfs.Xf = append(s.CellXfs.Xf, x)
	s.CellXfs.Count = len(s.CellXfs.Xf)
	l.made[has] = s.CellXfs.Count - 1
	return s.CellXfs.Count - 1, nil
}

// font is font has with what the op gives, which font given is made of.
func (l *styleLayer) font(has *int, given int) *int {
	s, op := l.f.Styles.Fonts, l.op
	n := 0
	if has != nil && *has < len(s.Font) {
		n = *has
	}
	if is, ok := l.fonts[n]; ok {
		return &is
	}
	is, from := *s.Font[n], s.Font[given]
	if op.Bold != nil {
		is.B = from.B
	}
	if op.Italic != nil {
		is.I = from.I
	}
	if styleNone(op.Color) {
		is.Color = nil
	} else if hexOf(op.Color) != "" {
		is.Color = from.Color
	}
	if op.Size > 0 {
		is.Sz = from.Sz
	}
	s.Font = append(s.Font, &is)
	s.Count = len(s.Font)
	id := s.Count - 1
	l.fonts[n] = id
	return &id
}

func (w *sheetWriter) width(f *excelize.File, sheet string, op *sheetOp) error {
	a, b, _ := strings.Cut(strings.ToUpper(orStr(op.Cols, op.Range)), ":")
	b = orStr(b, a)
	if op.Width <= 0 {
		return fmt.Errorf("width needs width, in characters, like 18")
	}
	if err := f.SetColWidth(sheet, a, b, math.Max(1, math.Min(op.Width, 255))); err != nil {
		return err
	}
	w.say("width %s:%s = %g", a, b, op.Width)
	return nil
}

func (w *sheetWriter) height(f *excelize.File, sheet string, op *sheetOp) error {
	a, b, _ := strings.Cut(orStr(op.Rows, op.Range), ":")
	r1, err1 := strconv.Atoi(strings.TrimSpace(a))
	r2, err2 := strconv.Atoi(strings.TrimSpace(orStr(b, a)))
	if err1 != nil || err2 != nil {
		return fmt.Errorf("rows like \"1:3\"")
	}
	if op.Height <= 0 {
		return fmt.Errorf("height needs height, in points, like 24")
	}
	for r := min(r1, r2); r <= max(r1, r2) && r-min(r1, r2) < 10000; r++ {
		if err := f.SetRowHeight(sheet, r, math.Max(1, math.Min(op.Height, 409))); err != nil {
			return err
		}
	}
	w.say("height rows %s = %g", orStr(op.Rows, op.Range), op.Height)
	return nil
}

func (w *sheetWriter) freeze(f *excelize.File, sheet string, op *sheetOp) error {
	c, r, err := excelize.CellNameToCoordinates(strings.ToUpper(orStr(op.Cell, "A2")))
	if err != nil {
		return err
	}
	if c == 1 && r == 1 { // (a pane of nothing isn't one)
		if err := f.SetPanes(sheet, &excelize.Panes{}); err != nil {
			return err
		}
		w.say("nothing is frozen on %s", sheet)
		return nil
	}
	pane := "bottomLeft"
	if c > 1 && r > 1 {
		pane = "bottomRight"
	} else if c > 1 {
		pane = "topRight"
	}
	if err := f.SetPanes(sheet, &excelize.Panes{Freeze: true, XSplit: c - 1, YSplit: r - 1, TopLeftCell: cellName(c, r), ActivePane: pane}); err != nil {
		return err
	}
	w.say("froze above/left of %s", cellName(c, r))
	return nil
}

func (w *sheetWriter) filter(f *excelize.File, sheet string, op *sheetOp) error {
	at, err := parseRange(op.Range)
	if err != nil {
		return err
	}
	if t := w.state(sheet).tableWith(at); t != nil {
		return fmt.Errorf("%s is part of the table %s (%s), which has a filter of its own", at.name(), t.name, t.on.name())
	}
	if at.cells() == 1 {
		return fmt.Errorf("filter needs the cells that it is for with their header, like A1:D50")
	}
	if err := f.AutoFilter(sheet, at.name(), nil); err != nil {
		return err
	}
	// (excelize writes the sheet's name with its apostrophes as they are)
	i, err := f.GetSheetIndex(sheet)
	if err != nil {
		return err
	}
	names := f.WorkBook.DefinedNames
	for k := 0; k < len(names.DefinedName); k++ {
		if d := &names.DefinedName[k]; d.Name == "_xlnm._FilterDatabase" && d.LocalSheetID != nil && *d.LocalSheetID == i {
			if d.Data = sheetPrefix(sheet, "") + at.fixed(); !d.Hidden { // (one that it doesn't know again: it added another)
				names.DefinedName = slices.Delete(names.DefinedName, k, k+1)
				k--
			}
		}
	}
	// what the filter before this one hid is in sight again, as in Excel
	st, shown := w.state(sheet), 0
	for r := st.filter.r1 + 1; r <= st.filter.r2; r++ {
		if seen, err := f.GetRowVisible(sheet, r); err != nil {
			return err
		} else if !seen {
			if err := f.SetRowVisible(sheet, r, true); err != nil {
				return err
			}
			shown++
		}
	}
	said := ""
	if shown > 0 {
		w.wrote = append(w.wrote, sheetArea{sheet, st.filter}) // (SUBTOTAL counts them now)
		said = fmt.Sprintf("; %s that the filter before it hid", sheetCount(shown, "row is in sight", "rows are in sight"))
	}
	st.filter = xlsxRange{}
	w.say("filter on %s%s", op.Range, said)
	return nil
}
