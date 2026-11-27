package term

import (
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
	if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(mine)), 0o755); err != nil {
		t.Fatal(err)
	}
	reg, err := registry.Open(root) // the victim's name is claimed
	if err != nil {
		t.Fatal(err)
	}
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
	if err == nil || !strings.Contains(err.Error(), "belongs to another tile") || strings.Contains(err.Error(), victim+" ") {
		t.Fatalf("the reset's refusal: %v", err)
	}
	if exists, _ := m.EnvStatusFor(mallory, mine); exists {
		t.Fatal("the status of her directory's layer reports the victim's")
	}
	if _, err := m.HoldEnv(mine); err == nil {
		t.Fatal("HoldEnv took the victim's layer for another directory")
	}
	// a session there is refused before it claims the layer
	if err := m.layerNameRefused(mine, true); err == nil {
		t.Fatal("a session in the colliding directory may mount the victim's layer")
	}
	// the victim's own sessions, and any other directory of hers, are fine;
	// hers is claimed for her directory from then on
	if err := m.layerNameRefused(victim, true); err != nil {
		t.Fatal(err)
	}
	other := "apps/customer-support-desk-notes/drafts"
	if err := m.layerNameRefused(other, true); err != nil {
		t.Fatal(err)
	}
	if h, elsewhere := reg.NameHolder(other); elsewhere || h != "" && h != other {
		t.Fatalf("a session's directory isn't the owner of its layer's name: %q", h)
	}
	if _, _, _, _, err := reg.NamesOf(other); err != nil {
		t.Fatal(err)
	}
	if ck, holder, _, _, _ := reg.NamesOf(other); holder != other || ck != util.CompKey(other) {
		t.Fatalf("not claimed: %s → %q", ck, holder)
	}
}
