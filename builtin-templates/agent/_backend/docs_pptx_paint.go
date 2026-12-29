// docs_pptx_paint.go — what a slide is painted with (D442): its XML as a
// small tree, the theme's colours, and fills.
//
// All of it comes out of a stranger's file. A tree has at most pvMaxNodes
// elements; a colour leaves here only as #rrggbb or #rrggbbaa, a number only
// through pvNum.
package main

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"math"
	"strconv"
	"strings"
)

const (
	pvMaxNodes = 300_000 // elements of one part
	pvMaxKept  = 300_000 // elements of the layouts, masters and themes kept while the deck is drawn
	pvMaxAttrs = 64      // of one element; every four of them count as an element more
	pvMaxValue = 4096    // bytes of one attribute: it may be read again for every shape
	pvMaxGap   = 4 << 20 // bytes from one tag to the next: the parser holds a tag whole, with all its attributes
)

// pvNode is one XML element.
type pvNode struct {
	name  string // its local name
	attrs []xml.Attr
	kids  []*pvNode
	text  []byte // only of <t>, <v>, <tableStyleId> and <formatCode>
}

// pvParse reads a part as a tree. Where the file has the same thing twice
// for newer and older programs (mc:AlternateContent), the tree has one of
// the two.
func pvParse(ctx context.Context, b []byte, budget *int) (*pvNode, error) {
	b = xmlText(b)
	for rest := b; len(rest) > 0; {
		i := bytes.IndexByte(rest[1:], '<') + 1
		if i == 0 {
			i = len(rest)
		}
		if i > pvMaxGap {
			return nil, errDocTooBig
		}
		rest = rest[i:]
	}
	root := &pvNode{}
	open := []*pvNode{root}
	n := 0
	names := map[string]string{} // each name is held once, not with every element
	same := func(s string) string {
		if v, ok := names[s]; ok {
			return v
		}
		if len(names) < 2000 {
			names[s] = s
		}
		return s
	}
	err := walkXML(ctx, b, func(_ *xmlWalk, se xml.StartElement) error {
		if n += 1 + min(len(se.Attr), pvMaxAttrs)/4; n > pvMaxNodes || n > *budget {
			return errDocTooBig
		}
		k := &pvNode{name: same(se.Name.Local)}
		if len(se.Attr) > 0 {
			k.attrs = append(k.attrs, se.Attr[:min(len(se.Attr), pvMaxAttrs)]...)
			for i := range k.attrs {
				a := &k.attrs[i]
				a.Name.Local = same(a.Name.Local)
				if len(a.Value) > pvMaxValue {
					a.Value = strings.ToValidUTF8(a.Value[:pvMaxValue], "")
				}
			}
		}
		top := open[len(open)-1]
		top.kids = append(top.kids, k)
		open = append(open, k)
		return nil
	}, func(_ *xmlWalk, _ xml.EndElement) error {
		if len(open) < 2 {
			return nil
		}
		k, up := open[len(open)-1], open[len(open)-2]
		open = open[:len(open)-1]
		if k.name == "AlternateContent" {
			up.kids = append(up.kids[:len(up.kids)-1], pvAlternative(k)...)
		}
		return nil
	}, func(_ *xmlWalk, cd []byte) error {
		if k := open[len(open)-1]; k.name == "t" || k.name == "v" || k.name == "tableStyleId" || k.name == "formatCode" {
			k.text = append(k.text, cd...)
		}
		return nil
	})
	*budget -= n
	if err != nil {
		return nil, err
	}
	if len(root.kids) == 0 {
		return nil, fmt.Errorf("an empty part")
	}
	return root.kids[0], nil
}

// pvAlternative is what an mc:AlternateContent stands for: the newer form
// where that is something drawn here, else the older one.
func pvAlternative(n *pvNode) []*pvNode {
	var newer, older []*pvNode
	for _, k := range n.kids {
		if k.name == "Choice" && newer == nil {
			newer = k.kids
		} else if k.name == "Fallback" {
			older = k.kids
		}
	}
	if len(older) == 0 || len(newer) > 0 && pvDrawable(newer, 0) {
		return newer
	}
	return older
}

