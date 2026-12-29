package main

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// sheetDesk is a conversation whose agent reads and writes workbooks, with
// its own tools: each call goes to a process of its own, as in a tile.
type sheetDesk struct {
	t   *testing.T
	ag  *Agent
	run *Run
}

func newSheetDesk(t *testing.T) *sheetDesk {
	t.Helper()
	ag, _ := accessFixture(t)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, false)
	run, err := ag.db.getRun(id)
	if err != nil {
		t.Fatal(err)
	}
	return &sheetDesk{t, ag, run}
}

func (d *sheetDesk) call(tool string, args map[string]any) (string, error) {
	d.t.Helper()
	return d.ag.runDocTool(context.Background(), d.run, Config{}, tool, args)
}

func (d *sheetDesk) put(name string, data []byte) {
	d.t.Helper()
	if _, _, _, err := d.ag.putFileData(context.Background(), d.run.ID, name, data, mimeXlsx, nil); err != nil {
		d.t.Fatal(err)
	}
}

// write is sheet_write's answer; ops as a model writes them.
func (d *sheetDesk) write(name, ops string) string {
	d.t.Helper()
	out, err := d.call("sheet_write", decodeArgs(`{"path":"`+name+`","ops":`+ops+`}`))
	if err != nil {
		d.t.Fatalf("%s: %v", ops, err)
	}
	return out
}

func (d *sheetDesk) refused(name, ops string) string {
	d.t.Helper()
	out, err := d.call("sheet_write", decodeArgs(`{"path":"`+name+`","ops":`+ops+`}`))
	if err == nil {
		d.t.Fatalf("%s was written: %s", ops, out)
	}
	return err.Error()
}

func (d *sheetDesk) read(name string) string {
	d.t.Helper()
	out, err := d.call("doc_read", map[string]any{"path": name})
	if err != nil {
		d.t.Fatal(err)
	}
	return out
}

// file is the workbook as it is stored now.
func (d *sheetDesk) file(name string) []byte {
	d.t.Helper()
	f, err := d.ag.db.replFile(d.run.ID, name)
	if err != nil {
		d.t.Fatal(err)
	}
	b, err := d.ag.fileBytes(context.Background(), f)
	if err != nil {
		d.t.Fatal(err)
	}
	return b
}

// part is the text of one of its parts.
func (d *sheetDesk) part(name, part string) string {
	d.t.Helper()
	return bookPart(d.t, d.file(name), part)
}

