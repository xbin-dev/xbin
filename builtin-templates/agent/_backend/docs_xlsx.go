// docs_xlsx.go — the agent's spreadsheet tools (D201): a workbook read into
// Markdown tables with its cell addresses and formulas (doc_read), changed in
// place by a list of operations that keeps every formatting it doesn't touch
// (sheet_write), and drawn as the HTML snapshot kept beside it.
//
// Reading is the viewer's (sheet_read.go, D442), so that the agent and the
// person see the same: its values, its number formats, and what formulas come
// to (sheet_calc.go), which is only said where it is certain. Writing is
// excelize's (BSD-3, pure Go), whose unzip limits bound what a hostile
// workbook can make it read. All of it runs in a process of its own
// (docproc.go): what a workbook can do to it ends that process alone.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"
)

const (
	xlsxMaxRows  = 200 // rows doc_read shows per call (range pages through)
	xlsxMaxCols  = 40
	xlsxMaxCells = 200_000 // cells one sheet_write may touch
	xlsxCalcTime = 20 * time.Second
)

// openXlsx opens a workbook from bytes, bounded.
func openXlsx(data []byte) (f *excelize.File, err error) {
	defer func() {
		if r := recover(); r != nil {
			f, err = nil, fmt.Errorf("the workbook doesn't open: %v", r)
		}
	}()
	f, err = excelize.OpenReader(bytes.NewReader(data), excelize.Options{
		UnzipSizeLimit: docMaxUnzipped, UnzipXMLSizeLimit: docMaxPart,
	})
	if err != nil {
		return nil, fmt.Errorf("the workbook doesn't open: %v", err)
	}
	return f, nil
}

// xlsxRange is a rectangle of cells, 1-based and inclusive.
type xlsxRange struct{ c1, r1, c2, r2 int }

func parseRange(s string) (xlsxRange, error) {
	s = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(s), "$", ""))
	a, b, ok := strings.Cut(s, ":")
	if !ok {
		b = a
	}
	c1, r1, err := excelize.CellNameToCoordinates(a)
	if err != nil {
		return xlsxRange{}, fmt.Errorf("bad range %q (like A1:F50)", s)
	}
	c2, r2, err := excelize.CellNameToCoordinates(b)
	if err != nil {
		return xlsxRange{}, fmt.Errorf("bad range %q (like A1:F50)", s)
	}
	return xlsxRange{min(c1, c2), min(r1, r2), max(c1, c2), max(r1, r2)}, nil
}

func cellName(c, r int) string { n, _ := excelize.CoordinatesToCellName(c, r); return n }
func colName(c int) string     { n, _ := excelize.ColumnNumberToName(c); return n }

// readXlsx: each sheet (or the one named) as a table — column letters
// across, row numbers down — its formulas listed below it, at most
// xlsxMaxRows × xlsxMaxCols cells per sheet unless a range asks for others.
func readXlsx(ctx context.Context, data []byte, sheet, rng string) (string, error) {
	b, err := openSheets(ctx, data)
	if err != nil {
		return "", err
	}
	var names []string
	for _, sh := range b.sheets {
		names = append(names, sh.Name)
	}
	if sheet != "" && !containsFold(names, sheet) {
		return "", fmt.Errorf("no sheet %q (sheets: %s)", sheet, strings.Join(names, ", "))
	}
	var out strings.Builder
	fmt.Fprintf(&out, "Workbook: %d sheet(s): %s\n\n", len(names), strings.Join(names, ", "))
	until := time.Now().Add(xlsxCalcTime)
	for i, sh := range b.sheets {
		if sheet != "" && !strings.EqualFold(sh.Name, sheet) {
			continue
		}
		if err := b.readSheet(ctx, data, sh); err != nil {
			return "", err
		}
		b.calculate(ctx, data, i, until)
		out.WriteString(b.sheetMarkdown(i, rng))
		b.held(i)
	}
	return out.String(), nil
}

func containsFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

