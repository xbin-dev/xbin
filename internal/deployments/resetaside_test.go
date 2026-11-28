package deployments

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/xbin-dev/xbin/internal/util"
)

// A creation refused after it reset a removed tile's deployment state puts
// the record and the journal back, and the index has the record again; one
// that goes through keeps the zero state and removes what it set aside
// (fifth review F4b).
func TestSetAsideDeploymentStateUndoAndKeep(t *testing.T) {
	root := t.TempDir()
	const tile = "apps/notes"
	o := newOwners(map[string]string{tile: "user:ana"})
	writeRecordDoc(t, root, tile, recordDoc(tile, "user:ana"))
	jour := filepath.Join(journalDir(root, tile), journalFile)
	mustWrite(t, jour, `{"next":3}`)
	p := bootPlane(t, root, o)
	if !p.HasRecord(tile) {
		t.Fatal("premise: no record")
	}
	rec, _ := os.ReadFile(recordPath(root, tile))

	undo, _, err := p.SetAsideDeploymentState(tile)
	if err != nil {
		t.Fatal(err)
	}
	if p.HasRecord(tile) || p.idx.fileExists(tile) {
		t.Fatal("not the zero state after the set-aside")
	}
	if _, err := os.Lstat(jour); !os.IsNotExist(err) {
		t.Fatalf("the journal is still there: %v", err)
	}
	if err := undo(); err != nil {
		t.Fatal(err)
	}
	if !p.HasRecord(tile) {
		t.Fatal("the record isn't back in the index")
	}
	if b, _ := os.ReadFile(recordPath(root, tile)); string(b) != string(rec) {
		t.Errorf("the record file: %s", b)
	}
	if b, _ := os.ReadFile(jour); string(b) != `{"next":3}` {
		t.Errorf("the journal: %q", b)
	}
	asides, _ := filepath.Glob(filepath.Join(recordDir(root), ".aside-"+util.TileKey(tile)+"-*"))
	if len(asides) != 0 {
		t.Errorf("left aside: %v", asides)
	}

	_, keep, err := p.SetAsideDeploymentState(tile)
	if err != nil {
		t.Fatal(err)
	}
	keep()
	if p.HasRecord(tile) || p.idx.fileExists(tile) {
		t.Error("kept: not the zero state")
	}
	if asides, _ := filepath.Glob(filepath.Join(recordDir(root), ".aside-*")); len(asides) != 0 {
		t.Errorf("kept: left aside: %v", asides)
	}
	// nothing to set aside
	undo, keep, err = p.SetAsideDeploymentState("apps/none")
	if err != nil || undo() != nil {
		t.Fatal(err)
	}
	keep()
}
