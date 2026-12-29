package runner

// Tiles that changed together take over together (together.go), over the
// fake engine: a build and a health check can be parked per tile, and the
// group's five minutes are a timer the test fires. Every order is forced;
// nothing waits for real time.

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/registry"
)

// togRig is a seam runner over apps/a, apps/b, … whose builds and health
// checks park where the test says.
type togRig struct {
	t      *testing.T
	r      *Runner
	f      *fakeEngine
	tp     *tape
	cs     map[string]*registry.Component
	timers *fakeTimers

	mu     sync.Mutex
	gates  map[string]*togGate // "build a", "health a"
	starts map[string]func()   // tile → what its next version does while it starts
}

type togGate struct{ at, open chan struct{} }

func newTogRig(t *testing.T, tiles ...string) *togRig {
	t.Helper()
	g := &togRig{t: t, cs: map[string]*registry.Component{}, timers: &fakeTimers{}, gates: map[string]*togGate{}, starts: map[string]func(){}}
	var all []*registry.Component
	for _, n := range tiles {
		g.cs[n] = &registry.Component{Path: "apps/" + n, Manifest: registry.Manifest{Runtime: "go"}}
		all = append(all, g.cs[n])
	}
	g.r, g.f, g.tp = newSeamRunner(t, all...)
	e := g.r.engine
	build, healthy := e.build, e.healthy
	e.build = func(c *registry.Component) (string, error) {
		g.pass("build " + short(c))
		return build(c)
	}
	e.healthy = func(c *registry.Component, inst *instance) error {
		g.pass("health " + short(c))
		g.mu.Lock()
		f := g.starts[short(c)]
		delete(g.starts, short(c))
		g.mu.Unlock()
		if f != nil {
			f()
		}
		return healthy(c, inst)
	}
	e.after = g.timers.after
	return g
}

func short(c *registry.Component) string { return strings.TrimPrefix(c.Path, "apps/") }

func (g *togRig) pass(key string) {
	g.mu.Lock()
	gate := g.gates[key]
	delete(g.gates, key)
	g.mu.Unlock()
	if gate != nil {
		close(gate.at)
		<-gate.open
	}
}

// park makes the next build or health check of a tile ("build a") wait:
// reached returns once it does, open lets it go on.
func (g *togRig) park(key string) (reached, open func()) {
	gate := &togGate{make(chan struct{}), make(chan struct{})}
	g.mu.Lock()
	g.gates[key] = gate
	g.mu.Unlock()
	return func() { g.got(key+" to be reached", gate.at) }, func() { close(gate.open) }
}

func (g *togRig) got(what string, c <-chan struct{}) {
	g.t.Helper()
	select {
	case <-c:
	case <-time.After(10 * time.Second):
		g.t.Fatalf("waited 10 s for %s; log %q", what, g.f.takeLog())
	}
}

// up starts tiles, as a request to each does.
func (g *togRig) up(tiles ...string) {
	g.t.Helper()
	for _, n := range tiles {
		if _, err := g.r.Ensure(context.Background(), g.cs[n]); err != nil {
			g.t.Fatal(err)
		}
	}
	settle(g.t, g.r, g.f)
	g.f.takeLog()
	g.tp.take()
}

// ask is what a request to a tile meets now: the version that answers it.
func (g *togRig) ask(n string) string {
	g.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return answer(g.r.Ensure(ctx, g.cs[n]))
}

func (g *togRig) serves(want string, tiles ...string) {
	g.t.Helper()
	for _, n := range tiles {
		if got := g.ask(n); got != want {
			g.t.Fatalf("a request to %s is answered by %s, want %s", n, got, want)
		}
	}
}

// waits returns once the new versions of tiles are up and wait.
func (g *togRig) waits(tiles ...string) {
	g.t.Helper()
	for _, n := range tiles {
		s := g.r.state("apps/" + n)
		g.until(n+" to wait for the others", func() bool {
			s.mu.Lock()
			defer s.mu.Unlock()
			return s.tog.inst != nil && s.tog.wake != nil
		})
	}
}

func (g *togRig) until(what string, ok func() bool) {
	g.t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			g.t.Fatalf("waited 10 s for %s; log %q", what, g.f.takeLog())
		}
	}
}

// togRun is one Together under way.
type togRun struct {
	g    *togRig
	mu   sync.Mutex
	res  map[string]BuildResult
	then map[string]string // what each tile served when it was told of
	told chan struct{}     // one for each
	done chan struct{}
}

// change starts a Together of tiles, as after a save (now: as a build now).
func (g *togRig) change(now bool, tiles ...string) *togRun {
	var cs []Change
	for _, n := range tiles {
		cs = append(cs, Change{C: g.cs[n], Dep: "main", Rebuild: true})
	}
	return g.run(now, cs...)
}

