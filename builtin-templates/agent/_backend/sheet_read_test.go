package main

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Two styles: nothing, and a yellow fill.
const yellowStyles = `<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><fonts count="1"><font/></fonts><fills count="3"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill><fill><patternFill patternType="solid"><fgColor rgb="FFFFFF00"/></patternFill></fill></fills><borders count="1"><border/></borders><cellXfs count="2"><xf/><xf fillId="2" applyFill="1"/></cellXfs></styleSheet>`

// firstPage is what the first sheet begins with, and the sheet.
func firstPage(t *testing.T, data []byte) (*sheetPage, *sheetData) {
	t.Helper()
	b, pages, err := openWhole(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	return pages[0][0], b.sheets[0].data
}

func firstCell(t *testing.T, data []byte) pageCell {
	t.Helper()
	p, _ := firstPage(t, data)
	if len(p.Cells) == 0 || len(p.Cells[0]) == 0 || p.Cells[0][0] == nil {
		return pageCell{}
	}
	return *p.Cells[0][0]
}

// t="str" alone doesn't say that a formula's result is an empty text: the
// file has to have it.
func TestFormulaWithoutResult(t *testing.T) {
	cell := func(v string) pageCell {
		return firstCell(t, bookOf(t, []string{`<sheetData><row r="1"><c r="A1" t="str"><f>NOSUCH(1)</f>` + v + `</c></row></sheetData>`}))
	}
	if c := cell(""); !c.None || c.Text != "=NOSUCH(1)" {
		t.Errorf("no result: %+v", c)
	}
	for _, v := range []string{"<v></v>", "<v/>"} {
		if c := cell(v); c.None || c.Text != "" {
			t.Errorf("%s is an empty text: %+v", v, c)
		}
	}
}

// What XML has no place for is left out, and what comes after it isn't lost.
func TestXMLWithBadCharacters(t *testing.T) {
	four := `<sheetData><row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c><c r="C1" t="s"><v>2</v></c><c r="D1" t="s"><v>3</v></c></row></sheetData>`
	for name, two := range map[string]string{
		"written as a number": "tw&#11;o",
		"in hexadecimal":      "tw&#x1F;o",
		"as it is":            "tw\x0bo",
		"no character at all": "tw\uFFFFo",
	} {
		t.Run(name, func(t *testing.T) {
			wantTexts(t, bookOf(t, []string{four}, [2]string{"xl/sharedStrings.xml", "<sst><si><t>one &amp; &#x142;</t></si><si><t>" + two + "</t></si><si><t>three</t></si><si><t>four</t></si></sst>"}),
				[]string{"one & ł", "two", "three", "four"})
		})
	}
	t.Run("half of a letter", func(t *testing.T) {
		wantTexts(t, bookOf(t, []string{"<sheetData><row><c t=\"str\"><v>za\xc5</v></c><c><v>2</v></c></row></sheetData>"}), []string{"za\uFFFD", "2"})
	})
	t.Run("rows that break off between two are told of", func(t *testing.T) {
		if _, d := firstPage(t, bookOf(t, []string{`<worksheet><sheetData><row r="1"><c r="A1"><v>1</v></c></row>`})); !d.Cut || d.Rows != 1 {
			t.Errorf("cut %v, %d rows", d.Cut, d.Rows)
		}
	})
	t.Run("texts that break off are told of", func(t *testing.T) {
		p, d := firstPage(t, bookOf(t, []string{four}, [2]string{"xl/sharedStrings.xml", "<sst><si><t>one</t></si><si><t>two</t></si><si><t>th"}))
		if !d.Cut || p.Cells[0][1].Text != "two" {
			t.Errorf("cut %v, %+v", d.Cut, p.Cells[0][1])
		}
	})
}

func TestXMLEncodings(t *testing.T) {
	sheet := func(encoding, text string) []byte {
		x := `<?xml version="1.0" encoding="` + encoding + `"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>` + text + `</t></is></c></row></sheetData></worksheet>`
		return bookOf(t, []string{"<sheetData/>"}, [2]string{"xl/worksheets/sheet1.xml", x})
	}
	wantTexts(t, sheet("ISO-8859-1", "Z\xfcrich"), []string{"Zürich"})
	wantTexts(t, sheet("windows-1250", "\xa3\xf3d\x9f"), []string{"Łódź"})
	wantTexts(t, sheet("UTF-8", "Łódź"), []string{"Łódź"})
	wantTexts(t, sheet("utf-16", "Łódź"), []string{"Łódź"}) // (it says so and isn't: .NET's string writers)
	wantTexts(t, sheet("no-such-thing", "Łódź"), []string{"Łódź"})
	// the workbook's own part too
	main := `<?xml version="1.0" encoding="ISO-8859-1"?><workbook xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Z` + "\xfc" + `rich" r:id="rId1"/></sheets></workbook>`
	b, err := openSheets(context.Background(), bookOf(t, []string{"<sheetData/>"}, [2]string{"xl/workbook.xml", main}))
	if err != nil || b.sheets[0].Name != "Zürich" {
		t.Errorf("%v %+v", err, b)
	}
}

// The sheet a workbook opens at is counted among all of them, the ones that
// aren't shown here too.
func TestActiveSheet(t *testing.T) {
	const rel = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/"
	book := func(active int) *viewBook {
		b, err := openSheets(context.Background(), bookOf(t, []string{"<sheetData/>", "<sheetData/>", "<sheetData/>"},
			[2]string{"xl/workbook.xml", fmt.Sprintf(`<workbook xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><bookViews><workbookView activeTab="%d"/></bookViews><sheets><sheet name="Macro" r:id="rId1"/><sheet name="First" r:id="rId2"/><sheet name="Second" r:id="rId3"/></sheets></workbook>`, active)},
			[2]string{"xl/_rels/workbook.xml.rels", `<Relationships><Relationship Id="rId1" Type="http://schemas.microsoft.com/office/2006/relationships/xlMacrosheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="` + rel + `worksheet" Target="worksheets/sheet2.xml"/><Relationship Id="rId3" Type="` + rel + `worksheet" Target="worksheets/sheet3.xml"/></Relationships>`}))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	for active, want := range []string{"First", "First", "Second", "First"} { // (the macros aren't shown, and there is no fourth)
		if b := book(active); b.sheets[b.active].Name != want {
			t.Errorf("activeTab %d opens %s, want %s", active, b.sheets[b.active].Name, want)
		}
	}
}

// A file can name one sheet half a million times: all of them went with every
// page.
func TestSheetsWithoutEnd(t *testing.T) {
	b, err := openSheets(context.Background(), bookOf(t, []string{"<sheetData/>"},
		[2]string{"xl/workbook.xml", `<workbook xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><bookViews><workbookView activeTab="4000"/></bookViews><sheets>` + strings.Repeat(`<sheet name="`+strings.Repeat("S", 1000)+`" r:id="rId1"/>`, docMaxEntries+1) + `</sheets></workbook>`}))
	if err != nil || len(b.sheets) != docMaxEntries || b.active != 0 || len(b.sheets[0].Name) > 300 {
		t.Fatalf("%v, %d sheets, opens at %d, a name of %d", err, len(b.sheets), b.active, len(b.sheets[0].Name))
	}
}

// A cell without a fill in a column or a row that has one is without it.
func TestClearedCell(t *testing.T) {
	p, d := firstPage(t, bookOf(t, []string{`<cols><col min="2" max="2" width="9" style="1"/></cols><sheetData>
		<row r="1"><c r="A1"><v>1</v></c><c r="B1"/><c r="C1"><v>3</v></c></row>
		<row r="2"><c r="A2"><v>1</v></c><c r="C2"><v>3</v></c></row>
		<row r="3" s="1" customFormat="1"><c r="A3"><v>1</v></c><c r="B3"/><c r="C3"><v>3</v></c></row>
		<row r="4"><c r="Z4"/></row></sheetData>`}, [2]string{"xl/styles.xml", yellowStyles}))
	fill := func(r int) string {
		if c := p.Cells[r-1][1]; c != nil {
			return p.Styles[c.Style].Fill
		}
		return ""
	}
	if fill(1) != "" || fill(2) != "#FFFF00" || fill(3) != "" {
		t.Errorf("column B: %q, %q, %q", fill(1), fill(2), fill(3))
	}
	if d.Rows != 3 || d.Cols != 3 {
		t.Errorf("%d rows of %d: an empty cell that shows nothing makes a sheet no larger", d.Rows, d.Cols)
	}
}

// A file can say the same column a million times, and put a million cells in
// a row.
func TestSheetReadBounds(t *testing.T) {
	var b strings.Builder
	b.WriteString("<cols>")
	for range 300_000 {
		b.WriteString(`<col min="1" max="1024" style="1"/>`)
	}
	b.WriteString(`</cols><sheetData>`)
	for r := 1; r <= 200; r++ {
		fmt.Fprintf(&b, `<row r="%d"><c r="A%d"><v>1</v></c><c r="AZ%d"><v>1</v></c></row>`, r, r, r)
	}
	b.WriteString("</sheetData>")
	data := bookOf(t, []string{b.String()}, [2]string{"xl/styles.xml", yellowStyles})
	t0 := time.Now()
	p, d := firstPage(t, data)
	if took := time.Since(t0); took > 5*time.Second {
		t.Errorf("it took %v", took)
	}
	if len(d.colStyles) != viewMaxCols+1 || p.Styles[p.Cells[0][30].Style].Fill != "#FFFF00" {
		t.Errorf("a column's look: %d of them, %+v", len(d.colStyles), p.Cells[0][30])
	}
	r := sheetReader{b: &viewBook{looks: newSheetLooks(nil, nil, false)}, d: &sheetData{cells: make([]viewCell, viewMaxCells), rows: make([]viewRow, 1)}}
	col := xml.StartElement{Attr: []xml.Attr{{Name: xml.Name{Local: "min"}, Value: "1"}, {Name: xml.Name{Local: "max"}, Value: "1024"}, {Name: xml.Name{Local: "width"}, Value: "20"}}}
	for range 3 * viewMaxCols {
		r.startCol(col)
	}
	if n := len(r.d.Widths); n > 2*viewMaxCols {
		t.Errorf("%d widths are kept of %d columns", n, viewMaxCols)
	}
	r.cell, r.hasValue = viewCell{c: 1}, true
	r.value.WriteString("7")
	if r.endCell(); len(r.d.cells) != viewMaxCells || !r.d.Cut {
		t.Error("a row goes on past what is kept of a sheet")
	}
}

// A quarter of a megabyte can become a quarter of a gigabyte when it is
// inflated, which took nine seconds to go through: what grows further than any
// workbook does isn't read to its end, and that is said.
func TestSheetSwells(t *testing.T) {
	first, last := `<row r="1"><c r="A1"><v>1</v></c><c r="B1"><v>2</v></c>`, `</row><row r="2"><c r="A2"><v>3</v></c></row>`
	p, d := firstPage(t, bookOf(t, []string{"<sheetData>" + first + strings.Repeat("<c/>", 10<<20) + last + "</sheetData>"}))
	if !d.Cut || d.Rows != 1 || len(p.Cells[0]) != 2 || p.Cells[0][1].Text != "2" {
		t.Errorf("cut %v, %d rows, %d cells in the first", d.Cut, d.Rows, len(p.Cells[0]))
	}
	open := func(parts ...[2]string) error {
		_, err := openSheets(context.Background(), bookOf(t, []string{"<sheetData/>"}, parts...))
		return err
	}
	styles := func(more string) [2]string {
		return [2]string{"xl/styles.xml", `<styleSheet><cellXfs><xf/>` + more + `</cellXfs></styleSheet>`}
	}
	blank := strings.Repeat(" ", 20<<20)
	if err := open([2]string{"xl/sharedStrings.xml", "<sst>" + blank + "</sst>"}); err != errSheetBig {
		t.Errorf("its texts: %v", err)
	}
	if err := open(styles(blank)); err != errSheetBig { // (without its styles its dates would be numbers)
		t.Errorf("its styles: %v", err)
	}
	if err := open(styles(strings.Repeat("<xf/>", viewMaxStyles+1))); err != errSheetBig {
		t.Errorf("more styles than there are: %v", err)
	}
	if err := open(styles(strings.Repeat(`<xf numFmtId="0" fontId="0" fillId="0" borderId="0"/>`, 64_000))); err != nil { // (as many as Excel has, one like the other)
		t.Errorf("64,000 styles: %v", err)
	}
}

// A file can name one part a thousand times, and each time it was read again.
func TestSheetPartsOnce(t *testing.T) {
	const rel = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/"
	many := func(kind, target string) string {
		var b strings.Builder
		for i := range 500 {
			fmt.Fprintf(&b, `<Relationship Id="%s%d" Type="%s%s" Target="%s"/>`, kind, i, rel, kind, target)
		}
		return b.String()
	}
	data := bookOf(t, []string{`<sheetData><row r="1"><c r="A1" t="s"><v>1</v></c></row></sheetData>`},
		[2]string{"xl/_rels/workbook.xml.rels", `<Relationships><Relationship Id="rId1" Type="` + rel + `worksheet" Target="worksheets/sheet1.xml"/>` + many("sharedStrings", "sharedStrings.xml") + `</Relationships>`},
		[2]string{"xl/sharedStrings.xml", "<sst><si><t>a</t></si><si><t>b</t></si></sst>"},
		[2]string{"xl/worksheets/_rels/sheet1.xml.rels", "<Relationships>" + many("table", "../tables/table1.xml") + many("drawing", "../drawings/drawing1.xml") + "</Relationships>"},
		[2]string{"xl/tables/table1.xml", `<table ref="A1:B4">` + strings.Repeat("<table/>", 1000) + `</table>`},
		[2]string{"xl/drawings/drawing1.xml", `<wsDr><pic/><sp/><sp/>` + strings.Repeat("<a/>", 1000) + `</wsDr>`})
	b, _, err := openWhole(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.strings) != 2 {
		t.Errorf("%d texts", len(b.strings))
	}
	if d := b.sheets[0].data; len(d.heads) != 1 || d.Pictures != 1 || d.Shapes != 2 {
		t.Errorf("%d header rows, %d pictures, %d shapes", len(d.heads), d.Pictures, d.Shapes)
	}
}

// A row in two parts is one row, wherever its parts are.
func TestRowInParts(t *testing.T) {
	wantTexts(t, bookOf(t, []string{`<sheetData><row r="2"><c r="B2"><v>4</v></c></row><row r="2"><c r="A2"><v>3</v></c></row><row r="1"><c r="C1"><v>2</v></c><c r="A1"><v>1</v></c></row><row r="2"><c r="C2"><v>5</v></c></row></sheetData>`}),
		[]string{"1", "", "2"}, []string{"3", "4", "5"})
}

// A row need not say which one it is, and then its cells do.
func TestRowsWithoutNumbers(t *testing.T) {
	wantTexts(t, bookOf(t, []string{`<sheetData><row><c r="A1"><v>1</v></c></row><row><c r="B3"><v>2</v></c><c><v>3</v></c></row><row><c><v>4</v></c></row></sheetData>`}),
		[]string{"1"}, []string{}, []string{"", "2", "3"}, []string{"4"})
	wantTexts(t, bookOf(t, []string{`<sheetData><row><c r="A3"><v>3</v></c></row><row><c r="A2"><v>2</v></c></row><row r="1"><c r="A1"><v>1</v></c></row></sheetData>`}),
		[]string{"1"}, []string{"2"}, []string{"3"})
}

func TestBooleansAndHiddenColumns(t *testing.T) {
	data := bookOf(t, []string{`<cols><col min="2" max="2" width="0" customWidth="1"/></cols><sheetData><row r="1"><c r="A1" t="b"><v>TRUE</v></c><c r="B1" t="b"><v>true</v></c><c r="C1" t="b"><v>0</v></c></row></sheetData>`})
	wantTexts(t, data, []string{"TRUE", "TRUE", "FALSE"})
	if _, d := firstPage(t, data); widthOf(d, 2) != 0 || widthOf(d, 1) == 0 {
		t.Errorf("a column without a width isn't hidden: %v", d.Widths)
	}
}

// The process that reads a document begins before all of this program does:
// what the reader needs has to be there by then, and without a file.
func TestSheetInItsProcess(t *testing.T) {
	ask := func(name, kind string, data []byte) sheetPage {
		t.Helper()
		var said sheetSaid
		var p sheetPage
		if _, err := docOnce(context.Background(), docFile{Name: name, data: data}, personsTurn, "sheet", sheetAsk{Kind: kind, Sheet: -1, From: 1}, &said); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(said.Answer, &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	p := ask("a.xlsx", "xlsx", bookOf(t, []string{`<sheetData><row r="1"><c r="A1"><v>1</v></c><c r="B1" s="1"><v>45291.99999996528</v></c></row></sheetData>`}, numberStyles("[$-pl-PL]d mmmm yyyy")))
	if c := p.Cells[0][1]; c.Text != "31 grudnia 2023" || c.Exact != "2023-12-31 23:59:59.997" {
		t.Errorf("a date: %+v", c)
	}
	p = ask("a.xlsx", "xlsx", bookOf(t, []string{`<sheetData><row r="1"><c r="A1"><v>1</v></c><c r="B1"><v>2.5</v></c><c r="C1"><f>ROUND(SUM(A1:B1),0)</f></c><c r="D1"><f>IF(MOD(A1,2)=0,"even","odd")</f></c></row></sheetData>`}))
	if c := p.Cells[0]; c[2].Text != "4" || c[3].Text != "odd" {
		t.Errorf("formulas: %+v %+v", c[2], c[3])
	}
	if p := ask("a.csv", "csv", []byte("a;\xa3\xf3d\x9f\n1;2\n")); p.Cells[0][1].Text != "Łódź" {
		t.Errorf("a table: %+v", p.Cells[0][1])
	}
}

// One tag of millions of names is a few kilobytes in a file and gigabytes in
// the decoder: nothing is read from there on.
func TestSheetTagTooLarge(t *testing.T) {
	row := `<row r="1"><c r="A1"><v>1</v></c></row>`
	names := `<x ` + strings.Repeat("a ", 100*docMaxNames) + `/>`
	for where, sheet := range map[string]string{
		"after the cells":   `<sheetData>` + row + `</sheetData>` + names,
		"among the cells":   `<sheetData>` + row + names + `<row r="2"/></sheetData>`,
		"before the cells":  names + `<sheetData>` + row + `</sheetData>`,
		"in the first cell": `<sheetData><row r="1"><c r="A1">` + names + `<v>1</v></c></row></sheetData>`,
	} {
		data := bookOf(t, []string{sheet})
		var was, is runtime.MemStats
		runtime.ReadMemStats(&was)
		b, _, err := openWhole(context.Background(), data)
		runtime.ReadMemStats(&is)
		if mb := (is.TotalAlloc - was.TotalAlloc) >> 20; mb > 40 {
			t.Errorf("%s: it took %d MB", where, mb)
		}
		if d := b.sheets[0].data; where == "after the cells" && (err != nil || len(d.cells) != 1) || where == "among the cells" && err == nil && (len(d.cells) != 1 || !d.Cut) {
			t.Errorf("%s: %v %+v", where, err, d)
		}
	}
	long := `<sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>` + strings.Repeat("a ", 15000) + `</t></is></c></row></sheetData><x y="` + strings.Repeat("a", 3*docMaxNames) + `"/>`
	if _, _, err := openWhole(context.Background(), bookOf(t, []string{long})); err != nil {
		t.Fatalf("a long text and a long value are no long tag: %v", err)
	}
}

// What is as it should be is taken as it stands, not copied; what isn't
// comes out the same either way.
func TestXMLText(t *testing.T) {
	fine := []byte("<a b=\"&#10;&#x20AC;\">żółw \U0001F600&amp;</a>")
	if got := xmlText(append([]byte("\uFEFF<?xml version='1.0' encoding='UTF-8'?>"), fine...)); string(got) != string(fine) {
		t.Fatalf("%s", got)
	}
	if got := xmlText(fine); &got[0] != &fine[0] {
		t.Error("it was copied")
	}
	for in, want := range map[string]string{
		"<a>\x0bx&#11;y&#x1F;\uFFFE</a>": "<a>xy</a>",
		"<a>\xc5</a>":                    "<a>\uFFFD</a>",
		"<?xml version=\"1.0\" encoding=\"windows-1250\"?><a>\xb3\xf3d\x9f</a>": "<a>łódź</a>",
		"\xff\xfe<\x00a\x00/\x00>\x00":                                          "<a/>",
	} {
		if got := string(xmlText([]byte(in))); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
