package main

import (
	"os"
	"strconv"
	"strings"
	"testing"
)

// The cases came with LibreOffice's answers and what is known of Excel's; the
// spaces a format puts around a number (room for a bracket) don't count.
func TestNumberFormats(t *testing.T) {
	src, err := os.ReadFile("testdata/number_formats.tsv")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, l := range strings.Split(strings.TrimRight(string(src), "\n"), "\n") {
		if strings.HasPrefix(l, "#") {
			continue
		}
		p := append(strings.Split(l, "\t"), "", "")
		set, code, value, want := p[0], p[1], p[2], p[3]
		if strings.EqualFold(value, "true") || strings.EqualFold(value, "false") {
			continue // (no number: shown as it is)
		}
		if id, err := strconv.Atoi(strings.TrimPrefix(code, "id ")); err == nil && strings.HasPrefix(code, "id ") {
			code = formatCode(id, nil)
		} else {
			code = formatCode(0, map[int]string{0: code})
		}
		n++
		var got string
		switch v, isNum := strconv.ParseFloat(value, 64); {
		case isNum != nil || code == "@" || set == "text-sections" && value == "007":
			got = value
			if code != "" {
				got = parseFormat(code).words(value)
			}
		case code == "":
			got = generalText(value)
		default:
			got, _ = parseFormat(code).number(v, set == "date1904")
		}
		if strings.Join(strings.Fields(got), "") != strings.Join(strings.Fields(want), "") {
			t.Errorf("%s: %s of %q is %q, want %q", set, value, p[1], got, want)
		}
	}
	if n < 340 {
		t.Fatalf("only %d cases were read", n)
	}
}

func TestNumberFormatInk(t *testing.T) {
	for _, c := range []struct {
		code string
		v    float64
		text string
		ink  string
	}{
		{"#,##0;[Red]-#,##0", -1234, "-1,234", "#FF0000"},
		{"#,##0;[Red]-#,##0", 1234, "1,234", ""},
		{"[Blue]0;[Color10]-0;[Magenta]0", 0, "0", "#FF00FF"},
		{"[Blue]0;[Color10]-0;[Magenta]0", -3, "-3", "#008000"},
		{`#,##0.00\ "zł";[Red]\-#,##0.00\ "zł"`, -0.5, "-0.50 zł", "#FF0000"},
	} {
		if text, ink := parseFormat(c.code).number(c.v, false); text != c.text || ink != c.ink {
			t.Errorf("%v of %s: %q %q, want %q %q", c.v, c.code, text, ink, c.text, c.ink)
		}
	}
}

type shownCase struct {
	code string
	v    float64
	want string
}

func wantShown(t *testing.T, cases []shownCase) {
	t.Helper()
	for _, c := range cases {
		if got, _ := parseFormat(c.code).number(c.v, false); got != c.want {
			t.Errorf("%v by %s: %q, want %q", c.v, c.code, got, c.want)
		}
	}
}

// Units without quotes, which Excel doesn't take and openpyxl and others
// write: their letters are those of dates.
func TestNumberFormatUnits(t *testing.T) {
	wantShown(t, []shownCase{
		{"0.0 kg", 12.5, "12.5 kg"},
		{"0.0 kg", -3, "-3.0 kg"},
		{"#,##0 USD", 1000, "1,000 USD"},
		{"#,##0 EUR", 45356.5, "45,357 EUR"},
		{"0 m2", 45356.5, "45357 m2"},
		{"0.00 MB;-0.00 MB", -12.5, "-12.50 MB"},
		{"0 days", 3, "3 days"},
		{"0.0E+0 h", 1234, "1.2E+3 h"},
		{"0 h;[h]:mm", -1, "########"}, // (each section is what it is)
		{"mm:ss.00", 0.5 + 1.25/86400, "00:01.25"},
		{"mm:ss,00", 0.5 + 1.25/86400, "00:01,25"}, // the comma of who wrote it
		{"[h]:mm:ss,000", 1.5, "36:00:00,000"},
		{`mm:ss\.00`, 0.5 + 1.25/86400, "00:01.25"},
		{"HH:mm:ss.SSS", 0.5 + 1.25/86400, "12:00:01.250"}, // Java's and C#'s
		{"HH:mm:ss.fff", 0.5 + 1.25/86400, "12:00:01.250"},
		{"yyyy-mm-dd 00:00:00", 45356.5, "45356.5"}, // a date and a number: neither
		{"d/m/yyyy 0:00", 45356.5, "45356.5"},
		{"[h]:mm 0", 45356.5, "45356.5"},
		{"0 mmbbl", 45356.5, "45357 mmbbl"},
		{"Stk. 0", 12.4, "Stk. 12"},
		{"USD #,##0.0", 1234.5, "USD 1,234.5"},
		{"[h]:mm:ss.000", 1.5, "36:00:00.000"},
		{"m\\/d\"th\"", 45356, "3/5th"},
	})
	if f := parseFormat("0.0 kg"); f.date {
		t.Error("0.0 kg is taken for a date")
	}
	if got := parseFormat("0;0;0;@ kg").words("ten"); got != "ten kg" {
		t.Errorf("a text with a unit: %q", got)
	}
}

