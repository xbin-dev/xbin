package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"math/rand"
	"regexp"
	"strings"
	"testing"

	"golang.org/x/net/html/charset"
)

func csvSaid(t *testing.T, name string, data []byte, offset, limit int) string {
	t.Helper()
	return csvColumns(t, name, data, "", offset, limit)
}

func csvColumns(t *testing.T, name string, data []byte, rng string, offset, limit int) string {
	t.Helper()
	out, err := readCSV(data, name, rng, offset, limit)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func encoded(tb testing.TB, page, s string) []byte {
	tb.Helper()
	e, _ := charset.Lookup(page)
	out, err := e.NewEncoder().Bytes([]byte(s))
	if err != nil {
		tb.Fatal(err)
	}
	return out
}

// The model reads a table as the person sees it: a bank's file in the letters
// of an older Windows, Excel's Unicode text, what a first line says stands
// between the cells, a decimal comma, a quote that nobody doubled.
func TestDocsCSVAsInTheGrid(t *testing.T) {
	const bank = "Bank Łódzki;;\nData;Opis;Kwota\n2026-01-02;Żabka zakupy;-12,50\n"
	want := "2 data row(s), 3 column(s); showing rows 1–2\n\n| Bank Łódzki |  |  |\n| --- | --- | --- |\n| Data | Opis | Kwota |\n| 2026-01-02 | Żabka zakupy | -12,50 |\n"
	for name, data := range map[string][]byte{
		"UTF-8":               []byte(bank),
		"with its mark":       []byte("\uFEFF" + bank),
		"Windows-1250":        encoded(t, "windows-1250", bank),
		"UTF-16":              append([]byte{0xFF, 0xFE}, utf16le(bank)...),
		"UTF-16, unmarked":    utf16le(bank),
		"CR alone":            []byte(strings.ReplaceAll(bank, "\n", "\r")),
		"said in a line":      []byte("sep=;\r\n" + bank),
		"with bars":           []byte(strings.ReplaceAll(bank, ";", "|")),
		"with an end of file": []byte(bank + "\x1a"),
	} {
		want := want
		if name == "Windows-1250" {
			want = strings.Replace(want, "\n\n", "\n\n(the file doesn't say what its letters are in: they are read as windows-1250)\n\n", 1)
		}
		if got := csvSaid(t, "wyciag.csv", data, 0, 0); got != want {
			t.Errorf("%s:\n%s", name, got)
		}
	}
	got := csvSaid(t, "c.csv", []byte("id,comment,score\n1,\"Good\" product,5\n2,\"a, b\",3\n3,He said \"ok\",4\n"), 0, 0)
	mustContain(t, "quotes", got, "3 data row(s), 3 column(s)", `| 1 | "Good" product | 5 |`, "| 2 | a, b | 3 |", `| 3 | He said "ok" | 4 |`)
}

// Rows are counted as they were: the first is the header, an empty line is
// none, a cell over two lines is in one.
func TestDocsCSVRows(t *testing.T) {
	data := []byte("a,b\n\n1,\"x\ny\"\n\n\n2,z,more\n,\n")
	mustContain(t, "rows", csvSaid(t, "t.csv", data, 0, 0), "3 data row(s), 3 column(s); showing rows 1–3\n", "| a | b |  |\n", "| 1 | x y |  |\n| 2 | z | more |\n|  |  |  |\n")
	mustContain(t, "from the second", csvSaid(t, "t.csv", data, 2, 1), "showing rows 2–2\n", "| a | b |  |\n| --- | --- | --- |\n| 2 | z | more |\n\n(more: offset 3)\n")
	for name, c := range map[string]struct {
		data   string
		offset int
		want   string
	}{
		"past the end":     {"a,b\n1,2\n", 9, "1 data row(s), 2 column(s); there is no row 9\n"},
		"a header alone":   {"a,b\n", 0, "0 data row(s), 2 column(s)\n\n| a | b |\n| --- | --- |\n"},
		"nothing":          {"", 0, "(empty)\n"},
		"nothing but ends": {"\n\r\n", 0, "(empty)\n"},
	} {
		if got := csvSaid(t, "t.csv", []byte(c.data), c.offset, 0); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	// what a program writes has as many rows as it wrote
	r := rand.New(rand.NewSource(1))
	bits := []string{"a", "Łódź", `"`, ",", ";", "\n", " ", "1,5", "|", ""}
	for range 500 {
		rows := make([][]string, 1+r.Intn(30))
		cols := 2 + r.Intn(4)
		for i := range rows {
			for range cols {
				rows[i] = append(rows[i], bits[r.Intn(len(bits))]+bits[r.Intn(len(bits))])
			}
		}
		var b bytes.Buffer
		if err := csv.NewWriter(&b).WriteAll(rows); err != nil {
			t.Fatal(err)
		}
		if got, want := csvSaid(t, "t.csv", b.Bytes(), 0, 0), fmt.Sprintf("%d data row(s), %d column(s)", len(rows)-1, cols); !strings.HasPrefix(got, want) {
			t.Fatalf("%q is\n%s\nwant %s", b.String(), got, want)
		}
	}
}

// One answer has the rows it says, and the next goes on where it ended,
// however wide the table is.
func TestDocsCSVRoom(t *testing.T) {
	var b strings.Builder
	b.WriteString("n" + strings.Repeat(",column", 99) + "\n")
	for r := 1; r <= 300; r++ {
		fmt.Fprintf(&b, "row %d.%s\n", r, strings.Repeat(",value", 99))
	}
	for offset, seen := 1, 0; ; {
		got := csvSaid(t, "wide.csv", []byte(b.String()), offset, 0)
		if len(got) > docReadMaxChars {
			t.Fatalf("%d bytes from row %d on", len(got), offset)
		}
		var from, to int
		if _, err := fmt.Sscanf(got, "300 data row(s), 100 column(s); showing rows %d–%d\n", &from, &to); err != nil || from != offset || to < from {
			t.Fatalf("%v: %s", err, clip(got, 200))
		}
		for r := from; r <= to; r++ {
			if seen++; !strings.Contains(got, fmt.Sprintf("| row %d. |", r)) {
				t.Fatalf("row %d isn't among %d–%d", r, from, to)
			}
		}
		offset = to + 1
		if more := fmt.Sprintf("(more: offset %d)", offset); strings.Contains(got, more) != (to < 300) {
			t.Fatalf("after row %d: %s", to, got[len(got)-60:])
		}
		if to == 300 {
			if seen != 300 {
				t.Fatalf("%d rows were shown", seen)
			}
			break
		}
	}
}

// The largest file there may be, in letters that take twice the room once they
// are read, through the tool.
func TestDocReadLargestTable(t *testing.T) {
	ag, _ := accessFixture(t)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, false)
	row, size := encoded(t, "windows-1250", "Żółta gęś;łąka;12,50 zł;2026-01-01\n"), maxBinaryFileBytes
	if raceOn { // (which has no limit of memory either)
		size /= 32
	}
	n := size/len(row) - 1
	upload(t, ag, id, "big.csv", "text/csv", append(encoded(t, "windows-1250", "Imię;Miejsce;Kwota;Dzień\n"), bytes.Repeat(row, n)...))
	run, err := ag.db.getRun(id)
	if err != nil {
		t.Fatal(err)
	}
	out, err := ag.runDocTool(context.Background(), run, Config{}, "doc_read", map[string]any{"path": "big.csv", "offset": float64(n)})
	if err != nil {
		t.Fatal(err)
	}
	mustContain(t, "the last row", out, fmt.Sprintf("%d data row(s), 4 column(s); showing rows %d–%d\n", n, n, n), "| Imię | Miejsce | Kwota | Dzień |", "| Żółta gęś | łąka | 12,50 zł | 2026-01-01 |")
}

// A table wider than an answer is said by a part of its columns, and what says
// so names the next: each column can be reached, with its header and its row.
func TestDocsCSVWide(t *testing.T) {
	const cols = 5000
	var b strings.Builder
	for r := range 4 {
		for c := range cols {
			fmt.Fprintf(&b, "%s%d.%d", []string{"", ","}[min(c, 1)], r, c)
		}
		b.WriteString("\n")
	}
	data, next := []byte(b.String()), regexp.MustCompile(`range ([A-Z]+:[A-Z]+) has the next`)
	seen := 0
	for rng := ""; ; {
		got := csvColumns(t, "wide.csv", data, rng, 2, 0)
		if len(got) > docReadMaxChars {
			t.Fatalf("%q: %d bytes", rng, len(got))
		}
		head, table, _ := strings.Cut(got, "\n\n")
		var rows int
		if _, err := fmt.Sscanf(head, "3 data row(s), 5000 column(s); showing rows 2–%d;", &rows); err != nil || rows < 2 {
			t.Fatalf("%q: %s", rng, head)
		}
		lines := strings.Split(table, "\n")
		for i, r := range []int{0, 2} { // (the header, and the row that was asked for)
			cells := strings.Split(strings.Trim(lines[2*i], "| "), " | ")
			for c := range cells {
				if cells[c] != fmt.Sprintf("%d.%d", r, seen+c) {
					t.Fatalf("%q: column %d of row %d is %q", rng, seen+c, r, cells[c])
				}
			}
			if i > 0 {
				seen += len(cells)
			}
		}
		m := next.FindStringSubmatch(got)
		if m == nil {
			break
		}
		rng = m[1]
	}
	if seen != cols {
		t.Errorf("%d columns of %d were seen", seen, cols)
	}
	mustContain(t, "some columns", csvColumns(t, "t.csv", []byte("a,b,c,d\n1,2,3,4\n5,6\n"), "b:C", 0, 0), "2 data row(s), 4 column(s); showing rows 1–2; columns B:C\n\n| b | c |\n| --- | --- |\n| 2 | 3 |\n| 6 |  |\n")
	mustContain(t, "rows in the range", csvColumns(t, "t.csv", []byte("a,b\n1,2\n"), "A2:A9", 0, 0), "; columns A:A\n\n(offset and limit say which rows are shown, and the range only which columns)\n\n| a |\n")
	mustContain(t, "no range", csvColumns(t, "t.csv", []byte("a,b\n1,2\n"), "all", 0, 0), "showing rows 1–1\n\n(\"all\" names no columns, as C:F does: these are the first)\n\n| a | b |\n")
	mustContain(t, "a column that others have", csvColumns(t, "t.csv", []byte("a,b\n1,2\n3,4,5\n"), "C:C", 0, 1), "3 column(s); showing rows 1–1; columns C:C\n\n(there is nothing in these columns in these rows)\n\n(more: offset 2)\n")
	mustContain(t, "past the last", csvColumns(t, "t.csv", []byte("a,b\n1,2\n"), "C:D", 0, 0), "1 data row(s), 2 column(s); there is no column C\n")
	// (a row far below is wider than those that are shown)
	mustContain(t, "all of what is shown", csvSaid(t, "t.csv", []byte("a,b\n1,2\n3,4,5\n"), 0, 1), "2 data row(s), 3 column(s); showing rows 1–1\n\n| a | b |\n")
}

// A text in an older code page doesn't say which. It is read as the one it
// looks like, that is said, and where it is in neither of the two that are
// known, that its letters are wrong ones: they look like some of a language.
func TestDocsCSVGuessedLetters(t *testing.T) {
	for _, c := range []struct{ page, text, want string }{
		{"windows-1250", "Imię;Miejsce\nŻółć;Łódź\nAnna;Gdańsk\n", "(the file doesn't say what its letters are in: they are read as windows-1250)\n\n| Imię | Miejsce |"},
		{"windows-1252", "Nom;Ville\nZoé;Orléans\n", "(the file doesn't say what its letters are in: they are read as windows-1252)\n\n| Nom | Ville |"},
		{"windows-1251", "Имя;Город\nИван;Москва\n", "(its letters are in a code page that isn't known here: read as windows-1252 they are the wrong ones)\n\n"},
		{"gb2312", "名称;城市\n小明;北京\n", "they are the wrong ones)\n\n"},
		{"windows-1253", "Όνομα;Πόλη\nΓιώργος;Αθήνα\n", "they are the wrong ones)\n\n"},
		{"utf-8", "Имя;Город\nИван;Москва\n", "showing rows 1–1\n\n| Имя | Город |"},
		{"utf-16le", "Имя;Город\nИван;Москва\n", "showing rows 1–1\n\n| Имя | Город |"},
	} {
		mustContain(t, c.page, csvSaid(t, "t.csv", encoded(t, c.page, c.text), 0, 0), c.want)
	}
}

// Both through the tool.
func TestDocReadColumnsOfATable(t *testing.T) {
	read := throughTool(t, "a.csv", "text/csv", encoded(t, "windows-1251", "id;Имя;Город\n1;Иван;Москва\n"))
	mustContain(t, "columns", read(map[string]any{"range": "B:B"}), "1 data row(s), 3 column(s); showing rows 1–1; columns B:B\n\n(its letters are in a code page that isn't known here", "| Èìÿ |\n| --- |\n| Èâàí |\n")
	if raceOn { // (which has no limit of memory)
		return
	}
	one := throughTool(t, "one.csv", "text/csv", bytes.Repeat([]byte(","), 48<<20))
	mustContain(t, "a file without an end of line", one(nil), "0 data row(s), 50331649 column(s); columns A:FAN\n\n|  |  |")
}
