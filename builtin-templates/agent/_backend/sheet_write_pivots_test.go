package main

import (
	"strings"
	"testing"
)

// pivoted is a workbook with a pivot table of Data on Pivot, and on More one
// of the same cache where there are two.
func pivoted(t *testing.T, two bool, cache, more string) []byte {
	parts := [][2]string{
		{"[Content_Types].xml", `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/pivotCache/c1.xml" ContentType="c"/><Override PartName="/xl/pivotCache/r1.xml" ContentType="r"/></Types>`},
		{"xl/workbook.xml", `<workbook xmlns="` + ooxMain + `" xmlns:r="` + ooxRels + `"><sheets><sheet name="Data" sheetId="1" r:id="rId1"/><sheet name="Pivot" sheetId="7" r:id="rId2"/><sheet name="More" sheetId="3" r:id="rId3"/></sheets><definedNames><definedName name="Source">Data!$A$1:$B$3</definedName></definedNames><calcPr calcId="1"/><pivotCaches><pivotCache cacheId="1" r:id="rId4"/></pivotCaches><oleSize ref="A1"/></workbook>`},
		{"xl/_rels/workbook.xml.rels", relsXML + relXML("rId1", "worksheet", "worksheets/sheet1.xml") + relXML("rId2", "worksheet", "worksheets/sheet2.xml") + relXML("rId3", "worksheet", "worksheets/sheet3.xml") + relXML("rId4", "pivotCacheDefinition", "pivotCache/c1.xml") + more + `</Relationships>`},
		{"xl/pivotCache/c1.xml", `<pivotCacheDefinition xmlns="` + ooxMain + `" ` + cache + `</cacheSource><cacheFields/></pivotCacheDefinition>`},
		{"xl/pivotCache/_rels/c1.xml.rels", relsXML + relXML("rId1", "pivotCacheRecords", "r1.xml") + `</Relationships>`},
		{"xl/pivotCache/r1.xml", `<pivotCacheRecords/>`},
		{"xl/worksheets/_rels/sheet2.xml.rels", relsXML + relXML("rId1", "pivotTable", "../pivotTables/p1.xml") + `</Relationships>`},
		{"xl/pivotTables/p1.xml", `<pivotTableDefinition xmlns="` + ooxMain + `" name="P" cacheId="1"/>`},
		{"xl/pivotTables/_rels/p1.xml.rels", relsXML + relXML("rId1", "pivotCacheDefinition", "../pivotCache/c1.xml") + `</Relationships>`},
		{"xl/slicerCaches/s1.xml", `<slicerCacheDefinition xmlns="http://schemas.microsoft.com/office/spreadsheetml/2009/9/main" name="S"><pivotTables><pivotTable tabId="7" name="P"/></pivotTables></slicerCacheDefinition>`},
	}
	if two {
		parts = append(parts, [2]string{"xl/worksheets/_rels/sheet3.xml.rels", relsXML + relXML("rId1", "pivotTable", "../pivotTables/p2.xml") + `</Relationships>`},
			[2]string{"xl/pivotTables/p2.xml", `<pivotTableDefinition xmlns="` + ooxMain + `" name="P2" cacheId="1"/>`}, [2]string{"xl/pivotTables/_rels/p2.xml.rels", relsXML + relXML("rId1", "pivotCacheDefinition", "../pivotCache/c1.xml") + `</Relationships>`})
	}
	return bookOf(t, []string{rowsXML("Region ~ Amount", "EU ~ =C2*1|1 ~ 1", "US ~ 2", "x ~ 9"), rowsXML("Row Labels ~ Sum", "EU ~ 1", "US ~ 2"), rowsXML("=Pivot!B2|1")}, parts...)
}

