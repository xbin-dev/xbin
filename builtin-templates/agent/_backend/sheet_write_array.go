// sheet_write_array.go — formulas that go through whole ranges (sheet_write).
// A formula in a file has two readings. Where nothing marks it, Excel reads
// it as it did before 2019: of a range that stands where one value is wanted
// it takes the cell in the formula's own row, or none. Typed today the same
// formula goes through the range and fills as many cells as it has values.
// That is what is meant by SUM(IF(B2:B9="x",C2:C9)), A2:A9*B2:B9 and
// UNIQUE(A2:A9), and Excel saves those marked. So are they here.
//
// One with a single value is an array formula as there always were; one with
// more has the mark of those that fill the cells below by themselves (the
// workbook's metadata has it). How many they are is said where that can be
// told; the cells an unknown number may reach are none to count on
// (sheet_spill.go).
package main

import (
	"slices"
	"strings"
)

// valueExtent is how many rows and columns of values something has (0: it isn't
// known).
type valueExtent struct{ rows, cols int }

var oneValue = valueExtent{1, 1}

// with is what comes of two that go with each other, value by value.
func (e valueExtent) with(o valueExtent) valueExtent {
	wide := func(a, b int) int {
		if a == 0 || b == 0 {
			return 0
		}
		return max(a, b)
	}
	return valueExtent{wide(e.rows, o.rows), wide(e.cols, o.cols)}
}

// How something's values are used.
const (
	useOne    byte = iota // one is wanted
	useMany               // a range is, as it is
	useNative             // and what is calculated of ranges goes through them
)

// rangeWalk goes through formulas for the ranges in them, one after the other
// (formula).
type rangeWalk struct {
	b     *viewBook
	names *sheetNames
	sheet int
	env   map[string]*formulaNode // what LET calls something
	deep  int
	need  bool // it has to be an array formula

	seen map[walkedPart]walkedAs // what is known of its parts: each is asked for again by what it stands in
	defs map[walkedName]valueExtent
}

type walkedPart struct {
	n   *formulaNode
	use byte
}

type walkedAs struct {
	valueExtent
	need bool
}

type walkedName struct {
	def   *definedName
	sheet int
}

// formula is how many values one has that stands on this sheet.
func (w *rangeWalk) formula(t *formulaNode, sheet int) valueExtent {
	w.sheet, w.env, w.deep, w.need = sheet, nil, 0, false
	clear(w.seen)
	return w.of(t, useOne)
}

// dynamicFuncs came with the formulas that fill cells by themselves: a
// formula with one of them is always such a one.
var dynamicFuncs = strings.Fields(`UNIQUE FILTER SORT SORTBY SEQUENCE RANDARRAY VSTACK HSTACK TOCOL TOROW WRAPROWS WRAPCOLS TAKE DROP CHOOSEROWS CHOOSECOLS EXPAND TEXTSPLIT
	MAP REDUCE SCAN BYROW BYCOL MAKEARRAY GROUPBY PIVOTBY TRIMRANGE STOCKHISTORY ANCHORARRAY`)

// arrayFuncs give several values, as they always have.
var arrayFuncs = strings.Fields(`TRANSPOSE FREQUENCY MMULT MINVERSE MUNIT LINEST LOGEST TREND GROWTH MODE.MULT`)

func (w *rangeWalk) of(n *formulaNode, use byte) valueExtent {
	if len(n.in) == 0 {
		return w.made(n, use)
	}
	at := walkedPart{n, use}
	if is, ok := w.seen[at]; ok {
		w.need = w.need || is.need
		return is.valueExtent
	}
	if w.deep > 4*formulaDeep {
		return oneValue
	}
	w.deep++
	if w.seen == nil {
		w.seen = map[walkedPart]walkedAs{}
	}
	w.seen[at] = walkedAs{oneValue, false} // (one that is made of itself: LET(x,1,x,x+1,x))
	need := w.need
	w.need = false
	e := w.made(n, use)
	w.seen[at] = walkedAs{e, w.need}
	w.need = w.need || need
	w.deep--
	return e
}