// A minus is the number's, unless the section is for numbers below zero alone.
func TestNumberFormatConditions(t *testing.T) {
	wantShown(t, []shownCase{
		{`[<>0]0.0;"-"`, -1500, "-1500.0"},
		{`[<>0]0.0;"-"`, 0, "-"},
		{`[<-1000]0.0,"K";0`, -1500, "-1.5K"},
		{`[<-1000]-0.0,"K";0`, -1500, "-1.5K"},
		{`[<-1000](0.0,"K");0`, -1500, "(1.5K)"},
		{`[>=1000]#,##0,"K";[Red]-#,##0;0`, -1500, "-1,500"},
		{`[>=1000]#,##0,"K";[<=-1000]-#,##0,"K";0`, -1500, "-2K"},
		{`[>=1000]#,##0,"K";[<=-1000]-#,##0,"K";0`, -12, "-12"},
		{`0.0;[Red][<0]-0.0`, 0, "0.0"},
		{`0.0;[Red][<0]-0.0`, 12, "12.0"},
		{`0.0;[Red][<0]-0.0`, -12, "-12.0"},
		{`0.0;[>100]0`, -5, "-5.0"},
		{`[<0](0.0);0.0`, -5, "(5.0)"},
		{`[<=0]0.0;0.00`, -5, "5.0"}, // (written for those: Excel and LibreOffice show it so)
		{`[>=0]0.0;(0.0)`, -5, "(5.0)"},
		{`[>100]0.0;0.00`, -5, "-5.00"},
		{`[=0]"-";0.0`, -5, "-5.0"},
		{`[=0]"-";[<0](0.0);0.0`, -5, "(5.0)"},
		{`[>=1000000]0.0,,"M";[>=1000]0.0,"K";0`, -2500, "-2500"},
		{`[<10]"low";"high"`, -5, "low"},
		{`[>10]"high";"low"`, -5, "low"},
		{`"n/a"`, -5, "-n/a"},
		{`[<0]0;[>10]0`, 5, "########"},   // nothing in it is for 5
		{`[>=1000]0.0,"K"`, 12.5, "12.5"}, // (alone, it leaves the others without a format)
		{`[>=1000]0.0,"K"`, -5, "-5"},
	})
}

// A format has to have no place before the point for a number to have a whole
// part: .00 and .0% are written for ratios, and hold more than that.
func TestNumberFormatWithoutWholePlaces(t *testing.T) {
	wantShown(t, []shownCase{
		{".00", 1234.5, "1234.50"},
		{".00", -12.5, "-12.50"},
		{".00", 0.5, ".50"},
		{".00", 0, ".00"},
		{".0%", 0.125, "12.5%"},
		{".0%", 0.005, ".5%"},
		{"$.00", 12.5, "$12.50"},
		{`_($* .00_);_($* (.00)`, -12.5, " $(12.50)"},
		{".##", 1234.5, "1234.5"},
		{".0,", 1234567, "1234.6"},
		{".00E+00", 1234.5, "1.23E+03"},
	})
}

// Java writes 0.00E0 for 0.00E-0. As a letter among the places it made 12345.7
// a number of eight more digits: 12345.67E8.
func TestNumberFormatExponents(t *testing.T) {
	wantShown(t, []shownCase{
		{"0.00E0", 12345.678, "1.23E4"},
		{"0.00E0", 0.00012, "1.20E-4"},
		{"##0.##E0", 12345.678, "12.35E3"},
		{"0.00E+00", 12345.678, "1.23E+04"},
		{"0.00E-00", 12345.678, "1.23E04"},
		{`0"E"0`, 45, "4E5"}, // (in quotes it is a letter)
	})
}

