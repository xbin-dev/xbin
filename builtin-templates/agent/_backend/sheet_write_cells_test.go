package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// A formula that was copied down a column is often there once, for the first
// of its cells. Whatever is written there, the others keep theirs.
func TestSheetWriteSharedFormulas(t *testing.T) {
	d := newSheetDesk(t)
	shared := func(ref, fx, v string) string {
		if fx == "" {
			return `<c><f t="shared" si="0"/><v>` + v + `</v></c>`
		}
		return `<c><f t="shared" ref="` + ref + `" si="0">` + fx + `</f><v>` + v + `</v></c>`
	}
	d.put("s.xlsx", bookOf(t, []string{rowsXML("2 ~ 5 ~ "+shared("C1:C3", `_xlfn.IFNA(A1*$B$1&amp;"",A$1)`, "10"), "3 ~ 6 ~ "+shared("", "", "15"), "4 ~ 7 ~ "+shared("", "", "20"))}))
	for _, op := range []string{`{"op":"set","cell":"B1","values":[[5,1]]}`, `{"op":"formula","cell":"C1","formula":"=1"}`, `{"op":"clear","range":"C1"}`, `{"op":"merge","range":"B1:C1"}`} {
		d.put("t.xlsx", d.file("s.xlsx"))
		d.write("t.xlsx", `[`+op+`]`)
		mustContain(t, op, d.part("t.xlsx", "xl/worksheets/sheet1.xml"), `<c r="C2" t="str"><f>_xlfn.IFNA(A2*$B$1&amp;&#34;&#34;,A$1)</f><v>15</v></c>`, `<c r="C3" t="str"><f>_xlfn.IFNA(A3*$B$1&amp;&#34;&#34;,A$1)</f><v>20</v></c>`)
	}
	d.write("s.xlsx", `[{"op":"set","cell":"C2","value":1}]`) // (not the first: nothing is taken apart)
	mustContain(t, "shared still", d.part("s.xlsx", "xl/worksheets/sheet1.xml"), `<f t="shared" ref="C1:C3" si="0">`, `<c r="C2"><v>1</v></c>`, `<c r="C3" t="str"><f t="shared" si="0"></f><v>20</v></c>`)
}

// A cell under a merged one is neither written, which nobody would see, nor
// does what is meant for it go into the one that is seen.
func TestSheetWriteMerged(t *testing.T) {
	d := newSheetDesk(t)
	d.write("m.xlsx", `[{"op":"merge","range":"A1:C1"},{"op":"set","cell":"A1","values":[["Report","",""],["x",1,2]]}]`)
	mustContain(t, "title", d.read("m.xlsx"), "| 1 | Report |  |  |", "| 2 | x | 1 | 2 |")
	mustContain(t, "said", d.write("m.xlsx", `[{"op":"set","cell":"A1","values":[["Year","2026",7]]}]`), "set Sheet1!A1:C1; B1, C1 not written: another cell is merged over it")
	mustContain(t, "said", d.refused("m.xlsx", `[{"op":"formula","cell":"B1","formula":"=1"}]`), "B1 isn't seen: A1:C1 is merged over it")
	d.write("m.xlsx", `[{"op":"clear","range":"B1:C2"}]`)
	mustContain(t, "title", d.read("m.xlsx"), "| 1 | Year |", "| 2 | x |")
	mustContain(t, "lost", d.write("m.xlsx", `[{"op":"set","cell":"A3","values":[["a","b","=1+1"]]},{"op":"merge","range":"A3:C3"}]`), "merged A3:C3; what B3, C3 had is gone, since a merged cell has what its first one has")
	// one that another cuts through is part of that then, all of it
	mustContain(t, "union", d.write("m.xlsx", `[{"op":"set","cell":"A4","values":[["x",1,2,3],["y",5,6,7]]},{"op":"merge","range":"C2:C3"},{"op":"merge","range":"D4:D5"},{"op":"set","cell":"B2","values":[[8,9]]}]`),
		"merged A2:C3, since C2:C3 cuts through a merged cell; what A3 had is gone", "merged D4:D5; what D5 had is gone", "B2, C2 not written: another cell is merged over it")
	mustContain(t, "file", d.part("m.xlsx", "xl/worksheets/sheet1.xml"), `<mergeCells count="3"><mergeCell ref="A1:C1"></mergeCell><mergeCell ref="A2:C3"></mergeCell><mergeCell ref="D4:D5"></mergeCell></mergeCells>`)
}

// Texts are what they were given as, whatever they look like, and lists in a
// list are rows.
func TestSheetWriteTextsAsGiven(t *testing.T) {
	d := newSheetDesk(t)
	d.write("t.xlsx", `[{"op":"set","cell":"A1","values":[["Order_x0020_Date","a\u0007b","one\r\ntwo"]]},{"op":"set","cell":"A2","value":[["x",1],["y","=B2+1"]]},{"op":"set","cell":"A5","value":[1,2]}]`)
	mustContain(t, "strings", d.part("t.xlsx", "xl/sharedStrings.xml"), `<t>Order_x005F_x0020_Date</t>`, `<t>a_x0007_b</t>`, `<t>one&#xA;two</t>`)
	mustContain(t, "read", d.read("t.xlsx"), "| 1 | Order_x0020_Date | ab | one two |", "| 2 | x | 1 |", "| 3 | y | 2 |", "| 5 | [1,2] |")
	mustContain(t, "too large", d.refused("t.xlsx", `[{"op":"set","cell":"B9","value":1e308}]`), "B9: 1e+308 is no number Excel can hold")
}

