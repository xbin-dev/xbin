// sheet_clock.go — results that are the clock's (D442). TODAY and NOW come to
// something else whenever a workbook is opened, and so does what counts on
// them: how many days an invoice is late, and whether it is. Excel calculates
// those before it shows them; the file has what they were when it was saved.
// So they are taken for results that may be old (fromBefore): calculated here
// where that is certain, and said to be from before where it isn't. A number by
// chance (RAND) is the same, and never certain.
//
// Which ones they are is found by what the formulas refer to: those that ask
// for the time, those that refer to one of them, and so on until there are no
// more. A sheet keeps where they are, since it may be let go of and read again.
// A workbook without any pays for a look through its sheets' XML, and that only
// where a sheet refers to another.
package main

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"time"
)

const (
	clockMostTexts  = 200_000   // formulas that are taken apart. The others may refer to anything
	clockMostRounds = 100       // those that are left then, or once the time is over, may count on the clock
	clockMostSize   = 100 << 20 // of the sheets that are read for this alone
)

var clockCalls = map[string]bool{"TODAY": true, "NOW": true, "RAND": true, "RANDBETWEEN": true, "RANDARRAY": true}

// asksClock: a formula's text, or a piece of XML, calls one of them.
func asksClock[T string | []byte](text T) bool {
	for i := 0; i < len(text); i++ {
		if text[i] != '(' {
			continue
		}
		k := i
		for k > 0 && i-k < len("RANDBETWEEN") && text[k-1]|0x20 >= 'a' && text[k-1]|0x20 <= 'z' {
			k--
		}
		if clockCalls[strings.ToUpper(string(text[k:i]))] {
			return true
		}
	}
	return false
}

// clockCells are the cells of a sheet whose results count on the clock.
type clockCells struct {
	rows map[uint32]uint64   // for each 64 rows of a column a bit each
	cols map[int32]*[2]int32 // the first and the last row of each column
}

func clockWord(c, r int32) uint32 { return uint32(c)<<16 | uint32(r)>>6 }

func (m *clockCells) add(c, r int32) {
	if m.rows == nil {
		m.rows, m.cols = map[uint32]uint64{}, map[int32]*[2]int32{}
	}
	m.rows[clockWord(c, r)] |= 1 << (r & 63)
	if l := m.cols[c]; l == nil {
		m.cols[c] = &[2]int32{r, r}
	} else {
		l[0], l[1] = min(l[0], r), max(l[1], r)
	}
}

// meets: one of them is in this area.
func (m *clockCells) meets(c1, r1, c2, r2 int32) bool {
	if c1 == c2 {
		return m.in(c1, m.cols[c1], r1, r2)
	}
	for c, l := range m.cols {
		if c >= c1 && c <= c2 && m.in(c, l, r1, r2) {
			return true
		}
	}
	return false
}

func (m *clockCells) in(c int32, l *[2]int32, r1, r2 int32) bool {
	switch {
	case l == nil || r1 > l[1] || r2 < l[0]:
		return false
	case r1 <= l[0] || r2 >= l[1]:
		return true
	}
	for r := r1; r <= r2; r = r | 63 + 1 {
		w := m.rows[clockWord(c, r)] >> (r & 63)
		if r|63 > r2 {
			w &= 1<<(r2-r+1) - 1
		}
		if w != 0 {
			return true
		}
	}
	return false
}

// outdate marks those of a sheet's results that count on the clock.
func (sh *viewSheet) outdate() {
	if sh.data == nil || sh.clock == nil || len(sh.clock.cols) == 0 {
		return
	}
	for i := range sh.data.rows {
		row := &sh.data.rows[i]
		cells := sh.data.cellsOf(row)
		for j := range cells {
			if c := &cells[j]; c.f > 0 && c.how == fromFile && c.kind != cellNone && sh.clock.meets(c.c, row.r, c.c, row.r) {
				c.how = fromBefore
			}
		}
	}
}

// scanClock looks through the sheets' XML for formulas, and for those that ask
// for the time. true: one does, or a name that formulas use.
func (b *viewBook) scanClock(ctx context.Context, data []byte) bool {
	if b.scanned {
		return b.clock
	}
	for _, n := range b.names {
		b.clock = b.clock || asksClock(n.text)
	}
	p, err := openOOX(ctx, data)
	if err != nil {
		return b.clock
	}
	room := make([]byte, 64<<10)
	for _, sh := range b.sheets {
		if sh.Chart {
			continue
		}
		x, done, err := p.partStream(sh.part, viewMaxPart)
		if err != nil {
			continue
		}
		for held := 0; ctx.Err() == nil; {
			n, err := x.in.Read(room[held:])
			piece := room[:held+n]
			for _, tag := range []string{"<f>", "<f ", ":f>", ":f "} {
				sh.forms = sh.forms || bytes.Contains(piece, []byte(tag))
			}
			sh.asks = sh.asks || sh.forms && asksClock(piece)
			if err != nil {
				break
			}
			held = copy(room, piece[max(0, len(piece)-32):]) // (a word may go on in the next one)
		}
		done()
		b.clock = b.clock || sh.asks
	}
	b.scanned = ctx.Err() == nil
	return b.clock
}

