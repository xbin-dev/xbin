package main

import (
	"context"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

// A look is laid over the one each cell has.
func TestSheetWriteStyleLaidOver(t *testing.T) {
	const styles = `<styleSheet xmlns="` + ooxMain + `"><numFmts count="1"><numFmt numFmtId="170" formatCode="#,##0.00 &quot;zł&quot;"/></numFmts>` +
		`<fonts count="2"><font><sz val="11"/><color theme="1"/><name val="Aptos"/><family val="2"/><scheme val="minor"/></font><font><b/><i/><u/><sz val="14"/><color theme="4" tint="-0.25"/><name val="Georgia"/></font></fonts>` +
		`<fills count="3"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill><fill><patternFill patternType="solid"><fgColor theme="5" tint="0.4"/></patternFill></fill></fills>` +
		`<borders count="2"><border/><border><bottom style="double"><color indexed="64"/></bottom></border></borders><cellStyleXfs count="2"><xf/><xf numFmtId="9"/></cellStyleXfs>` +
		`<cellXfs count="5"><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/><xf numFmtId="14" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/>` +
		`<xf numFmtId="170" fontId="1" fillId="2" borderId="1" xfId="1" applyNumberFormat="1" applyProtection="1"><alignment vertical="top" indent="2"/><protection locked="0"/></xf><xf numFmtId="10" fontId="0" fillId="0" borderId="0" xfId="0"/><xf numFmtId="2" fontId="0" fillId="0" borderId="0" xfId="0"/></cellXfs>` +
		`<cellStyles count="1"><cellStyle name="Percent" xfId="1" builtinId="5"/></cellStyles></styleSheet>`
	book := bookOf(t, []string{`<cols><col min="6" max="6" width="9" style="3"/></cols><sheetData><row r="1"><c r="A1" s="1"><v>46025</v></c><c r="B1" s="2"><v>200.5</v></c><c r="C1" s="3"><v>0.031</v></c><c r="D1"><v>1</v></c></row><row r="2" s="4" customFormat="1"><c r="A2" s="4"><v>2.5</v></c></row></sheetData>`},
		[2]string{"xl/styles.xml", styles})
	d := newSheetDesk(t)
	d.put("s.xlsx", book)
	const all = `[{"op":"style","range":"A1:F2","bold":true},{"op":"style","range":"A1:F2","fill":"#ff0","wrap":true},{"op":"style","range":"B1","italic":false,"size":9,"align":"center"}]`
	d.write("s.xlsx", all)
	mustContain(t, "read", d.read("s.xlsx"), "| 1 | 2026-01-03 | 200.50 zł | 3.10% | 1 |", "| 2 | 2.50 |")
	f, err := excelize.OpenReader(strings.NewReader(string(d.file("s.xlsx"))))
	if err != nil {
		t.Fatal(err)
	}
	of := func(cell string) *excelize.Style {
		id, err := f.GetCellStyle("Sheet1", cell)
		if err != nil {
			t.Fatal(err)
		}
		s, err := f.GetStyle(id)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	b, err := openSheets(context.Background(), d.file("s.xlsx"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []string{"A1", "B1", "C1", "D1", "E1", "F1", "A2", "F2"} {
		id, _ := f.GetCellStyle("Sheet1", c)
		if l := b.looks.of(id).out; !l.Bold || l.Fill != "#FFFF00" || !l.Wrap {
			t.Errorf("%s: %+v", c, l)
		}
	}
	if s := of("B1"); s.Font.Italic || s.Font.Size != 9 || s.Font.Family != "Georgia" || s.Font.Underline == "" || s.Font.ColorTheme == nil || *s.Font.ColorTheme != 4 || s.Font.ColorTint != -0.25 ||
		s.Alignment.Horizontal != "center" || s.Alignment.Vertical != "top" || s.Alignment.Indent != 2 || len(s.Border) != 1 || s.Border[0].Style != 6 || s.Protection == nil || s.Protection.Locked {
		t.Errorf("B1: %+v %+v %+v %+v", s.Font, s.Alignment, s.Border, s.Protection)
	}
	if s := of("A1"); s.Font.Family != "Aptos" || s.Font.Size != 11 || s.NumFmt != 14 {
		t.Errorf("A1: %+v", s.Font)
	}
	if s := of("F1"); s.NumFmt != 10 { // (the column's)
		t.Errorf("F1: %d", s.NumFmt)
	}
	if s := of("F2"); s.NumFmt != 2 { // (the row's)
		t.Errorf("F2: %d", s.NumFmt)
	}
	mustContain(t, "the name it goes by", d.part("s.xlsx", "xl/styles.xml"), `xfId="1"`, `<scheme val="minor">`)
	// and what is taken away again
	d.write("s.xlsx", `[{"op":"style","range":"B1","bold":false,"fill":"none","border":false,"color":"none","wrap":false,"numFmt":"0.0 km/h"}]`)
	f, _ = excelize.OpenReader(strings.NewReader(string(d.file("s.xlsx"))))
	if s := of("B1"); s.Font.Bold || s.Fill.Pattern != 0 || len(s.Border) != 0 || s.Font.Color != "" || s.Font.ColorTheme != nil || s.Alignment.WrapText || s.Font.Family != "Georgia" || *s.CustomNumFmt != `0.0 "km/h"` {
		t.Errorf("B1: %+v %+v %+v", s.Font, s.Fill, s.Border)
	}
	mustContain(t, "no colour", d.write("s.xlsx", `[{"op":"style","range":"B1","fill":"reddish","italic":true}]`), `styled Sheet1!B1:B1; without its fill: "reddish" is none, write it as #RRGGBB`)
	// a number format first, bold after, as in a new budget
	out, _ := sheetWritten(t, nil, `[{"op":"set","sheet":"B","cell":"A1","values":[[5.5],["=A1*2"]]},{"op":"style","range":"A1:A2","numFmt":"#,##0.00 zł"},{"op":"style","range":"A2","bold":true}]`)
	if s, err := readXlsx(context.Background(), out, "", ""); err != nil || !strings.Contains(s, "| 2 | 11.00 zł |") {
		t.Errorf("%v %s", err, s)
	}
}

// A workbook some program wrote without any styles can have a look too.
func TestSheetWriteStyleWithoutStyles(t *testing.T) {
	bare := zipOf(t, [2]string{"[Content_Types].xml", `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="xml" ContentType="application/xml"/></Types>`},
		[2]string{"_rels/.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="r1" Type="` + ooxRels + `/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
		[2]string{"xl/workbook.xml", `<workbook xmlns="` + ooxMain + `" xmlns:r="` + ooxRels + `"><sheets><sheet name="S" sheetId="1" r:id="rId2"/></sheets></workbook>`},
		[2]string{"xl/_rels/workbook.xml.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId2" Type="` + ooxRels + `/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`},
		[2]string{"xl/worksheets/sheet1.xml", `<worksheet xmlns="` + ooxMain + `"><sheetData><row r="1"><c r="A1"><v>0.5</v></c></row></sheetData></worksheet>`})
	out, _ := sheetWritten(t, bare, `[{"op":"style","sheet":"S","range":"A1","numFmt":"0%"}]`)
	if s, err := readXlsx(context.Background(), out, "", ""); err != nil || !strings.Contains(s, "| 1 | 50% |") {
		t.Errorf("%v %s", err, s)
	}
	mustContain(t, "types", bookPart(t, out, "[Content_Types].xml"), `PartName="/xl/styles.xml"`)
	mustContain(t, "rels", bookPart(t, out, "xl/_rels/workbook.xml.rels"), `styles.xml`)
}

// A filter in the place of another shows what that one hid, as Excel does, and
// what counts only what is seen counts it again.
func TestSheetWriteFilterAnew(t *testing.T) {
	d := newSheetDesk(t)
	d.put("f.xlsx", bookOf(t, []string{`<sheetData><row r="1"><c r="A1"><v>1</v></c></row><row r="2" hidden="1"><c r="A2"><v>2</v></c></row><row r="3"><c r="A3"><v>3</v></c></row><row r="5"><c r="A5"><f>SUBTOTAL(9,A2:A3)</f><v>3</v></c></row><row r="6" hidden="1"><c r="A6"><v>1</v></c></row></sheetData>` +
		`<autoFilter ref="A1:A3"><filterColumn colId="0"><filters><filter val="3"/></filters></filterColumn></autoFilter>`},
		[2]string{"xl/workbook.xml", `<workbook xmlns="` + ooxMain + `" xmlns:r="` + ooxRels + `"><sheets><sheet name="S" sheetId="1" r:id="rId1"/></sheets><definedNames><definedName name="_xlnm._FilterDatabase" localSheetId="0">S!$A$1:$A$3</definedName></definedNames></workbook>`}))
	mustContain(t, "answer", d.write("f.xlsx", `[{"op":"filter","range":"A1:B4"}]`), "filter on A1:B4; 1 row is in sight that the filter before it hid")
	mustContain(t, "sheet", d.part("f.xlsx", "xl/worksheets/sheet1.xml"), `<row r="2"><c r="A2">`, `<f>SUBTOTAL(9,A2:A3)</f><v>5</v>`, `<row r="6" hidden="true">`, `</sheetData><autoFilter ref="$A$1:$B$4"></autoFilter></worksheet>`)
	if s := d.part("f.xlsx", "xl/workbook.xml"); strings.Count(s, "_FilterDatabase") != 1 || !strings.Contains(s, ">S!$A$1:$B$4<") {
		t.Error(s)
	}
}

// What one op may give a look has a bound that memory has room for, and more
// of it for a workbook that is large.
func TestSheetWriteStyleBound(t *testing.T) {
	d := newSheetDesk(t)
	mustContain(t, "too many", d.refused("b.xlsx", `[{"op":"style","range":"A1:A200001","bold":true}]`), "A1:A200001 has too many cells for one op: at most 200000")
	d.write("b.xlsx", `[{"op":"style","range":"A1:A200000","bold":true}]`) // (266 MB of the 320 there are)
	w := &sheetWriter{data: make([]byte, 5<<20)}
	if err := w.fits(xlsxRange{1, 1, 10, 80_000}); err != nil {
		t.Error(err)
	}
	if err := w.fits(xlsxRange{1, 1, 10, 100_001}); err == nil {
		t.Error("a million and ten fit")
	}
}

// What a workbook can't have isn't written into it, for Excel would call it
// damaged, and the answer says so: a format that is only called something, an
// alignment there isn't.
func TestSheetWriteStyleThereIsNone(t *testing.T) {
	d := newSheetDesk(t)
	out := d.write("n.xlsx", `[{"op":"set","cell":"A1","values":[[1234.5,1234.5,1234.5,1234.5]]},{"op":"style","range":"A1","numFmt":"currency","bold":true},{"op":"style","range":"B1","align":"middle"},{"op":"style","range":"C1","align":"justified","numFmt":"0.0"},{"op":"style","range":"D1","numFmt":"0;0;0;0;0"}]`)
	mustContain(t, "answer", out, `styled Sheet1!A1:A1; without its numFmt: "currency" is none, write one like #,##0.00, 0.0% or yyyy-mm-dd`, "styled Sheet1!B1:B1\n", `styled Sheet1!C1:C1; without its align: "justified" is none, there are left, center, right and justify`, `styled Sheet1!D1:D1; without its numFmt: "0;0;0;0;0" is none`)
	mustContain(t, "values", d.read("n.xlsx"), "| 1 | 1234.5 | 1234.5 | 1234.5 | 1234.5 |")
	styles := d.part("n.xlsx", "xl/styles.xml")
	mustContain(t, "styles", styles, `horizontal="center"`, `formatCode="0.0"`)
	mustLack(t, "styles", styles, "justified", "currency", "0;0;0;0;0")
	for in, want := range map[string]string{
		"percentage": "", "Short Date": "", "text": "", "date": "", "number": "", "USD": "", "[": "", "0_": "", `0\`: "", "0.00;;;": "0.00;;;", ";;;": ";;;", "General": "General", "@": "@", `"n/a"`: `"n/a"`, "mmm yyyy": "mmm yyyy", "yyyymmdd": "yyyymmdd",
		"hh:mm Uhr": `hh:mm "Uhr"`, " 0.0 kg ": `0.0 "kg"`, "yyyy年m月d日": `yyyy"年"m"月"d"日"`, "[Red]-0;0": "[Red]-0;0", `_(* #,##0_);_(* "-"_)`: `_(* #,##0_);_(* "-"_)`, `0 "kg`: `0 "kg"`, strings.Repeat("0", 256): "",
	} {
		if got := formatOf(in); got != want {
			t.Errorf("%q: %q, want %q", clip(in, 40), got, want)
		}
	}
}
