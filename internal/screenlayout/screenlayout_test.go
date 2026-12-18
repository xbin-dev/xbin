package screenlayout

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestParseWeb(t *testing.T) {
	for _, c := range []struct{ in, out, err string }{
		{in: `"apps/a"`, out: `"apps/a"`},
		{in: `{"tile":"apps/a","size":1}`, out: `"apps/a"`},
		{in: `["apps/a",{"tile":"apps/b","size":2.5}]`, out: `{"col":["apps/a",{"tile":"apps/b","size":2.5}]}`},
		{in: `{"row":[{"col":["a","b"],"size":2},"c"],"size":3}`, out: `{"row":[{"col":["a","b"],"size":2},"c"],"size":3}`},
		{in: `{"row":["a","a"]}`, err: "named twice"},
		{in: `{"row":["a",{"col":["b","a"]}]}`, err: "named twice"},
		{in: `"apps/a b"`, err: "not a tile's path"},
		{in: `"apps/a‮"`, err: "not a tile's path"},
		{in: `""`, err: "not a tile's path"},
		{in: `7`, err: "a part of a layout"},
		{in: `{"row":[]}`, err: "at least one part"},
		{in: `[]`, out: `[]`},
		{in: `{"row":["a"],"col":["b"]}`, err: "one of a tile"},
		{in: `{"tile":"a","row":["b"]}`, err: "one of a tile"},
		{in: `{"size":2}`, err: "one of a tile"},
		{in: `{"tile":"a","span":2}`, err: `"span" is not a part`},
		{in: `{"tile":"a","size":0}`, err: "above 0"},
		{in: `{"tile":"a","size":101}`, err: "at most 100"},
		{in: `{"tile":"a","size":"2"}`, err: "a size is a number"},
		{in: `"a" "b"`, err: "not one JSON value"},
		{in: `{"row":`, err: "not JSON"},
		{in: strings.Repeat(`{"row":[`, 17) + `"a"` + strings.Repeat(`]}`, 17), err: "at most 16 deep"},
		{in: `[` + strings.TrimSuffix(strings.Repeat(`"t",`, 1), ",") + `]`, out: `{"col":["t"]}`},
	} {
		n, err := ParseWeb(json.RawMessage(c.in))
		switch {
		case c.err != "":
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("%s: error %v, want %q", c.in, err, c.err)
			}
		case err != nil:
			t.Errorf("%s: %v", c.in, err)
		case string(mustRaw(n)) != c.out:
			t.Errorf("%s: %s, want %s", c.in, mustRaw(n), c.out)
		}
	}
	many := make([]string, 65)
	for i := range many {
		many[i] = fmt.Sprintf("%q", fmt.Sprintf("t/%d", i))
	}
	if _, err := ParseWeb(json.RawMessage("[" + strings.Join(many, ",") + "]")); err == nil || !strings.Contains(err.Error(), "at most 64") {
		t.Errorf("65 tiles: %v", err)
	}
}

func TestParsePhone(t *testing.T) {
	for _, c := range []struct{ in, out, err string }{
		{in: `["a",{"tile":"b","span":4,"rows":"auto"},{"tile":"c","rows":8}]`, out: `["a",{"rows":"auto","span":4,"tile":"b"},{"rows":8,"tile":"c"}]`},
		{in: `[]`, out: `[]`},
		{in: `"a"`, err: "its cards in order"},
		{in: `{"row":["a"]}`, err: "its cards in order"},
		{in: `["a","a"]`, err: "named twice"},
		{in: `[{"span":2}]`, err: "names its tile"},
		{in: `[{"tile":"a","span":13}]`, err: "1–12"},
		{in: `[{"tile":"a","span":1.5}]`, err: "1–12"},
		{in: `[{"tile":"a","rows":0}]`, err: `1–8 or "auto"`},
		{in: `[{"tile":"a","rows":"tall"}]`, err: `1–8 or "auto"`},
		{in: `[{"tile":"a","size":2}]`, err: `"size" is not a part of a card`},
		{in: `[7]`, err: "a card is"},
	} {
		cards, err := ParsePhone(json.RawMessage(c.in))
		switch {
		case c.err != "":
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("%s: error %v, want %q", c.in, err, c.err)
			}
		case err != nil:
			t.Errorf("%s: %v", c.in, err)
		case string(mustRaw(cards)) != c.out:
			t.Errorf("%s: %s, want %s", c.in, mustRaw(cards), c.out)
		}
	}
}

