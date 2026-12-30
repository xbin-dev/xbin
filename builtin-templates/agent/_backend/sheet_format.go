// sheet_format.go — a number as a workbook's number format shows it (D442).
// excelize formats numbers too, but not a zero by its own section (the dash
// of every accounting sheet), no condition ([>=1000]), no K or M, no
// scientific format but one, and dates from 1900 where the workbook counts
// from 1904; and it takes a cell of a workbook for each. This takes the
// format's text (ECMA-376 part 1, 18.8.31, and what Excel does with it).
// Dates and times are sheet_dates.go's.
//
// Some things are not Excel's: a date in the computer's own short format is
// written year-month-day, the same for everybody, a number without a format
// keeps all its whole digits, and one below zero keeps its minus unless the
// format has a section for such numbers alone. Month and day names are
// English, but for a format that names another language.
package main

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
)

const maxFormat = 255 // characters: what Excel takes for one

// builtinFormats are the formats a file names by number alone.
var builtinFormats = map[int]string{
	1: "0", 2: "0.00", 3: "#,##0", 4: "#,##0.00",
	5: `"$"#,##0_);("$"#,##0)`, 6: `"$"#,##0_);[Red]("$"#,##0)`, 7: `"$"#,##0.00_);("$"#,##0.00)`, 8: `"$"#,##0.00_);[Red]("$"#,##0.00)`,
	9: "0%", 10: "0.00%", 11: "0.00E+00", 12: "# ?/?", 13: "# ??/??",
	14: "yyyy-mm-dd", 15: "d-mmm-yy", 16: "d-mmm", 17: "mmm-yy", 18: "h:mm AM/PM", 19: "h:mm:ss AM/PM", 20: "h:mm", 21: "h:mm:ss", 22: "yyyy-mm-dd hh:mm",
	37: "#,##0_);(#,##0)", 38: "#,##0_);[Red](#,##0)", 39: "#,##0.00_);(#,##0.00)", 40: "#,##0.00_);[Red](#,##0.00)",
	41: `_(* #,##0_);_(* (#,##0);_(* "-"_);_(@_)`, 42: `_("$"* #,##0_);_("$"* (#,##0);_("$"* "-"_);_(@_)`,
	43: `_(* #,##0.00_);_(* (#,##0.00);_(* "-"??_);_(@_)`, 44: `_("$"* #,##0.00_);_("$"* (#,##0.00);_("$"* "-"??_);_(@_)`,
	45: "mm:ss", 46: "[h]:mm:ss", 47: "mm:ss.0", 48: "##0.0E+0", 49: "@",
}

// formatCode is the text of format id: the file's own, else the built-in
// ("" General). 27 to 36 and 50 to 58 are those of the programs of East Asia,
// and which one a number names is another in each country: a date in all of
// them, a time in all of them (32, 33), or a date here and a time there. Those
// are shown as what the value is: below 1 it has no day. 59 to 81 are Thai
// programs' names for some of the first (ECMA-376 part 1, 18.8.30).
func formatCode(id int, own map[int]string) string {
	if c, ok := own[id]; ok {
		if strings.EqualFold(strings.TrimSpace(c), "general") || len(c) > maxFormat && utf8.RuneCountInString(c) > maxFormat {
			return ""
		}
		return c
	}
	switch {
	case id == 32 || id == 33:
		return builtinFormats[id-12]
	case id == 34 || id == 35 || id == 52 || id == 53 || id == 55 || id == 56:
		return "[<1]h:mm;yyyy-mm-dd hh:mm"
	case id >= 27 && id <= 36 || id >= 50 && id <= 58:
		return builtinFormats[14]
	case id >= 59 && id <= 81:
		return builtinFormats[[]int{1, 2, 3, 4, 0, 0, 0, 0, 9, 10, 12, 13, 14, 15, 16, 17, 20, 21, 22, 45, 46, 47, 14}[id-59]]
	}
	return builtinFormats[id]
}

// The parts a section of a format is made of.
const (
	fpLiteral byte = iota
	fpDigit        // 0 # ?
	fpPoint
	fpPercent
	fpExp     // E, and what is after it: + asks for the sign of a positive one too
	fpSlash   // of a fraction, with what is under it where the format says so (16)
	fpText    // @
	fpGeneral // the word
	fpDate    // y m d h s, A/P
)

