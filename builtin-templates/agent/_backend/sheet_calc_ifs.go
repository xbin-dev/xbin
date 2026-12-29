// sheet_calc_ifs.go — SUMIF, COUNTIFS and the others that take conditions
// (D442). A condition is a value, or a text like ">=100", "<>x", "North*".
//
// A report has thousands of these formulas over the same columns, so a column
// is put in order by its values when it is first asked (calcFinder), and a
// condition that asks for one value looks at the rows that have it.
package main

import (
	"hash/maphash"
	"math"
	"slices"
	"sort"
	"strings"
)

// excelMostText is how long a text may be that something is compared with:
// what is looked up, or a condition. A longer one is an error in Excel.
const excelMostText = 255

// wantPerhaps is a condition like 2026-01: a date to one computer, a text to
// another. The months of a report are such texts in the column too, and
// whether two of them are the same is certain either way.
const wantPerhaps = 100

// calcWant is a condition.
type calcWant struct {
	op   byte // foEq, foNe, foLt…
	kind byte // vNumber, vText, vBool, wantPerhaps; vEmpty: = or <> with nothing after it, and ""
	n    float64
	off  float64
	s    string // a text; of a number that was written in one: that
	wild []rune // one with * or ?, in lower case
	bare bool   // of vEmpty: written "", which a formula's "" meets too
}

// want reads a condition. An empty cell given as one means 0.
func (e *calcEval) want(v calcVal) (w calcWant) {
	w.op = foEq
	switch v.kind {
	case vEmpty, vNumber, vBool:
		if w.kind, w.n = v.kind, v.n; v.kind == vEmpty {
			w.kind = vNumber
		}
		if w.off = v.off; v.off > math.Abs(v.n)*0x1p-46 {
			e.lose()
		}
		return w
	case vText:
	default:
		e.lose()
		return w
	}
	if v.off > 0 || len(v.s) > excelMostText {
		e.lose()
	}
	s, bare := v.s, true
	for _, o := range []struct {
		s  string
		op byte
	}{{"<=", foLe}, {">=", foGe}, {"<>", foNe}, {"<", foLt}, {">", foGt}, {"=", foEq}} {
		if strings.HasPrefix(s, o.s) {
			s, w.op, bare = s[len(o.s):], o.op, false
			break
		}
	}
	if s == "" {
		if w.bare = bare; w.op != foEq && w.op != foNe {
			e.lose()
		}
		return w
	}
	n, is := textNumber(s, e.b.d1904)
	switch {
	case is == isNumberText:
		w.kind, w.n, w.s = vNumber, n, s
	case is == perhapsNumberText && plainShape(s) != "" && (w.op == foEq || w.op == foNe):
		w.kind, w.s = wantPerhaps, s
	case is == perhapsNumberText && !isWild(s) || s[0] == '#':
		e.lose()
	case strings.EqualFold(s, "true"), strings.EqualFold(s, "false"):
		if w.kind = vBool; len(s) == 4 {
			w.n = 1
		}
	default:
		if w.kind, w.s = vText, s; isWild(s) {
			w.wild = e.pattern(s)
			if w.op != foEq && w.op != foNe {
				e.lose()
			}
		}
	}
	return w
}

// empty: an empty cell meets the condition.
func (w *calcWant) empty() bool {
	return w.kind == vEmpty && w.op == foEq || w.kind != vEmpty && w.op == foNe
}

