package runner

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/registry"
)

// onItsWay runs f for each place a new version of tile a can be in when its
// backend is stopped: it compiles, or it was spawned and isn't up yet, where
// its process ends with the stop, or has just come up. reached returns once it
// is there, open lets it go on.
func onItsWay(t *testing.T, f func(t *testing.T, g *togRig, reached, open func())) {
	for _, at := range []string{"build", "health", "health, which its end cuts short"} {
		t.Run(at, func(t *testing.T) {
			g := newTogRig(t, "a")
			kind, cut, _ := strings.Cut(at, ",")
			if cut != "" {
				healthy := g.r.engine.healthy
				g.r.engine.healthy = func(c *registry.Component, inst *instance) error {
					if err := healthy(c, inst); !closed(inst.waitCh) {
						return err
					}
					return errExited
				}
			}
			reached, open := g.park(kind + " a")
			f(t, g, reached, open)
		})
	}
}

func (g *togRig) down(when string) {
	g.t.Helper()
	if n := g.runs("a"); n != 0 {
		g.t.Fatalf("%s %d versions of a run; log %q", when, n, g.f.takeLog())
	}
}

// A backend that is stopped while a new version of it is on its way is down
// when the stop returns, and stays down: that is no failure, whoever heard of
// the build hears of its end, and the next request starts it.
func TestStoppedOnItsWay(t *testing.T) {
	onItsWay(t, func(t *testing.T, g *togRig, reached, open func()) {
		first := make(chan string, 1)
		go func() { first <- g.ask("a") }() // (a first start, so that the tile ran when it was saved)
		reached()
		open()
		if got := <-first; got != "g1" { // (answered: a request that waits asks for another start)
			t.Fatalf("the first request is answered %s", got)
		}
		settle(t, g.r, g.f)
		for _, kind := range bothWaits {
			reached, open := g.park(kind + " a")
			g.tp.take()
			g.r.Changed(g.cs["a"])
			reached()
			if !g.r.StopAsked("apps/a", "main") {
				t.Fatal("nothing was running")
			}
			g.down("after the stop")
			open()
			settle(t, g.r, g.f)
			g.down("later")
			if got := statusOf(g.r, "apps/a"); !strings.HasPrefix(got, "idle") || strings.Contains(got, "·") {
				t.Errorf("a after its stop: %s", got)
			}
			if got, want := g.tp.take(), []string{"build-start apps/a", "build-ok apps/a"}; !slices.Equal(got, want) {
				t.Errorf("told %q, want %q", got, want)
			}
			if got := g.ask("a"); !strings.HasPrefix(got, "g") {
				t.Fatalf("the next request is answered %s", got)
			}
			settle(t, g.r, g.f)
		}
	})
}

// A new version that is stopped before it listens and can't be ended (killWait)
// doesn't keep its tile: its build waited for its end for good, and so did every
// request after it.
func TestStoppedOnItsWayAndStuck(t *testing.T) {
	g := newTogRig(t, "a")
	healthy, stop, stuck := g.r.engine.healthy, g.r.engine.stop, (*instance)(nil)
	g.r.engine.healthy = func(c *registry.Component, inst *instance) error {
		if err := healthy(c, inst); !inst.killed.Load() {
			return err
		}
		return errors.New("it never listened")
	}
	reached, open := g.park("health a")
	first := make(chan string, 1)
	go func() { first <- g.ask("a") }()
	reached()
	g.r.engine.stop = func(inst *instance, _ time.Duration) { inst.killed.Store(true); stuck = inst }
	g.r.StopAsked("apps/a", "main")
	open()
	select {
	case got := <-first:
		if !strings.Contains(got, "stopped meanwhile") {
			t.Errorf("the request that asked for it is answered %s", got)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("its build waits for its end")
	}
	g.r.engine.stop = stop
	if got := g.ask("a"); got != "g2" {
		t.Errorf("the next request is answered %s", got)
	}
	stop(stuck, 0)
	settle(t, g.r, g.f)
}

// A save's rebuild follows what runs. One that waits for the build before it,
// or that looks once more after its own, doesn't start again what was stopped
// meanwhile; the next request does. (Stopped by an admin, a tile that was just
// being saved ran again a moment later.)
func TestARebuildLeavesWhatWasStopped(t *testing.T) {
	for name, dep := range map[string]string{"the primary": "main", "another deployment": "dev"} {
		t.Run(name, func(t *testing.T) {
			f, _ := newDepFake(t, "apps/x")
			f.set("apps/x", "dev", "worktree")
			f.ensure("apps/x", dep)
			f.settle()
			s := f.r.existingStateOf("apps/x", dep)
			// two saves, one after the other: the second one's rebuild waits
			hold := make(chan struct{})
			f.mu.Lock()
			f.holdFor, f.hold = dk("apps/x", dep), hold
			f.mu.Unlock()
			f.r.ChangedDeployment(f.comps["apps/x"], dep)
			waitFor(t, "the first one's build", func() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.holdFor == "" })
			f.r.ChangedDeployment(f.comps["apps/x"], dep)
			s.mu.Lock()
			after := s.followLocked(t.Context()) // the first one's, which looks once more after its own build
			s.mu.Unlock()
			f.takeLog()
			f.r.Stop("apps/x")
			close(hold)
			waitFor(t, "the rebuilds to end", func() bool { busy, _ := f.r.Activity(); return !busy })
			if _, err := f.r.ensureState(after, f.comps["apps/x"], s); !errors.Is(err, errStoppedWait) {
				t.Errorf("a look after its own build: %v", err)
			}
			if got, want := f.takeLog(), []string{"stop apps/x " + dep + " g1"}; !slices.Equal(got, want) {
				t.Errorf("after the stop: %q, want %q", got, want)
			}
			if got := f.ensure("apps/x", dep); got != "g2" {
				t.Errorf("the next request is answered %s", got)
			}
			f.settle()
		})
	}
}

