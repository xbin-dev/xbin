package resenc_test

// view_test.go: views that are one caller's alone, over the stand-in (use_test.go
// has the rig).

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/resenc"
)

// Probe mounts a volume of its own and leaves nothing of it; its error is what
// a tile's mount would say.
func TestProbe(t *testing.T) {
	r := newRig(t)
	root := filepath.Dir(filepath.Dir(r.MountDir("", "")))
	for _, single := range []bool{false, true} {
		var seen resenc.View
		r.k.Fail = func(v resenc.View) error { seen = v; return nil }
		if err := r.Probe(single); err != nil || seen.SingleTenant != single || filepath.Dir(seen.Dir) != filepath.Clean(r.MountDir("", "")) {
			t.Errorf("single-tenant %v: %v, mounted %+v", single, err, seen)
		}
		if err := r.Probe(single); err != nil { // and again
			t.Error(err)
		}
	}
	no := errors.New("fusermount3: mount failed: Permission denied")
	r.k.Fail = func(resenc.View) error { return no }
	if err := r.Probe(false); !errors.Is(err, no) {
		t.Errorf("a server that allows no mount: %v", err)
	}
	for _, left := range []string{"resenc-probe", "resenc/.probe"} {
		if _, err := os.Lstat(filepath.Join(root, left)); err == nil {
			t.Errorf("%s stays", left)
		}
	}
	if len(r.Mounts()) != 0 || len(r.k.MountedUnder(root)) != 0 {
		t.Errorf("mounted: %v", r.k.MountedUnder(root))
	}
}

// views are a deleted tile's volume, ready to be looked at, and MountView of it
// at one place.
func (r *rig) views(v resenc.Volume, at string) (view func() func() error) {
	r.t.Helper()
	r.use(resenc.Volume{Label: key(v), ScopeKey: v.ScopeKey, Name: v.Name}, "apps/x").Drop()
	return func() func() error {
		r.t.Helper()
		done, err := r.MountView(key(v), r.CipherDir(v.ScopeKey, v.Name), at)
		if err != nil {
			r.t.Fatal(err)
		}
		return done
	}
}

// Two downloads of a deleted tile at once: both read its volume to the end, in
// one view that the last one takes down. The place is another volume's in a
// download of one person's part, who gets an error there and nobody else's
// files.
func TestAViewForTwo(t *testing.T) {
	r := newRig(t)
	at := filepath.Join(t.TempDir(), "view")
	view, other := r.views(db, at), r.views(files, at)
	first, second := view(), view()
	reads, err := r.k.Bind(at)
	if err != nil {
		t.Fatal(err)
	}
	if done, err := r.MountView(key(files), r.CipherDir(files.ScopeKey, files.Name), at); err == nil {
		t.Errorf("another volume's view at the same place: %v", done())
	}
	if err := first(); err != nil || reads.Write() != nil || !r.k.Mounted(at) {
		t.Errorf("the first one is done, %v: the second one reads %v, mounted %v", err, reads.Write(), r.k.Mounted(at))
	}
	reads.Close()
	if err := second(); err != nil || r.k.Mounted(at) || r.Count() != 0 {
		t.Errorf("both are done: %v, mounted %v, %d views", err, r.k.Mounted(at), r.Count())
	}
	// one that stayed until the idle pass took it is in nobody's way
	third := view()
	closed, err := r.k.OpenFile(at)
	if err != nil {
		t.Fatal(err)
	}
	defer resenc.SetGraces(0, 0)()
	if third() == nil {
		t.Fatal("it was taken down under who has it open")
	}
	closed()
	r.CloseIdle(r.later(time.Hour))
	if err := other()(); err != nil {
		t.Errorf("another volume's view at the place, once it is free: %v", err)
	}
}

// A deleted tile's view that couldn't be taken down, because a program on the
// host had it open, is there for the next one: never two gocryptfs on one
// ciphertext, and a seal still finds it.
func TestAViewForOneThatStayed(t *testing.T) {
	defer resenc.SetGraces(0, 0)()
	r := newRig(t)
	at := filepath.Join(t.TempDir(), "view")
	view := r.views(db, at)
	mounts := r.k.Mounts()
	done := view()
	closed, err := r.k.OpenFile(at)
	if err != nil {
		t.Fatal(err)
	}
	if done() == nil || !r.k.Mounted(at) {
		t.Fatal("it was taken down under who has it open")
	}
	if done = view(); r.k.Mounts() != mounts+1 {
		t.Errorf("mounted %d times", r.k.Mounts()-mounts)
	}
	closed()
	if err := done(); err != nil || r.k.Mounted(at) {
		t.Errorf("once it is free: %v, mounted %v", err, r.k.Mounted(at))
	}
	done = view()
	if closed, err = r.k.OpenFile(at); err != nil || done() == nil {
		t.Fatal("it was taken down under who has it open", err)
	}
	r.k.Sealing(true)
	if err := r.UnmountAll(); err != nil || r.k.Mounted(at) || r.k.Serves(r.CipherDir(db.ScopeKey, db.Name)) {
		t.Errorf("a seal: %v, mounted %v", err, r.k.Mounted(at))
	}
	closed()
}
