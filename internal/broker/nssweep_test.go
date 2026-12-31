package broker

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/registry"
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
	beside := sweepBeside
	t.Cleanup(func() { sweepBeside = beside })
	sweepBeside = time.Hour // on a busy machine, too, a save's sweep is over when SweepMoved returns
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
		if rec, ok, _ := readPartitionRecordAt(f.recordDir(id)); !ok {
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

// covers D127t — a removal whose data could not be deleted leaves it to the next
// look, which finishes it. When a deployment of the name was added before that,
// the data is that one's: kept, also when its tile is away for a moment later.
func TestARemovalCutShortIsFinishedOrForgotten(t *testing.T) {
	for _, back := range []bool{false, true} {
		f := newNSFx(t)
		b := f.b
		quickActs(t)
		fakeVolumes(t, b, b.barrier.DeriveKey)
		f.deps[fxShop] = []string{"dev"}
		f.setMeta(fxShop, "dev", func(m *nsMeta) { m.State = nsSeeded })
		b.SweepNamespaces()
		download := has(t, b, "a download", f.keys(fxShop, "dev", "files"), fxShop, "filesystem")
		f.deps[fxShop] = nil
		_, err := b.DropDeploymentData(fxShop, "dev", false)
		download.Release()
		if err == nil || f.meta(fxShop, "dev").Busy != nsRemoving {
			t.Fatalf("a removal with the data in use: %v, %+v", err, f.meta(fxShop, "dev"))
		}
		if back {
			f.deps[fxShop] = []string{"dev"}
		}
		b.lookAtNamespaces(time.Now().Add(nsSweepLook))
		if there := exists(f.nsRoot(fxShop, "dev")); there != back {
			t.Fatalf("added again %v: its data is there after the next look: %v", back, there)
		}
		if back {
			f.deps[fxShop] = nil
			b.SweepMoved()
			if m := f.meta(fxShop, "dev"); m.Orphaned == "" || m.Busy != "" {
				t.Errorf("the tile is away: %+v, want it marked and kept", m)
			}
		}
	}
}

// covers D127t — a removal that meets a sweep waits for it. Refused, it would leave
// the data that somebody asked to erase, marked, to go in 14 days.
func TestARemovalWaitsForASweep(t *testing.T) {
	f := newNSFx(t)
	f.setMeta(fxShop, "dev", func(m *nsMeta) { m.State = nsSeeded })
	for _, c := range []struct {
		held string
		gone bool
	}{{nsRestoring, false}, {nsSweeping, true}} {
		release, err := f.b.holdNS(nsOf(fxShop, "dev"), c.held)
		if err != nil {
			t.Fatal(err)
		}
		if c.gone {
			time.AfterFunc(20*time.Millisecond, release)
		}
		gone, err := f.b.DropDeploymentData(fxShop, "dev", false)
		if gone != c.gone || (err == nil) != c.gone || exists(f.nsRoot(fxShop, "dev")) == c.gone {
			t.Errorf("while it is %s: deleted %v, %v", c.held, gone, err)
		}
		if !c.gone {
			release()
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
	runs = b.sweeps.runs
	look("what was marked, once more", 1, true)
	up := timeOf(t, f.meta(fxShop, "dev").Orphaned).Add(nsOrphanGrace) // two weeks later nobody claims it still
	b.lookAtNamespaces(up.Add(-time.Second))
	if n := b.sweeps.runs - runs; n != 0 || !exists(f.nsRoot(fxShop, "dev")) {
		t.Errorf("a second before its time is up: %d sweeps, its data there: %v", n, exists(f.nsRoot(fxShop, "dev")))
	}
	b.lookAtNamespaces(up)
	if n := b.sweeps.runs - runs; n != 1 || exists(f.nsRoot(fxShop, "dev")) {
		t.Errorf("when its time is up: %d sweeps, its data there: %v", n, exists(f.nsRoot(fxShop, "dev")))
	}
}

// covers D127t — a deployment record that can't be used (damaged, or written by
// a newer xbind before somebody went back) names no deployment, the one people
// use neither. Their data waits for it, however long; once the record is cleared
// it is nobody's.
func TestTheDataOfARecordThatCantBeUsedWaits(t *testing.T) {
	f := newNSFx(t)
	b, held := f.b, false
	b.RecordHeld = func(tile string) bool { return held && tile == fxShop }
	f.deps[fxShop], f.primary[fxShop] = []string{"live"}, "live"
	f.setMeta(fxShop, "live", func(m *nsMeta) { m.State = nsSeeded })
	b.SweepNamespaces()
	f.deps[fxShop], f.primary[fxShop], held = nil, "", true
	b.SweepMoved()
	b.lookAtNamespaces(time.Now().Add(2 * nsOrphanGrace))
	if !exists(f.nsRoot(fxShop, "live")) || f.meta(fxShop, "live").Orphaned != "" {
		t.Fatalf("while the record can't be used: %+v", f.meta(fxShop, "live"))
	}
	f.deps[fxShopAdmin] = []string{"live"} // a tile of the scope removes its own of the name: not the last one that may have it
	if dropped, err := b.DropDeploymentData(fxShopAdmin, "live", true); dropped || err != nil {
		t.Errorf("another tile's removal would take it: %v %v", dropped, err)
	}
	f.deps[fxShopAdmin] = nil
	b.SweepNamespaces()
	held = false
	b.SweepMoved()
	if f.meta(fxShop, "live").Orphaned == "" {
		t.Error("the record is cleared, and no sweep marks what it stood for")
	}
}

func timeOf(t *testing.T, stamp string) time.Time {
	t.Helper()
	at, err := time.Parse(time.RFC3339, stamp)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

// look is the clock's look at when: how many sweeps it caused, and what each
// partition says then.
func (f *sweepFx) look(when time.Time) string {
	f.t.Helper()
	was := f.b.sweeps.runs
	f.b.lookAtNamespaces(when)
	return fmt.Sprint(f.b.sweeps.runs-was, ": ", f.marks())
}

// after is a look d after the last sweep began: how many sweeps it caused.
func (f *sweepFx) after(d time.Duration) int {
	was := f.b.sweeps.runs
	f.b.lookAtNamespaces(f.b.sweeps.last.Add(d))
	return f.b.sweeps.runs - was
}

// up is when the time of id's mark is up: its namespace's, or its record's
// when it has no namespace.
func (f *sweepFx) up(id nsID) time.Time {
	f.t.Helper()
	m, _, _ := f.b.readNS(id)
	rec, _, _ := readPartitionRecordAt(f.recordDir(id))
	return timeOf(f.t, cmp.Or(m.Orphaned, rec.Orphaned)).Add(partitionRetention)
}

func (f *sweepFx) recordDir(id nsID) string {
	f.t.Helper()
	dir, err := f.b.partitionRecordDir(id.scope, id.dep, id.pkey)
	if err != nil {
		f.t.Fatal(err)
	}
	return dir
}

const year = 365 * 24 * time.Hour

// covers PD-26 — what only time decides comes with the clock, when it is
// decided: a removed tile's data goes once its time is up, and no look before
// that or after it sweeps. Where nothing is marked, none ever does.
func TestTheClockSweepsWhenAMarksTimeIsUp(t *testing.T) {
	f := newSweepFx(t)
	if got, want := f.look(time.Now().Add(100*year)), "0: "+each("-"); got != want {
		t.Fatalf("nothing is marked, a hundred years later: %s, want %s", got, want)
	}
	if err := os.RemoveAll(filepath.Join(f.root, "apps", "docs")); err != nil {
		t.Fatal(err)
	}
	f.save()
	f.save()
	if m := f.marks(); m != each(orphanTileRemoved) {
		t.Fatalf("the removed tile's partitions: %q", m)
	}
	up := f.up(f.ids[0])
	for _, c := range []struct {
		when time.Time
		want string
	}{
		{up.Add(-partitionRetention / 2), "0: " + each(orphanTileRemoved)},
		{up.Add(-time.Second), "0: " + each(orphanTileRemoved)},
		{up, "1: " + each("gone")},
		{up.Add(year), "0: " + each("gone")},
	} {
		if got := f.look(c.when); got != c.want {
			t.Errorf("%v after its time is up: %s, want %s", c.when.Sub(up), got, c.want)
		}
	}
}

// covers PD-26 — what a deleted person had is marked at that moment, without a
// sweep, and goes when its time is up: a namespace (its record may be lost), a
// record (who has only a schedule in a tile has no namespace), or both.
func TestWhatADeletedPersonHadGoesInTime(t *testing.T) {
	for _, c := range []struct{ has, marked string }{
		{"both", orphanUserDeleted + " " + orphanUserDeleted}, {"a namespace", orphanUserDeleted + " gone"}, {"a record", "gone " + orphanUserDeleted},
	} {
		f := newSweepFx(t)
		carol := f.ids[1]
		ns, err := f.b.nsDir(carol)
		if c.has == "a namespace" {
			err = os.RemoveAll(f.recordDir(carol))
		} else if c.has == "a record" && err == nil {
			err = os.RemoveAll(ns)
		}
		if err != nil {
			t.Fatal(err)
		}
		f.b.PartitionUserDeleted("carol", "uid-carol")
		if m := f.marks(); m != "- - "+c.marked {
			t.Fatalf("%s: marked %q, want %q", c.has, m, "- - "+c.marked)
		}
		up := f.up(carol)
		once, before, then := f.look(time.Now()), f.look(up.Add(-time.Second)), f.look(up)
		if once[:1] != "1" || before[:1] != "0" || then != "1: - - gone gone" {
			t.Errorf("%s: at the next look: %s; a second before its time is up: %s; then: %s", c.has, once, before, then)
		}
	}
}

// covers PD-26 — what a deleted person had goes though their deletion could mark
// none of it: xbind stopped right after the account was gone, or the tile was away
// (what it holds is marked for that then, and that mark goes when it is back).
func TestWhatADeletionCouldNotMarkIsFound(t *testing.T) {
	for _, away := range []bool{false, true} {
		f := newSweepFx(t)
		partitionUIDSeam = (*Broker).storedPartitionUID // (partFx puts it back)
		uid, err := f.b.Users.EnsureUID("bob", "")
		id := partNS("apps/docs", util.MainDeployment, util.PartitionKey("bob", uid))
		if err == nil {
			err = f.b.notePartitionNS(id, nsPartition{User: "bob", UID: uid})
		}
		if err == nil {
			err = f.b.notePartition(partTarget{tile: "apps/docs", dep: util.MainDeployment, pkey: id.pkey, user: "bob", uid: uid}, false)
		}
		if err != nil {
			t.Fatal(err)
		}
		f.ids = []nsID{id}
		if away {
			if err := os.RemoveAll(filepath.Join(f.root, "apps", "docs")); err != nil {
				t.Fatal(err)
			}
			f.save()
		}
		if _, err := f.b.Users.Delete("bob"); err != nil {
			t.Fatal(err)
		}
		if away {
			f.b.PartitionUserDeleted("bob", uid)
			f.write(map[string]string{"apps/docs/xbin.json": partFxFiles["apps/docs/xbin.json"], "apps/docs/scope.json": partFxFiles["apps/docs/scope.json"]})
			f.save()
		} else {
			f.b.SweepNamespaces() // …at xbind's next start
		}
		f.save()
		f.save()
		if m, want := f.marks(), orphanUserDeleted+" "+orphanUserDeleted; m != want {
			t.Fatalf("the tile was away %v: %q, want %q", away, m, want)
		}
		if got := f.look(f.up(id)); got != "1: gone gone" {
			t.Errorf("the tile was away %v, 30 days later: %s", away, got)
		}
	}
}

// covers D127t — an act on a person's partition that ends between a sweep's two
// questions, what the partition says of itself and who holds it, is no crash:
// taken for one, the partition would be partial, for its person to reset.
func TestAnActThatEndsMeanwhileIsNoCrash(t *testing.T) {
	f := newSweepFx(t)
	id := f.ids[0]
	ns, err := f.b.nsDir(id)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(ns, nsMetaFile)
	after, err := os.ReadFile(p)
	if err == nil {
		err = os.Remove(p)
	}
	if err == nil {
		err = syscall.Mkfifo(p, 0o600) // so that the test says when the sweep has read it
	}
	if err != nil {
		t.Fatal(err)
	}
	swept := make(chan error, 1)
	go func() { swept <- f.b.sweepPartitionOne(id, time.Now()) }()
	w, err := os.OpenFile(p, os.O_WRONLY, 0)
	if err == nil {
		_, err = w.WriteString(strings.Replace(string(after), "{", `{"busy":"`+nsRestoring+`",`, 1)) // the act is under way …
	}
	if err == nil {
		err = os.Remove(p)
	}
	if err == nil {
		err = os.WriteFile(p, after, 0o600) // … and over before the sweep has read to the end
	}
	if err != nil {
		t.Fatal(err)
	}
	w.Close()
	if err := <-swept; err != nil {
		t.Fatal(err)
	}
	if m, _, err := f.b.readNS(id); err != nil || m.State == nsPartial {
		t.Errorf("a whole act was taken for a crash: %+v %v", m, err)
	}
}

// However many times are up one after another, the clock sweeps for them once
// a day at most.
func TestTheClockTakesMarksTogether(t *testing.T) {
	f := newSweepFx(t)
	f.b.PartitionUserDeleted("carol", "uid-carol")
	up, gone := f.up(f.ids[1]), orphanUserDeleted
	stamp := nowStamp(up.Add(time.Hour - partitionRetention)) // alice an hour after her
	f.b.orphanPartitionNS(f.ids[0], orphanUserDeleted, stamp)
	f.b.markPartitionRecord(partitionDirOf{dir: f.recordDir(f.ids[0])}, orphanUserDeleted, stamp)
	for _, c := range []struct {
		after time.Duration
		want  string
	}{
		{0, "1: " + gone + " " + gone + " gone gone"},
		{time.Hour, "0: " + gone + " " + gone + " gone gone"},
		{nsSweepRest - time.Second, "0: " + gone + " " + gone + " gone gone"},
		{nsSweepRest, "1: " + each("gone")},
		{year, "0: " + each("gone")},
	} {
		if got := f.look(up.Add(c.after)); got != c.want {
			t.Errorf("%v after the first one's time is up: %s, want %s", c.after, got, c.want)
		}
	}
}

// covers PD-26 — nothing of a paused tile is deleted before a manager decided,
// though its time is up: no clock sweeps for it meanwhile, and once the tile
// runs again it goes.
func TestAPausedTilesMarksWaitForTheDecision(t *testing.T) {
	f := newSweepFx(t)
	f.b.PartitionUserDeleted("carol", "uid-carol")
	up, kept := f.up(f.ids[1]), "- - "+orphanUserDeleted+" "+orphanUserDeleted
	docs := partFxFiles["apps/docs/xbin.json"]
	f.write(map[string]string{"apps/docs/xbin.json": strings.Replace(docs, `"partition":["user","global"],`, "", 1)})
	f.rescan()
	if st, _, _ := f.state("apps/docs"); st != registry.PartitionPending {
		t.Fatalf("apps/docs is %s, want pending", st)
	}
	for _, c := range []struct {
		what string
		when time.Time
		want string
	}{
		{"the pause", up.Add(-time.Hour), "1: " + kept},
		{"its time is up", up.Add(nsSweepRest), "1: " + kept},
		{"a year later", up.Add(year), "0: " + kept},
	} {
		if got := f.look(c.when); got != c.want {
			t.Errorf("%s: %s, want %s", c.what, got, c.want)
		}
	}
	f.write(map[string]string{"apps/docs/xbin.json": docs})
	f.rescan()
	if got, want := f.look(up.Add(year)), "1: - - gone gone"; got != want {
		t.Errorf("once it was decided: %s, want %s", got, want)
	}
}

// What could not be read is read again soon: what it says, a mark perhaps, is
// not known until then.
func TestWhatASweepCouldNotReadIsReadAgain(t *testing.T) {
	f := newSweepFx(t)
	ns, err := f.b.nsDir(f.ids[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(ns, nsMetaFile), filepath.Join(f.recordDir(f.ids[0]), partRecordFile), filepath.Dir(ns),
		filepath.Join(f.root, "data", "resources-enc", deploymentsLevel)} {
		aside := filepath.Join(f.root, "aside")
		had := os.Rename(p, aside) == nil
		if fi, err := os.Stat(aside); had && err == nil && !fi.IsDir() { // in a file's place a directory, in a directory's a file
			err = os.Mkdir(p, 0o700)
		} else {
			err = os.WriteFile(p, nil, 0o600)
		}
		if err != nil {
			t.Fatal(err)
		}
		f.b.SweepNamespaces()
		if n := f.after(nsSweepAgain); n != 1 || f.b.sweeps.over != 2 {
			t.Errorf("%s can't be read: %d sweeps after a minute, %d in a row left something; want 1 and 2", p, n, f.b.sweeps.over)
		}
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
		if had {
			if err := os.Rename(aside, p); err != nil {
				t.Fatal(err)
			}
		}
		if n, rest := f.after(2*nsSweepAgain), f.after(year); n != 1 || rest != 0 || f.marks() != each("-") {
			t.Errorf("%s is there again: %d sweeps two minutes later and %d after that; want 1 and 0; %s", p, n, rest, f.marks())
		}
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
		if a, z := f.after(wait-time.Second), f.after(wait); a != 0 || z != 1 {
			t.Errorf("%d sweeps before %v, %d after; want 0 and 1", a, wait, z)
		}
		wait *= 2
	}
	release()
	if n := f.after(wait); n != 1 || orphan() != orphanTileRemoved || b.sweeps.over != 0 {
		t.Errorf("once the act was over: %d sweeps, %q, %d tries more", n, orphan(), b.sweeps.over)
	}
	b.SweepNamespaces()
	b.sweeps.over = 200
	if a, z := f.after(nsSweepRest-time.Second), f.after(nsSweepRest); a != 0 || z != 1 {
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

// Nor for the sweep that a save caused, where that takes long: it goes on beside
// them, alone, and the end of xbind waits for it.
func TestALongSweepGoesOnBesideTheSaves(t *testing.T) {
	f := newSweepFx(t)
	b := f.b
	sweepBeside = time.Millisecond
	dir, _ := b.nsDir(f.ids[0])
	slow := filepath.Join(dir, nsMetaFile)
	was, pipe := slow+".was", filepath.Join(f.root, "pipe")
	err := errors.Join(syscall.Mkfifo(pipe, 0o600), os.Rename(slow, was), os.Link(pipe, slow)) // whoever reads it waits, as for a drive that doesn't answer
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(f.root, "apps", "docs")); err != nil {
		t.Fatal(err)
	}
	b.StartNamespaceSweeps()
	runs := b.sweeps.runs
	f.rescan()
	for range 3 { // three batches of saves
		done := make(chan struct{})
		go func() { b.SweepMoved(); close(done) }()
		select {
		case <-done:
		case <-time.After(time.Minute):
			t.Fatal("the saves wait for it")
		}
	}
	w, err := os.OpenFile(pipe, os.O_WRONLY, 0) // (once it reads there)
	if err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() { b.StopNamespaceSweeps(); close(ended) }()
	for !b.sweeps.ending.Load() {
		time.Sleep(time.Millisecond)
	}
	if err := os.Rename(was, slow); err != nil {
		t.Fatal(err)
	}
	w.Close() // the drive answers
	<-ended
	if n := b.sweeps.runs - runs; n != 1 {
		t.Errorf("%d sweeps were at it, want one", n)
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
	f.b.SweepMoved() // the watch loop's last batch
	if m := f.marks(); m != each("-") {
		t.Errorf("swept after the end: %q", m)
	}
}

// One that is under way, a save's or the clock's, ends with the namespace it is
// at: no restart of xbind waits for the rest.
func TestASweepUnderWayEndsWithXbind(t *testing.T) {
	f := newSweepFx(t)
	uid, asked := partitionUIDSeam, 0
	t.Cleanup(func() { partitionUIDSeam = uid })
	partitionUIDSeam = func(*Broker, string) string { // all of it is somebody else's now, and at the first question xbind stops
		asked++
		f.b.sweeps.ending.Store(true)
		return "uid-other"
	}
	f.b.SweepNamespaces()
	if m := f.marks(); asked != 1 || strings.Count(m, orphanUserDeleted) != 1 {
		t.Errorf("%d namespaces and records were judged; %s; want one of each", asked, m)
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

// covers 06 §6 — a tile that comes back while its many partitions are purged
// keeps those that are still there.
func TestAPurgeEndsWhereTheTileComesBack(t *testing.T) {
	f := newSweepFx(t)
	if err := os.RemoveAll(filepath.Join(f.root, "apps", "docs")); err != nil {
		t.Fatal(err)
	}
	f.save()
	hooks := partitionDropHooks
	t.Cleanup(func() { partitionDropHooks = hooks })
	partitionDropHooks = append(slices.Clone(hooks), partitionDropHook{name: "back", drop: func(*Broker, string, string, string) error { // with the first one's end
		f.write(map[string]string{"apps/docs/xbin.json": partFxFiles["apps/docs/xbin.json"], "apps/docs/scope.json": partFxFiles["apps/docs/scope.json"]})
		f.rescan()
		return nil
	}})
	w := call(t, f.b.apiPartitionPurge, auth.Principal{Owner: true}, http.MethodPost, "/partitions/purge", `{"tile":"apps/docs"}`, nil)
	if m, want := f.marks(), "gone gone "+orphanTileRemoved+" "+orphanTileRemoved; m != want || !strings.Contains(w.Body.String(), "apps/docs is there again") {
		t.Errorf("after the purge: %q, want %q; it answered %s", m, want, w.Body)
	}
}

// The end of xbind doesn't wait for good for a sweep that removes a namespace on a
// slow drive: what comes after it would be cut short.
func TestTheEndWaitsForNoLongSweep(t *testing.T) {
	defer func(d time.Duration) { sweepEnds = d }(sweepEnds)
	sweepEnds = time.Millisecond
	b := &Broker{}
	b.sweeps.stop, b.sweeps.done = make(chan struct{}), make(chan struct{}) // (the sweep doesn't come back)
	ended := make(chan struct{})
	go func() { b.StopNamespaceSweeps(); close(ended) }()
	select {
	case <-ended:
	case <-time.After(time.Minute):
		t.Fatal("it waits for the sweep")
	}
}
