package broker

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/util"
)

// TestSealedPeopleOnlyVolumes: a sealed tile with people's partitions and no
// instance of its own (the workspace agent) makes, in main's namespace, only
// the volume people share, as the first of them starts, with that person's
// own; a blob's comes with its first write. Its others there are nobody's
// (D415: they were two inits and two mounts in front of a workspace's first
// start). Neither the unseal, nor its gate, nor a rescan makes any.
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

	made := func() []string { // the volumes initialized so far, below data/resources-enc
		var out []string
		for _, l := range strings.Split(log(), "\n") {
			if at, ok := strings.CutPrefix(l, "init "+filepath.Join(root, "data", "resources-enc")+"/"); ok {
				out = append(out, at)
			}
		}
		slices.Sort(out)
		return out
	}
	if why := b.EncryptionHoldReason("xbin/fix"); why != "" {
		t.Fatalf("the tile's gate: %q", why)
	}
	prev := partitionMintUIDSeam
	t.Cleanup(func() { partitionMintUIDSeam = prev })
	partitionMintUIDSeam = func(_ *Broker, user string) (string, error) { return "uid-" + user, nil }
	if why := b.PartitionEncryptionHoldReason("xbin/fix", "", "user:alice"); why != "" {
		t.Fatalf("alice's gate: %q", why)
	}
	b.Provision()
	if got := made(); len(got) != 0 {
		t.Errorf("the gate, or a rescan, made the volumes %q", got)
	}
	startOf(t, b, "xbin/fix", nil, "", "user:alice").Release()
	want := []string{".partitions/xbin~fix/main/" + util.PartitionKey("alice", "uid-alice") + "/fs/db", "xbin~fix/team"}
	if got := made(); !slices.Equal(got, want) {
		t.Errorf("alice's first start made the volumes %q, want her own and what people share: %q", got, want)
	}
	// used from here on: a rescan makes none for it
	if err := os.MkdirAll(b.ledgerTileDir("xbin/fix"), 0o755); err != nil {
		t.Fatal(err)
	}
	b.Provision()
	if got := made(); !slices.Equal(got, want) {
		t.Errorf("after a rescan: %q, want %q", got, want)
	}

	// a sealed vault still holds it, whichever volume its uses name first
	b.barrier.Seal()
	if why := b.EncryptionHoldReason("xbin/fix"); !strings.Contains(why, "the vault is sealed") {
		t.Errorf("under a sealed vault: %q", why)
	}
}
