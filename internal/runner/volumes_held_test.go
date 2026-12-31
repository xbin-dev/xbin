package runner

// A version that can't have its volumes now (ErrHeld): nothing of that is its
// code's fault, so nobody has to save the tile to have it back, and who serves
// goes on (volumes.go, retry.go). Each retry's timer is the test's.

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/registry"
)

const heldWord = "component apps/x is held: it uses the encrypted resource res:apps/x/db, and gocryptfs said no"

// cant has every volume refused until the answer is called.
func (g *volRig) cant() (can func()) {
	var no atomic.Bool
	no.Store(true)
	g.vs.mu.Lock()
	defer g.vs.mu.Unlock()
	g.vs.refuse = func(string) error {
		if no.Load() {
			return errors.New("gocryptfs said no")
		}
		return nil
	}
	return func() { no.Store(false) }
}

// Nothing serves: whoever asks is told why, each time after another try. The
// tile isn't failed, its window says neither that it is built nor that it
// failed, nothing is compiled, and it works with the first request after the
// cause is gone.
func TestATileWhoseVolumeCantBeHad(t *testing.T) {
	g := newVolRig(t, goMan, "db")
	timers := &fakeTimers{}
	g.r.engine.after = timers.after
	can := g.cant()
	for range 3 {
		if got := g.ensure(); got != "error: "+heldWord {
			t.Errorf("a request is answered %s", got)
		}
	}
	if got := statusOf(g.r, "apps/x"); got != "idle g0" {
		t.Errorf("the status: %s", got)
	}
	g.r.Changed(g.c) // a save: somebody wanted it, so it is tried again, and nothing is built
	g.settle()
	res := g.r.BuildNow(t.Context(), g.c, "main")
	if res.OK || !res.Stopped || res.Error != heldWord || res.Phase != PhaseStart || res.Log != nil {
		t.Errorf("a build now: %+v", res)
	}
	g.settle()
	g.expectTape(nil)
	want := slices.Repeat([]string{"apps/x, waiting 10s: refused"}, 5)
	g.expectLog(want, false)
	if live := timers.live(); len(live) != 0 {
		t.Errorf("%d tries are set though nobody asks for the tile", len(live))
	}
	can()
	if got := g.ensure(); got != "g1" {
		t.Errorf("once it can be had a request is answered %s", got)
	}
	g.expectTape([]string{bs, bo})
	g.end()
}

// The same where it is found out later: after a build, or by a restart. Who
// heard that a build began hears of its end, and not of a failure. What was
// built is as good as before, and the next start takes it.
func TestAVolumeThatGoesMeanwhile(t *testing.T) {
	t.Run("while it is built", func(t *testing.T) {
		g := newVolRig(t, goMan, "db")
		build := g.r.engine.build
		can := func() {}
		g.r.engine.build = func(c *registry.Component) (string, error) {
			can = g.cant()
			g.r.engine.build = build
			return build(c)
		}
		gocache, _ := goCaches(g.r.Root, "apps/x")
		built := lastBuildFile(gocache) // what is written down of the last build
		if err := errors.Join(os.MkdirAll(filepath.Dir(built), 0o755), os.WriteFile(built, nil, 0o644)); err != nil {
			t.Fatal(err)
		}
		if got := g.ensure(); got != "error: "+heldWord {
			t.Errorf("answered %s", got)
		}
		g.settle()
		g.expectTape([]string{bs, bo})
		if _, err := os.Stat(built); err != nil {
			t.Errorf("its next start builds it once more: %v", err)
		}
		if got := statusOf(g.r, "apps/x"); got != "idle g0" {
			t.Errorf("the status: %s", got)
		}
		can()
		if got := g.ensure(); got != "g1" {
			t.Errorf("the next request is answered %s", got)
		}
		g.end()
	})
	t.Run("a restart", func(t *testing.T) {
		g := newVolRig(t, goMan, "db")
		can := g.cant()
		if err := g.r.Restart(t.Context(), g.c, "main", nil); err == nil || err.Error() != heldWord {
			t.Errorf("the restart: %v", err)
		}
		g.settle()
		g.expectTape([]string{bs, bo})
		if got := statusOf(g.r, "apps/x"); got != "idle g0" {
			t.Errorf("the status: %s", got)
		}
		can()
		if got := g.ensure(); got != "g1" {
			t.Errorf("the next request is answered %s", got)
		}
		g.end()
	})
}

