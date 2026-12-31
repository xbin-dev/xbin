package runner

// What of a group doesn't take part in it as it stands: a build from before
// the change, a start that needs the others' new versions, a tile that is
// being changed again, one that somebody wants now.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/registry"
)

// A build of a member that began before the change has nothing of it. It
// never counts as compiled or up: the others neither start nor take over for
// it, and its tile is built again in its place.
func TestTogetherABuildFromBeforeNeverArrives(t *testing.T) {
	eachWait(t, func(t *testing.T, kind string) {
		for _, whose := range []string{"somebody's", "the turn's before"} {
			t.Run(whose, func(t *testing.T) {
				g := newTogRig(t, "a", "b")
				g.up("a", "b")
				reached, open := g.park(kind + " b")
				var before *togRun
				if whose == "somebody's" {
					g.r.Changed(g.cs["b"])
				} else {
					before = g.change(false, "a", "b")
				}
				reached()
				again, build := g.park("build b")
				run := g.change(false, "a", "b")
				g.until("both to be marked", func() bool { return g.marked("b") }) // it is the last
				open()
				again()
				// b is compiled once more: a starts no version of this change, and
				// takes over with none
				g.until("a to wait for it", func() bool { s := g.r.state("apps/a"); return s.waitsAs("build") || s.waitsAs("health") })
				g.serves("g1", "a", "b")
				run.silent()
				build()
				g.got("Together to return", run.done)
				a, b := run.then["a"], run.then["b"]
				if a == "g1" || b == "g1" || g.ask("a") != a || g.ask("b") != b {
					t.Errorf("at the first answer a served %s and b %s, now %s and %s", a, b, g.ask("a"), g.ask("b"))
				}
				if before != nil {
					g.got("the change before", before.done)
				}
				settle(t, g.r, g.f)
			})
		}
	})
}

// marked: a change asked for n while a build of it runs.
func (g *togRig) marked(n string) bool {
	s := g.r.state("apps/" + n)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.building && s.dirty
}

// One that is saved while it is compiled or starts is old by the time it is
// done: the others wait for the next.
func TestTogetherSavedWhileItIsBuilt(t *testing.T) {
	eachWait(t, func(t *testing.T, kind string) {
		g := newTogRig(t, "a", "b")
		g.up("a", "b")
		reached, open := g.park(kind + " b")
		run := g.change(false, "a", "b")
		reached() // or the next gate would stop this version of b
		g.waits(kind, "a")
		reached() // (or this build would stop at the next gate)
		again, build := g.park("build b")
		g.r.Changed(g.cs["b"])
		open()
		again()
		if n := g.started("a"); n != map[string]int{"build": 0, "health": 1}[kind] {
			t.Errorf("a was started %d times", n)
		}
		g.waits(kind, "a")
		g.serves("g1", "a", "b")
		build()
		run.ends(map[string]string{"a": "ok g2", "b": map[string]string{"build": "ok g2", "health": "ok g3"}[kind]})
		settle(t, g.r, g.f)
	})
}

// A change counts for all its tiles in one moment: while it is being marked,
// tile by tile, what waited from before doesn't take over, which would leave
// each of its tiles to go live by itself.
func TestTogetherAChangeIsMarkedWhole(t *testing.T) {
	g := newTogRig(t, "a", "b")
	g.up("a", "b")
	_, open := g.park("health b")
	before := g.change(false, "a", "b")
	g.waits("health", "a")
	may, once := g.r.ShouldRun, false
	g.r.ShouldRun = func(tile string) bool { // asked for the first tile, when none is marked
		if !once {
			once = true
			open()
			g.until("b to be up", func() bool { s := g.r.state("apps/b"); return s.waitsAs("health") || g.ask("b") == "g2" })
		}
		return may(tile)
	}
	reached, build := g.park("build b")
	run := g.change(false, "a", "b")
	reached()
	g.until("a's next version to wait", func() bool { return g.builds("a") == 2 && g.r.state("apps/a").waitsAs("build") })
	g.serves("g1", "a", "b")
	build()
	run.ends(map[string]string{"a": "ok g3", "b": "ok g3"})
	g.got("the change before", before.done)
	settle(t, g.r, g.f)
}

