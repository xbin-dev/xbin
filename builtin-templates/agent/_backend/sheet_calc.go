// sheet_calc.go — what a workbook's formulas come to where the file doesn't
// say (D442). A workbook that a program wrote which calculates nothing
// (openpyxl, our own sheet_write) has formulas and no results, and one that
// asks for a new calculation when it is opened (fullCalcOnLoad) has none to
// believe.
//
// One rule goes before all others: a result is given only where it is
// certainly the one Excel gives. A function, a kind of argument, a question of
// language or of the last digit that isn't settled here gives none, and
// neither does a formula that reads such a cell. The cell is then shown as its
// formula. A missing result is a small loss; a wrong one is believed.
//
// This file decides which formula is next. One that reads a cell that isn't
// calculated yet stops and says which cells it needs; those are calculated
// first and it is tried again. What waits is kept in a list, not in calls of
// calls: formulas in the wild wait for each other a hundred thousand deep.
// What a formula comes to is sheet_calc_eval.go's.
package main

import (
	"context"
	"errors"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	calcBudget   = 3 * time.Second // how long one answer waits for a sheet's formulas
	calcMostSeen = 20_000_000      // cells and values one formula may look at
	calcMostAll  = 1_500_000_000   // and all of a sheet's: what is left then is shown without results
	calcMostText = 32 << 20        // bytes of the texts calculated for one sheet
	calcMostTry  = 400             // times one formula may ask for cells before it has a result
	calcMostGrid = 1 << 20         // values of one array
	calcMostHeld = 6 << 20         // and of all that one formula makes: 48 bytes each
	calcMostKept = 2 << 20         // values of what is kept for the next formulas that ask for the same
	calcMostTree = 1 << 19         // characters of the formulas whose trees are kept: each may take 150 bytes
)

// calcMostNear is how many of the formulas that wait still know for which
// cells: one can name 2,000. (A variable for the test.)
var calcMostNear = 1 << 10

// calcMostTime is how long all of a workbook's calculations take: past it the
// formulas that are left are shown without results. The process that has the
// workbook ends after docProcCPU, and would begin again with nothing for as
// long as somebody looks. (A variable for the test.)
var calcMostTime = 40 * time.Second

// calcMostLoaded is how many bytes the sheets may take that formulas refer to:
// where a summary reads fifty large ones, each read whole, the process that has
// the workbook would run out of memory, and nothing of it could be shown. (A
// variable for the test.)
var calcMostLoaded = 300 << 20

// The states of a cell while formulas are calculated.
const (
	calcReady  byte = iota // its value is there
	calcTodo               // its formula wasn't tried yet
	calcDoing              // its formula waits for other cells
	calcNever              // its formula has no result that is certain
	calcHollow             // a text without characters: whether that is an empty cell isn't certain
)

var (
	errCalcLate = errors.New("the time is over")
	errCalcDear = errors.New("the formula takes too much")
)

// calcSheet is a sheet with what calculating takes beside its cells.
type calcSheet struct {
	d     *sheetData
	nums  []float64 // for each cell: the number it is
	state []byte
	rowOf []int32
	cols  [][]int32 // for each column its cells, from the top
	left  []int32   // for each column how many formulas are calcTodo or calcDoing
	used  int32     // the last row that has a cell

	sums  map[calcArea]*calcSums // of an area, by where it begins
	finds map[int32]*calcFinder  // of a column
}

// sheetCalc calculates the formulas of one sheet. It stays with the workbook
// while they aren't all done, so that the next answer goes on from there.
type sheetCalc struct {
	b      *viewBook
	at     int // the sheet
	sheets []*calcSheet
	byName map[string]int
	trees  map[string]*formulaNode
	wide   int // characters of their formulas
	names  *sheetNames
	forms  map[string]*numFormat
	orders map[calcArea]*calcOrder // what was found out of some areas: many formulas ask for the same
	sorted map[calcArea][]calcVal
	grids  map[calcArea]*calcArray
	kept   int // values in these three
	stack  []calcFrame
	next   int // no cell before this one is calcTodo
	texts  int // bytes of calculated texts
	loaded int // and of the sheets that were read

	ctx        context.Context
	data       []byte
	until      time.Time
	now        float64
	seen, look int // cells and values looked at; when to look at the clock again
}

// calcFrame is a formula being calculated, and the cells it waits for.
type calcFrame struct {
	s     *calcSheet
	j     int32 // its cell
	tries int32
	spent int // what trying it has looked at
	needs []calcArea
	n     int   // which of them is looked through
	c     int32 // which of its columns
	p     int   // and where in it (-1: not begun)
}

