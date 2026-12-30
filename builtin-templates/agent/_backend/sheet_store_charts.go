// sheet_store_charts.go — what a chart keeps of the cells it is made of, and
// a text box of the one it shows (sheet_write). A program that draws them
// without looking at the cells, a phone's preview for one, draws what is kept:
// nothing for a chart that excelize wrote, and the old numbers after a
// change. Excel takes the cells'.
//
// So what is kept is what the cells are now; and where that can't be told
// here, nothing is, if the change may have reached them.
package main

import (
	"context"
	"fmt"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	chartMostKept = 32_000     // points of a series, which is as many as Excel draws
	chartMostWork = 20_000_000 // cells and columns looked at for all charts
)

// drawnCells brings what is drawn on the sheets up to date with the workbook
// as it is now. reach: how far the change went (nil: no cell was changed).
func (b *bookParts) drawnCells(ctx context.Context, of *viewBook, data []byte, reach *sheetReach) error {
	k := &chartEyes{b: of, ctx: ctx, data: data, reach: reach, left: chartMostWork}
	for _, name := range docKeys(b.p.files) {
		dir, file := path.Split(name)
		if path.Ext(file) != ".xml" || b.key(name) == "" {
			continue
		}
		kept := k.chart
		if strings.HasSuffix(dir, "/drawings/") {
			kept = k.boxes
		} else if !strings.HasSuffix(dir, "/charts/") || !strings.HasPrefix(file, "chart") {
			continue
		}
		src, err := b.read(name)
		if err != nil {
			return err
		}
		if is := kept(src); len(is) != len(src) || string(is) != string(src) {
			b.put(name, is)
		}
	}
	return nil
}

// chartEyes sees the cells that charts name.
type chartEyes struct {
	b     *viewBook
	ctx   context.Context
	data  []byte
	reach *sheetReach
	calc  *sheetCalc // for what names stand for
	left  int        // of chartMostWork
}

// chartRefs: what names cells in a chart → what is kept of them there.
var chartRefs = map[string]string{"numRef": "numCache", "strRef": "strCache", "multiLvlStrRef": "multiLvlStrCache", "datalabelsRange": "dlblRangeCache"}

// chart is a chart's text with what its cells are now.
func (k *chartEyes) chart(src []byte) []byte {
	s, p := &tagScan{b: src}, &partPatch{b: src}
	hidden := true // it draws the cells that are hidden too
	own := ""      // the prefix of the chart's tags
	for h := (&tagScan{b: src}); h.next(); {
		switch {
		case h.is("chartSpace"):
			own = string(h.prefix)
		case h.is("plotVisOnly"):
			hidden = h.value("val") == "0" || h.value("val") == "false"
		}
	}
	tx := -1        // where a series' name begins
	across := false // it is at the places of points
	for s.next() {
		kind := string(s.name)
		switch kind {
		case "tx":
			if tx = -1; !s.closes {
				tx = s.at
			}
		case "xVal":
			across = !s.closes
		}
		cache := chartRefs[kind]
		if s.closes || s.alone || cache == "" {
			continue
		}
		pre, ref, begins := string(s.prefix), "", s.at
		from, to := 0, 0 // where what is kept stands, or has to
		for s.next() && !s.ends(kind) {
			at := s.at
			switch {
			case s.is("f"):
				a, z := s.content()
				ref = xmlPlain(src[a:z])
				from, to = s.end, s.end
			case s.is(cache):
				s.content()
				from, to = at, s.end
			}
		}
		if !s.ends(kind) {
			break
		}
		if words, ok := seriesWords(ref); tx >= 0 && from == to && ok { // (excelize's, with a name that is no cell)
			if words != "" {
				p.put(begins, s.end, "<"+pre+"v>"+xmlTextMarks.Replace(cleanXMLText(words))+"</"+pre+"v>")
			} else if at := s.end; s.next() && s.ends("tx") {
				p.put(tx, s.end, "")
			} else {
				s.end = at
			}
			continue
		}
		if from == 0 {
			continue
		}
		said := ref
		ref = strings.TrimPrefix(ref, "[0]!") // (a name of the whole workbook)
		had, is, number := keptPoints(src[from:to]), (*chartPoints)(nil), kind == "numRef"
		if strings.HasPrefix(ref, "#REF!") { // (its sheet was deleted: it has none)
			is = &chartPoints{number: number, format: orStr(had.format, "General")}
		} else if cells := k.cells(ref); cells != nil && kind != "multiLvlStrRef" {
			switch {
			case had.count < 0, had.count == cells.shown, k.reached(ref):
				is = k.b.pointsOf(cells, hidden || tx >= 0, number, had)
			case had.count == cells.count: // (it was made with those that are hidden)
				is = k.b.pointsOf(cells, true, number, had)
			}
		} else if k.reached(ref) {
			p.put(from, to, "")
		}
		if is == nil || is.same(had) {
			continue
		}
		if kind == "strRef" && across && had.count < 0 { // (excelize's: where a point is across is a number, not a word)
			if n := k.b.pointsOf(k.cells(ref), hidden, true, had); len(n.at) == len(is.at) {
				p.put(begins, s.end, "<"+pre+"numRef><"+pre+"f>"+xmlTextMarks.Replace(said)+"</"+pre+"f>"+n.xml(pre+"numCache", pre)+"</"+pre+"numRef>")
				continue
			}
		}
		in := pre
		if kind == "datalabelsRange" { // (a newer Excel's tag, with the chart's in it)
			in = own
		}
		p.put(from, to, is.xml(pre+cache, in))
	}
	return p.bytes()
}