// meets: cell j does (-1: an empty one).
func (e *calcEval) meets(w *calcWant, s *calcSheet, j int32) bool {
	if j < 0 {
		return w.empty()
	}
	c := &s.d.cells[j]
	if c.v == "" && c.f == 0 {
		if s.state[j] != calcHollow {
			return w.empty()
		}
		// a text without characters, where that is something else than an empty cell
		if w.kind == vEmpty && !w.bare || w.wild != nil && wildMatch(w.wild, nil, true) || w.op != foEq && w.op != foNe {
			e.lose()
		}
		return w.empty()
	}
	other := w.op == foNe // what a cell of another kind is
	if w.kind == wantPerhaps && (c.kind == cellNumber || c.kind == cellText) {
		if c.v == w.s && c.kind == cellText {
			return !other
		}
		// another month of the same form is another one, and a text that is no
		// date to anybody is none of them; a number may be the day it means
		if c.kind == cellNumber || plainShape(c.v) != plainShape(w.s) {
			if _, is := textNumber(c.v, e.b.d1904); is != noNumberText {
				e.lose()
			}
		}
		return other
	}
	switch c.kind {
	case cellNumber:
		if w.kind != vNumber {
			return other
		}
		n, off := s.nums[j], 0.0
		if s.d.off != nil {
			off = float64(s.d.off[j])
		}
		if n == w.n && off != w.off || near(n, w.n) {
			e.lose()
		}
		return w.holds(n, w.n)
	case cellBool:
		if w.kind != vBool {
			return other
		}
		if w.op != foEq && w.op != foNe {
			e.lose()
		}
		return w.holds(s.nums[j], w.n)
	case cellError:
		if other { // whether it counts as something else isn't certain
			e.lose()
		}
		return false
	}
	switch w.kind {
	case vEmpty:
		if c.v == "" {
			return w.bare || other
		}
		return other
	case vBool:
		if strings.EqualFold(c.v, "true") || strings.EqualFold(c.v, "false") {
			e.lose()
		}
		return other
	case vNumber:
		// a number kept as a text is never more or less than another; it is
		// found where the condition is that same text, but not by every program
		// where it is a number, or where 05 stands for 5
		n, is := textNumber(c.v, e.b.d1904)
		if is == noNumberText || w.op != foEq && w.op != foNe {
			return other
		}
		if is == perhapsNumberText || near(n, w.n) || n == w.n && c.v != w.s {
			e.lose()
		}
		return w.holds(n, w.n)
	}
	if w.wild != nil {
		if c.v == "" && wildMatch(w.wild, nil, true) {
			e.lose()
		}
		e.look(len(c.v) * len(w.wild) / 64)
		return wildMatch(w.wild, []rune(strings.ToLower(c.v)), true) != other
	}
	if w.op == foEq || other {
		same, sure := sameText(c.v, w.s)
		if !sure {
			e.lose()
		}
		return same != other
	}
	o, sure := orderText(c.v, w.s)
	if !sure {
		e.lose()
	}
	return w.holds(float64(o), 0)
}

// plainShape is the form of a text of figures with one kind of sign between
// them, 2026-01 and 05.03.2024 ("0000-00", "00.00.0000"): of two such texts
// that differ no reader makes the same. "" for any other text: 0:90 is 1:30.
func plainShape(s string) string {
	sign := byte(0)
	out := []byte(s)
	for i, c := range out {
		switch {
		case isDigit(c):
			out[i] = '0'
		case (c == '-' || c == '.' || c == '/') && (sign == 0 || sign == c) && i > 0 && isDigit(s[i-1]):
			sign = c
		default:
			return ""
		}
	}
	return string(out)
}

// sameNumber: two numbers are one, to the last digit. Those that are as
// uncertain as each other are, where they look alike: both were read from the
// same cell.
func sameNumber(a, b calcVal) bool { return a.n == b.n && a.off == b.off }

func (w *calcWant) holds(n, than float64) bool {
	switch w.op {
	case foEq:
		return n == than
	case foNe:
		return n != than
	case foLt:
		return n < than
	case foLe:
		return n <= than
	case foGt:
		return n > than
	}
	return n >= than
}

// --- which cells of a column have a value ---------------------------------------------------

// calcFinder has the cells of a column in the order of a number made of what
// they hold. Those of the same number may hold the same; whoever asks looks.
type calcFinder struct {
	key []uint64
	at  []int32 // the cells, of the same number from the top
}

