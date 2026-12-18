package screenlayout

import (
	"encoding/json"
	"fmt"
)

// The phone writer: web/mobile-screens.js's rules, in Go. A phone screen
// in the layout pref:
//
//	{id, name, icon?, mode: "mobile", parked: true,
//	 tiles: [{path, x, y, w, h, mobile: {i, span, rows}}], arrange: {mobile: {v: 1}}}

// ModeMobile is a phone screen's mode.
const ModeMobile = "mobile"

// a card's canvas place, two to a row (mobile-screens.js PLACE_W × PLACE_H)
const placeW, placeH = 576, 384

// CardBox is a card size as a tile's manifest says it (registry.CardBox):
// Rows 0 is "auto".
type CardBox struct{ Span, Rows int }

// TileCard is what a tile's manifest says of its card — the clamp's
// inputs, which the caller reads from the registry: Native (the tile has
// native code), Card the proposed size (nil: none), Min and Max the range.
type TileCard struct {
	Native   bool
	Card     *CardBox
	Min, Max *CardBox
}

func validSpan(v int) bool { return v >= 1 && v <= SpanMax }
func validRows(v int) bool { return v == RowsAuto || v >= 1 && v <= RowsMax }

// boxRows is a manifest's rows in a Card's terms (0 → RowsAuto).
func boxRows(r int) int {
	if r == 0 {
		return RowsAuto
	}
	return r
}

// DefaultCard is mobile-screens.js defaultCard: the manifest's proposal,
// else 2×3 for a tile with native code, 2×2 without.
func DefaultCard(c TileCard) Card {
	if k := c.Card; k != nil && validSpan(k.Span) && validRows(boxRows(k.Rows)) {
		return Card{Span: k.Span, Rows: boxRows(k.Rows)}
	}
	if c.Native {
		return Card{Span: 2, Rows: 3}
	}
	return Card{Span: 2, Rows: 2}
}

// cardRange is mobile-screens.js cardRange.
type cardRange struct {
	minSpan, maxSpan, minRows, maxRows int
	auto, onlyAuto                     bool
}

func rangeOf(c TileCard) cardRange {
	r := cardRange{minSpan: 1, maxSpan: SpanMax, minRows: 1, maxRows: RowsMax}
	if c.Card == nil {
		r.auto = true
		return r
	}
	if c.Min != nil && validSpan(c.Min.Span) {
		r.minSpan = c.Min.Span
	}
	if c.Max != nil && validSpan(c.Max.Span) {
		r.maxSpan = c.Max.Span
	}
	r.maxSpan = max(r.minSpan, r.maxSpan)
	r.onlyAuto = c.Min != nil && c.Min.Rows == 0
	if c.Min != nil && c.Min.Rows >= 1 && c.Min.Rows <= RowsMax {
		r.minRows = c.Min.Rows
	}
	mr := RowsMax
	if c.Max != nil && c.Max.Rows >= 1 && c.Max.Rows <= RowsMax {
		mr = c.Max.Rows
	}
	r.maxRows = max(r.minRows, mr)
	r.auto = r.onlyAuto || c.Max == nil || c.Max.Rows == 0
	return r
}

// ClampCard is mobile-screens.js clampCard: the size within the tile's
// range ("auto" kept only where allowed).
func ClampCard(card Card, c TileCard) Card {
	r := rangeOf(c)
	span := card.Span
	if !validSpan(span) {
		span = r.minSpan
	}
	span = min(r.maxSpan, max(r.minSpan, span))
	switch {
	case r.onlyAuto:
		return Card{Span: span, Rows: RowsAuto}
	case card.Rows == RowsAuto && r.auto:
		return Card{Span: span, Rows: RowsAuto}
	case card.Rows == RowsAuto:
		return Card{Span: span, Rows: r.maxRows}
	}
	rows := card.Rows
	if !validRows(rows) {
		rows = r.minRows
	}
	return Card{Span: span, Rows: min(r.maxRows, max(r.minRows, rows))}
}

// SizeWords is a card's size as xbind says it: "4×3", "4 wide, auto".
func SizeWords(c Card) string {
	if c.Rows == RowsAuto {
		return fmt.Sprintf("%d wide, height by its content", c.Span)
	}
	return fmt.Sprintf("%d×%d", c.Span, c.Rows)
}

// rawMobile reads one entry's mobile {i, span, rows} (i only as a number:
// Number.isFinite).
type rawMobile struct {
	I    *float64        `json:"i"`
	Span json.RawMessage `json:"span"`
	Rows json.RawMessage `json:"rows"`
}

// card-grid.js validSpan: Number(v), an integer 1–12 (0: not one).
func spanOf(raw json.RawMessage) int {
	n := jsNumber(decodeAny(raw))
	if n != float64(int(n)) || !validSpan(int(n)) {
		return 0
	}
	return int(n)
}

// card-grid.js validRows: "auto", or Number(v) an integer 1–8 (0: neither).
func rowsOf(raw json.RawMessage) int {
	v := decodeAny(raw)
	if v == "auto" {
		return RowsAuto
	}
	n := jsNumber(v)
	if n != float64(int(n)) || int(n) < 1 || int(n) > RowsMax {
		return 0
	}
	return int(n)
}

