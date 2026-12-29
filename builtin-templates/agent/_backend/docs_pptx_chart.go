// docs_pptx_chart.go — a slide's bar, line, area and pie charts as SVG
// (D442), drawn from the values the deck keeps beside each chart (the
// workbook in it isn't opened). It is a likeness, not PowerPoint's layout:
// the series in their colours, the axes with round steps, the categories,
// a legend, a title, values where the chart shows them. Any other kind of
// chart is a box that says so.
package main

import (
	"fmt"
	"html"
	"math"
	"strconv"
	"strings"
)

const (
	pvMaxPoints = 4000 // of all series of a chart: more is a box
	pvMaxSeries = 100
)

type pvSeries struct {
	name   string
	cats   []string
	vals   []float64 // NaN: none
	code   string    // their number format
	ink    pvColor
	points map[int]pvColor
	plain  bool   // a pie in one colour
	line   pvLine // of a line chart
	mark   bool
	smooth bool
	labels pvLabels
	own    map[int]pvLabels // of single marks that have their own
}

// pvLabels are what is written beside a series' marks.
type pvLabels struct {
	value, share, cat, series bool
	text                      string // in place of all of these
	where                     string
	size                      float64
	ink                       pvColor
	code                      string
}

type pvAxis struct {
	n            *pvNode
	lo, hi, step float64
	right        bool
	code         string
	used         bool
	size         float64 // of its numbers
	ink          pvColor
}

func (a *pvAxis) at(v float64) float64 { return (v - a.lo) / (a.hi - a.lo) }
func (a *pvAxis) hidden() bool         { return a.n == nil || xmlTrue(a.n.k("delete").a("val")) }

// pvChart is one chart being drawn, in points.
type pvChart struct {
	s       *pvSlide
	b       strings.Builder
	size    float64
	ink     pvColor
	grid    pvColor
	x, y    float64 // what is left of the box for the plot
	w, h    float64
	entries []pvEntry
	dates   string // the categories' number format, where their axis has one
}

type pvEntry struct {
	name string
	c    pvColor
	line bool
}

func pvWide(s string, size float64) float64 { return float64(runeLen(s)) * size * .54 }

func (c *pvChart) text(x, y float64, anchor, s string, size float64, ink pvColor, more string) {
	fmt.Fprintf(&c.b, `<text x="%s" y="%s" font-size="%s" fill="%s" text-anchor="%s"%s>%s</text>`, pvNum(x), pvNum(y), pvNum(size), ink.css(), anchor, more, html.EscapeString(s))
}