func pvDrawable(l []*pvNode, depth int) bool {
	for _, k := range l {
		switch k.name {
		case "oMath", "oMathPara", "m", "contentPart", "oleObj", "model3d", "sldZm", "sectionZm", "summaryZm":
			return false // (the older form has a picture of it)
		}
		if depth < 12 && !pvDrawable(k.kids, depth+1) {
			return false
		}
	}
	return true
}

// k goes down by child names; nil where one is missing.
func (n *pvNode) k(names ...string) *pvNode {
	for _, name := range names {
		if n == nil {
			return nil
		}
		var next *pvNode
		for _, k := range n.kids {
			if k.name == name {
				next = k
				break
			}
		}
		n = next
	}
	return n
}

func (n *pvNode) all() []*pvNode {
	if n == nil {
		return nil
	}
	return n.kids
}

func (n *pvNode) a(name string) string {
	if n != nil {
		for _, a := range n.attrs {
			if a.Name.Local == name {
				return a.Value
			}
		}
	}
	return ""
}

// rid is an attribute of the relationships' namespace (r:id, r:embed).
func (n *pvNode) rid(name string) string {
	if n != nil {
		for _, a := range n.attrs {
			if a.Name.Local == name && strings.Contains(a.Name.Space, "relationships") {
				return a.Value
			}
		}
	}
	return ""
}

// f is an attribute as a number, def where there is none.
func (n *pvNode) f(name string, def float64) float64 {
	s := strings.TrimSpace(n.a(name))
	if s == "" {
		return def
	}
	pct := strings.HasSuffix(s, "%") // (ISO's own spelling of 50000)
	v, err := strconv.ParseFloat(strings.TrimSuffix(s, "%"), 64)
	if err != nil || math.IsNaN(v) {
		return def
	}
	if pct {
		v *= 1000
	}
	return min(max(v, -1e10), 1e10)
}

// val is the number in a child's val attribute.
func (n *pvNode) val(name string, def float64) float64 { return n.k(name).f("val", def) }

// pvNum writes a number for CSS or SVG, at most three digits behind the
// point.
func pvNum(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "0"
	}
	s := strconv.FormatFloat(min(max(v, -1e7), 1e7), 'f', 3, 64)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	if s == "-0" || s == "" {
		return "0"
	}
	return s
}

// --- colours ----------------------------------------------------------------

type pvColor struct {
	r, g, b, a float64 // 0 to 1
	ok         bool
}

func (c pvColor) css() string {
	b := func(v float64) int { return int(min(max(v, 0), 1)*255 + .5) }
	if c.a >= .998 {
		return fmt.Sprintf("#%02x%02x%02x", b(c.r), b(c.g), b(c.b))
	}
	return fmt.Sprintf("#%02x%02x%02x%02x", b(c.r), b(c.g), b(c.b), b(c.a))
}

func pvHex(s string) pvColor {
	m := hexColorRE.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return pvColor{}
	}
	n, _ := strconv.ParseUint(m[1], 16, 32)
	return pvColor{float64(n>>16) / 255, float64(n>>8&255) / 255, float64(n&255) / 255, 1, true}
}

// pvNamed are the preset colours met in practice; another one is grey.
var pvNamed = map[string]string{
	"black": "000000", "white": "FFFFFF", "red": "FF0000", "green": "008000", "blue": "0000FF", "yellow": "FFFF00",
	"cyan": "00FFFF", "magenta": "FF00FF", "orange": "FFA500", "gray": "808080", "grey": "808080", "silver": "C0C0C0",
	"lime": "00FF00", "navy": "000080", "teal": "008080", "maroon": "800000", "olive": "808000", "purple": "800080",
	"ltGray": "D3D3D3", "lightGray": "D3D3D3", "dkGray": "A9A9A9", "darkGray": "A9A9A9", "dkBlue": "00008B", "darkBlue": "00008B",
	"ltBlue": "ADD8E6", "lightBlue": "ADD8E6", "dkGreen": "006400", "darkGreen": "006400", "dkRed": "8B0000", "darkRed": "8B0000",
	"gold": "FFD700", "pink": "FFC0CB", "brown": "A52A2A", "indigo": "4B0082", "violet": "EE82EE", "coral": "FF7F50",
	"tomato": "FF6347", "crimson": "DC143C", "steelBlue": "4682B4", "royalBlue": "4169E1", "skyBlue": "87CEEB", "whiteSmoke": "F5F5F5",
}