// cellSaid is what the model reads for a cell: what Excel shows, but a number
// nobody gave a format with all its digits, since it may count on with it,
// and one that Excel shows as ### or, by its format, as nothing by its value.
func (b *viewBook) cellSaid(x viewCell) string {
	v, _ := b.looks.text(x)
	if x.kind == cellNumber && (b.looks.of(int(x.s)).num == nil || v == tooWide || strings.TrimSpace(v) == "") {
		return orStr(b.looks.exact(x, v), v)
	}
	return v
}

// filled is how far a sheet says something: a cell that only has a look
// isn't worth a row of the table.
func (d *sheetData) filled() (cols, rows int) {
	for i := range d.rows {
		for _, c := range d.cellsOf(&d.rows[i]) {
			if c.v != "" || c.f > 0 {
				cols, rows = max(cols, int(c.c)), max(rows, int(d.rows[i].r))
			}
		}
	}
	return cols, rows
}

func (b *viewBook) sheetMarkdown(i int, rng string) string {
	sh := b.sheets[i]
	d := sh.data
	hidden := ""
	if sh.Hidden {
		hidden = "hidden, "
	}
	if sh.Chart {
		return fmt.Sprintf("## Sheet: %s (%sa chart, no cells)\n\n", sh.Name, hidden)
	}
	cols, rows := d.filled()
	view := xlsxRange{1, 1, min(cols, xlsxMaxCols), min(rows, xlsxMaxRows)}
	if rng != "" {
		if r, err := parseRange(rng); err == nil {
			view = xlsxRange{r.c1, r.r1, min(r.c2, r.c1+xlsxMaxCols-1), min(r.r2, r.r1+xlsxMaxRows-1)}
		}
	}
	var out strings.Builder
	fmt.Fprintf(&out, "## Sheet: %s (%sused %s:%s, %d rows × %d columns)\n\n", sh.Name, hidden,
		cellName(1, 1), cellName(max(cols, 1), max(rows, 1)), rows, cols)
	if rows == 0 {
		out.WriteString("(empty)\n\n")
		return out.String()
	}
	out.WriteString("| |")
	for c := view.c1; c <= view.c2; c++ {
		out.WriteString(" " + colName(c) + " |")
	}
	out.WriteString("\n|---|" + strings.Repeat("---|", view.c2-view.c1+1) + "\n")
	var formulas []string
	more := 0
	for r := view.r1; r <= view.r2; r++ {
		fmt.Fprintf(&out, "| %d |", r)
		var cells []viewCell
		if row := d.row(r); row != nil {
			cells = d.cellsOf(row)
		}
		at := 0
		for c := view.c1; c <= view.c2; c++ {
			for at < len(cells) && int(cells[at].c) < c {
				at++
			}
			v := ""
			if at < len(cells) && int(cells[at].c) == c {
				x := cells[at]
				v = b.cellSaid(x)
				if x.f > 0 {
					fx := d.formula(x)
					is := v
					switch {
					case x.kind == cellNone:
						// (never an empty cell: that would read as nothing being there)
						v, is = "="+clip(fx, 80), "not calculated here"
					case x.how == fromBefore:
						is += " (as the file was saved: it may be out of date)"
					}
					if len(formulas) < 200 {
						formulas = append(formulas, fmt.Sprintf("%s =%s → %s", cellName(c, r), fx, is))
					} else {
						more++
					}
				}
			}
			out.WriteString(" " + strings.NewReplacer("|", `\|`, "\r", "", "\n", " ").Replace(v) + " |")
		}
		out.WriteString("\n")
	}
	if view.r2 < rows || view.c2 < cols {
		fmt.Fprintf(&out, "\n(showing %s:%s — pass range to read others, e.g. %s:%s)\n",
			cellName(view.c1, view.r1), cellName(view.c2, view.r2),
			cellName(view.c1, view.r2+1), cellName(view.c2, min(view.r2+xlsxMaxRows, max(view.r2+1, rows))))
	}
	if d.Cut {
		out.WriteString("\n(the sheet has more than is read here)\n")
	}
	if len(formulas) > 0 {
		out.WriteString("\nFormulas:\n")
		for _, l := range formulas {
			out.WriteString("- " + l + "\n")
		}
		if more > 0 {
			fmt.Fprintf(&out, "- … and %d more\n", more)
		}
	}
	if len(d.Merges) > 0 {
		var ms []string
		for _, m := range d.Merges[:min(len(d.Merges), 50)] {
			ms = append(ms, cellName(m[0], m[1])+":"+cellName(m[2], m[3]))
		}
		out.WriteString("\nMerged: " + strings.Join(ms, ", ") + "\n")
	}
	out.WriteString("\n")
	return out.String()
}

