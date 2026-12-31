package runner

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/registry"
)

// setupRig is a workspace with one tile whose setup scripts do as told: "ok …"
// makes a layer, everything else fails. What starts is logged with the script
// that made its layer.
type setupRig struct {
	*fakeEngine
	t      *testing.T
	r      *Runner
	timers *fakeTimers
	c      *registry.Component
	works  map[string]bool // scripts that end well
	told   *tape
}

func newSetupRig(t *testing.T, fallback bool) *setupRig {
	c := &registry.Component{Path: "apps/x", Manifest: registry.Manifest{Runtime: "go", SetupFallback: fallback}}
	_, f, tp := newSeamRunner(t, c)
	g := &setupRig{fakeEngine: f, t: t, c: c, works: map[string]bool{"one": true}, told: tp}
	g.boot()
	return g
}

// boot is a start of xbind over the same workspace.
func (g *setupRig) boot() {
	if g.r != nil {
		g.r.StopAll()
		settle(g.t, g.r, g.fakeEngine)
	}
	r, timers := g.fakeEngine.runner(), &fakeTimers{}
	r.Isolate, r.Rootfs = true, filepath.Join(g.root, "rootfs")
	_ = os.MkdirAll(filepath.Join(g.root, ".xbin", "log"), 0o755)
	e := r.engine
	e.after = timers.after
	e.setup = func(c *registry.Component, upper string) error {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.log = append(g.log, "setup "+c.Manifest.Setup)
		if !g.works[c.Manifest.Setup] {
			_ = os.WriteFile(filepath.Join(upper, "made-by"), []byte("a failed run"), 0o644)
			return errors.New("it failed")
		}
		return os.WriteFile(filepath.Join(upper, "made-by"), []byte(c.Manifest.Setup), 0o644)
	}
	start := e.start
	e.start = func(c *registry.Component, bin string, gen int) (*instance, error) {
		upper, hash, err := r.startLayer(c)
		if err != nil {
			return nil, err
		}
		b, err := os.ReadFile(filepath.Join(upper, "made-by"))
		if err != nil {
			g.t.Error(err)
		}
		inst, err := start(c, bin, gen)
		inst.envHash = hash
		g.mu.Lock()
		g.log[len(g.log)-1] += " on " + string(b)
		g.mu.Unlock()
		return inst, err
	}
	g.r, g.timers = r, timers
}

// save has the tile's setup be script, and starts what that asks for.
func (g *setupRig) save(script string) error {
	g.c.Manifest.Setup = script
	saved(g.t, g.r, g.c)
	s := g.r.state(g.c.Path)
	s.mu.Lock()
	s.dirty = true
	s.mu.Unlock()
	return g.ask()
}

func (g *setupRig) ask() error {
	_, err := g.r.Ensure(context.Background(), g.c)
	return err
}

func (g *setupRig) did(what string, want ...string) {
	g.t.Helper()
	settle(g.t, g.r, g.fakeEngine)
	g.didNow(what, want...)
}

// didNow is did for a tile that nothing runs of, which is never settled.
func (g *setupRig) didNow(what string, want ...string) {
	g.t.Helper()
	got := slices.DeleteFunc(g.takeLog(), func(l string) bool { return strings.HasPrefix(l, "build ") || strings.HasPrefix(l, "stop ") })
	if !slices.Equal(got, want) {
		g.t.Errorf("%s:\n  did  %q\n  want %q", what, got, want)
	}
}

// fire has the one pending timer come due, whose wait is try n's.
func (g *setupRig) fire(n int) {
	g.t.Helper()
	live := g.timers.live()
	if len(live) != 1 || live[0].d != setupWaits[n] {
		g.t.Fatalf("pending: %d timers, want one of %v", len(live), setupWaits[n])
	}
	live[0].fired = true
	live[0].f()
}

// covers setupFallback — a setup that fails leaves what serves alone, and is
// tried again until it ends well.
func TestSetupFailsWhileOneServes(t *testing.T) {
	g := newSetupRig(t, true)
	if err := g.save("one"); err != nil {
		t.Fatal(err)
	}
	g.did("the first start", "setup one", "start apps/x main g1 on one")
	_ = g.save("two")
	g.did("a setup that fails", "setup two")
	if !slices.Contains(g.told.take(), "build-error apps/x: it failed") {
		t.Error("nobody is told")
	}
	_ = g.save("two")
	g.did("saved again", "setup two")
	for n := range setupWaits {
		g.fire(n)
		g.did("it fails again", "setup two")
	}
	g.works["two"] = true
	g.fire(len(setupWaits) - 1) // the last wait repeats
	g.did("it can be had", "setup two", "start apps/x main g2 on two")
	if n := len(g.timers.live()); n != 0 {
		t.Errorf("%d timers left", n)
	}
	if err := g.ask(); err != nil {
		t.Error(err)
	}
}

// covers setupFallback — with nothing that serves, as after a restart of xbind,
// the tile is up at once with the layer it had, and changes over by itself.
func TestSetupFailsAndXbindRestarts(t *testing.T) {
	g := newSetupRig(t, true)
	_ = g.save("one")
	_ = g.save("two")
	g.boot()
	g.takeLog()
	if err := g.ask(); err != nil {
		t.Fatal(err)
	}
	g.did("after the restart", "start apps/x main g1 on one") // the script isn't waited for
	g.fire(0)
	g.did("it fails", "setup two")
	g.works["two"] = true
	g.fire(1)
	g.did("it can be had", "setup two", "start apps/x main g2 on two")

	// stopped for idleness meanwhile: the script runs, nothing starts
	delete(g.works, "three")
	_ = g.save("three")
	g.takeLog()
	g.advance(2 * idleReap)
	g.r.reapOnce()
	g.works["three"] = true
	g.fire(0)
	g.didNow("while it is idle", "setup three")
	if err := g.ask(); err != nil {
		t.Error(err)
	}
	g.did("the next request", "start apps/x main g3 on three")

	// disabled meanwhile: nothing runs, and its next start asks again
	delete(g.works, "four")
	_ = g.save("four")
	g.takeLog()
	g.seal("apps/x", true)
	g.fire(0)
	g.did("disabled")
	g.seal("apps/x", false)
	_ = g.save("four")
	g.fire(0)
	g.did("enabled", "setup four", "setup four")
}

// Every other tile is as before: a start whose setup fails fails, and nothing of
// an earlier layer runs.
func TestSetupFailsWithoutAFallback(t *testing.T) {
	g := newSetupRig(t, false)
	_ = g.save("one")
	_ = g.save("two")
	g.boot()
	g.takeLog()
	if err := g.ask(); err == nil {
		t.Error("it started")
	}
	g.did("after the restart", "setup two")
	if n := len(g.timers.live()); n != 0 {
		t.Errorf("%d timers", n)
	}
	// and a tile that has the key, but no complete layer
	g = newSetupRig(t, true)
	if err := g.save("two"); err == nil {
		t.Error("it started on a layer that isn't there")
	}
	g.did("a first start", "setup two")
}
