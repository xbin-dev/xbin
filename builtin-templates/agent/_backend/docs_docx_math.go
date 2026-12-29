// docs_docx_math.go — a Word document's equations (OMML) as MathML, which
// browsers draw by themselves (docs_docx_view.go).
package main

import (
	"strings"
	"unicode"
)

// math draws an m:oMath, or an m:oMathPara: one on a line of its own.
func (d *wdView) math(n *wdNode) string {
	var b strings.Builder
	d.marks++
	if n.name != "m:oMathPara" {
		d.put(&b, "<math>")
		d.mathRow(&b, n.kids)
		d.put(&b, "</math>")
		return b.String()
	}
	wdEach(n.kids, func(k *wdNode) {
		if k.name == "m:oMath" {
			d.put(&b, `<span class="mw"><math display="block">`)
			d.mathRow(&b, k.kids)
			d.put(&b, "</math></span>")
		}
	})
	return b.String()
}

func (d *wdView) mathRow(b *strings.Builder, kids []*wdNode) {
	d.put(b, "<mrow>")
	wdEach(kids, func(k *wdNode) {
		if !d.full() {
			d.mathPiece(b, k)
		}
	})
	d.put(b, "</mrow>")
}

// mathOf puts the named parts of k into one MathML element, in its order.
func (d *wdView) mathOf(b *strings.Builder, tag string, k *wdNode, parts ...string) {
	d.put(b, "<", tag, ">")
	for _, p := range parts {
		d.mathRow(b, k.kid(p).all())
	}
	name, _, _ := strings.Cut(tag, " ")
	d.put(b, "</", name, ">")
}

func (d *wdView) mathPiece(b *strings.Builder, k *wdNode) {
	pr := k.kid(k.name + "Pr")
	char := func(name, usual string) string { // a sign the properties name; there and empty: none
		if c := pr.kid(name); c != nil {
			return wdCut(c.val(), 8)
		}
		return usual
	}
	mo := func(s, more string) {
		d.put(b, "<mo", more, ">")
		d.text(b, s)
		d.put(b, "</mo>")
	}
	switch k.name {
	case "m:r":
		d.mathText(b, k)
	case "r", "hyperlink": // (text among the signs)
		d.put(b, "<mtext>")
		d.text(b, k.words("t", 2000))
		d.put(b, "</mtext>")
	case "m:f":
		tag := "mfrac"
		if t := pr.kid("m:type").val(); t == "noBar" {
			tag = `mfrac linethickness="0"`
		}
		d.mathOf(b, tag, k, "m:num", "m:den")
	case "m:sSup":
		d.mathOf(b, "msup", k, "m:e", "m:sup")
	case "m:sSub":
		d.mathOf(b, "msub", k, "m:e", "m:sub")
	case "m:sSubSup":
		d.mathOf(b, "msubsup", k, "m:e", "m:sub", "m:sup")
	case "m:sPre":
		d.put(b, "<mmultiscripts>")
		d.mathRow(b, k.kid("m:e").all())
		d.put(b, "<mprescripts/>")
		d.mathRow(b, k.kid("m:sub").all())
		d.mathRow(b, k.kid("m:sup").all())
		d.put(b, "</mmultiscripts>")
	case "m:rad":
		if deg := k.kid("m:deg"); len(deg.all()) == 0 || pr.kid("m:degHide").on() {
			d.mathOf(b, "msqrt", k, "m:e")
		} else {
			d.mathOf(b, "mroot", k, "m:e", "m:deg")
		}
	case "m:nary":
		sub, sup := k.kid("m:sub"), k.kid("m:sup")
		if pr.kid("m:subHide").on() {
			sub = nil
		}
		if pr.kid("m:supHide").on() {
			sup = nil
		}
		tag, sign := "munderover", char("m:chr", "∫")
		if at := pr.kid("m:limLoc").val(); at == "subSup" || at == "" && strings.ContainsAny(sign, "∫∬∭∮∯∰") {
			tag = "msubsup"
		}
		d.put(b, "<", tag, ">")
		mo(sign, ` largeop="true"`)
		d.mathRow(b, sub.all())
		d.mathRow(b, sup.all())
		d.put(b, "</", tag, ">")
		d.mathRow(b, k.kid("m:e").all())
	case "m:d": // (a row of its own: its brackets are as high as what is in them)
		d.put(b, "<mrow>")
		if s := char("m:begChr", "("); s != "" {
			mo(s, ` stretchy="true"`)
		}
		first := true
		for _, e := range k.kids {
			if e.name != "m:e" {
				continue
			}
			if !first {
				mo(char("m:sepChr", "|"), "")
			}
			first = false
			d.mathRow(b, e.kids)
		}
		if s := char("m:endChr", ")"); s != "" {
			mo(s, ` stretchy="true"`)
		}
		d.put(b, "</mrow>")
	case "m:func":
		d.mathRow(b, k.kid("m:fName").all())
		mo("\u2061", "")
		d.mathRow(b, k.kid("m:e").all())
	case "m:limLow":
		d.mathOf(b, "munder", k, "m:e", "m:lim")
	case "m:limUpp":
		d.mathOf(b, "mover", k, "m:e", "m:lim")
	case "m:acc", "m:bar", "m:groupChr":
		tag, sign := "mover", char("m:chr", map[string]string{"m:acc": "\u0302", "m:bar": "‾", "m:groupChr": "⏟"}[k.name])
		if p := pr.kid("m:pos").val(); p == "bot" || p == "" && k.name != "m:acc" {
			tag = "munder"
		}
		d.put(b, "<", tag, map[bool]string{true: ` accent="true"`}[tag == "mover"], ">")
		d.mathRow(b, k.kid("m:e").all())
		mo(wdSpacing(sign), "")
		d.put(b, "</", tag, ">")
	case "m:m", "m:eqArr":
		d.put(b, "<mtable>")
		for _, r := range k.kids {
			if r.name != "m:mr" && r.name != "m:e" {
				continue
			}
			d.put(b, "<mtr>")
			if r.name == "m:e" {
				d.put(b, "<mtd>")
				d.mathRow(b, r.kids)
				d.put(b, "</mtd>")
			}
			for _, e := range r.kids {
				if e.name == "m:e" && r.name == "m:mr" {
					d.put(b, "<mtd>")
					d.mathRow(b, e.kids)
					d.put(b, "</mtd>")
				}
			}
			d.put(b, "</mtr>")
		}
		d.put(b, "</mtable>")
	case "m:box", "m:borderBox", "m:phant":
		d.mathRow(b, k.kid("m:e").all())
	}
}

