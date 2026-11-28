package registry

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/util"
)

// The colliding pairs these tests use. util.CompKey keeps the first 24
// characters of a path ("/" → "~") and 32 bits of its SHA-256, so a path
// sharing a victim's first 24 characters can be ground to the victim's key
// with ~2^32 hashes. Found with a throwaway 16-thread search (seconds on a
// workstation): suffixes over [a-z0-9] appended to the prefix until
// sha256(path)[:4] matched sha256(victim)[:4].
const (
	victimTile  = "apps/customer-support-desk"                 // CompKey apps~customer-support-de-670d04e2
	attackTile  = "apps/customer-support-desk-notes"           // the attacker's own tile: same first 24 characters
	grindNested = "apps/customer-support-desk-notes/nbab02it0" // a directory inside it: CompKey apps~customer-support-de-670d04e2
	siblingTile = "apps/customer-support-depad2s1fu"           // a sibling anyone may create: CompKey apps~customer-support-de-670d04e2
)

func TestCollidingPairsCollide(t *testing.T) {
	want := util.CompKey(victimTile)
	for _, p := range []string{grindNested, siblingTile} {
		if got := util.CompKey(p); got != want {
			t.Fatalf("CompKey(%s) = %s, want %s: the fixture pair no longer collides", p, got, want)
		}
	}
	if util.CompKey(attackTile) == want {
		t.Fatal("the attacker's own tile must not collide")
	}
}

// K1: a component whose CompKey another path already holds is not
// registered — whatever made it (here a session's mkdir + xbin.json inside
// a tile it writes) — and the tile that holds the name keeps it.
func TestCompKeyNewcomerNotRegistered(t *testing.T) {
	root := t.TempDir()
	writeWS(t, root, map[string]string{
		victimTile + "/xbin.json": `{"runtime":"go"}`,
		attackTile + "/xbin.json": `{"runtime":"go"}`,
	})
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	writeWS(t, root, map[string]string{grindNested + "/xbin.json": `{"runtime":"go"}`})
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.Component(victimTile); !ok {
		t.Fatal("the holder lost its registration")
	}
	if _, ok := r.Component(attackTile); !ok {
		t.Fatal("the attacker's own tile must stay registered")
	}
	if c, ok := r.Component(grindNested); ok {
		t.Fatalf("%s shares %s's storage name %s and is registered (backend %v): it would share its vault, build output, logs and terminal layer",
			grindNested, victimTile, util.CompKey(grindNested), c.HasBackend())
	}
	// it is inert: what addresses it, or anything beneath it, resolves to
	// nothing — never to the tile it sits in (review F5)
	for _, p := range []string{grindNested, grindNested + "/x", grindNested + "/a/b.js"} {
		if c, _, ok := r.Resolve(p); ok {
			t.Fatalf("%s resolves to %v", p, c.Path)
		}
		if _, inert := r.InertAt(p); !inert {
			t.Fatalf("%s isn't inert", p)
		}
	}
	if c, _, ok := r.Resolve(attackTile + "/notes.md"); !ok || c.Path != attackTile {
		t.Fatal("the parent's own files stop resolving")
	}
	// a restart decides the same way
	r2, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := r2.Component(grindNested); ok {
		t.Fatal("after a restart the newcomer is registered")
	}
	if _, ok := r2.Component(victimTile); !ok {
		t.Fatal("after a restart the holder lost its registration")
	}
}

// K2: "~" in a NEW tile's path segment would let it spell another scope's
// data key; a directory with "~" that appears after the first boot is not
// registered.
func TestTildeNewcomerNotRegistered(t *testing.T) {
	root := t.TempDir()
	writeWS(t, root, map[string]string{"apps/a/b/xbin.json": `{}`})
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	writeWS(t, root, map[string]string{"apps/a~c/xbin.json": `{}`})
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.Component("apps/a~c"); ok {
		t.Fatal(`a new directory with "~" in its name is registered`)
	}
	if !strings.Contains(util.ScopeKey("apps/a~c"), "~") {
		t.Fatal("premise")
	}
}

// K2, sticky: a removed scope's data stays under its key on disk, so a
// later scope spelling the same key ("/" → "~") must not take it over.
func TestScopeKeyStaysWithRemovedScope(t *testing.T) {
	root := t.TempDir()
	writeWS(t, root, map[string]string{
		"apps/a/b/scope.json": scopeDB,
		"apps/a/b/xbin.json":  `{}`,
	})
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	holds(t, r, "apps/a/b")
	if err := os.RemoveAll(filepath.Join(root, "apps", "a")); err != nil {
		t.Fatal(err)
	}
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	writeWS(t, root, map[string]string{
		"apps/a~b/scope.json": scopeDB,
		"apps/a~b/xbin.json":  `{}`,
	})
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	if r.HoldsScopeKey("apps/a~b") {
		t.Fatalf("apps/a~b took over the removed scope apps/a/b's data key %s (data/resources/%s, its encrypted volumes and their passwords)",
			util.ScopeKey("apps/a~b"), util.ScopeKey("apps/a/b"))
	}
	if sm := r.Scopes()["apps/a~b"]; sm != nil && len(sm.Resources) > 0 {
		t.Fatalf("apps/a~b keeps its resources: %+v", sm)
	}
}

