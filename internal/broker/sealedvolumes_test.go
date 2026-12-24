package broker

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/registry"
)

// TestSealedPeopleOnlyVolumes: a sealed tile with people's partitions and no
// instance of its own (the workspace agent) mounts, in main's namespace,
// only the volumes people share — at the gate of its first start and at
// every rescan after. Its others are nobody's: a person's partition has its
// own (D415: they were two inits and two mounts in front of a workspace's
// first start).
func TestSealedPeopleOnlyVolumes(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "xbin.json"), []byte(`{"schema":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, ".xbin", "sealed", "fix", "0123456789abcdef01234567")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	code := registry.SealedCode{Path: "xbin/fix", Dir: dir, Partition: []string{"user"},
		Manifest: []byte(`{"runtime":"go","uses":[{"target":"res:xbin/fix/db","role":"writer"},
			{"target":"res:xbin/fix/files","role":"writer"},{"target":"res:xbin/fix/team","role":"writer"}]}`),
		Scope: []byte(`{"resources":{"db":{"type":"sqlite"},"files":{"type":"blob"},"team":{"type":"sqlite","shared":true}}}`)}
	reg, err := registry.OpenSealed(root, func() []registry.SealedCode { return []registry.SealedCode{code} })
	if err != nil {
		t.Fatal(err)
	}
	b, err := New(reg, events.NewHub(), false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	log := nsFakeVolumes(t, b)
	if log() != "" {
		t.Fatalf("a sealed tile no one has used mounted volumes at the vault's unseal:\n%s", log())
	}

	made := func() string { // the volumes initialized so far, by name
		var out []string
		for _, l := range strings.Split(log(), "\n") {
			if strings.HasPrefix(l, "-init") {
				out = append(out, filepath.Base(l))
			}
		}
		return strings.Join(out, " ")
	}
	if why := b.EncryptionHoldReason("xbin/fix"); why != "" {
		t.Fatalf("the tile's gate: %q", why)
	}
	if made() != "team" {
		t.Errorf("the tile's gate made the volumes %q, want what people share: team", made())
	}
	// used from here on: a rescan mounts what any tile's does, but for the volumes nobody opens
	if err := os.MkdirAll(b.ledgerTileDir("xbin/fix"), 0o755); err != nil {
		t.Fatal(err)
	}
	b.MountEncrypted()
	if made() != "team" {
		t.Errorf("a rescan made the volumes %q, want team alone", made())
	}

	// a sealed vault still holds it, whichever volume its uses name first
	b.barrier.Seal()
	if why := b.EncryptionHoldReason("xbin/fix"); !strings.Contains(why, "the vault is sealed") {
		t.Errorf("under a sealed vault: %q", why)
	}
}
