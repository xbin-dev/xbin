// sheet_calc_text.go — the functions for texts (D442). Excel counts a text in
// units of UTF-16: a character beyond the first 65,536 (an emoji) counts as
// two, or as one in the newest versions, so a text with one has no result
// where it is counted.
package main

import (
	"math"
	"strings"
	"unicode"
)

// units is a text's characters, where they can be counted.
func (e *calcEval) units(s string) []rune {
	r := []rune(s)
	for _, c := range r {
		if c > 0xFFFF {
			e.lose()
		}
	}
	return r
}

// cased changes the case of letters; which ones have two forms, and which
// that is, is certain for the alphabets most is written in.
func (e *calcEval) cased(s string, f func(string) string) calcVal {
	for _, r := range s {
		if r >= 0x80 && unicode.IsLetter(r) && unicode.ToUpper(r) != unicode.ToLower(r) &&
			!(r < 0x180 || r >= 0x391 && r <= 0x3C9 || r >= 0x400 && r <= 0x4FF) || strings.ContainsRune("ßŉıİſς", r) {
			return e.lose()
		}
	}
	return textV(f(s))
}

func proper(s string) string {
	var b strings.Builder
	letter := false
	for _, r := range s {
		if letter {
			b.WriteRune(unicode.ToLower(r))
		} else {
			b.WriteRune(unicode.ToUpper(r))
		}
		letter = unicode.IsLetter(r)
	}
	return b.String()
}

// textFunc is a function of a text and of numbers after it.
func textFunc(least, most int, do func(e *calcEval, s []rune, in []calcVal) calcVal) calcFunc {
	return calcFunc{least: least, most: most, args: "v", gaps: true, do: func(e *calcEval, in []calcVal) calcVal {
		return do(e, e.units(e.text(in, 0, "")), in)
	}}
}

// joined puts together the texts of cells and arrays, row by row.
func (e *calcEval) joined(in []calcVal, between string, skip bool) calcVal {
	var b strings.Builder
	n := 0
	add := func(v calcVal) bool {
		s := e.words(v)
		if s == "" && skip {
			return true
		}
		if n++; n > 1 {
			b.WriteString(between)
		}
		b.WriteString(s)
		return b.Len() <= 4*viewMaxText
	}
	var t calcSums
	for _, v := range in {
		switch v.kind {
		case vError:
			t.fail(v.s)
		case vArea:
			if v.a.more != nil {
				return e.lose()
			}
			if skip || between == "" {
				e.each(v.a.at, func(s *calcSheet, j int32) bool {
					if v := s.held(j); v.kind == vError {
						t.fail(v.s)
						return true
					} else {
						return add(v)
					}
				})
				continue
			}
			was := e.native
			e.native = true
			v = e.flat(e.one(v))
			if e.native = was; v.kind != vArray {
				if v.kind == vError {
					t.fail(v.s)
				} else {
					add(v)
				}
				continue
			}
			fallthrough
		case vArray:
			if v = e.flat(v); v.kind != vArray {
				return v
			}
			for _, x := range v.a.v {
				if x.kind == vError {
					t.fail(x.s)
				} else if !add(x) {
					break
				}
			}
		default:
			add(v)
		}
	}
	if t.mixed {
		e.lose()
	}
	if t.bad != "" {
		return errV(t.bad)
	}
	return textV(b.String())
}

