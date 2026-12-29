// sheet_calc_math.go — rounding, whole numbers, logarithms and angles, and
// SUMPRODUCT (D442).
//
// Rounding is where numbers come out wrong. Excel rounds the 15 digits it
// shows of a number, and what a calculation left behind them may put it on
// the other side of a step: whether the whole part of 4.35*100 is 434 or 435
// isn't certain, so it has no result (cutOff in sheet_calc_value.go).
package main

import (
	"math"
	"strconv"
	"strings"
)

// oneNumber is a function of a number that is exact but for its last digits.
func oneNumber(f func(n float64) float64) calcFunc {
	return calcFunc{least: 1, most: 1, args: "v", do: func(e *calcEval, in []calcVal) calcVal {
		r := f(e.num(in, 0, 0))
		if math.IsNaN(r) || math.IsInf(r, 0) {
			return errV(errNum)
		}
		return aboutV(r)
	}}
}

// angled is one that goes through 0 at numbers that can't be written exactly:
// near them its result is noise.
func angled(f func(n float64) float64) calcFunc {
	return calcFunc{least: 1, most: 1, args: "v", do: func(e *calcEval, in []calcVal) calcVal {
		n := e.num(in, 0, 0)
		if math.Abs(n) > 1e5 {
			return e.lose()
		}
		r := f(n)
		if math.IsNaN(r) || math.IsInf(r, 0) {
			return errV(errNum)
		}
		if r == 0 && n == 0 {
			return numV(0)
		}
		return calcVal{kind: vNumber, n: r, off: max(1, math.Abs(r)) * 0x1p-51}
	}}
}

func calcRound(how byte) calcFunc {
	return calcFunc{least: 1, most: 2, args: "vv", gaps: true, do: func(e *calcEval, in []calcVal) calcVal {
		if how == roundNearest && len(in) < 2 {
			return e.lose()
		}
		n, off := e.number(in[0])
		places := int(max(min(e.signed(in, 1, 0), 400), -400))
		if how != roundNearest {
			return numV(e.cutOff(calcVal{n: n, off: off}, places, how))
		}
		r := rounded(n, places, how)
		if off > 0 && (rounded(n-off, places, how) != r || rounded(n+off, places, how) != r) {
			return e.lose()
		}
		return numV(r)
	}}
}

// steps is how many times s goes into v, both without their signs, and
// whether anything is left. Numbers that were typed are taken as they were
// typed: 1.1 is 11 times 0.1.
func (e *calcEval) steps(a calcVal, s float64) (n float64, left, half bool) {
	v := math.Abs(a.n)
	s = math.Abs(s)
	if a.off > 0 {
		if r := math.Mod(v, s); min(r, s-r, math.Abs(r-s/2)) <= 2*a.off {
			e.lose() // it may be on either side of a step
		}
	}
	if known(v) && known(s) {
		a, p := decimalParts(v)
		b, q := decimalParts(s)
		for p < q {
			a, p = a*10, p+1
		}
		for q < p {
			b, q = b*10, q+1
		}
		if a < 1<<62 && b < 1<<62 {
			x, y := int64(a), int64(b)
			return float64(x / y), x%y != 0, x%y == y-x%y
		}
	}
	n = math.Floor(v / s)
	if near(v/s, math.Round(v/s)) || v/s == n || math.Abs(v/s-n-0.5) < 1e-9 {
		e.lose()
	}
	return n, true, v/s-n > 0.5
}

// decimalParts: v is a/10^p.
func decimalParts(v float64) (a float64, p int) {
	m, e, _ := strings.Cut(strconv.FormatFloat(v, 'e', 14, 64), "e")
	d := strings.TrimRight(strings.Replace(m, ".", "", 1), "0")
	a, _ = strconv.ParseFloat(d, 64)
	p = len(d) - 1 - atoi(strings.TrimPrefix(e, "+"))
	for p < 0 {
		a, p = a*10, p+1
	}
	return a, p
}

// times is n steps of s.
func times(n, s float64) calcVal {
	if s == math.Trunc(s) {
		return numV(n * s)
	}
	return aboutV(n * s)
}

// stepped rounds to a multiple: up away from zero, or down towards it, as
// the function wants it for a number above zero and for one below.
func (e *calcEval) stepped(v calcVal, s float64, up bool) calcVal {
	if v.n == 0 || s == 0 {
		return numV(0)
	}
	n, left, _ := e.steps(v, s)
	if up && left {
		n++
	}
	return times(math.Copysign(n, v.n)+0, math.Abs(s))
}

