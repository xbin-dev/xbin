package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"math/rand"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"golang.org/x/net/html/charset"
)

// tableRows are the rows of a table as they are shown, every cell of them.
func tableRows(t *testing.T, name, data string) ([][]string, *sheetData) {
	t.Helper()
	b, err := openTable(context.Background(), []byte(data), name)
	if err != nil {
		t.Fatal(err)
	}
	_, pages, err := wholeOf(context.Background(), b, nil)
	if err != nil {
		t.Fatal(err)
	}
	rows := [][]string{}
	for _, p := range pages[0] {
		for _, r := range p.Cells {
			line := []string{}
			for _, c := range r {
				if c == nil {
					line = append(line, "")
				} else {
					line = append(line, c.Text)
				}
			}
			rows = append(rows, line)
		}
	}
	return rows, b.sheets[0].data
}

type tableCase struct{ name, data, want string } // want: cells by |, rows by lines

func wantTables(t *testing.T, ext string, cases []tableCase) {
	t.Helper()
	for _, c := range cases {
		rows, _ := tableRows(t, "t"+ext, c.data)
		want := [][]string{}
		for _, l := range strings.Split(c.want, "\n") {
			line := []string{}
			if l != "" {
				line = strings.Split(l, "|")
			}
			want = append(want, line)
		}
		if !reflect.DeepEqual(rows, want) {
			t.Errorf("%s:\n got %q\nwant %q", c.name, rows, want)
		}
	}
}

func TestTableSeparator(t *testing.T) {
	wantTables(t, ".csv", []tableCase{
		{"decimal commas, no headings", "2024-01-02;12,50;100,00\n2024-01-03;-3,75;96,25\n", "2024-01-02|12,50|100,00\n2024-01-03|-3,75|96,25"},
		{"commas in the headings", "Kwota netto, PLN;Kwota brutto, PLN\n100,50;123,62\n200,00;246,00\n", "Kwota netto, PLN|Kwota brutto, PLN\n100,50|123,62\n200,00|246,00"},
		{"a title first", "Report\nRegion;Q1;Q2\nNorth;1,5;2,5\n", "Report\nRegion|Q1|Q2\nNorth|1,5|2,5"},
		{"a title with a comma", "Sales report, March 2024\nRegion;Q1;Q2\nNorth;1,5;2,5\n", "Sales report, March 2024\nRegion|Q1|Q2\nNorth|1,5|2,5"},
		{"semicolons in a list", "Ann,x;y,5\nBob,z;w,6\n", "Ann|x;y|5\nBob|z;w|6"},
		{"tabs", "a\tb\n1,5\t2\n", "a|b\n1,5|2"},
		{"bars", "a|b,c|d\n1|2,5|3\n", "a|b,c|d\n1|2,5|3"},
		{"thousands", "a;1,234;b\nc;5,678;d\n", "a|1,234|b\nc|5,678|d"},
		{"one column", "name\nann\nbob\n", "name\nann\nbob"},
		{"a line that says it", "sep=;\na;b\n1,5;2\n", "a|b\n1,5|2"},
		{"in quotes", "\"sep=\t\"\r\na,b\tc\r\n", "a,b|c"},
		// one column of figures, whose comma is no separator
		{"one column with its name", "Betrag\n12,50\n1.234,00\n3,75\n", "Betrag\n12,50\n1.234,00\n3,75"},
		{"one column of money", "12,50 zł\n3,75 zł\n", "12,50 zł\n3,75 zł"},
		{"one column of cents", "12,50\n3,05\n", "12,50\n3,05"},
		{"one column of thousands", "Amount\n1,234\n999\n12,345\n", "Amount\n1,234\n999\n12,345"},
		{"two columns of figures", "1,5\n2,5\n3,7\n", "1|5\n2|5\n3|7"},
		{"two columns, points for decimals", "3061.40,4799\n44,6208\n", "3061.40|4799\n44|6208"},
		{"two columns, their names", "x,y\n1,2\n", "x|y\n1|2"},
		{"a title over dates", "Report\n02.07.2000,30771\n08.05.2000,10172\n", "Report\n02.07.2000|30771\n08.05.2000|10172"},
	})
	long := "Betrag\n" + strings.Repeat("1.234,50\n", tableSample/8) // (its beginning ends within a row)
	if rows, _ := tableRows(t, "t.csv", long); len(rows[1]) != 1 {
		t.Errorf("a long column: %q", rows[1])
	}
	wantTables(t, ".tsv", []tableCase{
		{"tabs among commas", "1\tHello, world, again\n2\tOne, two\n", "1|Hello, world, again\n2|One, two"},
	})
}

