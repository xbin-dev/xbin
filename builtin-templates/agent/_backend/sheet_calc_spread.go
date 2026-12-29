// sheet_calc_spread.go — what is said about many numbers beside their sum
// (D442): how far they are from their mean, their places in an order, and how
// two lists of them go together.
package main

import (
	"cmp"
	"math"
	"slices"
	"sort"
)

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

func spreadFuncs() {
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
