package main

import (
	"regexp"
	"strings"
	"testing"
)

// The cells of a chart are named as people name them, and are in the chart as
// it has to have them.
func TestSheetWriteChartCells(t *testing.T) {
	d := newSheetDesk(t)
	d.write("c.xlsx", `[{"op":"set","sheet":"It's 1","cell":"A1","values":[["Month","Q1","Net"],["Jan",1,4],["Feb",2,5],["Mar",3,"=B4*2"]]},{"op":"set","sheet":"B","cell":"A1","values":[["x",7,8]]}]`)
	made := regexp.MustCompile(`<(tx|cat|xVal|val|yVal)>(?:<\w+Ref>)?<(?:f|v)>(.*?)</`)
	for op, want := range map[string]string{
		`"categories":"A2:A4","series":[{"name":"Q1","values":"B2:B4"}]`:                          "tx $B$1:$B$1, cat $A$2:$A$4, val $B$2:$B$4",
		`"categories":"='It''s 1'!$A$2:$A$4","series":[{"values":"='It''s 1'!$B$2:$B$4"}]`:        "tx $B$1:$B$1, cat $A$2:$A$4, val $B$2:$B$4",
		`"categories":"A:A","series":[{"values":"B:B"}]`:                                          "tx $B$1:$B$1, cat $A$2:$A$4, val $B$2:$B$4",
		`"categories":"$A2:A","series":[{"values":"c2:c"}]`:                                       "tx $C$1:$C$1, cat $A$2:$A$4, val $C$2:$C$4",
		`"categories":"A1:A4","series":[{"values":"B1:B4"}]`:                                      "tx $B$1:$B$1, cat $A$2:$A$4, val $B$2:$B$4",
		`"categories":"A1:A4","series":[{"values":"B1:C4"}]`:                                      "tx $B$1:$B$1, cat $A$2:$A$4, val $B$2:$B$4, tx $C$1:$C$1, cat $A$2:$A$4, val $C$2:$C$4",
		`"categories":"B1:C1","series":[{"values":"A2:C2"}]`:                                      "tx $A$2:$A$2, cat $B$1:$C$1, val $B$2:$C$2",
		`"series":[{"values":"B2:B3,B4"},{"name":"Rest","values":"('It''s 1'!C2,'It''s 1'!C4)"}]`: "val ($B$2:$B$3,$B$4:$B$4), tx Rest, val ($C$2:$C$2,$C$4:$C$4)",
		`"series":[{"name":"Q3","values":"B2:B4"},{"name":"Wow! B1","values":"B2:B4"}]`:           "tx Q3, val $B$2:$B$4, tx Wow! B1, val $B$2:$B$4", // (not the cell Q3, nor a sheet)
		`"series":[{"name":"B1","values":"C2:C4"},{"name":"='It''s 1'!A1","values":"C2:C4"}]`:     "tx $B$1:$B$1, val $C$2:$C$4, tx $A$1:$A$1, val $C$2:$C$4",
		`"type":"scatter","categories":"B2:B4","series":[{"values":"C2:C4"}]`:                     "tx $C$1:$C$1, xVal $B$2:$B$4, yVal $C$2:$C$4",
	} {
		d.put("t.xlsx", d.file("c.xlsx"))
		d.write("t.xlsx", `[{"op":"chart","sheet":"It's 1",`+op+`}]`)
		chart := d.part("t.xlsx", "xl/charts/chart1.xml")
		var got []string
		for _, m := range made.FindAllStringSubmatch(chart, -1) {
			got = append(got, m[1]+" "+strings.ReplaceAll(xmlPlain([]byte(m[2])), "'It''s 1'!", ""))
		}
		if s := strings.Join(got, ", "); s != want {
			t.Errorf("%s: %s, want %s", op, s, want)
		}
		if strings.Contains(op, "scatter") { // where a point is across is a number, and it has a colour
			mustContain(t, op, chart, `<xVal><numRef>`, `<pt idx="2"><v>3</v></pt></numCache></numRef></xVal>`, `<marker><symbol val="circle"></symbol><size val="6"></size><spPr><a:solidFill>`)
		}
	}
	for op, why := range map[string]string{
		`"series":[{"values":"Nope!B2:B4"}]`:                      `there is no sheet "Nope" (sheets: It's 1, B)`,
		`"series":[{"values":"Total"}]`:                           `a chart can't be made of "Total": write the cells like B2:B9`,
		`"series":[{"name":"x"}]`:                                 "series 1 needs values",
		`"series":[{"values":"A1:ZZ900"}]`:                        "that is 702 series",
		`"categories":"the months","series":[{"values":"B2:B4"}]`: `a chart can't be made of "the months"`,
	} {
		mustContain(t, op, d.refused("c.xlsx", `[{"op":"chart",`+op+`}]`), why)
	}
	// a name of the workbook, and a block too wide for one chart
	data := bookOf(t, []string{rowsXML("1 ~ 2", "3 ~ 4")}, [2]string{"xl/workbook.xml", `<workbook xmlns="` + ooxMain + `" xmlns:r="` + ooxRels + `"><sheets><sheet name="S" sheetId="1" r:id="rId1"/></sheets><definedNames><definedName name="Sales">S!$A$1:$A$2</definedName><definedName name="Own" localSheetId="0">S!$B$1:$B$2</definedName></definedNames></workbook>`})
	out, _ := sheetWritten(t, data, `[{"op":"chart","series":[{"values":"=sales"},{"values":"S!Own"}]}]`)
	mustContain(t, "a sheet's own", bookPart(t, out, "xl/charts/chart1.xml"), `<pt idx="0"><v>2</v></pt><pt idx="1"><v>4</v></pt></numCache>`)
	mustContain(t, "a name", bookPart(t, out, "xl/charts/chart1.xml"), `<f>[0]!Sales</f><numCache><formatCode>General</formatCode><ptCount val="2"/><pt idx="0"><v>1</v></pt><pt idx="1"><v>3</v></pt></numCache>`)
	_, res := sheetWritten(t, nil, `[{"op":"chart","series":[{"values":"A1:CV200"}]}]`)
	mustContain(t, "wide", res.Done[0], "with the first 64 of its 100 series")
}
