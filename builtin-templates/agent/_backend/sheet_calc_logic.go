// sheet_calc_logic.go — conditions, errors and what a value is (D442). IF and
// its like look at one of their arguments only, so what can't be calculated
// in the other doesn't matter.
package main

import "strings"

// choice evaluates an argument that was chosen; an empty one is 0.
func (e *calcEval) choice(n *formulaNode) calcVal {
	if n.op == foGap {
		return numV(0)
	}
	return e.value(n)
}

func calcIf(e *calcEval, n *formulaNode) calcVal {
	if n.in[0].op == foGap {
		return e.lose()
	}
	c := e.oneOf(n.in[0])
	if c.kind == vArray {
		return e.ifs(n, c)
	}
	if c.kind == vError {
		return c
	}
	yes := e.truth(c)
	if e.fault != "" || e.lost || len(e.needs) > 0 {
		return errV("?")
	}
	if yes {
		return e.choice(n.in[1])
	}
	if len(n.in) < 3 {
		return boolV(false)
	}
	return e.choice(n.in[2])
}

// ifs is IF with many conditions: only in an array formula, even inside of
// SUMPRODUCT. Both other arguments are looked at then.
func (e *calcEval) ifs(n *formulaNode, c calcVal) calcVal {
	if !e.array {
		return e.lose()
	}
	in := []calcVal{c, e.one(e.choice(n.in[1])), boolV(false)}
	if len(n.in) > 2 {
		in[2] = e.one(e.choice(n.in[2]))
	}
	return e.spread(in, func(x []calcVal) calcVal {
		if x[0].kind == vError {
			return x[0]
		}
		yes := e.truth(x[0])
		if e.fault != "" {
			return e.failed(x[0])
		}
		v := x[2]
		if yes {
			v = x[1]
		}
		if v.kind == vEmpty { // (an empty cell comes out of it as 0)
			v = numV(0)
		}
		return v
	})
}

// ifError is IFERROR, and IFNA with na.
func ifError(na bool) calcFunc {
	bad := func(v calcVal) bool { return v.kind == vError && (!na || v.s == errNA) }
	return calcFunc{least: 2, most: 2, lazy: func(e *calcEval, n *formulaNode) calcVal {
		if n.in[0].op == foGap {
			return e.lose()
		}
		v := e.oneOf(n.in[0])
		if e.lost || len(e.needs) > 0 {
			return errV("?")
		}
		if v.kind == vArray {
			if !e.array {
				return e.lose()
			}
			return e.spread([]calcVal{v, e.one(e.choice(n.in[1]))}, func(x []calcVal) calcVal {
				if bad(x[0]) {
					return x[1]
				}
				return x[0]
			})
		}
		if bad(v) {
			return e.one(e.choice(n.in[1]))
		}
		return v
	}}
}

func calcIfs(e *calcEval, n *formulaNode) calcVal {
	if len(n.in)%2 != 0 {
		return e.lose()
	}
	for i := 0; i < len(n.in); i += 2 {
		c := e.oneOf(n.in[i])
		if c.kind == vArray || n.in[i].op == foGap {
			return e.lose()
		}
		if c.kind == vError {
			return c
		}
		yes := e.truth(c)
		if e.fault != "" || e.lost || len(e.needs) > 0 {
			return errV("?")
		}
		if yes {
			return e.choice(n.in[i+1])
		}
	}
	return errV(errNA)
}

func calcSwitch(e *calcEval, n *formulaNode) calcVal {
	v := e.oneOf(n.in[0])
	if v.kind == vArray || v.kind == vEmpty {
		return e.lose()
	}
	if v.kind == vError {
		return v
	}
	for i := 1; i+1 < len(n.in); i += 2 {
		x := e.oneOf(n.in[i])
		if x.kind == vArray || x.kind == vEmpty {
			return e.lose()
		}
		if x.kind == vError {
			return x
		}
		same := e.compare(v, x, true) == 0
		if e.lost || len(e.needs) > 0 {
			return errV("?")
		}
		if same {
			return e.choice(n.in[i+1])
		}
	}
	if len(n.in)%2 == 0 {
		return e.choice(n.in[len(n.in)-1])
	}
	return errV(errNA)
}

func calcChoose(e *calcEval, n *formulaNode) calcVal {
	v := e.oneOf(n.in[0])
	if v.kind == vArray {
		return e.lose()
	}
	if v.kind == vError {
		return v
	}
	i := e.whole([]calcVal{v}, 0, 0)
	if e.fault != "" || e.lost || len(e.needs) > 0 {
		return errV("?")
	}
	if i < 1 || int(i) >= len(n.in) {
		return errV(errValue)
	}
	return e.choice(n.in[int(i)])
}

// truths is AND, OR and XOR: of cells and arrays, texts and what is empty
// don't count.
func truths(do func(yes, all int) bool) calcFunc {
	return calcFunc{least: 1, most: 255, args: "r", errs: true, do: func(e *calcEval, in []calcVal) calcVal {
		yes, all := 0, 0
		var t calcSums
		count := func(v calcVal) {
			switch v.kind {
			case vError:
				t.fail(v.s)
			case vNumber, vBool:
				if all++; e.truth(v) {
					yes++
				}
			}
		}
		for _, v := range in {
			switch v.kind {
			case vArea:
				if v.a.more != nil {
					return e.lose()
				}
				e.each(v.a.at, func(s *calcSheet, j int32) bool { count(s.held(j)); return true })
			case vArray:
				if v = e.flat(v); v.kind != vArray {
					return v
				}
				for _, x := range v.a.v {
					count(x)
				}
			case vText, vEmpty:
				return e.lose()
			default:
				count(v)
			}
		}
		if t.mixed {
			e.lose()
		}
		if t.bad != "" {
			return errV(t.bad)
		}
		if all == 0 {
			return errV(errValue)
		}
		return boolV(do(yes, all))
	}}
}