// chart draws a <c:chartSpace>; "": nothing here draws it.
func (s *pvSlide) chart(n *pvNode, w, h float64) string {
	ch := n.k("chart")
	plot := ch.k("plotArea")
	if plot == nil || w < 20 || h < 20 {
		return ""
	}
	l := s.look
	c := &pvChart{s: s, size: 10, ink: l.named("tx1"), w: w, h: h}
	c.style(n.k("txPr"), &c.size, &c.ink)
	c.grid = pvMix(l.named("bg1"), l.named("tx1"), .15)
	if f := l.paint(n.k("spPr"), "", pvPaint{}, pvColor{}); f.kind == 's' || f.kind == 'g' {
		fmt.Fprintf(&c.b, `<path d="%s" fill="%s"/>`, pvPoly(0, 0, w, 0, w, h, 0, h), s.d.svgFill(f))
	}

	type group struct {
		n      *pvNode
		kind   string
		series []*pvSeries
		axis   *pvAxis
	}
	var groups []*group
	axes := map[string]*pvAxis{}
	var order []*pvAxis
	var cat *pvNode
	points, all := 0, 0
	for _, k := range plot.kids {
		if f := k.k("numFmt"); (k.name == "catAx" || k.name == "dateAx") && f != nil && !xmlTrue(f.a("sourceLinked")) && f.a("formatCode") != "General" && c.dates == "" {
			c.dates = f.a("formatCode")
		}
	}
	for _, k := range plot.kids {
		switch kind := strings.Replace(k.name, "3D", "", 1); kind {
		case "barChart", "lineChart", "areaChart", "pieChart", "doughnutChart", "ofPieChart":
			g := &group{n: k, kind: strings.TrimSuffix(kind, "Chart")}
			for _, x := range k.kids {
				if x.name == "ser" {
					r := c.series(x, k, all, g.kind)
					all++
					if points += len(r.vals) + len(r.cats)/8; points > pvMaxPoints || all > pvMaxSeries {
						return ""
					}
					g.series = append(g.series, r)
				}
			}
			if len(g.series) > 0 {
				groups = append(groups, g)
			}
		case "valAx":
			a := &pvAxis{n: k}
			axes[k.k("axId").a("val")] = a
			order = append(order, a)
		case "catAx", "dateAx":
			if cat == nil {
				cat = k
			}
		case "scatterChart", "bubbleChart", "radarChart", "surfaceChart", "stockChart":
			return ""
		}
	}
	if all == 0 {
		return ""
	}
	c.x, c.y, c.w, c.h = 6, 6, w-12, h-12
	c.title(ch.k("title"), groups[0].series)
	pie := groups[0].kind == "pie" || groups[0].kind == "doughnut" || groups[0].kind == "ofPie"
	if pie {
		first := groups[0].series[0]
		for i := range first.vals {
			c.entries = append(c.entries, pvEntry{name: first.cat(i), c: c.slice(first, i)})
		}
	} else {
		for _, g := range groups {
			for _, r := range g.series {
				c.entries = append(c.entries, pvEntry{r.name, r.ink, g.kind == "line"})
			}
		}
	}
	c.legend(ch.k("legend"))
	if pie {
		c.pie(groups[0].n, groups[0].kind, groups[0].series)
		return c.svg(w, h)
	}

	flat := false // bars that lie
	cats := 1
	var labels *pvSeries
	for _, g := range groups {
		for _, id := range g.n.kids {
			if id.name == "axId" && g.axis == nil {
				g.axis = axes[id.a("val")]
			}
		}
		if g.axis == nil {
			g.axis = &pvAxis{}
			order = append(order, g.axis)
		}
		g.axis.used = true
		flat = flat || g.kind == "bar" && g.n.k("barDir").a("val") == "bar"
		for _, r := range g.series {
			if cats = max(cats, len(r.vals)); labels == nil && len(r.cats) > 0 {
				labels = r
			}
		}
	}
	if cats*all > 4*pvMaxPoints { // (few values far apart)
		return ""
	}
	name := func(i int) string {
		if labels == nil {
			return strconv.Itoa(i + 1)
		}
		return labels.cat(i)
	}
	var used []*pvAxis
	for _, a := range order {
		if !a.used {
			continue
		}
		lo, hi := math.Inf(1), math.Inf(-1)
		share := false
		for _, g := range groups {
			if g.axis != a {
				continue
			}
			how := g.n.k("grouping").a("val")
			share = share || how == "percentStacked"
			for i := range cats {
				up, down := 0.0, 0.0
				for _, r := range g.series {
					v := r.val(i)
					if a.code == "" {
						a.code = r.code
					}
					switch {
					case math.IsNaN(v):
						continue
					case how == "stacked" || how == "percentStacked":
						up, down = up+max(v, 0), down+min(v, 0)
						v = up
						lo = min(lo, down)
					}
					lo, hi = min(lo, v), max(hi, v)
				}
			}
		}
		if share {
			lo, hi = map[bool]float64{true: -1, false: 0}[lo < 0], 1
			a.code = "0%"
		}
		if f := a.n.k("numFmt"); f != nil && !xmlTrue(f.a("sourceLinked")) {
			a.code = f.a("formatCode")
		}
		a.size, a.ink = c.size, c.ink
		c.style(a.n.k("txPr"), &a.size, &a.ink)
		a.scale(lo, hi, c.h/(a.size*2.2), share)
		if flat { // as many steps as their numbers have room beside each other
			names, size, ink := 0.0, c.size, c.ink
			c.style(cat.k("txPr"), &size, &ink)
			for i := range cats {
				names = max(names, pvWide(name(i), size))
			}
			wide := max(pvWide(pvFormat(a.hi, a.code), a.size), pvWide(pvFormat(a.lo, a.code), a.size)) + a.size
			a.scale(lo, hi, (c.w-min(names, c.w*.4)-size)/wide, share)
		}
		a.right = len(used) > 0
		if used = append(used, a); len(used) == 2 {
			break
		}
	}
	for _, g := range groups {
		if g.axis.hi == 0 && g.axis.lo == 0 { // (a third axis: on the first one's scale)
			g.axis = used[0]
		}
	}
	c.axes(used, cat, cats, flat, name)
	turned := cat.k("scaling", "orientation").a("val") == "maxMin"
	place := func(a *pvAxis, at, v float64) (x, y float64) { // at: in categories from the first one's side
		p := at / float64(cats)
		if flat {
			if !turned {
				p = 1 - p
			}
			return c.x + a.at(v)*c.w, c.y + p*c.h
		}
		if turned {
			p = 1 - p
		}
		return c.x + p*c.w, c.y + c.h - a.at(v)*c.h
	}
	for _, kind := range []string{"area", "bar", "line"} {
		for _, g := range groups {
			if g.kind != kind {
				continue
			}
			put := func(at, v float64) (float64, float64) { return place(g.axis, at, v) }
			if kind == "bar" {
				c.bars(g.n, g.series, g.axis, cats, flat, put)
			} else {
				c.lines(g.n, g.series, g.axis, cats, kind == "area", put)
			}
		}
	}
	return c.svg(w, h)
}

