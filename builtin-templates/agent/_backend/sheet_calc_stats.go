// sheet_calc_stats.go — sums, averages and counts, and SUBTOTAL, which is all
// of them (D442). In cells and arrays only numbers count: a number kept as a
// text doesn't, nor does TRUE. Given as an argument itself, both do.
package main

import (
	"math"
	"strings"
)

// calcSums is what SUM, COUNT, AVERAGE, MAX and MIN know of some numbers.
type calcSums struct {
	n, adds  int     // adds: how many aren't 0
	sum, abs float64 // abs: of the numbers without their signs
	off      float64
	min, max calcVal
	frac     bool   // some aren't whole
	bad      string // the first error among the cells
	mixed    bool   // there are several: which one Excel gives isn't certain
	r2       int32  // of an area: down to which row
}

func (t *calcSums) add(v calcVal) {
	if t.n == 0 || v.n < t.min.n {
		t.min = v
	}
	if t.n == 0 || v.n > t.max.n {
		t.max = v
	}
	t.n++
	if v.n != 0 {
		t.adds++
	}
	t.sum += v.n
	t.abs += math.Abs(v.n)
	t.off += v.off
	t.frac = t.frac || v.n != math.Trunc(v.n)
}

func (t *calcSums) fail(s string) {
	if t.bad == "" {
		t.bad = s
	}
	t.mixed = t.mixed || t.bad != s
}

func (t *calcSums) cell(s *calcSheet, j int32) {
	switch c := &s.d.cells[j]; c.kind {
	case cellNumber:
		v := calcVal{kind: vNumber, n: s.nums[j]}
		if s.d.off != nil {
			v.off = float64(s.d.off[j])
		}
		t.add(v)
	case cellError:
		t.fail(c.v)
	}
}

// join adds the numbers of o.
func (t *calcSums) join(o *calcSums) {
	if o.bad != "" {
		t.fail(o.bad)
	}
	t.mixed = t.mixed || o.mixed
	if o.n == 0 {
		return
	}
	if t.n == 0 || o.min.n < t.min.n {
		t.min = o.min
	}
	if t.n == 0 || o.max.n > t.max.n {
		t.max = o.max
	}
	t.n += o.n
	t.adds += o.adds
	t.sum += o.sum
	t.abs += o.abs
	t.off += o.off
	t.frac = t.frac || o.frac
}

// total is the sum. In which order Excel adds isn't known, and that decides
// the last digits, unless they are whole numbers.
func (t *calcSums) total() calcVal {
	if t.bad != "" {
		return errV(t.bad)
	}
	v := calcVal{kind: vNumber, n: t.sum, off: t.off}
	if t.adds > 2 && t.sum != 0 && (t.frac || t.abs >= 1<<53) {
		v.off += t.abs * 0x1p-53 * math.Sqrt(float64(t.adds)) // (what rounding so often comes to)
	}
	return v
}

func (t *calcSums) average() calcVal {
	if t.bad == "" && t.n == 0 {
		return errV(errDiv)
	}
	v := t.total()
	v.n, v.off = v.n/float64(max(t.n, 1)), v.off/float64(max(t.n, 1))
	return v
}

// most is the largest or the smallest; of no numbers it is 0.
func (t *calcSums) most(v calcVal) calcVal {
	if t.bad != "" {
		return errV(t.bad)
	}
	if t.n == 0 {
		return numV(0)
	}
	return v
}

// tally is what SUM and its like know of all their arguments.
func (e *calcEval) tally(in []calcVal) (t calcSums) {
	for _, v := range in {
		switch v.kind {
		case vArea:
			for i := range 1 + len(v.a.more) {
				a := v.a.at
				if i > 0 {
					a = v.a.more[i-1]
				}
				if o := e.sumsOf(a); o != nil {
					t.join(o)
				}
			}
		case vArray:
			for i, x := range v.a.v {
				switch {
				case x.kind == vError:
					t.fail(x.s)
				case x.kind == vNumber && v.a.tail > 0 && i >= len(v.a.v)-v.a.cols: // it stands for more of its kind
					if x.n != 0 {
						e.lose()
					}
					t.add(x)
					t.n += v.a.tail
				case x.kind == vNumber:
					t.add(x)
				}
			}
			e.look(len(v.a.v))
		case vError:
			t.fail(v.s)
		default:
			n, off := e.number(v)
			if e.fault != "" {
				e.fault = ""
				t.fail(errValue)
				continue
			}
			t.add(calcVal{kind: vNumber, n: n, off: off})
		}
	}
	return t
}