// --- sheet_write -------------------------------------------------------------

// sheetOp is one operation of sheet_write.
type sheetOp struct {
	Op      string          `json:"op"`
	Sheet   string          `json:"sheet"`
	Cell    string          `json:"cell"`
	Range   string          `json:"range"`
	Values  [][]any         `json:"values"`
	Value   json.RawMessage `json:"value"`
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

// sheetResult is what sheet_write reports.
type sheetResult struct {
	Done    []string `json:"done"`    // one line per op
	Results []string `json:"results"` // computed formula cells
}

// writeSheet applies ops to the workbook (nil data: a new one) and returns
// its bytes.
func writeSheet(ctx context.Context, data []byte, ops []sheetOp) (out []byte, res sheetResult, err error) {
	var f *excelize.File
	if data == nil {
		f = excelize.NewFile()
	} else if f, err = openXlsx(data); err != nil {
		return nil, res, err
	}
	defer f.Close()
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("the change failed inside the spreadsheet library: %v", r)
		}
	}()
	fresh := data == nil
	cur := f.GetSheetName(f.GetActiveSheetIndex())
	touched := 0
	var formulaCells [][2]string
	for i, op := range ops {
		sh := cur
		if op.Sheet != "" {
			sh = op.Sheet
			// a new workbook's first named sheet takes the place of Sheet1
			if fresh && i == 0 && op.Op != "add_sheet" && !containsFold(f.GetSheetList(), sh) {
				if err := f.SetSheetName(cur, sh); err != nil {
					return nil, res, err
				}
			}
			if !containsFold(f.GetSheetList(), sh) && op.Op != "add_sheet" {
				if _, err := f.NewSheet(sh); err != nil {
					return nil, res, fmt.Errorf("op %d: %v", i+1, err)
				}
				res.Done = append(res.Done, "added sheet "+sh)
			}
		}
		fail := func(e error) ([]byte, sheetResult, error) {
			return nil, res, fmt.Errorf("op %d (%s): %v", i+1, op.Op, e)
		}
		switch strings.ToLower(op.Op) {
		case "set":
			start := strings.ToUpper(orStr(op.Cell, "A1"))
			c0, r0, err := excelize.CellNameToCoordinates(start)
			if err != nil {
				return fail(err)
			}
			vals := op.Values
			if vals == nil && len(op.Value) > 0 {
				var v any
				if err := json.Unmarshal(op.Value, &v); err != nil {
					return fail(err)
				}
				vals = [][]any{{v}}
			}
			for dr, row := range vals {
				for dc, v := range row {
					if touched++; touched > xlsxMaxCells {
						return fail(fmt.Errorf("at most %d cells per call", xlsxMaxCells))
					}
					name := cellName(c0+dc, r0+dr)
					if s, ok := v.(string); ok && strings.HasPrefix(s, "=") && len(s) > 1 {
						if err := f.SetCellFormula(sh, name, s[1:]); err != nil {
							return fail(err)
						}
						formulaCells = append(formulaCells, [2]string{sh, name})
						continue
					}
					if err := setCell(f, sh, name, v); err != nil {
						return fail(err)
					}
				}
			}
			end := start
			if len(vals) > 0 {
				w := 0
				for _, r := range vals {
					w = max(w, len(r))
				}
				end = cellName(c0+max(w, 1)-1, r0+len(vals)-1)
			}
			res.Done = append(res.Done, fmt.Sprintf("set %s!%s:%s", sh, start, end))
		case "formula":
			fx := strings.TrimPrefix(strings.TrimSpace(op.Formula), "=")
			if fx == "" || op.Cell == "" {
				return fail(fmt.Errorf("formula needs cell and formula"))
			}
			if err := f.SetCellFormula(sh, strings.ToUpper(op.Cell), fx); err != nil {
				return fail(err)
			}
			formulaCells = append(formulaCells, [2]string{sh, strings.ToUpper(op.Cell)})
			res.Done = append(res.Done, fmt.Sprintf("formula %s!%s =%s", sh, strings.ToUpper(op.Cell), fx))
		case "style":
			r, err := parseRange(orStr(op.Range, op.Cell))
			if err != nil {
				return fail(err)
			}
			st := &excelize.Style{}
			if op.Bold != nil || op.Italic != nil || op.Color != "" || op.Size > 0 {
				st.Font = &excelize.Font{Color: hexOf(op.Color)}
				if op.Bold != nil {
					st.Font.Bold = *op.Bold
				}
				if op.Italic != nil {
					st.Font.Italic = *op.Italic
				}
				if op.Size > 0 && op.Size <= 96 {
					st.Font.Size = op.Size
				}
			}
			if h := hexOf(op.Fill); h != "" {
				st.Fill = excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{h}}
			}
			if op.NumFmt != "" {
				nf := op.NumFmt
				st.CustomNumFmt = &nf
			}
			if op.Align != "" || (op.Wrap != nil && *op.Wrap) {
				st.Alignment = &excelize.Alignment{Horizontal: strings.ToLower(op.Align), WrapText: op.Wrap != nil && *op.Wrap}
			}
			if op.Border != nil && *op.Border {
				for _, side := range []string{"left", "right", "top", "bottom"} {
					st.Border = append(st.Border, excelize.Border{Type: side, Color: "CDD0D8", Style: 1})
				}
			}
			id, err := f.NewStyle(st)
			if err != nil {
				return fail(err)
			}
			if err := f.SetCellStyle(sh, cellName(r.c1, r.r1), cellName(r.c2, r.r2), id); err != nil {
				return fail(err)
			}
			res.Done = append(res.Done, fmt.Sprintf("styled %s!%s:%s", sh, cellName(r.c1, r.r1), cellName(r.c2, r.r2)))
		case "width":
			a, b, _ := strings.Cut(strings.ToUpper(orStr(op.Cols, op.Range)), ":")
			if b == "" {
				b = a
			}
			if err := f.SetColWidth(sh, a, b, math.Max(1, math.Min(op.Width, 255))); err != nil {
				return fail(err)
			}
			res.Done = append(res.Done, fmt.Sprintf("width %s:%s = %g", a, b, op.Width))
		case "height":
			a, b, _ := strings.Cut(orStr(op.Rows, op.Range), ":")
			r1, err1 := strconv.Atoi(strings.TrimSpace(a))
			r2, err2 := strconv.Atoi(strings.TrimSpace(orStr(b, a)))
			if err1 != nil || err2 != nil {
				return fail(fmt.Errorf("rows like \"1:3\""))
			}
			for r := min(r1, r2); r <= max(r1, r2) && r-min(r1, r2) < 10000; r++ {
				if err := f.SetRowHeight(sh, r, math.Max(1, math.Min(op.Height, 409))); err != nil {
					return fail(err)
				}
			}
			res.Done = append(res.Done, fmt.Sprintf("height rows %s = %g", orStr(op.Rows, op.Range), op.Height))
		case "freeze":
			c, r, err := excelize.CellNameToCoordinates(strings.ToUpper(orStr(op.Cell, "A2")))
			if err != nil {
				return fail(err)
			}
			pane := "bottomLeft"
			if c > 1 && r > 1 {
				pane = "bottomRight"
			} else if c > 1 {
				pane = "topRight"
			}
			if err := f.SetPanes(sh, &excelize.Panes{Freeze: true, XSplit: c - 1, YSplit: r - 1, TopLeftCell: cellName(c, r), ActivePane: pane}); err != nil {
				return fail(err)
			}
			res.Done = append(res.Done, "froze above/left of "+cellName(c, r))
		case "merge":
			r, err := parseRange(op.Range)
			if err != nil {
				return fail(err)
			}
			if err := f.MergeCell(sh, cellName(r.c1, r.r1), cellName(r.c2, r.r2)); err != nil {
				return fail(err)
			}
			res.Done = append(res.Done, "merged "+op.Range)
		case "clear":
			r, err := parseRange(orStr(op.Range, op.Cell))
			if err != nil {
				return fail(err)
			}
			if (r.c2-r.c1+1)*(r.r2-r.r1+1) > xlsxMaxCells {
				return fail(fmt.Errorf("at most %d cells per call", xlsxMaxCells))
			}
			for rr := r.r1; rr <= r.r2; rr++ {
				for cc := r.c1; cc <= r.c2; cc++ {
					_ = f.SetCellFormula(sh, cellName(cc, rr), "")
					_ = f.SetCellValue(sh, cellName(cc, rr), nil)
				}
			}
			res.Done = append(res.Done, "cleared "+orStr(op.Range, op.Cell))
		case "filter":
			r, err := parseRange(op.Range)
			if err != nil {
				return fail(err)
			}
			if err := f.AutoFilter(sh, cellName(r.c1, r.r1)+":"+cellName(r.c2, r.r2), nil); err != nil {
				return fail(err)
			}
			res.Done = append(res.Done, "filter on "+op.Range)
		case "add_sheet":
			name := orStr(op.Name, op.Sheet)
			if name == "" {
				return fail(fmt.Errorf("add_sheet needs name"))
			}
			if _, err := f.NewSheet(name); err != nil {
				return fail(err)
			}
			res.Done = append(res.Done, "added sheet "+name)
			cur = name
		case "rename_sheet":
			if err := f.SetSheetName(orStr(op.From, sh), op.To); err != nil {
				return fail(err)
			}
			res.Done = append(res.Done, fmt.Sprintf("renamed sheet %s → %s", orStr(op.From, sh), op.To))
			if strings.EqualFold(cur, orStr(op.From, sh)) {
				cur = op.To
			}
		case "delete_sheet":
			name := orStr(op.Name, op.Sheet)
			if len(f.GetSheetList()) <= 1 {
				return fail(fmt.Errorf("a workbook keeps at least one sheet"))
			}
			if err := f.DeleteSheet(name); err != nil {
				return fail(err)
			}
			res.Done = append(res.Done, "deleted sheet "+name)
			cur = f.GetSheetName(f.GetActiveSheetIndex())
		case "chart":
			if err := addChart(f, sh, op); err != nil {
				return fail(err)
			}
			res.Done = append(res.Done, fmt.Sprintf("%s chart at %s!%s", orStr(op.Type, "col"), sh, strings.ToUpper(orStr(op.Cell, "H2"))))
		default:
			return fail(fmt.Errorf("unknown op (set, formula, style, width, height, freeze, merge, clear, filter, add_sheet, rename_sheet, delete_sheet, chart)"))
		}
		if op.Sheet != "" && strings.ToLower(op.Op) != "delete_sheet" && strings.ToLower(op.Op) != "rename_sheet" {
			cur = sh
		}
	}
	// Excel and LibreOffice recompute on open: a workbook written here has
	// no cached results for its formulas
	t := true
	_ = f.SetCalcProps(&excelize.CalcPropsOptions{FullCalcOnLoad: &t})
	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, res, err
	}
	res.Results = formulaResults(ctx, buf.Bytes(), formulaCells[:min(len(formulaCells), 100)])
	return buf.Bytes(), res, nil
}

