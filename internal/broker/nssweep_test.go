package broker

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/util"
)

// sweepFx is partFx with a partition of alice's and one of carol's on
// apps/docs, namespace and record each, swept as a boot does.
type sweepFx struct {
	*partWS
	ids []nsID
}

func newSweepFx(t *testing.T) *sweepFx {
	t.Helper()
	f := &sweepFx{partWS: partFx(t)}
	for _, user := range []string{"alice", "carol"} {
		uid := "uid-" + user
		id := partNS("apps/docs", util.MainDeployment, util.PartitionKey(user, uid))
		if err := f.b.notePartitionNS(id, nsPartition{User: user, UID: uid}); err != nil {
			t.Fatal(err)
		}
		if err := f.b.notePartition(partTarget{tile: "apps/docs", dep: util.MainDeployment, pkey: id.pkey, user: user, uid: uid}, false); err != nil {
			t.Fatal(err)
		}
		f.ids = append(f.ids, id)
	}
	f.b.SweepNamespaces()
	return f
}

// save is what the watch loop does with a batch of saves; it answers how many
// sweeps that caused.
func (f *sweepFx) save() int {
	f.t.Helper()
	was := f.b.sweeps.runs
	f.rescan()
	f.b.SweepMoved()
	return f.b.sweeps.runs - was
}

// marks is what each partition's namespace and record say: "-" kept, else why
// it is an orphan.
func (f *sweepFx) marks() string {
	f.t.Helper()
	var out []string
	for _, id := range f.ids {
		m, ok, err := f.b.readNS(id)
		if err != nil || !ok {
			out = append(out, "gone")
		} else if m.Partition.Orphan == "" {
			out = append(out, "-")
		} else {
			out = append(out, m.Partition.Orphan)
		}
		dir, err := f.b.partitionRecordDir(id.scope, id.dep, id.pkey)
		if err != nil {
			f.t.Fatal(err)
		}
		if rec, ok, _ := readPartitionRecordAt(dir); !ok {
			out = append(out, "gone")
		} else if rec.State == partStateOrphaned {
			out = append(out, rec.Reason)
		} else {
			out = append(out, "-")
		}
	}
	return strings.Join(out, " ")
}

func each(mark string) string { return strings.TrimSuffix(strings.Repeat(mark+" ", 4), " ") }

// covers D127t PD-26 — a saved file sweeps nothing, however many there are; a
// tile that goes or comes does, in the same batch: what it held is marked, and
// claimed when it is back. What a sweep marked is looked at once more at the
// next save, for a tile that came back while it ran.
func TestOnlyWhatCameOrWentIsSwept(t *testing.T) {
	f := newSweepFx(t)
	keep := map[string]string{"apps/docs/xbin.json": partFxFiles["apps/docs/xbin.json"], "apps/docs/scope.json": partFxFiles["apps/docs/scope.json"]}
	docs := filepath.Join(f.root, "apps", "docs")
	for _, step := range []struct {
		what   string
		do     func()
		sweeps int
		marks  string
	}{
		{"nothing changed", func() {}, 0, each("-")},
		{"a page is saved", func() { f.write(map[string]string{"apps/docs/index.html": "<p>new"}) }, 0, each("-")},
		{"a manifest is saved", func() {
			f.write(map[string]string{"apps/plain/xbin.json": `{"runtime":"go","uses":[]}`, "apps/plain/scope.json": `{"resources":{"notes":{"type":"kv"},"more":{"type":"kv"}}}`})
		}, 0, each("-")},
		{"another tile comes", func() { f.write(map[string]string{"apps/new/index.html": "<p>"}) }, 1, each("-")},
		{"a page of it is saved", func() { f.write(map[string]string{"apps/new/index.html": "<p>2"}) }, 0, each("-")},
		{"it becomes a scope", func() { f.write(map[string]string{"apps/new/scope.json": `{}`}) }, 1, each("-")},
		{"the tile goes", func() {
			if err := os.RemoveAll(docs); err != nil {
				t.Fatal(err)
			}
		}, 1, each(orphanTileRemoved)},
		{"a save after it", func() { f.write(map[string]string{"apps/new/index.html": "<p>3"}) }, 1, each(orphanTileRemoved)},
		{"and one more", func() { f.write(map[string]string{"apps/new/index.html": "<p>4"}) }, 0, each(orphanTileRemoved)},
		{"the tile is back", func() { f.write(keep) }, 1, each("-")},
		{"a save after that", func() { f.write(map[string]string{"apps/new/index.html": "<p>5"}) }, 1, each("-")},
		{"and one more", func() { f.write(map[string]string{"apps/new/index.html": "<p>6"}) }, 0, each("-")},
	} {
		step.do()
		if n := f.save(); n != step.sweeps {
			t.Errorf("%s: %d sweeps, want %d", step.what, n, step.sweeps)
		}
		if m := f.marks(); m != step.marks {
			t.Fatalf("%s: %q, want %q", step.what, m, step.marks)
		}
	}
}

