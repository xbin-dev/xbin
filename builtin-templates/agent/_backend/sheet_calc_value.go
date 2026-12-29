// sheet_calc_value.go — the values formulas work with (D442), and what Excel
// makes of one where it wants another kind: a number of a text, a text of a
// number; which of two comes first, and when two are the same.
//
// Every number says how far Excel's own may be from it (off). Most are the
// same to the last bit: Excel adds and multiplies as this computer does. But
// in which order it adds up a column isn't known, nor how its logarithms are
// rounded, and what is left when such numbers cancel out is noise. A question
// whose answer depends on it (is the difference 0? the whole part of 2.99…9?)
// has no result.
package main

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	vEmpty byte = iota // a cell with nothing in it, an argument left empty
	vNumber
	vText
	vBool
	vError
	vArea  // a reference: cells that weren't looked at
	vArray // values in rows and columns
)

type calcVal struct {
	kind byte
	n    float64 // a number; TRUE is 1
	off  float64 // how far Excel's number may be from n, either way
	s    string  // a text; an error's name
	a    *calcArray
}

// calcArea is a block of cells of a sheet.
type calcArea struct {
	s              *calcSheet
	c1, r1, c2, r2 int32
}

func (a calcArea) single() bool { return a.c1 == a.c2 && a.r1 == a.r2 }
func (a calcArea) rows() int    { return int(a.r2-a.r1) + 1 }
func (a calcArea) cols() int    { return int(a.c2-a.c1) + 1 }

// calcArray is what a reference names, or the values of an array, row by row.
type calcArray struct {
	at   calcArea
	more []calcArea // further ones, of a union or of several sheets

	rows, cols int // of an array: how many v has
	// tail: so many rows follow the last one, each the same: below what a
	// sheet holds, a whole column is a million empty cells
	tail int
	v    []calcVal
}

// gapV is an argument left empty, F(1,,2). Most functions take it for an
// empty cell.
var gapV = calcVal{off: 1}

func numV(n float64) calcVal { return calcVal{kind: vNumber, n: n} }

// aboutV is a number that Excel may have a digit or two at the end
// differently.
func aboutV(n float64) calcVal { return calcVal{kind: vNumber, n: n, off: math.Abs(n) * 0x1p-51} }
func textV(s string) calcVal   { return calcVal{kind: vText, s: s} }
func errV(s string) calcVal    { return calcVal{kind: vError, s: s} }
func boolV(b bool) calcVal {
	if b {
		return calcVal{kind: vBool, n: 1}
	}
	return calcVal{kind: vBool}
}

const (
	errNull  = "#NULL!"
	errDiv   = "#DIV/0!"
	errValue = "#VALUE!"
	errRef   = "#REF!"
	errNum   = "#NUM!"
	errNA    = "#N/A"
)

// near: two numbers that differ, but only in digits nobody sees. Whether
// Excel finds them the same depends on what it is doing.
func near(x, y float64) bool {
	return x != y && math.Abs(x-y) <= max(math.Abs(x), math.Abs(y))*0x1p-44
}

// --- numbers of texts ------------------------------------------------------------------

const (
	isNumberText byte = iota
	noNumberText
	perhapsNumberText // a date, an amount of money: it depends on whose computer reads it
)

