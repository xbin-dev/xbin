package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// bookSaid is what doc_read says of a workbook.
func bookSaid(t *testing.T, data []byte, sheet, rng string) string {
	t.Helper()
	out, err := readXlsx(context.Background(), data, sheet, rng)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// An order's number is said as the file has it, however long: the 15 digits
// Excel shows of it are another order's. What has a format is what Excel shows.
func TestDocsLongWholeNumbers(t *testing.T) {
	cells := ""
	for i, v := range []string{"4111111111111111", "-1234567890123456", "4.111111111111111E15", "9007199254740991", "9007199254740993", "123456789012345", "1234567890123456.5", "1E+15"} {
		cells += fmt.Sprintf(`<c r="%s"><v>%s</v></c>`, cellName(i+1, 1), v)
	}
	cells += `<c r="I1" s="1"><v>4111111111111111</v></c><c r="J1"><f>A1+1</f></c><c r="K1"><f>NOSUCH(1)</f><v>4111111111111111</v></c>`
	data := bookOf(t, []string{`<sheetData><row r="1">` + cells + `</row></sheetData>`}, numberStyles("#,##0"))
	mustContain(t, "long numbers", bookSaid(t, data, "", ""), "| 1 | 4111111111111111 | -1234567890123456 | 4111111111111111 | 9007199254740991 | 9.00719925474099E+15 | 123456789012345 | 1.23456789012346E+15 | 1000000000000000 "+
		"| 4,111,111,111,111,110 | 4.11111111111111E+15 | 4111111111111111 |")
}

// oldBook is the workbook part of a file that is to be calculated when it is
// opened: the results it has may be from before a change.
var oldBook = [2]string{"xl/workbook.xml", `<workbook xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Sheet1" r:id="rId1"/></sheets><calcPr fullCalcOnLoad="1"/></workbook>`}

// A result that may be an old one says so where it stands, not only in the
// list of formulas, which ends long before a large table does and says where.
func TestDocsOldResults(t *testing.T) {
	var rows strings.Builder
	for r := 1; r <= 250; r++ {
		fmt.Fprintf(&rows, `<row r="%d"><c r="A%d"><v>%d</v></c><c r="B%d"><f>NOSUCH(A%d)</f><v>%d</v></c><c r="C%d"><f>A%d+1</f><v>7</v></c></row>`, r, r, r, r, r, 100+r, r, r)
	}
	out := bookSaid(t, bookOf(t, []string{"<sheetData>" + rows.String() + "</sheetData>"}, oldBook), "", "")
	mustContain(t, "old results", out, "| 1 | 1 | 101 (old?) | 2 |", "| 200 | 200 | 300 (old?) | 201 |\n\n(old?: the result the file was saved with, which may be out of date)\n",
		"- B1 =NOSUCH(A1) → 101 (old?)\n", "- C100 =A100+1 → 101\n- … and 200 more in rows 101–200\n")
	full := strings.Repeat("<row>"+strings.Repeat("<c><f>1+1</f></c>", xlsxMaxCols)+"</row>", xlsxMaxForm/xlsxMaxCols)
	mustContain(t, "one more", bookSaid(t, bookOf(t, []string{"<sheetData>" + full + "<row><c><f>1+1</f></c></row></sheetData>"}), "", ""), "- … and 1 more in row 6\n")
	// none that is old
	out = bookSaid(t, bookOf(t, []string{"<sheetData>" + strings.ReplaceAll(rows.String(), "NOSUCH(", "SUM(") + "</sheetData>"}, oldBook), "", "A1:B101")
	if strings.Contains(out, "old?") || strings.Contains(out, "more in") {
		t.Errorf("%s", clip(out, 9000))
	}
}

// The next range is one with something in it: what wasn't shown.
func TestDocsNextRange(t *testing.T) {
	sheet := func(cols, rows int) []byte {
		var b strings.Builder
		for r := 1; r <= rows; r++ {
			b.WriteString("<row>" + strings.Repeat("<c><v>1</v></c>", cols) + "</row>")
		}
		return bookOf(t, []string{"<sheetData>" + b.String() + "</sheetData>"})
	}
	for _, c := range []struct {
		cols, rows int
		rng, want  string
	}{
		{61, 10, "", "(showing A1:AN10 — pass range to read others, e.g. AO1:BI10)"},
		{100, 10, "", "(showing A1:AN10 — pass range to read others, e.g. AO1:CB10)"},
		{3, 500, "", "(showing A1:C200 — pass range to read others, e.g. A201:C400)"},
		{3, 500, "A401:C500", ""},
		{3, 500, "B401:B500", "(showing B401:B500 — pass range to read others, e.g. C401:C500)"},
		{61, 300, "", "(showing A1:AN200 — pass range to read others, e.g. A201:AN300)"},
		{61, 10, "AO1:BI10", ""},
	} {
		if out := bookSaid(t, sheet(c.cols, c.rows), "", c.rng); c.want == "" && strings.Contains(out, "(showing") || !strings.Contains(out, c.want) {
			t.Errorf("%d x %d, %q:\n%s", c.cols, c.rows, c.rng, out[len(out)-min(len(out), 200):])
		}
	}
}
