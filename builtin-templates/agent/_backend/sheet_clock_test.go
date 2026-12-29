package main

import (
	"context"
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"time"
)

// bills is a workbook that was saved in 2000: which bills were late then, and
// a summary of them on a sheet that comes first. (36526 is January 1, 2000,
// 109575 January 1, 2200.)
func bills(t *testing.T, calcPr string) []byte {
	t.Helper()
	cell := func(ref, f, v string) string {
		kind := ""
		if strings.Trim(v, "0123456789") != "" {
			kind = ` t="str"`
		}
		if f != "" {
			f = "<f>" + f + "</f>"
		}
		return fmt.Sprintf(`<c r="%s"%s>%s<v>%s</v></c>`, ref, kind, f, v)
	}
	list := `<row r="1">` + cell("A1", "", "Due") + cell("B1", "", "State") + cell("C1", "", "Sum") + cell("F1", "today()", "36500") + `</row>`
	for r, due := range []string{"36000", "36526", "36600", "109575"} {
		n := fmt.Sprint(r + 2)
		was := "open"
		if due == "36000" {
			was = "late"
		}
		list += `<row r="` + n + `">` + cell("A"+n, "", due) + cell("B"+n, "IF(A"+n+"&lt;$F$1,&quot;late&quot;,&quot;open&quot;)", was) + cell("C"+n, "", n+"00") + `</row>`
	}
	list += `<row r="7">` + cell("B7", "COUNTIF(B2:B5,&quot;late&quot;)", "1") + cell("C7", "SUM(C2:C5)", "1400") + cell("D7", "NOSUCH(B2:B5)", "5") + cell("E7", "LET(x,C2:C5,NOSUCH(x))", "6") + `</row>`
	sum := `<row r="1">`
	for i, f := range [][2]string{{"Bills!B7", "1"}, {"SUMIF(Bills!B2:B5,&quot;late&quot;,Bills!C2:C5)", "200"}, {"Late", "1"}, {"COUNTIF(T[State],&quot;late&quot;)", "1"}, {"INDIRECT(&quot;Bills!B7&quot;)+0", "1"}, {"SUM(Summary:Bills!B7)", "1"},
		{"NOSUCH(Bills!B7)", "7"}, {"NOSUCH(Bills!C7)", "8"}, {"SUM(T[Sum])", "1401"}, {"G1&amp;&quot;!&quot;", "7!"}, {"RAND()", "9"}, {"Bills!C7+0", "1402"}} {
		sum += cell(cellName(i+1, 1), f[0], f[1])
	}
	return bookOf(t, []string{"<sheetData>" + sum + "</row></sheetData>", "<sheetData>" + list + "</sheetData>"},
		[2]string{"xl/workbook.xml", `<workbook xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Summary" r:id="rId1"/><sheet name="Bills" r:id="rId2"/></sheets><definedNames><definedName name="Late">Bills!$B$7</definedName></definedNames>` + calcPr + `</workbook>`},
		[2]string{"xl/worksheets/_rels/sheet2.xml.rels", `<Relationships><Relationship Id="rId1" Type="http://x/table" Target="../tables/table1.xml"/></Relationships>`},
		[2]string{"xl/tables/table1.xml", `<table displayName="T" ref="A1:C5"><tableColumns><tableColumn name="Due"/><tableColumn name="State"/><tableColumn name="Sum"/></tableColumns></table>`})
}

