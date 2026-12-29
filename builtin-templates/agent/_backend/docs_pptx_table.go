// docs_pptx_table.go — the tables of a deck as HTML (D442): their cells with
// fills, lines and merges, over the parts of the table's style each one is
// in (first row, bands, last column).
package main

import (
	"fmt"
	"strings"
)

// The table styles the file only has the name of where nobody changed them:
// pvMedium is the one PowerPoint gives a new table, in an accent ACC; pvGrid
// has lines alone.
var (
	pvMedium = `<tblStyle><wholeTbl><tcTxStyle><schemeClr val="dk1"/></tcTxStyle><tcStyle>` + pvBorders("lt1") + pvAccent(`<tint val="20000"/>`) + `</tcStyle></wholeTbl>` +
		`<band1H><tcStyle>` + pvAccent(`<tint val="40000"/>`) + `</tcStyle></band1H><band1V><tcStyle>` + pvAccent(`<tint val="40000"/>`) + `</tcStyle></band1V>` +
		pvHeading("lastCol") + pvHeading("firstCol") + pvHeading("lastRow") + pvHeading("firstRow") + `</tblStyle>`
	pvGrid = `<tblStyle><wholeTbl><tcTxStyle><schemeClr val="tx1"/></tcTxStyle><tcStyle>` + pvBorders("tx1") + `</tcStyle></wholeTbl></tblStyle>`
)

func pvAccent(change string) string {
	return `<fill><solidFill><schemeClr val="ACC">` + change + `</schemeClr></solidFill></fill>`
}

func pvHeading(part string) string {
	return `<` + part + `><tcTxStyle b="on"><schemeClr val="lt1"/></tcTxStyle><tcStyle>` + pvAccent("") + `</tcStyle></` + part + `>`
}

func pvBorders(color string) string {
	s := "<tcBdr>"
	for _, side := range []string{"left", "right", "top", "bottom", "insideH", "insideV"} {
		s += `<` + side + `><ln w="12700"><solidFill><schemeClr val="` + color + `"/></solidFill></ln></` + side + `>`
	}
	return s + "</tcBdr>"
}

// tableStyle is a table's style by its id: the file's, or what PowerPoint
// has under that name.
func (d *pvDeck) tableStyle(id string) *pvNode {
	id = strings.ToUpper(strings.TrimSpace(id))
	if s, ok := d.tables[id]; ok {
		return s
	}
	src := ""
	switch id {
	case "", "{2D5ABB26-0587-4C30-8999-92F81FD0307C}": // no style, no grid
		return nil
	case "{5940675A-B579-460E-94D1-54222C63F5DA}":
		src = pvGrid
	case "{073A0DAA-6AF3-43AB-8588-CEC1D06C72B9}":
		src = strings.ReplaceAll(pvMedium, "ACC", "dk1")
	default:
		n := map[string]string{"{21E4AEA4-8DFA-4A89-87EB-49C32662AFE0}": "2", "{F5AB1C69-6EDB-4FF4-983F-18BD219EF322}": "3", "{00A15C55-8517-42AA-B614-E9B94910E393}": "4",
			"{7DF18680-E054-41AD-8BC1-D1AEF772440D}": "5", "{93296810-A885-4BE3-A3E7-6D5BEEA58F35}": "6"}[id]
		src = strings.ReplaceAll(pvMedium, "ACC", "accent"+orStr(n, "1"))
	}
	budget := pvMaxNodes
	s, _ := pvParse(d.ctx, []byte(src), &budget)
	if len(d.tables) < 100 {
		d.tables[id] = s
	}
	return s
}