// Something serves: it goes on, every request is its own, and the reason
// stands beside it. Nobody would try again, so xbind does: after 10 s, a
// minute, five, and then every five minutes, asking each time whether the
// volumes can be had before anything is built or said.
func TestTheOldVersionServesMeanwhile(t *testing.T) {
	g := newVolRig(t, goMan, "db")
	timers := &fakeTimers{}
	g.r.engine.after = timers.after
	g.up()
	can := g.cant()
	g.save(goMan, "db", "files")
	g.settle()
	g.expectLog([]string{bld, refused}, false)
	g.expectTape([]string{bs, "build-error apps/x: " + heldWord, "backend-retry apps/x"})
	row := func() (*StartRetry, string) {
		e := g.r.Status()["apps/x"].(map[string]any)
		rt, _ := e["retry"].(*StartRetry)
		return rt, statusOf(g.r, "apps/x")
	}
	const serves = "healthy g1 · " + heldWord
	for i, d := range []time.Duration{10 * time.Second, time.Minute, 5 * time.Minute, 5 * time.Minute, 5 * time.Minute} {
		rt, status := row()
		if status != serves || rt == nil || rt.Attempt != min(i+1, 3) || rt.Of != 3 || rt.InSec != int64(d.Seconds()) {
			t.Fatalf("before try %d: %s, %+v", i+1, status, rt)
		}
		if got := g.ensure(); got != "g1" {
			t.Fatalf("before try %d a request is answered %s", i+1, got)
		}
		if i == 4 {
			break
		}
		g.takeAll()
		fire(t, g.f, timers, d)
		g.settle()
		g.expectLog([]string{refused}, false)
		g.expectTape([]string{"backend-retry apps/x"})
	}
	if got := g.r.DeploymentStatus("apps/x", "main"); got.State != "healthy" || got.Error != heldWord {
		t.Errorf("the deployment's status: %+v", got)
	}
	can()
	g.takeAll()
	fire(t, g.f, timers, 5*time.Minute)
	g.settle()
	g.expectLog([]string{asks, bld, asks, st(2), sp(1)}, false)
	g.expectTape([]string{bs, bo})
	if _, status := row(); status != "healthy g2" || len(timers.live()) != 0 {
		t.Errorf("at last: %s, %d tries set", status, len(timers.live()))
	}
	g.end()
}

// What ends the waiting: a stop, a save (whose own build tries), and the end of
// what served meanwhile, after which the next request tries.
func TestWaitingForAVolumeEnds(t *testing.T) {
	for name, tc := range map[string]struct {
		do    func(g *volRig, timers *fakeTimers)
		tries int    // set afterwards
		row   string // the status
	}{
		"a stop": {func(g *volRig, _ *fakeTimers) { g.r.StopAsked("apps/x", "main") }, 0, "idle g1"},
		"a save": {func(g *volRig, _ *fakeTimers) { g.r.Changed(g.c) }, 1, "healthy g1 · " + heldWord},
		"what serves ends": {func(g *volRig, timers *fakeTimers) {
			g.f.crash("apps/x", "main")
			g.settle()
			fire(g.t, g.f, timers, 10*time.Second)
		}, 0, "idle g1"},
	} {
		t.Run(name, func(t *testing.T) {
			g := newVolRig(t, goMan, "db")
			timers := &fakeTimers{}
			g.r.engine.after = timers.after
			g.up()
			can := g.cant()
			g.r.Changed(g.c)
			g.settle()
			if len(timers.live()) != 1 {
				t.Fatal("no try is set")
			}
			tc.do(g, timers)
			g.settle()
			if got := statusOf(g.r, "apps/x"); got != tc.row || len(timers.live()) != tc.tries {
				t.Errorf("%s, %d tries set; want %s, %d", got, len(timers.live()), tc.row, tc.tries)
			}
			can()
			if got := g.ensure(); !strings.HasPrefix(got, "g") {
				t.Errorf("a request is answered %s", got)
			}
			g.end()
		})
	}
	t.Run("a stop, and then a save", func(t *testing.T) { // which starts nothing that was stopped, as ever
		g := newVolRig(t, goMan, "db")
		g.up()
		can := g.cant()
		g.r.Changed(g.c)
		g.settle()
		g.r.Stop("apps/x")
		can()
		g.takeAll()
		g.r.Changed(g.c)
		g.settle()
		g.expectLog(nil, false)
		g.end()
	})
	t.Run("what served ended, and it can be had", func(t *testing.T) {
		g := newVolRig(t, goMan, "db")
		timers := &fakeTimers{}
		g.r.engine.after = timers.after
		g.up()
		can := g.cant()
		g.r.Changed(g.c)
		g.settle()
		g.f.crash("apps/x", "main")
		g.settle()
		can()
		g.takeAll()
		fire(t, g.f, timers, 10*time.Second)
		g.settle()
		g.expectLog([]string{asksOwn}, false) // asked, and left for the next request
		g.end()
	})
}

