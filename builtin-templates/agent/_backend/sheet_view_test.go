package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

// bookOf is a workbook as other programs write one: its sheets' XML and
// whatever other parts are given, which replace the ones made here.
func bookOf(tb testing.TB, sheets []string, parts ...[2]string) []byte {
	tb.Helper()
	const rel = `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`
	main, rels := "", ""
	all := [][2]string{{"_rels/.rels", rel + `<Relationship Id="r1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`}}
	for i, s := range sheets {
		main += fmt.Sprintf(`<sheet name="Sheet%d" sheetId="%d" r:id="rId%d"/>`, i+1, i+1, i+1)
		rels += fmt.Sprintf(`<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet%d.xml"/>`, i+1, i+1)
		if !strings.Contains(s, "<worksheet") && !strings.Contains(s, ":worksheet") {
			s = `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">` + s + `</worksheet>`
		}
		all = append(all, [2]string{fmt.Sprintf("xl/worksheets/sheet%d.xml", i+1), s})
	}
	all = append(all,
		[2]string{"xl/workbook.xml", `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets>` + main + `</sheets></workbook>`},
		[2]string{"xl/_rels/workbook.xml.rels", rel + rels + `<Relationship Id="s1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/sharedStrings" Target="/xl/sharedStrings.xml"/><Relationship Id="s2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/></Relationships>`})
	var out [][2]string
	for _, a := range all {
		for _, p := range parts {
			if p[0] == a[0] {
				a[1] = ""
			}
		}
		if a[1] != "" {
			out = append(out, a)
		}
	}
	return zipOf(tb, append(out, parts...)...)
}

