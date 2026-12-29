// docs_docx_para.go — the blocks of a Word document's text, and what is
// within a paragraph: its runs, fields, links and breaks (docs_docx_view.go).
//
// A paragraph's text is written flat — a run is one <span> or none, never
// one in another — so it can be cut where a page breaks and laid out in
// parts where a tab goes to a stop (docs_docx_tabs.go).
package main

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

func (d *wdView) list(kids []*wdNode, cx *wdCtx, b *strings.Builder) {
	var flat []*wdNode
	wdEach(kids, func(n *wdNode) { flat = append(flat, n) })
	d.blocks(func() *wdNode {
		if len(flat) == 0 {
			return nil
		}
		n := flat[0]
		flat = flat[1:]
		return n
	}, cx, b)
}

// blocks draws paragraphs and tables one below the other.
func (d *wdView) blocks(next func() *wdNode, cx *wdCtx, b *strings.Builder) {
	var before *wdPara // the paragraph above, if it is one
	above := 0.0       // the space it leaves below it
	var held []*wdNode // of paragraphs that run into the next
	n := next()
	for n != nil && !d.full() {
		after := next()
		switch n.name {
		case "p":
			if after != nil && after.name == "p" && wdEndGone(n) {
				held = append(held, wdInline(n)...)
				n = after
				continue
			}
			if len(held) > 0 {
				m := &wdNode{name: "p"}
				if pr := n.kid("pPr"); pr != nil {
					m.kids = append(m.kids, pr)
				}
				m.kids = append(append(m.kids, held...), wdInline(n)...)
				n, held = m, nil
			}
			p := d.look(n, cx)
			var below *wdPara
			if after != nil && after.name == "p" {
				below = d.look(after, cx)
			}
			if space, drawn := d.paragraph(n, p, before, below, above, cx, b); drawn {
				before, above = p, space
			}
		case "tbl":
			d.table(n, cx, b)
			before, above = nil, 0
		case "sectPr":
			if after != nil { // (the last one of the document is drawBody's to end)
				break
			}
		case "altChunk":
			d.put(b, `<p class="end">`, "A document kept inside this one isn't shown.", `</p>`)
		case "m:oMathPara", "m:oMath": // (between paragraphs, as some programs write it)
			d.put(b, `<p>`, d.math(n), `</p>`)
			before = nil
		}
		n = after
	}
}

// wdEndGone: a paragraph's end was deleted or moved with the changes tracked,
// so that it runs into the next one.
func wdEndGone(n *wdNode) bool {
	pr := n.kid("pPr")
	mark := pr.kid("rPr")
	return (mark.kid("del") != nil || mark.kid("moveFrom") != nil) && pr.kid("sectPr") == nil
}

// wdInline is what a paragraph has beside its properties.
func wdInline(n *wdNode) []*wdNode {
	out := []*wdNode{}
	for _, k := range n.kids {
		if k.name != "pPr" {
			out = append(out, k)
		}
	}
	return out
}

// alike: two paragraphs, one below the other, that Word draws one box around.
func (p *wdPara) alike(q *wdPara) bool {
	if q == nil || p.start != q.start || p.end != q.end || p.fill != q.fill {
		return false
	}
	return p.edges == q.edges && (p.fill != "" || p.edges[wdTop].seen() || p.edges[wdBottom].seen() || p.edges[wdStart].seen() || p.edges[wdEnd].seen())
}

