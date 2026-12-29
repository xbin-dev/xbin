// docs_docx_css.go — the looks docs_docx_look.go finds, as CSS. A rule is
// written once: a look that comes back is the class it was given
// (wdView.class). Lengths are pixels, and where one is wide also a share of
// the frame's width (wdView.fluid), so that a page of paper keeps its
// proportions in a narrow frame. Nothing of the file's goes into a rule but
// numbers, colours that were parsed, and a font's name where it is plain
// letters (wdFontName).
package main

import (
	"regexp"
	"strconv"
	"strings"
)

// class is the name of a rule with these declarations.
func (d *wdView) class(css string) string {
	if css == "" {
		return ""
	}
	c, ok := d.classes[css]
	if !ok {
		c = "s" + strconv.Itoa(len(d.classes)+1)
		d.classes[css] = c
		d.rules.WriteString("." + c + "{" + css + "}\n")
		d.used += len(css) + len(c) + 4
	}
	return c
}

// fluid is a length whose part above wdFirm takes no larger a share of a
// narrow frame than of the paper: one further in than another stays so.
func (d *wdView) fluid(px float64) string {
	const wdFirm = 30
	size := max(px, -px)
	if size <= wdFirm || d.page.w <= 0 {
		return wdPx(px) + "px"
	}
	f, firm, share := "min(", wdPx(wdFirm)+"px + ", wdPx((size-wdFirm)/d.page.w*100)+"vw)"
	if px < 0 {
		f, firm = "max(", "-"+wdPx(wdFirm)+"px - "
	}
	return f + wdPx(px) + "px," + firm + share
}

// used is the look with what is about its script settled.
func (r wdRun) used() wdRun {
	if r.rtl || r.cs {
		r.bold, r.italic, r.size, r.font = r.boldCs, r.italicCs, r.sizeCs, orStr(r.fontCs, r.font)
	}
	r.boldCs, r.italicCs, r.sizeCs, r.fontCs, r.cs, r.hidden = false, false, 0, "", false, false
	return r
}

// ground is a paragraph's look as far as all its text can have it from the
// paragraph: an underline or a highlight could not be taken off again.
func (r wdRun) ground() wdRun {
	r = r.used()
	return wdRun{bold: r.bold, italic: r.italic, ink: r.ink, font: r.font, size: r.size}
}

func (d *wdView) fontSize(half float64) string {
	pt := strings.TrimSuffix(strconv.FormatFloat(half/2, 'f', 1, 64), ".0") + "pt"
	if half < 48 || d.page.w <= 0 { // a large title gives way in a narrow frame
		return pt
	}
	return "min(" + pt + "," + wdPx(half/2*4/3/d.page.w*220) + "vw)"
}

// runCSS is what of r isn't so already in a paragraph of look g; dark: what
// they are on is.
func (d *wdView) runCSS(r, g wdRun, dark bool) string {
	r = r.used()
	var b strings.Builder
	put := func(s ...string) {
		if b.Len() > 0 {
			b.WriteByte(';')
		}
		for _, x := range s {
			b.WriteString(x)
		}
	}
	if r.bold != g.bold {
		put("font-weight:", map[bool]string{true: "700", false: "400"}[r.bold])
	}
	if r.italic != g.italic {
		put("font-style:", map[bool]string{true: "italic", false: "normal"}[r.italic])
	}
	size := r.size
	switch r.vert {
	case "superscript":
		size *= 0.65
		put("vertical-align:super;line-height:0")
	case "subscript":
		size *= 0.65
		put("vertical-align:sub;line-height:0")
	}
	if size != g.size && size > 0 {
		put("font-size:", d.fontSize(size))
	}
	if r.font != g.font {
		put("font-family:", d.fontStack(r.font))
	}
	ground := orStr(r.mark, r.fill)
	if ground != "" {
		put("background:", ground)
		dark = wdDark(ground)
	}
	if ink := r.ink; ink != g.ink || ink == "" && ground != "" {
		if ink == "" {
			ink = map[bool]string{true: "#fff", false: "#000"}[dark]
		}
		put("color:", ink)
	}
	if r.under != "" || r.strike || r.strike2 {
		line := ""
		if r.under != "" {
			line = " underline"
		}
		if r.strike || r.strike2 {
			line += " line-through"
		}
		if r.under != "" && r.under != "solid" {
			line += " " + r.under
		} else if r.strike2 {
			line += " double"
		}
		if r.underInk != "" && r.under != "" {
			line += " " + r.underInk
		}
		put("text-decoration:", line[1:])
	}
	if r.caps {
		put("text-transform:uppercase")
	} else if r.small {
		put("font-variant:small-caps")
	}
	if r.gap != 0 {
		put("letter-spacing:", wdPx(min(max(r.gap, -5), 60)), "px")
	}
	if r.raise != 0 && r.vert != "superscript" && r.vert != "subscript" {
		put("position:relative;top:", wdPx(min(max(-r.raise, -60), 60)), "px")
	}
	if r.box.seen() {
		ink := orStr(r.box.ink, "currentColor")
		put("border:", wdPx(r.box.width), "px ", r.box.style, " ", ink)
	}
	return b.String()
}

