package broker

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/xbin-dev/xbin/internal/backup"
)

// Fifth review F1 (the reviewer's probe): POST /restore of a tile whose path
// holds no claim — a tile removed before the upgrade, one whose claim was
// pruned, every tile of a disaster recovery into a fresh workspace — claims
// the path's names before it writes, so its own terminal layer is no
// "unexplained" state and the tile is registered, as at v0.3.79. A restore
// that fails after the claim drops it.
func TestRestoreOfAnUnclaimedPathRegisters(t *testing.T) {
	for _, withTerm := range []bool{false, true} {
		b := testBroker(t)
		const comp = "apps/restored-long-ago"
		if h, _ := b.Reg.NameHolder(comp); h != "" {
			t.Fatalf("premise: %s is claimed by %q", comp, h)
		}
		man := backup.Manifest{Component: comp, Scope: comp, ScopeRoot: true, Includes: []string{"source"}}
		entries := []archiveEntry{{"source/xbin.json", "{}"}, {"source/index.html", "<html>back</html>"}}
		if withTerm {
			man.Includes = append(man.Includes, "term-env")
			entries = append(entries, archiveEntry{"term/upper/etc/motd", "hi"})
		}
		if _, err := b.restore(comp, safetyArchive(t, man, entries...), nil); err != nil {
			t.Fatalf("restore: %v", err)
		}
		_ = b.Reg.Rescan()
		if _, ok := b.Reg.Component(comp); !ok {
			nr, _ := b.Reg.NameRefusalOf(comp)
			t.Errorf("withTerm=%v: a restored tile at a path with no claim is not registered: %s", withTerm, nr.Message(nil))
		}
		if h, _ := b.Reg.NameHolder(comp); h != comp {
			t.Errorf("withTerm=%v: the restore didn't claim the name: %q", withTerm, h)
		}
	}
}

func TestFailedRestoreDropsItsClaim(t *testing.T) {
	b := testBroker(t)
	const comp = "apps/restore-fails"
	// a non-empty directory where the archive's file goes: the write fails
	if err := os.MkdirAll(filepath.Join(b.Reg.Root, comp, "index.html", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	man := backup.Manifest{Component: comp, Scope: comp, ScopeRoot: true, Includes: []string{"source"}}
	if _, err := b.restore(comp, safetyArchive(t, man, archiveEntry{"source/index.html", "<html/>"}), nil); err == nil {
		t.Fatal("premise: the restore didn't fail")
	}
	if h, _ := b.Reg.NameHolder(comp); h != "" {
		t.Errorf("a failed restore left its claim: %q", h)
	}
}
