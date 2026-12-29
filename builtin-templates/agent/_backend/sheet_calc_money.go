// sheet_calc_money.go — loans, savings and what an investment yields (D442).
//
// IRR and RATE have no formula: Excel tries rates until one fits. Where the
// payments change their sign once there is one rate that does, and it is found
// here for certain; with more changes there are several, and which one Excel
// ends at depends on how it tries.
package main

import "math"

// growth is (1+r)^n and what it is made up of: how much is paid in of 1 a
// period, at its end or, with first, at its beginning.
func growth(r, n float64, first bool) (all, paid float64) {
	if r == 0 {
		return 1, n
	}
	all = precisePow(1+r, n)
	if paid = (all - 1) / r; first {
		paid *= 1 + r
	}
	return all, paid
}

// loan reads a rate, two amounts or numbers of periods, and what is left at
// the end; when: the payments are at the beginning of each period.
type loan struct {
	rate, a, b, c float64
	first         bool
}

func (e *calcEval) loan(in []calcVal) (l loan) {
	l = loan{e.num(in, 0, 0), e.num(in, 1, 0), e.num(in, 2, 0), e.num(in, 3, 0), e.num(in, 4, 0) != 0}
	if t := e.num(in, 4, 0); t != 0 && t != 1 || l.rate <= -1 || l.rate > 1e3 {
		e.lose()
	}
	return l
}

// aboutMoney is a result that went through a power: a small rate over few
// periods leaves few digits of it, in Excel too.
func aboutMoney(v, rate, periods float64) calcVal {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return errV(errNum)
	}
	few := 1.0
	if k := math.Abs(rate * periods); k > 0 && k < 1 {
		few = 1 / k
	}
	return calcVal{kind: vNumber, n: v + 0, off: math.Abs(v) * (0x1p-50*few + math.Abs(periods)*0x1p-53)}
}

func payment(r, n, pv, fv float64, first bool) float64 {
	all, paid := growth(r, n, first)
	return -(pv*all + fv) / paid
}

// after is what a loan has become after n periods.
func after(r, n, pmt, pv float64, first bool) float64 {
	all, paid := growth(r, n, first)
	return -(pv*all + pmt*paid)
}

// interest is the part of payment number k that is interest.
func interest(r, k, n, pv, fv float64, first bool) float64 {
	if first && k == 1 {
		return 0
	}
	pmt := payment(r, n, pv, fv, first)
	i := after(r, k-1, pmt, pv, first) * r
	if first {
		i = after(r, k-2, pmt, pv, first)*r - pmt*r
	}
	return i
}

// changes counts how often payments change their sign.
func changes(l []float64) (n int) {
	last := 0.0
	for _, v := range l {
		if v == 0 {
			continue
		}
		if last != 0 && v < 0 != (last < 0) {
			n++
		}
		last = v
	}
	return n
}

// root finds where f, which goes through 0 once, does so between a and b.
func root(f func(float64) float64, a, b float64) (float64, bool) {
	fa, fb := f(a), f(b)
	if fa == 0 {
		return a, true
	}
	if fb == 0 {
		return b, true
	}
	if math.IsNaN(fa) || math.IsNaN(fb) || fa < 0 == (fb < 0) {
		return 0, false
	}
	for range 200 {
		m := (a + b) / 2
		fm := f(m)
		if fm == 0 || m == a || m == b {
			return m, true
		}
		if fm < 0 == (fa < 0) {
			a, fa = m, fm
		} else {
			b = m
		}
	}
	return (a + b) / 2, true
}

// yield is a rate that was found. Where Excel begins to try, at 10% or at
// what it is told, has to be near enough for it to get there.
func (e *calcEval) yield(f func(float64) float64, guess float64) calcVal {
	r, ok := root(f, -0.9, 9)
	if !ok || math.Abs(r-guess) > 1 || r < -0.6 {
		return e.lose()
	}
	return calcVal{kind: vNumber, n: r, off: math.Abs(r)*0x1p-36 + 1e-14}
}

