// sheet_calc_stats.go — sums, averages, counts and what else is said about
// many numbers (D442). In cells and arrays only numbers count: a number kept
// as a text doesn't, nor does TRUE. Given as an argument itself, both do.
package main

import (
	"cmp"
	"math"
	"slices"
	"sort"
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

// ordered are the numbers of one argument, the smallest first. Many formulas
// ask about the same cells (RANK), so they are kept.
func (e *calcEval) ordered(v calcVal) []calcVal {
	if v.kind == vArea && v.a.more == nil {
		if l, ok := e.sorted[v.a.at]; ok {
			return l
		}
	}
	var l []calcVal
	e.numbers([]calcVal{v}, func(v calcVal) {
		if l = append(l, v); len(l)&1023 == 0 {
			e.hold(1024)
		}
	})
	e.look(len(l) * 4)
	byNumber(l)
	if v.kind == vArea && v.a.more == nil && len(l) > 32 && e.fault == "" && !e.lost && len(e.needs) == 0 {
		e.keep(len(l))
		e.sorted[v.a.at] = l
	}
	return l
}

func byNumber(l []calcVal) {
	slices.SortFunc(l, func(a, b calcVal) int { return cmp.Compare(a.n, b.n) })
}

// spreadOf are the sum of the squares of what numbers are from their mean,
// and the mean.
func (e *calcEval) spreadOf(l []float64) (sq, mean float64) {
	for _, n := range l {
		mean += n
	}
	mean /= float64(len(l))
	for _, n := range l {
		sq += (n - mean) * (n - mean)
	}
	// all but equal: what is left is only how the mean was rounded
	if sq > 0 && math.Sqrt(sq/float64(len(l))) < math.Abs(mean)*1e-12 {
		e.lose()
	}
	return sq, mean
}

func (e *calcEval) deviation(in []calcVal, all, root bool) calcVal {
	var l []float64
	off := 0.0
	e.numbers(in, func(v calcVal) { l, off = append(l, v.n), off+v.off })
	n := float64(len(l))
	if !all {
		n--
	}
	if n <= 0 {
		return errV(errDiv)
	}
	sq, mean := e.spreadOf(l)
	if sq == 0 && off == 0 {
		return numV(0)
	}
	sd := math.Sqrt(sq / n)
	off += sd*0x1p-51 + math.Abs(mean)*0x1p-52 // (of large numbers close to each other fewer digits are left)
	if root {
		return calcVal{kind: vNumber, n: sd, off: off}
	}
	return calcVal{kind: vNumber, n: sq / n, off: 2 * sd * off}
}

// quantile is the number so far (0 to 1) along an ordered list, between two
// of them if need be. without: the ends themselves are never reached (EXC).
func quantile(l []calcVal, k float64, without bool) calcVal {
	at := k * float64(len(l)-1)
	if without {
		at = k*float64(len(l)+1) - 1
		if at < -1e-9 || at > float64(len(l)-1)+1e-9 {
			return errV(errNum)
		}
	}
	if len(l) == 0 || k < 0 || k > 1 {
		return errV(errNum)
	}
	at = min(max(at, 0), float64(len(l)-1))
	i := int(at)
	if i == len(l)-1 {
		return l[i]
	}
	x, y := l[i], l[i+1]
	return calcVal{kind: vNumber, n: x.n + (at-float64(i))*(y.n-x.n), off: x.off + y.off + (math.Abs(x.n)+math.Abs(y.n))*0x1p-53}
}

func (e *calcEval) nth(in []calcVal, largest bool) calcVal {
	l := e.ordered(in[0])
	k := e.num(in, 1, 1)
	if k != math.Trunc(k) {
		return e.lose()
	}
	if k < 1 || k > float64(len(l)) {
		return errV(errNum)
	}
	if largest {
		return l[len(l)-int(k)]
	}
	return l[int(k)-1]
}

// rank is the place of a number among others: how many come before it.
func (e *calcEval) rank(in []calcVal, mean bool) calcVal {
	if _, ok := e.block(in[1]); !ok {
		return errV("?")
	}
	n := e.num(in, 0, 0)
	l := e.ordered(in[1])
	if e.fault != "" {
		return e.lose() // (whether an error among them matters)
	}
	up := e.num(in, 2, 0) != 0
	from := sort.Search(len(l), func(i int) bool { return l[i].n >= n })
	to := from
	for to < len(l) && l[to].n == n {
		if to++; l[to-1].off != in[0].off {
			e.lose() // (the same only as far as it is certain)
		}
	}
	if from > 0 && near(l[from-1].n, n) || to < len(l) && near(l[to].n, n) {
		e.lose()
	}
	if from == to {
		return errV(errNA)
	}
	place := float64(from + 1)
	if !up {
		place = float64(len(l) - to + 1)
	}
	if mean {
		place += float64(to-from-1) / 2
	}
	return numV(place)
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
	dev := func(all, root bool) calcFunc {
		return calcFunc{least: 1, most: 255, args: "r", do: func(e *calcEval, in []calcVal) calcVal { return e.deviation(in, all, root) }}
	}
	percentile := func(quarter, without bool) calcFunc {
		return calcFunc{least: 2, most: 2, args: "rv", do: func(e *calcEval, in []calcVal) calcVal {
			l := e.ordered(in[0])
			k := e.num(in, 1, 0)
			if quarter {
				if k != math.Trunc(k) {
					return e.lose()
				}
				k /= 4
			}
			return quantile(l, k, without)
		}}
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
		"STDEV": dev(false, true), "STDEV.S": dev(false, true), "STDEVP": dev(true, true), "STDEV.P": dev(true, true),
		"VAR": dev(false, false), "VAR.S": dev(false, false), "VARP": dev(true, false), "VAR.P": dev(true, false),
		"DEVSQ": {least: 1, most: 255, args: "r", do: func(e *calcEval, in []calcVal) calcVal {
			l := e.list(in)
			if len(l) == 0 {
				return e.lose()
			}
			sq, _ := e.spreadOf(l)
			return aboutV(sq)
		}},
		"AVEDEV": {least: 1, most: 255, args: "r", do: func(e *calcEval, in []calcVal) calcVal {
			l := e.list(in)
			if len(l) == 0 {
				return e.lose()
			}
			_, mean := e.spreadOf(l)
			sum := 0.0
			for _, n := range l {
				sum += math.Abs(n - mean)
			}
			return aboutV(sum / float64(len(l)))
		}},
		"MEDIAN": {least: 1, most: 255, args: "r", do: func(e *calcEval, in []calcVal) calcVal {
			if len(in) == 1 {
				return quantile(e.ordered(in[0]), 0.5, false)
			}
			var l []calcVal
			e.numbers(in, func(v calcVal) { l = append(l, v) })
			byNumber(l)
			return quantile(l, 0.5, false)
		}},
		"MODE": calcMode, "MODE.SNGL": calcMode,
		"LARGE":          {least: 2, most: 2, args: "rv", do: func(e *calcEval, in []calcVal) calcVal { return e.nth(in, true) }},
		"SMALL":          {least: 2, most: 2, args: "rv", do: func(e *calcEval, in []calcVal) calcVal { return e.nth(in, false) }},
		"RANK":           {least: 2, most: 3, args: "vrv", do: func(e *calcEval, in []calcVal) calcVal { return e.rank(in, false) }},
		"RANK.EQ":        {least: 2, most: 3, args: "vrv", do: func(e *calcEval, in []calcVal) calcVal { return e.rank(in, false) }},
		"RANK.AVG":       {least: 2, most: 3, args: "vrv", do: func(e *calcEval, in []calcVal) calcVal { return e.rank(in, true) }},
		"PERCENTILE":     percentile(false, false),
		"PERCENTILE.INC": percentile(false, false),
		"PERCENTILE.EXC": percentile(false, true),
		"QUARTILE":       percentile(true, false),
		"QUARTILE.INC":   percentile(true, false),
		"QUARTILE.EXC":   percentile(true, true),
		"GEOMEAN": {least: 1, most: 255, args: "r", do: func(e *calcEval, in []calcVal) calcVal {
			return e.meanOf(in, math.Log, math.Exp)
		}},
		"HARMEAN": {least: 1, most: 255, args: "r", do: func(e *calcEval, in []calcVal) calcVal {
			inverse := func(n float64) float64 { return 1 / n }
			return e.meanOf(in, inverse, inverse)
		}},
		"SUBTOTAL": {least: 2, most: 255, args: "vr", do: calcSubtotal},
	})
	for name, do := range map[string]func(n, sx, sy, sxx, syy, sxy float64) (float64, bool){
		"CORREL":       func(n, _, _, sxx, syy, sxy float64) (float64, bool) { return sxy / math.Sqrt(sxx*syy), sxx*syy > 0 },
		"PEARSON":      func(n, _, _, sxx, syy, sxy float64) (float64, bool) { return sxy / math.Sqrt(sxx*syy), sxx*syy > 0 },
		"RSQ":          func(n, _, _, sxx, syy, sxy float64) (float64, bool) { return sxy * sxy / (sxx * syy), sxx*syy > 0 },
		"COVAR":        func(n, _, _, _, _, sxy float64) (float64, bool) { return sxy / n, n > 0 },
		"COVARIANCE.P": func(n, _, _, _, _, sxy float64) (float64, bool) { return sxy / n, n > 0 },
		"COVARIANCE.S": func(n, _, _, _, _, sxy float64) (float64, bool) { return sxy / (n - 1), n > 1 },
		"SLOPE":        func(n, _, _, _, syy, sxy float64) (float64, bool) { return sxy / syy, syy > 0 },
	} {
		addFuncs(map[string]calcFunc{name: {least: 2, most: 2, args: "a", do: func(e *calcEval, in []calcVal) calcVal { return e.paired(in, do) }}})
	}
	// where the line through pairs of numbers is at x
	line := func(e *calcEval, x float64, in []calcVal) calcVal {
		most := 0.0
		v := e.paired(in, func(n, mx, my, _, syy, sxy float64) (float64, bool) {
			most = math.Abs(mx) + math.Abs(sxy/syy)*(math.Abs(my)+math.Abs(x))
			return mx + sxy/syy*(x-my), syy > 0
		})
		v.off += most * 0x1p-48
		return v
	}
	forecast := calcFunc{least: 3, most: 3, args: "vaa", do: func(e *calcEval, in []calcVal) calcVal { return line(e, e.num(in, 0, 0), in[1:]) }}
	addFuncs(map[string]calcFunc{
		"INTERCEPT": {least: 2, most: 2, args: "a", do: func(e *calcEval, in []calcVal) calcVal { return line(e, 0, in) }},
		"FORECAST":  forecast, "FORECAST.LINEAR": forecast,
	})
}