// calculate finds the results that sheet i's formulas have none of in the
// file, or none to believe, as far as they are certain. It stops at until, or
// with ctx, and goes on from there when it is called again; true: it is done.
func (b *viewBook) calculate(ctx context.Context, data []byte, i int, until time.Time) (done bool) {
	d := b.sheets[i].data
	b.findClock(ctx, data, i)
	if d.calcDone || b.asShown || !slices.ContainsFunc(d.cells, viewCell.wantsResult) {
		d.calcDone = true
		return true
	}
	fillFuncs()
	k := b.calc
	if k == nil || k.at != i || k.sheets[i].d != d {
		k = &sheetCalc{b: b, at: i, sheets: make([]*calcSheet, len(b.sheets)), byName: map[string]int{}, trees: map[string]*formulaNode{}, forms: map[string]*numFormat{},
			orders: map[calcArea]*calcOrder{}, sorted: map[calcArea][]calcVal{}, grids: map[calcArea]*calcArray{}}
		for n, s := range b.sheets {
			k.byName[strings.ToLower(s.Name)] = n
		}
		k.hold()
		k.sheets[i] = k.newSheet(d)
		b.calc = k
	}
	k.ctx, k.data, k.until = ctx, data, until
	if b.now.IsZero() {
		b.now = time.Now()
	}
	k.now = serialTime(b.now, b.d1904)
	begun := time.Now()
	defer func() {
		b.calcTook += time.Since(begun)
		x := recover()
		if x == errCalcLate && b.calcTook < calcMostTime {
			done = false
			return
		}
		if x != nil && x != errCalcLate && calcBroke != nil {
			calcBroke(x) // a mistake here: the sheet is shown with what results it has
		}
		d.calcDone, b.calc, done = true, nil, true
		if d.fitted { // (to what was there while it wasn't done)
			d.Widths, d.Heights, d.fitted = d.given, nil, false
		}
	}()
	k.look = k.seen // (the clock first: the time may be over already)
	k.spend(1)
	k.run()
	return true
}

// wantsResult: the cell has a formula and no result, or one the file itself
// says may be old, and it wasn't tried here yet.
func (c viewCell) wantsResult() bool {
	return c.f > 0 && !c.tried && (c.kind == cellNone || c.how == fromBefore)
}

func (k *sheetCalc) newSheet(d *sheetData) *calcSheet {
	s := &calcSheet{d: d, nums: make([]float64, len(d.cells)), state: make([]byte, len(d.cells)), rowOf: make([]int32, len(d.cells)),
		sums: map[calcArea]*calcSums{}, finds: map[int32]*calcFinder{}}
	most := int32(0)
	for i := range d.cells {
		most = max(most, d.cells[i].c)
	}
	count := make([]int32, most+1)
	for i := range d.cells {
		count[d.cells[i].c]++
	}
	all := make([]int32, len(d.cells))
	s.cols, s.left = make([][]int32, most+1), make([]int32, most+1)
	for c, n := range count {
		s.cols[c], all = all[:0:n], all[n:]
	}
	for i := range d.rows {
		row := &d.rows[i]
		for j := row.at; j < row.at+row.n; j++ {
			c := &d.cells[j]
			s.rowOf[j] = row.r
			s.cols[c.c] = append(s.cols[c.c], j)
			switch {
			case c.wantsResult() && !d.lotus:
				s.state[j] = calcTodo
				s.left[c.c]++
			case c.f > 0 && (c.kind == cellNone || c.how == fromBefore), c.hollow && c.v != "":
				s.state[j] = calcNever
			case c.hollow:
				s.state[j] = calcHollow
			}
			if c.kind == cellNumber {
				n, _ := strconv.ParseFloat(c.v, 64)
				s.nums[j] = n + 0 // (Python writes -0.0, which has other bits than 0: numberKey)
			} else if c.kind == cellBool && c.v == "TRUE" {
				s.nums[j] = 1
			}
			s.used = max(s.used, row.r)
			k.loaded += len(c.v)
		}
	}
	k.loaded += len(d.cells) * cellCalc
	return s
}

