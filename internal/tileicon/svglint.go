package tileicon

// svglint.go — "lint this SVG against a profile" (D368). Safety is the
// profile every icon.svg is held to before it is drawn, and it holds only
// what safety needs: the file's size, how many elements and how deep, no
// entity declarations (the way 64 KiB becomes gigabytes before any element
// is counted), SVG text in UTF-8, and a square viewBox. Its colour and
// element rules (Colours, MaxColours, BannedElements) are for a profile
// that refuses; the design system's profile (D369, design.go) only
// advises, so it is a linter of its own.
//
// Findings of level "note" say where what xbin draws differs from what
// the file says (text, images, scripts, another file's shapes draw
// nothing); they never refuse an icon.

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Finding levels.
const (
	LevelError = "error" // the icon is refused
	LevelNote  = "note"  // drawn, but not all of it
)

// Finding is one thing a profile says about an SVG.
type Finding struct {
	Rule  string `json:"rule"`
	Level string `json:"level"`
	Line  int    `json:"line,omitempty"`
	Msg   string `json:"message"`
}

// Profile is what an SVG is held to. Zero fields hold nothing.
type Profile struct {
	Name          string
	MaxBytes      int
	MaxElements   int
	MaxDepth      int
	SquareViewBox bool
	// Colours, when set, are the only colours fills, strokes, stops and
	// flood/lighting colours may use (lowercase #rrggbb, or a CSS name).
	Colours []string
	// MaxColours, when set, bounds how many distinct colours the file uses.
	MaxColours int
	// BannedElements are element names the file may not use.
	BannedElements []string
}

// Safety is the profile every icon.svg is held to.
var Safety = Profile{
	Name:          "safety",
	MaxBytes:      MaxSVGBytes,
	MaxElements:   4096,
	MaxDepth:      64,
	SquareViewBox: true,
}

// CheckSVG holds data to Safety: the first error finding, as a Problem,
// or nil and the notes.
func CheckSVG(data []byte) (*Problem, []Finding) {
	fs := Lint(data, Safety)
	for _, f := range fs {
		if f.Level == LevelError {
			msg := "icon.svg: " + f.Msg
			if f.Line > 0 {
				msg = fmt.Sprintf("icon.svg, line %d: %s", f.Line, f.Msg)
			}
			return problem(SVGName, "%s", msg), fs
		}
	}
	return nil, fs
}

// colourProps are the properties whose values are colours.
var colourProps = []string{"fill", "stroke", "stop-color", "flood-color", "lighting-color", "color"}

// Lint holds data to p and answers what it found, errors first. It stops
// reading at the first limit crossed.
func Lint(data []byte, p Profile) []Finding {
	l := &linter{p: p, notes: map[string]bool{}, colours: map[string]int{}}
	l.run(data)
	if len(l.colours) > 0 {
		names := make([]string, 0, len(l.colours))
		for c := range l.colours {
			names = append(names, c)
		}
		slices.Sort(names)
		if len(p.Colours) > 0 {
			for _, c := range names {
				if !slices.Contains(p.Colours, c) {
					l.add("colour-unknown", LevelError, l.colours[c], "the colour %s is not one of the profile's", c)
				}
			}
		}
		if p.MaxColours > 0 && len(names) > p.MaxColours {
			l.add("colour-count", LevelError, 0, "it uses %d colours (%s): at most %d", len(names), strings.Join(names, ", "), p.MaxColours)
		}
	}
	slices.SortStableFunc(l.out, func(a, b Finding) int {
		if a.Level == b.Level {
			return 0
		}
		if a.Level == LevelError {
			return -1
		}
		return 1
	})
	return l.out
}

type linter struct {
	p       Profile
	out     []Finding
	notes   map[string]bool
	colours map[string]int // colour → the first line it is on
	line    int
}

func (l *linter) add(rule, level string, line int, format string, a ...any) {
	l.out = append(l.out, Finding{Rule: rule, Level: level, Line: line, Msg: fmt.Sprintf(format, a...)})
}

