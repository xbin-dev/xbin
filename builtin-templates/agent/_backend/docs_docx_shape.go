// docs_docx_shape.go — the text boxes and shapes of a Word document
// (docs_docx_draw.go puts them in their places): a box is one of CSS with its
// ground, edge and text, a few of the usual shapes are one with a part cut
// off, an outline the document gives point by point is a path of an SVG.
// A shape of a name that isn't known here is drawn as its box.
package main

import (
	"math"
	"strconv"
	"strings"
)

// wdForms are the shapes that aren't a box, as what is left of one.
var wdForms = map[string]string{
	"ellipse": "border-radius:50%", "roundRect": "border-radius:10px", "flowChartConnector": "border-radius:50%", "flowChartTerminator": "border-radius:999px",
	"triangle": "clip-path:polygon(50% 0,100% 100%,0 100%)", "rtTriangle": "clip-path:polygon(0 0,100% 100%,0 100%)",
	"diamond": "clip-path:polygon(50% 0,100% 50%,50% 100%,0 50%)", "flowChartDecision": "clip-path:polygon(50% 0,100% 50%,50% 100%,0 50%)",
	"rightArrow":    "clip-path:polygon(0 25%,65% 25%,65% 0,100% 50%,65% 100%,65% 75%,0 75%)",
	"leftArrow":     "clip-path:polygon(100% 25%,35% 25%,35% 0,0 50%,35% 100%,35% 75%,100% 75%)",
	"downArrow":     "clip-path:polygon(25% 0,25% 65%,0 65%,50% 100%,100% 65%,75% 65%,75% 0)",
	"upArrow":       "clip-path:polygon(25% 100%,25% 35%,0 35%,50% 0,100% 35%,75% 35%,75% 100%)",
	"chevron":       "clip-path:polygon(0 0,75% 0,100% 50%,75% 100%,0 100%,25% 50%)",
	"homePlate":     "clip-path:polygon(0 0,80% 0,100% 50%,80% 100%,0 100%)",
	"parallelogram": "clip-path:polygon(20% 0,100% 0,80% 100%,0 100%)", "hexagon": "clip-path:polygon(20% 0,80% 0,100% 50%,80% 100%,20% 100%,0 50%)",
}

// shape draws a text box or a simple shape ("" one of which nothing is seen).
func (d *wdView) shape(n *wdNode, box wdBox, cx *wdCtx) (string, bool) {
	sp, style := n.kid("wps:spPr"), n.kid("wps:style")
	ref := func(name string) string {
		if r := style.kid(name); r.attr("idx") != "0" {
			c, _ := d.theme.drawn(r)
			return c
		}
		return ""
	}
	fill, said := "", false
	for _, k := range sp.all() {
		switch k.name {
		case "a:noFill":
			said = true
		case "a:solidFill":
			c, a := d.theme.drawn(k)
			fill, said = wdSeeThrough(c, a), true
		case "a:pattFill":
			c, _ := d.theme.drawn(k.kid("a:fgClr"))
			fill, said = c, true
		case "a:gradFill":
			fill, said = d.gradient(k), true
		case "a:blipFill":
			said = true
		}
	}
	if !said {
		fill = ref("a:fillRef")
	}
	line, ink, dash := 0.0, "", "solid"
	if ln := sp.kid("a:ln"); ln.kid("a:noFill") == nil {
		ink, _ = d.theme.drawn(ln.kid("a:solidFill"))
		ink = orStr(ink, ref("a:lnRef"))
		if ink != "" {
			line = min(max(wdEMU(orStr(ln.attr("w"), "9525")), 1), 30)
		}
		if v := strings.ToLower(ln.kid("a:prstDash").val()); strings.Contains(v, "dot") && !strings.Contains(v, "dash") {
			dash = "dotted"
		} else if strings.Contains(v, "dash") {
			dash = "dashed"
		}
	}
	x := sp.kid("a:xfrm")
	form := sp.kid("a:prstGeom").attr("prst")
	body := n.get("wps:txbx", "txbxContent")
	look := wdLook{fill: fill, line: line, ink: ink, dash: dash, form: wdForms[form], turn: wdTurned(x), text: ref("a:fontRef")}
	if form == "line" || strings.Contains(strings.ToLower(form), "connector") && form != "flowChartConnector" && form != "flowChartOffpageConnector" {
		return d.stroke(box, look, xmlTrue(x.attr("flipH")) != xmlTrue(x.attr("flipV")))
	}
	if path := sp.get("a:custGeom", "a:pathLst"); path != nil && len(body.all()) == 0 {
		return d.outline(path, box, look)
	}
	bp := n.kid("wps:bodyPr")
	for i, side := range [...]string{"tIns", "rIns", "bIns", "lIns"} {
		look.pads[i] = [...]float64{4.8, 9.6, 4.8, 9.6}[i]
		if v := bp.attr(side); v != "" {
			look.pads[i] = min(max(wdEMU(v), 0), 100)
		}
	}
	look.place = map[string]string{"ctr": "center", "b": "flex-end"}[bp.attr("anchor")]
	look.grows = bp.kid("a:spAutoFit") != nil
	return d.boxed(body.all(), box, look, cx)
}

