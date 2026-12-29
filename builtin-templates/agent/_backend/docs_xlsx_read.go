// docs_xlsx_read.go — a workbook as the model reads it (doc_read, D201): each
// sheet as a Markdown table with the places of its cells, and its formulas
// with what they come to.
//
// Reading is the viewer's (sheet_read.go, D442), so that the agent and the
// person see the same: its values, its number formats, and what formulas come
// to (sheet_calc.go), which is only said where it is certain. It runs in a
// process of its own (docproc.go).
package main

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

const (
	xlsxMaxRows = 200 // rows doc_read shows per call (range pages through)
	xlsxMaxCols = 40
	xlsxMaxForm = 200 // formulas it lists of a sheet

	oldResult = " (old?)" // after a result the file was saved with, and says itself that it may be from before a change
)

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

// cellSaid is what the model reads for a cell: what Excel shows, but a number
// nobody gave a format with all its digits, since it may count on with it,
// and one that Excel shows as ### or, by its format, as nothing by its value.
func (b *viewBook) cellSaid(x viewCell) string {
	v, _ := b.looks.text(x)
	if x.kind == cellNumber && (b.looks.of(int(x.s)).num == nil || v == tooWide || strings.TrimSpace(v) == "") {
		return orStr(longWhole(x), orStr(b.looks.exact(x, v), v))
	}
	return v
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
	escape := strings.NewReplacer("|", `\|`, "\r", "", "\n", " ")
	var formulas []string
	var more []int // the rows of those that aren't listed
	old := false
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
						v += oldResult
						is, old = v, true
					}
					if len(formulas) < xlsxMaxForm {
						formulas = append(formulas, fmt.Sprintf("%s =%s → %s", cellName(c, r), fx, is))
					} else {
						more = append(more, r)
					}
				}
			}
			out.WriteString(" " + escape.Replace(v) + " |")
		}
		out.WriteString("\n")
	}
	if old {
		out.WriteString("\n(old?: the result the file was saved with, which may be out of date)\n")
	}
	if view.r2 < rows || view.c2 < cols {
		next := xlsxRange{view.c1, view.r2 + 1, view.c2, min(view.r2+xlsxMaxRows, rows)}
		if view.r2 >= rows { // only columns are missing
			next = xlsxRange{view.c2 + 1, view.r1, min(view.c2+xlsxMaxCols, cols), view.r2}
		}
		fmt.Fprintf(&out, "\n(showing %s:%s — pass range to read others, e.g. %s:%s)\n",
			cellName(view.c1, view.r1), cellName(view.c2, view.r2), cellName(next.c1, next.r1), cellName(next.c2, next.r2))
	}
	if d.Cut {
		out.WriteString("\n(the sheet has more than is read here)\n")
	}
	if len(formulas) > 0 {
		out.WriteString("\nFormulas:\n")
		for _, l := range formulas {
			out.WriteString("- " + l + "\n")
		}
		if n := len(more); n > 0 {
			rows := fmt.Sprintf("row %d", more[0])
			if more[n-1] > more[0] {
				rows = fmt.Sprintf("rows %d–%d", more[0], more[n-1])
			}
			fmt.Fprintf(&out, "- … and %d more in %s\n", n, rows)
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
