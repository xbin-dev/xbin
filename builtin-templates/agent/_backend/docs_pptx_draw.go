// docs_pptx_draw.go — the shapes of a slide, put where they stand (D442):
// groups laid out so that every shape is placed on the slide itself,
// placeholders with what their layout and master say, pictures, tables,
// charts, SmartArt.
package main

import (
	"fmt"
	"html"
	"math"
	"strings"
)

// filled is a box with a fill, as large as what it stands in.
func (s *pvSlide) filled(p pvPaint, share float64, css, label string) string {
	class := "g"
	switch p.kind {
	case 's':
		css = "background:" + p.c.css() + ";" + css
	case 'g':
		css = "background:" + p.cssGradient() + ";" + css
	case 'p':
		pic, style := s.d.blip(p, share)
		if pic.class == "" {
			if label == "" {
				return ""
			}
			return `<div class="g x">` + html.EscapeString(pic.why) + `</div>`
		}
		class += " " + pic.class
		css = style + ";" + css
	default:
		return ""
	}
	if label != "" {
		label = ` role="img" aria-label="` + html.EscapeString(label) + `"`
	}
	return `<div class="` + class + `"` + label + ` style="` + strings.Trim(css, ";") + `"></div>`
}

// pvPlaced is where the shapes of a group come to stand: a point of the
// group goes to a*x + c*y + e, b*x + d*y + f; and how far a shape in it is turned,
// mirrored and stretched.
type pvPlaced struct {
	a, b, c, d, e, f float64
	turn             float64
	fh, fv           bool
	sx, sy           float64
}

// pvBox is a shape's place on the slide, before it is turned around its
// middle. In EMU.
type pvBox struct {
	x, y, w, h, turn float64
	fh, fv           bool
}

func (g pvPlaced) box(x *pvNode) (pvBox, bool) {
	off, ext := x.k("off"), x.k("ext")
	if off == nil || ext == nil {
		return pvBox{}, false
	}
	const far = 1e9 // (a slide is at most 5e7 wide)
	in := func(v float64) float64 { return min(max(v, -far), far) }
	b := pvBox{x: in(off.f("x", 0)), y: in(off.f("y", 0)), w: in(max(ext.f("cx", 0), 0)), h: in(max(ext.f("cy", 0), 0)),
		turn: math.Mod(x.f("rot", 0)/6e4, 360), fh: xmlTrue(x.a("flipH")), fv: xmlTrue(x.a("flipV"))}
	cx, cy := b.x+b.w/2, b.y+b.h/2
	cx, cy = g.a*cx+g.c*cy+g.e, g.b*cx+g.d*cy+g.f
	sx, sy := g.sx, g.sy
	if q := math.Mod(math.Abs(b.turn)+45, 180); q >= 90 { // it lies on its side in the group
		sx, sy = sy, sx
	}
	b.w, b.h = in(b.w*sx), in(b.h*sy)
	b.x, b.y = in(cx-b.w/2), in(cy-b.h/2)
	if g.fh != g.fv {
		b.turn = -b.turn
	}
	b.turn = math.Mod(b.turn+g.turn, 360)
	b.fh, b.fv = b.fh != g.fh, b.fv != g.fv
	return b, true
}

// group is the place of what is in a group with this <a:xfrm>.
func (g pvPlaced) group(x *pvNode) pvPlaced {
	b, ok := g.box(x)
	off, ext := x.k("chOff"), x.k("chExt")
	if !ok || off == nil || ext == nil {
		return g
	}
	return b.holding(off.f("x", 0), off.f("y", 0), ext.f("cx", 0), ext.f("cy", 0))
}