// What is after a fraction isn't part of it, and a slash that isn't between
// two places makes none.
func TestNumberFormatFractions(t *testing.T) {
	wantShown(t, []shownCase{
		{`# ?/8\"`, 12.5, `12 4/8"`},
		{`# ??/16" in"`, 3.0625, "3  1/16 in"},
		{`(# ?/4)`, 2.75, "(2 3/4)"},
		{`# ?/8\"`, 12, `12    "`},
		{`# ?/8"%"`, 0.999, "1    %"},
		{`"$"?/?`, 0, "$0/1"},
		{`"No. "?/4`, 0, "No. 0/4"},
		{`0 ?/?`, 0, "0    "},
		{`# ?/?`, 0, "0    "},
		{`?/8`, 1e18, tooWide},
		{`0.0" km"/"h"`, 12.5, "12.5 km/h"},
		{"0.00 €/kg", 12.5, "12.50 €/kg"},
		{"#,##0 USD/m2", 1234.4, "1,234 USD/m2"},
		{`0/"x"`, 12.6, "13/x"},
		{`0\/8`, 7, "7/8"},
	})
}

func TestNumberFormatPercent(t *testing.T) {
	wantShown(t, []shownCase{
		{"General%", 0.4, "40%"},
		{"General%", -0.125, "-12.5%"},
		{`General" of all"`, 0.4, "0.4 of all"},
	})
}

// The formats of Asian programs that a file names by number alone.
func TestEastAsianFormats(t *testing.T) {
	for _, c := range []struct {
		id   int
		v    float64
		want string
	}{
		{32, 0.5677, "13:37"},
		{33, 45356.5677, "13:37:29"},
		{31, 45356.5677, "2024-03-05"},
		{34, 0.5677, "13:37"},
		{55, 45356.5677, "2024-03-05 13:37"},
		{59, 1234.5, "1235"},
		{62, 1234.5, "1,234.50"},
		{63, 1234.5, "1234.5"}, // (nobody's)
		{67, 0.5, "50%"},
		{71, 45356.5677, "2024-03-05"},
		{74, 45356.5677, "Mar-24"},
		{76, 45356.5677, "13:37:29"},
		{79, 1.5, "36:00:00"},
		{81, 45356.5677, "2024-03-05"},
		{82, 1234.5, "1234.5"},
	} {
		got := generalText(strconv.FormatFloat(c.v, 'f', -1, 64))
		if code := formatCode(c.id, nil); code != "" {
			got, _ = parseFormat(code).number(c.v, false)
		}
		if got != c.want {
			t.Errorf("format %d of %v: %q, want %q", c.id, c.v, got, c.want)
		}
	}
	wantShown(t, []shownCase{
		{`[$-804]上午/下午h"时"mm"分"`, 45356.5677, "下午1时37分"},
		{`yyyy/m/d(aaa)`, 45356, "2024/3/5(Tue)"},
		{`[$-411]m"月"d"日"(aaa)`, 45356, "3月5日(火)"},
	})
}

// A format longer than Excel takes is none: one of a million zeros took as
// many steps for every cell.
func TestNumberFormatLength(t *testing.T) {
	long := map[int]string{200: "0." + strings.Repeat("0", maxFormat), 201: `0"` + strings.Repeat("ż", maxFormat-3) + `"`}
	if got := formatCode(200, long); got != "" {
		t.Errorf("a format of %d characters is taken", len(long[200]))
	}
	if got := formatCode(201, long); got == "" {
		t.Error("a format of 255 characters isn't taken")
	}
}

// @@@… says a cell's text two hundred times: 3 KB of a file with a long one
// kept its reader busy until it was ended.
func TestNumberFormatRepeats(t *testing.T) {
	f := parseFormat(strings.Repeat("@", maxFormat))
	long := strings.Repeat("x", 4*viewMaxText)
	if got := f.words(long); got != long {
		t.Errorf("a long text is %d bytes, was %d", len(got), len(long))
	}
	if got := f.words("ab"); got != strings.Repeat("ab", maxFormat) {
		t.Errorf("a short one: %q", got)
	}
	if got := parseFormat(`"<"@"/"@">"`).words("ab"); got != "<ab/ab>" {
		t.Errorf("one said twice: %q", got)
	}
	wantShown(t, []shownCase{{"@ @", -1.5, "-1.5 1.5"}, {`General" of "General`, 2, "2 of 2"}})
}