type fmtPart struct {
	kind byte
	s    string // a literal's text; a digit's 0, # or ?; a date's letters
}

// fmtSection is what a format says for some of the numbers.
type fmtSection struct {
	parts  []fmtPart
	ink    string
	op     string // of its condition: < <= > >= = <> ("" none)
	than   float64
	date   bool
	ampm   bool
	lang   uint16 // what its months and days are named in (langOf)
	group  bool   // thousands stand apart
	scale  int    // commas after the last digit: each a thousand less
	digits bool
}

type numFormat struct {
	numbers []*fmtSection
	text    *fmtSection // for a text (nil: as it is)
	date    bool        // some of it is a date or a time
	steady  bool        // of two numbers on one side of zero, the larger is never shown shorter
	work    int         // about how much it is to write a number by it, in parts
}

func parseFormat(code string) *numFormat {
	f := &numFormat{}
	all := []*fmtSection{}
	for rest, more := []rune(code), true; more && len(all) < 4; {
		s, n := parseSection(rest, true)
		if s.date && (hasPart(s, fpDigit) || hasPart(s, fpText) || len(all) == 3) {
			// (0.0 kg, #,##0 USD, @ kg: no date, which has no places for digits. Excel wants such letters in quotes, others write them so)
			both := s.surelyDate() && len(all) < 3
			if s, n = parseSection(rest, false); both { // yyyy-mm-dd 00:00:00 can't be shown either way: 45357 would be 04:53:57
				s.parts, s.digits = []fmtPart{{kind: fpGeneral}}, false
			}
		}
		all = append(all, s)
		f.date = f.date || s.date
		if more = n < len(rest); more {
			rest = rest[n+1:]
		}
	}
	f.numbers = all
	if n := len(all); n == 4 {
		f.numbers, f.text = all[:3], all[3]
	} else if last := all[n-1]; hasPart(last, fpText) {
		f.text = last
		if n > 1 {
			f.numbers = all[:n-1]
		}
	}
	f.steady = !slices.ContainsFunc(f.numbers, func(s *fmtSection) bool { return !s.steady() })
	for _, s := range f.numbers {
		for _, p := range s.parts {
			if f.work++; p.kind == fpGeneral || p.kind == fpText {
				f.work += generalWork
			}
		}
	}
	return f
}

// steady: how long a number is depends on its digits before the point alone.
func (s *fmtSection) steady() bool {
	part := false
	for _, p := range s.parts {
		switch {
		case p.kind == fpPoint:
			part = true
		case p.kind == fpDigit && p.s == "#" && part, p.kind == fpDate, p.kind == fpGeneral, p.kind == fpText, p.kind == fpExp, p.kind == fpSlash:
			return false
		}
	}
	return s.op == ""
}

func hasPart(s *fmtSection, kind byte) bool {
	for _, p := range s.parts {
		if p.kind == kind {
			return true
		}
	}
	return false
}

var partOfSecond = regexp.MustCompile(`[sS\]][.,](?:S{1,3}|f{1,3})`)

// soundFormat is a format as a file has to hold it: letters that only stand
// there (0.0 kg, #,##0 USD, yyyy-mm-ddThh:mm) are in quotes. Models write
// them without, and Excel calls a workbook with such a format damaged.
func soundFormat(code string) string {
	r := []rune(code)
	var out strings.Builder
	for i := 0; ; i++ {
		s, n := parseSection(r[i:], true)
		n = min(n, len(r)-i) // (a quote that isn't closed)
		part, dates := r[i:i+n], s.date && (!hasPart(s, fpDigit) && !hasPart(s, fpText) || s.surelyDate())
		if dates { // .SSS and .fff are Java's and C#'s
			part = []rune(partOfSecond.ReplaceAllStringFunc(string(part), func(f string) string { return f[:1] + "." + strings.Repeat("0", len(f)-2) }))
		}
		quoteLetters(&out, part, dates)
		if i += n; i >= len(r) {
			return out.String()
		}
		out.WriteByte(';')
	}
}

