// sheet_write_chart.go — a chart put on a sheet (sheet_write).
package main

import (
	"fmt"
	"strings"

	"github.com/xuri/excelize/v2"
)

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
	// area reads B2:B9, or Data!B2:B9, which is another sheet's
	area := func(s string) (on string, r xlsxRange, ok bool) {
		on = sheet
		if i := strings.LastIndexByte(s, '!'); i >= 0 {
			name, last, ok := sheetsOf(s[:i+1])
			if !ok || last != "" {
				return "", r, false
			}
			on, s = orStr(w.named(name), name), s[i+1:]
		}
		r, err := parseRange(s)
		return on, r, err == nil
	}
	ref := func(s string) string {
		on, r, ok := area(s)
		if !ok {
			return s
		}
		return "'" + strings.ReplaceAll(on, "'", "''") + "'!" + r.fixed()
	}
	// a series' name in a chart is a cell: the header above its values, or
	// before them where they stand in a row, when it says the name (or no name
	// was given); a cell named outright; else the name as it was given
	// (sheet_store_charts.go writes that, for which excelize has no place)
	name := func(s chartSeries) string {
		if strings.Contains(s.Name, "!") {
			return ref(s.Name)
		}
		if on, r, ok := area(s.Values); ok {
			hc := ""
			if r.r1 == r.r2 && r.c1 < r.c2 && r.c1 > 1 {
				hc = cellName(r.c1-1, r.r1)
			} else if r.r1 > 1 {
				hc = cellName(r.c1, r.r1-1)
			}
			if v, _ := f.GetCellValue(on, hc); hc != "" && (s.Name == "" || strings.EqualFold(strings.TrimSpace(v), strings.TrimSpace(s.Name))) {
				return ref(sheetPrefix(on, "") + hc)
			}
		}
		if _, _, err := excelize.CellNameToCoordinates(strings.ToUpper(s.Name)); err == nil {
			return ref(s.Name)
		}
		return s.Name
	}
	ch := &excelize.Chart{Type: t, Title: excelize.ChartTitle{Paragraph: []excelize.RichTextRun{{Text: op.Title}}}}
	for _, s := range op.Series[:min(len(op.Series), 16)] {
		ch.Series = append(ch.Series, excelize.ChartSeries{Name: name(s), Categories: ref(op.Categories), Values: ref(s.Values)})
	}
	at := strings.ToUpper(orStr(op.Cell, "H2"))
	if err := f.AddChart(sheet, at, ch); err != nil {
		return err
	}
	w.unasked = false
	w.say("%s chart at %s!%s", orStr(op.Type, "col"), sheet, at)
	return nil
}
