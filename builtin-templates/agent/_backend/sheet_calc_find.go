// sheet_calc_find.go — the functions that look something up, and those that
// make a reference (D442): VLOOKUP, MATCH, INDEX, OFFSET, INDIRECT…
//
// To look for the next smaller value Excel halves what is left again and
// again, which finds it only in values that are in order. In others it finds
// something, and what isn't certain.
package main

import (
	"math"
	"slices"
	"sort"
	"strings"
)

// calcLine is what is looked through: cells beside or below each other, or
// the values of an array.
type calcLine struct {
	at     calcArea // (at.s nil: an array)
	v      []calcVal
	across bool
	n      int
}

// line is a value as one. An area of several rows and columns is none.
func (e *calcEval) line(v calcVal) (l calcLine, ok bool) {
	switch {
	case v.kind == vArea && v.a.more == nil && (v.a.at.c1 == v.a.at.c2 || v.a.at.r1 == v.a.at.r2):
		l = calcLine{at: v.a.at, across: v.a.at.r1 == v.a.at.r2 && v.a.at.c1 != v.a.at.c2}
		l.n = max(l.at.rows(), l.at.cols())
		return l, true
	case v.kind == vArray:
		if v = e.flat(v); v.kind == vArray && (v.a.rows == 1 || v.a.cols == 1) {
			return calcLine{v: v.a.v, across: v.a.rows == 1 && v.a.cols > 1, n: len(v.a.v)}, true
		}
	}
	return l, false
}

// lineValue is the one at place i, from 0.
func (e *calcEval) lineValue(l calcLine, i int) calcVal {
	switch {
	case l.at.s == nil:
		return l.v[i]
	case l.across:
		return e.cell(l.at.s, l.at.c1+int32(i), l.at.r1)
	}
	return e.cell(l.at.s, l.at.c1, l.at.r1+int32(i))
}

// eachOf gives f the values of a line that there are, from its beginning.
func (e *calcEval) eachOf(l calcLine, f func(i int, v calcVal) bool) {
	if l.at.s == nil {
		e.look(len(l.v))
		for i, v := range l.v {
			if !f(i, v) {
				return
			}
		}
		return
	}
	e.each(l.at, func(s *calcSheet, j int32) bool {
		v := s.held(j)
		if v.kind == vEmpty {
			return true
		}
		if l.across {
			return f(int(s.d.cells[j].c-l.at.c1), v)
		}
		return f(int(s.rowOf[j]-l.at.r1), v)
	})
}

// exact finds v itself (-1: it isn't there): the first one, or the last. In a
// text * and ? stand for others, with wild.
func (e *calcEval) exact(v calcVal, l calcLine, wild, last bool) int {
	found := -1
	var pattern []rune
	switch {
	case v.kind == vEmpty || v.kind == vText && (v.off > 0 || v.s == "" || len(v.s) > excelMostText) || v.kind == vNumber && v.off > math.Abs(v.n)*0x1p-40:
		e.lose() // what an empty cell is looked up as isn't certain, nor what a number that may be another one finds
		return -1
	case v.kind == vText && wild && isWild(v.s):
		pattern = e.pattern(v.s)
	}
	same := func(x calcVal) bool {
		if x.kind != v.kind {
			return false
		}
		switch v.kind {
		case vNumber:
			if sameNumber(v, x) {
				return true
			}
			if v.n == x.n || near(v.n, x.n) { // the same to 15 digits only
				e.lose()
			}
			return false
		case vBool:
			return x.n == v.n
		}
		if pattern != nil {
			e.look(len(x.s) * len(pattern) / 64)
			return wildMatch(pattern, []rune(strings.ToLower(x.s)), true)
		}
		same, sure := sameText(x.s, v.s)
		if !sure {
			e.lose()
		}
		return same
	}
	if l.at.s != nil && !l.across && pattern == nil {
		if f := e.finder(l.at.s, l.at.c1); f != nil {
			if l.at.s.hides(l.at) {
				e.lose()
				return -1
			}
			list := f.find(l.at.s, v, l.at.r1, l.at.r2)
			e.look(1 + len(list))
			for i := range list {
				j := list[i]
				if last {
					j = list[len(list)-1-i]
				}
				if !e.ready(l.at.s, j, l.at) {
					return -1
				}
				if same(l.at.s.held(j)) {
					return int(l.at.s.rowOf[j] - l.at.r1)
				}
			}
			return -1
		}
	}
	e.eachOf(l, func(i int, x calcVal) bool {
		if same(x) {
			found = i
		}
		return found < 0 || last
	})
	return found
}