// paragraph draws one, and tells the space it leaves below it; false: there
// was nothing of it to draw.
func (d *wdView) paragraph(n *wdNode, p, before, below *wdPara, above float64, cx *wdCtx, b *strings.Builder) (float64, bool) {
	section := n.get("pPr", "sectPr")
	if p.newPage && cx.body && b.Len() > 0 {
		d.newSheet()
		before, above = nil, 0
	}
	w := &wdLine{d: d, p: p, cx: cx, ground: p.base.ground()}
	w.parts = []*wdPart{{}}
	w.tab(wdTab{}) // the first stretch
	if p.num != "" {
		if s, l := d.number(p); l != nil && !p.mark.hidden {
			w.marker(s, l)
		}
	}
	w.inline(wdInline(n), "")
	w.shut()
	if !w.shown && (p.mark.hidden || section != nil) {
		if section != nil && cx.body {
			d.endSection()
			cx.wide = d.page.wide()
		}
		return above, false
	}
	if w.shown || p.edges[wdTop].seen() || p.edges[wdBottom].seen() {
		d.marks++
	}
	top, bottom := p.before, p.after
	if p.beforeAuto {
		top = max(18.7-above, 0)
	}
	if p.afterAuto {
		bottom = 18.7
	}
	if p.tight && before != nil && before.style == p.style {
		top = 0
	}
	if p.tight && below != nil && below.style == p.style {
		bottom = 0
	}
	same := [2]bool{p.alike(before), p.alike(below)}
	tag := "p"
	if p.level > 0 && w.shown {
		tag = "h" + strconv.Itoa(min(p.level, 6))
	}
	if w.block {
		tag = "div"
	}
	b.WriteString(w.before.String())
	for i, part := range w.parts {
		last := i == len(w.parts)-1
		inside := w.layout(part)
		if i > 0 && last && inside == "" { // a break at the very end: the next paragraph begins there
			break
		}
		if inside == "" && len(w.parts) == 1 {
			inside = "<br>"
			d.used += 4
		}
		if inside != "" || i == 0 && !last && w.boxes.Len() > 0 {
			css := d.paraCSS(p, cx, wdIf(i == 0, top), wdIf(last, bottom), above, [2]bool{same[0] && i == 0, same[1] && last})
			if p.drop > 0 {
				css += "float:left;margin:0 6px 0 0;line-height:.85;"
			}
			if i > 0 && w.parts[i-1].broke == "column" {
				css += "break-before:column;"
			}
			class := d.class(css)
			if w.block {
				class = "p " + class
			}
			if w.rel {
				class += " rel"
			}
			d.put(b, `<`, tag, ` class="`, class, `"`)
			if p.rtl {
				d.put(b, ` dir="rtl"`)
			}
			b.WriteString(">")
			if i == 0 {
				b.WriteString(w.boxes.String())
			}
			b.WriteString(inside)
			d.put(b, "</", tag, ">\n")
		}
		if part.broke == "page" && cx.body {
			d.newSheet()
			above = 0
		}
	}
	size := p.base.size * 2 / 3 * 1.17
	d.y += top + bottom + size*float64(1+int(w.wide/max(cx.wide-p.start-p.end, 40)))
	if section != nil && cx.body {
		d.endSection()
		cx.wide = d.page.wide()
	}
	return bottom, true
}

func wdIf(on bool, v float64) float64 {
	if on {
		return v
	}
	return 0
}

// --- within a paragraph ----------------------------------------------------

// wdLine writes what is within one paragraph.
type wdLine struct {
	d      *wdView
	p      *wdPara
	cx     *wdCtx
	ground wdRun // the look the paragraph itself has
	parts  []*wdPart
	open   string          // the start tag of the span being written
	before strings.Builder // what is drawn outside of it, on the sheet
	boxes  strings.Builder // what the text runs around
	wide   float64         // about how wide its text is
	shown  bool            // there is something to see
	block  bool            // a box is in it: it can't be a <p>
	rel    bool            // something in it is placed from its corner
}

// wdPart is a paragraph up to a page break; a line of it, up to a break of
// that; a stretch of one, up to a tab.
type wdPart struct {
	lines [][]*wdStretch
	broke string // what ended it: page, column
}

type wdStretch struct {
	b    strings.Builder
	tab  wdTab   // the tab before it (kind "": the line's beginning)
	wide float64 // about how wide its text is
}

func (w *wdLine) now() *wdStretch {
	part := w.parts[len(w.parts)-1]
	line := part.lines[len(part.lines)-1]
	return line[len(line)-1]
}

// tab begins a stretch; with a zero one, a line.
func (w *wdLine) tab(t wdTab) {
	w.shut()
	part := w.parts[len(w.parts)-1]
	if t.kind == "" {
		part.lines = append(part.lines, nil)
	}
	at := len(part.lines) - 1
	if len(part.lines[at]) > 200 {
		return // (nobody's line: a place for each of them would take ever longer to find)
	}
	part.lines[at] = append(part.lines[at], &wdStretch{tab: t})
}

// breaks ends the page or the column within the paragraph.
func (w *wdLine) breaks(kind string) {
	w.shut()
	w.parts[len(w.parts)-1].broke = kind
	w.parts = append(w.parts, &wdPart{})
	w.tab(wdTab{})
}

