package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func widthOf(d *sheetData, c int) int {
	for _, w := range d.Widths {
		if c >= w[0] && c <= w[1] {
			return w[2]
		}
	}
	return d.Width
}

// column is a sheet with the values in column A (by style 0) and, in B, C…,
// those of the styles after it.
func numberSheet(cols ...[]string) string {
	var b strings.Builder
	b.WriteString("<sheetData>")
	for r := range cols[0] {
		fmt.Fprintf(&b, `<row r="%d">`, r+1)
		for c, col := range cols {
			if r < len(col) {
				fmt.Fprintf(&b, `<c r="%s%d" s="%d"><v>%s</v></c>`, colName(c+1), r+1, c, col[r])
			}
		}
		b.WriteString("</row>")
	}
	b.WriteString("</sheetData>")
	return b.String()
}

func numberStyles(codes ...string) [2]string {
	fmts, xfs := "", `<xf/>`
	for i, c := range codes {
		fmts += fmt.Sprintf(`<numFmt numFmtId="%d" formatCode="%s"/>`, 170+i, strings.ReplaceAll(c, `"`, "&quot;"))
		xfs += fmt.Sprintf(`<xf numFmtId="%d"/>`, 170+i)
	}
	return [2]string{"xl/styles.xml", `<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><numFmts>` + fmts + `</numFmts><fonts><font/></fonts><fills><fill/></fills><borders><border/></borders><cellXfs>` + xfs + `</cellXfs></styleSheet>`}
}

// A column has room for the longest of its numbers as they are shown, however
// long the file has them.
func TestNumbersAreNeverCut(t *testing.T) {
	odd := []string{"0.5600000000000001", "0.30000000000000004", "1250000.5", "98000.25", "12.5"}
	cols := [][]string{ // (each with a larger number before a longer one)
		odd, // 0.56 has the most digits in the file, 1250000.5 when shown
		odd,
		{"45413", "45332"}, // May 2 and February 10
		{"-0.5600000000000001", "-1250000.5", "3"}, // below zero
		{"1000000", "999999", "5"},                 // 1.0M and 1000.0K
		{"0.0700000000000001", "0", "0.12"},        // zero has words of its own
		{"0.2000000000000001", "0.123456", "0.1"},  // places that aren't always there
		{"1", "0.5600000000000001", "0.05"},        // 100%
	}
	styles := numberStyles("#,##0.00", "mmmm d, yyyy", "#,##0.00;[Red]-#,##0.00", `[>=1000000]0.0,,"M";[>=1000]0.0,"K";0`, `0.0;-0.0;"nothing yet"`, "0.0#####", "0%")
	p, d := firstPage(t, bookOf(t, []string{numberSheet(cols...)}, styles))
	for _, row := range p.Cells {
		for c, x := range row {
			if x == nil {
				continue
			}
			if w, need := widthOf(d, c+1), 7*len(x.Text)+12; w < need {
				t.Errorf("column %d is %d wide, %s takes %d", c+1, w, x.Text, need)
			}
		}
	}
	if w := widthOf(d, 1); w != 7*len("1250000.5")+fitPad {
		t.Errorf("column A is %d wide: no more than its longest number takes", w)
	}
	// in a cell of several rows, and in the largest type
	_, d = firstPage(t, bookOf(t, []string{`<sheetData><row r="1"><c r="A1"><v>1234567890123</v></c><c r="B1"><v>5</v></c><c r="C1"><v>1234567890123</v></c></row><row r="3"><c r="A3"><v>1</v></c></row></sheetData><mergeCells><mergeCell ref="A1:A3"/><mergeCell ref="C1:F1"/></mergeCells>`}))
	if a, c := widthOf(d, 1), widthOf(d, 3); a < 13*7 || c != d.Width {
		t.Errorf("merged downwards %d wide, across %d", a, c)
	}
	if got := textRoom("$ 1,234,567,890.00", &cellLook{Size: 48}, true); got < 18*7*26/10 {
		t.Errorf("a total in large type takes %d", got)
	}
	// a width of the file's own is kept where the numbers fit, and made larger where one doesn't
	_, d = firstPage(t, bookOf(t, []string{`<cols><col min="1" max="1" width="4" customWidth="1"/><col min="2" max="2" width="30" customWidth="1"/></cols>` + numberSheet(cols[0], cols[1])}, styles))
	if a, b := widthOf(d, 1), widthOf(d, 2); a < 7*len("1250000.5") || b != widthPx(30) {
		t.Errorf("columns set to 4 and 30 characters are %d and %d wide", a, b)
	}
}