func (c *pvChart) svg(w, h float64) string {
	return `<svg class="g ` + c.s.d.font(c.s.look, "+mn-lt") + `" role="img" aria-label="Chart" viewBox="0 0 ` + pvNum(w) + " " + pvNum(h) + `">` + c.b.String() + "</svg>"
}

// style reads a <c:txPr> or a title's rich text.
func (c *pvChart) style(n *pvNode, size *float64, ink *pvColor) {
	for _, p := range n.all() {
		if p.name != "p" {
			continue
		}
		ch := pvChar{size: *size, color: *ink}
		c.s.look.char(&ch, p.k("pPr", "defRPr"))
		c.s.look.char(&ch, p.k("r", "rPr"))
		*size, *ink = ch.size, ch.color
		return
	}
}

func (c *pvChart) series(n, group *pvNode, i int, kind string) *pvSeries {
	l := c.s.look
	r := &pvSeries{points: map[int]pvColor{}, own: map[int]pvLabels{}}
	cache := func(n *pvNode) *pvNode {
		for _, p := range [][]string{{"numRef", "numCache"}, {"strRef", "strCache"}, {"multiLvlStrRef", "multiLvlStrCache", "lvl"}, {"numLit"}, {"strLit"}} {
			if k := n.k(p...); k != nil {
				return k
			}
		}
		return nil
	}
	if tx := n.k("tx"); tx != nil {
		if r.name = string(tx.k("v").textOf()); r.name == "" {
			r.name = string(cache(tx).k("pt", "v").textOf())
		}
	}
	r.name = orStr(r.name, "Series "+strconv.Itoa(i+1))
	read := func(from *pvNode, put func(int, string)) {
		for _, p := range from.all() {
			if at := int(p.f("idx", 0)); p.name == "pt" && at >= 0 && at <= pvMaxPoints {
				put(at, string(p.k("v").textOf()))
			}
		}
	}
	vals := cache(n.k("val"))
	r.code = string(vals.k("formatCode").textOf())
	read(vals, func(at int, v string) {
		f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err != nil || math.IsInf(f, 0) || math.Abs(f) > 1e15 {
			return
		}
		for len(r.vals) <= at {
			r.vals = append(r.vals, math.NaN())
		}
		r.vals[at] = f
	})
	r.labels = c.labels(pvOr(n.k("dLbls"), group.k("dLbls")), pvLabels{size: c.size, ink: c.ink, code: r.code})
	for _, k := range n.k("dLbls").all() {
		if at := int(k.val("idx", -1)); k.name == "dLbl" && at >= 0 {
			r.own[at] = c.labels(k, r.labels)
		}
	}
	cats := cache(n.k("cat"))
	code := string(cats.k("formatCode").textOf())
	if code != "" {
		code = orStr(c.dates, code)
	}
	read(cats, func(at int, v string) {
		for len(r.cats) <= at {
			r.cats = append(r.cats, "")
		}
		if f, err := strconv.ParseFloat(v, 64); err == nil && code != "" && math.Abs(f) < 1e15 {
			v = pvFormat(f, code)
		}
		if runeLen(v) > 60 {
			v = string([]rune(v)[:59]) + "…"
		}
		r.cats[at] = v
	})

	if v := group.k("varyColors"); v != nil {
		r.plain = !xmlTrue(orStr(v.a("val"), "1"))
	}
	idx := int(min(max(n.k("idx").f("val", float64(i)), 0), 1e6))
	r.ink = c.accent(idx)
	pr := n.k("spPr")
	from := pr
	if kind == "line" {
		from = pr.k("ln")
		mark := n.k("marker")
		r.mark = group.k("marker") != nil && mark.k("symbol").a("val") != "none" || mark != nil && mark.k("symbol").a("val") != "none"
		r.smooth = xmlTrue(orStr(n.k("smooth").a("val"), "1")) // (a curve unless it says no)
	}
	if f := l.paint(from, "", pvPaint{}, pvColor{}); f.kind == 's' || f.kind == 'g' {
		r.ink = f.flat()
	}
	if kind == "line" {
		r.line = l.line(from, "", pvLine{w: 2.25, p: pvSolid(r.ink)}, pvColor{})
		r.line.w, r.line.joins = min(r.line.w, 20), "round"
	}
	for _, p := range n.kids {
		if p.name == "dPt" {
			if f := l.paint(p.k("spPr"), "", pvPaint{}, pvColor{}); f.kind == 's' || f.kind == 'g' {
				r.points[int(p.k("idx").f("val", 0))] = f.flat()
			}
		}
	}
	return r
}

