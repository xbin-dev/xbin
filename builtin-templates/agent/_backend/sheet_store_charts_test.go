package main

import (
	"context"
	"strings"
	"testing"
)

// What a chart keeps of its cells is what they are: a phone draws that.
func TestChartKeepsItsCells(t *testing.T) {
	d := newSheetDesk(t)
	d.write("c.xlsx", `[{"op":"set","sheet":"Raw data","cell":"A1","values":[["Month","Sales","Costs"],["Jan",10,"=B2*2"],["Feb",20,"=B3*2"],["Mar",null,"=XIRR(B2:B3,A2:A3)"]]},{"op":"style","range":"B2:B4","numFmt":"0.0 zł"},
		{"op":"add_sheet","name":"View"},{"op":"chart","type":"line","categories":"Raw data!A2:A4","series":[{"name":"Sales","values":"Raw data!B2:B4"},{"name":"What it cost","values":"'Raw data'!C2:C4"}]},{"op":"chart","cell":"H20","type":"col","categories":"'Raw data'!B1:C1","series":[{"values":"'Raw data'!B2:C2"},{"values":"'Raw data'!B1:C1"}]}]`)
	one, two := d.part("c.xlsx", "xl/charts/chart1.xml"), d.part("c.xlsx", "xl/charts/chart2.xml")
	mustContain(t, "values", one, `!$B$2:$B$4</f><numCache><formatCode>0.0 "zł"</formatCode><ptCount val="3"/><pt idx="0"><v>10</v></pt><pt idx="1"><v>20</v></pt></numCache>`,
		`!$A$2:$A$4</f><strCache><ptCount val="3"/><pt idx="0"><v>Jan</v></pt><pt idx="1"><v>Feb</v></pt><pt idx="2"><v>Mar</v></pt></strCache>`,
		`!$C$2:$C$4</f><numCache><formatCode>General</formatCode><ptCount val="3"/><pt idx="0"><v>20</v></pt><pt idx="1"><v>40</v></pt></numCache>`)
	mustContain(t, "names", one, `<tx><strRef><f>&#39;Raw data&#39;!$B$1:$B$1</f><strCache><ptCount val="1"/><pt idx="0"><v>Sales</v></pt></strCache></strRef></tx>`, `<tx><v>What it cost</v></tx>`)
	mustContain(t, "a series in a row", two, `<tx><strRef><f>&#39;Raw data&#39;!$A$2:$A$2</f><strCache><ptCount val="1"/><pt idx="0"><v>Jan</v></pt>`, `!$B$2:$C$2</f><numCache>`)
	// a change of a cell, a formula and a sheet's name
	d.write("c.xlsx", `[{"op":"set","sheet":"Raw data","cell":"B3","value":30},{"op":"set","cell":"A4","value":"Apr & May"},{"op":"rename_sheet","from":"Raw data","to":"Data"}]`)
	mustContain(t, "changed", d.part("c.xlsx", "xl/charts/chart1.xml"), `!$B$2:$B$4</f><numCache><formatCode>0.0 "zł"</formatCode><ptCount val="3"/><pt idx="0"><v>10</v></pt><pt idx="1"><v>30</v></pt></numCache>`,
		`<f>Data!$C$2:$C$4</f>`, `<pt idx="1"><v>60</v></pt>`, `<v>Apr &amp; May</v>`)
	was := d.part("c.xlsx", "xl/charts/chart1.xml")
	d.write("c.xlsx", `[{"op":"set","sheet":"View","cell":"A1","value":1}]`)
	if d.part("c.xlsx", "xl/charts/chart1.xml") != was {
		t.Error("a chart that the change doesn't reach is another")
	}
	// a formula that has no result any more has no point
	d.write("c.xlsx", `[{"op":"formula","sheet":"Data","cell":"C2","formula":"=XIRR(B2:B3,A2:A3)"}]`)
	mustContain(t, "unknown", d.part("c.xlsx", "xl/charts/chart1.xml"), `!$C$2:$C$4</f><numCache><formatCode>General</formatCode><ptCount val="3"/><pt idx="1"><v>60</v></pt></numCache>`)
	d.write("c.xlsx", `[{"op":"delete_sheet","name":"Data"}]`)
	mustContain(t, "its sheet is gone", d.part("c.xlsx", "xl/charts/chart1.xml"), `<f>#REF!</f><numCache><formatCode>0.0 "zł"</formatCode><ptCount val="0"/></numCache>`, `<f>#REF!</f><strCache><ptCount val="0"/></strCache>`)
}