// textNumber is the number Excel takes a text for: digits, a point, an
// exponent, a percent sign, and dates and times as every computer reads them.
func textNumber(s string, d1904 bool) (float64, byte) {
	t := strings.Trim(s, " ")
	if t == "" || len(t) > 64 {
		return 0, noNumberText
	}
	p := strings.TrimSuffix(t, "%")
	if isNumber(p) && isDigitText(p) {
		if countSignificant(p) > 15 {
			return 0, perhapsNumberText
		}
		n, _ := strconv.ParseFloat(p, 64)
		if len(p) < len(t) {
			n /= 100
		}
		return n, isNumberText
	}
	if n, ok := isoTextSerial(t, d1904); ok {
		return n, isNumberText
	}
	if !strings.ContainsAny(t, "0123456789") {
		if strings.IndexFunc(t, func(r rune) bool { return r > 127 && unicode.IsNumber(r) }) >= 0 {
			return 0, perhapsNumberText
		}
		return 0, noNumberText
	}
	// letters that no date, no time and no amount has make it a text for certain
	for _, w := range strings.FieldsFunc(t, func(r rune) bool { return !unicode.IsLetter(r) }) {
		low := strings.ToLower(w)
		clock := slices.Contains([]string{"a", "p", "am", "pm", "e"}, low) && !strings.HasPrefix(t, w)
		if isASCII(w) && !monthLike(low) && !clock && !(len(w) == 3 && w == strings.ToUpper(w)) {
			return 0, noNumberText
		}
	}
	return 0, perhapsNumberText
}

// isDigitText: "5", "+.5", "1E3"; not "5-", nor "1e+".
func isDigitText(s string) bool {
	return isDigit(s[len(s)-1]) || s[len(s)-1] == '.' && len(s) > 1 && isDigit(s[len(s)-2])
}

func monthLike(w string) bool {
	if len(w) < 3 {
		return false
	}
	for _, m := range []string{"january", "february", "march", "april", "may", "june", "july", "august", "september", "october", "november", "december"} {
		if strings.HasPrefix(m, w) || strings.HasPrefix(w, m[:3]) {
			return true
		}
	}
	return false
}

// isoTextSerial reads 2024-03-05, 13:30, 13:30:15 and a date before a time.
func isoTextSerial(s string, d1904 bool) (float64, bool) {
	day, clock, both := strings.Cut(s, " ")
	if !both && strings.Contains(s, ":") {
		day, clock = "", s
	}
	n := 0.0
	if day != "" {
		p := strings.Split(day, "-")
		if len(p) != 3 || len(p[0]) != 4 || !shortDigits(p[0], 4) || !shortDigits(p[1], 2) || !shortDigits(p[2], 2) {
			return 0, false
		}
		y, m, d := atoi(p[0]), atoi(p[1]), atoi(p[2])
		k, ok := serialOf(y, m, d, d1904)
		if yy, mm, dd, _ := serialDate(k, d1904); !ok || k < 0 || yy != y || int(mm) != m || dd != d {
			return 0, false
		}
		n = float64(k)
	}
	if clock != "" {
		p := strings.Split(clock, ":")
		if len(p) < 2 || len(p) > 3 {
			return 0, false
		}
		secs := 0
		for i, x := range p {
			if !shortDigits(x, 2) || i == 0 && atoi(x) > 23 || i > 0 && atoi(x) > 59 {
				return 0, false
			}
			secs = secs*60 + atoi(x)
		}
		if len(p) == 2 {
			secs *= 60
		}
		n += float64(secs) / 86400
	}
	return n, day != "" || clock != ""
}

