package resenc_test

// seal_test.go: every view ends, at a seal, as xbind stops, and at the boot
// after a kill, over the stand-in (use_test.go has the rig).

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/resenc/resenctest"
)

// A seal takes every view, from who has it and from who is just getting it,
// and nothing serves any of them when it answers. Afterwards volumes mount
// again; whoever lost his is told so, and lets go in his own time.
func TestSeal(t *testing.T) {
	defer resenc.SetGraces(0, 0)() // a sandbox keeps its bind
	r := newRig(t)
	h := r.use(db, "apps/x")
	b, err := r.k.Bind(h.Dir)
	if err != nil {
		t.Fatal(err)
	}
	closed, err := r.k.OpenFile(h.Dir) // a download: the plain unmount is refused
	if err != nil {
		t.Fatal(err)
	}
	r.k.Sealing(true)
	sealed := make(chan error, 1)
	r.once("use: mounted, nobody told", func() {
		waits := make(chan bool)
		r.once("seal: nobody is told a view any more", func() { close(waits) })
		go func() { sealed <- r.UnmountAll() }()
		<-waits
	})
	if _, err := r.Use(files, "a start", 0, nil); !errors.Is(err, resenc.ErrMeanwhile) {
		t.Errorf("a mount that a seal overtook: %v", err)
	}
	if err := <-sealed; err != nil {
		t.Fatal(err)
	}
	for _, v := range []resenc.Volume{db, files} {
		if r.Mounted(v.ScopeKey, v.Name) || r.k.Serves(r.CipherDir(v.ScopeKey, v.Name)) {
			t.Errorf("%s: mounted or served after the seal", key(v))
		}
	}
	if b.Write() == nil || !errors.Is(h.Err(), resenc.ErrMeanwhile) {
		t.Errorf("the sandbox writes on, or its hold doesn't say so: %v", h.Err())
	}
	if _, err := h.Root(); err == nil {
		t.Error("a view that is gone was opened")
	}
	r.k.Sealing(false)
	next := r.use(db, "apps/x")
	if _, err := h.Root(); !errors.Is(err, resenc.ErrMeanwhile) {
		t.Errorf("who lost his view opens the next one: %v", err)
	}
	// he goes by its path, so nobody takes it from him: he still counts
	if _, err := r.Use(single(db), "apps/x", 0, nil); !slices.Equal(r.inUse(err).By, []string{"apps/x"}) {
		t.Errorf("%v", err)
	}
	next.Release()
	if _, err := r.Use(single(db), "apps/x", 0, nil); !errors.Is(err, resenc.ErrOtherMode) {
		t.Errorf("the other mode while somebody from before the seal has it: %v", err)
	}
	b.Close()
	closed()
	h.Release()
	r.use(single(db), "apps/x").Release()
}

// A mount that takes longer than a seal waits (a disk that hangs) is an error
// of the seal's, and ends what it made as soon as it is through.
func TestAMountThatOutlivesTheSeal(t *testing.T) {
	defer resenc.SetSealWait(0)()
	r := newRig(t)
	r.once("use: mounted, nobody told", func() {
		if err := r.UnmountAll(); err == nil || !strings.Contains(err.Error(), key(db)) {
			t.Errorf("the seal: %v, want that %s is being mounted", err, key(db))
		}
	})
	if _, err := r.Use(db, "a start", 0, nil); !errors.Is(err, resenc.ErrMeanwhile) {
		t.Errorf("the start: %v", err)
	}
	if r.Mounted("apps~x", "db") || r.k.Serves(r.CipherDir("apps~x", "db")) {
		t.Error("what it mounted stays after the seal")
	}
}

// Close is a seal for good.
func TestCloseIsForGood(t *testing.T) {
	r := newRig(t)
	h := r.use(db, "apps/x")
	closed := make(chan bool)
	r.once("use: before the mount", func() {
		begun := make(chan bool)
		r.once("seal: nobody is told a view any more", func() { close(begun) })
		go func() { r.Close(); close(closed) }()
		<-begun
	})
	if _, err := r.Use(files, "a delivery in flight", 0, nil); !errors.Is(err, resenc.ErrMeanwhile) {
		t.Errorf("a mount that the stop overtook: %v", err)
	}
	<-closed
	if _, err := r.Use(db, "apps/x", 0, nil); !errors.Is(err, resenc.ErrClosed) || len(r.Mounts()) != 0 || h.Err() == nil {
		t.Errorf("after Close: %v, mounted %v", err, r.Mounts())
	}
	h.Release()
	r.Close()
}