func quoteLetters(out *strings.Builder, r []rune, dates bool) {
	digits := false // the number has begun
	last := rune(0) // what came before, but for spaces
	parts := false  // that was the line of a fraction
	for i := 0; i < len(r); {
		c, n := r[i], 1 // n: how many characters stay as they are
		is := func(w string) bool { return strings.EqualFold(string(r[i:min(i+len(w), len(r))]), w) }
		to := func(end rune) int {
			if k := slices.Index(r[i+1:], end); k >= 0 {
				return k + 2
			}
			return len(r) - i
		}
		only := false // it only stands there
		switch {
		case c == '"':
			if n = to('"'); n == 1 || r[i+n-1] != '"' { // (it isn't closed)
				out.WriteString(string(r[i:]) + `"`)
				return
			}
		case c == '[':
			n = to(']')
		case c == '\\' || c == '_' || c == '*' || digits && (c == 'E' || c == 'e') && i+1 < len(r) && (r[i+1] == '+' || r[i+1] == '-'):
			n = min(2, len(r)-i)
		case is("general"):
			n = 7
		case dates && is("am/pm"):
			n = 5
		case dates && is("a/p"):
			n = 3
		case dates && strings.ContainsRune("ymdhsebgYMDHSEBG", c):
		case ofUnit(c):
			only = true
		case dates:
		case c == '/':
			only = !isPlace(last) || !partFollows(r[i+1:])
		case c >= '1' && c <= '9': // (5 of 100)
			only = !parts
		}
		if only {
			if n = unitLen(r[i:], dates); n == 1 && c == '/' {
				out.WriteString(`\/`)
			} else {
				out.WriteString(`"` + string(r[i:i+n]) + `"`)
			}
		} else {
			digits = digits || isPlace(c)
			out.WriteString(string(r[i : i+n]))
		}
		if parts = c == '/' && !only || parts && c >= '0' && c <= '9'; c != ' ' {
			last = c
		}
		i += n
	}
}

// ofUnit: c has to be in quotes. (Signs of money, spaces and most of what is
// on a keyboard need none.)
func ofUnit(c rune) bool {
	return unicode.IsLetter(c) || c == '|' || c == '`' || c >= 0x80 && !unicode.IsSpace(c) && !unicode.Is(unicode.Sc, c)
}

// isPlace: c is a place for a digit.
func isPlace(c rune) bool { return c == '0' || c == '#' || c == '?' }

// partFollows: after a / comes the lower part of a fraction, ?/? or ?/16, not
// what a number is of, 3 / 5.
func partFollows(r []rune) bool {
	for i, c := range r {
		if c != ' ' {
			return isPlace(c) || i == 0 && c >= '1' && c <= '9'
		}
	}
	return false
}

// unitLen is how long that is which r begins with and only stands there. What
// is beside its letters belongs to them: km/h, USD/kg, l/100 km, m2, szt. By
// itself a slash would make a fraction of the number, a point its decimals.
func unitLen(r []rune, dates bool) int {
	if dates && len(r) > 1 && strings.EqualFold(string(r[:2]), "th") { // (yyyy-mm-ddThh:mm)
		return 1
	}
	digit := func(i int) bool { return i < len(r) && r[i] >= '0' && r[i] <= '9' }
	n := 0
	for n < len(r) {
		switch c := r[n]; {
		case dates && n > 0 && r[n-1] >= 0x80 && strings.ContainsRune("ymdhsYMDHS", c): // (yyyy年m月d日)
			return n
		case ofUnit(c), c == '/' && (!dates || n+1 < len(r) && ofUnit(r[n+1])), c == '.' && !dates && n > 0:
			n++
		case digit(n) && c != '0' && !dates:
			per := n > 0 && r[n-1] == '/'
			for digit(n) {
				n++
			}
			if per && n+1 < len(r) && r[n] == ' ' && ofUnit(r[n+1]) {
				n++
			}
		default:
			return max(n, 1)
		}
	}
	return n
}

// surelyDate: its letters are no unit, which has none of a date's twice over
// (mm, bbl, USD), but a day, or a time, and more of it.
func (s *fmtSection) surelyDate() bool {
	n := 0
	for _, p := range s.parts {
		if p.kind != fpDate {
			continue
		}
		if p.s[0] == '[' || p.s[0] == 'y' && p.s[1] > '2' {
			return true
		}
		if strings.IndexByte("ymdhs", p.s[0]) >= 0 && p.s[1] > '1' {
			n++
		}
	}
	return n > 1
}

