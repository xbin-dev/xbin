package runner

import (
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/cgroup"
	"github.com/xbin-dev/xbin/internal/registry"
)

// tightRig is a rig whose versions hold a hundred each, with so much free.
func tightRig(t *testing.T, free int64, tiles ...string) *togRig {
	g := newTogRig(t, tiles...)
	g.r.room.held = func(*instance) int64 { return 100 }
	g.r.MemFree = func() (int64, bool) { return free, true }
	return g
}

// extra counts how many versions run beside one of each tile, now and at its
// most, from the engine's starts and stops.
type extra struct {
	mu        sync.Mutex
	now, most int
}

func (x *extra) watch(g *togRig) {
	e := g.r.engine
	start, stop := e.start, e.stop
	add := func(n int) {
		x.mu.Lock()
		defer x.mu.Unlock()
		x.now += n
		x.most = max(x.most, x.now)
	}
	e.start = func(c *registry.Component, bin string, gen int) (*instance, error) {
		add(1)
		return start(c, bin, gen)
	}
	e.stop = func(inst *instance, d time.Duration) {
		stop(inst, d)
		add(-1)
	}
}

func (x *extra) atMost() int {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.most
}

// Where all of a group doesn't fit twice, its tiles take over one after the
// other: compiled together, never more than one of them twice, each told of
// when it is up. Where it fits, all at once.
func TestTogetherWithoutRoom(t *testing.T) {
	names := []string{"a", "b", "c", "d"}
	for _, fits := range []bool{true, false} {
		free := int64(399)
		if fits {
			free = 400
		}
		g := tightRig(t, free, names...)
		g.up(names...)
		var x extra
		x.watch(g)
		built, compile := g.park("build d")
		reached, open := g.park("health c")
		run := g.change(false, names...)
		built()
		g.waits("build", "a", "b", "c")
		for _, n := range names {
			if g.started(n) != 0 {
				t.Fatalf("fits %v: %s starts before all are compiled", fits, n)
			}
		}
		compile()
		reached()
		if fits {
			g.waits("health", "a", "b", "d")
			run.silent()
			g.serves("g1", names...)
		} else { // c has the turn: who had it before has taken over, and is told of
			g.serves("g1", "c")
			for _, n := range []string{"a", "b", "d"} {
				if g.started(n) > 0 {
					g.serves("g2", n)
					run.wait(1)
				}
			}
		}
		open()
		run.ends(map[string]string{"a": "ok g2", "b": "ok g2", "c": "ok g2", "d": "ok g2"})
		settle(t, g.r, g.f)
		if want := map[bool]int{true: 4, false: 1}[fits]; x.atMost() != want {
			t.Errorf("fits %v: %d ran twice at once, want %d", fits, x.atMost(), want)
		}
	}
}

// The next one starts when the version before it has ended, not when that was
// told to: until then it holds its memory.
func TestTogetherWithoutRoomWaitsForTheOldOne(t *testing.T) {
	g := tightRig(t, 0, "a", "b")
	g.up("a", "b")
	stops, ends, stop := make(chan string, 4), make(chan struct{}), g.r.engine.stop
	g.r.engine.stop = func(inst *instance, d time.Duration) {
		stops <- inst.sock
		<-ends
		stop(inst, d)
	}
	run := g.change(false, "a", "b")
	<-stops
	time.Sleep(20 * time.Millisecond)
	if n := g.started("a") + g.started("b"); n != 1 {
		t.Errorf("%d were started while the first one's old version ends", n)
	}
	close(ends)
	run.ends(map[string]string{"a": "ok g2", "b": "ok g2"})
	settle(t, g.r, g.f)
}

// Whatever becomes of the one that has the turn, it gives it back.
func TestTogetherWithoutRoomTheTurnGoesOn(t *testing.T) {
	names := []string{"a", "b", "c"}
	for name, do := range map[string]func(g *togRig, first string){
		"it doesn't start":  func(g *togRig, first string) { g.f.failNext("health", "apps/"+first, "main", 2) },
		"it is saved again": func(g *togRig, first string) { g.r.Changed(g.cs[first]) },
		"it is built now":   func(g *togRig, first string) { go g.r.BuildNow(t.Context(), g.cs[first], "main") },
		"it is stopped": func(g *togRig, first string) {
			g.f.seal("apps/"+first, true)
			g.r.Stop("apps/" + first)
		},
		"its old version ends": func(g *togRig, first string) {
			g.f.mu.Lock()
			defer g.f.mu.Unlock()
			for inst, x := range g.f.gens {
				if x.tile == "apps/"+first && x.gen == 1 {
					x.closed = true
					close(inst.waitCh)
				}
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			g := tightRig(t, 0, names...)
			g.up(names...)
			gates, at := map[string]func(){}, make(chan string, 3)
			for _, n := range names {
				reached, open := g.park("health " + n)
				gates[n] = open
				go func() { reached(); at <- n }()
			}
			run := g.change(false, names...)
			first := <-at
			do(g, first)
			for _, n := range names {
				gates[n]()
			}
			g.got("Together to return", run.done)
			for _, n := range names {
				if res := run.res[n]; n != first && (!res.OK || res.Gen != 2) {
					t.Errorf("%s after %s: %+v", n, first, res)
				}
			}
			_ = g.ask(first)
			settle(t, g.r, g.f)
			g.until("the turn to be free", func() bool { return len(g.r.tog.loneTurn()) == 0 })
		})
	}
}