// formulaResults says what the formulas in these cells (sheet, place) of a
// workbook come to.
func formulaResults(ctx context.Context, data []byte, cells [][2]string) (out []string) {
	if len(cells) == 0 {
		return nil
	}
	b, err := openSheets(ctx, data)
	if err != nil {
		return nil
	}
	until := time.Now().Add(xlsxCalcTime)
	for _, fc := range cells {
		is := "not calculated here"
		for i, sh := range b.sheets {
			if !strings.EqualFold(sh.Name, fc[0]) || b.readSheet(ctx, data, sh) != nil {
				continue
			}
			if !sh.data.calcDone {
				b.calculate(ctx, data, i, until)
			}
			if c := sh.data.at(cellRef(fc[1])); c != nil && c.kind != cellNone {
				is = b.cellSaid(*c)
			}
		}
		out = append(out, fmt.Sprintf("%s!%s → %s", fc[0], fc[1], is))
	}
	return out
}

func setCell(f *excelize.File, sh, name string, v any) error {
	switch x := v.(type) {
	case nil:
		_ = f.SetCellFormula(sh, name, "")
		return f.SetCellValue(sh, name, nil)
	case float64:
		if x == math.Trunc(x) && math.Abs(x) < 1e15 {
			return f.SetCellValue(sh, name, int64(x))
		}
		return f.SetCellValue(sh, name, x)
	case bool:
		return f.SetCellValue(sh, name, x)
	case string:
		return f.SetCellStr(sh, name, x)
	default:
		b, _ := json.Marshal(x)
		return f.SetCellStr(sh, name, string(b))
	}
}