// …also with two changes at once: until both are marked nothing goes on.
func TestTogetherTwoChangesAreMarkedWhole(t *testing.T) {
	g := newTogRig(t, "a", "b")
	g.up("a", "b")
	a, b := g.r.state("apps/a"), g.r.state("apps/b")
	one, two := &group{members: map[*state]*groupMember{}}, &group{members: map[*state]*groupMember{}}
	ms := g.r.tog.enter(one, []*state{a, b}, nil)
	g.r.tog.enter(two, []*state{b}, nil)
	g.r.tog.marked(one, false)
	g.arrives("a")
	b.mu.Lock()
	_, others, _ := g.r.arrive(b, compiled)
	b.mu.Unlock()
	if closed(others) {
		t.Error("they start while a change is being marked")
	}
	g.r.tog.marked(two, false)
	if !closed(others) {
		t.Error("they never start")
	}
	for _, m := range ms {
		g.r.tog.done(m, one)
		g.r.tog.done(m, two)
	}
}

// From the moment it is marked, not from when what waits of it hears that.
func TestTogetherAMarkedOneIsWaitedFor(t *testing.T) {
	eachWait(t, func(t *testing.T, kind string) {
		g := newTogRig(t, "a", "b")
		g.up("a", "b")
		_, open := g.park(kind + " b")
		run := g.change(false, "a", "b")
		g.waits(kind, "a")
		a := g.r.state("apps/a")
		a.mu.Lock()
		g.r.markLocked(a)
		open()
		g.until("b to arrive", func() bool {
			return g.stage("b") > map[string]stage{"build": building, "health": compiled}[kind] || !g.r.tog.has(g.r.state("apps/b"))
		})
		if at := g.stage("b"); at < compiled || g.started("b") > map[string]int{"build": 0, "health": 1}[kind] {
			t.Errorf("b goes on (stage %d) while a is marked", at)
		}
		a.mu.Unlock()
		run.ends(map[string]string{"a": map[string]string{"build": "ok g2", "health": "ok g3"}[kind], "b": "ok g2"})
		settle(t, g.r, g.f)
	})
}

// Where nothing serves such a tile somebody may be waiting for it: it goes
// on by itself, and the group waits for the build after it.
func TestTogetherABuildFromBeforeOfAnIdleOne(t *testing.T) {
	g := newTogRig(t, "a", "b")
	g.up("a")
	reached, open := g.park("build b")
	asked := make(chan string, 1)
	go func() { asked <- g.ask("b") }()
	reached()
	again, build := g.park("build b")
	run := g.change(true, "a", "b")
	g.until("b to be marked", func() bool { return g.marked("b") })
	g.waits("build", "a")
	open()
	again()
	g.serves("g1", "a", "b") // b's second build is compiled: its first serves
	if at := g.stage("b"); at != building || g.started("a") != 0 {
		t.Errorf("the group counts b's first version (stage %d), a was started %d times", at, g.started("a"))
	}
	run.silent()
	build()
	run.ends(map[string]string{"a": "ok g2", "b": "ok g2"})
	<-asked
	settle(t, g.r, g.f)
}

// needs makes b's new version start only where a's new one answers.
func (g *togRig) needs(t *testing.T, b, a, want string) (tries *atomic.Int32) {
	tries = new(atomic.Int32)
	healthy := g.r.engine.healthy
	g.r.engine.healthy = func(c *registry.Component, inst *instance) error {
		if short(c) == b && inst.gen > 1 {
			tries.Add(1)
			if got := g.ask(a); got != want {
				return errors.New("I need " + a + "'s new version, it answers " + got)
			}
		}
		return healthy(c, inst)
	}
	return tries
}