// A backend that is to stay up has no requests: xbind tries again by itself,
// also while its tile may not run for a moment (a data operation), and until
// then the tile is idle, not failed, and says why.
func TestOneThatStaysUpWaitsForItsVolumes(t *testing.T) {
	g := newVolRig(t, registry.Manifest{Runtime: "go", AlwaysOn: true}, "db")
	timers := &fakeTimers{}
	g.r.engine.after = timers.after
	can := g.cant()
	tried := func(n int) {
		t.Helper()
		waitFor(t, "a try to be set", func() bool { return len(timers.live()) == n })
		g.settle()
		if got := statusOf(g.r, "apps/x"); got != "idle g0 · "+heldWord { // it says why it is down, and when it is tried
			t.Errorf("the status: %s", got)
		}
		if rt, _ := g.r.Status()["apps/x"].(map[string]any)["retry"].(*StartRetry); rt == nil || rt.InSec == 0 {
			t.Errorf("its row says of no retry: %+v", rt)
		}
	}
	g.r.WakeAlwaysOn() // the boot's, the unseal's
	tried(1)
	if got := g.ensure(); got != "error: "+heldWord { // somebody asks all the same: that is no second series
		t.Errorf("a request is answered %s", got)
	}
	tried(1)
	fire(t, g.f, timers, 10*time.Second)
	tried(1)
	g.f.seal("apps/x", true)
	fire(t, g.f, timers, time.Minute)
	tried(1)
	g.f.seal("apps/x", false)
	g.expectTape(nil)
	can()
	fire(t, g.f, timers, 5*time.Minute)
	waitFor(t, "it to serve", func() bool { return g.served() == "healthy g1 work-tree" })
	g.settle()
	if n := len(timers.live()); n != 0 {
		t.Errorf("%d tries are still set", n)
	}
	g.end()
}

// A change ends the tries there were (markLocked, a deploy), and somebody has to
// go on with them: nobody asks for a backend that is to stay up, nor for the
// newest version while an older one serves. (An always-on tile that waited was
// forgotten after a grant or a deploy, until somebody saved something.)
func TestWaitingGoesOnAfterAChange(t *testing.T) {
	stays := registry.Manifest{Runtime: "go", AlwaysOn: true}
	for name, tc := range map[string]struct {
		man  registry.Manifest
		up   bool // an older version serves
		new  bool // …and nothing newer waits yet
		do   func(g *volRig, can func()) error
		can  bool // …after which the volumes can be had
		fail bool
		row  string // the status then
		runs string // what serves once they can be had
	}{
		"one that stays up, a grant":                              {stays, false, false, func(g *volRig, can func()) error { g.r.ChangedTile(g.c); return nil }, false, false, "idle g0 · " + heldWord, "healthy g1 work-tree"},
		"one that stays up, a deploy":                             {stays, false, false, func(g *volRig, can func()) error { can(); return g.deployPinned("c1") }, true, false, "healthy g1", "healthy g1 c1"},
		"one that stays up, a deploy that can't have them either": {stays, false, false, func(g *volRig, _ func()) error { return g.deployPinned("c1") }, false, true, "idle g0 · " + heldWord, "healthy g1 work-tree"},
		"one that stays up, a restart":                            {stays, false, false, func(g *volRig, _ func()) error { return g.r.Restart(g.t.Context(), g.c, "main", nil) }, false, true, "idle g0 · " + heldWord, "healthy g1 work-tree"},
		"an older version serves, a restart":                      {goMan, true, false, func(g *volRig, _ func()) error { return g.r.Restart(g.t.Context(), g.c, "main", nil) }, false, true, "healthy g1 · " + heldWord, "healthy g2 work-tree"},
		"an older version serves, a restart finds it out":         {stays, true, true, func(g *volRig, _ func()) error { return g.r.Restart(g.t.Context(), g.c, "main", nil) }, false, true, "healthy g1 · " + heldWord, "healthy g2 work-tree"},
		"an older version serves, a deploy of what it runs":       {goMan, true, false, func(g *volRig, _ func()) error { return g.deploy(Code{WorkTree: true}, nil) }, false, false, "healthy g1 · " + heldWord, "healthy g2 work-tree"},
	} {
		t.Run(name, func(t *testing.T) {
			g := newVolRig(t, tc.man, "db")
			timers := &fakeTimers{}
			g.r.engine.after = timers.after
			if tc.up {
				g.up()
			}
			can := g.cant()
			if tc.up && !tc.new {
				g.r.Changed(g.c)
			} else {
				g.r.WakeAlwaysOn() // (it runs: nothing)
			}
			if !tc.new {
				waitFor(t, "a try to be set", func() bool { return len(timers.live()) == 1 })
			}
			g.settle()
			if err := tc.do(g, can); (err != nil) != tc.fail {
				t.Errorf("answered %v", err)
			}
			g.settle()
			if got := statusOf(g.r, "apps/x"); got != tc.row {
				t.Errorf("the status: %s, want %s", got, tc.row)
			}
			if want := 1 - map[bool]int{true: 1}[tc.can]; len(timers.live()) != want {
				t.Fatalf("%d tries are set, want %d", len(timers.live()), want)
			}
			can()
			if !tc.can {
				fire(t, g.f, timers, 10*time.Second)
				g.settle()
			}
			if got := g.served(); got != tc.runs {
				t.Errorf("at last served by %s, want %s", got, tc.runs)
			}
			g.end()
		})
	}
}