func shortDigits(s string, most int) bool {
	return s != "" && len(s) <= most && strings.Trim(s, "0123456789") == ""
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

// --- texts of numbers ------------------------------------------------------------------

// numberWords is a number as & and the functions for texts write it: the 15
// digits Excel knows of it, as many as say something.
func numberWords(n float64) string {
	return strconv.FormatFloat(roundedTo(n, 15)+0, 'f', -1, 64)
}

// halfway: what comes after the 15 digits of n is a half, by as many digits
// as it takes to write it down or by 17. Not everybody rounds it the same way.
func halfway(n float64) bool {
	short, _, _ := strings.Cut(strconv.FormatFloat(math.Abs(n), 'e', -1, 64), "e")
	long, _, _ := strings.Cut(strconv.FormatFloat(math.Abs(n), 'e', 16, 64), "e")
	return len(short) == 17 && short[16] == '5' || strings.HasSuffix(long, "50")
}

// roundedTo is n to so many digits, wherever its point is.
func roundedTo(n float64, digits int) float64 {
	n, _ = strconv.ParseFloat(strconv.FormatFloat(n, 'e', digits-1, 64), 64)
	return n
}

// --- rounding ---------------------------------------------------------------------------

// The ways to round.
const (
	roundNearest byte = iota // a half away from zero
	roundDown                // towards zero
	roundUp                  // away from it
)

// rounded is v to so many places after the point, before it if negative. As
// in Excel it is the 15 digits a number is known by that are rounded, not the
// number: 1.005 to two places is 1.01, though the number is a little less.
func rounded(v float64, places int, how byte) float64 {
	return roundedDigits(v, 15, places, how)
}

func roundedDigits(v float64, digits, places int, how byte) float64 {
	if v == 0 || math.IsInf(v, 0) || math.IsNaN(v) {
		return v
	}
	places = min(max(places, -400), 400)
	m, e, _ := strings.Cut(strconv.FormatFloat(math.Abs(v), 'e', digits-1, 64), "e")
	d := strings.Replace(m, ".", "", 1)
	keep := atoi(strings.TrimPrefix(e, "+")) + 1 + places // so many of the digits stay
	if keep >= len(d) {
		return v
	}
	up := false
	switch {
	case how == roundUp:
		up = strings.Trim(d[max(keep, 0):], "0") != ""
	case how == roundNearest && keep >= 0:
		up = d[keep] >= '5'
	}
	d = d[:max(keep, 0)]
	if d == "" {
		d = "0"
	}
	n, _ := strconv.ParseInt(d, 10, 64)
	if up {
		n++
	}
	out, _ := strconv.ParseFloat(strconv.FormatInt(n, 10)+"e"+strconv.Itoa(-places), 64)
	return math.Copysign(out, v) + 0
}

// known: a number that is what its first 15 digits say, as one that was typed
// is. One that was calculated may be a little beside: 4.35*100 is less than 435.
func known(v float64) bool { return roundedTo(v, 15) == v }

// cutOff rounds down or up where Excel is certain to do the same: a number
// just beside a step is not.
func (e *calcEval) cutOff(v calcVal, places int, how byte) float64 {
	out := rounded(v.n, places, how)
	if !known(v.n) && roundedDigits(v.n, 17, places, how) != out {
		e.lose()
	}
	if v.off > 0 && (roundedDigits(v.n-v.off, 17, places, how) != out || roundedDigits(v.n+v.off, 17, places, how) != out) {
		e.lose()
	}
	return out
}

// floor is the whole number at or below v.
func (e *calcEval) floor(v calcVal) float64 {
	if v.n == math.Trunc(v.n) && v.off == 0 {
		return v.n
	}
	if v.n < 0 {
		return e.cutOff(v, 0, roundUp)
	}
	return e.cutOff(v, 0, roundDown)
}

// --- texts beside each other ---------------------------------------------------------------

// sameText: two texts Excel finds equal. It doesn't look at case; whether it
// looks at what else can be written in two ways (an accent by itself, wide
// letters, a sharp s) isn't certain.
func sameText(a, b string) (same, sure bool) {
	if a == b {
		return true, true
	}
	if n, m := len(a), len(b); n > 8*m+16 || m > 8*n+16 { // (without looking through all of it)
		return false, true
	}
	if isASCII(a) && isASCII(b) {
		return len(a) == len(b) && strings.EqualFold(a, b), true
	}
	if strings.EqualFold(a, b) {
		return true, !strings.ContainsAny(a+b, "ſKÅİıßẞς")
	}
	return false, plainest(a) != plainest(b)
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// plainest is a text without all that some programs don't tell apart.
func plainest(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 0x300 && r <= 0x36F || r >= 0x200B && r <= 0x200F || r == 0xAD || r == 0xFEFF || r < ' ':
			continue
		case r >= 0xFF01 && r <= 0xFF5E:
			r = unicode.ToLower(r - 0xFEE0)
		case r >= 0xFF61 && r <= 0xFFDC: // half as wide: which letter it is takes a table
			continue
		case r >= 0x30A1 && r <= 0x30F6:
			r -= 0x60
		case r == 'ß':
			b.WriteByte('s')
			r = 's'
		case r == 'ς': // (Σ at the end of a word)
			r = 'σ'
		case r == 0x3000 || r == 0xA0:
			r = ' '
		case r == 'ı':
			r = 'i'
		case r >= 0xC0 && r < 0x250: // é may be written as e and an accent
			if base, ok := unaccented[r]; ok {
				r = base
			}
		}
		b.WriteRune(r)
	}
	return b.String()
}

