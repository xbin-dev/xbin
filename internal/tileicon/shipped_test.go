package tileicon

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The tiles the product ships: every one has an icon of its own (D369) —
// the builtin tiles, the templates but the starter, the scaffold's tiles
// and apps, the examples — and the starter template has none, on purpose:
// a tile made from it has no icon until its building agent has one drawn,
// and the shell shows the fallback meanwhile.

var shippedTrees = []string{"builtin-tiles", "builtin-templates", "workspace-template/tiles", "workspace-template/apps", "examples"}

// starter is the template a new tile is made from (D369: no icon).
const starter = "builtin-templates/starter"

func shippedTiles(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, tree := range shippedTrees {
		ents, err := os.ReadDir(filepath.Join("..", "..", tree))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range ents {
			rel := tree + "/" + e.Name()
			if !e.IsDir() || rel == starter {
				continue
			}
			if _, err := os.Stat(filepath.Join("..", "..", rel, "xbin.json")); err != nil {
				t.Fatalf("%s: a shipped directory that isn't a tile (%v): say whether it has an icon here", rel, err)
			}
			out = append(out, rel)
		}
	}
	return out
}

// TestShippedTilesHaveIcons: every shipped tile but the starter has an
// icon.svg that draws and that the design profile has no finding on — its
// rules, its render checks, and distinct against every other shipped
// icon.
func TestShippedTilesHaveIcons(t *testing.T) {
	tiles := shippedTiles(t)
	if len(tiles) < 23 {
		t.Fatalf("%d shipped tiles: %v", len(tiles), tiles)
	}
	looks := map[string]*Look{}
	tags := map[string]string{}
	for _, rel := range tiles {
		data, err := os.ReadFile(filepath.Join("..", "..", rel, SVGName))
		if err != nil {
			t.Errorf("%s has no icon.svg: every shipped tile has one (docs/tile-icons.md)", rel)
			continue
		}
		icon, st := designSvc().Make(Key{Tile: rel}, mem(map[string][]byte{SVGName: data}), Day)
		if icon == nil {
			t.Errorf("%s: its icon doesn't draw: %s", rel, st.Problem)
			continue
		}
		if fs := DesignFindings(st, icon); len(fs) != 0 {
			t.Errorf("%s: %v", rel, fs)
			continue
		}
		looks[rel], tags[rel] = icon.Look, st.Tag
	}
	for rel, l := range looks {
		var others []Neighbour
		for o, ol := range looks {
			if o != rel && tags[o] != tags[rel] {
				others = append(others, Neighbour{Tile: o, Look: ol})
			}
		}
		slices.SortFunc(others, func(a, b Neighbour) int { return strings.Compare(a.Tile, b.Tile) })
		if _, f := Distinct(l, others); f != nil {
			t.Errorf("%s: %v", rel, *f)
		}
	}
}

// TestStarterHasNoIcon: the starter template ships no icon, so a tile made
// from it is told to have one drawn (its AGENTS.md, xbind's session start).
func TestStarterHasNoIcon(t *testing.T) {
	for _, name := range []string{SVGName, PNGName} {
		if _, err := os.Lstat(filepath.Join("..", "..", starter, name)); err == nil {
			t.Fatalf("%s/%s: the starter template has no icon, on purpose (D369)", starter, name)
		}
	}
}
