// sheet_write_chart.go — a chart put on a sheet (sheet_write). What it is made
// of is named as people name cells: B2:B9, =Data!$B$2:$B$9, B:B as far as the
// column goes, B1:D9 for a series from each column. A chart takes none of
// those but the second, without its =, and Excel calls a workbook damaged for
// the others.
package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

const chartMostSeries = 64 // of one chart

var chartTypes = map[string]excelize.ChartType{
	"col": excelize.Col, "column": excelize.Col, "bar": excelize.Bar, "line": excelize.Line,
	"pie": excelize.Pie, "area": excelize.Area, "scatter": excelize.Scatter, "doughnut": excelize.Doughnut,
	"col_stacked": excelize.ColStacked, "bar_stacked": excelize.BarStacked,
}

func (w *sheetWriter) chart(f *excelize.File, sheet string, op *sheetOp) error {
	t, ok := chartTypes[strings.ToLower(orStr(op.Type, "col"))]
	if !ok {
		return fmt.Errorf("chart type: col, bar, line, pie, area, scatter, doughnut, col_stacked, bar_stacked")
	}
	if len(op.Series) == 0 {
		return fmt.Errorf("a chart needs series [{name, values}]")
	}
	if p := w.state(sheet).part; p != "" && !strings.HasPrefix(p, "xl/worksheets/") { // (excelize would write down in the wrong place that it has one)
		return fmt.Errorf("a chart can't be put on %s here, since the program that wrote the workbook keeps the sheet in an unusual place: put it on a sheet of its own", sheet)
	}
	c := &chartMaker{w: w, f: f, sheet: sheet, ends: map[string]int{}}
	round := t == excelize.Pie || t == excelize.Doughnut
	ch := &excelize.Chart{Type: t, VaryColors: &round} // (a bar isn't another thing for each point)
	if op.Title != "" {
		ch.Title = excelize.ChartTitle{Paragraph: []excelize.RichTextRun{{Text: op.Title}}}
	}
	for i, s := range op.Series {
		if strings.TrimSpace(s.Values) == "" {
			return fmt.Errorf("series %d needs values, like B2:B9", i+1)
		}
		made, err := c.series(s)
		if err != nil {
			return err
		}
		ch.Series = append(ch.Series, made...)
	}
	if strings.TrimSpace(op.Categories) != "" {
		names, err := c.names(op.Categories)
		if err != nil {
			return err
		}
		for i := range ch.Series {
			ch.Series[i].Categories = names
		}
	}
	said := ""
	if n := len(ch.Series); n > chartMostSeries {
		ch.Series = ch.Series[:chartMostSeries]
		said = fmt.Sprintf(", with the first %d of its %d series", chartMostSeries, n)
	}
	at := strings.ToUpper(orStr(op.Cell, "H2"))
	if t == excelize.Scatter { // (without a colour of their own, points are seen in Excel alone)
		for i := range ch.Series {
			ch.Series[i].Marker = excelize.ChartMarker{Symbol: "circle", Size: 6, Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{pointColors[i%len(pointColors)]}}}
		}
	}
	if err := f.AddChart(sheet, at, ch); err != nil {
		return err
	}
	w.unasked = false
	w.say("%s chart at %s!%s%s", orStr(op.Type, "col"), sheet, at, said)
	return nil
}

// pointColors are those that Excel gives one series after the other.
var pointColors = []string{"5B9BD5", "ED7D31", "A5A5A5", "FFC000", "4472C4", "70AD47"}

// chartMaker finds the cells that a chart is to be made of.
type chartMaker struct {
	w     *sheetWriter
	f     *excelize.File
	sheet string // where it is put, and whose cells are meant where no other is named
	first struct {
		given, is xlsxRange // the values of its first series, and without the header that was given with them
	}
	ends map[string]int // what used has found
}

// openRange is B:B, or B2:B.
var openRange = regexp.MustCompile(`^([A-Z]{1,3})([0-9]*):([A-Z]{1,3})([0-9]*)$`)

// area reads one range of cells.
func (c *chartMaker) area(s string) (sheetArea, error) {
	at := sheetArea{sheet: c.sheet}
	s = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(s), "="))
	cells := s
	if i := strings.LastIndexByte(s, '!'); i >= 0 {
		name, last, ok := sheetsOf(s[:i+1])
		if !ok || last != "" {
			return at, fmt.Errorf("a chart can't be made of %q: its cells are on one sheet of this workbook", s)
		}
		if at.sheet = c.w.named(name); at.sheet == "" {
			return at, c.w.noSheet(name)
		}
		cells = s[i+1:]
	}
	r, err := parseRange(cells)
	if err == nil {
		at.xlsxRange = r
		return at, nil
	}
	m := openRange.FindStringSubmatch(strings.ToUpper(strings.ReplaceAll(cells, "$", "")))
	if m == nil {
		return at, fmt.Errorf("a chart can't be made of %q: write the cells like B2:B9, or 'My data'!B2:B9", s)
	}
	from, to := orStr(m[2], "1"), m[4]
	if to == "" {
		to = strconv.Itoa(c.used(at.sheet))
	}
	at.xlsxRange, err = parseRange(m[1] + from + ":" + m[3] + to)
	return at, err
}

// used is the last row of a sheet that has something in it.
func (c *chartMaker) used(sheet string) int {
	if c.ends[sheet] == 0 {
		rows, _ := c.f.GetRows(sheet)
		c.ends[sheet] = max(len(rows), 1)
	}
	return c.ends[sheet]
}