// ...also when it is stopped before it is up: nobody else knows of its turn
// then, and those after it would wait for good, in every group on the machine.
func TestTogetherWithoutRoomTheTurnOfAStoppedOne(t *testing.T) {
	names := []string{"a", "b", "c"}
	for _, when := range []string{"as it may start", "as it is spawned", "as it comes up"} {
		t.Run(when, func(t *testing.T) {
			g := tightRig(t, 0, names...)
			g.up(names...)
			first := ""
			stop := func(at, n string) {
				if at == when && first == "" && len(g.r.tog.loneTurn()) > 0 {
					first = n
					g.f.seal("apps/"+n, true)
					g.r.Stop("apps/" + n)
				}
			}
			start, healthy, may := g.r.engine.start, g.r.engine.healthy, g.r.ShouldRun
			g.r.ShouldRun = func(comp string) bool {
				stop("as it may start", strings.TrimPrefix(comp, "apps/"))
				return may(comp)
			}
			g.r.engine.start = func(c *registry.Component, bin string, gen int) (*instance, error) {
				defer stop("as it is spawned", short(c))
				return start(c, bin, gen)
			}
			g.r.engine.healthy = func(c *registry.Component, inst *instance) error {
				stop("as it comes up", short(c))
				if !alive(inst) {
					return errExited // as waitHealthy says it
				}
				return healthy(c, inst)
			}
			run := g.change(false, names...)
			g.got("Together to return", run.done)
			for _, n := range names {
				if res := run.res[n]; n != first && (!res.OK || res.Gen != 2) {
					t.Errorf("%s after %s: %+v", n, first, res)
				}
			}
			settle(t, g.r, g.f)
			g.until("the turn to be free", func() bool { return len(g.r.tog.loneTurn()) == 0 })
		})
	}
}

// What is up of a group and waits goes on when a change joins it that there
// is no room for.
func TestTogetherWithoutRoomForAnother(t *testing.T) {
	g := tightRig(t, 250, "a", "b", "c", "d")
	g.up("a", "b", "c", "d")
	_, open := g.park("health b")
	one := g.change(false, "a", "b")
	g.waits("health", "a")
	reached, build := g.park("build d")
	two := g.change(false, "b", "c", "d")
	reached()
	g.until("a to take over", func() bool { return g.ask("a") == "g2" })
	build()
	open()
	g.got("the first to return", one.done)
	g.got("the second to return", two.done)
	settle(t, g.r, g.f)
}

// …and stays without room when one joins it that there would be room for.
func TestTogetherWithoutRoomJoined(t *testing.T) {
	g := tightRig(t, 0, "a", "b", "c")
	g.up("a", "b", "c")
	var x extra
	x.watch(g)
	reached, build := g.park("build a")
	one := g.change(false, "a", "b")
	reached()
	g.waits("build", "b")
	g.r.MemFree = func() (int64, bool) { return 1000, true }
	again, compile := g.park("build c")
	two := g.change(false, "b", "c")
	again()
	build()
	compile()
	g.got("the first to return", one.done)
	g.got("the second to return", two.done)
	settle(t, g.r, g.f)
	if n := x.atMost(); n != 1 {
		t.Errorf("%d ran twice at once", n)
	}
}

// One that nothing ran of replaces nobody, and lets the next start.
func TestTogetherWithoutRoomIdleOnes(t *testing.T) {
	g := tightRig(t, 0, "a", "b", "c", "d")
	g.up("a", "b")
	g.change(true, "a", "b", "c", "d").ends(map[string]string{"a": "ok g2", "b": "ok g2", "c": "ok g1", "d": "ok g1"})
	settle(t, g.r, g.f)
}

