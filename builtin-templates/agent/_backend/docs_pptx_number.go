// docs_pptx_number.go — numbers as a deck writes them (D442): list numbers,
// and a chart's values by their number format.
package main

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// pvNumber is a list number in one of DrawingML's styles (arabicPeriod).
func pvNumber(style string, n int) string {
	s := strconv.Itoa(n)
	switch {
	case strings.HasPrefix(style, "alpha"):
		s = strings.Repeat(string(rune('a'+(n-1)%26)), min((n-1)/26+1, 4))
	case strings.HasPrefix(style, "circleNum") && n <= 20:
		s = string(rune('①' + n - 1))
	case strings.HasPrefix(style, "ea1") && n < 100:
		s = strings.TrimPrefix(string([]rune(" 一二三四五六七八九")[n/10])+"十", "一")
		if n < 10 {
			s = ""
		}
		s = strings.TrimSpace(s + string([]rune(" 一二三四五六七八九")[n%10]))
	case strings.HasPrefix(style, "roman"):
		s = ""
		for i, v := range []int{1000, 900, 500, 400, 100, 90, 50, 40, 10, 9, 5, 4, 1} {
			for ; n >= v; n -= v {
				s += []string{"m", "cm", "d", "cd", "c", "xc", "l", "xl", "x", "ix", "v", "iv", "i"}[i]
			}
		}
	}
	if strings.Contains(style, "Uc") {
		s = strings.ToUpper(s)
	}
	switch {
	case strings.HasSuffix(style, "ParenBoth"):
		return "(" + s + ")"
	case strings.HasSuffix(style, "ParenR"):
		return s + ")"
	case strings.HasSuffix(style, "Period") || style == "":
		return s + "."
	}
	return s
}

var (
	pvDateRE  = regexp.MustCompile(`(?i)"[^"]*"|\\.|\[[^\]]*\]|y+|m+|d+|h+|s+`)
	pvNoiseRE = regexp.MustCompile(`"[^"]*"|\[[^\]]*\]|\\.`)
	pvDates   = map[string]string{"yyyy": "2006", "yy": "06", "mmmm": "January", "mmm": "Jan", "mm": "01", "m": "1", "dddd": "Monday", "ddd": "Mon", "dd": "02", "d": "2",
		"h": "15", "hh": "15", "minute": "04", "s": "05", "ss": "05"}
)

// pvFormat writes a chart's number by its format as far as charts use them:
// decimals, thousands, per cent, a currency before or after, dates.
func pvFormat(v float64, code string) string {
	if code, _, _ = strings.Cut(code, ";"); len(code) > 200 {
		code = ""
	}
	masked := pvNoiseRE.ReplaceAllStringFunc(code, func(s string) string { return strings.Repeat("\x00", len(s)) }) // the text in it, out of the way
	bare := strings.ReplaceAll(masked, "\x00", "")
	if strings.EqualFold(strings.TrimSpace(bare), "general") || strings.TrimSpace(bare) == "" || bare == "@" {
		return strconv.FormatFloat(v, 'g', 10, 64)
	}
	if !strings.ContainsAny(bare, "0#") && strings.ContainsAny(strings.ToLower(bare), "ymdh") {
		if v < 0 || v > 2958465 { // (the last day of the year 9999)
			return strconv.FormatFloat(v, 'g', 10, 64)
		}
		whole, part := math.Modf(v)
		day := time.Date(1899, 12, 30+int(whole), 0, 0, int(part*24*3600+.5), 0, time.UTC)
		was := ""
		return pvDateRE.ReplaceAllStringFunc(code, func(t string) string {
			switch t[0] {
			case '"':
				return strings.Trim(t, `"`)
			case '\\':
				return t[1:]
			case '[':
				return ""
			}
			t = strings.ToLower(t)
			if strings.HasPrefix(t, "m") && strings.HasPrefix(was, "h") {
				t = "minute"
			}
			was = t
			return day.Format(orStr(pvDates[t], "2006"))
		})
	}
	first, last := strings.IndexAny(bare, "0#"), strings.LastIndexAny(bare, "0#")
	if first < 0 {
		return strconv.FormatFloat(v, 'g', 10, 64)
	}
	digits := bare[first : last+1]
	places := 0
	if i := strings.IndexByte(digits, '.'); i >= 0 {
		places = min(strings.Count(digits[i:], "0"), 10)
	}
	if strings.Contains(bare, "%") {
		v *= 100
	}
	for range len(bare[last+1:]) - len(strings.TrimLeft(bare[last+1:], ",")) { // "0," is in thousands
		v /= 1000
	}
	s := strconv.FormatFloat(math.Abs(v), 'f', places, 64)
	if strings.Contains(digits, ",") {
		whole, rest, _ := strings.Cut(s, ".")
		for i := len(whole) - 3; i > 0; i -= 3 {
			whole = whole[:i] + "," + whole[i:]
		}
		if s = whole; rest != "" {
			s += "." + rest
		}
	}
	// what is written around the digits: "$", " kg", [$€-407], %
	around := func(part string) string {
		var b strings.Builder
		for i := 0; i < len(part); i++ {
			switch part[i] {
			case '"':
			case '\\':
				if i++; i < len(part) {
					b.WriteByte(part[i])
				}
			case '[':
				end := strings.IndexByte(part[i:], ']')
				if end < 0 {
					return b.String()
				}
				if sign, ok := strings.CutPrefix(part[i+1:i+end], "$"); ok {
					sign, _, _ = strings.Cut(sign, "-")
					b.WriteString(sign)
				}
				i += end
			case '_', '*':
				i++
			case '(', ')', ',', '?':
			default:
				b.WriteByte(part[i])
			}
		}
		return b.String()
	}
	s = around(code[:strings.IndexAny(masked, "0#")]) + s + strings.TrimRight(around(code[strings.LastIndexAny(masked, "0#")+1:]), " ")
	if v < 0 && strings.ContainsAny(s, "123456789") {
		s = "-" + s
	}
	return s
}