func (w *rangeWalk) made(n *formulaNode, use byte) valueExtent {
	switch n.op {
	case foArea:
		return valueExtent{int(max(n.r1, n.r2)-min(n.r1, n.r2)) + 1, int(max(n.c1, n.c2)-min(n.c1, n.c2)) + 1}
	case foArray:
		return valueExtent{len(n.in) / int(max(n.c1, 1)), int(n.c1)}
	case foName:
		return w.name(n)
	case foTable:
		return w.table(n.s)
	case foRange, foCross:
		return valueExtent{}
	case foParen:
		return w.of(n.in[0], use)
	case foCall:
		return w.call(n, use)
	case foPlus, foMinus, foPercent, foAdd, foSub, foMul, foDiv, foPow, foJoin, foEq, foNe, foLt, foLe, foGt, foGe:
		out := oneValue
		for _, x := range n.in {
			out = out.with(w.wanted(x, use == useNative))
		}
		return out
	}
	return oneValue
}

// wanted is of where one value is wanted. A range there makes an array formula
// necessary, but where it is gone through in any case (native), or where
// values that are written out are all there is ({1,2}).
func (w *rangeWalk) wanted(n *formulaNode, native bool) valueExtent {
	use := useOne
	if native {
		use = useNative
	}
	e := w.of(n, use)
	if e != oneValue && !native && !w.writtenOut(n) {
		w.need = true
	}
	return e
}

func (w *rangeWalk) writtenOut(n *formulaNode) bool {
	switch n.op {
	case foArea, foName, foTable, foRange, foCross, foSheets:
		return false
	case foCall:
		if gives(n) || slices.Contains([]string{"ROW", "COLUMN", "OFFSET", "INDIRECT", "LET"}, n.s) {
			return false
		}
	}
	need := w.need
	defer func() { w.need = need }() // (it is only looked at)
	for _, x := range n.in {
		if w.of(x, useMany) != oneValue && !w.writtenOut(x) {
			return false
		}
	}
	return true
}

func (w *rangeWalk) name(n *formulaNode) valueExtent {
	if x := w.env[strings.ToUpper(n.s)]; x != nil {
		return w.of(x, useMany)
	}
	low := strings.ToLower(n.s)
	var def *definedName
	for _, d := range w.names.defs[low] {
		if d.sheet == w.sheet || d.sheet < 0 && def == nil {
			def = d
		}
	}
	if def != nil {
		at := walkedName{def, w.sheet}
		e, ok := w.defs[at]
		if ok {
			return e
		}
		if w.defs == nil {
			w.defs = map[walkedName]valueExtent{}
		}
		w.defs[at] = oneValue // (one that names itself)
		e = oneValue
		if t := parseFormula(def.text); t != nil {
			env, need := w.env, w.need
			w.env = nil
			e = w.of(t, useMany)
			w.env, w.need = env, need // (it goes through ranges by itself)
		}
		w.defs[at] = e
		return e
	}
	if w.names.tables[low] != nil {
		return w.table(n.s + "[]")
	}
	return oneValue
}

func (w *rangeWalk) table(s string) valueExtent {
	name, inner, _ := strings.Cut(s, "[")
	t := w.names.tables[strings.ToLower(name)]
	if t == nil {
		return oneValue
	}
	f, ok := t.field(strings.TrimSuffix(inner, "]"))
	if !ok {
		return oneValue
	}
	e := valueExtent{0, f.to - f.from + 1}
	if f.what&fieldRow != 0 {
		e.rows = 1
	}
	if f.what&fieldData != 0 {
		e.rows += t.at[3] - t.at[1] + 1 - t.head - t.total
	}
	if f.what&fieldHead != 0 {
		e.rows += t.head
	}
	if f.what&fieldTotal != 0 {
		e.rows += t.total
	}
	return e
}