// text is what a cell has, where that is a text.
func (c *chartMaker) text(sheet string, col, row int) string {
	at := cellName(col, row)
	switch t, _ := c.f.GetCellType(sheet, at); t {
	case excelize.CellTypeSharedString, excelize.CellTypeInlineString:
		v, _ := c.f.GetCellValue(sheet, at)
		return strings.TrimSpace(v)
	}
	return ""
}

func (a sheetArea) inChart() string {
	return "'" + strings.ReplaceAll(a.sheet, "'", "''") + "'!" + a.fixed()
}

// ref is what a chart has for some cells: a range, several with commas between
// them, or a name that the workbook gives to some.
func (c *chartMaker) ref(s string) (string, error) {
	s = strings.TrimLeft(strings.TrimSpace(s), "= ")
	for _, d := range c.f.GetDefinedName() {
		if !strings.EqualFold(d.Name, s[strings.LastIndexByte(s, '!')+1:]) {
			continue
		}
		if on := c.w.named(d.Scope); on != "" { // (one that this sheet alone has)
			return "'" + strings.ReplaceAll(on, "'", "''") + "'!" + d.Name, nil
		}
		return "[0]!" + d.Name, nil
	}
	var all []string
	for _, x := range splitAreas(s) {
		a, err := c.area(x)
		if err != nil {
			return "", err
		}
		all = append(all, a.inChart())
	}
	if len(all) == 1 {
		return all[0], nil
	}
	return "(" + strings.Join(all, ",") + ")", nil
}

// splitAreas parts A1:A3,'x,y'!B1:B3, in brackets or not.
func splitAreas(s string) (out []string) {
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		s = s[1 : len(s)-1]
	}
	from, quoted := 0, false
	for i := range len(s) {
		if s[i] == '\'' {
			quoted = !quoted
		} else if s[i] == ',' && !quoted {
			out, from = append(out, s[from:i]), i+1
		}
	}
	return append(out, s[from:])
}

// names are what the points are called: beside the values of the first series,
// where whole columns are named, and without the header if those had one.
func (c *chartMaker) names(s string) (string, error) {
	a, err := c.area(s)
	if err != nil {
		return c.ref(s)
	}
	given, is := c.first.given, c.first.is
	if m := openRange.FindStringSubmatch(strings.ToUpper(s[strings.LastIndexByte(s, '!')+1:])); m != nil && m[2]+m[4] == "" && is.r1 > 0 {
		a.r1, a.r2 = is.r1, is.r2
	} else if a.r1 == given.r1 && a.r2 == given.r2 && a.c1 == a.c2 {
		a.r1 = is.r1
	} else if a.c1 == given.c1 && a.c2 == given.c2 && a.r1 == a.r2 {
		a.c1 = is.c1
	}
	return a.inChart(), nil
}

// series are those of one that was given: a block of cells is as many as it
// has columns, or rows where those are fewer, as in Excel. A text that they
// begin with is what they are called.
func (c *chartMaker) series(s chartSeries) (out []excelize.ChartSeries, err error) {
	a, err := c.area(s.Values)
	if err != nil { // (several ranges, or a name)
		v, other := c.ref(s.Values)
		if other != nil {
			return nil, err
		}
		return []excelize.ChartSeries{{Name: c.name(s.Name), Values: v}}, nil
	}
	wide, tall := a.c2-a.c1+1, a.r2-a.r1+1
	down := tall >= wide
	many := tall
	if down {
		many = wide
	}
	if many > 255 {
		return nil, fmt.Errorf("a chart can't be made of %s: that is %d series, and Excel has 255 at the most", a.name(), many)
	}
	for i := range many {
		one := a
		if down {
			one.c1, one.c2 = a.c1+i, a.c1+i
		} else {
			one.r1, one.r2 = a.r1+i, a.r1+i
		}
		switch head := one.cells() > 1 && c.text(one.sheet, one.c1, one.r1) != ""; {
		case head && down:
			one.r1++
		case head:
			one.c1++
		}
		if c.first.is.c1 == 0 {
			c.first.given, c.first.is = a.xlsxRange, one.xlsxRange
		}
		name := s.Name
		if many > 1 {
			name = ""
		}
		out = append(out, excelize.ChartSeries{Name: c.named(name, one), Values: one.inChart()})
	}
	return out, nil
}

// named is what a series is called: in a chart that is a cell. The header
// above its values, or before them where they stand in a row, when it says the
// name (or no name was given); a cell named outright; else the name as it was
// given, "in quotes" (sheet_store_charts.go writes that, for which excelize has
// no place).
func (c *chartMaker) named(name string, a sheetArea) string {
	head := sheetArea{a.sheet, xlsxRange{a.c1, a.r1 - 1, a.c1, a.r1 - 1}}
	if a.r1 == a.r2 && a.c1 < a.c2 {
		head.xlsxRange = xlsxRange{a.c1 - 1, a.r1, a.c1 - 1, a.r1}
	}
	if head.c1 > 0 && head.r1 > 0 {
		v, _ := c.f.GetCellValue(a.sheet, head.name())
		if name == "" || strings.EqualFold(strings.TrimSpace(v), strings.TrimSpace(name)) {
			return head.inChart()
		}
	}
	return c.name(name)
}

func (c *chartMaker) name(name string) string {
	a, err := c.area(name)
	if err == nil && a.cells() == 1 && (strings.ContainsAny(name, "!$=") || c.text(a.sheet, a.c1, a.r1) != "") {
		return a.inChart()
	}
	if name == "" {
		return ""
	}
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` // (Q1 is a quarter, where the cell Q1 has no text)
}