// holding is the place of things laid out in a w × h of their own from
// x, y, when that fills the box.
func (b pvBox) holding(x, y, w, h float64) pvPlaced {
	p := pvPlaced{turn: b.turn, fh: b.fh, fv: b.fv, sx: 1, sy: 1}
	if w > 0 {
		p.sx = b.w / w
	}
	if h > 0 {
		p.sy = b.h / h
	}
	mx, my := p.sx, p.sy
	if b.fh {
		mx = -mx
	}
	if b.fv {
		my = -my
	}
	sin, cos := math.Sincos(b.turn * math.Pi / 180)
	p.a, p.b, p.c, p.d = cos*mx, sin*mx, -sin*my, cos*my
	cx, cy := x+w/2, y+h/2
	p.e, p.f = b.x+b.w/2-p.a*cx-p.c*cy, b.y+b.h/2-p.b*cx-p.d*cy
	return p
}

func (d *pvDeck) at(b pvBox) string {
	css := "left:" + d.cq(b.x) + ";top:" + d.cq(b.y) + ";width:" + d.cq(b.w) + ";height:" + d.cq(b.h)
	if b.turn != 0 {
		css += ";transform:rotate(" + pvNum(b.turn) + "deg)"
	}
	return css
}

// shapes draws a list of shapes. own: they are the slide's (a placeholder
// of a layout or a master only says where the slide's one goes).
func (s *pvSlide) shapes(list []*pvNode, part string, g pvPlaced, group pvPaint, own bool) {
	for _, n := range list {
		if s.d.full(s.b.Len()) {
			return
		}
		var nv *pvNode
		for _, k := range n.kids {
			if strings.HasPrefix(k.name, "nv") {
				nv = k
				break
			}
		}
		if xmlTrue(nv.k("cNvPr").a("hidden")) || !own && nv.k("nvPr", "ph") != nil {
			continue
		}
		switch n.name {
		case "sp", "cxnSp":
			s.shape(n, part, g, group, nv.k("nvPr", "ph"))
		case "pic":
			s.picture(n, part, g, nv)
		case "grpSp":
			fill := s.look.paint(n.k("grpSpPr"), part, group, pvColor{})
			s.shapes(n.kids, part, g.group(n.k("grpSpPr", "xfrm")), fill, own)
		case "graphicFrame":
			s.frame(n, part, g, nv)
		}
	}
}

// pvHolder is a placeholder of a layout or a master.
type pvHolder struct {
	n         *pvNode
	kind, idx string
}

func pvHolderKind(ph *pvNode) string {
	switch t := ph.a("type"); t {
	case "":
		return "obj"
	case "ctrTitle":
		return "title"
	default:
		return t
	}
}

// placeholders are those of a layout or a master, looked for once (the first
// hundred: every one of a slide's is compared with them).
func (d *pvDeck) placeholders(part string, root *pvNode) []pvHolder {
	l, ok := d.holders[part]
	if !ok {
		for _, n := range root.k("cSld", "spTree").all() {
			for _, k := range n.kids {
				if ph := k.k("nvPr", "ph"); ph != nil && len(l) < 100 {
					l = append(l, pvHolder{n, pvHolderKind(ph), orStr(ph.a("idx"), "0")})
				}
			}
		}
		d.holders[part] = l
	}
	return l
}

// inherits are the placeholders of the layout and the master that a slide's
// one stands for (nil: none), and which of the master's text styles it has.
func (s *pvSlide) inherits(ph *pvNode) (layout, master *pvNode, style string) {
	kind, idx := pvHolderKind(ph), orStr(ph.a("idx"), "0")
	of := s.d.placeholders(s.layoutPart, s.layout)
	at := -1
	for i, h := range of {
		if idx != "0" && h.idx == idx {
			at = i
			break
		}
		if at < 0 && h.kind == kind {
			at = i
		}
	}
	if at >= 0 {
		layout = of[at].n
		if kind == "obj" {
			kind = of[at].kind
		}
	}
	style = "bodyStyle"
	switch kind {
	case "title":
		style = "titleStyle"
	case "dt", "ftr", "sldNum", "hdr":
		style = "otherStyle"
	default:
		kind = "body"
	}
	for _, h := range s.d.placeholders(s.masterPart, s.master) {
		if h.kind == kind {
			return layout, h.n, style
		}
	}
	return layout, nil, style
}