func TestTextRoom(t *testing.T) {
	plain, large := &cellLook{}, &cellLook{Size: 22}
	for _, c := range []struct {
		s      string
		look   *cellLook
		number bool
		want   int
	}{
		{"1,234.5", plain, true, 49}, // (in a number a comma counts as a digit)
		{"100%", plain, true, 32},
		{"1234", large, true, 56},
		{"1234", &cellLook{Indent: 2}, true, 46},
		{"illicit", plain, false, 37},
		{"北京", plain, false, 22},
		{"one\nthree\nto", plain, false, 31}, // its longest line
	} {
		if got := textRoom(c.s, c.look, c.number); got != c.want {
			t.Errorf("%q takes %d, want %d", c.s, got, c.want)
		}
	}
}

// A long text is measured as far as a column can get, and wraps as far as a
// row does: it may stand in every cell of a sheet.
func TestLongTextsAreMeasuredOnce(t *testing.T) {
	long := strings.Repeat("x", 4*viewMaxText)
	t0 := time.Now()
	for range 200_000 {
		textRoom(long, &cellLook{}, false)
		wrapped(long, 30)
	}
	if took := time.Since(t0); took > 5*time.Second {
		t.Errorf("200,000 times a text of %d characters: %v", len(long), took)
	}
	for _, c := range []struct {
		s    string
		wide int
		want int
	}{{"", 10, 1}, {"0123456789", 10, 1}, {"0123456789a", 10, 2}, {"a\nb\n", 10, 3}, {"zażółć gęślą", 6, 2}, {long, 10, fitLines}, {strings.Repeat("\n", 99), 10, fitLines}} {
		if got := wrapped(c.s, c.wide); got != c.want {
			t.Errorf("%.20q in %d: %d lines, want %d", c.s, c.wide, got, c.want)
		}
	}
}

// There is an end to writing numbers out to measure them. A column whose
// numbers weren't all measured has the most room there is: none is cut.
func TestFitWork(t *testing.T) {
	l := newSheetLooks(nil, nil, false)
	l.known[1] = &styleLook{num: parseFormat("0.##")}
	f, work := colFit{}, l.known[1].num.work+generalWork
	f.addNumber(l, viewCell{s: 1, kind: cellNumber, v: "12345"}, &work)
	if f.number != 6*7 || work != 0 { // (12345.)
		t.Errorf("the first takes %d, %d left", f.number, work)
	}
	f.addNumber(l, viewCell{s: 1, kind: cellNumber, v: "1"}, &work)
	if f.number != numMax {
		t.Errorf("what isn't measured gets %d", f.number)
	}
	// a sheet of a million and a half dates with their times is measured
	if per := parseFormat(`dd\.mm\.yyyy\ hh:mm:ss`).work + generalWork; per*viewMaxCells > fitWork*11/10 {
		t.Errorf("a date with a time takes %d", per)
	}
}

// Asked again, once more of its formulas are known, a sheet gets wider
// columns and nothing twice.
func TestFitTwice(t *testing.T) {
	_, d := firstPage(t, bookOf(t, []string{`<sheetData><row r="1" ht="30"><c r="A1"><v>1</v></c></row><row r="2"><c r="A2"><v>2</v></c></row></sheetData>`}))
	heights := fmt.Sprint(d.Heights)
	d.cells[1].v, d.fitted = "123456789012", false
	(&viewBook{looks: newSheetLooks(nil, nil, false)}).fit(d)
	if fmt.Sprint(d.Heights) != heights || widthOf(d, 1) < 7*12 {
		t.Errorf("heights %v (were %s), column A %d", d.Heights, heights, widthOf(d, 1))
	}
}