// table draws an <a:tbl>.
func (s *pvSlide) table(tbl *pvNode, part string) string {
	d, l := s.d, s.look
	pr := tbl.k("tblPr")
	style := d.tableStyle(string(pr.k("tableStyleId").textOf()))
	on := func(name string) bool { return xmlTrue(pr.a(name)) }
	var cols []float64
	all := 0.0
	for _, c := range tbl.k("tblGrid").all() {
		if len(cols) < 1000 {
			w := min(max(c.f("w", 0), 0), 1e9)
			cols, all = append(cols, w), all+w
		}
	}
	var rows []*pvNode
	for _, r := range tbl.all() {
		if r.name == "tr" {
			rows = append(rows, r)
		}
	}
	var b strings.Builder
	b.WriteString(`<table style="width:` + d.cq(all))
	apart := "" // what each cell says for itself
	if on("rtl") {
		b.WriteString(";direction:rtl")
		apart = ";direction:ltr"
	}
	b.WriteString(`"><colgroup>`)
	for _, w := range cols {
		b.WriteString(`<col style="width:` + d.cq(w) + `">`)
	}
	b.WriteString("</colgroup>")
	wide := len(cols)
	room := func(places int) {
		if d.grid += places; d.grid > pvMaxGrid {
			d.over = true
		}
	}
	for i, r := range rows {
		if room(wide); d.full(s.b.Len() + b.Len()) {
			break
		}
		b.WriteString(`<tr style="height:` + d.cq(min(max(r.f("h", 0), 0), 1e9)) + `">`)
		c := -1
		for _, tc := range r.kids {
			if tc.name != "tc" {
				continue
			}
			if c++; c >= wide {
				wide++
				room(i + 1)
			}
			if xmlTrue(tc.a("hMerge")) || xmlTrue(tc.a("vMerge")) || d.full(s.b.Len()+b.Len()) {
				continue
			}
			// the parts of the table's style this cell is in, the plainest first
			parts := []*pvNode{style.k("wholeTbl")}
			band := func(at int, head bool, a, b string) {
				if head {
					at--
				}
				if at >= 0 {
					parts = append(parts, style.k([]string{a, b}[at%2]))
				}
			}
			if on("bandRow") {
				band(i, on("firstRow"), "band1H", "band2H")
			}
			if on("bandCol") {
				band(c, on("firstCol"), "band1V", "band2V")
			}
			for _, p := range []struct {
				name string
				in   bool
			}{{"lastCol", c == len(cols)-1}, {"firstCol", c == 0}, {"lastRow", i == len(rows)-1}, {"firstRow", i == 0}} {
				if p.in && on(p.name) {
					parts = append(parts, style.k(p.name))
				}
			}
			var fill pvPaint
			var lines [4]pvLine // left, top, right, bottom
			var ink pvColor
			var bold bool
			for _, p := range parts {
				if f := l.paint(p.k("tcStyle", "fill"), part, pvPaint{}, pvColor{}); f.kind != 0 {
					fill = f
				}
				if c := l.color(p.k("tcTxStyle"), pvColor{}); c.ok {
					ink = c
				}
				if p.k("tcTxStyle").a("b") == "on" {
					bold = true
				}
				for j, side := range []string{"left", "top", "right", "bottom"} {
					if p == parts[0] && (j == 0 && c > 0 || j == 2 && c < len(cols)-1) {
						side = "insideV"
					} else if p == parts[0] && (j == 1 && i > 0 || j == 3 && i < len(rows)-1) {
						side = "insideH"
					}
					lines[j] = l.line(p.k("tcStyle", "tcBdr", side, "ln"), part, lines[j], pvColor{})
				}
			}
			cp := tc.k("tcPr")
			if f := l.paint(cp, part, pvPaint{}, pvColor{}); f.kind != 0 {
				fill = f
			}
			for j, side := range []string{"lnL", "lnT", "lnR", "lnB"} {
				if ln := cp.k(side); ln != nil {
					if lines[j].w == 0 {
						lines[j].w = 1
					}
					lines[j] = l.line(ln, part, lines[j], pvColor{})
				}
			}
			b.WriteString("<td")
			if n := min(int(tc.f("gridSpan", 1)), wide-c); n > 1 {
				fmt.Fprintf(&b, ` colspan="%d"`, n)
			}
			down := max(min(int(tc.f("rowSpan", 1)), len(rows)-i), 1)
			if down > 1 {
				fmt.Fprintf(&b, ` rowspan="%d"`, down)
			}
			above, below := cp.f("marT", 45720), cp.f("marB", 45720)
			b.WriteString(` style="padding:` + d.cq(above) + " " + d.cq(cp.f("marR", 91440)) + " " + d.cq(below) + " " + d.cq(cp.f("marL", 91440)) + apart)
			switch fill.kind {
			case 's':
				b.WriteString(";background:" + fill.c.css())
			case 'g':
				b.WriteString(";background:" + fill.cssGradient())
			}
			for j, side := range []string{"left", "top", "right", "bottom"} {
				if lines[j].shown() {
					how := "solid"
					if lines[j].dash != "" && lines[j].dash != "solid" {
						how = "dashed"
					}
					b.WriteString(";border-" + side + ":" + d.cq(lines[j].w*pvPt) + " " + how + " " + lines[j].p.flat().css())
				}
			}
			switch cp.a("anchor") {
			case "ctr":
				b.WriteString(";vertical-align:middle")
			case "b":
				b.WriteString(";vertical-align:bottom")
			}
			b.WriteString(`">`)
			body := tc.k("txBody")
			d.around = s.b.Len() + b.Len()
			text, _, _ := d.text(body, &pvText{look: l, number: s.number, under: []*pvNode{d.defaults}, over: []*pvNode{body.k("lstStyle")}, base: func(p *pvPara) {
				if ink.ok {
					p.color = ink
				}
				p.bold = p.bold || bold
			}})
			d.around = 0
			if css, turn := pvTurned(cp.a("vert")); css != "" { // a heading on its side: as long as its cell is high
				high := -above - below
				for _, r := range rows[i : i+down] {
					high += r.f("h", 0)
				}
				css += "height:" + d.cq(max(high, 0)) + ";margin:"
				switch at := cp.a("anchor"); {
				case at == "ctr":
					css += "0 auto"
				case (at == "b") == (turn == 0):
					css += "0"
				default:
					css += "0 0 0 auto"
				}
				if turn != 0 {
					css += ";transform:rotate(" + pvNum(turn) + "deg)"
				}
				text = `<div style="` + css + `">` + text + "</div>"
			}
			b.WriteString(text + "</td>")
		}
		b.WriteString("</tr>")
	}
	return b.String() + "</table>"
}
