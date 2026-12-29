// sheet_calc_ops.go — the operators of a formula, and which of two values
// comes first (D442). They are where last digits decide: Excel compares the 15
// it knows of a number, and takes what is left of a subtraction for nothing.
package main

import "math"

func (e *calcEval) unary(op byte, v calcVal) calcVal {
	if v.kind == vError {
		return v
	}
	n, off := e.number(v)
	if op == foPercent {
		return e.failed(calcVal{kind: vNumber, n: n / 100, off: off / 100})
	}
	return e.failed(calcVal{kind: vNumber, n: 0 - n, off: off})
}

// operate is an operator with something on both sides. last: it is what the
// formula does last, and Excel takes a sum that is almost nothing beside what
// was added for nothing then (=0.5-0.4-0.1 is 0, =(0.5-0.4-0.1) isn't).
func (e *calcEval) operate(n *formulaNode, last bool) calcVal {
	a, b := e.oneOf(n.in[0]), e.oneOf(n.in[1])
	if a.kind != vArray && b.kind != vArray {
		return e.binary(n.op, a, b, last)
	}
	return e.spread([]calcVal{a, b}, func(x []calcVal) calcVal {
		if v, ok := simply(n.op, &x[0], &x[1]); ok {
			return v
		}
		return e.binary(n.op, x[0], x[1], false)
	})
}

// simply is an operator between numbers nothing is uncertain about: SUMPRODUCT
// goes over a hundred thousand of them in one formula.
func simply(op byte, a, b *calcVal) (v calcVal, ok bool) {
	if a.kind != vNumber && a.kind != vBool || b.kind != vNumber && b.kind != vBool || a.off != 0 || b.off != 0 {
		return v, false
	}
	if op == foMul {
		v = calcVal{kind: vNumber, n: a.n*b.n + 0}
		return v, math.Abs(v.n) <= math.MaxFloat64
	}
	most := max(math.Abs(a.n), math.Abs(b.n))
	if d := math.Abs(a.n - b.n); a.kind != b.kind || most >= 1<<49 || d != 0 && d < most*0x1p-43 {
		return v, false
	}
	switch op {
	case foEq:
		return boolV(a.n == b.n), true
	case foNe:
		return boolV(a.n != b.n), true
	case foLt:
		return boolV(a.n < b.n), true
	case foLe:
		return boolV(a.n <= b.n), true
	case foGt:
		return boolV(a.n > b.n), true
	case foGe:
		return boolV(a.n >= b.n), true
	}
	return v, false
}

func (e *calcEval) binary(op byte, a, b calcVal, last bool) calcVal {
	if a.kind == vError {
		if b.kind == vError && a.s != b.s {
			return e.lose()
		}
		return a
	}
	if b.kind == vError {
		return b
	}
	switch op {
	case foJoin:
		return e.fits(textV(e.words(a) + e.words(b)))
	case foEq, foNe:
		return boolV(e.compare(a, b, true) == 0 == (op == foEq))
	case foLt:
		return boolV(e.compare(a, b, false) < 0)
	case foLe:
		return boolV(e.compare(a, b, false) <= 0)
	case foGt:
		return boolV(e.compare(a, b, false) > 0)
	case foGe:
		return boolV(e.compare(a, b, false) >= 0)
	}
	x, xoff := e.number(a)
	if e.fault != "" {
		return e.failed(a)
	}
	y, yoff := e.number(b)
	if e.fault != "" {
		return e.failed(b)
	}
	r, off := 0.0, 0.0
	switch op {
	case foAdd, foSub:
		if op == foSub {
			y = -y
		}
		r, off = x+y, xoff+yoff
		if most := max(math.Abs(x), math.Abs(y)); math.Abs(r) < most*0x1p-44 {
			if last && math.Abs(r) <= most*0x1p-50 {
				return numV(0)
			}
			off = max(off, math.Abs(r)) // noise, whatever its digits say
		}
	case foMul:
		r, off = x*y, math.Abs(x)*yoff+math.Abs(y)*xoff
	case foDiv:
		if y == 0 && yoff == 0 {
			return errV(errDiv)
		}
		if yoff >= math.Abs(y) {
			return e.lose()
		}
		r = x / y
		off = (xoff + math.Abs(r)*yoff) / math.Abs(y)
	case foPow:
		return e.power(calcVal{n: x, off: xoff}, calcVal{n: y, off: yoff})
	}
	return e.fits(calcVal{kind: vNumber, n: r + 0, off: off})
}