// shape draws an <p:sp> or a connector.
func (s *pvSlide) shape(n *pvNode, part string, g pvPlaced, group pvPaint, ph *pvNode) {
	type from struct {
		n    *pvNode
		part string
	}
	chain, style := []from{{n, part}}, ""
	if ph != nil {
		var layout, master *pvNode
		layout, master, style = s.inherits(ph)
		if layout != nil {
			chain = append(chain, from{layout, s.layoutPart})
		}
		if master != nil {
			chain = append(chain, from{master, s.masterPart})
		}
	}
	d := s.d
	var b pvBox
	placed := false
	var geometry *pvNode
	var fill pvPaint
	line := pvLine{w: .75}
	for i, c := range chain {
		pr := c.n.k("spPr")
		if !placed {
			b, placed = g.box(pr.k("xfrm"))
		}
		if geometry == nil && (pr.k("prstGeom") != nil || pr.k("custGeom") != nil) {
			geometry = pr
		}
		if fill.kind == 0 {
			fill = s.look.paint(pr, c.part, group, pvColor{})
		}
		if ref := c.n.k("style", "fillRef"); fill.kind == 0 && ref != nil && i == 0 {
			if f, ph := s.look.ref(ref); f != nil {
				fill = s.look.paintOf(f, s.look.part, group, ph)
			}
		}
	}
	if !placed {
		return
	}
	if xmlTrue(n.a("useBgFill")) {
		fill = s.back
	}
	for i := len(chain) - 1; i >= 0; i-- {
		c := chain[i]
		if ln, ph := s.look.ref(c.n.k("style", "lnRef")); ln != nil && i == 0 {
			line = s.look.line(ln, s.look.part, line, ph)
			if line.p.kind == 0 {
				line.p = pvSolid(ph)
			}
		}
		line = s.look.line(c.n.k("spPr", "ln"), c.part, line, pvColor{})
	}

	// the text
	var bodies []*pvNode
	under, over := []*pvNode{d.defaults}, []*pvNode{}
	if style != "" {
		under = append(under, s.master.k("txStyles", style))
	}
	for i := len(chain) - 1; i >= 0; i-- {
		over = append(over, chain[i].n.k("txBody", "lstStyle"))
	}
	for _, c := range chain {
		if pr := c.n.k("txBody", "bodyPr"); pr != nil {
			bodies = append(bodies, pr)
		}
	}
	ref := n.k("style", "fontRef")
	t := &pvText{look: s.look, under: under, over: over, number: s.number, base: func(p *pvPara) {
		if c := s.look.color(ref, pvColor{}); c.ok {
			p.color = c
		}
		if ref.a("idx") == "major" {
			p.font = "+mj-lt"
		}
	}}
	if fit := n.k("txBody", "bodyPr", "normAutofit"); fit != nil {
		t.scale = min(max(fit.f("fontScale", 1e5)/1e5, .1), 1)
		t.tight = min(max(fit.f("lnSpcReduction", 0)/1e5, 0), .9)
	}
	for _, pr := range bodies {
		if v := pr.a("spcFirstLastPara"); v != "" {
			t.ends = xmlTrue(v)
			break
		}
	}
	text, first, empty := "", pvPara{}, true
	d.around = s.b.Len()
	if body := n.k("txBody"); body != nil {
		text, first, empty = d.text(body, t)
	}
	d.around = 0
	if empty && ph != nil && n.k("spPr").k("solidFill") == nil && n.k("spPr").k("gradFill") == nil && n.k("spPr").k("blipFill") == nil {
		return // (an unused placeholder: "Click to add text")
	}

	w, h := b.w/pvPt, b.h/pvPt
	paths, inset, plain := pvGeometry(geometry, w, h)
	if n.name == "cxnSp" && geometry == nil {
		paths, plain = []pvPath{{d: "M0 0L" + pvNum(w) + " " + pvNum(h), noFill: true}}, false
	}
	css, inner := d.at(b)+s.shadow(n.k("spPr")), ""
	switch {
	case plain && !line.shown() && fill.kind == 's':
		css += ";background:" + fill.c.css()
	case plain && !line.shown():
		inner = s.filled(fill, b.w/d.w, pvMirror(b), "")
	default:
		inner = s.outlined(paths, fill, line, b, "")
	}
	if !empty {
		inner += s.placedText(text, first, n, bodies, inset, b)
	}
	if inner == "" && !strings.Contains(css, "background:") {
		return
	}
	s.add(`<div class="o" style="` + css + `">` + inner + `</div>`)
}