func hexOf(s string) string {
	if m := hexColorRE.FindStringSubmatch(strings.TrimSpace(s)); m != nil {
		return strings.ToUpper(m[1])
	}
	return ""
}

func addChart(f *excelize.File, sh string, op sheetOp) error {
	types := map[string]excelize.ChartType{
		"col": excelize.Col, "column": excelize.Col, "bar": excelize.Bar, "line": excelize.Line,
		"pie": excelize.Pie, "area": excelize.Area, "scatter": excelize.Scatter, "doughnut": excelize.Doughnut,
		"col_stacked": excelize.ColStacked, "bar_stacked": excelize.BarStacked,
	}
	t, ok := types[strings.ToLower(orStr(op.Type, "col"))]
	if !ok {
		return fmt.Errorf("chart type: col, bar, line, pie, area, scatter, doughnut, col_stacked, bar_stacked")
	}
	if len(op.Series) == 0 {
		return fmt.Errorf("a chart needs series [{name, values}]")
	}
	ref := func(s string) string {
		if s == "" || strings.Contains(s, "!") {
			return s
		}
		r, err := parseRange(s)
		if err != nil {
			return s
		}
		q := "'" + strings.ReplaceAll(sh, "'", "''") + "'"
		return fmt.Sprintf("%s!$%s$%d:$%s$%d", q, colName(r.c1), r.r1, colName(r.c2), r.r2)
	}
	// a series' name in a chart is a cell: the header above its values when
	// it says the name (or no name was given), a cell named outright, else none
	name := func(s chartSeries) string {
		if strings.Contains(s.Name, "!") {
			return s.Name
		}
		if r, err := parseRange(s.Values); err == nil && r.r1 > 1 {
			hc := cellName(r.c1, r.r1-1)
			if v, _ := f.GetCellValue(sh, hc); s.Name == "" || strings.EqualFold(strings.TrimSpace(v), strings.TrimSpace(s.Name)) {
				return ref(hc)
			}
		}
		if _, _, err := excelize.CellNameToCoordinates(strings.ToUpper(s.Name)); err == nil {
			return ref(strings.ToUpper(s.Name))
		}
		return ""
	}
	ch := &excelize.Chart{Type: t, Title: excelize.ChartTitle{Paragraph: []excelize.RichTextRun{{Text: op.Title}}}}
	for _, s := range op.Series[:min(len(op.Series), 16)] {
		ch.Series = append(ch.Series, excelize.ChartSeries{Name: name(s), Categories: ref(op.Categories), Values: ref(s.Values)})
	}
	return f.AddChart(sh, strings.ToUpper(orStr(op.Cell, "H2")), ch)
}

