package main

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"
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

// Ranges as people and models write them.
func TestDocsAskedRange(t *testing.T) {
	const cols, rows = 1 << 14, 1 << 20
	for s, want := range map[string]xlsxRange{
		"": {1, 1, cols, rows}, "A1:F50": {1, 1, 6, 50}, "A1 : F50": {1, 1, 6, 50}, " $b$7 ": {2, 7, 2, 7}, "F50:A1": {1, 1, 6, 50}, "B:D": {2, 1, 4, rows}, "D:B": {2, 1, 4, rows},
		"B5:D": {2, 5, 4, rows}, "5:9": {1, 5, cols, 9}, "7:7": {1, 7, cols, 7}, "C:C": {3, 1, 3, rows}, "XFD1048576": {cols, rows, cols, rows},
	} {
		if got, ok := askedRange(s); !ok || got != want {
			t.Errorf("%q: %v %v, want %v", s, got, ok, want)
		}
	}
	for _, s := range []string{"all", "C", "7", "A1:B2:C3", "A0", "XFE1", "A1048577", "5:B", "B:5", "A-1", "1:", ":", "B2,D4", "A:B5"} {
		if got, ok := askedRange(s); ok {
			t.Errorf("%q is no range: %v", s, got)
		}
	}
	data := bookOf(t, []string{counted(30), `<sheetData><row r="1"><c r="A1"><v>11</v></c></row></sheetData>`},
		[2]string{"xl/workbook.xml", `<workbook xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Log" r:id="rId1"/><sheet name="Ann's sums" r:id="rId2"/></sheets></workbook>`})
	mustContain(t, "columns", bookSaid(t, data, "Log", "B:C"), "| | B |\n|---|---|\n| 1 | 1 |\n", "| 30 | 2 |\n")
	mustContain(t, "rows", bookSaid(t, data, "Log", "29:40"), "| | A | B |\n|---|---|---|\n| 29 | 29 | 1 |\n| 30 | 30 | 2 |\n")
	if out := bookSaid(t, data, "", "'Ann''s sums'!A1"); !strings.Contains(out, "| 1 | 11 |") || strings.Contains(out, "## Sheet: Log") {
		t.Errorf("a range with its sheet: %s", out)
	}
	mustContain(t, "no range", bookSaid(t, data, "Log", "everything"), "30 rows × 2 columns)\n\n(\"everything\" is no range, like A1:F50, B:D or 5:9: this is how the sheet begins)\n\n| | A | B |\n")
	if _, err := readXlsx(context.Background(), data, "", "Nope!A1"); err == nil {
		t.Error("a sheet that isn't there")
	}
}

// The same through the tools, whose reader is a process of its own.
func TestDocReadInItsProcess(t *testing.T) {
	ag, _ := accessFixture(t)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, false)
	upload(t, ag, id, "book.xlsx", mimeXlsx, bookOf(t, []string{`<sheetData><row r="1"><c r="A1"><v>4111111111111111</v></c><c r="B1"><f>NOSUCH(A1)</f><v>5</v></c><c r="C1"><f>B1+1</f><v>6</v></c>` +
		`<c r="D1"><f>1+1</f></c><c r="BI1"><v>9</v></c></row></sheetData>`}, oldBook))
	upload(t, ag, id, "bank.csv", "text/csv", encoded(t, "windows-1250", "Opis;Kwota\nŻabka;-12,50\n"))
	run, err := ag.db.getRun(id)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range []func(string) (string, error){
		func(name string) (string, error) {
			return ag.runDocTool(context.Background(), run, Config{}, "doc_read", map[string]any{"path": name})
		},
		func(name string) (string, error) {
			return ag.runFileTool(context.Background(), run, Config{}, "file_read", map[string]any{"path": name})
		},
	} {
		out, err := tool("book.xlsx")
		if err != nil {
			t.Fatal(err)
		}
		mustContain(t, "the workbook", out, "(used A1:BI1, 1 rows × 61 columns)", "| 1 | 4111111111111111 | 5 (old?) | 6 (old?) | 2 |", "(old?: the result the file was saved with, which may be out of date)",
			"e.g. AO1:BI1)", "- B1 =NOSUCH(A1) → 5 (old?)\n- C1 =B1+1 → 6 (old?)\n- D1 =1+1 → 2\n")
		if out, err = tool("bank.csv"); err != nil {
			t.Fatal(err)
		}
		mustContain(t, "the table", out, "1 data row(s), 2 column(s); showing rows 1–1\n\n(the file doesn't say what its letters are in: they are read as windows-1250)\n\n| Opis | Kwota |\n| --- | --- |\n| Żabka | -12,50 |\n")
	}
}