func calcIrr(e *calcEval, in []calcVal) calcVal {
	l := e.list(in[:1])
	guess := e.num(in, 1, 0.1)
	if e.fault != "" {
		return errV("?")
	}
	if n := changes(l); n == 0 {
		return errV(errNum)
	} else if n > 1 || len(l) > 1200 {
		return e.lose()
	}
	e.look(100 * len(l))
	return e.yield(func(r float64) float64 {
		sum := 0.0
		for i := len(l) - 1; i >= 0; i-- {
			sum = sum/(1+r) + l[i]
		}
		return sum
	}, guess)
}

func calcRate(e *calcEval, in []calcVal) calcVal {
	n, pmt, pv, fv := e.num(in, 0, 0), e.num(in, 1, 0), e.num(in, 2, 0), e.num(in, 3, 0)
	first, guess := e.num(in, 4, 0), e.num(in, 5, 0.1)
	if n != math.Trunc(n) || n < 1 || n > 1200 || first != 0 && first != 1 {
		return e.lose()
	}
	flow := make([]float64, int(n)+1)
	flow[0] = pv
	for i := range int(n) {
		flow[i+1-int(first)] += pmt
	}
	flow[int(n)] += fv
	if changes(flow) != 1 {
		return e.lose()
	}
	return e.yield(func(r float64) float64 {
		all, paid := growth(r, n, first != 0)
		return pv*all + pmt*paid + fv
	}, guess)
}

func calcNpv(e *calcEval, in []calcVal) calcVal {
	r := e.num(in, 0, 0)
	if r == -1 {
		return errV(errDiv)
	}
	var t calcSums
	n := 0.0
	if !e.numbers(in[1:], func(v calcVal) {
		n++
		e.look(8)
		x := v.n / precisePow(1+r, n)
		t.add(calcVal{n: x, off: v.off + math.Abs(x)*n*0x1p-52})
	}) {
		return e.lose() // (Microsoft says that it leaves errors out)
	}
	return t.total()
}

func calcNper(e *calcEval, in []calcVal) calcVal {
	l := e.loan(in) // (rate, payment, now, at the end)
	if l.rate == 0 {
		if l.a == 0 {
			return e.lose()
		}
		return aboutV(-(l.b + l.c) / l.a)
	}
	pmt := l.a
	if l.first {
		pmt *= 1 + l.rate
	}
	x, y := pmt-l.c*l.rate, pmt+l.b*l.rate
	if x == 0 || y == 0 || x < 0 != (y < 0) {
		return errV(errNum)
	}
	n := math.Log(x/y) / math.Log1p(l.rate)
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return errV(errNum)
	}
	return calcVal{kind: vNumber, n: n, off: (1+math.Abs(n))*0x1p-49 + 0x1p-52/math.Abs(l.rate)}
}

// part is IPMT and PPMT: what of one payment is interest, and what isn't.
func part(rest bool) calcFunc {
	return calcFunc{least: 4, most: 6, args: "v", gaps: true, do: func(e *calcEval, in []calcVal) calcVal {
		r, k, n, pv, fv, first := e.num(in, 0, 0), e.num(in, 1, 0), e.num(in, 2, 0), e.num(in, 3, 0), e.num(in, 4, 0), e.num(in, 5, 0)
		if e.fault != "" {
			return errV("?")
		}
		if k < 1 || k > n {
			return errV(errNum)
		}
		if r <= 0 || first != 0 && first != 1 || k != math.Trunc(k) {
			return e.lose()
		}
		v := interest(r, k, n, pv, fv, first != 0)
		if rest {
			v = payment(r, n, pv, fv, first != 0) - v
		}
		out := aboutMoney(v, r, n)
		out.off += (math.Abs(pv) + math.Abs(fv)) * n * 0x1p-52 * r
		return out
	}}
}

// parts is CUMIPMT and CUMPRINC, over several payments.
func parts(rest bool) calcFunc {
	return calcFunc{least: 6, most: 6, args: "w", do: func(e *calcEval, in []calcVal) calcVal {
		r, n, pv, from, to, first := e.num(in, 0, 0), e.num(in, 1, 0), e.num(in, 2, 0), e.num(in, 3, 0), e.num(in, 4, 0), e.num(in, 5, 0)
		if e.fault != "" {
			return errV("?")
		}
		if r <= 0 || n <= 0 || pv <= 0 || from < 1 || to < from || to > n || first != 0 && first != 1 {
			return errV(errNum)
		}
		if from != math.Trunc(from) || to != math.Trunc(to) || n > 5000 {
			return e.lose()
		}
		e.look(100 * int(to-from))
		sum, pmt := 0.0, payment(r, n, pv, 0, first != 0)
		for k := from; k <= to; k++ {
			i := interest(r, k, n, pv, 0, first != 0)
			if rest {
				i = pmt - i
			}
			sum += i
		}
		out := aboutMoney(sum, r, n)
		out.off += pv * n * 0x1p-52
		return out
	}}
}

