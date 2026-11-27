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

// A frame's prefs bucket is data/prefs/<CompKey(user)>/<CompKey(component)>.json,
// and a frame token is minted for a sub-path of a tile too (an xbin.window
// sub-path is the usual one). A tile's page opening a window at a sub-path
// whose CompKey is another tile's (the pair from TestCollidingPairsCollide,
// internal/registry, found by a throwaway 16-thread search) must neither
// read nor rewrite the viewer's prefs of that tile; an ordinary sub-path
// keeps a bucket of its own, recording its owner in a sidecar — never in
// the tile-names table (review F3).
func TestPrefsOfCollidingSubPath(t *testing.T) {
	const victim, window = "apps/customer-support-desk", "apps/customer-support-desk-notes/nbab02it0"
	o := testPlane(t)
	writeTiles(t, o.Root, map[string]string{victim: `{}`, "apps/customer-support-desk-notes": `{}`,
		window: "", "apps/customer-support-desk-notes/editor": ""})
	reg, err := registry.Open(o.Root) // the victim's name is claimed
	if err != nil {
		t.Fatal(err)
	}
	o.Names = reg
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
	if c := prefsReq(t, o, bobInWindow, "PUT", "draft", `"planted"`, ""); c != 409 {
		t.Fatalf("a write from the colliding sub-path: %d", c)
	}
	if got, _ := o.prefsRead(bobOnVictim); strings.Contains(string(got["draft"]), "planted") {
		t.Fatalf("a frame of %s rewrote bob's prefs of %s", window, victim)
	}
	// an ordinary sub-path keeps its own bucket; its owner is the bucket's
	// sidecar, and the table is never written for it
	other := auth.Principal{UserID: "bob", Component: "apps/customer-support-desk-notes/editor", Via: "frame"}
	if c := prefsReq(t, o, other, "PUT", "draft", `1`, ""); c != 200 {
		t.Fatalf("an ordinary sub-path's write: %d", c)
	}
	if after, _ := os.ReadFile(table); string(after) != string(before) {
		t.Fatal("a prefs write wrote the tile-names table")
	}
	// a frame of a path that is no directory of a tile, or in no tile, keeps nothing
	for _, comp := range []string{"apps/customer-support-desk-notes/nosuchdir", "apps/nowhere/x", "apps/customer-support-desk-notes/" + strings.Repeat("a", 1100)} {
		if c := prefsReq(t, o, auth.Principal{UserID: "bob", Component: comp, Via: "frame"}, "PUT", "k", `1`, ""); c != 409 {
			t.Fatalf("a write for %.60s: %d", comp, c)
		}
	}
}

// A bucket from before owner records is adopted by its first user; another
// path with the same name finds it recorded as the first's.
func TestPrefsBucketOwnerRecord(t *testing.T) {
	o := testPlane(t)
	o.Names = passNames{}
	const a, b = "apps/customer-support-desk", "apps/customer-support-desk-notes/nbab02it0" // one CompKey
	pa := auth.Principal{UserID: "bob", Component: a, Via: "frame"}
	if c := prefsReq(t, o, pa, "PUT", "k", `"a's"`, ""); c != 200 {
		t.Fatal(c)
	}
	pb := auth.Principal{UserID: "bob", Component: b, Via: "frame"}
	if m, _ := o.prefsRead(pb); len(m) != 0 {
		t.Fatalf("another path read a recorded bucket: %v", m)
	}
	if c := prefsReq(t, o, pb, "PUT", "k", `"b's"`, ""); c != 409 {
		t.Fatalf("another path wrote a recorded bucket: %d", c)
	}
	// legacy: remove the record, as before the upgrade
	path, _, _ := o.prefsBucket(pa)
	if err := os.Remove(strings.TrimSuffix(path, ".json") + ".owner"); err != nil {
		t.Fatal(err)
	}
	if m, _ := o.prefsRead(pb); string(m["k"]) != `"a's"` { // the first user adopts it…
		t.Fatalf("the legacy bucket: %v", m)
	}
	if m, _ := o.prefsRead(pa); len(m) != 0 { // …and it is that user's from then on
		t.Fatalf("after adoption the other path still reads it: %v", m)
	}
}

type passNames struct{}

func (passNames) UsePathName(string) error { return nil }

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
	o.Names = reg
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
