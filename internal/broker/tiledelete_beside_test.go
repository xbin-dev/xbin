package broker

// tiledelete_beside_test.go — what runs beside a delete or a restore (D351):
// a watcher's rescan at any step, and a provisioning pass or a backend start
// whose view of the registry was taken before the act and that acts after
// it. Neither may decide, record or mount anything at the tile's places:
// the restore then finds a place taken ("its place is taken"), or a
// partitioned tile comes back held invalid ("a record appeared that this
// xbind didn't load"). Each test forces the order with testStepDone.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/tiledelete"
	"github.com/xbin-dev/xbin/internal/util"
)

// besideEveryStep runs fn after every step a delete does and a restore
// undoes, for the test's length.
func besideEveryStep(t *testing.T, fn func(s tiledelete.Step)) {
	t.Helper()
	testStepDone = fn
	t.Cleanup(func() { testStepDone = nil })
}

// partDelFx is delFx with delTile asking for people's partitions, its mode
// recorded: the record's path and body, and the mode it settled to.
type partDelFx struct {
	*delFx
	modeRel, before string
	mode            registry.PartitionMode
}

func newPartDelFx(t *testing.T) *partDelFx {
	t.Helper()
	f := &partDelFx{delFx: newDelFx(t), modeRel: "data/" + partitionsDir + "/" + util.TileKey(delTile) + "/" + modeFile}
	nsWrite(t, f.root, map[string]string{delTile + "/xbin.json": `{"runtime":"go","partition":["user"]}`})
	must(t, f.b.Reg.Rescan())
	f.before = f.read(f.modeRel)
	c, ok := f.b.Reg.Component(delTile)
	if !ok || f.before == "" {
		t.Fatalf("premise: a partitioned tile with a mode record (%v, %q)", ok, f.before)
	}
	if f.mode = c.PartitionSettled(); f.mode.State == registry.PartitionInvalid {
		t.Fatalf("premise: the tile is held invalid before its delete: %s", c.PartitionErrDetail())
	}
	return f
}

// assertModeAsBefore checks the tile stands in the mode it had, its record
// as it was, after a fresh rescan.
func (f *partDelFx) assertModeAsBefore(t *testing.T) {
	t.Helper()
	if got := f.read(f.modeRel); got != f.before {
		t.Errorf("its mode record changed:\n%s\nwas\n%s", got, f.before)
	}
	must(t, f.b.Reg.Rescan())
	c, ok := f.b.Reg.Component(delTile)
	if !ok {
		t.Fatal("the tile doesn't stand")
	}
	if got := c.PartitionSettled(); got.State != f.mode.State || got.Recorded != f.mode.Recorded || got.Unknown {
		t.Errorf("its mode: %+v, was %+v", got, f.mode)
	}
}

// covers D351 PD-44 — a partitioned tile's mode record moves with the tile:
// a rescan at any step of its delete or of its restore (the watcher's, on
// the act's own writes) decides and writes nothing for it, so the tile
// comes back in the mode it had, its record as it was.
func TestPartitionModeBesideDeleteAndRestore(t *testing.T) {
	f := newPartDelFx(t)
	var rescans int
	besideEveryStep(t, func(s tiledelete.Step) {
		rescans++
		_ = f.b.Reg.Rescan()
	})
	code, out := f.delete(f.admin(), `{"tile":"`+delTile+`","confirm":"`+delTile+`"}`)
	if code != 200 {
		t.Fatalf("delete: %d %v", code, out)
	}
	if f.exists(f.modeRel) {
		t.Errorf("a mode record is at the deleted tile's place: %s", f.read(f.modeRel))
	}
	if code, out := f.restore(f.admin(), out["id"].(string)); code != 200 {
		t.Fatalf("restore: %d %v", code, out)
	}
	if rescans == 0 {
		t.Fatal("premise: nothing ran beside the act")
	}
	testStepDone = nil
	f.assertModeAsBefore(t)
}