// pvLook is where colour and font names lead on one slide: its theme, and
// the map from the names shapes use to the theme's own.
type pvLook struct {
	colors       map[string]pvColor
	names        map[string]string // bg1 → lt1
	major, minor string
	fills, lines []*pvNode
	backs        []*pvNode
	part         string // the theme's part: its fills may name pictures
}

func (l *pvLook) named(name string) pvColor {
	if to, ok := l.names[name]; ok {
		name = to
	}
	switch name { // (a map that leaves them out)
	case "bg1":
		name = "lt1"
	case "tx1":
		name = "dk1"
	case "bg2":
		name = "lt2"
	case "tx2":
		name = "dk2"
	}
	return l.colors[name]
}

// color is the colour element in n, changed as its children say. ph is what
// phClr stands for in a theme's fills.
func (l *pvLook) color(n *pvNode, ph pvColor) pvColor {
	for _, k := range n.all() {
		var c pvColor
		switch k.name {
		case "srgbClr":
			c = pvHex(k.a("val"))
		case "schemeClr":
			if v := k.a("val"); v == "phClr" {
				c = ph
			} else {
				c = l.named(v)
			}
		case "sysClr":
			if c = pvHex(k.a("lastClr")); !c.ok {
				c = pvHex(map[bool]string{true: "FFFFFF", false: "000000"}[k.a("val") == "window"])
			}
		case "prstClr":
			c = pvHex(orStr(pvNamed[k.a("val")], "808080"))
		case "scrgbClr":
			c = pvColor{pvGamma(k.f("r", 0) / 1e5), pvGamma(k.f("g", 0) / 1e5), pvGamma(k.f("b", 0) / 1e5), 1, true}
		case "hslClr":
			c = pvFromHSL(k.f("hue", 0)/216e5, k.f("sat", 0)/1e5, k.f("lum", 0)/1e5)
		default:
			continue
		}
		if !c.ok {
			return c
		}
		for _, m := range k.kids {
			c = c.changed(m.name, m.f("val", 1e5)/1e5)
		}
		return c
	}
	return pvColor{}
}

func pvLinear(v float64) float64 { return math.Pow(min(max(v, 0), 1), 2.2) }
func pvGamma(v float64) float64  { return math.Pow(min(max(v, 0), 1), 1/2.2) }

func (c pvColor) changed(how string, v float64) pvColor {
	each := func(f func(float64) float64) { c.r, c.g, c.b = f(c.r), f(c.g), f(c.b) }
	hsl := func(f func(h, s, l *float64)) {
		h, s, l := c.hsl()
		f(&h, &s, &l)
		a := c.a
		c = pvFromHSL(h, s, l)
		c.a = a
	}
	switch how {
	case "alpha":
		c.a = min(max(v, 0), 1)
	case "alphaMod":
		c.a = min(max(c.a*v, 0), 1)
	case "alphaOff":
		c.a = min(max(c.a+v, 0), 1)
	case "tint":
		each(func(x float64) float64 { return pvGamma(pvLinear(x)*v + 1 - v) })
	case "shade":
		each(func(x float64) float64 { return pvGamma(pvLinear(x) * v) })
	case "lumMod":
		hsl(func(_, _, l *float64) { *l *= v })
	case "lumOff":
		hsl(func(_, _, l *float64) { *l += v })
	case "lum":
		hsl(func(_, _, l *float64) { *l = v })
	case "satMod":
		hsl(func(_, s, _ *float64) { *s *= v })
	case "satOff":
		hsl(func(_, s, _ *float64) { *s += v })
	case "sat":
		hsl(func(_, s, _ *float64) { *s = v })
	case "hueMod":
		hsl(func(h, _, _ *float64) { *h *= v })
	case "hueOff":
		hsl(func(h, _, _ *float64) { *h += v / 216 })
	case "inv":
		each(func(x float64) float64 { return 1 - x })
	case "gray":
		y := .3*c.r + .59*c.g + .11*c.b
		each(func(float64) float64 { return y })
	}
	return c
}

func (c pvColor) hsl() (h, s, l float64) {
	hi, lo := max(c.r, c.g, c.b), min(c.r, c.g, c.b)
	l = (hi + lo) / 2
	d := hi - lo
	if d == 0 {
		return 0, 0, l
	}
	s = d / (1 - math.Abs(2*l-1))
	switch hi {
	case c.r:
		h = math.Mod((c.g-c.b)/d+6, 6)
	case c.g:
		h = (c.b-c.r)/d + 2
	default:
		h = (c.r-c.g)/d + 4
	}
	return h / 6, s, l
}

