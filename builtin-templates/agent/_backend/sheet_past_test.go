package main

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"context"
	"fmt"
	"io"
	"math/rand"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// keepOnly has only n cells be kept of a sheet for a test.
func keepOnly(t *testing.T, n int) {
	was := viewMaxCells
	viewMaxCells = n
	t.Cleanup(func() { viewMaxCells = was })
}

// oddSheet is a sheet as badly written as some are: rows and cells that don't
// say where they are, or stand in disorder, rows in two parts, formulas of
// every kind, texts without characters, cells that only have a look.
func oddSheet(r *rand.Rand) string {
	var b strings.Builder
	used := map[[2]int]bool{}
	shared := map[int]bool{}
	var arrays []rect
	last, top := 0, 0
	for range 5 + r.Intn(60) {
		row := top + 1 + r.Intn(3)*r.Intn(3)
		late := r.Intn(12) == 0 && top > 0
		if late {
			row = 1 + r.Intn(top) // one from before: once more, or for the first time
		}
		top = max(top, row)
		var cols []int
		for c := 1 + r.Intn(3); c < 40; c += 1 + r.Intn(3)*r.Intn(3) {
			// (what an array formula fills is known for it where it comes in order)
			filled := late && slices.ContainsFunc(arrays, func(m rect) bool { return m.has(c, row) })
			if !used[[2]int{c, row}] && !filled {
				used[[2]int{c, row}], cols = true, append(cols, c)
			}
		}
		cols = cols[:r.Intn(len(cols)+1)]
		mixed := r.Intn(6) == 0
		if mixed {
			r.Shuffle(len(cols), func(i, j int) { cols[i], cols[j] = cols[j], cols[i] })
		}
		num := fmt.Sprintf(` r="%d"`, row)
		if row == last+1 && r.Intn(2) == 0 {
			num = ""
		}
		b.WriteString("<row" + num + ">")
		last = row
		col := 0
		tame := r.Intn(3) > 0 // (nothing in it but what every program writes)
		for _, c := range cols {
			ref := fmt.Sprintf(` r="%s"`, cellName(c, row))
			if c == col+1 && r.Intn(3) == 0 {
				ref = ""
			}
			n, kind := r.Intn(1000), r.Intn(15)
			switch {
			case mixed && kind < 5: // (nor with an empty one that comes before it)
				kind = 15
			case tame && kind > 2 && kind != 5 && kind != 6:
				kind = 15
			}
			switch kind {
			case 0:
				fmt.Fprintf(&b, `<c%s s="1"/>`, ref)
			case 1:
				fmt.Fprintf(&b, `<c%s t="s"><v>%d</v></c>`, ref, r.Intn(6)) // (there are four, and one is empty)
			case 2:
				fmt.Fprintf(&b, `<c%s t="inlineStr"><is><t>text %d</t></is></c>`, ref, n)
			case 3:
				fmt.Fprintf(&b, `<c%s t="str"><v>%s</v></c>`, ref, []string{"", " ", "a | b\nc"}[n%3])
			case 4:
				fmt.Fprintf(&b, `<c%s t="b"><v>%s</v></c>`, ref, []string{"0", "1", ""}[n%3])
			case 5:
				fmt.Fprintf(&b, `<c%s t="e"><v>#N/A</v></c>`, ref)
			case 6:
				fmt.Fprintf(&b, `<c%s><f>A1+%d</f><v>%d</v></c>`, ref, n, n)
			case 7, 8:
				if si := r.Intn(3); !shared[si] {
					shared[si] = true
					fmt.Fprintf(&b, `<c%s><f t="shared" ref="%s:%s" si="%d">B%d*$C$%d</f><v>%d</v></c>`, ref, cellName(c, row), cellName(c, row+90), si, row, n+1, n)
				} else {
					fmt.Fprintf(&b, `<c%s><f t="shared" si="%d"/><v>%d</v></c>`, ref, si, n)
				}
			case 9:
				v := fmt.Sprintf("<v>%d</v>", n)
				if n%3 == 0 {
					v = "" // (nobody calculated it)
				}
				to := rect{c, row, c + n%3, row + n%7}
				if mixed || late || slices.ContainsFunc(arrays, to.meets) { // (it comes before the cells it fills, and no other fills them)
					continue
				}
				arrays = append(arrays, to)
				fmt.Fprintf(&b, `<c%s><f t="array" ref="%s:%s">NOSUCH(%d)</f>%s</c>`, ref, cellName(c, row), cellName(to[2], to[3]), n, v)
			case 10:
				fmt.Fprintf(&b, "<c%s>\n<v> </v></c>", ref)
			default:
				fmt.Fprintf(&b, `<c%s><v>%d.5</v></c>`, ref, n)
			}
			col = c
		}
		b.WriteString("</row>\n")
	}
	return "<sheetData>" + b.String() + `</sheetData><mergeCells><mergeCell ref="A1:B2"/><mergeCell ref="C40:F41"/></mergeCells>`
}