// ofSecond is how many places of a second r begins with, and how long that is:
// .000, or after the seconds also ,000 and \.000, and .SSS and .fff, as Java
// and C# write it. (0: it is something else)
func (s *fmtSection) ofSecond(r []rune) (places, end int) {
	k, at := len(s.parts)-1, 0
	after := k >= 0 && s.parts[k].kind == fpDate && (s.parts[k].s[0] == 's' || strings.HasPrefix(s.parts[k].s, "[s"))
	if after && r[0] == '\\' {
		at = 1
	}
	if !s.date || at+1 >= len(r) || r[at] != '.' && (r[at] != ',' || !after) || r[at+1] != '0' && (!after || !strings.ContainsRune("sSfF", r[at+1])) {
		return 0, 0
	}
	for end = at + 1; end < len(r) && r[end] == r[at+1]; end++ {
		places++
	}
	return places, end
}

// parseSection reads a format up to its next semicolon, which is at end.
// dates: the letters of a date and a time are its parts, not letters.
func parseSection(r []rune, dates bool) (s *fmtSection, end int) {
	s = &fmtSection{}
	lit := func(t string) {
		if k := len(s.parts) - 1; k >= 0 && s.parts[k].kind == fpLiteral {
			s.parts[k].s += t
			return
		}
		s.parts = append(s.parts, fmtPart{fpLiteral, t})
	}
	commas := 0 // seen since the last digit
	i := 0
	for ; i < len(r) && r[i] != ';'; i++ {
		c := r[i]
		if strings.ContainsRune("0#?", c) && commas > 0 {
			s.group, commas = true, 0
		}
		if places, end := s.ofSecond(r[i:]); places > 0 {
			point := "."
			if c == ',' {
				point = ","
			}
			s.parts = append(s.parts, fmtPart{fpDate, point + strconv.Itoa(min(places, 3))})
			i += end - 1
			continue
		}
		switch {
		case c == '"':
			j := i + 1
			for j < len(r) && r[j] != '"' {
				j++
			}
			lit(string(r[i+1 : min(j, len(r))]))
			i = j
		case c == '\\' || c == '!':
			if i++; i < len(r) {
				lit(string(r[i]))
			}
		case c == '_':
			i++
			lit(" ")
		case c == '*':
			i++
		case c == '[':
			j := i + 1
			for j < len(r) && r[j] != ']' {
				j++
			}
			word := string(r[i+1 : min(j, len(r))])
			i = j
			switch low := strings.ToLower(word); {
			case word == "":
			case dates && (strings.Trim(low, "h") == "" || strings.Trim(low, "m") == "" || strings.Trim(low, "s") == ""):
				s.date = true
				s.parts = append(s.parts, fmtPart{fpDate, "[" + low[:1] + strconv.Itoa(len(low))})
			case word[0] == '$':
				sign, loc, _ := strings.Cut(word[1:], "-")
				if sign != "" {
					lit(sign)
				}
				s.lang = langOf(loc)
			case strings.ContainsRune("<>=", rune(word[0])):
				s.op = word[:1]
				if len(word) > 1 && strings.ContainsRune("=>", rune(word[1])) {
					s.op = word[:2]
				}
				s.than = xmlFloat(strings.TrimSpace(word[len(s.op):]))
			default:
				s.ink = formatInk(low)
			}
		case c == '0' || c == '#' || c == '?':
			s.digits = true
			s.parts = append(s.parts, fmtPart{fpDigit, string(c)})
		case c == ',':
			if s.digits && !s.date {
				commas++
			} else {
				lit(",")
			}
		case c == '.' && !s.digits && (i+1 == len(r) || !strings.ContainsRune("0#?", r[i+1])): // (Stk. 0)
			lit(".")
		case c == '.':
			s.parts = append(s.parts, fmtPart{fpPoint, "."})
			s.digits = true
		case c == '%':
			s.parts = append(s.parts, fmtPart{fpPercent, "%"})
		case c == '@':
			s.parts = append(s.parts, fmtPart{fpText, ""})
		case (c == 'E' || c == 'e') && s.digits && i+1 < len(r) && strings.ContainsRune("+-0#", r[i+1]):
			s.parts = append(s.parts, fmtPart{fpExp, string(r[i+1])})
			if r[i+1] == '+' || r[i+1] == '-' { // (0.00E0 is Java's way to write 0.00E-0)
				i++
			}
		case c == '/' && s.digits && !s.date:
			// between two places it is a fraction's; anywhere else a letter: 0.0" km"/"h"
			j := i + 1
			for j < len(r) && r[j] == ' ' {
				j++
			}
			under := j
			if j < len(r) && r[j] >= '1' && r[j] <= '9' { // (parts of a kind the format names itself: # ?/16)
				for j < len(r) && r[j] >= '0' && r[j] <= '9' {
					j++
				}
			}
			if k := len(s.parts) - 1; k < 0 || s.parts[k].kind != fpDigit || hasPart(s, fpSlash) || j == under && (j == len(r) || !strings.ContainsRune("0#?", r[j])) {
				lit("/")
				continue
			}
			s.parts = append(s.parts, fmtPart{fpSlash, string(r[under:j])})
			i = j - 1
		case (c == 'G' || c == 'g') && strings.EqualFold(string(r[i:min(i+7, len(r))]), "general"):
			s.parts = append(s.parts, fmtPart{fpGeneral, ""})
			i += 6
		case dates && strings.EqualFold(string(r[i:min(i+5, len(r))]), "am/pm"):
			s.date, s.ampm = true, true
			s.parts = append(s.parts, fmtPart{fpDate, "AM"})
			i += 4
		case dates && strings.EqualFold(string(r[i:min(i+3, len(r))]), "a/p"):
			s.date, s.ampm = true, true
			s.parts = append(s.parts, fmtPart{fpDate, string(r[i : i+1])})
			i += 2
		case dates && string(r[i:min(i+5, len(r))]) == "上午/下午":
			s.date, s.ampm = true, true
			s.parts = append(s.parts, fmtPart{fpDate, "P"})
			i += 4
		case dates && strings.ContainsRune("ymdhsebgYMDHSEBG", c), dates && strings.EqualFold(string(r[i:min(i+3, len(r))]), "aaa"):
			low := c | 0x20
			j := i
			for j < len(r) && r[j]|0x20 == low {
				j++
			}
			if low == 'a' { // (a day's name, in the programs of East Asia)
				low = 'd'
			}
			s.date = true
			s.parts = append(s.parts, fmtPart{fpDate, string(low) + strconv.Itoa(min(j-i, 9))})
			i = j - 1
		default:
			lit(string(c))
		}
	}
	s.scale = commas
	return s, i
}