// --- the preview ---------------------------------------------------------------

// xlsxPreviewHTML draws each sheet (at most 6, 120 rows × 30 columns) as a
// table, with the looks its cells have: a snapshot of the version it is kept
// with. (Files shows the workbook itself: sheet_http.go.)
func xlsxPreviewHTML(ctx context.Context, data []byte, title string) (string, error) {
	b, err := openSheets(ctx, data)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	out.WriteString(previewHead(title, `
table{border-collapse:collapse;font:13px/1.35 Arial,sans-serif;margin:0 0 28px;background:#fff;width:auto}
th,td{border:1px solid #CDD0D8;padding:3px 8px;white-space:nowrap;max-width:320px;overflow:hidden;text-overflow:ellipsis}
th{background:#E8E9EE;color:#4B4D5C;font-weight:600;position:sticky;top:0}
td.n{text-align:right;font-variant-numeric:tabular-nums}
th.r{text-align:right;min-width:28px}
td.fx{background:#F4F6FF}
h2{font:600 15px Arial,sans-serif;margin:18px 0 8px}
.wrap{overflow:auto}
.more{color:#4B4D5C;font:12px Arial,sans-serif;margin:-20px 0 24px}`))
	until := time.Now().Add(xlsxCalcTime)
	for i, sh := range b.sheets {
		if i >= 6 {
			fmt.Fprintf(&out, `<p class="more">… and %d more sheet(s)</p>`, len(b.sheets)-i)
			break
		}
		fmt.Fprintf(&out, "<h2>%s</h2>", html.EscapeString(sh.Name))
		if err := b.readSheet(ctx, data, sh); err != nil {
			return "", err
		}
		d := sh.data
		if d.Rows == 0 {
			out.WriteString(`<p class="more">(empty)</p>`)
			continue
		}
		b.calculate(ctx, data, i, until)
		b.sheetHTML(&out, d, min(d.Rows, 120), min(d.Cols, 30))
	}
	out.WriteString("</body></html>")
	return out.String(), nil
}

