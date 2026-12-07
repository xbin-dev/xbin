package deployments

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// covers D288 D293 — the plane removes an import's stage as the source does:
// under the stage's lock. A stage that an operation holds (a fetch under
// way) is not pulled from under it; it goes once the holder is done.
func TestDropImportStageWaitsForItsHolder(t *testing.T) {
	f := newImportFx(t, false)
	st := ImportStage(f.root, calTile)
	if err := os.MkdirAll(filepath.Join(st.Dir, "objects", "pack"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(st.Dir, "objects", "pack", "tmp_pack_x"), []byte("being received"), 0o644); err != nil {
		t.Fatal(err)
	}
	// the holder: gitsrc's own lock on the stage (a flock on this file in it)
	lock, err := os.OpenFile(filepath.Join(st.Dir, "xbin-stage.flock"), os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	was := importStageWait
	importStageWait = 300 * time.Millisecond
	defer func() { importStageWait = was }()

	f.p.dropImportStage(calTile)
	if _, err := os.Stat(filepath.Join(st.Dir, "objects", "pack", "tmp_pack_x")); err != nil {
		t.Fatalf("the stage was removed under the operation that holds it: %v", err)
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_UN); err != nil {
		t.Fatal(err)
	}
	f.p.dropImportStage(calTile)
	if _, err := os.Lstat(st.Dir); err == nil {
		t.Error("the stage stayed once nothing held it")
	}
	if ents, _ := os.ReadDir(filepath.Dir(st.Dir)); len(ents) != 0 {
		t.Errorf("left in .xbin/imports: %v", ents)
	}
}