func (r *pvSeries) val(i int) float64 {
	if i < len(r.vals) {
		return r.vals[i]
	}
	return math.NaN()
}

func (r *pvSeries) cat(i int) string {
	if i < len(r.cats) {
		return r.cats[i]
	}
	if len(r.cats) > 0 {
		return ""
	}
	return strconv.Itoa(i + 1)
}

// accent is the colour of the i-th series where the chart says none.
func (c *pvChart) accent(i int) pvColor {
	a := c.s.look.named("accent" + strconv.Itoa(i%6+1))
	switch i / 6 % 3 {
	case 1:
		a = a.changed("lumMod", .6)
	case 2:
		a = a.changed("lumMod", .8).changed("lumOff", .2)
	}
	return a
}

func (c *pvChart) slice(r *pvSeries, i int) pvColor {
	if p, ok := r.points[i]; ok {
		return p
	}
	if r.plain {
		return r.ink
	}
	return c.accent(i)
}

// scale chooses an axis' ends and its step: round numbers, about n of them.
func (a *pvAxis) scale(lo, hi, n float64, share bool) {
	if lo > hi {
		lo, hi = 0, 1
	}
	s := a.n.k("scaling")
	fixLo, fixHi := s.k("min") != nil, s.k("max") != nil
	if !share {
		if d := hi - lo; lo >= 0 && (hi == lo || d/hi > 1.0/6) {
			lo = 0
		} else if hi <= 0 && (hi == lo || d/-lo > 1.0/6) {
			hi = 0
		} else if lo > 0 {
			lo -= d / 2
		}
		if hi > 0 && lo <= 0 || hi != 0 {
			hi += (hi - lo) * .05
		}
		if lo < 0 {
			lo -= (hi - lo) * .05
		}
	}
	lo, hi = s.val("min", lo), s.val("max", hi)
	if !(hi > lo) {
		hi = lo + 1
	}
	rough := (hi - lo) / min(max(n, 2), 10)
	e := math.Pow(10, math.Floor(math.Log10(rough)))
	step := 10 * e
	for _, m := range []float64{1, 2, 5} {
		if m*e >= rough*.999 {
			step = m * e
			break
		}
	}
	if v := a.n.k("majorUnit").f("val", 0); v > 0 && (hi-lo)/v <= 50 {
		step = v
	}
	if !fixLo {
		lo = math.Floor(lo/step+1e-9) * step
	}
	if !fixHi {
		hi = math.Ceil(hi/step-1e-9) * step
	}
	a.lo, a.hi, a.step = lo, hi, step
}

