package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Cards of the xbin app's mobile screens in the native commands (D348,
// D350; docs/bx.md "Native UIs", docs/native.md §Mobile screens):
//
//	bx native tree <tile> --card 2x3 [--width 820]       the card's tree
//	bx preview --native <tile> --card 4xauto [--width …]  a picture of its body
//	bx lint --native                                       each card box the tile
//	                                                       declares: does the card
//	                                                       fit, would the app run
//	                                                       its actions
//
// A card is `<span>x<rows>`: span 1–12 columns of the screen's grid, rows
// 1–8 or `auto` (the whole width, as tall as its content) — the preview
// host's `&card=` (web/xb/card-grid.js parseCard). `--width` is the screen
// the box is cut from, in points: 390 a phone (4 columns), 820 an iPad (8).

// cardSpecRe is a card box as the preview host's &card= reads it.
var cardSpecRe = regexp.MustCompile(`^(\d{1,2})x([1-8]|auto)$`)

// Card screen widths: the preview host clamps &width= to this range.
const (
	cardWidthMin     = 320
	cardWidthMax     = 1400
	cardWidthDefault = 390
)

// parseCardFlag reads --card: "2x3", "4xauto" (an "X" or "×" reads as "x").
func parseCardFlag(val string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(val))
	s = strings.ReplaceAll(s, "×", "x")
	m := cardSpecRe.FindStringSubmatch(s)
	if m == nil {
		return "", fmt.Errorf("--card wants <span>x<rows>: span 1–12 columns, rows 1–8 or auto (2x3, 4xauto), got %q", val)
	}
	if n, _ := strconv.Atoi(m[1]); n < 1 || n > 12 {
		return "", fmt.Errorf("--card: the span is 1–12 columns, got %q", val)
	}
	return strings.TrimLeft(m[1], "0") + "x" + m[2], nil
}

// parseCardWidth reads --width: the screen's width in points.
func parseCardWidth(val string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(val))
	if err != nil || n < cardWidthMin || n > cardWidthMax {
		return 0, fmt.Errorf("--width wants the screen's width in points, %d…%d (390 a phone, 820 an iPad), got %q", cardWidthMin, cardWidthMax, val)
	}
	return n, nil
}

// --- the tile's declared sizes, from /api/xbin/components ---

// nativeCardBox is a card size as /components writes it: rows a number or "auto".
type nativeCardBox struct {
	Span int             `json:"span"`
	Rows json.RawMessage `json:"rows"`
}

// spec is the box as --card writes it ("" when it isn't one).
func (b *nativeCardBox) spec() string {
	if b == nil {
		return ""
	}
	rows := strings.Trim(strings.TrimSpace(string(b.Rows)), `"`)
	s, err := parseCardFlag(fmt.Sprintf("%dx%s", b.Span, rows))
	if err != nil {
		return ""
	}
	return s
}

// nativeCardSpec is the size a tile proposes and the range a person may set.
type nativeCardSpec struct {
	nativeCardBox
	Min *nativeCardBox `json:"min"`
	Max *nativeCardBox `json:"max"`
}

// nativeMobile is the usable part of a tile's "mobile" key and what xbind
// left out of it (D348); absent from an xbind before it.
type nativeMobile struct {
	Screen  string          `json:"screen"`
	Card    *nativeCardSpec `json:"card"`
	Problem string          `json:"problem"`
}

// defaultCardBox is the card a tile with native code starts at when it
// proposes none (docs/native.md §The grid and the card).
const defaultCardBox = "2x3"

// lintCardBoxes are the card boxes lint draws a tile's card at: its proposed
// size (else 2x3), then its min and max — fixed sizes first, in that order,
// an "auto" one last (the probe draws them in one page, resizing as the app
// does; an auto card grows, so it is never too small). nil for a tile with
// no "mobile" key: lint draws its widget at the two size classes instead.
func lintCardBoxes(c nativeComp) []string {
	if c.Mobile == nil {
		return nil
	}
	var want []string
	if c.Mobile.Card != nil {
		want = []string{c.Mobile.Card.spec(), c.Mobile.Card.Min.spec(), c.Mobile.Card.Max.spec()}
	}
	if len(want) == 0 || want[0] == "" {
		want = append([]string{defaultCardBox}, want...)
	}
	var fixed, auto []string
	seen := map[string]bool{}
	for _, s := range want {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		if strings.HasSuffix(s, "xauto") {
			auto = append(auto, s)
		} else {
			fixed = append(fixed, s)
		}
	}
	return append(fixed, auto...)
}

