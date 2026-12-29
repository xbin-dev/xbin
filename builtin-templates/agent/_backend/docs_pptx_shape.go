// docs_pptx_shape.go — the outlines of a slide's shapes as SVG paths
// (D442): the preset shapes people use, by formulas of our own; one that
// isn't here is drawn as a rectangle. A path is in points, in a box as large
// as the shape. (Freeforms and lines: docs_pptx_line.go.)
package main

import (
	"math"
	"strconv"
	"strings"
)

const pvPt = 12700 // EMU in a point

// pvPath is one outline of a shape.
type pvPath struct {
	d                string
	noFill, noStroke bool
	dark             float64 // how much darker than the shape's fill (a cube's side)
}

// pvPen writes a path.
type pvPen struct {
	b      strings.Builder
	x, y   float64
	x0, y0 float64
}

func (p *pvPen) move(x, y float64) *pvPen {
	p.b.WriteString("M" + pvNum(x) + " " + pvNum(y))
	p.x, p.y, p.x0, p.y0 = x, y, x, y
	return p
}

func (p *pvPen) line(xy ...float64) *pvPen {
	for i := 0; i+1 < len(xy); i += 2 {
		p.b.WriteString("L" + pvNum(xy[i]) + " " + pvNum(xy[i+1]))
		p.x, p.y = xy[i], xy[i+1]
	}
	return p
}

func (p *pvPen) curve(x1, y1, x2, y2, x, y float64) *pvPen {
	p.b.WriteString("C" + pvNum(x1) + " " + pvNum(y1) + " " + pvNum(x2) + " " + pvNum(y2) + " " + pvNum(x) + " " + pvNum(y))
	p.x, p.y = x, y
	return p
}

func (p *pvPen) quad(x1, y1, x, y float64) *pvPen {
	p.b.WriteString("Q" + pvNum(x1) + " " + pvNum(y1) + " " + pvNum(x) + " " + pvNum(y))
	p.x, p.y = x, y
	return p
}

// arc goes on along an ellipse from the angle from, by the angle by (in
// degrees, clockwise), as <a:arcTo> does.
func (p *pvPen) arc(rx, ry, from, by float64) *pvPen {
	if rx <= 0 || ry <= 0 || by == 0 {
		return p
	}
	by = min(max(by, -360), 360)
	on := func(deg float64) (float64, float64) { // the point an angle seen from the centre leads to
		sin, cos := math.Sincos(deg * math.Pi / 180)
		t := math.Atan2(rx*sin, ry*cos)
		return rx * math.Cos(t), ry * math.Sin(t)
	}
	x, y := on(from)
	cx, cy := p.x-x, p.y-y
	sweep := "1"
	if by < 0 {
		sweep = "0"
	}
	n := int(math.Ceil(math.Abs(by) / 120)) // (short arcs: no question which way round)
	for i := 1; i <= n; i++ {
		x, y = on(from + by*float64(i)/float64(n))
		p.x, p.y = cx+x, cy+y
		p.b.WriteString("A" + pvNum(rx) + " " + pvNum(ry) + " 0 0 " + sweep + " " + pvNum(p.x) + " " + pvNum(p.y))
	}
	return p
}

func (p *pvPen) end() *pvPen {
	p.b.WriteByte('Z')
	p.x, p.y = p.x0, p.y0
	return p
}

func pvPoly(xy ...float64) string {
	p := &pvPen{}
	return p.move(xy[0], xy[1]).line(xy[2:]...).end().b.String()
}

func pvOval(x, y, w, h float64) string {
	return (&pvPen{}).move(x, y+h/2).arc(w/2, h/2, 180, 360).end().b.String()
}

// pvCorners is a rectangle with its corners (from the top left, clockwise)
// rounded or cut.
func pvCorners(w, h float64, cut bool, r [4]float64) string {
	most := min(w, h) / 2
	for i := range r {
		r[i] = min(max(r[i], 0), most)
	}
	p := &pvPen{}
	p.move(0, r[0])
	turn := func(r, dx, dy, from float64) {
		if cut {
			p.line(p.x+dx, p.y+dy)
		} else {
			p.arc(r, r, from, 90)
		}
	}
	turn(r[0], r[0], -r[0], 180)
	p.line(w-r[1], 0)
	turn(r[1], r[1], r[1], 270)
	p.line(w, h-r[2])
	turn(r[2], -r[2], r[2], 0)
	p.line(r[3], h)
	turn(r[3], -r[3], -r[3], 90)
	return p.end().b.String()
}