var calcSeed = maphash.MakeSeed()

// What a key is made of: a number without its last digits, so that one that
// is only near is found beside it, a text without what may not count.
func numberKey(n float64) uint64 { return math.Float64bits(n)>>10 + 16 }
func textKey(s string) uint64    { return maphash.String(calcSeed, plainest(s)) | 1<<63 }

const (
	neverKey, trueKey, falseKey = 0, 1, 2 // never: a cell without a result, which matters whatever is asked for
	perhapsKey                  = 3       // a text that may be a number
	numberText                  = 1 << 60 // added to the key of a number kept as a text
)

// finder is column c's, once nothing in it is still to be calculated (nil:
// it is, or it is soon looked through).
func (e *calcEval) finder(s *calcSheet, c int32) *calcFinder {
	if int(c) >= len(s.cols) || len(s.cols[c]) < 32 || s.left[c] > 0 {
		return nil
	}
	f := s.finds[c]
	if f != nil {
		return f
	}
	f = &calcFinder{}
	add := func(k uint64, j int32) { f.key, f.at = append(f.key, k), append(f.at, j) }
	for _, j := range s.cols[c] {
		x := &s.d.cells[j]
		switch {
		case s.state[j] == calcNever:
			add(neverKey, j)
		case x.kind == cellNumber:
			add(numberKey(s.nums[j]), j)
		case x.kind == cellBool:
			add(falseKey-uint64(s.nums[j]), j)
		case x.kind == cellText && x.v != "":
			add(textKey(x.v), j)
			if n, is := textNumber(x.v, e.b.d1904); is == isNumberText {
				add(numberKey(n)+numberText, j)
			} else if is == perhapsNumberText {
				add(perhapsKey, j)
			}
		}
	}
	sort.Sort(f)
	e.look(4 * len(f.key))
	s.finds[c] = f
	return f
}

func (f *calcFinder) Len() int { return len(f.key) }
func (f *calcFinder) Less(i, j int) bool {
	return f.key[i] < f.key[j] || f.key[i] == f.key[j] && f.at[i] < f.at[j]
}
func (f *calcFinder) Swap(i, j int) {
	f.key[i], f.key[j] = f.key[j], f.key[i]
	f.at[i], f.at[j] = f.at[j], f.at[i]
}

// find gives the cells of rows r1 to r2 that may hold v, from the top.
func (f *calcFinder) find(s *calcSheet, v calcVal, r1, r2 int32) []int32 {
	var keys []uint64
	switch v.kind {
	case vNumber:
		k := numberKey(v.n)
		keys = []uint64{neverKey, perhapsKey, k - 1, k, k + 1, k + numberText - 1, k + numberText, k + numberText + 1}
	case vText:
		keys = []uint64{neverKey, textKey(v.s)}
	default: // (and the text TRUE, which may count as one)
		keys = []uint64{neverKey, falseKey - uint64(v.n), textKey([]string{"false", "true"}[int(v.n)])}
	}
	var out []int32
	runs := 0
	for _, k := range keys {
		i := sort.Search(len(f.key), func(i int) bool { return f.key[i] > k || f.key[i] == k && s.rowOf[f.at[i]] >= r1 })
		n := sort.Search(len(f.key)-i, func(n int) bool { return f.key[i+n] > k || s.rowOf[f.at[i+n]] > r2 })
		if n == 0 {
			continue
		}
		if runs++; runs == 1 {
			out = f.at[i : i+n : i+n]
		} else {
			out = append(out, f.at[i:i+n]...)
		}
	}
	if runs > 1 {
		slices.Sort(out)
		out = slices.Compact(out)
	}
	return out
}

// calcCond is a condition and the cells it is about.
type calcCond struct {
	calcWant
	at calcArea
}