var inkNames = map[string]string{"white": "#FFFFFF", "red": "#FF0000", "green": "#00FF00", "blue": "#0000FF", "yellow": "#FFFF00", "magenta": "#FF00FF", "cyan": "#00FFFF"}

func formatInk(word string) string {
	if n, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(word, "color"))); err == nil && n >= 2 && n <= 56 {
		return hexColour(excelize.IndexedColorMapping[n+7])
	}
	return inkNames[word]
}

func (s *fmtSection) holds(v float64) bool {
	switch s.op {
	case "<":
		return v < s.than
	case "<=":
		return v <= s.than
	case ">":
		return v > s.than
	case ">=":
		return v >= s.than
	case "=":
		return v == s.than
	case "<>":
		return v != s.than
	}
	return true
}

// pick is the section of a format that is for v; nil: none is. The first two
// may say for what they are. Without that the first is for what is above zero
// (and for zero, where there are no three), the second for what is below (or
// for all that the first leaves), and the third for the rest.
func (f *numFormat) pick(v float64) *fmtSection {
	n := f.numbers
	switch {
	case n[0].op != "" && n[0].holds(v), n[0].op == "" && (len(n) == 1 || v > 0 || v == 0 && len(n) == 2):
		return n[0]
	case len(n) > 1 && (n[1].op != "" && n[1].holds(v) || n[1].op == "" && (v < 0 || len(n) == 2)):
		return n[1]
	case len(n) > 2 && n[2].holds(v):
		return n[2]
	}
	// (none of them holds: one that has no condition takes it)
	if i := slices.IndexFunc(n, func(s *fmtSection) bool { return s.op == "" }); i >= 0 {
		return n[i]
	}
	return nil
}

