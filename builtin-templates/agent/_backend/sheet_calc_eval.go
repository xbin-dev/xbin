// sheet_calc_eval.go — what one formula comes to (D442): its operators, what
// it refers to, and how its functions take their arguments. The functions are
// in sheet_calc_*.go, by family; which formula is next is sheet_calc.go's.
//
// `lose` is how anything uncertain ends: the formula has no result then,
// whatever is still calculated of it.
package main

import (
	"math"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"
)

// calcFunc is a function a formula can call.
type calcFunc struct {
	least, most int
	// how each argument is taken; the last letter is for all that follow, or
	// what comes after a comma, again and again:
	// v: one value; an array calls the function once for each of its values
	// w: one value, and what Excel does with several isn't certain
	// r: cells or an array as they are
	// a: the same, and the operators in it go through whole ranges
	args string
	do   func(e *calcEval, in []calcVal) calcVal
	lazy func(e *calcEval, n *formulaNode) calcVal // takes its arguments itself
	errs bool                                      // it is given errors too; the others answer the first
	gaps bool                                      // an argument left empty counts as an empty cell
	once bool                                      // with an array for one value only an array formula goes through it
}

// calcFuncs has them by name. The first calculation fills it, and no init: the
// process that reads a document begins and ends in docproc.go's, before the
// files after that one have had theirs.
var calcFuncs = map[string]*calcFunc{}

var fillFuncs = sync.OnceFunc(func() {
	for _, family := range []func(){logicFuncs, findFuncs, ifsFuncs, statsFuncs, spreadFuncs, mathFuncs, moneyFuncs, dateFuncs, textFuncs} {
		family()
	}
})

// calcNewer are those that came after 2007. A file marks them (_xlfn.IFNA),
// and without the mark, as a script writes them that doesn't know of it, Excel
// takes them for names it has never heard of.
var calcNewer = strings.Fields(`CEILING.MATH CONCAT COVARIANCE.P COVARIANCE.S DAYS FLOOR.MATH FORECAST.LINEAR IFNA IFS ISOWEEKNUM MAXIFS MINIFS MODE.SNGL
	PERCENTILE.EXC PERCENTILE.INC QUARTILE.EXC QUARTILE.INC RANK.AVG RANK.EQ STDEV.P STDEV.S SWITCH TEXTJOIN UNICHAR UNICODE VAR.P VAR.S XLOOKUP XMATCH XOR`)

func addFuncs(m map[string]calcFunc) {
	for name, f := range m {
		calcFuncs[name] = &f
	}
}

func (f *calcFunc) how(i int) byte {
	first, again, ok := strings.Cut(f.args, ",")
	if i < len(first) {
		return first[i]
	}
	if ok {
		return again[(i-len(first))%len(again)]
	}
	return first[len(first)-1]
}

// calcEval is the formula being calculated.
type calcEval struct {
	*sheetCalc
	s      *calcSheet // the sheet it stands on
	c, r   int32      // its cell
	dc, dr int32      // how far that is from where it was written
	array  bool       // it is an array formula
	native bool       // this part of it goes through whole ranges by itself
	lost   bool
	fault  string     // a function was given what it can't take: the error it answers with
	needs  []calcArea // cells that have to be calculated first
	args   []calcVal  // of the functions being called, one after the other
	deep   int        // names of names
	begun  int        // how much was looked at before it
	held   int        // values of the arrays it made
}

// calcBroke is told of a formula that broke this calculator (tests look at it).
var calcBroke func(any)

// try calculates a formula. needs: it can't be done before these cells are.
func (e *calcEval) try(f *calcFrame) (v calcVal, needs []calcArea, ok bool) {
	c := &f.s.d.cells[f.j]
	m := &f.s.d.formulas[c.f-1]
	e.spend(8 + len(m.text)/8)
	t := e.tree(m.text)
	if t == nil {
		return v, nil, false
	}
	_, array := f.s.d.arrays[c.f]
	*e = calcEval{sheetCalc: e.sheetCalc, s: f.s, c: c.c, r: f.s.rowOf[f.j], dc: m.dc, dr: m.dr, array: array, args: e.args[:0], begun: e.seen - f.spent}
	defer func() {
		f.spent = e.seen - e.begun
		if x := recover(); x != nil {
			if x == errCalcLate {
				panic(x)
			}
			if x != errCalcDear && calcBroke != nil {
				calcBroke(x)
			}
			needs, ok = nil, false
		}
	}()
	v = e.top(t)
	if e.lost {
		return v, nil, false
	}
	return v, e.needs, true
}

func (k *sheetCalc) tree(text string) *formulaNode {
	t, ok := k.trees[text]
	if !ok {
		if k.wide += len(text); k.wide > calcMostTree {
			clear(k.trees)
			k.wide = len(text)
		}
		t = parseFormula(text)
		k.trees[text] = t
	}
	return t
}

// lose says that there is no result that is certain. What comes after a cell
// that has yet to be calculated says nothing.
func (e *calcEval) lose() calcVal {
	if len(e.needs) == 0 {
		e.lost = true
	}
	return errV("?")
}

