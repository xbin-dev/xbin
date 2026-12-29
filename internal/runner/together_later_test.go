package runner

// What a turn's end does with a changed tile of which nothing runs
// (Together with now false, later): it is built and started beside the
// others, takes nothing from anybody, and is told of like them.

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/tilehist"
)

// oneLater leaves r one turn for what is built later, and takes it: nothing
// is until the answer is called.
func oneLater(r *Runner) (free func()) {
	r.tog.late = make(chan struct{}, 1)
	r.tog.late <- struct{}{}
	return func() { <-r.tog.late }
}

func (g *togRig) builds(n string) (built int) {
	g.f.mu.Lock()
	defer g.f.mu.Unlock()
	for _, l := range g.f.log {
		if strings.HasPrefix(l, "build apps/"+n+" ") {
			built++
		}
	}
	return built
}

func TestLaterStartsWhatDoesntRun(t *testing.T) {
	g := newTogRig(t, "a", "b", "c")
	g.up("a", "b")
	reached, open := g.park("build c")
	run := g.change(false, "a", "b", "c")
	reached()
	run.wait(2) // a and b take over without it, and are told of
	g.serves("g2", "a", "b")
	run.mu.Lock()
	if _, ok := run.res["c"]; ok {
		t.Error("told of c while it builds")
	}
	run.mu.Unlock()
	open()
	run.ends(map[string]string{"a": "ok g2", "b": "ok g2", "c": "ok g1"})
	if got := statusOf(g.r, "apps/c"); got != "healthy g1" {
		t.Errorf("c, which nobody asked for: %s", got)
	}
	settle(t, g.r, g.f)
}

func TestLaterFails(t *testing.T) {
	for kind, want := range map[string]string{"build": "build g0", "health": "start g0"} {
		g := newTogRig(t, "a", "c")
		g.up("a")
		g.f.failNext(kind, "apps/c", "main", 1)
		run := g.change(false, "a", "c")
		run.ends(map[string]string{"a": "ok g2", "c": want})
		if run.res["c"].Error == "" || run.res["c"].Stopped {
			t.Errorf("%s: %+v", kind, run.res["c"])
		}
		if got := g.ask("c"); !strings.HasPrefix(got, "error: ") {
			t.Errorf("%s: a request to it is answered by %s", kind, got)
		}
	}
}

// Until its turn comes such a tile is idle as ever: a request builds it at
// once, and the turn that comes then builds nothing again.
func TestLaterARequestComesFirst(t *testing.T) {
	g := newTogRig(t, "a", "b")
	free := oneLater(g.r)
	ctx, done := waitCtx{context.Background(), make(chan struct{}, 8)}, make(chan struct{})
	res := map[string]BuildResult{}
	go func() {
		defer close(done)
		cs := []Change{{C: g.cs["a"], Dep: "main", Rebuild: true}, {C: g.cs["b"], Dep: "main", Rebuild: true}}
		g.r.Together(ctx, cs, false, func(i int, b BuildResult) { res[short(cs[i].C)] = b })
	}()
	for range 2 { // both wait for their turn
		g.got("a tile to wait for its turn", ctx.waits)
	}
	g.serves("g1", "b")
	free()
	g.got("Together to return", done)
	if a, b := res["a"], res["b"]; !a.OK || a.Gen != 1 || !b.OK || b.Gen != 1 || g.builds("b") != 1 {
		t.Errorf("answered %+v, %+v; b was built %d times", a, b, g.builds("b"))
	}
	settle(t, g.r, g.f)
}

// A tile that may not run isn't started, also when that changes while it
// waits for its turn, and that is no failure.
func TestLaterMayNotRun(t *testing.T) {
	g := newTogRig(t, "a", "b")
	free := oneLater(g.r)
	g.f.seal("apps/a", true)
	run := g.change(false, "a", "b")
	run.wait(1)
	g.f.seal("apps/b", true)
	free()
	run.ends(map[string]string{"a": "ok g0", "b": "ok g0"})
	if log := g.f.takeLog(); len(log) != 0 {
		t.Errorf("what may not run was started: %q", log)
	}
}

// Whatever a session changed, only a few of the tiles nobody uses are built
// and started at once.
func TestLaterAFewAtOnce(t *testing.T) {
	var names []string
	for i := range 50 {
		names = append(names, fmt.Sprintf("t%d", i))
	}
	g := newTogRig(t, names...)
	g.r.tog.late = make(chan struct{}, 3)
	now, most := 0, 0
	healthy := g.r.engine.healthy
	g.r.engine.healthy = func(c *registry.Component, inst *instance) error { // still its turn: it starts
		g.mu.Lock()
		now++
		most = max(most, now)
		g.mu.Unlock()
		time.Sleep(time.Millisecond)
		g.mu.Lock()
		now--
		g.mu.Unlock()
		return healthy(c, inst)
	}
	run := g.change(false, names...)
	g.got("all 50", run.done)
	for n, res := range run.res {
		if !res.OK || res.Gen != 1 {
			t.Errorf("%s: %+v", n, res)
		}
	}
	if len(run.res) != 50 || most > 3 {
		t.Errorf("%d answers, %d at once", len(run.res), most)
	}
	settle(t, g.r, g.f)
}

