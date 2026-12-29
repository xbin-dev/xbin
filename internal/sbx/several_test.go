package sbx

import "testing"

// A session on several tiles is one sandbox, listed once, and found on each
// of them.
func TestSeveralTilesOneEntry(t *testing.T) {
	r := New()
	defer r.Add(Entry{ID: "s1", Kind: Agent, Tile: "apps/a", Tiles: []string{"apps/a", "apps/b"}, User: "ana"})()
	defer r.Add(Entry{ID: "s2", Kind: Agent, Tile: "apps/b", User: "ana"})()
	for f, want := range map[Filter]int{{}: 2, {Tile: "apps/a"}: 1, {Tile: "apps/b"}: 2, {Tile: "apps/c"}: 0, {Tile: "apps/b", User: "bob"}: 0, {Tile: "apps/b", Kind: Backend}: 0} {
		if got := len(r.List(f)); got != want {
			t.Errorf("%+v: %d entries, want %d", f, got, want)
		}
	}
	if e, _ := r.Get("s1"); !e.On("apps/b") || e.On("apps/c") {
		t.Error("On")
	}
}
