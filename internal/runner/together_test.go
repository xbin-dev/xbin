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

	"github.com/xbin-dev/xbin/internal/events"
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
	asks   map[string]string   // tile → the one each of its versions asks as it starts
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
	// The orders of a group, not how many go at once: with two processors a
	// parked build or start would be a turn that another one waits for.
	g.r.tog.compiles, g.r.tog.starts = make(chan struct{}, 16), make(chan struct{}, 16)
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
		if n := g.asks[short(c)]; n != "" {
			if got := g.ask(n); strings.Contains(got, context.DeadlineExceeded.Error()) {
				t.Errorf("%s, asked by the start of %s, doesn't answer", n, short(c))
			}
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

// build builds a member as somebody who waits for it.
func (g *togRig) build(n string) BuildResult {
	s := g.r.state("apps/" + n)
	s.mu.Lock()
	g.r.markLocked(s)
	s.mu.Unlock()
	return g.r.buildAnswer(context.Background(), g.cs[n], "main", nil, func() {}, time.Now())
}

// enter puts states into grp, as a change that has marked them does.
func (g *togRig) enter(grp *group, states []*state) []*groupMember {
	ms := g.r.tog.enter(grp, states, nil)
	g.r.tog.marked(grp, false)
	return ms
}

// arrives says that a member that nothing builds here is compiled.
func (g *togRig) arrives(n string) {
	s := g.r.state("apps/" + n)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dirty = false // its build has begun
	if m, _, err := g.r.arrive(s, compiled); m == nil || err != nil {
		g.t.Fatalf("%s doesn't arrive: %v", n, err)
	}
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

// The two waits, by what the last one is parked in meanwhile: the others are
// compiled and wait for its build, or are up and wait for its start.
var bothWaits = []string{"build", "health"}

func eachWait(t *testing.T, f func(t *testing.T, kind string)) {
	for _, kind := range bothWaits {
		t.Run("the last one's "+kind, func(t *testing.T) { f(t, kind) })
	}
}

// waits returns once the new versions of tiles wait for the others: compiled
// (kind "build") or up ("health").
func (g *togRig) waits(kind string, tiles ...string) {
	g.t.Helper()
	for _, n := range tiles {
		g.until(n+" to wait for the others' "+kind, func() bool { return g.r.state("apps/" + n).waitsAs(kind) })
	}
}

func (s *state) waitsAs(kind string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tog.at != nil && s.tog.wake != nil && (s.tog.at.inst != nil) == (kind == "health")
}

// started is how many versions of tile n were started since the log was
// taken.
func (g *togRig) started(n string) int { return g.logged("start", n) }

func (g *togRig) logged(what, n string) (k int) {
	g.f.mu.Lock()
	defer g.f.mu.Unlock()
	for _, l := range g.f.log {
		if strings.HasPrefix(l, what+" apps/"+n+" ") {
			k++
		}
	}
	return k
}

// runs is how many versions of tile n run.
func (g *togRig) runs(n string) (k int) {
	g.f.mu.Lock()
	defer g.f.mu.Unlock()
	for _, x := range g.f.gens {
		if x.tile == "apps/"+n && !x.closed {
			k++
		}
	}
	return k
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
	eachWait(t, func(t *testing.T, kind string) {
		g := newTogRig(t, "a", "b", "c")
		g.up("a", "b", "c")
		reached, open := g.park(kind + " c")
		run := g.change(false, "a", "b", "c")
		reached()
		g.waits(kind, "a", "b")
		g.serves("g1", "a", "b", "c")
		run.silent()
		// compiled, nothing starts before the last one is; its state says so
		state, starts, phases := "building", 0, 0
		if kind == "health" {
			state, starts, phases = "starting", 1, 3
		}
		for _, n := range []string{"a", "b"} {
			if got, w := g.r.PrimaryState("apps/"+n), g.r.WaitsTogether("apps/"+n); g.started(n) != starts || got != state || w != (kind == "health") {
				t.Errorf("%s was started %d times; it is %s, up and waiting: %v", n, g.started(n), got, w)
			}
		}
		for _, e := range g.raw() {
			switch e.Type {
			case "build-ok":
				t.Errorf("%s was announced before the others were up", e.Component)
			case "backend-starting":
				phases--
			}
		}
		if phases != 0 {
			t.Errorf("%d too few were announced as starting", phases)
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
	})
}

// raw is the events since the last take.
func (g *togRig) raw() (out []events.Event) {
	for {
		select {
		case e := <-g.tp.ch:
			out = append(out, e)
		default:
			return out
		}
	}
}

func TestTogetherOneFails(t *testing.T) {
	eachWait(t, func(t *testing.T, kind string) {
		g := newTogRig(t, "a", "b", "c")
		g.up("a", "b", "c")
		reached, open := g.park(kind + " c")
		g.f.failNext(kind, "apps/c", "main", 2) // a start is tried once more
		run := g.change(false, "a", "b", "c")
		reached()
		g.waits(kind, "a", "b")
		g.serves("g1", "a", "b", "c")
		open()
		phase := map[string]string{"build": "build g1", "health": "start g1"}[kind]
		run.ends(map[string]string{"a": "ok g2", "b": "ok g2", "c": phase})
		g.serves("g2", "a", "b")
		g.serves("g1", "c")
		settle(t, g.r, g.f)
	})
}

// One time limit for both waits, which begins when the first is compiled.
// Once it is over nobody waits, at either.
func TestTogetherOneNeverEnds(t *testing.T) {
	eachWait(t, func(t *testing.T, kind string) {
		g := newTogRig(t, "a", "b", "c")
		g.up("a", "b", "c")
		built, compiled := g.park("build c")
		run := g.change(false, "a", "b", "c")
		built()
		g.waits("build", "a", "b")
		timers := g.timers.live()
		if len(timers) != 1 || timers[0].d != togetherMax {
			t.Fatalf("the group's timers: %+v", timers)
		}
		open := compiled
		if kind == "health" {
			reached, start := g.park("health c")
			compiled()
			reached()
			g.waits("health", "a", "b")
			if now := g.timers.live(); len(now) != 1 || now[0] != timers[0] {
				t.Fatalf("the second wait's timers: %+v", now)
			}
			open = start
		}
		g.timers.fire(g.f, timers[0])
		run.wait(2) // a and b are told of without c
		run.mu.Lock()
		both := run.then["a"] == "g2" && run.then["b"] == "g2" || kind == "build" // then each starts and takes over by itself
		if _, ok := run.res["c"]; ok || !both {
			t.Errorf("after five minutes: %v, served %v", run.res, run.then)
		}
		run.mu.Unlock()
		g.serves("g2", "a", "b")
		g.serves("g1", "c")
		open()
		run.ends(map[string]string{"a": "ok g2", "b": "ok g2", "c": "ok g2"})
		settle(t, g.r, g.f)
		if left := g.timers.live(); len(left) != 0 {
			t.Errorf("%d timers left", len(left))
		}
	})
}

// A build now builds an idle tile too; it starts and takes over at once, and
// the others wait for it. (At a turn's end nobody does:
// together_later_test.go.)
func TestTogetherIdle(t *testing.T) {
	eachWait(t, func(t *testing.T, kind string) {
		g := newTogRig(t, "a", "b", "c")
		g.up("a", "b")
		reached, open := g.park(kind + " b")
		run := g.change(true, "a", "b", "c")
		reached()
		g.waits(kind, "a")
		g.until("c to serve", func() bool { return g.r.PrimaryState("apps/c") == "healthy" })
		g.serves("g1", "a", "b", "c")
		run.silent()
		open()
		run.ends(map[string]string{"a": "ok g2", "b": "ok g2", "c": "ok g1"})
		settle(t, g.r, g.f)
	})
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
		_, openB := g.park("health b")
		run := g.change(false, "a", "b")
		g.waits("health", "a")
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
	for _, runs := range []bool{true, false} {
		t.Run(fmt.Sprintf("one whose build that request takes (it runs %v)", runs), func(t *testing.T) {
			// b was compiled, so a starts; b's start failed, somebody saved it,
			// and nobody builds it yet when a's start asks it. The request takes
			// b's build, and must wait neither for a, which waits for it, nor
			// for a turn: others have those to compile, a the one to start.
			g := newTogRig(t, "a", "b")
			g.up("a")
			if runs {
				g.up("b")
			}
			fullTurns(g.r)
			g.r.tog.starts = make(chan struct{}, 1)
			sb := g.r.state("apps/b")
			grp := &group{members: map[*state]*groupMember{}}
			ms := g.enter(grp, []*state{g.r.state("apps/a"), sb})
			g.arrives("b")
			sb.mu.Lock()
			sb.dirty = true
			sb.mu.Unlock()
			var met string
			g.starts["a"] = func() { met = g.ask("b") }
			a := make(chan BuildResult, 1)
			go func() { a <- g.build("a") }()
			res := <-a // a request can wait no longer than the build
			if !res.OK || met != "g1" {
				t.Fatalf("a: %+v; its start met b's %s, want g1", res, met)
			}
			g.serves("g2", "a")
			g.until("b to serve its new version", func() bool { return g.ask("b") == map[bool]string{true: "g2", false: "g1"}[runs] })
			g.r.tog.done(ms[0], grp)
			g.r.tog.done(ms[1], grp)
		})
	}
}

// While a version waits its tile is saved again: it is built again, in its
// place, and nobody ever meets the one in between. One that only was
// compiled is never started.
func TestTogetherSavedWhileItWaits(t *testing.T) {
	eachWait(t, func(t *testing.T, kind string) {
		for _, what := range []string{"save", "grant"} {
			t.Run(what, func(t *testing.T) {
				g := newTogRig(t, "a", "b")
				g.up("a", "b")
				_, openB := g.park(kind + " b")
				run := g.change(false, "a", "b")
				g.waits(kind, "a")
				reached, openA := g.park("build a")
				switch what {
				case "save":
					g.r.ChangedSaved(g.cs["a"], "main", time.Now())
				case "grant":
					g.r.ChangedTile(g.cs["a"])
				}
				reached()
				g.serves("g1", "a", "b") // a request isn't kept by the save either
				openB()
				g.waits(kind, "b") // it waits for a's second build
				gen := map[string]int{"build": 2, "health": 3}[kind]
				if n := g.started("b"); n != gen-2 {
					t.Errorf("b was started %d times while a is compiled again", n)
				}
				openA()
				run.ends(map[string]string{"a": fmt.Sprintf("ok g%d", gen), "b": "ok g2"})
				settle(t, g.r, g.f)
				log := g.f.takeLog()
				if kind == "health" && !slices.Contains(log, "stop apps/a main g2") {
					t.Errorf("the version that was old before it served runs on: %q", log)
				}
				if n := len(slices.DeleteFunc(log, func(l string) bool { return l != "build apps/a main@worktree" })); n != 2 {
					t.Errorf("a was built %d times", n)
				}
			})
		}
	})
}

// One that is built again after the others have started is waited for by
// them, up, and waits for nobody's compile itself.
func TestTogetherBuiltAgainAfterTheOthersStarted(t *testing.T) {
	g := newTogRig(t, "a", "b", "c")
	g.up("a", "b", "c")
	_, openC := g.park("health c")
	run := g.change(false, "a", "b", "c")
	g.waits("health", "a", "b")
	reached, openA := g.park("build a")
	g.r.Changed(g.cs["a"])
	reached()
	g.waits("health", "b")
	openA()
	g.until("a's third version to wait, up", func() bool { return g.r.state("apps/a").waitsAs("health") && g.started("a") == 2 })
	g.serves("g1", "a", "b", "c")
	openC()
	run.ends(map[string]string{"a": "ok g3", "b": "ok g2", "c": "ok g2"})
	settle(t, g.r, g.f)
}

// A save that comes while a version waits for its turn to start has it built
// again, too, and gives the turn to others.
func TestTogetherSavedInLineToStart(t *testing.T) {
	g := newTogRig(t, "a", "b")
	g.up("a", "b")
	g.r.tog.starts = make(chan struct{}, 1)
	g.r.tog.starts <- struct{}{}
	run := g.change(false, "a", "b")
	inLine := func(n string) {
		s := g.r.state("apps/" + n)
		g.until(n+" to wait for its turn to start", func() bool {
			g.r.tog.mu.Lock()
			all := true
			for _, m := range g.r.tog.of {
				all = all && m.at == compiled
			}
			g.r.tog.mu.Unlock()
			return all && s.waitsAs("build")
		})
	}
	inLine("a")
	inLine("b")
	g.serves("g1", "a", "b")
	g.r.Changed(g.cs["a"])
	g.until("a's second build", func() bool { return g.builds("a") == 2 })
	inLine("a")
	if n := g.started("a") + g.started("b"); n != 0 {
		t.Errorf("%d were started without a turn", n)
	}
	g.f.seal("apps/b", true)
	g.r.Stop("apps/b") // and a stop lets it go
	g.until("b's build to end", func() bool { return g.r.PrimaryState("apps/b") == "idle" })
	<-g.r.tog.starts
	g.got("Together to return", run.done)
	if res := run.res["b"]; res.OK || !res.Stopped || g.started("b") != 0 {
		t.Errorf("b, which was stopped: %+v, started %d times", res, g.started("b"))
	}
	g.serves("g2", "a")
	settle(t, g.r, g.f)
	if n := len(g.r.tog.starts); n != 0 {
		t.Errorf("%d turns weren't given back", n)
	}
}

// A save in the very moment a version gets its turn to start: the turn goes
// back with it.
func TestTogetherSavedAsItsTurnComes(t *testing.T) {
	g := newTogRig(t, "a")
	g.up("a")
	starts := make(chan struct{}, 1)
	starts <- struct{}{}
	g.r.tog.starts = starts
	run := g.change(false, "a")
	g.waits("build", "a")
	s := g.r.state("apps/a")
	s.mu.Lock()
	<-starts // …and it takes it
	g.until("a to take the turn", func() bool { return len(starts) == 1 })
	g.r.markLocked(s)
	s.mu.Unlock()
	run.ends(map[string]string{"a": "ok g2"})
	settle(t, g.r, g.f)
	if g.builds("a") != 2 || g.started("a") != 1 || len(starts) != 0 {
		t.Errorf("built %d times, started %d times, %d turns taken", g.builds("a"), g.started("a"), len(starts))
	}
}

// A save the waiting version already read (the watcher tells of it late)
// moves nothing.
func TestTogetherLateBatch(t *testing.T) {
	eachWait(t, func(t *testing.T, kind string) {
		g := newTogRig(t, "a", "b")
		g.up("a", "b")
		saved := time.Now()
		time.Sleep(time.Millisecond) // the build begins after the save
		_, openB := g.park(kind + " b")
		run := g.change(false, "a", "b")
		g.waits(kind, "a")
		g.r.ChangedSaved(g.cs["a"], "main", saved)
		openB()
		run.ends(map[string]string{"a": "ok g2", "b": "ok g2"})
		settle(t, g.r, g.f)
	})
}

// A restart or a deploy asked for while a version waits has its turn at
// once: the version starts and takes over, then the restart runs.
func TestTogetherRestartedWhileItWaits(t *testing.T) {
	eachWait(t, func(t *testing.T, kind string) {
		g := newTogRig(t, "a", "b")
		g.up("a", "b")
		_, openB := g.park(kind + " b")
		run := g.change(false, "a", "b")
		g.waits(kind, "a")
		if err := g.r.Restart(context.Background(), g.cs["a"], "main", nil); err != nil {
			t.Fatal(err)
		}
		g.serves("g3", "a")
		g.serves("g1", "b")
		openB()
		g.got("Together to return", run.done)
		g.serves("g2", "b")
		settle(t, g.r, g.f)
	})
}

// Live reload leaves a tile while its version waits (a pause committed):
// that version never serves, and the others don't wait for it.
func TestTogetherPausedWhileItWaits(t *testing.T) {
	eachWait(t, func(t *testing.T, kind string) {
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
		_, openB := g.park(kind + " b")
		run := g.change(false, "a", "b")
		g.waits(kind, "a")
		mu.Lock()
		paused = true
		mu.Unlock()
		openB()
		run.ends(map[string]string{"a": "ok g1", "b": "ok g2"})
		g.serves("g1", "a")
		g.serves("g2", "b")
		settle(t, g.r, g.f)
	})
}

// A member that is stopped (its tile disabled, or deleted) keeps nobody
// waiting, whether it still builds or waits itself, and nothing of it runs
// once the stop returned: what waited to start never does.
func TestTogetherStopped(t *testing.T) {
	eachWait(t, func(t *testing.T, kind string) {
		t.Run("while the others wait for it", func(t *testing.T) {
			g := newTogRig(t, "a", "b", "c")
			g.up("a", "b", "c")
			reached, open := g.park(kind + " c")
			run := g.change(false, "a", "b", "c")
			reached()
			g.waits(kind, "a", "b")
			g.f.seal("apps/c", true)
			g.r.Stop("apps/c")
			g.until("the others to take over", func() bool { return g.ask("a") == "g2" && g.ask("b") == "g2" })
			open()
			g.got("Together to return", run.done)
			settle(t, g.r, g.f)
			if n := g.runs("c"); n != 0 {
				t.Fatalf("%d versions of a stopped tile run", n)
			}
		})
		t.Run("while it waits", func(t *testing.T) {
			g := newTogRig(t, "a", "b", "c")
			g.up("a", "b", "c")
			reached, open := g.park(kind + " c")
			run := g.change(false, "a", "b", "c")
			reached()
			g.waits(kind, "a", "b")
			for _, gen := range []int{1, 2} { // its log, which the answer doesn't quote
				writeLog(t, g.r, "apps/a", gen)
			}
			g.f.seal("apps/a", true)
			g.r.Stop("apps/a")
			if n := g.runs("a"); n != 0 {
				t.Fatalf("%d versions of a stopped tile run", n)
			}
			g.waits(kind, "b") // it still waits for c
			open()
			g.got("Together to return", run.done)
			if n := g.runs("a"); n != 0 {
				t.Fatalf("%d versions of a stopped tile run after the others took over", n)
			}
			run.mu.Lock()
			if a := run.res["a"]; a.OK || !a.Stopped || a.Phase != PhaseStart || a.Log != nil || !run.res["b"].OK || !run.res["c"].OK {
				t.Errorf("answers %+v", run.res)
			}
			run.mu.Unlock()
			// allowed again, the next request starts it
			g.f.seal("apps/a", false)
			g.serves(map[string]string{"build": "g2", "health": "g3"}[kind], "a")
			settle(t, g.r, g.f)
		})
	})
}

// writeLog is what a start of version gen of tile leaves in its log.
func writeLog(t *testing.T, r *Runner, tile string, gen int) {
	t.Helper()
	p := filepath.Join(r.Root, deploymentLog(tile, "main"))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	fmt.Fprintf(f, "--- gen %d start now ---\nhello from %d\n", gen, gen)
}

// The old version ends while the new one waits: nobody serves the tile, so
// the new one does, at once.
func TestTogetherOldVersionEnds(t *testing.T) {
	eachWait(t, func(t *testing.T, kind string) {
		g := newTogRig(t, "a", "b")
		g.up("a", "b")
		old := g.f.cur["apps/a"]
		_, openB := g.park(kind + " b")
		run := g.change(false, "a", "b")
		g.waits(kind, "a")
		g.f.mu.Lock()
		g.f.gens[old].closed = true
		close(old.waitCh)
		g.f.mu.Unlock()
		g.until("a to be served again", func() bool { return g.ask("a") != "g1" })
		g.serves("g1", "b")
		openB()
		g.got("Together to return", run.done)
		settle(t, g.r, g.f)
	})
}

// The new version ends by itself while it waits: it doesn't take over, the
// old one serves on, and its answer says so.
func TestTogetherNewVersionEnds(t *testing.T) {
	g := newTogRig(t, "a", "b")
	g.up("a", "b")
	_, openB := g.park("health b")
	run := g.change(false, "a", "b")
	g.waits("health", "a")
	g.f.crash("apps/a", "main") // the last that passed health: the one that waits
	g.until("a's failure", func() bool { return strings.HasPrefix(statusOf(g.r, "apps/a"), "healthy g2 · the new backend ended") })
	openB()
	run.ends(map[string]string{"a": "start g1", "b": "ok g2"})
	g.serves("g1", "a")
	g.serves("g2", "b")
}

// Two groups that share a tile are one: neither can wait for the other, and
// all take over together. The one they share is built again; where the first
// group has started already, it is waited for up.
func TestTogetherTwoGroups(t *testing.T) {
	eachWait(t, func(t *testing.T, kind string) {
		g := newTogRig(t, "a", "b", "c")
		g.up("a", "b", "c")
		reachedB, openB := g.park(kind + " b")
		one := g.change(false, "a", "b")
		reachedB()
		g.waits(kind, "a")
		reachedC, openC := g.park("build c")
		two := g.change(false, "b", "c")
		reachedC()
		openB()
		g.until("b's second build to wait", func() bool { return g.builds("b") == 2 && g.r.state("apps/b").waitsAs("build") })
		g.serves("g1", "a", "b", "c")
		if n := len(g.timers.live()); n != 1 {
			t.Errorf("%d timers for one group", n)
		}
		openC()
		b := map[string]string{"build": "ok g2", "health": "ok g3"}[kind]
		one.ends(map[string]string{"a": "ok g2", "b": b})
		two.ends(map[string]string{"b": b, "c": "ok g2"})
		settle(t, g.r, g.f)
	})
}

// …the other way round as well, with both groups' first members waiting.
func TestTogetherTwoGroupsCrossed(t *testing.T) {
	eachWait(t, func(t *testing.T, kind string) {
		g := newTogRig(t, "a", "b", "c", "d")
		g.up("a", "b", "c", "d")
		_, openB := g.park(kind + " b")
		one := g.change(false, "a", "b")
		g.waits(kind, "a")
		_, openD := g.park(kind + " d")
		two := g.change(false, "c", "d")
		g.waits(kind, "c")
		three := g.change(false, "a", "c") // now all four are one
		g.until("both rebuilds", func() bool { return g.builds("a") == 2 && g.builds("c") == 2 })
		g.waits(kind, "a", "c")
		openB()
		g.waits(kind, "b")
		g.serves("g1", "a", "b", "c", "d")
		openD()
		again := map[string]string{"build": "ok g2", "health": "ok g3"}[kind]
		one.ends(map[string]string{"a": again, "b": "ok g2"})
		two.ends(map[string]string{"c": again, "d": "ok g2"})
		three.ends(map[string]string{"a": again, "c": again})
		settle(t, g.r, g.f)
		if left := g.timers.live(); len(left) != 0 {
			t.Fatalf("%d timers left", len(left))
		}
	})
}

// xbind stops while versions wait: nothing keeps it, and nothing runs on.
func TestTogetherXbindStops(t *testing.T) {
	eachWait(t, func(t *testing.T, kind string) {
		g := newTogRig(t, "a", "b", "c")
		g.up("a", "b", "c")
		reached, open := g.park(kind + " c")
		run := g.change(false, "a", "b", "c")
		reached()
		g.waits(kind, "a", "b")
		stopped := make(chan struct{})
		go func() { g.r.StopAll(); close(stopped) }()
		g.got("StopAll to return with versions that wait", stopped)
		g.until("what waits to end", func() bool {
			return g.r.existingState("apps/a").down() && g.r.existingState("apps/b").down()
		})
		open()
		g.got("Together to return", run.done)
		g.f.mu.Lock()
		defer g.f.mu.Unlock()
		for _, x := range g.f.gens {
			if !x.closed {
				t.Errorf("%s g%d runs after StopAll", x.tile, x.gen)
			}
		}
	})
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
	g.enter(grp, []*state{s, g.r.state("apps/a")})
	if err := g.r.awaitTogether(s, &instance{waitCh: make(chan struct{})}); err != nil {
		t.Fatal(err)
	}
	if _, err := g.r.awaitCompiled(s, g.cs["a"], func() {}); err != nil {
		t.Fatal(err)
	}
}

// Whatever happens to them meanwhile and in whatever order, tiles in groups
// that overlap end up served, and nobody waits for good: not with a single
// turn to compile and one to start either, while every start asks the next
// tile.
func TestTogetherAnyOrder(t *testing.T) {
	names := []string{"a", "b", "c", "d", "e", "f"}
	for seed := range uint64(80) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			g := newTogRig(t, names...)
			rng := rand.New(rand.NewPCG(seed, 7))
			if seed >= 40 {
				g.r.tog.compiles, g.r.tog.starts = make(chan struct{}, 1), make(chan struct{}, 1)
				g.asks = map[string]string{"a": "b", "b": "c", "c": "d", "d": "e", "e": "f"}
			}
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
			g.waits("build", "a")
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
	g.r.markLocked(s)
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
	start, answer := g.r.beginChange(context.Background(), Change{C: g.cs["a"], Dep: "main", Rebuild: true}, &group{}, false, false, time.Now())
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
		ok := s.tog.at != nil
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

// A VM with files stops its old version before the new one starts: it waits
// for the others to be compiled before that, so that its old version serves
// for as long as theirs do, and for nobody to be up. The others wait for it.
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
	f.takeLog()
	compiles, starts := make(chan struct{}), make(chan struct{})
	f.mu.Lock()
	f.hold, f.holdFor = compiles, dk("apps/c", "main")
	f.mu.Unlock()
	healthy := f.r.engine.healthy
	f.r.engine.healthy = func(c *registry.Component, inst *instance) error {
		if c.Path == "apps/c" {
			<-starts
		}
		return healthy(c, inst)
	}
	res, told := f.together(false, Change{C: x, Dep: "main", Rebuild: true}, Change{C: f.comps["apps/b"], Dep: "main", Rebuild: true}, Change{C: f.comps["apps/c"], Dep: "main", Rebuild: true})
	f.depWaits("apps/b", "main")
	f.depWaits("apps/x", "main")
	for _, tile := range []string{"apps/x", "apps/b", "apps/c"} { // while c compiles
		if got := f.ensure(tile, "main"); got != "g1" {
			t.Fatalf("%s answers %s", tile, got)
		}
	}
	for _, l := range f.takeLog() {
		if !strings.HasPrefix(l, "build ") {
			t.Errorf("before all were compiled: %s", l)
		}
	}
	close(compiles)
	for deadline := time.Now().Add(10 * time.Second); f.ensure("apps/x", "main") != "g2"; time.Sleep(time.Millisecond) { // while c starts
		if time.Now().After(deadline) {
			t.Fatalf("the VM waits for c's start; log %q", f.takeLog())
		}
	}
	if got := f.ensure("apps/b", "main"); got != "g1" {
		t.Fatalf("b answers %s", got)
	}
	close(starts)
	f.got("the answers", told)
	for tile, r := range res {
		if !r.OK || r.Gen != 2 {
			t.Errorf("%s: %+v", tile, r)
		}
	}
}

// What a tile's setup script installs is made before it waits: it may take
// as long as a compile.
func TestTogetherSetupBeforeTheWait(t *testing.T) {
	f, _ := newDepFake(t, "apps/a", "apps/b")
	f.r.Rootfs = t.TempDir()
	for _, tile := range []string{"apps/a", "apps/b"} {
		f.ensure(tile, "main")
	}
	f.settle()
	f.takeLog()
	c := *f.comps["apps/b"]
	c.Manifest.Setup = "pip install flask"
	f.comps["apps/b"] = &c
	dir := f.r.envLayerDir(&c) // its script runs until the lock is let go
	mu := layerLock(dir)
	mu.Lock()
	res, told := f.together(false, Change{C: f.comps["apps/a"], Dep: "main", Rebuild: true}, Change{C: &c, Dep: "main", Rebuild: true})
	f.depWaits("apps/a", "main")
	for _, l := range f.takeLog() {
		if !strings.HasPrefix(l, "build ") {
			t.Errorf("while b's setup runs: %s", l)
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".ok"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	mu.Unlock()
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
	ms := g.enter(grp, []*state{g.r.state("apps/a"), g.r.state("apps/b")})
	start, answer := g.r.beginChange(context.Background(), Change{C: g.cs["a"], Dep: "main", Rebuild: true}, &group{}, false, false, time.Now())
	start()
	g.waits("build", "a")
	g.r.Stop("apps/a")
	g.until("a's build to end", func() bool { return g.r.PrimaryState("apps/a") != "building" })
	if res := answer(); res.OK || !res.Stopped {
		t.Fatalf("answered %+v", res)
	}
	if got := statusOf(g.r, "apps/a"); got != "idle g1" {
		t.Fatalf("a after its stop: %s", got)
	}
	for _, m := range ms {
		g.r.tog.done(m, grp)
	}
	g.serves("g2", "a") // somebody asks
	settle(t, g.r, g.f)
}

// A group's members are compiled a few at a time, and then started a few at
// a time: a small machine that starts 50 backends at once sees most of them
// miss their health deadline. What waits has given its turn back.
func TestTogetherAFewAtOnce(t *testing.T) {
	var names []string
	for i := range 50 {
		names = append(names, fmt.Sprintf("t%d", i))
	}
	g := newTogRig(t, names...)
	g.up(names...)
	g.r.tog.compiles, g.r.tog.starts = make(chan struct{}, 3), make(chan struct{}, 2)
	compiled := 0
	under, most := map[string]int{}, map[string]int{}
	in := func(what string, d int) {
		g.mu.Lock()
		defer g.mu.Unlock()
		under[what] += d
		most[what] = max(most[what], under[what])
		if what == "start" && compiled != 50 {
			t.Errorf("one starts while %d are compiled", compiled)
		}
	}
	e := g.r.engine
	build, start, healthy := e.build, e.start, e.healthy
	e.build = func(c *registry.Component) (string, error) {
		in("compile", 1)
		defer in("compile", -1)
		time.Sleep(time.Millisecond)
		defer func() { g.mu.Lock(); compiled++; g.mu.Unlock() }()
		return build(c)
	}
	e.start = func(c *registry.Component, bin string, gen int) (*instance, error) {
		in("start", 1)
		return start(c, bin, gen)
	}
	e.healthy = func(c *registry.Component, inst *instance) error {
		defer in("start", -1)
		time.Sleep(time.Millisecond)
		return healthy(c, inst)
	}
	run := g.change(false, names...)
	g.got("all 50", run.done)
	for n, res := range run.res {
		if !res.OK || res.Gen != 2 {
			t.Errorf("%s: %+v", n, res)
		}
	}
	if len(run.res) != 50 || most["compile"] > 3 || most["start"] > 2 {
		t.Errorf("%d answers; at once %v", len(run.res), most)
	}
	settle(t, g.r, g.f)
	if n := len(g.r.tog.compiles) + len(g.r.tog.starts); n != 0 {
		t.Errorf("%d turns weren't given back", n)
	}
}

// fullTurns leaves r one turn to compile for a group's members, and takes
// it.
func fullTurns(r *Runner) (free func()) {
	r.tog.compiles = make(chan struct{}, 1)
	r.tog.compiles <- struct{}{}
	return func() { <-r.tog.compiles }
}

// Whoever is waited for waits for no turn, neither to compile nor to start:
// those who have them may be the ones that ask. Another tile's build has
// none to wait for.
func TestTogetherATurnIsNotForWhoIsAsked(t *testing.T) {
	for _, what := range []string{"compile", "start"} {
		t.Run(what, func(t *testing.T) {
			g := newTogRig(t, "a", "b", "c")
			var free func()
			inLine := func(n string) { // …for its turn
				s := g.r.state("apps/" + n)
				g.until(n+" to wait for its turn", func() bool {
					s.mu.Lock()
					defer s.mu.Unlock()
					return s.building && s.tog.wake != nil && (s.tog.at != nil) == (what == "start")
				})
			}
			if what == "compile" {
				free = fullTurns(g.r)
			} else {
				g.r.tog.starts = make(chan struct{}, 1)
				g.r.tog.starts <- struct{}{}
				free = func() { <-g.r.tog.starts }
			}
			run := g.change(true, "b") // nothing of it runs
			inLine("b")
			if n := g.started("b"); n != 0 {
				t.Errorf("b was started without a turn")
			}
			g.serves("g1", "b")
			run.ends(map[string]string{"b": "ok g1"})
			g.serves("g1", "c")

			run = g.change(false, "b") // its version serves, so a request doesn't wait
			inLine("b")
			g.serves("g1", "b")
			inLine("b")
			if n := g.started("b"); n != 1 {
				t.Errorf("b was started %d times before its turn", n)
			}
			if err := g.r.Restart(context.Background(), g.cs["b"], "main", nil); err != nil { // a deploy does
				t.Fatal(err)
			}
			g.serves("g3", "b")
			g.got("Together to return", run.done)

			run = g.change(false, "b")
			inLine("b")
			free()
			run.ends(map[string]string{"b": "ok g4"})
			settle(t, g.r, g.f)
		})
	}
	if !errors.Is(errStoppedWait, errRetryStart) || !errors.Is(errEndedWait, errExited) {
		t.Fatal("why a waiting version ended decides whether it starts again")
	}
}

// Who waited for a build has its answer once that is compiled, from the
// version before: nobody waits for it then, and it starts on a turn.
func TestTogetherWhoWasServedWaitsNoMore(t *testing.T) {
	g := newTogRig(t, "a", "b")
	g.up("a", "b")
	starts := make(chan struct{}, 1)
	g.r.tog.starts = starts
	grp := &group{members: map[*state]*groupMember{}}
	ms := g.enter(grp, []*state{g.r.state("apps/a"), g.r.state("apps/b")})
	reached, open := g.park("health a")
	a := make(chan BuildResult, 1)
	go func() { a <- g.build("a") }() // takes the build, and waits for it
	g.waits("build", "a")
	g.arrives("b")
	reached()
	if n := len(starts); n != 1 {
		t.Errorf("a starts with %d turns taken", n)
	}
	open()
	g.waits("health", "a")
	g.r.tog.done(ms[1], grp) // b, which nobody builds here, leaves
	if res := <-a; !res.OK || res.Gen != 2 {
		t.Errorf("a: %+v", res)
	}
	g.r.tog.done(ms[0], grp)
	settle(t, g.r, g.f)
}

// What has started may have moved its data already: it waits for no
// compile, whoever's. Others compile, and take every turn to.
func TestTogetherStartsBesideOthersCompiles(t *testing.T) {
	g := newTogRig(t, "a", "b")
	g.up("a", "b")
	reached, open := g.park("build b")
	g.r.tog.compiles = make(chan struct{}, 2)
	run := g.change(false, "a", "b")
	reached()
	g.waits("build", "a")
	g.r.tog.compiles <- struct{}{} // somebody else's
	open()
	g.r.tog.compiles <- struct{}{}
	run.ends(map[string]string{"a": "ok g2", "b": "ok g2"})
	settle(t, g.r, g.f)
}
