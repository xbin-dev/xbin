package tiledelete

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func write(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, body := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func exists(root, rel string) bool {
	_, err := os.Lstat(filepath.Join(root, filepath.FromSlash(rel)))
	return err == nil
}

func newRecord(t *testing.T, a *Area, tile string) *Record {
	t.Helper()
	id, err := NewID(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	r := &Record{Schema: Schema, ID: id, Tile: tile, State: Deleting, At: time.Now().UTC(), Holds: []string{HoldRel(Dir, id)}}
	unlock := a.Lock(id)
	defer unlock()
	if err := a.Create(r); err != nil {
		t.Fatal(err)
	}
	return r
}

// covers D351 — ids are fresh and shaped, never a path's; a record round
// trips; a later schema is refused for every act.
func TestRecordIDsAndRoundTrip(t *testing.T) {
	seen := map[string]bool{}
	for range 20 { // (of 1,000 with 32 random bits two are the same once in 8,600 runs; Create refuses the second)
		id, err := NewID(time.Now())
		if err != nil || !ValidID(id) || seen[id] {
			t.Fatalf("id %q (%v)", id, err)
		}
		seen[id] = true
	}
	for _, bad := range []string{"", "apps/x", "../d20261216T000000Z-00000000", "d20261216T000000Z-0000000g", "d20261216T000000Z-00000000/x"} {
		if ValidID(bad) {
			t.Errorf("%q passes as an id", bad)
		}
	}
	a := &Area{Root: t.TempDir()}
	r := newRecord(t, a, "apps/x")
	got, err := a.Load(r.ID)
	if err != nil || got.Tile != "apps/x" || got.State != Deleting {
		t.Fatalf("load: %+v %v", got, err)
	}
	got.Schema = Schema + 1
	if err := a.Save(got); err == nil {
		t.Error("a later schema was saved")
	}
	if _, err := a.Load("d20000101T000000Z-00000000"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a missing record: %v", err)
	}
}

// covers D351 — a mover never leaves the workspace: a planted link on the
// way (in the store's path or the holding root's), a ".." path, an
// absolute one, a move into the area from inside it, out of it to inside
// it, or over something there, are each refused and move nothing.
func TestMoverStaysInside(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	write(t, root, map[string]string{
		"data/vault/k.json":         "secret",
		"apps/x/index.html":         "x",
		"data/prefs/u/k.json":       "p",
		"data/deleted/d1/keep.json": "",
	})
	write(t, outside, map[string]string{"victim": "v"})
	// a link where a parent of a store should be
	if err := os.Symlink(outside, filepath.Join(root, "data", "linked")); err != nil {
		t.Fatal(err)
	}
	m := Mover{Root: root, Holds: []string{"data/deleted/d20261216T000000Z-00000001"}}
	h := m.Holds[0]
	for _, c := range []struct{ name, from, to string }{
		{"a link on the way to the store", "data/linked/victim", TreeRel(h, "data/linked/victim")},
		{"a link on the way to the destination", "data/vault/k.json", "data/linked/x"},
		{"dot-dot", "data/vault/../../" + filepath.Base(outside) + "/victim", TreeRel(h, "x")},
		{"dot-dot in the destination", "data/vault/k.json", h + "/tree/../../../../escape"},
		{"absolute", outside + "/victim", TreeRel(h, "x")},
		{"from inside the area", TreeRel(h, "a"), TreeRel(h, "b")},
		{"into another record's root", "data/vault/k.json", "data/deleted/d1/x"},
		{"outside every holding root", "data/vault/k.json", "data/vault/k2.json"},
	} {
		if moved, err := m.In(c.from, c.to); err == nil || moved {
			t.Errorf("%s: moved=%v err=%v", c.name, moved, err)
		}
	}
	if !exists(outside, "victim") || !exists(root, "data/vault/k.json") {
		t.Fatal("something moved")
	}
	// the holding root itself reached through a link: refused
	linkRoot := Mover{Root: root, Holds: []string{"data/linked/d20261216T000000Z-00000002"}}
	if _, err := linkRoot.In("data/vault/k.json", TreeRel(linkRoot.Holds[0], "data/vault/k.json")); err == nil {
		t.Error("a holding root behind a link was used")
	}
	// a move that works, then back; over something there: refused
	to := TreeRel(h, "data/vault/k.json")
	if moved, err := m.In("data/vault/k.json", to); !moved || err != nil {
		t.Fatalf("in: %v %v", moved, err)
	}
	if moved, err := m.In("data/vault/k.json", to); moved || err != nil {
		t.Fatalf("again, nothing there: %v %v", moved, err)
	}
	write(t, root, map[string]string{"data/vault/k.json": "a new tile's"})
	if moved, err := m.Out(to, "data/vault/k.json"); moved || !errors.Is(err, ErrTaken) {
		t.Fatalf("out over a new file: %v %v", moved, err)
	}
	if moved, err := m.Out(to, TreeRel(h, "elsewhere")); moved || err == nil {
		t.Fatal("out into the area itself")
	}
	if err := os.Remove(filepath.Join(root, "data", "vault", "k.json")); err != nil {
		t.Fatal(err)
	}
	if moved, err := m.Out(to, "data/vault/k.json"); !moved || err != nil {
		t.Fatalf("out: %v %v", moved, err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "data", "vault", "k.json")); string(b) != "secret" {
		t.Fatalf("back: %q", b)
	}
}

// covers D351 — a link planted AFTER the mover looked cannot take the move
// anywhere: a sandbox that writes a tile's parent swaps it for a link to a
// directory outside the workspace (or to another directory of it) between
// the checks and the rename. What moves is the entry of the directory that
// was checked — or nothing — and never the victim's; and a destination
// that appears meanwhile is never replaced.
func TestMoverRenameIsNotRaced(t *testing.T) {
	t.Cleanup(func() { testBeforeRename = nil })
	hold := "data/deleted/d20261216T000000Z-00000003"
	for _, c := range []struct {
		name string
		// swap is what the sandbox does once the mover has looked
		swap func(t *testing.T, root, outside string)
	}{
		{"the store's parent becomes a link out of the workspace", func(t *testing.T, root, outside string) {
			mv(t, filepath.Join(root, "apps"), filepath.Join(root, "apps.real"))
			if err := os.Symlink(outside, filepath.Join(root, "apps")); err != nil {
				t.Fatal(err)
			}
		}},
		{"the store's parent becomes a link to another directory of the workspace", func(t *testing.T, root, _ string) {
			mv(t, filepath.Join(root, "apps"), filepath.Join(root, "apps.real"))
			if err := os.Symlink(filepath.Join(root, "other"), filepath.Join(root, "apps")); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			root, outside := t.TempDir(), t.TempDir()
			write(t, root, map[string]string{"apps/x/index.html": "the tile's", "other/x/index.html": "a neighbour's"})
			write(t, outside, map[string]string{"x/index.html": "the victim's"})
			m := Mover{Root: root, Holds: []string{hold}}
			testBeforeRename = func() { c.swap(t, root, outside) }
			moved, err := m.In("apps/x", TreeRel(hold, "apps/x"))
			testBeforeRename = nil
			if read(t, outside, "x/index.html") != "the victim's" || read(t, root, "other/x/index.html") != "a neighbour's" {
				t.Fatalf("the swap took the move elsewhere (moved=%v err=%v)", moved, err)
			}
			// the directory that was checked gave up its entry, wherever its
			// name went — or nothing moved; never anything else's
			if moved {
				if got := read(t, root, TreeRel(hold, "apps/x")+"/index.html"); got != "the tile's" {
					t.Fatalf("what was held: %q", got)
				}
				if exists(root, "apps.real/x") {
					t.Fatal("moved, and still there")
				}
			} else if read(t, root, "apps.real/x/index.html") != "the tile's" {
				t.Fatalf("nothing moved, and the tile is gone (err=%v)", err)
			}
		})
	}
	// a destination that appears after the look is never replaced
	root := t.TempDir()
	write(t, root, map[string]string{"apps/x/index.html": "held"})
	m := Mover{Root: root, Holds: []string{hold}}
	if moved, err := m.In("apps/x", TreeRel(hold, "apps/x")); !moved || err != nil {
		t.Fatalf("in: %v %v", moved, err)
	}
	testBeforeRename = func() {
		if err := os.Mkdir(filepath.Join(root, "apps", "x"), 0o755); err != nil { // an EMPTY directory: plain rename(2) would replace it
			t.Fatal(err)
		}
	}
	moved, err := m.Out(TreeRel(hold, "apps/x"), "apps/x")
	testBeforeRename = nil
	if moved || !errors.Is(err, ErrTaken) {
		t.Fatalf("out over a directory that appeared: moved=%v err=%v", moved, err)
	}
	if read(t, root, TreeRel(hold, "apps/x")+"/index.html") != "held" {
		t.Fatal("the held tile left its record")
	}
}

func mv(t *testing.T, a, b string) {
	t.Helper()
	if err := os.Rename(a, b); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, root, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return "<" + err.Error() + ">"
	}
	return string(b)
}

// covers D351 — a state change is compare-and-set under the record's lock:
// of N acts racing to take a deleted record into restoring, exactly one
// wins, and the others are told the state it is in.
func TestTransitionIsCompareAndSet(t *testing.T) {
	a := &Area{Root: t.TempDir()}
	r := newRecord(t, a, "apps/x")
	if _, err := a.Transition(r.ID, []State{Deleting}, func(r *Record) error { r.State = Deleted; return nil }); err != nil {
		t.Fatal(err)
	}
	var wins atomic.Int32
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := a.Transition(r.ID, []State{Deleted}, func(r *Record) error { r.State = Restoring; return nil })
			var es *ErrState
			switch {
			case err == nil:
				wins.Add(1)
			case errors.As(err, &es) && es.State == Restoring:
			default:
				t.Errorf("a loser's error: %v", err)
			}
		}()
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatalf("%d acts won", wins.Load())
	}
	got, _ := a.Load(r.ID)
	if got.State != Restoring {
		t.Fatalf("state %s", got.State)
	}
}

