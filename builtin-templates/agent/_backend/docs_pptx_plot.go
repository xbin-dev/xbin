// docs_pptx_plot.go — a chart's own marks (D442): bars, lines and areas, the
// slices of a pie, and the values written beside them.
package main

import (
	"fmt"
	"html"
	"math"
	"strings"
)

// labels reads a <c:dLbls>, or the <c:dLbl> of one mark, over how labels
// look without it.
func (c *pvChart) labels(n *pvNode, l pvLabels) pvLabels {
	l.where = orStr(n.k("dLblPos").a("val"), l.where)
	c.style(n.k("txPr"), &l.size, &l.ink)
	if f := n.k("numFmt"); f != nil && !xmlTrue(f.a("sourceLinked")) {
		l.code = f.a("formatCode")
	}
	on := func(what string) bool {
		return n != nil && !xmlTrue(n.k("delete").a("val")) && xmlTrue(n.k(what).a("val"))
	}
	l.value, l.share, l.cat, l.series = on("showVal"), on("showPercent"), on("showCatName"), on("showSerName")
	var words []string
	for _, p := range n.k("tx", "rich").all() {
		for _, r := range p.kids {
			words = append(words, string(r.k("t").textOf()))
		}
	}
	if s := []rune(strings.TrimSpace(strings.Join(words, ""))); l.value || l.share || l.cat || l.series {
		l.text = string(s[:min(len(s), 60)])
	}
	return l
}

// says is what is written beside the i-th mark, v, one of all.
func (r *pvSeries) says(i int, v, all float64) (says []string, l pvLabels) {
	l, ok := r.own[i]
	if !ok {
		l = r.labels
	}
	if l.text != "" {
		return []string{l.text}, l
	}
	if l.series {
		says = append(says, r.name)
	}
	if l.cat {
		says = append(says, r.cat(i))
	}
	if l.value {
		says = append(says, pvFormat(v, l.code))
	}
	if l.share && all > 0 {
		says = append(says, pvFormat(v/all, map[bool]string{true: l.code, false: "0%"}[strings.Contains(l.code, "%")]))
	}
	return says, l
}

func (c *pvChart) bars(n *pvNode, series []*pvSeries, a *pvAxis, cats int, flat bool, put func(at, v float64) (float64, float64)) {
	how := n.k("grouping").a("val")
	stacked := how == "stacked" || how == "percentStacked"
	gap := min(max(n.k("gapWidth").f("val", 150), 0), 500) / 100
	over := min(max(n.k("overlap").f("val", 0), -100), 100) / 100
	varied := len(series) == 1 && xmlTrue(n.k("varyColors").a("val")) && n.k("ser", "spPr") == nil // each bar in a colour of its own
	one := 1 / (1 + gap)
	if !stacked {
		k := float64(len(series))
		one = 1 / (k - (k-1)*over + gap)
	}
	for i := range cats {
		all, up, down := 0.0, 0.0, 0.0
		for _, r := range series {
			if v := r.val(i); !math.IsNaN(v) {
				all += math.Abs(v)
			}
		}
		for j, r := range series {
			v := r.val(i)
			if math.IsNaN(v) {
				continue
			}
			shown := v
			at := float64(i) + one*gap/2
			from := 0.0
			if how == "percentStacked" && all > 0 {
				v /= all
			}
			if !stacked {
				at += float64(j) * one * (1 - over)
			} else if v >= 0 {
				from, up = up, up+v
				v = up
			} else {
				from, down = down, down+v
				v = down
			}
			x0, y0 := put(at, min(max(from, a.lo), a.hi))
			x1, y1 := put(at+one, min(max(v, a.lo), a.hi))
			ink := r.ink
			if p, ok := r.points[i]; ok {
				ink = p
			} else if varied {
				ink = c.accent(i)
			}
			fmt.Fprintf(&c.b, `<path d="M%s %sH%sV%sH%sZ" fill="%s"/>`, pvNum(x0), pvNum(y0), pvNum(x1), pvNum(y1), pvNum(x0), ink.css())
			if says, l := r.says(i, shown, 0); len(says) > 0 {
				size, tint, where, s := l.size, l.ink, l.where, strings.Join(says, ", ")
				switch {
				case stacked || where == "ctr" || where == "inEnd" || where == "inBase":
					c.text((x0+x1)/2, (y0+y1)/2+size*.35, "middle", s, size, tint, "")
				case flat:
					anchor, by := "start", size*.3
					if v < 0 {
						anchor, by = "end", -by
					}
					c.text(x1+by, (y0+y1)/2+size*.35, anchor, s, size, tint, "")
				case v < 0:
					c.text((x0+x1)/2, y1+size*1.1, "middle", s, size, tint, "")
				default:
					c.text((x0+x1)/2, y1-size*.3, "middle", s, size, tint, "")
				}
			}
		}
	}
}