// isKind is ISNUMBER and its like. What a function brings back from an empty
// cell isn't certain to be empty.
func isKind(is func(v calcVal) bool) calcFunc {
	return calcFunc{least: 1, most: 1, lazy: func(e *calcEval, n *formulaNode) calcVal {
		if n.in[0].op == foGap {
			return e.lose()
		}
		v := e.value(n.in[0])
		cells := v.kind == vArea
		v = e.one(v)
		one := func(v calcVal) calcVal {
			if v.kind == vEmpty && !cells || v.kind == vText && v.off > 0 || v.kind == vError && v.s == "?" {
				return e.lose()
			}
			return boolV(is(v))
		}
		if v.kind == vArray {
			return e.spread([]calcVal{v}, func(x []calcVal) calcVal { return one(x[0]) })
		}
		return one(v)
	}}
}

// ofFirst is N and T, which of a range look at its first cell only.
func ofFirst(f func(e *calcEval, v calcVal) calcVal) calcFunc {
	return calcFunc{least: 1, most: 1, lazy: func(e *calcEval, n *formulaNode) calcVal {
		v := e.value(n.in[0])
		if v.kind == vArea && (v.a.more != nil || !v.a.at.single()) || n.in[0].op == foGap {
			return e.lose()
		}
		if v = e.one(v); v.kind == vArray {
			return e.spread([]calcVal{v}, func(x []calcVal) calcVal { return f(e, x[0]) })
		}
		return f(e, v)
	}}
}

var errorNumbers = map[string]float64{errNull: 1, errDiv: 2, errValue: 3, errRef: 4, "#NAME?": 5, errNum: 6, errNA: 7}

func logicFuncs() {
	parity := func(odd bool) calcFunc {
		return calcFunc{least: 1, most: 1, args: "w", do: func(e *calcEval, in []calcVal) calcVal {
			if in[0].kind != vNumber {
				return e.lose()
			}
			n := e.cutOff(in[0].n, 0, roundDown)
			if n > 1<<53 || n < -1<<53 {
				return e.lose()
			}
			return boolV(int64(n)&1 == 1 == odd)
		}}
	}
	addFuncs(map[string]calcFunc{
		"IF":      {least: 2, most: 3, lazy: calcIf},
		"IFS":     {least: 2, most: 254, lazy: calcIfs},
		"SWITCH":  {least: 3, most: 254, lazy: calcSwitch},
		"CHOOSE":  {least: 2, most: 255, lazy: calcChoose},
		"IFERROR": ifError(false),
		"IFNA":    ifError(true),
		"AND":     truths(func(yes, all int) bool { return yes == all }),
		"OR":      truths(func(yes, all int) bool { return yes > 0 }),
		"XOR":     truths(func(yes, all int) bool { return yes%2 == 1 }),
		"NOT":     {least: 1, most: 1, args: "v", do: func(e *calcEval, in []calcVal) calcVal { return boolV(!e.truth(in[0])) }},
		"TRUE":    {args: "v", do: func(*calcEval, []calcVal) calcVal { return boolV(true) }},
		"FALSE":   {args: "v", do: func(*calcEval, []calcVal) calcVal { return boolV(false) }},
		"NA":      {args: "v", do: func(*calcEval, []calcVal) calcVal { return errV(errNA) }},

		"ISNUMBER":  isKind(func(v calcVal) bool { return v.kind == vNumber }),
		"ISTEXT":    isKind(func(v calcVal) bool { return v.kind == vText }),
		"ISNONTEXT": isKind(func(v calcVal) bool { return v.kind != vText }),
		"ISLOGICAL": isKind(func(v calcVal) bool { return v.kind == vBool }),
		"ISBLANK":   isKind(func(v calcVal) bool { return v.kind == vEmpty }),
		"ISERROR":   isKind(func(v calcVal) bool { return v.kind == vError }),
		"ISERR":     isKind(func(v calcVal) bool { return v.kind == vError && v.s != errNA }),
		"ISNA":      isKind(func(v calcVal) bool { return v.kind == vError && v.s == errNA }),
		"ISEVEN":    parity(false),
		"ISODD":     parity(true),
		"N": ofFirst(func(e *calcEval, v calcVal) calcVal {
			switch v.kind {
			case vNumber, vError:
				return v
			case vBool:
				return numV(v.n)
			}
			return numV(0)
		}),
		"T": ofFirst(func(e *calcEval, v calcVal) calcVal {
			if v.kind == vText || v.kind == vError {
				return v
			}
			return textV("")
		}),
		"ERROR.TYPE": {least: 1, most: 1, args: "v", errs: true, do: func(e *calcEval, in []calcVal) calcVal {
			if in[0].kind != vError {
				return errV(errNA)
			}
			n, ok := errorNumbers[in[0].s]
			if !ok {
				return e.lose()
			}
			return numV(n)
		}},
		"HYPERLINK": {least: 1, most: 2, args: "vv", do: func(e *calcEval, in []calcVal) calcVal {
			v := in[len(in)-1]
			if v.kind == vEmpty || strings.TrimSpace(v.s) == "" && v.kind == vText {
				return e.lose()
			}
			return v
		}},
	})
}
