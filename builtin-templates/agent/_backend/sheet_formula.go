// sheet_formula.go — a workbook's formulas as text (D442): the pieces one is
// made of, and how it reads in the cell it stands in.
//
// A file writes a formula as it is typed in English, with commas between the
// arguments. One that was copied down a column is often there once, for the
// first of its cells, and what it refers to moves with each copy, but for the
// parts a $ holds. So a formula is taken apart into its pieces (splitFormula):
// put together again they are its text elsewhere, and the parser reads them
// (sheet_formula_tree.go).
//
// Nothing here trusts the file: a formula is at most formulaMost characters,
// brackets go at most formulaDeep into each other, and what isn't understood
// has no tree, so it has no result either.
package main

import (
	"math"
	"strconv"
	"strings"
)

const (
	formulaMost  = 8192 // characters, as in Excel; a longer one is cut and never calculated
	formulaShown = 4096 // bytes of one that an answer has: a copy isn't put together further than that
	formulaDeep  = 160  // brackets and signs in each other (Excel: 64 functions)
	sheetMostRow = 1 << 20
	sheetMostCol = 1 << 14
)

// The pieces of a formula.
const (
	ftOther  byte = iota // an operator, a bracket, or what is none of the others
	ftSpace              // spaces and line ends
	ftNumber             // 12.5E-3
	ftText               // "a ""b"""
	ftError              // #N/A
	ftCell               // $A$1
	ftCols               // A:$C
	ftRows               // 1:$3
	ftSheet              // Sheet1!  'My sheet'!  Jan:Mar!  [1]Sheet1!
	ftCall               // the name of a function, before its (
	ftName               // TRUE, or a name somebody gave
	ftTable              // Sales[[#All],[Amount]]
)

type formulaPiece struct {
	kind byte
	s    string
}

func splitFormula(f string) []formulaPiece {
	out := make([]formulaPiece, 0, 4+len(f)/3)
	for len(f) > 0 {
		kind, n := nextPiece(f)
		out = append(out, formulaPiece{kind, f[:n]})
		f = f[n:]
	}
	return out
}

var formulaErrors = []string{"#NULL!", "#DIV/0!", "#VALUE!", "#REF!", "#NAME?", "#NUM!", "#N/A", "#SPILL!", "#CALC!", "#GETTING_DATA"}

// nextPiece says what f begins with, and how many bytes that is.
func nextPiece(f string) (kind byte, n int) {
	c := f[0]
	switch {
	case isFormulaSpace(c):
		for n = 1; n < len(f) && isFormulaSpace(f[n]); n++ {
		}
		return ftSpace, n
	case c == '"':
		return ftText, quotedLen(f)
	case c == '\'':
		if n = quotedLen(f); n < len(f) && f[n] == '!' {
			return ftSheet, n + 1
		}
		return ftOther, n
	case c == '#':
		for _, e := range formulaErrors {
			if strings.HasPrefix(f, e) {
				if e == "#REF!" && len(f) > len(e) && (isWordByte(f[len(e)]) || f[len(e)] == '$') {
					return ftSheet, len(e) // #REF!A1: the sheet was deleted
				}
				return ftError, len(e)
			}
		}
		return ftOther, 1
	case c == '[': // [1]Sheet1!A1 is another workbook's
		n = bracketLen(f)
		if m := n + wordLen(f[n:]); m < len(f) && f[m] == '!' {
			return ftSheet, m + 1
		}
		return ftOther, n
	case isDigit(c) || c == '.' && len(f) > 1 && isDigit(f[1]):
		if n = rowsLen(f); n > 0 {
			return ftRows, n
		}
		return ftNumber, numberLen(f)
	case !isWordByte(c) && c != '$':
		if len(f) > 1 && (c == '<' && (f[1] == '=' || f[1] == '>') || c == '>' && f[1] == '=') {
			return ftOther, 2
		}
		return ftOther, 1
	}
	if n = colsLen(f); n > 0 {
		return ftCols, n
	}
	if n = rowsLen(f); n > 0 {
		return ftRows, n
	}
	n = max(1, wordLen(f))
	next := byte(0)
	if n < len(f) {
		next = f[n]
	}
	_, isCell := readCellAt(f[:n])
	switch {
	case next == '(':
		return ftCall, n
	case next == '!':
		return ftSheet, n + 1
	case next == '[':
		return ftTable, n + bracketLen(f[n:])
	case isCell:
		return ftCell, n
	case next == ':': // Jan:Mar!A1
		if m := n + 1 + wordLen(f[n+1:]); m > n+1 && m < len(f) && f[m] == '!' {
			return ftSheet, m + 1
		}
	}
	return ftName, n
}