// covers D127t — a deployment that is added or removed has no save of its own.
// Its namespace is swept with the next one, or at the clock's next look.
func TestDeploymentsThatCameOrWentAreSwept(t *testing.T) {
	f := newNSFx(t)
	b := f.b
	f.deps[fxShop] = []string{"dev"}
	f.setMeta(fxShop, "dev", func(m *nsMeta) { m.State = nsSeeded })
	b.SweepNamespaces()
	runs, now := b.sweeps.runs, time.Now()
	look := func(what string, sweeps int, orphaned bool) {
		t.Helper()
		now = now.Add(nsSweepLook)
		b.lookAtNamespaces(now)
		if n := b.sweeps.runs - runs; n != sweeps {
			t.Errorf("%s: %d sweeps, want %d", what, n, sweeps)
		}
		if got := f.meta(fxShop, "dev").Orphaned != ""; got != orphaned {
			t.Errorf("%s: orphaned %v, want %v", what, got, orphaned)
		}
		runs = b.sweeps.runs
	}
	look("nothing changed", 0, false)
	f.deps[fxShop] = nil // removed by the API; its data could not be deleted
	look("the deployment is gone", 1, true)
	look("what was marked, once more", 1, true)
	look("nothing changed since", 0, true)
	f.deps[fxShopAdmin] = []string{"dev"} // a tile of the same scope claims it
	look("it is claimed", 1, false)
	look("what was cleared, once more", 1, false)
	look("nothing changed since", 0, false)
	f.deps[fxShopAdmin] = nil
	b.SweepMoved() // …or a save comes first
	if n := b.sweeps.runs - runs; n != 1 || f.meta(fxShop, "dev").Orphaned == "" {
		t.Errorf("a save after a deployment went: %d sweeps, %+v", n, f.meta(fxShop, "dev"))
	}
}

// at is a look of the clock's, d after the last sweep began: how many sweeps
// it caused.
func (f *sweepFx) at(d time.Duration) int {
	was := f.b.sweeps.runs
	f.b.lookAtNamespaces(f.b.sweeps.last.Add(d))
	return f.b.sweeps.runs - was
}

// covers PD-26 — what only time decides comes with the clock: a day after the
// last sweep there is one though nothing changed, and an orphan whose time is
// up goes with it.
func TestTheClockSweepsWhatTimeDecides(t *testing.T) {
	f := newSweepFx(t)
	if a, z := f.at(nsSweepEvery-time.Second), f.at(nsSweepEvery); a != 0 || z != 1 {
		t.Errorf("a second before a day is over: %d sweeps, after it: %d; want 0 and 1", a, z)
	}
	if err := os.RemoveAll(filepath.Join(f.root, "apps", "docs")); err != nil {
		t.Fatal(err)
	}
	f.save()
	f.save()
	if m := f.marks(); m != each(orphanTileRemoved) {
		t.Fatalf("the removed tile's partitions: %q", m)
	}
	start := f.b.sweeps.last
	for day := 1; day <= 40 && f.marks() != each("gone"); day++ {
		if n := f.at(nsSweepEvery); n != 1 {
			t.Fatalf("day %d: %d sweeps", day, n)
		}
	}
	if kept := f.b.sweeps.last.Sub(start); f.marks() != each("gone") || kept < partitionRetention || kept > partitionRetention+2*nsSweepEvery {
		t.Errorf("after %v: %q; want them gone within a day or two of %v", kept, f.marks(), partitionRetention)
	}
}

