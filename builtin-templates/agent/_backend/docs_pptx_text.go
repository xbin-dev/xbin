// docs_pptx_text.go — the text of a slide's shapes and tables' cells as HTML
// (D442). What a paragraph looks like is gathered from the least specific
// to the most: the deck's defaults, the master's text styles, the
// placeholder on the master and on the layout, the shape, the paragraph,
// the run. Sizes are written in cqw, hundredths of the slide's width, so
// that text grows and shrinks with its slide.
package main

import (
	"fmt"
	"html"
	"strconv"
	"strings"
)

// pvChar is how a run of text looks.
type pvChar struct {
	size                    float64 // points
	bold, italic, line, cut bool
	color, mark             pvColor
	font                    string
	raise                   float64 // of its size: above the line, or below
	caps                    string
	space                   float64 // points between letters
}

// pvPara is how a paragraph looks. kind is its bullet: 'n' none, 'c' a
// character, '1' a number.
type pvPara struct {
	pvChar
	align         string
	left, first   float64    // EMU: its indent, and its first line's from there
	lead          [2]float64 // between lines: of the font's own, or points
	before, after [2]float64
	kind          byte
	bullet        string // the character, or the numbers' style
	bulletFont    string
	bulletColor   pvColor
	bulletSize    float64 // of the text's
	bulletPts     float64 // or its own
	start         int
	tab           float64 // EMU
	rtl           bool
}

func pvPlain(l *pvLook) pvPara {
	return pvPara{pvChar: pvChar{size: 18, color: l.named("tx1"), font: "+mn-lt"}, align: "l", lead: [2]float64{1, 0}, bulletSize: 1, tab: emuIn, kind: 'n'}
}

// char reads an <a:rPr> (or defRPr, endParaRPr) over c.
func (l *pvLook) char(c *pvChar, n *pvNode) {
	if n == nil {
		return
	}
	if v := n.f("sz", 0); v > 0 {
		c.size = min(max(v/100, 1), 4000)
	}
	flag := func(name string, to *bool) {
		if v := n.a(name); v != "" {
			*to = xmlTrue(v)
		}
	}
	flag("b", &c.bold)
	flag("i", &c.italic)
	if v := n.a("u"); v != "" {
		c.line = v != "none"
	}
	if v := n.a("strike"); v != "" {
		c.cut = v != "noStrike"
	}
	if v := n.a("cap"); v != "" {
		c.caps = v
	}
	c.raise = min(max(n.f("baseline", c.raise*1e5)/1e5, -1), 1)
	c.space = min(max(n.f("spc", c.space*100)/100, -20), 200)
	if v := n.k("latin").a("typeface"); v != "" {
		c.font = v
	}
	if p := l.paint(n, "", pvPaint{}, pvColor{}); p.kind == 's' || p.kind == 'g' {
		c.color = p.flat()
	} else if p.kind == 'n' && n.k("noFill") != nil {
		c.color.a = 0
	}
	if m := n.k("highlight"); m != nil {
		c.mark = l.color(m, pvColor{})
	}
	if h := n.k("hlinkClick"); h != nil && (h.rid("id") != "" || h.a("action") != "") {
		c.line, c.color = true, l.named("hlink")
	}
}