// titleLines are the words of a <c:title>, at most four lines, and its look.
func (c *pvChart) titleLines(n *pvNode, size float64) (lines []string, _ float64, ink pvColor, bold string) {
	rich, ink := n.k("tx", "rich"), c.ink
	c.style(pvOr(rich, n.k("txPr")), &size, &ink)
	look := pvChar{bold: true} // (as titles are where they don't say)
	c.s.look.char(&look, pvOr(rich, n.k("txPr")).k("p", "pPr", "defRPr"))
	c.s.look.char(&look, rich.k("p", "r", "rPr"))
	if look.bold {
		bold = ` font-weight="700"`
	}
	for _, p := range rich.all() {
		if p.name == "p" && len(lines) < 4 {
			var b strings.Builder
			for _, r := range p.kids {
				if b.Len() < 1000 {
					b.Write(r.k("t").textOf())
				}
			}
			if line := strings.TrimSpace(b.String()); line != "" {
				lines = append(lines, line)
			}
		}
	}
	return lines, size, ink, bold
}

func (c *pvChart) title(n *pvNode, series []*pvSeries) {
	if n == nil {
		return
	}
	lines, size, ink, bold := c.titleLines(n, c.size*1.2)
	if len(lines) == 0 {
		if len(series) != 1 {
			return
		}
		lines = []string{series[0].name}
	}
	size = min(size, c.h/6)
	for _, line := range lines {
		if most := int(c.w / size / .5); runeLen(line) > most {
			line = string([]rune(line)[:max(most-1, 1)]) + "…"
		}
		c.text(c.x+c.w/2, c.y+size*.9, "middle", line, size, ink, bold)
		c.y, c.h = c.y+size*1.25, c.h-size*1.25
	}
	c.y, c.h = c.y+size*.3, c.h-size*.3
}

// axisTitle writes what an axis is of along its side of the plot: under it,
// at its left, or at its right.
func (c *pvChart) axisTitle(n *pvNode, under, right bool) {
	lines, size, ink, more := c.titleLines(n.k("title"), c.size)
	if size = min(size, c.h/8, c.w/8); len(lines) == 0 || xmlTrue(n.k("delete").a("val")) {
		return
	}
	s := strings.Join(lines, " ")
	if most := int(map[bool]float64{true: c.w, false: c.h}[under] / size / .5); runeLen(s) > most {
		s = string([]rune(s)[:max(most-1, 1)]) + "…"
	}
	x, y := c.x+c.w/2, c.y+c.h-size*.3
	if under {
		c.h -= size * 1.5
	} else {
		x, y = c.x+size*.9, c.y+c.h/2
		if right {
			x = c.x + c.w - size*.3
		} else {
			c.x += size * 1.5
		}
		c.w -= size * 1.5
		more += fmt.Sprintf(` transform="rotate(-90 %s %s)"`, pvNum(x), pvNum(y))
	}
	c.text(x, y, "middle", s, size, ink, more)
}

func pvOr(a, b *pvNode) *pvNode {
	if a != nil {
		return a
	}
	return b
}

