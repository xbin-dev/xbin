package main

import (
	"context"
	"fmt"
	"runtime/debug"
	"strings"
	"testing"
	"time"
)

// manyLarge is a workbook of n sheets with 600,000 cells each, in a file of a
// few hundred kilobytes, and first a sheet with these formulas over them.
func manyLarge(t *testing.T, n int, formulas ...string) []byte {
	t.Helper()
	var sheets, rels, cells strings.Builder
	for i := range n {
		fmt.Fprintf(&sheets, `<sheet name="S%d" r:id="rId1"/>`, i+1)
	}
	for i, f := range formulas {
		fmt.Fprintf(&cells, `<c r="%s"><f>%s</f></c>`, cellName(i+1, 1), f)
	}
	rels.WriteString(`<Relationships><Relationship Id="rId1" Type="http://x/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId9" Type="http://x/worksheet" Target="worksheets/sum.xml"/></Relationships>`)
	return packed(t, "<sheetData>"+strings.Repeat("<row>"+strings.Repeat("<c><v>7</v></c>", 10)+"</row>", 60_000)+"</sheetData>",
		[2]string{"xl/workbook.xml", `<workbook xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Sum" r:id="rId9"/>` + sheets.String() + `</sheets></workbook>`},
		[2]string{"xl/_rels/workbook.xml.rels", rels.String()},
		[2]string{"xl/worksheets/sum.xml", `<worksheet><sheetData><row r="1">` + cells.String() + `</row></sheetData></worksheet>`})
}

// A summary of more large sheets than its reader has memory for can still be
// read: what they come to together isn't calculated, and that is said. (The
// process ended over it, and the workbook was "too large to be read here".)
func TestDocReadSumsOfLargeSheets(t *testing.T) {
	if raceOn {
		t.Skip("there is no limit of memory to a process that looks for races")
	}
	data := manyLarge(t, 20, "SUM(S1!B:B)", "SUM(S1:S20!C:C)")
	out := throughTool(t, "sums.xlsx", mimeXlsx, data)(map[string]any{"sheet": "Sum"})
	mustContain(t, "the summary", out, "- A1 =SUM(S1!B:B) → 420000\n", "- B1 =SUM(S1:S20!C:C) → not calculated here\n")
}

// A list of cells is used again for the next sheet, and nothing of the last
// one is in it.
func TestSheetRoom(t *testing.T) {
	data := manyLarge(t, 1, "SUM(S1!B:B)")
	b, err := openSheets(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	b.forModel = true
	if err := b.readSheet(context.Background(), data, b.sheets[1]); err != nil {
		t.Fatal(err)
	}
	was := &b.sheets[1].data.cells[0]
	if b.letGo(); b.sheets[1].data != nil {
		t.Fatal("a large sheet is still held")
	}
	if err := b.readSheet(context.Background(), data, b.sheets[1]); err != nil {
		t.Fatal(err)
	}
	if cells := b.sheets[1].data.cells; &cells[0] != was || len(cells) != 600_000 || cells[599_999].v != "7" {
		t.Errorf("%d cells, in the same list: %v", len(cells), &cells[0] == was)
	}
	b.room = []viewCell{{v: "old", f: 3}, {v: "old", f: 3}}[:1]
	if l := b.roomFor(2); len(l) != 0 || l[:2][1] != (viewCell{}) || b.room != nil {
		t.Errorf("%+v", l[:2])
	}
	b.room = make([]viewCell, 0, 2)
	if l := b.roomFor(3); cap(l) != 3 {
		t.Errorf("room for %d", cap(l))
	}
}

// How much is read for a calculation goes by what the process was given and by
// how large its file is; sheets nobody asked for make room for one that is.
func TestSheetRoomForACalculation(t *testing.T) {
	was := debug.SetMemoryLimit(-1)
	defer debug.SetMemoryLimit(was)
	for given, want := range map[int][2]bool{289 << 20: {true, false}, 400 << 20: {true, true}, 640 << 20: {true, true}} {
		debug.SetMemoryLimit(int64(given) * 7 / 10)
		k := &sheetCalc{b: &viewBook{}, loaded: 50 << 20}
		large := &viewSheet{xml: 600_000 * 16} // (46 MB)
		one := k.fits(large)
		k.loaded += 46 << 20
		if got := [2]bool{one, k.fits(large)}; got != want {
			t.Errorf("%d MB: room for a second and a third sheet: %v, want %v", given>>20, got, want)
		}
		if k.data = make([]byte, 200<<20); k.fits(large) {
			t.Errorf("%d MB: beside a file of 200 there is no room for a third", given>>20)
		}
	}
	debug.SetMemoryLimit(was)

	data := bookOf(t, []string{calcSheetXML(map[string]any{"A1": "=Sheet3!A1"}), counted(200), calcSheetXML(map[string]any{"A1": 3})})
	b, err := openSheets(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range []int{0, 1} {
		if err := b.readSheet(context.Background(), data, b.sheets[i]); err != nil {
			t.Fatal(err)
		}
	}
	defer func(n int) { calcMostLoaded = n }(calcMostLoaded)
	calcMostLoaded = b.sheets[1].data.size() // (which has 400 cells)
	b.calculate(context.Background(), data, 0, time.Now().Add(time.Minute))
	if x := b.sheets[0].data.at(1, 1); x.v != "3" || b.sheets[1].data != nil {
		t.Errorf("%+v, the sheet nobody asked for is held: %v", x, b.sheets[1].data != nil)
	}
}