// found is FIND, and SEARCH with wild: where a text begins in another.
func (e *calcEval) found(in []calcVal, wild bool) calcVal {
	a, b := e.text(in, 0, ""), e.text(in, 1, "")
	if wild {
		a, b = strings.ToLower(a), strings.ToLower(b)
	}
	what, text := e.units(a), e.units(b)
	if wild && isWild(a) {
		e.pattern(a)
	}
	from := int(max(min(e.whole(in, 2, 1), 1<<20), -1))
	if from < 1 {
		return errV(errValue)
	}
	if len(what) == 0 {
		if from == 1 && len(text) > 0 {
			return numV(1)
		}
		return e.lose()
	}
	if !wild || !isWild(a) {
		if from > len(text) {
			return errV(errValue)
		}
		i := strings.Index(string(text[from-1:]), string(what))
		if i < 0 {
			return errV(errValue)
		}
		return numV(float64(from + len([]rune(string(text[from-1:])[:i]))))
	}
	for i := from - 1; i < len(text); i++ {
		e.look(1 + len(what))
		if strings.Contains(a, "*") {
			e.look(len(text) - i)
		}
		if wildMatch(what, text[i:], false) {
			return numV(float64(i + 1))
		}
	}
	return errV(errValue)
}

// shown is a value by a number format, for TEXT.
func (e *calcEval) shown(v calcVal, code string) calcVal {
	if v.kind == vBool || code == "@" {
		return textV(e.words(v))
	}
	if v.kind == vText {
		n, is := textNumber(v.s, e.b.d1904)
		switch {
		case is == perhapsNumberText || v.off > 0 || strings.ContainsAny(code, "@;") && is == noNumberText:
			return e.lose()
		case is == noNumberText:
			return v
		}
		v = numV(n)
	}
	n, off := e.num([]calcVal{v}, 0, 0), v.off
	switch {
	case code == "":
		return textV("")
	case strings.EqualFold(code, "general"):
		if s := e.words(v); s == generalText(numberSource(n)) { // (one of more digits depends on the room it has)
			return textV(s)
		}
		return e.lose()
	case len(code) > excelMostText || !plainFormat(code):
		return e.lose()
	}
	f := e.forms[code]
	if f == nil {
		if len(e.forms) > 1000 {
			clear(e.forms)
		}
		f = parseFormat(code)
		e.forms[code] = f
	}
	if f.date {
		// a time is cut off or rounded where it has parts of a second
		if s := n * 86400; math.Abs(s-math.Round(s)) > 1e-3 {
			return e.lose()
		}
	}
	s, _ := f.number(n, e.b.d1904)
	if off > 0 {
		a, _ := f.number(n-off, e.b.d1904)
		b, _ := f.number(n+off, e.b.d1904)
		if a != s || b != s {
			return e.lose()
		}
	}
	if s == tooWide {
		return e.lose()
	}
	return textV(s)
}

// plainFormat: a number format whose every sign has the same meaning on all
// computers, and that sheet_format.go is certain about.
func plainFormat(code string) bool {
	for _, s := range strings.Split(code, ";") {
		digits, dates := false, false
		for i := 0; i < len(s); i++ {
			switch c := s[i]; {
			case c == '"':
				n := strings.IndexByte(s[i+1:], '"')
				if n < 0 {
					return false
				}
				i += n + 1
			case c == '\\' || c == '_':
				if i++; i >= len(s) || s[i] >= 0x80 {
					return false
				}
			case c == '[':
				n := strings.IndexByte(s[i:], ']')
				if n < 0 {
					return false
				}
				w := strings.ToLower(s[i+1 : i+n])
				i += n
				switch {
				case w == "h" || w == "hh" || w == "m" || w == "mm" || w == "s" || w == "ss":
					dates = true
				case w == "red" || w == "blue" || w == "green" || w == "black" || w == "white" || w == "$-409":
				case w != "" && strings.ContainsAny(w[:1], "<>=") && isNumber(strings.TrimLeft(w, "<>=")):
				default:
					return false
				}
			case strings.IndexByte("0#?", c) >= 0:
				digits = true
			case strings.IndexByte(".,%", c) >= 0:
			case strings.IndexByte(" $-+/():", c) >= 0:
			case (c == 'E' || c == 'e') && digits && i+1 < len(s) && (s[i+1] == '+' || s[i+1] == '-'):
				i++
			case strings.HasPrefix(strings.ToLower(s[i:]), "am/pm"):
				i += 4
				dates = true
			case strings.IndexByte("ymdhsYMDHS", c) >= 0:
				dates = true
			default:
				return false
			}
		}
		// 0/0 is a fraction, and what digits mean beside a date only the parts of a second are clear about
		if digits && (strings.Contains(s, "/") || dates && !strings.Contains(strings.ToLower(s), "s.0")) {
			return false
		}
	}
	return true
}