// sheet is sheet i ready to be read (nil: it can't be).
func (k *sheetCalc) sheet(i int) *calcSheet {
	if k.sheets[i] == nil {
		sh := k.b.sheets[i]
		if !sh.Chart && !k.fits(sh) {
			k.makeRoom(sh)
		}
		if sh.Chart || !k.fits(sh) {
			return nil
		}
		held := sh.data != nil
		if err := k.b.readSheet(k.ctx, k.data, sh); err != nil {
			if k.ctx.Err() != nil {
				panic(errCalcLate)
			}
			return nil
		}
		if !held {
			k.loaded += sh.data.size()
		}
		k.sheets[i] = k.newSheet(sh.data)
		k.look = k.seen // (reading it took its time)
		k.spend(1)
	}
	return k.sheets[i]
}

// spend counts what was looked at, and sees now and then whether there is
// time left.
func (k *sheetCalc) spend(n int) {
	if k.seen += n; k.seen < k.look {
		return
	}
	k.look = k.seen + 1<<15
	if k.ctx.Err() != nil || time.Now().After(k.until) {
		panic(errCalcLate)
	}
}

func (k *sheetCalc) run() {
	s := k.sheets[k.at]
	e := &calcEval{sheetCalc: k}
	for {
		if len(k.stack) == 0 {
			for k.next < len(s.state) && s.state[k.next] != calcTodo {
				k.next++
			}
			if k.next == len(s.state) || k.seen > calcMostAll {
				return
			}
			k.push(s, int32(k.next))
		}
		f := &k.stack[len(k.stack)-1]
		if s, j := k.waits(f); s != nil {
			k.push(s, j)
			continue
		}
		v, needs, ok := e.try(f)
		if f.tries++; needs != nil && f.tries < calcMostTry {
			f.needs, f.n, f.c, f.p = needs, 0, 0, -1
			continue
		}
		k.settle(f.s, f.j, v, ok && needs == nil)
		k.stack = k.stack[:len(k.stack)-1]
	}
}

func (k *sheetCalc) push(s *calcSheet, j int32) {
	s.state[j] = calcDoing
	k.stack = append(k.stack, calcFrame{s: s, j: j})
	if n := len(k.stack) - calcMostNear; n >= 0 && k.stack[n].needs != nil {
		k.stack[n].needs = nil // (it finds out again what is missing then, and that is no try of its own)
		k.stack[n].tries--
	}
}

// keep makes room for n values more that stay for other formulas.
func (k *sheetCalc) keep(n int) {
	if k.kept += n; k.kept > calcMostKept {
		clear(k.orders)
		clear(k.sorted)
		clear(k.grids)
		k.kept = n
	}
}

// waits is the next cell f waits for (nil: none, it can be tried).
func (k *sheetCalc) waits(f *calcFrame) (*calcSheet, int32) {
	for ; f.n < len(f.needs); f.n, f.c, f.p = f.n+1, 0, -1 {
		a := f.needs[f.n]
		for ; a.c1+f.c <= a.c2 && int(a.c1+f.c) < len(a.s.cols); f.c, f.p = f.c+1, -1 {
			c := a.c1 + f.c
			if a.s.left[c] == 0 {
				continue
			}
			l := a.s.cols[c]
			if f.p < 0 {
				f.p = a.s.from(l, a.r1)
			}
			was := f.p
			for ; f.p < len(l) && a.s.rowOf[l[f.p]] <= a.r2; f.p++ {
				if a.s.state[l[f.p]] == calcTodo {
					k.spend(1 + f.p - was)
					return a.s, l[f.p]
				}
			}
			k.spend(1 + f.p - was)
		}
	}
	return nil, 0
}

// from is where in a column's cells row r would be.
func (s *calcSheet) from(l []int32, r int32) int {
	if len(l) == 0 || s.rowOf[l[0]] >= r {
		return 0
	}
	if i := int(r - s.rowOf[l[0]]); i < len(l) && s.rowOf[l[i]] == r { // (no row is missing above it, as is usual)
		return i
	}
	return sort.Search(len(l), func(i int) bool { return s.rowOf[l[i]] >= r })
}

// find is the cell in column c of row r (-1: there is none).
func (s *calcSheet) find(c, r int32) int32 {
	d := s.d
	i := int(r) - 1
	if i >= len(d.rows) || d.rows[i].r != r {
		if i = sort.Search(len(d.rows), func(i int) bool { return d.rows[i].r >= r }); i == len(d.rows) || d.rows[i].r != r {
			return -1
		}
	}
	row := &d.rows[i]
	l := d.cells[row.at : row.at+row.n]
	n := min(int(c), len(l)) - 1
	if n < 0 {
		return -1
	}
	if l[n].c != c {
		n = sort.Search(len(l), func(i int) bool { return l[i].c >= c })
		if n == len(l) || l[n].c != c {
			return -1
		}
	}
	return row.at + int32(n)
}