// seriesWords are the words that a series is called, where that is no cell:
// "Total", as chartMaker has them.
func seriesWords(ref string) (string, bool) {
	if ref == "" {
		return "", true
	}
	t := parseFormula(ref)
	if t == nil || t.op != foText {
		return "", false
	}
	return t.s, true
}

// boxes is a drawing's text with what the cells are now that its text boxes
// show (textlink).
func (k *chartEyes) boxes(src []byte) []byte {
	s, p := &tagScan{b: src}, &partPatch{b: src}
	ref := ""
	for s.next() {
		switch {
		case s.is("sp"):
			ref = s.value("textlink")
		case s.is("fld") && strings.EqualFold(s.value("type"), "TxLink") && ref != "":
			for s.next() && !s.ends("fld") {
				if !s.is("t") {
					continue
				}
				at, tag := s.at, string(s.prefix)+"t>"
				from, to := s.content()
				is := ""
				if cells := k.cells(ref); cells != nil && len(cells.at) > 0 {
					is, _ = k.b.looks.text(*cells.at[0].c)
				} else if !k.reached(ref) {
					continue
				}
				if strings.TrimSpace(is) != strings.TrimSpace(xmlPlain(src[from:to])) {
					p.put(at, s.end, "<"+tag+xmlTextMarks.Replace(cleanXMLText(is))+"</"+tag)
				}
			}
		}
	}
	return p.bytes()
}

// reached: the change made what this names another, or may have.
func (k *chartEyes) reached(ref string) bool {
	if k.reach == nil || strings.HasPrefix(strings.TrimLeft(ref, "('"), "[") { // (another workbook's)
		return false
	}
	at, known := k.reach.reads(ref, 0, 0, 0, 0, 0)
	return !known || k.reach.left <= 0 || k.reach.reached(at)
}

// chartCells are the cells a chart names, one after the other.
type chartCells struct {
	count, shown int // how many there are, and how many of them aren't hidden
	at           []chartCell
}

// chartCell is one that has something in it.
type chartCell struct {
	c     *viewCell
	i     int
	shown int // which one it is of those that aren't hidden (-1: it is)
}

