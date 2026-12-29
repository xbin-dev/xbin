// docs_docx_list.go — the numbers and bullets of a Word document's lists, as
// Word counts them (docs_docx_view.go): a list is an instance (w:num) of a
// definition (w:abstractNum) of nine levels, and all the instances of one
// definition count on from each other, unless an instance starts again. And
// the signs of the fonts that have pictures for letters (Symbol, Wingdings),
// as the characters every font has.
package main

import (
	"strconv"
	"strings"
)

type wdLevel struct {
	start   int
	form    string // w:numFmt
	text    string // "%1.%2"
	suff    string // what follows the number: tab, space, nothing
	jc      string
	style   string // the paragraph style of this level
	restart int    // the level (from 1) that starts it again; 0 none, -1 any above
	legal   bool   // the numbers of the levels above it in digits
	p, r    *wdNode
}

type wdList struct {
	levels [9]*wdLevel
	link   string // a list style that has the levels
}

type wdListUse struct {
	list   string
	levels map[int]*wdLevel // this instance's own
	starts map[int]int      // where it starts again
}

func (d *wdView) readLists(b []byte) {
	d.lists, d.nums = map[string]*wdList{}, map[string]*wdListUse{}
	r := newWdReader(d.ctx, b)
	if r.enter("numbering") != nil {
		return
	}
	for len(d.lists)+len(d.nums) < 20_000 {
		n, err := r.block()
		if n == nil || err != nil {
			return
		}
		switch n.name {
		case "abstractNum":
			l := &wdList{link: n.kid("numStyleLink").val()}
			for _, k := range n.kids {
				if k.name == "lvl" {
					l.levels[wdInt(k.attr("ilvl"), 0, 0, 8)] = wdLevelOf(k)
				}
			}
			d.lists[n.attr("abstractNumId")] = l
		case "num":
			m := &wdListUse{list: n.kid("abstractNumId").val(), levels: map[int]*wdLevel{}, starts: map[int]int{}}
			for _, k := range n.kids {
				if k.name != "lvlOverride" {
					continue
				}
				at := wdInt(k.attr("ilvl"), 0, 0, 8)
				if l := k.kid("lvl"); l != nil {
					m.levels[at] = wdLevelOf(l)
				}
				if s := k.kid("startOverride"); s != nil {
					m.starts[at] = wdInt(s.val(), 1, 0, 1<<20)
				}
			}
			d.nums[n.attr("numId")] = m
		}
	}
}

func wdLevelOf(n *wdNode) *wdLevel {
	l := &wdLevel{start: wdInt(n.kid("start").val(), 0, 0, 1<<20), form: orStr(n.kid("numFmt").val(), "decimal"), text: n.kid("lvlText").val(),
		suff: orStr(n.kid("suff").val(), "tab"), jc: n.kid("lvlJc").val(), style: n.kid("pStyle").val(), restart: -1,
		legal: n.kid("isLgl").on(), p: n.kid("pPr"), r: n.kid("rPr")}
	if k := n.kid("lvlRestart"); k != nil {
		l.restart = wdInt(k.val(), -1, 0, 9)
	}
	return l
}

// listOf is the definition a list counts by, and its name.
func (d *wdView) listOf(num string) (*wdList, string) {
	m := d.nums[num]
	if m == nil {
		return nil, ""
	}
	id := m.list
	l := d.lists[id]
	if l != nil && l.link != "" { // the levels are those of a list style
		if s := d.styles[l.link]; s != nil {
			if n := d.nums[s.p.get("numPr", "numId").val()]; n != nil && d.lists[n.list] != nil {
				return d.lists[n.list], n.list
			}
		}
	}
	return l, id
}

func (d *wdView) listLevel(num string, at int) *wdLevel {
	l, _ := d.listOf(num)
	if l == nil {
		return nil
	}
	if own := d.nums[num].levels[at]; own != nil {
		return own
	}
	return l.levels[at]
}

// levelOf is the level of a list that a paragraph style is for (0: none says so).
func (d *wdView) levelOf(num, style string) int {
	if l, _ := d.listOf(num); l != nil && style != "" {
		for i, v := range l.levels {
			if v != nil && v.style == style {
				return i
			}
		}
	}
	return 0
}

// wdCount is where a definition's levels are; on: there was an item of it.
type wdCount struct {
	n    [9]int
	on   [9]bool
	seen map[string]bool // the instances that started again already
}

