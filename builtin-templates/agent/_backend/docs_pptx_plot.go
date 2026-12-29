// docs_pptx_plot.go — a chart's own marks (D442): bars, lines and areas, the
// slices of a pie, and the values written beside them.
package main

import (
	"fmt"
	"html"
	"math"
	"strings"
)

// labels reads a <c:dLbls> once for all of a series' marks. code is the
// values' own format.
func (c *pvChart) labels(n *pvNode, code string) pvLabels {
	l := pvLabels{size: c.size, ink: c.ink, code: code, where: n.k("dLblPos").a("val")}
	c.style(n.k("txPr"), &l.size, &l.ink)
	if f := n.k("numFmt"); f != nil && !xmlTrue(f.a("sourceLinked")) {
		l.code = f.a("formatCode")
	}
	if on := func(what string) bool { return xmlTrue(n.k(what).a("val")) }; n != nil && !on("delete") {
		l.value, l.share, l.cat = on("showVal"), on("showPercent"), on("showCatName")
	}
	return l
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
			if r.labels.value {
				size, tint, where := r.labels.size, r.labels.ink, r.labels.where
				s := pvFormat(shown, r.labels.code)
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
		size, tint, code := r.labels.size, r.labels.ink, r.labels.code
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
				fmt.Fprintf(&marks, `<circle cx="%s" cy="%s" r="%s" fill="%s"/>`, pvNum(x), pvNum(y), pvNum(max(r.w*1.1, 2.5)), r.ink.css())
			}
			if r.labels.value {
				fmt.Fprintf(&marks, `<text x="%s" y="%s" font-size="%s" fill="%s" text-anchor="middle">%s</text>`, pvNum(x), pvNum(y-size*.6), pvNum(size), tint.css(), html.EscapeString(pvFormat(shown, code)))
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
		} else if !r.noLine {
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
				fmt.Fprintf(&c.b, `<path d="%s" fill="none" stroke="%s" stroke-width="%s" stroke-linejoin="round"/>`, p.b.String(), r.ink.css(), pvNum(r.w))
			}
		}
		c.b.WriteString(marks.String())
	}
}

func (c *pvChart) pie(n *pvNode, kind string, series []*pvSeries) {
	x, y := c.x+c.w/2, c.y+c.h/2
	most := min(c.w, c.h) / 2 * .92
	hole := 0.0
	if kind == "doughnut" {
		hole = min(max(n.k("holeSize").f("val", 50), 1), 90) / 100
	} else {
		series = series[:1]
	}
	ring := most * (1 - hole) / float64(len(series))
	for k, r := range series {
		in := most*hole + ring*float64(k)
		out := in + ring
		all := 0.0
		for _, v := range r.vals {
			if v > 0 {
				all += v
			}
		}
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
			var says []string
			size, tint, code := r.labels.size, r.labels.ink, r.labels.code
			if r.labels.cat {
				says = append(says, r.cat(i))
			}
			if r.labels.value {
				says = append(says, pvFormat(v, code))
			}
			if r.labels.share {
				says = append(says, pvFormat(v/all, map[bool]string{true: code, false: "0%"}[strings.Contains(code, "%")]))
			}
			if len(says) > 0 {
				lx, ly := on((in+out)/2+(out-in)*map[bool]float64{true: .15, false: 0}[in == 0], from+by/2)
				if in == 0 && (r.labels.where == "outEnd" || by < 15) {
					lx, ly = on(out+size, from+by/2)
				}
				for j, s := range says {
					c.text(lx, ly+size*(.35+1.1*(float64(j)-float64(len(says)-1)/2)), "middle", s, size, tint, "")
				}
			}
			from += by
		}
	}
}