// meeting calls f for each place where all conditions are met: how many rows
// and columns it is from the corners of their areas, which are all of one
// size, and of beside, the area that f looks at (without a sheet: none). more:
// so many places are met below all of the sheets' cells. false: cells have to
// be calculated first.
func (e *calcEval) meeting(conds []calcCond, beside calcArea, f func(dr, dc int32) bool) (more int, ok bool) {
	ok = true
	at := func(but int, dr, dc int32) bool { // the conditions but one are met there
		for i := range conds {
			if i == but {
				continue
			}
			c := &conds[i]
			e.look(1)
			j := c.at.s.find(c.at.c1+dc, c.at.r1+dr)
			if j >= 0 && !e.ready(c.at.s, j, c.at) {
				ok = false
				return false
			}
			if !e.meets(&c.calcWant, c.at.s, j) {
				return true
			}
		}
		if !f(dr, dc) {
			ok = false
		}
		return ok
	}
	for i := range conds {
		if conds[i].at.s.hides(conds[i].at) {
			e.lose()
			return 0, false
		}
	}
	// the rows that have a value one of them asks for
	best, list := -1, []int32(nil)
	for i := range conds {
		c := &conds[i]
		if c.op != foEq || c.kind == vEmpty || c.kind == wantPerhaps || c.wild != nil || c.at.c1 != c.at.c2 {
			continue
		}
		if x := e.finder(c.at.s, c.at.c1); x != nil {
			if l := x.find(c.at.s, calcVal{kind: c.kind, n: c.n, s: c.s}, c.at.r1, c.at.r2); best < 0 || len(l) < len(list) {
				best, list = i, l
			}
		}
	}
	one := func(s *calcSheet, j int32) bool {
		c := &conds[best]
		if !e.ready(s, j, c.at) {
			ok = false
			return false
		}
		return !e.meets(&c.calcWant, s, j) || at(best, s.rowOf[j]-c.at.r1, s.d.cells[j].c-c.at.c1)
	}
	if best >= 0 {
		e.look(len(list))
		for _, j := range list {
			if !one(conds[best].at.s, j) {
				break
			}
		}
		return 0, ok
	}
	// the cells of one that an empty cell doesn't meet
	for i := range conds {
		if !conds[i].empty() {
			best = i
			return 0, e.each(conds[i].at, one) && ok
		}
	}
	// every place
	rows, cols := conds[0].at.rows(), int32(conds[0].at.cols())
	used := 0
	if beside.s != nil { // (its sheet may go on where the conditions' ends)
		used = int(beside.s.used-beside.r1) + 1
	}
	for i := range conds {
		used = max(used, int(conds[i].at.s.used-conds[i].at.r1)+1)
	}
	used = min(used, rows)
	for dr := range int32(used) {
		for dc := range cols {
			if !at(-1, dr, dc) {
				return 0, false
			}
		}
	}
	return (rows - used) * int(cols), true
}

// condsOf reads pairs of a range and a condition. The ranges are as large as
// the first, or there is no result but #VALUE!.
func (e *calcEval) condsOf(in []calcVal, size *calcArea) (out []calcCond, ok bool) {
	if len(in)%2 != 0 {
		e.lose()
		return nil, false
	}
	for i := 0; i < len(in); i += 2 {
		a, ok := e.block(in[i])
		if !ok {
			return nil, false
		}
		if size == nil {
			size = &a
		}
		if a.rows() != size.rows() || a.cols() != size.cols() {
			e.fault = errValue
			return nil, false
		}
		out = append(out, calcCond{e.want(in[i+1]), a})
	}
	return out, !e.lost
}

// block is an argument that has to be one area of cells.
func (e *calcEval) block(v calcVal) (calcArea, bool) {
	if v.kind != vArea || v.a.more != nil {
		if v.kind == vError && v.s != "?" {
			e.fault = v.s
		} else {
			e.lose()
		}
		return calcArea{}, false
	}
	return v.a.at, true
}

