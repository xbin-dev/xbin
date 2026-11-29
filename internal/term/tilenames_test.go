package term

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/util"
)

// the ground pairs of internal/registry's tile-name tests: one CompKey each
const (
	victimTile = "apps/customer-support-desk"
	attackTile = "apps/customer-support-desk-notes"
	groundDir  = "apps/customer-support-desk-notes/nbab02it0" // CompKey of victimTile
	victimDir  = "apps/customer-support-desk/src"
	attackDir  = "apps/customer-support-desk-notes/2e0h12j" // CompKey of victimDir
)

func termWS(t *testing.T, files map[string]string, dirs ...string) string {
	t.Helper()
	root := t.TempDir()
	for rel, body := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range dirs {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(d)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// namedManager is a manager whose layers are named by the registry, as
// boot wires it.
func namedManager(t *testing.T, root string) (*Manager, *registry.Registry) {
	t.Helper()
	reg, err := registry.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(root, nil)
	m.LayerKey = reg.LayerKey
	m.rmTree = os.RemoveAll
	return m, reg
}

// A directory inside a member's own tile, named so its CompKey is another
// tile's, used to name that tile's layer: resetting "her" layer wiped the
// victim's and a session there mounted it. Now its layer is
// DirKey(her tile, her directory): reset, status, sessions all reach that,
// never the victim's; and nothing is written to the tile-names table.
func TestTermLayerOfCollidingDirectory(t *testing.T) {
	root := termWS(t, map[string]string{victimTile + "/xbin.json": `{}`, attackTile + "/xbin.json": `{}`}, groundDir, attackTile+"/drafts")
	m, _ := namedManager(t, root)
	table := filepath.Join(root, "data", "tile-names.json")
	before, _ := os.ReadFile(table)
	victimLayer := filepath.Join(root, ".xbin", "term", util.CompKey(victimTile))
	if err := os.MkdirAll(filepath.Join(victimLayer, "upper", "usr", "local", "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	mallory := auth.Principal{UserID: "mallory"}
	if err := m.ResetEnvFor(mallory, groundDir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(victimLayer); err != nil {
		t.Fatalf("resetting %s's layer removed %s's: %v", groundDir, victimTile, err)
	}
	if exists, _ := m.EnvStatusFor(mallory, groundDir); exists {
		t.Fatal("the status of her directory's layer reports the victim's")
	}
	key := m.dirLayer(groundDir)
	if key != util.DirKey(attackTile, groundDir) {
		t.Fatalf("her directory's layer: %s", key)
	}
	lc, held, err := m.claimLayer(key)
	if err != nil || held || lc.dir == victimLayer {
		t.Fatalf("a session in her directory: %v held=%v dir=%s", err, held, lc.dir)
	}
	m.releaseEnv(key)
	for _, rel := range []string{victimTile, attackTile + "/drafts"} {
		k := m.dirLayer(rel)
		if _, held, err := m.claimLayer(k); err != nil || held {
			t.Fatalf("%s: %v held=%v", rel, err, held)
		}
		m.releaseEnv(k)
	}
	if after, _ := os.ReadFile(table); string(after) != string(before) {
		t.Fatal("a session's layer wrote the tile-names table")
	}
	if k := m.dirLayer("apps/nowhere/x"); k != "" {
		t.Fatalf("a directory in no tile has a layer: %s", k)
	}
}

// Review2 T1: a member's plain directory ground to the name of a tile an
// admin creates later opens a terminal first. The tile, created, opens,
// resets and holds its own layer: nothing the directory did reaches it.
func TestReview2FutureTileTerminalDenied(t *testing.T) {
	root := termWS(t, map[string]string{attackTile + "/xbin.json": `{}`}, groundDir)
	m, reg := namedManager(t, root)
	k := m.dirLayer(groundDir)
	if _, held, err := m.claimLayer(k); err != nil || held {
		t.Fatalf("premise: her own directory's layer: %v held=%v", err, held)
	}
	m.releaseEnv(k)
	if err := reg.ClaimNew(victimTile); err != nil { // the admin's create
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(victimTile)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(victimTile), "xbin.json"), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	if _, ok := reg.Component(victimTile); !ok {
		t.Fatal("premise: the new tile is registered")
	}
	vk := m.dirLayer(victimTile)
	if vk != util.CompKey(victimTile) || vk == k {
		t.Fatalf("the tile's own layer %s (the directory's %s)", vk, k)
	}
	if _, held, err := m.claimLayer(vk); err != nil || held {
		t.Fatalf("the new tile's own terminal: %v held=%v", err, held)
	}
	m.releaseEnv(vk)
	if err := m.ResetEnv(victimTile); err != nil {
		t.Errorf("its reset: %v", err)
	}
	release, err := m.HoldEnv(victimTile)
	if err != nil {
		t.Errorf("its hold (restore/offload): %v", err)
	} else {
		release()
	}
}

// Review2 T2: a pre-upgrade layer of a plain sub-directory of the victim's
// tile, with a colliding directory in the attacker's own tile at the first
// boot: no one directory is its own, so neither mounts it — each gets a
// layer of its own — and a status query adopts nothing.
func TestReview2PreUpgradeSubdirLayerAdopted(t *testing.T) {
	root := termWS(t, map[string]string{victimTile + "/xbin.json": `{}`, attackTile + "/xbin.json": `{}`}, victimDir, attackDir)
	secret := filepath.Join(root, ".xbin", "term", util.CompKey(victimDir), "upper", "etc", "victim-secret")
	_ = os.MkdirAll(filepath.Dir(secret), 0o755)
	if err := os.WriteFile(secret, []byte("s3cr3t"), 0o600); err != nil {
		t.Fatal(err)
	}
	m, _ := namedManager(t, root) // the upgrade's first boot
	mallory := auth.Principal{UserID: "mallory"}
	if exists, _ := m.EnvStatusFor(mallory, attackDir); exists {
		t.Fatal("her directory's status reports the victim directory's layer")
	}
	old := filepath.Join(root, ".xbin", "term", util.CompKey(victimDir))
	for _, d := range []string{attackDir, victimDir} {
		lc, held, err := m.claimLayer(m.dirLayer(d))
		if err != nil || held {
			t.Fatalf("%s: %v held=%v", d, err, held)
		}
		m.releaseEnv(m.dirLayer(d))
		if lc.dir == old {
			t.Errorf("%s mounts the pre-upgrade layer %s holds %s in", d, old, secret)
		}
	}
	if b, _ := os.ReadFile(secret); string(b) != "s3cr3t" {
		t.Fatal("the old layer was touched")
	}
}

// A layer from before named after a directory (its CompKey) is never
// mounted again: the directory's terminal starts on a layer of its own
// (DirKey), once; the old one stays on disk as it was (fourth review A2).
func TestPreUpgradeSubdirLayerNotMounted(t *testing.T) {
	const dir = "apps/crm/src"
	old := ".xbin/term/" + util.CompKey(dir) + "/upper/etc/tool"
	root := termWS(t, map[string]string{"apps/crm/xbin.json": `{}`, old: "installed"}, dir)
	m, _ := namedManager(t, root)
	lc, held, err := m.claimLayer(m.dirLayer(dir))
	if err != nil || held {
		t.Fatal(err, held)
	}
	m.releaseEnv(m.dirLayer(dir))
	if lc.dir != filepath.Join(root, ".xbin", "term", util.DirKey("apps/crm", dir)) {
		t.Fatalf("the directory's layer: %s", lc.dir)
	}
	if b, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(old))); string(b) != "installed" {
		t.Fatal("the old layer was touched")
	}
}
