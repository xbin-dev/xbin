package main

import (
	"bytes"
	"math"
	"testing"
)

// Whatever a sheet, a workbook and a chart say, what is changed in their text
// ends, and a part that needs no change is byte for byte what it was.
func FuzzSheetTextChanged(f *testing.F) {
	const main = `<workbook xmlns="` + ooxMain + `" xmlns:r="` + ooxRels + `"><bookViews><workbookView activeTab="1"/></bookViews><sheets><sheet name="A b" sheetId="1" r:id="rId1"/><sheet name="B" sheetId="2" r:id="rId2"/></sheets><definedNames><definedName name="N" localSheetId="0">'A b'!$A$1</definedName></definedNames></workbook>`
	const chart = `<c:chartSpace><c:tx><c:strRef><c:f>B!$A$1</c:f></c:strRef></c:tx><c:numRef><c:f>'A b'!$A$1:$B$2</c:f><c:numCache><c:formatCode>0</c:formatCode><c:ptCount val="4"/><c:pt idx="0"><c:v>1</c:v></c:pt></c:numCache></c:numRef></c:chartSpace>`
	for _, s := range []string{
		rowsXML("1 ~ =A1*2|2 ~ =SUM(B!A1:A2)", "=XIRR(A1,A1)|5 ~ x"),
		`<x:sheetData><x:row r="2"><x:c r="A2" t='str'><x:f t="shared" ref="A2:A3" si="0">'A b'!A1&amp;"&lt;"</x:f><x:v>1</x:v></x:c></x:row><x:row><x:c><x:f t="shared" si="0"/></x:c></x:row></x:sheetData>`,
		`<sheetData><row r="1"><c r="B1" cm="1" vm="1"><f t="array" ref="B1:C3">A1:B3*2</f><v>1</v></c></row><row r="3"/></sheetData><mergeCells><mergeCell ref="D1:E2"/></mergeCells><!-- <f>A b!A1</f> --><extLst><ext><xm:f>'A b'!A1</xm:f></ext></extLst>`,
		`<sheetData/>`, `<sheetData><row><c><f>A1`, `<sheetData><c r="A1"><v>1</v></c></row><![CDATA[</sheetData>]]>`,
	} {
		f.Add(s, main, chart)
	}
	f.Fuzz(func(t *testing.T, sheet, main, chart string) {
		data := bookOf(t, []string{sheet, `<sheetData><row r="1"><c r="A1"><f>'A b'!A1+1</f></c></row></sheetData>`}, [2]string{"xl/workbook.xml", main}, [2]string{"xl/charts/chart1.xml", chart})
		ctx := fuzzCtx(t)
		p, err := openParts(ctx, data)
		if err != nil || len(p.sheets) == 0 {
			return
		}
		was, err := p.read("xl/worksheets/sheet1.xml")
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range [][]xlsxRange{nil, {{1, 1, 3, 3}}} {
			if _, err := p.prepare("xl/worksheets/sheet1.xml", x); err != nil {
				t.Fatal(err)
			}
			if is, _ := p.read("xl/worksheets/sheet1.xml"); x == nil && !bytes.Equal(is, was) {
				t.Fatalf("%q is %q now", was, is)
			}
		}
		if is := grafted(was, []byte(chart), nil, sheetOrder); !bytes.Equal(is, was) && len(was) > 0 && !bytes.Equal(is, []byte(chart)) {
			t.Fatalf("%q is %q now", was, is)
		}
		grafted(was, was, []string{"cols", "sheetData", "mergeCells"}, sheetOrder)
		withAnchors([]byte(chart), was, 1)
		if b, err := openSheets(ctx, data); err == nil {
			for _, sh := range b.sheets {
				if b.readSheet(ctx, data, sh) != nil || sh.Chart {
					continue
				}
				fates := make([]byte, len(sh.data.cells))
				if is, err := putResults(was, sh.data, fates, nil, false); err == nil && !bytes.Equal(is, was) {
					t.Fatalf("%q is %q now", was, is)
				}
				for i := range fates {
					fates[i] = byte(i % 3)
				}
				_, _ = putResults(was, sh.data, fates, []xlsxRange{{1, 1, 2, 2}}, true)
			}
			k := &chartEyes{b: b, ctx: ctx, data: data, left: chartMostWork}
			k.boxes(k.chart([]byte(chart)))
		}
		if _, err := p.rename(ctx, p.sheets[0].name, "Z z"); err != nil {
			t.Fatal(err)
		}
		if len(p.sheets) > 1 {
			if _, err := p.remove(ctx, p.sheets[len(p.sheets)-1].name); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := p.bytes(); err != nil {
			t.Fatal(err)
		}
	})
}

// Whatever is written as a formula: it has its marks once, reads back as it
// was written, and something is said of it or nothing.
func FuzzFormulaGiven(f *testing.F) {
	for _, s := range []string{"SUM(A1:B2)*1.1", "LET(x,A1:A9,SUM(x#)*_xlfn.XLOOKUP(1,B:B,C:C))", `IF(A1="a""b",{1,2;3,4},'My s'!$A$1)`, "Sales[@Qty]+[1]S!A1#", "BYROW(A1:C3,SUM)&@A1:A3", "SUM(A1;“x”", "Jan:Mar!A1:B2 A:A 1:1", "#REF!A1:B2+#N/A", "-2^2%%", "C:@A!A:A"} {
		f.Add(s)
	}
	k := (*formulaCheck)(nil)
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 2000 {
			return
		}
		filed := filedFormula(s)
		p := splitFormula(filed)
		if again := filedFormula(filed); again != filed && parseFormula(filed) != nil {
			t.Fatalf("%q is filed as %q, and that as %q", s, filed, again)
		}
		if whole := movedFiled(p, 0, 0); parseFormula(filed) != nil && parseFormula(whole) == nil {
			t.Fatalf("%q copied to its own cell is %q", filed, whole)
		}
		if k == nil {
			k = checkedBook(t)
		}
		k.mistakes(filed, 0)
		if tree := parseFormula(filed); tree != nil {
			w := &rangeWalk{b: k.b, names: k.names}
			if e := w.of(tree, useOne); e.rows < 0 || e.cols < 0 || e.rows > math.MaxInt32 || e.cols > math.MaxInt32 {
				t.Fatalf("%q has %v values", filed, e)
			}
		}
		for _, m := range []*sheetMove{{from: "Data", to: "R&D's"}, {from: "Data", order: []string{"Data", "Raw data"}, tables: map[string]bool{"costs": true}}, {columns: map[string]map[string]string{"costs": {"item": "x"}}}} {
			m.formula(filed)
			m.place(filed)
			m.pivotName(filed)
		}
	})
}