// settle writes down what a formula came to. An array formula fills all of
// its cells at once.
func (k *sheetCalc) settle(s *calcSheet, j int32, v calcVal, ok bool) {
	at, several := s.d.arrays[s.d.cells[j].f]
	if !several {
		k.put(s, j, v, ok)
		return
	}
	for r := at[1]; r <= at[3]; r++ {
		for c := at[0]; c <= at[2]; c++ {
			x := s.find(int32(c), int32(r))
			if x < 0 || s.d.cells[x].f != s.d.cells[j].f || s.state[x] != calcTodo && s.state[x] != calcDoing {
				continue
			}
			one := v
			if ok && v.kind == vArray {
				one = v.a.pick(r-at[1], c-at[0])
			}
			k.put(s, x, one, ok)
		}
	}
}

func (k *sheetCalc) put(s *calcSheet, j int32, v calcVal, ok bool) {
	c := &s.d.cells[j]
	s.left[c.c]--
	c.tried = true
	source := ""
	switch v.kind {
	case vEmpty:
		v, source = numV(0), "0"
	case vNumber:
		if math.Abs(v.n) < 0x1p-1022 { // what is smaller than that is 0 to Excel
			v.n = 0
		}
		var certain bool
		source, certain = v.source()
		ok = ok && certain
	case vText:
		if len(v.s) > viewMaxText && utf8.RuneCountInString(v.s) > viewMaxText || k.texts+len(v.s) > calcMostText {
			ok = false
		} else if ok {
			k.texts += len(v.s)
		}
	case vArea, vArray:
		ok = false
	}
	if !ok {
		s.state[j] = calcNever // (what the file says stays: sheet_read.go has marked it)
		return
	}
	s.state[j], c.how = calcReady, fromCalc
	switch v.kind {
	case vNumber:
		c.kind, c.v, s.nums[j] = cellNumber, source, v.n
		if v.off > 0 && s.d.off == nil {
			s.d.off = make([]float32, len(s.nums))
		}
		if s.d.off != nil {
			s.d.off[j] = float32(v.off)
		}
	case vText:
		c.kind, c.v = cellText, v.s
	case vError:
		c.kind, c.v = cellError, v.s
	case vBool:
		c.kind, c.v, s.nums[j] = cellBool, "FALSE", v.n
		if v.n != 0 {
			c.v = "TRUE"
		}
	}
}

// source is a number as a workbook would hold it, without the places at its
// end that aren't certain. false: too few are. Ten digits have to be, and a
// hundredth: a place that is left out is shown as a zero, and the total of a
// large ledger would end in other cents. (Of a number so large that Excel has
// no hundredths, the 15 digits it has.)
func (v calcVal) source() (s string, certain bool) {
	if v.off == 0 {
		return numberSource(v.n), true
	}
	a, places := math.Abs(v.n), int(math.Floor(-math.Log10(2*v.off)))
	switch {
	case v.off > a*1e-10 || places < 2 && v.off > a*0x1p-49:
		return "", false
	case places < 2:
		return numberSource(v.n), true
	}
	n, _ := strconv.ParseFloat(strconv.FormatFloat(v.n, 'f', places, 64), 64)
	return numberSource(n), true
}

// numberSource is a number as a workbook would hold it, all of its digits.
func numberSource(n float64) string {
	if a := math.Abs(n); n == 0 || a >= 1e-6 && a < 1e21 {
		return strconv.FormatFloat(n, 'f', -1, 64)
	}
	return strconv.FormatFloat(n, 'E', -1, 64)
}

// clock is what time it is, the same for all formulas of a workbook. What
// comes of it isn't to be kept.
func (k *sheetCalc) clock() float64 {
	k.b.clocked = true
	return k.now
}

// newDay forgets what was read and calculated on another day.
func (b *viewBook) newDay() {
	for _, sh := range b.sheets {
		sh.data = nil
	}
	b.calc, b.now, b.clocked = nil, time.Time{}, false
}

// serialTime is a moment as a workbook counts it, by the clock on the wall.
func serialTime(t time.Time, d1904 bool) float64 {
	n, _ := serialOf(t.Year(), int(t.Month()), t.Day(), d1904)
	return float64(n) + float64(t.Hour()*3600+t.Minute()*60+t.Second())/86400
}