func isFormulaSpace(c byte) bool { return c == ' ' || c == '\n' || c == '\r' || c == '\t' }
func isDigit(c byte) bool        { return c >= '0' && c <= '9' }

func isWordByte(c byte) bool {
	return c == '_' || c == '\\' || isDigit(c) || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= 0x80
}

func wordLen(f string) (n int) {
	for n < len(f) && (isWordByte(f[n]) || f[n] == '.' || f[n] == '?' || f[n] == '$') {
		n++
	}
	return n
}

// quotedLen: f begins with a quote; one that is meant itself is doubled.
func quotedLen(f string) int {
	for i := 1; i < len(f); i++ {
		if f[i] != f[0] {
			continue
		}
		if i+1 < len(f) && f[i+1] == f[0] {
			i++
			continue
		}
		return i + 1
	}
	return len(f)
}

// bracketLen: f begins with a [; a ' before a bracket in a column's name
// says that it is none.
func bracketLen(f string) int {
	deep := 0
	for i := 0; i < len(f); i++ {
		switch f[i] {
		case '\'':
			i++
		case '[':
			deep++
		case ']':
			if deep--; deep == 0 {
				return i + 1
			}
		}
	}
	return len(f)
}

func numberLen(f string) (n int) {
	digits := func() {
		for n < len(f) && isDigit(f[n]) {
			n++
		}
	}
	digits()
	if n < len(f) && f[n] == '.' {
		n++
		digits()
	}
	if n < len(f) && f[n]|0x20 == 'e' {
		was := n
		if n++; n < len(f) && (f[n] == '+' || f[n] == '-') {
			n++
		}
		from := n
		if digits(); n == from {
			n = was
		}
	}
	return n
}

// colsLen is how much of f is whole columns (A:$C), rowsLen whole rows.
func colsLen(f string) int {
	return spanLen(f, func(s string) int { c, n := readCol(s); return n * min(c, 1) })
}

func rowsLen(f string) int {
	return spanLen(f, func(s string) (n int) {
		for n < len(s) && isDigit(s[n]) {
			n++
		}
		if r, _ := strconv.Atoi(s[:n]); n > 7 || r < 1 || r > sheetMostRow {
			return 0
		}
		return n
	})
}

func spanLen(f string, end func(string) int) int {
	n := 0
	for i := range 2 {
		if n < len(f) && f[n] == '$' {
			n++
		}
		k := end(f[n:])
		if n += k; k == 0 || i == 0 && (n >= len(f) || f[n] != ':') {
			return 0
		}
		n += 1 - i
	}
	if n < len(f) && (isWordByte(f[n]) || strings.IndexByte(".(!$[?", f[n]) >= 0) {
		return 0 // the beginning of a longer name, or of two sheets'
	}
	return n
}

// readCol reads a column's letters, at most three: which it is (0: none), and
// how many they are.
func readCol(s string) (c, n int) {
	for ; n < len(s) && n < 3; n++ {
		ch := s[n] &^ 0x20
		if ch < 'A' || ch > 'Z' {
			break
		}
		c = c*26 + int(ch-'A') + 1
	}
	if c > sheetMostCol {
		return 0, 0
	}
	return c, n
}

// cellAt is a cell as a formula names it. A part a $ holds stays when the
// formula is copied.
type cellAt struct {
	c, r       int
	fixC, fixR bool
}