func (b *viewBook) sheetHTML(out *strings.Builder, d *sheetData, nr, nc int) {
	out.WriteString(`<div class="wrap"><table><thead><tr><th class="r"></th>`)
	for c := 1; c <= nc; c++ {
		out.WriteString("<th>" + colName(c) + "</th>")
	}
	out.WriteString("</tr></thead><tbody>")
	styles := map[string]cellLook{}
	for r := 1; r <= nr; r++ {
		fmt.Fprintf(out, `<tr><th class="r">%d</th>`, r)
		row := b.pageRow(d, r, styles)
		for c := 1; c <= nc; c++ {
			wide, tall := 1, 1
			if i := slices.IndexFunc(d.Merges, func(m rect) bool { return c >= m[0] && c <= m[2] && r >= m[1] && r <= m[3] }); i >= 0 {
				m := d.Merges[i]
				if c != m[0] || r != m[1] {
					continue
				}
				wide, tall = min(m[2], nc)-c+1, min(m[3], nr)-r+1
			}
			attrs := ""
			if wide > 1 {
				attrs += fmt.Sprintf(` colspan="%d"`, wide)
			}
			if tall > 1 {
				attrs += fmt.Sprintf(` rowspan="%d"`, tall)
			}
			if c > len(row) || row[c-1] == nil {
				out.WriteString("<td" + attrs + "></td>")
				continue
			}
			x := row[c-1]
			var cls []string
			if x.Kind == "n" {
				cls = append(cls, "n")
			}
			if x.Form != "" {
				cls = append(cls, "fx")
				attrs += ` title="=` + html.EscapeString(x.Form) + `"`
			}
			if len(cls) > 0 {
				attrs += ` class="` + strings.Join(cls, " ") + `"`
			}
			if st := lookCSS(styles[x.Style], x.Ink); st != "" {
				attrs += ` style="` + st + `"`
			}
			out.WriteString("<td" + attrs + ">" + html.EscapeString(x.Text) + "</td>")
		}
		out.WriteString("</tr>")
	}
	out.WriteString("</tbody></table></div>")
	if nr < d.Rows || nc < d.Cols {
		fmt.Fprintf(out, `<p class="more">showing %s:%s of %s:%s</p>`, "A1", cellName(nc, nr), "A1", cellName(d.Cols, d.Rows))
	}
}

// lookCSS is a cell's look on white paper. (Every colour in it is a hexColour.)
func lookCSS(l cellLook, ink string) string {
	st := ""
	if l.Bold || l.Heading {
		st += "font-weight:700;"
	}
	if l.Italic {
		st += "font-style:italic;"
	}
	if l.Fill != "" {
		st += "background:" + l.Fill + ";"
	}
	if ink = orStr(ink, l.Ink); ink != "" {
		st += "color:" + ink + ";"
	}
	if l.Across != "" {
		st += "text-align:" + l.Across + ";"
	}
	if l.Wrap {
		st += "white-space:pre-wrap;"
	}
	return st
}
