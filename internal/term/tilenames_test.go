package term

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/util"
)

// A session's persistent layer is .xbin/term/<CompKey(cwd)>: a directory
// inside a member's own tile, named so its CompKey is another tile's (the
// pair from TestCollidingPairsCollide, internal/registry: a throwaway
// 16-thread search over [a-z0-9] suffixes, seconds), names that tile's
// layer — the rootfs upper every terminal on it mounts. Resetting "her"
// layer (DELETE /ws/term/env?cwd=…, terminal level on her own tile) must
// not wipe the victim's, and a session there must not mount it.
func TestTermLayerOfCollidingDirectory(t *testing.T) {
	const victim, mine = "apps/customer-support-desk", "apps/customer-support-desk-notes/nbab02it0"
	root := t.TempDir()
	for _, rel := range []string{victim + "/xbin.json", "apps/customer-support-desk-notes/xbin.json"} {
		p := filepath.Join(root, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(`{}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []string{mine, "apps/customer-support-desk-notes/drafts"} {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(d)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	reg, err := registry.Open(root) // the victim's name is claimed
	if err != nil {
		t.Fatal(err)
	}
	table := filepath.Join(root, "data", "tile-names.json")
	before, _ := os.ReadFile(table)
	m := NewManager(root, nil)
	m.Names = reg
	victimLayer := filepath.Join(m.Root, ".xbin", "term", util.CompKey(victim))
	if err := os.MkdirAll(filepath.Join(victimLayer, "upper", "usr", "local", "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	var removed []string
	m.rmTree = func(dir string) error { removed = append(removed, dir); return os.RemoveAll(dir) }
	mallory := auth.Principal{UserID: "mallory"}
	err = m.ResetEnvFor(mallory, mine)
	for _, d := range removed {
		if d == victimLayer {
			t.Fatalf("resetting the layer of %s removed %s's terminal layer %s", mine, victim, d)
		}
	}
	if _, serr := os.Stat(victimLayer); serr != nil {
		t.Fatalf("the victim's layer: %v", serr)
	}
	if err == nil || !strings.Contains(err.Error(), "is another path's") || strings.Contains(err.Error(), victim+" ") {
		t.Fatalf("the reset's refusal: %v", err)
	}
	if exists, _ := m.EnvStatusFor(mallory, mine); exists {
		t.Fatal("the status of her directory's layer reports the victim's")
	}
	if _, err := m.HoldEnv(mine); err == nil {
		t.Fatal("HoldEnv took the victim's layer for another directory")
	}
	// a session there is refused before it claims the layer
	if _, _, err := m.claimOwnLayer(termKey(mine), mine); err == nil {
		t.Fatal("a session in the colliding directory may mount the victim's layer")
	}
	// the victim's own sessions, and any other directory of hers, are fine;
	// a directory's layer records its owner in itself, and the table is
	// never written for it (review F3)
	for _, rel := range []string{victim, "apps/customer-support-desk-notes/drafts"} {
		_, held, err := m.claimOwnLayer(termKey(rel), rel)
		if err != nil || held {
			t.Fatalf("%s: %v held=%v", rel, err, held)
		}
		m.releaseEnv(termKey(rel))
		if b, _ := os.ReadFile(filepath.Join(m.layerDir(termKey(rel)), "owner")); string(b) != rel {
			t.Fatalf("%s's layer records %q", rel, b)
		}
	}
	if after, _ := os.ReadFile(table); string(after) != string(before) {
		t.Fatal("a session's layer wrote the tile-names table")
	}
	// a name that can't be kept (a directory in no tile) is no layer
	// nobody owns: refused, saying why
	if err := m.layerNameRefused("apps/nowhere/x"); err == nil || !strings.Contains(err.Error(), "no terminal layer of its own can be kept") {
		t.Fatalf("a name that can't be kept: %v", err)
	}
}

// passNames lets every path use its name: the layer's own owner record is
// what decides between two directories sharing one.
type passNames struct{}

func (passNames) UsePathName(string) error { return nil }

// Two directories with one layer name: the first to hold the layer records
// itself, the other is refused; a layer from before records is adopted by
// its first user.
func TestTermLayerOwnerRecord(t *testing.T) {
	const a, b = "apps/customer-support-desk", "apps/customer-support-desk-notes/nbab02it0" // one CompKey
	m := NewManager(t.TempDir(), nil)
	m.Names = passNames{}
	if _, _, err := m.claimOwnLayer(termKey(a), a); err != nil {
		t.Fatal(err)
	}
	m.releaseEnv(termKey(a))
	_, _, err := m.claimOwnLayer(termKey(b), b)
	var taken *LayerNameTaken
	if !errors.As(err, &taken) || !strings.Contains(err.Error(), "is another path's") {
		t.Fatalf("the second directory: %v", err)
	}
	// legacy: a layer with no record
	legacyRel := "apps/old/sub"
	dir := m.layerDir(termKey(legacyRel))
	if err := os.MkdirAll(filepath.Join(dir, "upper"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := m.layerNameRefused(legacyRel); err != nil {
		t.Fatal(err)
	}
	if rec, _ := os.ReadFile(filepath.Join(dir, "owner")); string(rec) != legacyRel {
		t.Fatalf("the legacy layer was adopted by %q", rec)
	}
}
