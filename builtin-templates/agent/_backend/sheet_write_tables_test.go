package main

import (
	"testing"
)

// A table's columns are called what its header says, whoever writes there:
// where the two differ Excel calls the workbook damaged.
func TestSheetWriteTableHeads(t *testing.T) {
	d := newSheetDesk(t)
	d.put("t.xlsx", bookOf(t, []string{`<worksheet xmlns="` + ooxMain + `" xmlns:r="` + ooxRels + `">` + rowsXML("Item ~ Qty ~ Sum", "a ~ 2 ~ =Sales[[#This Row],[Qty]]*2|4", "b ~ 3 ~ =Sales[[#This Row],[Qty]]*2|6", " ~ =SUM(Sales[Qty])|5 ~ =SUM(Sales[[Qty]:[Sum]])|15 ~ =SUM(Sales[[#All],[Qty]],Sales[#All],Other[Qty])+B1|0") + `<tableParts count="1"><tablePart r:id="rId1"/></tableParts></worksheet>`},
		[2]string{"xl/worksheets/_rels/sheet1.xml.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="` + ooxRels + `/table" Target="../tables/table1.xml"/></Relationships>`},
		[2]string{"xl/tables/table1.xml", `<table xmlns="` + ooxMain + `" id="1" name="Sales" displayName="Sales" ref="A1:C3"><autoFilter ref="A1:C3"/><tableColumns count="3"><tableColumn id="1" name="Item"/><tableColumn id="2" name="Qty" dataDxfId="3"/><tableColumn id="3" name="Sum"><calculatedColumnFormula>Sales[[#This Row],[Qty]]*2</calculatedColumnFormula></tableColumn></tableColumns></table>`}))
	out := d.write("t.xlsx", `[{"op":"set","cell":"A1","values":[[null,"Pieces [#], net",2026]]},{"op":"set","cell":"B2","value":10}]`)
	mustContain(t, "answer", out, "set Sheet1!A1:C1; A1 not cleared: it names a column of a table")
	mustContain(t, "table", d.part("t.xlsx", "xl/tables/table1.xml"), `name="Item"`, `name="Pieces [#], net" dataDxfId="3"`, `name="2026"`, `<calculatedColumnFormula>Sales[[#This Row],[Pieces '['#'], net]]*2<`)
	mustContain(t, "formulas", d.part("t.xlsx", "xl/worksheets/sheet1.xml"), `<c r="C1" t="s">`, `<f>Sales[[#This Row],[Pieces '['#'], net]]*2</f><v>20</v>`, `<f>SUM(Sales[[Pieces '['#'], net]])</f><v>13</v>`, `<f>SUM(Sales[[Pieces '['#'], net]:[2026]])</f><v>39</v>`, `<f>SUM(Sales[[#All],[Pieces '['#'], net]],Sales[#All],Other[Qty])+B1</f>`)
	// a formula in the table need not name it
	mustContain(t, "its own", d.write("t.xlsx", `[{"op":"formula","cell":"C3","formula":"=[@[Pieces '['#'], net]]*3+COUNTA([Item])"},{"op":"formula","cell":"E3","formula":"=[@Item]"}]`), "C3 → 11", "Sheet1!E3 =[@Item]: not a formula: [@Item] needs the name of its table")
	mustContain(t, "its own", d.part("t.xlsx", "xl/worksheets/sheet1.xml"), `<f>Sales[[#This Row],[Pieces &#39;[&#39;#&#39;], net]]*3+COUNTA(Sales[Item])</f><v>11</v>`, `<tablePart r:id="rId1"/>`)
	for ops, why := range map[string]string{
		`[{"op":"set","cell":"B1","value":"item"}]`:       `the table Sales would have two columns called "item"`,
		`[{"op":"set","cell":"B1","value":"=1+1"}]`:       "B1 is the head of a column of the table Sales: it has to be a text, not a formula",
		`[{"op":"formula","cell":"B1","formula":"=1+1"}]`: "B1 is the head of a column of the table Sales",
		`[{"op":"merge","range":"A3:B3"}]`:                "A3:B3 is part of the table Sales (A1:C3), and a table has no merged cells",
		`[{"op":"filter","range":"A1:C3"}]`:               "which has a filter of its own",
	} {
		mustContain(t, ops, d.refused("t.xlsx", ops), why)
	}
	mustContain(t, "clear", d.write("t.xlsx", `[{"op":"clear","range":"A1:C3"}]`), "cleared A1:C3; A1, B1, C1 not cleared: it names a column of a table")
	mustContain(t, "clear", d.read("t.xlsx"), "| 1 | Item | Pieces [#], net | 2026 |", "| 2 |  |  |  |")
}

func TestTableFieldRenamed(t *testing.T) {
	m := &sheetMove{columns: map[string]map[string]string{"sales": {"qty": "Pieces", "a'b": "C"}}}
	for in, want := range map[string]string{
		"Sales[Qty]": "Sales[Pieces]", "SALES[ [qty] ]": "SALES[ [Pieces] ]", "Sales[[#All],[Qty]:[Price]]": "Sales[[#All],[Pieces]:[Price]]", "Sales[a''b]": "Sales[C]", "Sales[[#Totals],[Qty]]*2": "Sales[[#Totals],[Pieces]]*2",
		"Sales[#All]": "", "Sales[]": "", "Costs[Qty]": "", "Sales": "", `"Sales[Qty]"`: "", "Data!A1+Sales[Price]": "", "Sales[": "",
	} {
		got, did := m.formula(in)
		if want == "" && (did || got != in) || want != "" && (!did || got != want) {
			t.Errorf("%s: %s %v, want %s", in, got, did, want)
		}
	}
}

// What a table says of its totals row is what stands there, and rows below a
// table aren't its own, which the answer says.
func TestSheetWriteTableTotals(t *testing.T) {
	d := newSheetDesk(t)
	table := func(total string) string {
		return `<table xmlns="` + ooxMain + `" id="1" name="Sales" displayName="Sales" ref="A1:D3"` + total + `><tableColumns count="4"><tableColumn id="1" name="Item" totalsRowLabel="Total"/><tableColumn id="2" name="Qty" totalsRowFunction="sum"/>` +
			`<tableColumn id="3" totalsRowFunction="custom" name="Sum"><calculatedColumnFormula>1</calculatedColumnFormula><totalsRowFormula>7</totalsRowFormula><extLst/></tableColumn><tableColumn id="4" name="D" totalsRowFunction="max"/></tableColumns></table>`
	}
	book := func(total string) []byte {
		return bookOf(t, []string{rowsXML("Item ~ Qty ~ Sum ~ D", "a ~ 3 ~ 6 ~ 1", "Total ~ =SUBTOTAL(109,Sales[Qty])|3 ~ =7|7 ~ =SUBTOTAL(104,Sales[D])|1") + `<tableParts count="1"><tablePart r:id="rId1"/></tableParts>`},
			[2]string{"xl/worksheets/_rels/sheet1.xml.rels", relsXML + relXML("rId1", "table", "../tables/table1.xml") + `</Relationships>`}, [2]string{"xl/tables/table1.xml", table(total)})
	}
	d.put("t.xlsx", book(` totalsRowCount="1"`))
	d.write("t.xlsx", `[{"op":"set","cell":"A3","values":[["All & more","=AVERAGE(Sales[Qty])*1"]]},{"op":"set","cell":"C3","values":[["=SUM(C2:C2)<9"]]},{"op":"clear","range":"D3"}]`)
	mustContain(t, "table", d.part("t.xlsx", "xl/tables/table1.xml"), `<tableColumn id="1" name="Item" totalsRowLabel="All &amp; more"/><tableColumn id="2" name="Qty" totalsRowFunction="custom"><totalsRowFormula>AVERAGE(Sales[Qty])*1</totalsRowFormula></tableColumn>`+
		`<tableColumn id="3" totalsRowFunction="custom" name="Sum"><calculatedColumnFormula>1</calculatedColumnFormula><totalsRowFormula>SUM(C2:C2)&lt;9</totalsRowFormula><extLst/></tableColumn><tableColumn id="4" name="D"/>`)
	d.put("t.xlsx", book(""))
	mustContain(t, "below", d.write("t.xlsx", `[{"op":"set","cell":"A4","values":[["b",4,null]]}]`), "set Sheet1!A4:C4; that is below the table Sales (A1:D3), which doesn't grow by itself here")
	for _, op := range []string{`{"op":"set","cell":"A4","values":[[null,""]]}`, `{"op":"set","cell":"F4","value":1}`, `{"op":"set","cell":"A5","value":1}`} {
		mustLack(t, op, d.write("t.xlsx", `[`+op+`]`), "below the table")
	}
	if s := d.part("t.xlsx", "xl/tables/table1.xml"); s != table("") {
		t.Error(s)
	}
}