// cells are those that ref names: 'Data'!$B$2:$B$9, several such in brackets,
// or a name for some, OFFSET(…) too. nil: that can't be told, or they weren't
// all read.
func (k *chartEyes) cells(ref string) *chartCells {
	t := parseFormula(strings.TrimPrefix(ref, "="))
	for t != nil && t.op == foParen {
		t = t.in[0]
	}
	if t == nil {
		return nil
	}
	all, cs := []*formulaNode{t}, &chartCells{}
	if t.op == foUnion {
		all = t.in
	}
	for _, n := range all {
		if i := slices.IndexFunc(k.b.sheets, func(s *viewSheet) bool { return strings.EqualFold(s.Name, n.on) }); n.op == foArea && i >= 0 {
			if d := k.b.sheets[i].data; d == nil || !k.add(cs, d, movedBy(n, 0, 0)) {
				return nil
			}
			continue
		}
		at := k.standsFor(n)
		if n.op == foArea || len(at) == 0 {
			return nil
		}
		for _, a := range at {
			if !k.add(cs, a.s.d, xlsxRange{int(a.c1), int(a.r1), int(a.c2), int(a.r2)}) {
				return nil
			}
		}
	}
	return cs
}

// standsFor are the cells of a name, or of what else isn't written out.
func (k *chartEyes) standsFor(n *formulaNode) (at []calcArea) {
	if k.calc == nil {
		fillFuncs()
		k.calc = &sheetCalc{b: k.b, at: -1, sheets: make([]*calcSheet, len(k.b.sheets)), byName: map[string]int{}, trees: map[string]*formulaNode{}, forms: map[string]*numFormat{},
			orders: map[calcArea]*calcOrder{}, sorted: map[calcArea][]calcVal{}, grids: map[calcArea]*calcArray{}, ctx: k.ctx, data: k.data, until: time.Now().Add(3 * time.Second)}
		for i, sh := range k.b.sheets {
			k.calc.byName[strings.ToLower(sh.Name)] = i
		}
	}
	defer func() {
		if recover() != nil { // (it takes too much, or isn't certain)
			at = nil
		}
	}()
	none := &calcSheet{d: &sheetData{}} // (a chart stands on no sheet)
	e := &calcEval{sheetCalc: k.calc, s: none, array: true, begun: k.calc.seen}
	v := e.value(n)
	if v.kind != vArea || e.lost || e.needs != nil {
		return nil
	}
	at = append([]calcArea{v.a.at}, v.a.more...)
	if slices.ContainsFunc(at, func(a calcArea) bool { return a.s == nil || a.s == none }) {
		return nil
	}
	return at
}

// add adds those of an area. false: they weren't all read, or are too many.
func (k *chartEyes) add(cs *chartCells, d *sheetData, at xlsxRange) bool {
	in := func(h rect) bool { return at.meets(xlsxRange{h[0], h[1], h[2], h[3]}) }
	if d.Cut || slices.ContainsFunc(d.holes, in) || slices.ContainsFunc(d.mayFill, in) {
		return false
	}
	wide := at.c2 - at.c1 + 1
	col, cols := make([]int, wide), 0 // which one each column is of those that are shown
	for _, w := range d.Widths {
		for c := max(w[0], at.c1); w[2] == 0 && c <= min(w[1], at.c2); c++ {
			col[c-at.c1] = -1
			k.left--
		}
	}
	for i := range col {
		if col[i] == 0 {
			col[i] = cols
			cols++
		}
	}
	k.left -= len(d.Widths) + wide
	rows, next := 0, at.r1  // the rows shown so far, and the one that comes now
	others := func(r int) { // those before r that the file doesn't have
		if !d.noRows {
			rows += r - next
		}
	}
	from, _ := slices.BinarySearchFunc(d.rows, int32(at.r1), func(r viewRow, n int32) int { return int(r.r - n) })
	for ; from < len(d.rows) && int(d.rows[from].r) <= at.r2; from++ {
		row := &d.rows[from]
		if k.left -= 1 + int(row.n); k.left < 0 {
			return false
		}
		others(int(row.r))
		for j := range d.cellsOf(row) {
			c := &d.cells[int(row.at)+j]
			n := int(c.c) - at.c1
			if n < 0 || n >= wide || c.v == "" || c.kind == cellNone { // (what isn't known is no point: it has none to show)
				continue
			}
			if len(cs.at) == chartMostKept {
				return false
			}
			x := chartCell{c, cs.count + (int(row.r)-at.r1)*wide + n, -1}
			if row.h != 0 && col[n] >= 0 {
				x.shown = cs.shown + rows*cols + col[n]
			}
			cs.at = append(cs.at, x)
		}
		if next = int(row.r) + 1; row.h != 0 {
			rows++
		}
	}
	others(at.r2 + 1)
	cs.count += wide * (at.r2 - at.r1 + 1)
	cs.shown += rows * cols
	return true
}