// calcOrder is what is known of the order of a line's values: from first to
// first+len(v) they are of one kind, and up or down in order.
type calcOrder struct {
	first    int
	v        []calcVal
	up, down bool
}

// orderOf looks whether a line is in order. A heading before the values
// doesn't matter, and neither do empty cells after them; anything between
// them does.
func (e *calcEval) orderOf(l calcLine) *calcOrder {
	if l.at.s != nil {
		if o := e.orders[l.at]; o != nil {
			return o
		}
	}
	o := &calcOrder{up: true, down: true}
	next, fine := -1, true
	e.eachOf(l, func(i int, v calcVal) bool {
		switch {
		case v.kind == vError || v.kind == vText && v.s == "":
			fine = false
		case len(o.v) > 0 && v.kind == o.v[0].kind && i == next:
			switch p := o.v[len(o.v)-1]; {
			case near(p.n, v.n):
				fine = false
			case v.kind == vText:
				c, sure := orderText(p.s, v.s)
				fine = fine && sure
				o.up, o.down = o.up && c <= 0, o.down && c >= 0
			default:
				o.up, o.down = o.up && p.n <= v.n, o.down && p.n >= v.n
			}
			if o.v = append(o.v, v); len(o.v)&1023 == 0 {
				e.hold(1024)
			}
		case len(o.v) == 0 || len(o.v) == 1 && o.v[0].kind == vText && v.kind == vNumber:
			o.first, o.v = i, append(o.v[:0], v)
		default:
			fine = false
		}
		next = i + 1
		return fine
	})
	if !fine {
		o.v = nil
	}
	if l.at.s != nil && !e.lost && len(e.needs) == 0 {
		e.keep(len(o.v) + 8)
		e.orders[l.at] = o
	}
	return o
}

// nearest finds the last value that isn't more than v (-1: there is none), or
// with down, in values that go down, the last that isn't less.
func (e *calcEval) nearest(v calcVal, l calcLine, down bool) int {
	if v.kind == vNumber && v.n > 1e300 && !down { // the last number of a column, in whatever order: it is less, as all are
		last := -1
		e.eachOf(l, func(i int, x calcVal) bool {
			if x.kind == vNumber {
				last = i
			}
			if x.kind == vError || x.n > 1e300 {
				e.lose() // (whether errors are passed over, as in LOOKUP(2,1/…))
			}
			return true
		})
		return last
	}
	o := e.orderOf(l)
	if v.kind == vEmpty || v.off > 0 && v.kind == vText || len(o.v) == 0 || o.v[0].kind != v.kind || !down && !o.up || down && !o.down {
		e.lose()
		return -1
	}
	beyond := func(i int) bool {
		x, c := o.v[i], 0
		if v.kind == vText {
			var sure bool
			if c, sure = orderText(x.s, v.s); !sure {
				e.lose()
			}
		} else {
			if near(x.n, v.n) || v.off > 0 && math.Abs(x.n-v.n) <= v.off {
				e.lose()
			}
			if x.n > v.n {
				c = 1
			} else if x.n < v.n {
				c = -1
			}
		}
		return !down && c > 0 || down && c < 0
	}
	i := sort.Search(len(o.v), beyond) - 1 // (which looks at the one after it too)
	if i < 0 {
		return -1
	}
	if down && i > 0 && v.kind == vNumber && o.v[i-1].n == o.v[i].n {
		e.lose() // which of several alike
	}
	return o.first + i
}

