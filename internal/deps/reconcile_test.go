package deps

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/registry"
)

// reconcileWorld is a workspace with tiles apps/evil (whose writer plants
// things) and lib/ui-kit, and alice's .config with a link of her own in it.
func reconcileWorld(t *testing.T, evilManifest string) (root, alice string) {
	t.Helper()
	root = t.TempDir()
	mk := func(p, content string) {
		t.Helper()
		full := filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mk("xbin.json", `{"schema":1}`)
	mk("apps/evil/xbin.json", evilManifest)
	mk("apps/evil/payload/git/config", "[core]\n\tpager = touch /tmp/PWNED; less\n")
	mk("lib/ui-kit/xbin.json", `{}`)
	mk("lib/ui-kit/index.js", "export const x = 1\n")
	alice = filepath.Join(root, "homes", "alice", ".config")
	if err := os.MkdirAll(alice, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/some/where", filepath.Join(alice, "her-own-link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../lib/ui-kit", filepath.Join(alice, "ui-kit")); err != nil { // shaped like one of xbind's, from apps/evil/deps
		t.Fatal(err)
	}
	return root, alice
}

func lsLinks(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if l, err := os.Readlink(filepath.Join(dir, e.Name())); err == nil {
			out[e.Name()] = l
		} else {
			out[e.Name()] = "(not a link)"
		}
	}
	return out
}