func (l *linter) note(rule, format string, a ...any) {
	if !l.notes[rule] {
		l.notes[rule] = true
		l.add(rule, LevelNote, l.line, format, a...)
	}
}

func (l *linter) run(data []byte) {
	if l.p.MaxBytes > 0 && len(data) > l.p.MaxBytes {
		l.add("file-size", LevelError, 0, "the file is %d bytes: at most %d", len(data), l.p.MaxBytes)
		return
	}
	if bytes.HasPrefix(data, []byte{0x1f, 0x8b}) {
		l.add("not-svg", LevelError, 0, "the file is gzip-compressed (an .svgz): save it as plain SVG text")
		return
	}
	if !utf8.Valid(data) {
		l.add("encoding", LevelError, 0, "the file is not UTF-8 text")
		return
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	d := xml.NewDecoder(bytes.NewReader(data))
	d.Strict = true
	var depth, count int
	var inStyle bool
	for {
		tok, err := d.Token()
		l.line, _ = d.InputPos()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var se *xml.SyntaxError
			if errors.As(err, &se) {
				l.add("xml", LevelError, se.Line, "it isn't well-formed XML: %s", se.Msg)
			} else {
				l.add("xml", LevelError, l.line, "it isn't readable XML: %v", err)
			}
			return
		}
		switch t := tok.(type) {
		case xml.StartElement:
			count++
			depth++
			if l.p.MaxElements > 0 && count > l.p.MaxElements {
				l.add("elements", LevelError, l.line, "it has more than %d elements", l.p.MaxElements)
				return
			}
			if l.p.MaxDepth > 0 && depth > l.p.MaxDepth {
				l.add("depth", LevelError, l.line, "its elements nest more than %d deep", l.p.MaxDepth)
				return
			}
			if count == 1 {
				if t.Name.Local != "svg" {
					l.add("not-svg", LevelError, l.line, "its root element is <%s>, not <svg>", t.Name.Local)
					return
				}
				l.root(t)
			}
			l.element(t)
			inStyle = t.Name.Local == "style"
		case xml.EndElement:
			depth--
			inStyle = false
		case xml.CharData:
			if inStyle {
				l.css(string(t))
			}
		case xml.Directive:
			s := strings.TrimSpace(string(t))
			if !strings.HasPrefix(s, "DOCTYPE") || strings.ContainsAny(s, "[<") {
				l.add("entities", LevelError, l.line, "it declares entities or a document type of its own (<!%s…>): an icon has none", firstWord(s))
				return
			}
		}
	}
	if count == 0 {
		l.add("not-svg", LevelError, 0, "it has no elements: it isn't SVG")
	}
}

// root checks the root <svg>'s viewBox, width and height.
func (l *linter) root(t xml.StartElement) {
	if !l.p.SquareViewBox {
		return
	}
	vb, ok := attr(t, "viewBox")
	if !ok {
		l.add("viewbox", LevelError, l.line, `the root <svg> has no viewBox: give it a square one, e.g. viewBox="0 0 24 24"`)
		return
	}
	f := strings.FieldsFunc(vb, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' || r == '\r' })
	var n [4]float64
	okNums := len(f) == 4
	for i := 0; okNums && i < 4; i++ {
		v, err := strconv.ParseFloat(f[i], 64)
		okNums = err == nil && !math.IsInf(v, 0) && !math.IsNaN(v)
		n[i] = v
	}
	switch {
	case !okNums:
		l.add("viewbox", LevelError, l.line, "the root <svg>'s viewBox %q isn't four numbers", trunc(vb, 60))
	case n[2] <= 0 || n[3] <= 0:
		l.add("viewbox", LevelError, l.line, "the root <svg>'s viewBox %q has no area", trunc(vb, 60))
	case math.Abs(n[2]-n[3]) > 1e-9*math.Max(n[2], n[3]):
		l.add("viewbox", LevelError, l.line, "the viewBox is %g×%g: an icon's viewBox is square", n[2], n[3])
	}
	w, wok := attr(t, "width")
	h, hok := attr(t, "height")
	if wok && hok {
		wv, e1 := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(w), "px"), 64)
		hv, e2 := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(h), "px"), 64)
		if e1 == nil && e2 == nil && wv != hv {
			l.add("viewbox", LevelError, l.line, "its width and height differ (%s×%s): an icon is square", trunc(w, 20), trunc(h, 20))
		}
	}
}