// number counts one more item of a paragraph's list, and is what stands
// before it (nil: nothing does).
func (d *wdView) number(p *wdPara) (string, *wdLevel) {
	l := d.listLevel(p.num, p.at)
	if l == nil {
		return "", nil
	}
	_, id := d.listOf(p.num)
	c := d.counts[id]
	if c == nil {
		c = &wdCount{seen: map[string]bool{}}
		d.counts[id] = c
	}
	if k := p.num + "/" + strconv.Itoa(p.at); !c.seen[k] {
		c.seen[k] = true
		if s, ok := d.nums[p.num].starts[p.at]; ok {
			c.n[p.at], c.on[p.at] = s-1, true
		}
	}
	for i := 0; i <= p.at; i++ {
		switch v := d.listLevel(p.num, i); {
		case c.on[i] && i == p.at:
			c.n[i]++
		case !c.on[i]: // (one above that had no item yet counts as begun)
			c.n[i], c.on[i] = 0, true
			if v != nil {
				c.n[i] = v.start
			}
		}
	}
	for i := p.at + 1; i < 9; i++ {
		if v := d.listLevel(p.num, i); v == nil || v.restart < 0 || v.restart > p.at {
			c.on[i] = false
		}
	}
	if l.form == "bullet" {
		return wdSigns(l.text, wdFontOf(l.r)), l
	}
	if l.form == "none" && !strings.Contains(l.text, "%") {
		return l.text, l
	}
	var b strings.Builder
	for i := 0; i < len(l.text); i++ {
		if ch := l.text[i]; ch != '%' || i+1 >= len(l.text) || l.text[i+1] < '1' || l.text[i+1] > '9' {
			b.WriteByte(ch)
			continue
		}
		i++
		at := int(l.text[i] - '1')
		form := "decimal"
		if v := d.listLevel(p.num, at); v != nil && (!l.legal || at == p.at) {
			form = v.form
		}
		b.WriteString(wdNumber(c.n[at], form))
	}
	return b.String(), l
}

func wdFontOf(r *wdNode) string {
	f := r.kid("rFonts")
	return orStr(f.attr("ascii"), orStr(f.attr("hAnsi"), f.attr("cs")))
}

// wdNumber writes a number the way a level asks for.
func wdNumber(n int, form string) string {
	switch form {
	case "none", "bullet":
		return ""
	case "decimalZero":
		if n >= 0 && n < 10 {
			return "0" + strconv.Itoa(n)
		}
	case "lowerLetter", "upperLetter":
		if n < 1 || n > 26*40 {
			break
		}
		s := strings.Repeat(string(rune('a'+(n-1)%26)), (n-1)/26+1)
		if form == "upperLetter" {
			s = strings.ToUpper(s)
		}
		return s
	case "lowerRoman", "upperRoman":
		if n < 1 || n > 4999 {
			break
		}
		var b strings.Builder
		for _, r := range [...]struct {
			v int
			s string
		}{{1000, "m"}, {900, "cm"}, {500, "d"}, {400, "cd"}, {100, "c"}, {90, "xc"}, {50, "l"}, {40, "xl"}, {10, "x"}, {9, "ix"}, {5, "v"}, {4, "iv"}, {1, "i"}} {
			for ; n >= r.v; n -= r.v {
				b.WriteString(r.s)
			}
		}
		if form == "upperRoman" {
			return strings.ToUpper(b.String())
		}
		return b.String()
	case "ordinal":
		s := "th"
		if t := n % 100; t < 11 || t > 13 {
			s = map[int]string{1: "st", 2: "nd", 3: "rd"}[n%10]
		}
		return strconv.Itoa(n) + orStr(s, "th")
	}
	return strconv.Itoa(n)
}

// --- signs -----------------------------------------------------------------

// wdSignFonts: a font's signs from the character U+0020 on, U+00A0 on; a
// space where there is none to put for it.
var wdSignFonts = map[string][2]string{
	"symbol": {
		` !∀#∃%&∋()∗+,−./0123456789:;<=>?≅ΑΒΧΔΕΦΓΗΙϑΚΛΜΝΟΠΘΡΣΤΥςΩΞΨΖ[∴]⊥_‾αβχδεφγηιϕκλμνοπθρστυϖωξψζ{|}∼`,
		`€ϒ′≤⁄∞ƒ♣♦♥♠↔←↑→↓°±″≥×∝∂•÷≠≡≈…⏐⎯↵ℵℑℜ℘⊗⊕∅∩∪⊃⊇⊄⊂⊆∈∉∠∇®©™∏√⋅¬∧∨⇔⇐⇑⇒⇓◊⟨®©™∑⎛⎜⎝⎡⎢⎣⎧⎨⎩⎪ ⟩∫⌠⎮⌡⎞⎟⎠⎤⎥⎦⎫⎬⎭`,
	},
}