// Tiles that are right together go live together, also when the new version
// of one asks another's new one as it starts. Until then nobody hears of the
// start that failed: it is no failure of any code.
func TestTogetherAStartThatNeedsTheOthers(t *testing.T) {
	for _, now := range []bool{false, true} {
		g := newTogRig(t, "a", "b", "c")
		g.up("a", "b", "c")
		tries := g.needs(t, "b", "a", "g2")
		_, open := g.park("health c")
		run := g.change(now, "a", "b", "c")
		g.until("b's start to have failed", func() bool { return tries.Load() == 1 && g.waitsAgain("b") })
		g.waits("health", "a")
		g.serves("g1", "a", "b", "c")
		run.silent()
		if got := statusOf(g.r, "apps/b"); got != "starting g2" {
			t.Errorf("b's status meanwhile: %s", got)
		}
		open()
		run.ends(map[string]string{"a": "ok g2", "b": "ok g3", "c": "ok g2"})
		g.serves("g3", "b")
		for _, e := range g.tp.take() {
			if strings.HasPrefix(e, "build-error") || strings.HasPrefix(e, "backend-retry") {
				t.Errorf("somebody was told: %s", e)
			}
		}
		settle(t, g.r, g.f)
		if left := g.timers.live(); len(left) != 0 {
			t.Errorf("%d timers left", len(left))
		}
	}
}

func (g *togRig) stage(n string) stage {
	g.r.tog.mu.Lock()
	defer g.r.tog.mu.Unlock()
	if m := g.r.tog.of[g.r.state("apps/"+n)]; m != nil {
		return m.at
	}
	return -1
}

func (g *togRig) waitsAgain(n string) bool {
	s := g.r.state("apps/" + n)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tog.failed != nil && s.tog.wake != nil
}

// Once more and no more; then it is told, and its retries begin as after any
// failed start.
func TestTogetherAStartThatFailsTwice(t *testing.T) {
	g := newTogRig(t, "a", "b")
	g.up("a", "b")
	g.f.failNext("health", "apps/b", "main", 3)
	run := g.change(false, "a", "b")
	run.ends(map[string]string{"a": "ok g2", "b": "start g1"})
	if n := g.started("b"); n != 2 {
		t.Errorf("b was started %d times", n)
	}
	told := 0
	for _, e := range g.tp.take() {
		if strings.HasPrefix(e, "build-error apps/b") {
			told++
		}
	}
	if told != 1 {
		t.Errorf("its failure was told %d times", told)
	}
	g.serves("g1", "b")
	settle(t, g.r, g.f)
}

// What comes after the group is no part of its change.
func TestTogetherALaterStartIsItsOwn(t *testing.T) {
	g := newTogRig(t, "a", "b")
	g.up("a", "b")
	g.change(false, "a", "b").ends(map[string]string{"a": "ok g2", "b": "ok g2"})
	settle(t, g.r, g.f)
	g.f.takeLog()
	g.f.failNext("health", "apps/b", "main", 1)
	g.r.Changed(g.cs["b"])
	g.until("its failure to be told", func() bool {
		return slices.ContainsFunc(g.tp.take(), func(e string) bool { return strings.HasPrefix(e, "build-error apps/b") })
	})
	if n := g.started("b"); n != 1 {
		t.Errorf("after a save of its own b was started %d times", n)
	}
	settle(t, g.r, g.f)
}

// Many may be started once more in the same moment: a few at once, as in the
// group.
func TestTogetherAgainAFewAtOnce(t *testing.T) {
	names := []string{"a", "b", "c", "d", "e", "f"}
	g := newTogRig(t, names...)
	g.up(names...)
	for _, n := range names[1:] {
		g.f.failNext("health", "apps/"+n, "main", 1)
	}
	g.r.tog.starts = make(chan struct{}, 1)
	var under, most atomic.Int32
	healthy := g.r.engine.healthy
	g.r.engine.healthy = func(c *registry.Component, inst *instance) error {
		if inst.gen == 3 {
			most.Store(max(most.Load(), under.Add(1)))
			defer under.Add(-1)
			time.Sleep(time.Millisecond)
		}
		return healthy(c, inst)
	}
	run := g.change(false, names...)
	g.got("Together to return", run.done)
	for _, n := range names[1:] {
		if res := run.res[n]; !res.OK || res.Gen != 3 {
			t.Errorf("%s: %+v", n, res)
		}
	}
	if most.Load() != 1 {
		t.Errorf("%d were started at once", most.Load())
	}
	settle(t, g.r, g.f)
}