func (c *pvChart) legend(n *pvNode) {
	if n == nil || len(c.entries) == 0 {
		return
	}
	size, ink := c.size, c.ink
	c.style(n.k("txPr"), &size, &ink)
	size = min(size, c.h/8)
	key := size * .8
	draw := func(x, y float64, e pvEntry) {
		if e.line {
			fmt.Fprintf(&c.b, `<path d="M%s %sh%s" stroke="%s" stroke-width="2"/>`, pvNum(x), pvNum(y), pvNum(key*1.6), e.c.css())
		} else {
			fmt.Fprintf(&c.b, `<path d="%s" fill="%s"/>`, pvPoly(x+key*.4, y-key/2, x+key*1.4, y-key/2, x+key*1.4, y+key/2, x+key*.4, y+key/2), e.c.css())
		}
		c.text(x+key*2, y+size*.35, "start", e.name, size, ink, "")
	}
	for i := range c.entries {
		if e := &c.entries[i]; runeLen(e.name) > 32 {
			e.name = string([]rune(e.name)[:31]) + "…"
		}
	}
	switch pos := orStr(n.k("legendPos").a("val"), "r"); pos {
	case "t", "b":
		var rows [][]pvEntry
		var wide []float64
		for _, e := range c.entries {
			w := key*2 + pvWide(e.name, size) + size
			if i := len(rows) - 1; i < 0 || wide[i]+w > c.w {
				rows, wide = append(rows, []pvEntry{e}), append(wide, w)
			} else {
				rows[i], wide[i] = append(rows[i], e), wide[i]+w
			}
		}
		if most := max(int(c.h/3/(size*1.4)), 1); len(rows) > most {
			rows = rows[:most]
		}
		high := float64(len(rows)) * size * 1.4
		y := c.y + size*.7
		if pos == "b" {
			y = c.y + c.h - high + size*.7
		} else {
			c.y += high + size*.4
		}
		c.h -= high + size*.4
		for i, r := range rows {
			x := c.x + (c.w-wide[i])/2
			for _, e := range r {
				draw(x, y, e)
				x += key*2 + pvWide(e.name, size) + size
			}
			y += size * 1.4
		}
	default:
		w := 0.0
		for _, e := range c.entries {
			w = max(w, key*2+pvWide(e.name, size))
		}
		w = min(w, c.w*.45)
		show := c.entries
		if most := max(int(c.h/(size*1.4)), 1); len(show) > most {
			show = show[:most]
		}
		x, y := c.x+c.w-w, c.y+(c.h-float64(len(show))*size*1.4)/2+size*.7
		if pos == "l" {
			x = c.x
			c.x += w + size
		}
		c.w -= w + size
		for _, e := range show {
			draw(x, y, e)
			y += size * 1.4
		}
	}
}

