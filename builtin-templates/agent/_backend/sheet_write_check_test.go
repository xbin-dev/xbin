package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// A mistake in a formula is told from one that merely isn't calculated here,
// and what it is comes first in the answer. It is written all the same.
func TestSheetWriteMistakes(t *testing.T) {
	d := newSheetDesk(t)
	d.write("m.xlsx", `[{"op":"set","sheet":"Price list","cell":"A1","values":[["Rent",1200],["Food",800]]},{"op":"set","sheet":"S","cell":"A1","values":[["Rent",1200],["Food",800]]}]`)
	out := d.write("m.xlsx", `[{"op":"set","sheet":"S","cell":"D1","values":[["=SUM(B1:B2"],["=SUM(B1;B2)"],["=SUMA(B1:B2)"],["=SUM(Price list!B1:B2)"],["=SUM(Prices!B1:B2)"],["=SUMM(B1:B2)"],["=UNIQUE(A1:A2)"],["=D6*2"],["=SUM(B1:B2)"],["=SUM(D1:D10)"]]}]`)
	head, rest, ok := strings.Cut(out, "wrote m.xlsx")
	if !ok || !strings.HasPrefix(head, "WRONG, to be mended") {
		t.Fatal(out)
	}
	mustContain(t, "mistakes", head,
		"- S!D1 =SUM(B1:B2: not a formula: a closing bracket is missing\n",
		"- S!D2 =SUM(B1;B2): not a formula: arguments are parted by commas, not by semicolons\n",
		"- S!D3 =SUMA(B1:B2): Excel has no function SUMA in a file, where they have their English names: SUM\n",
		"- S!D4 =SUM(Price list!B1:B2): not a formula: the sheet's name has to stand in quotes, 'Price list'!A1\n",
		"- S!D5 =SUM(Prices!B1:B2): there is no sheet \"Prices\" (sheets: Price list, S)\n",
		"- S!D6 =SUMM(B1:B2): Excel has no function SUMM: SUM?\n",
		"- S!D10 =SUM(D1:D10): it reads its own cell, a circular reference\n")
	mustContain(t, "results", rest, "S!D1 → wrong, see above", "S!D7 → not calculated here: Excel does when it opens the workbook", "S!D8 → not calculated here, as it reads S!D6, which is wrong", "S!D9 → 2000")
	mustContain(t, "it is written", d.part("m.xlsx", "xl/worksheets/sheet2.xml"), "<f>SUM(B1:B2</f>", "<f>SUM(B1;B2)</f>", "<f>SUMM(B1:B2)</f>")
	mustContain(t, "another workbook", d.write("m.xlsx", `[{"op":"set","sheet":"S","cell":"F1","values":[["='[Book 2.xlsx]Data'!A1*2","=SUM(Costs[Qty])"]]}]`), "S!F1 → not calculated here: it reads another workbook", "S!G1 → wrong, see above")
	// a sheet that comes later in the call is there
	mustLack(t, "later", d.write("m.xlsx", `[{"op":"set","sheet":"S","cell":"E1","value":"=SUM(Later!A1:A2)"},{"op":"set","sheet":"Later","cell":"A1","value":4}]`), "WRONG")
}

