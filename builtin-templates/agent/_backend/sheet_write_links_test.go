package main

import (
	"strings"
	"testing"
)

// everywhere is a workbook that names its first sheet, Data 1, in every way
// one can: each part as it is before, and as it has to be when the sheet is
// called R&D's then, or is gone.
func everywhere(t *testing.T) []byte {
	const (
		ns  = ` xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"`
		rel = `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`
		typ = `http://schemas.openxmlformats.org/officeDocument/2006/relationships/`
		cat = `<Override PartName="/xl/`
	)
	sheet := func(id, file string) string {
		return `<Relationship Id="` + id + `" Type="` + typ + `worksheet" Target="worksheets/` + file + `"/>`
	}
	return zipOf(t,
		[2]string{"[Content_Types].xml", `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="xml" ContentType="application/xml"/>` +
			cat + `worksheets/sheet1.xml" ContentType="w"/>` + cat + `worksheets/sheet2.xml" ContentType="w"/>` + cat + `worksheets/sheet3.xml" ContentType="w"/>` + cat + `tables/table1.xml" ContentType="t"/>` + cat + `charts/chart1.xml" ContentType="c"/>` + cat + `calcChain.xml" ContentType="c"/></Types>`},
		[2]string{"_rels/.rels", rel + `<Relationship Id="r1" Type="` + typ + `officeDocument" Target="xl/workbook.xml"/><Relationship Id="r2" Type="` + typ + `extended-properties" Target="docProps/app.xml"/></Relationships>`},
		[2]string{"docProps/app.xml", `<Properties xmlns="x" xmlns:vt="v"><TitlesOfParts><vt:vector><vt:lpstr>Data 1</vt:lpstr><vt:lpstr>Sum</vt:lpstr><vt:lpstr>'Data 1'!Print_Area</vt:lpstr></vt:vector></TitlesOfParts></Properties>`},
		[2]string{"xl/workbook.xml", `<workbook` + ns + `><bookViews><workbookView activeTab="1"/></bookViews><sheets><sheet name="Data 1" sheetId="1" r:id="rId1"/><sheet name="Sum" sheetId="2" r:id="rId2"/><sheet name="Last" sheetId="3" r:id="rId3"/></sheets>` +
			`<definedNames><definedName name="_xlnm.Print_Area" localSheetId="0">'Data 1'!$A$1:$B$3</definedName><definedName name="_xlnm.Print_Titles" localSheetId="1">'Data 1'!$1:$1,Sum!$A:$A</definedName><definedName name="Rate">'data 1'!$B$1</definedName><definedName name="Other">Last!$A$1</definedName></definedNames></workbook>`},
		[2]string{"xl/_rels/workbook.xml.rels", rel + sheet("rId1", "sheet1.xml") + sheet("rId2", "sheet2.xml") + sheet("rId3", "sheet3.xml") + `<Relationship Id="rId4" Type="` + typ + `calcChain" Target="calcChain.xml"/></Relationships>`},
		[2]string{"xl/calcChain.xml", `<calcChain` + ns + `><c r="A1" i="1"/></calcChain>`},
		[2]string{"xl/worksheets/sheet1.xml", `<worksheet` + ns + `><sheetData><row r="1"><c r="A1"><v>1</v></c><c r="B1"><v>2</v></c><c r="C1"><f>'Data 1'!A1*2</f><v>2</v></c></row></sheetData><tableParts count="1"><tablePart r:id="rId1"/></tableParts></worksheet>`},
		[2]string{"xl/worksheets/_rels/sheet1.xml.rels", rel + `<Relationship Id="rId1" Type="` + typ + `table" Target="../tables/table1.xml"/></Relationships>`},
		[2]string{"xl/tables/table1.xml", `<table` + ns + ` displayName="Costs" name="Costs" ref="A1:B3"><tableColumns count="2"><tableColumn id="1" name="Item"/><tableColumn id="2" name="Qty"><calculatedColumnFormula>'Data 1'!A1</calculatedColumnFormula></tableColumn></tableColumns></table>`},
		[2]string{"xl/worksheets/sheet2.xml", `<worksheet` + ns + ` xmlns:x14="a" xmlns:xm="b"><sheetViews><sheetView workbookViewId="0"/></sheetViews><sheetData><row r="1">` +
			`<c r="A1"><f>SUM('Data 1'!A1:B1)&amp;"Data 1!"</f><v>0</v></c><c r="B1"><f>SUM('Data 1:Last'!A1)</f><v>0</v></c><c r="C1"><f t="shared" ref="C1:C2" si="0">DATA_1+'DATA 1'!A1</f></c><c r="D1"><f>[1]!Rate+'[2]Data 1'!A1</f><v>4</v></c><c r="E1"><f>SUM(Costs[Qty])+Rate</f></c><c r="F1"><f>INDIRECT("'Data 1'!A1")</f></c></row>` +
			`<row r="2"><c r="C2"><f t="shared" si="0"/></c></row></sheetData>` +
			`<conditionalFormatting sqref="A1"><cfRule type="expression" priority="1"><formula>'Data 1'!A1&gt;1</formula></cfRule><cfRule type="colorScale" priority="2"><colorScale><cfvo type="min"/><cfvo type="formula" val="'Data 1'!$B$1"/></colorScale></cfRule></conditionalFormatting>` +
			`<dataValidations count="1"><dataValidation type="list" sqref="A1"><formula1>'Data 1'!$A$1:$A$3</formula1></dataValidation></dataValidations>` +
			`<hyperlinks><hyperlink ref="A1" location="'Data 1'!A1" display="Data 1!A1"/><hyperlink ref="A2" location="Data 1!A2"/></hyperlinks><drawing r:id="rId1"/>` +
			`<extLst><ext><x14:sparklineGroups><x14:sparkline><xm:f>'Data 1'!A1:B1</xm:f><xm:sqref>G1</xm:sqref></x14:sparkline></x14:sparklineGroups></ext>` +
			`<ext><x14:dataValidations count="1"><x14:dataValidation type="list"><x14:formula1><xm:f>'Data 1'!$A$1:$A$3</xm:f></x14:formula1><xm:sqref>B2</xm:sqref></x14:dataValidation></x14:dataValidations></ext></extLst></worksheet>`},
		[2]string{"xl/worksheets/_rels/sheet2.xml.rels", rel + `<Relationship Id="rId1" Type="` + typ + `drawing" Target="../drawings/drawing1.xml"/></Relationships>`},
		[2]string{"xl/drawings/drawing1.xml", `<xdr:wsDr xmlns:xdr="d" xmlns:r="r"><xdr:sp macro="" textlink="'Data 1'!$A$1"/><xdr:pic><a14:cameraTool cellRange="'Data 1'!$A$1:$B$2" spid="1"/></xdr:pic></xdr:wsDr>`},
		[2]string{"xl/drawings/vmlDrawing1.vml", `<xml xmlns:x="x"><x:ClientData ObjectType="Drop"><x:FmlaRange>'Data 1'!$A$1:$A$3</x:FmlaRange></x:ClientData></xml>`},
		[2]string{"xl/drawings/_rels/drawing1.xml.rels", rel + `<Relationship Id="rId1" Type="` + typ + `chart" Target="../charts/chart1.xml"/><Relationship Id="rId2" Type="` + typ + `hyperlink" Target="#'Data%201'!A1"/></Relationships>`},
		[2]string{"xl/charts/chart1.xml", `<c:chartSpace xmlns:c="c"><c:pivotSource><c:name>'[Book 1.xlsx]Data 1'!Pivot</c:name></c:pivotSource><c:ser><c:val><c:numRef><c:f>'Data 1'!$A$1:$A$3</c:f></c:numRef></c:val></c:ser><c15:formulaRef><c15:sqref>'Data 1'!$B$1:$B$3</c15:sqref></c15:formulaRef></c:chartSpace>`},
		[2]string{"xl/pivotCache/pivotCacheDefinition1.xml", `<pivotCacheDefinition` + ns + `><cacheSource type="worksheet"><worksheetSource ref="A1:B3" sheet="Data 1"/></cacheSource></pivotCacheDefinition>`},
		[2]string{"xl/ctrlProps/ctrlProp1.xml", `<formControlPr xmlns="x" objectType="Drop" fmlaRange="'Data 1'!$A$1:$A$3" fmlaLink="'Data 1'!$B$1"/>`},
		[2]string{"xl/worksheets/sheet3.xml", `<worksheet` + ns + `><sheetData/></worksheet>`},
	)
}

