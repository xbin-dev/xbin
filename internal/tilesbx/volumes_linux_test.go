//go:build linux

package tilesbx

// A sandbox has the volumes it mounts from before its binds are made until its
// last process is gone (heldVolumes): an unmount under it succeeds, and the
// volume's next mount ends its access in the middle of a write.

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/sandbox/agentcore"
	"github.com/xbin-dev/xbin/internal/sandbox/vm/proto"
)

// mounting is a definition of a sandbox with the tile's two resources mounted.
func mounting(name string) map[string]any {
	b := ns(name)
	b["mounts"] = []map[string]any{{"res": "res:apps/mgr/work", "at": "/mnt/w"}, {"res": "res:apps/mgr/ro", "at": "/mnt/ro"}}
	return b
}

// alone is what a reset does: it has the tile's volumes for itself, at once.
func (v *fakeVolumes) alone() error {
	done, err := v.m.Exclude([]string{"apps~mgr"}, "a reset", 0)
	if err == nil {
		done()
	}
	return err
}

func TestASandboxHasItsVolumesWhileItRuns(t *testing.T) {
	fe := newFakeEnv(t)
	fe.create(mounting("s1"))
	fe.m.Reconcile() // the questions: a new definition, a rescan, a grant
	fe.m.waitReconcile()
	if n := fe.vols.k.Mounts(); n != 0 {
		t.Fatalf("%d volumes were mounted by a question", n)
	}
	fe.startAs("apps/mgr", mounting("s2"))
	fe.m.Reconcile()
	fe.m.OnResourceChange("apps/mgr")
	fe.m.waitReconcile()
	if n := fe.vols.k.Mounts(); n != 2 {
		t.Errorf("%d mounts for a sandbox with two resources", n)
	}
	if err := fe.vols.alone(); !errors.Is(err, resenc.ErrInUse) || !strings.Contains(err.Error(), "in use by sandbox s2 of apps/mgr") {
		t.Errorf("a reset under it: %v", err)
	}
	if out := fe.vols.m.CloseIdle(time.Now().Add(100 * time.Hour)); len(out) != 0 {
		t.Errorf("the idle pass took %v from it", out)
	}
	// Who waits for its end wants its volumes: they are let go before he hears
	// of it.
	r := fe.runOf("s2")
	released := 0
	fe.vols.m.SetClock(func() time.Time { // asked by the release, as it happens
		released++
		select {
		case <-r.done:
			t.Error("its end was told before its volumes were let go")
		default:
		}
		select {
		case <-r.exited:
		default:
			t.Error("its volumes were let go before its process had ended")
		}
		return time.Now()
	})
	fe.m.StopTile("apps/mgr", "the test's reset")
	fe.vols.m.SetClock(time.Now)
	if err := fe.vols.alone(); err != nil || released != 2 {
		t.Errorf("a reset after its stop: %v (%d let go)", err, released)
	}
}

// Whatever a start fails at, the volumes it has by then are let go, and none
// is before its process has ended.
func TestAFailedStartLetsItsVolumesGo(t *testing.T) {
	for name, tc := range map[string]struct {
		fail func(fe *fakeEnv)
		code int
	}{
		"its second volume can't be mounted": {func(fe *fakeEnv) {
			fe.vols.held = func() { fe.vols.refuse = errors.New("gocryptfs said no") }
		}, http.StatusServiceUnavailable},
		"its egress is gone": {func(fe *fakeEnv) {
			fe.vols.held = func() { fe.m.deps.Net = fakeNet{} }
		}, http.StatusBadRequest},
		// (a sandbox that didn't come up is an answer, its state says why)
		"it can't be launched": {func(fe *fakeEnv) { fe.l.fail = errors.New("fork failed") }, http.StatusOK},
		"it never answers": {func(fe *fakeEnv) {
			fe.l.mod = func(o *agentcore.Options) { o.Configure = func(proto.Config) error { return nil } } // it waits for a config
			fe.m.readyWait = func(r *run) time.Duration { return 0 }
		}, http.StatusOK},
		"it is stopped as it starts": {func(fe *fakeEnv) {
			wait := fe.m.readyWait
			fe.m.readyWait = func(r *run) time.Duration {
				fe.m.readyWait = wait
				go fe.m.StopTile("apps/mgr", "a delete")
				<-r.exited
				return nsReadyWait
			}
		}, http.StatusServiceUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			fe := newFakeEnv(t)
			b := mounting("s1")
			b["net"] = map[string]any{"egress": "class:internet"}
			fe.want(fe.do(mgr, "POST", "/sandboxes", b), http.StatusCreated, "")
			tc.fail(fe)
			if w := fe.do(mgr, "POST", "/sandboxes/s1/start", nil); w.Code != tc.code {
				t.Errorf("the start: %d %s, want %d", w.Code, w.Body, tc.code)
			}
			fe.waitState("s1", StateStopped)
			if err := fe.vols.alone(); err != nil {
				t.Errorf("a reset after it: %v", err)
			}
		})
	}
}