// element notes what an element draws differently and collects its colours.
func (l *linter) element(t xml.StartElement) {
	name := t.Name.Local
	if slices.Contains(l.p.BannedElements, name) {
		l.add("element-banned", LevelError, l.line, "<%s> is not allowed in this profile", name)
	}
	switch name {
	case "text", "tspan", "textPath":
		l.note("text", "text draws nothing (xbin has no fonts for icons): convert the letters to paths")
	case "image", "feImage":
		l.note("image", "<%s> draws nothing: xbin loads no image into an icon, not even a data: URI; draw it as shapes", name)
	case "script":
		l.note("script", "<script> never runs: an icon is a picture")
	case "foreignObject":
		l.note("foreign", "<foreignObject> draws nothing")
	case "use":
		if h, ok := href(t); ok && !strings.HasPrefix(strings.TrimSpace(h), "#") {
			l.note("external", "<use> of another file (%s) draws nothing: everything an icon draws is in icon.svg", trunc(h, 60))
		}
	}
	for _, a := range t.Attr {
		k := strings.ToLower(a.Name.Local)
		switch {
		case strings.HasPrefix(k, "on"):
			l.note("script", "event handlers (%s) never run: an icon is a picture", a.Name.Local)
		case k == "style":
			l.css(a.Value)
		case slices.Contains(colourProps, k):
			l.colour(a.Value)
		}
	}
}

// css looks at a style sheet or a style attribute: @import, and colours.
func (l *linter) css(s string) {
	if strings.Contains(strings.ToLower(s), "@import") {
		l.note("import", "@import loads nothing: an icon's style is in icon.svg")
	}
	for _, decl := range strings.FieldsFunc(s, func(r rune) bool { return r == ';' || r == '{' || r == '}' }) {
		k, v, ok := strings.Cut(decl, ":")
		if !ok {
			continue
		}
		if slices.Contains(colourProps, strings.ToLower(strings.TrimSpace(k))) {
			l.colour(v)
		}
	}
}

// colour records a paint's colour, normalised: #rgb → #rrggbb, lowercase.
func (l *linter) colour(v string) {
	v = strings.ToLower(strings.TrimSpace(v))
	v = strings.TrimSpace(strings.TrimSuffix(v, "!important"))
	if strings.HasPrefix(v, "url(") { // a paint server, perhaps with a fallback colour
		_, after, ok := strings.Cut(v, ")")
		if !ok {
			return
		}
		v = strings.TrimSpace(after)
	}
	switch v {
	case "", "none", "transparent", "currentcolor", "inherit", "initial", "unset", "context-fill", "context-stroke":
		return
	}
	if len(v) == 4 && v[0] == '#' {
		v = string([]byte{'#', v[1], v[1], v[2], v[2], v[3], v[3]})
	}
	v = strings.ReplaceAll(v, " ", "")
	if _, seen := l.colours[v]; !seen {
		l.colours[v] = l.line
	}
}

func attr(t xml.StartElement, name string) (string, bool) {
	for _, a := range t.Attr {
		if a.Name.Local == name && (a.Name.Space == "" || a.Name.Space == "http://www.w3.org/2000/svg") {
			return a.Value, true
		}
	}
	return "", false
}

func href(t xml.StartElement) (string, bool) {
	for _, a := range t.Attr {
		if a.Name.Local == "href" {
			return a.Value, true
		}
	}
	return "", false
}

func firstWord(s string) string {
	if i := strings.IndexAny(s, " \t\r\n["); i > 0 {
		return s[:i]
	}
	return trunc(s, 20)
}

func trunc(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n]) + "…"
}