func checkedBook(t *testing.T) *formulaCheck {
	t.Helper()
	data := bookOf(t, []string{rowsXML("1 ~ 2"), rowsXML("Item ~ Unit price", "a ~ 1") + `<tableParts count="1"><tablePart r:id="rId1"/></tableParts>`, rowsXML("1")},
		[2]string{"xl/workbook.xml", `<workbook xmlns="` + ooxMain + `" xmlns:r="` + ooxRels + `"><sheets><sheet name="Data" sheetId="1" r:id="rId1"/><sheet name="Raw data" sheetId="2" r:id="rId2"/><sheet name="2026" sheetId="3" r:id="rId3"/></sheets>` +
			`<definedNames><definedName name="Budget">Data!$A$1</definedName><definedName name="TWICE">_xlfn.LAMBDA(_xlpm.x,_xlpm.x*2)</definedName></definedNames></workbook>`},
		[2]string{"xl/worksheets/_rels/sheet2.xml.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="` + ooxRels + `/table" Target="../tables/table1.xml"/></Relationships>`},
		[2]string{"xl/tables/table1.xml", `<table xmlns="` + ooxMain + `" id="1" name="Costs" displayName="Costs" ref="A1:B2"><tableColumns count="2"><tableColumn id="1" name="Item"/><tableColumn id="2" name="Unit price"/></tableColumns></table>`})
	b, err := openSheets(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	return newFormulaCheck(context.Background(), b, data)
}

func TestFormulaMistakes(t *testing.T) {
	k := checkedBook(t)
	for fx, want := range map[string]string{
		// none is wrong with these, calculated here or not
		"SUM(A1:B2)*1.1%": "", "XIRR(A1:A2,B1:B2)": "", "LET(x,A1,x*2)": "", "MAP(A1:A3,LAMBDA(v,v+1))": "", "LET(f,LAMBDA(x,x+1),f(2))": "", "TWICE(3)+Budget": "",
		"SUM('Raw data'!A1:A9)": "", "SUM('Data:2026'!A1)": "", "SUM(Costs[Unit price])": "", "Costs[[#This Row],[Item]]&Costs[@Item]": "", "COUNTA(Costs)": "",
		"[1]Sheet1!A1+1": "", "[1]!Rate*2": "", "2026!A1+1": "", "SUM('[Book 2.xlsx]My sheet'!A1:B2,3)": "", "LAMBDA(x,x+1)(5)": "", "SUM(E2#)": "", "BYROW(A1:B2,SUM)": "", "A1:B2 A1:A9": "", "Budget Data!A1:B2": "", "A1:B2 Data!A1": "", "(A1,B2)": "", "{1,2;3,4}": "", "-A1^-2": "", `"a""b"&A1`: "",
		"IF(A1>1,,0)": "", "TRUE": "", "PI()*NOW()": "", "#REF!A1+1": "", "A:A": "", "IFERROR(1/0,\"n/a\")": "", "SUM(Data!A1,'2026'!A1)": "", "REGEXTEST(A1,\"[0-9]\")": "", "SUM(#REF!)": "",
		// not formulas
		"SUM(A1:A2":            "a closing bracket is missing",
		"IF(A1>1,SUM(A1:A2,0":  "2 closing brackets are missing",
		"SUM(A1:A2))":          "a closing bracket too many",
		"IF(A1>1;2;3)":         "parted by commas, not by semicolons",
		`IF(A1="x,1,2)`:        "a quotation mark is missing",
		"IF(A1=“x”,1,2)":       "straight ones",
		"IF(A1='x',1,2)":       "' is only for a sheet's name",
		"B2*1,23":              "a number is written with a point",
		"A1*":                  "it ends in the middle",
		"[@Qty]*2":             "[@Qty] needs the name of its table where it isn't in the table itself, Sales[@Qty]",
		"A1 != 2":              "“is not” is <>",
		"IF(A1==2,1,0)":        "“is” is a single =",
		"IF(A1>1 && A2>1,1,0)": "AND(…) and OR(…)",
		"A1×2":                 "its signs have to be",
		"SUM(Raw data!A1:A2)":  "the sheet's name has to stand in quotes, 'Raw data'!A1",
		"A1 2":                 `it makes no sense from "2" on`,
		"SUM(" + strings.Repeat("A1,", 3000) + "1)": "8,192 characters",
		// what isn't there
		"SUM(Prices!A1)+Nope!B1": `there is no sheet "Prices" (sheets: Data, Raw data, 2026); there is no sheet "Nope"`,
		"SUM(Data:Dez!A1)":       `there is no sheet "Dez"`,
		"SUM(Price list!B2:B3)":  "a sheet's name of several words has to stand in quotes, 'Price list'!A1, and there is none of that name (sheets: Data, Raw data, 2026)",
		"A1+2025 net pay!A1*2":   "stand in quotes, '2025 net pay'!A1, and there is none",
		"AVERGE(A1:A2)":          "Excel has no function AVERGE: AVERAGE?",
		"JEŻELI(A1>1,1,0)":       "they have their English names: IF",
		"svw.erk(1)":             "Excel has no function svw.erk",
		`IF(A1>1,High,"Low")`:    `there is no name High: a text stands in quotation marks, "High"`,
		"SUM(A2:A)":              "A2:A has no end: A2:A1000, or whole columns, A:A",
		"SUM(Data)":              "Data is a sheet: a cell of it is Data!A1",
		"MAX":                    "MAX is a function: it has brackets after it, MAX()",
		"SUM(Sales[Qty])":        "there is no table Sales",
		"SUM(Costs[Qty])":        `the table Costs has no column "Qty" (columns: Item, Unit price)`,
		// arguments
		"ROUND(A1)":             "ROUND takes 2 arguments, and has 1",
		"VLOOKUP(A1,A:B)":       "VLOOKUP takes 3 to 4 arguments, and has 2",
		"IFERROR(A1/B1)":        "IFERROR takes 2 arguments, and has 1",
		"SUM()":                 "SUM takes at least 1 argument, and has 0",
		"TODAY(1)":              "TODAY takes 0 arguments, and has 1",
		"SUMIFS(A:A,B:B)":       "SUMIFS takes at least 3 arguments, and has 2",
		"SUMIFS(A:A,B:B,1,C:C)": "SUMIFS takes a range and then pairs",
		"COUNTIFS(A:A,1,B:B)":   "COUNTIFS takes its arguments in pairs",
	} {
		got := k.mistakes(filedFormula(fx), 0)
		if want == "" && got != "" || !strings.Contains(got, want) {
			t.Errorf("%s: %q, want %q", clip(fx, 60), got, want)
		}
	}
}

// What a formula reads through others is followed, and only that.
func TestSheetWriteCircles(t *testing.T) {
	_, res := sheetWritten(t, nil, `[{"op":"set","sheet":"S","cell":"A1","values":[["=B1","=C1","=A1+1","=NOSUCH(1)","=ROW(E1)+ROWS(E1:E9)","=SUM(D1,1)","=F1","=XIRR(A9:A10,B9:B10)"]]}]`)
	wrong, results := strings.Join(res.Wrong, "\n"), strings.Join(res.Results, "\n")
	mustContain(t, "circle", wrong, "S!A1 =B1: it reads its own cell, a circular reference (also in S!B1, S!C1)")
	if len(res.Wrong) != 2 {
		t.Errorf("%d wrong:\n%s", len(res.Wrong), wrong)
	}
	mustContain(t, "results", results, "E1 → 10", "F1 → not calculated here, as it reads S!D1, which is wrong", "G1 → not calculated here, as it reads S!D1, which is wrong", "H1 → ")
}

// A mistake that a whole column has is told once, with how many cells have it,
// and none is left out without a word.
func TestSheetWriteMistakesCounted(t *testing.T) {
	var rows []string
	for i := 1; i <= 300; i++ {
		rows = append(rows, fmt.Sprintf(`["=NOSUCH(A%d)"]`, i))
	}
	_, res := sheetWritten(t, nil, `[{"op":"set","sheet":"S","cell":"B1","values":[`+strings.Join(rows, ",")+`]}]`)
	if got := strings.Join(res.Wrong, "\n"); got != "S!B1 =NOSUCH(A1): Excel has no function NOSUCH (also in S!B2, S!B3, S!B4, S!B5, S!B6 and 294 more)" {
		t.Error(got)
	}
	rows = nil
	for i := 1; i <= 60; i++ {
		rows = append(rows, fmt.Sprintf(`["=Nope%d!A1"]`, i))
	}
	_, res = sheetWritten(t, nil, `[{"op":"set","sheet":"S","cell":"B1","values":[`+strings.Join(rows, ",")+`]}]`)
	if n := len(res.Wrong); n != 51 || res.Wrong[50] != "… and 10 other mistakes" {
		t.Errorf("%d: %q", n, res.Wrong[n-1])
	}
}

// A formula may read itself where the workbook says so, and what Google
// Sheets has written of its own functions is no mistake.
func TestSheetWriteNoMistakes(t *testing.T) {
	data := bookOf(t, []string{rowsXML(`1 ~ =IFERROR(__xludf.DUMMYFUNCTION("QUERY(A1:B2)"),7)|7`)}, [2]string{"xl/workbook.xml", `<workbook xmlns="` + ooxMain + `" xmlns:r="` + ooxRels + `"><sheets><sheet name="S" sheetId="1" r:id="rId1"/></sheets><calcPr iterate="1"/></workbook>`})
	_, res := sheetWritten(t, data, `[{"op":"set","sheet":"S","cell":"C1","values":[["=C1+A1","=B1*2","=IFERROR(__xludf.DUMMYFUNCTION(\"JOIN(1)\"),1)"]]}]`)
	if len(res.Wrong) > 0 {
		t.Error(res.Wrong)
	}
	mustContain(t, "results", strings.Join(res.Results, "\n"), "S!C1 → "+notCalculated)
	mustLack(t, "results", strings.Join(res.Results, "\n"), "wrong")
}

// The list has the functions the calculator knows, and those with a mark.
func TestExcelFunctions(t *testing.T) {
	fillFuncs()
	all := excelFuncs()
	for name, f := range calcFuncs {
		x, ok := all[name]
		if !ok {
			t.Errorf("%s isn't in the list", name)
		} else if x.most >= 0 && (f.least < x.least || f.most > x.most && f.most < 253) && !strings.HasPrefix(name, "ROUND") {
			t.Errorf("%s takes %d to %d here, %d to %d in the list", name, f.least, f.most, x.least, x.most)
		}
	}
	for name, f := range calcFuncs { // (and takes their arguments as the calculator does)
		mine := takesRanges()[name]
		if slices.Contains([]string{"INDEX", "OFFSET", "ROW", "COLUMN", "TRANSPOSE"}, name) || f.args == "" {
			continue // (sheet_write_array.go has these by name)
		}
		for i := range 6 {
			how := byte('v')
			if mine != nil {
				how = mine.how(i)
			}
			if is := f.how(i); is != how && !(is == 'w' && how == 'v') && (i < f.most || f.most == 0) {
				t.Errorf("%s takes argument %d as %c here, as %c in the list", name, i+1, is, how)
			}
		}
	}
	for name := range takesRanges() {
		if !inExcel(name) {
			t.Errorf("%s takes a range and isn't in the list", name)
		}
	}
	for name := range newerFuncs {
		if !inExcel(name) {
			t.Errorf("%s has a mark and isn't in the list", name)
		}
	}
	for theirs, ours := range calledElsewhere() {
		if !inExcel(ours) || inExcel(theirs) {
			t.Errorf("%s is called %s", ours, theirs)
		}
	}
	if n := len(all); n < 500 {
		t.Errorf("%d functions", n)
	}
	for in, want := range map[string]string{"SUMM": "SUM", "VLOKUP": "VLOOKUP", "COUNTIFF": "COUNTIF", "AVERGE": "AVERAGE", "STDEVS": "STDEV", "CONCATENATEE": "CONCATENATE", "NOSUCH": "", "SVERWEIS": "VLOOKUP", "IFEROR": "IFERROR", "XLOKUP": "XLOOKUP", "INDX": "INDEX", "QQQQQQQ": ""} {
		if got := nearestFunction(in); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
	if n := editsBetween("abcd", "bacde"); n != 2 {
		t.Error(n)
	}
}
