package main

import (
	"context"
	"fmt"
	"io"
	"math/rand"
	"strings"
	"testing"
)

// pastOf is what is made of a sheet's XML, with the sieve and without: how far
// it goes, the cells of only, what is merged, and whether it came to the end;
// and how many bytes were decoded.
func pastOf(tb testing.TB, b *viewBook, sheet string, only rect, sieve bool) (said string, decoded int) {
	ctx := context.Background()
	r := &sheetReader{b: b, d: &sheetData{}, only: &only, shared: map[string]sharedFormula{}}
	var err error
	if sieve {
		n, _ := io.Copy(io.Discard, &rowSieve{ctx: ctx, in: strings.NewReader(sheet), only: only, texts: b.strings})
		decoded = int(n)
		r, err = b.readPast(ctx, zipOf(tb, [2]string{"s.xml", sheet}), &viewSheet{part: "s.xml"}, only)
	} else {
		decoded = len(sheet)
		err = r.read(ctx, newXMLStream(strings.NewReader(sheet)).decoder())
		r.finish()
	}
	var out strings.Builder
	fmt.Fprintf(&out, "%d rows, %d columns, merged %v, broken %v, within the rows %v, full %v\n", r.lastRow, r.lastCol, r.d.Merges, err != nil, r.inData, r.full)
	for i := range r.d.rows {
		for _, c := range r.d.cellsOf(&r.d.rows[i]) {
			if only.has(int(c.c), int(r.d.rows[i].r)) {
				fmt.Fprintf(&out, "%s %d %q %d", cellName(int(c.c), int(r.d.rows[i].r)), c.kind, c.v, c.how)
				if c.f > 0 {
					out.WriteString(" =" + r.d.formula(c))
				}
				out.WriteByte('\n')
			}
		}
	}
	return out.String(), decoded
}

func sieveBook() *viewBook {
	return &viewBook{looks: newSheetLooks(nil, nil, false), strings: []string{"one", "", "three", "four"}, forModel: true}
}

// What programs write is taken out whole, but for the rows that are asked for.
func TestSieveTakesRowsOut(t *testing.T) {
	b := sieveBook()
	for name, c := range map[string]struct{ row, want string }{
		"numbers":            {`<row r="#" spans="1:2" x14ac:dyDescent="0.25"><c r="A#"><v>#</v></c><c r="B#" s="3" t="n"><v>1.5E-3</v></c></row>`, "1000 rows, 2 columns"},
		"on lines":           {"<row r=\"#\">\n  <c r=\"A#\">\n    <v>#</v>\n  </c>\n</row>\r\n", "1000 rows, 1 columns"},
		"texts":              {`<row r="#"><c r="C#" t="s"><v>3</v></c><c r="D#" t="inlineStr"><is><t xml:space="preserve">a</t></is></c><c r="E#" t="str"><f>A1&amp;B1</f><v>x</v></c></row>`, "1000 rows, 5 columns"},
		"formulas":           {`<row r="#"><c r="A#"><f>B#*2</f></c><c r="B#"><f t="shared" si="0"/><v>7</v></c></row>`, "1000 rows, 2 columns"},
		"cells unnumbered":   {`<row r="#"><c><v>1</v></c><c s="1"/><c t="b"><v>1</v></c></row>`, "1000 rows, 3 columns"},
		"nothing at the end": {`<row r="#"><c r="B#" t="e"><v>#N/A</v></c><c r="C#" t="s"><v>1</v></c><c r="D#" s="4"/><c r="E#"><v></v></c><c r="F#"><v/></c></row>`, "1000 rows, 2 columns"},
		"with a prefix":      {`<x:row r="#"><x:c r="A#"><x:v>#</x:v></x:c></x:row>`, "1000 rows, 1 columns"},
	} {
		pre := ""
		if strings.HasPrefix(c.row, "<x:") {
			pre = "x:"
		}
		var rows strings.Builder
		for r := 1; r <= 1000; r++ {
			rows.WriteString(strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(c.row, "#N/A", "@"), "#", fmt.Sprint(r)), "@", "#N/A"))
		}
		sheet := "<" + pre + `worksheet><` + pre + `sheetData>` + rows.String() + "<" + pre + `row r="2000"/></` + pre + `sheetData><` + pre + `mergeCells><` + pre + `mergeCell ref="A1:B2"/></` + pre + `mergeCells></` + pre + `worksheet>`
		only := rect{1, 500, 40, 502}
		with, given := pastOf(t, b, sheet, only, true)
		if without, all := pastOf(t, b, sheet, only, false); with != without || !strings.HasPrefix(with, c.want+", merged [[1 1 2 2]], broken false") {
			t.Errorf("%s: %s\nwithout the sieve: %s", name, with, without)
		} else if given > all/50 {
			t.Errorf("%s: %d bytes of %d are passed on", name, given, all)
		}
	}
}

