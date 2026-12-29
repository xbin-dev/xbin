// docs_docx_table.go — a Word document's tables (docs_docx_view.go): their
// columns, merged cells, and each cell's ground, edges and margins as the
// table's style (and what that says for a first row, a last column, every
// other row), the table and the cell itself decide.
//
// A table keeps its proportions down to a width where its columns can still
// be read, then it is scrolled in a box of its own.
package main

import (
	"strconv"
	"strings"
)

const wdMaxCols = 200

// wdTable is a table's look, as far as it isn't one cell's.
type wdTable struct {
	edges  [6]wdEdge // top, start, bottom, end, between rows, between columns
	pads   [4]float64
	fill   string
	jc     string
	indent float64
	layers []wdLayer
	parts  map[string][]*wdNode // by what they are for: the styles' own words, the last over the first
	bands  [2]int               // rows, columns in one band
	show   map[string]bool      // of those, which this table wants
}

type wdCell struct {
	n        *wdNode
	last     *wdNode // of a merged one the lowest: its lower edge counts
	at, span int
	row, to  int // the first and the last row
}

// tableLook reads w:tblPr of the table's styles, and of the table.
func (d *wdView) tableLook(pr *wdNode) *wdTable {
	t := &wdTable{pads: [4]float64{0, 7.2, 0, 7.2}, parts: map[string][]*wdNode{}, bands: [2]int{1, 1}, show: map[string]bool{}}
	props := func(n *wdNode) {
		for _, k := range n.all() {
			switch k.name {
			case "tblBorders":
				wdEdges(&t.edges, k)
			case "tblCellMar":
				wdPads(&t.pads, k)
			case "shd":
				t.fill = d.shade(k)
			case "jc":
				t.jc = k.val()
			case "tblInd":
				t.indent, _ = wdTwips(k.attr("w"))
			case "tblStyleRowBandSize":
				t.bands[0] = wdInt(k.val(), 1, 1, 100)
			case "tblStyleColBandSize":
				t.bands[1] = wdInt(k.val(), 1, 1, 100)
			}
		}
	}
	for _, s := range d.chain(pr.kid("tblStyle").val(), "table") {
		props(s.tbl)
		if s.cell != nil {
			t.parts["wholeTable"] = append(t.parts["wholeTable"], &wdNode{kids: []*wdNode{s.cell}})
		}
		t.layers = append(t.layers, wdLayer{p: s.p, r: s.r})
		for k, n := range s.parts {
			t.parts[k] = append(t.parts[k], n)
		}
	}
	props(pr)
	look := pr.kid("tblLook")
	bits, err := strconv.ParseUint(look.val(), 16, 16)
	if err != nil {
		bits = 0x04A0
	}
	for i, k := range [...]string{"firstRow", "lastRow", "firstColumn", "lastColumn", "noHBand", "noVBand"} {
		t.show[k] = bits&(0x20<<i) != 0
		if v := look.attr(k); v != "" {
			t.show[k] = xmlTrue(v)
		}
	}
	return t
}

func wdEdges(to *[6]wdEdge, n *wdNode) {
	for _, k := range n.all() {
		if i, ok := map[string]int{"top": 0, "left": 1, "start": 1, "bottom": 2, "right": 3, "end": 3, "insideH": 4, "insideV": 5}[k.name]; ok {
			to[i] = wdEdgeOf(k)
		}
	}
}

func wdPads(to *[4]float64, n *wdNode) {
	for _, k := range n.all() {
		if i, ok := map[string]int{"top": 0, "left": 1, "start": 1, "bottom": 2, "right": 3, "end": 3}[k.name]; ok && k.attr("type") != "nil" {
			if px, ok := wdTwips(k.attr("w")); ok {
				to[i] = min(max(px, 0), 200)
			}
		}
	}
}

