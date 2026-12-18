package tileicon

// designlint.go — the profile's static rules: what a linter checks
// without drawing (profile.json "rules"; the designer's reference is
// tools/lint.py, which this ports). Where the reference and the profile's
// words differ, the words win:
//
//   - numbers, path and slants hold every shape, the plate too (the
//     reference reads only the shapes after it);
//   - a whole attribute value is a number only as written: " 32" is not
//     (the reference strips spaces first);
//   - the root carries xmlns and nothing else of the kind: an
//     xmlns:prefix declaration is another attribute (the reference's
//     parser hides declarations), as is an xmlns on an element below it.

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const svgNS = "http://www.w3.org/2000/svg"

// del is an element of the file as the design rules read it.
type del struct {
	ns, tag string
	attrs   []xml.Attr
	line    int
	kids    []*del
}

func (e *del) get(name string) (string, bool) {
	for _, a := range e.attrs {
		if a.Name.Space == "" && a.Name.Local == name {
			return a.Value, true
		}
	}
	return "", false
}

func (e *del) walk(f func(*del)) {
	for _, k := range e.kids {
		f(k)
		k.walk(f)
	}
}

// parseDesign reads data as rule xml reads it: the tree, or why it is not
// plain SVG markup (and the line of the first reason).
func parseDesign(data []byte) (*del, []string, int) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if !utf8.Valid(data) {
		return nil, []string{"not well-formed: not UTF-8"}, 0
	}
	var errs []string
	line := 0
	fail := func(l int, s string) {
		if len(errs) == 0 {
			line = l
		}
		errs = append(errs, s)
	}
	d := xml.NewDecoder(bytes.NewReader(data))
	d.Strict = true
	var root *del
	var stack []*del
	closed := false
	for {
		off := d.InputOffset()
		tok, err := d.Token()
		l, _ := d.InputPos()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var se *xml.SyntaxError
			if errors.As(err, &se) {
				fail(se.Line, "not well-formed: "+se.Msg)
			} else {
				fail(l, "not well-formed: "+err.Error())
			}
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if closed {
				fail(l, "not well-formed: junk after document element")
				return nil, errs, line
			}
			seen := map[xml.Name]bool{}
			for _, a := range t.Attr {
				if seen[a.Name] {
					fail(l, "not well-formed: duplicate attribute")
				}
				seen[a.Name] = true
			}
			e := &del{ns: t.Name.Space, tag: t.Name.Local, attrs: slices.Clone(t.Attr), line: l}
			if len(stack) == 0 {
				root = e
			} else {
				p := stack[len(stack)-1]
				p.kids = append(p.kids, e)
			}
			stack = append(stack, e)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
			closed = len(stack) == 0
		case xml.CharData:
			switch {
			case bytes.HasPrefix(data[off:], []byte("<![CDATA[")):
				fail(l, "CDATA")
			case strings.TrimSpace(string(t)) == "":
			case len(stack) > 0:
				fail(l, "text content")
			default:
				fail(l, "not well-formed: text outside the root element")
			}
		case xml.Comment:
			fail(l, "comment")
		case xml.ProcInst:
			if t.Target != "xml" || off != 0 {
				fail(l, "processing instruction")
			}
		case xml.Directive:
			s := strings.TrimSpace(string(t))
			switch {
			case strings.HasPrefix(s, "DOCTYPE"):
				fail(l, "DOCTYPE")
				if strings.Contains(s, "<!ENTITY") {
					fail(l, "entity declaration")
				}
			case strings.HasPrefix(s, "ENTITY"):
				fail(l, "entity declaration")
			default:
				fail(l, "not well-formed: <!"+firstWord(s))
			}
		}
	}
	if root == nil && len(errs) == 0 {
		fail(0, "not well-formed: no element found")
	}
	return root, errs, line
}