func (g *togRig) run(now bool, cs ...Change) *togRun {
	run := &togRun{g: g, res: map[string]BuildResult{}, then: map[string]string{}, told: make(chan struct{}, len(cs)), done: make(chan struct{})}
	go func() {
		defer close(run.done)
		g.r.Together(context.Background(), cs, now, func(i int, res BuildResult) {
			run.mu.Lock()
			defer run.mu.Unlock()
			run.res[short(cs[i].C)] = res
			for _, c := range cs {
				if s := g.r.existingStateOf(c.C.Path, c.Dep); s != nil && run.then[short(c.C)] == "" {
					s.mu.Lock()
					if s.cur != nil {
						run.then[short(c.C)] = fmt.Sprintf("g%d", s.cur.gen)
					}
					s.mu.Unlock()
				}
			}
			run.told <- struct{}{}
		})
	}()
	return run
}

// silent: nobody was told anything yet.
func (run *togRun) silent() {
	run.g.t.Helper()
	run.mu.Lock()
	defer run.mu.Unlock()
	if len(run.res) > 0 {
		run.g.t.Fatalf("told of %v before the tiles took over", slices.Collect(maps.Keys(run.res)))
	}
}

func (run *togRun) wait(n int) {
	run.g.t.Helper()
	for range n {
		run.g.got("an answer", run.told)
	}
}

// ends returns once Together did, and checks each tile's answer: "ok g2",
// "build g1", "start g1".
func (run *togRun) ends(want map[string]string) {
	run.g.t.Helper()
	run.g.got("Together to return", run.done)
	run.mu.Lock()
	defer run.mu.Unlock()
	got := map[string]string{}
	for n, res := range run.res {
		word := "ok"
		if !res.OK {
			word = res.Phase
		}
		got[n] = fmt.Sprintf("%s g%d", word, res.Gen)
	}
	if !maps.Equal(got, want) {
		run.g.t.Fatalf("answers %v, want %v (%+v)", got, want, run.res)
	}
}

func TestTogetherTakesOverAtOnce(t *testing.T) {
	g := newTogRig(t, "a", "b", "c")
	g.up("a", "b", "c")
	reached, open := g.park("build c")
	run := g.change(false, "a", "b", "c")
	reached()
	g.waits("a", "b")
	g.serves("g1", "a", "b", "c")
	run.silent()
	if evs := g.tp.take(); slices.ContainsFunc(evs, func(e string) bool { return strings.HasPrefix(e, "build-ok") }) {
		t.Fatalf("a tile was announced before the others were up: %q", evs)
	}
	open()
	run.ends(map[string]string{"a": "ok g2", "b": "ok g2", "c": "ok g2"})
	// whoever is told first already meets all three new versions
	if want := map[string]string{"a": "g2", "b": "g2", "c": "g2"}; !maps.Equal(run.then, want) {
		t.Fatalf("at the first answer the tiles served %v, want %v", run.then, want)
	}
	settle(t, g.r, g.f)
	if left := g.timers.live(); len(left) != 0 {
		t.Fatalf("%d timers left", len(left))
	}
}

func TestTogetherOneFails(t *testing.T) {
	for _, kind := range []string{"build", "health"} {
		t.Run(kind, func(t *testing.T) {
			g := newTogRig(t, "a", "b", "c")
			g.up("a", "b", "c")
			reached, open := g.park(kind + " c")
			g.f.failNext(kind, "apps/c", "main", 1)
			run := g.change(false, "a", "b", "c")
			reached()
			g.waits("a", "b")
			g.serves("g1", "a", "b", "c")
			open()
			phase := map[string]string{"build": "build g1", "health": "start g1"}[kind]
			run.ends(map[string]string{"a": "ok g2", "b": "ok g2", "c": phase})
			g.serves("g2", "a", "b")
			g.serves("g1", "c")
			settle(t, g.r, g.f)
		})
	}
}

func TestTogetherOneNeverEnds(t *testing.T) {
	g := newTogRig(t, "a", "b", "c")
	g.up("a", "b", "c")
	reached, open := g.park("build c")
	run := g.change(false, "a", "b", "c")
	reached()
	g.waits("a", "b")
	timers := g.timers.live()
	if len(timers) != 1 || timers[0].d != togetherMax {
		t.Fatalf("the group's timers: %+v", timers)
	}
	g.timers.fire(g.f, timers[0])
	run.wait(2) // a and b are told of without c
	run.mu.Lock()
	if _, ok := run.res["c"]; ok || run.then["a"] != "g2" || run.then["b"] != "g2" {
		t.Errorf("after five minutes: %v, served %v", run.res, run.then)
	}
	run.mu.Unlock()
	g.serves("g2", "a", "b")
	g.serves("g1", "c")
	open()
	run.ends(map[string]string{"a": "ok g2", "b": "ok g2", "c": "ok g2"})
	settle(t, g.r, g.f)
}

