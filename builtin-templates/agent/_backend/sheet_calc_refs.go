// sheet_calc_refs.go — what a formula refers to (D442): the cells of an area,
// their values, and the arrays that come of them.
//
// Where a range stands and one value is wanted, Excel takes the cell in the
// formula's own row or column, unless the formula is an array formula: a file
// says so of one that is (t="array"), and Excel shows an @ in the others.
// Inside SUMPRODUCT and a few more it goes through whole ranges by itself, but
// not everywhere (IF doesn't).
package main

import (
	"slices"
	"sort"
	"strings"
)

func (e *calcEval) oneOf(n *formulaNode) calcVal {
	if n.op == foArea && n.c1 == n.c2 && n.r1 == n.r2 { // (by far the most usual)
		if a, ok := e.placed(n); ok {
			return e.cell(a.s, a.c1, a.r1)
		}
		return e.lose()
	}
	return e.one(e.value(n))
}

// placed is where an area is, seen from the formula's cell.
func (e *calcEval) placed(n *formulaNode) (a calcArea, ok bool) {
	a = calcArea{e.s, n.c1, n.r1, n.c2, n.r2}
	if n.on != "" {
		if n.sheet == 0 {
			n.sheet = -1
			if i, ok := e.byName[strings.ToLower(n.on)]; ok {
				n.sheet = int32(i) + 1
			}
		}
		if n.sheet < 0 {
			return a, false
		}
		if a.s = e.sheet(int(n.sheet) - 1); a.s == nil {
			return a, false
		}
	}
	if e.dc|e.dr != 0 {
		if n.fix&fixC1 == 0 {
			a.c1 += e.dc
		}
		if n.fix&fixC2 == 0 {
			a.c2 += e.dc
		}
		if n.fix&fixR1 == 0 {
			a.r1 += e.dr
		}
		if n.fix&fixR2 == 0 {
			a.r2 += e.dr
		}
	}
	a.c1, a.c2, a.r1, a.r2 = min(a.c1, a.c2), max(a.c1, a.c2), min(a.r1, a.r2), max(a.r1, a.r2)
	return a, a.c1 >= 1 && a.r1 >= 1 && a.c2 <= sheetMostCol && a.r2 <= sheetMostRow
}

func areaV(a calcArea) calcVal { return calcVal{kind: vArea, a: &calcArray{at: a}} }

func (e *calcEval) area(n *formulaNode) calcVal {
	a, ok := e.placed(n)
	if !ok {
		return e.lose()
	}
	return areaV(a)
}

// areaOfSheets is the same cells of all sheets from one to another, in the
// order they have in the workbook.
func (e *calcEval) areaOfSheets(n *formulaNode) calcVal {
	from, ok1 := e.byName[strings.ToLower(n.on)]
	to, ok2 := e.byName[strings.ToLower(n.s)]
	a, ok := e.placed(n)
	if !ok1 || !ok2 || !ok {
		return e.lose()
	}
	out := &calcArray{}
	for i := min(from, to); i <= max(from, to); i++ {
		if e.b.sheets[i].Chart {
			continue
		}
		if a.s = e.sheet(i); a.s == nil {
			return e.lose()
		}
		if out.at.s == nil {
			out.at = a
		} else {
			out.more = append(out.more, a)
		}
	}
	return calcVal{kind: vArea, a: out}
}

// between is A1:INDEX(…), and what two areas have in common.
func (e *calcEval) between(n *formulaNode) calcVal {
	x, y := e.value(n.in[0]), e.value(n.in[1])
	if x.kind == vError {
		return x
	}
	if y.kind == vError {
		return y
	}
	if x.kind != vArea || y.kind != vArea || x.a.more != nil || y.a.more != nil || x.a.at.s != y.a.at.s {
		return e.lose()
	}
	a, b := x.a.at, y.a.at
	if n.op == foRange {
		return areaV(calcArea{a.s, min(a.c1, b.c1), min(a.r1, b.r1), max(a.c2, b.c2), max(a.r2, b.r2)})
	}
	a = calcArea{a.s, max(a.c1, b.c1), max(a.r1, b.r1), min(a.c2, b.c2), min(a.r2, b.r2)}
	if a.c1 > a.c2 || a.r1 > a.r2 {
		return errV(errNull)
	}
	return areaV(a)
}