// para reads an <a:pPr> (or a level's lvl1pPr) over p.
func (l *pvLook) para(p *pvPara, n *pvNode) {
	if n == nil {
		return
	}
	if v := n.a("algn"); v != "" {
		p.align = v
	}
	if v := n.a("rtl"); v != "" {
		p.rtl = xmlTrue(v)
	}
	p.left, p.first = n.f("marL", p.left), n.f("indent", p.first)
	p.tab = n.f("defTabSz", p.tab)
	gap := func(name string, to *[2]float64) {
		if k := n.k(name); k != nil {
			if v := k.val("spcPct", -1); v >= 0 {
				*to = [2]float64{min(v/1e5, 20), 0}
			} else if v := k.val("spcPts", -1); v >= 0 {
				*to = [2]float64{0, min(v/100, 1584)}
			}
		}
	}
	gap("lnSpc", &p.lead)
	gap("spcBef", &p.before)
	gap("spcAft", &p.after)
	for _, k := range n.kids {
		switch k.name {
		case "buNone":
			p.kind = 'n'
		case "buChar":
			p.kind, p.bullet = 'c', k.a("char")
		case "buAutoNum":
			p.kind, p.bullet, p.start = '1', k.a("type"), int(min(max(k.f("startAt", 1), 1), 32767))
		case "buBlip":
			p.kind, p.bullet = 'c', "•"
		case "buFont":
			p.bulletFont = k.a("typeface")
		case "buFontTx":
			p.bulletFont = ""
		case "buClr":
			p.bulletColor = l.color(k, pvColor{})
		case "buClrTx":
			p.bulletColor = pvColor{}
		case "buSzPct":
			p.bulletSize, p.bulletPts = min(max(k.f("val", 1e5)/1e5, .25), 4), 0
		case "buSzPts":
			p.bulletPts = min(max(k.f("val", 0)/100, 1), 400)
		case "buSzTx":
			p.bulletSize, p.bulletPts = 1, 0
		case "tabLst":
			if v := k.k("tab").f("pos", 0); v > 0 && len(k.kids) == 1 {
				p.tab = v
			}
		}
	}
	l.char(&p.pvChar, n.k("defRPr"))
}

// css is what of c differs from the text around it.
func (d *pvDeck) charCSS(l *pvLook, c, was pvChar, scale float64) (class, css string) {
	var b strings.Builder
	size := c.size
	if c.raise != 0 {
		size *= .66
		fmt.Fprintf(&b, "position:relative;line-height:0;top:%sem;", pvNum(-c.raise/.66))
	}
	if size != was.size {
		b.WriteString("font-size:" + d.cq(size*scale*pvPt) + ";")
	}
	if c.color != was.color && c.color.ok {
		b.WriteString("color:" + c.color.css() + ";")
	}
	if c.bold != was.bold {
		b.WriteString("font-weight:" + map[bool]string{true: "700", false: "400"}[c.bold] + ";")
	}
	if c.italic != was.italic {
		b.WriteString("font-style:" + map[bool]string{true: "italic", false: "normal"}[c.italic] + ";")
	}
	if c.line || c.cut {
		b.WriteString("text-decoration:")
		if c.line {
			b.WriteString("underline ")
		}
		if c.cut {
			b.WriteString("line-through")
		}
		b.WriteByte(';')
	}
	if c.mark.ok {
		b.WriteString("background:" + c.mark.css() + ";")
	}
	if c.caps != was.caps {
		switch c.caps {
		case "all":
			b.WriteString("text-transform:uppercase;")
		case "small":
			b.WriteString("font-variant:small-caps;")
		default:
			b.WriteString("text-transform:none;font-variant:normal;")
		}
	}
	if c.space != was.space {
		b.WriteString("letter-spacing:" + d.cq(c.space*scale*pvPt) + ";")
	}
	if f := d.font(l, c.font); f != d.font(l, was.font) {
		class = f
	}
	return class, strings.TrimSuffix(b.String(), ";")
}

// pvText is what a text body is drawn with.
type pvText struct {
	look   *pvLook
	under  []*pvNode     // lists of level styles, the most general first
	base   func(*pvPara) // then what the shape's own style, or the table's, says
	over   []*pvNode     // then the lists closer to the shape
	number int           // the slide's, for the fields that show it
	scale  float64
	tight  float64 // taken from the space between lines
	ends   bool    // the space before the first paragraph and after the last counts too
}

// level is how a paragraph of level n looks before it says anything itself.
func (t *pvText) level(n int) pvPara {
	p := pvPlain(t.look)
	read := func(l []*pvNode) {
		for _, s := range l {
			t.look.para(&p, s.k("defPPr"))
			t.look.para(&p, s.k("lvl"+strconv.Itoa(n+1)+"pPr"))
		}
	}
	read(t.under)
	t.base(&p)
	read(t.over)
	return p
}