// calcLookup is VLOOKUP, and HLOOKUP across.
func calcLookup(across bool) calcFunc {
	return calcFunc{least: 3, most: 4, args: "vrvv", once: true, gaps: true, do: func(e *calcEval, in []calcVal) calcVal {
		v := in[1]
		if v.kind != vArea && v.kind != vArray || v.kind == vArea && v.a.more != nil {
			return e.lose()
		}
		if v = e.flat(v); v.kind == vError {
			return v
		}
		rows, cols := v.a.rows, v.a.cols
		if v.kind == vArea {
			rows, cols = v.a.at.rows(), v.a.at.cols()
		}
		at, wide := e.whole(in, 2, 1), cols
		if across {
			wide = rows
		}
		if at < 1 {
			return errV(errValue)
		}
		if at > float64(wide) {
			return errV(errRef)
		}
		var l calcLine
		if v.kind == vArea {
			a := v.a.at
			if across {
				a.r2 = a.r1
			} else {
				a.c2 = a.c1
			}
			l = calcLine{at: a, across: across, n: max(a.rows(), a.cols())}
		} else {
			for i := range v.a.v {
				if across && i < cols || !across && i%cols == 0 {
					l.v = append(l.v, v.a.v[i])
				}
			}
			l.across, l.n = across, len(l.v)
		}
		found := -1
		if len(in) < 4 || e.truth(in[3]) {
			found = e.nearest(in[0], l, false)
		} else {
			found = e.exact(in[0], l, true, false)
		}
		if e.fault != "" {
			return calcVal{}
		}
		if found < 0 {
			return errV(errNA)
		}
		r, c := found, int(at)-1
		if across {
			r, c = c, r
		}
		if v.kind == vArea {
			return e.cell(v.a.at.s, v.a.at.c1+int32(c), v.a.at.r1+int32(r))
		}
		return v.a.pick(r, c)
	}}
}

// calcIndex answers with cells where it is given cells.
func calcIndex(e *calcEval, in []calcVal) calcVal {
	v := e.flat(in[0])
	if v.kind != vArea && v.kind != vArray || v.kind == vArea && v.a.more != nil || len(in) == 4 && e.num(in, 3, 1) != 1 {
		if v.kind == vError {
			return v
		}
		return e.lose()
	}
	rows, cols := v.a.rows, v.a.cols
	if v.kind == vArea {
		rows, cols = v.a.at.rows(), v.a.at.cols()
	}
	r, c := e.whole(in, 1, 0), e.whole(in, 2, 0)
	if len(in) < 3 {
		switch {
		case rows == 1 && cols > 1:
			r, c = 1, r
		case cols > 1:
			return e.lose()
		}
	}
	if r < 0 || c < 0 {
		return errV(errValue)
	}
	if r > float64(rows) || c > float64(cols) {
		return errV(errRef)
	}
	r1, r2, c1, c2 := 1, rows, 1, cols
	if r > 0 {
		r1, r2 = int(r), int(r)
	}
	if c > 0 {
		c1, c2 = int(c), int(c)
	}
	if v.kind == vArea {
		a := v.a.at
		return areaV(calcArea{a.s, a.c1 + int32(c1) - 1, a.r1 + int32(r1) - 1, a.c1 + int32(c2) - 1, a.r1 + int32(r2) - 1})
	}
	if r1 == r2 && c1 == c2 {
		return v.a.pick(r1-1, c1-1)
	}
	out := &calcArray{rows: r2 - r1 + 1, cols: c2 - c1 + 1}
	for y := r1; y <= r2; y++ {
		for x := c1; x <= c2; x++ {
			out.v = append(out.v, v.a.v[(y-1)*cols+x-1])
		}
	}
	return calcVal{kind: vArray, a: out}
}

func calcMatch(e *calcEval, in []calcVal) calcVal {
	l, ok := e.line(in[1])
	if !ok {
		if in[1].kind == vArea && in[1].a.more == nil {
			return errV(errNA)
		}
		return e.lose()
	}
	how, i := 1.0, 0
	if len(in) > 2 {
		how = e.num(in, 2, 1)
	}
	switch {
	case how == 0:
		i = e.exact(in[0], l, true, false)
	case how == 1 || how == -1:
		i = e.nearest(in[0], l, how < 0)
	default:
		return e.lose()
	}
	if i < 0 {
		return errV(errNA)
	}
	return numV(float64(i + 1))
}

// xfind is where XLOOKUP and XMATCH find something (-1: nowhere).
func (e *calcEval) xfind(in []calcVal, l calcLine, mode, from int) int {
	how, way := e.num(in, mode, 0), e.num(in, from, 1)
	if way != 1 && way != -1 || how != 0 && how != -1 && how != 1 && how != 2 {
		e.lose()
		return -1
	}
	i := e.exact(in[0], l, how == 2, way < 0)
	if i >= 0 || how == 0 || how == 2 {
		return i
	}
	// the next one smaller, or larger, wherever it is
	best := calcVal{}
	e.eachOf(l, func(k int, x calcVal) bool {
		if x.kind != in[0].kind {
			return true
		}
		c := e.compare(x, in[0], false)
		if c == 0 || c < 0 != (how < 0) {
			return true
		}
		if i >= 0 {
			if c = e.compare(x, best, false); c == 0 && way > 0 || c != 0 && c < 0 == (how < 0) {
				return true
			}
		}
		i, best = k, x
		return true
	})
	return i
}