// pvStar has n points, their inner corners at the ratio in of the outer
// ones (1: a polygon with n corners), as large as the box.
func pvStar(w, h float64, n int, in float64) string {
	var xy []float64
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for i := range 2 * n {
		r := 1.0
		if i%2 == 1 {
			if in == 1 {
				continue
			}
			r = in
		}
		sin, cos := math.Sincos(float64(i)*math.Pi/float64(n) - math.Pi/2)
		x, y := r*cos, r*sin
		x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
		xy = append(xy, x, y)
	}
	for i := 0; i < len(xy); i += 2 {
		xy[i], xy[i+1] = (xy[i]-x0)/(x1-x0)*w, (xy[i+1]-y0)/(y1-y0)*h
	}
	return pvPoly(xy...)
}

// pvGeometry is a shape's outline in a box of w × h points. inset is how
// far from the box's sides (left, top, right, bottom; in shares of it) its
// text stays.
func pvGeometry(sp *pvNode, w, h float64) (paths []pvPath, inset [4]float64, plain bool) {
	if c := sp.k("custGeom"); c != nil {
		if paths = pvFreeform(c, w, h); paths != nil {
			return paths, inset, false
		}
	}
	g := sp.k("prstGeom")
	name := g.a("prst")
	if name == "" || name == "rect" {
		return []pvPath{{d: pvPoly(0, 0, w, 0, w, h, 0, h)}}, inset, true
	}
	adj := map[string]float64{}
	for _, k := range g.k("avLst").all() {
		if v, ok := strings.CutPrefix(k.a("fmla"), "val "); ok && len(adj) < 16 {
			if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil && !math.IsNaN(f) {
				adj[k.a("name")] = min(max(f, -1e8), 1e8)
			}
		}
	}
	paths, inset = pvPreset(name, w, h, func(i int, def float64) float64 {
		if v, ok := adj["adj"+strconv.Itoa(i)]; ok {
			return v
		}
		if v, ok := adj["adj"]; ok && i == 1 {
			return v
		}
		return def
	})
	if paths == nil {
		return []pvPath{{d: pvPoly(0, 0, w, 0, w, h, 0, h)}}, inset, true
	}
	return paths, inset, false
}

