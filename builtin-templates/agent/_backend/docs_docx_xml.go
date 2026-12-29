// docs_docx_xml.go — a Word document's XML as docs_docx_view.go reads it: a
// block at a time (a paragraph, a table, a style), each as a small tree. The
// look of a paragraph is decided by elements that come in any order and by
// the paragraphs beside it, which a stream alone doesn't tell; a whole
// document as one tree would take too much. A block holds wdMaxNodes
// elements at most: what is past them is read and dropped (wdReader.cut).
// A list of properties holds wdMaxProps: a style's are read again by every
// paragraph that has it.
//
// Also here: the units, colours and switches those elements are written in.
package main

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"
)

const (
	wdMaxNodes = 400_000 // a table of some 5000 rows by 8 columns; four attributes count as an element
	wdMaxAttrs = 40      // of one element; Word writes a dozen at most
	wdMaxValue = 8 << 10 // bytes of an attribute's value
	wdMaxProps = 64      // more than any of those lists has different ones, and as many as a paragraph has tab stops
)

// wdNode is one element. Every method of it answers for nil too: an element
// that isn't there says nothing.
type wdNode struct {
	name  string // its local name, with a prefix where it isn't WordprocessingML's own: "a:blip"
	attrs []wdAttr
	kids  []*wdNode
	text  string // of the elements that carry one (wdTexts)
}

type wdAttr struct{ k, v string } // k: the local name; a relationship's id is "r:id", "r:embed"

func (n *wdNode) kid(name string) *wdNode {
	if n != nil {
		for _, k := range n.kids {
			if k.name == name {
				return k
			}
		}
	}
	return nil
}

func (n *wdNode) get(names ...string) *wdNode {
	for _, s := range names {
		n = n.kid(s)
	}
	return n
}

func (n *wdNode) attr(k string) string {
	if n != nil {
		for _, a := range n.attrs {
			if a.k == k {
				return a.v
			}
		}
	}
	return ""
}

func (n *wdNode) val() string { return n.attr("val") }

func (n *wdNode) all() []*wdNode {
	if n == nil {
		return nil
	}
	return n.kids
}

// on: a switch that is there, and isn't turned off.
func (n *wdNode) on() bool {
	if n == nil {
		return false
	}
	switch n.val() {
	case "0", "false", "off", "none":
		return false
	}
	return true
}

// words is all the text below n, one space between its pieces, about most bytes.
func (n *wdNode) words(name string, most int) string {
	var b strings.Builder
	var walk func(*wdNode)
	walk = func(n *wdNode) {
		if n.name == name && n.text != "" && b.Len() < most {
			if b.Len() > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(n.text)
		}
		for _, k := range n.kids {
			walk(k)
		}
	}
	if n != nil {
		walk(n)
	}
	return wdCut(b.String(), most)
}

// wdCut is s, at most n bytes of it.
func wdCut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "") + "…"
}

// wdEach hands f the elements of a list as the reader of the finished
// document meets them: a wrapper stands for what is in it, of two forms of
// one thing the one that can be drawn here, and what was deleted or moved
// away with the changes tracked isn't there.
func wdEach(kids []*wdNode, f func(*wdNode)) {
	for _, k := range kids {
		switch k.name {
		case "del", "moveFrom", "sdtPr", "sdtEndPr", "customXmlPr", "smartTagPr":
		case "sdt", "sdtContent", "customXml", "smartTag", "ins", "moveTo", "bdo", "dir":
			wdEach(k.kids, f)
		case "mc:AlternateContent":
			wdEach(wdForm(k), f)
		default:
			f(k)
		}
	}
}

// wdForm is the form of an mc:AlternateContent to draw: the first Choice made
// of what is known here, else the Fallback.
func wdForm(n *wdNode) []*wdNode {
	for _, k := range n.kids {
		if k.name != "mc:Choice" {
			continue
		}
		known := true
		for _, p := range strings.Fields(k.attr("Requires")) {
			switch p {
			case "wps", "wpg", "wpc", "wp14", "w14", "w15", "a14", "v", "w":
			default:
				known = false
			}
		}
		if known {
			return k.kids
		}
	}
	return n.kid("mc:Fallback").all()
}

// --- reading ---------------------------------------------------------------

// wdIdle are elements that say nothing about how a document looks, and that
// Word writes by the thousand: they are left out of the tree.
var wdIdle = map[string]bool{"proofErr": true, "bookmarkStart": true, "bookmarkEnd": true, "lang": true, "noProof": true, "kern": true,
	"commentRangeStart": true, "commentRangeEnd": true, "permStart": true, "permEnd": true, "widowControl": true, "keepNext": true, "keepLines": true}

