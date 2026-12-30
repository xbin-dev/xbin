package main

import (
	"fmt"
	"testing"
	"time"
)

// After a change no stored result contradicts another: what an array formula
// fills has its values too.
func TestSheetWriteFillsArrays(t *testing.T) {
	d := newSheetDesk(t)
	spill := `<c cm="1"><f t="array" ref="C2:C4">A2:A4*B2:B4</f><v>10</v></c>`
	d.put("s.xlsx", bookOf(t, []string{rowsXML("Qty ~ Price ~ Amount", "2 ~ 5 ~ "+spill, "4 ~ 10 ~ 40", "6 ~ 15 ~ 90", "Total ~  ~ =SUM(C2:C4)|140")}))
	d.write("s.xlsx", `[{"op":"set","cell":"A3","value":400}]`)
	if s := resultsIn(t, d.file("s.xlsx"), 1, "C2", "C3", "C4", "C5"); s != "10 4000 90 4100" {
		t.Error(s)
	}
	mustContain(t, "the formula", d.part("s.xlsx", "xl/worksheets/sheet1.xml"), `cm="1"><f t="array" ref="C2:C4">A2:A4*B2:B4</f>`)
	// a library writes the first cell alone, and rows may be missing
	d.put("p.xlsx", bookOf(t, []string{`<sheetData><row r="1"><c r="A1"><v>2</v></c><c r="B1"><v>3</v></c></row><row r="3"><c r="B3"><f t="array" ref="B3:C6">A1:B1*{1;2;3;4}</f></c><c r="E3"><v>1</v></c></row><row r="5"/></sheetData>`}))
	d.write("p.xlsx", `[{"op":"set","cell":"A1","value":5}]`)
	mustContain(t, "filled", d.part("p.xlsx", "xl/worksheets/sheet1.xml"), `<row r="3"><c r="B3"><f t="array" ref="B3:C6">A1:B1*{1;2;3;4}</f><v>5</v></c><c r="C3"><v>3</v></c><c r="E3"><v>1</v></c></row>`+
		`<row r="4"><c r="B4"><v>10</v></c><c r="C4"><v>6</v></c></row><row r="5"><c r="B5"><v>15</v></c><c r="C5"><v>9</v></c></row><row r="6"><c r="B6"><v>20</v></c><c r="C6"><v>12</v></c></row></sheetData>`)
	// the array goes with its formula; what it fills isn't to be written to
	mustContain(t, "part of it", d.refused("s.xlsx", `[{"op":"set","cell":"C3","value":1}]`), "C3 is filled by the array formula in C2 (C2:C4)")
	mustContain(t, "part of it", d.refused("s.xlsx", `[{"op":"clear","range":"A3:C3"}]`), "C3 is filled by the array formula in C2")
	d.write("s.xlsx", `[{"op":"set","cell":"A3","values":[[4,10,null]]},{"op":"formula","cell":"C2","formula":"=A2*B2"}]`)
	if s := resultsIn(t, d.file("s.xlsx"), 1, "C2", "C3", "C4", "C5"); s != "10 - - 10" {
		t.Error(s)
	}
	mustLack(t, "a dynamic array's mark", d.part("s.xlsx", "xl/worksheets/sheet1.xml"), "cm=")
}

// A workbook that was changed is calculated anew when Excel opens it, and in
// an order that Excel makes anew too: the one there was names cells whose
// formulas may be gone.
func TestSheetWriteIsCalculatedAnew(t *testing.T) {
	d := newSheetDesk(t)
	d.put("e.xlsx", everywhere(t))
	d.write("e.xlsx", `[{"op":"style","sheet":"Sum","range":"A1","bold":true}]`)
	mustLack(t, "a look", d.part("e.xlsx", "xl/workbook.xml"), "calcPr")
	mustContain(t, "a look", d.part("e.xlsx", "xl/_rels/workbook.xml.rels"), "calcChain.xml")
	d.write("e.xlsx", `[{"op":"set","sheet":"Data 1","cell":"C1","value":5}]`)
	mustContain(t, "workbook", d.part("e.xlsx", "xl/workbook.xml"), `</definedNames><calcPr fullCalcOnLoad="1"/>`)
	mustLack(t, "rels", d.part("e.xlsx", "xl/_rels/workbook.xml.rels")+d.part("e.xlsx", "[Content_Types].xml"), "calcChain")
	d.put("p.xlsx", bookOf(t, []string{rowsXML("1")}, [2]string{"xl/workbook.xml", `<workbook xmlns="` + ooxMain + `" xmlns:r="` + ooxRels + `"><sheets><sheet name="A" sheetId="1" r:id="rId1"/></sheets><calcPr calcId="191029" fullCalcOnLoad="0"/></workbook>`}))
	d.write("p.xlsx", `[{"op":"set","cell":"A1","value":5}]`)
	mustContain(t, "marked", d.part("p.xlsx", "xl/workbook.xml"), `<calcPr calcId="191029" fullCalcOnLoad="1"`)
}