// throughTool is doc_read of a session file, by the tool: its reader is a
// process of its own.
func throughTool(t *testing.T, name, mime string, data []byte) func(args map[string]any) string {
	t.Helper()
	ag, _ := accessFixture(t)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, false)
	upload(t, ag, id, name, mime, data)
	run, err := ag.db.getRun(id)
	if err != nil {
		t.Fatal(err)
	}
	return func(args map[string]any) string {
		t.Helper()
		all := map[string]any{"path": name}
		maps.Copy(all, args)
		out, err := ag.runDocTool(context.Background(), run, Config{}, "doc_read", all)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
}

// One sheet that can't be read costs nobody the others.
func TestDocsDamagedSheet(t *testing.T) {
	one := func(v int) string {
		return fmt.Sprintf(`<sheetData><row r="1"><c r="A1"><v>%d</v></c><c r="B1"><f>Sheet2!A1+1</f></c></row></sheetData>`, v)
	}
	const gone = "## Sheet: Sheet2 (its part of the file is damaged or missing: it can't be read)\n\n"
	data := bookOf(t, []string{one(11), "<worksheet><<< &&", one(33)})
	mustContain(t, "no XML", bookSaid(t, data, "", ""), "| 1 | 11 | =Sheet2!A1+1 |", gone, "| 1 | 33 | =Sheet2!A1+1 |")
	if _, err := readXlsx(context.Background(), data, "Sheet2", ""); err == nil {
		t.Error("the sheet alone is said to be read")
	}
	missing := bookOf(t, []string{one(11), one(22)}, [2]string{"xl/_rels/workbook.xml.rels", `<Relationships><Relationship Id="rId1" Type="http://x/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="http://x/worksheet" Target="worksheets/sheet9.xml"/></Relationships>`})
	mustContain(t, "no such part", throughTool(t, "book.xlsx", mimeXlsx, missing)(nil), "| 1 | 11 | =Sheet2!A1+1 |", gone)
}

