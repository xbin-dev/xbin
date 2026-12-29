// docs_docx_look.go — how a Word document's paragraphs and characters look,
// for docs_docx_view.go: what the document's defaults, the table a paragraph
// is in, its style (and those that one is based on), its list's level and
// the paragraph itself say, each over the one before. docs_docx_css.go writes
// it as CSS.
package main

import (
	"regexp"
	"strings"
)

// wdRun is how characters look. The zero value of a field: as the page has it.
type wdRun struct {
	bold, italic, boldCs, italicCs                bool // …Cs: of text in a right-to-left script
	caps, small, strike, strike2, hidden, rtl, cs bool
	under, underInk                               string // the underline's CSS style
	ink, mark, fill                               string // #RRGGBB
	auto                                          bool   // the ink is set, to what suits the ground
	font, fontCs                                  string // as the file names it
	size, sizeCs                                  float64
	vert                                          string // superscript, subscript
	gap, raise                                    float64
	box                                           wdEdge // around it
}

// wdPara is how a paragraph looks.
type wdPara struct {
	style                 string
	align                 string // center, end, justify ("" at the start)
	start, end, first     float64
	before, after         float64
	beforeAuto, afterAuto bool
	line                  float64 // of 240: how many lines; else in pixels
	rule                  string  // auto, exact, atLeast
	level                 int     // of a heading: 1..9
	num                   string  // the list it is an item of
	at                    int     // and its level there: 0..8
	startWas, firstWas    float64 // the indents before the list's
	edges                 [5]wdEdge
	fill                  string
	rtl, tight, newPage   bool
	tabs                  []wdTab
	drop                  int // the lines a dropped capital takes
	base                  wdRun
	mark                  wdRun // of the paragraph's own mark: what its number looks like
}

// The edges of a paragraph; of a cell the first four, and of a table two more.
const (
	wdTop = iota
	wdStart
	wdBottom
	wdEnd
	wdBetween // between two paragraphs, and between the rows of a table
	wdAcross  // between the columns of a table
)

type wdEdge struct {
	style string // CSS's; "" nothing said, "none" said that there is none
	width float64
	ink   string
	space float64
}

func (e wdEdge) seen() bool { return e.style != "" && e.style != "none" }

func (e wdEdge) css() string {
	if !e.seen() {
		return "none"
	}
	return wdPx(e.width) + "px " + e.style + " " + orStr(e.ink, "#000")
}

type wdTab struct {
	pos    float64
	kind   string // left, center, right
	leader string
}

// wdLayer is what one style says.
type wdLayer struct {
	id   string
	p, r *wdNode // its w:pPr, its w:rPr
}

type wdStyle struct {
	id, name, kind, based string
	p, r, tbl, cell       *wdNode
	parts                 map[string]*wdNode // a table style's: firstRow, band1Horz…
}

// readSettings reads what word/settings.xml says of the look. Between two
// paragraphs Word leaves the larger of their spaces, but for a document (one
// that comes from an older version, mostly) that asks for both.
func (d *wdView) readSettings(b []byte) {
	d.every = 48
	r := newWdReader(d.ctx, b)
	if r.enter("settings") != nil {
		return
	}
	for {
		n, err := r.block()
		if n == nil || err != nil {
			return
		}
		switch n.name {
		case "defaultTabStop":
			if px, ok := wdTwips(n.val()); ok && px >= 4 {
				d.every = px
				d.rules.WriteString("body{tab-size:" + wdPx(px) + "px}\n")
			}
		case "compat":
			d.adds = n.kid("doNotUseHTMLParagraphAutoSpacing").on()
		}
	}
}

// wdParts are the parts of a table that its style says something of by itself.
var wdParts = map[string]bool{"wholeTable": true, "firstRow": true, "lastRow": true, "firstCol": true, "lastCol": true, "band1Vert": true, "band2Vert": true,
	"band1Horz": true, "band2Horz": true, "nwCell": true, "neCell": true, "swCell": true, "seCell": true}