// A tile that is disabled while a first request starts it doesn't start, for
// that request or for the ones that wait with it: they are refused, and
// nothing is built once more for them. Allowed again, it starts.
func TestDisabledOnItsWay(t *testing.T) {
	onItsWay(t, func(t *testing.T, g *togRig, reached, open func()) {
		got := make(chan string, 2)
		request := func() { got <- g.ask("a") }
		go request()
		reached()
		s := g.r.state("apps/a")
		s.mu.Lock()
		s.tog.asked = false // askedLocked: the second one waits, too
		s.mu.Unlock()
		go request()
		g.until("the second request to wait", func() bool {
			s.mu.Lock()
			defer s.mu.Unlock()
			return s.tog.asked
		})
		g.f.seal("apps/a", true)
		g.r.Stop("apps/a")
		g.down("after the stop")
		open()
		for range 2 {
			if a := <-got; !strings.HasPrefix(a, "error: ") || !strings.Contains(a, "is not enabled") && !strings.Contains(a, "was stopped") {
				t.Errorf("a request that waited is answered %s", a)
			}
		}
		settle(t, g.r, g.f)
		g.down("later")
		if n := g.logged("build", "a"); n != 1 {
			t.Errorf("built %d times", n)
		}
		g.f.seal("apps/a", false)
		if a := g.ask("a"); !strings.HasPrefix(a, "g") {
			t.Errorf("allowed again: %s", a)
		}
		settle(t, g.r, g.f)
	})
}

// Whoever disables a tile stops it a moment after: what was compiled in
// between isn't started either, and it keeps no error for later.
func TestDisabledBeforeItsStop(t *testing.T) {
	g := newTogRig(t, "a")
	reached, open := g.park("build a")
	got := make(chan string, 1)
	go func() { got <- g.ask("a") }()
	reached()
	g.f.seal("apps/a", true)
	open()
	if a := <-got; !strings.Contains(a, "is not enabled") {
		t.Errorf("answered %s", a)
	}
	settle(t, g.r, g.f)
	g.down("disabled")
	g.f.seal("apps/a", false)
	g.serves("g1", "a")
	settle(t, g.r, g.f)
}

// A restart that was asked for, or a deploy, goes on after a stop that only
// stopped; where the tile may not run any more its version doesn't serve, also
// when that is said while it starts.
func TestStoppedDuringARestart(t *testing.T) {
	for _, disabled := range []bool{false, true} {
		g := newTogRig(t, "a")
		g.up("a")
		reached, open := g.park("health a")
		done := make(chan error, 1)
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			done <- g.r.Restart(ctx, g.cs["a"], "main", nil)
		}()
		reached()
		g.f.seal("apps/a", disabled)
		g.r.Stop("apps/a")
		open()
		err := <-done
		settle(t, g.r, g.f)
		if !disabled {
			if err != nil {
				t.Errorf("stopped: %v", err)
			}
			g.serves("g2", "a")
			settle(t, g.r, g.f)
			continue
		}
		if err == nil || !strings.Contains(err.Error(), "is not enabled") || errors.Is(err, errExited) {
			t.Errorf("disabled: %v", err)
		}
		g.down("disabled")
	}
}

// A newer version didn't start, and the one before it served on until its tile
// was stopped: for a reset, a seal, a disable. That it didn't start then is no
// answer for good: the next request starts it again, as after an idle stop.
func TestAStopEndsAnOldFailure(t *testing.T) {
	c := &registry.Component{Path: "apps/x", Manifest: registry.Manifest{Runtime: "go"}}
	r, f, _ := newSeamRunner(t, c)
	if got := answer(r.Ensure(t.Context(), c)); got != "g1" {
		t.Fatal(got)
	}
	f.failNext("health", "apps/x", "main", 1)
	r.Changed(c)
	settle(t, r, f)
	if got := statusOf(r, "apps/x"); !strings.HasPrefix(got, "healthy g2 · ") {
		t.Fatalf("the status: %s", got)
	}
	r.Stop("apps/x")
	if got := answer(r.Ensure(t.Context(), c)); got != "g3" {
		t.Errorf("the next request is answered %s", got)
	}

	// One that is to stay up has no next request: an unseal wakes it.
	c.Manifest.AlwaysOn = true
	saved(t, r, c)
	f.failNext("health", "apps/x", "main", 1)
	r.Changed(c)
	settle(t, r, f)
	r.Stop("apps/x")
	r.WakeAlwaysOn()
	for end := time.Now().Add(time.Minute); statusOf(r, "apps/x") != "healthy g5"; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("nobody starts it: %s", statusOf(r, "apps/x"))
		}
	}
}