// gradient is a DrawingML gradient as CSS.
func (d *wdView) gradient(n *wdNode) string {
	var stops []string
	last := ""
	for _, g := range n.kid("a:gsLst").all() {
		at, _ := wdNum(g.attr("pos"), 100_000)
		if c, a := d.theme.drawn(g); c != "" && len(stops) < 10 {
			last = wdSeeThrough(c, a)
			stops = append(stops, last+" "+wdPx(at/1000)+"%")
		}
	}
	if len(stops) < 2 {
		return last
	}
	ang, _ := wdNum(n.kid("a:lin").attr("ang"), 1e8)
	return "linear-gradient(" + wdPx(math.Mod(ang/60000, 360)+90) + "deg," + strings.Join(stops, ",") + ")"
}

func wdSeeThrough(hex string, a float64) string {
	if hex == "" || a > 0.995 {
		return hex
	}
	return hex + strings.ToUpper(strconv.FormatUint(0x100+uint64(a*255), 16)[1:])
}

// wdLook is how a box of either form looks.
type wdLook struct {
	fill  string // a CSS background
	line  float64
	ink   string
	dash  string
	form  string
	turn  string
	text  string // the colour of its text
	pads  [4]float64
	place string // of its text, from above: center, flex-end
	grows bool   // it is as high as its text
}

// boxed draws a box with paragraphs in it, or none.
func (d *wdView) boxed(kids []*wdNode, box wdBox, look wdLook, cx *wdCtx) (string, bool) {
	var in strings.Builder
	if len(kids) > 0 {
		c := &wdCtx{dark: cx.dark, inBox: true, wide: max(box.w-look.pads[1]-look.pads[3], 24)}
		if strings.HasPrefix(look.fill, "#") {
			c.dark = wdDark(look.fill[:7])
		}
		if look.text != "" {
			c.layers = []wdLayer{{r: &wdNode{kids: []*wdNode{{name: "color", attrs: []wdAttr{{"val", look.text}}}}}}}
		}
		marks := d.marks
		fields := d.fields
		d.fields = nil
		d.list(kids, c, &in)
		d.fields = fields
		if d.marks == marks {
			in.Reset()
		}
	}
	if in.Len() == 0 && look.fill == "" && look.line == 0 {
		return "", false
	}
	d.marks++
	tall := strings.TrimPrefix(box.tall, "height:")
	if strings.HasPrefix(tall, "aspect-ratio:") {
		tall = wdPx(box.h) + "px"
	}
	css, text := box.css+";min-height:"+tall, in.String()
	if (box.how == "ab" || box.how == "at") && !look.grows { // (one that grew would cover what is below it)
		css += ";max-height:" + tall + ";overflow:visible"
	}
	if look.fill != "" {
		css += ";background:" + look.fill
	}
	if look.line > 0 && (look.fill == "" || !strings.HasPrefix(look.form, "clip")) { // (of a border only what isn't cut off would be seen)
		css += ";border:" + wdPx(look.line) + "px " + look.dash + " " + look.ink
	}
	if look.form != "" {
		css += ";" + look.form
	}
	css += look.turn
	if in.Len() > 0 {
		css += ";padding:" + wdPx(look.pads[0]) + "px " + wdPx(look.pads[1]) + "px " + wdPx(look.pads[2]) + "px " + wdPx(look.pads[3]) + "px"
		if look.place != "" {
			css += ";flex-direction:column;justify-content:" + look.place
			box.how += " fx"
			text = "<div>" + text + "</div>" // (one item: between several no margins would meet)
			d.used += 11
		}
	}
	var b strings.Builder
	d.put(&b, `<div class="bx `, box.how, ` `, d.class(css), `">`)
	b.WriteString(text)
	d.put(&b, `</div>`)
	return b.String(), true
}