// A sheet that gets another name has it wherever the workbook names it.
func TestSheetRenamedEverywhere(t *testing.T) {
	d := newSheetDesk(t)
	d.put("e.xlsx", everywhere(t))
	out := d.write("e.xlsx", `[{"op":"rename_sheet","from":"data 1","to":"R&D's"}]`)
	mustContain(t, "answer", out, "renamed sheet Data 1 → R&D's, also in 5 formulas (R&D's 1, Sum 4), 3 defined names, 1 chart, 5 rules that colour or check cells, 10 other places",
		"1 formula has the old name in a text (INDIRECT, HYPERLINK), which stays as it is, as in Excel")
	for part, wants := range map[string][]string{
		"xl/workbook.xml":                         {`<sheet name="R&amp;D&apos;s" sheetId="1"`, `>'R&amp;D''s'!$A$1:$B$3<`, `>'R&amp;D''s'!$1:$1,Sum!$A:$A<`, `<definedName name="Rate">'R&amp;D''s'!$B$1<`, `>Last!$A$1<`},
		"docProps/app.xml":                        {`<vt:lpstr>R&amp;D's</vt:lpstr><vt:lpstr>Sum</vt:lpstr><vt:lpstr>'R&amp;D''s'!Print_Area</vt:lpstr>`},
		"xl/worksheets/sheet1.xml":                {`<f>'R&amp;D''s'!A1*2</f><v>2</v>`},
		"xl/tables/table1.xml":                    {`<calculatedColumnFormula>'R&amp;D''s'!A1<`},
		"xl/worksheets/sheet2.xml":                {`<f>SUM('R&amp;D''s'!A1:B1)&amp;"Data 1!"</f>`, `<f>SUM('R&amp;D''s:Last'!A1)</f>`, `si="0">DATA_1+'R&amp;D''s'!A1</f>`, `<f>[1]!Rate+'[2]Data 1'!A1</f><v>4</v>`, `<f>INDIRECT("'Data 1'!A1")</f>`, `<formula>'R&amp;D''s'!A1&gt;1</formula>`, `<cfvo type="formula" val="&apos;R&amp;D&apos;&apos;s&apos;!$B$1"/>`, `<formula1>'R&amp;D''s'!$A$1:$A$3</formula1>`, `location="&apos;R&amp;D&apos;&apos;s&apos;!A1" display="Data 1!A1"`, `location="&apos;R&amp;D&apos;&apos;s&apos;!A2"`, `<xm:f>'R&amp;D''s'!A1:B1</xm:f>`, `<x14:formula1><xm:f>'R&amp;D''s'!$A$1:$A$3</xm:f></x14:formula1>`},
		"xl/drawings/drawing1.xml":                {`textlink="&apos;R&amp;D&apos;&apos;s&apos;!$A$1"`, `cellRange="&apos;R&amp;D&apos;&apos;s&apos;!$A$1:$B$2"`},
		"xl/drawings/vmlDrawing1.vml":             {`<x:FmlaRange>'R&amp;D''s'!$A$1:$A$3<`},
		"xl/drawings/_rels/drawing1.xml.rels":     {`Target="#&apos;R&amp;D&apos;&apos;s&apos;!A1"`},
		"xl/charts/chart1.xml":                    {`<c:name>'[Book 1.xlsx]R&amp;D''s'!Pivot</c:name>`, `<c:f>'R&amp;D''s'!$A$1:$A$3</c:f>`, `<c15:sqref>'R&amp;D''s'!$B$1:$B$3<`},
		"xl/pivotCache/pivotCacheDefinition1.xml": {`sheet="R&amp;D&apos;s"`},
		"xl/ctrlProps/ctrlProp1.xml":              {`fmlaRange="&apos;R&amp;D&apos;&apos;s&apos;!$A$1:$A$3" fmlaLink="&apos;R&amp;D&apos;&apos;s&apos;!$B$1"`},
		"xl/worksheets/_rels/sheet1.xml.rels":     {`../tables/table1.xml`},
	} {
		mustContain(t, part, d.part("e.xlsx", part), wants...)
	}
	mustContain(t, "read", d.read("e.xlsx"), "R&D's, Sum, Last", "A1 =SUM('R&D''s'!A1:B1)&\"Data 1!\" → 3Data 1!", "F1 =INDIRECT(\"'Data 1'!A1\") → #REF!", "D1 =[1]!Rate+'[2]Data 1'!A1 → 4")
}