// first is a function's first argument as a number, with how exact it is.
func (e *calcEval) first(in []calcVal) calcVal {
	n, off := e.number(in[0])
	if off > math.Abs(n)*0x1p-40 {
		e.lose()
	}
	return calcVal{kind: vNumber, n: n, off: off}
}

func calcMod(e *calcEval, in []calcVal) calcVal {
	n, d := e.num(in, 0, 0), e.num(in, 1, 0)
	if d == 0 {
		return errV(errDiv)
	}
	if in[0].off > 0 {
		e.steps(e.first(in), d)
	}
	if math.Abs(n/d) > 1<<27 { // (where it stops isn't the same in every Excel)
		return e.lose()
	}
	r := math.Mod(n, d)
	if n != math.Trunc(n) || d != math.Trunc(d) {
		// one that goes in evenly, or all but, leaves nothing or all of d
		if q := n / d; math.Abs(q-math.Round(q)) < 1e-9*max(1, math.Abs(q)) && r != 0 {
			return e.lose()
		}
	}
	if r != 0 && r < 0 != (d < 0) {
		r += d
	}
	if other := n - d*math.Floor(n/d); math.Abs(r-other) > math.Abs(r)*1e-13 {
		return e.lose() // (Excel says it calculates it like this, which leaves other last digits)
	}
	return calcVal{kind: vNumber, n: r, off: in[0].off}
}

func calcSumproduct(e *calcEval, in []calcVal) calcVal {
	was := e.native
	e.native = true
	l := make([]*calcArray, len(in))
	for i, v := range in {
		v = e.one(v)
		switch v.kind {
		case vArray:
			l[i] = v.a
		case vNumber:
			l[i] = &calcArray{rows: 1, cols: 1, v: []calcVal{v}}
		case vError:
			e.native = was
			return v
		default:
			e.native = was
			return e.lose()
		}
	}
	e.native = was
	rows := 0
	for _, a := range l {
		if a.rows+a.tail != l[0].rows+l[0].tail || a.cols != l[0].cols {
			return errV(errValue)
		}
		rows = max(rows, a.rows)
	}
	cols, tail := l[0].cols, l[0].rows+l[0].tail-rows
	var t calcSums
	e.look(rows * cols * len(l))
	for r := range rows {
		for c := range cols {
			p := numV(1)
			for _, a := range l {
				v := &a.v[min(r, a.rows-1)*cols+c]
				switch v.kind {
				case vError:
					t.fail(v.s)
				case vNumber:
					p.off = math.Abs(p.n)*v.off + math.Abs(v.n)*p.off
					p.n *= v.n
				default: // a text, TRUE, nothing: 0
					p.n, p.off = 0, 0
				}
			}
			if tail > 0 && r == rows-1 && p.n != 0 {
				return e.lose()
			}
			t.add(p)
		}
	}
	if t.mixed {
		e.lose()
	}
	return t.total()
}

// factors is n!/(n-k)!, as a whole number while it can be.
func factors(n, k float64) (p float64, exact bool) {
	p = 1
	for i := range int(k) {
		p *= n - float64(i)
	}
	return p, p < 1<<53
}

func exactly(n float64, exact bool) calcVal {
	if math.IsInf(n, 0) {
		return errV(errNum)
	}
	if exact {
		return numV(n)
	}
	return calcVal{kind: vNumber, n: n, off: n * 0x1p-48}
}