// Those that have taken over there count, though each leaves as it is done:
// one that failed has somebody new to ask.
func TestTogetherWithoutRoomTookOver(t *testing.T) {
	g := newTogRig(t, "a", "b")
	g.up("a", "b")
	grp := &group{members: map[*state]*groupMember{}}
	a, b := g.r.state("apps/a"), g.r.state("apps/b")
	ms := g.r.tog.enter(grp, []*state{a, b}, nil)
	g.r.tog.marked(grp, true)
	arrive := func(s *state, at stage) *groupMember {
		s.mu.Lock()
		defer s.mu.Unlock()
		m, _, _ := g.r.arrive(s, at)
		return m
	}
	if !g.r.tog.passes(arrive(a, up)) {
		t.Error("a waits for the others")
	}
	g.r.tog.done(ms[0], grp)
	arrive(b, out)
	if !g.r.tog.isOver(grp) || !g.r.tog.tookOver(grp) {
		t.Errorf("over %v, taken over by one %v", g.r.tog.isOver(grp), g.r.tog.tookOver(grp))
	}
	g.r.tog.done(ms[1], grp)
}

// A start that fails there is tried once more as well, in its turn.
func TestTogetherWithoutRoomAStartAgain(t *testing.T) {
	g := tightRig(t, 0, "a", "b", "c")
	g.up("a", "b", "c")
	var x extra
	x.watch(g)
	for _, n := range []string{"b", "c"} {
		g.f.failNext("health", "apps/"+n, "main", 1)
	}
	run := g.change(false, "a", "b", "c")
	run.ends(map[string]string{"a": "ok g2", "b": "ok g3", "c": "ok g3"})
	settle(t, g.r, g.f)
	if n := x.atMost(); n != 1 {
		t.Errorf("%d ran twice at once", n)
	}
	if e := g.tp.take(); slices.ContainsFunc(e, func(s string) bool { return strings.HasPrefix(s, "build-error") }) {
		t.Errorf("told of a failure: %q", e)
	}
}

// What a group would hold twice is what its versions that run hold now. One
// alone, and what can't be read, say nothing against going together.
func TestTightRoom(t *testing.T) {
	g := newTogRig(t, "a", "b", "idle")
	g.up("a", "b")
	of := func(ns ...string) (cs []Change, ss []*state) {
		for _, n := range ns {
			cs, ss = append(cs, Change{C: g.cs[n], Dep: "main"}), append(ss, g.r.state("apps/"+n))
		}
		return cs, ss
	}
	cs, ss := of("a", "b", "idle")
	g.r.room.held = func(*instance) int64 { return 100 }
	if g.r.tight(cs, ss) {
		t.Error("tight where nobody says what is free")
	}
	free, ok := int64(199), true
	g.r.MemFree = func() (int64, bool) { return free, ok }
	if !g.r.tight(cs, append(ss[:2:2], nil)) {
		t.Error("199 are enough for twice 100")
	}
	if free = 200; g.r.tight(cs, ss) {
		t.Error("200 aren't enough for twice 100")
	}
	if free, ok = 0, false; g.r.tight(cs, ss) {
		t.Error("tight where what is free can't be read")
	}
	ok = true
	if cs, ss := of("a", "idle"); g.r.tight(cs, ss) {
		t.Error("one alone waits for room")
	}
	// with cgroups, what its leaf holds
	cg := newFakeCgroup(tileCaps)
	g.r.cgOps = cg
	defer func() { g.r.cgOps = nil }()
	for n, held := range map[string]int64{"a": 50, "b": 60} {
		g.r.state("apps/" + n).cur.leaf = n
		cg.usage[n] = cgroup.Usage{MemCurrent: held}
	}
	if free = 109; !g.r.tight(cs, ss) {
		t.Error("109 are enough for 50 and 60")
	}
	if free = 110; g.r.tight(cs, ss) {
		t.Error("110 aren't enough for 50 and 60")
	}
	// A guest that has files ends before its next version starts (makeWay). It
	// is asked what its tile declares: the volumes aren't had yet.
	guest := *cs[0].C
	guest.Manifest.VM = &registry.VMOpt{On: true}
	g.r.Isolate, cs[0].C, free = true, &guest, 0
	if !g.r.tight(cs, ss) {
		t.Error("a guest without files doesn't run twice")
	}
	g.r.EnvForComponent = func(*registry.Component) []string {
		return []string{"XBIN_RES_DB=" + filepath.Join(g.r.Root, ".xbin", "resenc", "apps~a", "db", "db.sqlite")}
	}
	if g.r.tight(cs, ss) {
		t.Error("a guest with files runs twice")
	}
}