// wdOtherSigns are the signs of the other fonts that lists and forms use.
var wdOtherSigns = map[string]map[rune]rune{
	"wingdings": {0x22: '✂', 0x28: '☎', 0x29: '✆', 0x2A: '✉', 0x36: '⌛', 0x3F: '✍', 0x41: '✌', 0x45: '☜', 0x46: '☞', 0x47: '☝', 0x48: '☟',
		0x4A: '☺', 0x4C: '☹', 0x4F: '⚐', 0x51: '✈', 0x52: '☼', 0x54: '❄', 0x6C: '●', 0x6D: '❍', 0x6E: '■', 0x6F: '□', 0x70: '❐', 0x71: '❑', 0x72: '❒',
		0x73: '⬧', 0x74: '⧫', 0x75: '◆', 0x76: '❖', 0x77: '⬥', 0x78: '☒', 0x7B: '❀', 0x7C: '✿', 0x7D: '❝', 0x7E: '❞', 0x80: '⓪', 0x8B: '⓿',
		0x9E: '•', 0x9F: '•', 0xA0: '▪', 0xA1: '○', 0xA2: '◯', 0xA3: '◯', 0xA4: '◉', 0xA5: '◎', 0xA6: '◯', 0xA7: '▪', 0xA8: '□', 0xAA: '✦', 0xAB: '★',
		0xAC: '✶', 0xAD: '✴', 0xAE: '✹', 0xB2: '⟡', 0xB5: '✪', 0xB6: '✰', 0xD5: '⌫', 0xD6: '⌦', 0xD8: '➢', 0xDC: '➲', 0xDF: '←', 0xE0: '→', 0xE1: '↑',
		0xE2: '↓', 0xE3: '↖', 0xE4: '↗', 0xE5: '↙', 0xE6: '↘', 0xE8: '➔', 0xEF: '⇦', 0xF0: '⇨', 0xF1: '⇧', 0xF2: '⇩', 0xF3: '⬄', 0xF4: '⇳',
		0xFB: '✗', 0xFC: '✓', 0xFD: '☒', 0xFE: '☑'},
	"wingdings 2": {0x4F: '✗', 0x50: '✓', 0x51: '☒', 0x52: '☑', 0x53: '☒', 0x54: '☒', 0x97: '●', 0x98: '●', 0xA2: '■', 0xA3: '□'},
	"wingdings 3": {0x7D: '▶', 0x7C: '◀', 0x70: '▲', 0x71: '▼', 0x75: '▶', 0x74: '◀', 0x5F: '▶', 0x84: '▶'},
	"webdings":    {0x33: '◀', 0x34: '▶', 0x35: '▲', 0x36: '▼', 0x3D: '◼', 0x59: '♥', 0x61: '✔', 0x63: '□', 0x67: '■', 0x6E: '●', 0x72: '✖'},
	"zapfdingbats": {0x33: '✓', 0x34: '✔', 0x35: '✕', 0x36: '✖', 0x37: '✗', 0x38: '✘', 0x48: '★', 0x6C: '●', 0x6E: '■', 0x6F: '❏', 0x71: '❑', 0x73: '▲', 0x74: '▼',
		0x75: '◆', 0x76: '❖', 0xE8: '➨'},
}

// wdSigns is text in a font of signs, in characters that say the same in any
// font; other fonts' text as it is, but for what only such a font could show.
func wdSigns(s, font string) string {
	font = strings.ToLower(strings.TrimSpace(font))
	if font == "zapf dingbats" || font == "itc zapf dingbats" {
		font = "zapfdingbats"
	}
	table, more := wdSignFonts[font], wdOtherSigns[font]
	if table[0] == "" && more == nil {
		private := func(r rune) bool { return r >= 0xF020 && r <= 0xF0FF }
		if !strings.ContainsFunc(s, private) {
			return s
		}
		table = wdSignFonts["symbol"] // (a bullet whose font isn't said is one of these)
	}
	return strings.Map(func(r rune) rune {
		c := r
		if c >= 0xF020 && c <= 0xF0FF {
			c -= 0xF000
		}
		if c < 0x20 || c > 0xFF {
			return r
		}
		if m := more[c]; m != 0 {
			return m
		}
		if font == "wingdings" {
			switch {
			case c >= 0x81 && c <= 0x8A:
				return '①' + c - 0x81
			case c >= 0x8C && c <= 0x95:
				return '❶' + c - 0x8C
			}
		}
		at, i := table[0], int(c-0x20)
		if c >= 0xA0 {
			at, i = table[1], int(c-0xA0)
		}
		for _, x := range at {
			if i == 0 && x != ' ' {
				return x
			}
			i--
		}
		switch {
		case c == 0x20 || c == 0xA0:
			return ' '
		case r >= 0xF020 || table[0] == "":
			return '▪' // one of its signs that isn't known here
		}
		return r
	}, s)
}
