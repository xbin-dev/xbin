package main

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

func wantResults(t *testing.T, b *viewBook, sheet int, want map[string]string) {
	t.Helper()
	for at, w := range want {
		if got := result(b, sheet, at); got != w {
			t.Errorf("%s!%s is %s, want %s", b.sheets[sheet].Name, at, got, w)
		}
	}
}

// Which of the file's own results are believed.
func TestCalcBelieves(t *testing.T) {
	sheet := calcSheetXML(map[string]any{
		"A1": 10, "A2": 1, "A3": 2,
		"B1": `<c r="B1"><f>A1*2</f><v>999</v></c>`,                         // Excel's own, or somebody's
		"B2": `<c r="B2"><f>A1*2</f><v>0.0</v></c>`,                         // Apache POI's, which calculated nothing
		"B3": `<c r="B3" t="str"><f>A1*2</f></c>`,                           // no value, whatever kind it would be
		"B4": `<c r="B4" t="str"><f>IF(A1=1,"x","")</f><v></v></c>`,         // an empty text is one
		"B5": `<c r="B5"><f>A1*0</f><v>0</v></c>`,                           // Excel writes a 0 like this
		"B6": `<c r="B6"><f>NOSUCH(A1)</f><v>0</v></c>`,                     //
		"B7": `<c r="B7"><f>NOSUCH(A1)</f><v>7</v></c>`,                     //
		"B8": `<c r="B8"><f>NOSUCH(A1)</f><v></v></c>`,                      // openpyxl's
		"B9": "=B1+1", "C6": "=B6+1", "C7": "=B7+1", "C8": "=IF(A1>5,1,B8)", // what reads them
		"D1": `<c r="D1"><f>SUMPRODUCT(--(A1:A3&gt;1))</f><v>2</v></c>`,
		"D2": `<c r="D2" t="str"><f>IF(A1=1,"none","")</f><v>none</v></c>`,
		"D3": `<c r="D3" t="b"><f>NOSUCH(A1)</f><v>0</v></c>`,
	})
	wantResults(t, calculated(t, bookOf(t, []string{sheet})), 0, map[string]string{
		"B1": "999 (file)", "B2": "20", "B3": "20", "B4": `"" (file)`, "B5": "0 (file)", "B6": "0 (file)", "B7": "7 (file)", "B8": "none",
		"B9": "1000", "C6": "1", "C7": "8", "C8": "1", "D1": "2 (file)", "D2": `"none" (file)`, "D3": "FALSE (file)",
	})
	// a workbook that is to be calculated when it is opened: a result is kept
	// where there is no better one, and says what it is
	again := calculated(t, bookOf(t, []string{sheet}, calcBookXML(oneSheet, `<calcPr fullCalcOnLoad="1"/>`)))
	wantResults(t, again, 0, map[string]string{
		"B1": "20", "B2": "20", "B3": "20", "B4": `""`, "B5": "0", "B6": "none", "B7": "7 (old)", "B8": "none",
		"B9": "21", "C6": "none", "C7": "none", "C8": "1", "D1": "2", "D2": `""`, "D3": "FALSE (old)",
	})
	p, err := again.page(context.Background(), 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	if c := p.Cells[6][1]; c.How != "o" || c.Text != "7" || c.None {
		t.Errorf("an old result: %+v", c)
	}
	if c := p.Cells[5][1]; !c.None || c.Text != "=NOSUCH(A1)" || c.How != "" {
		t.Errorf("no result: %+v", c)
	}
	// the calculation isn't begun yet: nothing of the file's is shown as right
	b, err := openSheets(context.Background(), bookOf(t, []string{sheet}, calcBookXML(oneSheet, `<calcPr fullCalcOnLoad="1"/>`)))
	if err == nil {
		err = b.readSheet(context.Background(), bookOf(t, []string{sheet}), b.sheets[0])
	}
	if err != nil {
		t.Fatal(err)
	}
	wantResults(t, b, 0, map[string]string{"B1": "999 (old)", "B5": "none", "D1": "2 (old)"})
	// one that calculates with its numbers as they are shown
	wantResults(t, calculated(t, bookOf(t, []string{calcSheetXML(map[string]any{"A1": 1.5, "B1": "=A1*2"})}, calcBookXML(oneSheet, `<calcPr fullPrecision="0"/>`))), 0, map[string]string{"B1": "none"})
}

// An array formula, and a what-if table, stand in one cell and fill others.
func TestCalcFillsCells(t *testing.T) {
	cells := map[string]any{"A1": 1, "A2": 2, "A3": 3, "B1": 10, "B2": 20, "B3": 30,
		"C1": `<c r="C1"><f t="array" ref="C1:C3">A1:A3*B1:B3</f></c>`,         // the first alone, as openpyxl writes it
		"D1": `<c r="D1"><f t="array" ref="D1:D3">A1:A3*B1:B3</f><v>0</v></c>`, // the others as numbers, as xlsxwriter does
		"D2": `<c r="D2"><v>0</v></c>`,                                         //
		"D3": `<c r="D3"><v>0</v></c>`,                                         //
		"E1": "=SUM(C1:C3)", "E2": "=C3+1", "F1": "=SUM(D1:D3)", "F2": "=G5+1", "F3": "=SUM(G1:G9)",
		"G4": `<c r="G4"><f t="dataTable" ref="G4:G6" dt2D="1" r1="A1" r2="A2"/><v>5</v></c>`,
		"G5": `<c r="G5"><v>6</v></c>`,
		"H1": `<c r="H1"><f t="array" ref="H1:I2">{1,2}</f></c>`, "H4": `<c r="H4"><f t="array" ref="H4:H7">A1:A3</f></c>`,
		"J1": `<c r="J1"><f t="array" ref="J1:J800000">A1:A3</f></c>`, "K1": "=J2", "K2": "=SUM(J:J)",
	}
	b := calculated(t, bookOf(t, []string{calcSheetXML(cells)}, calcBookXML(oneSheet, `<calcPr fullCalcOnLoad="1"/>`)))
	wantResults(t, b, 0, map[string]string{
		"C1": "10", "C2": "40", "C3": "90", "D1": "10", "D2": "40", "D3": "90", "E1": "140", "E2": "91", "F1": "140",
		"G4": "5 (old)", "G5": "6 (old)", "F2": "none", "F3": "none",
		"H1": "1", "I1": "2", "H2": "1", "I2": "2", "H4": "1", "H6": "3", "H7": "#N/A",
		"J1": "1", "K1": "none", "K2": "none",
	})
	d := b.sheets[0].data
	if f := d.formula(d.cellsOf(d.row(3))[2]); f != "A1:A3*B1:B3" {
		t.Errorf("a cell that is filled has %q for its formula", f)
	}
}

// A cell whose formula isn't known is no empty one: a copy of a formula that
// the file has lost, and those past what is read of a sheet.
func TestCalcFormulasNotKnown(t *testing.T) {
	b := calculated(t, bookOf(t, []string{calcSheetXML(map[string]any{"A1": 1, "A2": `<c r="A2"><f t="shared" si="7"/></c>`, "A3": `<c r="A3"><f t="shared" si="7"/><v>5</v></c>`,
		"B1": "=SUM(A1:A2)", "B2": "=COUNT(A1:A2)", "B3": "=SUM(A1,A3)", "B4": "=A2+1"})}))
	wantResults(t, b, 0, map[string]string{"A2": "none", "B1": "none", "B2": "none", "B3": "6", "B4": "none"})
	r := sheetReader{b: &viewBook{looks: newSheetLooks(nil, nil, false)}, d: &sheetData{formulas: make([]viewFormula, viewMaxFormulas), rows: make([]viewRow, 1)}}
	r.inCell, r.hasFormula, r.cell = true, true, viewCell{c: 1}
	if r.endCell(); !r.d.Cut {
		t.Error("a sheet with more formulas than are read isn't said to be cut")
	}
}

func TestCalcNames(t *testing.T) {
	const table = `<table xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" id="1" name="Sales" displayName="Sales" ref="A1:C5" totalsRowCount="1"><tableColumns count="3"><tableColumn id="1" name="Item"/><tableColumn id="2" name="Qty"/><tableColumn id="3" name="Unit [EUR]"/></tableColumns></table>`
	data := calcSheetXML(map[string]any{"A1": "Item", "B1": "Qty", "C1": "Unit [EUR]", "A2": "a", "B2": 1, "C2": 2.5, "A3": "b", "B3": 2, "C3": 3, "A4": "c", "B4": 3, "C4": 4, "B5": "=SUBTOTAL(109,B2:B4)",
		"D3": "=Sales[[#This Row],[Qty]]*Sales[[#This Row],[Unit '[EUR']]]", "D7": "=Sales[[#This Row],[Qty]]"})
	other := map[string]any{
		"A1": "=SUM(Sales[Qty])", "A2": "=SUM(Sales[[Qty]:[Unit '[EUR']]])", "A3": "=Sales[[#Totals],[Qty]]", "A4": "=COUNTA(Sales[#Headers])", "A5": "=ROWS(Sales[#All])", "A6": "=SUM(Sales)", "A7": "=COUNTA(Sales[[#All],[Item]])",
		"A8": "=Sales[Nope]", "A9": "=SUM(sales[qty])", "A10": "=Sales[@Qty]",
		"B1": "=100*(1+VAT)", "B2": "=SUM(Prices)", "B3": "=Local", "B4": "=Rel", "B5": "=SUM(Dyn)", "B6": "=Loop", "B7": "=Sheet1!Local", "B8": "=INDIRECT(\"Prices\")",
	}
	b := calculated(t, bookOf(t, []string{data, calcSheetXML(other)},
		calcBookXML(oneSheet+`<sheet name="Sheet2" sheetId="2" r:id="rId2"/>`, `<definedNames><definedName name="VAT">0.23</definedName><definedName name="Prices">Sheet1!$C$2:$C$4</definedName><definedName name="Local" localSheetId="0">1</definedName><definedName name="Local" localSheetId="1">2</definedName><definedName name="Rel">Sheet1!B2</definedName><definedName name="Dyn">OFFSET(Sheet1!$B$2,0,0,COUNTA(Sheet1!$A$2:$A$9),1)</definedName><definedName name="Loop">Loop+1</definedName></definedNames>`),
		[2]string{"xl/tables/table1.xml", table},
		[2]string{"xl/worksheets/_rels/sheet1.xml.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/table" Target="../tables/table1.xml"/></Relationships>`}))
	wantResults(t, b, 0, map[string]string{"B5": "6", "D3": "6", "D7": "#VALUE!"})
	wantResults(t, b, 1, map[string]string{"A1": "6", "A2": "15.5", "A3": "6", "A4": "3", "A5": "5", "A6": "15.5", "A7": "4", "A8": "none", "A9": "6", "A10": "none",
		"B1": "123", "B2": "9.5", "B3": "2", "B4": "none", "B5": "6", "B6": "none", "B7": "1", "B8": "#VALUE!"})
}

// SUBTOTAL leaves out what is hidden, by whom it was hidden, and subtotals.
func TestCalcSubtotal(t *testing.T) {
	const rows = `<sheetData><row r="1"><c r="A1"><v>1</v></c><c r="B1"><f>SUBTOTAL(9,A1:A4)</f></c><c r="C1"><f>SUBTOTAL(109,A1:A4)</f></c></row><row r="2" hidden="1"><c r="A2"><v>2</v></c><c r="B2"><f>SUBTOTAL(103,A1:A5)</f></c></row><row r="3"><c r="A3"><f>SUBTOTAL(9,A1:A2)</f></c><c r="B3"><f>SUM(A1:A4)</f></c></row><row r="4"><c r="A4"><v>4</v></c></row></sheetData>`
	wantResults(t, calculated(t, bookOf(t, []string{rows})), 0, map[string]string{"A3": "3", "B1": "7", "C1": "5", "B2": "2", "B3": "10"})
	filtered := strings.Replace(rows, "SUBTOTAL(9,A1:A2)", "3", 1) + `<autoFilter ref="A1:A4"><filterColumn colId="0"><filters><filter val="1"/></filters></filterColumn></autoFilter>`
	wantResults(t, calculated(t, bookOf(t, []string{filtered})), 0, map[string]string{"B1": "none", "C1": "8"})
	// scripts write functions as they like; one that is a part of a formula may be left out too, or not
	lower := strings.Replace(rows, "SUBTOTAL(9,A1:A2)", "subtotal(9,A1:A2)", 1)
	wantResults(t, calculated(t, bookOf(t, []string{lower})), 0, map[string]string{"A3": "3", "B1": "7", "C1": "5", "B3": "10"})
	part := strings.Replace(rows, "SUBTOTAL(9,A1:A2)", "2*Subtotal(9,A1:A2)", 1)
	wantResults(t, calculated(t, bookOf(t, []string{part})), 0, map[string]string{"A3": "6", "B1": "none", "B3": "13"})
	word := strings.Replace(rows, "SUBTOTAL(9,A1:A2)", `IF(1=1,3,"Subtotal")`, 1)
	wantResults(t, calculated(t, bookOf(t, []string{word})), 0, map[string]string{"A3": "3", "B1": "10"})
}

// A long column is looked up in an index. It finds what a look at each cell
// finds: a zero as Python writes it (-0.0), the text TRUE beside the value,
// letters that have two small forms.
func TestCalcFindsAll(t *testing.T) {
	cells := map[string]any{"A13": `<c r="A13"><v>-0.0</v></c>`}
	for r := 1; r <= 60; r++ {
		if r != 13 {
			cells[fmt.Sprintf("A%d", r)] = r % 7
		}
		cells[fmt.Sprintf("B%d", r)] = []any{"ΑΘΗΝΑΣ", "x", "TRUE", true, false}[r%5]
		cells[fmt.Sprintf("C%d", r)] = 1
	}
	for i, f := range []string{"COUNTIF(A1:A60,0)", `SUMIF(A:A,"=0",C:C)`, "MATCH(0,A8:A60,0)", "COUNTIF(B1:B60,TRUE)", `COUNTIF(B1:B60,"TRUE")`, "COUNTIF(B1:B60,FALSE)", `COUNTIF(B1:B60,"αθηνας")`, `COUNTIF(B1:B60,"X")`} {
		cells[fmt.Sprintf("K%d", i+1)] = "=" + f
	}
	wantResults(t, calculated(t, bookOf(t, []string{calcSheetXML(cells)})), 0,
		map[string]string{"K1": "9", "K2": "9", "K3": "6", "K4": "none", "K5": "none", "K6": "12", "K7": "none", "K8": "12"})
}

// In which order Excel adds up a column isn't known, so the last digits of a
// large total aren't certain; its cents are, and are there.
func TestCalcKeepsCents(t *testing.T) {
	total := 0 // in cents
	d := calculated(t, bookOf(t, []string{calcRows(10_000, func(r int) string {
		cents := 25_000_000_00 + r*7919 + r%7
		total += cents
		cell := fmt.Sprintf(`<c r="A%d"><v>%d.%02d</v></c>`, r, cents/100, cents%100)
		if r <= 3 {
			cell += fmt.Sprintf(`<c r="B%d"><f>%s</f></c>`, r, []string{"SUM(A1:A10000)", "SUM(A:A)/2", `SUMIF(A:A,"&gt;0")`}[r-1])
		}
		return cell
	})})).sheets[0].data
	for i, want := range []int{total, total / 2, total} {
		if c := d.cellsOf(d.row(i + 1))[1]; c.v != numberSource(float64(want)/100) {
			t.Errorf("%s is %s, want %d cents", d.formula(c), c.v, want)
		}
	}
}

// The values that are added up go on where the conditions' sheet has ended: an
// empty cell meets "<>y".
func TestCalcConditionsEndBefore(t *testing.T) {
	short := calcSheetXML(map[string]any{"A1": "n", "A2": "y", "A3": "n"})
	long := map[string]any{}
	for r := 1; r <= 30; r++ {
		long[fmt.Sprintf("B%d", r)] = r
	}
	for i, f := range []string{`SUMIF(Sheet1!A:A,"<>y",B:B)`, `SUMIFS(B1:B30,Sheet1!A1:A30,"")`, `AVERAGEIF(Sheet1!A:A,"",B:B)`, `_xlfn.MAXIFS(B:B,Sheet1!A:A,"<>y")`, `COUNTIFS(Sheet1!A:A,"<>y",B:B,">0")`, `SUMIF(Sheet1!A1:A5,"<>y",B26)`} {
		long[fmt.Sprintf("D%d", i+1)] = "=" + f
	}
	b := calculated(t, bookOf(t, []string{short, calcSheetXML(long)}))
	wantResults(t, b, 1, map[string]string{"D1": "463", "D2": "459", "D3": "17", "D4": "30", "D5": "29", "D6": "113"})
}

func TestCalcFrom1904(t *testing.T) {
	b := calculated(t, bookOf(t, []string{calcSheetXML(map[string]any{"A1": "=DATE(2024,3,5)", "A2": "=YEAR(A1)", "A3": `=TEXT(0,"yyyy-mm-dd")`, "A4": "=WEEKDAY(A1)", "A5": `="2024-03-05"+0`, "A6": "=DATE(1903,1,1)"})},
		[2]string{"xl/workbook.xml", `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><workbookPr date1904="1"/><sheets>` + oneSheet + `</sheets></workbook>`}))
	wantResults(t, b, 0, map[string]string{"A1": "43894", "A2": "2024", "A3": `"1904-01-01"`, "A4": "3", "A5": "43894", "A6": "none"})
}

// The calculation stops when its time is over, says so, and goes on from
// there; what was shown until then isn't taken for the last word.
func TestCalcGoesOn(t *testing.T) {
	data := chained(t, 120_000)
	ctx := context.Background()
	b, err := openSheets(ctx, data)
	if err == nil {
		err = b.readSheet(ctx, data, b.sheets[0])
	}
	if err != nil {
		t.Fatal(err)
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if b.calculate(gone, data, 0, time.Now().Add(time.Minute)) || b.calculate(ctx, data, 0, time.Now()) || b.sheets[0].data.calcDone {
		t.Fatal("there was no time, and it says that it is done")
	}
	if got := result(b, 0, "A1"); got != "none" {
		t.Fatalf("not calculated yet, and it is %s", got)
	}
	asks := 1
	for !b.calculate(ctx, data, 0, time.Now().Add(20*time.Millisecond)) {
		if asks++; asks > 500 {
			t.Fatal("it doesn't come to an end")
		}
	}
	wantResults(t, b, 0, map[string]string{"A1": "120000", "B1": "7 (file)"})
	if b.calc != nil || !b.sheets[0].data.calcDone {
		t.Error("it is done, and something of it is kept")
	}
	if err := b.readSheet(ctx, data, b.sheets[1]); err != nil {
		t.Fatal(err)
	}
	if !b.calculate(ctx, data, 1, time.Now().Add(time.Minute)) {
		t.Fatal("the second sheet has its results already")
	}
	wantResults(t, b, 1, map[string]string{"A1": "120000", "A119999": "2"})
}

// The months of a report are texts like 2026-01, which are a date to some
// computers: totals by them are certain where the column has such texts alone.
func TestCalcByMonth(t *testing.T) {
	var rows strings.Builder
	for i, d := range []string{"46030", "46031", "46060", "46061", "46090"} { // January, twice, February, twice, March
		fmt.Fprintf(&rows, `<row r="%[1]d"><c r="A%[1]d"><v>%[2]s</v></c><c r="B%[1]d"><v>%[3]d</v></c><c r="C%[1]d"><f>TEXT(A%[1]d,"yyyy-mm")</f></c></row>`, i+1, d, 10<<i)
	}
	data := bookOf(t, []string{`<sheetData>` + rows.String() + `<row r="6"><c r="C6"/><c r="D6"><v>46023</v></c></row><row r="7"><c r="D7" t="inlineStr"><is><t>Jan 2026</t></is></c></row><row r="8"><c r="D8" t="inlineStr"><is><t>total</t></is></c></row>
		<row r="20"><c r="A20"><f>SUMIFS(B1:B5,C1:C5,"2026-01")</f></c><c r="B20"><f>SUMIF(C1:C5,"2026-02",B1:B5)</f></c><c r="C20"><f>COUNTIF(C1:C6,"&lt;&gt;2026-01")</f></c><c r="D20"><f>COUNTIFS(C1:C5,"=2026-03",B1:B5,"&gt;100")</f></c>
		<c r="E20"><f>COUNTIF(C1:C5,"2026-1")</f></c><c r="F20"><f>COUNTIF(D6,"2026-01")</f></c><c r="G20"><f>COUNTIF(D7,"2026-01")</f></c><c r="H20"><f>COUNTIF(D8,"2026-01")</f></c><c r="I20"><f>COUNTIF(C1:C5,"&gt;2026-01")</f></c></row></sheetData>`})
	b, _, err := openWhole(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	wantResults(t, b, 0, map[string]string{"C1": `"2026-01"`, "A20": "30", "B20": "120", "C20": "4", "D20": "1", "H20": "0",
		// written another way, beside a number or a date in words, or in an order
		"E20": "none", "F20": "none", "G20": "none", "I20": "none"})
}

// A page that was shown before its formulas had results has columns as wide
// as what they held then; the next one fits what came of them.
func TestCalcFitsResults(t *testing.T) {
	const cells = `<cols><col min="2" max="2" width="6" customWidth="1"/></cols><sheetData><row r="1" ht="40"><c r="A1"><v>1234567.25</v></c><c r="B1"><f>A1*1000</f></c><c r="C1"><f>A1*1000000000</f></c></row><row r="2" hidden="1"/><row r="3"><c r="A3"><v>1</v></c></row></sheetData>`
	data := bookOf(t, []string{cells})
	ctx := context.Background()
	layout := func(early bool) (widths, heights []span) {
		b, err := openSheets(ctx, data)
		if err == nil {
			err = b.readSheet(ctx, data, b.sheets[0])
		}
		if err == nil && early {
			_, err = b.page(ctx, 0, 1)
		}
		if err == nil && b.calculate(ctx, data, 0, time.Now().Add(time.Minute)) {
			_, err = b.page(ctx, 0, 1)
		}
		if err != nil {
			t.Fatal(err)
		}
		return b.sheets[0].data.Widths, b.sheets[0].data.Heights
	}
	w1, h1 := layout(false)
	w2, h2 := layout(true)
	if !reflect.DeepEqual(w1, w2) || !reflect.DeepEqual(h1, h2) || len(w1) < 2 {
		t.Errorf("shown at once: %v %v, shown before it was calculated: %v %v", w1, h1, w2, h2)
	}
}

// A summary of more sheets than there is memory for has what the first of them
// say.
func TestCalcReadsSoManySheets(t *testing.T) {
	defer func(n int) { calcMostLoaded = n }(calcMostLoaded)
	data := bookOf(t, []string{calcSheetXML(map[string]any{"A1": "=Sheet2!A1", "A2": "=Sheet3!A1", "A3": "=Sheet4!A1", "A4": "=1+1"}),
		calcSheetXML(map[string]any{"A1": 2}), calcSheetXML(map[string]any{"A1": 3}), calcSheetXML(map[string]any{"A1": 4})})
	b, err := openSheets(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	// (how many cells a sheet has isn't known before it is read: as many as its XML has room for)
	for _, sh := range b.sheets {
		if err := b.readSheet(context.Background(), data, sh); err != nil {
			t.Fatal(err)
		}
	}
	next, own, other := int(b.sheets[1].xml/16)*(cellHeld+cellCalc), b.sheets[0].data.size()+4*cellCalc, b.sheets[1].data.size()+cellCalc+1
	calcMostLoaded = own + next - 1
	wantResults(t, calculated(t, data), 0, map[string]string{"A1": "none", "A4": "2"})
	calcMostLoaded = own + other + next
	wantResults(t, calculated(t, data), 0, map[string]string{"A1": "2", "A2": "3", "A3": "none", "A4": "2"})
}

// Formulas over many rows: what takes a time that grows with rows times
// formulas would be noticed here.
func TestCalcIsFast(t *testing.T) {
	const n = 20_000
	var b strings.Builder
	b.WriteString("<sheetData>")
	for r := 1; r <= n; r++ {
		fmt.Fprintf(&b, `<row r="%d"><c r="A%d"><v>%d</v></c><c r="B%d"><v>%d.25</v></c>`, r, r, r*7919%n, r, r%100)
		for i, f := range []string{"COUNTIF(A:A,A%d)", "SUM(B$1:B%d)", "B%d/SUM(B$1:B$20000)", "SUMIFS(B:B,A:A,A%d,B:B,\"&gt;1\")", "VLOOKUP(A%d,A:B,2,FALSE)", "RANK(B%d,B$1:B$20000)"} {
			fmt.Fprintf(&b, `<c r="%c%d"><f>`+f+`</f></c>`, 'C'+i, r, r)
		}
		b.WriteString("</row>")
	}
	b.WriteString("</sheetData>")
	data := bookOf(t, []string{b.String()})
	t0 := time.Now()
	book := calculated(t, data)
	if took := time.Since(t0); took > 20*time.Second {
		t.Errorf("120,000 formulas over 20,000 rows took %v", took)
	}
	wantResults(t, book, 0, map[string]string{"C5": "1", cellName(4, 20000): "995000", "F1": "1.25", "G2": "2.25", "H99": "1"})
}

// A copied formula of 900,000 characters on 12,000 cells took a page 25
// seconds: it is cut to what Excel allows, and taken apart once.
func TestFormulaTextIsBounded(t *testing.T) {
	long := "A1" + strings.Repeat("+$B1+A$1+SUM(C:C)", 50_000)
	var b strings.Builder
	b.WriteString("<sheetData>")
	for r := 1; r <= 600; r++ {
		fmt.Fprintf(&b, `<row r="%d">`, r)
		for c := 1; c <= 20; c++ {
			if r == 1 && c == 1 {
				fmt.Fprintf(&b, `<c r="A1"><f t="shared" ref="A1:T600" si="0">%s</f><v>1</v></c>`, long)
				continue
			}
			fmt.Fprintf(&b, `<c r="%s%d"><f t="shared" si="0"/><v>1</v></c>`, colName(c), r)
		}
		b.WriteString("</row>")
	}
	b.WriteString("</sheetData>")
	t0 := time.Now()
	_, pages, err := openWhole(context.Background(), bookOf(t, []string{b.String()}))
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(t0); took > 10*time.Second {
		t.Errorf("it took %v", took)
	}
	if f := pages[0][0].Cells[1][1].Form; !strings.HasPrefix(f, "B2+$B2+B$1+SUM(D:D)+") || len(f) > 4100 {
		t.Errorf("the copy one row down and one to the right is %d bytes: %s", len(f), clip(f, 60))
	}
	if text := calculated(t, bookOf(t, []string{calcSheetXML(map[string]any{"A1": "=" + strings.Repeat("1+", 5000) + "1"})})); result(text, 0, "A1") != "none" {
		t.Error("a formula longer than Excel takes has a result")
	}
}

// Texts that come to more than is kept: some of the formulas have them, the
// others are shown as themselves, and so is the rest of the sheet.
func TestCalcTextsAreBounded(t *testing.T) {
	cells := map[string]any{"B1": `=REPT("x",32768)`, "B2": `=B3&"x"`, "B3": `=REPT("é",32767)`, "B4": "=1+1"}
	for r := 1; r <= 2500; r++ {
		cells[fmt.Sprintf("A%d", r)] = `=REPT("x",32000)`
	}
	b := calculated(t, bookOf(t, []string{calcSheetXML(cells)}))
	wantResults(t, b, 0, map[string]string{"B1": "#VALUE!", "B2": "none", "B3": strconv.Quote(strings.Repeat("é", 32767)), "B4": "2"})
	have, size := 0, 0
	for _, c := range b.sheets[0].data.cells {
		if c.kind != cellNone {
			have, size = have+1, size+len(c.v)
		}
	}
	if have < 900 || have > 1100 || size > calcMostText {
		t.Errorf("%d cells have %d bytes of text", have, size)
	}
}

// Small files whose formulas ask for more than there is: they have no result,
// soon, and what they took is given back.
func TestCalcGivesUp(t *testing.T) {
	deep := "A1:A800000"
	for range 100 {
		deep = "A1:A800000*(" + deep + ")"
	}
	b := calculated(t, bookOf(t, []string{calcSheetXML(map[string]any{
		"A1": 1, "A800000": 2, "B1": "=SUMPRODUCT(" + deep + ")", "B2": "=SUMPRODUCT(A1:A800000*2)", "B3": strings.Repeat("a", 32000), "B4": `=SEARCH("*a*a*a*b",B3)`, "B5": `=COUNTIF(B3,"*a*a*a*b")`,
		"B6": "=SUM(A1:XFD1048576)", "B7": "=WORKDAY(45000,9999999)", "B8": `=TEXTJOIN(",",FALSE,A:A)`, "B9": "=SUM(ROW(1:1048576)*COLUMN(A:XFD))", "C1": "{=SUM(ROW(1:1048576)*COLUMN(A:XFD))}", "C2": `{=SUM(LEN(REPT("x",32000)&ROW(1:100000)))}`,
	})}))
	many := ""
	for i := range 9 {
		many += fmt.Sprintf(`<definedName name="N%dx">%s1</definedName>`, i, strings.Repeat(fmt.Sprintf("N%dx+", i+1), 1000))
	}
	wantResults(t, calculated(t, bookOf(t, []string{calcSheetXML(map[string]any{"A1": "=N0x", "A2": "=N7x"})}, calcBookXML(oneSheet, "<definedNames>"+many+`<definedName name="N9x">1</definedName></definedNames>`))), 0,
		map[string]string{"A1": "none", "A2": "none"})
	wantResults(t, b, 0, map[string]string{"B1": "none", "B2": "6", "B4": "none", "B5": "0", "B7": "#NUM!", "B8": "none", "C1": "none", "C2": "none"})
}

func FuzzFormula(f *testing.F) {
	for _, s := range []string{
		`SUM(A1:B2,"x",{1,2;3,4})*-2^2%`, `IF(A1>=1,'Sheet2'!A1&"é",Sales[[#All],[a]])`, `VLOOKUP(B$1,$A:$B,2,)`, `SUMPRODUCT((A1:A9="x")*(B:B>1))`, `_xlfn.XLOOKUP(A1,A:A,B:B,,0,-1)`, `INDIRECT("A"&ROW())`, `OFFSET(A1,1,1,B1,2):C5`,
		`TEXT(A1,"[h]:mm;0.00E+0")`, `1:3 A:B`, `(A1,B2)`, `DATE(2024,A1,B1)-WORKDAY(45000,A2)`, `SUBTOTAL(109,A1:B9)`, `IRR({-100,60,60})`, `Sheet1:Sheet2!A1`, `COUNTIFS(A:A,">"&A1,B:B,"<>")`, `SEARCH("*~?",A1)`, `#REF!+#N/A`, `REPT(B1,99999)`, `NETWORKDAYS.INTL(1000,9E5,"0000011",A1:A9)`,
	} {
		f.Add(s, 3.5, "t", 1, 2)
	}
	f.Fuzz(func(t *testing.T, s string, n float64, text string, dc, dr int) {
		p := splitFormula(s)
		var all strings.Builder
		for _, x := range p {
			all.WriteString(x.s)
		}
		if all.String() != s {
			t.Fatalf("%q in pieces is %q", s, all.String())
		}
		moved(s, dc%100, dr%100)
		if math.IsNaN(n) || math.IsInf(n, 0) || len(s) > 2000 || len(text) > 200 {
			return
		}
		calcBroke = func(x any) { panic(fmt.Sprintf("%q over %v and %q: %v", s, n, text, x)) }
		defer func() { calcBroke = nil }()
		// the workbook is put together without a file: a zip's checksums and XML keep a fuzzer from the formula
		b := &viewBook{looks: newSheetLooks(nil, nil, dr&1 == 1), d1904: dr&1 == 1, now: time.Unix(1.7e9, 0)}
		for i := range 2 {
			d := &sheetData{formulas: []viewFormula{{text: s}, {text: s, dc: int32(dc % 3), dr: int32(dr % 3)}, {text: "A1+1"}}}
			for r := range int32(4) {
				at := int32(len(d.cells))
				d.cells = append(d.cells, viewCell{c: 1, kind: cellNumber, v: numberSource(n * float64(r))}, viewCell{c: 2, v: text}, viewCell{c: 3, f: 1 + (r+int32(i))%3, kind: cellNone})
				if r == 2 {
					d.arrays = map[int32]rect{1: {3, 3, 3, 3}}
				}
				d.rows = append(d.rows, viewRow{r: r + 1, at: at, n: 3})
			}
			b.sheets = append(b.sheets, &viewSheet{Name: fmt.Sprint("Sheet", i+1), data: d})
		}
		for i := range b.sheets {
			b.calculate(fuzzCtx(t), nil, i, time.Now().Add(5*time.Second))
			for _, c := range b.sheets[i].data.cells {
				if c.kind == cellNumber && !isNumber(c.v) {
					t.Fatalf("%q comes to the number %q", s, c.v)
				}
			}
		}
	})
}
