package registry

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// What the admin console sorts by (D323) comes from the lookups the scan
// makes anyway: the directory's birth time (where the filesystem keeps one),
// the latest modification time of xbin.json and index.html — and, between
// scans, the saves the watcher reported. Reading it touches no file: a
// change on disk shows only at the next scan (or save), and the scan opens
// no directory more than before (TestRescanOpensOnlyWhatMayBeATile).
func TestTileTimes(t *testing.T) {
	root := t.TempDir()
	before := time.Now().Add(-time.Second)
	write := func(rel, body string, mod time.Time) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, mod, mod); err != nil {
			t.Fatal(err)
		}
	}
	t1 := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 5, 2, 11, 0, 0, 0, time.UTC)
	write("apps/a/xbin.json", `{"runtime":"go"}`, t1)
	write("apps/b/index.html", `<p>b</p>`, t2)
	write("apps/c/xbin.json", `{}`, t1)
	write("apps/c/index.html", `<p>c</p>`, t2) // the newer of the two
	reg, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	after := time.Now().Add(time.Second)
	comp := func(p string) *Component {
		c, ok := reg.Component(p)
		if !ok {
			t.Fatalf("no component %s", p)
		}
		return c
	}
	for p, want := range map[string]time.Time{"apps/a": t1, "apps/b": t2, "apps/c": t2} {
		c := comp(p)
		if !c.Modified.Equal(want) {
			t.Errorf("%s: modified %v, want %v", p, c.Modified, want)
		}
		if !reg.LastChanged(c).Equal(want) {
			t.Errorf("%s: last changed %v, want %v", p, reg.LastChanged(c), want)
		}
		// a birth time where the filesystem keeps one: the directory's, made just now
		if !c.Born.IsZero() && (c.Born.Before(before) || c.Born.After(after)) {
			t.Errorf("%s: born %v, not within the test's run (%v … %v)", p, c.Born, before, after)
		}
	}
	if comp("apps/a").Born.IsZero() {
		t.Logf("this filesystem keeps no birth time: createdAt is left out here")
	}
	// read from memory: a change on disk shows at the next scan, not before
	t3 := time.Date(2026, 7, 3, 12, 0, 0, 0, time.UTC)
	if err := os.Chtimes(filepath.Join(root, "apps/a/xbin.json"), t3, t3); err != nil {
		t.Fatal(err)
	}
	if got := reg.LastChanged(comp("apps/a")); !got.Equal(t1) {
		t.Fatalf("LastChanged read the disk: %v", got)
	}
	// a save the watcher saw counts when it is the newest
	saved := time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)
	reg.NoteSaved([]string{"apps/a", "apps/b"}, saved)
	reg.NoteSaved([]string{"apps/a"}, saved.Add(-time.Hour)) // an older batch never moves it back
	if got := reg.LastChanged(comp("apps/a")); !got.Equal(saved) {
		t.Fatalf("after a save: %v, want %v", got, saved)
	}
	if got := reg.LastChanged(comp("apps/b")); !got.Equal(saved) {
		t.Fatalf("apps/b after a save: %v", got)
	}
	if err := reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	if got := reg.LastChanged(comp("apps/a")); !got.Equal(t3) {
		t.Fatalf("after the rescan the manifest's newer time wins: %v, want %v", got, t3)
	}
	if got := reg.LastChanged(comp("apps/b")); !got.Equal(saved) {
		t.Fatalf("apps/b keeps the save, newer than its index.html: %v", got)
	}
	// saves for tiles that are gone are dropped once they outnumber the tiles
	gone := make([]string, 200)
	for i := range gone {
		gone[i] = filepath.Join("gone", string(rune('a'+i%26)), time.Duration(i).String())
	}
	reg.NoteSaved(gone, saved)
	reg.saved.mu.Lock()
	n := len(reg.saved.at)
	reg.saved.mu.Unlock()
	if n > 3 {
		t.Fatalf("the table keeps %d entries for 3 tiles", n)
	}
	if got := reg.LastChanged(comp("apps/b")); !got.Equal(saved) {
		t.Fatalf("a live tile's save was pruned: %v", got)
	}
	// no time known: zero, and nothing for a zero batch
	reg.NoteSaved([]string{"apps/a"}, time.Time{})
	if got := reg.LastChanged(&Component{Path: "apps/none"}); !got.IsZero() {
		t.Fatalf("an unknown tile: %v", got)
	}
}
