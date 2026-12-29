// sheet_format.go — a number as a workbook's number format shows it (D442).
// excelize formats numbers too, but not a zero by its own section (the dash
// of every accounting sheet), no condition ([>=1000]), no K or M, no
// scientific format but one, and dates from 1900 where the workbook counts
// from 1904; and it takes a cell of a workbook for each. This takes the
// format's text (ECMA-376 part 1, 18.8.31, and what Excel does with it).
//
// Two things are not Excel's: a date in the computer's own short format is
// written year-month-day, the same for everybody, and a number without a
// format keeps all its whole digits. Month and day names are English, but
// for a format that names another language (sheet_look.go asks excelize).
package main

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"
)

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
// ("" General). The East Asian dates (27 to 36, 50 to 58) are dates.
func formatCode(id int, own map[int]string) string {
	if c, ok := own[id]; ok {
		if strings.EqualFold(strings.TrimSpace(c), "general") {
			return ""
		}
		return c
	}
	if id >= 27 && id <= 36 || id >= 50 && id <= 58 {
		return builtinFormats[14]
	}
	return builtinFormats[id]
}

// The parts a section of a format is made of.
const (
	fpLiteral byte = iota
	fpDigit        // 0 # ?
	fpPoint
	fpPercent
	fpExp     // E+ or E-
	fpSlash   // of a fraction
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
	group  bool // thousands stand apart
	scale  int  // commas after the last digit: each a thousand less
	digits bool
}

type numFormat struct {
	numbers []*fmtSection
	text    *fmtSection // for a text (nil: as it is)
	date    bool        // some of it is a date or a time
	named   bool        // it writes a month's or a day's name in a language of its own
	conds   bool
}