// readStyles reads word/styles.xml; a document without one is drawn plain.
func (d *wdView) readStyles(b []byte) {
	d.styles, d.usual = map[string]*wdStyle{}, map[string]string{}
	r := newWdReader(d.ctx, b)
	if r.enter("styles") != nil {
		return
	}
	for len(d.styles) < 10_000 {
		n, err := r.block()
		if n == nil || err != nil {
			return
		}
		switch n.name {
		case "docDefaults":
			d.byDefault = wdLayer{p: n.get("pPrDefault", "pPr"), r: n.get("rPrDefault", "rPr")}
		case "style":
			s := &wdStyle{id: n.attr("styleId"), name: strings.ToLower(n.kid("name").val()), kind: orStr(n.attr("type"), "paragraph"),
				based: n.kid("basedOn").val(), p: n.kid("pPr"), r: n.kid("rPr"), tbl: n.kid("tblPr"), cell: n.kid("tcPr")}
			for _, k := range n.kids {
				if k.name == "tblStylePr" && wdParts[k.attr("type")] {
					if s.parts == nil {
						s.parts = map[string]*wdNode{}
					}
					s.parts[k.attr("type")] = k
				}
			}
			d.styles[s.id] = s
			if xmlTrue(n.attr("default")) {
				d.usual[s.kind] = s.id
			}
		}
	}
}

// chain is a style and those it is based on, the last of them first.
func (d *wdView) chain(id, kind string) []*wdStyle {
	if s := d.styles[id]; s == nil || s.kind != kind {
		id = d.usual[kind]
	}
	if c, ok := d.chains[kind+" "+id]; ok {
		return c
	}
	var out []*wdStyle
	s := d.styles[id]
	for range 20 { // (they may go round in a circle)
		if s == nil {
			break
		}
		if s.kind == kind {
			out = append([]*wdStyle{s}, out...)
		}
		s = d.styles[s.based]
	}
	d.chains[kind+" "+id] = out
	return out
}

// wdHeadings: what a document that names Word's own styles without having
// them means by it.
var wdHeadings = regexp.MustCompile(`(?i)^heading ?([1-9])$`)

// look is how a paragraph looks where it stands (cx: in which table's cell).
func (d *wdView) look(n *wdNode, cx *wdCtx) *wdPara {
	for _, m := range d.looked {
		if m.n == n && m.cx == cx {
			return m.p
		}
	}
	p := &wdPara{line: 240, rule: "auto"}
	p.base.size, p.base.sizeCs = 20, 20
	d.paraProps(p, d.byDefault.p)
	d.runProps(&p.base, d.byDefault.r)
	for _, l := range cx.layers {
		d.paraProps(p, l.p)
		d.runProps(&p.base, l.r)
	}
	pr := n.kid("pPr")
	p.style = pr.kid("pStyle").val()
	chain := d.chain(p.style, "paragraph")
	for _, s := range chain {
		d.listProps(p, s.p.kid("numPr"), s.id)
		d.paraProps(p, s.p)
		d.runProps(&p.base, s.r)
		if m := wdHeadings.FindStringSubmatch(s.name); m != nil {
			p.level = int(m[1][0] - '0')
		}
	}
	if d.styles[p.style] == nil {
		if m := wdHeadings.FindStringSubmatch(p.style); m != nil {
			p.level = int(m[1][0] - '0')
			p.before, p.after, p.base.bold = 16, 8, true
			p.base.size = max(22, 36-4*float64(p.level))
		} else if strings.EqualFold(p.style, "title") {
			p.after, p.base.size = 16, 56
		}
	}
	d.listProps(p, pr.kid("numPr"), p.style)
	d.paraProps(p, pr)
	p.mark = p.base
	d.runProps(&p.mark, pr.kid("rPr"))
	d.looked[0], d.looked[1] = d.looked[1], wdLooked{n, cx, p}
	return p
}

// wdLooked is one of the two looks asked for last: a paragraph is drawn after
// it was looked at from the one before it.
type wdLooked struct {
	n  *wdNode
	cx *wdCtx
	p  *wdPara
}

// listProps makes a paragraph an item of a list, with that list's indents.
func (d *wdView) listProps(p *wdPara, n *wdNode, style string) {
	if n == nil {
		return
	}
	if s := n.kid("numId"); s != nil {
		if p.num != "" {
			p.start, p.first = p.startWas, p.firstWas
		}
		if p.num = s.val(); p.num == "0" {
			p.num = ""
		}
		p.startWas, p.firstWas = p.start, p.first
		p.at = d.levelOf(p.num, style)
	}
	if s := n.kid("ilvl"); s != nil {
		p.at = wdInt(s.val(), 0, 0, 8)
	}
	if l := d.listLevel(p.num, p.at); l != nil {
		d.paraProps(p, l.p)
	}
}

