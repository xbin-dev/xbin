// docs_docx_tabs.go — the tabs of a Word document's paragraphs
// (docs_docx_para.go). CSS has no tab stops, so a line with some is laid out
// in stretches: what begins at a stop on the left stands after a box of the
// room up to it; a line with something in the middle or at the right — a
// header, a line of a table of contents — is a row whose rest gives way.
// Which stop a tab goes to depends on how far the text before it came, which
// is guessed from its length: nothing here measures fonts.
package main

import (
	"math"
	"strings"
)

// tabTo goes on at the next tab stop: the paragraph's next one, by about how
// far its text has come, or the next of those every half inch.
func (w *wdLine) tabTo(r wdRun) {
	part := w.parts[len(w.parts)-1]
	line := part.lines[len(part.lines)-1]
	x := 0.0
	if len(part.lines) == 1 && len(w.parts) == 1 {
		x = w.p.first
	}
	for i, s := range line {
		switch s.tab.kind {
		case "center":
			x = s.tab.pos + s.wide/2
			continue
		case "right":
			x = max(x, s.tab.pos)
			continue
		case "left":
			x = max(x, s.tab.pos)
		}
		if x += s.wide; i == len(line)-1 && x > w.room() { // it went on on another line
			x = math.Mod(x, w.room())
		}
	}
	t, set := w.stop(x)
	if set {
		if t.leader == "" && r.under != "" { // a line to write on, made of an underlined tab
			t.leader = "underscore"
		}
		w.tab(t)
		return
	}
	room := t.pos - x
	if r.under == "" {
		w.d.put(w.style(r, ""), "\t")
	} else { // (browsers draw no line under a tab: one of about its length)
		w.shut()
		w.d.put(&w.now().b, `<span class="ul `, w.d.class("width:"+wdPx(room)+"px"), `"></span>`)
		w.shown = true
	}
	w.now().wide += room
}

// stop is the tab stop that comes after x (both from where the paragraph's
// lines begin): one that was set, or of those at every so many inches.
func (w *wdLine) stop(x float64) (t wdTab, set bool) {
	for _, t := range w.p.tabs {
		if t.pos -= w.p.start; t.pos > x+1 && (x >= 0 || t.pos <= 0) {
			return t, true
		}
	}
	if x < 0 { // what hangs out has a stop where the lines begin
		return wdTab{kind: "left"}, true
	}
	every := w.d.every
	return wdTab{pos: (math.Floor((x+w.p.start)/every)+1)*every - w.p.start}, false
}

// layout is the HTML of one part: its lines, and in those with tab stops the
// stretches between them at their places.
func (w *wdLine) layout(part *wdPart) string {
	var out strings.Builder
	for i, line := range part.lines {
		flex := false
		for _, s := range line {
			flex = flex || s.tab.kind == "right" || s.tab.kind == "center"
		}
		begin := 0.0
		if i == 0 && part == w.parts[0] {
			begin = w.p.first
		}
		switch {
		case flex:
			w.d.put(&out, `<span class="ln `, w.d.class(w.indent(begin)), `">`)
			w.spread(line, begin, &out)
			w.d.put(&out, "</span>")
			continue // (the next line is below it without a break)
		case i > 0 && i == len(part.lines)-1 && len(line) == 1 && line[0].b.Len() == 0: // a break at the end: an empty line
			w.d.put(&out, "<br>")
		case len(line) == 1:
			out.WriteString(line[0].b.String())
		default:
			w.places(line, begin, &out)
		}
		if i < len(part.lines)-1 {
			w.d.put(&out, "<br>")
		}
	}
	return out.String()
}

func (w *wdLine) indent(px float64) string {
	if px == 0 {
		return ""
	}
	return "margin-inline-start:" + w.d.fluid(px)
}

// places writes stretches that begin at stops on the left: each but the last
// takes the room up to the next one's.
func (w *wdLine) places(line []*wdStretch, begin float64, out *strings.Builder) {
	from := begin
	for i, s := range line {
		if i == len(line)-1 {
			out.WriteString(s.b.String())
			break
		}
		next := line[i+1].tab
		lead := wdLeader(next.leader)
		css := "min-width:" + w.d.fluid(max(next.pos-from, 4))
		if lead != "" {
			css += ";display:inline-flex;align-items:flex-end"
		}
		w.d.put(out, `<span class="t `, w.d.class(css), `">`)
		if lead != "" {
			w.d.put(out, `<span>`)
		}
		out.WriteString(s.b.String())
		if lead != "" {
			w.d.put(out, `</span><span class="ld `, w.d.class(lead), `"></span>`)
		}
		w.d.put(out, `</span>`)
		from = max(next.pos, from)
	}
}

// spread writes a line with a stretch in the middle or at the right: a
// header's three parts, a line of a table of contents.
func (w *wdLine) spread(line []*wdStretch, begin float64, out *strings.Builder) {
	first := 0
	for first < len(line) && line[first].tab.kind != "right" && line[first].tab.kind != "center" {
		first++
	}
	middle := false
	for _, s := range line[first:] {
		middle = middle || s.tab.kind == "center"
	}
	side := ""
	if middle { // the parts beside the middle take the same room
		side = "flex:1 1 0"
	}
	w.d.put(out, `<span class="`, w.d.class(side), `">`)
	w.places(line[:first], begin, out)
	w.d.put(out, `</span>`)
	ends := false
	for _, s := range line[first:] {
		if lead := wdLeader(s.tab.leader); lead != "" || !middle {
			w.d.put(out, `<span class="ld `, w.d.class(orStr(lead, "margin:0")), `"></span>`)
		}
		css := "flex:none;max-width:75%"
		if s.tab.kind == "right" && middle {
			css, ends = "flex:1 1 0;text-align:end", true
		} else if s.tab.kind == "center" {
			css = "text-align:center"
		}
		w.d.put(out, `<span class="`, w.d.class(css), `">`)
		out.WriteString(s.b.String())
		w.d.put(out, `</span>`)
	}
	if middle && !ends {
		w.d.put(out, `<span class="`, w.d.class(side), `"></span>`)
	}
}

func wdLeader(s string) string {
	switch s {
	case "dot", "middleDot":
		return "border-bottom:1px dotted"
	case "hyphen":
		return "border-bottom:1px dashed"
	case "underscore", "heavy":
		return "border-bottom:1px solid"
	}
	return ""
}
