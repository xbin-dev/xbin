package main

import (
	"regexp"
	"strings"
	"testing"
)

const relsXML = `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`

func relXML(id, kind, target string) string {
	return `<Relationship Id="` + id + `" Type="` + ooxRels + `/` + kind + `" Target="` + target + `"/>`
}

// A sheet that has more than excelize knows of: what no op has changed stays
// byte for byte, whichever ops there are.
func TestSheetWriteKeepsTheRest(t *testing.T) {
	const (
		before = `<sheetPr codeName="Plan1"><tabColor rgb="FFFF0000"/><pageSetUpPr fitToPage="1" autoPageBreaks="0"/></sheetPr><dimension ref="A1:B2"/>`
		views  = `<sheetViews><sheetView workbookViewId="0" showGridLines="0"/></sheetViews>`
		cols   = `<cols><col min="1" max="1" width="20" customWidth="1" collapsed="0"/></cols>`
		locked = `<sheetProtection password="CC1A" sheet="1" objects="1" scenarios="1" formatCells="0"/><scenarios current="0" show="0"><scenario name="Best" count="1"><inputCells r="A1" val="9"/></scenario></scenarios>`
		filter = `<autoFilter ref="A1:B2"><sortState ref="A2:B2"><sortCondition descending="1" ref="A2:A2"/></sortState></autoFilter>`
		joined = `<dataConsolidate function="average"/>`
		after  = `<conditionalFormatting sqref="A1"><cfRule type="colorScale" priority="1"><colorScale><cfvo type="percentile" val="90" gte="0"/><cfvo type="max"/><color rgb="FFFF0000"/><color rgb="FF00FF00"/></colorScale></cfRule></conditionalFormatting>` +
			`<dataValidations count="1"><dataValidation type="whole" imeMode="off" sqref="B1"><formula1>1</formula1></dataValidation></dataValidations><printOptions gridLines="1" gridLinesSet="0"/>`
		drawn = `<drawing r:id="rId1"/><extLst><ext uri="{x}"><x14:a xmlns:x14="u"><x14:extLst/><x14:extLst><x14:ext/></x14:extLst></x14:a></ext></extLst>`
		ws    = `<worksheet xmlns="` + ooxMain + `" xmlns:r="` + ooxRels + `" xmlns:mc="http://schemas.openxmlformats.org/markup-compatibility/2006" mc:Ignorable="x14ac" xmlns:x14ac="http://schemas.microsoft.com/office/spreadsheetml/2009/9/ac">`
		main  = `<workbookProtection workbookPassword="ABCD" lockStructure="1"/><bookViews><workbookView activeTab="0" xWindow="5"/></bookViews>`
	)
	anchor := func(kind, id, name string) string {
		return `<xdr:` + kind + `><xdr:pos x="1" y="1"/><xdr:ext cx="9" cy="9"/><xdr:sp><xdr:nvSpPr><xdr:cNvPr id="` + id + `" name="` + name + `"/><xdr:cNvSpPr/></xdr:nvSpPr><xdr:spPr/></xdr:sp><xdr:clientData/></xdr:` + kind + `>`
	}
	drawing := anchor("absoluteAnchor", "7", "Stamp") + `<mc:AlternateContent xmlns:mc="http://schemas.openxmlformats.org/markup-compatibility/2006"><mc:Choice Requires="a14">` + anchor("oneCellAnchor", "9", "Button") + `</mc:Choice><mc:Fallback/></mc:AlternateContent>`
	data := bookOf(t, []string{ws + before + views + cols + rowsXML("1 ~ 2", "3 ~ =A1+A2|4") + locked + filter + joined + after + drawn + `</worksheet>`, rowsXML("5")},
		[2]string{"xl/workbook.xml", `<workbook xmlns="` + ooxMain + `" xmlns:r="` + ooxRels + `">` + main + `<sheets><sheet name="It's" sheetId="1" r:id="rId1"/><sheet name="B" sheetId="2" r:id="rId2"/></sheets><definedNames><definedName name="Rate">B!$A$1</definedName></definedNames><calcPr calcId="1" concurrentCalc="0"/></workbook>`},
		[2]string{"xl/worksheets/_rels/sheet1.xml.rels", relsXML + relXML("rId1", "drawing", "../drawings/drawing1.xml") + `</Relationships>`},
		[2]string{"xl/drawings/drawing1.xml", `<xdr:wsDr xmlns:xdr="http://schemas.openxmlformats.org/drawingml/2006/spreadsheetDrawing">` + drawing + `</xdr:wsDr>`})
	d := newSheetDesk(t)
	for op, want := range map[string]struct {
		sheet []string
		is    string // a pattern of what the op makes
	}{
		`{"op":"set","cell":"C5","value":9}`:                                  {[]string{views, cols, locked, filter, joined, after, drawn}, `<dimension ref="A1:C5"/>`},
		`{"op":"style","range":"A1","bold":true}`:                             {[]string{before, views, cols, locked, filter, joined, after, drawn}, `<c r="A1" s="\d+">`},
		`{"op":"width","cols":"B:C","width":30}`:                              {[]string{before, views, locked, filter, joined, after, drawn}, `<cols>.*max="3" min="2".*</cols><sheetData>`},
		`{"op":"freeze","cell":"A2"}`:                                         {[]string{before, cols, locked, filter, joined, after, drawn}, `<sheetView[^>]* showGridLines="false"[^>]*>.*<pane `},
		`{"op":"merge","range":"D1:E1"}`:                                      {[]string{views, cols, locked, filter, joined, after, drawn}, `<dataConsolidate function="average"/><mergeCells count="1"><mergeCell ref="D1:E1"></mergeCell></mergeCells><conditionalFormatting `},
		`{"op":"filter","range":"A1:B2"}`:                                     {[]string{before, views, cols, locked, joined, after, drawn}, `</scenarios><autoFilter ref="\$A\$1:\$B\$2"></autoFilter><dataConsolidate`},
		`{"op":"chart","cell":"D4","series":[{"name":"N","values":"A1:A2"}]}`: {[]string{before, views, cols, locked, filter, joined, after}, `<drawing `},
	} {
		d.put("k.xlsx", data)
		d.write("k.xlsx", `[`+op+`]`)
		part := d.part("k.xlsx", "xl/worksheets/sheet1.xml")
		mustContain(t, op, part, append(want.sheet, ws)...)
		if !regexp.MustCompile(want.is).MatchString(part) {
			t.Errorf("%s: no %s in\n%s", op, want.is, part)
		}
		mustContain(t, op, d.part("k.xlsx", "xl/workbook.xml"), main, `<definedName name="Rate">B!$A$1</definedName>`)
		if d.part("k.xlsx", "xl/worksheets/sheet2.xml") != bookPart(t, data, "xl/worksheets/sheet2.xml") {
			t.Errorf("%s: the other sheet has changed", op)
		}
		if is := d.part("k.xlsx", "xl/drawings/drawing1.xml"); !strings.Contains(op, "chart") {
			mustContain(t, op, is, drawing+`</xdr:wsDr>`)
		} else if !regexp.MustCompile(regexp.QuoteMeta(drawing) + `<xdr:twoCellAnchor [^>]*xmlns:a="[^>]*>.*<xdr:cNvPr id="10" .*</xdr:twoCellAnchor></xdr:wsDr>$`).MatchString(is) {
			t.Errorf("%s: %s", op, is)
		}
	}
	d.put("k.xlsx", data)
	d.write("k.xlsx", `[{"op":"filter","range":"A1:B2"}]`)
	mustContain(t, "a filter's name", d.part("k.xlsx", "xl/workbook.xml"), `name="_xlnm._FilterDatabase">&#39;It&#39;&#39;s&#39;!$A$1:$B$2</definedName></definedNames><calcPr`)
}