// texts are the first sheet's cells as they are shown.
func texts(t *testing.T, data []byte) [][]string {
	t.Helper()
	_, pages, err := openWhole(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	var out [][]string
	for _, p := range pages[0] {
		for _, r := range p.Cells {
			line := []string{}
			for _, c := range r {
				if c == nil {
					line = append(line, "")
				} else {
					line = append(line, c.Text)
				}
			}
			out = append(out, line)
		}
	}
	return out
}

func wantTexts(t *testing.T, data []byte, want ...[]string) {
	t.Helper()
	if got := texts(t, data); !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestSheetReadsOtherProgramsFiles(t *testing.T) {
	t.Run("texts of every kind", func(t *testing.T) {
		wantTexts(t, bookOf(t, []string{`<sheetData><row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c><c r="C1" t="inlineStr"><is><r><t>in</t></r><r><t xml:space="preserve"> line</t></r></is></c><c r="D1" t="s"><v>7</v></c><c r="E1" t="b"><v>1</v></c><c r="F1" t="e"><v>#DIV/0!</v></c></row></sheetData>`},
			[2]string{"xl/sharedStrings.xml", `<sst><si><t>a &amp; b&#10;c</t></si><si><r><t>東</t></r><r><t>京_x000D_</t></r><rPh sb="0" eb="1"><t>トウ</t></rPh></si></sst>`}),
			[]string{"a & b\nc", "東京", "in line", "", "TRUE", "#DIV/0!"}[:6])
	})
	t.Run("a prefix on every element, no places", func(t *testing.T) {
		wantTexts(t, bookOf(t, []string{`<x:worksheet xmlns:x="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><x:sheetData><x:row><x:c><x:v>1</x:v></x:c><x:c t="str"><x:v>two</x:v></x:c></x:row><x:row/><x:row><x:c><x:v>3</x:v></x:c></x:row></x:sheetData></x:worksheet>`}),
			[]string{"1", "two"}, []string{}, []string{"3"})
	})
	t.Run("rows and cells out of order", func(t *testing.T) {
		wantTexts(t, bookOf(t, []string{`<sheetData><row r="2"><c r="B2"><v>4</v></c><c r="A2"><v>3</v></c></row><row r="1"><c r="A1"><v>1</v></c></row></sheetData>`}),
			[]string{"1"}, []string{"3", "4"})
	})
	t.Run("UTF-16", func(t *testing.T) {
		x := `<?xml version="1.0" encoding="UTF-16"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1"><c r="A1" t="str"><v>zażółć</v></c></row></sheetData></worksheet>`
		wantTexts(t, bookOf(t, []string{"<sheetData/>"}, [2]string{"xl/worksheets/sheet1.xml", "\xFF\xFE" + string(utf16le(x))}), []string{"zażółć"})
	})
	t.Run("broken off", func(t *testing.T) {
		b, _, err := openWhole(context.Background(), bookOf(t, []string{`<worksheet><sheetData><row r="1"><c r="A1"><v>1</v></c></row><row r="2"><c r="A2"><v>2</v`}))
		if err != nil || b.sheets[0].data.Rows != 1 || !b.sheets[0].data.Cut {
			t.Fatalf("a file that ends in the middle: %v", err)
		}
	})
}

func TestSheetFormulas(t *testing.T) {
	// a formula copied down is kept once; $ holds its part, texts and names stay
	for _, c := range []struct {
		f      string
		dc, dr int
		want   string
	}{
		{"A2*2", 0, 3, "A5*2"},
		{"$A2+A$2+$A$2", 1, 1, "$A3+B$2+$A$2"},
		{`"A1"&A1&'A1 B2'!C3`, 1, 1, `"A1"&B2&'A1 B2'!D4`},
		{"LOG10(A1)+Q1!B1+A1B+Rate_A1", 0, 1, "LOG10(A2)+Q1!B2+A1B+Rate_A1"},
		{"SUM(A1:B1)/Table1[A1]", 0, 9, "SUM(A10:B10)/Table1[A1]"},
		{"A1", 0, -1, "#REF!"},
		{"1E5+A1", 0, 1, "1E5+A2"},
		// whole columns and rows go with it too
		{"SUM(A:A)", 2, 0, "SUM(C:C)"},
		{"SUM(1:1)/$2:3", 0, 4, "SUM(5:5)/$2:7"},
		{"SUMIF(A:$A,A2,Data!B:B)", 1, 1, "SUMIF(B:$A,B3,Data!C:C)"},
		{"SUM(Jan:Mar!B2)+SUM('A:B'!C:C)", 1, 1, "SUM(Jan:Mar!C3)+SUM('A:B'!D:D)"},
		{"XFD1+A:XFD", 1, 0, "#REF!+B:#REF!"},
		{`_xlfn.XLOOKUP(A1,"_xlfn.A1",[1]Sheet1!A1)&"A:A"`, 0, 1, `XLOOKUP(A2,"_xlfn.A1",[1]Sheet1!A2)&"A:A"`},
	} {
		if got := moved(c.f, c.dc, c.dr); got != c.want {
			t.Errorf("%s by %d,%d: %s, want %s", c.f, c.dc, c.dr, got, c.want)
		}
	}
	data := bookOf(t, []string{`<sheetData>
		<row r="1"><c r="A1"><v>10</v></c><c r="B1"><f t="shared" ref="B1:B3" si="0">A1*2</f><v>20</v></c><c r="C1" t="str"><f>IF(A1=1,"x","")</f><v></v></c><c r="D1"><f>_xlfn.CONCAT("a",A1)</f><v/></c><c r="E1" t="str"><f>IF(A1=1,"x","")</f></c></row>
		<row r="2"><c r="A2"><v>11</v></c><c r="B2"><f t="shared" si="0"/><v>22</v></c><c r="D2"><f>NOSUCH(A1)</f></c></row>
		<row r="3"><c r="A3"><v>12</v></c><c r="B3"><f t="shared" si="0"/></c><c r="D3"><f>TEXT(A1,"000")</f></c></row></sheetData>`})
	_, pages, err := openWhole(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	cell := func(r, c int) pageCell {
		if x := pages[0][0].Cells[r-1]; len(x) >= c && x[c-1] != nil {
			return *x[c-1]
		}
		return pageCell{}
	}
	for _, c := range []struct {
		r, c int
		want pageCell
	}{
		{2, 2, pageCell{Text: "22", Kind: "n", Form: "A2*2"}},
		{3, 2, pageCell{Text: "24", Kind: "n", Form: "A3*2", How: "c"}},       // calculated: the file has no result
		{1, 3, pageCell{Form: `IF(A1=1,"x","")`}},                             // an empty text is a result: the file's
		{1, 5, pageCell{Form: `IF(A1=1,"x","")`, How: "c"}},                   // …and one from here, where the file has none
		{1, 4, pageCell{Text: "a10", Form: `CONCAT("a",A1)`, How: "c"}},       // a newer function, by its name
		{2, 4, pageCell{Text: "=NOSUCH(A1)", Form: "NOSUCH(A1)", None: true}}, // nothing calculates it
		{3, 4, pageCell{Text: "010", Form: `TEXT(A1,"000")`, How: "c"}},       // a text of digits stays one
	} {
		if got := cell(c.r, c.c); got != c.want {
			t.Errorf("row %d column %d: %+v, want %+v", c.r, c.c, got, c.want)
		}
	}
	// xlsxwriter's 0 for every formula is not believed
	zero := bookOf(t, []string{`<sheetData><row r="1"><c r="A1"><v>4</v></c><c r="B1"><f>A1+1</f><v>0</v></c></row></sheetData>`}, [2]string{"xl/workbook.xml",
		`<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Sheet1" sheetId="1" r:id="rId1"/></sheets><calcPr calcId="124519" fullCalcOnLoad="1"/></workbook>`})
	wantTexts(t, zero, []string{"4", "5"})
}

// chained is a workbook whose first cell waits for another sheet, where each
// formula of n waits for the next.
func chained(tb testing.TB, n int) []byte {
	var b strings.Builder
	for r := 1; r < n; r++ {
		fmt.Fprintf(&b, `<row r="%d"><c r="A%d"><f>A%d+1</f></c></row>`, r, r, r+1)
	}
	fmt.Fprintf(&b, `<row r="%d"><c r="A%d"><v>1</v></c></row>`, n, n)
	return bookOf(tb, []string{`<sheetData><row r="1"><c r="A1"><f>Sheet2!A1</f></c><c r="B1"><v>7</v></c></row></sheetData>`, "<sheetData>" + b.String() + "</sheetData>"})
}

func TestSheetLayout(t *testing.T) {
	f := excelize.NewFile()
	defer f.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	style := func(s *excelize.Style) int { id, err := f.NewStyle(s); must(err); return id }
	head := style(&excelize.Style{Font: &excelize.Font{Bold: true, Color: "FFFFFF", Size: 16}, Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"1F3864"}}, Alignment: &excelize.Alignment{Horizontal: "center", WrapText: true}})
	edge := style(&excelize.Style{Border: []excelize.Border{{Type: "top", Style: 1, Color: "000000"}, {Type: "bottom", Style: 6, Color: "000000"}}})
	money := `#,##0.00;[Red]-#,##0.00`
	red := style(&excelize.Style{CustomNumFmt: &money})
	must(f.SetCellStr("Sheet1", "A1", "Budget, all regions and what each of them planned"))
	must(f.MergeCell("Sheet1", "A1", "C1"))
	must(f.SetSheetRow("Sheet1", "A2", &[]any{"Region", "Q1", "a long word in the third"}))
	must(f.SetCellStyle("Sheet1", "A2", "C2", head))
	must(f.SetSheetRow("Sheet1", "A3", &[]any{"EU", -1234.5}))
	must(f.SetCellStyle("Sheet1", "B3", "B3", red))
	must(f.SetCellStyle("Sheet1", "D3", "D3", edge))
	must(f.SetColWidth("Sheet1", "B", "B", 5))
	must(f.SetColVisible("Sheet1", "D", false))
	must(f.SetRowHeight("Sheet1", 3, 30))
	must(f.SetRowVisible("Sheet1", 4, false))
	must(f.SetCellInt("Sheet1", "A5", 5))
	must(f.SetPanes("Sheet1", &excelize.Panes{Freeze: true, XSplit: 1, YSplit: 2, TopLeftCell: "B3", ActivePane: "bottomRight"}))
	off := false
	must(f.SetSheetView("Sheet1", 0, &excelize.ViewOptions{ShowGridLines: &off}))
	_, err := f.NewSheet("Old")
	must(err)
	must(f.SetSheetVisible("Old", false))
	must(f.AddChart("Sheet1", "F2", &excelize.Chart{Type: excelize.Col, Series: []excelize.ChartSeries{{Values: "Sheet1!$B$3:$B$3"}}}))
	buf, err := f.WriteToBuffer()
	must(err)
	b, pages, err := openWhole(context.Background(), buf.Bytes())
	must(err)
	d := b.sheets[0].data
	if d.Rows != 5 || d.Cols != 4 || !reflect.DeepEqual(d.Freeze, []int{1, 2}) || !d.NoLines || !reflect.DeepEqual(d.Merges, []rect{{1, 1, 3, 1}}) || d.Charts != 1 {
		t.Fatalf("layout: %+v", d)
	}
	if !b.sheets[1].Hidden || b.sheets[0].Hidden {
		t.Fatalf("sheets: %+v", b.sheets)
	}
	at := func(l []span, n, def int) int {
		for _, s := range l {
			if n >= s[0] && n <= s[1] {
				return s[2]
			}
		}
		return def
	}
	if w := at(d.Widths, 2, d.Width); w < 7*len("-1,234.50") {
		t.Errorf("a number would be cut off: column B is %d wide", w)
	}
	if w := at(d.Widths, 4, d.Width); w != 0 {
		t.Errorf("column D is hidden, and %d wide", w)
	}
	if h, k := at(d.Heights, 3, d.Height), at(d.Heights, 4, d.Height); h != 40 || k != 0 {
		t.Errorf("rows 3 and 4 are %d and %d high, want 40 and 0", h, k)
	}
	p := pages[0][0]
	h := p.Cells[1][0]
	if l := p.Styles[h.Style]; !l.Bold || l.Ink != "#FFFFFF" || l.Fill != "#1F3864" || l.Across != "center" || !l.Wrap || l.Size != 16 {
		t.Errorf("the header's look: %+v", l)
	}
	if c := p.Cells[2][1]; c.Text != "-1,234.50" || c.Ink != "#FF0000" || c.Kind != "n" || c.Exact != "-1234.5" {
		t.Errorf("a number below nothing: %+v", c)
	}
	if c := p.Cells[2][3]; c == nil || p.Styles[c.Style].Edges != "tB" {
		t.Errorf("an empty cell with edges: %+v", c)
	}
}

// A sheet formatted far past what it holds ends with what it holds, and a
// whole row's fill reaches the cells the file doesn't mention.
func TestSheetExtent(t *testing.T) {
	const styles = `<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><fonts count="1"><font/></fonts><fills count="3"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill><fill><patternFill patternType="solid"><fgColor rgb="FFFFCC00"/></patternFill></fill></fills><borders count="1"><border/></borders><cellXfs count="3"><xf/><xf fontId="0"/><xf fillId="2" applyFill="1"/></cellXfs></styleSheet>`
	var b strings.Builder
	b.WriteString(`<sheetData><row r="1" s="2" customFormat="1"><c r="A1" s="2"><v>1</v></c><c r="C1" s="2"><v>3</v></c></row>`)
	for r := 2; r <= 1000; r++ {
		fmt.Fprintf(&b, `<row r="%d"><c r="A%d" s="1"/><c r="Z%d" s="1"/></row>`, r, r, r)
	}
	b.WriteString(`</sheetData>`)
	book, pages, err := openWhole(context.Background(), bookOf(t, []string{b.String()}, [2]string{"xl/styles.xml", styles}))
	if err != nil {
		t.Fatal(err)
	}
	if d := book.sheets[0].data; d.Rows != 1 || d.Cols != 3 {
		t.Fatalf("%d rows, %d columns", d.Rows, d.Cols)
	}
	row := pages[0][0].Cells[0]
	if len(row) != 3 || row[1] == nil || pages[0][0].Styles[row[1].Style].Fill != "#FFCC00" {
		t.Fatalf("the row's fill leaves a gap: %+v", row)
	}
}

func TestSheetRefuses(t *testing.T) {
	ole := append([]byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}, make([]byte, 600)...)
	for name, c := range map[string]struct {
		data []byte
		want error
	}{
		"nothing":            {nil, errSheetNot},
		"a text":             {[]byte("a,b\n1,2\n"), errSheetNot},
		"a zip of something": {zipOf(t, [2]string{"a.txt", "x"}), errSheetNot},
		"a cut-off file":     {bookOf(t, []string{"<sheetData/>"})[:200], errSheetNot},
		"with a password":    {append(ole[:len(ole):len(ole)], utf16le("EncryptedPackage")...), errSheetLocked},
		"an .xls":            {append(ole[:len(ole):len(ole)], utf16le("Workbook")...), errSheetOld},
		"without any sheet":  {bookOf(t, nil), errSheetNot},
	} {
		if _, err := openSheets(context.Background(), c.data); err != c.want {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	// parts that inflate without end are read up to a bound, in bounded time
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for _, f := range [][2]string{{"xl/workbook.xml", `<workbook xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="S" r:id="rId1"/></sheets></workbook>`},
		{"xl/_rels/workbook.xml.rels", `<Relationships><Relationship Id="rId1" Type="/worksheet" Target="s.xml"/><Relationship Id="rId2" Type="/sharedStrings" Target="t.xml"/></Relationships>`}} {
		w, _ := zw.Create(f[0])
		_, _ = w.Write([]byte(f[1]))
	}
	w, _ := zw.Create("xl/t.xml")
	_, _ = w.Write([]byte("<sst><si><t>"))
	chunk := bytes.Repeat([]byte{' '}, 1<<20)
	for range viewMaxStrings>>20 + 2 {
		_, _ = w.Write(chunk)
	}
	zw.Close()
	if _, err := openSheets(context.Background(), b.Bytes()); err != errSheetBig {
		t.Fatalf("shared strings without end: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := openWhole(ctx, bookOf(t, []string{"<sheetData/>"})); err == nil {
		t.Fatal("a cancelled read should stop")
	}
}

func TestSheetTable(t *testing.T) {
	b, err := openTable(context.Background(), []byte("Name;Amount;When\n\"Łódź; PL\";1 234,50;2026-01-02\n007;-3 %;\n"), "a.csv")
	if err != nil {
		t.Fatal(err)
	}
	p, err := b.page(context.Background(), 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range p.Cells {
		for _, c := range r {
			if c != nil {
				got = append(got, c.Text+c.Kind)
			}
		}
	}
	if want := []string{"Name", "Amount", "When", "Łódź; PL", "1 234,50n", "2026-01-02", "007n", "-3 %n"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("%q", got)
	}
	if !p.Styles[p.Cells[0][0].Style].Heading || !reflect.DeepEqual(p.Layout.Freeze, []int{0, 1}) {
		t.Fatalf("the first line is a header: %+v %+v", p.Styles, p.Layout)
	}
	if b, _ := openTable(context.Background(), []byte("a\tb\nZa\xbf\xf3\xb3\t1\n"), "x.tsv"); b == nil || b.sheets[0].data.cells[2].v != "Zażół" {
		t.Fatal("a file that isn't UTF-8 is read all the same")
	}
}

func TestSheetRoute(t *testing.T) {
	ag, mux := accessFixture(t)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, true)
	var rows strings.Builder
	for r := 1; r <= 450; r++ {
		fmt.Fprintf(&rows, `<row r="%d"><c r="A%d"><v>%d</v></c></row>`, r, r, r)
	}
	long := strings.Repeat("long ", 400)
	data := bookOf(t, []string{"<sheetData>" + rows.String() + "</sheetData>", `<sheetData><row r="1"><c r="B1" t="str"><v>` + long + `</v></c></row></sheetData>`})
	upload(t, ag, id, "book.xlsx", mimeXlsx, data)
	upload(t, ag, id, "t.csv", "text/csv", []byte("a,b\n1,2\n"))
	upload(t, ag, id, "bad.xlsx", mimeXlsx, []byte("PK\x03\x04no"))
	upload(t, ag, id, "x.png", "image/png", tinyPNG(t, 4, 4))
	get := func(c caller, q string) (*httptest.ResponseRecorder, sheetPage) {
		w := callAs(t, mux, c, "GET", fmt.Sprintf("/runs/%d/sheet?%s", id, q), nil)
		var p sheetPage
		_ = json.Unmarshal(w.Body.Bytes(), &p)
		return w, p
	}
	w, p := get(asAlice, "path=book.xlsx")
	if w.Code != 200 || len(p.Sheets) != 2 || p.Layout == nil || p.Layout.Rows != 450 || len(p.Cells) != p.Layout.Page || p.Version != 1 || p.Cells[199][0].Text != "200" {
		t.Fatalf("the first page: %d %s", w.Code, w.Body.String()[:min(400, w.Body.Len())])
	}
	if w, p := get(asAlice, "path=book.xlsx&sheet=0&from=401"); w.Code != 200 || p.Layout != nil || len(p.Cells) != 50 || p.Cells[0][0].Text != "401" {
		t.Fatalf("the last page: %d, %d rows", w.Code, len(p.Cells))
	}
	if w, p := get(asAlice, "path=book.xlsx&sheet=1"); w.Code != 200 || !p.Cells[0][1].More || len(p.Cells[0][1].Text) > cellMaxSent+3 {
		t.Fatalf("a long text: %d", w.Code)
	}
	w, _ = get(asAlice, "path=book.xlsx&sheet=1&cell=B1")
	var c pageCell
	if _ = json.Unmarshal(w.Body.Bytes(), &c); w.Code != 200 || c.Text != long {
		t.Fatalf("the whole of a cell: %d, %d bytes", w.Code, len(c.Text))
	}
	if w, p := get(asAlice, "path=t.csv"); w.Code != 200 || p.Sheets[0].Name != "t.csv" || p.Cells[1][1].Text != "2" {
		t.Fatalf("a table in a text file: %d %s", w.Code, w.Body.String())
	}
	for q, code := range map[string]int{"path=x.png": 415, "path=bad.xlsx": 422, "path=nope.xlsx": 404, "path=book.xlsx&sheet=9": 404, "path=book.xlsx&from=0": 400, "path=book.xlsx&cell=7": 400, "path=book.xlsx&v=7": 410} {
		if w, _ := get(asAlice, q); w.Code != code || !strings.Contains(w.Body.String(), `"error"`) {
			t.Errorf("%s: %d %s, want %d", q, w.Code, w.Body.String(), code)
		}
	}
	if w, _ := get(asDave, "path=book.xlsx"); w.Code != 200 {
		t.Errorf("a viewer: %d", w.Code)
	}
	if w, _ := get(asBob, "path=book.xlsx"); w.Code != 404 {
		t.Errorf("somebody else: %d", w.Code)
	}
	// the same again is a 304; a new version isn't
	r := httptest.NewRequest("GET", "/x?path=book.xlsx", nil)
	r.SetPathValue("id", fmt.Sprint(id))
	first := httptest.NewRecorder()
	handleSheet(first, r)
	r.Header.Set("If-None-Match", first.Header().Get("ETag"))
	again := httptest.NewRecorder()
	if handleSheet(again, r); again.Code != 304 || again.Body.Len() != 0 {
		t.Fatalf("asked again: %d", again.Code)
	}
	if _, _, _, err := ag.putFileData(context.Background(), id, "book.xlsx", bookOf(t, []string{`<sheetData><row r="1"><c r="A1"><v>7</v></c></row></sheetData>`}), mimeXlsx, nil); err != nil {
		t.Fatal(err)
	}
	if again = httptest.NewRecorder(); true {
		handleSheet(again, r)
	}
	if p = (sheetPage{}); again.Code != 200 || json.Unmarshal(again.Body.Bytes(), &p) != nil || p.Version != 2 || p.Cells[0][0].Text != "7" {
		t.Fatalf("a new version: %d %s", again.Code, again.Body.String())
	}
	if w, p := get(asAlice, "path=book.xlsx&v=1"); w.Code != 200 || p.Version != 1 || p.Layout.Rows != 450 {
		t.Fatalf("the version before: %d", w.Code)
	}
}

// What is held for the next page is let go of: the one asked longest ago when
// there are too many, all of them in time; never while it is asked something.
func TestSheetShelf(t *testing.T) {
	s := &bookShelf{books: map[string]*heldBook{}}
	ask := func(k string, ago time.Duration) *heldBook {
		h, err := s.have(context.Background(), k)
		if err != nil {
			t.Fatal(err)
		}
		if h.used = time.Now().Add(-ago); h.p == nil && k != "damaged" {
			h.p = &docProc{}
			h.p.stop.Do(func() {}) // (there is nothing to end)
		}
		h.mu.Unlock()
		s.tidy(k)
		return h
	}
	have := func() string { return strings.Join(docKeys(s.books), " ") }
	for i := range bookMost {
		ask(fmt.Sprintf("%02d", i), time.Duration(bookMost-i)*time.Second)
	}
	if was := have(); ask("damaged", 0) == nil || have() != was {
		t.Fatalf("one that can't be opened takes a place: %s, before it %s", have(), was)
	}
	oldest := s.books["00"]
	oldest.mu.Lock()
	ask("a", 0)
	if len(s.books) != bookMost || !strings.HasPrefix(have(), "00 02 03 ") || !strings.HasSuffix(have(), " a") {
		t.Fatalf("the oldest is being asked something: %s are held", have())
	}
	oldest.mu.Unlock()
	ask("b", 0)
	if len(s.books) != bookMost || !strings.HasPrefix(have(), "02 03 ") || !strings.HasSuffix(have(), " a b") {
		t.Fatalf("too many: %s", have())
	}
	// one that was let go of while somebody waited for it isn't theirs to start
	held := s.books["a"]
	held.mu.Lock()
	got := make(chan *heldBook)
	go func() { h, _ := s.have(context.Background(), "a"); h.mu.Unlock(); got <- h }()
	time.Sleep(20 * time.Millisecond)
	s.mu.Lock()
	delete(s.books, "a")
	s.mu.Unlock()
	held.mu.Unlock()
	if h := <-got; h == held || s.books["a"] != h {
		t.Fatal("it waited for one that is gone, and got it")
	}
	s.mu.Lock()
	for _, h := range s.books {
		h.used = time.Now().Add(-bookIdle)
	}
	s.timer.Stop()
	s.timer = nil
	s.watchLocked() // (a second from now)
	s.mu.Unlock()
	for range 40 {
		time.Sleep(50 * time.Millisecond)
		s.mu.Lock()
		n := len(s.books)
		s.mu.Unlock()
		if n == 0 {
			return
		}
	}
	t.Fatalf("after a while: %s", have())
}

func FuzzSheetView(f *testing.F) {
	f.Add(bookOf(f, []string{`<cols><col min="1" max="3" width="9" customWidth="1"/></cols><sheetData><row r="1" ht="20"><c r="A1" t="s"><v>0</v></c><c r="B1"><f>A1</f></c></row></sheetData><mergeCells><mergeCell ref="A1:B2"/></mergeCells>`}, [2]string{"xl/sharedStrings.xml", "<sst><si><t>x</t></si></sst>"}))
	f.Add([]byte("PK\x03\x04"))
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _, _ = openWhole(fuzzCtx(t), data)
	})
}

// The sheet's XML by itself: a zip's checksums keep a fuzzer out of it.
func FuzzSheetXML(f *testing.F) {
	f.Add(`<sheetData><row r="1" ht="20"><c r="A1"><v>1</v></c><c r="B1"><f>A1</f></c></row><row r="9" hidden="1"/></sheetData>`)
	f.Add(`<sheetFormatPr zeroHeight="1"/><sheetData><row r="5"><c r="ZZ5" t="inlineStr"><is><t>x</t></is></c></row></sheetData><mergeCells><mergeCell ref="A1:XFD1048576"/></mergeCells>`)
	f.Fuzz(func(t *testing.T, x string) {
		_, _, _ = openWhole(fuzzCtx(t), bookOf(t, []string{x}))
	})
}

func FuzzSheetTable(f *testing.F) {
	f.Add([]byte("a,b\n1,\"2\n3\"\n"), "a.csv")
	f.Add([]byte("a;b\n\"x;"), "a.tsv")
	f.Fuzz(func(t *testing.T, data []byte, name string) {
		if b, err := openTable(fuzzCtx(t), data, name); err == nil {
			_, _ = b.page(fuzzCtx(t), 0, 1)
		}
	})
}