// What a sweep had to leave, because an act held it, is tried again: soon at
// first, then less and less often, never less than once a day. No save tries
// it.
func TestWhatASweepLeavesIsTriedAgain(t *testing.T) {
	f := newSweepFx(t)
	b, id := f.b, f.ids[0]
	release, err := b.holdNS(id, nsRestoring)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(f.root, "apps", "docs")); err != nil {
		t.Fatal(err)
	}
	if n, again, more := f.save(), f.save(), f.save(); n != 1 || again != 1 || more != 0 {
		t.Fatalf("saves after the tile went: %d, %d and %d sweeps, want 1, 1 (for the marks) and 0", n, again, more)
	}
	orphan := func() string { m, _, _ := b.readNS(id); return m.Partition.Orphan }
	if orphan() != "" {
		t.Fatal("a namespace was marked under an act's hold")
	}
	wait := nsSweepAgain << (b.sweeps.over - 1)
	for range 4 {
		if a, z := f.at(wait-time.Second), f.at(wait); a != 0 || z != 1 {
			t.Errorf("%d sweeps before %v, %d after; want 0 and 1", a, wait, z)
		}
		wait *= 2
	}
	release()
	if n := f.at(wait); n != 1 || orphan() != orphanTileRemoved || b.sweeps.over != 0 {
		t.Errorf("once the act was over: %d sweeps, %q, %d tries more", n, orphan(), b.sweeps.over)
	}
	b.SweepNamespaces()
	b.sweeps.over = 200
	if a, z := f.at(nsSweepEvery-time.Second), f.at(nsSweepEvery); a != 0 || z != 1 {
		t.Errorf("after two hundred tries: %d sweeps before a day is over, %d after", a, z)
	}
}

// While the clock's sweep runs, no save waits for it: what moved meanwhile is
// found at the next look.
func TestASaveWaitsForNoSweep(t *testing.T) {
	f := newSweepFx(t)
	f.b.sweeps.mu.Lock() // the clock's sweep is under way
	if err := os.RemoveAll(filepath.Join(f.root, "apps", "docs")); err != nil {
		t.Fatal(err)
	}
	f.rescan()
	f.b.SweepMoved() // (it would wait here for ever)
	f.b.sweeps.mu.Unlock()
	if m := f.marks(); m != each("-") {
		t.Fatalf("swept meanwhile: %q", m)
	}
	f.b.lookAtNamespaces(time.Now())
	if m := f.marks(); m != each(orphanTileRemoved) {
		t.Errorf("at the next look: %q", m)
	}
}

// The clock ends when xbind does, and a sweep under way with it: nothing more
// is read or deleted.
func TestTheClockEnds(t *testing.T) {
	f := newSweepFx(t)
	f.b.StopNamespaceSweeps() // never started
	f.b.StartNamespaceSweeps()
	f.b.StopNamespaceSweeps()
	f.b.StopNamespaceSweeps()
	if err := os.RemoveAll(filepath.Join(f.root, "apps", "docs")); err != nil {
		t.Fatal(err)
	}
	f.rescan()
	f.b.SweepNamespaces()
	if m := f.marks(); m != each("-") {
		t.Errorf("swept after the end: %q", m)
	}
}

// covers 06 §6 — a purge deletes no partition of a tile that is there, though
// it is still marked from the time the tile was gone.
func TestAPurgeSparesATileThatIsBack(t *testing.T) {
	f := newSweepFx(t)
	docs := filepath.Join(f.root, "apps", "docs")
	if err := os.RemoveAll(docs); err != nil {
		t.Fatal(err)
	}
	f.save()
	if m := f.marks(); m != each(orphanTileRemoved) {
		t.Fatalf("the removed tile's partitions: %q", m)
	}
	purge := func(body string) (int, []orphanRow) {
		t.Helper()
		w := call(t, f.b.apiPartitionPurge, auth.Principal{Owner: true}, http.MethodPost, "/partitions/purge", body, nil)
		var out struct{ Purged []orphanRow }
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out.Purged
	}
	f.write(map[string]string{"apps/docs/xbin.json": partFxFiles["apps/docs/xbin.json"], "apps/docs/scope.json": partFxFiles["apps/docs/scope.json"]})
	f.rescan() // the tile is back, and no sweep has been yet
	if rows := f.b.partitionOrphans(""); len(rows) != 0 {
		t.Errorf("listed as orphans: %+v", rows)
	}
	if code, rows := purge(`{}`); code != http.StatusOK || len(rows) != 0 {
		t.Errorf("a purge of everything: %d %+v", code, rows)
	}
	if code, _ := purge(fmt.Sprintf(`{"tile":"apps/docs","partition":%q}`, f.ids[0].pkey)); code != http.StatusNotFound {
		t.Errorf("a purge of one by its id: %d, want 404", code)
	}
	if m := f.marks(); m != each(orphanTileRemoved) {
		t.Fatalf("after the purges: %q, want them as they were", m)
	}
	f.b.SweepMoved()
	if m := f.marks(); m != each("-") {
		t.Errorf("after the sweep: %q", m)
	}
	// one whose person is gone is an orphan all the same, tile or not
	f.b.PartitionUserDeleted("carol", "uid-carol")
	if rows := f.b.partitionOrphans("apps/docs"); len(rows) != 1 || rows[0].User != "carol" || rows[0].Reason != orphanUserDeleted {
		t.Errorf("a deleted person's: %+v", rows)
	}
}