// calcMode is the number that is there most often. Of several that are as
// often Excel gives the first; others the smallest, and where these are two it
// isn't certain.
var calcMode = calcFunc{least: 1, most: 255, args: "a", do: func(e *calcEval, in []calcVal) calcVal {
	seen, times := map[float64]int{}, 1
	l := e.list(in)
	for _, n := range l {
		seen[n]++
		times = max(times, seen[n])
	}
	if times == 1 {
		return errV(errNA)
	}
	first, least := math.NaN(), math.Inf(1)
	for _, n := range l {
		if seen[n] == times {
			if math.IsNaN(first) {
				first = n
			}
			least = min(least, n)
		}
	}
	if first != least {
		return e.lose()
	}
	return numV(first)
}}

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

func (e *calcEval) meanOf(in []calcVal, f, back func(float64) float64) calcVal {
	l := e.list(in)
	sum := 0.0
	for _, n := range l {
		if n <= 0 {
			return errV(errNum)
		}
		sum += f(n)
	}
	if len(l) == 0 {
		return e.lose()
	}
	n := back(sum / float64(len(l)))
	return calcVal{kind: vNumber, n: n, off: math.Abs(n) * 0x1p-48}
}

// paired calculates with pairs of numbers: how many there are, their means,
// and the sums of what they are from those, squared and with each other.
func (e *calcEval) paired(in []calcVal, do func(n, mx, my, sxx, syy, sxy float64) (float64, bool)) calcVal {
	was := e.native
	e.native = true
	a, b := e.flat(e.one(in[0])), e.flat(e.one(in[1]))
	e.native = was
	if a.kind != vArray || b.kind != vArray {
		return e.lose()
	}
	if len(a.a.v) != len(b.a.v) {
		return errV(errNA)
	}
	var x, y []float64
	for i, v := range a.a.v {
		w := b.a.v[i]
		if v.kind == vError || w.kind == vError {
			return e.lose()
		}
		if v.kind == vNumber && w.kind == vNumber {
			x, y = append(x, v.n), append(y, w.n)
		} else if v.kind == vBool || w.kind == vBool || v.off > 0 || w.off > 0 {
			return e.lose()
		}
	}
	n := float64(len(x))
	if n == 0 {
		return errV(errDiv)
	}
	sxx, mx := e.spreadOf(x)
	syy, my := e.spreadOf(y)
	sxy, abs := 0.0, 0.0
	for i := range x {
		d := (x[i] - mx) * (y[i] - my)
		sxy, abs = sxy+d, abs+math.Abs(d)
	}
	if sxy != 0 && math.Abs(sxy) < abs*1e-9 {
		return e.lose()
	}
	r, ok := do(n, mx, my, sxx, syy, sxy)
	if !ok {
		return errV(errDiv)
	}
	return calcVal{kind: vNumber, n: r, off: math.Abs(r) * 0x1p-44}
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
