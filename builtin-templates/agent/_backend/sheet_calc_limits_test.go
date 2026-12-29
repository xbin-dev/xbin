package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// calcRows is a sheet of rows, each as cell writes it.
func calcRows(n int, cell func(r int) string) string {
	var b strings.Builder
	b.WriteString("<sheetData>")
	for r := 1; r <= n; r++ {
		fmt.Fprintf(&b, `<row r="%d">%s</row>`, r, cell(r))
	}
	b.WriteString("</sheetData>")
	return b.String()
}

// calcAsked is the first page of a workbook as the viewer gets it, from the
// process that reads it and with the limits that has.
func calcAsked(t *testing.T, data []byte) *sheetPage {
	t.Helper()
	ag, mux := accessFixture(t)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, false)
	upload(t, ag, id, "a.xlsx", mimeXlsx, data)
	return pageAsked(t, mux, id, "a.xlsx")
}

// pageAsked is the first page of a workbook's first sheet, asked for again
// while there is more to come.
func pageAsked(t *testing.T, mux *http.ServeMux, id int64, name string) *sheetPage {
	t.Helper()
	for range 30 {
		w := callAs(t, mux, asAlice, "GET", fmt.Sprintf("/runs/%d/sheet?path=%s&sheet=0", id, name), nil)
		page := &sheetPage{}
		if err := json.Unmarshal(w.Body.Bytes(), page); w.Code != 200 || err != nil {
			t.Fatalf("%d %s", w.Code, clip(w.Body.String(), 300))
		}
		if !page.Late {
			return page
		}
	}
	t.Fatal("it doesn't come to an end")
	return nil
}

// The process that reads a document never gets to the inits of the files after
// docproc.go: every function was unknown there, and no other test asked it.
func TestCalcInItsProcess(t *testing.T) {
	cells := map[string]any{"H1": "b", "H2": 2, "H3": 3.5}
	fs := []struct{ f, want string }{{"SUM(H2:H3,1)", "6.5"}, {`IF(H2>1,"yes","no")`, "yes"}, {`VLOOKUP("b",H1:H3,1,FALSE)`, "b"}, {`COUNTIF(H1:H3,">2")`, "1"}, {"MEDIAN(H2:H3)", "2.75"},
		{"ROUND(H3,0)", "4"}, {"PMT(0,2,H2)", "-1"}, {"YEAR(45000)", "2023"}, {`UPPER(H1)&TEXT(H3,"0.00")`, "B3.50"}}
	for i, c := range fs {
		cells[fmt.Sprintf("A%d", i+1)] = "=" + c.f
	}
	page := calcAsked(t, bookOf(t, []string{calcSheetXML(cells)}))
	for i, c := range fs {
		if got := page.Cells[i][0]; got.Text != c.want || got.How != "c" {
			t.Errorf("%s is %+v, want %s", c.f, got, c.want)
		}
	}
}

// Small files that took more memory than the process may have, and so couldn't
// be looked at: formats of all lengths, and formulas as long as they can be.
func TestCalcKeepsLittle(t *testing.T) {
	page := calcAsked(t, bookOf(t, []string{calcRows(20_000, func(r int) string {
		if r > 19_000 {
			return fmt.Sprintf(`<c r="A%d"><f>%d%s</f></c>`, r, r, strings.Repeat("+1", 4000))
		}
		return fmt.Sprintf(`<c r="A%d"><f>TEXT(1,REPT("0",ROW()))</f></c>`, r)
	})}))
	if c := page.Cells[4][0]; c.Text != "00001" {
		t.Errorf("A5 is %+v", c)
	}
}