// What is said of a sheet is the same whether all of its cells are kept or
// only some: its size, the cells of a range wherever it is, their formulas.
func TestPastWhatIsKept(t *testing.T) {
	texts := [2]string{"xl/sharedStrings.xml", "<sst><si><t>one</t></si><si><t></t></si><si><t>three</t></si><si><r><t>fo</t></r><r><t>ur</t></r></si></sst>"}
	keepOnly(t, viewMaxCells)
	r := rand.New(rand.NewSource(1))
	sheets, cut := 250, 0
	if raceOn {
		sheets /= 10
	}
	for i := range sheets {
		sheet := oddSheet(r)
		data := bookOf(t, []string{sheet}, texts, [2]string{"xl/styles.xml", yellowStyles})
		read := func(keep int) *viewBook {
			viewMaxCells = keep
			b, err := openSheets(context.Background(), data)
			if err != nil {
				t.Fatal(err)
			}
			b.forModel = true
			if err := b.readSheet(context.Background(), data, b.sheets[0]); err != nil {
				t.Fatal(err)
			}
			return b
		}
		all, some := read(1_000_000), read(r.Intn(60))
		if some.sheets[0].data.Cut {
			cut++
		}
		for _, rng := range []string{"", "A1:C5", fmt.Sprintf("B%d:H%d", 1+r.Intn(40), 40+r.Intn(60)), "J30:AZ200", "A90:Z400"} {
			want, got := all.sheetMarkdown(context.Background(), data, 0, rng), some.sheetMarkdown(context.Background(), data, 0, rng)
			if got == want {
				continue
			}
			g, w := strings.Split(got, "\n"), strings.Split(want, "\n")
			for i := range min(len(g), len(w)) {
				if g[i] != w[i] {
					t.Errorf("%s\nof all cells:\n%s", g[i], w[i])
					break
				}
			}
			t.Fatalf("sheet %d, %q\n%s", i, rng, sheet)
		}
	}
	if cut < sheets*3/4 {
		t.Fatalf("only %d of %d were cut", cut, sheets)
	}
}

// counted is a sheet of rows that say which they are, two numbers in each.
func counted(rows int, more ...string) string {
	b := []byte("<sheetData>")
	for r := 1; r <= rows; r++ {
		n := strconv.Itoa(r)
		b = append(b, `<row r="`+n+`"><c r="A`+n+`"><v>`+n+`</v></c><c r="B`+n+`"><v>`+strconv.Itoa(r%7)+`</v></c>`...)
		for _, m := range more {
			b = append(b, strings.ReplaceAll(m, "#", n)...)
		}
		b = append(b, "</row>"...)
	}
	return string(b) + "</sheetData>"
}

// A formula past what is kept isn't calculated, and that is said; its own
// result is, and what was calculated of those that are kept.
func TestPastFormulas(t *testing.T) {
	keepOnly(t, 40) // (ten rows)
	out := bookSaid(t, bookOf(t, []string{counted(30, `<c r="C#"><f>A#*2</f></c>`, `<c r="D#"><f>A#+1</f><v>9#</v></c>`)}), "", "A9:D13")
	mustContain(t, "formulas", out, "(used A1:D30, 30 rows × 4 columns)", "| 10 | 10 | 3 | 20 | 910 |", "| 11 | 11 | 4 | =A11*2 | 911 |", "- C10 =A10*2 → 20\n", "- C11 =A11*2 → not calculated here\n", "- D11 =A11+1 → 911\n")
	out = bookSaid(t, bookOf(t, []string{counted(30, `<c r="C#"><f>NOSUCH(A#)</f><v>5#</v></c>`)}, oldBook), "", "C30")
	mustContain(t, "old", out, "| 30 | 530 (old?) |", "- C30 =NOSUCH(A30) → 530 (old?)\n")
	// what an array formula from above fills
	array := func(ref string) string {
		return bookSaid(t, bookOf(t, []string{strings.Replace(counted(30), `</c></row>`, `</c><c r="C1"><f t="array" ref="`+ref+`">NOSUCH(A1:A30)</f></c></row>`, 1)}), "", "B25:D26")
	}
	mustContain(t, "array", array("C1:D25"), "(used A1:D30, 30 rows × 4 columns)", "| 25 | 4 | =NOSUCH(A1:A30) | =NOSUCH(A1:A30) |\n| 26 | 5 |  |  |\n", "- D25 =NOSUCH(A1:A30) → not calculated here\n")
	mustContain(t, "a large one", array(fmt.Sprintf("C1:D%d", 90_000)), fmt.Sprintf("(used A1:D%d, 90000 rows × 4 columns)", 90_000), "| 26 | 5 | =NOSUCH(A1:A30) | =NOSUCH(A1:A30) |\n")
	viewMaxCells = 1000
	mustContain(t, "a large one, all kept", array(fmt.Sprintf("C1:D%d", 90_000)), fmt.Sprintf("(used A1:D%d, 90000 rows × 4 columns)", 90_000), "| 26 | 5 | =NOSUCH(A1:A30) | =NOSUCH(A1:A30) |\n")
}