// Nothing here makes a pivot table anew, nor does Excel unasked: the answer
// says which are from before the change.
func TestSheetWritePivotsBehind(t *testing.T) {
	const byCells, byName = `><cacheSource type="worksheet"><worksheetSource ref="A1:B3" sheet="Data"/>`, `refreshOnLoad="1"><cacheSource type="worksheet"><worksheetSource name="Source"/>`
	d := newSheetDesk(t)
	for _, c := range []struct {
		cache, op string
		two       bool
		says      string // ("": nothing)
	}{
		{byCells, `{"op":"set","sheet":"Data","cell":"B3","value":50}`, false, "the pivot table on Pivot shows what it was made of before this change, in Excel too, until somebody refreshes it there"},
		{byCells, `{"op":"set","sheet":"Data","cell":"C2","value":50}`, true, "the pivot table on Pivot and on More shows what it was made of before this change"}, // (through a formula)
		{byCells, `{"op":"set","sheet":"Data","cell":"B4","value":50}`, false, ""},
		{byCells, `{"op":"style","sheet":"Data","range":"A1:B3","bold":true}`, false, ""},
		{byName, `{"op":"set","sheet":"Data","cell":"B3","value":50}`, false, "the pivot table on Pivot shows what it was made of before this change until Excel has opened the workbook"},
		{byName, `{"op":"set","sheet":"Data","cell":"D3","value":50}`, false, ""},
		{byCells, `{"op":"delete_sheet","name":"Data"}`, false, "the pivot table on Pivot stays as it is, and can't be refreshed: the sheet it was made of isn't there"},
		{`><cacheSource type="worksheet"><worksheetSource r:id="rId9" xmlns:r="` + ooxRels + `" ref="A1:B3" sheet="Data"/>`, `{"op":"set","sheet":"Data","cell":"B3","value":50}`, false, ""},
	} {
		d.put("p.xlsx", pivoted(t, c.two, c.cache, ""))
		out := d.write("p.xlsx", `[`+c.op+`]`)
		if c.says == "" {
			mustLack(t, c.op, out, "pivot table")
		} else {
			mustContain(t, c.op, out, "\n- "+c.says)
		}
	}
}

// What only a sheet's pivot table had goes with the sheet, and one that a
// slicer filters stays.
func TestSheetWriteDeletesPivots(t *testing.T) {
	const cache = `><cacheSource type="worksheet"><worksheetSource ref="A1:B3" sheet="Data"/>`
	d := newSheetDesk(t)
	see := func(two bool) (book, all string) {
		d.put("p.xlsx", pivoted(t, two, cache, ""))
		mustContain(t, "answer", d.write("p.xlsx", `[{"op":"delete_sheet","name":"Pivot"}]`), "deleted sheet Pivot: what referred to it is #REF! now, 1 formula (More 1)")
		p, err := openOOX(t.Context(), d.file("p.xlsx"))
		if err != nil {
			t.Fatal(err)
		}
		return d.part("p.xlsx", "xl/workbook.xml"), strings.Join(docKeys(p.files), " ") + d.part("p.xlsx", "[Content_Types].xml") + d.part("p.xlsx", "xl/_rels/workbook.xml.rels")
	}
	book, all := see(false)
	mustContain(t, "its only one", book, `<calcPr calcId="1" fullCalcOnLoad="1"/><oleSize ref="A1"/></workbook>`)
	mustLack(t, "its only one", all, "pivotCache", "pivotTables")
	book, all = see(true)
	mustContain(t, "another has it too", book, `<pivotCaches><pivotCache cacheId="1" r:id="rId4"/></pivotCaches>`)
	mustContain(t, "another has it too", all, "xl/pivotCache/c1.xml", "xl/pivotCache/r1.xml", "xl/pivotTables/p2.xml", `PartName="/xl/pivotCache/c1.xml"`)
	mustLack(t, "another has it too", all, "xl/pivotTables/p1.xml")
	was := pivoted(t, false, cache, `<Relationship Id="rId5" Type="http://schemas.microsoft.com/office/2007/relationships/slicerCache" Target="slicerCaches/s1.xml"/>`)
	d.put("p.xlsx", was)
	mustContain(t, "sliced", d.refused("p.xlsx", `[{"op":"delete_sheet","name":"Pivot"}]`), "the sheet Pivot can't be deleted here: a slicer filters what is on it")
	d.write("p.xlsx", `[{"op":"delete_sheet","name":"More"}]`)
}