// One nobody comes to stops again after the time any idle backend has, not
// sooner; that holds for a build now too.
func TestLaterStopsWhenIdle(t *testing.T) {
	for _, now := range []bool{false, true} {
		g := newTogRig(t, "a", "b")
		run := g.change(now, "a", "b")
		run.ends(map[string]string{"a": "ok g1", "b": "ok g1"})
		g.r.reapOnce()
		if got := statusOf(g.r, "apps/a"); got != "healthy g1" {
			t.Errorf("now %v: right after its start: %s", now, got)
		}
		g.f.advance(idleReap + time.Minute)
		g.r.reapOnce()
		if got := statusOf(g.r, "apps/a"); got != "idle g1" {
			t.Errorf("now %v: idle for long: %s", now, got)
		}
		settle(t, g.r, g.f)
	}
}

// Its history says a change of its code started it, and nobody's request.
func TestLaterCause(t *testing.T) {
	g := newTogRig(t, "a")
	h := tilehist.New("", histClock{g.f})
	g.r.SetHistory(h)
	g.change(false, "a").ends(map[string]string{"a": "ok g1"})
	m := h.View("apps/a", 1).Marks
	if len(m) != 1 || m[0].Kind != tilehist.KindStart || m[0].Cause != tilehist.CauseReload || m[0].By != "" {
		t.Errorf("marks %+v", m)
	}
}

// A partitioned tile's global instance is started; people's own instances
// are not, and one that runs follows onto the same build. Without a global
// instance there is nothing to start.
func TestLaterPartitioned(t *testing.T) {
	for _, spec := range []registry.PartitionSpec{userGlobal, userOnly} {
		w := newPartWorld(t, spec, registry.Manifest{})
		if got := w.ensure("user:ana"); got != "g1" {
			t.Fatal(got)
		}
		w.settleParts()
		w.f.takeLog()
		var res BuildResult
		w.r.Together(context.Background(), []Change{{C: w.c, Dep: "main", Rebuild: true}}, false, func(_ int, b BuildResult) { res = b })
		w.settleParts()
		if got := w.ensure("user:ana"); got != "g2" {
			t.Errorf("%+v: ana is served by %s", spec, got)
		}
		log := w.f.takeLog()
		builds := 0
		for _, l := range log {
			if strings.HasPrefix(l, "build ") {
				builds++
			}
		}
		started := slices.Contains(log, "start apps/x main g1")
		if !res.OK || started != spec.Global || builds != 1 || w.running("user:bob") {
			t.Errorf("%+v: answered %+v, log %q", spec, res, log)
		}
	}
}

// Where live reload follows another deployment than the primary, that one is
// started, also when it never ran, while half of the places those share are
// free: one somebody opens finds a place. The primary, which nothing was
// saved for, stays as it is.
func TestLaterAnotherDeployment(t *testing.T) {
	var tiles []string
	for i := range MaxNonPrimaryRunning {
		tiles = append(tiles, fmt.Sprintf("apps/t%02d", i))
	}
	f, _ := newDepFake(t, tiles...)
	var cs []Change
	for _, tile := range tiles {
		f.set(tile, "dev", "worktree")
		cs = append(cs, Change{C: f.comps[tile], Dep: "dev", Rebuild: true})
	}
	res, told := f.together(false, cs...)
	f.got("the answers", told)
	up := 0
	for _, tile := range tiles {
		if r := res[tile]; !r.OK || r.Deployment != "dev" {
			t.Errorf("%s: %+v", tile, r)
		}
		if f.r.DeploymentStatus(tile, "dev").State == "healthy" {
			up++
		}
		if st := f.r.DeploymentStatus(tile, "main"); st.State != "idle" || st.Gen != 0 {
			t.Errorf("%s's main: %+v", tile, st)
		}
	}
	if up != MaxNonPrimaryRunning/2 {
		t.Errorf("%d started, want %d", up, MaxNonPrimaryRunning/2)
	}
	for _, tile := range tiles { // whoever opens one of the others finds a place
		if got := f.ensure(tile, "dev"); got != "g1" {
			t.Errorf("%s+dev answers %s", tile, got)
		}
	}
}