func (w *wdLine) shut() {
	if w.open != "" {
		w.open = ""
		w.d.put(&w.now().b, "</span>")
	}
}

// style opens the span for text of look r, unless it is open.
func (w *wdLine) style(r wdRun, link string) *strings.Builder {
	class := w.d.class(w.d.runCSS(r, w.ground, w.cx.dark || wdDark(w.p.fill)))
	tag := ""
	if link != "" {
		tag = `<span class="lk ` + class + `" title="` + link + `">`
	} else if class != "" {
		tag = `<span class="` + class + `">`
	}
	if tag != w.open {
		w.shut()
		w.d.put(&w.now().b, tag)
		w.open = tag
	}
	return &w.now().b
}

func (w *wdLine) write(s string, r wdRun, link string) {
	if s == "" {
		return
	}
	s = wdSigns(s[:min(len(s), max(drawnMaxHTML-w.d.used, 0)+utf8.UTFMax)], r.font) // (no more of it than the page has room for)
	w.d.text(w.style(r, link), s)
	w.shown = w.shown || strings.TrimSpace(s) != ""
	each := r.used().size * 2 / 3 * 0.5
	if r.caps || r.bold {
		each *= 1.15
	}
	n := float64(runeLen(s)) * each
	w.now().wide += n
	w.wide += n
}

// raw writes markup that is made already.
func (w *wdLine) raw(s string, wide float64) {
	w.shut()
	w.now().b.WriteString(s)
	w.now().wide += wide
	w.shown = true
}

// marker writes the number or bullet of a list's item, in the room the
// item's text hangs over.
func (w *wdLine) marker(s string, l *wdLevel) {
	r := w.p.mark
	r.under, r.strike, r.vert = "", false, ""
	w.d.runProps(&r, l.r)
	if l.form == "bullet" {
		r.font = "Arial" // (wdSigns made it a character of any font)
	}
	css := w.d.runCSS(r, w.ground, w.cx.dark || wdDark(w.p.fill))
	if css != "" {
		css += ";"
	}
	hang := -w.p.first
	switch {
	case l.suff == "nothing":
	case l.suff == "space" || hang <= 0 && s != "":
		s += " "
		if l.suff == "tab" {
			css += "padding-inline-end:.4em;"
		}
	case hang > 0:
		css += "min-width:" + w.d.fluid(hang) + ";padding-inline-end:.3em;"
	}
	if s == "" && hang <= 0 {
		return
	}
	b := &w.now().b
	w.d.put(b, `<span class="m `, w.d.class(css), `">`)
	w.d.text(b, s)
	w.d.put(b, `</span>`)
	w.now().wide += max(hang, 6*float64(runeLen(s)))
	w.shown = w.shown || strings.TrimSpace(s) != ""
}

// wdField is a field the reader is in.
type wdField struct {
	code   strings.Builder
	result bool // its result has begun
	link   string
	box    string // of a form: a check box, as it is
}

func (w *wdLine) inline(kids []*wdNode, link string) {
	wdEach(kids, func(k *wdNode) {
		if w.d.full() {
			return
		}
		switch k.name {
		case "r":
			w.run(k, link)
		case "hyperlink":
			to := link
			if r, ok := w.d.rels[k.attr("r:id")]; ok && r.External {
				to = w.d.address(r.Target)
			}
			w.inline(k.kids, to)
		case "fldSimple":
			to := link
			if l := wdLinkField(k.attr("instr")); l != "" {
				to = w.d.address(l)
			}
			w.inline(k.kids, to)
		case "m:oMath", "m:oMathPara":
			w.raw(w.d.math(k), 60)
		}
	})
}

// address is a link's, for a title ("" none to show).
func (d *wdView) address(s string) string {
	if !safeLink(s) {
		return ""
	}
	return d.attrText(s)
}

var wdLinkCode = regexp.MustCompile(`(?i)^\s*HYPERLINK\s+"([^"]+)"`)

func wdLinkField(code string) string {
	if m := wdLinkCode.FindStringSubmatch(code); m != nil {
		return m[1]
	}
	return ""
}

