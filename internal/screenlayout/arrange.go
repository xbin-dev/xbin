package screenlayout

import (
	"encoding/json"
	"fmt"
	"slices"
)

// Edit is what a line does to one screen's tiles: the screen after it, and
// what xbind says of it.
type Edit struct {
	Screen         Screen
	Added, Removed []string // tiles the conversation sees, in the agent's order / the screen's
	Kept           int      // tiles on it the conversation may not see, kept as they were
	Clamped        []string // a size held to its bounds, in words
	Placed         bool     // the mode places the tiles (Document, Fixed width, Canvas)
}

// tooMany is the refusal of a screen past MaxTiles.
func tooMany(n int) error {
	return fmt.Errorf("the screen would hold %d tiles: a screen a line writes holds at most %d", n, MaxTiles)
}

// split is the screen's entries: the ones of tiles the conversation sees
// (by path) and the rest (kept as they are).
func split(ts []Tile, seen func(string) bool) (mine map[string]Tile, kept int) {
	mine = map[string]Tile{}
	other := map[string]bool{}
	for _, t := range ts {
		switch {
		case t.Path == "":
		case seen(t.Path):
			if _, dup := mine[t.Path]; !dup {
				mine[t.Path] = t
			}
		case !other[t.Path]:
			other[t.Path] = true
			kept++
		}
	}
	return mine, kept
}

// withTiles is the entries after a line that names want: an entry of a
// tile it names stays as it is (unfloated when pin), one of a tile the
// conversation sees but the line doesn't name goes, every other one stays;
// a tile new to the screen is put where the shell would open it.
func withTiles(s Screen, want []string, seen func(string) bool, pin bool) (tiles []Tile, added, removed []string) {
	cur := s.Tiles()
	named := map[string]bool{}
	for _, p := range want {
		named[p] = true
	}
	on := map[string]bool{}
	for _, t := range cur {
		switch {
		case t.Path == "" || !seen(t.Path):
			tiles = append(tiles, t)
		case on[t.Path]:
			// a second entry of a tile it names: the first one stands
		case named[t.Path]:
			on[t.Path] = true
			if pin && t.float() {
				raw := map[string]json.RawMessage{}
				for k, v := range t.Raw {
					if k != "float" {
						raw[k] = v
					}
				}
				t = Tile{Path: t.Path, Raw: raw}
			}
			tiles = append(tiles, t)
		default:
			if !slices.Contains(removed, t.Path) {
				removed = append(removed, t.Path)
			}
		}
	}
	placed := gridBoxes(s, tiles)
	for _, p := range want {
		if on[p] {
			continue
		}
		x, y := freeSpot(placed)
		placed = append(placed, box{x, y, defW, defH})
		tiles = append(tiles, newTile(p, x, y))
		added = append(added, p)
	}
	return tiles, added, removed
}

// ArrangeWeb lays a web screen out as n says, the tiles the conversation
// may not see (seen false) kept. A Tiled screen gets the tree n compiles
// to, those tiles beside it as they were among themselves; a Document,
// Fixed width or Canvas screen only which tiles are on it — one that stays
// keeps its place, a new one gets the place the shell gives a tile it
// opens (its mode then places it by its own rule), one not named goes.
func ArrangeWeb(s Screen, n Node, seen func(string) bool) (Edit, error) {
	want := n.Tiles()
	tiles, added, removed := withTiles(s, want, seen, s.Mode() == ModeTiled)
	_, kept := split(s.Tiles(), seen)
	if len(tiles) > MaxTiles {
		return Edit{}, tooMany(len(tiles))
	}
	out := s.Clone()
	out.SetTiles(tiles)
	e := Edit{Screen: out, Added: added, Removed: removed, Kept: kept}
	if s.Mode() != ModeTiled {
		e.Placed = true
		return e, nil
	}
	mine, clamped := Compile(n)
	others, _ := Prune(s.Tiling(), func(p string) bool { return !seen(p) })
	a := s.Arrange()
	a["tiling"] = mustRaw(Beside(mine, others))
	out.Set("arrange", a)
	if clamped {
		e.Clamped = append(e.Clamped, "a size is more than nine times its sibling's: drawn at the most a split allows (9 to 1)")
	}
	return e, nil
}

// NewWeb is a new web screen as the shell's "new screen" makes one ({id,
// name, tiles, mode?}; a Canvas has no mode), with n's tiles at the places
// the shell opens tiles at and, Tiled, n's tree.
func NewWeb(id, name, icon, mode string, n Node) (Edit, error) {
	s := NewScreen()
	s.Set("id", id)
	s.Set("name", name)
	if icon != "" {
		s.Set("icon", icon)
	}
	s.SetTiles(nil)
	if mode != ModeCanvas && mode != "" {
		s.Set("mode", mode)
	}
	return ArrangeWeb(s, n, func(string) bool { return true })
}

// SeenTiled is a Tiled screen's arrangement as the conversation may see
// it: the tree without the tiles it may not see (each one's space to what
// shared it), decompiled, and how many were left out.
func SeenTiled(s Screen, seen func(string) bool) (Node, int) {
	t, _ := Prune(s.Tiling(), seen)
	_, kept := split(s.Tiles(), seen)
	return Decompile(t), kept
}

// SeenCards is a phone screen's cards as the conversation may see them,
// and how many it may not.
func SeenCards(s Screen, seen func(string) bool, info func(string) TileCard) ([]Card, int) {
	var out []Card
	kept := 0
	for _, c := range CardsOf(s, info) {
		if seen(c.Tile) {
			out = append(out, c)
		} else {
			kept++
		}
	}
	return out, kept
}

// SeenOrder is the screen's tiles in reading order as the conversation may
// see them, and how many it may not.
func SeenOrder(s Screen, seen func(string) bool) ([]string, int) {
	var out []string
	for _, p := range ReadingOrder(s) {
		if seen(p) {
			out = append(out, p)
		}
	}
	_, kept := split(s.Tiles(), seen)
	return out, kept
}

// KeepOpened is a line's result with the tiles a stale save's screen (cur)
// has that neither the screen before the line nor the result has — a tile
// a shell opened there while the line was applied — added after the
// result's own: a card at its size (or its tile's default), a Tiled
// screen's tree fitted to them as the shell would.
func KeepOpened(after, cur, before Screen) Screen {
	known := map[string]bool{}
	for _, p := range append(after.Paths(), before.Paths()...) {
		known[p] = true
	}
	var extra []Tile
	for _, t := range cur.Tiles() {
		if t.Path != "" && !known[t.Path] {
			known[t.Path] = true
			extra = append(extra, t)
		}
	}
	if len(extra) == 0 {
		return after
	}
	if after.Phone() {
		none := func(string) TileCard { return TileCard{} }
		cards := CardsOf(after, none)
		for _, c := range CardsOf(cur, none) {
			if slices.ContainsFunc(extra, func(t Tile) bool { return t.Path == c.Tile }) {
				cards = append(cards, c)
			}
		}
		merged := after.Clone()
		merged.SetTiles(append(after.Tiles(), extra...))
		return WithCards(merged, cards)
	}
	out := after.Clone()
	out.SetTiles(append(after.Tiles(), extra...))
	if out.Mode() == ModeTiled {
		a := out.Arrange()
		a["tiling"] = mustRaw(out.Tiling())
		out.Set("arrange", a)
	}
	return out
}