// argNumber is argument i of a call as it is written, without where it isn't
// there (0: it isn't a number that is written out).
func argNumber(n *formulaNode, i, without int) int {
	if i >= len(n.in) || n.in[i].op == foGap {
		return without
	}
	if n.in[i].op == foNumber && n.in[i].n >= 0 && n.in[i].n < sheetMostRow {
		return int(n.in[i].n)
	}
	return 0
}

func (w *rangeWalk) call(n *formulaNode, use byte) valueExtent {
	all := make([]valueExtent, len(n.in))
	native := use == useNative
	arg := func(i int) valueExtent {
		if i < len(all) {
			return all[i]
		}
		return oneValue
	}
	if slices.Contains(dynamicFuncs, n.s) || slices.Contains(arrayFuncs, n.s) {
		if slices.Contains(dynamicFuncs, n.s) {
			w.need = true
		}
		for i, x := range n.in {
			if x.op != foCall || x.s != "LAMBDA" {
				all[i] = w.of(x, useNative)
			}
		}
		return arrayMade(n, arg)
	}
	switch n.s {
	case "LAMBDA":
		return oneValue
	case "LET":
		was := w.env
		w.env = map[string]*formulaNode{}
		for k, v := range was {
			w.env[k] = v
		}
		for i := 0; i+2 < len(n.in); i += 2 {
			w.of(n.in[i+1], useMany)
			w.env[strings.ToUpper(n.in[i].s)] = n.in[i+1]
		}
		out := oneValue
		if len(n.in) > 0 {
			out = w.of(n.in[len(n.in)-1], use)
		}
		w.env = was
		return out
	case "IF", "IFERROR", "IFNA", "IFS", "SWITCH", "CHOOSE": // (they look at one value even where others go through ranges)
		out := oneValue
		for i, x := range n.in {
			one := i == 0 || n.s == "IFS" && i%2 == 0 || n.s == "SWITCH" && i%2 == 1
			if one {
				all[i] = w.wanted(x, false)
			} else {
				all[i] = w.of(x, use)
			}
			if one && n.s != "IFERROR" && n.s != "IFNA" || i > 0 {
				out = out.with(all[i])
			}
		}
		if n.s == "IFERROR" || n.s == "IFNA" {
			out = out.with(arg(0))
		}
		return out
	case "ROW", "COLUMN":
		if len(n.in) == 0 {
			return oneValue
		}
		e := w.of(n.in[0], useMany)
		if e.cols = 1; n.s == "COLUMN" {
			e = valueExtent{1, w.of(n.in[0], useMany).cols}
		}
		w.need = w.need || e != oneValue && !native
		return e
	case "INDEX":
		if len(n.in) == 0 {
			return oneValue
		}
		e := w.of(n.in[0], useNative)
		row, col := oneValue, oneValue
		if len(n.in) > 1 {
			row = w.wanted(n.in[1], false)
		}
		if len(n.in) > 2 {
			col = w.wanted(n.in[2], false)
		}
		out := row.with(col)
		whole := func(i int) bool {
			return i < len(n.in) && (n.in[i].op == foGap || n.in[i].op == foNumber && n.in[i].n == 0)
		}
		if whole(1) && e.rows != 1 {
			out.rows = e.rows
		}
		if (whole(2) || len(n.in) == 2 && e.rows != 1) && e.cols != 1 {
			out.cols = e.cols
		}
		return out
	case "OFFSET":
		e := oneValue
		for i, x := range n.in {
			if i == 0 {
				e = w.of(x, useMany)
			} else {
				w.wanted(x, false)
			}
		}
		if len(n.in) > 3 {
			e.rows = argNumber(n, 3, e.rows)
		}
		if len(n.in) > 4 {
			e.cols = argNumber(n, 4, e.cols)
		}
		return e
	case "INDIRECT": // (of a cell, unless its text has the : of a range)
		for _, x := range n.in {
			w.wanted(x, native)
		}
		if len(n.in) > 0 && saysRange(n.in[0]) {
			return valueExtent{}
		}
		return oneValue
	}
	f := takesRanges()[n.s]
	own := f == nil && !inExcel(n.s)
	if own { // (somebody's own: what it does with a range is its affair)
		f = &calcFunc{args: "r"}
	}
	out := oneValue
	for i, x := range n.in {
		how := byte('v')
		if f != nil {
			how = f.how(i)
		}
		switch how {
		case 'v':
			all[i] = w.wanted(x, native)
			out = out.with(all[i])
		case 'a':
			all[i] = w.of(x, useNative)
		default:
			all[i] = w.of(x, useMany)
		}
		if own && all[i] != oneValue && w.names.defs[strings.ToLower(n.s)] != nil { // (a LAMBDA with a name)
			w.need, out = true, valueExtent{}
		}
	}
	if n.s == "XLOOKUP" && len(n.in) > 2 && out == oneValue {
		if all[1].rows != 1 { // (it answers with a row of what it is given to answer with, or a column)
			return valueExtent{1, all[2].cols}
		}
		return valueExtent{all[2].rows, 1}
	}
	return out
}