// look counts what the formula looks at. It ends one that takes too much, and
// one that has no result any more, whatever is still to come of it.
func (e *calcEval) look(n int) {
	if e.spend(n); e.seen-e.begun > calcMostSeen || e.lost {
		panic(errCalcDear)
	}
}

// failed is the error of a value that can't be what it has to be.
func (e *calcEval) failed(v calcVal) calcVal {
	if e.fault != "" {
		v, e.fault = errV(e.fault), ""
	}
	return v
}

func (e *calcEval) top(t *formulaNode) calcVal {
	if !e.array && (t.op == foAdd || t.op == foSub) {
		return first(e.operate(t, true))
	}
	v := e.value(t)
	if t.op == foCall && t.s == "XLOOKUP" && v.kind == vArea && !v.a.at.single() && !e.array {
		return e.lose() // (it is newer than the rule that one of them is taken)
	}
	if v = e.one(v); e.array {
		return e.flat(v)
	}
	return first(v)
}

func first(v calcVal) calcVal {
	if v.kind == vArray {
		return v.a.v[0]
	}
	return v
}

func (e *calcEval) value(n *formulaNode) calcVal {
	switch n.op {
	case foNumber:
		if n.r1 != 0 {
			return calcVal{kind: vNumber, n: n.n, off: math.Abs(n.n) * 1e-14}
		}
		return numV(n.n)
	case foText:
		return textV(n.s)
	case foBool:
		return boolV(n.n != 0)
	case foError:
		return errV(n.s)
	case foArea:
		return e.area(n)
	case foSheets:
		return e.areaOfSheets(n)
	case foParen:
		return e.value(n.in[0])
	case foCall:
		return e.call(n)
	case foName:
		return e.name(n)
	case foTable:
		return e.tableArea(n)
	case foArray:
		return e.constant(n)
	case foPlus:
		return e.oneOf(n.in[0])
	case foMinus, foPercent:
		v := e.oneOf(n.in[0])
		if v.kind == vArray {
			return e.spread([]calcVal{v}, func(x []calcVal) calcVal { return e.unary(n.op, x[0]) })
		}
		return e.unary(n.op, v)
	case foRange, foCross:
		return e.between(n)
	case foUnion:
		out := &calcArray{}
		for i, x := range n.in {
			v := e.value(x)
			if v.kind != vArea {
				return e.lose()
			}
			if i == 0 {
				*out = *v.a
				continue
			}
			out.more = append(append(out.more[:len(out.more):len(out.more)], v.a.at), v.a.more...)
		}
		return calcVal{kind: vArea, a: out}
	case foGap:
		return calcVal{}
	}
	return e.operate(n, false)
}

// --- calls ------------------------------------------------------------------------------

func (e *calcEval) call(n *formulaNode) calcVal {
	if n.fn == nil {
		if slices.Contains(calcNewer, n.s) != (n.on != "") {
			return e.lose()
		}
		if n.fn = calcFuncs[n.s]; n.fn == nil {
			return e.lose()
		}
	}
	f := n.fn
	if len(n.in) < f.least || len(n.in) > f.most {
		return e.lose()
	}
	if f.lazy != nil {
		return e.failed(f.lazy(e, n))
	}
	base := len(e.args)
	defer func() { e.args = e.args[:base] }()
	arrays := false
	for i, x := range n.in {
		var v calcVal
		how := f.how(i)
		switch {
		case x.op == foGap:
			if v = gapV; !f.gaps {
				return e.lose()
			}
		case how == 'a':
			was := e.native
			e.native = true
			v = e.value(x)
			e.native = was
		case how == 'r':
			v = e.value(x)
		default:
			if how == 'w' && x.op != foArea {
				if v = e.value(x); v.kind == vArea && (v.a.more != nil || !v.a.at.single()) {
					return e.lose()
				}
				v = e.one(v)
			} else if how == 'w' && (x.c1 != x.c2 || x.r1 != x.r2) {
				return e.lose()
			} else {
				v = e.oneOf(x)
			}
			if v.kind == vArray {
				if len(v.a.v) == 1 && v.a.tail == 0 {
					v = v.a.v[0]
				} else if how == 'w' || f.once && !e.array {
					return e.lose()
				} else {
					arrays = true
				}
			}
		}
		e.args = append(e.args, v)
	}
	in := e.args[base:len(e.args):len(e.args)]
	if !arrays {
		return e.apply(f, in)
	}
	// the function is called once for each value of the arrays that stand
	// where it takes one
	var at []int
	var over []calcVal
	for i, v := range in {
		if v.kind == vArray && f.how(i) == 'v' {
			at, over = append(at, i), append(over, v)
		}
	}
	in = append([]calcVal(nil), in...)
	return e.spread(over, func(x []calcVal) calcVal {
		for i, k := range at {
			in[k] = x[i]
		}
		return e.apply(f, in)
	})
}