// A layout compiled and decompiled is the layout (sizes to two places).
func TestCompileDecompile(t *testing.T) {
	for _, c := range []struct{ in, out string }{
		{`"a"`, `"a"`},
		{`{"row":["a","b","c"]}`, `{"row":["a","b","c"]}`},
		{`{"row":["a",{"row":["b","c"]}]}`, `{"row":[{"tile":"a","size":2},"b","c"]}`}, // a row in a row is one row (b and c share half)
		{`{"col":[{"tile":"a","size":2},"b",{"row":["c","d"],"size":3}]}`, `{"col":[{"tile":"a","size":2},"b",{"row":["c","d"],"size":3}]}`},
		{`{"row":[{"tile":"a","size":40},"b"]}`, `{"row":[{"tile":"a","size":9},"b"]}`}, // held to 9 to 1
		{`{"row":["only"]}`, `"only"`},
	} {
		tree, _ := Compile(mustWeb(t, c.in))
		if got := string(mustRaw(Decompile(tree))); got != c.out {
			t.Errorf("%s: %s, want %s (tree %s)", c.in, got, c.out, mustRaw(tree))
		}
	}
	if _, clamped := Compile(mustWeb(t, `{"row":[{"tile":"a","size":40},"b"]}`)); !clamped {
		t.Error("a size past the bounds is said")
	}
	if _, clamped := Compile(mustWeb(t, `{"row":["a","b","c","d","e","f","g","h","i","j","k","l"]}`)); clamped {
		t.Error("twelve tiles of like size fit the bounds")
	}
}

func TestArrangeWebKeepsWhatItMayNotSee(t *testing.T) {
	s := mustScreen(t, `{"id":"s","name":"S","mode":"tiled","newer":{"x":1},"tiles":[
		{"path":"a","x":0,"y":0,"w":576,"h":384,"newer":true},{"path":"hid","x":576,"y":0,"w":576,"h":384},{"path":"old","x":0,"y":384,"w":576,"h":384}],
		"blocks":[{"id":"b1","kind":"heading","text":"T","x":0,"y":768,"w":1152,"h":96}],
		"arrange":{"tiling":{"split":"row","ratio":0.5,"a":{"leaf":"a"},"b":{"split":"col","ratio":0.5,"a":{"leaf":"hid"},"b":{"leaf":"old"}}}}}`)
	seen := func(p string) bool { return p != "hid" }
	e, err := ArrangeWeb(s, mustWeb(t, `{"col":["new","a"]}`), seen)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(e.Added, []string{"new"}) || !slices.Equal(e.Removed, []string{"old"}) || e.Kept != 1 || e.Placed {
		t.Fatalf("added %v removed %v kept %d placed %v", e.Added, e.Removed, e.Kept, e.Placed)
	}
	if got := string(mustRaw(e.Screen.Tiling())); got != `{"split":"row","ratio":0.6667,"a":{"split":"col","ratio":0.5,"a":{"leaf":"new"},"b":{"leaf":"a"}},"b":{"leaf":"hid"}}` {
		t.Errorf("tree %s", got)
	}
	if !slices.Equal(e.Screen.Paths(), []string{"a", "hid", "new"}) {
		t.Errorf("tiles %v", e.Screen.Paths())
	}
	// every field it doesn't change is as it was: the screen's, an entry's, the blocks
	if string(e.Screen.Get("newer")) != `{"x":1}` || string(e.Screen.Get("blocks")) != string(s.Get("blocks")) || !strings.Contains(string(e.Screen.Get("tiles")), `"newer":true`) {
		t.Errorf("fields lost: %s", mustRaw(e.Screen))
	}
	// the new tile is where the shell opens one: clear of the tiles and the heading
	for _, tl := range e.Screen.Tiles() {
		if tl.Path == "new" && (string(tl.Raw["x"]) != "0" || string(tl.Raw["y"]) != "384") { // (where "old" was)
			t.Errorf("new at %s,%s", tl.Raw["x"], tl.Raw["y"])
		}
	}
	// what the conversation reads of it: never the tile it may not see
	n, kept := SeenTiled(e.Screen, seen)
	if got := string(mustRaw(n)); got != `{"col":["new","a"]}` || kept != 1 {
		t.Errorf("seen %s kept %d", got, kept)
	}
}

