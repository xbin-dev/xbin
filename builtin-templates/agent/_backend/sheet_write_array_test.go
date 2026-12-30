package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// A formula that goes through a range where one value is wanted is an array
// formula in the file, as Excel saves it: read as any other it has another
// result there, or none.
func TestSheetWriteArrayFormulas(t *testing.T) {
	d := newSheetDesk(t)
	d.write("a.xlsx", `[{"op":"set","sheet":"S","cell":"A1","values":[["Kind","Qty","Price"],["Food",2,5],["Rent",4,10],["Food",6,15]]}]`)
	out := d.write("a.xlsx", `[{"op":"set","cell":"E1","values":[["=SUM(IF(A2:A4=\"Food\",B2:B4))"],["=INDEX(C2:C4,MATCH(1,(A2:A4=\"Food\")*(B2:B4>3),0))"],["=SUM(1/COUNTIF(A2:A4,A2:A4))"],["=SUMPRODUCT((A2:A4=\"Food\")*C2:C4)"],["=SUM(B2:B4)"],["=VLOOKUP(\"Rent\",A2:C4,3,FALSE)"]]},
		{"op":"formula","cell":"G2","formula":"=B2:B4*C2:C4"},{"op":"formula","cell":"H2","formula":"=SUM(G2:G4)"},{"op":"formula","cell":"J2","formula":"=TRANSPOSE(A2:A4)"}]`)
	mustContain(t, "results", out, "S!E1 → 8", "S!E2 → 15", "S!E3 → 2", "S!E4 → 20", "S!G2 → 10 (it fills G2:G4)", "S!H2 → 140", "S!J2 → Food (it fills J2:L2)")
	part := d.part("a.xlsx", "xl/worksheets/sheet1.xml")
	mustContain(t, "marks", part, `<c r="E1"><f t="array" ref="E1">SUM(IF(`, `<c r="E2"><f t="array" ref="E2">INDEX(`, `<c r="E4"><f>SUMPRODUCT(`, `<c r="E5"><f>SUM(`, `<c r="E6"><f>VLOOKUP(`,
		`<c r="G2" cm="1"><f t="array" ref="G2:G4">B2:B4*C2:C4</f><v>10</v></c>`, `<c r="G3"><v>40</v></c>`, `<c r="G4"><v>90</v></c>`, `<c r="J2" cm="1" t="str"><f t="array" ref="J2:L2">`, `<c r="L2" t="str"><v>Food</v></c>`)
	mustContain(t, "metadata", d.part("a.xlsx", "xl/metadata.xml"), `name="XLDAPR"`, `fDynamic="1"`, `<cellMetadata count="1"><bk><rc t="1" v="0"/></bk></cellMetadata>`)
	mustContain(t, "types", d.part("a.xlsx", "[Content_Types].xml"), `PartName="/xl/metadata.xml"`)
	if n := strings.Count(d.part("a.xlsx", "xl/_rels/workbook.xml.rels"), "metadata.xml"); n != 1 {
		t.Errorf("%d relationships", n)
	}
	mustContain(t, "read", d.read("a.xlsx"), "G2 =B2:B4*C2:C4 → 10", "| 4 | Food | 6 | 15 |  | 20 |  | 90 |")
	// one that takes a single value by its sign isn't one
	mustContain(t, "with an @", d.write("one.xlsx", `[{"op":"set","sheet":"S","cell":"A1","values":[[1,"=@A1:A3*2","=SUM(@A1:A3,1)"],[2,"=@A1:A3*2"]]}]`), "S!B1 → 2\n", "S!C1 → not calculated here", "S!B2 → 4")
	mustContain(t, "with an @", d.part("one.xlsx", "xl/worksheets/sheet1.xml"), `<c r="B1"><f>A1:A3*2</f><v>2</v></c>`, `<c r="B2"><f>A1:A3*2</f><v>4</v></c>`, `<c r="C1"><f>SUM(_xlfn.SINGLE(A1:A3),1)</f></c>`)
	// a change later on: the whole of it is new, and the workbook has the mark already
	out = d.write("a.xlsx", `[{"op":"set","cell":"B3","value":40},{"op":"formula","cell":"N2","formula":"=B2:B4+0"}]`)
	mustContain(t, "again", out, "S!N2 → 2 (it fills N2:N4)")
	if s := resultsIn(t, d.file("a.xlsx"), 1, "G2", "G3", "G4", "H2", "N3"); s != "10 400 90 500 40" {
		t.Error(s)
	}
	if n := strings.Count(d.part("a.xlsx", "xl/_rels/workbook.xml.rels"), "metadata.xml"); n != 1 {
		t.Errorf("%d relationships", n)
	}
	// no room for all of its values
	out = d.write("a.xlsx", `[{"op":"set","cell":"P3","value":"x"},{"op":"formula","cell":"P2","formula":"=B2:B4"},{"op":"formula","cell":"Q2","formula":"=B2:B4"},{"op":"formula","cell":"Q4","formula":"=1"},{"op":"formula","cell":"R2","formula":"=SORT(B2:C4)"},{"op":"formula","cell":"S2","formula":"=B2:B4"}]`)
	mustContain(t, "in the way", out, "S!P2 =B2:B4: it has 3 values, for P2:P4, and P3 isn't empty: Excel shows #SPILL!", "S!Q2 =B2:B4: it has 3 values, for Q2:Q4, and Q4 isn't empty", "S!R2 =SORT(B2:C4): it has 6 values, for R2:S4, and S2 isn't empty", "S!S2 → 2 (it fills S2:S4)")
}