// wdLists are the lists of properties.
var wdLists = map[string]bool{"pPr": true, "rPr": true, "tblPr": true, "trPr": true, "tcPr": true, "tabs": true, "pBdr": true,
	"tblBorders": true, "tcBorders": true, "tblCellMar": true, "tcMar": true}

// wdTexts are the elements whose text is kept.
var wdTexts = map[string]bool{"t": true, "instrText": true, "m:t": true, "a:t": true, "wp:align": true, "wp:posOffset": true}

type wdReader struct {
	ctx   context.Context
	dec   *xml.Decoder
	fits  bool // no tag of it is one that can't be read (tagsFit)
	seen  int  // elements so far
	open  int  // those not ended yet
	left  int  // elements the block being read may still hold
	deep  int  // wrappers block has gone into
	cut   bool // a block was larger than that
	names map[xml.Name]string
}

func newWdReader(ctx context.Context, b []byte) *wdReader {
	b = xmlText(b)
	d := xml.NewDecoder(bytes.NewReader(b))
	d.Strict = false
	d.Entity = xml.HTMLEntity
	d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	return &wdReader{ctx: ctx, dec: d, fits: tagsFit(b), left: wdMaxNodes, names: map[xml.Name]string{}}
}

func (r *wdReader) token() (xml.Token, error) {
	if !r.fits {
		return nil, errDocTooBig
	}
	tok, err := r.dec.Token()
	if err != nil {
		return nil, err
	}
	switch tok.(type) {
	case xml.StartElement:
		r.seen++
		if r.open++; r.seen > docMaxElements || r.open > docMaxDepth {
			return nil, errDocTooBig
		}
		if r.seen%4096 == 0 {
			if err := r.ctx.Err(); err != nil {
				return nil, err
			}
		}
	case xml.EndElement:
		r.open--
	}
	return tok, nil
}

// skip goes to the end of the element that was just begun.
func (r *wdReader) skip() error {
	for end := r.open - 1; r.open > end; {
		if _, err := r.token(); err != nil {
			return err
		}
	}
	return nil
}

// enter goes to the first element of that name, wherever it is; its content
// is then block's.
func (r *wdReader) enter(name string) error {
	for {
		tok, err := r.token()
		if err != nil {
			return err
		}
		if se, ok := tok.(xml.StartElement); ok && r.name(se.Name) == name {
			return nil
		}
	}
}

// block is the next element of what enter went into, nil at its end. A
// wrapper of blocks is gone into, not returned.
func (r *wdReader) block() (*wdNode, error) {
	for {
		tok, err := r.token()
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch name := r.name(t.Name); name {
			case "sdt", "sdtContent", "customXml", "ins", "moveTo":
				r.deep++
				continue
			default:
				return r.tree(t, name)
			}
		case xml.EndElement:
			if r.deep == 0 {
				return nil, nil
			}
			r.deep--
		}
	}
}

func (r *wdReader) tree(se xml.StartElement, name string) (*wdNode, error) {
	n := &wdNode{name: name, attrs: make([]wdAttr, 0, min(len(se.Attr), wdMaxAttrs))}
	for _, a := range se.Attr {
		if len(n.attrs) == wdMaxAttrs {
			break
		}
		if len(a.Value) > wdMaxValue {
			a.Value = strings.ToValidUTF8(a.Value[:wdMaxValue], "")
		}
		switch k := a.Name.Local; {
		case a.Name.Space == "xmlns" || k == "xmlns" || strings.HasPrefix(k, "rsid"):
		case strings.Contains(a.Name.Space, "relationships") || a.Name.Space == "r":
			n.attrs = append(n.attrs, wdAttr{"r:" + k, a.Value})
		default:
			n.attrs = append(n.attrs, wdAttr{k, a.Value})
		}
	}
	r.left -= len(n.attrs) / 4
	var text []byte
	for {
		tok, err := r.token()
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			sub := r.name(t.Name)
			if idle := wdIdle[sub] || wdLists[name] && len(n.kids) >= wdMaxProps; idle || r.left <= 1 {
				r.cut = r.cut || !idle
				if err := r.skip(); err != nil {
					return nil, err
				}
				continue
			}
			r.left--
			k, err := r.tree(t, sub)
			if err != nil {
				return nil, err
			}
			n.kids = append(n.kids, k)
		case xml.CharData:
			if wdTexts[name] {
				text = append(text, t...)
			}
		case xml.EndElement:
			n.text = string(text)
			return n, nil
		}
	}
}