// A person's instance: their request says why and is no 502 of the tile's
// (ErrHeld, boot's partitionRunnerOf), the next one tries, and a version of
// theirs that serves goes on until the next one can have its volumes. What
// they wait for is no line of the tile's log, and a stop ends it.
func TestAPersonsVolumeThatCantBeHad(t *testing.T) {
	w := newPartWorld(t, userOnly, registry.Manifest{})
	timers := &fakeTimers{}
	w.r.engine.after = timers.after
	vs := giveVolumes(t, w.r)
	vs.sandboxes(w.r.engine, &w.f.ends)
	canon, own := vs.view("apps~x", "db"), vs.view(".partitions/apps~x/main/"+fakePkey("user:ana")+"/fs", "db")
	w.r.PartitionEnv = func(*registry.Component, string, string) []string {
		return []string{"XBIN_RES_DB=" + canon + "/db.sqlite"}
	}
	vs.behind = func(*registry.Component, string) map[string]ResBind { return map[string]ResBind{canon: {Src: own}} }
	g := &volRig{vs: vs}
	log := filepath.Join(w.r.Root, filepath.FromSlash(deploymentLog("apps/x", "main")))
	if err := errors.Join(os.MkdirAll(filepath.Dir(log), 0o755), os.WriteFile(log, nil, 0o644)); err != nil {
		t.Fatal(err)
	}
	tries := func() []*fakeTimer { // (beside those of the reaper's own)
		return slices.DeleteFunc(timers.live(), func(t *fakeTimer) bool { return !slices.Contains(startRetryDelays[:], t.d) })
	}

	can := g.cant()
	_, err := w.r.EnsurePartition(t.Context(), w.c, "main", "user:ana", StartInteractive)
	if !errors.Is(err, ErrHeld) || err.Error() != heldWord {
		t.Errorf("her first request: %v", err)
	}
	can()
	if got := w.ensure("user:ana"); got != "g1" {
		t.Fatalf("her next request is answered %s", got)
	}
	w.settleParts()
	can = g.cant()
	w.r.Changed(w.c)
	waitFor(t, "a try to be set", func() bool { return len(tries()) == 1 })
	if got := w.ensure("user:ana"); got != "g1" {
		t.Errorf("a request meanwhile is answered %s", got)
	}
	timers.fire(w.f, tries()[0])
	w.settleParts()
	if next := tries(); len(next) != 1 || next[0].d != startRetryDelays[1] {
		t.Fatalf("after the first try: %+v", next)
	}
	can()
	timers.fire(w.f, tries()[0])
	w.settleParts()
	if got := w.ensure("user:ana"); got != "g2" {
		t.Errorf("once it can be had a request is answered %s", got)
	}
	g.cant()
	w.r.Changed(w.c)
	waitFor(t, "a try to be set", func() bool { return len(tries()) == 1 })
	w.settleParts()
	w.r.StopPartition("apps/x", "main", "user:ana")
	if left := tries(); len(left) > 0 {
		t.Errorf("%d tries are set for one who was stopped", len(left))
	}
	if b, err := os.ReadFile(log); err != nil || len(b) > 0 {
		t.Errorf("the tile's log says %q (%v)", b, err)
	}
	vs.nobody()
}