// sumsOf is an area's. A column of shares (B2/SUM(B$2:B$99)) asks for the
// same again and again, and one of running totals (SUM(B$2:B9), SUM(B$2:B10)…)
// goes on from the one before.
func (e *calcEval) sumsOf(a calcArea) *calcSums {
	if t := a.s.sums[a]; t != nil {
		return t
	}
	begin := calcArea{a.s, a.c1, a.r1, a.c2, 0}
	was := a.s.sums[begin]
	t := &calcSums{}
	rest := a
	if was != nil && was.r2 <= a.r2 {
		*t = *was
		rest.r1 = was.r2 + 1
	}
	t.r2 = a.r2
	if rest.r1 <= rest.r2 && !e.each(rest, func(s *calcSheet, j int32) bool { t.cell(s, j); return true }) {
		return nil
	}
	if len(a.s.sums) > 1<<12 {
		clear(a.s.sums)
	}
	if a.s.sums[begin] = t; a.r2-rest.r1 > 64 {
		a.s.sums[a] = t
	}
	return t
}

// numbers gives f each number among arguments, one after the other. false:
// there is an error among them, which is e.fault.
func (e *calcEval) numbers(in []calcVal, f func(v calcVal)) bool {
	var t calcSums
	for _, v := range in {
		switch v.kind {
		case vArea:
			for i := range 1 + len(v.a.more) {
				a := v.a.at
				if i > 0 {
					a = v.a.more[i-1]
				}
				e.each(a, func(s *calcSheet, j int32) bool {
					switch s.d.cells[j].kind {
					case cellNumber:
						f(s.held(j))
					case cellError:
						t.fail(s.d.cells[j].v)
					}
					return true
				})
			}
		case vArray:
			if v = e.flat(v); v.kind != vArray {
				return false
			}
			for _, x := range v.a.v {
				if x.kind == vNumber {
					f(x)
				} else if x.kind == vError {
					t.fail(x.s)
				}
			}
			e.look(len(v.a.v))
		case vError:
			t.fail(v.s)
		default:
			n, off := e.number(v)
			if e.fault != "" {
				e.fault = ""
				t.fail(errValue)
				continue
			}
			f(calcVal{kind: vNumber, n: n, off: off})
		}
	}
	if t.mixed {
		e.lose()
	}
	e.fault = t.bad
	return t.bad == ""
}

// list are the numbers among arguments, in their order.
func (e *calcEval) list(in []calcVal) (l []float64) {
	e.numbers(in, func(v calcVal) {
		if v.off > math.Abs(v.n)*0x1p-40 {
			e.lose()
		}
		l = append(l, v.n)
	})
	return l
}

func statsFuncs() {
	sums := func(do func(t *calcSums) calcVal) func(e *calcEval, in []calcVal) calcVal {
		return func(e *calcEval, in []calcVal) calcVal {
			t := e.tally(in)
			if t.mixed {
				e.lose()
			}
			return do(&t)
		}
	}
	addFuncs(map[string]calcFunc{
		"SUM":     {least: 1, most: 255, args: "r", errs: true, gaps: true, do: sums((*calcSums).total)},
		"AVERAGE": {least: 1, most: 255, args: "r", errs: true, do: sums((*calcSums).average)},
		"MAX":     {least: 1, most: 255, args: "r", errs: true, gaps: true, do: sums(func(t *calcSums) calcVal { return t.most(t.max) })},
		"MIN":     {least: 1, most: 255, args: "r", errs: true, gaps: true, do: sums(func(t *calcSums) calcVal { return t.most(t.min) })},
		"COUNT": {least: 1, most: 255, args: "r", errs: true, do: func(e *calcEval, in []calcVal) calcVal {
			// (a text that is no number, and an error, aren't counted, and that is all)
			t := e.tally(in)
			return numV(float64(t.n))
		}},
		"COUNTA": {least: 1, most: 255, args: "r", errs: true, do: calcCountA},
		"PRODUCT": {least: 1, most: 255, args: "r", errs: true, do: func(e *calcEval, in []calcVal) calcVal {
			p, n := numV(1), 0
			e.numbers(in, func(v calcVal) {
				p.off = math.Abs(p.n)*v.off + math.Abs(v.n)*p.off
				p.n, n = p.n*v.n, n+1
			})
			if n == 0 {
				return numV(0)
			}
			if n > 2 && (p.n != math.Trunc(p.n) || math.Abs(p.n) >= 1<<53) {
				p.off += math.Abs(p.n) * float64(n) * 0x1p-53
			}
			return p
		}},
		"SUMSQ": {least: 1, most: 255, args: "r", errs: true, do: func(e *calcEval, in []calcVal) calcVal {
			var t calcSums
			e.numbers(in, func(v calcVal) { t.add(calcVal{n: v.n * v.n, off: 2 * math.Abs(v.n) * v.off}) })
			return t.total()
		}},
		"SUBTOTAL": {least: 2, most: 255, args: "vr", do: calcSubtotal},
	})
}