// covers D351 — a rolled-back record goes only when it holds nothing but
// its skeleton, its record file and the copies named; anything else keeps
// it, said.
func TestRemoveRolledBack(t *testing.T) {
	root := t.TempDir()
	a := &Area{Root: root}
	r := newRecord(t, a, "apps/x")
	h := r.Holds[0]
	write(t, root, map[string]string{h + "/kv.db": "copy"})
	if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(TreeRel(h, "data/vault"))), 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, root, map[string]string{TreeRel(h, "data/vault/left.json"): "still held"})
	if err := a.RemoveRolledBack(r, []string{h + "/kv.db"}); err == nil {
		t.Fatal("a record holding a store was removed")
	}
	if !exists(root, TreeRel(h, "data/vault/left.json")) || !exists(root, h+"/"+RecordFile) {
		t.Fatal("something went")
	}
	if err := os.Remove(filepath.Join(root, filepath.FromSlash(TreeRel(h, "data/vault/left.json")))); err != nil {
		t.Fatal(err)
	}
	if err := a.RemoveRolledBack(r, []string{h + "/kv.db"}); err != nil {
		t.Fatal(err)
	}
	if exists(root, h) {
		t.Fatal("the record stayed")
	}
	// a record naming a holding root that isn't its own is refused
	r2 := newRecord(t, a, "apps/y")
	r2.Holds = append(r2.Holds, "data/vault")
	if err := a.RemoveRolledBack(r2, nil); err == nil || !exists(root, "data") {
		t.Fatal("a foreign holding root was accepted")
	}
}

func TestDeviceProbe(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{"data/x": ""})
	d1, ok1 := Device(root, "data")
	d2, ok2 := Device(root, "data/deleted/d/tree/apps/x") // nothing yet: its nearest existing directory
	if !ok1 || !ok2 || d1 != d2 {
		t.Fatalf("%v %v %v %v", d1, ok1, d2, ok2)
	}
	if _, ok := Device(root, "../x"); ok {
		t.Fatal("a path outside")
	}
	if dev, ok := Device(root, "/dev/shm"); ok && dev != 0 {
		t.Fatal("an absolute path")
	}
}