// What is given where: a range for a cell, a sheet that ends.
func TestSheetWriteWhere(t *testing.T) {
	d := newSheetDesk(t)
	mustContain(t, "nothing", d.write("w.xlsx", `[{"op":"set","sheet":"Sheet1","cell":"B2","values":[]},{"op":"set","cell":"B3","values":[[],[]]}]`), "set Sheet1!B2: there was nothing to write", "set Sheet1!B3: there was nothing to write")
	mustContain(t, "range", d.write("w.xlsx", `[{"op":"set","range":"B2:C3","values":[[1,2],[3,4]]}]`), "set Sheet1!B2:C3")
	for ops, why := range map[string]string{
		`[{"op":"set","cell":"A1"}]`:                                        "set needs values",
		`[{"op":"set","cell":"XFD1","values":[[1,2]]}]`:                     "a sheet ends at XFD1048576",
		`[{"op":"formula","cell":"A1:A9","formula":"=B1"}]`:                 "formula is for one cell",
		`[{"op":"formula","cell":"A1","formula":"="}]`:                      "formula needs cell and formula",
		`[{"op":"clear","range":"A1:Z99999"}]`:                              "at most 200000 cells per call",
		`[{"op":"style","range":"A1:XFD1048576","bold":true}]`:              "A1:XFD1048576 has too many cells for one op: at most 300",
		`[{"op":"merge","range":"B2"}]`:                                     "B2 is one cell: merge needs several",
		`[{"op":"filter","range":"A1"}]`:                                    "filter needs the cells that it is for",
		`[{"op":"width","cols":"A"}]`:                                       "width needs width",
		`[{"op":"height","rows":"1"}]`:                                      "height needs height",
		`[{"op":"set","cell":"A1","value":1},{"op":"explode","sheet":"X"}]`: "op 2 (explode): unknown op",
	} {
		mustContain(t, ops, d.refused("w.xlsx", ops), why)
	}
	mustContain(t, "nothing of them is there", d.read("w.xlsx"), "1 sheet(s): Sheet1\n", "(used A1:C3, 3 rows")
	d.write("w.xlsx", `[{"op":"freeze","cell":"B2"}]`)
	mustContain(t, "frozen", d.part("w.xlsx", "xl/worksheets/sheet1.xml"), "<pane ")
	mustContain(t, "not any more", d.write("w.xlsx", `[{"op":"freeze","cell":"A1"}]`), "nothing is frozen on Sheet1")
	mustLack(t, "not any more", d.part("w.xlsx", "xl/worksheets/sheet1.xml"), "<pane")
	// spaces and signs before a formula, and what only looks like one
	_, res := sheetWritten(t, nil, `[{"op":"set","cell":"A1","values":[["= 1+1 ","==2+2","=","===",3]]},{"op":"formula","cell":"F1","formula":" = SUM(A1:B1)\n"}]`)
	if got := strings.Join(res.Results, " "); got != "Sheet1!A1 → 2 Sheet1!B1 → 4 Sheet1!F1 → 6" {
		t.Error(got)
	}
	// what a text can't be: too long, a list
	long, _ := json.Marshal(strings.Repeat("ż", 33_000))
	out, res := sheetWritten(t, nil, `[{"op":"set","cell":"A1","values":[[`+string(long)+`,[1,"b"],true]]}]`)
	mustContain(t, "said", res.Done[0], "A1 cut: a cell holds 32,767 characters")
	s, err := readXlsx(context.Background(), out, "", "B1:C1")
	if err != nil || !strings.Contains(s, `| 1 | [1,"b"] | TRUE |`) {
		t.Errorf("%v %s", err, s)
	}
}

// A cell with a picture, or with an error that has its reason in another
// part, has neither any more once something else is written there.
func TestSheetWriteOverRichValue(t *testing.T) {
	data := bookOf(t, []string{`<sheetData><row r="1"><c r="A1" t="e" vm="1"><f>NOSUCH(1)</f><v>#VALUE!</v></c><c r="B1" t="e" vm="2"><v>#VALUE!</v></c><c r="C1" cm="1"><f t="array" ref="C1">1+1</f><v>2</v></c><c r="D1" t="e" vm="3"><v>#VALUE!</v></c></row></sheetData>`})
	out, _ := sheetWritten(t, data, `[{"op":"set","sheet":"Sheet1","cell":"A1","values":[[5,6,"=1+2"]]}]`)
	part := bookPart(t, out, "xl/worksheets/sheet1.xml")
	mustContain(t, "cells", part, `<c r="A1"><v>5</v></c><c r="B1"><v>6</v></c><c r="C1"><f>1+2</f><v>3</v></c><c r="D1" t="e" vm="3"><v>#VALUE!</v></c>`)
}

// A sheet in UTF-16, which excelize doesn't read, can be changed too.
func TestSheetWriteOtherWriting(t *testing.T) {
	d := newSheetDesk(t)
	sheet := `<?xml version="1.0" encoding="UTF-16"?><worksheet xmlns="` + ooxMain + `"><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>żółć</t></is></c><c r="B1"><v>5</v></c></row></sheetData></worksheet>`
	d.put("u.xlsx", bookOf(t, []string{""}, [2]string{"xl/worksheets/sheet1.xml", "\xFF\xFE" + string(utf16le(sheet))}))
	mustContain(t, "answer", d.write("u.xlsx", `[{"op":"set","cell":"C1","value":"=B1*2"}]`), "C1 → 10")
	mustContain(t, "read", d.read("u.xlsx"), "| 1 | żółć | 5 | 10 |")
}