// A build now builds an idle tile too; it takes over at once, and the others
// wait for it. (At a turn's end nobody does: together_later_test.go.)
func TestTogetherIdle(t *testing.T) {
	g := newTogRig(t, "a", "b", "c")
	g.up("a", "b")
	reached, open := g.park("build b")
	run := g.change(true, "a", "b", "c")
	reached()
	g.waits("a")
	g.until("c to serve", func() bool { return g.ask("c") == "g1" })
	g.serves("g1", "a", "b")
	run.silent()
	open()
	run.ends(map[string]string{"a": "ok g2", "b": "ok g2", "c": "ok g1"})
	settle(t, g.r, g.f)
}

// A new version may ask another tile of the group while it starts. What it
// asks answers: the version that runs, or, where none does, the new one,
// which doesn't wait then. Nothing locks.
func TestTogetherAskedByAnothersStart(t *testing.T) {
	t.Run("one that runs", func(t *testing.T) {
		g := newTogRig(t, "a", "b")
		g.up("a", "b")
		var met string
		g.starts["a"] = func() { met = g.ask("b") }
		_, openB := g.park("build b")
		run := g.change(false, "a", "b")
		g.waits("a")
		openB()
		run.ends(map[string]string{"a": "ok g2", "b": "ok g2"})
		if met != "g1" {
			t.Errorf("a's start met b's %s, want g1", met)
		}
	})
	for _, now := range []bool{true, false} {
		t.Run(fmt.Sprintf("one that doesn't run (now %v)", now), func(t *testing.T) {
			g := newTogRig(t, "a", "b")
			g.up("a")
			var met string
			g.starts["a"] = func() { met = g.ask("b") }
			run := g.change(now, "a", "b")
			run.ends(map[string]string{"a": "ok g2", "b": "ok g1"})
			if met != "g1" {
				t.Errorf("a's start met b's %s, want g1", met)
			}
		})
	}
	t.Run("one whose build that request took", func(t *testing.T) {
		// b is dirty and nobody builds it yet when a's start asks it: the
		// request takes b's build, and must not wait for a, which waits for it
		g := newTogRig(t, "a", "b")
		g.up("a", "b")
		sb := g.r.state("apps/b")
		grp := &group{members: map[*state]*groupMember{}}
		ms := g.r.tog.enter(grp, []*state{g.r.state("apps/a"), sb})
		sb.mu.Lock()
		sb.dirty = true
		sb.mu.Unlock()
		var met string
		g.starts["a"] = func() { met = g.ask("b") }
		a := make(chan BuildResult, 1)
		go func() { a <- g.r.BuildNow(context.Background(), g.cs["a"], "main") }()
		res := <-a // a request can wait no longer than the build
		if !res.OK || met != "g1" {
			t.Fatalf("a: %+v; its start met b's %s, want g1", res, met)
		}
		g.serves("g2", "a")
		g.until("b to take over", func() bool { return g.ask("b") == "g2" })
		g.r.tog.done(ms[0])
		g.r.tog.done(ms[1])
	})
}

// While a version waits its tile is saved again: it is built again, in its
// place, and nobody ever meets the one in between.
func TestTogetherSavedWhileItWaits(t *testing.T) {
	for _, what := range []string{"save", "grant", "build now"} {
		t.Run(what, func(t *testing.T) {
			g := newTogRig(t, "a", "b")
			g.up("a", "b")
			_, openB := g.park("build b")
			run := g.change(false, "a", "b")
			g.waits("a")
			reached, openA := g.park("build a")
			now := make(chan BuildResult, 1)
			switch what {
			case "save":
				g.r.ChangedSaved(g.cs["a"], "main", time.Now())
			case "grant":
				g.r.ChangedTile(g.cs["a"])
			case "build now":
				go func() { now <- g.r.BuildNow(context.Background(), g.cs["a"], "main") }()
			}
			reached()
			g.serves("g1", "a", "b") // a request isn't kept by the save either
			openB()
			g.waits("b") // it waits for a's second build
			openA()
			run.ends(map[string]string{"a": "ok g3", "b": "ok g2"})
			if what == "build now" {
				if res := <-now; !res.OK || res.Gen != 3 {
					t.Errorf("the build now: %+v", res)
				}
			}
			settle(t, g.r, g.f)
			if log := g.f.takeLog(); !slices.Contains(log, "stop apps/a main g2") {
				t.Errorf("the version that was old before it served runs on: %q", log)
			}
		})
	}
}

// A save the waiting version already read (the watcher tells of it late)
// moves nothing.
func TestTogetherLateBatch(t *testing.T) {
	g := newTogRig(t, "a", "b")
	g.up("a", "b")
	saved := time.Now()
	time.Sleep(time.Millisecond) // the build begins after the save
	_, openB := g.park("build b")
	run := g.change(false, "a", "b")
	g.waits("a")
	g.r.ChangedSaved(g.cs["a"], "main", saved)
	openB()
	run.ends(map[string]string{"a": "ok g2", "b": "ok g2"})
	settle(t, g.r, g.f)
}