// What a formula waits for is found out again rather than kept where many wait
// for each other: a small file had each of 100,000 name 1,400 cells. That is no
// try of its own, of which there are only so many.
func TestCalcWaitsKeepLittle(t *testing.T) {
	defer func(n int) { calcMostNear = n }(calcMostNear)
	calcMostNear = 8
	const rows, cols = 30, 2 * calcMostTry
	data := bookOf(t, []string{calcRows(rows+1, func(r int) string {
		if r == 1 {
			return fmt.Sprintf(`<c r="A1"><f>SUM(A%d:%s%d)</f></c>`, rows+1, colName(cols), rows+1)
		}
		var b strings.Builder
		for c := 1; c <= cols; c++ {
			at := colName(c)
			if r == 2 {
				fmt.Fprintf(&b, `<c r="%s2"><v>1</v></c>`, at)
				continue
			}
			fmt.Fprintf(&b, `<c r="%s%d"><f>%s%d+1</f></c>`, at, r, at, r-1)
		}
		return b.String()
	})})
	ctx := context.Background()
	b, err := openSheets(ctx, data)
	if err == nil {
		err = b.readSheet(ctx, data, b.sheets[0])
	}
	if err != nil {
		t.Fatal(err)
	}
	deepest := 0
	for !b.calculate(ctx, data, 0, time.Now().Add(time.Millisecond)) {
		know := 0
		for _, f := range b.calc.stack {
			if f.needs != nil {
				know++
			}
		}
		if deepest = max(deepest, len(b.calc.stack)); know > calcMostNear {
			t.Fatalf("%d of %d formulas that wait know for which cells", know, len(b.calc.stack))
		}
	}
	if deepest < 2*calcMostNear {
		t.Errorf("only %d formulas waited: that says nothing", deepest)
	}
	wantResults(t, b, 0, map[string]string{"A1": fmt.Sprint(rows * cols)})
}

// A workbook that would go on calculating until the kernel ends its process
// (and then from the beginning, for as long as somebody looks) stops before:
// the rest is shown without results, and another sheet still has its turn.
func TestCalcComesToAnEnd(t *testing.T) {
	defer func(d time.Duration) { calcMostTime = d }(calcMostTime)
	calcMostTime = time.Second // (all of it would take a minute, and the first formula takes ten milliseconds)
	data := bookOf(t, []string{calcRows(3000, func(r int) string {
		return fmt.Sprintf(`<c r="A%d"><f>SUMPRODUCT((ROW($1:$20000)+%d)*2)</f></c><c r="B%d"><f>%d+1</f></c>`, r, r, r, r)
	}), calcSheetXML(map[string]any{"A1": "=SUM(1,2)"})}, calcBookXML(oneSheet+`<sheet name="Sheet2" sheetId="2" r:id="rId2"/>`, ""))
	ctx := context.Background()
	b, err := openSheets(ctx, data)
	for i := 0; err == nil && i < 2; i++ {
		err = b.readSheet(ctx, data, b.sheets[i])
	}
	if err != nil {
		t.Fatal(err)
	}
	asks := 1
	for !b.calculate(ctx, data, 0, time.Now().Add(calcMostTime/3)) { // (a formula that isn't done by then begins anew)
		if asks++; asks > 200 {
			t.Fatal("it doesn't come to an end")
		}
	}
	wantResults(t, b, 0, map[string]string{"A1": "400060000", "A3000": "none", "B3000": "none"})
	if !b.calculate(ctx, data, 1, time.Now().Add(time.Second)) {
		t.Fatal("the second sheet has no turn")
	}
	wantResults(t, b, 1, map[string]string{"A1": "3"})
}

// The clock is looked at between long formulas that read no cell.
func TestCalcLooksAtTheClock(t *testing.T) {
	data := bookOf(t, []string{calcRows(1500, func(r int) string { return fmt.Sprintf(`<c r="A%d"><f>%d%s</f></c>`, r, r, strings.Repeat("+1", 4000)) })})
	ctx := context.Background()
	b, err := openSheets(ctx, data)
	if err == nil {
		err = b.readSheet(ctx, data, b.sheets[0])
	}
	if err != nil {
		t.Fatal(err)
	}
	if b.calculate(ctx, data, 0, time.Now().Add(50*time.Millisecond)) {
		t.Error("1,500 long formulas in 50 ms: it didn't stop when its time was over")
	}
}