// text draws the paragraphs of a <p:txBody>. empty: there is nothing in it.
func (d *pvDeck) text(body *pvNode, t *pvText) (out string, first pvPara, empty bool) {
	var b strings.Builder
	levels := map[int]pvPara{}
	counts := [9]int{}
	kinds := [9]string{}
	empty = true
	n := 0
	if t.scale == 0 {
		t.scale = 1
	}
	last := len(body.all()) - 1
	for i, para := range body.all() {
		if para.name != "p" {
			continue
		}
		if d.full(b.Len()) {
			break
		}
		ppr := para.k("pPr")
		lvl := int(min(max(ppr.f("lvl", 0), 0), 8))
		p, ok := levels[lvl]
		if !ok {
			p = t.level(lvl)
			levels[lvl] = p
		}
		t.look.para(&p, ppr)
		var runs strings.Builder
		var looks []pvChar
		size, least, has := 0.0, 0.0, false
		for _, r := range para.kids {
			if r.name != "r" && r.name != "fld" {
				has = has || r.name == "br"
				continue
			}
			c := p.pvChar
			t.look.char(&c, r.k("rPr"))
			looks = append(looks, c)
			if len(r.k("t").textOf()) > 0 {
				size, has = max(size, c.size), true
				if least == 0 || c.size < least {
					least = c.size
				}
			}
		}
		if len(looks) == 0 {
			c := p.pvChar
			t.look.char(&c, para.k("endParaRPr"))
			looks, size, least = append(looks, c), c.size, c.size
		}
		if least == 0 {
			size, least = looks[0].size, looks[0].size
		}
		// What the paragraph's own element says; its runs say what differs.
		// (Its size is the smallest there is: a line is as high as what is on it.)
		box := looks[0]
		box.size, box.line, box.cut, box.raise, box.mark = least, false, false, 0, pvColor{}
		at := -1
		for _, r := range para.kids {
			if r.name == "br" {
				runs.WriteString("<br>")
			}
			if r.name != "r" && r.name != "fld" {
				continue
			}
			at++
			s := string(r.k("t").textOf())
			if r.name == "fld" && r.a("type") == "slidenum" && (s == "" || strings.ContainsAny(s, "‹<")) {
				s, has = strconv.Itoa(t.number), true
			}
			if s == "" {
				continue
			}
			if strings.TrimSpace(s) != "" {
				empty = false
			}
			s = d.clip(pvSymbols(s, r.k("rPr", "sym").a("typeface")), b.Len()+runs.Len())
			class, css := d.charCSS(t.look, looks[at], box, t.scale)
			runs.WriteString(pvSpan(class, css, html.EscapeString(s)))
		}
		if !has {
			runs.WriteString("&#8203;")
		}
		// the paragraph
		class, css := d.charCSS(t.look, box, pvChar{}, t.scale)
		class = orStr(class, d.font(t.look, box.font))
		if css != "" {
			css += ";"
		}
		var st strings.Builder
		st.WriteString(css)
		if p.lead[1] > 0 {
			st.WriteString("line-height:" + d.cq(p.lead[1]*pvPt*t.scale) + ";")
		} else if v := max(p.lead[0]-t.tight, .1); v != 1 {
			st.WriteString("line-height:" + pvNum(v*1.2) + ";")
		}
		gap := func(v [2]float64) float64 { return (v[0]*size*1.2 + v[1]) * pvPt * t.scale }
		if v := gap(p.before); v > 0 && (n > 0 || t.ends) {
			st.WriteString("margin-top:" + d.cq(v) + ";")
		}
		if v := gap(p.after); v > 0 && (i < last || t.ends) {
			st.WriteString("margin-bottom:" + d.cq(v) + ";")
		}
		switch p.align {
		case "ctr":
			st.WriteString("text-align:center;")
		case "r":
			st.WriteString("text-align:right;")
		case "just", "dist":
			st.WriteString("text-align:justify;")
		default:
			if p.rtl {
				st.WriteString("text-align:left;")
			}
		}
		if p.rtl {
			st.WriteString("direction:rtl;")
		}
		if p.tab > 0 && p.tab != emuIn && strings.Contains(runs.String(), "\t") {
			st.WriteString("tab-size:" + d.cq(p.tab) + ";")
		}
		// its bullet, hung before the text
		mark := ""
		if p.kind == '1' && has {
			if kinds[lvl] != p.bullet || counts[lvl] == 0 {
				counts[lvl] = p.start
			} else {
				counts[lvl]++
			}
			kinds[lvl] = p.bullet
			mark = pvNumber(p.bullet, counts[lvl])
		} else if has {
			counts[lvl] = 0
			if p.kind == 'c' {
				mark = pvSymbols(p.bullet, p.bulletFont)
			}
		}
		for j := lvl + 1; j < len(counts); j++ {
			counts[j] = 0
		}
		left, in := p.left, p.first
		if mark != "" {
			c := looks[0] // a bullet looks as the text after it
			c.size, c.line, c.cut, c.raise, c.mark = c.size*p.bulletSize, false, false, 0, pvColor{}
			if p.bulletPts > 0 {
				c.size = p.bulletPts
			}
			if p.bulletColor.ok {
				c.color = p.bulletColor
			}
			if p.bulletFont != "" && !pvSymbolFont(p.bulletFont) {
				c.font = p.bulletFont
			}
			cl, css := d.charCSS(t.look, c, box, t.scale)
			wide := "margin-right:.4em"
			if in < 0 {
				wide = "min-width:" + d.cq(-in)
			}
			mark = pvSpan(strings.TrimSpace("k "+cl), strings.TrimSuffix(wide+";"+css, ";"), html.EscapeString(d.clip(mark, b.Len())))
		}
		if left != 0 {
			st.WriteString("padding-" + map[bool]string{true: "right:", false: "left:"}[p.rtl] + d.cq(max(left, 0)) + ";")
		}
		if in != 0 && (left+in >= 0 || mark != "") {
			st.WriteString("text-indent:" + d.cq(max(in, -left)) + ";")
		}
		fmt.Fprintf(&b, `<p class="%s" style="%s">%s%s</p>`, class, strings.TrimSuffix(st.String(), ";"), mark, runs.String())
		if n++; n == 1 {
			first = p
		}
	}
	return b.String(), first, empty
}