func pvPreset(name string, w, h float64, adj func(int, float64) float64) ([]pvPath, [4]float64) {
	s := min(w, h)
	none := [4]float64{}
	one := func(d string) []pvPath { return []pvPath{{d: d}} }
	open := func(p *pvPen) []pvPath { return []pvPath{{d: p.b.String(), noFill: true}} }
	both := func(p *pvPen) []pvPath { // open, and filled as if it weren't
		return []pvPath{{d: p.b.String() + "Z", noStroke: true}, {d: p.b.String(), noFill: true}}
	}
	of := func(i int, def, most float64) float64 { return min(max(adj(i, def), 0), most) / 1e5 }
	even := func(v float64) [4]float64 { return [4]float64{v, v, v, v} }
	pen := &pvPen{}
	switch name {
	// boxes
	case "roundRect", "flowChartAlternateProcess", "plaque":
		r := of(1, 16667, 5e4) * s
		return one(pvCorners(w, h, false, [4]float64{r, r, r, r})), [4]float64{.29 * r / w, .29 * r / h, .29 * r / w, .29 * r / h}
	case "flowChartTerminator":
		return one(pvCorners(w, h, false, [4]float64{s, s, s, s})), even(.08)
	case "round1Rect":
		return one(pvCorners(w, h, false, [4]float64{0, of(1, 16667, 5e4) * s, 0, 0})), none
	case "round2SameRect":
		a, b := of(1, 16667, 5e4)*s, of(2, 0, 5e4)*s
		return one(pvCorners(w, h, false, [4]float64{a, a, b, b})), none
	case "round2DiagRect":
		a, b := of(1, 16667, 5e4)*s, of(2, 0, 5e4)*s
		return one(pvCorners(w, h, false, [4]float64{a, b, a, b})), none
	case "flowChartPunchedCard":
		return one(pvCorners(w, h, true, [4]float64{.2 * s, 0, 0, 0})), none
	case "snip1Rect":
		return one(pvCorners(w, h, true, [4]float64{0, of(1, 16667, 5e4) * s, 0, 0})), none
	case "snip2SameRect":
		a, b := of(1, 16667, 5e4)*s, of(2, 0, 5e4)*s
		return one(pvCorners(w, h, true, [4]float64{a, a, b, b})), none
	case "snip2DiagRect":
		a, b := of(1, 0, 5e4)*s, of(2, 16667, 5e4)*s
		return one(pvCorners(w, h, true, [4]float64{a, b, a, b})), none
	case "octagon":
		r := of(1, 29289, 5e4) * s
		return one(pvCorners(w, h, true, [4]float64{r, r, r, r})), even(.1)
	case "frame":
		t := of(1, 12500, 5e4) * s
		return one(pvPoly(0, 0, w, 0, w, h, 0, h) + pvPoly(t, t, t, h-t, w-t, h-t, w-t, t)), none
	case "corner":
		a, b := of(1, 5e4, 1e5)*s, of(2, 5e4, 1e5)*s
		return one(pvPoly(0, 0, b, 0, b, h-a, w, h-a, w, h, 0, h)), none
	case "foldedCorner":
		r := of(1, 16667, 5e4) * s
		return []pvPath{{d: pvPoly(0, 0, w, 0, w, h-r, w-r, h, 0, h)}, {d: pvPoly(w-r, h, w-r*.8, h-r*.8, w, h-r), dark: .2}}, [4]float64{0, 0, 0, r / h}
	case "flowChartPredefinedProcess":
		return []pvPath{{d: pvPoly(0, 0, w, 0, w, h, 0, h)}, {d: pen.move(w/8, 0).line(w/8, h).move(w*7/8, 0).line(w*7/8, h).b.String(), noFill: true}}, [4]float64{.125, 0, .125, 0}
	// round ones
	case "ellipse", "flowChartConnector", "flowChartOr", "flowChartSummingJunction", "smileyFace", "teardrop":
		return one(pvOval(0, 0, w, h)), even(.146)
	case "donut", "noSmoking":
		t := of(1, 25000, 5e4) * s
		in := (&pvPen{}).move(t, h/2).arc(w/2-t, h/2-t, 180, -360).end().b.String()
		if name == "noSmoking" { // and a bar across
			var xy []float64
			for _, deg := range []float64{205, 245, 25, 65} {
				sin, cos := math.Sincos(deg * math.Pi / 180)
				xy = append(xy, w/2+(w/2-t)*cos, h/2+(h/2-t)*sin)
			}
			in += pvPoly(xy...)
		}
		return one(pvOval(0, 0, w, h) + in), even(.146)
	case "moon":
		a := of(1, 5e4, 875e2)
		return one(pen.move(w, 0).arc(w, h/2, 270, -180).arc(w*(1-a), h/2, 90, 180).end().b.String()), [4]float64{.1, .2, 1 - a, .2}
	case "pie", "arc", "chord":
		from, to := adj(1, map[string]float64{"pie": 0, "arc": 162e5, "chord": 27e5}[name])/6e4, adj(2, map[string]float64{"pie": 162e5, "arc": 0, "chord": 162e5}[name])/6e4
		by := math.Mod(to-from+720, 360)
		sin, cos := math.Sincos(from * math.Pi / 180)
		t := math.Atan2(w*sin, h*cos)
		pen.move(w/2+w/2*math.Cos(t), h/2+h/2*math.Sin(t)).arc(w/2, h/2, from, by)
		edge := pen.b.String()
		switch name {
		case "pie":
			return one(pen.line(w/2, h/2).end().b.String()), even(.146)
		case "chord":
			return one(pen.end().b.String()), even(.146)
		}
		return []pvPath{{d: pen.line(w/2, h/2).end().b.String(), noStroke: true}, {d: edge, noFill: true}}, none
	case "blockArc":
		from, to, t := adj(1, 108e5)/6e4, adj(2, 0)/6e4, of(3, 25000, 5e4)*s
		by := math.Mod(to-from+720, 360)
		at := func(rx, ry, deg float64) (float64, float64) {
			sin, cos := math.Sincos(deg * math.Pi / 180)
			return w/2 + rx*cos, h/2 + ry*sin
		}
		x, y := at(w/2, h/2, from)
		pen.move(x, y).arc(w/2, h/2, from, by)
		x, y = at(w/2-t, h/2-t, to)
		return one(pen.line(x, y).arc(w/2-t, h/2-t, to, -by).end().b.String()), none
	case "can", "flowChartMagneticDisk":
		r := of(1, 25000, 5e4) * s / 2
		pen.move(0, r).line(0, h-r).arc(w/2, r, 180, -180).line(w, r).arc(w/2, r, 0, 180)
		return []pvPath{{d: pen.end().b.String()}, {d: pvOval(0, 0, w, 2*r), dark: -.2}}, [4]float64{0, 2 * r / h, 0, 0}
	case "cube":
		t := of(1, 25000, 1e5) * s
		return []pvPath{{d: pvPoly(0, t, w-t, t, w-t, h, 0, h)}, {d: pvPoly(0, t, t, 0, w, 0, w-t, t), dark: -.2}, {d: pvPoly(w-t, t, w, 0, w, h-t, w-t, h), dark: .2}},
			[4]float64{0, t / h, t / w, 0}
	case "flowChartDelay":
		return one(pen.move(0, 0).line(w/2, 0).arc(w/2, h/2, 270, 180).line(0, h).end().b.String()), none
	case "cloud", "cloudCallout":
		// bumps around the box, each one from where the last one ended
		pen.move(w*.09, h*.36)
		for _, b := range [][6]float64{{.05, .1, .27, 0, .33, .12}, {.38, -.02, .52, 0, .55, .09}, {.62, -.03, .75, 0, .76, .1}, {.9, .02, .98, .2, .91, .33},
			{1.03, .42, 1.02, .66, .87, .7}, {.86, .86, .7, .93, .6, .84}, {.55, 1.02, .38, 1.02, .34, .88}, {.2, .97, .06, .84, .1, .7}, {-.03, .62, -.02, .42, .09, .36}} {
			pen.curve(b[0]*w, b[1]*h, b[2]*w, b[3]*h, b[4]*w, b[5]*h)
		}
		return one(pen.end().b.String()), even(.12)
	case "heart":
		pen.move(w/2, h/4).curve(w*.6, -h*.1, w*1.1, h*.1, w*.96, h*.42).line(w/2, h).line(w*.04, h*.42)
		return one(pen.curve(-w*.1, h*.1, w*.4, -h*.1, w/2, h/4).end().b.String()), even(.17)
	// corners
	case "triangle", "flowChartExtract":
		a := of(1, 5e4, 1e5)
		return one(pvPoly(0, h, a*w, 0, w, h)), [4]float64{a / 2, .5, (1 - a) / 2, 0}
	case "flowChartMerge":
		return one(pvPoly(0, 0, w, 0, w/2, h)), [4]float64{.25, 0, .25, .5}
	case "rtTriangle":
		return one(pvPoly(0, h, 0, 0, w, h)), [4]float64{.083, .583, .417, .083}
	case "diamond", "flowChartDecision":
		return one(pvPoly(0, h/2, w/2, 0, w, h/2, w/2, h)), even(.25)
	case "parallelogram", "flowChartInputOutput":
		a := of(1, map[bool]float64{true: 25000, false: 2e4 * w / s}[name == "parallelogram"], 1e5*w/s) * s
		return one(pvPoly(0, h, a, 0, w, 0, w-a, h)), [4]float64{a / w / 2, .08, a / w / 2, .08}
	case "trapezoid":
		a := of(1, 25000, 5e4*w/s) * s
		return one(pvPoly(0, h, a, 0, w-a, 0, w, h)), [4]float64{a / w / 1.5, .1, a / w / 1.5, 0}
	case "flowChartManualOperation":
		return one(pvPoly(0, 0, w, 0, w*.8, h, w*.2, h)), [4]float64{.2, 0, .2, 0}
	case "flowChartManualInput":
		return one(pvPoly(0, h/5, w, 0, w, h, 0, h)), [4]float64{0, .2, 0, 0}
	case "flowChartOffpageConnector":
		return one(pvPoly(0, 0, w, 0, w, h*.8, w/2, h, 0, h*.8)), [4]float64{0, 0, 0, .2}
	case "hexagon", "flowChartPreparation":
		a := of(1, map[bool]float64{true: 25000, false: 2e4 * w / s}[name == "hexagon"], 5e4*w/s) * s
		return one(pvPoly(0, h/2, a, 0, w-a, 0, w, h/2, w-a, h, a, h)), [4]float64{a / w / 2, .1, a / w / 2, .1}
	case "pentagon":
		return one(pvStar(w, h, 5, 1)), [4]float64{.19, .2, .19, 0}
	case "heptagon", "decagon", "dodecagon":
		return one(pvStar(w, h, map[string]int{"heptagon": 7, "decagon": 10, "dodecagon": 12}[name], 1)), even(.12)
	case "star4", "star5", "star6", "star7", "star8", "star10", "star12", "star16", "star24", "star32", "gear6", "gear9", "irregularSeal1", "irregularSeal2", "sun":
		n, def := 12, 37500.0
		if v, err := strconv.Atoi(strings.TrimPrefix(name, "star")); err == nil {
			n = v
		}
		if v := map[int]float64{4: 12500, 5: 19098, 6: 28868, 7: 34601, 10: 42533}[n]; v > 0 {
			def = v
		}
		in := .7
		if strings.HasPrefix(name, "star") {
			in = max(of(1, def, 5e4)*2, .01)
		}
		if n == 5 {
			return one(pvStar(w, h, n, in)), [4]float64{.31, .38, .31, .23}
		}
		return one(pvStar(w, h, n, in)), even(.5 - in*.35)
	case "plus", "mathPlus", "mathMinus", "mathEqual":
		if a := of(1, 25000, 5e4) * s; name == "plus" {
			return one(pvPoly(a, 0, w-a, 0, w-a, a, w, a, w, h-a, w-a, h-a, w-a, h, a, h, a, h-a, 0, h-a, 0, a, a, a)), [4]float64{0, a / h, 0, a / h}
		}
		m, t := .13*w, of(1, 23520, 1e5)*s/2
		switch bar := func(y float64) string { return pvPoly(m, y-t, w-m, y-t, w-m, y+t, m, y+t) }; name {
		case "mathMinus":
			return one(bar(h / 2)), none
		case "mathEqual":
			return one(bar(h/2-1.5*t) + bar(h/2+1.5*t)), none
		}
		n := .13 * h
		return one(pvPoly(m, h/2-t, w/2-t, h/2-t, w/2-t, n, w/2+t, n, w/2+t, h/2-t, w-m, h/2-t, w-m, h/2+t, w/2+t, h/2+t, w/2+t, h-n, w/2-t, h-n, w/2-t, h/2+t, m, h/2+t)), none
	case "lightningBolt":
		return one(pvPoly(w*.39, 0, w*.59, h*.28, w*.51, h*.31, w*.77, h*.56, w*.68, h*.6, w, h, w*.46, h*.69, w*.56, h*.63, w*.23, h*.46, w*.35, h*.4, 0, h*.18)), even(.35)
	// arrows
	case "homePlate":
		a := min(adj(1, 5e4)/1e5*s, w)
		return one(pvPoly(0, 0, w-a, 0, w, h/2, w-a, h, 0, h)), [4]float64{0, 0, a / w / 2, 0}
	case "chevron":
		a := min(max(adj(1, 5e4), 0)/1e5*s, w)
		return one(pvPoly(0, 0, w-a, 0, w, h/2, w-a, h, 0, h, a, h/2)), [4]float64{a / w * .9, 0, a / w * .9, 0}
	case "rightArrow", "leftArrow", "stripedRightArrow", "notchedRightArrow", "leftRightArrow":
		t, a := (1-of(1, 5e4, 1e5))/2*h, min(max(adj(2, 5e4), 0)/1e5*s, w)
		switch name {
		case "leftArrow":
			return one(pvPoly(w, t, a, t, a, 0, 0, h/2, a, h, a, h-t, w, h-t)), [4]float64{a / w / 2, t / h, 0, t / h}
		case "leftRightArrow":
			a = min(a, w/2)
			return one(pvPoly(0, h/2, a, 0, a, t, w-a, t, w-a, 0, w, h/2, w-a, h, w-a, h-t, a, h-t, a, h)), [4]float64{a / w / 2, t / h, a / w / 2, t / h}
		case "notchedRightArrow":
			return one(pvPoly(0, t, w-a, t, w-a, 0, w, h/2, w-a, h, w-a, h-t, 0, h-t, a*(h/2-t)/(h/2), h/2)), [4]float64{a / w / 2, t / h, a / w / 2, t / h}
		}
		return one(pvPoly(0, t, w-a, t, w-a, 0, w, h/2, w-a, h, w-a, h-t, 0, h-t)), [4]float64{0, t / h, a / w / 2, t / h}
	case "upArrow", "downArrow", "upDownArrow":
		t, a := (1-of(1, 5e4, 1e5))/2*w, min(max(adj(2, 5e4), 0)/1e5*s, h)
		switch name {
		case "upArrow":
			return one(pvPoly(t, h, t, a, 0, a, w/2, 0, w, a, w-t, a, w-t, h)), [4]float64{t / w, a / h / 2, t / w, 0}
		case "upDownArrow":
			a = min(a, h/2)
			return one(pvPoly(w/2, 0, w, a, w-t, a, w-t, h-a, w, h-a, w/2, h, 0, h-a, t, h-a, t, a, 0, a)), [4]float64{t / w, a / h / 2, t / w, a / h / 2}
		}
		return one(pvPoly(t, 0, t, h-a, 0, h-a, w/2, h, w, h-a, w-t, h-a, w-t, 0)), [4]float64{t / w, 0, t / w, a / h / 2}
	case "bentUpArrow":
		t := s / 4
		return one(pvPoly(0, h-t, w-1.5*t, h-t, w-1.5*t, t, w-2*t, t, w-t, 0, w, t, w-t/2, t, w-t/2, h, 0, h)), none
	// speech bubbles
	case "wedgeRectCallout", "wedgeRoundRectCallout", "wedgeEllipseCallout", "borderCallout1":
		if name == "borderCallout1" {
			y0, x0, y1, x1 := adj(1, 18750)/1e5*h, adj(2, -8333)/1e5*w, adj(3, 112500)/1e5*h, adj(4, -38333)/1e5*w
			return []pvPath{{d: pvPoly(0, 0, w, 0, w, h, 0, h)}, {d: pen.move(x0, y0).line(x1, y1).b.String(), noFill: true}}, none
		}
		x, y := w/2+adj(1, -20833)/1e5*w, h/2+adj(2, 62500)/1e5*h
		return one(pvBubble(name, w, h, x, y, of(3, 16667, 5e4)*s)), map[bool][4]float64{true: even(.146)}[name == "wedgeEllipseCallout"]
	case "flowChartDocument":
		pen.move(0, 0).line(w, 0, w, h*.8)
		return one(pen.curve(w/2, h*.8, w/2, h*1.1, 0, h*.93).end().b.String()), [4]float64{0, 0, 0, .2}
	case "wave", "flowChartPunchedTape":
		pen.move(0, h*.12).curve(w*.33, -h*.28, w*.67, h*.52, w, h*.12).line(w, h*.88)
		return one(pen.curve(w*.67, h*1.28, w*.33, h*.48, 0, h*.88).end().b.String()), [4]float64{0, .25, 0, .25}
	// lines
	case "line", "straightConnector1":
		return open(pen.move(0, 0).line(w, h)), none
	case "lineInv":
		return open(pen.move(0, h).line(w, 0)), none
	case "bentConnector2":
		return open(pen.move(0, 0).line(w, 0, w, h)), none
	case "bentConnector3":
		x := adj(1, 5e4) / 1e5 * w
		return open(pen.move(0, 0).line(x, 0, x, h, w, h)), none
	case "bentConnector4":
		x, y := adj(1, 5e4)/1e5*w, adj(2, 5e4)/1e5*h
		return open(pen.move(0, 0).line(x, 0, x, y, w, y, w, h)), none
	case "bentConnector5":
		x, y, x2 := adj(1, 5e4)/1e5*w, adj(2, 5e4)/1e5*h, adj(3, 5e4)/1e5*w
		return open(pen.move(0, 0).line(x, 0, x, y, x2, y, x2, h, w, h)), none
	case "curvedConnector2":
		return open(pen.move(0, 0).curve(w/2, 0, w, h/2, w, h)), none
	case "curvedConnector3", "curvedConnector4", "curvedConnector5":
		x := adj(1, 5e4) / 1e5 * w
		return open(pen.move(0, 0).curve(x/2, 0, x, h/4, x, h/2).curve(x, h*.75, (x+w)/2, h, w, h)), none
	case "leftBracket", "rightBracket", "bracketPair", "leftBrace", "rightBrace", "bracePair":
		left := func(w float64) {
			if strings.Contains(name, "race") {
				r := min(of(1, 8333, 25000)*s, w/2)
				pen.move(w, 0).arc(w/2, r, 270, -90).line(w/2, h/2-r).arc(w/2, r, 0, 90).arc(w/2, r, 270, 90).line(w/2, h-r).arc(w/2, r, 180, -90)
				return
			}
			r := min(of(1, 16667, 5e4)*s, h/2)
			pen.move(w, 0).arc(w, r, 270, -90).line(0, h-r).arc(w, r, 180, -90)
		}
		right := func(at, w float64) {
			if strings.Contains(name, "race") {
				r := min(of(1, 8333, 25000)*s, w/2)
				pen.move(at, 0).arc(w/2, r, 270, 90).line(at+w/2, h/2-r).arc(w/2, r, 180, -90).arc(w/2, r, 270, -90).line(at+w/2, h-r).arc(w/2, r, 0, 90)
				return
			}
			r := min(of(1, 16667, 5e4)*s, h/2)
			pen.move(at, 0).arc(w, r, 270, 90).line(at+w, h-r).arc(w, r, 0, 90)
		}
		switch {
		case strings.HasPrefix(name, "left"):
			left(w)
		case strings.HasPrefix(name, "right"):
			right(0, w)
		default:
			t := min(.17*s, w/2)
			left(t)
			right(w-t, t)
			return open(pen), none
		}
		return both(pen), none
	}
	return nil, none
}