func TestTableQuotes(t *testing.T) {
	wantTables(t, ".csv", []tableCase{
		{"text after a quote", "id,comment,score\n1,\"Good\" product,5\n2,Bad,3\n3,He said \"ok\",4\n4,fine,2\n", "id|comment|score\n1|\"Good\" product|5\n2|Bad|3\n3|He said \"ok\"|4\n4|fine|2"},
		{"the next cell in quotes", "1,\"Good\" product,\"Bad\",5\n", `1|"Good" product|Bad|5`},
		{"inches", "bolt,5\"\nnut,6\" x 3\"\n", "bolt|5\"\nnut|6\" x 3\""},
		{"a quote that never ends", "bolt,\"5\nnut,6\nwasher,7\n", "bolt|\"5\nnut|6\nwasher|7"},
		{"one that begins another cell", "bolt,\"5\nnut,\"6\nwasher,\"7\"\n", "bolt|\"5\nnut|\"6\nwasher|7"},
		{"quotes nobody doubled", "1,\"He said \"hi, you\" there\",5\n", `1|He said "hi, you" there|5`},
		{"doubled", "\"a \"\"q\"\" b\",\"\"\"\",\"\",x\n", `a "q" b|"||x`},
		{"blanks around them", "a, \"b, c\" , d\n", "a|b, c| d"},
		{"blanks in them", "\" keep \",  lead,trail  \n", " keep |  lead|trail  "},
	})
	rows, _ := tableRows(t, "t.csv", "\"first\r\nline\",b\r\n\"x\ny\",2\r\n")
	if want := [][]string{{"first\nline", "b"}, {"x\ny", "2"}}; !reflect.DeepEqual(rows, want) {
		t.Errorf("lines within a cell: %q", rows)
	}
}

// R and MySQL write a quote within a cell as \", which elsewhere is the end of
// a cell that ends in a backslash.
func TestTableBackslashes(t *testing.T) {
	wantTables(t, ".csv", []tableCase{
		{"before quotes", "name,n\n\"Datsun \\\"710\\\", red\",5\n\"say \\\"hi\\\"\",6\n", "name|n\nDatsun \"710\", red|5\nsay \"hi\"|6"},
		{"doubled at the end", "1,\"O\\\"Brien, Pat\",\\N\n2,\"C:\\\\dir\\\\\",5\n", "1|O\"Brien, Pat|\\N\n2|C:\\\\dir\\\\|5"},
		{"of folders", "path,size\n\"C:\\Users\\\",12\n\"E:\\a, b\\\",7\n", "path|size\nC:\\Users\\|12\nE:\\a, b\\|7"},
		{"without quotes", "a\\,b\nc\\,d\n", "a\\|b\nc\\|d"},
	})
}

// A row's number is its line's, as in a spreadsheet.
func TestTableRows(t *testing.T) {
	wantTables(t, ".csv", []tableCase{
		{"empty lines", "a,b\n\n1,2\n\n\n3,4\n\n", "a|b\n\n1|2\n\n\n3|4"},
		{"CR alone", "a,b\r1,2\r\r3,4\r", "a|b\n1|2\n\n3|4"},
		{"CR LF", "a,b\r\n1,2\r\n\r\n3,4", "a|b\n1|2\n\n3|4"},
		{"rows of any length", "a,b,c\n1\n,,\n,x\n", "a|b|c\n1\n\n|x"},
		{"where DOS ends a file", "a,b\n1,2\n\x1a", "a|b\n1|2"},
		{"zeros", "a,b\n1\x00,2\n", "a|b\n1|2"},
	})
}