// paraProps puts what a w:pPr says over p.
func (d *wdView) paraProps(p *wdPara, n *wdNode) {
	for _, k := range n.all() {
		switch k.name {
		case "jc":
			switch k.val() {
			case "center":
				p.align = "center"
			case "right", "end":
				p.align = "end"
			case "both", "distribute", "thaiDistribute", "lowKashida", "mediumKashida", "highKashida":
				p.align = "justify"
			default:
				p.align = ""
			}
		case "ind":
			for _, a := range k.attrs {
				px, ok := wdTwips(a.v)
				if !ok {
					continue
				}
				switch a.k {
				case "left", "start":
					p.start = px
				case "right", "end":
					p.end = px
				case "firstLine":
					if k.attr("hanging") == "" {
						p.first = px
					}
				case "hanging":
					p.first = -px
				}
			}
		case "spacing":
			for _, a := range k.attrs {
				px, ok := wdTwips(a.v)
				switch {
				case a.k == "beforeAutospacing":
					p.beforeAuto = xmlTrue(a.v)
				case a.k == "afterAutospacing":
					p.afterAuto = xmlTrue(a.v)
				case a.k == "lineRule":
					p.rule = a.v
				case !ok:
				case a.k == "before":
					p.before = max(px, 0)
				case a.k == "after":
					p.after = max(px, 0)
				case a.k == "line" && px > 0:
					p.line = px * 15
					if k.attr("lineRule") == "" {
						p.rule = "auto"
					}
				}
			}
		case "outlineLvl":
			p.level = 0
			if l := wdInt(k.val(), 9, 0, 9); l < 9 {
				p.level = l + 1
			}
		case "pBdr":
			for i, names := range [...][2]string{{"top"}, {"left", "start"}, {"bottom"}, {"right", "end"}, {"between"}} {
				if e := k.kid(names[0]); e != nil {
					p.edges[i] = wdEdgeOf(e)
				} else if e := k.kid(names[1]); e != nil && names[1] != "" {
					p.edges[i] = wdEdgeOf(e)
				}
			}
		case "shd":
			p.fill = d.shade(k)
		case "bidi":
			p.rtl = k.on()
		case "contextualSpacing":
			p.tight = k.on()
		case "pageBreakBefore":
			p.newPage = k.on()
		case "tabs":
			tabs := append([]wdTab{}, p.tabs...)
			for _, t := range k.kids {
				pos, ok := wdTwips(t.attr("pos"))
				if !ok || len(tabs) > 60 {
					continue
				}
				i := 0
				for i < len(tabs) && tabs[i].pos < pos-0.5 {
					i++
				}
				if i < len(tabs) && tabs[i].pos < pos+0.5 {
					tabs = append(tabs[:i], tabs[i+1:]...)
				}
				kind := t.val()
				switch kind {
				case "clear", "bar":
					continue
				case "end", "right", "decimal":
					kind = "right"
				case "center":
				default:
					kind = "left"
				}
				tabs = append(tabs[:i], append([]wdTab{{pos, kind, t.attr("leader")}}, tabs[i:]...)...)
			}
			p.tabs = tabs
		case "framePr":
			if k.attr("dropCap") == "drop" {
				p.drop = wdInt(k.attr("lines"), 3, 1, 10)
			}
		}
	}
}

// wdEdgeOf reads one border.
func wdEdgeOf(n *wdNode) wdEdge {
	e := wdEdge{style: "solid", ink: hexColour(n.attr("color"))}
	switch v := n.val(); {
	case v == "nil" || v == "none" || v == "":
		return wdEdge{style: "none"}
	case v == "double" || v == "triple" || strings.HasPrefix(v, "thinThick") || strings.HasPrefix(v, "thickThin"):
		e.style = "double"
	case strings.HasPrefix(v, "dot") && v != "dotDash" && v != "dotDotDash":
		e.style = "dotted"
	case strings.Contains(strings.ToLower(v), "dash"):
		e.style = "dashed"
	case v == "inset" || v == "outset":
		e.style = v
	}
	sz, _ := wdNum(n.attr("sz"), 96) // eighths of a point
	e.width = min(max(sz/6, 1), 16)
	if e.style == "double" {
		e.width = min(max(3*sz/6, 3), 16)
	}
	sp, _ := wdNum(n.attr("space"), 31)
	e.space = max(sp, 0) * 4 / 3
	return e
}