// Another program's prefix is no hindrance.
func TestSheetWriteKeepsAnothersPrefix(t *testing.T) {
	const locked = `<x:sheetProtection sheet="1" objects="1"/>`
	data := bookOf(t, []string{`<x:worksheet xmlns:x="` + ooxMain + `"><x:sheetData><x:row r="1"><x:c r="A1"><x:v>2</x:v></x:c><x:c r="B1"><x:f>XIRR(A1,1)</x:f><x:v>7</x:v></x:c></x:row></x:sheetData>` + locked + `</x:worksheet>`})
	d := newSheetDesk(t)
	d.put("x.xlsx", data)
	d.write("x.xlsx", `[{"op":"set","sheet":"Sheet1","cell":"A1","values":[[3]]},{"op":"merge","range":"C1:D1"},{"op":"chart","series":[{"values":"A1:A1"}]}]`)
	mustContain(t, "sheet", d.part("x.xlsx", "xl/worksheets/sheet1.xml"), `<sheetData xmlns="`+ooxMain+`"><row r="1"><c r="A1"><v>3</v></c><c r="B1"><f>XIRR(A1,1)</f></c>`, `</sheetData>`+locked+`<mergeCells xmlns="`+ooxMain+`" count="1">`, `<drawing xmlns="`+ooxMain+`" xmlns:r="`+ooxRels+`" r:id="rId1">`)
	mustContain(t, "it reads", d.read("x.xlsx"), "| 1 | 3 | =XIRR(A1,1) |")
}