func TestArrangeWebOtherModesOnlyTheTiles(t *testing.T) {
	s := mustScreen(t, `{"id":"d","name":"D","mode":"doc","tiles":[
		{"path":"a","x":0,"y":0,"w":576,"h":384,"doc":{"row":0,"col":0,"cols":1}},{"path":"hid","x":576,"y":0,"w":576,"h":384,"doc":{"row":1,"col":0,"cols":1}},
		{"path":"b","x":0,"y":384,"w":576,"h":384,"doc":{"row":2,"col":0,"cols":1}}]}`)
	seen := func(p string) bool { return p != "hid" }
	e, err := ArrangeWeb(s, mustWeb(t, `["b","c","a"]`), seen)
	if err != nil {
		t.Fatal(err)
	}
	if !e.Placed || !slices.Equal(e.Added, []string{"c"}) || len(e.Removed) != 0 || e.Kept != 1 {
		t.Fatalf("%+v", e)
	}
	// a tile that stays keeps its place (its doc row); the new one has none: the mode puts it last
	if got := ReadingOrder(e.Screen); !slices.Equal(got, []string{"a", "hid", "b", "c"}) {
		t.Errorf("order %v", got)
	}
	if strings.Contains(string(e.Screen.Get("tiles")), `"path":"c","doc"`) || e.Screen.Has("arrange") {
		t.Errorf("%s", mustRaw(e.Screen))
	}
	if order, kept := SeenOrder(e.Screen, seen); !slices.Equal(order, []string{"a", "b", "c"}) || kept != 1 {
		t.Errorf("seen %v %d", order, kept)
	}
}

func TestArrangeWebBound(t *testing.T) {
	var ts, names []string
	for i := 0; i < 60; i++ {
		ts = append(ts, fmt.Sprintf(`{"path":"h/%d","x":0,"y":0,"w":1,"h":1}`, i))
	}
	for i := 0; i < 5; i++ {
		names = append(names, fmt.Sprintf(`"n/%d"`, i))
	}
	s := mustScreen(t, `{"id":"x","mode":"tiled","tiles":[`+strings.Join(ts, ",")+`]}`)
	if _, err := ArrangeWeb(s, mustWeb(t, "["+strings.Join(names, ",")+"]"), func(p string) bool { return p[0] == 'n' }); err == nil || !strings.Contains(err.Error(), "65 tiles") {
		t.Errorf("past 64 with the kept ones: %v", err)
	}
}

func TestArrangePhone(t *testing.T) {
	info := func(p string) TileCard {
		if p == "small" {
			return TileCard{Card: &CardBox{2, 2}, Min: &CardBox{1, 1}, Max: &CardBox{4, 3}}
		}
		return TileCard{}
	}
	s := NewPhone("m", "M", "", []Card{{Tile: "a", Span: 3, Rows: 3}, {Tile: "hid", Span: 2, Rows: 2}, {Tile: "b", Span: 2, Rows: 1}})
	seen := func(p string) bool { return p != "hid" }
	e := ArrangePhone(s, []Card{{Tile: "small", Span: 8}, {Tile: "a"}}, seen, info)
	got, kept := SeenCards(e.Screen, seen, info)
	if string(mustRaw(got)) != `[{"rows":2,"span":4,"tile":"small"},{"rows":3,"span":3,"tile":"a"}]` || kept != 1 {
		t.Errorf("cards %s kept %d", mustRaw(got), kept)
	}
	if all := CardsOf(e.Screen, info); all[1].Tile != "hid" {
		t.Errorf("the card it may not see keeps its place: %v", all)
	}
	if len(e.Clamped) != 1 || !strings.Contains(e.Clamped[0], "small: 8×2 is outside what its card allows, so 4×2") {
		t.Errorf("clamped %v", e.Clamped)
	}
}