// A formula whose values have no room shows #SPILL! in Excel, not the first of
// them: it has no result, and neither has what reads it.
func TestSheetWriteNoRoom(t *testing.T) {
	d := newSheetDesk(t)
	d.put("r.xlsx", bookOf(t, []string{`<worksheet xmlns="` + ooxMain + `" xmlns:r="` + ooxRels + `">` + rowsXML("1 ~ N", "2 ~ 5", "3 ~ 6") + `<mergeCells count="1"><mergeCell ref="J4:K4"/></mergeCells><tableParts count="1"><tablePart r:id="rId1"/></tableParts></worksheet>`},
		[2]string{"xl/worksheets/_rels/sheet1.xml.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="` + ooxRels + `/table" Target="../tables/table1.xml"/></Relationships>`},
		[2]string{"xl/tables/table1.xml", `<table xmlns="` + ooxMain + `" id="1" name="T" displayName="T" ref="B1:B3"><tableColumns count="1"><tableColumn id="1" name="N"/></tableColumns></table>`}))
	out := d.write("r.xlsx", `[{"op":"set","cell":"D1","values":[["=A1:A3*2","=D1+1"],[null,null],["x"]]},{"op":"set","cell":"F1","values":[["=A1:A3*2","=SUM(F1:F3)"]]},{"op":"set","cell":"B3","values":[["=A1:A3*2","=B3"]]},{"op":"set","cell":"J2","value":"=A1:A3*3"},
		{"op":"set","cell":"L1","values":[[null,"=A1:A3"],["=TRANSPOSE(A1:A3)"]]},{"op":"set","cell":"P1","values":[["=UNIQUE(A1:B3)","x"],["=SEQUENCE(A1,2)"]]}]`)
	mustContain(t, "answer", out, "D1 =A1:A3*2: it has 3 values, for D1:D3, and D3 isn't empty: Excel shows #SPILL!", "E1 → not calculated here, as it reads Sheet1!D1, which is wrong", "F1 → 2 (it fills F1:F3)", "G1 → 12",
		"B3 =A1:A3*2: it has 3 values, for B3:B5, and it stands in a table, where a formula has one value", "J2 =A1:A3*3: it has 3 values, for J2:J4, and J4:K4 is a merged cell",
		"L2 =TRANSPOSE(A1:A3): it has 3 values, for L2:N2, and those of M1 go there too", "P1 =UNIQUE(A1:B3): it has at least 2 values, for P1:Q1, and Q1 isn't empty")
	if s := resultsIn(t, d.file("r.xlsx"), 1, "D1", "E1", "F1", "F3", "B3", "C3", "J2", "L2", "P1"); s != "- - 2 6 - - - - -" {
		t.Error(s)
	}
	mustContain(t, "read", d.read("r.xlsx"), "D1 =A1:A3*2 → not calculated here", "E1 =D1+1 → not calculated here", "G1 =SUM(F1:F3) → 12", "C3 =B3 → not calculated here")
	// two that may meet, by how many values they have: one of them shows #SPILL!
	// then, and which is Excel's to say
	const grows = `[{"op":"set","cell":"A1","values":[[7,1,1]]},{"op":"set","cell":"D5","value":"=OFFSET(A1,0,0,B1,C1)"}`
	mustContain(t, "one", d.write("one.xlsx", grows+`]`), "D5 → 7, and fills")
	mustContain(t, "two", d.write("two.xlsx", grows+`,{"op":"set","cell":"E1","value":"=OFFSET(A1,0,0,B1,1)"}]`), "D5 → not calculated here", "E1 → not calculated here")
	left := spillWork
	w := &rangeWalk{b: &viewBook{}, names: &sheetNames{}}
	if on, other := w.room(&sheetData{}, 1, rect{2, sheetMostRow - 1, 2, sheetMostRow - 1}, valueExtent{3, 1}, &left); on != (rect{2, sheetMostRow - 1, 2, sheetMostRow}) || other != "the sheet ends there" {
		t.Error(on, other)
	}
	// once there is room it fills it, and what it fills is its own
	mustContain(t, "room", d.write("r.xlsx", `[{"op":"clear","cell":"D3"},{"op":"set","cell":"H1","value":"=D1+D3"}]`), "H1 → 8")
	if s := resultsIn(t, d.file("r.xlsx"), 1, "D1", "D2", "D3", "E1"); s != "2 4 6 3" {
		t.Error(s)
	}
	mustContain(t, "filled", d.part("r.xlsx", "xl/worksheets/sheet1.xml"), `<c r="D1" cm="1"><f t="array" ref="D1:D3">A1:A3*2</f><v>2</v></c>`)
	mustContain(t, "taken", d.refused("r.xlsx", `[{"op":"set","cell":"D2","value":"y"}]`), "D2 is filled by the array formula in D1 (D1:D3)")
	// what Excel says it fills isn't counted again
	d.put("x.xlsx", bookOf(t, []string{rowsXML("1 ~ x ~  ~ <c cm=\"1\"><f t=\"array\" ref=\"D1:D2\">A1:A3*2</f><v>2</v></c> ~ <c cm=\"1\"><f t=\"array\" ref=\"E1\">A1:A3*3</f><v>3</v></c>", "2 ~  ~  ~ 4", "3 ~  ~  ~ 5")},
		[2]string{"xl/workbook.xml", `<workbook xmlns="` + ooxMain + `" xmlns:r="` + ooxRels + `"><sheets><sheet name="Sheet1" sheetId="1" r:id="rId1"/></sheets><calcPr fullCalcOnLoad="1"/></workbook>`}))
	d.write("x.xlsx", `[{"op":"set","cell":"A1","value":10}]`)
	mustContain(t, "as it was", d.part("x.xlsx", "xl/worksheets/sheet1.xml"), `ref="D1:D2">A1:A3*2</f><v>20</v>`, `ref="E1">A1:A3*3</f><v>30</v>`, `<c r="D2"><v>4</v></c>`)
	// a library's, which says it fills one cell: its value goes with the room for the others
	d.put("l.xlsx", bookOf(t, []string{rowsXML("1 ~ x ~  ~ <c cm=\"1\"><f t=\"array\" ref=\"D1\">A1:A3*2</f><v>2</v></c> ~ =D1|2", "2", "3")}))
	d.write("l.xlsx", `[{"op":"set","cell":"D2","value":"y"}]`)
	if s := resultsIn(t, d.file("l.xlsx"), 1, "D1", "E1"); s != "- -" {
		t.Error(s)
	}
}

// How many cells UNIQUE fills only Excel says: nothing that counts on those
// below it has a result, in the file or when it is read.
func TestSheetWriteUnknownSpill(t *testing.T) {
	d := newSheetDesk(t)
	d.write("u.xlsx", `[{"op":"set","sheet":"S","cell":"A1","values":[["Kind"],["Food"],["Rent"],["Food"]]}]`)
	out := d.write("u.xlsx", `[{"op":"formula","cell":"D2","formula":"=UNIQUE(A2:A4)"},{"op":"set","cell":"E2","values":[["=COUNTIF(A2:A4,D2)"],["=COUNTIF(A2:A4,D3)"],["=IF(D4=\"\",\"none\",D4)"]]},{"op":"set","cell":"F1","values":[["=COUNTA(D2:D20)","=COUNTA(A2:A20)","=D1&\"x\"","=COUNTA(M2:M9)"]]},{"op":"set","cell":"D9","value":"end"},{"op":"set","cell":"F9","values":[["=D9","=COUNTA(D9:D20)","=COUNTA(D8:D20)"]]}]`)
	mustContain(t, "results", out, "S!D2 → not calculated here: Excel does when it opens the workbook, and fills the cells below and beside it then", "S!E2 → not calc", "S!E3 → not calc", "S!E4 → not calc",
		"S!F1 → not calc", "S!G1 → 3", "S!H1 → x", "S!I1 → 0", "S!F9 → end", "S!G9 → 1", "S!H9 → not calc")
	mustContain(t, "marks", d.part("u.xlsx", "xl/worksheets/sheet1.xml"), `<c r="D2" cm="1"><f t="array" ref="D2">_xlfn.UNIQUE(A2:A4)</f></c>`)
	mustContain(t, "what it may fill is no part of the sheet yet", d.read("u.xlsx"), "(used A1:I9, 9 rows × 9 columns)", "| 4 | Food |  |  |  |")
	mustContain(t, "read", d.read("u.xlsx"), "E3 =COUNTIF(A2:A4,D3) → not calculated here", "F1 =COUNTA(D2:D20) → not calculated here", "G1 =COUNTA(A2:A20) → 3", "H9 =COUNTA(D8:D20) → not calculated here")
	mustContain(t, "no room", d.write("u.xlsx", `[{"op":"formula","cell":"K2","formula":"=UNIQUE(A2:A4)"},{"op":"set","cell":"K3","value":1}]`), "S!K2 → not calculated here: Excel does when it opens the workbook; it shows #SPILL! if it has more than one value")

	// Excel's own, which has its results: they stay while the change doesn't reach them, and so does what reads them
	own := `<c cm="1" t="str"><f t="array" ref="D2:D3">_xlfn.UNIQUE(A2:A4)</f><v>Food</v></c>`
	d.put("e.xlsx", bookOf(t, []string{rowsXML("Kind ~  ~ 1", "Food ~  ~  ~ "+own+" ~ =IF(D2=\"\",0,1)|1", "Rent ~  ~  ~ Rent ~ =IF(D3=\"\",0,1)|1", "Food ~  ~  ~  ~ =IF(D4=\"\",0,1)|0")}))
	mustContain(t, "believed", d.read("e.xlsx"), "D2 =UNIQUE(A2:A4) → Food", "E4 =IF(D4=\"\",0,1) → 0")
	d.write("e.xlsx", `[{"op":"set","cell":"C1","value":2}]`)
	if s := resultsIn(t, d.file("e.xlsx"), 1, "D2", "E2", "E3", "E4"); s != "Food 1 1 0" {
		t.Error(s)
	}
	d.write("e.xlsx", `[{"op":"set","cell":"A4","value":"Fun"}]`)
	if s := resultsIn(t, d.file("e.xlsx"), 1, "D2", "D3", "E2", "E3", "E4"); s != "- - - - -" {
		t.Error(s)
	}
}

func TestArrayExtents(t *testing.T) {
	k := checkedBook(t)
	for fx, want := range map[string]valueExtent{
		"A1:B3": {3, 2}, "SUM(A1:B3)": {1, 1}, "A1:A3*2": {3, 1}, "A1:A3&B1:C1": {3, 2}, "TRANSPOSE(A1:B3)": {2, 3}, "UNIQUE(A1:B9)": {0, 2}, "FILTER(A1:B9,A1:A9>1)": {0, 2}, "SORT(A1:B9)": {9, 2}, "SEQUENCE(4)": {4, 1}, "SEQUENCE(A1,3)": {0, 3},
		"Budget": {1, 1}, "Costs[Item]": {1, 1}, "Costs[#All]": {2, 2}, "LEN(A1:A9)": {9, 1}, "IF(A1:A9>1,1,0)": {9, 1}, "IF(A1>1,B1,0)": {1, 1}, "IFERROR(A1:A9/2,0)": {9, 1}, "XLOOKUP(1,A1:A9,B1:D9)": {1, 3}, "XLOOKUP(A1:A2,A1:A9,B1:B9)": {2, 1},
		"INDEX(A1:C9,0,2)": {9, 1}, "INDEX(A1:C9,2,2)": {1, 1}, "INDEX(A1:C9,2)": {1, 3}, "INDEX(A1:A9,2)": {1, 1}, "OFFSET(A1,1,1)": {1, 1}, "OFFSET(A1,1,1,3,2)": {3, 2}, "ROW(A1:A9)": {9, 1}, "ROW()": {1, 1}, "MMULT(A1:B2,C1:E2)": {2, 3},
		"LET(x,A1:A4,x*2)": {4, 1}, "LET(x,A1:A4,SUM(x*2))": {1, 1}, "MAP(A1:A4,LAMBDA(v,v+1))": {4, 1}, "BYROW(A1:C4,SUM)": {4, 1}, "{1,2;3,4}": {2, 2}, "LARGE(A1:A9,{1,2,3})": {1, 3}, "COUNTIF(A1:A9,A1:A9)": {9, 1}, "A:A*2": {1 << 20, 1}, "FREQUENCY(A1:A9,B1:B3)": {4, 1},
		"VLOOKUP(A1:A3,B:C,2,0)": {3, 1}, "MAX(A1:A9)-MIN(A1:A9)": {1, 1}, "SUMIFS(A:A,B:B,1)": {1, 1}, "MYOWN(A1:A9)": {1, 1}, "NORM.DIST(A1:A3,0,1,TRUE)": {3, 1}, "XNPV(0.1,A1:A9,B1:B9)": {1, 1},
		"SCAN(0,A1:B4,LAMBDA(a,b,a+b))": {4, 2}, "SCAN(,A1:A4,LAMBDA(a,b,a+b))": {4, 1}, "TREND(B1:B9,A1:A9)": {9, 1}, "TREND(B1:B9,A1:A9,C1:C3)": {3, 1}, "GROWTH(B1:B9,,C1:C2)": {2, 1}, "MAKEARRAY(3,2,LAMBDA(r,c,r*c))": {3, 2}, "MAKEARRAY(A1,2,LAMBDA(r,c,r*c))": {0, 2},
		"REDUCE(0,UNIQUE(A1:A9),LAMBDA(a,b,a+b))": {1, 1}, "REDUCE(\"\",A1:A9,LAMBDA(a,b,VSTACK(a,b)))": {0, 0}, "INDIRECT(\"A1\")": {1, 1}, "INDIRECT(\"A1:A\"&B1)": {0, 0}, "SUM(INDIRECT(\"A1:A9\"))": {1, 1}, "TWICE(A1)": {1, 1}, "TWICE(A1:A3)": {0, 0},
		"LET(x,A1:A3,x,x+x,x)": {3, 1}, "LET(x,1,y,x,y)": {1, 1},
	} {
		tree := parseFormula(filedFormula(fx))
		if tree == nil {
			t.Errorf("%s isn't read", fx)
			continue
		}
		w := &rangeWalk{b: k.b, names: k.names}
		if got := w.of(tree, useOne); got != want {
			t.Errorf("%s: %v, want %v", fx, got, want)
		}
	}
	for fx, want := range map[string]bool{
		"SUM(LARGE(A1:A9,ROW(INDIRECT(\"1:3\"))))": true, "SUMPRODUCT(LARGE(A1:A9,ROW(INDIRECT(\"1:3\"))))": false, "LARGE(A1:A9,SUM(OFFSET(B1,0,0,3)*2))": true, "MAX(LARGE(A1:A9,OFFSET(B1,0,0,3)))": true, "SUM(INDIRECT(\"A1:A9\"))": false,
		"SUM(A1:A9)": false, "SUM(A1:A9*2)": true, "SUMPRODUCT(A1:A9*2)": false, "SUMPRODUCT(--(LEFT(A1:A9,1)=\"x\"))": false, "SUMPRODUCT(IF(A1:A9>1,1,0))": true, "SUM(SUMIFS(A:A,B:B,{1,2}))": false, "SUM(SUMIFS(A:A,B:B,C1:C2))": true,
		"MAX(IF(A1:A9>1,B1:B9))": true, "INDEX(A1:A9,MATCH(1,(B1:B9=1)*(C1:C9=2),0))": true, "INDEX(A1:A9,MATCH(1,B1:B9,0))": false, "SUM({1,2,3}*2)": false, "SUM({1,2,3}*A1:C1)": true, "SUM(ROW(A1:A9))": true, "SUM(ROW(A1:C1))": false, "SUMPRODUCT(ROW(A1:A9)*1)": false, "SUM(ROW(A1:A9)*2)": true,
		"AND(A1:A9>1)": true, "LOOKUP(2,1/(A1:A9>1),B1:B9)": false, "AGGREGATE(14,6,A1:A9/(B1:B9=1),1)": false, "TEXTJOIN(\",\",TRUE,IF(A1:A9>1,A1:A9,\"\"))": true, "LET(x,A1:A4,SUM(x))": false, "LET(x,A1:A4,SUM(x*2))": true, "SUM(FILTER(A1:A9,A1:A9>1))": true,
		"COUNTIF(A1:A9,\">1\")": false, "IF(COUNTIF(A1:A9,B1)>0,1,0)": false, "NETWORKDAYS(A1,B1,C1:C9)": false, "NORM.DIST(A1,AVERAGE(B1:B9),STDEV(B1:B9),TRUE)": false, "SUM(Costs[Unit price])": false, "A1+B1": false, "SUM(A1:B2 A1:A9)": false, "CHOOSE(2,A1,B1)": false,
	} {
		w := &rangeWalk{b: k.b, names: k.names}
		if e := w.of(parseFormula(filedFormula(fx)), useOne); w.need != want || e != oneValue {
			t.Errorf("%s: %v %v, want %v", fx, w.need, e, want)
		}
	}
}

// A workbook that has metadata of another kind, or the mark at another place.
func TestDynamicMark(t *testing.T) {
	data := bookOf(t, []string{rowsXML("1")})
	open := func(meta string) *bookParts {
		p, err := openParts(context.Background(), data)
		if err != nil {
			t.Fatal(err)
		}
		if meta != "" {
			if _, err := p.add("xl/metadata.xml", "/sheetMetadata", "x", []byte(meta)); err != nil {
				t.Fatal(err)
			}
		}
		return p
	}
	other := `<metadata><metadataTypes count="2"><metadataType name="XLRICHVALUE"/>` + metadataType + `</metadataTypes><cellMetadata count="2"><bk><rc t="1" v="0"/></bk><bk><rc t="2" v="0"/></bk></cellMetadata></metadata>`
	for meta, want := range map[string]int{"": 1, metadataPart: 1, other: 2, `<metadata><metadataTypes count="1"><metadataType name="XLRICHVALUE"/></metadataTypes><valueMetadata count="1"><bk><rc t="1" v="0"/></bk></valueMetadata></metadata>`: 0} {
		if n, err := open(meta).dynamicMark(); err != nil || n != want {
			t.Errorf("%v: %d, want %d", err, n, want)
		}
	}
}

// A running total fills as many cells as what it goes through has, and what
// finds its cells by a text goes through a range where the text has one.
func TestSheetWriteRunningTotal(t *testing.T) {
	d := newSheetDesk(t)
	d.write("r.xlsx", `[{"op":"set","sheet":"S","cell":"A1","values":[["n","m"],[1,10],[2,20],[3,30],[4,40]]}]`)
	out := d.write("r.xlsx", `[{"op":"formula","cell":"D2","formula":"=SCAN(0,A2:A5,LAMBDA(a,b,a+b))"},{"op":"formula","cell":"F2","formula":"=SUM(LARGE(A2:A5,ROW(INDIRECT(\"1:3\"))))"},{"op":"formula","cell":"G2","formula":"=INDIRECT(\"A3\")"}]`)
	mustContain(t, "answer", out, "S!D2 → not calculated here: Excel does when it opens the workbook (it fills D2:D5)", "S!F2 → 9", "S!G2 → 2")
	mustContain(t, "file", d.part("r.xlsx", "xl/worksheets/sheet1.xml"), `<c r="D2" cm="1"><f t="array" ref="D2:D5">_xlfn.SCAN(`, `<c r="F2"><f t="array" ref="F2">SUM(LARGE(`, `<c r="G2"><f>INDIRECT(`)
}

// Brackets in brackets cost no more than as many formulas beside each other,
// and a name, or a variable, that is made of itself comes to an end.
func TestArrayExtentsOfNested(t *testing.T) {
	k := checkedBook(t)
	names := &sheetNames{defs: map[string][]*definedName{}}
	for i := range 60 {
		names.defs[fmt.Sprintf("n_%d", i)] = []*definedName{{text: fmt.Sprintf("N_%d+N_%d", (i+1)%60, (i+1)%60), sheet: -1}}
	}
	for fx, want := range map[string]valueExtent{
		"A1:A3" + strings.Repeat("+B1:B3", 500):                                       {3, 1},
		strings.Repeat("(1+", 70) + "A1:A3" + strings.Repeat(")", 70):                 {3, 1},
		strings.Repeat("IF(A1:A3>1,1,", 60) + "A1:A3" + strings.Repeat(")", 60):       {3, 1},
		"LET(a,A1:A3" + strings.Repeat(",a,a+a", 50) + ",a)":                          {3, 1},
		"LET(v_0,A1:A3" + letDoubles(50) + ",v_50)":                                   {3, 1},
		"SUM(" + strings.Repeat("ABS(", 50) + "A1:A3" + strings.Repeat(")", 50) + ")": {1, 1},
		"N_0": {1, 1},
	} {
		w := &rangeWalk{b: k.b, names: names}
		from := time.Now()
		if got := w.formula(parseFormula(filedFormula(fx)), 0); got != want {
			t.Errorf("%s: %v, want %v", clip(fx, 40), got, want)
		}
		if took := time.Since(from); took > time.Second {
			t.Errorf("%s took %v", clip(fx, 40), took)
		}
	}
}

// letDoubles is ,v_1,v_0+v_0,v_2,v_1+v_1 and so on.
func letDoubles(n int) (s string) {
	for i := 1; i <= n; i++ {
		s += fmt.Sprintf(",v_%d,v_%d+v_%d", i, i-1, i-1)
	}
	return s
}

// No merged cell has a part of what an array formula fills, which Excel
// doesn't know: one that begins among those that go is gone, others stay.
func TestSheetWriteMergeOverArray(t *testing.T) {
	d := newSheetDesk(t)
	array := `<c><f t="array" ref="B2:B4">A2:A4*2</f><v>2</v></c>`
	d.put("m.xlsx", bookOf(t, []string{rowsXML("x ~ y", "1 ~ "+array, "2 ~ 4", "3 ~ 6")}))
	for _, op := range []string{`"B2:C2"`, `"B4:B6"`, `"A3:B3"`} {
		mustContain(t, op, d.refused("m.xlsx", `[{"op":"merge","range":`+op+`}]`), "the array formula in B2 fills B2:B4, and a merged cell can't have a part of that: clear B2:B4 first")
	}
	mustContain(t, "all of it", d.write("m.xlsx", `[{"op":"merge","range":"A1:B4"}]`), "merged A1:B4")
	mustLack(t, "all of it", d.part("m.xlsx", "xl/worksheets/sheet1.xml"), "<f")
}

// Values that would go to the same cells are told of each other, whose they
// are, and what isn't given stays free for the next.
func TestCellsTaken(t *testing.T) {
	is := cellsTaken{}
	a, b, c := [2]int{1, 1}, [2]int{3, 1}, [2]int{2, 4}
	for i, x := range []struct {
		sheet int
		on    xlsxRange
		by    [2]int
		has   [2]int
	}{{0, xlsxRange{1, 1, 2, 3}, a, a}, {0, xlsxRange{2, 3, 3, 5}, b, a}, {0, xlsxRange{2, 4, 3, 5}, c, c}, {1, xlsxRange{1, 1, 9, 9}, b, b}, {0, xlsxRange{3, 5, 3, 5}, b, c}} {
		if got := is.take(x.sheet, x.on, x.by); got != x.has {
			t.Errorf("%d: %v, want %v", i, got, x.has)
		}
	}
	if len(is) != 6+4+81 {
		t.Errorf("%d cells", len(is))
	}
}