// A restart or a deploy asked for while a version waits has its turn at
// once: the version takes over, then the restart runs.
func TestTogetherRestartedWhileItWaits(t *testing.T) {
	g := newTogRig(t, "a", "b")
	g.up("a", "b")
	_, openB := g.park("build b")
	run := g.change(false, "a", "b")
	g.waits("a")
	if err := g.r.Restart(context.Background(), g.cs["a"], "main", nil); err != nil {
		t.Fatal(err)
	}
	g.serves("g3", "a")
	g.serves("g1", "b")
	openB()
	g.got("Together to return", run.done)
	g.serves("g2", "b")
	settle(t, g.r, g.f)
}

// Live reload leaves a tile while its version waits (a pause committed):
// that version never serves, and the others don't wait for it.
func TestTogetherPausedWhileItWaits(t *testing.T) {
	g := newTogRig(t, "a", "b")
	g.up("a", "b")
	var mu sync.Mutex
	paused := false
	g.r.SettledCodeFor = func(tile, _ string) (Code, error) {
		mu.Lock()
		defer mu.Unlock()
		if paused && tile == "apps/a" {
			return Code{Tree: strings.Repeat("a", 40)}, nil
		}
		return Code{WorkTree: true}, nil
	}
	_, openB := g.park("build b")
	run := g.change(false, "a", "b")
	g.waits("a")
	mu.Lock()
	paused = true
	mu.Unlock()
	openB()
	run.ends(map[string]string{"a": "ok g1", "b": "ok g2"})
	g.serves("g1", "a")
	g.serves("g2", "b")
	settle(t, g.r, g.f)
}

// A member that is stopped (its tile disabled, or deleted) keeps nobody
// waiting, whether it still builds or waits itself, and nothing of it runs
// once the stop returned.
func TestTogetherStopped(t *testing.T) {
	runs := func(g *togRig, tile string) (n int) {
		g.f.mu.Lock()
		defer g.f.mu.Unlock()
		for _, x := range g.f.gens {
			if x.tile == tile && !x.closed {
				n++
			}
		}
		return n
	}
	t.Run("while it builds", func(t *testing.T) {
		g := newTogRig(t, "a", "b", "c")
		g.up("a", "b", "c")
		reached, open := g.park("build c")
		run := g.change(false, "a", "b", "c")
		reached()
		g.waits("a", "b")
		g.f.seal("apps/c", true)
		g.r.Stop("apps/c")
		g.until("the others to take over", func() bool { return g.ask("a") == "g2" && g.ask("b") == "g2" })
		open()
		g.got("Together to return", run.done)
	})
	t.Run("while it waits", func(t *testing.T) {
		g := newTogRig(t, "a", "b", "c")
		g.up("a", "b", "c")
		reached, open := g.park("build c")
		run := g.change(false, "a", "b", "c")
		reached()
		g.waits("a", "b")
		g.f.seal("apps/a", true)
		g.r.Stop("apps/a")
		if n := runs(g, "apps/a"); n != 0 {
			t.Fatalf("%d versions of a stopped tile run", n)
		}
		g.waits("b") // it still waits for c
		open()
		g.got("Together to return", run.done)
		if n := runs(g, "apps/a"); n != 0 {
			t.Fatalf("%d versions of a stopped tile run after the others took over", n)
		}
		run.mu.Lock()
		if run.res["a"].OK || !run.res["b"].OK || !run.res["c"].OK {
			t.Errorf("answers %+v", run.res)
		}
		run.mu.Unlock()
		// allowed again, the next request starts it
		g.f.seal("apps/a", false)
		g.serves("g3", "a")
		settle(t, g.r, g.f)
	})
}

// The old version ends while the new one waits: nobody serves the tile, so
// the new one does, at once.
func TestTogetherOldVersionEnds(t *testing.T) {
	g := newTogRig(t, "a", "b")
	g.up("a", "b")
	old := g.f.cur["apps/a"]
	_, openB := g.park("build b")
	run := g.change(false, "a", "b")
	g.waits("a")
	g.f.mu.Lock()
	g.f.gens[old].closed = true
	close(old.waitCh)
	g.f.mu.Unlock()
	g.until("a to be served again", func() bool { return g.ask("a") != "g1" })
	g.serves("g1", "b")
	openB()
	g.got("Together to return", run.done)
	settle(t, g.r, g.f)
}

// The new version ends by itself while it waits: it doesn't take over, the
// old one serves on, and its answer says so.
func TestTogetherNewVersionEnds(t *testing.T) {
	g := newTogRig(t, "a", "b")
	g.up("a", "b")
	_, openB := g.park("build b")
	run := g.change(false, "a", "b")
	g.waits("a")
	g.f.crash("apps/a", "main") // the last that passed health: the one that waits
	g.until("a's failure", func() bool { return strings.HasPrefix(statusOf(g.r, "apps/a"), "healthy g2 · the new backend ended") })
	openB()
	run.ends(map[string]string{"a": "start g1", "b": "ok g2"})
	g.serves("g1", "a")
	g.serves("g2", "b")
}