func (r *wdReader) name(x xml.Name) string {
	if s, ok := r.names[x]; ok {
		return s
	}
	s := wdPrefix(x.Space) + x.Local
	if len(r.names) < 4096 {
		r.names[x] = s
	}
	return s
}

// wdPrefix names a namespace, of the strict or the usual form of the format,
// or a prefix nobody declared.
func wdPrefix(space string) string {
	last := space[strings.LastIndexAny(space, "/:")+1:]
	switch {
	case space == "w" || strings.Contains(space, "wordprocessingml") && last == "main":
		return ""
	case last == "main" && strings.Contains(space, "drawingml"):
		return "a:"
	case strings.Contains(space, "markup-compatibility"):
		return "mc:"
	case last == "vml":
		return "v:"
	}
	if p, ok := map[string]string{"wordprocessingDrawing": "wp:", "picture": "pic:", "chart": "c:", "diagram": "dgm:", "math": "m:",
		"wordprocessingShape": "wps:", "wordprocessingGroup": "wpg:", "wordprocessingCanvas": "wpc:", "office": "o:", "word": "w10:"}[last]; ok {
		return p
	}
	if last == space && space != "" && len(space) < 12 {
		return space + ":"
	}
	return "?:"
}

// --- units and colours -----------------------------------------------------

// wdNum is a number, limited to ±most; ok: there is one.
func wdNum(s string, most float64) (f float64, ok bool) {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || f != f {
		return 0, false
	}
	return min(max(f, -most), most), true
}

func wdInt(s string, def, least, most int) int {
	f, ok := wdNum(s, 1<<30)
	if !ok {
		return def
	}
	return min(max(int(f), least), most)
}

// wdMeasure is a length in points: a plain number of units (how many of them
// are a point), or one that names its unit (the strict form, VML).
func wdMeasure(s string, perPoint float64) (pt float64, ok bool) {
	s = strings.TrimSpace(s)
	for unit, pts := range map[string]float64{"pt": 1, "in": 72, "cm": 72 / 2.54, "mm": 72 / 25.4, "pc": 12, "pi": 12, "px": 0.75} {
		if t, is := strings.CutSuffix(s, unit); is {
			f, ok := wdNum(t, 4000)
			return min(max(f*pts, -4000), 4000), ok
		}
	}
	f, ok := wdNum(s, 4000*perPoint)
	return f / perPoint, ok
}

// wdTwips is an attribute in twentieths of a point, as CSS pixels.
func wdTwips(s string) (px float64, ok bool) {
	pt, ok := wdMeasure(s, 20)
	return pt * 4 / 3, ok
}

// wdEMU is an attribute in English Metric Units, as CSS pixels.
func wdEMU(s string) float64 {
	f, _ := wdNum(s, 9525*6000)
	return f / 9525
}

// wdPx writes a number for CSS: a tenth is enough.
func wdPx(f float64) string {
	return strings.TrimSuffix(strconv.FormatFloat(min(max(f, -9999), 9999), 'f', 1, 64), ".0")
}

// shade is the colour an element fills with (w:shd): its fill, or the
// pattern over it as the one colour it looks like.
func (d *wdView) shade(n *wdNode) string {
	if n == nil {
		return ""
	}
	fill := hexColour(n.attr("fill"))
	if fill == "" && n.attr("themeFill") != "" {
		fill = d.theme.tinted(n.attr("themeFill"), n.attr("themeFillTint"), n.attr("themeFillShade"))
	}
	v, part := n.val(), 0
	switch {
	case v == "solid":
		part = 100
	case strings.HasPrefix(v, "pct"):
		part = wdInt(v[3:], 0, 0, 100)
	}
	if part == 0 {
		return fill
	}
	return wdMix(orStr(hexColour(n.attr("color")), "#000000"), orStr(fill, "#FFFFFF"), float64(part)/100)
}

func wdRGB(hex string) (c [3]float64) {
	if len(hex) == 7 {
		for i := range c {
			v, _ := strconv.ParseUint(hex[1+2*i:3+2*i], 16, 8)
			c[i] = float64(v)
		}
	}
	return c
}

func wdHex(c [3]float64) string {
	var v [3]int
	for i := range c {
		v[i] = int(min(max(c[i], 0), 255) + 0.5)
	}
	return fmt.Sprintf("#%02X%02X%02X", v[0], v[1], v[2])
}

// wdMix is part of a over b.
func wdMix(a, b string, part float64) string {
	x, y := wdRGB(a), wdRGB(b)
	for i := range x {
		x[i] = x[i]*part + y[i]*(1-part)
	}
	return wdHex(x)
}