func textFuncs() {
	addFuncs(map[string]calcFunc{
		"LEN": textFunc(1, 1, func(e *calcEval, s []rune, _ []calcVal) calcVal { return numV(float64(len(s))) }),
		"LEFT": textFunc(1, 2, func(e *calcEval, s []rune, in []calcVal) calcVal {
			n := e.whole(in, 1, 1)
			if n < 0 {
				return errV(errValue)
			}
			return textV(string(s[:int(min(n, float64(len(s))))]))
		}),
		"RIGHT": textFunc(1, 2, func(e *calcEval, s []rune, in []calcVal) calcVal {
			n := e.whole(in, 1, 1)
			if n < 0 {
				return errV(errValue)
			}
			return textV(string(s[len(s)-int(min(n, float64(len(s)))):]))
		}),
		"MID": textFunc(3, 3, func(e *calcEval, s []rune, in []calcVal) calcVal {
			from, n := e.whole(in, 1, 1), e.whole(in, 2, 0)
			if from < 1 || n < 0 {
				return errV(errValue)
			}
			i := int(min(from-1, float64(len(s))))
			return textV(string(s[i:int(min(float64(i)+n, float64(len(s))))]))
		}),
		"REPLACE": textFunc(4, 4, func(e *calcEval, s []rune, in []calcVal) calcVal {
			from, n := e.whole(in, 1, 1), e.whole(in, 2, 0)
			if from < 1 || n < 0 {
				return errV(errValue)
			}
			i := int(min(from-1, float64(len(s))))
			j := int(min(float64(i)+n, float64(len(s))))
			return textV(string(s[:i]) + e.text(in, 3, "") + string(s[j:]))
		}),
		"REPT": textFunc(2, 2, func(e *calcEval, s []rune, in []calcVal) calcVal {
			n := e.whole(in, 1, 0)
			if n < 0 || float64(len(s))*n > viewMaxText {
				return errV(errValue)
			}
			if len(s) == 0 {
				return textV("")
			}
			return textV(strings.Repeat(string(s), int(n)))
		}),
		"UPPER":  {least: 1, most: 1, args: "v", do: func(e *calcEval, in []calcVal) calcVal { return e.cased(e.text(in, 0, ""), strings.ToUpper) }},
		"LOWER":  {least: 1, most: 1, args: "v", do: func(e *calcEval, in []calcVal) calcVal { return e.cased(e.text(in, 0, ""), strings.ToLower) }},
		"PROPER": {least: 1, most: 1, args: "v", do: func(e *calcEval, in []calcVal) calcVal { return e.cased(e.text(in, 0, ""), proper) }},
		"TRIM": {least: 1, most: 1, args: "v", do: func(e *calcEval, in []calcVal) calcVal {
			return textV(strings.Join(strings.FieldsFunc(e.text(in, 0, ""), func(r rune) bool { return r == ' ' }), " "))
		}},
		"CLEAN": {least: 1, most: 1, args: "v", do: func(e *calcEval, in []calcVal) calcVal {
			return textV(strings.Map(func(r rune) rune {
				if r >= 0x7F && r < 0xA0 {
					e.lose()
				}
				if r < ' ' {
					return -1
				}
				return r
			}, e.text(in, 0, "")))
		}},
		"SUBSTITUTE": {least: 3, most: 4, args: "vvvv", gaps: true, do: func(e *calcEval, in []calcVal) calcVal {
			s, old, new := e.text(in, 0, ""), e.text(in, 1, ""), e.text(in, 2, "")
			if len(in) < 4 {
				if old == "" {
					return textV(s)
				}
				if strings.Count(s, old)*max(0, len(new)-len(old))+len(s) > 4*viewMaxText {
					return e.lose()
				}
				return textV(strings.ReplaceAll(s, old, new))
			}
			n := e.whole(in, 3, 1)
			if n < 1 {
				return errV(errValue)
			}
			at := 0
			for old != "" {
				i := strings.Index(s[at:], old)
				if i < 0 {
					break
				}
				if n--; n == 0 {
					return textV(s[:at+i] + new + s[at+i+len(old):])
				}
				at += i + len(old)
			}
			return textV(s)
		}},
		"FIND":        {least: 2, most: 3, args: "vvv", do: func(e *calcEval, in []calcVal) calcVal { return e.found(in, false) }},
		"SEARCH":      {least: 2, most: 3, args: "vvv", do: func(e *calcEval, in []calcVal) calcVal { return e.found(in, true) }},
		"EXACT":       {least: 2, most: 2, args: "vv", do: func(e *calcEval, in []calcVal) calcVal { return boolV(e.text(in, 0, "") == e.text(in, 1, "")) }},
		"CONCATENATE": {least: 1, most: 255, args: "v", gaps: true, do: func(e *calcEval, in []calcVal) calcVal { return e.joined(in, "", false) }},
		"CONCAT":      {least: 1, most: 255, args: "r", errs: true, do: func(e *calcEval, in []calcVal) calcVal { return e.joined(in, "", false) }},
		"TEXTJOIN": {least: 3, most: 255, args: "wwr", errs: true, do: func(e *calcEval, in []calcVal) calcVal {
			if in[0].kind == vError || in[1].kind == vError {
				return e.lose()
			}
			return e.joined(in[2:], e.text(in, 0, ""), e.truth(in[1]))
		}},
		"TEXT": {least: 2, most: 2, args: "vv", do: func(e *calcEval, in []calcVal) calcVal {
			if in[1].kind != vText {
				return e.lose()
			}
			return e.shown(in[0], in[1].s)
		}},
		"VALUE": {least: 1, most: 1, args: "v", do: func(e *calcEval, in []calcVal) calcVal {
			if in[0].kind == vBool {
				return e.lose()
			}
			n, off := e.number(in[0])
			return calcVal{kind: vNumber, n: n, off: off}
		}},
		"FIXED": {least: 1, most: 3, args: "vvv", do: func(e *calcEval, in []calcVal) calcVal {
			places := e.signed(in, 1, 2)
			if places < 0 || places > 10 {
				return e.lose()
			}
			code := "#,##0"
			if len(in) > 2 && e.truth(in[2]) {
				code = "0"
			}
			if places > 0 {
				code += "." + strings.Repeat("0", int(places))
			}
			return e.shown(e.first(in), code)
		}},
		"CHAR": {least: 1, most: 1, args: "v", do: func(e *calcEval, in []calcVal) calcVal {
			n := e.whole(in, 0, 0)
			if n < 1 || n > 255 {
				return errV(errValue)
			}
			if n > 126 { // (it depends on the computer)
				return e.lose()
			}
			return textV(string(rune(n)))
		}},
		"CODE": {least: 1, most: 1, args: "v", do: func(e *calcEval, in []calcVal) calcVal {
			s := e.text(in, 0, "")
			if s == "" {
				return errV(errValue)
			}
			if s[0] > 126 {
				return e.lose()
			}
			return numV(float64(s[0]))
		}},
		"UNICHAR": {least: 1, most: 1, args: "w", do: func(e *calcEval, in []calcVal) calcVal {
			n := e.whole(in, 0, 0)
			if n < 32 || n > 0xD7FF {
				return e.lose()
			}
			return textV(string(rune(n)))
		}},
		"UNICODE": {least: 1, most: 1, args: "w", do: func(e *calcEval, in []calcVal) calcVal {
			s := e.units(e.text(in, 0, ""))
			if len(s) == 0 {
				return errV(errValue)
			}
			return numV(float64(s[0]))
		}},
	})
}