// clockText is what a formula says of where its result comes from.
type clockText struct {
	asks bool // for the time, or for chance
	any  bool // which cells it reads is only known once it is calculated (INDIRECT)
	refs []clockRef
}

// clockRef is cells a formula refers to, on all sheets from one to another
// (-1: on its own).
type clockRef struct {
	from, to int
	at       *formulaNode
}

// clockSearch looks through sheets that refer to each other, all at once.
type clockSearch struct {
	b     *viewBook
	ctx   context.Context
	data  []byte
	calc  *sheetCalc // which knows tables by their names
	texts map[string]*clockText
	names map[*definedName]*clockText
	group []int                // the sheets
	says  map[int][]*clockText // of their formulas
	size  int                  // of those that were read for this
	found bool
}

// findClock marks the results on sheet i that count on the clock. It looks for
// them once. (Excel shows all of them as they are where nothing is calculated
// by itself, and in a workbook that is to be calculated none is believed.)
func (b *viewBook) findClock(ctx context.Context, data []byte, i int) {
	sh := b.sheets[i]
	if sh.clock != nil || b.byHand || b.recalc || sh.data == nil {
		return
	}
	// (most workbooks have none, and nothing is taken apart to know that)
	named := slices.ContainsFunc(b.names, func(n definedName) bool { return !strings.HasPrefix(n.name, "_xlnm.") }) // (what is printed, what is filtered)
	asks, far := false, false
	for _, f := range sh.data.formulas {
		asks = asks || asksClock(f.text)
		far = far || named || strings.ContainsAny(f.text, "![") || strings.Contains(f.text, "INDIRECT(")
	}
	if far {
		asks = b.scanClock(ctx, data) || asks
	}
	if ctx.Err() != nil {
		return
	}
	if !asks {
		sh.clock = &clockCells{}
		return
	}
	s := &clockSearch{b: b, ctx: ctx, data: data, texts: map[string]*clockText{}, names: map[*definedName]*clockText{}, says: map[int][]*clockText{}}
	s.calc = &sheetCalc{b: b, ctx: ctx, data: data, until: time.Now().Add(calcBudget)}
	defer func() {
		x := recover()
		if x != nil && x != errCalcLate { // (no time was left for what its tables are called)
			panic(x)
		}
		for _, n := range s.group {
			if x != nil || ctx.Err() != nil {
				b.sheets[n].clock = nil
			}
			b.sheets[n].outdate()
		}
	}()
	s.take(i)
	s.follow()
}

// take takes the formulas of sheet n apart.
func (s *clockSearch) take(n int) {
	d := s.b.sheets[n].data
	says := make([]*clockText, len(d.formulas))
	for i := range d.formulas {
		text := d.formulas[i].text
		if says[i] = s.texts[text]; says[i] != nil {
			continue
		}
		t := &clockText{}
		if len(s.texts) < clockMostTexts {
			s.read(t, text, 0)
			s.texts[text] = t
		} else {
			t.asks, t.any = asksClock(text), true
		}
		says[i] = t
	}
	s.group, s.says[n] = append(s.group, n), says
}

// read finds what a formula refers to by its pieces, so that one that isn't
// understood (LET) is known as well.
func (s *clockSearch) read(t *clockText, text string, deep int) {
	p := splitFormula(text)
	from, to := -1, -1
	for i := 0; i < len(p); i++ {
		switch p[i].kind {
		case ftSheet:
			from, to = s.sheets(p[i].s)
			continue
		case ftCell, ftCols, ftRows:
			at, end := placeNode(p[i]), i+2
			if end < len(p) && p[end].kind == ftSheet { // Sheet1!A1:Sheet1!B2
				end++
			}
			if p[i].kind == ftCell && end < len(p) && p[i+1].s == ":" && p[end].kind == ftCell {
				at, i = spanned(at, placeNode(p[end])), end
			}
			if from >= -1 {
				t.refs = append(t.refs, clockRef{from, to, at})
			}
		case ftCall:
			switch f := strings.ToUpper(plainName(p[i].s)); f {
			case "INDIRECT", "OFFSET", "TABLE":
				t.any = true
			default:
				t.asks = t.asks || clockCalls[f]
			}
		case ftName, ftTable:
			s.name(t, p[i].s, deep)
		}
		from, to = -1, -1
	}
}