// shadow is the style for the shadow of a shape or a picture. A blurred one
// costs a browser as much as many shapes do: only so many of a slide are
// drawn, no larger than PowerPoint's own settings go.
func (s *pvSlide) shadow(pr *pvNode) string {
	sh := pr.k("effectLst", "outerShdw")
	c := s.look.color(sh, pvColor{})
	if !c.ok || s.shadows >= pvMaxShadows {
		return ""
	}
	s.shadows++
	sin, cos := math.Sincos(sh.f("dir", 0) / 6e4 * math.Pi / 180)
	dist, blur := min(max(sh.f("dist", 0), 0), 200*pvPt), min(max(sh.f("blurRad", 0), 0), 100*pvPt)
	return ";filter:drop-shadow(" + s.d.cq(dist*cos) + " " + s.d.cq(dist*sin) + " " + s.d.cq(blur/2) + " " + c.css() + ")"
}

func pvMirror(b pvBox) string {
	switch {
	case b.fh && b.fv:
		return "transform:scale(-1,-1)"
	case b.fh:
		return "transform:scale(-1,1)"
	case b.fv:
		return "transform:scale(1,-1)"
	}
	return ""
}

// outlined draws a shape's paths: its fill and the line around it.
func (s *pvSlide) outlined(paths []pvPath, fill pvPaint, line pvLine, b pvBox, label string) string {
	d := s.d
	under := ""
	w, h := b.w/pvPt, b.h/pvPt
	if fill.kind == 'p' {
		var shape strings.Builder
		for _, p := range paths {
			if !p.noFill && shape.Len() < 1<<20 {
				shape.WriteString(p.d)
			}
		}
		clip := ""
		if shape.Len() > 0 && w > 0 && h > 0 {
			clip = "clip-path:url(#" + d.define("clipPath", fmt.Sprintf(` clipPathUnits="objectBoundingBox"><path clip-rule="evenodd" d="%s" transform="scale(%.6g %.6g)"/>`, shape.String(), 1/w, 1/h)) + ");"
		}
		under = s.filled(fill, b.w/d.w, clip+pvMirror(b), label)
	}
	var svg strings.Builder
	for _, p := range paths {
		if d.full(s.b.Len() + svg.Len() + len(p.d)) {
			break
		}
		look := ` fill="none"`
		if !p.noFill && (fill.kind == 's' || fill.kind == 'g') {
			f := fill
			if f.kind == 's' {
				to := pvColor{a: f.c.a} // black, or white for a lighter side
				if p.dark < 0 {
					to.r, to.g, to.b = 1, 1, 1
				}
				f.c = pvMix(f.c, to, math.Abs(p.dark))
			}
			look = ` fill="` + d.svgFill(f) + `" fill-rule="evenodd"`
		}
		if !p.noStroke {
			look += d.stroke(line, !strings.HasSuffix(p.d, "Z"))
		}
		if look == ` fill="none"` {
			continue
		}
		if len(p.d) > 300 { // drawn once for every slide it is on
			fmt.Fprintf(&svg, `<use href="#%s"%s/>`, d.define("path", ` d="`+p.d+`">`), look)
		} else {
			svg.WriteString(`<path d="` + p.d + `"` + look + `/>`)
		}
	}
	if svg.Len() == 0 {
		return under
	}
	// a line that is level has no height, and a picture without any isn't drawn
	size, vw, vh := pvMirror(b), max(w, 1), max(h, 1)
	if vw != w || vh != h {
		if size != "" {
			size += ";transform-origin:" + d.cq(b.w/2) + " " + d.cq(b.h/2)
		}
		size = "width:" + d.cq(vw*pvPt) + ";height:" + d.cq(vh*pvPt) + ";" + size
	}
	if size != "" {
		size = ` style="` + strings.Trim(size, ";") + `"`
	}
	return under + `<svg class="g" viewBox="0 0 ` + pvNum(vw) + " " + pvNum(vh) + `" preserveAspectRatio="none"` + size + ">" + svg.String() + "</svg>"
}