// First boot on a workspace where two tiles already share a name (an
// attack in place, or a freak accident): neither is guessed at — both are
// refused with the reason — until an admin assigns the name; then the
// other stays refused, across restarts.
func TestCompKeyCollisionAtFirstBoot(t *testing.T) {
	root := t.TempDir()
	writeWS(t, root, map[string]string{
		victimTile + "/xbin.json":  `{"runtime":"go"}`,
		attackTile + "/xbin.json":  `{"runtime":"go"}`,
		grindNested + "/xbin.json": `{"runtime":"go"}`,
		"apps/a~b/xbin.json":       `{}`, // a '~' tile from before: known at the first boot
	})
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{victimTile, grindNested} {
		if _, ok := r.Component(p); ok {
			t.Fatalf("%s is registered though it shares its name with another tile that predates the table", p)
		}
		nr, ok := r.NameRefusalOf(p)
		if !ok || nr.Holder != "" || len(nr.Others) != 1 {
			t.Fatalf("%s: refusal %+v", p, nr)
		}
		if msg := nr.Message(func(string) bool { return true }); !strings.Contains(msg, "none held it before") || !strings.Contains(msg, "bx tile-names assign") || !strings.Contains(msg, "either an accident or an attack") {
			t.Fatalf("message: %s", msg)
		}
		if msg := nr.Message(nil); strings.Contains(msg, "with "+nr.Others[0]) || !strings.Contains(msg, "with another path,") {
			t.Fatalf("a viewer who can't see the other path is told it: %s", msg)
		}
	}
	if _, ok := r.Component("apps/a~b"); !ok {
		t.Fatal("a '~' tile present at the first boot must keep working")
	}
	if got := len(r.NameRefusals()); got != 2 {
		t.Fatalf("%d refusals", got)
	}

	// the admin gives the name to the victim
	if _, err := r.AssignNames(victimTile, false); err != nil { // contested: no live holder, no force needed
		t.Fatal(err)
	}
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.Component(victimTile); !ok {
		t.Fatal("the assigned path isn't registered")
	}
	if nr, ok := r.NameRefusalOf(grindNested); !ok || nr.Holder != victimTile {
		t.Fatalf("the other: %+v", nr)
	}
	r2, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := r2.Component(victimTile); !ok {
		t.Fatal("restart: the assigned path isn't registered")
	}
	if _, ok := r2.Component(grindNested); ok {
		t.Fatal("restart: the other is registered")
	}
	if _, ok := r2.Component("apps/a~b"); !ok {
		t.Fatal("restart: the '~' tile known at the first boot")
	}
	writeWS(t, root, map[string]string{"apps/a~c/xbin.json": `{}`})
	if err := r2.Rescan(); err != nil {
		t.Fatal(err)
	}
	if nr, ok := r2.NameRefusalOf("apps/a~c"); !ok || !nr.Tilde {
		t.Fatalf("a new '~' directory after the first boot: %+v", nr)
	}
	// an admin may admit it as it is
	if _, err := r2.AssignNames("apps/a~c", false); err != nil {
		t.Fatal(err)
	}
	if err := r2.Rescan(); err != nil {
		t.Fatal(err)
	}
	if _, ok := r2.Component("apps/a~c"); !ok {
		t.Fatal("an assigned '~' directory isn't registered")
	}
}