// A restart of everybody's instances can come to a person whom a stop has
// taken out since: their data may be gone by then, and a mount would make a
// volume for it anew.
func TestAForgottenPersonHasNoVolumes(t *testing.T) {
	w := newPartWorld(t, userOnly, goMan)
	vs := giveVolumes(t, w.r)
	w.r.PartitionEnv = func(*registry.Component, string, string) []string {
		return []string{"XBIN_RES_DB=" + vs.view("workspace", "db") + "/db.sqlite"}
	}
	if got := w.ensure("user:ana"); got != "g1" {
		t.Fatal(got)
	}
	s := w.state("user:ana")
	w.r.StopPartition("apps/x", "main", "user:ana")
	vs.told = func(what string) { t.Errorf("asked for her volumes: %s", what) }
	if _, err := w.r.ensureState(t.Context(), w.c, s); !errors.Is(err, ErrPartitionRefused) {
		t.Errorf("her restart: %v", err)
	}
	vs.nobody()
}

// A gocryptfs can die under a version that runs (the kernel ends one for want of
// memory): from then on all it reads and writes in its files is an error, though
// it answers. The reaper's round finds that, and the next version has them
// mounted anew; a person's, too. Where that can't be, what serves goes on, and
// it is tried as ever, not once more from here.
func TestABackendWhoseGocryptfsDied(t *testing.T) {
	g := newVolRig(t, goMan, "db")
	timers := &fakeTimers{}
	g.r.engine.after = timers.after
	g.vs.mortal = true
	g.up()
	g.r.reapOnce()
	g.settle()
	g.expectLog(nil, false) // nothing is wrong with it
	g.vs.k.Die(g.dir("db"))
	can := g.cant()
	g.r.reapOnce()
	g.settle()
	g.r.reapOnce()
	g.settle()
	g.expectLog([]string{bld, refused}, false)
	if got := statusOf(g.r, "apps/x"); got != "healthy g1 · "+heldWord {
		t.Errorf("the status: %s", got)
	}
	can()
	fire(t, g.f, timers, 10*time.Second)
	g.settle()
	if s := g.r.state("apps/x"); g.served() != "healthy g2 work-tree" || s.cur.hold.Err() != nil {
		t.Errorf("served by %s, whose volumes are gone: %v", g.served(), s.cur.hold.Err())
	}
	g.takeAll()
	g.vs.k.Die(g.dir("db"))
	g.f.failNext("health", "apps/x", "main", 1)
	for range 3 { // the next one doesn't start, and that is no try for each round
		g.r.reapOnce()
		g.settle()
	}
	g.expectLog([]string{bld, asks, st(3), sp(3)}, false)
	g.r.Changed(g.c)
	g.settle()
	g.vs.k.Die(g.dir("db"))
	g.f.seal("apps/x", true)
	g.r.reapOnce() // it may not run: who sees to that stops it
	g.settle()
	g.f.seal("apps/x", false)
	g.takeAll()
	g.r.reapOnce()
	g.settle()
	g.expectLog([]string{bld, asks, st(5), sp(4)}, false)
	g.end()

	w := newPartWorld(t, userOnly, goMan)
	vs := giveVolumes(t, w.r)
	vs.sandboxes(w.r.engine, &w.f.ends)
	vs.mortal = true
	w.r.PartitionEnv = func(*registry.Component, string, string) []string {
		return []string{"XBIN_RES_DB=" + vs.view("workspace", "db") + "/db.sqlite"}
	}
	w.ensure("user:ana")
	vs.k.Die(vs.view("workspace", "db"))
	w.r.reapOnce()
	waitFor(t, "her next version", func() bool { return w.ensure("user:ana") == "g2" })
	w.settleParts()
	w.r.StopPartition("apps/x", "main", "user:ana")
	vs.nobody()
}

// One of a group that can't have its volumes at first keeps nobody waiting and
// is started once more when the others have taken over, as one that fails for
// another's old version is; nobody hears of the first try.
func TestAVolumeInAGroup(t *testing.T) {
	g := newTogRig(t, "a", "b")
	vs := giveVolumes(t, g.r)
	vs.sandboxes(g.r.engine, &g.f.ends)
	g.r.EnvForComponent = func(c *registry.Component) []string { return []string{"XBIN_RES_DB=" + vs.view("workspace", short(c))} }
	g.up("a", "b")
	var refused atomic.Int32
	vs.mu.Lock()
	vs.refuse = func(dir string) error {
		if strings.HasSuffix(dir, "/b") && refused.Add(1) == 1 {
			return errors.New("not yet")
		}
		return nil
	}
	vs.mu.Unlock()
	g.tp.take()
	run := g.change(true, "a", "b")
	run.wait(2)
	run.ends(map[string]string{"a": "ok g2", "b": "ok g2"})
	for _, e := range g.tp.take() {
		if strings.HasPrefix(e, "build-error") {
			t.Errorf("told of %s", e)
		}
	}
	settle(t, g.r, g.f)
	g.r.StopAll()
	vs.nobody()
}