// A sheet that goes leaves #REF! where it was read, as in Excel, and what
// belonged to it goes too.
func TestSheetDeletedEverywhere(t *testing.T) {
	d := newSheetDesk(t)
	d.put("e.xlsx", everywhere(t))
	out := d.write("e.xlsx", `[{"op":"delete_sheet","name":"Data 1"}]`)
	mustContain(t, "answer", out, "deleted sheet Data 1: what referred to it is #REF! now, 4 formulas (Sum 4), 2 defined names, 1 chart, 5 rules that colour or check cells, 5 other places; 1 formula goes through several sheets without it now; 1 formula has its name in a text")
	mustContain(t, "workbook", d.part("e.xlsx", "xl/workbook.xml"), `<definedNames><definedName name="_xlnm.Print_Titles" localSheetId="0">#REF!$1:$1,Sum!$A:$A</definedName><definedName name="Rate">#REF!$B$1<`, `<sheets><sheet name="Sum"`, `activeTab="0"`)
	mustContain(t, "formulas", d.part("e.xlsx", "xl/worksheets/sheet2.xml"), `tabSelected="1"`, `<f>SUM(#REF!A1:B1)&amp;"Data 1!"</f><v>#REF!</v>`, `<f>SUM(Sum:Last!A1)</f>`, `<f t="shared" ref="C1:C2" si="0">DATA_1+#REF!A1</f>`,
		`<f>SUM(#REF!)+Rate</f><v>#REF!</v>`, `<formula>#REF!A1&gt;1</formula>`, `location="'Data 1'!A1"`, `<xm:f>#REF!A1:B1</xm:f>`, `<x14:formula1><xm:f>#REF!$A$1:$A$3</xm:f></x14:formula1>`)
	mustContain(t, "chart", d.part("e.xlsx", "xl/charts/chart1.xml"), `<c:f>#REF!</c:f>`)
	mustContain(t, "types", d.part("e.xlsx", "[Content_Types].xml"), "sheet2.xml", "chart1.xml")
	mustLack(t, "types", d.part("e.xlsx", "[Content_Types].xml"), "sheet1.xml", "table1.xml", "calcChain")
	mustLack(t, "rels", d.part("e.xlsx", "xl/_rels/workbook.xml.rels"), "sheet1.xml", "calcChain")
	data := d.file("e.xlsx")
	for _, gone := range []string{"xl/worksheets/sheet1.xml", "xl/worksheets/_rels/sheet1.xml.rels", "xl/tables/table1.xml", "xl/calcChain.xml"} {
		if p, err := openOOX(t.Context(), data); err != nil || p.has(gone) {
			t.Errorf("%s is there still (%v)", gone, err)
		}
	}
	mustContain(t, "read", d.read("e.xlsx"), "sheet(s): Sum, Last", "E1 =SUM(#REF!)+Rate → #REF!")
}