// designNumber reads one number as rule numbers allows it: a plain even
// integer from 0 to 32.
func designNumber(tok string) (int, bool) {
	if tok == "" || len(tok) > 2 || (tok[0] == '0' && len(tok) > 1) {
		return 0, false
	}
	n, err := strconv.Atoi(tok)
	if err != nil || n < 0 || n%2 != 0 || n > Design.Grid.Size {
		return 0, false
	}
	for _, c := range tok {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	return n, true
}

type pt struct{ x, y int }

type box struct{ x0, y0, x1, y1 int }

func bboxOf(vs []pt) box {
	b := box{vs[0].x, vs[0].y, vs[0].x, vs[0].y}
	for _, v := range vs[1:] {
		b.x0, b.y0, b.x1, b.y1 = min(b.x0, v.x), min(b.y0, v.y), max(b.x1, v.x), max(b.y1, v.y)
	}
	return b
}

// pathTokens splits path data or points: single ASCII letters, and runs
// of anything but spaces, commas and ASCII letters.
func pathTokens(d string) []string {
	var out []string
	i := 0
	for i < len(d) {
		r, n := utf8.DecodeRuneInString(d[i:])
		switch {
		case unicode.IsSpace(r) || r == ',':
			i += n
		case r < utf8.RuneSelf && (r|0x20) >= 'a' && (r|0x20) <= 'z':
			out = append(out, d[i:i+1])
			i++
		default:
			j := i
			for j < len(d) {
				r, n := utf8.DecodeRuneInString(d[j:])
				if unicode.IsSpace(r) || r == ',' || r < utf8.RuneSelf && (r|0x20) >= 'a' && (r|0x20) <= 'z' {
					break
				}
				j += n
			}
			out = append(out, d[i:j])
			i = j
		}
	}
	return out
}

func isAlpha(t string) bool {
	for _, r := range t {
		if !unicode.IsLetter(r) {
			return false
		}
	}
	return t != ""
}

// pathSubpaths reads path data into subpaths, each its vertices: "" and
// them, or the rule it breaks (path or numbers).
func pathSubpaths(d string) ([][]pt, string) {
	toks := pathTokens(d)
	if len(toks) == 0 || toks[0] != "M" {
		return nil, "path"
	}
	var subs [][]pt
	var cur []pt
	cmd := ""
	x, y := 0, 0
	for i := 0; i < len(toks); {
		t := toks[i]
		if !isAlpha(t) || len(t) != 1 || !strings.Contains("MLHVZ", t) {
			return nil, "path"
		}
		i++
		if t == "Z" {
			if len(cur) > 0 {
				subs = append(subs, cur)
			}
			cur, cmd = nil, "Z"
			continue
		}
		if cmd == "Z" && t != "M" {
			return nil, "path"
		}
		cmd = t
		var n []int
		for i < len(toks) && !isAlpha(toks[i]) {
			v, ok := designNumber(toks[i])
			if !ok {
				return nil, "numbers"
			}
			n = append(n, v)
			i++
		}
		if len(n) == 0 || (cmd == "M" || cmd == "L") && len(n)%2 != 0 {
			return nil, "path"
		}
		switch cmd {
		case "M", "L":
			for k := 0; k < len(n); k += 2 {
				x, y = n[k], n[k+1]
				if cmd == "M" && k == 0 {
					if len(cur) > 0 {
						subs = append(subs, cur)
					}
					cur = []pt{}
				}
				cur = append(cur, pt{x, y})
			}
		default:
			for _, v := range n {
				if cmd == "H" {
					x = v
				} else {
					y = v
				}
				cur = append(cur, pt{x, y})
			}
		}
	}
	if len(cur) > 0 {
		subs = append(subs, cur)
	}
	return subs, ""
}

// dshape is a drawable element's geometry: a box (rect), a round thing's
// box (circle, ellipse), or vertex lists (polygon, path subpaths).
type dshape struct {
	round bool
	boxes []box
	polys [][]pt
}

// geometry reads e's geometry, or names the rule it breaks.
func geometry(e *del) (dshape, string) {
	num := map[string]int{}
	for _, k := range Design.GeometryAttributes {
		if k == "points" || k == "d" {
			continue
		}
		if v, ok := e.get(k); ok {
			n, ok := designNumber(v)
			if !ok {
				return dshape{}, "numbers"
			}
			num[k] = n
		}
	}
	switch e.tag {
	case "rect":
		x, y := num["x"], num["y"]
		return dshape{boxes: []box{{x, y, x + num["width"], y + num["height"]}}}, ""
	case "circle":
		cx, cy, r := num["cx"], num["cy"], num["r"]
		return dshape{round: true, boxes: []box{{cx - r, cy - r, cx + r, cy + r}}}, ""
	case "ellipse":
		cx, cy, rx, ry := num["cx"], num["cy"], num["rx"], num["ry"]
		return dshape{round: true, boxes: []box{{cx - rx, cy - ry, cx + rx, cy + ry}}}, ""
	case "polygon":
		v, _ := e.get("points")
		var n []int
		for _, t := range strings.FieldsFunc(v, func(r rune) bool { return unicode.IsSpace(r) || r == ',' }) {
			k, ok := designNumber(t)
			if !ok {
				return dshape{}, "numbers"
			}
			n = append(n, k)
		}
		if len(n) == 0 || len(n)%2 != 0 {
			return dshape{}, "numbers"
		}
		var vs []pt
		for i := 0; i < len(n); i += 2 {
			vs = append(vs, pt{n[i], n[i+1]})
		}
		return dshape{polys: [][]pt{vs}, boxes: []box{bboxOf(vs)}}, ""
	}
	d, _ := e.get("d")
	subs, rule := pathSubpaths(d)
	if rule != "" {
		return dshape{}, rule
	}
	s := dshape{polys: subs}
	for _, p := range subs {
		s.boxes = append(s.boxes, bboxOf(p))
	}
	return s, ""
}

func slantOK(p, q pt) bool {
	dx, dy := abs(q.x-p.x), abs(q.y-p.y)
	return dx == 0 || dy == 0 || dx == dy || dx == 2*dy || dy == 2*dx
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// isPositiveInt: ^[1-9][0-9]*$, the root's width and height.
func isPositiveInt(s string) bool {
	if s == "" || s[0] == '0' {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// LintDesign holds an icon.svg to the profile's static rules: its
// findings in the reference's order, and the plate's hex when the first
// shape is filled with one of the profile's plates ("" when not).
func LintDesign(raw []byte) ([]DesignFinding, string) {
	fs, plate, _ := LintDesignTone(raw)
	return fs, plate
}

// LintDesignTone is LintDesign that also answers the icon's tone: the
// first of its plate's tones a shape after the plate is filled with (""
// when none is).
func LintDesignTone(raw []byte) ([]DesignFinding, string, string) {
	p := Design
	root, xerrs, xline := parseDesign(raw)
	if len(xerrs) > 0 {
		set := slices.Compact(slices.Sorted(slices.Values(xerrs)))
		return []DesignFinding{designFinding("xml", xline, "%s", strings.Join(set, ", "))}, "", ""
	}
	if root.ns != svgNS || root.tag != "svg" {
		return []DesignFinding{designFinding("root", root.line, "the root is not svg in the SVG namespace")}, "", ""
	}
	var out []DesignFinding
	add := func(f DesignFinding) {
		if !slices.Contains(out, f) {
			out = append(out, f)
		}
	}
	var els, drawable []*del
	root.walk(func(e *del) {
		els = append(els, e)
		if e.ns == svgNS && slices.Contains(p.Drawable, e.tag) {
			drawable = append(drawable, e)
		}
	})
	if len(raw) > p.Limits.MaxBytes || len(drawable) > p.Limits.MaxDrawable {
		add(designFinding("size", 0, "%d bytes, %d shapes", len(raw), len(drawable)))
	}
	vb, _ := root.get("viewBox")
	var extra []string
	sized := true
	for _, a := range root.attrs {
		switch {
		case a.Name.Space == "" && a.Name.Local == "xmlns":
		case a.Name.Space == "" && a.Name.Local == "viewBox":
		case a.Name.Space == "" && (a.Name.Local == "width" || a.Name.Local == "height"):
			sized = sized && isPositiveInt(a.Value)
		default:
			extra = append(extra, attrName(a.Name))
		}
	}
	if vb != p.Grid.ViewBox || len(extra) > 0 || !sized {
		add(designFinding("root", root.line, "viewBox %q, other attributes [%s]", vb, strings.Join(extra, ", ")))
	}
	for _, e := range els {
		allowed, known := p.Elements[e.tag]
		if e.ns != svgNS || !known || e.tag == "svg" {
			add(designFinding("elements", e.line, "<%s>", e.tag))
			continue
		}
		var bad []string
		for _, a := range e.attrs {
			if a.Name.Space != "" || !slices.Contains(allowed, a.Name.Local) {
				bad = append(bad, attrName(a.Name))
			}
		}
		if len(bad) > 0 {
			add(designFinding("attributes", e.line, "[%s] on <%s>", strings.Join(bad, ", "), e.tag))
		}
		if _, ok := e.get("fill"); !ok && slices.Contains(p.Drawable, e.tag) {
			add(designFinding("attributes", e.line, "<%s> has no fill", e.tag))
		}
	}
	if len(drawable) == 0 {
		add(designFinding("plate", root.line, "no shapes at all"))
		return out, "", ""
	}
	first := drawable[0]
	fill, _ := first.get("fill")
	plate := p.PlateOf(fill)
	x, xok := first.get("x")
	y, yok := first.get("y")
	w, _ := first.get("width")
	h, _ := first.get("height")
	if first.tag != "rect" || xok && x != "0" || yok && y != "0" || w != "32" || h != "32" || plate == nil {
		add(designFinding("plate", first.line, "the first shape is <%s> filled %q", first.tag, fill))
	}
	for _, e := range drawable {
		f, _ := e.get("fill")
		if !isHex6(f) || plate != nil && !strings.EqualFold(f, plate.Hex) && !plate.Allows(f) {
			if plate != nil {
				add(designFinding("colours", e.line, "fill %q on <%s>; this plate takes %s", f, e.tag, strings.Join(plate.ToneHexes(), " or ")))
			} else {
				add(designFinding("colours", e.line, "fill %q on <%s>", f, e.tag))
			}
		}
	}
	// the tones the shapes after the plate use: one, the icon's tone (a
	// plate may allow several; an icon uses one of them — rule oneTone)
	var used []string
	for _, e := range drawable[1:] {
		if f, _ := e.get("fill"); plate != nil && plate.Allows(f) && !slices.Contains(used, strings.ToUpper(f)) {
			used = append(used, strings.ToUpper(f))
		}
	}
	slices.Sort(used)
	if plate != nil && len(used) == 0 {
		add(designFinding("tone", 0, "no shape in a tone this plate allows"))
	}
	if len(used) > 1 {
		add(designFinding("oneTone", 0, "tones %s in one icon", strings.Join(used, " and ")))
	}
	tone := ""
	if len(used) > 0 {
		tone = used[0]
	}
	isTone := func(e *del) bool {
		f, _ := e.get("fill")
		return plate != nil && plate.Allows(f)
	}
	lo, hi := p.Grid.SafeArea.Min, p.Grid.SafeArea.Max
	var toneBoxes []box
	for i, e := range drawable {
		s, rule := geometry(e)
		if rule != "" {
			v, _ := e.get("d")
			if v == "" {
				v, _ = e.get("points")
			}
			add(designFinding(rule, e.line, "<%s> %s", e.tag, trunc(v, 48)))
			continue
		}
		if i > 0 {
			tn := isTone(e)
			minf := p.Grid.MinCounter
			if tn {
				minf = p.Grid.MinTone
			}
			for _, b := range s.boxes {
				if b.x0 < lo || b.y0 < lo || b.x1 > hi || b.y1 > hi {
					add(designFinding("safeArea", e.line, "<%s> spans %d..%d x %d..%d", e.tag, b.x0, b.x1, b.y0, b.y1))
				}
				bw, bh := b.x1-b.x0, b.y1-b.y0
				if s.round && min(bw, bh) < 2*minf {
					add(designFinding("minFeature", e.line, "<%s> radius %d, needs %d", e.tag, min(bw, bh)/2, minf))
				} else if !s.round && (bw < minf || bh < minf) {
					add(designFinding("minFeature", e.line, "<%s> part %d..%d x %d..%d is %d x %d, needs %d", e.tag, b.x0, b.x1, b.y0, b.y1, bw, bh, minf))
				}
				if tn {
					toneBoxes = append(toneBoxes, b)
				}
			}
		}
		for _, vs := range s.polys {
			for k := range vs {
				if a, b := vs[k], vs[(k+1)%len(vs)]; !slantOK(a, b) {
					add(designFinding("slants", e.line, "edge (%d, %d) to (%d, %d)", a.x, a.y, b.x, b.y))
					break
				}
			}
		}
	}
	if len(toneBoxes) > 0 {
		u := toneBoxes[0]
		for _, b := range toneBoxes[1:] {
			u = box{min(u.x0, b.x0), min(u.y0, b.y0), max(u.x1, b.x1), max(u.y1, b.y1)}
		}
		if !(u.x0 == lo && u.x1 == hi || u.y0 == lo && u.y1 == hi) {
			add(designFinding("span", 0, "the pictogram spans %d..%d x %d..%d", u.x0, u.x1, u.y0, u.y1))
		}
	}
	if plate == nil {
		return out, "", ""
	}
	return out, strings.ToUpper(plate.Hex), tone
}

func attrName(n xml.Name) string {
	if n.Space == "" {
		return n.Local
	}
	return n.Space + ":" + n.Local
}

func isHex6(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for _, c := range s[1:] {
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F') {
			return false
		}
	}
	return true
}

// String is a finding as bx icon prints it.
func (f DesignFinding) String() string {
	at := ""
	if f.Line > 0 {
		at = fmt.Sprintf(" (line %d)", f.Line)
	}
	return fmt.Sprintf("[%s]%s %s: %s", f.Rule, at, f.Detail, f.Msg)
}