// Where none of the others took over there is nobody new to ask.
func TestTogetherNobodyNewToAsk(t *testing.T) {
	for name, fails := range map[string]map[string]string{
		"by itself":               {},
		"the other one fails too": {"a": "health"},
		"the other isn't built":   {"a": "build"},
	} {
		t.Run(name, func(t *testing.T) {
			g := newTogRig(t, "a", "b")
			g.up("a", "b")
			tiles, want := []string{"b"}, map[string]string{"b": "start g1"}
			for n, kind := range fails {
				g.f.failNext(kind, "apps/"+n, "main", 9)
				tiles, want[n] = append(tiles, n), map[string]string{"health": "start g1", "build": "build g1"}[kind]
			}
			g.f.failNext("health", "apps/b", "main", 9)
			g.change(false, tiles...).ends(want)
			if n := g.started("b"); n != 1 {
				t.Errorf("b was started %d times", n)
			}
		})
	}
}

// A tile that nothing serves may be asked by another's start, which can't
// wait for the group: it is told why there is no answer. And it is started
// once more when any failed start would be, however long the group takes.
func TestTogetherAStartAgainOfAnIdleOne(t *testing.T) {
	for _, now := range []bool{false, true} { // at a turn's end it is built beside the group
		for _, first := range []string{"the group", "ten seconds", "ten seconds in vain"} {
			g := newTogRig(t, "a", "b", "c")
			g.up("a", "c")
			_, open := g.park("health c")
			fails := 1
			if first == "ten seconds in vain" {
				fails = 2
			}
			g.f.failNext("health", "apps/b", "main", fails)
			run := g.change(now, "a", "b", "c")
			g.until("b's start to have failed", func() bool { return g.waitsAgain("b") })
			g.waits("health", "a")
			if got := g.ask("b"); !strings.HasPrefix(got, "error: ") {
				t.Fatalf("a request to b is answered by %s", got)
			}
			if first != "the group" {
				i := slices.IndexFunc(g.timers.live(), func(x *fakeTimer) bool { return x.d == startRetryDelays[0] })
				g.timers.fire(g.f, g.timers.live()[i])
				if fails == 2 { // then it has failed, whatever the group does
					g.until("its failure to be told", func() bool {
						return slices.ContainsFunc(g.tp.take(), func(e string) bool { return strings.HasPrefix(e, "build-error apps/b") })
					})
				} else {
					g.until("b to serve", func() bool { return g.ask("b") == "g2" })
				}
				g.serves("g1", "a", "c")
			}
			open()
			if fails == 2 {
				run.ends(map[string]string{"a": "ok g2", "b": "start g0", "c": "ok g2"})
				continue
			}
			run.ends(map[string]string{"a": "ok g2", "b": "ok g2", "c": "ok g2"})
			settle(t, g.r, g.f)
			if left := g.timers.live(); len(left) != 0 {
				t.Errorf("%s: %d timers left", first, len(left))
			}
		}
	}
}