func bookPart(t *testing.T, data []byte, part string) string {
	t.Helper()
	p, err := openOOX(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	b, err := p.read(part)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func mustLack(t *testing.T, what, got string, words ...string) {
	t.Helper()
	for _, w := range words {
		if strings.Contains(got, w) {
			t.Fatalf("%s: %q is in:\n%s", what, w, got)
		}
	}
}

// opsOf are ops for writeSheet itself, in this process.
func opsOf(t *testing.T, s string) (ops []sheetOp) {
	t.Helper()
	if err := json.Unmarshal([]byte(s), &ops); err != nil {
		t.Fatal(err)
	}
	return ops
}

func sheetWritten(t *testing.T, data []byte, ops string) ([]byte, sheetResult) {
	t.Helper()
	out, res, err := writeSheet(context.Background(), data, opsOf(t, ops))
	if err != nil {
		t.Fatalf("%s: %v", ops, err)
	}
	return out, res
}

// rowsXML are cells as Excel stores them: "A1" 5, "A2" =f (with a result after |), "A3" a text.
func rowsXML(rows ...string) string {
	var out strings.Builder
	out.WriteString("<sheetData>")
	for i, r := range rows {
		fmt.Fprintf(&out, `<row r="%d">`, i+1)
		for c, x := range strings.Split(r, " ~ ") {
			at := cellName(c+1, i+1)
			fx, v, _ := strings.Cut(x, "|")
			switch {
			case x == "":
			case strings.HasPrefix(x, "<"):
				out.WriteString(strings.Replace(x, "<c", `<c r="`+at+`"`, 1))
			case strings.HasPrefix(x, "="):
				if v != "" {
					v = "<v>" + v + "</v>"
				}
				out.WriteString(`<c r="` + at + `"><f>` + xmlTextMarks.Replace(fx[1:]) + `</f>` + v + `</c>`)
			case isNumber(x):
				out.WriteString(`<c r="` + at + `"><v>` + x + `</v></c>`)
			default:
				out.WriteString(`<c r="` + at + `" t="inlineStr"><is><t>` + x + `</t></is></c>`)
			}
		}
		out.WriteString("</row>")
	}
	return out.String() + "</sheetData>"
}

// resultsIn are the results a file has for the cells of a sheet, "-" where none.
func resultsIn(t *testing.T, data []byte, sheet int, cells ...string) string {
	t.Helper()
	part := bookPart(t, data, fmt.Sprintf("xl/worksheets/sheet%d.xml", sheet))
	var out []string
	for _, c := range cells {
		_, own, ok := strings.Cut(part, `<c r="`+c+`"`)
		own, _, _ = strings.Cut(own, "</c>")
		_, v, has := strings.Cut(own, "<v>")
		v, _, _ = strings.Cut(v, "</v>")
		if !ok || !has {
			v = "-"
		}
		out = append(out, v)
	}
	return strings.Join(out, " ")
}

// What stood in a cell is never told, nor kept, as the result of the formula
// that was written over it.
func TestSheetWriteOverAValue(t *testing.T) {
	d := newSheetDesk(t)
	d.write("s.xlsx", `[{"op":"set","sheet":"S","cell":"A1","values":[["",""],["Rent",1200],["Food",800],["Total",2000],["Net","=LET(x,B4,x*2)"]]}]`)
	for fx, is := range map[string]string{
		"SUMM(B2:B3)":                     "wrong, see above",
		"SUM(B2;B3)":                      "wrong, see above",
		"SUM(FILTER(B2:B3,B2:B3>1000))":   "not calculated here",
		"LET(net,B2,net*1.08)":            "not calculated here",
		`IF(B2>1000,XIRR(B2:B3,B2:B3),0)`: "not calculated here",
	} {
		d.write("s.xlsx", `[{"op":"set","sheet":"S","cell":"B4","value":2000}]`)
		b, _ := json.Marshal(fx)
		for _, op := range []string{`{"op":"set","cell":"B4","values":[["=` + string(b[1:]) + `]]}`, `{"op":"formula","cell":"B4","formula":` + string(b) + `}`} {
			out := d.write("s.xlsx", `[`+op+`]`)
			mustContain(t, fx, out, "S!B4 → "+is)
			mustLack(t, fx, out, "→ 2000")
			part := d.part("s.xlsx", "xl/worksheets/sheet1.xml")
			mustLack(t, fx, part, "<v>2000</v>")
			mustLack(t, fx, d.read("s.xlsx"), "2000", "may be out of date")
		}
	}
	mustContain(t, "a right one", d.write("s.xlsx", `[{"op":"set","cell":"B4","value":"=SUM(B2:B3)*1.1"}]`), "S!B4 → 2200")
}

// A value of "" clears a cell, as null does; its look stays.
func TestSheetWriteEmpty(t *testing.T) {
	d := newSheetDesk(t)
	d.write("e.xlsx", `[{"op":"set","cell":"A1","values":[["x","","y"],["","=1+1",3]]},{"op":"style","range":"B2:C2","bold":true}]`)
	mustContain(t, "count", d.write("e.xlsx", `[{"op":"set","cell":"E1","values":[["=COUNTA(A1:C1)","=ISBLANK(B1)"]]}]`), "E1 → 2", "F1 → TRUE")
	d.write("e.xlsx", `[{"op":"set","cell":"B2","value":""},{"op":"set","cell":"C2","value":null}]`)
	part := d.part("e.xlsx", "xl/worksheets/sheet1.xml")
	if !regexp.MustCompile(`<c r="B2" s="[1-9]"></c><c r="C2" s="[1-9]"></c>`).MatchString(part) {
		t.Fatal(part)
	}
}

// A whole number with more digits than Excel keeps is a text, with all of
// them, and the answer says so.
func TestSheetWriteLongNumbers(t *testing.T) {
	d := newSheetDesk(t)
	out := d.write("n.xlsx", `[{"op":"set","sheet":"N","cell":"A1","values":[[4111111111111111,1234567890123456789,-12345678901234567],[123456789012345,1234567890123450,1000000000000000000],[0.12345678901234567,1.5e300,12]]},{"op":"set","cell":"A5","value":9007199254740993}]`)
	mustContain(t, "answer", out, "set N!A1:C3; A1, B1, C1 stored as text, since Excel keeps 15 digits of a number", "set N!A5:A5; A5 stored as text")
	mustContain(t, "read", d.read("n.xlsx"), "| 1 | 4111111111111111 | 1234567890123456789 | -12345678901234567 |", "| 5 | 9007199254740993 |")
	part := d.part("n.xlsx", "xl/worksheets/sheet1.xml")
	mustContain(t, "numbers", part, `<c r="A1" t="s">`, `<c r="A2"><v>123456789012345</v>`, `<c r="B2"><v>1234567890123450</v>`, `<c r="C2"><v>1000000000000000000</v>`, `<c r="A3"><v>0.123456789012345</v>`, `<c r="C3"><v>12</v>`)
}

// A new workbook has the sheets that were asked for and no empty one before
// them.
func TestSheetWriteFirstSheet(t *testing.T) {
	d := newSheetDesk(t)
	for i, c := range []struct{ ops, sheets string }{
		{`[{"op":"add_sheet","name":"Plan"},{"op":"set","cell":"A1","value":1}]`, "Plan"},
		{`[{"op":"add_sheet","name":"Plan"},{"op":"add_sheet","name":"Data"},{"op":"set","sheet":"Data","cell":"A1","value":1}]`, "Plan, Data"},
		{`[{"op":"style","range":"A1:B1","bold":true},{"op":"set","sheet":"Budget","cell":"A1","value":1}]`, "Budget"},
		{`[{"op":"clear","range":"A1:B9"},{"op":"width","cols":"A","width":20},{"op":"add_sheet","name":"Budget"}]`, "Budget"},
		{`[{"op":"set","cell":"A1","value":1},{"op":"add_sheet","name":"Plan"}]`, "Sheet1, Plan"},
		{`[{"op":"set","sheet":"Sheet1","cell":"A1","value":null},{"op":"add_sheet","name":"Plan"}]`, "Sheet1, Plan"},
		{`[{"op":"rename_sheet","from":"Sheet1","to":"One"},{"op":"add_sheet","name":"Two"}]`, "One, Two"},
		// Sheet1 is thought to be there still, as in every new workbook
		{`[{"op":"add_sheet","name":"Data"},{"op":"set","cell":"A1","value":1},{"op":"add_sheet","name":"Sum"},{"op":"delete_sheet","name":"Sheet1"},{"op":"set","sheet":"Sum","cell":"A1","value":1}]`, "Data, Sum"},
		{`[{"op":"set","sheet":"Data","cell":"A1","value":1},{"op":"rename_sheet","from":"sheet1","to":"Inputs"},{"op":"set","sheet":"Inputs","cell":"A1","value":1}]`, "Data, Inputs"},
	} {
		name := fmt.Sprintf("f%d.xlsx", i)
		d.write(name, c.ops)
		mustContain(t, c.ops, d.read(name), fmt.Sprintf("sheet(s): %s\n", c.sheets))
	}
	if s := d.write("f0.xlsx", `[{"op":"add_sheet","name":"plan"},{"op":"set","cell":"B1","value":2}]`); !strings.Contains(s, "sheet Plan is there already") {
		t.Fatal(s)
	}
	mustContain(t, "again", d.read("f0.xlsx"), "sheet(s): Plan\n", "| 1 | 1 | 2 |")
}

// The answer names a hundred results, those written last among them, and says
// how many others there are.
func TestSheetWriteResultsListed(t *testing.T) {
	d := newSheetDesk(t)
	var rows []string
	for i := 2; i <= 151; i++ {
		rows = append(rows, fmt.Sprintf(`[%d,"=A%d*2"]`, i, i))
	}
	out := d.write("l.xlsx", `[{"op":"set","sheet":"Data","cell":"A2","values":[`+strings.Join(rows, ",")+`]},{"op":"add_sheet","name":"Summary"},{"op":"set","cell":"A1","values":[["Total","=SUM(Data!B2:B151)"]]}]`)
	mustContain(t, "answer", out, "Data!B2 → 4\n", "Data!B31 → 62\n- … 51 more, which doc_read shows (sheet, range) …\n- Data!B83 → 166", "Data!B151 → 302\n- Summary!B1 → 22950")
	if n := strings.Count(out, " → "); n != 100 {
		t.Errorf("%d results", n)
	}
	// what was written over since, or went with its sheet, is no result any more
	out = d.write("l.xlsx", `[{"op":"set","sheet":"T","cell":"A1","values":[["=1+1","=2+2"]]},{"op":"set","cell":"A1","value":5},{"op":"formula","cell":"B1","formula":"=3+3"},{"op":"set","sheet":"U","cell":"A1","value":"=9"},{"op":"delete_sheet","name":"U"},{"op":"rename_sheet","from":"T","to":"V"}]`)
	if !strings.HasSuffix(out, "Computed:\n- V!B1 → 6") {
		t.Fatal(out)
	}
}

// A workbook that can't be opened after it was changed isn't stored.
func TestSheetWriteNotStored(t *testing.T) {
	d := newSheetDesk(t)
	strict := func(s string) string {
		s = strings.ReplaceAll(s, "http://schemas.openxmlformats.org/spreadsheetml/2006/main", "http://purl.oclc.org/ooxml/spreadsheetml/main")
		return strings.ReplaceAll(s, "http://schemas.openxmlformats.org/officeDocument/2006/relationships", "http://purl.oclc.org/ooxml/officeDocument/relationships")
	}
	usual := bookOf(t, []string{`<sheetData><row r="1"><c r="A1"><v>7</v></c></row></sheetData>`})
	var parts [][2]string
	for _, n := range []string{"_rels/.rels", "xl/worksheets/sheet1.xml", "xl/workbook.xml", "xl/_rels/workbook.xml.rels"} {
		parts = append(parts, [2]string{n, strict(bookPart(t, usual, n))})
	}
	was := zipOf(t, parts...)
	d.put("strict.xlsx", was)
	mustContain(t, "it reads", d.read("strict.xlsx"), "| 1 | 7 |")
	mustContain(t, "refused", d.refused("strict.xlsx", `[{"op":"set","cell":"A2","value":1}]`), "Strict Open XML", "saved as an ordinary Excel workbook (.xlsx) first")
	if string(d.file("strict.xlsx")) != string(was) {
		t.Fatal("it was written over")
	}
	// one that excelize leaves without its sheets
	w := &sheetWriter{ctx: context.Background(), data: usual}
	if err := w.open(); err != nil {
		t.Fatal(err)
	}
	w.parts.put("xl/workbook.xml", []byte(`<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheets><sheet name="A" id="rId1"/></sheets></workbook>`))
	if _, err := w.finish(); err == nil || !strings.Contains(err.Error(), "can't be opened again") || !strings.Contains(err.Error(), "nothing was stored") {
		t.Fatalf("a broken one: %v", err)
	}
}
