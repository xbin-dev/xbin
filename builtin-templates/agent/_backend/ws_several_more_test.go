package main

// covers ws_several.go — D441: what the brief's rows and the report say of
// each tile of a tile agent on several.

import "testing"

// Why a tile is needed goes to xbind as a line that hides nothing: xbind
// takes no other, and the model isn't asked to write it again for that.
func TestWsWhyIsALineThatHidesNothing(t *testing.T) {
	find := func(p string) (string, error) { return p, nil }
	_, tiles, err := wsBriefTiles("", []wsNeed{{Tile: "apps/a", Why: "it\u200b reads\n\u202ethe\tAPI\u2028 now\x00"}, {Tile: "apps/b", Why: "für „0042“ 注文 🙂"}}, find)
	if err != nil || tiles[0].Why != "it reads the API now" || tiles[1].Why != "für „0042“ 注文 🙂" {
		t.Fatalf("%q %v", tiles, err)
	}
	if _, _, err := wsBriefTiles("", []wsNeed{{Tile: "apps/a", Why: "x"}, {Tile: "apps/b", Why: "\u200b \u202e"}}, find); err == nil {
		t.Fatal("a reason of hidden characters alone is taken")
	}
}