// A result that can't be told here stays where the change doesn't reach it,
// and goes where it does, through whatever the formulas read.
func TestSheetWriteOldResults(t *testing.T) {
	// (XIRR isn't calculated here: it stands for all that isn't)
	x := func(of string) string { return "=XIRR(" + of + ")" }
	names := `<definedNames><definedName name="Rate">Sheet2!$A$1</definedName><definedName name="Far">Sheet2!$A$9</definedName><definedName name="Both">Rate+Far</definedName><definedName name="Here">Sheet1!A1</definedName><definedName name="Local" localSheetId="0">Sheet1!$A$1</definedName></definedNames>`
	main := `<workbook xmlns="` + ooxMain + `" xmlns:r="` + ooxRels + `"><sheets><sheet name="Sheet1" sheetId="1" r:id="rId1"/><sheet name="Sheet2" sheetId="2" r:id="rId2"/><sheet name="Sheet3" sheetId="3" r:id="rId3"/></sheets>` + names + `</workbook>`
	book := bookOf(t, []string{
		rowsXML("1 ~ 2 ~ 3", "=A1*0+5|5 ~ =A1+1|2 ~ =C1|3",
			// what reads A1, and what doesn't
			x("A1,1")+"|.1 ~ "+x("B1,1")+"|.2 ~ "+x("A1:C1,1")+"|.3 ~ "+x("$C1,1")+"|.4 ~ "+x("A:A,1")+"|.5 ~ "+x("2:2,1")+"|.6 ~ "+x("1:1,1")+"|.7",
			// through others: results that stay the same (A2) and that don't (B2), and others that aren't told
			x("A2,1")+"|.1 ~ "+x("B2,1")+"|.2 ~ "+x("C2,1")+"|.3 ~ "+x("A3,1")+"|.4 ~ "+x("B3,1")+"|.5 ~ "+x("E5,1")+"|.6",
			x("B4,1")+"|.1 ~ "+x("F4,1")+"|.2 ~ "+x("E4,1")+"|.3 ~  ~ "+x("G5,1")+"|.5 ~  ~ "+x("A5,1")+"|.7",
			// names, tables, texts, other workbooks, ranges to somewhere
			x("Rate,1")+"|.1 ~ "+x("Here,1")+"|.2 ~ "+x("Local,1")+"|.3 ~ "+x(`INDIRECT("C1"),1`)+"|.4 ~ "+x("Costs[Qty],1")+"|.5 ~ "+x("[1]Sheet1!A1,C1")+"|.6 ~ "+x("Both,1")+"|.7",
			x("C1:INDEX(C1:C2,1),1")+"|.1 ~ "+x("Sheet2:Sheet3!A1,1")+"|.2 ~ "+x("Sheet1:Sheet3!A1,1")+"|.3 ~ =C1+|4 ~ =A1+|5 ~ "+x("LET(a1x,C1,a1x*2),1")+"|.6 ~ "+x("Nobody,C1")+"|.7"),
		rowsXML("7", x("Sheet1!A1,1")+"|.1", x("Sheet1!B1,1")+"|.2"),
		rowsXML("7", "Item ~ Qty", "a ~ 1") + `<tableParts count="1"><tablePart r:id="rId1"/></tableParts>`,
	}, [2]string{"xl/workbook.xml", main},
		[2]string{"xl/worksheets/_rels/sheet3.xml.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="` + ooxRels + `/table" Target="../tables/table1.xml"/></Relationships>`},
		[2]string{"xl/tables/table1.xml", `<table xmlns="` + ooxMain + `" id="1" name="Costs" displayName="Costs" ref="A2:B3"><tableColumns count="2"><tableColumn id="1" name="Item"/><tableColumn id="2" name="Qty"/></tableColumns></table>`})
	d := newSheetDesk(t)
	see := func(what string, sheet int, want string, cells ...string) {
		t.Helper()
		if got := resultsIn(t, d.file("o.xlsx"), sheet, cells...); got != want {
			t.Errorf("%s: %s, want %s", what, got, want)
		}
	}
	d.put("o.xlsx", book)
	d.write("o.xlsx", `[{"op":"set","sheet":"Sheet1","cell":"A1","value":10}]`)
	see("calculated", 1, "5 11 3", "A2", "B2", "C2")
	see("what reads it", 1, "- .2 - .4 - - -", "A3", "B3", "C3", "D3", "E3", "F3", "G3")
	see("through others", 1, ".1 - .3 - .5 -", "A4", "B4", "C4", "D4", "E4", "F4")
	see("and others", 1, "- - .3 - -", "A5", "B5", "C5", "E5", "G5")
	see("names and the like", 1, ".1 - - - .5 .6 .7", "A6", "B6", "C6", "D6", "E6", "F6", "G6")
	see("ranges, no formulas", 1, "- .2 - 4 - .6 .7", "A7", "B7", "C7", "D7", "E7", "F7", "G7")
	see("another sheet", 2, "- .2", "A2", "A3")

	d.put("o.xlsx", book)
	d.write("o.xlsx", `[{"op":"set","sheet":"Sheet2","cell":"A9","value":10},{"op":"set","sheet":"Sheet3","cell":"B3","value":10}]`)
	see("by a name of a name and a table", 1, ".1 .4 - .6 -", "A6", "D3", "E6", "F6", "G6")
	see("what else there is", 1, ".1 .1", "A3", "A4")

	d.put("o.xlsx", book)
	d.write("o.xlsx", `[{"op":"set","sheet":"Sheet1","cell":"A1","value":10},{"op":"rename_sheet","from":"Sheet1","to":"One"}]`)
	see("written before it had another name", 1, "- .2 - .4", "A3", "B3", "C3", "D3")

	d.put("o.xlsx", book)
	d.write("o.xlsx", `[{"op":"style","sheet":"Sheet1","range":"A1:C7","bold":true}]`)
	see("a look changes nothing", 1, ".1 .3 .4 5", "A3", "C6", "D6", "E7")
	d.write("o.xlsx", `[{"op":"add_sheet","name":"New"}]`)
	see("sheets that come", 1, ".1 .1 - -", "A3", "A6", "D6", "B7")
}

// What reads all that a formula fills (C2#) has no old result beside new ones,
// though the first of those is the same still.
func TestSheetWriteOldResultOfSpilled(t *testing.T) {
	d := newSheetDesk(t)
	spill := `<c cm="1"><f t="array" ref="C1:C3">A1:A3*1</f><v>1</v></c>`
	d.put("s.xlsx", bookOf(t, []string{rowsXML("1 ~  ~ "+spill+" ~ =SUM(_xlfn.ANCHORARRAY(C1))|6 ~ =XIRR(Top,A1)|.5 ~ =XIRR(_xlfn.ANCHORARRAY(B9),A1)|.7", "2 ~  ~ 2 ~ =SUM(_xlfn.ANCHORARRAY(Sheet1!C1))|6", "3 ~  ~ 3 ~ =SUM(C1:C3)|6")},
		[2]string{"xl/workbook.xml", `<workbook xmlns="` + ooxMain + `" xmlns:r="` + ooxRels + `"><sheets><sheet name="Sheet1" sheetId="1" r:id="rId1"/></sheets><definedNames><definedName name="Top">_xlfn.ANCHORARRAY(Sheet1!$C$1)</definedName></definedNames></workbook>`}))
	d.write("s.xlsx", `[{"op":"set","cell":"A2","value":20}]`)
	if s := resultsIn(t, d.file("s.xlsx"), 1, "C1", "C2", "D1", "D2", "D3", "E1", "F1"); s != "1 20 - - 24 - .7" {
		t.Error(s)
	}
}

// An Excel in another language has other words for the same (styczeń, 0,5x):
// they stay where nothing they are made of has changed.
func TestSheetWriteOldWords(t *testing.T) {
	d := newSheetDesk(t)
	word := func(fx, v string) string {
		return `<c t="str"><f>` + xmlTextMarks.Replace(fx) + `</f><v>` + v + `</v></c>`
	}
	d.put("w.xlsx", bookOf(t, []string{rowsXML("46023 ~ " + word(`TEXT(A1,"mmmm")`, "styczeń") + " ~ " + word(`B1&"!"`, "styczeń!") + " ~ 0.5 ~ " + word(`D1&"x"`, "0,5x") + " ~ =1+1|3 ~ " + word(`TEXT(INDIRECT("A1"),"mmmm")`, "styczeń"))}))
	d.write("w.xlsx", `[{"op":"set","cell":"A5","value":7}]`)
	if s := resultsIn(t, d.file("w.xlsx"), 1, "B1", "C1", "E1", "F1", "G1"); s != "styczeń styczeń! 0,5x 2 January" {
		t.Error(s)
	}
	d.write("w.xlsx", `[{"op":"set","cell":"A1","value":46054}]`)
	if s := resultsIn(t, d.file("w.xlsx"), 1, "B1", "C1", "E1"); s != "February February! 0,5x" {
		t.Error(s)
	}
}

// What reads more cells than it names, or the clock, has no old result either.
func TestSheetWriteOldResultReadsMore(t *testing.T) {
	d := newSheetDesk(t)
	d.put("m.xlsx", bookOf(t, []string{rowsXML(`x ~ 1 ~ =XIRR(SUMIF(A1:A3,"x",B1),1)|.1 ~ =XIRR(SUMIF(A1:A3,"x",B1:B3),1)|.2 ~ =XIRR(SUMIF(A1:A3,"x"),1)|.3 ~ =XIRR(AVERAGEIF(Keys,"x",B$1:B$2),1)|.4 ~ =XIRR(Z99,TODAY())|.5 ~ =XIRR(SUMIF(Keys,"x",C1:C3),1)|.6`, "y ~ 2", "x ~ 3")},
		[2]string{"xl/workbook.xml", `<workbook xmlns="` + ooxMain + `" xmlns:r="` + ooxRels + `"><sheets><sheet name="Sheet1" sheetId="1" r:id="rId1"/></sheets><definedNames><definedName name="Keys">Sheet1!$A$1:$A$3</definedName></definedNames></workbook>`}))
	d.write("m.xlsx", `[{"op":"set","cell":"B3","value":9}]`)
	if s := resultsIn(t, d.file("m.xlsx"), 1, "C1", "D1", "E1", "F1", "G1", "H1"); s != "- - .3 - - -" {
		t.Error(s)
	}
	d.write("m.xlsx", `[{"op":"set","cell":"J9","value":9}]`)
	if s := resultsIn(t, d.file("m.xlsx"), 1, "E1"); s != ".3" {
		t.Error(s)
	}
}

// Of a sheet that is larger than is read: a formula further on loses its
// result, and so does what reads it.
func TestSheetWriteOldResultsFurtherOn(t *testing.T) {
	far := `<sheetData><row r="1"><c r="A1"><v>1</v></c><c r="B1"><f>XIRR(XFD1,1)</f><v>.1</v></c><c r="C1"><f>XIRR(AAA9,1)</f><v>.2</v></c><c r="XFD1"><f>A1*2</f><v>2</v></c></row></sheetData>`
	d := newSheetDesk(t)
	d.put("f.xlsx", bookOf(t, []string{far, rowsXML("=XIRR(Sheet1!XFC1:XFD3,1)|.3 ~ =XIRR(Sheet1!A2,1)|.4")}))
	d.write("f.xlsx", `[{"op":"set","sheet":"Sheet1","cell":"A1","value":5}]`)
	if s := resultsIn(t, d.file("f.xlsx"), 1, "B1", "C1", "XFD1") + " " + resultsIn(t, d.file("f.xlsx"), 2, "A1", "B1"); s != "- .2 - - .4" {
		t.Error(s)
	}
}

// Another name changes what some formulas say, and a sheet less what those
// come to that went through it.
func TestSheetWriteOldResultsOfNames(t *testing.T) {
	names := `<definedNames><definedName name="All">SUM(Sheet1:Sheet2!$A$1)</definedName></definedNames>`
	book := bookOf(t, []string{rowsXML("1"), rowsXML("2 ~ =CELL(\"filename\",A1)|[b.xlsx]Sheet2 ~ =_xlfn.FORMULATEXT(D1)|Sheet1!A1 ~ =Sheet1!A1|1 ~ =XIRR(A1,1)|.1"), rowsXML("=XIRR(Sheet1:Sheet2!A1,1)|.2 ~ =XIRR(All,1)|.3 ~ =XIRR(Sheet2!A1,1)|.4 ~ =SUM(Sheet1:Sheet2!A1)|3 ~ =XIRR(Sheet2:Sheet3!C9,1)|.5")},
		[2]string{"xl/workbook.xml", `<workbook xmlns="` + ooxMain + `" xmlns:r="` + ooxRels + `"><sheets><sheet name="Sheet1" sheetId="1" r:id="rId1"/><sheet name="Sheet2" sheetId="2" r:id="rId2"/><sheet name="Sheet3" sheetId="3" r:id="rId3"/></sheets>` + names + `</workbook>`})
	d := newSheetDesk(t)
	d.put("n.xlsx", book)
	d.write("n.xlsx", `[{"op":"rename_sheet","from":"Sheet1","to":"One"}]`)
	if s := resultsIn(t, d.file("n.xlsx"), 2, "B1", "C1", "D1", "E1") + " " + resultsIn(t, d.file("n.xlsx"), 3, "A1", "B1", "C1", "D1"); s != "- - 1 .1 .2 .3 .4 3" {
		t.Error("renamed: " + s)
	}
	d.put("n.xlsx", book)
	d.write("n.xlsx", `[{"op":"delete_sheet","name":"Sheet1"},{"op":"rename_sheet","from":"Sheet3","to":"Sum"}]`)
	part := d.part("n.xlsx", "xl/worksheets/sheet3.xml")
	mustContain(t, "formulas", part, "<f>XIRR(Sheet2!A1,1)</f>", "<f>SUM(Sheet2!A1)</f><v>2</v>")
	if s := resultsIn(t, d.file("n.xlsx"), 3, "A1", "B1", "C1", "D1"); s != "- - .4 2" {
		t.Error("deleted: " + s)
	}
}

// The walk has a bound, and what isn't known then has no result.
func TestSheetWriteReachBound(t *testing.T) {
	const n = 30_000
	var rows []string
	for i := 1; i <= n; i++ { // each reads the one below: the worst order for going down
		rows = append(rows, fmt.Sprintf("=XIRR(A%d,1)|0.5 ~ =XIRR(C%d,1)|0.25", i+1, i))
	}
	data := bookOf(t, []string{rowsXML(append(rows, "1")...)})
	from := time.Now()
	out, _ := sheetWritten(t, data, fmt.Sprintf(`[{"op":"set","sheet":"Sheet1","cell":"A%d","value":2}]`, n+1))
	if took := time.Since(from); took > 20*time.Second {
		t.Errorf("%v", took)
	}
	if s := resultsIn(t, out, 1, "A1", "A2", "A29999", "B1", "B30000"); s != "- - - 0.25 0.25" {
		t.Error(s)
	}
	// (with nothing left to spend, none of the others stays either)
	for left, want := range map[int]byte{1000: fateStays, 3: fateGoes} {
		b := &viewBook{sheets: []*viewSheet{{Name: "S", data: &sheetData{}}}}
		r := &sheetReach{b: b, wrote: [][]xlsxRange{{{1, 1, 1, 1}}}, other: []map[int]*rowSet{{}}, left: left}
		fates := [][]byte{make([]byte, 5)}
		var open []reachWaits
		for i := range fates[0] {
			open = append(open, reachWaits{0, i, 9, i + 1, []sheetPlace{{0, xlsxRange{5, 5, 5, 5}}}, nil})
		}
		r.spread(open, fates)
		if fates[0][0] != want || fates[0][4] != want {
			t.Errorf("%d looks: %v", left, fates)
		}
	}
}

func TestRowSet(t *testing.T) {
	s := &rowSet{}
	in := []int{1, 63, 64, 200, 5000, 70_000, 1 << 20}
	for _, r := range in {
		s.add(r)
	}
	for _, c := range []struct {
		a, b int
		want bool
	}{{1, 1, true}, {2, 62, false}, {2, 63, true}, {65, 199, false}, {65, 200, true}, {201, 4999, false}, {201, 5000, true}, {5001, 69_999, false}, {5001, 70_000, true}, {70_001, 1<<20 - 1, false}, {70_001, 1 << 20, true}, {9, 3, false}, {1 << 21, 1 << 22, false}, {0, 1 << 22, true}} {
		if got := s.any(c.a, c.b); got != c.want {
			t.Errorf("%d to %d: %v", c.a, c.b, got)
		}
	}
	if (&rowSet{}).any(1, 9) {
		t.Error("an empty one has a row")
	}
}