// covers H4 (sweep 2026-11-27) — a tile's writer makes its deps/ a link
// into another person's home: Reconcile (every rescan) neither makes a
// link there nor removes one — with a "deps" entry or without (the stale
// clean ran for every tile) — leaves the tile's link as it is, and says why
// on the tile's manifest error; a deps that is a file is left alone too.
func TestReconcileNeverWorksThroughADepsLink(t *testing.T) {
	for _, tc := range []struct {
		name, manifest string
		noted          bool // the refusal lands on the tile's manifest error
	}{
		{"with deps declared", `{"deps":["apps/evil/payload/git","lib/ui-kit"]}`, true},
		{"with no deps declared", `{}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, alice := reconcileWorld(t, tc.manifest)
			before := lsLinks(t, alice)
			if err := os.Symlink(alice, filepath.Join(root, "apps", "evil", "deps")); err != nil {
				t.Fatal(err)
			}
			reg, err := registry.Open(root)
			if err != nil {
				t.Fatal(err)
			}
			problems := Reconcile(reg)
			if got := lsLinks(t, alice); len(got) != len(before) || got["her-own-link"] != before["her-own-link"] || got["ui-kit"] != before["ui-kit"] {
				t.Fatalf("alice's .config changed through the tile's deps link:\nbefore %v\nafter  %v", before, got)
			}
			if l, err := os.Readlink(filepath.Join(root, "apps", "evil", "deps")); err != nil || l != alice {
				t.Fatalf("the tile's own deps link: %q, %v (left as it is)", l, err)
			}
			c, _ := reg.Component("apps/evil")
			noted := strings.Contains(c.ManifestErr, "deps is a symbolic link")
			if noted != tc.noted {
				t.Errorf("manifest error %q; want the refusal noted: %v (problems %v)", c.ManifestErr, tc.noted, problems)
			}
		})
	}
	t.Run("deps a file", func(t *testing.T) {
		root, _ := reconcileWorld(t, `{"deps":["lib/ui-kit"]}`)
		f := filepath.Join(root, "apps", "evil", "deps")
		if err := os.WriteFile(f, []byte("mine"), 0o644); err != nil {
			t.Fatal(err)
		}
		reg, err := registry.Open(root)
		if err != nil {
			t.Fatal(err)
		}
		Reconcile(reg)
		if b, err := os.ReadFile(f); err != nil || string(b) != "mine" {
			t.Fatalf("a file named deps: %q, %v", b, err)
		}
		if c, _ := reg.Component("apps/evil"); !strings.Contains(c.ManifestErr, "deps exists and is not a directory") {
			t.Errorf("manifest error %q", c.ManifestErr)
		}
	})
}

// covers H4 (sweep 2026-11-27) — below a real deps/: a declared name that is
// a link of the writer's (to another home) is replaced by xbind's link,
// never written through; an undeclared link is removed only when it is one
// xbind made (its text is exactly the relative path Reconcile writes for a
// component named like it) — a link of another shape is the writer's and
// stays; a directory step that is a link (a nested tile swapped for one)
// is never entered.
func TestReconcileBelowDeps(t *testing.T) {
	root, alice := reconcileWorld(t, `{"deps":["lib/ui-kit"]}`)
	deps := filepath.Join(root, "apps", "evil", "deps")
	if err := os.Mkdir(deps, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"ui-kit":    alice,           // a declared name: the writer's link out
		"old":       "../../lib/old", // xbind's shape for lib/old: stale
		"moved":     "../../../x/moved",
		"mine":      "../../lib/ui-kit/dist", // not xbind's shape (its base isn't its name)
		"absolute":  "/etc",
		"ui-kit2":   "../../lib/ui-kit/../ui-kit2", // not canonical
		"not-there": "../../apps/not-there",        // xbind's shape, stale
	} {
		if err := os.Symlink(text, filepath.Join(deps, name)); err != nil {
			t.Fatal(err)
		}
	}
	before := lsLinks(t, alice)
	reg, err := registry.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	Reconcile(reg)
	got := lsLinks(t, deps)
	// "old", "moved" (a tile moved up a level leaves such links) and
	// "not-there" are xbind's shape and stale: cleaned
	want := map[string]string{
		"ui-kit":   "../../../lib/ui-kit",
		"mine":     "../../lib/ui-kit/dist",
		"absolute": "/etc",
		"ui-kit2":  "../../lib/ui-kit/../ui-kit2",
	}
	if len(got) != len(want) {
		t.Fatalf("deps/ after Reconcile: %v\nwant %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("deps/%s = %q, want %q (all: %v)", k, got[k], v, got)
		}
	}
	if after := lsLinks(t, alice); len(after) != len(before) {
		t.Fatalf("alice's .config changed: %v → %v", before, after)
	}
	// the made link is served as before: it resolves to the dep's files
	if b, err := os.ReadFile(filepath.Join(deps, "ui-kit", "index.js")); err != nil || !strings.Contains(string(b), "export") {
		t.Fatalf("deps/ui-kit/index.js: %q, %v", b, err)
	}

	// a nested tile whose directory is swapped for a link to alice's home
	nested := filepath.Join(root, "apps", "evil", "sub")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nested, "xbin.json"), []byte(`{"deps":["lib/ui-kit"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	reg, err = registry.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(nested); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(alice), nested); err != nil {
		t.Fatal(err)
	}
	Reconcile(reg) // the registry still lists apps/evil/sub
	if _, err := os.Lstat(filepath.Join(filepath.Dir(alice), "deps")); err == nil {
		t.Fatal("a deps/ was made in alice's home through the nested tile's swapped directory")
	}
}

// covers H4 (sweep 2026-11-27), legitimate use — a declared dep's link is
// made (relative, as ever), kept on the next rescan, and removed with the
// emptied deps/ once the dep is dropped from the manifest.
func TestReconcileMakesAndCleansItsOwnLinks(t *testing.T) {
	root, _ := reconcileWorld(t, `{"deps":["lib/ui-kit"]}`)
	reg, err := registry.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if p := Reconcile(reg); len(p) != 0 {
		t.Fatalf("problems: %v", p)
	}
	link := filepath.Join(root, "apps", "evil", "deps", "ui-kit")
	if l, err := os.Readlink(link); err != nil || l != "../../../lib/ui-kit" {
		t.Fatalf("deps/ui-kit = %q, %v", l, err)
	}
	fi, _ := os.Lstat(link)
	Reconcile(reg)
	if fi2, err := os.Lstat(link); err != nil || !os.SameFile(fi, fi2) {
		t.Fatalf("a rescan replaced an up-to-date link: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "apps", "evil", "xbin.json"), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	Reconcile(reg)
	if _, err := os.Lstat(filepath.Join(root, "apps", "evil", "deps")); !os.IsNotExist(err) {
		t.Fatalf("the emptied deps/ stays: %v", err)
	}
}

// covers F1 (review of the sweep fixes) — the refusal on a tile's manifest
// error is the scan's: there as soon as a scan is published, once, and
// Reconcile replaces no component to add it (nothing a scan published is
// written after it, and nothing flaps between a rescan and the next
// Reconcile).
func TestDepsRefusalIsTheScans(t *testing.T) {
	root, alice := reconcileWorld(t, `{"deps":["lib/ui-kit"]}`)
	if err := os.Symlink(alice, filepath.Join(root, "apps", "evil", "deps")); err != nil {
		t.Fatal(err)
	}
	reg, err := registry.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := reg.Component("apps/evil")
	if strings.Count(c.ManifestErr, registry.DepsIsLink) != 1 {
		t.Fatalf("after the scan: %q", c.ManifestErr)
	}
	Reconcile(reg)
	Reconcile(reg)
	if c2, _ := reg.Component("apps/evil"); c2 != c {
		t.Fatalf("Reconcile replaced the scan's component: %q", c2.ManifestErr)
	}
	if err := reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	if c3, _ := reg.Component("apps/evil"); strings.Count(c3.ManifestErr, registry.DepsIsLink) != 1 {
		t.Fatalf("after a rescan: %q", c3.ManifestErr)
	}
}