var unaccented = func() map[rune]rune {
	m := map[rune]rune{}
	for base, all := range map[rune]string{
		'a': "àáâãäåāăą", 'c': "çćĉċč", 'd': "ď", 'e': "èéêëēĕėęě", 'g': "ĝğġģ", 'h': "ĥ", 'i': "ìíîïĩīĭį", 'j': "ĵ", 'k': "ķ",
		'l': "ĺļľ", 'n': "ñńņň", 'o': "òóôõöōŏőơ", 'r': "ŕŗř", 's': "śŝşš", 't': "ţť", 'u': "ùúûüũūŭůűųư", 'w': "ŵ", 'y': "ýÿŷ", 'z': "źżž",
	} {
		for _, r := range all {
			m[r] = base
		}
	}
	return m
}()

// orderText: which of two texts comes first (-1: a). Digits come before
// letters and a shorter text before one that goes on; where anything else
// decides, it depends on the computer's language.
func orderText(a, b string) (order int, sure bool) {
	if same, sure := sameText(a, b); same || !sure {
		return 0, sure
	}
	a, b = strings.ToLower(a), strings.ToLower(b)
	if strings.ContainsAny(a+b, "-'") { // which are looked at last
		return 0, false
	}
	for a != "" && b != "" {
		x, n := utf8.DecodeRuneInString(a)
		y, m := utf8.DecodeRuneInString(b)
		if x == y {
			a, b = a[n:], b[m:]
			continue
		}
		plain := func(r rune) bool { return r == ' ' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' }
		// (a letter with an accent after the letter of the other: źa and zb)
		if !plain(x) || !plain(y) || !isASCII(a) || !isASCII(b) {
			return 0, false
		}
		if x < y {
			return -1, true
		}
		return 1, true
	}
	if a == "" {
		return -1, isASCII(b)
	}
	return 1, isASCII(a)
}

// wildMatch: the text is what the pattern says: ? stands for a character, *
// for any number of them, and a ~ before either for itself. Both are in lower
// case. whole false: the text only begins with it.
func wildMatch(pattern, text []rune, whole bool) bool {
	p, t := 0, 0
	star, from := -1, 0
	for {
		if p == len(pattern) && (!whole || t == len(text)) {
			return true
		}
		if p < len(pattern) && pattern[p] == '*' {
			star, from = p, t
			p++
			continue
		}
		if t < len(text) && p < len(pattern) {
			c, n, any := pattern[p], 1, pattern[p] == '?'
			if c == '~' && p+1 < len(pattern) && strings.ContainsRune("?*~", pattern[p+1]) {
				c, n, any = pattern[p+1], 2, false
			}
			if any || c == text[t] {
				p, t = p+n, t+1
				continue
			}
		}
		if star < 0 || from >= len(text) {
			return false
		}
		from++ // the last * takes one more
		p, t = star+1, from
	}
}

func isWild(s string) bool { return strings.ContainsAny(s, "*?~") }

// pattern is a text with signs that stand for others, ready for wildMatch.
// What a ~ before anything but ?, * and ~ does isn't certain: Excel doesn't
// find "~5 kg" by the same text.
func (e *calcEval) pattern(s string) []rune {
	p := []rune(strings.ToLower(s))
	for i := 0; i < len(p); i++ {
		if p[i] != '~' {
			continue
		}
		if i++; i == len(p) || !strings.ContainsRune("?*~", p[i]) {
			e.lose()
			break
		}
	}
	return p
}