func init() {
	pairs := func(f func(x, y float64) float64) calcFunc {
		return calcFunc{least: 2, most: 2, args: "a", do: func(e *calcEval, in []calcVal) calcVal {
			was := e.native
			e.native = true
			a, b := e.flat(e.one(in[0])), e.flat(e.one(in[1]))
			e.native = was
			if a.kind != vArray || b.kind != vArray {
				return e.lose()
			}
			if a.a.rows != b.a.rows || a.a.cols != b.a.cols {
				return errV(errNA)
			}
			var t calcSums
			for i, x := range a.a.v {
				y := b.a.v[i]
				if x.kind == vError || y.kind == vError {
					return e.lose()
				}
				if x.kind == vNumber && y.kind == vNumber {
					n := f(x.n, y.n)
					t.add(calcVal{n: n, off: (x.n*x.n + y.n*y.n) * 0x1p-52})
				}
			}
			return t.total()
		}}
	}
	common := func(least bool) calcFunc {
		return calcFunc{least: 1, most: 255, args: "r", do: func(e *calcEval, in []calcVal) calcVal {
			r := 0.0
			for i, n := range e.list(in) {
				if n = math.Trunc(n); n < 0 {
					return errV(errNum)
				}
				a, b := r, n
				for b != 0 {
					a, b = b, math.Mod(a, b)
				}
				switch {
				case i == 0:
					r = n
				case !least:
					r = a
				case a > 0:
					r = r / a * n
				}
			}
			if r >= 1<<53 {
				return errV(errNum)
			}
			return numV(r)
		}}
	}
	ceiling := func(e *calcEval, in []calcVal) (v calcVal, s float64, bad bool) {
		v, s = e.first(in), e.num(in, 1, 1)
		return v, s, v.n > 0 && s < 0
	}
	addFuncs(map[string]calcFunc{
		"SUMPRODUCT": {least: 1, most: 255, args: "a", do: calcSumproduct},
		"SUMX2MY2":   pairs(func(x, y float64) float64 { return x*x - y*y }),
		"SUMX2PY2":   pairs(func(x, y float64) float64 { return x*x + y*y }),
		"SUMXMY2":    pairs(func(x, y float64) float64 { return (x - y) * (x - y) }),
		"ROUND":      calcRound(roundNearest),
		"ROUNDUP":    calcRound(roundUp),
		"ROUNDDOWN":  calcRound(roundDown),
		"TRUNC":      calcRound(roundDown),
		"INT": {least: 1, most: 1, args: "v", do: func(e *calcEval, in []calcVal) calcVal {
			n, off := e.number(in[0])
			return numV(e.floor(calcVal{n: n, off: off}))
		}},
		"MOD": {least: 2, most: 2, args: "vv", do: calcMod},
		"QUOTIENT": {least: 2, most: 2, args: "ww", do: func(e *calcEval, in []calcVal) calcVal {
			n, d := e.num(in, 0, 0), e.num(in, 1, 0)
			if d == 0 {
				return errV(errDiv)
			}
			q, _, _ := e.steps(e.first(in), d)
			if n < 0 != (d < 0) {
				q = -q
			}
			return numV(q + 0)
		}},
		"CEILING": {least: 2, most: 2, args: "vv", do: func(e *calcEval, in []calcVal) calcVal {
			v, s, bad := ceiling(e, in)
			if bad {
				return errV(errNum)
			}
			return e.stepped(v, s, v.n > 0 || s < 0)
		}},
		"FLOOR": {least: 2, most: 2, args: "vv", do: func(e *calcEval, in []calcVal) calcVal {
			v, s, bad := ceiling(e, in)
			switch {
			case bad:
				return errV(errNum)
			case s == 0 && v.n != 0:
				return errV(errDiv)
			}
			return e.stepped(v, s, v.n < 0 && s > 0)
		}},
		"CEILING.MATH": {least: 1, most: 3, args: "www", do: func(e *calcEval, in []calcVal) calcVal {
			v := e.first(in)
			return e.stepped(v, e.num(in, 1, 1), v.n > 0 || e.num(in, 2, 0) != 0)
		}},
		"FLOOR.MATH": {least: 1, most: 3, args: "www", do: func(e *calcEval, in []calcVal) calcVal {
			v := e.first(in)
			return e.stepped(v, e.num(in, 1, 1), v.n < 0 && e.num(in, 2, 0) == 0)
		}},
		"MROUND": {least: 2, most: 2, args: "ww", do: func(e *calcEval, in []calcVal) calcVal {
			v, s := e.first(in), e.num(in, 1, 1)
			if v.n == 0 || s == 0 {
				return numV(0)
			}
			if v.n < 0 != (s < 0) {
				return errV(errNum)
			}
			n, left, half := e.steps(v, s)
			if half && (v.n != math.Trunc(v.n) || s != math.Trunc(s)) {
				return e.lose() // (Microsoft says itself that its direction isn't defined)
			}
			return e.stepped(v, s, left && math.Abs(v.n)-n*math.Abs(s) >= math.Abs(s)/2)
		}},
		"EVEN": {least: 1, most: 1, args: "v", do: func(e *calcEval, in []calcVal) calcVal { return e.stepped(e.first(in), 2, true) }},
		"ODD": {least: 1, most: 1, args: "v", do: func(e *calcEval, in []calcVal) calcVal {
			n := e.first(in)
			a := math.Abs(e.cutOff(n, 0, roundUp))
			if math.Mod(a, 2) == 0 {
				a++
			}
			if n.n < 0 {
				a = -a
			}
			return numV(a)
		}},
		"ABS": {least: 1, most: 1, args: "v", do: func(e *calcEval, in []calcVal) calcVal {
			n, off := e.number(in[0])
			return calcVal{kind: vNumber, n: math.Abs(n), off: off}
		}},
		"SIGN": {least: 1, most: 1, args: "v", do: func(e *calcEval, in []calcVal) calcVal {
			n := e.num(in, 0, 0)
			switch {
			case n > 0:
				return numV(1)
			case n < 0:
				return numV(-1)
			}
			return numV(0)
		}},
		"SQRT": {least: 1, most: 1, args: "v", do: func(e *calcEval, in []calcVal) calcVal {
			n, off := e.number(in[0])
			if off > math.Abs(n)*0x1p-40 {
				return e.lose()
			}
			if n < 0 {
				return errV(errNum)
			}
			return calcVal{kind: vNumber, n: math.Sqrt(n), off: off / max(math.Sqrt(n), 1e-300)}
		}},
		"POWER": {least: 2, most: 2, args: "vv", do: func(e *calcEval, in []calcVal) calcVal { return e.binary(foPow, in[0], in[1], false) }},
		"EXP":   oneNumber(math.Exp),
		"LN": {least: 1, most: 1, args: "v", do: func(e *calcEval, in []calcVal) calcVal {
			n := e.num(in, 0, 0)
			if n <= 0 {
				return errV(errNum)
			}
			if n == 1 {
				return numV(0)
			}
			return calcVal{kind: vNumber, n: math.Log(n), off: math.Abs(math.Log(n))*0x1p-51 + 0x1p-54}
		}},
		"LOG10": {least: 1, most: 1, args: "v", do: func(e *calcEval, in []calcVal) calcVal { return logOf(e.num(in, 0, 0), 10) }},
		"LOG": {least: 1, most: 2, args: "vv", do: func(e *calcEval, in []calcVal) calcVal {
			return logOf(e.num(in, 0, 0), e.num(in, 1, 10))
		}},
		"PI":  {do: func(*calcEval, []calcVal) calcVal { return numV(math.Pi) }, args: "v"},
		"SIN": angled(math.Sin), "COS": angled(math.Cos), "TAN": angled(math.Tan),
		"ASIN": angled(math.Asin), "ACOS": angled(math.Acos), "ATAN": angled(math.Atan),
		"SINH": oneNumber(math.Sinh), "COSH": oneNumber(math.Cosh), "TANH": oneNumber(math.Tanh),
		"DEGREES": oneNumber(func(n float64) float64 { return n / math.Pi * 180 }),
		"RADIANS": oneNumber(func(n float64) float64 { return n / 180 * math.Pi }),
		"ATAN2": {least: 2, most: 2, args: "vv", do: func(e *calcEval, in []calcVal) calcVal {
			x, y := e.num(in, 0, 0), e.num(in, 1, 0)
			if x == 0 && y == 0 {
				return errV(errDiv)
			}
			return calcVal{kind: vNumber, n: math.Atan2(y, x), off: 0x1p-51}
		}},
		"FACT": {least: 1, most: 1, args: "v", do: func(e *calcEval, in []calcVal) calcVal {
			n := e.whole(in, 0, 0)
			if n < 0 || n > 170 {
				return errV(errNum)
			}
			return exactly(factors(n, n))
		}},
		"PERMUT": {least: 2, most: 2, args: "vv", do: func(e *calcEval, in []calcVal) calcVal {
			n, k := e.whole(in, 0, 0), e.whole(in, 1, 0)
			if n <= 0 || k < 0 || n < k {
				return errV(errNum)
			}
			if k > 1000 {
				return e.lose()
			}
			return exactly(factors(n, k))
		}},
		"COMBIN": {least: 2, most: 2, args: "vv", do: func(e *calcEval, in []calcVal) calcVal {
			n, k := e.whole(in, 0, 0), e.whole(in, 1, 0)
			if n < 0 || k < 0 || n < k {
				return errV(errNum)
			}
			if k = min(k, n-k); k > 500 {
				return e.lose()
			}
			p := 1.0
			for i := range int(k) {
				p = p * (n - float64(i)) / float64(i+1)
			}
			if p < 1<<50 {
				return numV(math.Round(p))
			}
			return exactly(p, false)
		}},
		"GCD": common(false), "LCM": common(true),
	})
}

// logOf is the logarithm of n; one that is a whole number is exactly that.
func logOf(n, base float64) calcVal {
	if n <= 0 || base <= 0 {
		return errV(errNum)
	}
	if base == 1 {
		return errV(errDiv)
	}
	if n == 1 {
		return numV(0)
	}
	r := math.Log(n) / math.Log(base)
	if k := math.Round(r); base == 10 && near(k, r) || base == 10 && k == r {
		if math.Pow(10, k) == n {
			return numV(k)
		}
	}
	return calcVal{kind: vNumber, n: r, off: math.Abs(r)*0x1p-51 + 0x1p-54}
}