// What comes while it waits to be started once more has its way.
func TestTogetherWhileAStartWaitsAgain(t *testing.T) {
	for name, do := range map[string]struct {
		it   func(g *togRig)
		want string // how it went for b
	}{
		"it is saved again": {func(g *togRig) {
			reached, build := g.park("build b")
			g.r.Changed(g.cs["b"])
			reached()
			g.until("the others to wait for it", func() bool { return g.stage("b") == building })
			build()
			g.until("its next version to wait, up", func() bool { return g.r.state("apps/b").waitsAs("health") })
			g.serves("g1", "b")
		}, "ok g3"},
		"a restart": {func(g *togRig) {
			if err := g.r.Restart(context.Background(), g.cs["b"], "main", nil); err != nil {
				g.t.Fatal(err)
			}
			g.serves("g3", "b")
		}, "either"}, // the restart's answer is the restart's
		"a build now": {func(g *togRig) {
			if res := g.r.BuildNow(context.Background(), g.cs["b"], "main"); !res.OK || res.Gen != 3 {
				g.t.Fatalf("%+v", res)
			}
			g.serves("g3", "b")
		}, "ok g3"},
		"a build now in vain": {func(g *togRig) {
			g.f.failNext("health", "apps/b", "main", 1)
			if res := g.r.BuildNow(context.Background(), g.cs["b"], "main"); res.OK || res.Phase != PhaseStart {
				g.t.Fatalf("%+v", res)
			}
		}, "start g1"},
		"its old version ends": {func(g *togRig) {
			old := g.f.cur["apps/b"]
			g.f.mu.Lock()
			g.f.gens[old].closed = true
			close(old.waitCh)
			g.f.mu.Unlock()
			g.until("b to be served", func() bool { return g.ask("b") == "g3" })
		}, "ok g3"},
		"a stop": {func(g *togRig) {
			g.f.seal("apps/b", true)
			g.r.Stop("apps/b")
			g.until("its build to end", func() bool { return g.r.state("apps/b").down() })
		}, ""},
		"xbind's end": {func(g *togRig) { g.r.StopAll() }, ""},
	} {
		t.Run(name, func(t *testing.T) {
			g := newTogRig(t, "a", "b", "c")
			g.up("a", "b", "c")
			_, open := g.park("health c")
			g.f.failNext("health", "apps/b", "main", 1)
			run := g.change(false, "a", "b", "c")
			g.until("b's start to have failed", func() bool { return g.waitsAgain("b") })
			g.waits("health", "a")
			do.it(g)
			open()
			if do.want == "either" {
				g.got("Together to return", run.done)
				g.serves("g3", "b")
				settle(t, g.r, g.f)
				return
			}
			if do.want != "" {
				run.ends(map[string]string{"a": "ok g2", "b": do.want, "c": "ok g2"})
				settle(t, g.r, g.f)
				return
			}
			g.got("Together to return", run.done)
			if n := g.runs("b"); n != 0 || g.started("b") != 1 || g.builds("b") != 1 || !run.res["b"].Stopped {
				t.Errorf("%d versions of b run, it was started %d times: %+v", n, g.started("b"), run.res["b"])
			}
		})
	}
}

// A build now of one tile is that tile's alone: it waits for no other, and
// no other for it.
func TestTogetherABuildNowOfOneLeaves(t *testing.T) {
	eachWait(t, func(t *testing.T, kind string) {
		g := newTogRig(t, "a", "b", "c")
		g.up("a", "b", "c")
		_, open := g.park(kind + " c")
		run := g.change(false, "a", "b", "c")
		g.waits(kind, "a", "b")
		res := g.r.BuildNow(context.Background(), g.cs["a"], "main")
		if want := map[string]int{"build": 2, "health": 3}[kind]; !res.OK || res.Gen != want {
			t.Fatalf("built now: %+v, want g%d", res, want)
		}
		g.serves("g1", "b", "c") // they go on waiting for each other
		g.waits(kind, "b")
		run.silent()
		open()
		run.ends(map[string]string{"a": "ok g" + map[string]string{"build": "2", "health": "3"}[kind], "b": "ok g2", "c": "ok g2"})
		settle(t, g.r, g.f)
	})
	t.Run("the one they wait for", func(t *testing.T) {
		g := newTogRig(t, "a", "b")
		g.up("a", "b")
		reached, open := g.park("build b")
		run := g.change(false, "a", "b")
		reached()
		g.waits("build", "a")
		now := make(chan BuildResult, 1)
		go func() { now <- g.r.BuildNow(context.Background(), g.cs["b"], "main") }()
		g.until("a to take over", func() bool { return g.ask("a") == "g2" })
		open()
		if res := <-now; !res.OK {
			t.Errorf("%+v", res)
		}
		g.got("Together to return", run.done)
		settle(t, g.r, g.f)
	})
}