func (f *numFormat) showsDate(v float64) bool {
	s := f.pick(v)
	return s != nil && s.date
}

// ownMinus: section s of the format says by itself that a number is below
// zero, since it is for such numbers alone. Any other keeps the number's
// minus, also where another program drops it (LibreOffice shows -5 as 5.0 by
// [>100]0;0.0): without it the number is another one.
func (f *numFormat) ownMinus(s *fmtSection) bool {
	n := f.numbers
	below := s.op == "<" || s.op == "<="
	switch {
	case !hasPart(s, fpDigit) && !hasPart(s, fpGeneral) && !hasPart(s, fpText) && slices.ContainsFunc(n, func(x *fmtSection) bool { return x.op != "" }):
		return true // a word for some numbers: [<10]"low";"high"
	case below && s.than < 0: // (some such formats write a minus and some don't)
		return slices.ContainsFunc(s.parts, func(p fmtPart) bool { return p.kind == fpLiteral && strings.ContainsAny(p.s, "-−–(") })
	case s.op != "":
		return below && s.than == 0
	case len(n) < 2 || s != n[1]:
		return false
	}
	return len(n) > 2 || n[0].op == "" || n[0].op[0] == '>' && n[0].than == 0
}

// tooWide is what Excel fills a cell with that can't show its value.
const tooWide = "########"

// number is v as the format shows it.
func (f *numFormat) number(v float64, d1904 bool) (text, ink string) {
	s := f.pick(v)
	if s == nil && len(f.numbers) == 1 { // (a format for some numbers alone: the others are without one)
		return generalText(strconv.FormatFloat(v, 'f', -1, 64)), ""
	}
	if s == nil {
		return tooWide, ""
	}
	minus := v < 0 && !f.ownMinus(s)
	if s.date && v < 0 && (!d1904 || s.ofDay()) {
		return tooWide, "" // (there is a time below zero only where days are counted from 1904, and no day)
	}
	v = math.Abs(v)
	if s.date {
		text, ok := s.dateText(v, d1904)
		if !ok {
			return tooWide, ""
		}
		if minus {
			text = "-" + text
		}
		return text, s.ink
	}
	if !s.digits {
		for _, p := range s.parts {
			if p.kind == fpPercent {
				v *= 100
			}
		}
		plain := ""
		if hasPart(s, fpGeneral) || hasPart(s, fpText) {
			plain = generalText(strconv.FormatFloat(v, 'f', -1, 64))
		}
		out := s.around(plain)
		if minus && out != "" {
			out = "-" + out
		}
		return out, s.ink
	}
	out, zero := s.numberText(v)
	if minus && !zero {
		out = "-" + out
	}
	return out, s.ink
}

// decimal is a value of 15 digits, as Excel holds it, rounded to n places:
// its digits before and after the point.
func decimal(v float64, places int) (whole, part string) {
	m, e, _ := strings.Cut(strconv.FormatFloat(v, 'e', 14, 64), "e")
	d := []byte(strings.Replace(m, ".", "", 1))
	exp, _ := strconv.Atoi(e)
	point := exp + 1 // where the point stands among the digits
	for point <= 0 {
		d, point = append([]byte{'0'}, d...), point+1
	}
	for len(d) < point+places+1 {
		d = append(d, '0')
	}
	keep := point + places
	up := d[keep] >= '5'
	d = d[:keep]
	for i := keep - 1; up && i >= 0; i-- {
		if d[i] == '9' {
			d[i] = '0'
			continue
		}
		d[i]++
		up = false
	}
	if up {
		d, point = append([]byte{'1'}, d...), point+1
	}
	return strings.TrimLeft(string(d[:point]), "0"), string(d[point:])
}

