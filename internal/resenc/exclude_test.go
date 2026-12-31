package resenc_test

// exclude_test.go: an act has volumes for itself, each rule by itself, over the
// stand-in (use_test.go has the rig).

import (
	"errors"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/resenc"
)

// An act and a use at once: whichever counts or marks itself first, one of
// them sees the other. The act takes no view that somebody was told, and
// nobody is told one that an act has.
func TestActAndUseSeeEachOther(t *testing.T) {
	r := newRig(t)
	r.use(db, "somebody").Release() // it is up, so that the quick way is what is looked at
	// the use has counted itself and not looked yet: the act sees it
	h, err := r.Use(db, "apps/x", 0, func() error {
		_, err := r.Exclude([]string{"apps~x"}, "a reset", 0)
		if in := r.inUse(err); !slices.Equal(in.By, []string{"apps/x"}) || !errors.Is(err, resenc.ErrInUse) || errors.Is(err, resenc.ErrOtherMode) {
			t.Errorf("the act: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("an act that gave up is still in the way: %v", err)
	}
	h.Release()
	// the act has marked itself and found nobody: the use sees it
	r.once("act: nobody has it", func() {
		if _, err := r.Use(db, "apps/x", 0, nil); !errors.Is(err, resenc.ErrAct) || !strings.Contains(err.Error(), "a reset") {
			t.Errorf("a use while an act is at it: %v", err)
		}
	})
	done, err := r.Exclude([]string{"apps~x"}, "a reset", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Use(files, "apps/x", 0, nil); !errors.Is(err, resenc.ErrAct) {
		t.Errorf("a volume of the tile that was never made: %v", err)
	}
	if r.Mounted("apps~x", "db") || r.k.Serves(r.CipherDir("apps~x", "db")) {
		t.Error("the act has it, and it is mounted or served")
	}
	done()
	done()
	r.use(db, "apps/x").Release()
}

// The act waits for those who have the volume, and gets it as the last one
// lets go.
func TestActWaits(t *testing.T) {
	r := newRig(t)
	a, b := r.use(db, "apps/x"), r.use(files, "sandbox s1")
	got := make(chan error, 1)
	go func() {
		done, err := r.Exclude([]string{"apps~x"}, "a delete", time.Hour)
		if err == nil {
			defer done()
		}
		got <- err
	}()
	r.refusedBy(resenc.ErrAct) // it has marked itself: nobody new comes in
	a.Release()
	select {
	case err := <-got:
		t.Fatalf("the act didn't wait for the sandbox: %v", err)
	default:
	}
	b.Release()
	if err := <-got; err != nil {
		t.Fatal(err)
	}
}

// An act that comes while a volume is being mounted goes first: who was to get
// it steps back, and the act needn't wait for him.
func TestActBeforeAMountUnderWay(t *testing.T) {
	r := newRig(t)
	act := make(chan error, 1)
	r.once("use: mounted, nobody told", func() {
		go func() {
			done, err := r.Exclude([]string{"apps~x"}, "a reset", time.Hour)
			if err == nil {
				done()
			}
			act <- err
		}()
		for { // until it has marked itself
			if _, err := r.Use(files, "a request", 0, func() error { return errors.New("not yet") }); errors.Is(err, resenc.ErrAct) {
				return
			}
			runtime.Gosched()
		}
	})
	if _, err := r.Use(db, "a start", 0, nil); !errors.Is(err, resenc.ErrAct) {
		t.Errorf("the start: %v", err)
	}
	if err := <-act; err != nil {
		t.Errorf("the act: %v", err)
	}
}

// A view that a program on the host has open can't be taken down: the act says
// so, once, and nothing is touched.
func TestActOnAViewThatIsOpen(t *testing.T) {
	defer resenc.SetGraces(0, 0)()
	r := newRig(t)
	h := r.use(db, "apps/x")
	closed, err := r.k.OpenFile(h.Dir)
	if err != nil {
		t.Fatal(err)
	}
	h.Release()
	if _, err := r.Exclude([]string{"apps~x"}, "a reset", 0); err == nil || strings.Count(err.Error(), "nothing was touched") != 1 || !r.Mounted("apps~x", "db") {
		t.Errorf("the act: %v; mounted %v", err, r.Mounted("apps~x", "db"))
	}
	closed()
	done, err := r.Exclude([]string{"apps~x"}, "a reset", 0)
	if err != nil {
		t.Fatal(err)
	}
	done()
}

// Folders go by whole names, an act keeps another off what is its own, and
// everybody else's volumes stay as they are.
func TestActFolders(t *testing.T) {
	r := newRig(t)
	volumes := map[string]bool{"apps~x": true, "apps~xy": false, "apps~x~y": false, ".deployments/apps~x/dev/fs": false, ".partitions/apps~x/main/u-1/fs": false}
	for k := range volumes {
		r.use(resenc.Volume{Label: k, ScopeKey: k, Name: "db"}, "somebody").Release()
	}
	done, err := r.Exclude([]string{"apps~x"}, "a reset", 0)
	if err != nil {
		t.Fatal(err)
	}
	for k, taken := range volumes {
		if r.Mounted(k, "db") == taken {
			t.Errorf("%s: mounted %v while an act has apps~x", k, !taken)
		}
	}
	for _, f := range []string{"apps~x", "apps~x/db"} {
		if _, err := r.Exclude([]string{f}, "a backup's restore", 0); !errors.Is(err, resenc.ErrAct) || !strings.Contains(err.Error(), "a reset") {
			t.Errorf("a second act on %s: %v", f, err)
		}
	}
	both, err := r.Exclude([]string{".deployments/apps~x/dev", ".partitions/apps~x"}, "a copy", 0)
	if err != nil {
		t.Fatalf("an act on another namespace: %v", err)
	}
	if r.Mounted(".deployments/apps~x/dev/fs", "db") || r.Mounted(".partitions/apps~x/main/u-1/fs", "db") {
		t.Error("a volume deeper in the folder stays")
	}
	both()
	done()
	for _, f := range []string{"", ".", "/", "..", "apps~x/", "a/../b", "/etc"} {
		if _, err := r.Exclude([]string{f}, "an act", 0); err == nil {
			t.Errorf("an act on %q was let in", f)
		}
	}
}