// Two groups that share a tile are one: neither can wait for the other, and
// all take over together.
func TestTogetherTwoGroups(t *testing.T) {
	g := newTogRig(t, "a", "b", "c")
	g.up("a", "b", "c")
	reachedB, openB := g.park("build b")
	one := g.change(false, "a", "b")
	reachedB()
	g.waits("a")
	reachedC, openC := g.park("build c")
	two := g.change(false, "b", "c")
	reachedC()
	openB()
	g.until("b's second build to wait", func() bool {
		s := g.r.state("apps/b")
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.tog.inst != nil && s.tog.inst.gen == 3
	})
	g.serves("g1", "a", "b", "c")
	if n := len(g.timers.live()); n != 1 {
		t.Errorf("%d timers for one group", n)
	}
	openC()
	one.ends(map[string]string{"a": "ok g2", "b": "ok g3"})
	two.ends(map[string]string{"b": "ok g3", "c": "ok g2"})
	settle(t, g.r, g.f)
}

// …the other way round as well, with both groups' first members waiting.
func TestTogetherTwoGroupsCrossed(t *testing.T) {
	g := newTogRig(t, "a", "b", "c", "d")
	g.up("a", "b", "c", "d")
	_, openB := g.park("build b")
	one := g.change(false, "a", "b")
	g.waits("a")
	_, openD := g.park("build d")
	two := g.change(false, "c", "d")
	g.waits("c")
	three := g.change(false, "a", "c") // now all four are one
	g.until("both rebuilds", func() bool { return g.r.state("apps/a").waitsAs(3) && g.r.state("apps/c").waitsAs(3) })
	openB()
	g.waits("b")
	g.serves("g1", "a", "b", "c", "d")
	openD()
	one.ends(map[string]string{"a": "ok g3", "b": "ok g2"})
	two.ends(map[string]string{"c": "ok g3", "d": "ok g2"})
	three.ends(map[string]string{"a": "ok g3", "c": "ok g3"})
	settle(t, g.r, g.f)
	if left := g.timers.live(); len(left) != 0 {
		t.Fatalf("%d timers left", len(left))
	}
}

func (s *state) waitsAs(gen int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tog.inst != nil && s.tog.inst.gen == gen
}

// xbind stops while versions wait: nothing keeps it, and nothing runs on.
func TestTogetherXbindStops(t *testing.T) {
	g := newTogRig(t, "a", "b", "c")
	g.up("a", "b", "c")
	reached, open := g.park("build c")
	run := g.change(false, "a", "b", "c")
	reached()
	g.waits("a", "b")
	stopped := make(chan struct{})
	go func() { g.r.StopAll(); close(stopped) }()
	g.got("StopAll to return with versions that wait", stopped)
	open()
	g.got("Together to return", run.done)
	g.f.mu.Lock()
	defer g.f.mu.Unlock()
	for _, x := range g.f.gens {
		if !x.closed {
			t.Errorf("%s g%d runs after StopAll", x.tile, x.gen)
		}
	}
}

// A tile with only pages to reload is told of with the others, not before.
func TestTogetherPages(t *testing.T) {
	g := newTogRig(t, "a", "b")
	page := &registry.Component{Path: "apps/page"}
	g.up("a", "b")
	_, openB := g.park("build b")
	run := g.run(false,
		Change{C: page, Dep: "main", Rebuild: true},
		Change{C: g.cs["a"], Dep: "main"}, // its native entry alone changed
		Change{C: g.cs["b"], Dep: "main", Rebuild: true})
	g.until("b's build", func() bool { return g.r.PrimaryState("apps/b") == "building" })
	run.silent()
	openB()
	run.ends(map[string]string{"page": "ok g0", "a": "ok g0", "b": "ok g2"})
	g.serves("g1", "a")
	// pages alone wait for nothing
	g.run(false, Change{C: page, Dep: "main", Rebuild: true}).ends(map[string]string{"page": "ok g0"})
}

// A person's partition never waits: its state is no member, whatever its
// tile's global instance does.
func TestTogetherNotAPartition(t *testing.T) {
	g := newTogRig(t, "a")
	s := &state{comp: "apps/a", dep: "main", pt: &partInfo{part: "user:ana"}, cur: &instance{}}
	grp := &group{members: map[*state]*groupMember{}}
	g.r.tog.enter(grp, []*state{s, g.r.state("apps/a")})
	if err := g.r.awaitTogether(s, &instance{waitCh: make(chan struct{})}); err != nil {
		t.Fatal(err)
	}
}