func (c *pvChart) lines(n *pvNode, series []*pvSeries, a *pvAxis, cats int, area bool, put func(at, v float64) (float64, float64)) {
	how := n.k("grouping").a("val")
	stacked := how == "stacked" || how == "percentStacked"
	sum, all := make([]float64, cats), make([]float64, cats)
	for _, r := range series {
		for i := range cats {
			if v := r.val(i); !math.IsNaN(v) {
				all[i] += math.Abs(v)
			}
		}
	}
	for _, r := range series {
		var runs [][][2]float64 // the line's pieces between gaps
		var under [][2]float64
		on := false
		var marks strings.Builder
		for i := range cats {
			v := r.val(i)
			if math.IsNaN(v) {
				if on = on && stacked; !on {
					continue
				}
				v = 0
			}
			shown := v
			if how == "percentStacked" && all[i] > 0 {
				v /= all[i]
			}
			at := float64(i) + .5
			if area && cats > 1 { // an area goes from edge to edge
				at = float64(i) / float64(cats-1) * float64(cats)
			}
			base := 0.0
			if stacked {
				base = sum[i]
				v += base
				sum[i] = v
			}
			x, y := put(at, min(max(v, a.lo), a.hi))
			if !on {
				runs = append(runs, nil)
			}
			on = true
			runs[len(runs)-1] = append(runs[len(runs)-1], [2]float64{x, y})
			bx, by := put(at, min(max(base, a.lo), a.hi))
			under = append(under, [2]float64{bx, by})
			if r.mark && !area {
				fmt.Fprintf(&marks, `<circle cx="%s" cy="%s" r="%s" fill="%s"/>`, pvNum(x), pvNum(y), pvNum(max(r.line.w*1.1, 2.5)), r.ink.css())
			}
			if says, l := r.says(i, shown, 0); len(says) > 0 {
				fmt.Fprintf(&marks, `<text x="%s" y="%s" font-size="%s" fill="%s" text-anchor="middle">%s</text>`, pvNum(x), pvNum(y-l.size*.6), pvNum(l.size), l.ink.css(), html.EscapeString(strings.Join(says, ", ")))
			}
		}
		if area {
			p := &pvPen{}
			for _, run := range runs {
				for _, q := range run {
					if p.b.Len() == 0 {
						p.move(q[0], q[1])
					} else {
						p.line(q[0], q[1])
					}
				}
			}
			for i := len(under) - 1; i >= 0; i-- {
				p.line(under[i][0], under[i][1])
			}
			if p.b.Len() > 0 {
				fmt.Fprintf(&c.b, `<path d="%s" fill="%s"/>`, p.end().b.String(), r.ink.css())
			}
		} else if r.line.shown() {
			for _, run := range runs {
				p := (&pvPen{}).move(run[0][0], run[0][1])
				for i := 1; i < len(run); i++ {
					if !r.smooth {
						p.line(run[i][0], run[i][1])
						continue
					}
					was, next := run[max(i-2, 0)], run[min(i+1, len(run)-1)]
					p.curve(run[i-1][0]+(run[i][0]-was[0])/6, run[i-1][1]+(run[i][1]-was[1])/6,
						run[i][0]-(next[0]-run[i-1][0])/6, run[i][1]-(next[1]-run[i-1][1])/6, run[i][0], run[i][1])
				}
				fmt.Fprintf(&c.b, `<path d="%s" fill="none"%s/>`, p.b.String(), c.s.d.stroke(r.line, false))
			}
		}
		c.b.WriteString(marks.String())
	}
}

func (c *pvChart) pie(n *pvNode, kind string, series []*pvSeries) {
	x, y := c.x+c.w/2, c.y+c.h/2
	hole, beside, above := 0.0, 0.0, 0.0
	if kind == "doughnut" {
		hole = min(max(n.k("holeSize").f("val", 50), 1), 90) / 100
	} else {
		series = series[:1]
	}
	total := func(r *pvSeries) (all float64) {
		for _, v := range r.vals {
			all += max(v, 0)
		}
		return all
	}
	outside := func(l pvLabels, by float64) bool { return hole == 0 && (l.where == "outEnd" || by < 15) }
	if hole == 0 { // room for what is written around it
		all := total(series[0])
		for i, v := range series[0].vals {
			if says, l := series[0].says(i, v, all); v > 0 && len(says) > 0 && outside(l, v/all*360) {
				for _, s := range says {
					beside = max(beside, pvWide(s, l.size)+l.size)
				}
				above = max(above, float64(len(says))*l.size*1.1)
			}
		}
	}
	most := max(min(c.w-2*beside, c.h-2*above), min(c.w, c.h)*.4) / 2 * .92
	ring := most * (1 - hole) / float64(len(series))
	for k, r := range series {
		in := most*hole + ring*float64(k)
		out := in + ring
		all := total(r)
		from := min(max(n.k("firstSliceAng").f("val", 0), 0), 360) - 90
		for i, v := range r.vals {
			if !(v > 0) || all == 0 {
				continue
			}
			by := v / all * 360
			on := func(r, deg float64) (float64, float64) {
				sin, cos := math.Sincos(deg * math.Pi / 180)
				return x + r*cos, y + r*sin
			}
			p := &pvPen{}
			px, py := on(out, from)
			p.move(px, py).arc(out, out, from, by)
			if in > 0 {
				px, py = on(in, from+by)
				p.line(px, py).arc(in, in, from+by, -by)
			} else if by < 359.99 {
				p.line(x, y)
			}
			fmt.Fprintf(&c.b, `<path d="%s" fill="%s" stroke="%s" stroke-width="1"/>`, p.end().b.String(), c.slice(r, i).css(), c.s.look.named("bg1").css())
			if says, l := r.says(i, v, all); len(says) > 0 {
				lx, ly := on((in+out)/2+(out-in)*map[bool]float64{true: .15, false: 0}[in == 0], from+by/2)
				lines, anchor := float64(len(says)), "middle"
				if outside(l, by) {
					lx, ly = on(out+l.size*.4, from+by/2)
					ly += (ly - y) / out * lines * l.size * .5
					if dx := (lx - x) / out; dx > .3 {
						anchor = "start"
					} else if dx < -.3 {
						anchor = "end"
					}
				}
				for j, s := range says {
					c.text(lx, ly+l.size*(.35+1.1*(float64(j)-(lines-1)/2)), anchor, s, l.size, l.ink, "")
				}
			}
			from += by
		}
	}
}