func (e *calcEval) power(a, b calcVal) calcVal {
	x, y := a.n, b.n
	switch {
	case x == 0 && y == 0:
		return errV(errNum)
	case x == 0 && y < 0:
		return errV(errDiv)
	case x < 0 && y != math.Trunc(y):
		return errV(errNum)
	case a.off > 0 && a.off > math.Abs(x)*0x1p-40, b.off > 0:
		return e.lose()
	}
	r := precisePow(x, y)
	off := math.Abs(r) * 0x1p-51
	if y == 1 || y == 2 || x == math.Trunc(x) && y == math.Trunc(y) && y > 0 && math.Abs(r) < 1<<53 {
		off = 0
	}
	if x != 0 {
		off += math.Abs(r*y/x) * a.off
	}
	return e.fits(calcVal{kind: vNumber, n: r, off: off})
}

// precisePow is x to the power of y, right to the last digit where y is a
// whole number: a loan over 360 months multiplies an error by as much.
func precisePow(x, y float64) float64 {
	n := math.Abs(y)
	if y != math.Trunc(y) || n > 1<<20 || n <= 2 || math.IsInf(math.Pow(x, y), 0) || math.Pow(math.Abs(x), n) < 1e-280 || math.Pow(math.Abs(x), n) > 1e280 {
		return math.Pow(x, y)
	}
	// numbers of twice the digits: hi + lo
	mul := func(ah, al, bh, bl float64) (float64, float64) {
		p := ah * bh
		q := math.FMA(ah, bh, -p) + ah*bl + al*bh
		s := p + q
		return s, q - (s - p)
	}
	rh, rl, bh, bl := 1.0, 0.0, x, 0.0
	for k := int64(n); k > 0; k >>= 1 {
		if k&1 == 1 {
			rh, rl = mul(rh, rl, bh, bl)
		}
		bh, bl = mul(bh, bl, bh, bl)
	}
	if y > 0 {
		return rh + rl
	}
	q := 1 / rh
	return q + q*(math.FMA(-q, rh, 1)-q*rl)
}

// compare: which of two values comes first; 0: they are equal. Numbers come
// before texts, and those before TRUE and FALSE. An empty cell is the 0, ""
// or FALSE that goes with the other one. Numbers are the same when their first
// 15 digits are. equal: only that matters, not the order.
func (e *calcEval) compare(a, b calcVal, equal bool) int {
	nothing := func(v, beside calcVal) calcVal {
		if v.kind == vEmpty {
			return calcVal{kind: beside.kind}
		}
		return v
	}
	a, b = nothing(a, b), nothing(b, a)
	hollow := func(v calcVal) bool { return v.kind == vText && v.off > 0 }
	if a.kind != b.kind {
		if hollow(a) || hollow(b) {
			e.lose()
		}
		return int(a.kind) - int(b.kind) // (in this order the kinds are declared)
	}
	switch a.kind {
	case vText:
		if equal {
			same, sure := sameText(a.s, b.s)
			if !sure {
				e.lose()
			}
			if same {
				return 0
			}
			return 1
		}
		o, sure := orderText(a.s, b.s)
		if !sure {
			e.lose()
		}
		return o
	case vNumber, vBool:
		return e.compareNumbers(a, b)
	case vEmpty:
		return 0
	}
	e.lose()
	return 0
}

func (e *calcEval) compareNumbers(a, b calcVal) int {
	d := math.Abs(a.n - b.n)
	off, most := a.off+b.off, max(math.Abs(a.n), math.Abs(b.n))
	switch {
	case d == 0 && off == 0:
		return 0
	case most >= 1<<49 && d < 1<<10: // whole numbers of more than 15 digits
		if d > 0 {
			e.lose()
		}
		return 0
	case d+off <= most*0x1p-49:
		return 0
	case d-off < most*0x1p-44:
		e.lose()
		return 0
	case a.n < b.n:
		return -1
	}
	return 1
}
