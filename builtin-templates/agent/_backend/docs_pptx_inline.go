// docs_pptx_inline.go — what a deck's paragraph is made of (D442): its runs
// with their looks, formulas as a line of text, and tab stops.
//
// A page can't put text at a stop the way a deck does: here what stands
// before a tab is a box as wide as the way to its stop. How wide a text is
// can only be guessed, and only to tell which stop is the next one.
package main

import (
	"cmp"
	"fmt"
	"html"
	"math"
	"slices"
	"strconv"
	"strings"
)

// pvRun is a piece of a paragraph in one look, or a break between lines.
type pvRun struct {
	s  string
	c  pvChar
	br bool
}

func (t *pvText) runs(para *pvNode, p pvChar) (l []pvRun) {
	for _, r := range para.kids {
		c, s := p, ""
		switch r.name {
		case "br":
			l = append(l, pvRun{br: true})
			continue
		case "r", "fld":
			t.look.char(&c, r.k("rPr"))
			s = string(r.k("t").textOf())
			if r.name == "fld" && r.a("type") == "slidenum" && (s == "" || strings.ContainsAny(s, "‹<")) {
				s = strconv.Itoa(t.number)
			}
			s = pvSymbols(s, r.k("rPr", "sym").a("typeface"))
		case "m", "oMath", "oMathPara":
			c.font, c.italic = "Cambria Math", true
			s = pvMaths(r, 0)
		default:
			continue
		}
		l = append(l, pvRun{s: s, c: c})
	}
	return l
}

// --- formulas ---------------------------------------------------------------

var (
	pvRaised  = strings.NewReplacer("0", "⁰", "1", "¹", "2", "²", "3", "³", "4", "⁴", "5", "⁵", "6", "⁶", "7", "⁷", "8", "⁸", "9", "⁹", "+", "⁺", "-", "⁻", "−", "⁻", "n", "ⁿ", "i", "ⁱ")
	pvLowered = strings.NewReplacer("0", "₀", "1", "₁", "2", "₂", "3", "₃", "4", "₄", "5", "₅", "6", "₆", "7", "₇", "8", "₈", "9", "₉", "+", "₊", "-", "₋", "−", "₋", "n", "ₙ", "i", "ᵢ")
)

// pvMaths is a formula as one writes it in a line: a fraction with a stroke,
// exponents and indices raised and lowered where there are such signs.
func pvMaths(n *pvNode, depth int) string {
	if n == nil || depth > 40 {
		return ""
	}
	part := func(name string) string { return pvMaths(n.k(name), depth+1) }
	group := func(s string) string { // what has to be held together
		if strings.ContainsAny(s, " +-−/=") {
			return "(" + s + ")"
		}
		return s
	}
	moved := func(s, sign string, to *strings.Replacer) string {
		if s == "" {
			return ""
		}
		if v := to.Replace(s); !strings.ContainsAny(v, s) { // (there is a sign for each of its letters)
			return v
		}
		if runeLen(s) > 1 {
			s = "(" + s + ")"
		}
		return sign + s
	}
	sign := func(of, name, def string) string {
		if k := n.k(of, name); k != nil {
			return k.a("val")
		}
		return def
	}
	switch n.name {
	case "r":
		return string(n.k("t").textOf())
	case "f":
		return group(part("num")) + "/" + group(part("den"))
	case "rad":
		return moved(part("deg"), "", pvRaised) + "√" + group(part("e"))
	case "sSup", "sSub", "sSubSup":
		return part("e") + moved(part("sub"), "_", pvLowered) + moved(part("sup"), "^", pvRaised)
	case "nary":
		return sign("naryPr", "chr", "∫") + moved(part("sub"), "_", pvLowered) + moved(part("sup"), "^", pvRaised) + " " + part("e")
	case "acc":
		return part("e") + sign("accPr", "chr", "\u0302")
	case "func":
		return part("fName") + " " + part("e")
	case "limLow", "limUpp":
		return part("e") + moved(part("lim"), "_", pvLowered)
	case "d", "m", "mr", "eqArr": // (m is a matrix, and what PowerPoint puts around a formula)
		between, ends := "; ", [2]string{}
		switch n.name {
		case "mr":
			between = " "
		case "d":
			between, ends = sign("dPr", "sepChr", "|"), [2]string{sign("dPr", "begChr", "("), sign("dPr", "endChr", ")")}
		}
		var l []string
		for _, k := range n.kids {
			if s := pvMaths(k, depth+1); s != "" {
				l = append(l, s)
			}
		}
		return ends[0] + strings.Join(l, between) + ends[1]
	}
	var b strings.Builder
	for _, k := range n.kids {
		b.WriteString(pvMaths(k, depth+1))
	}
	return b.String()
}

// --- tab stops --------------------------------------------------------------

// pvTab is a tab stop, in EMU from the text's left side. end: what follows
// the tab ends there (a page number at the right).
type pvTab struct {
	at  float64
	end bool
}

func pvTabs(n *pvNode) (l []pvTab) {
	for _, k := range n.kids {
		if at := k.f("pos", 0); at > 0 && len(l) < 32 {
			how := k.a("algn")
			l = append(l, pvTab{at, how == "r" || how == "dec"})
		}
	}
	slices.SortFunc(l, func(a, b pvTab) int { return cmp.Compare(a.at, b.at) })
	return l
}

// tabbed writes runs whose tabs go to stops: first is where the first line
// begins, left where the others do, step how far apart the stops are after
// the last one of l. span writes a piece of a run, told how much is written.
func (d *pvDeck) tabbed(runs []pvRun, l []pvTab, first, left, step, scale float64, span func(r pvRun, more int) string) string {
	type piece struct { // what stands between two tabs
		html []string
		wide float64
	}
	var out strings.Builder
	line := []piece{{}}
	x, written := first, 0
	flush := func() {
		for i := 0; i < len(line)-1; i++ {
			to := pvTab{at: (math.Floor((x+line[i].wide)/step) + 1) * step}
			for _, t := range l {
				if t.at > x+line[i].wide {
					to = t
					break
				}
			}
			class, inner := "j", strings.Join(line[i].html, "")
			if to.end { // the two of them, one at each end
				class, inner = "j w", "<span>"+inner+"</span><span>"+strings.Join(line[i+1].html, "")+"</span>"
				line[i+1] = piece{}
			}
			fmt.Fprintf(&out, `<span class="%s" style="min-width:%s">%s</span>`, class, d.cq(to.at-x), inner)
			x = to.at
		}
		out.WriteString(strings.Join(line[len(line)-1].html, ""))
		line, x = []piece{{}}, left
	}
	for _, r := range runs {
		if d.over {
			break
		}
		if r.br {
			flush()
			out.WriteString("<br>")
			continue
		}
		for i, s := range strings.Split(r.s, "\t") {
			if i > 0 {
				line = append(line, piece{})
				written += 60 // (about what the box of the piece before takes)
			}
			if s != "" {
				at := &line[len(line)-1]
				at.html = append(at.html, span(pvRun{s: s, c: r.c}, written))
				at.wide += float64(runeLen(s)) * r.c.size * scale * pvPt / 2
				written += len(at.html[len(at.html)-1])
			}
		}
	}
	flush()
	return out.String()
}

// pvSpan is text in a look of its own ("" twice: in that of its paragraph).
func pvSpan(class, css, s string) string {
	s = html.EscapeString(s)
	if class == "" && css == "" {
		return s
	}
	if class != "" {
		class = ` class="` + class + `"`
	}
	if css != "" {
		css = ` style="` + css + `"`
	}
	return "<span" + class + css + ">" + s + "</span>"
}