// regions are the parts of a style that a cell is in, the strongest last.
func (t *wdTable) regions(c *wdCell, rows, cols int) []string {
	if len(t.parts) == 0 {
		return nil
	}
	out := []string{"wholeTable"}
	top, start := t.show["firstRow"] && c.row == 0, t.show["firstColumn"] && c.at == 0
	bottom, end := t.show["lastRow"] && c.to == rows-1 && rows > 1, t.show["lastColumn"] && c.at+c.span >= cols
	band := func(i, size int, head bool) string {
		if head {
			i--
		}
		return strconv.Itoa(1 + max(i, 0)/size%2)
	}
	if !t.show["noVBand"] && !start && !end {
		out = append(out, "band"+band(c.at, t.bands[1], t.show["firstColumn"])+"Vert")
	}
	if !t.show["noHBand"] && !top && !bottom {
		out = append(out, "band"+band(c.row, t.bands[0], t.show["firstRow"])+"Horz")
	}
	for _, r := range [...]struct {
		on   bool
		name string
	}{{top, "firstRow"}, {bottom, "lastRow"}, {start, "firstCol"}, {end, "lastCol"},
		{top && start, "nwCell"}, {top && end, "neCell"}, {bottom && start, "swCell"}, {bottom && end, "seCell"}} {
		if r.on {
			out = append(out, r.name)
		}
	}
	return out
}

// cellLook is one cell's rule, and where its text stands.
func (d *wdView) cellLook(t *wdTable, c *wdCell, rows, cols int, cx *wdCtx) (css string, in *wdCtx, turn string) {
	top, bottom, start, end := c.row == 0, c.to == rows-1, c.at == 0, c.at+c.span >= cols
	pick := func(on bool, a, b wdEdge) wdEdge {
		if on {
			return a
		}
		return b
	}
	e := [4]wdEdge{pick(top, t.edges[0], t.edges[4]), pick(start, t.edges[1], t.edges[5]), pick(bottom, t.edges[2], t.edges[4]), pick(end, t.edges[3], t.edges[5])}
	fill, pads, place := t.fill, t.pads, ""
	in = &wdCtx{layers: t.layers, dark: cx.dark, inBox: true}
	props := func(pr *wdNode) {
		for _, k := range pr.all() {
			switch k.name {
			case "shd":
				if f := d.shade(k); f != "" || k.attr("fill") == "auto" {
					fill = f
				}
			case "vAlign":
				place = map[string]string{"center": "middle", "both": "middle", "bottom": "bottom"}[k.val()]
			case "tcMar":
				wdPads(&pads, k)
			case "textDirection":
				turn = k.val()
			}
		}
	}
	for _, name := range t.regions(c, rows, cols) {
		for _, n := range t.parts[name] {
			pr := n.kid("tcPr")
			var b [6]wdEdge
			wdEdges(&b, pr.kid("tcBorders"))
			row, col := strings.HasSuffix(name, "Row") || strings.HasSuffix(name, "Horz"), strings.HasSuffix(name, "Col") || strings.HasSuffix(name, "Vert")
			if name == "wholeTable" {
				row, col = true, true
			}
			// what is within the part, and what is around it
			for i, v := range [4]wdEdge{pick(!col || top, b[0], b[4]), pick(!row || start, b[1], b[5]), pick(!col || bottom, b[2], b[4]), pick(!row || end, b[3], b[5])} {
				if v.style != "" {
					e[i] = v
				}
			}
			props(pr)
			if p, r := n.kid("pPr"), n.kid("rPr"); p != nil || r != nil {
				in.layers = append(in.layers[:len(in.layers):len(in.layers)], wdLayer{p: p, r: r})
			}
		}
	}
	pr := c.n.kid("tcPr")
	props(pr)
	var own, low [6]wdEdge
	wdEdges(&own, pr.kid("tcBorders"))
	if c.last != nil {
		wdEdges(&low, c.last.get("tcPr", "tcBorders"))
		if low[2].style != "" {
			own[2] = low[2]
		}
	}
	for i := range e {
		if own[i].style != "" {
			e[i] = own[i]
		}
	}
	var b strings.Builder
	for i, side := range [...]string{"top", "inline-start", "bottom", "inline-end"} {
		if e[i].seen() {
			b.WriteString("border-" + side + ":" + e[i].css() + ";")
		}
	}
	b.WriteString("padding:" + wdPx(pads[0]) + "px " + wdPx(pads[3]) + "px " + wdPx(pads[2]) + "px " + wdPx(pads[1]) + "px;vertical-align:" + orStr(place, "top"))
	if fill != "" {
		b.WriteString(";background:" + fill)
		in.dark = wdDark(fill)
	}
	in.wide = -pads[1] - pads[3]
	return b.String(), in, turn
}