func (n *pvNode) textOf() []byte {
	if n == nil {
		return nil
	}
	return n.text
}

func pvSpan(class, css, inner string) string {
	if class == "" && css == "" {
		return inner
	}
	s := "<span"
	if class != "" {
		s += ` class="` + class + `"`
	}
	if css != "" {
		s += ` style="` + css + `"`
	}
	return s + ">" + inner + "</span>"
}

func pvSymbolFont(f string) bool {
	return strings.HasPrefix(f, "Wingdings") || strings.HasPrefix(f, "Webdings") || f == "Symbol"
}

// pvSigns are the signs lists use out of the fonts that have pictures in
// place of letters.
var pvSigns = map[rune]string{'§': "▪", 'Ø': "➢", 'ü': "✓", 'û': "✗", 'q': "❑", 'v': "❖", 'à': "➔", 'è': "➔", 'n': "■", 'l': "●", 'm': "❍", 'u': "◆", 'w': "⬥", 's': "◆",
	'Ÿ': "•", '\u00b7': "•", 'o': "□", 'p': "❐", 'r': "❑", 't': "◆", 'þ': "☑", 'ý': "☒", '¨': "□", 'J': "☺", 'L': "☹"}

// pvSymbols is text of a font of signs in the letters every font has.
func pvSymbols(s, font string) string {
	if !strings.ContainsFunc(s, func(r rune) bool { return r >= 0xF000 && r <= 0xF0FF }) && !pvSymbolFont(font) {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		if r >= 0xF000 && r <= 0xF0FF {
			r -= 0xF000
		}
		if v, ok := pvSigns[r]; ok {
			b.WriteString(v)
		} else if r == '-' || r == '–' {
			b.WriteRune('–')
		} else if r > 0x20 && font != "Symbol" {
			b.WriteString("•")
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}