// Whatever happens to them meanwhile and in whatever order, tiles in groups
// that overlap end up served, and nobody waits for good.
func TestTogetherAnyOrder(t *testing.T) {
	names := []string{"a", "b", "c", "d", "e", "f"}
	for seed := range uint64(40) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			g := newTogRig(t, names...)
			rng := rand.New(rand.NewPCG(seed, 7))
			g.up(names[:4]...)
			for range 12 { // some builds and starts fail, some take a moment
				n, kind := names[rng.IntN(len(names))], []string{"build", "health"}[rng.IntN(2)]
				if rng.IntN(3) == 0 {
					g.f.failNext(kind, "apps/"+n, "main", 1)
				}
			}
			var wg sync.WaitGroup
			for range 24 {
				n := names[rng.IntN(len(names))]
				some := slices.Clone(names)
				rng.Shuffle(len(some), func(i, j int) { some[i], some[j] = some[j], some[i] })
				some = some[:2+rng.IntN(4)]
				now, what := rng.IntN(2) == 0, rng.IntN(10)
				wg.Add(1)
				go func() {
					defer wg.Done()
					switch what {
					case 0, 1, 2, 3:
						<-g.change(now, some...).done
					case 4:
						g.r.Changed(g.cs[n])
					case 5:
						g.r.Stop("apps/" + n)
					case 6:
						_ = g.r.Restart(context.Background(), g.cs[n], "main", nil)
					case 7:
						g.r.BuildNow(context.Background(), g.cs[n], "main")
					default:
						g.ask(n)
					}
				}()
			}
			all := make(chan struct{})
			go func() { wg.Wait(); close(all) }()
			g.got("everything to end", all)
			g.r.tog.mu.Lock()
			if n := len(g.r.tog.of); n != 0 {
				t.Errorf("%d tiles are left in a group", n)
			}
			g.r.tog.mu.Unlock()
			g.f.mu.Lock()
			clear(g.f.fail)
			g.f.mu.Unlock()
			run := g.change(true, names...)
			g.got("the last change", run.done)
			for n, res := range run.res {
				if !res.OK {
					t.Errorf("%s: %+v", n, res)
				}
			}
			settle(t, g.r, g.f)
		})
	}
}

// A tile that failed and serves nothing is answered with how this build of
// it went, not with the error it had before.
func TestTogetherOneThatFailedBefore(t *testing.T) {
	for _, now := range []bool{false, true} {
		g := newTogRig(t, "a", "b")
		g.up("a")
		g.f.failNext("build", "apps/b", "main", 1)
		_, _ = g.r.Ensure(context.Background(), g.cs["b"])
		reached, open := g.park("build b")
		run := g.change(now, "a", "b")
		reached()
		if now {
			g.waits("a")
		} else { // nothing of b serves, so a turn's end keeps nobody waiting for it
			g.until("a to take over", func() bool { return g.ask("a") == "g2" })
		}
		open()
		run.ends(map[string]string{"a": "ok g2", "b": "ok g1"})
		settle(t, g.r, g.f)
	}
}

// waitCtx says when its caller begins to wait.
type waitCtx struct {
	context.Context
	waits chan struct{}
}

func (c waitCtx) Done() <-chan struct{} {
	c.waits <- struct{}{}
	return c.Context.Done()
}

// The same for a build now whose build another request took.
func TestBuildNowAfterAFailureAnothersBuild(t *testing.T) {
	g := newTogRig(t, "a")
	g.f.failNext("build", "apps/a", "main", 1)
	_, _ = g.r.Ensure(context.Background(), g.cs["a"])
	s := g.r.state("apps/a")
	s.mu.Lock()
	s.markLocked()
	s.mu.Unlock()
	reached, open := g.park("build a")
	go func() { _, _ = g.r.Ensure(context.Background(), g.cs["a"]) }()
	reached()
	got, in := make(chan BuildResult, 1), waitCtx{context.Background(), make(chan struct{}, 8)}
	go func() { got <- g.r.buildAnswer(in, g.cs["a"], "main", nil, func() {}, time.Now()) }()
	select {
	case res := <-got:
		t.Fatalf("answered while the build runs: %+v", res)
	case <-in.waits:
	}
	open()
	if res := <-got; !res.OK || res.Gen != 1 {
		t.Fatalf("answered %+v", res)
	}
}

// A change marks its tile and takes the build in one step: no request finds
// the tile dirty in between, takes the build itself and waits for it.
func TestTogetherMarksAndTakesInOneStep(t *testing.T) {
	g := newTogRig(t, "a")
	g.up("a")
	start, answer := g.r.beginChange(context.Background(), Change{C: g.cs["a"], Dep: "main", Rebuild: true}, false, false, time.Now())
	s := g.r.state("apps/a")
	s.mu.Lock()
	building, dirty := s.building, s.dirty
	s.mu.Unlock()
	if !building || dirty {
		t.Fatalf("building %v, dirty %v", building, dirty)
	}
	g.serves("g1", "a")
	start()
	if res := answer(); !res.OK || res.Gen != 2 {
		t.Fatalf("%+v", res)
	}
	settle(t, g.r, g.f)
}