// numberText is v (not negative) by a section with digits in it; zero: all
// of what it shows of the number is 0.
func (s *fmtSection) numberText(v float64) (out string, zero bool) {
	for _, p := range s.parts {
		if p.kind == fpPercent {
			v *= 100
		}
	}
	for range s.scale {
		v /= 1000
	}
	if v > 1e300 {
		return tooWide, false
	}
	// what is before the point, after it, in the exponent
	var before, after, exp []fmtPart
	var sign string
	at := 0
	for _, p := range s.parts {
		switch {
		case p.kind == fpSlash:
			return s.fraction(v)
		case p.kind == fpPoint && at == 0:
			at = 1
		case p.kind == fpExp && at < 2:
			at, sign = 2, p.s
		case at == 0:
			before = append(before, p)
		case at == 1:
			after = append(after, p)
		default:
			exp = append(exp, p)
		}
	}
	point := at >= 1 && hasPart(s, fpPoint)
	places := countDigits(after)
	if at < 2 {
		whole, part := decimal(v, places)
		out = fillWhole(before, whole, s.group)
		if point {
			out += "."
		}
		return out + fillPart(after, part), whole == "" && strings.Trim(part, "0") == ""
	}
	e, step := 0, max(1, countDigits(before))
	if v > 0 {
		m, x, _ := strings.Cut(strconv.FormatFloat(v, 'e', 14, 64), "e")
		_ = m
		e, _ = strconv.Atoi(x)
		if step > 1 {
			e = int(math.Floor(float64(e)/float64(step))) * step
		}
	}
	scaled := func() (string, string) { return decimal(v/math.Pow(10, float64(e)), places) }
	whole, part := scaled()
	if len(whole) > step {
		e += step
		whole, part = scaled()
	}
	out = fillWhole(before, whole, false)
	if point {
		out += "."
	}
	out += fillPart(after, part) + "E"
	if e < 0 {
		out += "-"
	} else if sign == "+" {
		out += "+"
	}
	return out + fillWhole(exp, strings.TrimLeft(strconv.Itoa(max(e, -e)), "0"), false), v == 0
}

func countDigits(p []fmtPart) (n int) {
	for _, x := range p {
		if x.kind == fpDigit {
			n++
		}
	}
	return n
}

// fillWhole puts digits into the places before a point, from the right; the
// first place takes all that are left. A format without one there (.00, .0%)
// still shows the whole of a number: 12.5 is 12.50.
func fillWhole(p []fmtPart, digits string, group bool) string {
	first := slices.IndexFunc(p, func(x fmtPart) bool { return x.kind == fpDigit })
	var out []string // backwards
	if first < 0 {
		out = append(out, digits)
	}
	n := 0
	put := func(d string) {
		if group && n > 0 && n%3 == 0 && d != " " {
			out = append(out, ",")
		}
		out = append(out, d)
		n++
	}
	for i := len(p) - 1; i >= 0; i-- {
		if p[i].kind != fpDigit {
			out = append(out, p[i].s)
			continue
		}
		switch k := len(digits); {
		case k > 0:
			put(digits[k-1:])
			digits = digits[:k-1]
		case p[i].s == "0":
			put("0")
		case p[i].s == "?":
			put(" ")
		}
		if i == first {
			for k := len(digits); k > 0; k-- {
				put(digits[k-1 : k])
			}
			digits = ""
		}
	}
	var b strings.Builder
	for i := len(out) - 1; i >= 0; i-- {
		b.WriteString(out[i])
	}
	return b.String()
}

// fillPart puts digits into the places after a point; zeros at the end are
// left out where the format doesn't ask for them.
func fillPart(p []fmtPart, digits string) string {
	last := len(strings.TrimRight(digits, "0"))
	var b strings.Builder
	n := 0
	for _, x := range p {
		if x.kind != fpDigit {
			b.WriteString(x.s)
			continue
		}
		switch {
		case n < last || x.s == "0":
			b.WriteByte(digits[n])
		case x.s == "?":
			b.WriteByte(' ')
		}
		n++
	}
	return b.String()
}