func TestTableEncodings(t *testing.T) {
	const polish = "Imię;Kwota\nŁukasz;12,50 zł\nŻółć;3\n"
	want := "Imię|Kwota\nŁukasz|12,50 zł\nŻółć|3"
	in := func(page, s string) string {
		e, _ := charset.Lookup(page)
		out, err := e.NewEncoder().Bytes([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	units := func(little bool) string {
		var b strings.Builder
		for _, u := range utf16.Encode([]rune(polish)) {
			hi, lo := byte(u>>8), byte(u)
			if little {
				hi, lo = lo, hi
			}
			b.WriteByte(hi)
			b.WriteByte(lo)
		}
		return b.String()
	}
	wantTables(t, ".csv", []tableCase{
		{"UTF-8", polish, want},
		{"UTF-8 with its mark", "\uFEFF" + polish, want},
		{"UTF-16", "\xFF\xFE" + units(true), want},
		{"UTF-16 from the other end", "\xFE\xFF" + units(false), want},
		{"UTF-16 without its mark", units(true), want},
		{"UTF-16 without it, from the other end", units(false), want},
		{"Windows-1250", in("windows-1250", polish), want},
		{"Windows-1250, Czech", in("windows-1250", "město;částka\nPříbram;5\n"), "město|částka\nPříbram|5"},
		{"Windows-1250, a currency alone", in("windows-1250", "a;12,50 zł\nb;3\n"), "a|12,50 zł\nb|3"},
		{"Windows-1252", in("windows-1252", "Name;Preis\nMüller;12,50 €\n“q”;5\n"), "Name|Preis\nMüller|12,50 €\n“q”|5"},
		{"Windows-1252, signs", in("windows-1252", "size;price\n5 m³;£5\nnº 7;¥9\n"), "size|price\n5 m³|£5\nnº 7|¥9"},
		{"Windows-1252, French", in("windows-1252", "élève;où\nmère;5\n"), "élève|où\nmère|5"},
		{"Windows-1252, Danish", in("windows-1252", "Århus;5\nKøbenhavn;ærø\n"), "Århus|5\nKøbenhavn|ærø"},
		{"Windows-1252, Spanish", in("windows-1252", "¿Qué?;año\n¿Cómo?;5\n"), "¿Qué?|año\n¿Cómo?|5"},
		{"Windows-1250, letters both pages have", in("windows-1250", "Müller;Kraków\nMüller;Łódź\nMüller;5\n"), "Müller|Kraków\nMüller|Łódź\nMüller|5"},
		{"Windows-1252, Catalan", in("windows-1252", "això;què\nplaça número;5\n"), "això|què\nplaça número|5"},
		{"Windows-1250, Hungarian", in("windows-1250", "Ödön;Szűcs\nGyőr;5\n"), "Ödön|Szűcs\nGyőr|5"},
		{"Windows-1250, Slovene", in("windows-1250", "račun;žička\nčas;5\n"), "račun|žička\nčas|5"},
		{"Windows-1250, one Czech word", in("windows-1250", "a;b\nčástka;5\n"), "a|b\nčástka|5"},
		{"UTF-8 with a bad byte", "Imię,Miasto\nŁukasz,Łódź\nbad\xff,x\n", "Imię|Miasto\nŁukasz|Łódź\nbad\uFFFD|x"},
	})
}

func TestTableHeadings(t *testing.T) {
	for _, c := range []struct {
		name, data string
		row        int
	}{
		{"words over figures", "Region,Q1\nNorth,5\n", 1},
		{"words over dates", "Name,Since\nAnn,2024-01-02\n", 1},
		{"names over names", "Anna,Kowalska,Warsaw\nJan,Nowak,Gdynia\nEwa,Lis,Radom\n", 0},
		{"a figure in the first row", "Ann,5\nBob,6\n", 0},
		{"a date in the first row", "2024-01-02,x\n2024-01-03,5\n", 0},
		{"figures under nothing", "Ann,\nBob,6\n", 0},
		{"after a title", "Report\n\nRegion,Q1\nNorth,5\n", 3},
		{"one column", "amount\n5\n7\n", 0},
		{"after whose it is", "Konto,DE12 5001\nStand,\"1,50\"\n\nDay,Name,Text,Sum\n2024-01-02,Ann,x,5\n", 4},
		{"over rows with more", "Day,Sum\n2024-01-02,5,a,b,c\n", 1},
		{"after names of another table", "PLN,in,out\nx,5,6\n\nDay,What,Whose,Kind,Sum\n2024-01-02,a,b,c,5\n", 4},
	} {
		_, d := tableRows(t, "t.csv", c.data)
		// (the first row is frozen; one below others stays in sight alone, once it is reached)
		stays := d.Head
		if reflect.DeepEqual(d.Freeze, []int{0, 1}) {
			stays++
		}
		if stays != c.row || len(d.heads) != min(c.row, 1) || c.row > 0 && d.heads[0][1] != c.row || d.Head > 0 && d.Freeze != nil {
			t.Errorf("%s: headings in %v, frozen %v, %d stays, want row %d", c.name, d.heads, d.Freeze, d.Head, c.row)
		}
	}
}

// No text makes the splitter go over the same part again and again.
func TestTableTakesNoLonger(t *testing.T) {
	const size = 4 << 20
	for name, s := range map[string]string{
		"empty quotes with more after them": `""x,`,
		"after blanks":                      `""x,  `,
		"quotes that open":                  `"a,`,
		"on lines of their own":             "\"\n",
		"doubled, on lines":                 "\"\"\"\"\n\"\",",
		"blanks after a quote":              `"` + strings.Repeat(" ", 500),
		"nothing":                           ",",
		"backslashes":                       `"\",`,
		"backslashes and quotes":            `""\",`,
	} {
		data := []byte("x,\"5\\\"b\"\n" + strings.Repeat(s, size/len(s)))
		t0 := time.Now()
		if _, err := openTable(context.Background(), data, "t.csv"); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		for r := (cellReader{text: string(data), sep: ',', slash: true}); r.at < len(r.text); {
			r.next()
		}
		if took := time.Since(t0); took > 3*time.Second {
			t.Errorf("%s: %v for %d bytes", name, took, len(data))
		}
	}
}

// What a program writes as it should is read back as it was, whatever is in
// the cells.
func TestTableRoundTrip(t *testing.T) {
	bits := []string{"a", "Łódź", `"`, `""`, ",", ";", "\t", "|", "\n", " ", "1,5", `x"y`, `",`, `";`, "\n\"", "'"}
	r := rand.New(rand.NewSource(1))
	for range 5000 {
		want := make([][]string, 1+r.Intn(4))
		cols := 1 + r.Intn(4)
		for i := range want {
			want[i] = make([]string, cols)
			for c := range want[i] {
				for range r.Intn(4) {
					want[i][c] += bits[r.Intn(len(bits))]
				}
			}
		}
		var b bytes.Buffer
		w := csv.NewWriter(&b)
		w.Comma, w.UseCRLF = rune(",;\t|"[r.Intn(4)]), r.Intn(2) == 0
		if err := w.WriteAll(want); err != nil {
			t.Fatal(err)
		}
		var got [][]string
		for cr := (&cellReader{text: b.String(), sep: byte(w.Comma)}); cr.at < len(cr.text); {
			row := []string{}
			for last := false; !last; {
				var v string
				v, last = cr.next()
				row = append(row, v)
			}
			got = append(got, row)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%q is read as\n %q, and was\n %q", b.String(), got, want)
		}
	}
}

// What a program writes as it should is read as it was written, whatever is in
// it: a backslash before a quote says how others write one only where a table
// isn't right without that.
func TestTableAsWritten(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	bits := []string{"a", "Łódź", `"`, `""`, ",", ";", "\n", " ", "1,5", "|", "", "\t", `\`, `\"`, `C:\dir\`, "5\"", "\r\n"}
	for range 4000 {
		rows := make([][]string, 1+r.Intn(8))
		cols := 1 + r.Intn(4)
		for i := range rows {
			for range cols {
				rows[i] = append(rows[i], bits[r.Intn(len(bits))]+bits[r.Intn(len(bits))]+bits[r.Intn(len(bits))])
			}
		}
		var b strings.Builder
		w := csv.NewWriter(&b)
		w.Comma = []rune(",;\t|")[r.Intn(4)]
		if err := w.WriteAll(rows); err != nil {
			t.Fatal(err)
		}
		c := newCellReader("sep="+string(w.Comma)+"\n"+b.String(), "t.csv")
		for i, row := range rows {
			for k, want := range row {
				got, last := c.next()
				if got != lineEnds.Replace(want) || last != (k == cols-1) {
					t.Fatalf("%q: cell %d of row %d is %q, want %q", b.String(), k, i, got, want)
				}
			}
		}
		if c.at != len(c.text) {
			t.Fatalf("%q: there is more: %q", b.String(), c.text[c.at:])
		}
	}
}
