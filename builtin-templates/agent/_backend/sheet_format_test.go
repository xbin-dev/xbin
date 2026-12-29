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
			f := parseFormat(code)
			if got, _ = f.number(v, set == "date1904"); f.named {
				continue // (month names in the format's language are excelize's)
			}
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

func FuzzNumberFormat(f *testing.F) {
	for _, c := range []string{"0.00", `_("$"* #,##0.00_);_("$"* (#,##0.00);_("$"* "-"??_);_(@_)`, "# ??/??", "[h]:mm:ss.000", "##0.0E+0", "[>=1000]0.0,\"K\";0", "yyyy-mm-dd AM/PM", "[$-415]mmmm", "?/16", "\\"} {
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