// A cell without a look, in a column or a row that has one, keeps none.
func TestSheetWritePlainCells(t *testing.T) {
	styles := `<styleSheet xmlns="` + ooxMain + `"><fonts count="1"><font><sz val="11"/></font></fonts><fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills><borders count="1"><border/></borders><cellStyleXfs count="1"><xf/></cellStyleXfs>` +
		`<cellXfs count="2"><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/><xf numFmtId="14" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/></cellXfs></styleSheet>`
	data := bookOf(t, []string{`<cols><col min="1" max="2" width="12" style="1"/></cols><sheetData><row r="1"><c r="A1"><v>5</v></c><c r="B1"/><c r="C1"><v>5</v></c></row><row r="2" s="1" customFormat="1"><c r="A2" s="1"><v>5</v></c><c r="C2"><v>5</v></c></row></sheetData>`}, [2]string{"xl/styles.xml", styles})
	d := newSheetDesk(t)
	d.put("p.xlsx", data)
	for range 2 { // (and there is one such style, however often)
		d.write("p.xlsx", `[{"op":"set","sheet":"Sheet1","cell":"A1","value":0.08},{"op":"set","cell":"C2","value":7},{"op":"set","cell":"A2","value":46000},{"op":"set","cell":"A3","value":46000},{"op":"rename_sheet","to":"S"},{"op":"formula","cell":"C1","formula":"A1*2"},{"op":"rename_sheet","to":"Sheet1"}]`)
	}
	mustContain(t, "values", d.read("p.xlsx"), "| 1 | 0.08 |  | 0.16 |", "| 2 | 2025-12-09 |  | 7 |", "| 3 | 2025-12-09 |")
	mustContain(t, "an empty one", d.part("p.xlsx", "xl/worksheets/sheet1.xml"), `<c r="B1" s="2">`)
	mustContain(t, "styles", d.part("p.xlsx", "xl/styles.xml"), `<cellXfs count="3">`)
	d.write("p.xlsx", `[{"op":"style","range":"A1:C1","bold":true}]`)
	mustContain(t, "bold", d.read("p.xlsx"), "| 1 | 0.08 |  | 0.16 |")
	// (a workbook that has such a style at its end needs no other)
	d.put("p.xlsx", bookOf(t, []string{`<cols><col min="1" max="1" style="1"/></cols>` + rowsXML("5")}, [2]string{"xl/styles.xml", strings.Replace(styles, `</cellXfs>`, `<xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/></cellXfs>`, 1)}))
	d.write("p.xlsx", `[{"op":"set","sheet":"Sheet1","cell":"A1","value":0.08}]`)
	mustContain(t, "it is there", d.part("p.xlsx", "xl/worksheets/sheet1.xml"), `<c r="A1" s="2"><v>0.08</v>`)
	if n := strings.Count(d.part("p.xlsx", "xl/styles.xml"), "<xf numFmtId"); n != 3 {
		t.Errorf("%d styles", n)
	}
}

// A new sheet never takes the part of another, whatever their numbers are.
func TestSheetWriteAddsBesideOthers(t *testing.T) {
	sheet := func(v string) string {
		return `<worksheet xmlns="` + ooxMain + `">` + rowsXML(v) + `</worksheet>`
	}
	book := func(main string) []byte {
		return zipOf(t, [2]string{"[Content_Types].xml", `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="xml" ContentType="application/xml"/></Types>`},
			[2]string{"_rels/.rels", relsXML + relXML("r1", "officeDocument", main+"/workbook.xml") + `</Relationships>`},
			[2]string{main + "/workbook.xml", `<workbook xmlns="` + ooxMain + `" xmlns:q="` + ooxRels + `"><sheets><sheet name="A" sheetId="1" q:id="rId1"/><sheet name="B" sheetId="2" q:id="rId2"/></sheets></workbook>`},
			[2]string{main + "/_rels/workbook.xml.rels", relsXML + relXML("rId1", "worksheet", "worksheets/Sheet2.xml") + relXML("rId2", "worksheet", "worksheets/Sheet3.xml") + `</Relationships>`},
			[2]string{main + "/worksheets/Sheet2.xml", sheet("one")}, [2]string{main + "/worksheets/Sheet3.xml", sheet("two")})
	}
	d := newSheetDesk(t)
	for _, main := range []string{"xl", "book"} {
		for _, first := range []string{"", `{"op":"set","sheet":"A","cell":"B1","value":1},`} { // (added in the parts, and once excelize has it)
			d.put("n.xlsx", book(main))
			mustContain(t, main, d.write("n.xlsx", `[`+first+`{"op":"add_sheet","name":"C & D"},{"op":"set","cell":"A1","value":"three"},{"op":"add_sheet","name":"E"},{"op":"set","cell":"A1","value":"='C & D'!A1&4"}]`), "E!A1 → three4")
			mustContain(t, main, d.read("n.xlsx"), "sheet(s): A, B, C & D, E\n", "| one |", "| two |", "| three |", "| three4 |")
		}
	}
	mustContain(t, "a chart", d.refused("n.xlsx", `[{"op":"chart","sheet":"A","series":[{"values":"A1:A2"}]}]`), "a chart can't be put on A here")
}
