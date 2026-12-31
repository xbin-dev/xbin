package runner

// How a version that another replaced ends (linger.go), over the fake
// engine: its moment is a timer the test fires.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/registry"
)

// lingers puts lingerFor and the timers on r's engine.
func lingers(r *Runner) *fakeTimers {
	ft := &fakeTimers{}
	r.engine.linger, r.engine.after = lingerFor, ft.after
	return ft
}

// oneLinger waits for the timer of the one version that lingers. (A person's
// new version may have its place among those that start for a moment longer,
// which is a timer, too: startPlace.)
func oneLinger(t *testing.T, ft *fakeTimers) *fakeTimer {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		live := slices.DeleteFunc(ft.live(), func(t *fakeTimer) bool { return t.d != lingerFor })
		if len(live) == 1 {
			return live[0]
		}
		if len(live) > 1 || time.Now().After(deadline) {
			t.Fatalf("%d timers, want the one of a version that lingers", len(live))
		}
	}
}

func stopped(f *fakeEngine, what string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Contains(f.log, "stop "+what)
}

// Whatever replaces a version, it is told to stop only when the requests
// routed to it before have reached it.
func TestEverySwapLingers(t *testing.T) {
	ctx := context.Background()
	c1 := Code{Tree: strings.Repeat("1", 40)}
	for name, swap := range map[string]func(g *deployRig){
		"a save":      func(g *deployRig) { g.r.Changed(g.c) },
		"a grant":     func(g *deployRig) { g.r.ChangedTile(g.c) },
		"a build now": func(g *deployRig) { g.r.BuildNow(ctx, g.c, "main") },
		"a turn's end": func(g *deployRig) {
			g.r.Together(ctx, []Change{{C: g.c, Dep: "main", Rebuild: true}}, false, func(int, BuildResult) {})
		},
		"a restart": func(g *deployRig) { _ = g.r.Restart(ctx, g.c, "main", nil) },
		"a deploy":  func(g *deployRig) { _ = g.r.Deploy(ctx, g.c, "main", c1, nil, nil) },
		"a deploy of pages alone": func(g *deployRig) {
			g.mans[ckName(c1.Tree)] = registry.Manifest{Runtime: "static"}
			_ = g.r.Deploy(ctx, g.c, "main", c1, nil, nil)
		},
	} {
		t.Run(name, func(t *testing.T) {
			g := newDeployRig(t, registry.Manifest{Runtime: "go"})
			ft := lingers(g.r)
			old, err := g.r.EnsureGen(ctx, g.c) // a request routed before
			if err != nil {
				t.Fatal(err)
			}
			swap(g)
			timer := oneLinger(t, ft)
			if now, _ := g.r.EnsureGen(ctx, g.c); now == old {
				t.Error("it wasn't replaced")
			}
			if old.Retired() || stopped(g.f, "apps/x main g1") {
				t.Error("it was told to stop while a request may be on its way to it")
			}
			ft.fire(g.f, timer)
			settle(t, g.r, g.f)
			if !old.Retired() {
				t.Error("it was never told to stop")
			}
		})
	}
	t.Run("a deploy that is taken back", func(t *testing.T) {
		g := newDeployRig(t, registry.Manifest{Runtime: "go"})
		ft := lingers(g.r)
		old, err := g.r.EnsureGen(ctx, g.c)
		if err != nil {
			t.Fatal(err)
		}
		var served Gen
		done := make(chan error, 1)
		go func() {
			done <- g.r.Deploy(ctx, g.c, "main", c1, func() error {
				served = Gen{g.r.state("apps/x").cur} // for this moment
				return errors.New("the disk is full")
			}, nil)
		}()
		timer := oneLinger(t, ft)
		if now, err := g.r.EnsureGen(ctx, g.c); err != nil || now != old {
			t.Errorf("served by %s, %v", now.Sock(), err)
		}
		if served.Retired() {
			t.Error("the version that served for a moment was told to stop")
		}
		ft.fire(g.f, timer)
		if err := <-done; err == nil || !served.Retired() || old.Retired() {
			t.Errorf("deployed: %v; the new version stopped: %v, the old one: %v", err, served.Retired(), old.Retired())
		}
	})
	t.Run("a person's partition", func(t *testing.T) {
		w := newPartWorld(t, userOnly, registry.Manifest{})
		ft := lingers(w.r)
		if got := w.ensure("user:ana"); got != "g1" {
			t.Fatal(got)
		}
		w.r.Changed(w.c)
		timer := oneLinger(t, ft)
		if stopped(w.f, "apps/x user:ana main g1") {
			t.Error("it was told to stop while a request may be on its way to it")
		}
		ft.fire(w.f, timer)
		w.settleParts()
	})
}