// wdWidth is a width of a table or a cell in pixels, of which a part of what
// is around it (0: it doesn't say).
func wdWidth(n *wdNode, around float64) float64 {
	v, part := strings.CutSuffix(n.attr("w"), "%")
	if part || n.attr("type") == "pct" {
		f, _ := wdNum(v, 10_000)
		if !part {
			f /= 50 // (fiftieths of a percent)
		}
		return max(f, 0) / 100 * around
	}
	px, _ := wdTwips(v)
	return max(px, 0)
}

// table draws one.
func (d *wdView) table(n *wdNode, cx *wdCtx, b *strings.Builder) {
	pr := n.kid("tblPr")
	t := d.tableLook(pr)
	var cols []float64
	for _, k := range n.kid("tblGrid").all() {
		if k.name == "gridCol" && len(cols) < wdMaxCols {
			px, _ := wdTwips(k.attr("w"))
			cols = append(cols, max(px, 0))
		}
	}
	// the cells of each row, a merged one in the first of its rows
	var asked []float64
	var rows [][]*wdCell
	var heads []*wdNode
	over := map[int]*wdCell{} // the last cell of each column that others are merged into
	wdEach(n.kids, func(tr *wdNode) {
		rp := tr.kid("trPr")
		if tr.name != "tr" || rp.kid("del") != nil || rp.kid("hidden").on() {
			return
		}
		row, at := []*wdCell{}, wdInt(rp.kid("gridBefore").val(), 0, 0, wdMaxCols)
		if at > 0 {
			row = append(row, &wdCell{span: at, row: len(rows), to: len(rows)})
		}
		wdEach(tr.kids, func(tc *wdNode) {
			if tc.name != "tc" || at >= wdMaxCols {
				return
			}
			cp := tc.kid("tcPr")
			c := &wdCell{n: tc, at: at, span: wdInt(cp.kid("gridSpan").val(), 1, 1, wdMaxCols-at), row: len(rows), to: len(rows)}
			if m := cp.kid("hMerge"); m != nil && m.val() != "restart" && len(row) > 0 && row[len(row)-1].n != nil {
				row[len(row)-1].span += c.span
				at += c.span
				return
			}
			if px := wdWidth(cp.kid("tcW"), cx.wide); px > 0 { // what the cells ask for, for a table whose grid doesn't say
				for len(asked) < c.at+c.span {
					asked = append(asked, 0)
				}
				for i := range c.span {
					if asked[c.at+i] == 0 || c.span == 1 && c.row == 0 {
						asked[c.at+i] = px / float64(c.span)
					}
				}
			}
			at += c.span
			if m := cp.kid("vMerge"); m != nil && m.val() != "restart" {
				if o := over[c.at]; o != nil && o.to == len(rows)-1 {
					o.to, o.last = len(rows), tc
					return
				}
			} else if m != nil {
				over[c.at] = c
			}
			row = append(row, c)
		})
		rows, heads = append(rows, row), append(heads, rp)
	})
	many, sum := 0, 0.0
	for _, r := range rows {
		if len(r) > 0 {
			many = max(many, r[len(r)-1].at+r[len(r)-1].span)
		}
	}
	if len(rows) == 0 || many == 0 {
		return
	}
	for len(cols) < many {
		cols = append(cols, 0)
	}
	for _, c := range cols {
		sum += c
	}
	all, want := len(asked) >= len(cols), 0.0
	for _, c := range asked {
		all, want = all && c > 0, want+c
	}
	if sum < want*0.4 && all { // (some programs write a grid of columns a hair wide)
		cols, sum = asked[:len(cols)], want
	} else if sum < 24*float64(len(cols)) && sum < cx.wide/2 {
		clear(cols)
		sum = 0
	}
	d.marks++
	// around it is a box as wide as it was, which is scrolled where the frame leaves too little room
	around, css, wide, room := "", "max-width:100%", cx.wide, "100%"
	if t.indent > 0 && t.indent < cx.wide/2 && t.jc != "center" && t.jc != "right" && t.jc != "end" {
		in := d.fluid(t.indent)
		around, room = ";margin-inline-start:"+in, "100% - "+in
	}
	w := pr.kid("tblW")
	switch px, part := wdWidth(w, cx.wide), w.attr("type") == "pct" || strings.HasSuffix(w.attr("w"), "%"); {
	case part && px > 0:
		wide = min(px, cx.wide)
		around, css = "width:"+wdPx(wide/cx.wide*100)+"%"+around, "width:100%"
	default:
		if sum == 0 {
			sum = px
		}
		if sum > 0 {
			wide = min(sum, cx.wide)
			around, css = "width:min("+wdPx(sum)+"px,"+room+")"+around, "width:max(100%,"+wdPx(min(sum, 52*float64(len(cols))))+"px)"
		} else {
			around = "width:fit-content" + around
		}
	}
	if pr.kid("tblLayout").attr("type") == "fixed" && sum > 0 {
		css += ";table-layout:fixed"
	}
	switch t.jc {
	case "center":
		around += ";margin:0 auto"
	case "right", "end":
		around += ";margin-inline-start:auto"
	}
	d.put(b, `<div class="tw `, d.class(around), `"><table class="`, d.class(css), `"`)
	if pr.kid("bidiVisual").on() {
		d.put(b, ` dir="rtl"`)
	}
	d.put(b, `>`)
	total := 0.0
	for _, c := range cols {
		total += c
	}
	if total > 0 {
		d.put(b, `<colgroup>`)
		for _, c := range cols {
			d.put(b, `<col style="width:`, wdPx(c/total*100), `%">`)
		}
		d.put(b, `</colgroup>`)
	}
	y := d.y
	for i, r := range rows {
		if d.full() {
			break
		}
		d.put(b, `<tr`)
		if px, ok := wdTwips(heads[i].kid("trHeight").val()); ok && px > 4 {
			d.put(b, ` class="`, d.class("height:"+wdPx(px)+"px"), `"`)
		}
		d.put(b, `>`)
		for _, c := range r {
			if d.full() {
				break
			}
			d.put(b, `<td`)
			if c.span > 1 {
				d.put(b, ` colspan="`, strconv.Itoa(c.span), `"`)
			}
			if c.to > c.row {
				d.put(b, ` rowspan="`, strconv.Itoa(c.to-c.row+1), `"`)
			}
			if c.n == nil { // the room before a row that begins further in
				d.put(b, `></td>`)
				continue
			}
			css, in, turn := d.cellLook(t, c, len(rows), len(cols), cx)
			room := wide / float64(len(cols)) * float64(c.span)
			if total > 0 {
				room = 0
				for _, w := range cols[c.at:min(c.at+c.span, len(cols))] {
					room += w * wide / total
				}
			}
			in.wide = max(room+in.wide, 24)
			d.put(b, ` class="`, d.class(css), `">`)
			switch {
			case strings.HasPrefix(turn, "btLr"):
				d.put(b, `<div style="writing-mode:vertical-rl;transform:rotate(180deg)">`)
			case strings.HasPrefix(turn, "tb") && turn != "tb":
				d.put(b, `<div style="writing-mode:vertical-rl">`)
			default:
				turn = ""
			}
			d.list(c.n.kids, in, b)
			if turn != "" {
				d.put(b, `</div>`)
			}
			d.put(b, `</td>`)
		}
		d.put(b, "</tr>\n")
	}
	d.put(b, "</table></div>\n")
	d.y = y + 22*float64(len(rows))
}