// Where in the order of the ops a name changes counts: one before it means
// the old sheet, one after it may give the old name to another.
func TestSheetNamesInOrder(t *testing.T) {
	d := newSheetDesk(t)
	d.write("o.xlsx", `[{"op":"set","sheet":"Data","cell":"A1","values":[[5]]},{"op":"set","sheet":"Sum","cell":"A1","values":[["=Data!A1"]]}]`)
	out := d.write("o.xlsx", `[{"op":"set","sheet":"Sum","cell":"A2","value":"=Data!A1+1"},{"op":"rename_sheet","from":"Data","to":"Old data"},{"op":"set","sheet":"Data","cell":"A1","value":70},
		{"op":"set","sheet":"Sum","cell":"A3","values":[["=Data!A1"],["='Old data'!A1"]]},{"op":"rename_sheet","from":"Data","to":"New"},{"op":"rename_sheet","from":"Old data","to":"Data"}]`)
	mustContain(t, "answer", out, "added sheet Data", "Sum!A2 → 6", "Sum!A3 → 70", "Sum!A4 → 5")
	mustContain(t, "read", d.read("o.xlsx"), "Data, Sum, New", "A1 =Data!A1 → 5", "A2 =Data!A1+1 → 6", "A3 =New!A1 → 70", "A4 =Data!A1 → 5")
	// one that goes, and comes back empty
	out = d.write("o.xlsx", `[{"op":"delete_sheet","name":"New"},{"op":"add_sheet","name":"New"},{"op":"set","sheet":"Sum","cell":"A5","value":"=New!A1"}]`)
	mustContain(t, "answer", out, "1 formula (Sum 1)", "Sum!A5 → 0")
	mustContain(t, "read", d.read("o.xlsx"), "A3 =#REF!A1 → #REF!", "A5 =New!A1 → 0")
	for ops, why := range map[string]string{
		`[{"op":"rename_sheet","from":"Nope","to":"X"}]`:                                                              `there is no sheet "Nope" (sheets: Data, Sum, New)`,
		`[{"op":"rename_sheet","from":"Data","to":"sum"}]`:                                                            `there is a sheet "Sum" already`,
		`[{"op":"rename_sheet","from":"Data","to":"a/b"}]`:                                                            `can't be a sheet's name`,
		`[{"op":"rename_sheet","from":"Data","to":"` + strings.Repeat("x", 32) + `"}]`:                                `at most 31 characters`,
		`[{"op":"delete_sheet","name":"Nope"}]`:                                                                       `there is no sheet "Nope"`,
		`[{"op":"delete_sheet","name":"Data"},{"op":"delete_sheet","name":"Sum"},{"op":"delete_sheet","name":"New"}]`: `op 3 (delete_sheet): a workbook keeps at least one sheet`,
	} {
		mustContain(t, ops, d.refused("o.xlsx", ops), why)
	}
	d.put("h.xlsx", bookOf(t, []string{rowsXML("1"), rowsXML("2"), rowsXML("3")}, [2]string{"xl/workbook.xml", `<workbook xmlns="` + ooxMain + `" xmlns:r="` + ooxRels + `"><sheets><sheet name="A" sheetId="1" r:id="rId1"/><sheet name="B" sheetId="2" state="hidden" r:id="rId2"/><sheet name="C" sheetId="3" state="veryHidden" r:id="rId3"/></sheets></workbook>`}))
	mustContain(t, "hidden", d.refused("h.xlsx", `[{"op":"delete_sheet","name":"A"}]`), "the sheets that would be left are all hidden")
	// only the case of it
	mustContain(t, "case", d.write("o.xlsx", `[{"op":"rename_sheet","from":"Data","to":"DATA"}]`), "renamed sheet Data → DATA, also in 3 formulas (Sum 3)")
}