func init() {
	ofLoan := func(f func(l loan) (v, periods float64)) calcFunc {
		return calcFunc{least: 3, most: 5, args: "v", gaps: true, do: func(e *calcEval, in []calcVal) calcVal {
			l := e.loan(in)
			v, n := f(l)
			return aboutMoney(v, l.rate, n)
		}}
	}
	addFuncs(map[string]calcFunc{
		"PMT": {least: 3, most: 5, args: "v", gaps: true, do: func(e *calcEval, in []calcVal) calcVal {
			l := e.loan(in) // (rate, periods, now, at the end)
			if l.a == 0 {
				return errV(errNum)
			}
			return aboutMoney(payment(l.rate, l.a, l.b, l.c, l.first), l.rate, l.a)
		}},
		"FV": ofLoan(func(l loan) (float64, float64) { return after(l.rate, l.a, l.b, l.c, l.first), l.a }),
		"PV": ofLoan(func(l loan) (float64, float64) {
			all, paid := growth(l.rate, l.a, l.first)
			return -(l.c + l.b*paid) / all, l.a
		}),
		"NPER": {least: 3, most: 5, args: "v", gaps: true, do: calcNper},
		"NPV":  {least: 2, most: 255, args: "vr", do: calcNpv},
		"IRR":  {least: 1, most: 2, args: "rv", do: calcIrr},
		"RATE": {least: 3, most: 6, args: "v", gaps: true, do: calcRate},
		"IPMT": part(false), "PPMT": part(true),
		"CUMIPMT": parts(false), "CUMPRINC": parts(true),
		"MIRR": {least: 3, most: 3, args: "rvv", do: func(e *calcEval, in []calcVal) calcVal {
			l, out, back := e.list(in[:1]), e.num(in, 1, 0), e.num(in, 2, 0)
			n := float64(len(l))
			plus, minus := 0.0, 0.0
			e.look(16 * len(l))
			for i, v := range l {
				if v > 0 {
					plus += v / precisePow(1+back, float64(i))
				} else {
					minus += v / precisePow(1+out, float64(i))
				}
			}
			if plus == 0 || minus == 0 || n < 2 {
				return errV(errDiv)
			}
			return aboutMoney(math.Pow(-plus*precisePow(1+back, n-1)/minus, 1/(n-1))-1, back, 1)
		}},
		"SLN": {least: 3, most: 3, args: "v", do: func(e *calcEval, in []calcVal) calcVal {
			if e.num(in, 2, 0) == 0 {
				return errV(errDiv)
			}
			return aboutV((e.num(in, 0, 0) - e.num(in, 1, 0)) / e.num(in, 2, 0))
		}},
		"SYD": {least: 4, most: 4, args: "v", do: func(e *calcEval, in []calcVal) calcVal {
			cost, left, life, k := e.num(in, 0, 0), e.num(in, 1, 0), e.num(in, 2, 0), e.num(in, 3, 0)
			if life <= 0 || k < 1 || k > life {
				return errV(errNum)
			}
			return aboutV((cost - left) * (life - k + 1) * 2 / (life * (life + 1)))
		}},
		"EFFECT": {least: 2, most: 2, args: "w", do: func(e *calcEval, in []calcVal) calcVal {
			r, n := e.num(in, 0, 0), e.whole(in, 1, 0)
			if r <= 0 || n < 1 {
				return errV(errNum)
			}
			return aboutMoney(precisePow(1+r/n, n)-1, r/n, n)
		}},
		"NOMINAL": {least: 2, most: 2, args: "w", do: func(e *calcEval, in []calcVal) calcVal {
			r, n := e.num(in, 0, 0), e.whole(in, 1, 0)
			if r <= 0 || n < 1 {
				return errV(errNum)
			}
			return aboutMoney((math.Pow(1+r, 1/n)-1)*n, r/n, 1)
		}},
	})
}