func calcCountA(e *calcEval, in []calcVal) calcVal {
	n := 0
	for _, v := range in {
		switch v.kind {
		case vArea:
			for i := range 1 + len(v.a.more) {
				a := v.a.at
				if i > 0 {
					a = v.a.more[i-1]
				}
				e.each(a, func(s *calcSheet, j int32) bool {
					if s.state[j] == calcHollow {
						e.lose()
					}
					if c := &s.d.cells[j]; c.v != "" || c.f > 0 {
						n++
					}
					return true
				})
			}
		case vArray:
			if v = e.flat(v); v.kind != vArray {
				return v
			}
			for _, x := range v.a.v {
				if x.off > 0 && x.kind == vText {
					e.lose()
				}
				if x.kind != vEmpty {
					n++
				}
			}
		case vEmpty:
			return e.lose()
		default:
			n++
		}
	}
	return numV(float64(n))
}

// subtotals: the formula is a SUBTOTAL, which another one leaves out. What
// becomes of one that is a part of a formula isn't certain, nor of AGGREGATE.
func (e *calcEval) subtotals(f string) bool {
	up := strings.ToUpper(f)
	if !strings.Contains(up, "SUBTOTAL(") && !strings.Contains(up, "AGGREGATE(") {
		return false
	}
	if t := e.tree(f); t == nil || t.op != foCall || t.s != "SUBTOTAL" {
		e.lose()
	}
	return true
}

// calcSubtotal is one of eleven functions, over the cells that aren't
// subtotals themselves. From 101 on it leaves out rows somebody hid; rows a
// filter hides it always leaves out, and the file doesn't say which of the two
// hid one.
func calcSubtotal(e *calcEval, in []calcVal) calcVal {
	code := int(e.whole(in, 0, 0))
	seen := code > 100
	if seen {
		code -= 100
	}
	if code < 1 || code > 11 {
		return errV(errValue)
	}
	var t calcSums
	var l []float64
	all := 0
	for _, v := range in[1:] {
		a, ok := e.block(v)
		if !ok {
			return errV("?")
		}
		row, hidden := int32(0), false
		e.each(a, func(s *calcSheet, j int32) bool {
			if r := s.rowOf[j]; r != row {
				row = r
				hidden = s.d.row(int(r)).h == 0
			}
			if hidden {
				if !seen && s.d.filtered {
					e.lose()
				}
				if seen {
					return true
				}
			}
			c := &s.d.cells[j]
			if c.f > 0 && e.subtotals(s.d.formulas[c.f-1].text) {
				return true
			}
			if s.state[j] == calcHollow {
				e.lose()
			}
			if c.v != "" || c.f > 0 {
				all++
			}
			t.cell(s, j)
			if c.kind == cellNumber {
				l = append(l, s.nums[j])
			}
			return true
		})
	}
	if code != 2 && code != 3 && t.bad != "" {
		if t.mixed {
			e.lose()
		}
		return errV(t.bad)
	}
	list := calcVal{kind: vArray, a: &calcArray{rows: len(l), cols: 1}}
	for _, n := range l {
		list.a.v = append(list.a.v, numV(n))
	}
	switch code {
	case 1:
		return t.average()
	case 2:
		return numV(float64(t.n))
	case 3:
		return numV(float64(all))
	case 4:
		return t.most(t.max)
	case 5:
		return t.most(t.min)
	case 6:
		return calcFuncs["PRODUCT"].do(e, []calcVal{list})
	case 9:
		return t.total()
	}
	return e.deviation([]calcVal{list}, code == 8 || code == 11, code < 9)
}