// pvTurned is text that doesn't run level ("": it does): its style, and how
// far it is turned besides.
func pvTurned(vert string) (css string, turn float64) {
	switch vert {
	case "vert", "eaVert", "mongolianVert":
		return "writing-mode:vertical-rl;", 0
	case "vert270":
		return "writing-mode:vertical-rl;", 180
	case "wordArtVert", "wordArtVertRtl":
		return "writing-mode:vertical-rl;text-orientation:upright;", 0
	}
	return "", 0
}

// placedText puts a shape's text where its body properties say.
func (s *pvSlide) placedText(text string, first pvPara, n *pvNode, bodies []*pvNode, inset [4]float64, b pvBox) string {
	d := s.d
	pr := func(name string) string {
		for _, p := range bodies {
			if v := p.a(name); v != "" {
				return v
			}
		}
		return ""
	}
	side := func(name string, def float64) float64 {
		for _, p := range bodies {
			if p.a(name) != "" {
				return min(max(p.f(name, def), -1e8), 1e8)
			}
		}
		return def
	}
	if b.fh != b.fv { // a mirrored shape has its room for text on the other side
		inset[0], inset[2] = inset[2], inset[0]
	}
	l, t, r, bt := side("lIns", 91440), side("tIns", 45720), side("rIns", 91440), side("bIns", 45720)
	class := "t"
	switch pr("anchor") {
	case "ctr":
		class += " m"
	case "b":
		class += " e"
	}
	css, turn := "", side("rot", 0)/6e4
	if b.fv {
		turn += 180
	}
	if side, more := pvTurned(pr("vert")); side != "" {
		css += side
		turn += more
	}
	w, h := b.w, b.h
	if x, ok := (pvPlaced{a: 1, d: 1, sx: 1, sy: 1}).box(n.k("txXfrm")); ok { // SmartArt's text has a place of its own
		if o, ok := (pvPlaced{a: 1, d: 1, sx: 1, sy: 1}).box(n.k("spPr", "xfrm")); ok && o.w > 0 && o.h > 0 {
			kx, ky := b.w/o.w, b.h/o.h
			css += "left:" + d.cq((x.x-o.x)*kx) + ";top:" + d.cq((x.y-o.y)*ky) + ";width:" + d.cq(x.w*kx) + ";height:" + d.cq(x.h*ky) + ";"
			turn += x.turn
			inset = [4]float64{}
		}
	}
	css += "padding:" + d.cq(max(t+inset[1]*h, 0)) + " " + d.cq(max(r+inset[2]*w, 0)) + " " + d.cq(max(bt+inset[3]*h, 0)) + " " + d.cq(max(l+inset[0]*w, 0))
	if turn = math.Mod(turn, 360); turn != 0 {
		css += ";transform:rotate(" + pvNum(turn) + "deg)"
	}
	cols := side("numCol", 1)
	switch {
	case pr("wrap") == "none" && cols <= 1:
		// as wide as its longest line, out of the box to where the text runs
		where := map[string]string{"ctr": "center", "r": "flex-end"}[first.align]
		if xmlTrue(pr("anchorCtr")) {
			where = "center"
		}
		text = `<div style="width:max-content;align-self:` + orStr(where, "flex-start") + `">` + text + `</div>`
	case cols > 1:
		text = `<div style="columns:` + pvNum(math.Floor(min(cols, 16))) + `;column-gap:` + d.cq(side("spcCol", 0)) + `;column-fill:auto;height:100%">` + text + `</div>`
	case xmlTrue(pr("anchorCtr")):
		text = `<div style="align-self:center">` + text + `</div>`
	}
	return `<div class="` + class + `" style="` + css + `">` + text + `</div>`
}