// Where a sheet can't be read to its end its size isn't known, and no row is
// said to be empty that wasn't read.
func TestPastTheEnd(t *testing.T) {
	keepOnly(t, 20)
	sheet := counted(100)
	broken := bookOf(t, []string{`<worksheet>` + sheet[:strings.Index(sheet, `<row r="61">`)] + `<row r="61"><c r="A61"><v>6</`})
	out := bookSaid(t, broken, "", "A55:B70")
	mustContain(t, "broken", out, "## Sheet: Sheet1 (at least 60 rows × 2 columns: read as far as B60, where the file breaks off)\n", "| 60 | 60 | 4 |\n")
	if strings.Contains(out, "| 61 |") {
		t.Errorf("a row nobody has read: %s", out)
	}
	mustContain(t, "after it", bookSaid(t, broken, "", "A70:B80"), "read as far as B60", "(none of the cells asked for was read)")
	mustContain(t, "past the end", bookSaid(t, bookOf(t, []string{sheet}), "", "A101:B200"), "(used A1:B100, 100 rows × 2 columns)\n\n(nothing there: the last cell is B100)\n")
	mustContain(t, "across the end", bookSaid(t, bookOf(t, []string{sheet}), "", "B99:F200"), "| | B |\n|---|---|\n| 99 | 1 |\n| 100 | 2 |\n\n")

	// no time is left for it: what was kept is what is known
	b, err := openSheets(context.Background(), bookOf(t, []string{sheet}))
	if err != nil {
		t.Fatal(err)
	}
	b.forModel, b.pastTook = true, pastMost
	data := bookOf(t, []string{sheet})
	if err := b.readSheet(context.Background(), data, b.sheets[0]); err != nil {
		t.Fatal(err)
	}
	mustContain(t, "late", b.sheetMarkdown(context.Background(), data, 0, ""), "(at least 10 rows × 2 columns: read as far as B10, and there is more)", "| 10 | 10 | 3 |\n\n")
	mustContain(t, "late, past it", b.sheetMarkdown(context.Background(), data, 0, "A50:B60"), "(none of the cells asked for was read)")
}

// A text the file has lost isn't an empty cell.
func TestPastLostTexts(t *testing.T) {
	out := bookSaid(t, bookOf(t, []string{`<sheetData><row r="1"><c r="A1" t="s"><v>0</v></c></row><row r="2"><c r="A2" t="s"><v>1</v></c></row></sheetData>`}, [2]string{"xl/sharedStrings.xml", "<sst><si><t>one</t></si><si><t>tw"}), "", "")
	mustContain(t, "lost", out, "2 rows × 1 columns", "| 1 | one |\n| 2 | (its text is missing) |\n")
}

// A grid has 1,024 columns and 800,000 rows; the model reads all there are,
// and what is calculated from them.
func TestPastTheGrid(t *testing.T) {
	row := func(f func(c int) string) string {
		var b strings.Builder
		for c := 1; c <= 1500; c++ {
			b.WriteString("<c><v>" + f(c) + "</v></c>")
		}
		return "<row>" + b.String()
	}
	data := bookOf(t, []string{"<sheetData>" + row(strconv.Itoa) + "<c><f>SUM(A1:BER1)</f></c></row>" + row(func(c int) string { return strconv.Itoa(2 * c) }) + `</row><row r="900000"><c r="B900000"><v>7</v></c></row></sheetData><mergeCells><mergeCell ref="BEP3:BER4"/></mergeCells>`})
	out := bookSaid(t, data, "", "BEQ1:BEZ3")
	mustContain(t, "wide", out, "(used A1:BES900000, 900000 rows × 1501 columns)", "| | BEQ | BER | BES |\n", "| 1 | 1499 | 1500 | 1125750 |\n| 2 | 2998 | 3000 |  |\n", "Merged: BEP3:BER4")
	mustContain(t, "tall", bookSaid(t, data, "", "A899999:B900000"), "| 900000 |  | 7 |\n")
}