func parseFormat(code string) *numFormat {
	f := &numFormat{}
	all := []*fmtSection{}
	for rest, more := code, true; more && len(all) < 4; {
		var s *fmtSection
		var lang bool
		s, lang, rest, more = parseSection(rest)
		all = append(all, s)
		f.date = f.date || s.date
		f.named = f.named || lang
		f.conds = f.conds || s.op != ""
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
	return f
}

func hasPart(s *fmtSection, kind byte) bool {
	for _, p := range s.parts {
		if p.kind == kind {
			return true
		}
	}
	return false
}

// parseSection reads a format up to its next semicolon.
func parseSection(code string) (s *fmtSection, lang bool, rest string, more bool) {
	s = &fmtSection{}
	lit := func(t string) {
		if k := len(s.parts) - 1; k >= 0 && s.parts[k].kind == fpLiteral {
			s.parts[k].s += t
			return
		}
		s.parts = append(s.parts, fmtPart{fpLiteral, t})
	}
	r := []rune(code)
	commas := 0 // seen since the last digit
	foreign := false
	for i := 0; i < len(r); i++ {
		c := r[i]
		if c != ',' && strings.ContainsRune("0#?.", c) && commas > 0 && c != '.' {
			s.group, commas = true, 0
		}
		switch {
		case c == ';':
			s.scale = commas
			return s, lang, string(r[i+1:]), true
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
			case strings.Trim(low, "h") == "" || strings.Trim(low, "m") == "" || strings.Trim(low, "s") == "":
				s.date = true
				s.parts = append(s.parts, fmtPart{fpDate, "[" + low[:1] + strconv.Itoa(len(low))})
			case word[0] == '$':
				sign, loc, _ := strings.Cut(word[1:], "-")
				if sign != "" {
					lit(sign)
				}
				if n := strings.ToUpper(loc); n != "" && !strings.HasSuffix(n, "09") && !strings.HasPrefix(n, "F") && !strings.HasPrefix(n, "X-") {
					foreign = true
				}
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
		case c == '.':
			if s.date && i+1 < len(r) && r[i+1] == '0' {
				n := 0
				for i+1 < len(r) && r[i+1] == '0' {
					i, n = i+1, n+1
				}
				s.parts = append(s.parts, fmtPart{fpDate, "." + strconv.Itoa(min(n, 3))})
				continue
			}
			s.parts = append(s.parts, fmtPart{fpPoint, "."})
			s.digits = true
		case c == '%':
			s.parts = append(s.parts, fmtPart{fpPercent, "%"})
		case c == '@':
			s.parts = append(s.parts, fmtPart{fpText, ""})
		case (c == 'E' || c == 'e') && s.digits && i+1 < len(r) && (r[i+1] == '+' || r[i+1] == '-'):
			s.parts = append(s.parts, fmtPart{fpExp, string(r[i+1])})
			i++
		case c == '/' && s.digits && !s.date:
			s.parts = append(s.parts, fmtPart{fpSlash, "/"})
		case (c == 'G' || c == 'g') && strings.EqualFold(string(r[i:min(i+7, len(r))]), "general"):
			s.parts = append(s.parts, fmtPart{fpGeneral, ""})
			i += 6
		case strings.EqualFold(string(r[i:min(i+5, len(r))]), "am/pm"):
			s.date, s.ampm = true, true
			s.parts = append(s.parts, fmtPart{fpDate, "AM"})
			i += 4
		case strings.EqualFold(string(r[i:min(i+3, len(r))]), "a/p"):
			s.date, s.ampm = true, true
			s.parts = append(s.parts, fmtPart{fpDate, string(r[i : i+1])})
			i += 2
		case strings.ContainsRune("ymdhsebgYMDHSEBG", c):
			low := c | 0x20
			j := i
			for j < len(r) && r[j]|0x20 == low {
				j++
			}
			s.date = true
			n := j - i
			s.parts = append(s.parts, fmtPart{fpDate, string(low) + strconv.Itoa(min(n, 9))})
			lang = lang || foreign && (low == 'm' || low == 'd') && n >= 3
			i = j - 1
		default:
			lit(string(c))
		}
	}
	s.scale = commas
	return s, lang, "", false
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

// tooWide is what Excel fills a cell with that can't show its value.
const tooWide = "########"

// number is v as the format shows it.
func (f *numFormat) number(v float64, d1904 bool) (text, ink string) {
	var s *fmtSection
	n, minus := f.numbers, v < 0
	switch {
	case f.conds:
		// the first two may say for what; the last is for all that is left
		for i, x := range n {
			if x.op != "" && x.holds(v) || x.op == "" && (i == len(n)-1 || i == 1 && v < 0 || i == 0 && v > 0 && len(n) > 2) {
				s = x
				break
			}
		}
		if s == nil {
			return tooWide, ""
		}
		if s.op != "" && s.op[0] == '<' && s.than <= 0 || s == n[len(n)-1] && len(n) == 2 && n[0].op[:min(1, len(n[0].op))] == ">" && n[0].than == 0 {
			minus = false
		}
	case len(n) > 2 && v == 0:
		s = n[2]
	case len(n) > 1 && v < 0:
		s, minus = n[1], false
	default:
		s = n[0]
	}
	if s.date {
		text, ok := s.dateText(v, d1904)
		if !ok {
			return tooWide, ""
		}
		return text, s.ink
	}
	if !s.digits {
		out, some := "", false
		for _, p := range s.parts {
			switch p.kind {
			case fpGeneral, fpText:
				out, some = out+generalText(strconv.FormatFloat(math.Abs(v), 'f', -1, 64)), true
			default:
				out += p.s
			}
		}
		if minus && (some || out != "") {
			out = "-" + out
		}
		return out, s.ink
	}
	out, zero := s.numberText(math.Abs(v))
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
// first place takes all that are left.
func fillWhole(p []fmtPart, digits string, group bool) string {
	first := -1
	for i, x := range p {
		if x.kind == fpDigit {
			first = i
			break
		}
	}
	var out []string // backwards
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
	slash := 0
	for i, p := range s.parts {
		if p.kind == fpSlash {
			slash = i
		}
	}
	from := slash // where the places of what is over the line begin
	for from > 0 && s.parts[from-1].kind == fpDigit {
		from--
	}
	whole := s.parts[:from]
	under, tail := s.parts[slash+1:], []fmtPart(nil)
	fixed, wide := 0, 0
	for i, p := range under {
		n := 0
		if p.kind == fpLiteral { // digits that are no place: "/16" is read as a literal and a place or two
			n, _ = strconv.Atoi(strings.TrimSpace(p.s))
		}
		if p.kind != fpDigit && n == 0 {
			under, tail = under[:i], under[i:]
			break
		}
		wide++
	}
	var said string
	for _, p := range under {
		said += p.s
	}
	if n, err := strconv.Atoi(strings.TrimSpace(said)); err == nil && n > 0 {
		fixed = n
	}
	rest, w := v, 0.0
	if countDigits(whole) > 0 {
		w = math.Floor(v)
		rest = v - w
	}
	num, den := 0, fixed
	if fixed > 0 {
		num = int(math.Round(rest * float64(fixed)))
	} else {
		num, den = nearest(rest, int(math.Pow10(min(wide, 6)))-1)
	}
	if countDigits(whole) > 0 && den > 0 && num >= den {
		w, num = w+1, num-den
	}
	d := ""
	if w > 0 {
		d = strconv.FormatFloat(w, 'f', 0, 64)
	}
	over := s.parts[from:slash]
	out := fillWhole(whole, d, s.group)
	if num == 0 && countDigits(whole) > 0 {
		if d == "" {
			out = fillWhole(append(whole[:len(whole):len(whole)], fmtPart{fpDigit, "0"}), "", false)
		}
		out += strings.Repeat(" ", len(over)+1+wide)
	} else {
		under := strconv.Itoa(den)
		out += fillWhole(over, strings.TrimLeft(strconv.Itoa(num), "0"), false) + "/" + under + strings.Repeat(" ", max(0, wide-len(under)))
		if num == 0 {
			out = "0/" + under
		}
	}
	for _, p := range tail {
		out += p.s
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

// --- dates ---------------------------------------------------------------------

// serialDate is the day a workbook counts as n. The first of January 1900 is
// 1, and 1900 had a 29th of February (60), as Lotus 1-2-3 had it.
func serialDate(n int, d1904 bool) (y int, m time.Month, d, weekday int) {
	if d1904 {
		n += 1462
	}
	weekday = (n + 6) % 7
	switch {
	case n == 0:
		return 1900, 1, 0, weekday
	case n == 60:
		return 1900, 2, 29, weekday
	case n < 60:
		n++
	}
	t := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC).AddDate(0, 0, n)
	return t.Year(), t.Month(), t.Day(), weekday
}

const lastDay = 2958465 // the end of the year 9999

func (s *fmtSection) dateText(v float64, d1904 bool) (string, bool) {
	if v < 0 || v >= lastDay+1 || d1904 && v >= lastDay-1461 {
		return "", false
	}
	places := 0
	for _, p := range s.parts {
		if p.kind == fpDate && p.s[0] == '.' {
			places = int(p.s[1] - '0')
		}
	}
	unit := math.Pow10(places)
	ticks := int64(math.Round(v * 86400 * unit)) // whole seconds, or parts of one where they are shown
	secs := ticks / int64(unit)
	frac := ticks % int64(unit)
	y, mon, day, wd := serialDate(int(secs/86400), d1904)
	h, mi, sec := int(secs/3600%24), int(secs/60%60), int(secs%60)
	two := func(n, w int) string {
		if w >= 2 && n < 10 {
			return "0" + strconv.Itoa(n)
		}
		return strconv.Itoa(n)
	}
	var b strings.Builder
	for i, p := range s.parts {
		if p.kind != fpDate {
			b.WriteString(p.s)
			continue
		}
		n := 0
		if len(p.s) > 1 {
			n = int(p.s[len(p.s)-1] - '0')
		}
		switch p.s[0] {
		case 'y', 'e':
			if n <= 2 && p.s[0] == 'y' {
				b.WriteString(two(y%100, 2))
			} else {
				b.WriteString(strconv.Itoa(y))
			}
		case 'b':
			b.WriteString(strconv.Itoa(y + 543))
		case 'm':
			if s.minutes(i) {
				b.WriteString(two(mi, n))
				break
			}
			switch {
			case n <= 2:
				b.WriteString(two(int(mon), n))
			case n == 3:
				b.WriteString(mon.String()[:3])
			case n == 5:
				b.WriteString(mon.String()[:1])
			default:
				b.WriteString(mon.String())
			}
		case 'd':
			switch {
			case n <= 2:
				b.WriteString(two(day, n))
			case n == 3:
				b.WriteString(time.Weekday(wd).String()[:3])
			default:
				b.WriteString(time.Weekday(wd).String())
			}
		case 'h':
			if s.ampm {
				b.WriteString(two((h+11)%12+1, n))
			} else {
				b.WriteString(two(h, n))
			}
		case 's':
			b.WriteString(two(sec, n))
		case '.':
			b.WriteString("." + strings.Repeat("0", max(0, places-len(strconv.FormatInt(frac, 10)))) + strconv.FormatInt(frac, 10))
		case 'A', 'a':
			mark := "AM"
			if h >= 12 {
				mark = "PM"
			}
			if len(p.s) == 1 {
				mark = mark[:1]
			}
			if p.s == "a" {
				mark = strings.ToLower(mark)
			}
			b.WriteString(mark)
		case '[':
			all := map[byte]int64{'h': secs / 3600, 'm': secs / 60, 's': secs}[p.s[1]]
			t := strconv.FormatInt(all, 10)
			b.WriteString(strings.Repeat("0", max(0, n-len(t))) + t)
		}
	}
	return b.String(), true
}

// minutes: the m at i means minutes: an hour comes before it or seconds after.
func (s *fmtSection) minutes(i int) bool {
	for j := i - 1; j >= 0; j-- {
		if p := s.parts[j]; p.kind == fpDate && p.s[0] != 'A' && p.s[0] != 'a' {
			if p.s[0] == 'h' || strings.HasPrefix(p.s, "[h") {
				return true
			}
			break
		}
	}
	for _, p := range s.parts[i+1:] {
		if p.kind == fpDate {
			return p.s[0] == 's' || strings.HasPrefix(p.s, "[s")
		}
	}
	return false
}

// words is a text by the format's section for texts.
func (f *numFormat) words(v string) string {
	if f.text == nil {
		return v
	}
	out := ""
	for _, p := range f.text.parts {
		if p.kind == fpText {
			out += v
		} else {
			out += p.s
		}
	}
	return out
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