// fraction is v by a format like "# ?/?" or "# ?/8".
func (s *fmtSection) fraction(v float64) (string, bool) {
	slash := slices.IndexFunc(s.parts, func(p fmtPart) bool { return p.kind == fpSlash })
	from, to := slash, slash+1 // of the places over the line, and of those under it
	for from > 0 && s.parts[from-1].kind == fpDigit {
		from--
	}
	for to < len(s.parts) && s.parts[to].kind == fpDigit {
		to++
	}
	whole, over := s.parts[:from], s.parts[from:slash]
	mixed := countDigits(whole) > 0 // the whole ones stand before it: 1 1/2, and not 3/2
	fixed, _ := strconv.Atoi(s.parts[slash].s)
	wide := len(s.parts[slash].s) + to - slash - 1
	rest, w := v, 0.0
	if mixed {
		w = math.Floor(v)
		rest = v - w
	}
	if rest*float64(max(fixed, 1)) > 1e15 {
		return tooWide, false
	}
	num, den := 0, fixed
	if fixed > 0 {
		num = int(math.Round(rest * float64(fixed)))
	} else {
		num, den = nearest(rest, int(math.Pow10(min(wide, 6)))-1)
	}
	if mixed && num >= den {
		w, num = w+1, num-den
	}
	out := ""
	if mixed {
		d := ""
		if w > 0 || num == 0 {
			d = strconv.FormatFloat(w, 'f', 0, 64)
		}
		out = fillWhole(whole, d, s.group)
	} else {
		out = fillWhole(whole, "", false)
	}
	if mixed && num == 0 {
		out += strings.Repeat(" ", len(over)+1+wide)
	} else {
		under := strconv.Itoa(den)
		out += fillWhole(over, strconv.Itoa(num), false) + "/" + under + strings.Repeat(" ", max(0, wide-len(under)))
	}
	for _, p := range s.parts[to:] {
		if p.kind != fpDigit {
			out += p.s
		}
	}
	return out, num == 0 && w == 0
}

// nearest is the fraction closest to v whose denominator is at most most.
func nearest(v float64, most int) (num, den int) {
	most = max(most, 1)
	n0, d0, n1, d1 := 0, 1, 1, 0
	x := v
	for range 64 {
		a := math.Floor(x)
		if a > 1e9 {
			break
		}
		n2, d2 := int(a)*n1+n0, int(a)*d1+d0
		if d2 > most {
			// a shorter step may still come nearer
			k := (most - d0) / max(d1, 1)
			n2, d2 = k*n1+n0, k*d1+d0
			if d2 > 0 && math.Abs(float64(n2)/float64(d2)-v) < math.Abs(float64(n1)/float64(max(d1, 1))-v) {
				return n2, d2
			}
			break
		}
		n0, d0, n1, d1 = n1, d1, n2, d2
		if math.Abs(x-a) < 1e-9 {
			break
		}
		x = 1 / (x - a)
	}
	if d1 == 0 {
		return int(math.Round(v)), 1
	}
	return n1, d1
}

// words is a text by the format's section for texts.
func (f *numFormat) words(v string) string {
	if f.text == nil || len(f.text.parts) == 1 && f.text.parts[0].kind == fpText {
		return v
	}
	return f.text.around(v)
}

// around is v with what the section says before and after it. It can say v two
// hundred times over: no more often than a cell may be long.
func (s *fmtSection) around(v string) string {
	var b strings.Builder
	for _, p := range s.parts {
		switch {
		case p.kind != fpText && p.kind != fpGeneral:
			b.WriteString(p.s)
		case b.Len() < maxFormat || b.Len()+len(v) <= viewMaxText:
			b.WriteString(v)
		}
	}
	return b.String()
}

// generalText is a number without a format: a whole one with all its digits,
// another in at most eleven characters, as Excel does in a cell that is wide
// enough.
func generalText(v string) string {
	f, err := strconv.ParseFloat(v, 64)
	a := math.Abs(f)
	if err != nil {
		return v
	}
	if f == 0 {
		return "0"
	}
	if f == math.Trunc(f) && a < 1e15 {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	sign := ""
	if f < 0 {
		sign = "-"
	}
	if a < 1e15 && a >= 1e-4 {
		whole := len(strconv.FormatFloat(math.Trunc(a), 'f', 0, 64))
		w, p := decimal(a, max(0, 10-whole))
		if w == "" {
			w = "0"
		}
		if p = strings.TrimRight(p, "0"); p != "" {
			w += "." + p
		}
		return sign + w
	}
	if s := strconv.FormatFloat(a, 'f', -1, 64); a < 1 && len(s) <= 11 {
		return sign + s
	}
	m, e, _ := strings.Cut(strconv.FormatFloat(a, 'E', 5, 64), "E")
	return sign + strings.TrimSuffix(strings.TrimRight(m, "0"), ".") + "E" + e
}
