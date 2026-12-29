// docs_pptx_line.go — the outlines a deck draws itself (D442): freeforms, by
// their own path and guide formulas, and the lines around shapes and between
// them with their dashes and arrows. How many commands and guides a freeform
// may have is bounded.
package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

const (
	pvMaxPath   = 20_000 // commands of one shape's own path
	pvMaxGuides = 4_000
)

// --- freeforms --------------------------------------------------------------

// pvGuides are a freeform's names for numbers.
type pvGuides map[string]float64

func (g pvGuides) of(s string) float64 {
	if v, ok := g[s]; ok {
		return v
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

// formula works out one of DrawingML's guide formulas ("*/ w 1 2").
func (g pvGuides) formula(s string) float64 {
	f := strings.Fields(s)
	if len(f) == 0 {
		return 0
	}
	at := func(i int) float64 {
		if i < len(f) {
			return g.of(f[i])
		}
		return 0
	}
	x, y, z := at(1), at(2), at(3)
	rad := func(v float64) float64 { return v / 6e4 * math.Pi / 180 }
	v := 0.0
	switch f[0] {
	case "val":
		v = x
	case "*/":
		v = x * y / z
	case "+-":
		v = x + y - z
	case "+/":
		v = (x + y) / z
	case "?:":
		if v = z; x > 0 {
			v = y
		}
	case "abs":
		v = math.Abs(x)
	case "at2":
		v = math.Atan2(y, x) * 180 / math.Pi * 6e4
	case "cat2":
		v = x * math.Cos(math.Atan2(z, y))
	case "sat2":
		v = x * math.Sin(math.Atan2(z, y))
	case "cos":
		v = x * math.Cos(rad(y))
	case "sin":
		v = x * math.Sin(rad(y))
	case "tan":
		v = x * math.Tan(rad(y))
	case "max":
		v = max(x, y)
	case "min":
		v = min(x, y)
	case "mod":
		v = math.Sqrt(x*x + y*y + z*z)
	case "pin":
		v = min(max(y, x), z)
	case "sqrt":
		v = math.Sqrt(x)
	}
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

func pvFreeform(c *pvNode, w, h float64) []pvPath {
	ew, eh := w*pvPt, h*pvPt
	s := min(ew, eh)
	g := pvGuides{"w": ew, "h": eh, "l": 0, "t": 0, "r": ew, "b": eh, "hc": ew / 2, "vc": eh / 2, "ss": s, "ls": max(ew, eh),
		"cd2": 108e5, "cd4": 54e5, "cd8": 27e5, "3cd4": 162e5, "3cd8": 81e5, "5cd8": 135e5, "7cd8": 189e5}
	for _, n := range []float64{2, 3, 4, 5, 6, 8, 10, 12, 16, 32} {
		k := strconv.Itoa(int(n))
		g["wd"+k], g["hd"+k], g["ssd"+k] = ew/n, eh/n, s/n
	}
	n := 0
	for _, list := range []string{"avLst", "gdLst"} {
		for _, k := range c.k(list).all() {
			if n++; n > pvMaxGuides {
				return nil
			}
			g[k.a("name")] = g.formula(k.a("fmla"))
		}
	}
	var out []pvPath
	n = 0
	for _, path := range c.k("pathLst").all() {
		pw, ph := path.f("w", 0), path.f("h", 0)
		kx, ky := 1/float64(pvPt), 1/float64(pvPt)
		if pw > 0 {
			kx = w / pw
		}
		if ph > 0 {
			ky = h / ph
		}
		p := &pvPen{}
		for _, k := range path.kids {
			if n++; n > pvMaxPath {
				return nil
			}
			var xy []float64
			for _, pt := range k.kids {
				if pt.name == "pt" && len(xy) < 6 {
					xy = append(xy, g.of(pt.a("x"))*kx, g.of(pt.a("y"))*ky)
				}
			}
			if p.b.Len() == 0 && k.name != "moveTo" {
				p.move(0, 0)
			}
			switch {
			case k.name == "moveTo" && len(xy) >= 2:
				p.move(xy[0], xy[1])
			case k.name == "lnTo" && len(xy) >= 2:
				p.line(xy[0], xy[1])
			case k.name == "cubicBezTo" && len(xy) == 6:
				p.curve(xy[0], xy[1], xy[2], xy[3], xy[4], xy[5])
			case k.name == "quadBezTo" && len(xy) >= 4:
				p.quad(xy[0], xy[1], xy[2], xy[3])
			case k.name == "arcTo":
				p.arc(g.of(k.a("wR"))*kx, g.of(k.a("hR"))*ky, g.of(k.a("stAng"))/6e4, g.of(k.a("swAng"))/6e4)
			case k.name == "close":
				p.end()
			}
		}
		if p.b.Len() == 0 {
			continue
		}
		o := pvPath{d: p.b.String(), noFill: path.a("fill") == "none", noStroke: path.a("stroke") != "" && !xmlTrue(path.a("stroke"))}
		o.dark = map[string]float64{"darken": .4, "darkenLess": .2, "lighten": -.4, "lightenLess": -.2}[path.a("fill")]
		out = append(out, o)
	}
	return out
}

// --- lines ------------------------------------------------------------------

// pvLine is a line around a shape or between two.
type pvLine struct {
	w          float64 // points
	p          pvPaint
	dash       string
	dashes     []float64 // a pattern of the file's own, in widths of the line
	ends       string    // "round" or "square": its ends, and those of its dashes, go on by half its width
	joins      string    // its corners: "round", "bevel"
	head, tail *pvNode
}

// line reads n's <a:ln> over what the line is without it.
func (l *pvLook) line(ln *pvNode, part string, was pvLine, ph pvColor) pvLine {
	if ln == nil {
		return was
	}
	if w := ln.f("w", -1); w >= 0 {
		was.w = min(w/pvPt, 1584)
	}
	if p := l.paint(ln, part, pvPaint{}, ph); p.kind != 0 {
		was.p = p
	}
	if v := ln.a("cap"); v != "" {
		was.ends = map[string]string{"rnd": "round", "sq": "square"}[v]
	}
	for _, k := range ln.kids {
		switch k.name {
		case "round", "bevel":
			was.joins = k.name
		case "miter":
			was.joins = ""
		}
	}
	if k := ln.k("prstDash"); k != nil {
		was.dash, was.dashes = k.a("val"), nil
	}
	if k := ln.k("custDash"); k != nil {
		was.dashes = nil
		for _, ds := range k.kids {
			if len(was.dashes) < 12 {
				was.dashes = append(was.dashes, max(ds.f("d", 0)/1e5, 0), max(ds.f("sp", 0)/1e5, 0))
			}
		}
	}
	if k := ln.k("headEnd"); k != nil {
		was.head = k
	}
	if k := ln.k("tailEnd"); k != nil {
		was.tail = k
	}
	return was
}

func (l pvLine) shown() bool { return l.p.kind == 's' || l.p.kind == 'g' }

var pvDashes = map[string][]float64{"dash": {4, 3}, "dot": {1, 3}, "dashDot": {4, 3, 1, 3}, "lgDash": {8, 3}, "lgDashDot": {8, 3, 1, 3}, "lgDashDotDot": {8, 3, 1, 3, 1, 3},
	"sysDash": {3, 1}, "sysDot": {1, 1}, "sysDashDot": {3, 1, 1, 1}, "sysDashDotDot": {3, 1, 1, 1, 1, 1}}

// stroke is the line as attributes of a <path>; arrows only where its path
// is open.
func (d *pvDeck) stroke(l pvLine, arrows bool) string {
	if !l.shown() {
		return ""
	}
	c := l.p.flat().css()
	w := max(l.w, .25)
	s := ` stroke="` + c + `" stroke-width="` + pvNum(w) + `"`
	dash := l.dashes
	if dash == nil {
		dash = pvDashes[l.dash]
	}
	if dash != nil {
		var on []string
		for i, v := range dash {
			if l.ends != "" { // (the ends are part of the dash's length here)
				v = max(v-1+2*float64(i%2), 0)
			}
			on = append(on, pvNum(v*max(w, .75)))
		}
		s += ` stroke-dasharray="` + strings.Join(on, " ") + `"`
	}
	if l.ends != "" {
		s += ` stroke-linecap="` + l.ends + `"`
	}
	if l.joins != "" {
		s += ` stroke-linejoin="` + l.joins + `"`
	}
	if arrows {
		if id := d.arrow(l.head, w, c); id != "" {
			s += ` marker-start="url(#` + id + `)"`
		}
		if id := d.arrow(l.tail, w, c); id != "" {
			s += ` marker-end="url(#` + id + `)"`
		}
	}
	return s
}

func (d *pvDeck) arrow(n *pvNode, w float64, c string) string {
	shape, at, fill := "", "9", c
	switch n.a("type") {
	case "triangle":
		shape = "M0 0L10 5L0 10Z"
	case "stealth":
		shape = "M0 0L10 5L0 10L3 5Z"
	case "arrow":
		shape, fill = "M1 1L9 5L1 9", "none"
	case "diamond":
		shape, at = "M0 5L5 0L10 5L5 10Z", "5"
	case "oval":
		shape, at = "M0 5A5 5 0 0 1 10 5A5 5 0 0 1 0 5Z", "5"
	default:
		return ""
	}
	size := map[string]float64{"sm": 2, "lg": 5}
	long, wide := max(size[n.a("len")], 0), max(size[n.a("w")], 0)
	if long == 0 {
		long = 3
	}
	if wide == 0 {
		wide = 3
	}
	k := max(1, 2/w) // (a thin line's arrow is still seen)
	line := ""
	if fill == "none" {
		line = ` stroke="` + c + `" stroke-width="2"`
	}
	return d.define("marker", fmt.Sprintf(` viewBox="0 0 10 10" refX="%s" refY="5" markerWidth="%s" markerHeight="%s" orient="auto-start-reverse" preserveAspectRatio="none"><path d="%s" fill="%s"%s/>`,
		at, pvNum(long*k), pvNum(wide*k), shape, fill, line))
}