func pvFromHSL(h, s, l float64) pvColor {
	h, s, l = (h-math.Floor(h))*6, min(max(s, 0), 1), min(max(l, 0), 1)
	d := (1 - math.Abs(2*l-1)) * s
	x := d * (1 - math.Abs(math.Mod(h, 2)-1))
	lo := l - d/2
	rgb := [][3]float64{{d, x, 0}, {x, d, 0}, {0, d, x}, {0, x, d}, {x, 0, d}, {d, 0, x}}[int(h)%6]
	return pvColor{rgb[0] + lo, rgb[1] + lo, rgb[2] + lo, 1, true}
}

func pvMix(a, b pvColor, t float64) pvColor {
	return pvColor{a.r + (b.r-a.r)*t, a.g + (b.g-a.g)*t, a.b + (b.b-a.b)*t, a.a + (b.a-a.a)*t, true}
}

// pvReadTheme is a theme part as names are looked up in it.
func pvReadTheme(n *pvNode, part string) *pvLook {
	l := &pvLook{colors: map[string]pvColor{}, part: part}
	el := n.k("themeElements")
	for _, k := range el.k("clrScheme").all() {
		if c := l.color(k, pvColor{}); c.ok {
			l.colors[k.name] = c
		}
	}
	for name, hex := range map[string]string{"dk1": "000000", "lt1": "FFFFFF", "dk2": "44546A", "lt2": "E7E6E6", "accent1": "4472C4", "accent2": "ED7D31",
		"accent3": "A5A5A5", "accent4": "FFC000", "accent5": "5B9BD5", "accent6": "70AD47", "hlink": "0563C1", "folHlink": "954F72"} {
		if !l.colors[name].ok {
			l.colors[name] = pvHex(hex)
		}
	}
	l.major = el.k("fontScheme", "majorFont", "latin").a("typeface")
	l.minor = el.k("fontScheme", "minorFont", "latin").a("typeface")
	fs := el.k("fmtScheme")
	l.fills, l.lines, l.backs = fs.k("fillStyleLst").all(), fs.k("lnStyleLst").all(), fs.k("bgFillStyleLst").all()
	return l
}

// mapped is the look with a colour map (<p:clrMap>, <a:overrideClrMapping>).
func (l *pvLook) mapped(n *pvNode) *pvLook {
	if n == nil || len(n.attrs) == 0 {
		return l
	}
	c := *l
	c.names = map[string]string{}
	for _, a := range n.attrs {
		c.names[a.Name.Local] = a.Value
	}
	return &c
}

// --- fills ------------------------------------------------------------------

type pvStop struct {
	at float64
	c  pvColor
}

// pvPaint is a fill. kind: 0 nothing said, 'n' none, 's' one colour, 'g' a
// gradient, 'p' a picture.
type pvPaint struct {
	kind   byte
	c      pvColor
	stops  []pvStop
	angle  float64 // degrees clockwise, 0: left to right
	round  bool    // from a point outwards
	cx, cy float64 // that point, 0 to 1
	blip   *pvNode // <blipFill>
	part   string  // whose relationships it names
}

var pvNoPaint = pvPaint{kind: 'n'}

func pvSolid(c pvColor) pvPaint {
	if !c.ok || c.a <= 0 {
		return pvNoPaint
	}
	return pvPaint{kind: 's', c: c}
}

// paint reads the fill among n's children. group is the fill of the group
// around it, ph what a theme's fill calls phClr.
func (l *pvLook) paint(n *pvNode, part string, group pvPaint, ph pvColor) pvPaint {
	for _, k := range n.all() {
		if p := l.paintOf(k, part, group, ph); p.kind != 0 {
			return p
		}
	}
	return pvPaint{}
}