// Claims are sticky while state is left: a removed tile keeps its name
// (its vault is still on disk), a colliding newcomer is refused, the same
// path re-created gets it back, and after an admin's release a directory
// that appears under the name still stays out while the vault is there
// (S3) — the next tile a creation route makes takes it.
func TestCompKeyClaimSticksAfterRemoval(t *testing.T) {
	root := t.TempDir()
	writeWS(t, root, map[string]string{
		victimTile + "/xbin.json":                          `{"runtime":"go"}`,
		attackTile + "/xbin.json":                          `{"runtime":"go"}`,
		"data/vault/" + util.CompKey(victimTile) + ".json": `{"API_KEY":"victim"}`,
	})
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(root, filepath.FromSlash(victimTile))); err != nil {
		t.Fatal(err)
	}
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	writeWS(t, root, map[string]string{grindNested + "/xbin.json": `{"runtime":"go"}`})
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	if nr, ok := r.NameRefusalOf(grindNested); !ok || nr.Holder != victimTile {
		t.Fatalf("a newcomer took a removed tile's name: %+v", nr)
	}
	if h, other := r.NameHolder(grindNested); !other || h != victimTile {
		t.Fatalf("NameHolder: %q %v", h, other)
	}
	if err := r.ClaimNew(siblingTile); err == nil {
		t.Fatal("a create took a removed tile's name")
	} else if nt := (*NameTaken)(nil); !errors.As(err, &nt) || nt.Holder != victimTile || strings.Contains(nt.Message(false), victimTile) {
		t.Fatalf("ClaimNew: %v", err)
	}
	if k, ok := r.LayerKey(grindNested); ok {
		t.Fatalf("the refused directory has a terminal layer (%s)", k)
	}
	if _, err := r.ReleaseNames(attackTile); err == nil {
		t.Fatal("a registered tile's names were released")
	}
	// the same path re-created
	if err := r.ClaimNew(victimTile); err != nil {
		t.Fatalf("re-creating the removed tile at its own path: %v", err)
	}
	writeWS(t, root, map[string]string{victimTile + "/xbin.json": `{"runtime":"go"}`})
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.Component(victimTile); !ok {
		t.Fatal("the re-created tile isn't registered")
	}
	// removed again, then released by an admin: the next path takes the name
	if err := os.RemoveAll(filepath.Join(root, filepath.FromSlash(victimTile))); err != nil {
		t.Fatal(err)
	}
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	keys, err := r.ReleaseNames(victimTile)
	if err != nil || len(keys) != 1 || keys[0] != util.CompKey(victimTile) {
		t.Fatalf("release: %v %v", keys, err)
	}
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	if nr, ok := r.NameRefusalOf(grindNested); !ok || len(nr.Unexplained) == 0 {
		t.Fatalf("after the release a directory took the name with the vault under it: %+v", nr)
	}
	if err := r.ClaimNew(siblingTile); err != nil {
		t.Fatalf("after the release a create can't take the name: %v", err)
	}
}

// Two creates racing for one name: exactly one claim wins.
func TestClaimNewRace(t *testing.T) {
	root := t.TempDir()
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	for range 20 {
		if _, err := r.ReleaseNames(victimTile); err != nil {
			t.Fatal(err)
		}
		if _, err := r.ReleaseNames(siblingTile); err != nil {
			t.Fatal(err)
		}
		errs := make(chan error, 2)
		start := make(chan struct{})
		for _, p := range []string{victimTile, siblingTile} {
			go func() { <-start; errs <- r.ClaimNew(p) }()
		}
		close(start)
		won := 0
		for range 2 {
			if <-errs == nil {
				won++
			}
		}
		if won != 1 {
			t.Fatalf("%d of two colliding creates won", won)
		}
	}
}

// The table is xbind's own, written once a scan claims something, and a
// table that can't be read stops the registry rather than let a newcomer
// take a name; D118's contested holders are imported at the first boot.
func TestTileNamesFile(t *testing.T) {
	root := t.TempDir()
	writeWS(t, root, map[string]string{
		"apps/x/xbin.json":       `{}`,
		"data/scope-keys.json":   `{"apps~y":"apps/y"}`,
		"apps~y/scope.json":      scopeDB,
		"apps~y/xbin.json":       `{}`,
		"apps/y/xbin.json":       `{}`,
		"apps/y/scope.json":      scopeDB,
		"apps/y/backend/main.go": "package main\n",
	})
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	holds(t, r, "apps/y")
	scopeRefused(t, r, "apps~y", "held by scope apps/y")
	b, err := os.ReadFile(filepath.Join(root, "data", tileNamesFile))
	if err != nil {
		t.Fatal(err)
	}
	var f namesFile // paths, never the keys derived from them (review F1)
	if err := json.Unmarshal(b, &f); err != nil || f.V != tileNamesVersion || !slices.Contains(f.Tiles, "apps/x") || !slices.Contains(f.Scopes, "apps/y") ||
		strings.Contains(string(b), util.CompKey("apps/x")) {
		t.Fatalf("the table: %v\n%s", err, b)
	}
	fi, _ := os.Stat(filepath.Join(root, "data", tileNamesFile))
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode())
	}
	// an empty workspace still records that its first boot happened
	empty := t.TempDir()
	if _, err := Open(empty); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(empty, "data", tileNamesFile)); err != nil {
		t.Fatal("no table after the first boot: the next boot would know every '~' directory")
	}
	// unreadable: fail closed, saying what to do
	if err := os.WriteFile(filepath.Join(root, "data", tileNamesFile), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(root); err == nil || !strings.Contains(err.Error(), "move it aside to have xbind claim") {
		t.Fatalf("an unreadable table: %v", err)
	}
}