// together starts a Together; told is closed after its last answer.
func (f *depFake) together(now bool, cs ...Change) (res map[string]BuildResult, told chan struct{}) {
	res, told = map[string]BuildResult{}, make(chan struct{})
	go func() {
		defer close(told)
		f.r.Together(context.Background(), cs, now, func(i int, b BuildResult) { res[cs[i].C.Path] = b })
	}()
	return res, told
}

func (f *depFake) got(what string, c <-chan struct{}) {
	f.t.Helper()
	select {
	case <-c:
	case <-time.After(10 * time.Second):
		f.t.Fatalf("waited 10 s for %s; log %q", what, f.takeLog())
	}
}

// depWaits returns once the new version of deployment dep of tile waits.
func (f *depFake) depWaits(tile, dep string) {
	f.t.Helper()
	s := f.r.existingStateOf(tile, dep)
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		s.mu.Lock()
		ok := s.tog.inst != nil
		s.mu.Unlock()
		if ok {
			return
		}
		if time.Now().After(deadline) {
			f.t.Fatalf("%s %s never waited; log %q", tile, dep, f.takeLog())
		}
	}
}

// Live reload may follow another deployment than the primary: that one is
// the member. Removed while it waits, it keeps nobody waiting and nothing of
// it runs on.
func TestTogetherOnADeploymentThatIsRemoved(t *testing.T) {
	for _, removed := range []bool{false, true} {
		f, _ := newDepFake(t, "apps/a", "apps/b")
		f.set("apps/a", "dev", "worktree")
		for _, d := range [][2]string{{"apps/a", "main"}, {"apps/a", "dev"}, {"apps/b", "main"}} {
			f.ensure(d[0], d[1])
		}
		f.settle()
		hold := make(chan struct{})
		f.mu.Lock()
		f.hold, f.holdFor = hold, dk("apps/b", "main")
		f.mu.Unlock()
		res, told := f.together(false, Change{C: f.comps["apps/a"], Dep: "dev", Rebuild: true}, Change{C: f.comps["apps/b"], Dep: "main", Rebuild: true})
		f.depWaits("apps/a", "dev")
		if got := f.ensure("apps/a", "dev"); got != "g1" {
			t.Fatalf("dev answers %s", got)
		}
		if removed {
			f.mu.Lock()
			delete(f.code, dk("apps/a", "dev")) // the record first, as the plane does
			f.mu.Unlock()
			f.r.StopDeployment("apps/a", "dev")
			f.mu.Lock()
			for _, g := range f.gens {
				if g.dep == "dev" && !g.closed {
					t.Errorf("dev g%d runs after its removal", g.gen)
				}
			}
			f.mu.Unlock()
		}
		close(hold)
		f.got("the answers", told)
		if a, b := res["apps/a"], res["apps/b"]; !b.OK || b.Gen != 2 || a.OK == removed || a.Deployment != "dev" || !removed && a.Gen != 2 {
			t.Errorf("removed %v: %+v, %+v", removed, a, b)
		}
		if got := f.ensure("apps/a", "main"); got != "g1" {
			t.Errorf("main, which nothing was saved for, answers %s", got)
		}
	}
}

// A VM with files stops its old version before the new one starts: nobody
// serves the tile then, so it doesn't wait. The others wait for it.
func TestTogetherAVMWithFiles(t *testing.T) {
	f, _ := newDepFake(t, "apps/x", "apps/b", "apps/c")
	vmBooks(t, f, 4, true)
	db := filepath.Join(f.root, ".xbin", "resenc", "workspace", "db")
	if err := os.MkdirAll(db, 0o755); err != nil {
		t.Fatal(err)
	}
	setMounted(t, db, true)
	f.r.EnvForComponent = func(c *registry.Component) []string {
		if c.Path == "apps/x" {
			return []string{"XBIN_RES_DB=" + filepath.Join(db, "db.sqlite")}
		}
		return nil
	}
	x, _ := f.r.Reg.Component("apps/x") // its manifest says vm
	f.comps["apps/x"] = x
	if !f.r.stopFirst(x) {
		t.Fatal("the fixture isn't a VM with files")
	}
	for _, tile := range []string{"apps/x", "apps/b", "apps/c"} {
		f.ensure(tile, "main")
	}
	f.settle()
	hold := make(chan struct{})
	f.mu.Lock()
	f.hold, f.holdFor = hold, dk("apps/c", "main")
	f.mu.Unlock()
	res, told := f.together(false, Change{C: x, Dep: "main", Rebuild: true}, Change{C: f.comps["apps/b"], Dep: "main", Rebuild: true}, Change{C: f.comps["apps/c"], Dep: "main", Rebuild: true})
	f.depWaits("apps/b", "main")
	if got := f.ensure("apps/x", "main"); got != "g2" { // while c still builds
		t.Fatalf("the VM answers %s", got)
	}
	if got := f.ensure("apps/b", "main"); got != "g1" {
		t.Fatalf("b answers %s", got)
	}
	close(hold)
	f.got("the answers", told)
	for tile, r := range res {
		if !r.OK || r.Gen != 2 {
			t.Errorf("%s: %+v", tile, r)
		}
	}
}