// outline draws a shape that the document gives point by point.
func (d *wdView) outline(paths *wdNode, box wdBox, look wdLook) (string, bool) {
	fill := look.fill
	if i := strings.Index(fill, "#"); i > 0 { // (of a gradient its first colour)
		fill, _, _ = strings.Cut(fill[i:], " ")
	}
	if fill == "" && look.line == 0 {
		return "", false
	}
	var b strings.Builder
	d.marks++
	d.put(&b, `<svg class="`, box.how, ` `, d.class(box.css+";"+box.tall+look.turn), `" viewBox="0 0 1000 1000" preserveAspectRatio="none">`)
	for _, p := range paths.kids {
		in, stroke := fill, look.line
		if p.attr("fill") == "none" {
			in = ""
		}
		if v := p.attr("stroke"); v != "" && !xmlTrue(v) {
			stroke = 0
		}
		way := wdWay(p, box)
		if way == "" || d.full() {
			continue
		}
		d.put(&b, `<path d="`, way, `" fill="`, orStr(in, "none"), `"`)
		if stroke > 0 {
			d.put(&b, ` stroke="`, look.ink, `" stroke-width="`, wdPx(stroke), `" vector-effect="non-scaling-stroke"`)
		}
		d.put(&b, `/>`)
	}
	d.put(&b, `</svg>`)
	return b.String(), false
}

// wdWay is an a:path as one of SVG, in thousandths of its box; "" where it
// is written with names for its points, which nothing here reckons out.
func wdWay(p *wdNode, box wdBox) string {
	w, _ := wdNum(p.attr("w"), 1e9)
	h, _ := wdNum(p.attr("h"), 1e9)
	if w <= 0 {
		w = max(box.w, 1) * 9525
	}
	if h <= 0 {
		h = max(box.h, 1) * 9525
	}
	var b strings.Builder
	known := true
	num := func(s string) float64 {
		v, ok := wdNum(s, 1e9)
		known = known && ok
		return v
	}
	x, y := 0.0, 0.0
	put := func(v ...float64) {
		for i := 0; i+1 < len(v); i += 2 {
			b.WriteString(wdPx(v[i]/w*1000) + " " + wdPx(v[i+1]/h*1000) + " ")
		}
	}
	for _, k := range p.kids {
		if b.Len() > 200_000 || !known {
			break
		}
		cmd := map[string]string{"a:moveTo": "M", "a:lnTo": "L", "a:cubicBezTo": "C", "a:quadBezTo": "Q", "a:arcTo": "A", "a:close": "Z"}[k.name]
		points := map[string]int{"M": 1, "L": 1, "C": 3, "Q": 2}[cmd]
		switch {
		case cmd == "Z":
			b.WriteString("Z")
		case cmd == "A": // from where it is, along an ellipse of these radii, by these angles
			rx, ry := num(k.attr("wR")), num(k.attr("hR"))
			from, by := num(k.attr("stAng"))/60000*math.Pi/180, num(k.attr("swAng"))/60000*math.Pi/180
			by = min(max(by, -2*math.Pi), 2*math.Pi)
			for range 2 { // (in halves: a whole one has no two ends)
				cx, cy := x-rx*math.Cos(from), y-ry*math.Sin(from)
				from += by / 2
				x, y = cx+rx*math.Cos(from), cy+ry*math.Sin(from)
				b.WriteString("A")
				put(rx, ry)
				b.WriteString("0 0 " + map[bool]string{true: "1 ", false: "0 "}[by > 0])
				put(x, y)
			}
		case points > 0 && len(k.kids) >= points:
			b.WriteString(cmd)
			for _, pt := range k.kids[:points] {
				x, y = num(pt.attr("x")), num(pt.attr("y"))
				put(x, y)
			}
		}
	}
	if !known {
		return ""
	}
	return strings.TrimSpace(b.String())
}

// stroke draws a line from one corner of its place to the other.
func (d *wdView) stroke(box wdBox, look wdLook, rising bool) (string, bool) {
	if look.line == 0 {
		return "", false
	}
	d.marks++
	var b strings.Builder
	if box.w < 3 || box.h < 3 {
		side := "top"
		if box.w < box.h {
			side = "left"
		}
		tall := box.tall
		if strings.HasPrefix(tall, "aspect-ratio:") {
			tall = "height:" + wdPx(box.h) + "px"
		}
		d.put(&b, `<span class="`, box.how, ` `, d.class(box.css+";"+tall+";border-"+side+":"+wdPx(look.line)+"px "+look.dash+" "+look.ink), `"></span>`)
		return b.String(), false
	}
	y1, y2 := "0", "100"
	if rising {
		y1, y2 = y2, y1
	}
	d.put(&b, `<svg class="`, box.how, ` `, d.class(box.css+";"+box.tall), `" viewBox="0 0 100 100" preserveAspectRatio="none"><line x1="0" y1="`, y1, `" x2="100" y2="`, y2,
		`" vector-effect="non-scaling-stroke" stroke="`, look.ink, `" stroke-width="`, wdPx(look.line), `"/></svg>`)
	return b.String(), false
}
