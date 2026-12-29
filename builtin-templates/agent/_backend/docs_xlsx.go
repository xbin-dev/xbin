// docs_xlsx.go — the agent's spreadsheet tools (D201): a workbook read into
// Markdown tables with its cell addresses and formulas (doc_read:
// docs_xlsx_read.go), changed in place by a list of operations (sheet_write:
// sheet_write.go), and drawn as the HTML snapshot kept beside one that was
// written.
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

const xlsxCalcTime = 20 * time.Second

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

func containsFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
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