func FuzzNumberFormat(f *testing.F) {
	for _, c := range []string{"0.00", `_("$"* #,##0.00_);_("$"* (#,##0.00);_("$"* "-"??_);_(@_)`, "# ??/??", "[h]:mm:ss.000", "##0.0E+0", "[>=1000]0.0,\"K\";0", "yyyy-mm-dd AM/PM", "[$-415]mmmm", "?/16", "\\", "[<-5]0.0 kg;[$-pl-PL]d mmmm", "General%;aaaa"} {
		f.Add(c, 1234.5)
	}
	f.Fuzz(func(t *testing.T, code string, v float64) {
		if len(code) > 255 { // (what Excel takes)
			return
		}
		p := parseFormat(code)
		if s, _ := p.number(v, false); len(s) > 8000 {
			t.Fatalf("%q of %v is %d bytes", code, v, len(s))
		}
		p.words(code)
	})
}

// A format sheet_write is given goes into the file as Excel takes it.
func TestSoundFormat(t *testing.T) {
	for in, want := range map[string]string{
		"0.0 kg":                    `0.0 "kg"`,
		"#,##0 USD;-#,##0 USD":      `#,##0 "USD";-#,##0 "USD"`,
		"0.00 zł":                   `0.00 "zł"`,
		`0.0x`:                      `0.0"x"`,
		"0.0 km/h":                  `0.0 "km/h"`,
		"#,##0.00 USD/kg;-0 USD/kg": `#,##0.00 "USD/kg";-0 "USD/kg"`,
		"0.0 l/100 km":              `0.0 "l/100 km"`,
		"0.00 m/s²":                 `0.00 "m/s²"`,
		"0 °C":                      `0 "°C"`,
		"# ?/? in":                  `# ?/? "in"`,
		"0 a/":                      `0 "a/"`,
		"0 kg/m2":                   `0 "kg/m2"`,
		"0 szt.":                    `0 "szt."`,
		"Rs.#,##0.00":               `"Rs."#,##0.00`,
		"0.00 W/(m·K)":              `0.00 "W/"("m·K")`,
		"0 USD / month":             `0 "USD" \/ "month"`,
		`0 "USD"/"kg"`:              `0 "USD"\/"kg"`,
		"0 / 5":                     `0 \/ "5"`,
		"0 of 100":                  `0 "of" "100"`,
		"# ??/100":                  "# ??/100",
		"# ?/16 in":                 `# ?/16 "in"`,
		"0/0":                       "0/0",
		"+48 ### ### ###":           `+"48" ### ### ###`,
		"Q0":                        `"Q"0`,
		"PM10: 0":                   `"PM10": 0`,
		"€#,##0.00":                 "€#,##0.00",
		"0 ‰":                       `0 "‰"`,
		"yyyy/mm/dd hh:mm":          "yyyy/mm/dd hh:mm",
		"yyyy年m月d日 h時":              `yyyy"年"m"月"d"日" h"時"`,
		"d.m.yyyy г.":               `d.m.yyyy "г".`,
		"dd/mm/yyyy":                "dd/mm/yyyy",
		"yyyy-mm-dd UTC/GMT":        `yyyy-mm-dd "UTC/GMT"`,
		"[>=1000]0.0,K;0":           `[>=1000]0.0,"K";0`,
		"yyyy-mm-ddThh:mm:ss":       `yyyy-mm-dd"T"hh:mm:ss`,
		"hh:mm Uhr":                 `hh:mm "Uhr"`,
		"HH:mm:ss.SSS":              "HH:mm:ss.000",
		"[s].ff":                    "[s].00",
		`#,##0.00 "zł"`:             `#,##0.00 "zł"`,
		"0.00E+00":                  "0.00E+00",
		"General":                   "General",
		`General" pcs"`:             `General" pcs"`,
		"d mmmm yyyy":               "d mmmm yyyy",
		"DD.MM.YYYY":                "DD.MM.YYYY",
		"h:mm AM/PM":                "h:mm AM/PM",
		"[$€-407]#,##0.00;[Red]-0":  "[$€-407]#,##0.00;[Red]-0",
		`_(* #,##0_);_(* "-"_)`:     `_(* #,##0_);_(* "-"_)`,
		`0\m`:                       `0\m`,
		"@":                         "@",
		`0 "kg`:                     `0 "kg"`,
		"":                          "",
	} {
		if got := soundFormat(in); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}