// sheets are those a piece like Jan:Mar! names (-2: of another workbook).
func (s *clockSearch) sheets(on string) (from, to int) {
	on = strings.TrimSuffix(on, "!")
	if strings.HasPrefix(on, "'") && len(on) > 1 {
		on = strings.ReplaceAll(on[1:len(on)-1], "''", "'")
	}
	first, last, several := strings.Cut(on, ":")
	if !several {
		last = first
	}
	at := func(name string) int {
		return slices.IndexFunc(s.b.sheets, func(sh *viewSheet) bool { return strings.EqualFold(sh.Name, name) })
	}
	if from, to = at(first), at(last); from < 0 || to < 0 {
		return -2, -2
	}
	return min(from, to), max(from, to)
}

// name adds what a name stands for: cells, a formula, a table (or a part of
// one: it is taken for all of its columns' rows).
func (s *clockSearch) name(t *clockText, name string, deep int) {
	name, part, _ := strings.Cut(name, "[")
	known := false
	for i := range s.b.names {
		d := &s.b.names[i]
		if !strings.EqualFold(d.name, name) || part != "" {
			continue
		}
		known = true
		n := s.names[d]
		if n == nil {
			n = &clockText{}
			s.names[d] = n // (one that names itself refers to nothing more)
			if deep < 8 {
				s.read(n, d.text, deep+1)
			}
			for _, r := range n.refs {
				n.any = n.any || r.at.fix != fixC1|fixR1|fixC2|fixR2 // (its cells move with the cell it is used in)
			}
		}
		t.asks, t.any, t.refs = t.asks || n.asks, t.any || n.any, append(t.refs, n.refs...)
	}
	if known {
		return
	}
	if at := s.calc.named().tables[strings.ToLower(name)]; at != nil {
		f, ok := at.field(strings.TrimSuffix(part, "]"))
		if !ok {
			f = tableField{to: len(at.cols) - 1}
		}
		t.refs = append(t.refs, clockRef{at.sheet, at.sheet, &formulaNode{op: foArea, fix: fixC1 | fixR1 | fixC2 | fixR2,
			c1: int32(at.at[0] + f.from), r1: int32(at.at[1]), c2: int32(at.at[0] + f.to), r2: int32(at.at[3])}})
	}
}

// clockCell is a cell with a formula of which it isn't known yet.
type clockCell struct{ sheet, c, r, f int32 }

// follow finds all cells that count on the clock, on the sheets of the group
// and those they lead to.
func (s *clockSearch) follow() {
	for k := 0; k < len(s.group); k++ {
		for _, t := range s.says[s.group[k]] {
			for _, r := range t.refs {
				for n := max(r.from, 0); n <= r.to; n++ {
					s.reach(n)
				}
			}
		}
	}
	var left []clockCell
	for _, n := range s.group {
		sh := s.b.sheets[n]
		sh.clock = &clockCells{}
		for i := range sh.data.rows {
			row := &sh.data.rows[i]
			for _, c := range sh.data.cellsOf(row) {
				if c.f > 0 {
					left = append(left, clockCell{int32(n), c.c, row.r, c.f - 1})
				}
			}
		}
	}
	late := false
	for round := 0; s.ctx.Err() == nil; round++ {
		was, next := len(left), left[:0]
		for k, x := range left {
			late = late || k&0x3FF == 0 && time.Now().After(s.calc.until)
			if late || round == clockMostRounds || s.counts(x) {
				s.b.sheets[x.sheet].clock.add(x.c, x.r)
				s.found = true
			} else {
				next = append(next, x)
			}
		}
		if left = next; len(left) == was && round > 0 {
			return
		}
		slices.Reverse(left) // (some wait for those above them, and some for those below)
	}
}

// reach has a sheet looked through that a formula refers to, if there is
// something to find.
func (s *clockSearch) reach(n int) {
	sh := s.b.sheets[n]
	if !sh.forms || sh.clock != nil || s.says[n] != nil || s.size > clockMostSize || s.b.readSheet(s.ctx, s.data, sh) != nil {
		return
	}
	s.size += sh.data.size()
	s.take(n)
}

// counts: the result of x counts on the clock, as far as is known yet.
func (s *clockSearch) counts(x clockCell) bool {
	t := s.says[int(x.sheet)][x.f]
	if t.asks || t.any && s.found {
		return true
	}
	f := s.b.sheets[x.sheet].data.formulas[x.f]
	for _, r := range t.refs {
		a := *r.at
		for _, m := range []struct {
			fix byte
			at  *int32
			by  int32
		}{{fixC1, &a.c1, f.dc}, {fixC2, &a.c2, f.dc}, {fixR1, &a.r1, f.dr}, {fixR2, &a.r2, f.dr}} {
			if a.fix&m.fix == 0 {
				*m.at += m.by
			}
		}
		from, to := r.from, r.to
		if from < 0 {
			from, to = int(x.sheet), int(x.sheet)
		}
		for n := from; n <= to; n++ {
			sh := s.b.sheets[n]
			if sh.clock == nil && sh.asks || sh.clock != nil && sh.clock.meets(min(a.c1, a.c2), min(a.r1, a.r2), max(a.c1, a.c2), max(a.r1, a.r2)) {
				return true
			}
		}
	}
	return false
}