// chartPoints are the values of a chart's series, or their names.
type chartPoints struct {
	count  int // of its cells, those that are empty too (-1: none are kept)
	format string
	number bool
	at     map[int]string
	own    map[int]string // the format of a point, where that is another
}

func (c *chartPoints) same(o *chartPoints) bool {
	if c.count != o.count || len(c.at) != len(o.at) {
		return false
	}
	kind := byte(cellText)
	if c.number {
		kind = cellNumber
	}
	for i, v := range c.at {
		w, ok := o.at[i]
		if !ok || !(heldValue{kind, w}).is(&viewCell{kind: kind, v: v}) {
			return false
		}
	}
	return true
}

// xml writes it as the tag name, with tags of the prefix pre in it.
func (c *chartPoints) xml(name, pre string) string {
	var out strings.Builder
	say := func(tag, text string) {
		out.WriteString("<" + pre + tag + ">" + xmlTextMarks.Replace(cleanXMLText(text)) + "</" + pre + tag + ">")
	}
	out.WriteString("<" + name + ">")
	if c.number {
		say("formatCode", c.format)
	}
	fmt.Fprintf(&out, `<%sptCount val="%d"/>`, pre, c.count)
	for _, i := range slices.Sorted(maps.Keys(c.at)) {
		own := ""
		if f := c.own[i]; f != "" && c.number {
			own = ` formatCode="` + xmlAttrMarks.Replace(f) + `"`
		}
		fmt.Fprintf(&out, `<%spt idx="%d"%s>`, pre, i, own)
		say("v", c.at[i])
		out.WriteString("</" + pre + "pt>")
	}
	out.WriteString("</" + name + ">")
	return out.String()
}

// keptPoints reads what a chart keeps.
func keptPoints(b []byte) *chartPoints {
	c := &chartPoints{count: -1, at: map[int]string{}, own: map[int]string{}}
	at := -1
	for s := (&tagScan{b: b}); s.next(); {
		switch {
		case s.is("formatCode"):
			from, to := s.content()
			c.format = xmlPlain(b[from:to])
		case s.is("ptCount"):
			c.count, _ = strconv.Atoi(s.value("val"))
		case s.is("pt"):
			at, _ = strconv.Atoi(s.value("idx"))
			if f := s.value("formatCode"); f != "" {
				c.own[at] = f
			}
		case s.is("v"):
			from, to := s.content()
			c.at[at] = xmlPlain(b[from:to])
		}
	}
	return c
}

// pointsOf is what a chart keeps of these cells, in the format it had. hidden:
// it draws those that are hidden too.
func (b *viewBook) pointsOf(cells *chartCells, hidden, number bool, had *chartPoints) *chartPoints {
	c := &chartPoints{count: cells.count, format: had.format, number: number, at: map[int]string{}, own: had.own}
	if !hidden {
		c.count = cells.shown
	}
	for _, x := range cells.at {
		i := x.i
		if !hidden {
			i = x.shown
		}
		switch {
		case i < 0:
		case !number:
			c.at[i], _ = b.looks.text(*x.c)
		case x.c.kind == cellNumber:
			c.at[i] = x.c.v
			c.format = orStr(c.format, b.looks.code(int(x.c.s)))
		case x.c.kind == cellError:
			c.at[i] = x.c.v
		}
	}
	c.format = orStr(c.format, "General")
	return c
}

// code is a style's number format as Excel writes it.
func (l *sheetLooks) code(s int) string {
	if x := l.f.Styles.CellXfs; x != nil && s >= 0 && s < len(x.Xf) && x.Xf[s].NumFmtID != nil {
		switch id := *x.Xf[s].NumFmtID; id {
		case 14:
			return "m/d/yyyy"
		case 22:
			return "m/d/yyyy h:mm"
		default:
			return orStr(formatCode(id, l.formats), "General")
		}
	}
	return "General"
}