func (l *pvLook) paintOf(k *pvNode, part string, group pvPaint, ph pvColor) pvPaint {
	switch k.name {
	case "noFill":
		return pvNoPaint
	case "solidFill":
		return pvSolid(l.color(k, ph))
	case "pattFill":
		fg, bg := l.color(k.k("fgClr"), ph), l.color(k.k("bgClr"), ph)
		if !fg.ok || !bg.ok {
			return pvPaint{kind: 'n'}
		}
		return pvSolid(pvMix(bg, fg, .4))
	case "grpFill":
		return group
	case "blipFill":
		return pvPaint{kind: 'p', blip: k, part: part}
	case "gradFill":
		p := pvPaint{kind: 'g'}
		for _, g := range k.k("gsLst").all() {
			if c := l.color(g, ph); c.ok && len(p.stops) < 32 {
				at := min(max(g.f("pos", 0)/1e5, 0), 1)
				i := len(p.stops)
				for i > 0 && p.stops[i-1].at > at {
					i--
				}
				p.stops = append(p.stops[:i], append([]pvStop{{at, c}}, p.stops[i:]...)...)
			}
		}
		if len(p.stops) < 2 {
			if len(p.stops) == 1 {
				return pvSolid(p.stops[0].c)
			}
			return pvNoPaint
		}
		if path := k.k("path"); path != nil {
			r := path.k("fillToRect")
			lf, t := r.f("l", 0)/1e5, r.f("t", 0)/1e5
			p.round = true
			p.cx, p.cy = (lf+1-r.f("r", 0)/1e5)/2, (t+1-r.f("b", 0)/1e5)/2
		} else {
			p.angle = math.Mod(k.k("lin").f("ang", 0)/6e4, 360)
		}
		return p
	}
	return pvPaint{}
}

// ref is a fill of the theme's list by <a:fillRef>, <p:bgRef> or <a:lnRef>.
func (l *pvLook) ref(n *pvNode) (*pvNode, pvColor) {
	i, list := int(n.f("idx", 0)), l.fills
	if n != nil && n.name == "lnRef" {
		list = l.lines
	} else if i > 1000 {
		i, list = i-1000, l.backs
	}
	if i < 1 || i > len(list) {
		return nil, pvColor{}
	}
	return list[i-1], l.color(n, pvColor{})
}

func (p pvPaint) flat() pvColor { // the one colour closest to it
	if p.kind == 'g' {
		return pvMix(p.stops[0].c, p.stops[len(p.stops)-1].c, .5)
	}
	return p.c
}

func (p pvPaint) cssGradient() string {
	var b strings.Builder
	if p.round {
		fmt.Fprintf(&b, "radial-gradient(farthest-corner at %s%% %s%%", pvNum(p.cx*100), pvNum(p.cy*100))
	} else {
		fmt.Fprintf(&b, "linear-gradient(%sdeg", pvNum(p.angle+90))
	}
	for _, s := range p.stops {
		fmt.Fprintf(&b, ",%s %s%%", s.c.css(), pvNum(s.at*100))
	}
	return b.String() + ")"
}

// svgFill is the fill attribute's value; a gradient goes to the page's
// definitions.
func (d *pvDeck) svgFill(p pvPaint) string {
	switch p.kind {
	case 's':
		return p.c.css()
	case 'g':
		var b strings.Builder
		tag := "linearGradient"
		if p.round {
			tag = "radialGradient"
			fmt.Fprintf(&b, ` cx="%s" cy="%s" r=".7">`, pvNum(p.cx), pvNum(p.cy))
		} else {
			sin, cos := math.Sincos(p.angle * math.Pi / 180)
			half := (math.Abs(sin) + math.Abs(cos)) / 2
			fmt.Fprintf(&b, ` x1="%s" y1="%s" x2="%s" y2="%s">`, pvNum(.5-cos*half), pvNum(.5-sin*half), pvNum(.5+cos*half), pvNum(.5+sin*half))
		}
		for _, s := range p.stops {
			fmt.Fprintf(&b, `<stop offset="%s" stop-color="%s"/>`, pvNum(s.at), s.c.css())
		}
		return "url(#" + d.define(tag, b.String()) + ")"
	}
	return "none"
}

// define puts something several shapes may name into the page's definitions
// once, and answers its id.
func (d *pvDeck) define(tag, rest string) string {
	key := tag + rest
	if id, ok := d.defined[key]; ok {
		return id
	}
	id := "d" + strconv.Itoa(len(d.defined)+1)
	d.defined[key] = id
	fmt.Fprintf(&d.defs, `<%s id="%s"%s</%s>`, tag, id, rest, tag)
	return id
}