// pvBubble is a box or an ellipse with a point at x, y.
func pvBubble(name string, w, h, x, y, r float64) string {
	if name == "wedgeEllipseCallout" {
		to := math.Atan2((y-h/2)*w, (x-w/2)*h) * 180 / math.Pi
		sin, cos := math.Sincos((to + 10) * math.Pi / 180)
		p := (&pvPen{}).move(w/2+w/2*cos, h/2+h/2*sin)
		seen := math.Atan2(h*sin, w*cos) * 180 / math.Pi
		sin, cos = math.Sincos((to - 10) * math.Pi / 180)
		last := math.Atan2(h*sin, w*cos) * 180 / math.Pi
		return p.arc(w/2, h/2, seen, math.Mod(last-seen+720, 360)).line(x, y).end().b.String()
	}
	if name != "wedgeRoundRectCallout" {
		r = 0
	}
	// the point grows out of the side it is farthest beyond
	dx, dy := (x-w/2)/w, (y-h/2)/h
	side := 0 // top
	switch {
	case math.Abs(dy) >= math.Abs(dx) && dy > 0:
		side = 2
	case math.Abs(dy) >= math.Abs(dx):
	case dx > 0:
		side = 1
	default:
		side = 3
	}
	from, to := .583, .833
	if side%2 == 0 && dx < 0 || side%2 == 1 && dy < 0 {
		from, to = .167, .417
	}
	p := (&pvPen{}).move(r, 0)
	if side == 0 {
		p.line(w*from, 0, x, y, w*to, 0)
	}
	p.line(w-r, 0).arc(r, r, 270, 90)
	if side == 1 {
		p.line(w, h*from, x, y, w, h*to)
	}
	p.line(w, h-r).arc(r, r, 0, 90)
	if side == 2 {
		p.line(w*to, h, x, y, w*from, h)
	}
	p.line(r, h).arc(r, r, 90, 90)
	if side == 3 {
		p.line(0, h*to, x, y, 0, h*from)
	}
	return p.line(0, r).arc(r, r, 180, 90).end().b.String()
}
