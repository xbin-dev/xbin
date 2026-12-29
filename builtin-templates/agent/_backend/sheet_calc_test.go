package main

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// calcCellXML is a cell as a workbook has it: a number, a text, TRUE, a
// formula after an =, an array formula in braces, or <…> as it is.
func calcCellXML(at string, v any) string {
	esc := func(s string) string { var b strings.Builder; _ = xml.EscapeText(&b, []byte(s)); return b.String() }
	switch v := v.(type) {
	case nil:
		return ""
	case bool:
		return fmt.Sprintf(`<c r="%s" t="b"><v>%d</v></c>`, at, map[bool]int{true: 1}[v])
	case string:
		switch {
		case strings.HasPrefix(v, "<"):
			return v
		case strings.HasPrefix(v, "{="):
			return fmt.Sprintf(`<c r="%s"><f t="array" ref="%s">%s</f></c>`, at, at, esc(strings.TrimSuffix(v[2:], "}")))
		case strings.HasPrefix(v, "="):
			return fmt.Sprintf(`<c r="%s"><f>%s</f></c>`, at, esc(v[1:]))
		}
		return fmt.Sprintf(`<c r="%s" t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>`, at, esc(v))
	}
	return fmt.Sprintf(`<c r="%s"><v>%v</v></c>`, at, v)
}

// calcSheetXML is a sheet of these cells.
func calcSheetXML(cells map[string]any) string {
	rows := map[int]map[int]string{}
	for at, v := range cells {
		c, r := cellRef(at)
		if rows[r] == nil {
			rows[r] = map[int]string{}
		}
		rows[r][c] = calcCellXML(at, v)
	}
	var b strings.Builder
	for _, r := range docSortedKeys(rows) {
		fmt.Fprintf(&b, `<row r="%d">`, r)
		for _, c := range docSortedKeys(rows[r]) {
			b.WriteString(rows[r][c])
		}
		b.WriteString("</row>")
	}
	return "<sheetData>" + b.String() + "</sheetData>"
}