// What counts on the day is what it is today, on every sheet and by every way
// to refer to it, or is said to be from before where that isn't certain. What
// doesn't is the file's, as it was saved.
func TestSheetClock(t *testing.T) {
	const today = "| 1 | 3 | 900 | 3 | 3 | 3 | 3 | 7 (old?) | 8 | 1401 | 7! (old?) | 9 (old?) | 1402 |"
	bill := []string{"| 2 | 36000 | late | 200 |", "| 3 | 36526 | late | 300 |", "| 4 | 36600 | late | 400 |", "| 5 | 109575 | open | 500 |", "| 7 |  | 3 | 1400 | 5 (old?) | 6 |"}
	data := bills(t, "")
	mustContain(t, "the summary, before the bills are read", bookSaid(t, data, "", ""), append(bill, today, "- G1 =NOSUCH(Bills!B7) → 7 (old?)\n- H1 =NOSUCH(Bills!C7) → 8\n")...)
	mustContain(t, "the summary alone", bookSaid(t, data, "Summary", ""), today)
	mustContain(t, "the bills alone", bookSaid(t, data, "Bills", ""), bill...)
	mustContain(t, "through the tool", throughTool(t, "bills.xlsx", mimeXlsx, data)(nil), append(bill, today)...)

	const saved = "| 1 | 1 | 200 | 1 | 1 | 1 | 1 | 7 | 8 | 1401 | 7! | 9 | 1402 |"
	mustContain(t, "calculated by hand alone", bookSaid(t, bills(t, `<calcPr calcMode="manual"/>`), "", ""), saved, "| 3 | 36526 | open | 300 |")

	// a sheet that was let go of, and is read again
	b, err := openSheets(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.markdown(context.Background(), data, "", ""); err != nil {
		t.Fatal(err)
	}
	b.sheets[1].data = nil
	if err := b.readSheet(context.Background(), data, b.sheets[1]); err != nil {
		t.Fatal(err)
	}
	for ref, how := range map[[2]int]byte{{2, 3}: fromBefore, {2, 7}: fromBefore, {3, 7}: fromFile} {
		if x := b.sheets[1].data.at(ref[0], ref[1]); x.how != how {
			t.Errorf("%v once more is %+v", ref, x)
		}
	}
	// the grid shows the same, and says that it won't be so tomorrow
	b, pages, err := openWhole(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	if p := pages[0][0]; !b.clocked || p.Cells[0][0].Text != "3" || p.Cells[0][0].How != "c" || p.Cells[0][6].How != "o" || p.Cells[0][7].How != "" {
		t.Errorf("the grid: %+v %+v %+v", p.Cells[0][0], p.Cells[0][6], p.Cells[0][7])
	}
}

// Formulas that wait for each other are found in either direction, and past
// what is kept of a sheet a result that may be old says so.
func TestSheetClockChains(t *testing.T) {
	var rows strings.Builder
	for r := 1; r <= 400; r++ {
		up, down := fmt.Sprintf("NOSUCH(A%d)", r-1), fmt.Sprintf("NOSUCH(B%d)", r+1)
		if r == 1 {
			up = "NOW()"
		}
		if r == 400 {
			down = "SUM(1,TODAY())"
		}
		fmt.Fprintf(&rows, `<row r="%d"><c r="A%d"><f>%s</f><v>1</v></c><c r="B%d"><f>%s</f><v>2</v></c><c r="C%d"><f>NOSUCH(D%d)</f><v>3</v></c><c r="D%d"><v>4</v></c></row>`, r, r, up, r, down, r, r, r)
	}
	data := bookOf(t, []string{"<sheetData>" + rows.String() + "</sheetData>"})
	mustContain(t, "chains", bookSaid(t, data, "", "A2:D399"), "| 2 | 1 (old?) | 2 (old?) | 3 | 4 |\n", "| 200 | 1 (old?) | 2 (old?) | 3 | 4 |\n")
	mustContain(t, "their ends", bookSaid(t, data, "", "A399:D400"), "| 399 | 1 (old?) | 2 (old?) | 3 | 4 |\n", " | 3 | 4 |\n\n")
	keepOnly(t, 40)
	mustContain(t, "past what is kept", bookSaid(t, data, "", "A9:D12"), "| 10 | 1 (old?) | 2 (old?) | 3 (old?) | 4 |\n| 11 | 1 (old?) | 2 (old?) | 3 (old?) | 4 |\n")
	// a sum over such a sheet, whose last row has today's date
	sum := bookOf(t, []string{`<sheetData><row r="1"><c r="A1"><f>SUM(Sheet2!A:A)</f><v>9</v></c><c r="B1"><f>SUM(C1:D1)</f><v>8</v></c></row></sheetData>`, strings.Replace(counted(60), "<v>60</v>", "<f>TODAY()</f><v>60</v>", 1)})
	mustContain(t, "a sum", bookSaid(t, sum, "Sheet1", ""), "| 1 | 9 (old?) | 8 |\n")
	// it is looked through once, however often its page is asked for
	b, _, err := openWhole(context.Background(), sum)
	if err != nil || !b.sheets[1].data.Cut {
		t.Fatal(err)
	}
	was := b.sheets[1].clock
	if b.findClock(context.Background(), sum, 1); b.sheets[1].clock != was || !was.all {
		t.Error("a sheet that is known in part is looked through again")
	}
}

// A formula that is copied down a column reads other cells in each row, and a
// name may stand for cells that move with where it is used.
func TestSheetClockMoves(t *testing.T) {
	data := bookOf(t, []string{`<sheetData><row r="1"><c r="A1"><v>1</v></c><c r="B1"><f t="shared" ref="B1:B4" si="0">NOSUCH(A1,$A$1)</f><v>5</v></c><c r="C1"><f>NOSUCH(Beside)</f><v>6</v></c><c r="D1"><f>NOSUCH(Fixed)</f><v>7</v></c></row>` +
		`<row r="2"><c r="A2"><v>2</v></c><c r="B2"><f t="shared" si="0"/><v>5</v></c></row><row r="3"><c r="A3"><f>TODAY()</f><v>3</v></c><c r="B3"><f t="shared" si="0"/><v>5</v></c></row><row r="4"><c r="A4"><v>4</v></c><c r="B4"><f t="shared" si="0"/><v>5</v></c></row></sheetData>`},
		[2]string{"xl/workbook.xml", `<workbook xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Sheet1" r:id="rId1"/></sheets><definedNames><definedName name="Beside">Sheet1!A1</definedName><definedName name="Fixed">Sheet1!$A$1:$A$2</definedName></definedNames></workbook>`})
	mustContain(t, "copies", bookSaid(t, data, "", ""), "| 1 | 1 | 5 | 6 (old?) | 7 |\n| 2 | 2 | 5 |  |  |\n", " | 5 (old?) |  |  |\n| 4 | 4 | 5 |  |  |\n")
}

// A workbook that doesn't ask for the time is left as it is, and one whose
// sheets don't refer to each other isn't even looked through.
func TestSheetClockElsewhere(t *testing.T) {
	sheet := `<sheetData><row r="1"><c r="A1"><f>%s</f><v>5</v></c></row></sheetData>`
	for f, looked := range map[string]bool{"SUM(B1:B9)": false, "Sheet2!A1": true, `MYNOW()&"NOW()"`: false} {
		data := bookOf(t, []string{fmt.Sprintf(sheet, strings.ReplaceAll(f, "&", "&amp;")), fmt.Sprintf(sheet, "1+1")})
		b, pages, err := openWhole(context.Background(), data)
		if err != nil {
			t.Fatal(err)
		}
		if c := pages[0][0].Cells[0][0]; c.Text != "5" || c.How != "" || b.scanned != looked || b.clock || b.clocked {
			t.Errorf("%s: looked through %v, %+v", f, b.scanned, c)
		}
	}
	// one on another sheet alone, wherever it stands in that sheet's XML, which
	// is looked through piece by piece
	for pad := range 600 {
		pre := []string{"", "x:"}[pad%2]
		far := strings.NewReplacer("</", "</"+pre, "<", "<"+pre).Replace("<worksheet><sheetData><row><c><f>NOSUCH(TODAY())</f><v>5</v></c></row></sheetData></worksheet>")
		far = strings.Replace(far, "row>", "row>"+strings.Repeat(" ", 64<<10-500+pad), 1)
		if out := bookSaid(t, bookOf(t, []string{fmt.Sprintf(sheet, "Sheet2!A1"), far}), "Sheet1", ""); !strings.Contains(out, "| 1 | 5 (old?) |") {
			t.Fatalf("after %d bytes it isn't found: %s", pad, out)
		}
	}
	for text, want := range map[string]bool{"TODAY()": true, "1+now()": true, "_xlfn.RANDARRAY(2)": true, "KNOW(1)": false, "today": false, "RANDBETWEEN (1,2)": false, "": false, "(": false, "IF(A1,RAND(),0)": true} {
		if asksClock(text) != want || asksClock([]byte(text)) != want {
			t.Errorf("%q: %v", text, !want)
		}
	}
}

func TestSheetClockCells(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for range 300 {
		m, all := &clockCells{}, map[[2]int32]bool{}
		for range r.Intn(12) {
			c, row := int32(1+r.Intn(4)), int32(1+r.Intn(400))
			m.add(c, row)
			all[[2]int32{c, row}] = true
		}
		for range 60 {
			c, row := int32(1+r.Intn(5)), int32(1+r.Intn(400))
			c2, row2 := c+int32(r.Intn(3)), row+int32(r.Intn(1+r.Intn(200)))
			want := false
			for x := range all {
				want = want || x[0] >= c && x[0] <= c2 && x[1] >= row && x[1] <= row2
			}
			if got := m.meets(c, row, c2, row2); got != want {
				t.Fatalf("%v, columns %d to %d, rows %d to %d: %v", all, c, c2, row, row2, got)
			}
		}
	}
	m := &clockCells{}
	m.add(sheetMostCol, sheetMostRow)
	if !m.meets(sheetMostCol, sheetMostRow, sheetMostCol, sheetMostRow) || m.meets(sheetMostCol, 1, sheetMostCol, sheetMostRow-1) || m.meets(1, sheetMostRow, sheetMostCol-1, sheetMostRow) {
		t.Error("the last cell there can be")
	}
}

// A sheet made to take for ever is given up on: what isn't known by then may
// count on the clock. Each of its sums is over a row between those that do.
func TestSheetClockGivesUp(t *testing.T) {
	t.Parallel()
	const cols = 3000
	var b strings.Builder
	line := func(r int, f string) {
		fmt.Fprintf(&b, `<row r="%d">`, r)
		for range cols {
			b.WriteString("<c><f>" + f + "</f><v>1</v></c>")
		}
		b.WriteString("</row>")
	}
	line(1, "NOW()")
	b.WriteString(`<row r="2"/>`)
	line(3, "NOW()")
	for r := 4; r < 80; r++ {
		line(r, "NOSUCH(A$2:XFD$2)")
	}
	data := bookOf(t, []string{"<sheetData>" + b.String() + "</sheetData>"})
	begun := time.Now()
	out := bookSaid(t, data, "", "A78:B79")
	if took := time.Since(begun); took > 30*time.Second {
		t.Errorf("it took %v", took)
	}
	mustContain(t, "given up", out, "| 79 | 1 (old?) | 1 (old?) |")
}

// Where a chain of sheets is too long to be looked through, those that weren't
// are no ground to calculate on: a sum of today's day and of others from
// before would be neither.
func TestSheetClockLongChains(t *testing.T) {
	texts, size := clockMostTexts, calcMostLoaded
	defer func() { clockMostTexts, calcMostLoaded = texts, size }()
	var sheets []string
	for i := range 6 {
		before := ""
		if i > 0 {
			before = fmt.Sprintf("Sheet%d!B1+", i)
		}
		sheets = append(sheets, fmt.Sprintf(`<sheetData><row r="1"><c r="A1"><f>YEAR(TODAY())/YEAR(TODAY())</f><v>7</v></c><c r="B1"><f>%sA1</f><v>%d</v></c><c r="C1"><f>NOSUCH(D1)</f><v>5</v></c></row></sheetData>`, before, 7*(i+1)))
	}
	data := bookOf(t, sheets)
	limits := [][2]int{{texts, size}, {4, size}, {1, size}, {0, size}, {texts, 4000}, {texts, 3000}, {4, 2000}, {texts, 0}, {0, 0}}
	for i, l := range limits {
		clockMostTexts, calcMostLoaded = l[0], l[1]
		for _, sheet := range []string{"Sheet6", ""} {
			out := bookSaid(t, data, sheet, "")
			if i < 4 || !strings.Contains(out, "| 1 | 1 | 42 (old?) | 5") { // (where there is no room for all of them it isn't known)
				mustContain(t, fmt.Sprint(l), out, "| 1 | 1 | 6 | 5")
			}
		}
	}
	// (the third can't be calculated: so neither can the sixth)
	data = bookOf(t, append(append(sheets[:2:2], strings.Replace(sheets[2], "Sheet2!B1", "NOSUCH(Sheet2!B1)", 1)), sheets[3:]...))
	for _, l := range limits {
		clockMostTexts, calcMostLoaded = l[0], l[1]
		mustContain(t, fmt.Sprint(l), bookSaid(t, data, "Sheet6", ""), "| 1 | 1 | 42 (old?) | 5")
	}
}