// wdDark: text of no colour of its own is white on this one, as in Word.
func wdDark(hex string) bool {
	c := wdRGB(hex)
	return hex != "" && 0.299*c[0]+0.587*c[1]+0.114*c[2] < 77
}

// wdTheme is a document's theme: its colours by name, and its two fonts.
type wdTheme struct {
	ink          map[string]string
	major, minor string
}

func (d *wdView) readTheme(b []byte) {
	d.theme.ink = map[string]string{}
	r := newWdReader(d.ctx, b)
	if r.enter("a:themeElements") != nil {
		return
	}
	for {
		n, err := r.block()
		if n == nil || err != nil {
			break
		}
		switch n.name {
		case "a:clrScheme":
			for _, k := range n.kids {
				c := hexColour(k.kid("a:srgbClr").val())
				if c == "" {
					c = hexColour(k.kid("a:sysClr").attr("lastClr"))
				}
				if c != "" && len(k.name) > 2 {
					d.theme.ink[k.name[2:]] = c
				}
			}
		case "a:fontScheme":
			d.theme.major = n.get("a:majorFont", "a:latin").attr("typeface")
			d.theme.minor = n.get("a:minorFont", "a:latin").attr("typeface")
		}
	}
}

func (t *wdTheme) colour(name string) string {
	if as := map[string]string{"tx1": "dk1", "text1": "dk1", "dark1": "dk1", "bg1": "lt1", "background1": "lt1", "light1": "lt1",
		"tx2": "dk2", "text2": "dk2", "dark2": "dk2", "bg2": "lt2", "background2": "lt2", "light2": "lt2",
		"hyperlink": "hlink", "followedHyperlink": "folHlink"}[name]; as != "" {
		name = as
	}
	return t.ink[name]
}

// tinted is a theme colour with the tint or shade WordprocessingML gives it
// (a byte in hex: how much of the colour is left).
func (t *wdTheme) tinted(name, tint, shade string) string {
	c := t.colour(name)
	if c == "" {
		return ""
	}
	if v, err := strconv.ParseUint(tint, 16, 8); err == nil && tint != "" {
		return wdMix(c, "#FFFFFF", float64(v)/255)
	}
	if v, err := strconv.ParseUint(shade, 16, 8); err == nil && shade != "" {
		return wdMix(c, "#000000", float64(v)/255)
	}
	return c
}

// drawn is a DrawingML colour, the first in n's elements ("" none), and how
// much of it is seen (0..1).
func (t *wdTheme) drawn(n *wdNode) (hex string, alpha float64) {
	for _, k := range n.all() {
		c := ""
		switch k.name {
		case "a:srgbClr":
			c = hexColour(k.val())
		case "a:schemeClr":
			c = t.colour(k.val())
		case "a:sysClr":
			c = hexColour(k.attr("lastClr"))
		case "a:prstClr":
			c = wdNamed[k.val()]
		}
		if c == "" {
			continue
		}
		alpha = 1
		for _, m := range k.kids {
			v, ok := wdNum(m.val(), 1e6)
			if v /= 100_000; !ok {
				continue
			}
			switch m.name {
			case "a:alpha":
				alpha = min(max(v, 0), 1)
			case "a:lumMod", "a:shade": // (of the brightness: near enough for a colour made darker)
				c = wdMix(c, "#000000", min(max(v, 0), 1))
			case "a:lumOff":
				x := wdRGB(c)
				for i := range x {
					x[i] += v * 255
				}
				c = wdHex(x)
			case "a:tint":
				c = wdMix(c, "#FFFFFF", min(max(v, 0), 1))
			}
		}
		return c, alpha
	}
	return "", 0
}

// wdNamed are the colours DrawingML and VML write by name.
var wdNamed = map[string]string{"black": "#000000", "white": "#FFFFFF", "red": "#FF0000", "green": "#008000", "blue": "#0000FF",
	"yellow": "#FFFF00", "gray": "#808080", "grey": "#808080", "silver": "#C0C0C0", "navy": "#000080", "maroon": "#800000", "olive": "#808000",
	"purple": "#800080", "teal": "#008080", "lime": "#00FF00", "aqua": "#00FFFF", "fuchsia": "#FF00FF", "orange": "#FFA500",
	"window": "#FFFFFF", "windowText": "#000000", "ltGray": "#D3D3D3", "lightGray": "#D3D3D3", "dkGray": "#A9A9A9", "darkGray": "#A9A9A9"}
