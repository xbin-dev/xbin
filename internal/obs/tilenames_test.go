package obs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/registry"
)

func writeTiles(t *testing.T, root string, dirs map[string]string) {
	t.Helper()
	for rel, manifest := range dirs {
		d := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if manifest != "" {
			if err := os.WriteFile(filepath.Join(d, "xbin.json"), []byte(manifest), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// A frame's prefs bucket was data/prefs/<CompKey(user)>/<CompKey(component)>.json,
// and a frame token is minted for a sub-path of a tile too (an xbin.window
// sub-path is the usual one). A tile's page opening a window at a sub-path
// whose CompKey is another tile's (the pair from TestCollidingPairsCollide,
// internal/registry, found by a throwaway 16-thread search) must neither
// read nor rewrite the viewer's prefs of that tile. A sub-path's bucket is
// now <DirKey(tile, sub-path)>.json: its own, whatever it is called, with
// nothing written to the tile-names table.
func TestPrefsOfCollidingSubPath(t *testing.T) {
	const victim, window = "apps/customer-support-desk", "apps/customer-support-desk-notes/nbab02it0"
	o := testPlane(t)
	writeTiles(t, o.Root, map[string]string{victim: `{}`, "apps/customer-support-desk-notes": `{}`,
		window: "", "apps/customer-support-desk-notes/editor": ""})
	reg, err := registry.Open(o.Root) // the victim's name is claimed
	if err != nil {
		t.Fatal(err)
	}
	o.PrefsKey = reg.PrefsKey
	table := filepath.Join(o.Root, "data", "tile-names.json")
	before, _ := os.ReadFile(table)
	bobOnVictim := auth.Principal{UserID: "bob", Component: victim, Via: "frame"}
	if c := prefsReq(t, o, bobOnVictim, "PUT", "draft", `"bob's draft for the victim"`, ""); c != 200 {
		t.Fatalf("seed: %d", c)
	}
	bobInWindow := auth.Principal{UserID: "bob", Component: window, Via: "frame"}
	m, _ := o.prefsRead(bobInWindow)
	if v := string(m["draft"]); strings.Contains(v, "victim") {
		t.Fatalf("a frame of %s read bob's prefs of %s: %s", window, victim, v)
	}
	if c := prefsReq(t, o, bobInWindow, "PUT", "draft", `"the window's"`, ""); c != 200 {
		t.Fatalf("a write from the sub-path: %d", c)
	}
	if got, _ := o.prefsRead(bobOnVictim); string(got["draft"]) != `"bob's draft for the victim"` {
		t.Fatalf("a frame of %s rewrote bob's prefs of %s: %s", window, victim, got["draft"])
	}
	if got, _ := o.prefsRead(bobInWindow); string(got["draft"]) != `"the window's"` {
		t.Fatalf("the window's own: %s", got["draft"])
	}
	other := auth.Principal{UserID: "bob", Component: "apps/customer-support-desk-notes/editor", Via: "frame"}
	if c := prefsReq(t, o, other, "PUT", "draft", `1`, ""); c != 200 {
		t.Fatalf("an ordinary sub-path's write: %d", c)
	}
	if after, _ := os.ReadFile(table); string(after) != string(before) {
		t.Fatal("a prefs write wrote the tile-names table")
	}
	// a path in no tile yet (a tile waiting for its scan) keeps the bucket it
	// will have; one ground to a held name keeps none
	if c := prefsReq(t, o, auth.Principal{UserID: "bob", Component: "apps/just-written", Via: "frame"}, "PUT", "k", `1`, ""); c != 200 {
		t.Fatalf("a tile waiting for its scan: %d", c)
	}
	sib := auth.Principal{UserID: "bob", Component: "apps/customer-support-depad2s1fu", Via: "frame"}
	if c := prefsReq(t, o, sib, "PUT", "k", `1`, ""); c != 409 {
		t.Fatalf("an unregistered path ground to the victim's name: %d", c)
	}
	if m, err := o.prefsRead(sib); err != nil || len(m) != 0 {
		t.Fatalf("its read: %v %v", m, err)
	}
}

// Review F2 (proofs/sec-keys-review-probes, failed on 16870e9f): two tiles
// already sharing a storage name at the first boot are both refused, and a
// prefs write from a frame of one of them never breaks the tie.
func TestReviewPrefsWriteBreaksFirstBootTie(t *testing.T) {
	const victim, attack, nested = "apps/customer-support-desk", "apps/customer-support-desk-notes", "apps/customer-support-desk-notes/nbab02it0"
	o := testPlane(t)
	writeTiles(t, o.Root, map[string]string{victim: `{"runtime":"go"}`, attack: `{"runtime":"go"}`, nested: `{"runtime":"go"}`})
	reg, err := registry.Open(o.Root)
	if err != nil {
		t.Fatal(err)
	}
	o.PrefsKey = reg.PrefsKey
	if _, ok := reg.Component(nested); ok {
		t.Fatal("premise")
	}
	frame := auth.Principal{UserID: "mallory", Component: nested, Via: "frame"}
	code := prefsReq(t, o, frame, "PUT", "k", `1`, "")
	if err := reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	_, nIn := reg.Component(nested)
	_, vIn := reg.Component(victim)
	if nIn || code != 409 {
		t.Errorf("PUT /prefs from a frame of the contested directory answered %d: %s registered=%v, %s registered=%v", code, nested, nIn, victim, vIn)
	}
}