// Another program's chart: only what is another now changes, and what isn't
// known stays, unless the change may have reached it.
func TestChartKept(t *testing.T) {
	b, _, err := openWhole(context.Background(), bookOf(t, []string{`<cols><col min="4" max="4" hidden="1"/></cols><sheetData><row r="1"><c r="A1"><v>1.5</v></c><c r="B1" t="inlineStr"><is><t>x</t></is></c><c r="D1"><v>9</v></c></row><row r="2" hidden="1"><c r="A2"><v>2</v></c></row><row r="3"><c r="A3" t="e"><v>#N/A</v></c><c r="B3"><v>4</v></c></row></sheetData>`}))
	if err != nil {
		t.Fatal(err)
	}
	const points = `<c:ptCount val="2"/><c:pt idx="0"><c:v>1.5</c:v></c:pt>`
	k := &chartEyes{b: b, ctx: context.Background(), left: chartMostWork}
	for in, want := range map[string]string{
		`<c:val><c:numRef><c:f>Sheet1!$A$1:$B$1</c:f><c:numCache><c:formatCode>0%</c:formatCode><c:ptCount val="2"/><c:pt idx="0" formatCode="x"><c:v>1.5000000000000002</c:v></c:pt></c:numCache></c:numRef></c:val>`: "",
		`<c:val><c:numRef><c:f>Sheet1!$A$1:$B$1</c:f><c:numCache><c:formatCode>0%</c:formatCode><c:ptCount val="2"/><c:pt idx="0" formatCode="&lt;0"><c:v>7</c:v></c:pt></c:numCache><c:extLst/></c:numRef></c:val>`:   `<c:val><c:numRef><c:f>Sheet1!$A$1:$B$1</c:f><c:numCache><c:formatCode>0%</c:formatCode><c:ptCount val="2"/><c:pt idx="0" formatCode="&lt;0"><c:v>1.5</c:v></c:pt></c:numCache><c:extLst/></c:numRef></c:val>`,
		`<numRef><f>(Sheet1!$A$3,Sheet1!$B$3)</f></numRef>`: `<numRef><f>(Sheet1!$A$3,Sheet1!$B$3)</f><numCache><formatCode>General</formatCode><ptCount val="2"/><pt idx="0"><v>#N/A</v></pt><pt idx="1"><v>4</v></pt></numCache></numRef>`,
		// a row or a column is hidden: drawn or not, as the chart says, and kept as it was made
		`<c:numRef><c:f>Sheet1!$A$1:$A$2</c:f></c:numRef>`:                                                                      `<c:numRef><c:f>Sheet1!$A$1:$A$2</c:f><c:numCache><c:formatCode>General</c:formatCode>` + points + `<c:pt idx="1"><c:v>2</c:v></c:pt></c:numCache></c:numRef>`,
		`<c:numRef><c:f>Sheet1!$A$1:$B$3</c:f></c:numRef><c:plotVisOnly/>`:                                                      `<c:numRef><c:f>Sheet1!$A$1:$B$3</c:f><c:numCache><c:formatCode>General</c:formatCode><c:ptCount val="4"/><c:pt idx="0"><c:v>1.5</c:v></c:pt><c:pt idx="2"><c:v>#N/A</c:v></c:pt><c:pt idx="3"><c:v>4</c:v></c:pt></c:numCache></c:numRef><c:plotVisOnly/>`,
		`<c:numRef><c:f>Sheet1!$C$1:$E$1</c:f></c:numRef><c:plotVisOnly val="1"/>`:                                              `<c:numRef><c:f>Sheet1!$C$1:$E$1</c:f><c:numCache><c:formatCode>General</c:formatCode><c:ptCount val="2"/></c:numCache></c:numRef><c:plotVisOnly val="1"/>`,
		`<c:numRef><c:f>Sheet1!$A$1:$A$2</c:f><c:numCache><c:ptCount val="2"/></c:numCache></c:numRef><c:plotVisOnly val="1"/>`: `<c:numRef><c:f>Sheet1!$A$1:$A$2</c:f><c:numCache><c:formatCode>General</c:formatCode>` + points + `<c:pt idx="1"><c:v>2</c:v></c:pt></c:numCache></c:numRef><c:plotVisOnly val="1"/>`,
		`<c:tx><c:strRef><c:f>Sheet1!$D$1</c:f></c:strRef></c:tx><c:plotVisOnly val="1"/>`:                                      `<c:tx><c:strRef><c:f>Sheet1!$D$1</c:f><c:strCache><c:ptCount val="1"/><c:pt idx="0"><c:v>9</c:v></c:pt></c:strCache></c:strRef></c:tx><c:plotVisOnly val="1"/>`,
		// others are kept than it names, or it isn't known which those are
		`<c:numRef><c:f>Sheet1!$A$1:$B$1</c:f><c:numCache><c:ptCount val="1"/></c:numCache></c:numRef>`:                                                    "",
		`<c:numRef><c:f>[1]Sheet1!$A$1</c:f></c:numRef><c:strRef><c:f>Book!Name</c:f></c:strRef>`:                                                          "",
		`<c:tx><c:strRef><c:f>Budget!Name</c:f></c:strRef></c:tx><c:numRef><c:f>Gone!A1</c:f></c:numRef>`:                                                  "",
		`<c:numRef><c:f>(Sheet1!$A$1,Sheet1!Name)</c:f></c:numRef><c:numRef><c:f/></c:numRef>`:                                                             "",
		`<tx><strRef><f></f></strRef></tx><val/>`:                                                                                                          `<val/>`,
		`<title><tx><rich/></tx></title><strRef><f>Sheet1!B1</f></strRef>`:                                                                                 `<title><tx><rich/></tx></title><strRef><f>Sheet1!B1</f><strCache><ptCount val="1"/><pt idx="0"><v>x</v></pt></strCache></strRef>`,
		`<c:chartSpace><c15:datalabelsRange><c15:f>Sheet1!$B$1</c15:f><c15:dlblRangeCache><c:ptCount val="1"/></c15:dlblRangeCache></c15:datalabelsRange>`: `<c:chartSpace><c15:datalabelsRange><c15:f>Sheet1!$B$1</c15:f><c15:dlblRangeCache><c:ptCount val="1"/><c:pt idx="0"><c:v>x</c:v></c:pt></c15:dlblRangeCache></c15:datalabelsRange>`,
		`<c:numRef><c:f>Sheet1!$A$1`: "",
	} {
		if want == "" {
			want = in
		}
		if got := string(k.chart([]byte(in))); got != want {
			t.Errorf("%s\n got %s\nwant %s", in, got, want)
		}
	}
	k.left = 5
	if k.cells("Sheet1!$A$1:$B$3") != nil {
		t.Error("the work has no bound")
	}
	if s := b.looks.code(0); s != "General" || strings.Contains(s, " ") {
		t.Error(s)
	}
}