// saysRange: a text in n has a : in it, as INDIRECT("A1:A"&n) has.
func saysRange(n *formulaNode) bool {
	return n.op == foText && strings.Contains(n.s, ":") || slices.ContainsFunc(n.in, saysRange)
}

// arrayMade is how much a function gives that gives several values.
func arrayMade(n *formulaNode, arg func(int) valueExtent) valueExtent {
	a := arg(0)
	product := func(x, y int) int { return x * y }
	switch n.s {
	case "SORT", "SORTBY", "MAP", "MINVERSE":
		return a
	case "SCAN": // (from a value on, through an array)
		return arg(1)
	case "TREND", "GROWTH":
		if len(n.in) > 2 && n.in[2].op != foGap {
			return arg(2)
		}
		return a
	case "UNIQUE":
		if len(n.in) == 1 {
			return valueExtent{0, a.cols}
		}
	case "FILTER":
		if arg(1).cols == 1 {
			return valueExtent{0, a.cols}
		}
	case "TRANSPOSE":
		return valueExtent{a.cols, a.rows}
	case "SEQUENCE", "RANDARRAY":
		return valueExtent{argNumber(n, 0, 1), argNumber(n, 1, 1)}
	case "MUNIT":
		return valueExtent{argNumber(n, 0, 1), argNumber(n, 0, 1)}
	case "FREQUENCY":
		if b := arg(1); b.rows > 0 && b.cols > 0 {
			return valueExtent{product(b.rows, b.cols) + 1, 1}
		}
		return valueExtent{0, 1}
	case "MMULT":
		return valueExtent{a.rows, arg(1).cols}
	case "BYROW":
		return valueExtent{a.rows, 1}
	case "BYCOL":
		return valueExtent{1, a.cols}
	case "TOCOL":
		return valueExtent{0, 1}
	case "TOROW":
		return valueExtent{1, 0}
	case "MODE.MULT":
		return valueExtent{0, 1}
	case "MAKEARRAY":
		return valueExtent{argNumber(n, 0, 1), argNumber(n, 1, 1)}
	case "REDUCE": // (what it begins with, unless that is made longer on the way)
		if len(n.in) > 0 && !gives(n.in[len(n.in)-1]) {
			return a
		}
	}
	return valueExtent{}
}

// gives: something in a formula gives several values by itself.
func gives(n *formulaNode) bool {
	return n.op == foCall && (slices.Contains(dynamicFuncs, n.s) || slices.Contains(arrayFuncs, n.s)) || slices.ContainsFunc(n.in, gives)
}