// covers D351 PD-44 — a kill after any step of a partitioned tile's delete,
// then a boot: the boot's first rescan, before the open delete is rolled
// back, decides nothing for the tile, so the rollback finds the record's
// place free and the tile stands in the mode it had.
func TestPartitionModeAcrossAKilledDelete(t *testing.T) {
	probe := newPartDelFx(t)
	code, out := probe.delete(probe.admin(), `{"tile":"`+delTile+`","confirm":"`+delTile+`"}`)
	if code != 200 {
		t.Fatalf("premise: %d %v", code, out)
	}
	rec, _ := probe.b.tdel().area.Load(out["id"].(string))
	for n, st := range rec.Journal {
		if st.Op == opMove && st.Store == "source" {
			break // from here the tile is unregistered: no rescan settles it
		}
		t.Run(fmt.Sprintf("%d-%s-%s", n, st.Op, st.Store), func(t *testing.T) {
			f := newPartDelFx(t)
			testDeleteCrash = func(m int, ph string) bool { return m == n && ph == "done" }
			code, _ := f.delete(f.admin(), `{"tile":"`+delTile+`","confirm":"`+delTile+`"}`)
			testDeleteCrash = nil
			if code != 500 {
				t.Fatalf("killed: %d", code)
			}
			f.restart()
			recs, _ := f.b.tdel().area.List()
			for _, r := range recs {
				if r.State == tiledelete.Failed {
					t.Errorf("the rollback failed: %s", r.Error)
				}
			}
			f.assertModeAsBefore(t)
		})
	}
}

// A delete waits for the record of a volume's type that is just being written:
// written later it would lie at a place that the delete has emptied.
func TestADeleteWaitsForARecord(t *testing.T) {
	b := newDelFx(t).b
	b.volTypeMu.RLock() // as noteVolumeType has it, once it has looked whether the tile is being deleted
	held := make(chan func(), 1)
	go func() { held <- b.holdScopeForDelete(delTile, delTile) }()
	select {
	case <-held:
		t.Error("the delete goes on beside it")
	case <-time.After(50 * time.Millisecond):
	}
	b.volTypeMu.RUnlock()
	if (<-held)(); b.scopeHeldForDelete(delTile) {
		t.Error("the hold stays")
	}
}

// covers D351 — a hand-out or a mount of the tile's volume from a view taken
// before its delete (a provisioning pass that listed the scopes, a backend
// start past its gate), carried out at any step of the delete, after it, or
// at any step of the restore, records and mounts nothing at the tile's
// places: the restore finds each free and brings back what was there.
func TestVolumeBesideDeleteAndRestore(t *testing.T) {
	f := newDelFx(t)
	b := f.b
	// a gocryptfs that never runs: a mount that gets as far as resenc makes
	// the volume's directory before it fails, as a real one would make the
	// volume itself
	b.resenc = resenc.New(f.root, filepath.Join(t.TempDir(), "no-gocryptfs"), func(string) ([]byte, error) { return make([]byte, 32), nil })
	k, err := b.resKeys(resTarget{Scope: delTile, Name: "files"}, util.MainDeployment)
	must(t, err)
	stale := func() {
		b.recordHanded(k, delTile, "filesystem")
		_, _ = b.actVolume("the test", k, delTile, "filesystem", false)
	}
	besideEveryStep(t, func(s tiledelete.Step) { stale() })
	code, out := f.delete(f.admin(), `{"tile":"`+delTile+`","confirm":"`+delTile+`"}`)
	if code != 200 {
		t.Fatalf("delete: %d %v", code, out)
	}
	testStepDone = nil
	stale() // after the delete
	sk := util.ScopeKey(delTile)
	for _, rel := range []string{"data/resource-types/" + sk, "data/resources-enc/" + sk} {
		if f.exists(rel) {
			t.Errorf("made at the deleted tile's place: %s", rel)
		}
	}
	if b.recordHanded(k, delTile, "filesystem") {
		t.Error("a deleted tile's volume is handed out")
	}
	if _, err := b.actVolume("the test", k, delTile, "filesystem", false); err == nil || !strings.Contains(err.Error(), "deleted") {
		t.Errorf("a deleted tile's volume mounts: %v", err)
	}
	besideEveryStep(t, func(s tiledelete.Step) { stale() })
	if code, out := f.restore(f.admin(), out["id"].(string)); code != 200 {
		t.Fatalf("restore: %d %v", code, out)
	}
	testStepDone = nil
	for _, rel := range []string{"data/resource-types/" + sk + "/files.json", "data/resources-enc/" + sk + "/files/gocryptfs.conf"} {
		if f.read(rel) != f.planted[rel] {
			t.Errorf("not back as it was: %s = %q", rel, f.read(rel))
		}
	}
	if _, err := os.Lstat(filepath.Join(f.root, ".xbin", "resenc", filepath.FromSlash(sk))); err == nil {
		t.Error("a mount point was made for the tile while it was held")
	}
}