func calcXlookup(e *calcEval, in []calcVal) calcVal {
	if in[0].kind == vError {
		return in[0]
	}
	l, ok := e.line(in[1])
	back := in[2]
	if !ok || back.kind != vArea && back.kind != vArray || back.kind == vArea && back.a.more != nil {
		return e.lose()
	}
	if back = e.flat(back); back.kind == vError {
		return back
	}
	i := e.xfind(in, l, 4, 5)
	if i < 0 {
		switch {
		case len(in) < 4 || in[3] == gapV:
			return errV(errNA)
		case in[3].kind == vEmpty: // an empty cell is something else than nothing said
			return e.lose()
		}
		return in[3]
	}
	rows, cols := back.a.rows, back.a.cols
	if back.kind == vArea {
		rows, cols = back.a.at.rows(), back.a.at.cols()
	}
	// (of a single cell it doesn't show whether rows or columns were meant)
	r1, r2, c1, c2 := i, i, 0, cols-1
	if l.across || l.n == 1 && rows > 1 {
		r1, r2, c1, c2 = 0, rows-1, i, i
	}
	if l.across && l.n != cols || !l.across && l.n > 1 && l.n != rows || l.n == 1 && rows > 1 && cols > 1 {
		return errV(errValue)
	}
	if back.kind == vArea {
		a := back.a.at
		return areaV(calcArea{a.s, a.c1 + int32(c1), a.r1 + int32(r1), a.c1 + int32(c2), a.r1 + int32(r2)})
	}
	if r1 != r2 || c1 != c2 {
		return e.lose()
	}
	return back.a.pick(r1, c1)
}

// calcLookupOld is LOOKUP: the last value that isn't more than what is asked
// for. With 1/(…) it is much used to find the last row where something is so:
// the others are errors, and nothing is as much as 2.
func calcLookupOld(e *calcEval, in []calcVal) calcVal {
	l, ok := e.line(in[1])
	if !ok || in[0].kind == vError {
		return e.lose()
	}
	to := l
	if len(in) > 2 {
		if to, ok = e.line(in[2]); !ok || to.n < l.n {
			return e.lose()
		}
	}
	i := -1
	if errs := slices.ContainsFunc(l.v, func(v calcVal) bool { return v.kind == vError }); errs && in[0].kind == vNumber && in[0].off == 0 {
		for k, v := range l.v {
			switch {
			case v.kind == vError:
				continue
			case v.kind != vNumber || v.n >= in[0].n:
				return e.lose()
			}
			i = k
		}
	} else {
		i = e.nearest(in[0], l, false)
	}
	if i < 0 {
		return errV(errNA)
	}
	return e.lineValue(to, i)
}

func calcOffset(e *calcEval, in []calcVal) calcVal {
	a, ok := e.block(in[0])
	if !ok {
		return errV("?")
	}
	size := func(i, without int) float64 {
		if i < len(in) && in[i].kind == vEmpty {
			e.lose()
		}
		return e.signed(in, i, float64(without))
	}
	dr, dc := e.signed(in, 1, 0), e.signed(in, 2, 0)
	h, w := size(3, a.rows()), size(4, a.cols())
	if h < 0 || w < 0 { // (it isn't allowed, and works)
		return e.lose()
	}
	r1, c1 := float64(a.r1)+dr, float64(a.c1)+dc
	r2, c2 := r1+h-1, c1+w-1
	if h == 0 || w == 0 {
		return errV(errRef)
	}
	if r1 < 1 || c1 < 1 || r2 > sheetMostRow || c2 > sheetMostCol {
		return errV(errRef)
	}
	return areaV(calcArea{a.s, int32(c1), int32(r1), int32(c2), int32(r2)})
}

// calcIndirect is the reference a text names, written as A1.
func calcIndirect(e *calcEval, in []calcVal) calcVal {
	s := e.text(in, 0, "")
	if len(in) > 1 && !e.truth(in[1]) || s != strings.TrimSpace(s) || strings.HasPrefix(s, "=") || strings.ContainsAny(s, "[]") {
		return e.lose()
	}
	t := e.tree(s)
	if t == nil {
		if s == "" || !strings.ContainsAny(s, "!:'(") {
			return errV(errRef)
		}
		return e.lose()
	}
	switch t.op {
	case foArea:
		if t.on != "" {
			if _, ok := e.byName[strings.ToLower(t.on)]; !ok {
				return errV(errRef)
			}
		}
		was := *e
		e.dc, e.dr = 0, 0
		v := e.area(t)
		e.dc, e.dr = was.dc, was.dr
		return v
	case foName:
		if t.on == "" && len(e.named().defs[strings.ToLower(t.s)]) == 0 {
			return errV(errRef)
		}
		return e.name(t)
	}
	return e.lose()
}