func (w *wdLine) run(n *wdNode, link string) {
	d := w.d
	r := w.p.base
	pr := n.kid("rPr")
	if s := pr.kid("rStyle").val(); s != "" {
		d.styled(&r, s)
	}
	d.runProps(&r, pr)
	wdEach(n.kids, func(k *wdNode) {
		switch k.name { // what tells where a field is, seen or not
		case "fldChar":
			w.fieldMark(k, r)
			return
		case "instrText":
			if i := len(d.fields) - 1; i >= 0 && !d.fields[i].result && d.fields[i].code.Len() < 4000 {
				d.fields[i].code.WriteString(wdCut(k.text, 4000))
			}
			return
		case "lastRenderedPageBreak":
			d.broken = true
			return
		}
		if r.hidden {
			return
		}
		to := link
		for i := range d.fields {
			if !d.fields[i].result {
				return // the field's code, not what it says
			}
			to = orStr(d.fields[i].link, to)
		}
		w.piece(k, r, to)
	})
}

// fieldMark: a field begins, its result does, or it ends.
func (w *wdLine) fieldMark(k *wdNode, r wdRun) {
	d := w.d
	i := len(d.fields) - 1
	switch k.attr("fldCharType") {
	case "begin":
		f := wdField{}
		if c := k.get("ffData", "checkBox"); c != nil {
			f.box = "☐"
			if on := c.kid("checked"); on.on() || on == nil && c.kid("default").on() {
				f.box = "☒"
			}
		}
		if len(d.fields) < 100 {
			d.fields = append(d.fields, f)
		}
	case "separate":
		if i >= 0 {
			d.fields[i].result = true
			if l := wdLinkField(d.fields[i].code.String()); l != "" {
				d.fields[i].link = d.address(l)
			}
		}
	case "end":
		if i >= 0 {
			box := d.fields[i].box
			d.fields = d.fields[:i]
			if box != "" && !r.hidden {
				w.write(box, r, "")
			}
		}
	}
}

// piece writes one thing a run has.
func (w *wdLine) piece(k *wdNode, r wdRun, link string) {
	d := w.d
	switch k.name {
	case "t":
		s := k.text
		if k.attr("space") != "preserve" {
			s = strings.Trim(s, " \t\r\n")
		}
		if strings.ContainsAny(s, "\r\n") {
			s = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(s)
		}
		for {
			before, after, tab := strings.Cut(s, "\t")
			w.write(before, r, link)
			if !tab || w.d.full() {
				break
			}
			w.tabTo(r)
			s = after
		}
	case "tab":
		w.tabTo(r)
	case "ptab":
		t := wdTab{kind: k.attr("alignment"), leader: k.attr("leader")}
		switch t.pos = w.cx.wide - w.p.start; t.kind {
		case "right":
		case "center":
			t.pos /= 2
		default:
			t.kind, t.pos = "left", 0
		}
		w.tab(t)
	case "br":
		switch k.attr("type") {
		case "page":
			w.breaks("page")
		case "column":
			w.breaks("column")
		default:
			w.tab(wdTab{})
		}
	case "cr":
		w.tab(wdTab{})
	case "noBreakHyphen":
		w.write("\u2011", r, link)
	case "softHyphen":
		w.write("\u00AD", r, link)
	case "sym":
		if c, err := strconv.ParseUint(k.attr("char"), 16, 32); err == nil && c > 0 && c < 0x10000 {
			s := wdSigns(string(rune(c)), orStr(k.attr("font"), "symbol"))
			r.font = w.p.base.font
			w.write(s, r, link)
		}
	case "footnoteReference", "endnoteReference":
		if kind := strings.TrimSuffix(k.name, "noteReference"); k.attr("customMarkFollows") == "" {
			r.vert = "superscript"
			w.write(d.note(kind, k.attr("id")), r, "")
		} else {
			d.note(kind, k.attr("id"))
		}
	case "footnoteRef", "endnoteRef":
		r.vert = "superscript"
		w.write(d.notes.label, r, "")
	case "drawing":
		w.drawing(k)
	case "pict", "object":
		w.vml(k)
	case "ruby":
		base, over := k.kid("rubyBase").words("t", 200), k.kid("rt").words("t", 200)
		b := w.style(r, link)
		d.put(b, "<ruby>")
		d.text(b, base)
		d.put(b, "<rt>")
		d.text(b, over)
		d.put(b, "</rt></ruby>")
		w.shown = true
	}
}