func TestLayoutAdd(t *testing.T) {
	l, _ := ParseLayout(json.RawMessage(`{"screens":[{"id":"w","name":"W","tiles":[]},{"id":"m","mode":"mobile","parked":true,"tiles":[]},7],"active":"w","later":{"k":1}}`))
	web, _ := NewWeb("n", "N", "", ModeCanvas, Node{})
	out, seeded := l.Add(web.Screen, func() Screen { t.Fatal("no Home"); return Screen{} })
	var ids []any
	var sc []json.RawMessage
	_ = json.Unmarshal(out.f["screens"], &sc)
	for _, r := range sc {
		id, _, _ := idOf(r)
		ids = append(ids, id)
	}
	if seeded || fmt.Sprint(ids) != "[w n m ]" || out.Active() != "w" || string(out.f["later"]) != `{"k":1}` {
		t.Errorf("ids %v active %s %s", ids, out.Active(), mustRaw(out))
	}
	// a phone screen into a layout of phone screens alone: Home first, and active
	l2, _ := ParseLayout(json.RawMessage(`{"screens":[{"id":"m","mode":"mobile","parked":true,"tiles":[]}],"active":"m"}`))
	out2, seeded := l2.Add(NewPhone("p", "P", "", nil), func() Screen { return HomeScreen("h", nil, nil) })
	if !seeded || out2.Active() != "h" || out2.Screens()[0].ID() != "h" {
		t.Errorf("%s", mustRaw(out2))
	}
}

func TestEqualAndSameTiles(t *testing.T) {
	if !Equal(json.RawMessage(`{"a":1,"b":[1,{"c":2}]}`), json.RawMessage(` {"b":[1.0,{"c":2}],"a":1}`)) || Equal(json.RawMessage(`{"a":1}`), json.RawMessage(`{"a":2}`)) {
		t.Error("equal as JSON values")
	}
	a := mustScreen(t, `{"id":"s","mode":"tiled","tiles":[{"path":"x","x":0},{"path":"y"}]}`)
	b := mustScreen(t, `{"id":"s","mode":"tiled","name":"moved","tiles":[{"path":"x","x":500},{"path":"y","w":2}]}`)
	c := mustScreen(t, `{"id":"s","mode":"doc","tiles":[{"path":"x"},{"path":"y"}]}`)
	d := mustScreen(t, `{"id":"s","mode":"tiled","tiles":[{"path":"y"},{"path":"x"}]}`)
	if !SameTiles(a, b) || SameTiles(a, c) || SameTiles(a, d) {
		t.Error("same mode and tiles in order")
	}
}

func TestCleanName(t *testing.T) {
	for in, want := range map[string]string{" Sales ": "Sales", "Ops 🚦": "Ops 🚦", "": "!empty", "a‮b": "!direction", "say “x”": "!quotation", "a\nb": "!control", strings.Repeat("x", 81): "!80"} {
		got, err := CleanName(in)
		if strings.HasPrefix(want, "!") {
			if err == nil || !strings.Contains(err.Error(), want[1:]) {
				t.Errorf("%q: %v", in, err)
			}
		} else if err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	if ShownName("a‮“b”") != "ab" || ShownName("  ") != "(no name)" {
		t.Error("shown name")
	}
}

func TestOutline(t *testing.T) {
	got := OutlineWeb(mustWeb(t, `{"row":[{"tile":"a","size":2},{"col":["b","c"]}]}`))
	want := "Side by side:\n  a (size 2)\n  One above the other:\n    b\n    c"
	if got != want {
		t.Errorf("%q", got)
	}
	if WithKept("a", 2) != "a\nand 2 more tiles your agent can't see, kept as they are" {
		t.Error(WithKept("a", 2))
	}
	if OutlineCards([]Card{{Tile: "a", Span: 4, Rows: RowsAuto}, {Tile: "b", Span: 2, Rows: 3}}) != "1. a (4 wide, height by its content)\n2. b (2×3)" {
		t.Error("cards")
	}
}