// A chart whose cells a name stands for, counted or not, one of labels in two
// levels, and a text box that shows a cell.
func TestChartOfNames(t *testing.T) {
	const old = `<c:numCache><c:formatCode>0</c:formatCode><c:ptCount val="2"/><c:pt idx="0"><c:v>1</c:v></c:pt><c:pt idx="1"><c:v>2</c:v></c:pt></c:numCache>`
	ref := func(name string) string { return `<c:numRef><c:f>` + name + `</c:f>` + old + `</c:numRef>` }
	const levels = `<c:multiLvlStrRef><c:f>Sheet1!$C$1:$D$2</c:f><c:multiLvlStrCache><c:ptCount val="2"/><c:lvl><c:pt idx="0"><c:v>Q1</c:v></c:pt></c:lvl></c:multiLvlStrCache></c:multiLvlStrRef>`
	box := func(on, says string) string {
		return `<xdr:sp macro="" textlink="` + on + `"><xdr:txBody><a:p><a:fld id="{1}" type="TxLink"><a:rPr/><a:t>` + says + `</a:t></a:fld></a:p></xdr:txBody></xdr:sp>`
	}
	d := newSheetDesk(t)
	d.put("n.xlsx", bookOf(t, []string{rowsXML("1 ~ x ~ a ~ Q1 ~ =SUM(A:A)|3", "2")},
		[2]string{"xl/workbook.xml", `<workbook xmlns="` + ooxMain + `" xmlns:r="` + ooxRels + `"><sheets><sheet name="Sheet1" sheetId="1" r:id="rId1"/></sheets><definedNames><definedName name="Grows">OFFSET(Sheet1!$A$1,0,0,COUNT(Sheet1!$A:$A),1)</definedName><definedName name="Fixed">Sheet1!$A$1:$A$2</definedName><definedName name="Now">OFFSET(Sheet1!$A$1,0,0,INFO("numfile"),1)</definedName></definedNames></workbook>`},
		[2]string{"xl/charts/chart1.xml", `<c:chartSpace xmlns:c="c">` + ref("[0]!Grows") + ref("Sheet1!Fixed") + ref("Sheet1!Now") + ref("[1]Sheet1!$A$1:$A$2") + levels + `</c:chartSpace>`},
		[2]string{"xl/drawings/drawing1.xml", `<xdr:wsDr xmlns:xdr="d" xmlns:a="a">` + box("Sheet1!$E$1", "3") + box("", "3") + box("Sheet1!$B$1", " x ") + `</xdr:wsDr>`}))
	d.write("n.xlsx", `[{"op":"set","cell":"F9","value":1}]`)
	one := func(v string) string {
		return `<c:pt idx="0"><c:v>1</c:v></c:pt><c:pt idx="1"><c:v>` + v + `</c:v></c:pt>`
	}
	mustContain(t, "not reached", d.part("n.xlsx", "xl/charts/chart1.xml"), ref("[0]!Grows")+ref("Sheet1!Fixed")+`<c:numRef><c:f>Sheet1!Now</c:f></c:numRef>`+ref("[1]Sheet1!$A$1:$A$2")+levels)
	d.write("n.xlsx", `[{"op":"set","cell":"A2","values":[[5],[7]]},{"op":"set","cell":"C1","value":"b"}]`)
	mustContain(t, "reached", d.part("n.xlsx", "xl/charts/chart1.xml"), `<c:ptCount val="3"/>`+one("5")+`<c:pt idx="2"><c:v>7</c:v></c:pt>`, `Sheet1!Fixed</c:f><c:numCache><c:formatCode>0</c:formatCode><c:ptCount val="2"/>`+one("5")+`</c:numCache>`,
		ref("[1]Sheet1!$A$1:$A$2")+`<c:multiLvlStrRef><c:f>Sheet1!$C$1:$D$2</c:f></c:multiLvlStrRef>`)
	mustContain(t, "text box", d.part("n.xlsx", "xl/drawings/drawing1.xml"), box("Sheet1!$E$1", "13"), box("", "3"), box("Sheet1!$B$1", " x "))
	d.write("n.xlsx", `[{"op":"set","cell":"E1","value":"=XIRR(A1:A2,A1:A2)"}]`)
	mustContain(t, "not known", d.part("n.xlsx", "xl/drawings/drawing1.xml"), box("Sheet1!$E$1", ""))
}