// one is a value where one is wanted.
func (e *calcEval) one(v calcVal) calcVal {
	if v.kind != vArea {
		return v
	}
	a := v.a.at
	switch {
	case v.a.more != nil:
		return e.lose()
	case a.single():
		return e.cell(a.s, a.c1, a.r1)
	case e.array || e.native:
		return e.values(a)
	case a.c1 == a.c2:
		if e.r < a.r1 || e.r > a.r2 {
			return errV(errValue)
		}
		return e.cell(a.s, a.c1, e.r)
	case a.r1 == a.r2:
		if e.c < a.c1 || e.c > a.c2 {
			return errV(errValue)
		}
		return e.cell(a.s, e.c, a.r1)
	}
	return e.lose()
}

func (e *calcEval) cell(s *calcSheet, c, r int32) calcVal {
	e.look(1)
	j := s.find(c, r)
	if j < 0 {
		if s.hides(calcArea{s, c, r, c, r}) {
			return e.lose()
		}
		return calcVal{}
	}
	if !e.ready(s, j, calcArea{s, c, r, c, r}) {
		return errV("?")
	}
	return s.held(j)
}

// hides: there may be more in these cells than was read.
func (s *calcSheet) hides(a calcArea) bool {
	if s.d.Cut {
		return true
	}
	in := func(h rect) bool {
		return int(a.c1) <= h[2] && int(a.c2) >= h[0] && int(a.r1) <= h[3] && int(a.r2) >= h[1]
	}
	return slices.ContainsFunc(s.d.holes, in) || slices.ContainsFunc(s.d.mayFill, in)
}

// ready: the cell's value is there. If it is to be calculated first, all of
// what is asked for is.
func (e *calcEval) ready(s *calcSheet, j int32, all calcArea) bool {
	switch s.state[j] {
	case calcReady, calcHollow:
		return true
	case calcTodo:
		e.needs = append(e.needs, all)
	default: // it has no result, or it waits for this formula
		e.lose()
	}
	return false
}

func (s *calcSheet) held(j int32) calcVal {
	c := &s.d.cells[j]
	switch c.kind {
	case cellNumber:
		v := calcVal{kind: vNumber, n: s.nums[j]}
		if s.d.off != nil {
			v.off = float64(s.d.off[j])
		}
		return v
	case cellBool:
		return calcVal{kind: vBool, n: s.nums[j]}
	case cellError:
		return errV(c.v)
	}
	if c.v == "" && c.f == 0 {
		if s.state[j] == calcHollow {
			return calcVal{kind: vText, off: 1}
		}
		return calcVal{} // (it is there for its colour)
	}
	return textV(c.v)
}

// each gives f the cells there are in an area, row by row, until it answers
// false. false: some aren't calculated yet, or never will be.
func (e *calcEval) each(a calcArea, f func(s *calcSheet, j int32) bool) bool {
	s := a.s
	if s.hides(a) {
		e.lose()
		return false
	}
	if a.c1 == a.c2 {
		if int(a.c1) >= len(s.cols) {
			return true
		}
		l := s.cols[a.c1]
		for i := s.from(l, a.r1); i < len(l) && s.rowOf[l[i]] <= a.r2; i++ {
			e.look(1)
			if !e.ready(s, l[i], a) {
				return false
			}
			if !f(s, l[i]) {
				return true
			}
		}
		return true
	}
	rows := s.d.rows
	i := int(a.r1) - 1
	if i >= len(rows) || rows[i].r != a.r1 {
		i = sort.Search(len(rows), func(i int) bool { return rows[i].r >= a.r1 })
	}
	for ; i < len(rows) && rows[i].r <= a.r2; i++ {
		row := &rows[i]
		j, end := row.at, row.at+row.n
		if row.n > 0 && s.d.cells[j].c < a.c1 {
			for n := row.n; n > 0; { // (the first one that isn't before the area)
				if h := n / 2; s.d.cells[j+h].c < a.c1 {
					j, n = j+h+1, n-h-1
				} else {
					n = h
				}
			}
		}
		for ; j < end && s.d.cells[j].c <= a.c2; j++ {
			e.look(1)
			if !e.ready(s, j, a) {
				return false
			}
			if !f(s, j) {
				return true
			}
		}
	}
	return true
}

// hold counts the values of an array that is made. One inside the other they
// are all there at once.
func (e *calcEval) hold(n int) {
	e.look(n)
	if e.held += n; e.held > calcMostHeld {
		panic(errCalcDear)
	}
}