// runProps puts what a w:rPr says over r.
func (d *wdView) runProps(r *wdRun, n *wdNode) {
	for _, k := range n.all() {
		switch k.name {
		case "b":
			r.bold = k.on()
		case "bCs":
			r.boldCs = k.on()
		case "i":
			r.italic = k.on()
		case "iCs":
			r.italicCs = k.on()
		case "caps":
			r.caps = k.on()
		case "smallCaps":
			r.small = k.on()
		case "strike":
			r.strike = k.on()
		case "dstrike":
			r.strike2 = k.on()
		case "vanish":
			r.hidden = k.on()
		case "rtl":
			r.rtl = k.on()
		case "cs":
			r.cs = k.on()
		case "u":
			switch v := strings.ToLower(k.val()); {
			case v == "none" || v == "":
				r.under = ""
			case strings.HasPrefix(v, "wav"):
				r.under = "wavy"
			case v == "double":
				r.under = "double"
			case strings.HasPrefix(v, "dotted"):
				r.under = "dotted"
			case strings.Contains(v, "dash"):
				r.under = "dashed"
			default:
				r.under = "solid"
			}
			r.underInk = hexColour(k.attr("color"))
		case "color":
			r.ink = hexColour(k.val())
			if r.ink == "" && k.attr("themeColor") != "" {
				r.ink = d.theme.tinted(k.attr("themeColor"), k.attr("themeTint"), k.attr("themeShade"))
			}
			r.auto = r.ink == ""
		case "highlight":
			r.mark = wdMarks[k.val()]
		case "shd":
			r.fill = d.shade(k)
		case "sz":
			if v, ok := wdMeasure(k.val(), 2); ok && v > 0 {
				r.size = min(2*v, 800)
			}
		case "szCs":
			if v, ok := wdMeasure(k.val(), 2); ok && v > 0 {
				r.sizeCs = min(2*v, 800)
			}
		case "rFonts":
			for _, a := range k.attrs {
				switch a.k {
				case "ascii":
					r.font = a.v
				case "hAnsi":
					if k.attr("ascii") == "" && k.attr("asciiTheme") == "" {
						r.font = a.v
					}
				case "cs":
					r.fontCs = a.v
				}
			}
			for _, a := range k.attrs { // (a theme's font goes before one named)
				if a.k == "asciiTheme" {
					if f := d.theme.font(a.v); f != "" {
						r.font = f
					}
				}
			}
		case "vertAlign":
			r.vert = k.val()
		case "spacing":
			r.gap, _ = wdTwips(k.val())
		case "position":
			v, _ := wdMeasure(k.val(), 2)
			r.raise = v * 4 / 3
		case "bdr":
			r.box = wdEdgeOf(k)
		}
	}
}

func (t *wdTheme) font(v string) string {
	if strings.HasPrefix(v, "major") {
		return t.major
	}
	return t.minor
}

// styled puts a character style over r: what it and the paragraph's own both
// switch on is off again, as an emphasis within bold text is.
func (d *wdView) styled(r *wdRun, id string) {
	chain := d.chain(id, "character")
	if d.styles[id] == nil || len(chain) == 0 {
		return
	}
	was, own := *r, wdRun{}
	for _, s := range chain {
		d.runProps(r, s.r)
		d.runProps(&own, s.r)
	}
	r.bold, r.italic = was.bold != own.bold, was.italic != own.italic
	r.boldCs, r.italicCs = was.boldCs != own.boldCs, was.italicCs != own.italicCs
	r.caps, r.small, r.strike, r.hidden = was.caps != own.caps, was.small != own.small, was.strike != own.strike, was.hidden != own.hidden
}

// wdMarks are the colours of Word's highlighter.
var wdMarks = map[string]string{"yellow": "#FFFF00", "green": "#00FF00", "cyan": "#00FFFF", "magenta": "#FF00FF", "blue": "#0000FF",
	"red": "#FF0000", "darkBlue": "#000080", "darkCyan": "#008080", "darkGreen": "#008000", "darkMagenta": "#800080", "darkRed": "#800000",
	"darkYellow": "#808000", "darkGray": "#808080", "lightGray": "#C0C0C0", "black": "#000000", "white": "#FFFFFF"}