// picture draws a <p:pic>.
func (s *pvSlide) picture(n *pvNode, part string, g pvPlaced, nv *pvNode) {
	pr := n.k("spPr")
	b, ok := g.box(pr.k("xfrm"))
	if ph := nv.k("nvPr", "ph"); !ok && ph != nil {
		layout, _, _ := s.inherits(ph)
		b, ok = g.box(layout.k("spPr", "xfrm"))
	}
	if !ok {
		return
	}
	d := s.d
	fill := pvPaint{kind: 'p', blip: n.k("blipFill"), part: part}
	label := orStr(strings.TrimSpace(nv.k("cNvPr").a("descr")), "Picture")
	if len(label) > 500 {
		label = strings.ToValidUTF8(label[:500], "")
	}
	line := s.look.line(pr.k("ln"), part, pvLine{w: .75}, pvColor{})
	under := ""
	if p := s.look.paint(pr, part, pvPaint{}, pvColor{}); p.kind == 's' || p.kind == 'g' {
		under = s.filled(p, 1, "", "")
	}
	paths, _, plain := pvGeometry(pr, b.w/pvPt, b.h/pvPt)
	inner := ""
	if plain && !line.shown() {
		inner = s.filled(fill, b.w/d.w, pvMirror(b), label)
	} else {
		inner = s.outlined(paths, fill, line, b, label)
	}
	s.add(`<div class="o" style="` + d.at(b) + s.shadow(pr) + `">` + under + inner + `</div>`)
}

// frame draws a <p:graphicFrame>: a table, a chart, SmartArt, or the picture
// of something another program made.
func (s *pvSlide) frame(n *pvNode, part string, g pvPlaced, nv *pvNode) {
	b, ok := g.box(n.k("xfrm"))
	if ph := nv.k("nvPr", "ph"); !ok && ph != nil {
		layout, _, _ := s.inherits(ph)
		b, ok = g.box(layout.k("spPr", "xfrm"))
	}
	if !ok {
		return
	}
	d := s.d
	data := n.k("graphic", "graphicData")
	put := func(inner string) { s.add(`<div class="o" style="` + d.at(b) + `">` + inner + `</div>`) }
	switch uri := data.a("uri"); {
	case data.k("tbl") != nil:
		put(s.table(data.k("tbl"), part))
	case strings.HasSuffix(uri, "/chart"):
		svg := ""
		if r, ok := d.rels(part)[data.k("chart").rid("id")]; ok && !r.External {
			if c, err := d.part(r.Target, false); err == nil {
				svg = s.chart(c, b.w/pvPt, b.h/pvPt)
			}
		}
		put(orStr(svg, `<div class="g x">Chart</div>`))
	case strings.Contains(strings.ToLower(uri), "chart"):
		put(`<div class="g x">Chart</div>`)
	case strings.HasSuffix(uri, "/diagram"):
		// (Not one inside another: a drawing could hold itself, without end.)
		if draw := s.smartArt(data.k("relIds").rid("dm"), part); draw != "" && !s.inArt {
			if t, err := d.part(draw, false); err == nil {
				s.inArt = true
				s.shapes(t.k("spTree").all(), draw, b.holding(0, 0, b.w, b.h), pvNoPaint, true)
				s.inArt = false
				return
			}
		}
		put(`<div class="g x">SmartArt</div>`)
	default:
		if pic := data.k("oleObj", "pic"); pic != nil {
			s.picture(pic, part, g, pic.k("nvPicPr"))
			return
		}
		put(`<div class="g x">Embedded object</div>`)
	}
}

// smartArt is the part PowerPoint keeps SmartArt's finished drawing in; the
// diagram's data names it by a relationship of the slide.
func (s *pvSlide) smartArt(data, part string) string {
	rels := s.d.rels(part)
	if r, ok := rels[data]; ok && !r.External {
		if n, err := s.d.part(r.Target, false); err == nil {
			for _, e := range n.k("extLst").all() {
				if d, ok := rels[e.k("dataModelExt").a("relId")]; ok && !d.External {
					return d.Target
				}
			}
		}
	}
	return s.d.related(part, "diagramDrawing")
}