func docSortedKeys[V any](m map[int]V) (out []int) {
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// calculated opens a workbook and calculates all of it.
func calculated(tb testing.TB, data []byte) *viewBook {
	tb.Helper()
	was := calcBroke
	calcBroke = func(x any) { tb.Errorf("a formula broke the calculator: %v", x) }
	defer func() { calcBroke = was }()
	ctx := context.Background()
	b, err := openSheets(ctx, data)
	if err != nil {
		tb.Fatal(err)
	}
	for i, sh := range b.sheets {
		if err := b.readSheet(ctx, data, sh); err != nil {
			tb.Fatal(err)
		}
		if !b.calculate(ctx, data, i, time.Now().Add(time.Minute)) {
			tb.Fatal("it takes too long")
		}
	}
	return b
}

// result is what a cell came to: its value, "none", and what is said of where
// it is from (c: calculated, o: an old one).
func result(b *viewBook, sheet int, at string) string {
	c, r := cellRef(at)
	d := b.sheets[sheet].data
	if row := d.row(r); row != nil {
		for _, x := range d.cellsOf(row) {
			if int(x.c) != c {
				continue
			}
			if x.kind == cellNone {
				return "none"
			}
			v := x.v
			if n, err := strconv.ParseFloat(v, 64); err == nil && x.kind == cellNumber {
				v = strconv.FormatFloat(n, 'g', 14, 64)
			}
			if x.kind == cellText {
				v = strconv.Quote(v)
			}
			return v + map[byte]string{fromCalc: "", fromBefore: " (old)", fromFile: " (file)"}[x.how]
		}
	}
	return "nothing"
}

// The cases were calculated by LibreOffice: a value that isn't its own fails,
// and so does one that is missing now, unless it is taken out of the file with
// a reason.
func TestFormulasLikeLibreOffice(t *testing.T) {
	src, err := os.ReadFile("testdata/formula_results.tsv")
	if err != nil {
		t.Fatal(err)
	}
	type formula struct{ kind, want, text string }
	var formulas []formula
	names := []string{"D", "My Sheet", "Jan", "Feb", "Mar", "F"}
	cells := map[string]map[string]any{}
	for _, n := range names {
		cells[n] = map[string]any{}
	}
	for _, l := range strings.Split(strings.TrimRight(string(src), "\n"), "\n") {
		if strings.HasPrefix(l, "#") {
			continue
		}
		p := strings.SplitN(l, "\t", 4)
		if len(p) != 4 {
			t.Fatalf("a line of %d parts: %q", len(p), l)
		}
		if p[0] == "=" || p[0] == "{" {
			formulas = append(formulas, formula{p[1], p[2], p[0] + p[3]})
			continue
		}
		switch p[2] {
		case "n":
			cells[p[0]][p[1]] = json.Number(p[3])
		case "b":
			cells[p[0]][p[1]] = p[3] == "TRUE"
		case "f":
			cells[p[0]][p[1]] = "=" + p[3]
		default:
			cells[p[0]][p[1]] = p[3]
		}
	}
	for i, f := range formulas { // (below the rows of the data: a range stands for no single cell of it)
		if f.text[0] == '{' {
			f.text = "{=" + f.text[1:] + "}"
		}
		cells["F"][fmt.Sprintf("A%d", i+101)] = f.text
	}
	var sheets []string
	list := ""
	for i, n := range names {
		sheets = append(sheets, calcSheetXML(cells[n]))
		list += fmt.Sprintf(`<sheet name="%s" sheetId="%d" r:id="rId%d"/>`, n, i+1, i+1)
	}
	b := calculated(t, bookOf(t, sheets, calcBookXML(list, `<definedNames><definedName name="Rate">0.23</definedName><definedName name="Prices">D!$B$2:$B$21</definedName><definedName name="One">'My Sheet'!$C$3</definedName></definedNames>`)))
	d := b.sheets[len(names)-1].data
	kinds := map[byte]string{cellNumber: "n", cellText: "s", cellBool: "b", cellError: "e"}
	for i, f := range formulas {
		c := d.cellsOf(d.row(i + 101))[0]
		same := kinds[c.kind] == f.kind && c.v == f.want
		if c.kind == cellNumber && f.kind == "n" {
			got, _ := strconv.ParseFloat(c.v, 64)
			want, _ := strconv.ParseFloat(f.want, 64)
			same = math.Abs(got-want) <= 1e-9*max(math.Abs(got), math.Abs(want)) // (a rate has no more digits that are certain)
		}
		if !same {
			t.Errorf("%s is %s %q, want %s %q", f.text, kinds[c.kind], c.v, f.kind, f.want)
		}
	}
	if len(formulas) < 700 {
		t.Fatalf("only %d formulas were read", len(formulas))
	}
}

// calcBookXML is a workbook's own part, with more in it than bookOf writes.
func calcBookXML(sheets, more string) [2]string {
	return [2]string{"xl/workbook.xml", `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets>` + sheets + `</sheets>` + more + `</workbook>`}
}

const oneSheet = `<sheet name="Sheet1" sheetId="1" r:id="rId1"/>`

// Where Excel does something else than LibreOffice, or where the case came
// from what somebody found wrong. Each is as Microsoft's pages on the function
// have it, but for the plainest.
func TestFormulasLikeExcel(t *testing.T) {
	cells := map[string]any{
		"A1": "North", "B1": 1200.5, "C1": 3, "D1": nil,
		"A2": "South", "B2": 800, "C2": 2, "D2": "late",
		"A3": "north", "B3": -150.25, "C3": 1, "D3": nil,
		"A4": "West", "B4": 0, "C4": 0, "D4": "none",
		"A5": "North", "B5": 99.99, "C5": 5, "D5": `=IF(1=1,"","x")`,
		"A6": "East", "B6": 45, "C6": nil, "D6": "x",
		"F1": true, "F2": 3, "F3": "5", "F4": nil, "F5": false, "G1": "=1/0", "G2": "=NA()",
		"H1": 45306, "H2": 45311, "H3": 45325.75, "H4": `<c r="H4" t="inlineStr"><is><t>ab_x000D_&#10;cd</t></is></c>`,
	}
	for _, c := range []struct{ f, want string }{
		// what excelize made of these was shown as the workbook's own
		{"ROUNDDOWN(10,2)", "10"}, {"TRUNC(19.99,2)", "19.99"}, {"ROUND(100000.125,2)", "100000.13"}, {"ROUNDDOWN(29.99,2)", "29.99"},
		{`SUMPRODUCT((A1:A6="North")*B1:B6)`, "1150.24"}, {`IF(D1="","",B1*2)`, `""`}, {`COUNTIF(D1:D6,"")`, "3"}, {`SUMIF(D1:D6,"",B1:B6)`, "1150.24"},
		{"NPV(0.1,B1:B6)", "1727.1228622667"}, {"SUM(B1:B6)", "1995.24"}, {"SUM(G1,B1)", "#DIV/0!"},
		{`SUBSTITUTE("1234 5678 9012 3456"," ","")`, `"1234567890123456"`}, {`LEFT("123",2)`, `"12"`},
		// TRUE is no number in cells, and comes after all numbers and texts
		{"SUM(F1:F5)", "3"}, {"COUNT(F1:F5)", "1"}, {"AVERAGE(F1:F2)", "3"}, {"SUM(TRUE,2)", "3"}, {`SUM("5",15,TRUE)`, "21"}, {"COUNTIF(F1:F5,0)", "0"},
		{"TRUE=1", "FALSE"}, {"TRUE>99", "TRUE"}, {`TRUE>"z"`, "TRUE"}, {`"a">99`, "TRUE"}, {"3>2>1", "TRUE"}, {"TRUE+1", "2"}, {`TRUE&"x"`, `"TRUEx"`}, {"SUMPRODUCT(--(F1:F5=TRUE))", "1"}, {"SUMPRODUCT(F1:F5,C1:C5)", "6"},
		{"LEN(TRUE)", "4"}, {`TEXT(TRUE,"0")`, `"TRUE"`}, {`TEXT(5.25,"General")`, `"5.25"`},
		// days before March 1900
		{"DATE(1900,1,1)", "1"}, {"DATE(1900,2,29)", "60"}, {"DATE(1900,3,1)", "61"}, {"MONTH(D1)", "1"}, {"YEAR(D1)", "1900"}, {"DAY(1)", "1"}, {"WEEKDAY(1)", "1"},
		{"DATE(99,1,1)", "36161"}, {"DATE(2400,1,1)", "182623"}, {"DATE(9999,12,31)", "2958465"}, {"YEAR(2958466)", "#NUM!"}, {"DATE(2024,14,0)", "45688"},
		{"WEEKNUM(DATE(2024,12,31))", "53"}, {"WEEKNUM(DATE(2000,12,31))", "54"},
		// which error
		{"SQRT(-1)", "#NUM!"}, {"LN(0)", "#NUM!"}, {"0^0", "#NUM!"}, {"0^-1", "#DIV/0!"}, {"(-8)^(1/3)", "#NUM!"}, {"LOG(5,1)", "#DIV/0!"}, {"ATAN2(0,0)", "#DIV/0!"},
		{"VLOOKUP(\"South\",A1:B6,3,FALSE)", "#REF!"}, {"VLOOKUP(\"South\",A1:B6,0,FALSE)", "#VALUE!"}, {"INDEX(A1:B6,7,1)", "#REF!"}, {"OFFSET(A1,-1,0)", "#REF!"},
		{"LARGE(B1:B6,7)", "#NUM!"}, {"MODE(B1:B6)", "#N/A"}, {"MEDIAN(D1:D6)", "#NUM!"}, {"QUARTILE(B1:B6,5)", "#NUM!"}, {"MROUND(7,-2)", "#NUM!"}, {"FLOOR(7,0)", "#DIV/0!"}, {"CEILING(7,-2)", "#NUM!"},
		{"DATEDIF(H2,H1,\"d\")", "#NUM!"}, {"FIND(\"z\",A1)", "#VALUE!"}, {"COMBIN(2,3)", "#NUM!"}, {"PMT(0.1,0,100)", "#NUM!"}, {"IRR(B1:B2)", "#NUM!"},
		{`TEXT(12,"#.##")`, `"12."`}, {`FIND("",A1)`, "1"}, {`N("10")`, "0"}, {`""&1E+14`, `"100000000000000"`},
		{"_xlfn.CEILING.MATH(-5.5,2,-1)", "-6"}, {"_xlfn.FLOOR.MATH(-5.5,2,-1)", "-4"}, {`NETWORKDAYS.INTL(45000,45010,"0000011")`, "8"},
		// the last digits: Excel compares 15, and takes what is left of a subtraction for nothing
		{"0.1+0.2=0.3", "TRUE"}, {"1-0.9-0.1", "0"}, {"0.5-0.4-0.1", "0"}, {"43.1-43.2+1", "0.9"}, {"ROUND(2.675,2)", "2.68"}, {"ROUND(1.005,2)", "1.01"}, {"ROUND(4.35*100,0)", "435"}, {"ROUND((0.5-0.4-0.1),2)", "0"},
		{"B1-B2-400.5", "0"}, {"SUM(0.1,0.2,0.3)=0.6", "TRUE"}, {"CEILING(1.1,0.1)", "1.1"}, {"FLOOR(0.6,0.2)", "0.6"},
		// signs go before powers, and those from left to right
		{"-2^2", "4"}, {"2^3^2", "64"}, {"2^-1", "0.5"}, {"1" + strings.Repeat("+1", 4000), "4001"}, {strings.Repeat("-", 100) + "1", "1"}, {"-2%", "-0.02"}, {"--\"5\"", "5"},
		// one cell of a range: the formula stands in no row of it
		{"B1:B6", "#VALUE!"}, {"ABS(B1:B6)", "#VALUE!"}, {"SUM(B1:B6*2)", "#VALUE!"}, {"+A1", `"North"`}, {"D1", "0"}, {"D5", `""`}, {"IF(TRUE,D1)", "0"},
		// what isn't looked at doesn't matter
		{"IF(TRUE,1,NOSUCH(2))", "1"}, {"IFERROR(1,NOSUCH(2))", "1"}, {`IF(D1="","-",XIRR(B1:B6,H1:H6))`, `"-"`}, {"CHOOSE(1,5,RAND())", "5"},
		{"LOOKUP(2,1/(A1:A6=\"North\"),B1:B6)", "99.99"}, {"LOOKUP(9.99E+307,B1:B9)", "45"}, {"MATCH(1E+306,H:H)", "3"}, {"LOOKUP(9.99E+307,D1:D4)", "#N/A"}, {"SUM(LARGE(B1:B6,{1,2}))", "2000.5"}, {"SUMPRODUCT(SUMIF(A1:A6,{\"North\",\"West\"},B1:B6))", "1150.24"},
		{"SUM(B1:B3 A2:C2)", "800"}, {"SUM(B1:B2 C1:C2)", "#NULL!"}, {"SUM((B1:B2,B6))", "2045.5"}, {"SUM(B1:INDEX(B1:B6,2))", "2000.5"},
		{"COUNTIF(A1:A6,\"<>North\")", "3"}, {"COUNTIF(D1:D6,\"<>\")", "4"}, {"COUNTIF(D1:D6,\"=\")", "2"}, {"COUNTIF(B1:B6,\"<>0\")", "5"}, {"COUNTIF(A1:A6,\"*o*\")", "4"}, {"COUNTIF(A:A,\"\")", "1048570"},
		{"SUMIF(A1:A6,\"North\",B1)", "1150.24"}, {"TODAY()-INT(NOW())", "0"}, {"ISBLANK(D5)", "FALSE"}, {"ISBLANK(D1)", "TRUE"},
		{"WORKDAY(45000,9999999)", "#NUM!"}, {`REPT("",1E+300)`, `""`}, {"RANK(MAX(B1:B6),B1:B6)", "1"}, {"INDEX(A1:A6,MATCH(LARGE(B1:B6,2),B1:B6,0))", `"South"`},
		{"LEN(H4)", "6"}, {`FIND("c",H4)`, "5"}, {`TEXT(-0.4,"0;(0)")`, `"(0)"`},
		{`_xlfn.XLOOKUP("x",A1:A6,B1:B6,)`, "#N/A"}, {`_xlfn.XLOOKUP("x",A1:A6,B1:B6,"-")`, `"-"`}, {`COUNTIF(A1:A6,"N~*")`, "0"}, {`SEARCH("",A1)`, "1"},
		{`IFERROR(PRODUCT(1E+200,1E+200),"too large")`, `"too large"`}, {"IF(EXP(1000)>1,1,2)", "#NUM!"}, {"SUM(MAX(1E+308,1),1E+308,1E+308)", "#NUM!"},
		{`"2024-03-05"+0`, "45356"}, {`"13:30"*24`, "13.5"}, {`"12%"+0`, "0.12"}, {`"abc"+1`, "#VALUE!"}, {`"A-1"+1`, "#VALUE!"}, {`"Q3 2024"+1`, "#VALUE!"}, {`COUNTIF(A1:A6,"Q3")`, "0"},
	} {
		cells["K50"] = "=" + c.f
		b := calculated(t, bookOf(t, []string{calcSheetXML(cells)}))
		if got := result(b, 0, "K50"); got != c.want {
			t.Errorf("%s is %s, want %s", c.f, got, c.want)
		}
	}
}

// What isn't certain has no result: neither does what reads it.
func TestFormulasWithoutResult(t *testing.T) {
	cells := map[string]any{"A1": 4.35, "A2": "x", "A3": "3/5/2024", "A4": "$5", "A5": "=RAND()", "A6": "=A5*0", "A7": "", "A8": "Żuk", "A9": 5, "B1": "=NOSUCH(1)", "B2": 7, "B3": 0.1, "B4": 0.7, "B5": 1, "B6": 0.2,
		"C1": 3, "C2": 1, "C3": 2, "D1": "5", "F1": "~5 kg", "F2": "a~b", "F3": "ab", "E1": "=0.1+0.2", "E2": "=SUM(B3:B6)-SUM(B6,B5,B4,B3)", "Z1": "=Z2", "Z2": "=Z1"}
	for _, f := range []string{
		"INT(A1*100)", "ROUNDDOWN(A1*100,0)", "MOD(1,B3)", "MROUND(6.05,0.1)", "(0.5-0.4-0.1)", "INT(LOG(8,2)*3)", "45585.77430555555&\"\"", "LEFT(\"abcdef\",LOG(8,2))", "CEILING(SUM(B3,B4,B6)*10,5)", "MOD(SUM(B3,B4,B6),1)", "LOOKUP(SUM(B3,B4,B6),{0,1},{5,6})", "MATCH(E1,{0.3},0)", // the last digit
		"NOSUCH(1)", "XIRR(B3:B6,C1:C3)", "CELL(\"row\",A1)", "RAND()", "RANDBETWEEN(1,1)", "[1]Sheet1!A1", "Missing", "Sheet9!A1", "Table9[x]", // nobody here knows
		"IFNA(A9,0)", "STDEV.S(1,2,3)", `IFERROR(CONCAT("a","b"),1)`, "XLOOKUP(5,A9,B2)", "_xlfn.SUM(1,2)", "_xlfn.NETWORKDAYS.INTL(45000,45010)", // a file marks the newer functions, and no others
		`MATCH("~5 kg",F1:F3,0)`, `VLOOKUP(F1,F1:F3,1,FALSE)`, `COUNTIF(F1:F3,"~5 kg")`, `COUNTIF(F1:F3,F2)`, `SEARCH("~5",F1)`, // Excel doesn't find a ~ by itself
		`_xlfn.XLOOKUP("nope",F1:F3,F1:F3,Y1)`, `INDIRECT("=A9")`, `"TRUE"+1`, `FIND("","")`, "SUM(ROW(A1:A3))", "PERMUT(0,0)", // rare enough not to know
		`LEN(REPT("a",32767)&"b")`, `LEN(_xlfn.CONCAT(REPT("a",32767),"b"))`, `LEN(SUBSTITUTE(REPT("a",32767),"a","ab",1))`, `TEXT(1,REPT("0",256))`, // longer than a text can be
		`TEXT(-0.001,"0.00")`, `FIXED(-0.4,0)`, // -0.00
		"A3+1", "A4+1", "VALUE(\"1,234.5\")", "DATEVALUE(\"5-Mar-2024\")", `TEXT(1,"[$-415]mmmm")`, `TEXT(1.5,"0 kg")`, `COUNTIF(A1:A9,">1/2/2024")`, "CHAR(200)", `TEXT(1/3,"General")`, `"é">"f"`, `A8<"Z"`, // it depends on the computer
		"B1", "B1+1", "SUM(B1:B2)", "IFERROR(B1,0)", "COUNT(B1:B2)", "A6", "Z1", "Z2+1", "SUM(Z1:Z2)", "K50", "SUM(K1:K60)", // a cell without one, a circle
		"MATCH(2,C1:C3)", "VLOOKUP(2,C1:D3,1)", "LOOKUP(2,C1:C3)", // not in order
		"COUNTA(A1:A9)", "ISBLANK(A7)", "A7+1", `COUNTIF(A1:A9,"<>")`, // a text without characters
		"COUNTIF(D1,5)", "COUNTIF(B1:B9,NA())", "SUMIF(A1:A9,1/0,B1:B9)", "NA()+1/0", "SUM(1/0,NA())", "1+", "SUM(1", "\"a", "{1,2;3}", "A1:", "=", "SUM(1;2)", strings.Repeat("(", 500) + "1" + strings.Repeat(")", 500), "\"" + strings.Repeat("x", 9000) + "\"",
		`OFFSET(A1,0,0,-1,1)`, "INDIRECT(\"R1C1\",FALSE)", "DATEDIF(1000,2000,\"md\")", "YEARFRAC(DATE(2023,2,28),DATE(2024,2,29))", "DOLLAR(5)", "SUMPRODUCT(IF(C1:C3>1,C1:C3))", "SUM(EOMONTH(C1:C3,0))", `LEN("😀")`,
	} {
		cells["K50"] = "=" + f
		b := calculated(t, bookOf(t, []string{calcSheetXML(cells)}))
		if got := result(b, 0, "K50"); got != "none" {
			t.Errorf("%s is %s, and that isn't certain", clip(f, 100), got)
		}
	}
}