// --- what the probe measured, as lint lines ---

// cardCheck is one card box the probe drew the card at.
type cardCheck struct {
	Box      string  `json:"box"`      // "2x3"
	Drawn    bool    `json:"drawn"`    // the tile drew a card (a widget tree)
	State    string  `json:"state"`    // the cardState it ended in ("" none)
	Text     string  `json:"text"`     // that state's words
	BoxW     float64 `json:"boxW"`     // the content box: inside the 8 pt inset
	BoxH     float64 `json:"boxH"`     //
	ContentW float64 `json:"contentW"` // what the card's tree takes
	ContentH float64 `json:"contentH"` //
}

// overflows: the drawn content is wider or taller than the box (a point of
// rounding allowed). An auto card's box grows with its content up to 8
// rows, so it overflows only past them.
func (c cardCheck) overflows() bool {
	if !c.Drawn || c.State != "" {
		return false
	}
	return c.ContentH > c.BoxH+1 || c.ContentW > c.BoxW+1
}

// actionCheck is an action the app would refuse (web/xb/actions.js
// checkAction with the workspace's tiles), found in a rendered tree.
type actionCheck struct {
	Target string `json:"target"` // "card" | "screen"
	K      string `json:"k"`      // the node's key
	T      string `json:"t"`      // its primitive
	At     string `json:"at"`     // "action" | "rows[2].action"
	Label  string `json:"label"`  // what it says, for the reader
	Error  string `json:"error"`  // why the app refuses it
}

func ptSize(w, h float64) string { return fmt.Sprintf("%.0f × %.0f pt", w, h) }

// cardFindings: each card box the probe drew — whether its content fits at
// the default text size — and each action the app would refuse.
func cardFindings(r *probeResult) []lintFinding {
	var out []lintFinding
	add := func(level, where, format string, a ...any) {
		out = append(out, lintFinding{Level: level, Where: where, Message: fmt.Sprintf(format, a...)})
	}
	none := false
	for _, c := range r.Cards {
		where := "card " + c.Box
		switch {
		case !c.Drawn:
			if !none {
				add("info", where, "draws no card: the app shows its default card (the title bar and its status)")
			}
			none = true
		case c.State == "error":
			add("warn", where, "ends in its error state: %s", firstLine(orWords(c.Text, "the app's own words")))
		case c.State != "":
			add("info", where, "ends in its %s state (the app's own look): %s", c.State, firstLine(orWords(c.Text, "no words")))
		case strings.HasSuffix(c.Box, "xauto") && c.overflows():
			add("warn", where, "its content is %s: past the 8 rows an auto card grows to (%s), the app clips it — show less, or open the rest as an inner screen",
				ptSize(c.ContentW, c.ContentH), ptSize(c.BoxW, c.BoxH))
		case strings.HasSuffix(c.Box, "xauto"):
			add("ok", where, "%s of content: an auto card grows to it, up to 8 rows", ptSize(c.ContentW, c.ContentH))
		case c.overflows():
			add("warn", where, "its content is %s in a %s box at the default text size: the app clips it — lay out for xbin.native.card (fewer things on a smaller card), or propose another size",
				ptSize(c.ContentW, c.ContentH), ptSize(c.BoxW, c.BoxH))
		default:
			add("ok", where, "fits: %s of content in its %s box", ptSize(c.ContentW, c.ContentH), ptSize(c.BoxW, c.BoxH))
		}
	}
	for _, a := range r.Actions {
		label := ""
		if a.Label != "" {
			label = fmt.Sprintf(" %q", a.Label)
		}
		add("error", a.K, "%s action refused: <%s%s> %s: %s — the app runs nothing on it", a.Target, a.T, label, a.At, a.Error)
	}
	return out
}

func orWords(s, dflt string) string {
	if strings.TrimSpace(s) == "" {
		return dflt
	}
	return s
}

// screenWidth: the screen a --card is cut from (a phone unless --width).
func (a nativeArgs) screenWidth() int {
	if a.cardWidth != 0 {
		return a.cardWidth
	}
	return cardWidthDefault
}

// noCardError: the tile drew no widget tree, so it has no card of its own.
func noCardError(tile, card string) error {
	if card != "" {
		return fmt.Errorf("%s: draws no card (widget() from /vendor/xb-native.js in its \"mobile\" screen entry or native.js, docs/native.md \"The control kit\") — the app shows its default card", tile)
	}
	return fmt.Errorf("%s: renders no widget (widget() from /vendor/xb-native.js, docs/native.md \"Widgets\" — or this xbind's runtime predates widgets)", tile)
}