// CardsOf is mobile-screens.js cardsOf: a phone screen's cards in order —
// the entries with a mobile.i by it (ties by their place), then the rest at
// their tile's default size; a path once.
func CardsOf(s Screen, info func(string) TileCard) []Card {
	type entry struct {
		c Card
		i float64
		k int
	}
	var placed, rest []entry
	seen := map[string]bool{}
	for k, t := range s.Tiles() {
		if t.Path == "" || seen[t.Path] {
			continue
		}
		seen[t.Path] = true
		var m rawMobile
		_ = json.Unmarshal(t.Raw["mobile"], &m)
		def := DefaultCard(info(t.Path))
		c := Card{Tile: t.Path, Span: spanOf(m.Span), Rows: rowsOf(m.Rows)}
		if c.Span == 0 {
			c.Span = def.Span
		}
		if c.Rows == 0 {
			c.Rows = def.Rows
		}
		if m.I != nil {
			placed = append(placed, entry{c, *m.I, k})
		} else {
			rest = append(rest, entry{c, 0, k})
		}
	}
	sortStable(placed, func(a, b entry) bool { return a.i < b.i })
	out := make([]Card, 0, len(placed)+len(rest))
	for _, e := range append(placed, rest...) {
		out = append(out, e.c)
	}
	return out
}

// WithCards is mobile-screens.js withCards: the screen with its tiles in
// that card order, each entry keeping its other fields (a newer writer's
// too) but float, at its canvas place (two to a row) with mobile {…, i,
// span, rows}; mode "mobile", parked. A tile not in cards is no longer on
// it.
func WithCards(s Screen, cards []Card) Screen {
	by := map[string]Tile{}
	for _, t := range s.Tiles() {
		if t.Path != "" {
			if _, dup := by[t.Path]; !dup {
				by[t.Path] = t
			}
		}
	}
	tiles := make([]Tile, 0, len(cards))
	for k, c := range cards {
		raw := map[string]json.RawMessage{}
		for f, v := range by[c.Tile].Raw {
			if f != "float" { // a card never floats
				raw[f] = v
			}
		}
		mob := map[string]json.RawMessage{}
		_ = json.Unmarshal(raw["mobile"], &mob)
		if mob == nil {
			mob = map[string]json.RawMessage{}
		}
		mob["i"] = mustRaw(k)
		mob["span"] = mustRaw(c.Span)
		if c.Rows == RowsAuto {
			mob["rows"] = mustRaw("auto")
		} else {
			mob["rows"] = mustRaw(c.Rows)
		}
		raw["path"] = mustRaw(c.Tile)
		raw["x"], raw["y"] = mustRaw((k%2)*placeW), mustRaw((k/2)*placeH)
		raw["w"], raw["h"] = mustRaw(placeW), mustRaw(placeH)
		raw["mobile"] = mustRaw(mob)
		tiles = append(tiles, Tile{Path: c.Tile, Raw: raw})
	}
	out := s.Clone()
	out.Set("mode", ModeMobile)
	out.Set("parked", true)
	out.SetTiles(tiles)
	return out
}

// NewPhone is mobile-screens.js newMobileScreen: a phone screen as the
// layout keeps one (the name already cleaned, the icon already checked).
func NewPhone(id, name, icon string, cards []Card) Screen {
	s := NewScreen()
	s.Set("id", id)
	s.Set("name", name)
	if icon != "" {
		s.Set("icon", icon)
	}
	s.Set("mode", ModeMobile)
	s.Set("parked", true)
	s.SetTiles(nil)
	s.Set("arrange", map[string]any{"mobile": map[string]any{"v": 1}})
	return WithCards(s, cards)
}

// PhoneEdit is the result of laying out a phone screen's cards.
type PhoneEdit struct {
	Screen  Screen
	Cards   []Card   // the agent's cards as written (the kept ones not among them)
	Clamped []string // "apps/x: 6×3 is outside its card's range; 4×3"
}

// ArrangePhone lays a phone screen out as cards say (the agent's cards in
// its order): a card already there keeps its size unless the line gives
// one, a new one starts at its tile's default size; each size held to its
// tile's range. The cards of tiles the conversation may not see (seen
// false) stay at their places in the order.
func ArrangePhone(s Screen, cards []Card, seen func(string) bool, info func(string) TileCard) PhoneEdit {
	cur := CardsOf(s, info)
	have := map[string]Card{}
	type keptCard struct {
		c   Card
		pos int
	}
	var kept []keptCard
	for i, c := range cur {
		have[c.Tile] = c
		if !seen(c.Tile) {
			kept = append(kept, keptCard{c, i})
		}
	}
	var out PhoneEdit
	var mine []Card
	for _, want := range cards {
		base, ok := have[want.Tile]
		if !ok {
			base = ClampCard(DefaultCard(info(want.Tile)), info(want.Tile))
		}
		ask := base
		if want.Span != 0 {
			ask.Span = want.Span
		}
		if want.Rows != 0 {
			ask.Rows = want.Rows
		}
		got := ClampCard(ask, info(want.Tile))
		got.Tile = want.Tile
		if (want.Span != 0 || want.Rows != 0) && (got.Span != ask.Span || got.Rows != ask.Rows) {
			out.Clamped = append(out.Clamped, fmt.Sprintf("%s: %s is outside what its card allows, so %s", want.Tile, SizeWords(ask), SizeWords(got)))
		}
		mine = append(mine, got)
	}
	out.Cards = mine
	all := append([]Card{}, mine...)
	for _, k := range kept {
		at := min(k.pos, len(all))
		all = append(all[:at], append([]Card{k.c}, all[at:]...)...)
	}
	out.Screen = WithCards(s, all)
	return out
}
