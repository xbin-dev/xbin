package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// What a sheet has more of than is shown is said, of which: a table that ends
// at row 187,500 is taken for the whole of it otherwise.
func TestSheetSaysWhatItLacks(t *testing.T) {
	one, far := `<row r="1"><c r="A1"><v>1</v></c>`, `<c r="AMK1"><v>1</v></c>` // (column 1025)
	for _, c := range []struct{ what, sheet, want string }{
		{"all of it", one + `</row>`, ""},
		{"a look past the last column", one + `<c r="AMK1" s="1"/></row>`, ""},
		{"a value there", one + far + `</row>`, "cols"},
		{"a row past the last", one + `</row><row r="800001"><c r="A800001"><v>1</v></c></row>`, "rows"},
		{"both", one + far + `</row><row r="800001"><c r="A800001"><v>1</v></c></row>`, "rows cols"},
	} {
		if p, _ := firstPage(t, bookOf(t, []string{"<sheetData>" + c.sheet + "</sheetData>"})); p.Layout.More != c.want {
			t.Errorf("%s: %q, want %q", c.what, p.Layout.More, c.want)
		}
	}
	p, _ := firstPage(t, bookOf(t, []string{`<sheetData><row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c></row></sheetData>`}, [2]string{"xl/sharedStrings.xml", "<sst><si><t>one</t></si><si><t>tw"}))
	if out, _ := json.Marshal(p.Layout); p.Layout.More != "texts" || !strings.Contains(string(out), `"cut":"texts"`) {
		t.Errorf("texts that break off: %q", p.Layout.More)
	}
	b, err := openTable(t.Context(), []byte(strings.Repeat("x,", 1100)+"x\n1,2\n"), "wide.csv")
	if err != nil || b.sheets[0].data.more() != "cols" {
		t.Errorf("a text table of 1,101 columns: %v, %q", err, b.sheets[0].data.more())
	}
}

// A filter that is on is said, with the rows it leaves out, all of them: one
// that is shown after all would be taken for a match.
func TestSheetFilterIsSaid(t *testing.T) {
	const rows = 20_000
	list := func(hide bool) string {
		var b strings.Builder
		b.WriteString("<sheetData>")
		for r := 1; r <= rows; r++ {
			hidden := ""
			if hide && r%2 == 0 {
				hidden = ` hidden="1"`
			}
			fmt.Fprintf(&b, `<row r="%d"%s><c r="A%d"><v>%d</v></c></row>`, r, hidden, r, r%7)
		}
		return b.String() + "</sheetData>"
	}
	filter := `<autoFilter ref="A1:A20000"><filterColumn colId="0"><filters><filter val="1"/></filters></filterColumn></autoFilter>`
	for _, c := range []struct {
		what, sheet string
		on          bool
		hidden      int
	}{
		{"a filter", list(true) + filter, true, rows / 2},
		{"a filter that leaves nothing out", list(false) + filter, false, 0},
		{"rows hidden by hand", list(true), false, rows / 2},
		{"a filter's buttons alone", list(true) + `<autoFilter ref="A1:A20000"/>`, false, rows / 2},
	} {
		p, d := firstPage(t, bookOf(t, []string{c.sheet}))
		n := 0
		for _, h := range d.Heights {
			if h[2] == 0 {
				n += h[1] - h[0] + 1
			}
		}
		if p.Layout.Filter != c.on || n != c.hidden {
			t.Errorf("%s: %v, %d rows hidden, want %d", c.what, p.Layout.Filter, n, c.hidden)
		}
	}
}

func TestSheetCountsComments(t *testing.T) {
	rel := func(id, target string) string {
		return fmt.Sprintf(`<Relationship Id="%s" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/comments" Target="%s"/>`, id, target)
	}
	p, _ := firstPage(t, bookOf(t, []string{`<sheetData><row r="1"><c r="A1"><v>1</v></c></row></sheetData>`},
		[2]string{"xl/worksheets/_rels/sheet1.xml.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` + rel("r1", "../comments1.xml") + rel("r2", "../comments1.xml") + `</Relationships>`},
		[2]string{"xl/comments1.xml", `<comments><authors><author>HR</author></authors><commentList><comment ref="A1" authorId="0"><text><t>Checked by HR</t></text></comment><comment ref="L2" authorId="0"><text><t>wrong VAT rate?</t></text></comment></commentList></comments>`}))
	if p.Layout.Comments != 2 {
		t.Errorf("%d comments", p.Layout.Comments)
	}
}

// The number of an order, whole: with the 15 digits Excel shows of it, it is
// another order's.
func TestSheetShowsLongWholeNumbers(t *testing.T) {
	p, d := firstPage(t, bookOf(t, []string{`<sheetData><row r="1"><c r="A1"><v>4111111111111111</v></c><c r="B1" s="1"><v>4111111111111111</v></c><c r="C1"><v>1.5E+20</v></c><c r="D1"><f>A1+1</f></c><c r="E1" s="2"><v>4111111111111111</v></c></row></sheetData>`}, numberStyles("#,##0", "@")))
	row := p.Cells[0]
	for i, want := range [][2]string{{"4111111111111111", ""}, {"4,111,111,111,111,110", "4111111111111111"}, {"1.5E+20", ""}, {"4.11111E+15", "4.11111111111111E+15"}, {"4111111111111111", ""}} {
		if row[i].Text != want[0] || row[i].Exact != want[1] {
			t.Errorf("%s1 shows %q, %q", colName(i+1), row[i].Text, row[i].Exact)
		}
	}
	if w := widthOf(d, 1); w < 16*7 {
		t.Errorf("in a column %d wide", w)
	}
}