// packed is a workbook of one sheet as bookOf makes one, quickly: its XML is
// large.
func packed(tb testing.TB, sheet string, parts ...[2]string) []byte {
	small := bookOf(tb, []string{"<sheetData/>"}, parts...)
	zr, err := zip.NewReader(bytes.NewReader(small), int64(len(small)))
	if err != nil {
		tb.Fatal(err)
	}
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	zw.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) { return flate.NewWriter(w, flate.BestSpeed) })
	for _, f := range zr.File {
		if f.Name != "xl/worksheets/sheet1.xml" {
			if err := zw.Copy(f); err != nil {
				tb.Fatal(err)
			}
		}
	}
	w, err := zw.Create("xl/worksheets/sheet1.xml")
	if err != nil {
		tb.Fatal(err)
	}
	if _, err := io.WriteString(w, "<worksheet>"+sheet+"</worksheet>"); err != nil {
		tb.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		tb.Fatal(err)
	}
	return out.Bytes()
}

// Sheets with as many rows as there can be, and with more cells than are kept
// in a file of a few hundred kilobytes, through the tool: within the memory
// and the time their readers have.
func TestDocReadLargestSheets(t *testing.T) {
	ag, _ := accessFixture(t)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, false)
	tall, wide := 1<<20, 80_000
	if raceOn { // (which has no limit of memory, and takes its time)
		tall, wide = tall/16, wide/16
	}
	r := rand.New(rand.NewSource(1))
	var dense strings.Builder
	for range wide {
		dense.WriteString("<row><c><v>" + strconv.Itoa(r.Intn(1e6)) + "</v></c>" + strings.Repeat("<c><v>7</v></c>", 19) + "</row>")
	}
	for name, c := range map[string]struct {
		sheet, rng string
		want       []string
	}{
		"tall.xlsx": {counted(tall), fmt.Sprintf("A%d:C%d", tall-1, tall),
			[]string{fmt.Sprintf("(used A1:B%d, %d rows × 2 columns)", tall, tall), fmt.Sprintf("| %d | %d | %d |\n| %d | %d | %d |\n", tall-1, tall-1, (tall-1)%7, tall, tall, tall%7)}},
		"dense.xlsx": {"<sheetData>" + dense.String() + "</sheetData>", fmt.Sprintf("T%d", wide), []string{fmt.Sprintf("(used A1:T%d, %d rows × 20 columns)", wide, wide), fmt.Sprintf("| %d | 7 |\n", wide)}},
	} {
		upload(t, ag, id, name, mimeXlsx, packed(t, c.sheet))
		run, err := ag.db.getRun(id)
		if err != nil {
			t.Fatal(err)
		}
		begun := time.Now()
		out, err := ag.runDocTool(context.Background(), run, Config{}, "doc_read", map[string]any{"path": name, "range": c.rng})
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		t.Logf("%s: read in %v", name, time.Since(begun))
		mustContain(t, name, out, c.want...)
	}
}

// A large sheet isn't held once it has been said, so that a workbook of
// several takes no more memory than one of them; a sheet further on that
// counts on it has it read again.
func TestPastLargeSheets(t *testing.T) {
	const rows = 60_000 // (of ten cells: 34 MB)
	r := rand.New(rand.NewSource(1))
	var b strings.Builder
	for range rows {
		b.WriteString("<row><c><v>" + strconv.Itoa(r.Intn(1e6)) + "</v></c>" + strings.Repeat("<c><v>7</v></c>", 9) + "</row>")
	}
	data := packed(t, "<sheetData>"+b.String()+"</sheetData>",
		[2]string{"xl/workbook.xml", `<workbook xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="A" r:id="rId1"/><sheet name="B" r:id="rId1"/><sheet name="Sum" r:id="rId9"/></sheets></workbook>`},
		[2]string{"xl/_rels/workbook.xml.rels", `<Relationships><Relationship Id="rId1" Type="http://x/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId9" Type="http://x/worksheet" Target="worksheets/sum.xml"/></Relationships>`},
		[2]string{"xl/worksheets/sum.xml", `<worksheet><sheetData><row r="60000"><c r="J60000"><f>SUM(A!B:B)</f></c></row></sheetData></worksheet>`})
	book, err := openSheets(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	book.forModel = true
	out, err := book.markdown(context.Background(), data, "", "J60000")
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(out, "| 60000 | 7 |"); n != 2 {
		t.Errorf("%d sheets of 2 are read:\n%s", n, out)
	}
	mustContain(t, "the sum", out, "- J60000 =SUM(A!B:B) → 420000\n")
	if d := book.sheets[1].data; d != nil {
		t.Errorf("a sheet of %d MB is still held", d.size()>>20)
	}
}
