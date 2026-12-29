package main

import (
	"context"
	"encoding/json"
	"fmt"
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

// calcAsked is the first page of a workbook as its own process answers it,
// with the limits that has: asked again while there is more to come.
func calcAsked(t *testing.T, data []byte) *sheetPage {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	p, err := startDoc(ctx, docFile{Name: "a.xlsx", data: data})
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	for {
		var said sheetSaid
		if _, err := p.ask(ctx, "sheet", sheetAsk{Kind: "xlsx", From: 1}, nil, &said); err != nil {
			t.Fatal(err)
		}
		if said.Late {
			continue
		}
		page := &sheetPage{}
		if err := json.Unmarshal(said.Answer, page); err != nil {
			t.Fatal(err)
		}
		return page
	}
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
		if r > 18_800 {
			return fmt.Sprintf(`<c r="A%d"><f>%d%s</f></c>`, r, r, strings.Repeat("+1", 4000))
		}
		return fmt.Sprintf(`<c r="A%d"><f>TEXT(1,REPT("0",ROW()))</f></c>`, r)
	})}))
	if c := page.Cells[4][0]; c.Text != "00001" {
		t.Errorf("A5 is %+v", c)
	}
}

// Formulas that wait for each other, each for a thousand: what they wait for
// is found out again rather than kept.
func TestCalcWaitsKeepLittle(t *testing.T) {
	fan := "1+A2+0*(A2"
	for i := 3; i <= 1400; i++ {
		fan += fmt.Sprintf("+A%d", i)
	}
	const n = 4000
	data := bookOf(t, []string{calcRows(n, func(r int) string {
		if r == 1 {
			return fmt.Sprintf(`<c r="A1"><f t="shared" ref="A1:A%d" si="0">%s)</f></c>`, n, fan)
		}
		return fmt.Sprintf(`<c r="A%d"><f t="shared" si="0"/></c>`, r)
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
	for !b.calculate(ctx, data, 0, time.Now().Add(30*time.Millisecond)) {
		if b.calc == nil {
			t.Fatal("not done, and nothing of it is kept")
		}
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
	wantResults(t, b, 0, map[string]string{"A1": fmt.Sprint(n), "A2000": fmt.Sprint(n - 1999), fmt.Sprintf("A%d", n): "1"})
}

// A workbook that would go on calculating until the kernel ends its process
// (and then from the beginning, for as long as somebody looks) stops before:
// the rest is shown without results, and another sheet still has its turn.
func TestCalcComesToAnEnd(t *testing.T) {
	defer func(d time.Duration) { calcMostTime = d }(calcMostTime)
	calcMostTime = 100 * time.Millisecond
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
	for !b.calculate(ctx, data, 0, time.Now().Add(10*time.Millisecond)) {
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