// (They are given errors too: an error is a condition, and counts its like.)
func ifsFuncs() {
	addFuncs(map[string]calcFunc{
		"COUNTIF":  {least: 2, most: 2, args: "rv", errs: true, do: func(e *calcEval, in []calcVal) calcVal { return e.countIfs(in) }},
		"COUNTIFS": {least: 2, most: 254, args: ",rv", errs: true, do: func(e *calcEval, in []calcVal) calcVal { return e.countIfs(in) }},
		"SUMIF": {least: 2, most: 3, args: "rvr", errs: true, do: func(e *calcEval, in []calcVal) calcVal {
			t := e.sumIf(in)
			return t.total()
		}},
		"AVERAGEIF": {least: 2, most: 3, args: "rvr", errs: true, do: func(e *calcEval, in []calcVal) calcVal {
			t := e.sumIf(in)
			return t.average()
		}},
		"SUMIFS": {least: 3, most: 255, args: "r,rv", errs: true, do: func(e *calcEval, in []calcVal) calcVal {
			t := e.sumIfs(in)
			return t.total()
		}},
		"AVERAGEIFS": {least: 3, most: 255, args: "r,rv", errs: true, do: func(e *calcEval, in []calcVal) calcVal {
			t := e.sumIfs(in)
			return t.average()
		}},
		"MAXIFS": {least: 3, most: 255, args: "r,rv", errs: true, do: func(e *calcEval, in []calcVal) calcVal {
			t := e.sumIfs(in)
			return t.most(t.max)
		}},
		"MINIFS": {least: 3, most: 255, args: "r,rv", errs: true, do: func(e *calcEval, in []calcVal) calcVal {
			t := e.sumIfs(in)
			return t.most(t.min)
		}},
		"COUNTBLANK": {least: 1, most: 1, args: "r", do: func(e *calcEval, in []calcVal) calcVal {
			a, ok := e.block(in[0])
			if !ok {
				return errV("?")
			}
			n := a.rows() * a.cols()
			e.each(a, func(s *calcSheet, j int32) bool {
				if s.d.cells[j].v != "" {
					n--
				}
				return true
			})
			return numV(float64(n))
		}},
	})
}

func (e *calcEval) countIfs(in []calcVal) calcVal {
	conds, ok := e.condsOf(in, nil)
	if !ok {
		return errV("?")
	}
	n := 0
	more, _ := e.meeting(conds, calcArea{}, func(_, _ int32) bool { n++; return true })
	return numV(float64(n + more))
}

// sumIf adds up what is beside the cells that meet a condition. Its third
// argument only says where that begins: it is as large as the first.
func (e *calcEval) sumIf(in []calcVal) (t calcSums) {
	conds, ok := e.condsOf(in[:2], nil)
	if !ok {
		return t
	}
	a := conds[0].at
	if len(in) > 2 {
		b, ok := e.block(in[2])
		if !ok {
			return t
		}
		a = calcArea{b.s, b.c1, b.r1, b.c1 + a.c2 - a.c1, b.r1 + a.r2 - a.r1}
		if a.c2 > sheetMostCol || a.r2 > sheetMostRow {
			e.lose()
			return t
		}
	}
	return e.sumWhere(a, conds)
}

func (e *calcEval) sumIfs(in []calcVal) (t calcSums) {
	a, ok := e.block(in[0])
	if !ok {
		return t
	}
	conds, ok := e.condsOf(in[1:], &a)
	if !ok {
		return t
	}
	return e.sumWhere(a, conds)
}

func (e *calcEval) sumWhere(a calcArea, conds []calcCond) (t calcSums) {
	if a.s.hides(a) {
		e.lose()
		return t
	}
	e.meeting(conds, a, func(dr, dc int32) bool {
		e.look(1)
		j := a.s.find(a.c1+dc, a.r1+dr)
		if j < 0 {
			return true
		}
		if !e.ready(a.s, j, a) {
			return false
		}
		t.cell(a.s, j)
		return true
	})
	if t.mixed {
		e.lose()
	}
	return t
}