// What an answer has no room for isn't read: of a workbook of twelve large
// sheets nine were, for nothing.
func TestDocsReadsNoFurther(t *testing.T) {
	var rows strings.Builder
	for range 200 {
		rows.WriteString("<row>" + strings.Repeat(`<c t="inlineStr"><is><t>some text</t></is></c>`, 12) + "</row>")
	}
	sheet := "<sheetData>" + rows.String() + "</sheetData>"
	data := bookOf(t, []string{sheet, sheet, sheet, sheet, sheet})
	b, err := openSheets(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	b.forModel = true
	out, err := b.markdown(context.Background(), data, "", "")
	if err != nil || len(out) <= docReadMaxChars {
		t.Fatalf("%d bytes, %v", len(out), err)
	}
	for i, sh := range b.sheets {
		if was := strings.Contains(out, "## Sheet: "+sh.Name+" "); was != (sh.data != nil) || was != (i < 2) {
			t.Errorf("%s: read %v, said %v", sh.Name, sh.data != nil, was)
		}
	}
	mustContain(t, "the end", docClip(out), "Workbook: 5 sheet(s): Sheet1, Sheet2, Sheet3, Sheet4, Sheet5\n", "…[cut at 48.0 KB — pass pages/slides/sheet/range/offset to read the rest]")
}

// A format that says nothing of how a number is to be shown takes none of its
// digits: @, which a column of order numbers has so that they stay as they
// are, and General with a colour or a language.
func TestDocsFormatsThatSayNothing(t *testing.T) {
	codes := []string{"@", "General", "General;[Red]-General", "[$-409]General", "General_)", "[>5]@;General", `General" pcs"`, "0", "0.00", "yyyy-mm-dd"}
	for v, want := range map[string]string{
		"4111111111111111":   strings.Repeat("| 4111111111111111 ", 6) + "| 4.11111E+15 pcs | 4111111111111110 | 4111111111111110.00 | 4111111111111111 |",
		"0.123456789012345":  strings.Repeat("| 0.123456789012345 ", 6) + "| 0.123456789 pcs | 0 | 0.12 | 1900-01-00 |",
		"-12345678.12345678": strings.Repeat("| -12345678.1234568 ", 6) + "| -12345678.12 pcs | -12345678 | -12345678.12 | -12345678.12345678 |",
		"0":                  strings.Repeat("| 0 ", 6) + "| 0 pcs | 0 | 0.00 | 1900-01-00 |",
		"-0.0":               strings.Repeat("| 0 ", 6) + "| 0 pcs | 0 | 0.00 | 1900-01-00 |",
		"1E-320":             strings.Repeat("| 0 ", 6) + "| ",
	} {
		cells := ""
		for i := range codes {
			cells += fmt.Sprintf(`<c s="%d"><v>%s</v></c>`, i+1, v)
		}
		mustContain(t, v, bookSaid(t, bookOf(t, []string{"<sheetData><row>" + cells + "</row></sheetData>"}, numberStyles(codes...)), "", ""), "| 1 "+want)
	}
}

// What Excel doesn't show of a sheet is said to be hidden, and only that.
func TestDocsHiddenAndCovered(t *testing.T) {
	var rows strings.Builder
	for r := 1; r <= 300; r++ {
		hide := ""
		if r > 2 && r < 6 || r == 8 || r > 100 && r%2 == 0 {
			hide = ` hidden="1"`
		}
		if r == 12 { // (nothing is in it that is asked for)
			rows.WriteString(`<row r="12" hidden="1"><c r="H12"><v>1</v></c></row>`)
			continue
		}
		fmt.Fprintf(&rows, `<row r="%d"%s><c r="A%d"><v>%d</v></c><c r="B%d"><v>1</v></c><c r="C%d"><f>A%d*2</f></c><c r="E%d"><v>5</v></c></row>`, r, hide, r, r, r, r, r, r)
	}
	data := bookOf(t, []string{`<cols><col min="2" max="3" width="9" hidden="1"/><col min="5" max="5" width="0" customWidth="1"/><col min="7" max="16384" width="9" hidden="1"/></cols><sheetData>` + rows.String() +
		`</sheetData><mergeCells><mergeCell ref="A1:C1"/><mergeCell ref="A7:A9"/><mergeCell ref="D50:D51"/><mergeCell ref="A250:B251"/></mergeCells>`})
	out := bookSaid(t, data, "", "A1:E20")
	mustContain(t, "hidden", out, "| 1 | 1 | 1 (covered) | 2 (covered) |  | 5 |\n| 2 | 2 | 1 | 4 |  | 5 |\n", "| 7 | 7 | 1 | 14 |  | 5 |\n| 8 | 8 (covered) | 1 | 16 |  | 5 |\n",
		"\n(covered: under a merged cell, where Excel doesn't show it)\n\n(hidden in Excel: columns B–C, E; rows 3–5, 8)\n", "- C1 =A1*2 → 2 (covered)\n", "\nMerged: A1:C1, A7:A9\n")
	mustContain(t, "many", bookSaid(t, data, "", "A101:A250"), "(hidden in Excel: rows 102, 104, 106, ", ", 158, 160, …)", "\nMerged: A250:B251\n")
	if out = bookSaid(t, data, "", "A10:A40"); strings.Contains(out, "idden") || strings.Contains(out, "overed") || strings.Contains(out, "Merged") {
		t.Errorf("none of it is there: %s", out)
	}
	// the same past what is kept of a sheet
	keepOnly(t, 40)
	if cut := bookSaid(t, data, "", "A101:A250"); !strings.Contains(cut, ", 158, 160, …)") || !strings.Contains(cut, "\nMerged: A250:B251\n") {
		t.Errorf("of a sheet that was cut: %s", cut)
	}
	// a hidden row that has nothing but what an array formula fills, one that has
	// nothing but a colour, and a covered formula without a result
	odd := bookOf(t, []string{`<sheetData><row r="1"><c r="A1"><f t="array" ref="A1:A3">NOSUCH(1)</f></c><c r="B1"><v>1</v></c><c r="C1"><f>NOSUCH(2)</f></c></row><row r="2" hidden="1"/><row r="3"><c r="B3"><v>3</v></c></row><row r="4" hidden="1"><c r="A4" s="1"/></row><row r="5"><c r="A5"><v>5</v></c></row></sheetData><mergeCells><mergeCell ref="B1:C1"/></mergeCells>`}, [2]string{"xl/styles.xml", yellowStyles})
	for _, keep := range []int{1000, 0} {
		viewMaxCells = keep
		mustContain(t, "odd ones", bookSaid(t, odd, "", ""), "| 1 | =NOSUCH(1) | 1 | =NOSUCH(2) (covered) |\n| 2 | =NOSUCH(1) |  |  |\n", "(hidden in Excel: row 2)", "- C1 =NOSUCH(2) → not calculated here (covered)\n")
	}
	var many strings.Builder
	for r := 1; r <= 60; r++ {
		fmt.Fprintf(&many, `<mergeCell ref="A%d:B%d"/>`, r, r)
	}
	mustContain(t, "many merged", bookSaid(t, bookOf(t, []string{counted(60) + "<mergeCells>" + many.String() + "</mergeCells>"}), "", ""), ", A50:B50 … and 10 more\n")
}

// A result of several lines is one in the list of formulas, as it is in the
// table: its second would read as the next formula.
func TestDocsResultsOnOneLine(t *testing.T) {
	out := bookSaid(t, bookOf(t, []string{`<sheetData><row r="1"><c r="A1" t="str"><f>T("x")</f><v>two` + "\n" + `- B7 =SUM(A1) → 500</v></c><c r="B1"><f>NOSUCH(` + "\n" + `1)</f></c></row></sheetData>`}), "", "")
	mustContain(t, "lines", out, "| 1 | two - B7 =SUM(A1) → 500 | =NOSUCH( 1) |\n", "- A1 =T(\"x\") → two - B7 =SUM(A1) → 500\n")
}

// A picture in a cell is #VALUE! to a program that doesn't know of such, and
// so it was said to be; nothing is calculated from it.
func TestDocsRichValues(t *testing.T) {
	sheet := `<sheetData><row r="1"><c r="A1" t="e" vm="1"><v>#VALUE!</v></c><c r="B1" t="e" vm="2"><f>_xlfn.IMAGE("https://example.com/a.png")</f><v>#VALUE!</v></c><c r="C1" t="e"><v>#VALUE!</v></c><c r="D1"><f>IFERROR(A1,0)</f></c><c r="E1"><f>IFERROR(C1,0)</f></c></row></sheetData>`
	for _, keep := range []int{1000, 0} {
		keepOnly(t, keep)
		out := bookSaid(t, bookOf(t, []string{sheet}), "", "")
		mustContain(t, "rich", out, "| 1 | "+richValue+" | "+richValue+" | #VALUE! | =IFERROR(A1,0) | ", `- B1 =IMAGE("https://example.com/a.png") → `+richValue+"\n")
		if keep > 0 {
			mustContain(t, "what is calculated", out, "- D1 =IFERROR(A1,0) → not calculated here\n- E1 =IFERROR(C1,0) → 0\n")
		}
	}
}

// Array formulas over areas too large to be laid out are looked for in each
// empty cell that is shown: only those that reach into what is shown. (A file
// of 6 MB with 600,000 of them kept doc_read until its time was over.)
func TestDocsManyLargeAreas(t *testing.T) {
	var b strings.Builder
	for r := 1; r <= 30_000; r++ {
		fmt.Fprintf(&b, `<row r="%d"><c r="Z%d"><f t="array" ref="Z%d:AZ%d">NOSUCH(%d)</f><v>1</v></c></row>`, r, r, r, r+3000, r)
	}
	data := packed(t, "<sheetData>"+b.String()+"</sheetData>")
	begun := time.Now()
	mustContain(t, "beside them", bookSaid(t, data, "", "A1:Y200"), "(used A1:AZ33000, 33000 rows × 52 columns)", "| 200 |  |  |")
	mustContain(t, "among them", bookSaid(t, data, "", "Z1:AB1"), "| 1 | 1 | =NOSUCH(1) | =NOSUCH(1) |\n")
	if took := time.Since(begun); took > 6*time.Second && !raceOn {
		t.Errorf("it took %v", took)
	}
}