// Who waits for a change's answer starts nothing: a tile stopped while its
// new version waited stays down until somebody asks for it.
func TestTogetherAnswerStartsNothing(t *testing.T) {
	g := newTogRig(t, "a", "b")
	g.up("a", "b")
	grp := &group{members: map[*state]*groupMember{}}
	ms := g.r.tog.enter(grp, []*state{g.r.state("apps/a"), g.r.state("apps/b")})
	start, answer := g.r.beginChange(context.Background(), Change{C: g.cs["a"], Dep: "main", Rebuild: true}, false, false, time.Now())
	start()
	g.waits("a")
	g.r.Stop("apps/a")
	g.until("a's build to end", func() bool { return g.r.PrimaryState("apps/a") != "starting" })
	if res := answer(); res.OK || !res.Stopped {
		t.Fatalf("answered %+v", res)
	}
	if got := statusOf(g.r, "apps/a"); got != "idle g2" {
		t.Fatalf("a after its stop: %s", got)
	}
	for _, m := range ms {
		g.r.tog.done(m)
	}
	g.serves("g3", "a") // somebody asks
	settle(t, g.r, g.f)
}

// fullTurns leaves r one turn for a group's members, and takes it.
func fullTurns(r *Runner) (free func()) {
	r.tog.turns = make(chan struct{}, 1)
	r.tog.turns <- struct{}{}
	return func() { <-r.tog.turns }
}

// A group's members are built and started a few at a time: a small machine
// that starts 50 backends at once sees most of them miss their health
// deadline. What waits to take over has given its turn back.
func TestTogetherAFewAtOnce(t *testing.T) {
	var names []string
	for i := range 50 {
		names = append(names, fmt.Sprintf("t%d", i))
	}
	g := newTogRig(t, names...)
	g.up(names...)
	g.r.tog.turns = make(chan struct{}, 3)
	under := map[string]bool{} // from its build to its health check's end
	most := 0
	build, healthy := g.r.engine.build, g.r.engine.healthy
	g.r.engine.build = func(c *registry.Component) (string, error) {
		g.mu.Lock()
		under[c.Path] = true
		most = max(most, len(under))
		g.mu.Unlock()
		time.Sleep(time.Millisecond)
		return build(c)
	}
	g.r.engine.healthy = func(c *registry.Component, inst *instance) error {
		defer func() { g.mu.Lock(); delete(under, c.Path); g.mu.Unlock() }()
		return healthy(c, inst)
	}
	run := g.change(false, names...)
	g.got("all 50", run.done)
	for n, res := range run.res {
		if !res.OK || res.Gen != 2 {
			t.Errorf("%s: %+v", n, res)
		}
	}
	if len(run.res) != 50 || most > 3 {
		t.Errorf("%d answers, %d at once", len(run.res), most)
	}
	settle(t, g.r, g.f)
	if n := len(g.r.tog.turns); n != 0 {
		t.Errorf("%d turns weren't given back", n)
	}
}

// Whoever is waited for waits for no turn: those who have them may be the
// ones that ask. Another tile's build has none to wait for.
func TestTogetherATurnIsNotForWhoIsAsked(t *testing.T) {
	g := newTogRig(t, "a", "b", "c")
	free := fullTurns(g.r)
	run := g.change(true, "b") // nothing of it runs
	g.until("b to be building", func() bool { return g.r.PrimaryState("apps/b") == "building" })
	g.serves("g1", "b")
	run.ends(map[string]string{"b": "ok g1"})
	g.serves("g1", "c")

	run = g.change(false, "b") // its version serves, so a request doesn't wait
	g.until("b to be building", func() bool { return g.r.PrimaryState("apps/b") == "building" })
	g.serves("g1", "b")
	if n := g.builds("b"); n != 1 {
		t.Errorf("b was built %d times before its turn", n)
	}
	if err := g.r.Restart(context.Background(), g.cs["b"], "main", nil); err != nil { // a deploy does
		t.Fatal(err)
	}
	g.serves("g3", "b")
	g.got("Together to return", run.done)

	run = g.change(false, "b")
	free()
	run.ends(map[string]string{"b": "ok g4"})
	settle(t, g.r, g.f)
	if !errors.Is(errStoppedWait, errRetryStart) || !errors.Is(errEndedWait, errExited) {
		t.Fatal("why a waiting version ended decides whether it starts again")
	}
}