// More tiles than compile at once: by the time one has its turn it may be
// held and saved again. Then nothing of it is built, its change goes back to
// who holds it, and the others go on without it.
func TestTogetherGivenBack(t *testing.T) {
	g := newTogRig(t, "a", "b", "c", "idle")
	g.up("a", "b", "c")
	free := fullTurns(g.r)
	lateFree := oneLater(g.r)
	var asked atomic.Int32
	back := func(gives bool) func() bool { return func() bool { asked.Add(1); return gives } }
	run := g.run(false,
		Change{C: g.cs["a"], Dep: "main", Rebuild: true, Back: back(false)},
		Change{C: g.cs["b"], Dep: "main", Rebuild: true, Back: back(true)},
		Change{C: g.cs["c"], Dep: "main", Rebuild: true},
		Change{C: g.cs["idle"], Dep: "main", Rebuild: true, Back: back(true)})
	g.until("all to wait for a turn", func() bool {
		return g.r.PrimaryState("apps/a") == "building" && g.r.PrimaryState("apps/b") == "building" && g.r.PrimaryState("apps/c") == "building"
	})
	if asked.Load() != 0 {
		t.Error("asked before its turn")
	}
	g.f.takeLog()
	free()
	lateFree()
	run.ends(map[string]string{"a": "ok g2", "b": " g1", "c": "ok g2", "idle": " g0"})
	for _, n := range []string{"b", "idle"} {
		if res := run.res[n]; !res.Held || res.OK || res.Error != "" || g.builds(n) != 0 {
			t.Errorf("%s was built %d times: %+v", n, g.builds(n), res)
		}
	}
	if asked.Load() != 3 {
		t.Errorf("asked %d times", asked.Load())
	}
	for _, e := range g.tp.take() {
		if strings.HasSuffix(e, "apps/b") || strings.HasSuffix(e, "apps/idle") {
			t.Errorf("told of what wasn't built: %s", e)
		}
	}
	// as it was: b serves on without a build, and the idle one starts when asked
	g.serves("g1", "b", "idle")
	if got := statusOf(g.r, "apps/b"); got != "healthy g1" || g.builds("b") != 0 {
		t.Errorf("b afterwards: %s, built %d times", got, g.builds("b"))
	}
	settle(t, g.r, g.f)
}

// Whoever waits for its build gets it, and so does another session whose
// change of the same tile isn't given back.
func TestTogetherNotGivenBack(t *testing.T) {
	for _, why := range []string{"a request", "another's change"} {
		g := newTogRig(t, "a", "b")
		g.up("a")
		if why == "another's change" {
			g.up("b")
		}
		free := fullTurns(g.r)
		ch := []Change{{C: g.cs["a"], Dep: "main", Rebuild: true}, {C: g.cs["b"], Dep: "main", Rebuild: true, Back: func() bool { return true }}}
		run := g.run(why == "a request", ch...)
		g.until("b to be taken", func() bool { return g.r.PrimaryState("apps/b") == "building" })
		if why == "a request" {
			g.serves("g1", "b")
			free()
			run.ends(map[string]string{"a": "ok g2", "b": "ok g1"})
		} else {
			other := g.change(false, "b")
			g.until("the other's change to be known", func() bool { return g.backs("b") == 2 })
			free()
			g.got("Together to return", run.done)
			g.got("the other to return", other.done)
			if res := other.res["b"]; !res.OK || res.Held || g.builds("b") == 0 {
				t.Errorf("the other's: %+v, b was built %d times", res, g.builds("b"))
			}
		}
		settle(t, g.r, g.f)
	}
}

func (g *togRig) backs(n string) int {
	g.r.tog.mu.Lock()
	defer g.r.tog.mu.Unlock()
	if m := g.r.tog.of[g.r.state("apps/"+n)]; m != nil {
		return len(m.backs)
	}
	return 0
}

// One that is built again for another reason while the next turn writes its
// tile goes back as well, and whoever was told of a build is told of its end.
func TestTogetherGivenBackLater(t *testing.T) {
	g := newTogRig(t, "a", "b")
	g.up("a", "b")
	_, open := g.park("build b")
	var held atomic.Bool
	run := g.run(false, Change{C: g.cs["a"], Dep: "main", Rebuild: true, Back: held.Load}, Change{C: g.cs["b"], Dep: "main", Rebuild: true})
	g.waits("build", "a")
	held.Store(true)
	g.r.ChangedTile(g.cs["a"]) // a grant
	g.until("a's build to end", func() bool { return g.r.PrimaryState("apps/a") == "healthy" })
	open()
	run.ends(map[string]string{"a": " g1", "b": "ok g2"})
	settle(t, g.r, g.f)
	var of []string
	for _, e := range g.tp.take() {
		if strings.HasSuffix(e, "apps/a") {
			of = append(of, strings.Fields(e)[0])
		}
	}
	if want := []string{"build-start", "build-ok"}; !slices.Equal(of, want) {
		t.Errorf("told of a: %q, want %q", of, want)
	}
	if n := g.started("a"); n != 0 {
		t.Errorf("a was started %d times", n)
	}
}

