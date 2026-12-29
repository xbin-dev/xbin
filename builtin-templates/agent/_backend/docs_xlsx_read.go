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
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	xlsxMaxRows = 200 // rows doc_read shows per call (range pages through)
	xlsxMaxCols = 40
	xlsxMaxForm = 200 // formulas it lists of a sheet

	xlsxMaxMerged = 50 // merged cells
	xlsxMaxUnseen = 30 // and stretches of hidden rows, or columns

	oldResult   = " (old?)"    // after a result the file was saved with, and says itself that it may be from before a change
	coveredCell = " (covered)" // after what a file still has under a merged cell
)

// readXlsx: each sheet (or the one named) as a table — column letters
// across, row numbers down — its formulas listed below it, at most
// xlsxMaxRows × xlsxMaxCols cells per sheet unless a range asks for others.
func readXlsx(ctx context.Context, data []byte, sheet, rng string) (string, error) {
	b, err := openSheets(ctx, data)
	if err != nil {
		return "", err
	}
	b.forModel = true
	return b.markdown(ctx, data, sheet, rng)
}

func (b *viewBook) markdown(ctx context.Context, data []byte, sheet, rng string) (string, error) {
	if i := strings.LastIndexByte(rng, '!'); i >= 0 { // 'Q1 sales'!A1:F50
		if sheet == "" {
			sheet = strings.ReplaceAll(strings.Trim(strings.TrimSpace(rng[:i]), "'"), "''", "'")
		}
		rng = rng[i+1:]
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
	var bad error
	read := 0
	for i, sh := range b.sheets {
		if sheet != "" && !strings.EqualFold(sh.Name, sheet) {
			continue
		}
		if out.Len() > docReadMaxChars { // (an answer has no more: docClip)
			break
		}
		if err := b.readSheet(ctx, data, sh); err != nil {
			if bad = err; ctx.Err() != nil {
				return "", err
			}
			fmt.Fprintf(&out, "## Sheet: %s (its part of the file is damaged or missing: it can't be read)\n\n", sh.Name)
			continue
		}
		read++
		b.calculate(ctx, data, i, until)
		out.WriteString(b.sheetMarkdown(ctx, data, i, rng))
		b.calc = nil
		b.letGo()
		b.held(i)
	}
	if read == 0 && bad != nil {
		return "", bad
	}
	return out.String(), nil
}

// cellSaid is what the model reads for a cell: what Excel shows, but a number
// nobody gave a format with all its digits, since it may count on with it,
// and one that Excel shows as ### or, by its format, as nothing by its value.
func (b *viewBook) cellSaid(x viewCell) string {
	v, _ := b.looks.text(x)
	if x.kind == cellNumber && (b.looks.of(int(x.s)).num.saysNothing(x.v) || v == tooWide || strings.TrimSpace(v) == "") {
		return orStr(longWhole(x), orStr(b.looks.exact(x, v), v))
	}
	return v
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
	for _, h := range d.holes {
		cols, rows = max(cols, h[2]), max(rows, h[3])
	}
	return cols, rows
}

// wholeSheet is as large as a sheet can be.
var wholeSheet = xlsxRange{1, 1, sheetMostCol, sheetMostRow}

// askedRange is the cells a range names: A1:F50, B7, whole columns (B:D, or
// B5:D from a row on) or rows (5:9). Without one it is all of the sheet, and
// so it is for what is none (!ok).
func askedRange(s string) (r xlsxRange, ok bool) {
	all := wholeSheet
	if s = strings.ToUpper(strings.NewReplacer("$", "", " ", "").Replace(s)); s == "" {
		return all, true
	}
	from, to, two := strings.Cut(s, ":")
	if !two {
		to = from
	}
	c1, r1, ok1 := askedCorner(from)
	c2, r2, ok2 := askedCorner(to)
	if !ok1 || !ok2 || (c1 == 0) != (c2 == 0) || r1 == 0 && (r2 > 0 || !two) || c1 == 0 && !two { // ("all" is a column, and isn't meant)
		return all, false
	}
	if c1 == 0 {
		c1, c2 = all.c1, all.c2
	}
	if r2 == 0 {
		r1, r2 = max(r1, 1), all.r2
	}
	return xlsxRange{min(c1, c2), min(r1, r2), max(c1, c2), max(r1, r2)}, true
}

// askedCorner reads B5, B (r 0) or 5 (c 0).
func askedCorner(s string) (c, r int, ok bool) {
	i := 0
	for i < len(s) && s[i] >= 'A' && s[i] <= 'Z' {
		i++
	}
	if i > 0 {
		if c, _ = cellRef(s[:i] + "1"); c == 0 {
			return 0, 0, false
		}
	}
	if s[i:] == "" {
		return c, 0, c > 0
	}
	_, r = cellRef("A" + s[i:])
	return c, r, r > 0
}

// unfilled is a cell that an array formula too large to be laid out fills
// (fillArrays: these are such areas), where the file doesn't have it itself:
// nil elsewhere.
func (d *sheetData) unfilled(holes []rect, c, r int) *viewCell {
	for _, h := range holes {
		if !h.has(c, r) {
			continue
		}
		if x := d.at(h[0], h[1]); x != nil && x.f > 0 {
			return &viewCell{c: int32(c), f: x.f, kind: cellNone}
		}
	}
	return nil
}

// sheetMarkdown is the table of one sheet: how large it is, the cells of rng
// (or its first), and what is to be known of them.
func (b *viewBook) sheetMarkdown(ctx context.Context, data []byte, i int, rng string) string {
	sh := b.sheets[i]
	hidden := ""
	if sh.Hidden {
		hidden = "hidden, "
	}
	if sh.Chart {
		return fmt.Sprintf("## Sheet: %s (%sa chart, no cells)\n\n", sh.Name, hidden)
	}
	view, isRange := askedRange(rng)
	view.c2, view.r2 = min(view.c2, view.c1+xlsxMaxCols-1), min(view.r2, view.r1+xlsxMaxRows-1)
	d := b.part(ctx, data, sh, rect{view.c1, view.r1, view.c2, view.r2})
	end := cellName(max(d.cols, 1), max(d.rows, 1))
	var out strings.Builder
	if d.open == "" {
		fmt.Fprintf(&out, "## Sheet: %s (%sused A1:%s, %d rows × %d columns)\n\n", sh.Name, hidden, end, d.rows, d.cols)
	} else {
		fmt.Fprintf(&out, "## Sheet: %s (%sat least %d rows × %d columns: read as far as %s, %s)\n\n", sh.Name, hidden, d.rows, d.cols, end, d.open)
	}
	if !isRange && d.rows > 0 {
		fmt.Fprintf(&out, "(%q is no range, like A1:F50, B:D or 5:9: this is how the sheet begins)\n\n", clip(rng, 80))
	}
	view.c2, view.r2 = min(view.c2, d.cols), min(view.r2, d.rows) // (what is past the end is no row that is empty)
	if view.c2 < view.c1 || view.r2 < view.r1 {
		switch {
		case d.open != "":
			out.WriteString("(none of the cells asked for was read)\n\n")
		case d.rows == 0:
			out.WriteString("(empty)\n\n")
		default:
			fmt.Fprintf(&out, "(nothing there: the last cell is %s)\n\n", end)
		}
		return out.String()
	}
	over := view.among(d.Merges)
	said := b.table(&out, d.sheetData, view, over)
	if said.old {
		out.WriteString("\n(old?: the result the file was saved with, which may be out of date)\n")
	}
	if said.covered {
		out.WriteString("\n(covered: under a merged cell, where Excel doesn't show it)\n")
	}
	if h := d.unseen(view); h != "" {
		out.WriteString("\n(hidden in Excel: " + h + ")\n")
	}
	if view.r2 < d.rows || view.c2 < d.cols {
		next := xlsxRange{view.c1, view.r2 + 1, view.c2, min(view.r2+xlsxMaxRows, d.rows)}
		if view.r2 == d.rows { // only columns are missing
			next = xlsxRange{view.c2 + 1, view.r1, min(view.c2+xlsxMaxCols, d.cols), view.r2}
		}
		fmt.Fprintf(&out, "\n(showing %s:%s — pass range to read others, e.g. %s:%s)\n",
			cellName(view.c1, view.r1), cellName(view.c2, view.r2), cellName(next.c1, next.r1), cellName(next.c2, next.r2))
	}
	if len(said.formulas) > 0 {
		out.WriteString("\nFormulas:\n" + strings.Join(said.formulas, ""))
	}
	if len(over) > 0 {
		var ms []string
		for _, m := range over[:min(len(over), xlsxMaxMerged)] {
			ms = append(ms, cellName(m[0], m[1])+":"+cellName(m[2], m[3]))
		}
		out.WriteString("\nMerged: " + strings.Join(ms, ", "))
		if n := len(over) - xlsxMaxMerged; n > 0 {
			fmt.Fprintf(&out, " … and %d more", n)
		}
		out.WriteString("\n")
	}
	out.WriteString("\n")
	return out.String()
}

// among are those of all that have a cell in r.
func (r xlsxRange) among(all []rect) (some []rect) {
	for _, m := range all {
		if m.meets(rect{r.c1, r.r1, r.c2, r.r2}) {
			some = append(some, m)
		}
	}
	return some
}

// unseen names the columns of view, and the rows with something in them, that
// a person doesn't see in Excel: hidden by hand, or by a filter.
func (d *sheetData) unseen(view xlsxRange) string {
	hidden := func(from, to int, is func(int) bool, name func(int) string) (n int, spans []string) {
		for i := from; i <= to; i++ {
			if !is(i) {
				continue
			}
			a := i
			for i < to && is(i+1) {
				i++
			}
			if n += i - a + 1; i > a {
				spans = append(spans, name(a)+"–"+name(i))
			} else {
				spans = append(spans, name(a))
			}
		}
		if more := len(spans) - xlsxMaxUnseen; more > 0 {
			spans = append(spans[:xlsxMaxUnseen], "…")
		}
		return n, spans
	}
	var out []string
	if n, l := hidden(view.c1, view.c2, func(c int) bool {
		return slices.ContainsFunc(d.Widths, func(w span) bool { return w[2] == 0 && c >= w[0] && c <= w[1] })
	}, colName); n > 0 {
		out = append(out, "column"+plural(n)+" "+strings.Join(l, ", "))
	}
	if n, l := hidden(view.r1, view.r2, func(r int) bool {
		row := d.row(r)
		return row != nil && row.h == 0 && slices.ContainsFunc(d.cellsOf(row), func(c viewCell) bool {
			return int(c.c) >= view.c1 && int(c.c) <= view.c2 && (c.v != "" || c.f > 0) // (one with nothing in it is nobody's to miss)
		})
	}, strconv.Itoa); n > 0 {
		out = append(out, "row"+plural(n)+" "+strings.Join(l, ", "))
	}
	return strings.Join(out, "; ")
}

// tableSaid is what is to be said below a table of the cells in it.
type tableSaid struct {
	formulas []string // a line for each
	old      bool     // a result among them may be an old one
	covered  bool     // a value among them lies under a merged cell
}

// table writes the cells of view; over: the merged ones among them.
func (b *viewBook) table(out *strings.Builder, d *sheetData, view xlsxRange, over []rect) (said tableSaid) {
	out.WriteString("| |")
	for c := view.c1; c <= view.c2; c++ {
		out.WriteString(" " + colName(c) + " |")
	}
	out.WriteString("\n|---|" + strings.Repeat("---|", view.c2-view.c1+1) + "\n")
	line := strings.NewReplacer("\r", "", "\n", " ") // (a text of several would read as another row, or another formula)
	holes := view.among(d.holes)
	var more []int // the rows of the formulas that aren't listed
	for r := view.r1; r <= view.r2; r++ {
		fmt.Fprintf(out, "| %d |", r)
		for c := view.c1; c <= view.c2; c++ {
			x := d.at(c, r)
			if x == nil || x.v == "" && x.f == 0 {
				x = d.unfilled(holes, c, r)
			}
			if x == nil {
				out.WriteString("  |")
				continue
			}
			v, is, mark := line.Replace(b.cellSaid(*x)), "", ""
			switch is = v; {
			case x.kind == cellNone:
				// (never an empty cell: that would read as nothing being there)
				v, is = "="+clip(line.Replace(d.formula(*x)), 80), "not calculated here"
			case x.f > 0 && x.how == fromBefore:
				mark, said.old = oldResult, true
			}
			if v != "" && slices.ContainsFunc(over, func(m rect) bool { return m.has(c, r) && (c != m[0] || r != m[1]) }) {
				mark += coveredCell
				said.covered = true
			}
			if x.f > 0 && len(said.formulas) < xlsxMaxForm {
				said.formulas = append(said.formulas, fmt.Sprintf("- %s =%s → %s%s\n", cellName(c, r), d.formula(*x), is, mark))
			} else if x.f > 0 {
				more = append(more, r)
			}
			out.WriteString(" " + strings.ReplaceAll(v, "|", `\|`) + mark + " |")
		}
		out.WriteString("\n")
	}
	if n := len(more); n > 0 {
		rows := fmt.Sprintf("row %d", more[0])
		if more[n-1] > more[0] {
			rows = fmt.Sprintf("rows %d–%d", more[0], more[n-1])
		}
		said.formulas = append(said.formulas, fmt.Sprintf("- … and %d more in %s\n", n, rows))
	}
	return said
}