// wdFontName: a font's name that can go into a style as it is.
var wdFontName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9 -]{0,39}$`)

// wdFonts are what stands in for a font of Word's where a computer has none
// of that name, the closest first.
var wdFonts = []struct{ names, stack string }{
	{"calibri|aptos|candara|corbel", "Carlito,'Segoe UI','Helvetica Neue',Arial,sans-serif"},
	{"cambria|constantia", "Caladea,Georgia,'Times New Roman',serif"},
	{"courier|consolas|mono|lucida console|typewriter|menlo|code|fixed|terminal", "'Liberation Mono','Courier New',monospace"},
	{"arial narrow|condensed", "'Arial Narrow','Liberation Sans Narrow',Arial,sans-serif"},
	{"times|garamond|georgia|palatino|book|century|baskerville|bodoni|caslon|minion|roman|didot|perpetua|rockwell|liberation serif|noto serif|latin modern|tinos|gelasio",
		"'Times New Roman','Liberation Serif',Tinos,serif"},
	{"comic|script|hand|brush|chancery", "'Comic Sans MS',cursive"},
	{"", "Arial,'Liberation Sans',Helvetica,sans-serif"},
}

// fontStack is a font as CSS: its own name where it can be one, then what is
// like it.
func (d *wdView) fontStack(name string) string {
	if name == "" {
		name = "Times New Roman"
	}
	low, stack := strings.ToLower(name), ""
	for _, f := range wdFonts {
		for _, w := range strings.Split(f.names, "|") {
			if stack == "" && w != "" && strings.Contains(low, w) && !(strings.Contains(low, "sans") && strings.HasSuffix(f.stack, ",serif")) {
				stack = f.stack
			}
		}
	}
	if stack == "" {
		stack = wdFonts[len(wdFonts)-1].stack
		if d.families[name] == "roman" {
			stack = "Georgia,'Times New Roman',serif"
		}
	}
	if wdFontName.MatchString(name) {
		stack = "'" + name + "'," + stack
	}
	return stack
}

// readFonts notes the fonts of a document that word/fontTable.xml says have
// serifs: a name alone doesn't tell.
func (d *wdView) readFonts(b []byte) {
	d.families = map[string]string{}
	r := newWdReader(d.ctx, b)
	if r.enter("fonts") != nil {
		return
	}
	for len(d.families) < 500 {
		n, err := r.block()
		if n == nil || err != nil {
			return
		}
		if n.name == "font" {
			d.families[n.attr("name")] = n.kid("family").val()
		}
	}
}

// lead is what the space before a paragraph adds to the one above it.
func (d *wdView) lead(before, above float64) float64 {
	if d.adds {
		return before
	}
	return max(before-above, 0)
}

// least is the height of a line that is to have so much at least. (It is
// worked out where it stands: larger text within the paragraph has to say it
// again for itself.)
func (p *wdPara) least() string { return "max(" + wdPx(p.line/15) + "px,1.17em)" }

// paraCSS is a paragraph's own rule. above: the space the one before it
// leaves. Of two that meet CSS takes the larger, as Word does; for a document
// that wants them added up (wdView.adds) the first is in the second.
func (d *wdView) paraCSS(p *wdPara, cx *wdCtx, before, after, above float64, same [2]bool) string {
	var b strings.Builder
	put := func(k, v string) { b.WriteString(k + ":" + v + ";") }
	dark := cx.dark
	pads := [4]float64{}
	if p.fill != "" {
		put("background", p.fill)
		dark = wdDark(p.fill)
	}
	// beside a paragraph with the same edges or ground the two are one box
	if same[0] {
		pads[wdTop], before = d.lead(before, above), 0
	} else if d.adds && before > 0 {
		before += above
	}
	if same[1] {
		pads[wdBottom], after = after, 0
	}
	put("margin", wdPx(before)+"px 0 "+wdPx(after)+"px")
	end := p.end
	start, in := p.sides()
	if e := p.edges[wdStart]; e.seen() { // (a box is drawn around the text's own place)
		start -= e.space + e.width
	}
	if e := p.edges[wdEnd]; e.seen() {
		end -= e.space + e.width
	}
	switch hang := -p.first - in; {
	case hang > 0 && start > hang: // what hangs out has its room in a narrow frame too
		put("margin-inline-start", "calc("+d.fluid(hang)+" + "+d.fluid(start-hang)+")")
	case start != 0:
		put("margin-inline-start", d.fluid(start))
	}
	if end != 0 {
		put("margin-inline-end", d.fluid(end))
	}
	if p.first != 0 {
		put("text-indent", d.fluid(p.first))
	}
	if p.align != "" {
		put("text-align", p.align)
	}
	for i, side := range [...]string{"top", "inline-start", "bottom", "inline-end"} {
		e := p.edges[i]
		if i == wdTop && same[0] {
			e = p.edges[wdBetween]
		}
		if i == wdBottom && same[1] {
			e = wdEdge{}
		}
		if e.seen() {
			put("border-"+side, e.css())
			pads[i] += e.space
		}
		if i == wdStart && in > 0 {
			put("padding-"+side, "calc("+d.fluid(in)+" + "+wdPx(pads[i])+"px)")
		} else if pads[i] > 0 {
			put("padding-"+side, wdPx(pads[i])+"px")
		}
	}
	switch p.rule {
	case "exact":
		put("line-height", wdPx(p.line/15)+"px")
	case "atLeast":
		put("line-height", p.least())
	default:
		put("line-height", strconv.FormatFloat(p.line/240*1.17, 'f', 2, 64))
	}
	b.WriteString(d.runCSS(p.base.ground(), wdRun{size: -1, font: "-", ink: "-"}, dark))
	b.WriteByte(';')
	return b.String()
}