// values are an area's as an array. Rows below all of the sheet's cells are
// alike, so they are only counted.
func (e *calcEval) values(a calcArea) calcVal {
	out := &calcArray{rows: a.rows(), cols: a.cols()}
	if a.r2 > a.s.used+1 {
		keep := max(1, int(a.s.used+1-a.r1)+1)
		out.rows, out.tail = keep, out.rows-keep
		a.r2 = a.r1 + int32(keep) - 1
	}
	if out.rows*out.cols > calcMostGrid {
		return e.lose()
	}
	if g := e.grids[a]; g != nil && g.tail == out.tail {
		return calcVal{kind: vArray, a: g}
	}
	e.hold(out.rows * out.cols)
	out.v = make([]calcVal, out.rows*out.cols)
	if !e.each(a, func(s *calcSheet, j int32) bool {
		out.v[int(s.rowOf[j]-a.r1)*out.cols+int(s.d.cells[j].c-a.c1)] = s.held(j)
		return true
	}) {
		return errV("?")
	}
	if len(out.v) > 1000 {
		e.keep(len(out.v))
		e.grids[a] = out
	}
	return calcVal{kind: vArray, a: out}
}

// pick is a value of an array: a single row goes for each row, a single
// column for each column, and beyond the others there is nothing.
func (a *calcArray) pick(r, c int) calcVal {
	switch {
	case a.rows == 1 && a.tail == 0:
		r = 0
	case r >= a.rows+a.tail:
		return errV(errNA)
	case r >= a.rows:
		r = a.rows - 1
	}
	if a.cols == 1 {
		c = 0
	} else if c >= a.cols {
		return errV(errNA)
	}
	return a.v[r*a.cols+c]
}

// flat has all rows of an array written out.
func (e *calcEval) flat(v calcVal) calcVal {
	if v.kind != vArray || v.a.tail == 0 {
		return v
	}
	n := *v.a
	n.rows, n.tail = n.rows+n.tail, 0
	if n.rows*n.cols > calcMostGrid {
		return e.lose()
	}
	e.hold(n.rows * n.cols)
	n.v = append(make([]calcVal, 0, n.rows*n.cols), v.a.v...)
	last := n.v[len(n.v)-n.cols:]
	for len(n.v) < n.rows*n.cols {
		n.v = append(n.v, last...)
	}
	return calcVal{kind: vArray, a: &n}
}

func (e *calcEval) constant(n *formulaNode) calcVal {
	if n.list == nil {
		n.list = &calcArray{cols: int(n.c1), rows: len(n.in) / int(n.c1)}
		for _, x := range n.in {
			n.list.v = append(n.list.v, e.value(x))
		}
	}
	return calcVal{kind: vArray, a: n.list}
}

// spread calls each for every value of the arrays among in: a single one
// goes with all of the others.
func (e *calcEval) spread(in []calcVal, each func(x []calcVal) calcVal) calcVal {
	out := &calcArray{rows: 1, cols: 1}
	all, tails := 1, false
	for _, v := range in {
		if v.kind == vArray {
			out.rows, out.cols = max(out.rows, v.a.rows), max(out.cols, v.a.cols)
			all = max(all, v.a.rows+v.a.tail)
			tails = tails || v.a.tail > 0
		}
	}
	if tails {
		for _, v := range in {
			if v.kind == vArray && v.a.rows+v.a.tail != all && v.a.rows+v.a.tail != 1 {
				return e.lose()
			}
		}
		out.tail = all - out.rows
	}
	if out.rows*out.cols > calcMostGrid {
		return e.lose()
	}
	e.hold(out.rows * out.cols)
	out.v = make([]calcVal, 0, out.rows*out.cols)
	x := append([]calcVal(nil), in...)
	for r := range out.rows {
		for c := range out.cols {
			for i := range in {
				if in[i].kind == vArray {
					x[i] = in[i].a.pick(r, c)
				}
			}
			v := each(x)
			if v.kind == vArea { // (one that answers with cells isn't for arrays)
				return e.lose()
			}
			if len(v.s) > 48 { // a text of its own for each takes more than its place
				e.hold(len(v.s) / 48)
			}
			out.v = append(out.v, v)
		}
	}
	return calcVal{kind: vArray, a: out}
}