// What a killed xbind left is ended at the boot, beside whatever comes next:
// nobody gets a volume, and no act touches one, before that is through.
func TestTheBootComesFirst(t *testing.T) {
	defer resenc.SetBoot(0, time.Hour)()
	for name, next := range map[string]func(m *resenc.Manager) error{
		"a use": func(m *resenc.Manager) error {
			h, err := m.Use(db, "apps/x", 0, nil)
			if err == nil {
				h.Release()
			}
			return err
		},
		"an act": func(m *resenc.Manager) error {
			done, err := m.Exclude([]string{"apps~x"}, "a reset", 0)
			if err == nil {
				defer done()
				if m.Mounted("apps~x", "db") {
					err = errors.New("it is mounted")
				}
			}
			return err
		},
		"a seal": func(m *resenc.Manager) error { return m.UnmountAll() },
	} {
		t.Run(name, func(t *testing.T) {
			k := resenctest.NewKernel(t)
			root := t.TempDir()
			killed := resenc.NewOn(root, k, derive)
			h, err := killed.Use(db, "apps/x", 0, nil)
			if err != nil {
				t.Fatal(err)
			}
			b, err := k.Bind(h.Dir) // an orphan of its
			if err != nil {
				t.Fatal(err)
			}
			looks, goOn := make(chan bool), make(chan bool)
			k.Search = func() { close(looks); <-goOn }
			k.Sealing(true) // the orphan loses it: that is meant
			m := resenc.NewOn(root, k, derive)
			defer m.Close()
			m.RecoverStale()
			<-looks
			if k.Mounted(h.Dir) {
				t.Error("the killed one's mount is still there after RecoverStale")
			}
			came, got := make(chan bool), make(chan error, 1)
			go func() { close(came); got <- next(m) }()
			<-came
			close(goOn)
			if err := <-got; err != nil || b.Write() == nil {
				t.Errorf("%v; the orphan writes on: %v", err, b.Write() == nil)
			}
			b.Close()
		})
	}
	t.Run("the look at the processes hangs", func(t *testing.T) {
		k := resenctest.NewKernel(t)
		root := t.TempDir()
		h, err := resenc.NewOn(root, k, derive).Use(db, "apps/x", 0, nil) // so that something is encrypted
		if err != nil {
			t.Fatal(err)
		}
		h.Drop()
		looks, goOn, mounts := make(chan bool), make(chan bool), k.Mounts()
		k.Search = func() { close(looks); <-goOn }
		m := resenc.NewOn(root, k, derive)
		defer m.Close()
		m.RecoverStale()
		<-looks
		// nobody goes on without it, and nobody waits for good
		restore := resenc.SetBoot(0, 0)
		if _, err := m.Use(db, "apps/x", 0, nil); err == nil || !strings.Contains(err.Error(), "hangs") || k.Mounts() != mounts || m.LastFailure("apps~x", "db") == nil {
			t.Errorf("a use: %v, remembered %v", err, m.LastFailure("apps~x", "db"))
		}
		if _, err := m.Exclude([]string{"apps~x"}, "a reset", 0); err == nil {
			t.Error("an act was let in")
		}
		if err := m.UnmountAll(); err == nil {
			t.Error("a seal says that nothing is served")
		}
		restore()
		close(goOn)
		done, err := m.Exclude([]string{"apps~x"}, "a reset", 0) // (it forgets that the mount failed)
		if err != nil {
			t.Fatal(err)
		}
		done()
		if h, err = m.Use(db, "apps/x", 0, nil); err != nil {
			t.Fatalf("once the look is through: %v", err)
		}
		h.Release()
	})
	t.Run("nothing is encrypted", func(t *testing.T) {
		m, k := resenctest.New(t, t.TempDir(), derive)
		k.Search = func() { t.Error("all processes are looked at in a workspace without a volume") }
		m.RecoverStale()
		if err := m.UnmountAll(); err != nil {
			t.Error(err)
		}
	})
}