// axes draws the scales, the lines across and the categories' names, and
// leaves the plot's own box in c.
func (c *pvChart) axes(used []*pvAxis, cat *pvNode, cats int, flat bool, name func(int) string) {
	size, ink := c.size, c.ink
	c.style(cat.k("txPr"), &size, &ink)
	shown := cat != nil && !xmlTrue(cat.k("delete").a("val")) && cat.k("tickLblPos").a("val") != "none"
	longest := 0.0
	for i := range cats {
		longest = max(longest, pvWide(name(i), size))
	}
	// room beside the plot for what is written there
	c.axisTitle(cat, !flat, false)
	for _, a := range used {
		c.axisTitle(a.n, flat, a.right)
	}
	var ticks [][]string
	for i, a := range used {
		var t []string
		wide := 0.0
		for v := a.lo; v <= a.hi+a.step/1e3 && len(t) < 60; v += a.step {
			t = append(t, pvFormat(math.Round(v/a.step*1e6)/1e6*a.step, a.code))
			wide = max(wide, pvWide(t[len(t)-1], a.size))
		}
		ticks = append(ticks, t)
		if a.hidden() || a.n.k("tickLblPos").a("val") == "none" {
			ticks[i] = nil
			continue
		}
		if flat {
			c.h -= a.size * 1.5
			if a.right {
				c.y += a.size * 1.5
			}
		} else {
			c.w -= wide + a.size*.6
			if !a.right {
				c.x += wide + a.size*.6
			}
		}
	}
	turn, every, lines := false, 1, 1
	slot := c.w / float64(cats)
	if shown && flat {
		w := min(longest, c.w*.4) + size*.6
		c.x, c.w = c.x+w, c.w-w
		every = max(1, int(math.Ceil(size*1.2*float64(cats)/c.h)))
	} else if shown {
		word := 0.0
		for i := range cats {
			s := name(i)
			for _, f := range strings.Fields(s) {
				word = max(word, pvWide(f, size))
			}
			lines = max(lines, len(pvLines(s, slot, size)))
		}
		if turn = word > slot || lines > 3; turn {
			every = max(1, int(math.Ceil(size*1.3/slot)))
			c.h -= min(longest, c.h*.35)*.71 + size
		} else {
			c.h -= float64(lines)*size*1.2 + size*.4
		}
	}
	c.w, c.h = max(c.w, 5), max(c.h, 5)
	slot = c.w / float64(cats)
	for i, a := range used {
		grid := a.n.k("majorGridlines")
		line := c.grid
		if p := c.s.look.paint(grid.k("spPr", "ln"), "", pvPaint{}, pvColor{}); p.kind == 's' {
			line = p.c
		} else if p.kind == 'n' {
			grid = nil
		}
		at, tint, n := a.size, a.ink, 0
		for v := a.lo; v <= a.hi+a.step/1e3 && n < 60; v += a.step {
			x, y := c.x+a.at(v)*c.w, c.y+c.h-a.at(v)*c.h
			if grid != nil && !a.right {
				d := "M" + pvNum(c.x) + " " + pvNum(y) + "h" + pvNum(c.w)
				if flat {
					d = "M" + pvNum(x) + " " + pvNum(c.y) + "v" + pvNum(c.h)
				}
				fmt.Fprintf(&c.b, `<path d="%s" stroke="%s" stroke-width=".75"/>`, d, line.css())
			}
			if ticks[i] != nil && n < len(ticks[i]) {
				switch {
				case flat && a.right:
					c.text(x, c.y-at*.5, "middle", ticks[i][n], at, tint, "")
				case flat:
					c.text(x, c.y+c.h+at*1.3, "middle", ticks[i][n], at, tint, "")
				case a.right:
					c.text(c.x+c.w+at*.5, y+at*.35, "start", ticks[i][n], at, tint, "")
				default:
					c.text(c.x-at*.5, y+at*.35, "end", ticks[i][n], at, tint, "")
				}
			}
			n++
		}
	}
	// the line the categories stand on
	zero := min(max(used[0].at(0), 0), 1)
	d := "M" + pvNum(c.x) + " " + pvNum(c.y+c.h-zero*c.h) + "h" + pvNum(c.w)
	if flat {
		d = "M" + pvNum(c.x+zero*c.w) + " " + pvNum(c.y) + "v" + pvNum(c.h)
	}
	if cat != nil && !xmlTrue(cat.k("delete").a("val")) && cat.k("spPr", "ln", "noFill") == nil {
		fmt.Fprintf(&c.b, `<path d="%s" stroke="%s" stroke-width=".75"/>`, d, pvMix(c.s.look.named("bg1"), c.s.look.named("tx1"), .4).css())
	}
	if !shown {
		return
	}
	turned := cat.k("scaling", "orientation").a("val") == "maxMin"
	for i := 0; i < cats; i += every {
		p := (float64(i) + .5) / float64(cats)
		if turned != flat {
			p = 1 - p
		}
		s := name(i)
		switch {
		case flat:
			if most := int(c.w * .7 / size / .54); runeLen(s) > most {
				s = string([]rune(s)[:max(most-1, 1)]) + "…"
			}
			c.text(c.x-size*.5, c.y+p*c.h+size*.35, "end", s, size, ink, "")
		case turn:
			if runeLen(s) > 24 {
				s = string([]rune(s)[:23]) + "…"
			}
			x, y := c.x+p*c.w+size*.3, c.y+c.h+size
			c.text(x, y, "end", s, size, ink, fmt.Sprintf(` transform="rotate(-45 %s %s)"`, pvNum(x), pvNum(y)))
		default:
			for j, line := range pvLines(s, slot, size) {
				c.text(c.x+p*c.w, c.y+c.h+size*(1.3+1.2*float64(j)), "middle", line, size, ink, "")
			}
		}
	}
}

// pvLines breaks text into lines of a width.
func pvLines(s string, wide, size float64) (out []string) {
	line := ""
	for _, f := range strings.Fields(s) {
		if line != "" && pvWide(line+" "+f, size) > wide {
			out, line = append(out, line), ""
		}
		line = strings.TrimSpace(line + " " + f)
	}
	return append(out, line)
}