// Whatever a sheet has, it comes out the same as without the sieve.
func TestSieveChangesNothing(t *testing.T) {
	t.Parallel()
	b := sieveBook()
	same := func(sheet string, only rect) (given, all int) {
		t.Helper()
		with, given := pastOf(t, b, sheet, only, true)
		without, all := pastOf(t, b, sheet, only, false)
		if with != without {
			w, o := strings.Split(with, "\n"), strings.Split(without, "\n")
			i := 0
			for i < min(len(w), len(o))-1 && w[i] == o[i] {
				i++
			}
			t.Fatalf("%v of\n%s\n%q\nis without the sieve\n%q", only, sheet, w[i], o[i])
		}
		return given, all
	}
	r := rand.New(rand.NewSource(2))
	sheets, given, all := 2000, 0, 0
	if raceOn {
		sheets /= 10
	}
	for range sheets {
		top := 1 + r.Intn(80)
		g, a := same(oddSheet(r), rect{1 + r.Intn(5), top, 40, top + r.Intn(9)})
		given, all = given+g, all+a
	}
	if given > all*3/4 {
		t.Errorf("%d bytes of %d are passed on: the test says little", given, all)
	}
	row := func(n int) string { return fmt.Sprintf(`<row r="%d"><c r="A%d"><v>1</v></c></row>`, n, n) }
	for _, odd := range []string{
		`<!-- <row r="90"><c r="Z90"><v>1</v></c></row> -->`,
		`<row r="90"><c r="Z90" t="inlineStr"><is><t><![CDATA[</row>]]></t></is></c></row>`,
		`<row r="90"><!-- </row> --><c r="Z90"><v>1</v></c></row>`,
		`<row r="90"><c r="Z90" x="a > b"><v>1</v></c></row>`,
		`<row r="90"><c r='Z90'><v>1</v></c></row>`,
		`<row r="90"><c r="Z91"><v>1</v></c></row>`, // (another row than it says)
		`<row r="90"><c r="Z90"><v>1</v><extLst><ext><v>2</v></ext></extLst></c></row>`,
		`<row r="90"><c r="Z90"><v>&#11;</v></c></row>`, // (nothing, once it is read)
		`<row r="90"><c r="Z90" t="str"><v>&amp;</v></c></row>`,
		`<row r="90"><c r="Z90" t="s"><v>77</v></c></row>`,
		`<row r="90"><c r="Z90" t="b"><v></v></c></row>`,
		`<row r="90"><c r="Z90" t="&#115;"><v>1</v></c></row>`,      // (a shared text, which is empty)
		"<row r=\"90\"><c r=\"Z90\" t=\"s\x01\"><v>1</v></c></row>", // (the same)
		`<row r="90"><c r="Z90" t="inlineStr"><is></t>x</t></is></c></row>`,
		`<row r="90"><c r="Z90"><v></v><v>1</v></c></row>`,
		`<row r="90"><c x:r="Z90"><v>1</v></c></row>`,
		`<row r="090"><c r="Z090"><v>1</v></c></row>`,
		`<row r="90"><c r="Z90"><f t="shared" ref="Z90:Z99" si="5">A90</f><v>1</v></c></row><row r="91"><c r="Z91"><f t="shared" si="5"/><v>1</v></c></row>`,
		`<row r="90"><c r="Z90"><f t="array" ref="Z90:AB200">A90</f></c></row>`,
		`<row><c><v>1</v></c></row><row><c r="C100"><v>1</v></c></row><row><c><v>1</v></c></row>`,
		`<row r="90"><c r="Z90"><v>1</v></c>`,
		`<row r="1048577"><c><v>1</v></c></row>`,
		`<row r="90"><c r="XFE90"><v>1</v></c></row>`,
		`<c r="Z90"><v>1</v></c>`,
		`</sheetData><sheetData>`,
		`<row r="90"><c r="Z90"></sheetData></c></row>`,
		`<row r="90"><c r="Z90"><v>1</v><!-- </c></row><row r="91"><c r="Z91"><v>1</v></c></row> --></c></row>`,
		`<row r="90"><c r="Z90><v>1</v></c></row>`,
		`<row r="90"><c r="Z90"><v>1<?v></c></row>`,
		`<row r="90"><c r="Z90"><v>1</v><&c></row><row r="95"><c r="A95"><v>1</v></c></row>`,
		`<row r="90"><c r="Z90"><v>1</v></c></row >`,
	} {
		for _, only := range []rect{{1, 1, 40, 5}, {1, 70, 40, 100}, {1, 300, 40, 310}} {
			sheet := "<sheetData>" + row(1) + row(50) + row(80) + odd + "<row><c><v>2</v></c></row>" + row(300) + "</sheetData>"
			same(sheet, only)
			same(strings.TrimSuffix(sheet, "</sheetData>"), only)
		}
	}
}

func FuzzRowSieve(f *testing.F) {
	for _, row := range []string{
		`<row r="3"><c r="B3" s="1"><v>1</v></c><c r="C3" t="s"><v>1</v></c></row>`,
		`<row><c><v>1</v></c><c t="b"><v>0</v></c></row><row r="5"/>`,
		`<row r="12"><c r="A12"><f t="shared" ref="A12:A15" si="0">B1</f><v>2</v></c></row><row r="13"><c r="A13"><f t="shared" si="0"/></c></row>`,
		`<row r="2"> <c r="A2" t="inlineStr"><is><t xml:space="preserve">a b</t></is></c> </row>`,
	} {
		f.Add("<sheetData>"+row+"</sheetData>", 9, 10)
		f.Add("<x:sheetData>"+strings.NewReplacer("</", "</x:", "<", "<x:").Replace(row)+"</x:sheetData>", 1, 4)
	}
	b := sieveBook()
	f.Fuzz(func(t *testing.T, sheet string, from, to int) {
		only := rect{1, max(1, from%1000), 40, max(1, to%1000)}
		with, _ := pastOf(t, b, sheet, only, true)
		if without, _ := pastOf(t, b, sheet, only, false); with != without {
			t.Fatalf("%v is\n%s\nand without the sieve\n%s", only, with, without)
		}
	})
}
