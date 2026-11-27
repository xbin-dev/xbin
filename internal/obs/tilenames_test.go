package obs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/registry"
)

// A frame's prefs bucket is data/prefs/<CompKey(user)>/<CompKey(component)>.json,
// and a frame token is minted for any path shaped like a tile's (an
// xbin.window sub-path is the usual one). A tile's page opening a window at
// a sub-path whose CompKey is another tile's (the pair from
// TestCollidingPairsCollide, internal/registry, found by a throwaway
// 16-thread search) reads and rewrites the viewer's prefs of that tile.
func TestPrefsOfCollidingSubPath(t *testing.T) {
	const victim, window = "apps/customer-support-desk", "apps/customer-support-desk-notes/nbab02it0"
	o := testPlane(t)
	p := filepath.Join(o.Root, filepath.FromSlash(victim), "xbin.json")
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	reg, err := registry.Open(o.Root) // the victim's name is claimed
	if err != nil {
		t.Fatal(err)
	}
	o.Names = reg
	bobOnVictim := auth.Principal{UserID: "bob", Component: victim, Via: "frame"}
	if c := prefsReq(t, o, bobOnVictim, "PUT", "draft", `"bob's draft for the victim"`, ""); c != 200 {
		t.Fatalf("seed: %d", c)
	}
	bobInWindow := auth.Principal{UserID: "bob", Component: window, Via: "frame"}
	m, _ := o.prefsRead(bobInWindow)
	if v := string(m["draft"]); strings.Contains(v, "victim") {
		t.Fatalf("a frame of %s read bob's prefs of %s: %s", window, victim, v)
	}
	if c := prefsReq(t, o, bobInWindow, "PUT", "draft", `"planted"`, ""); c != 409 {
		t.Fatalf("a write from the colliding sub-path: %d", c)
	}
	if got, _ := o.prefsRead(bobOnVictim); strings.Contains(string(got["draft"]), "planted") {
		t.Fatalf("a frame of %s rewrote bob's prefs of %s", window, victim)
	}
	// any other sub-path keeps its own bucket, and claims its name
	other := auth.Principal{UserID: "bob", Component: "apps/customer-support-desk-notes/editor", Via: "frame"}
	if c := prefsReq(t, o, other, "PUT", "draft", `1`, ""); c != 200 {
		t.Fatalf("an ordinary sub-path's write: %d", c)
	}
	if _, elsewhere := reg.NameHolder(other.Component); elsewhere {
		t.Fatal("claimed for another path")
	}
}