// apply calls a function. Most answer an error with an error; which one, if
// there are two, isn't certain. Where a number isn't known to its last digit
// the function is asked at both ends of what it may be: that says how far off
// its answer is, and an answer that depends on it is none.
func (e *calcEval) apply(f *calcFunc, in []calcVal) calcVal {
	if !f.errs {
		bad := ""
		for _, v := range in {
			if v.kind == vError {
				if bad != "" && bad != v.s {
					return e.lose()
				}
				bad = v.s
			}
		}
		if bad != "" {
			return errV(bad)
		}
	}
	v := e.fits(e.failed(f.do(e, in)))
	if strings.Trim(f.args, "vw,") != "" { // (what looks through cells sees to it itself)
		return v
	}
	for i, x := range in {
		if x.kind != vNumber || x.off == 0 {
			continue
		}
		far := 0.0
		for _, n := range [2]float64{x.n - x.off, x.n + x.off} {
			in[i] = numV(n)
			w := e.failed(f.do(e, in))
			if w.kind != v.kind || w.s != v.s || v.kind == vBool && w.n != v.n {
				e.lose()
			}
			far = max(far, math.Abs(w.n-v.n))
		}
		in[i] = x
		if v.kind == vNumber {
			v.off += far
		}
	}
	return v
}

// fits: a number that is larger than any is an error, and so is a text longer
// than a cell holds, inside of a formula too.
func (e *calcEval) fits(v calcVal) calcVal {
	switch {
	case v.kind == vNumber && (math.IsInf(v.n, 0) || math.IsNaN(v.n)):
		return errV(errNum)
	case v.kind == vText && len(v.s) > viewMaxText && utf8.RuneCountInString(v.s) > viewMaxText:
		return e.lose()
	}
	return v
}

// number is what a value counts for in a calculation.
func (e *calcEval) number(v calcVal) (n, off float64) {
	switch v.kind {
	case vNumber:
		return v.n, v.off
	case vBool:
		return v.n, 0
	case vText:
		n, is := textNumber(v.s, e.b.d1904)
		if is == perhapsNumberText || v.off > 0 || strings.EqualFold(v.s, "true") || strings.EqualFold(v.s, "false") {
			e.lose()
		} else if is == noNumberText {
			e.fault = errValue
		}
		return n, 0
	case vEmpty:
		return 0, 0
	case vError:
		if e.fault = v.s; v.s == "?" {
			e.fault = ""
		}
		return 0, 0
	}
	e.lose()
	return 0, 0
}

// num is argument i as a number, one that is known to its last digits.
func (e *calcEval) num(in []calcVal, i int, without float64) float64 {
	if i >= len(in) {
		return without
	}
	n, off := e.number(in[i])
	if off > math.Abs(n)*0x1p-40 {
		e.lose()
	}
	return n
}

// whole is argument i without what is after its point.
func (e *calcEval) whole(in []calcVal, i int, without float64) float64 {
	if i >= len(in) {
		return without
	}
	n, off := e.number(in[i])
	t := math.Trunc(n)
	if n == t && off == 0 {
		return n
	}
	if n < 0 || math.Abs(n-math.Round(n)) <= max(off, 1e-9*max(1, math.Abs(n))) {
		e.lose() // which way a negative one goes, and one that is just beside a whole one
	}
	return t
}

// signed is argument i, which may be below zero if it is a whole number.
func (e *calcEval) signed(in []calcVal, i int, without float64) float64 {
	if i < len(in) {
		if n, off := e.number(in[i]); n < 0 && n == math.Trunc(n) && off == 0 {
			return n
		}
	}
	return e.whole(in, i, without)
}

// words is a value as a text.
func (e *calcEval) words(v calcVal) string {
	switch v.kind {
	case vNumber:
		s := numberWords(v.n)
		if a := math.Abs(v.n); a != 0 && (a < 1e-4 || a >= 1e15 || halfway(a)) {
			e.lose() // (where it begins to write an exponent isn't certain either)
		}
		if v.off > 0 && (numberWords(v.n-v.off) != s || numberWords(v.n+v.off) != s) {
			e.lose()
		}
		return s
	case vBool:
		if v.n != 0 {
			return "TRUE"
		}
		return "FALSE"
	case vText, vEmpty:
		return v.s
	case vError:
		if e.fault = v.s; v.s == "?" {
			e.fault = ""
		}
		return ""
	}
	e.lose()
	return ""
}

func (e *calcEval) text(in []calcVal, i int, without string) string {
	if i >= len(in) {
		return without
	}
	return e.words(in[i])
}

// truth is a value as a condition.
func (e *calcEval) truth(v calcVal) bool {
	switch v.kind {
	case vText:
		switch {
		case v.off > 0:
			e.lose()
		case strings.EqualFold(v.s, "true"):
			return true
		case strings.EqualFold(v.s, "false"):
		default:
			if e.fault = errValue; strings.ContainsAny(v.s, "0123456789") {
				e.lose() // (a number kept as a text)
			}
		}
		return false
	case vNumber:
		if v.off > 0 && v.off >= math.Abs(v.n) {
			e.lose()
		}
	}
	n, _ := e.number(v)
	return n != 0
}