// A volume that can't be mounted now is no fault of the sandbox: 503 with the
// mount's own reason, to be tried again in five seconds, and nothing launched.
// It said "isn't mounted yet" before, until the tile's backend happened to run.
func TestAMountThatCantBeHad(t *testing.T) {
	fe := newFakeEnv(t)
	fe.create(mounting("s1"))
	fe.vols.refuse = errors.New("gocryptfs mount: the server allows no more FUSE mounts")
	w := fe.do(mgr, "POST", "/sandboxes/s1/start", nil)
	fe.want(w, http.StatusServiceUnavailable, RefUnavailable)
	const why = "res:apps/mgr/work can't be mounted now: gocryptfs mount: the server allows no more FUSE mounts"
	if !strings.Contains(w.Body.String(), why) || !strings.Contains(w.Body.String(), `"retryAfterMs":5000`) {
		t.Errorf("answered %s", w.Body)
	}
	if in := fe.get("s1"); in.State != StateStopped || in.StateDetail != why || fe.l.count() != 0 {
		t.Errorf("it is %s (%s), %d launched", in.State, in.StateDetail, fe.l.count())
	}
	fe.vols.refuse = nil
	fe.want(fe.do(mgr, "POST", "/sandboxes/s1/start", nil), http.StatusOK, "")
}

// A seal takes every view, and by the time the vault is open again somebody
// else can have the volume mounted in another mode. A sandbox that was starting
// meanwhile may have bound that one: it doesn't come up. Or there was no view at
// that moment, and its first process ended there (sandbox.Bind.Dev). Either way
// it is no fault of its own, and the next start works.
func TestAVolumeThatWentAsTheSandboxStarted(t *testing.T) {
	for name, ended := range map[string]bool{"it comes up": false, "it finds no view": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel() // (a seal gives who has a view five seconds)
			fe := newFakeEnv(t)
			fe.create(mounting("s1"))
			fe.m.readyWait = func(r *run) time.Duration {
				fe.m.readyWait = nil
				fe.vols.k.Sealing(true)
				if err := fe.vols.m.UnmountAll(); err != nil {
					t.Error(err)
				}
				fe.vols.k.Sealing(false)
				if ended {
					fe.l.last().die(ExitStatus{Code: 1})
					<-r.exited
				}
				return nsReadyWait
			}
			w := fe.do(mgr, "POST", "/sandboxes/s1/start", nil)
			fe.want(w, http.StatusServiceUnavailable, RefUnavailable)
			if !strings.Contains(w.Body.String(), "was unmounted while it started") {
				t.Errorf("answered %s", w.Body)
			}
			fe.waitState("s1", StateStopped)
			if d := fe.get("s1").StateDetail; !ended && !strings.Contains(d, "was unmounted as it started") {
				t.Errorf("its state says %q", d)
			}
			fe.want(fe.do(mgr, "POST", "/sandboxes/s1/start", nil), http.StatusOK, "")
		})
	}
}

// A stop gives up on a process that is stuck in the kernel. The sandbox still
// has its volumes then, and nobody may have them for himself.
func TestAStuckSandboxKeepsItsVolumes(t *testing.T) {
	fe := newFakeEnv(t)
	fe.m.endWait = 100 * time.Millisecond
	fe.startAs("apps/mgr", mounting("s1"))
	fe.l.last().ignoreKills.Store(1)
	fe.want(fe.do(mgr, "POST", "/sandboxes/s1/stop", nil), http.StatusServiceUnavailable, RefUnavailable)
	if err := fe.vols.alone(); !errors.Is(err, resenc.ErrInUse) {
		t.Errorf("a reset under a sandbox that doesn't end: %v", err)
	}
	fe.m.endWait = endWait
	fe.want(fe.do(mgr, "POST", "/sandboxes/s1/stop", nil), http.StatusOK, "")
	if err := fe.vols.alone(); err != nil {
		t.Errorf("a reset once it has ended: %v", err)
	}
}
