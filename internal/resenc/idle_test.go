package resenc_test

// idle_test.go: what nobody has is unmounted, over the stand-in (use_test.go has
// the rig).

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/resenc/resenctest"
)

// An idle pass at any point of its way, and a use that comes there: it gets a
// view that is mounted and stays. Before the pass has judged, it finds the
// view and the pass leaves it; from then on it waits and mounts it again.
func TestUseWhileItIsClosed(t *testing.T) {
	for at, mounts := range map[string]int{"close: nobody has it": 2, "unmounted, its gocryptfs may still run": 2} {
		t.Run(at, func(t *testing.T) {
			r := newRig(t)
			r.use(db, "apps/x").Release()
			got := make(chan *resenc.Held, 1)
			r.once(at, func() {
				counted := make(chan bool)
				r.once("use: counted", func() { close(counted) })
				go func() { got <- r.use(db, "apps/x") }()
				<-counted // it has looked, and waits
			})
			if out := r.CloseIdle(r.later(time.Hour)); len(out) != 1 {
				t.Fatalf("closed %v", out)
			}
			h := <-got
			defer h.Release()
			b, err := r.k.Bind(h.Dir)
			if err != nil || r.k.Mounts() != mounts || h.Err() != nil {
				t.Fatalf("a use that came while the view was closed: %v, %v after %d mounts", err, h.Err(), r.k.Mounts())
			}
			b.Close()
		})
	}
	t.Run("between the pass's look and its judgement", func(t *testing.T) {
		r := newRig(t)
		r.use(db, "apps/x").Release()
		r.later(time.Second)
		r.use(files, "apps/x").Release()
		var h *resenc.Held
		r.once("close: nobody has it", func() { h = r.use(files, "a request") }) // it is at db, the longer unused one, and has listed files already
		r.later(time.Hour)
		if out := r.CloseIdle(r.later(0)); len(out) != 1 || out[0].Name != "db" || h.Err() != nil {
			t.Fatalf("closed %v; the request: %v", out, h.Err())
		}
		h.Release()
	})
}

// A volume that nobody has and a program on the host has open stays, and the
// pass doesn't wait for it.
func TestBusyStays(t *testing.T) {
	r := newRig(t)
	h := r.use(db, "apps/x")
	closed, err := r.k.OpenFile(h.Dir)
	if err != nil {
		t.Fatal(err)
	}
	h.Release()
	for range 3 {
		if got := r.CloseIdle(r.later(time.Hour)); len(got) != 0 || !r.Mounted("apps~x", "db") {
			t.Fatalf("closed %v", got)
		}
	}
	r.use(db, "apps/x").Release() // it is as good as before
	closed()
	if got := r.CloseIdle(r.later(time.Hour)); len(got) != 1 {
		t.Errorf("closed %v once it is free", got)
	}
}

// How long each kind stays, and what XBIN_VOLUME_IDLE makes of it.
func TestIdleTimes(t *testing.T) {
	for _, c := range []struct {
		set               string
		cheap, dear       time.Duration
		neverCheap, never bool
	}{
		{"", resenc.IdleCheap, resenc.IdleDear, false, false},
		{"90s", 90 * time.Second, 90 * time.Second, false, false},
		{"soon", resenc.IdleCheap, resenc.IdleDear, false, false},
		{"-5m", resenc.IdleCheap, resenc.IdleDear, false, false},
		{"off", 0, 0, true, true},
	} {
		r := newRig(t)
		r.SetIdle(c.set)
		old := resenc.Volume{Label: "old", ScopeKey: "apps~x", Name: "old"}
		dir := r.CipherDir(old.ScopeKey, old.Name)
		if err := errors.Join(os.MkdirAll(dir, 0o700), os.WriteFile(filepath.Join(dir, "gocryptfs.conf"), []byte(`{"ScryptObject":{"N":65536}}`), 0o400)); err != nil {
			t.Fatal(err)
		}
		for _, v := range []struct {
			resenc.Volume
			stays time.Duration
			never bool
		}{{db, c.cheap, c.neverCheap}, {old, c.dear, c.never}} {
			r.use(v.Volume, "apps/x").Release()
			if v.never {
				if got := r.CloseIdle(r.later(1000 * time.Hour)); len(got) != 0 {
					t.Errorf("%q: %s closed after 1000 h", c.set, v.Name)
				}
				continue
			}
			if got := r.CloseIdle(r.later(v.stays - time.Second)); len(got) != 0 {
				t.Errorf("%q: %s closed a second before %v", c.set, v.Name, v.stays)
			}
			if got := r.CloseIdle(r.later(time.Second)); len(got) != 1 {
				t.Errorf("%q: %s not closed after %v", c.set, v.Name, v.stays)
			}
		}
	}
}

// WatchIdle closes them without being asked.
func TestWatchIdle(t *testing.T) {
	m, k := resenctest.New(t, t.TempDir(), derive)
	m.SetIdle("1ms")
	closed := make(chan bool, 1)
	m.OnStep(func(at string) {
		if at == "unmounted, its gocryptfs may still run" {
			select {
			case closed <- true:
			default:
			}
		}
	})
	m.WatchIdle()
	h, err := m.Use(db, "apps/x", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	h.Release()
	<-closed
	m.Close()
	if log := k.Log(); !strings.HasPrefix(log[len(log)-1], "unmount ") {
		t.Errorf("%q", log)
	}
}