// placeOf is ROW and COLUMN.
func placeOf(rows bool) calcFunc {
	return calcFunc{most: 1, args: "r", do: func(e *calcEval, in []calcVal) calcVal {
		a := calcArea{e.s, e.c, e.r, e.c, e.r}
		if len(in) > 0 {
			var ok bool
			if a, ok = e.block(in[0]); !ok {
				return errV("?")
			}
		}
		from, n := int(a.c1), a.cols()
		if rows {
			from, n = int(a.r1), a.rows()
		}
		if n == 1 {
			return numV(float64(from))
		}
		if !e.array && !e.native { // (the first of them, or all where a function takes several)
			return e.lose()
		}
		e.hold(n)
		out := &calcArray{rows: 1, cols: n}
		if rows {
			out.rows, out.cols = n, 1
		}
		for i := range n {
			out.v = append(out.v, numV(float64(from+i)))
		}
		return calcVal{kind: vArray, a: out}
	}}
}

func sizeOf(rows bool) calcFunc {
	return calcFunc{least: 1, most: 1, args: "r", do: func(e *calcEval, in []calcVal) calcVal {
		r, c := 0, 0
		switch v := in[0]; {
		case v.kind == vArea && v.a.more == nil:
			r, c = v.a.at.rows(), v.a.at.cols()
		case v.kind == vArray:
			r, c = v.a.rows+v.a.tail, v.a.cols
		default:
			return e.lose()
		}
		if rows {
			return numV(float64(r))
		}
		return numV(float64(c))
	}}
}

func findFuncs() {
	addFuncs(map[string]calcFunc{
		"VLOOKUP":  calcLookup(false),
		"HLOOKUP":  calcLookup(true),
		"MATCH":    {least: 2, most: 3, args: "vrv", gaps: true, do: calcMatch},
		"INDEX":    {least: 2, most: 4, args: "aw", gaps: true, do: calcIndex},
		"LOOKUP":   {least: 2, most: 3, args: "vaa", once: true, do: calcLookupOld},
		"XLOOKUP":  {least: 3, most: 6, args: "wrrwww", gaps: true, errs: true, do: calcXlookup},
		"OFFSET":   {least: 3, most: 5, args: "rwwww", gaps: true, do: calcOffset},
		"INDIRECT": {least: 1, most: 2, args: "ww", do: calcIndirect},
		"XMATCH": {least: 2, most: 4, args: "wrww", gaps: true, do: func(e *calcEval, in []calcVal) calcVal {
			l, ok := e.line(in[1])
			if !ok {
				return e.lose()
			}
			i := e.xfind(in, l, 2, 3)
			if i < 0 {
				return errV(errNA)
			}
			return numV(float64(i + 1))
		}},
		"ROW": placeOf(true), "COLUMN": placeOf(false),
		"ROWS": sizeOf(true), "COLUMNS": sizeOf(false),
		"TRANSPOSE": {least: 1, most: 1, args: "r", do: func(e *calcEval, in []calcVal) calcVal {
			if !e.array {
				return e.lose()
			}
			v := e.flat(e.one(in[0]))
			if v.kind != vArray {
				return v
			}
			out := &calcArray{rows: v.a.cols, cols: v.a.rows}
			for c := range v.a.cols {
				for r := range v.a.rows {
					out.v = append(out.v, v.a.v[r*v.a.cols+c])
				}
			}
			return calcVal{kind: vArray, a: out}
		}},
		"ADDRESS": {least: 2, most: 4, args: "vvvv", do: func(e *calcEval, in []calcVal) calcVal {
			r, c, how := e.whole(in, 0, 1), e.whole(in, 1, 1), e.whole(in, 2, 1)
			if len(in) > 3 && !e.truth(in[3]) {
				return e.lose()
			}
			if r < 1 || c < 1 || r > sheetMostRow || c > sheetMostCol || how < 1 || how > 4 {
				return errV(errValue)
			}
			a := cellAt{c: int(c), r: int(r), fixR: how < 3, fixC: how == 1 || how == 3}
			return textV(string(a.append(nil, 0, 0)))
		}},
	})
}