// wdSpacing is an accent that stands by itself: one that combines would sit
// on whatever comes before it.
func wdSpacing(s string) string {
	switch s {
	case "\u0300":
		return "`"
	case "\u0301":
		return "´"
	case "\u0302":
		return "^"
	case "\u0303":
		return "~"
	case "\u0304", "\u0305":
		return "‾"
	case "\u0306":
		return "˘"
	case "\u0307":
		return "˙"
	case "\u0308":
		return "¨"
	case "\u030C":
		return "ˇ"
	case "\u20D7":
		return "→"
	}
	return s
}

// mathText writes a run of signs: each a letter, a number, or an operator.
func (d *wdView) mathText(b *strings.Builder, n *wdNode) {
	pr := n.kid("m:rPr")
	s := n.words("m:t", 20_000)
	if pr.kid("m:nor").on() {
		d.put(b, "<mtext>")
		d.text(b, s)
		d.put(b, "</mtext>")
		return
	}
	upright := pr.kid("m:sty").val() == "p" || pr.kid("m:sty").val() == "b"
	rs := []rune(s)
	for i := 0; i < len(rs) && !d.full(); {
		c, j := rs[i], i+1
		tag := "mo"
		switch {
		case unicode.IsDigit(c):
			for j < len(rs) && (unicode.IsDigit(rs[j]) || (rs[j] == '.' || rs[j] == ',') && j+1 < len(rs) && unicode.IsDigit(rs[j+1])) {
				j++
			}
			tag = "mn"
		case unicode.IsLetter(c):
			for upright && j < len(rs) && unicode.IsLetter(rs[j]) {
				j++
			}
			tag = "mi"
		case unicode.IsSpace(c):
			tag = "mtext"
			c = '\u00A0'
		}
		more := ""
		if tag == "mi" && upright && j == i+1 {
			more = ` mathvariant="normal"`
		}
		d.put(b, "<", tag, more, ">")
		if tag == "mtext" {
			d.text(b, string(c))
		} else {
			d.text(b, string(rs[i:j]))
		}
		d.put(b, "</", tag, ">")
		i = j
	}
}
