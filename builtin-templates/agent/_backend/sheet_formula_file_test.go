package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
)

func TestFiledFormula(t *testing.T) {
	for in, want := range map[string]string{
		"SUM(A1:A3)":                                "SUM(A1:A3)",
		"IFNA(xlookup(A1,B:B,C:C),0)":               "_xlfn.IFNA(_xlfn.XLOOKUP(A1,B:B,C:C),0)",
		"_xlfn.IFNA(1,2)+STDEV.S(A1:A3)":            "_xlfn.IFNA(1,2)+_xlfn.STDEV.S(A1:A3)",
		`"IFNA("&IFS(A1>1,"IFS(",TRUE,'IFS('!A1)`:   `"IFNA("&_xlfn.IFS(A1>1,"IFS(",TRUE,'IFS('!A1)`,
		"SORT(FILTER(A1:A9,A1:A9>1))":               "_xlfn._xlws.SORT(_xlfn._xlws.FILTER(A1:A9,A1:A9>1))",
		"DAYS+LET":                                  "DAYS+LET", // names somebody gave
		"LET(tax, 0.23, net, A1, net*(1+tax))+tax_": "_xlfn.LET(_xlpm.tax, 0.23, _xlpm.net, A1, _xlpm.net*(1+_xlpm.tax))+tax_",
		"MAP(A1:A3,LAMBDA(v,LET(w,v*2,w+Rate)))":    "_xlfn.MAP(A1:A3,_xlfn.LAMBDA(_xlpm.v,_xlfn.LET(_xlpm.w,_xlpm.v*2,_xlpm.w+Rate)))",
		"LET(f,LAMBDA(x,x+1),f(2))":                 "_xlfn.LET(_xlpm.f,_xlfn.LAMBDA(_xlpm.x,_xlpm.x+1),_xlpm.f(2))",
		"LET(a,(1),b,SUM(a,Rate),b)":                "_xlfn.LET(_xlpm.a,(1),_xlpm.b,SUM(_xlpm.a,Rate),_xlpm.b)",
		"IF(A1,(,":                                  "IF(A1,(,",
		"_xlfn.LET(_xlpm.x,1,_xlpm.x+1)":            "_xlfn.LET(_xlpm.x,1,_xlpm.x+1)",
		"SUM(E2#)+SUM('My data'!$B$3#,A1)":          "SUM(_xlfn.ANCHORARRAY(E2))+SUM(_xlfn.ANCHORARRAY('My data'!$B$3),A1)",
		"_xlfn.SUM(1)+_xlfn.NETWORKDAYS.INTL(1,2)":  "SUM(1)+NETWORKDAYS.INTL(1,2)",
		"_xlfn._xlws.SORT(A1:A2)+_xlfn.NEWEST(1)":   "_xlfn._xlws.SORT(A1:A2)+_xlfn.NEWEST(1)",
		"SUM(Q1!A1:A2)+Data!B1+2026!C1+R1C1!A1#":    "SUM('Q1'!A1:A2)+Data!B1+'2026'!C1+_xlfn.ANCHORARRAY('R1C1'!A1)",
		"SUM(Jan:Q1!A1)+[1]Q1!A1+'Q1'!A1+#REF!A1":   "SUM('Jan:Q1'!A1)+[1]Q1!A1+'Q1'!A1+#REF!A1",
		"SUM(@A1:A9,1)*ABS(@A1:A9)":                 "SUM(_xlfn.SINGLE(A1:A9),1)*ABS(A1:A9)",
		"SUMPRODUCT(LEN(@Data!A1:A9))":              "SUMPRODUCT(LEN(_xlfn.SINGLE(Data!A1:A9)))",
		"SUM(@INDEX(XLOOKUP(1,A:A,B:B),1),@E2#)":    "SUM(_xlfn.SINGLE(INDEX(_xlfn.XLOOKUP(1,A:A,B:B),1)),_xlfn.SINGLE(_xlfn.ANCHORARRAY(E2)))",
		"IF(@A:A>0,@INDEX(B:B,2),MAX(@C1:C9":        "IF(A:A>0,_xlfn.SINGLE(INDEX(B:B,2)),MAX(_xlfn.SINGLE(C1:C9)",
		"@A1:A9*@Rate":                              "A1:A9*Rate",
		"Sales[@Qty]*Sales[@[Unit price]]":          "Sales[[#This Row],[Qty]]*Sales[[#This Row],[Unit price]]",
		"SUM(Sales[@])+Sales[[#This Row],[Qty]]":    "SUM(Sales[#This Row])+Sales[[#This Row],[Qty]]",
		"BYROW(A1:C9,SUM)+SUM(BYCOL(A1:C9,max))":    "_xlfn.BYROW(A1:C9,_xleta.SUM)+SUM(_xlfn.BYCOL(A1:C9,_xleta.MAX))",
		"REGEXEXTRACT(A1,\"#[0-9]+\")":              "_xlfn.REGEXEXTRACT(A1,\"#[0-9]+\")",
	} {
		if got := filedFormula(in); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
	// what sheet_write leaves is marked, calculated and read back as it was written
	var ops []sheetOp
	if err := json.Unmarshal([]byte(`[{"op":"set","sheet":"S","cell":"A1","values":[[1,2,"=IFNA(XLOOKUP(2,A1:B1,A1:B1),0)"]]},{"op":"formula","sheet":"S","cell":"D1","formula":"=STDEV.P(A1:B1)"}]`), &ops); err != nil {
		t.Fatal(err)
	}
	out, res, err := writeSheet(context.Background(), nil, ops)
	if err != nil {
		t.Fatal(err)
	}
	if s := strings.Join(res.Results, " "); !strings.Contains(s, "C1 → 2") || !strings.Contains(s, "D1 → 0.5") {
		t.Errorf("results: %s", s)
	}
	zr, err := zip.NewReader(bytes.NewReader(out), int64(len(out)))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range zr.File {
		if !strings.HasPrefix(f.Name, "xl/worksheets/sheet") {
			continue
		}
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		if b, _ := io.ReadAll(r); strings.Contains(string(b), "<f>") && !strings.Contains(string(b), "<f>_xlfn.IFNA(_xlfn.XLOOKUP(") {
			t.Errorf("%s: %s", f.Name, b)
		}
	}
	if s, err := readXlsx(context.Background(), out, "S", ""); err != nil || !strings.Contains(s, "C1 =IFNA(XLOOKUP(2,A1:B1,A1:B1),0) → 2") {
		t.Errorf("%v %s", err, s)
	}
}

// How a formula names a sheet, and that it reads so.
func TestSheetPrefix(t *testing.T) {
	for in, want := range map[string]string{"Data": "Data!", "Raw data": "'Raw data'!", "Q1": "'Q1'!", "2026": "'2026'!", "R1C1": "'R1C1'!", "rc": "'rc'!", "It's": "'It''s'!", "True": "'True'!", "Łódź": "'Łódź'!", "_x1": "_x1!", "a.b": "'a.b'!"} {
		if got := sheetPrefix(in, ""); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
		if p := splitFormula(sheetPrefix(in, "") + "A1"); len(p) != 2 || p[0].kind != ftSheet {
			t.Errorf("%s: %v", in, p)
		} else if name, last, ok := sheetsOf(p[0].s); !ok || last != "" || name != in {
			t.Errorf("%s reads as %q %q", in, name, last)
		}
	}
	if s := sheetPrefix("Jan", "Mar"); s != "Jan:Mar!" {
		t.Error(s)
	}
	if s := sheetPrefix("Jan", "Q1"); s != "'Jan:Q1'!" {
		t.Error(s)
	}
}
