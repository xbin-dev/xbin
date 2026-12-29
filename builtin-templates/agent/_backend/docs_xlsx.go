// docs_xlsx.go — the agent's spreadsheet tools (D201): a workbook read into
// Markdown tables with its cell addresses and formulas (doc_read), and drawn
// as the HTML snapshot kept beside one that was written. Writing is
// sheet_write.go's.
//
// Reading is the viewer's (sheet_read.go, D442), so that the agent and the
// person see the same: its values, its number formats, and what formulas come
// to (sheet_calc.go), which is only said where it is certain. All of it runs
// in a process of its own (docproc.go): what a workbook can do to it ends that
// process alone.
package main

import (
	"bytes"
	"context"
	"fmt"
	"html"
	"slices"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"
)

const (
	xlsxMaxRows  = 200 // rows doc_read shows per call (range pages through)
	xlsxMaxCols  = 40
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