// What a compiler has read is right whatever is written since. A Python or
// Node tile is read as it starts, which is once all others are compiled: by
// then it is asked again.
func TestTogetherGivenBackAtItsStart(t *testing.T) {
	g := newTogRig(t, "go", "py", "slow")
	g.cs["py"].Manifest.Runtime = "python"
	saved(t, g.r, g.cs["py"])
	g.up("go", "py", "slow")
	_, open := g.park("build slow")
	var held atomic.Bool
	run := g.run(false, Change{C: g.cs["go"], Dep: "main", Rebuild: true, Back: held.Load}, Change{C: g.cs["py"], Dep: "main", Rebuild: true, Back: held.Load}, Change{C: g.cs["slow"], Dep: "main", Rebuild: true})
	g.waits("build", "go", "py")
	held.Store(true)
	open()
	run.ends(map[string]string{"go": "ok g2", "py": " g1", "slow": "ok g2"})
	if n := g.started("py"); n != 0 || !run.res["py"].Held {
		t.Errorf("py was started %d times: %+v", n, run.res["py"])
	}
	g.serves("g1", "py")
	settle(t, g.r, g.f)
	if got := g.told("py"); !slices.Equal(got, []string{"build-start", "build-ok"}) {
		t.Errorf("told of py: %q", got)
	}
}

// told is the types of the events about tile n since they were last taken.
func (g *togRig) told(n string) (out []string) {
	for _, e := range g.tp.take() {
		if f := strings.Fields(strings.ReplaceAll(e, ":", " ")); f[1] == "apps/"+n {
			out = append(out, f[0])
		}
	}
	return out
}

// Nor is it started once more, or built for that, while the next turn writes
// it; what failed was half of nothing, and nobody is told.
func TestTogetherGivenBackBeforeTheStartOnceMore(t *testing.T) {
	for _, idle := range []bool{false, true} { // at a turn's end that one is no member
		g := newTogRig(t, "a", "b", "c")
		g.up("a", "c")
		gen := "g0"
		if !idle {
			g.up("b")
			gen = "g1"
		}
		_, open := g.park("health c")
		g.f.failNext("health", "apps/b", "main", 1)
		var held atomic.Bool
		run := g.run(false, Change{C: g.cs["a"], Dep: "main", Rebuild: true}, Change{C: g.cs["b"], Dep: "main", Rebuild: true, Back: held.Load}, Change{C: g.cs["c"], Dep: "main", Rebuild: true})
		g.until("b's start to have failed", func() bool { return g.waitsAgain("b") })
		held.Store(true)
		open()
		run.ends(map[string]string{"a": "ok g2", "b": " " + gen, "c": "ok g2"})
		if n, m := g.builds("b"), g.started("b"); n != 1 || m != 1 || !run.res["b"].Held {
			t.Errorf("b was built %d times and started %d times: %+v", n, m, run.res["b"])
		}
		if got := g.told("b"); !slices.Equal(got, []string{"build-start", "build-ok"}) {
			t.Errorf("told of b: %q", got)
		}
		settle(t, g.r, g.f)
		// a build later is its own again
		g.serves(map[bool]string{true: "g2", false: "g1"}[idle], "b")
		g.r.ChangedTile(g.cs["b"])
		g.until("b's own build", func() bool { return g.ask("b") == "g3" })
		settle(t, g.r, g.f)
	}
}

// A failure from before is what the tile has again once its change went back.
func TestTogetherGivenBackAfterAFailure(t *testing.T) {
	g := newTogRig(t, "a", "b")
	g.up("a", "b")
	g.f.failNext("build", "apps/b", "main", 1)
	g.r.Changed(g.cs["b"])
	g.until("b to have failed", func() bool { return g.r.DeploymentStatus("apps/b", "main").Error != "" })
	settle(t, g.r, g.f)
	run := g.run(false,
		Change{C: g.cs["a"], Dep: "main", Rebuild: true},
		Change{C: g.cs["b"], Dep: "main", Rebuild: true, Back: func() bool { return true }})
	g.got("Together to return", run.done)
	if d := g.r.DeploymentStatus("apps/b", "main"); d.Error == "" || d.State != "healthy" {
		t.Errorf("b afterwards: %+v", d)
	}
	g.serves("g1", "b")
	settle(t, g.r, g.f)
}