// A stop that is no swap is told at once, and one that comes while a
// replaced version lingers takes that one with it.
func TestNoOtherStopLingers(t *testing.T) {
	c := &registry.Component{Path: "apps/x", Manifest: registry.Manifest{Runtime: "go"}}
	for name, stop := range map[string]func(r *Runner, f *fakeEngine){
		"a stop":      func(r *Runner, f *fakeEngine) { r.Stop("apps/x") },
		"xbind's end": func(r *Runner, f *fakeEngine) { r.StopAll() },
		"idle":        func(r *Runner, f *fakeEngine) { f.advance(idleReap + time.Minute); r.reapOnce() },
	} {
		for _, swapped := range []bool{false, true} {
			r, f, _ := newSeamRunner(t, c)
			ft := lingers(r)
			if _, err := r.Ensure(context.Background(), c); err != nil {
				t.Fatal(err)
			}
			if swapped {
				r.Changed(c)
				oneLinger(t, ft)
			}
			stop(r, f)
			settle(t, r, f) // everything it started has ended, no timer fired
			// the one that lingered hears of its successor's end by itself
			for deadline := time.Now().Add(10 * time.Second); len(ft.live()) != 0; time.Sleep(time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatalf("%s, swapped before %v: %d timers left", name, swapped, len(ft.live()))
				}
			}
		}
	}
	t.Run("a crash", func(t *testing.T) {
		r, f, _ := newSeamRunner(t, c)
		ft := lingers(r)
		for range 2 {
			if _, err := r.Ensure(context.Background(), c); err != nil {
				t.Fatal(err)
			}
			f.crash("apps/x", "main")
			settle(t, r, f)
		}
		if n := len(ft.live()); n != 0 {
			t.Errorf("%d timers after a restart that replaced nothing", n)
		}
	})
}

// A replaced version isn't told to stop while it answers what would be lost
// with it, for ten seconds after its moment and no longer. Its successor
// serves all the while.
func TestAReplacedVersionAnswersFirst(t *testing.T) {
	ctx := context.Background()
	left := func(gen Gen) int {
		gen.inst.answers.mu.Lock()
		defer gen.inst.answers.mu.Unlock()
		return gen.inst.answers.n
	}
	var old Gen
	for name, end := range map[string]func(g *deployRig, ft *fakeTimers, one, two func()){
		"it has answered": func(g *deployRig, ft *fakeTimers, one, two func()) {
			one()
			one() // said twice, it is one
			if n := left(old); n != 1 || stopped(g.f, "apps/x main g1") {
				g.t.Errorf("one of two is answered: %d left, told to stop %v", n, stopped(g.f, "apps/x main g1"))
			}
			two()
		},
		"ten seconds": func(g *deployRig, ft *fakeTimers, one, two func()) {
			if live := ft.live(); len(live) != 1 || live[0].d != answersFor {
				g.t.Fatalf("%d timers", len(live))
			}
			ft.fire(g.f, ft.live()[0])
		},
		"its tile is stopped": func(g *deployRig, ft *fakeTimers, one, two func()) { g.r.Stop("apps/x") },
		"xbind's end":         func(g *deployRig, ft *fakeTimers, one, two func()) { g.r.StopAll() },
	} {
		t.Run(name, func(t *testing.T) {
			g := newDeployRig(t, registry.Manifest{Runtime: "go"})
			ft := lingers(g.r)
			var err error
			if old, err = g.r.EnsureGen(ctx, g.c); err != nil {
				t.Fatal(err)
			}
			one, two := old.Answering(), old.Answering()
			g.r.Changed(g.c)
			ft.fire(g.f, oneLinger(t, ft))
			for deadline := time.Now().Add(10 * time.Second); len(ft.live()) == 0; time.Sleep(time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatal("its answers aren't waited for")
				}
			}
			if now, err := g.r.EnsureGen(ctx, g.c); err != nil || now == old || old.Retired() {
				t.Errorf("served by the old one %v, retired %v, %v", now == old, old.Retired(), err)
			}
			end(g, ft, one, two)
			for deadline := time.Now().Add(10 * time.Second); !stopped(g.f, "apps/x main g1") || len(ft.live()) != 0; time.Sleep(time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatalf("it was never told to stop, or %d timers are left", len(ft.live()))
				}
			}
			settle(t, g.r, g.f)
		})
	}
	var none Gen // no generation: nothing to count
	none.Answering()()
}

// A stop that is no swap doesn't wait for answers either.
func TestAStopWaitsForNoAnswer(t *testing.T) {
	g := newDeployRig(t, registry.Manifest{Runtime: "go"})
	ft := lingers(g.r)
	gen, err := g.r.EnsureGen(context.Background(), g.c)
	if err != nil {
		t.Fatal(err)
	}
	defer gen.Answering()()
	g.r.Stop("apps/x")
	if !stopped(g.f, "apps/x main g1") || len(ft.live()) != 0 {
		t.Errorf("told to stop %v, %d timers", stopped(g.f, "apps/x main g1"), len(ft.live()))
	}
}
