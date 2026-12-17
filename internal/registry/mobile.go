package registry

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The manifest's "mobile" key (D348, D349): how the tile shows on the xbin
// app's mobile screens. "native" keeps its meaning exactly — an object
// there would make an older xbind drop the tile's native UI — so the card
// lives here, a key older xbinds ignore:
//
//	"mobile": {
//	  "screen":  "./native/card.js",            // the card entry, booted first in the tile's runtime
//	  "card":    {"span": 2, "rows": 3, "min": {"span": 2, "rows": 2}, "max": {"span": 4, "rows": 6}},
//	  "screens": [{"route": "orders", "title": "Orders", "icon": "list"}],  // inner screens (deep links)
//	  "files":   ["native/", "model/fmt.js"]   // more pack roots, for computed import()s
//	}
//
// Like "native", a bad value is never a manifest error: what can't be used
// is left out and said in the tile's native problem (MobileInfo.Problem,
// /components' native.problem), and the tile loads as before.

// Card bounds: a span counts columns of the app's grid (4 on a phone, up to
// 12 on a wide iPad), rows count 44 pt rows.
const (
	CardSpanMax    = 12
	CardRowsMax    = 8
	mobileFilesMax = 64
	mobileScrMax   = 32
)

// CardBox is a card size: columns and rows. Rows 0 is "auto" — a
// full-width card whose height follows its content, up to CardRowsMax.
type CardBox struct {
	Span int      `json:"span"`
	Rows CardRows `json:"rows"`
}

// CardRows is a row count, or "auto" (0).
type CardRows int

func (r CardRows) MarshalJSON() ([]byte, error) {
	if r == 0 {
		return []byte(`"auto"`), nil
	}
	return json.Marshal(int(r))
}

func (r *CardRows) UnmarshalJSON(b []byte) error {
	if string(b) == `"auto"` {
		*r = 0
		return nil
	}
	var n int
	if err := json.Unmarshal(b, &n); err != nil || n < 1 || n > CardRowsMax {
		return fmt.Errorf(`rows must be 1–%d or "auto"`, CardRowsMax)
	}
	*r = CardRows(n)
	return nil
}

// CardSpec is the size a tile proposes for its card, and the range a
// person may set it to.
type CardSpec struct {
	CardBox
	Min *CardBox `json:"min,omitempty"`
	Max *CardBox `json:"max,omitempty"`
}

// InnerScreen is one of a tile's inner screens: a route of its native view
// (its location.hash, the D189 deep link) the app can open directly.
type InnerScreen struct {
	Route string `json:"route"`
	Title string `json:"title"`
	Icon  string `json:"icon,omitempty"`
}

// MobileSpec is the "mobile" key as written. Raw keeps each part
// unparsed, so one bad part never costs the others; Invalid says why the
// key as a whole was ignored (not an object).
type MobileSpec struct {
	Screen  json.RawMessage `json:"screen,omitempty"`
	Card    json.RawMessage `json:"card,omitempty"`
	Screens json.RawMessage `json:"screens,omitempty"`
	Files   json.RawMessage `json:"files,omitempty"`
	Invalid string          `json:"-"`
}

// UnmarshalJSON never fails: anything but an object (or null) is recorded
// in Invalid. Unknown keys inside are ignored (a newer xbind's).
func (m *MobileSpec) UnmarshalJSON(b []byte) error {
	type plain MobileSpec
	var p plain
	if t := bytes.TrimSpace(b); len(t) == 0 || t[0] != '{' || json.Unmarshal(b, &p) != nil {
		*m = MobileSpec{Invalid: `"mobile" must be an object ({screen?, card?, screens?, files?}); ignored`}
		return nil
	}
	*m = MobileSpec(p)
	return nil
}

// MobileInfo is the usable part of a tile's "mobile" key, resolved at scan
// time against its code (as the native entry is): Screen exists, sizes are
// in bounds, routes and files are clean. Problem says what was left out.
type MobileInfo struct {
	Screen  string        `json:"screen,omitempty"`  // the card entry, tile-relative
	Card    *CardSpec     `json:"card,omitempty"`    // the proposed size and range
	Screens []InnerScreen `json:"screens,omitempty"` // inner screens
	Files   []string      `json:"files,omitempty"`   // pack roots; a directory ends in "/"
	Problem string        `json:"problem,omitempty"`
}

