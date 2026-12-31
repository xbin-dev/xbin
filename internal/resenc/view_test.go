package resenc_test

// view_test.go: views that are one caller's alone, over the stand-in (use_test.go
// has the rig).

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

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

// A deleted tile's view that couldn't be taken down, because a program on the
// host had it open, is taken down before the next one is mounted there: never
// two gocryptfs on one ciphertext, and a seal still finds the first.
func TestAViewForOneThatStayed(t *testing.T) {
	defer resenc.SetGraces(0, 0)()
	r := newRig(t)
	r.use(resenc.Volume{Label: key(db), ScopeKey: db.ScopeKey, Name: db.Name}, "apps/x").Drop()
	at := filepath.Join(t.TempDir(), "view")
	view := func() func() error {
		t.Helper()
		_, done, err := r.MountView(key(db), r.CipherDir("apps~x", "db"), at)
		if err != nil {
			t.Fatal(err)
		}
		return done
	}
	done := view()
	closed, err := r.k.OpenFile(at)
	if err != nil {
		t.Fatal(err)
	}
	if done() == nil || !r.k.Mounted(at) {
		t.Fatal("it was taken down under who has it open")
	}
	r.k.Sealing(true) // who has it open loses it: that is meant
	if done = view(); done() != nil || r.k.Mounted(at) {
		t.Error("the next one stays")
	}
	closed()
}