func readCellAt(s string) (a cellAt, ok bool) {
	if a.fixC = strings.HasPrefix(s, "$"); a.fixC {
		s = s[1:]
	}
	c, n := readCol(s)
	if a.c, s = c, s[n:]; c == 0 {
		return a, false
	}
	if a.fixR = strings.HasPrefix(s, "$"); a.fixR {
		s = s[1:]
	}
	if len(s) == 0 || len(s) > 7 || strings.Trim(s, "0123456789") != "" {
		return a, false
	}
	a.r, _ = strconv.Atoi(s)
	return a, a.r >= 1 && a.r <= sheetMostRow
}

func appendCol(b []byte, c int) []byte {
	if c > 26 {
		b = appendCol(b, (c-1)/26)
	}
	return append(b, byte('A'+(c-1)%26))
}

// formula is a cell's, as it would be read in that cell.
func (d *sheetData) formula(c viewCell) string {
	f := d.formulas[c.f-1]
	p := d.split[f.text]
	if p == nil {
		p = splitFormula(f.text)
		if f.dc != 0 || f.dr != 0 { // (one with copies: it will be asked for again)
			if d.split == nil || d.splitSize > 1<<18 {
				d.split, d.splitSize = map[string][]formulaPiece{}, 0
			}
			d.split[f.text] = p
			d.splitSize += len(p)
		}
	}
	return joinFormula(p, int(f.dc), int(f.dr), formulaShown)
}

// moved is a formula copied dc columns and dr rows on.
func moved(f string, dc, dr int) string {
	return joinFormula(splitFormula(f), dc, dr, math.MaxInt)
}

// joinFormula puts a formula together for the cell dc columns and dr rows on.
// The functions that came after 2007 lose the mark a file puts before them.
// It stops after most bytes.
func joinFormula(p []formulaPiece, dc, dr, most int) string {
	n := 0
	for _, x := range p {
		n += len(x.s) + 1
	}
	b := make([]byte, 0, min(n, 2*formulaMost))
	for _, x := range p {
		if len(b) > most {
			break
		}
		switch x.kind {
		case ftCall, ftName:
			b = append(b, plainName(x.s)...)
		case ftCell:
			a, _ := readCellAt(x.s)
			b = a.append(b, dc, dr)
		case ftCols, ftRows:
			for i, s := range strings.SplitN(x.s, ":", 2) {
				if i == 1 {
					b = append(b, ':')
				}
				var a cellAt
				if x.kind == ftCols {
					a.fixC = s[0] == '$'
					a.c, _ = readCol(strings.TrimPrefix(s, "$"))
				} else {
					a.fixR = s[0] == '$'
					a.r, _ = strconv.Atoi(strings.TrimPrefix(s, "$"))
				}
				b = a.append(b, dc, dr)
			}
		default:
			b = append(b, x.s...)
		}
	}
	return string(b)
}

// append writes a cell moved by dc and dr; one without a column, or without
// a row, is an end of whole rows, or columns.
func (a cellAt) append(b []byte, dc, dr int) []byte {
	from := len(b)
	if a.c > 0 {
		if a.fixC {
			b = append(b, '$')
		} else if a.c += dc; a.c < 1 || a.c > sheetMostCol {
			return append(b[:from], "#REF!"...)
		}
		b = appendCol(b, a.c)
	}
	if a.r > 0 {
		if a.fixR {
			b = append(b, '$')
		} else if a.r += dr; a.r < 1 || a.r > sheetMostRow {
			return append(b[:from], "#REF!"...)
		}
		b = strconv.AppendInt(b, int64(a.r), 10)
	}
	return b
}

// plainName is a function's name without what a file marks the newer ones by.
func plainName(s string) string {
	for strings.HasPrefix(s, "_xl") {
		switch {
		case strings.HasPrefix(s, "_xlfn."), strings.HasPrefix(s, "_xlws."), strings.HasPrefix(s, "_xlpm."):
			s = s[6:]
		case strings.HasPrefix(s, "_xludf."), strings.HasPrefix(s, "_xleta."): // (the last: one that is given to another by its name)
			s = s[7:]
		default:
			return s
		}
	}
	return s
}