var (
	routeRe    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._~!$&'()*+,;=:@/?%-]{0,127}$`)
	iconNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{0,31}$`)
)

// CleanPackPath normalises a mobile.files entry: a tile-relative file or
// directory ("native/", which lists its files), with the native entry's
// segment rules, never into node_modules.
func CleanPackPath(decl string) (string, error) {
	p := strings.TrimSpace(decl)
	dir := strings.HasSuffix(p, "/")
	for strings.HasPrefix(p, "./") {
		p = p[2:]
	}
	p = strings.TrimSuffix(p, "/")
	switch {
	case p == "" && dir:
		return "", fmt.Errorf("mobile.files %q: the whole tile is not a pack root — name its directories", decl)
	case p == "":
		return "", fmt.Errorf("mobile.files %q: empty path", decl)
	case strings.HasPrefix(p, "/"), strings.Contains(p, `\`):
		return "", fmt.Errorf("mobile.files %q: must be a path relative to the tile", decl)
	}
	for _, seg := range strings.Split(p, "/") {
		if !nativeSeg.MatchString(seg) {
			return "", fmt.Errorf("mobile.files %q: segment %q not allowed (letters, digits, . _ ~ + @ -; no dot-segments or hidden names)", decl, seg)
		}
		if seg == "node_modules" {
			return "", fmt.Errorf("mobile.files %q: node_modules is never part of a pack", decl)
		}
	}
	if dir {
		p += "/"
	}
	return p, nil
}

func validBox(b CardBox) bool {
	return b.Span >= 1 && b.Span <= CardSpanMax && b.Rows >= 0 && b.Rows <= CardRowsMax
}

// rowsAtMost reports a ≤ b for row counts, "auto" (0) being the most.
func rowsAtMost(a, b CardRows) bool {
	if b == 0 {
		return true
	}
	return a != 0 && a <= b
}

func parseCard(raw json.RawMessage) (*CardSpec, error) {
	var c CardSpec
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, fmt.Errorf("mobile.card: %v", err)
	}
	if !validBox(c.CardBox) {
		return nil, fmt.Errorf("mobile.card: span must be 1–%d and rows 1–%d or \"auto\"", CardSpanMax, CardRowsMax)
	}
	for _, b := range []*CardBox{c.Min, c.Max} {
		if b != nil && !validBox(*b) {
			return nil, fmt.Errorf("mobile.card: min and max take span 1–%d and rows 1–%d or \"auto\"", CardSpanMax, CardRowsMax)
		}
	}
	if c.Min != nil && (c.Min.Span > c.Span || !rowsAtMost(c.Min.Rows, c.Rows)) ||
		c.Max != nil && (c.Max.Span < c.Span || !rowsAtMost(c.Rows, c.Max.Rows)) {
		return nil, fmt.Errorf("mobile.card: the size must lie within min and max")
	}
	return &c, nil
}

func cleanTitle(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" || utf8.RuneCountInString(s) > 64 || !utf8.ValidString(s) {
		return "", false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return "", false
		}
	}
	return s, true
}

func parseScreens(raw json.RawMessage) ([]InnerScreen, []string) {
	var list []json.RawMessage
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, []string{"mobile.screens must be a list of {route, title, icon?}"}
	}
	var out []InnerScreen
	var probs []string
	seen := map[string]bool{}
	for i, e := range list {
		if len(out) == mobileScrMax {
			probs = append(probs, fmt.Sprintf("mobile.screens: only the first %d are kept", mobileScrMax))
			break
		}
		var s InnerScreen
		if json.Unmarshal(e, &s) != nil {
			probs = append(probs, fmt.Sprintf("mobile.screens[%d]: must be {route, title, icon?}", i))
			continue
		}
		s.Route = strings.TrimPrefix(s.Route, "#")
		title, okT := cleanTitle(s.Title)
		switch {
		case !routeRe.MatchString(s.Route):
			probs = append(probs, fmt.Sprintf("mobile.screens[%d]: route %q must be a fragment (no '#' or spaces, ≤128 characters)", i, s.Route))
		case seen[s.Route]:
			probs = append(probs, fmt.Sprintf("mobile.screens[%d]: route %q twice", i, s.Route))
		case !okT:
			probs = append(probs, fmt.Sprintf("mobile.screens[%d]: title must be 1–64 characters", i))
		case s.Icon != "" && !iconNameRe.MatchString(s.Icon):
			probs = append(probs, fmt.Sprintf("mobile.screens[%d]: icon %q must be an icon token name", i, s.Icon))
		default:
			seen[s.Route] = true
			s.Title = title
			out = append(out, s)
		}
	}
	return out, probs
}

func parseFiles(raw json.RawMessage) ([]string, []string) {
	var list []string
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, []string{"mobile.files must be a list of paths"}
	}
	var out, probs []string
	seen := map[string]bool{}
	for _, f := range list {
		if len(out) == mobileFilesMax {
			probs = append(probs, fmt.Sprintf("mobile.files: only the first %d are kept", mobileFilesMax))
			break
		}
		p, err := CleanPackPath(f)
		if err != nil {
			probs = append(probs, err.Error())
			continue
		}
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out, probs
}

// resolveMobile decides the usable part of the manifest's "mobile" key at
// scan time: nil when there is none. native is the tile's resolved native
// entry: the card entry, inner screens and pack files run in its runtime.
// A tile without one may still have a card entry (D350's second round: a
// tile whose UI is its web page): the card's runtime is then the card
// entry alone, its inner screens are fragments of its web page, its pack
// files the card entry's; without a card entry either, only its card size
// applies. The card entry is looked for in the component's code, as the
// native entry is.
func (c *Component) resolveMobile(native string) *MobileInfo {
	m := c.Manifest.Mobile
	if m == nil {
		return nil
	}
	mi := &MobileInfo{}
	var probs []string
	if m.Invalid != "" {
		mi.Problem = m.Invalid
		return mi
	}
	if rawPresentJSON(m.Card) {
		if card, err := parseCard(m.Card); err != nil {
			probs = append(probs, err.Error()+"; the default size is used")
		} else {
			mi.Card = card
		}
	}
	if rawPresentJSON(m.Screen) {
		var decl string
		if json.Unmarshal(m.Screen, &decl) != nil {
			probs = append(probs, "mobile.screen must be a module path (e.g. \"./native/card.js\")")
		} else if p, err := CleanNativeEntry(decl); err != nil {
			probs = append(probs, strings.Replace(err.Error(), "native entry", "mobile.screen", 1))
		} else if p == c.backendEntryFile() {
			probs = append(probs, fmt.Sprintf("mobile.screen %q is the backend entry", decl))
		} else if !c.codeFile(p) {
			probs = append(probs, fmt.Sprintf("mobile.screen %q: no such file", decl))
		} else {
			mi.Screen = p
		}
	}
	// screens and files need a runtime: the native entry's, or the card entry's alone
	hasRuntime := native != "" || mi.Screen != ""
	if !hasRuntime && (rawPresentJSON(m.Screens) || rawPresentJSON(m.Files)) {
		probs = append(probs, "mobile.screens and files need a runtime: the tile has neither a native entry (native.js, or \"native\" in xbin.json) nor a card entry (mobile.screen)")
	}
	if hasRuntime && rawPresentJSON(m.Screens) {
		var sp []string
		mi.Screens, sp = parseScreens(m.Screens)
		probs = append(probs, sp...)
	}
	if hasRuntime && rawPresentJSON(m.Files) {
		var fp []string
		mi.Files, fp = parseFiles(m.Files)
		probs = append(probs, fp...)
	}
	mi.Problem = strings.Join(probs, "; ")
	return mi
}

func rawPresentJSON(m json.RawMessage) bool {
	t := bytes.TrimSpace(m)
	return len(t) > 0 && string(t) != "null"
}

// CardOnly reports a tile whose card has a runtime of its own but whose UI
// is its web page (D350's second round): a card entry ("mobile": {"screen"})
// and no native entry. The app boots its runtime document for the card
// alone; opening the tile — its card's title bar, an `open` action, one of
// its inner screens — opens its web page (at that fragment).
func (c *Component) CardOnly() bool {
	return c != nil && c.Native == "" && c.Mobile != nil && c.Mobile.Screen != ""
}
