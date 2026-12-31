package runner

// A version of a backend has its volumes for as long as it runs (volumes.go):
// what a start does in which order, and that every way it can end lets them
// go. The engine is fake, the volumes are had for real over a map
// (volumes_fake_test.go), and each version's sandbox binds them once it is up:
// a view that goes from under one fails the test.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/sbx"
)

var vmMan = registry.Manifest{Runtime: "go", VM: &registry.VMOpt{On: true}}

// volRig is a tile whose versions have files.
type volRig struct {
	*deployRig
	vs *tileVolumes

	mu    sync.Mutex
	files []string // the resources that its env names
}

func newVolRig(t *testing.T, man registry.Manifest, files ...string) *volRig {
	t.Helper()
	g := &volRig{deployRig: newDeployRig(t, man), files: files}
	g.vs = giveVolumes(t, g.r)
	g.vs.sandboxes(g.r.engine, &g.f.ends)
	g.vs.told = func(what string) {
		g.f.mu.Lock()
		defer g.f.mu.Unlock()
		g.f.log = append(g.f.log, what)
	}
	g.r.EnvForComponent = func(*registry.Component) (env []string) {
		g.mu.Lock()
		defer g.mu.Unlock()
		for _, name := range g.files {
			v := g.dir(name)
			if name == "db" {
				v = filepath.Join(v, "db.sqlite")
			}
			env = append(env, "XBIN_RES_"+strings.ToUpper(name)+"="+v)
		}
		return env
	}
	guests(g.r, g.f)
	return g
}

// guests has f's generations of a tile whose manifest says so run as VMs: they
// book what startDeployment books of one, and give it back at their end.
func guests(r *Runner, f *fakeEngine) {
	start, ends := r.engine.start, f.ends
	r.engine.start = func(c *registry.Component, bin string, gen int) (*instance, error) {
		inst, err := start(c, bin, gen)
		if err == nil && r.wantsVM(c) {
			r.vms.mu.Lock()
			if r.vms.res == nil {
				r.vms.res = map[string]vmRes{}
			}
			r.vms.res[inst.sock] = vmRes{release: func() {}, leafMiB: 512}
			r.vms.mu.Unlock()
		}
		return inst, err
	}
	f.ends = func(inst *instance) {
		r.vmRelease(inst.sock)
		ends(inst)
	}
}

// dir is the folder of the tile's resource name (it has no scope of its own).
func (g *volRig) dir(name string) string { return g.vs.view("workspace", name) }

// save is a save that gives the tile man and files.
func (g *volRig) save(man registry.Manifest, files ...string) {
	g.t.Helper()
	c := *g.c
	c.Manifest = man
	g.c = &c
	g.mu.Lock()
	g.files = files
	g.mu.Unlock()
	saved(g.t, g.r, g.c)
	g.r.Changed(g.c)
}

// up has g1 serve, and forgets what was logged.
func (g *volRig) up() {
	g.t.Helper()
	if got := g.ensure(); got != "g1" {
		g.t.Fatalf("the first request is answered %s", got)
	}
	g.settle()
	g.takeAll()
}

// settle waits, beside the rest, until each rebuild that a save asked for has
// ended: the next try of one that failed is set by then, and told of.
func (g *volRig) settle() {
	g.t.Helper()
	g.deployRig.settle()
	waitFor(g.t, "the rebuilds to end", func() bool { busy, _ := g.r.Activity(); return !busy })
	g.deployRig.settle()
}

// heldBy is who has the tile's volumes now.
func (g *volRig) heldBy() (who []string) {
	for _, by := range g.vs.m.Holders() {
		who = append(who, by...)
	}
	slices.Sort(who)
	return slices.Compact(who)
}

// end stops everything, after which nobody may have a volume.
func (g *volRig) end() {
	g.t.Helper()
	g.settle()
	g.r.Stop(g.c.Path)
	g.vs.nobody()
}

const (
	asks    = "apps/x, waiting 0s: held" // before the old version is touched
	asksOwn = "apps/x, waiting 10s: held"
	refused = "apps/x, waiting 0s: refused"
)

// Which of the two versions goes first. Two guests on one file each have a
// cache of their own, and a guest doesn't agree with an ordinary process
// either; everybody else swaps as ever. Whatever it is, the new version has its
// volumes before the old one is touched, those a save has just added too: a
// volume that isn't mounted yet once said "no files", and two guests ran on the
// first one's database.
func TestWhichVersionGoesFirst(t *testing.T) {
	beside, first := []string{asks, st(2), sp(1)}, []string{asks, sp(1), st(2)}
	for name, tc := range map[string]struct {
		was, is           registry.Manifest
		wasFiles, isFiles []string
		want              []string
	}{
		"two ordinary ones":                {goMan, goMan, []string{"db"}, []string{"db"}, beside},
		"two guests":                       {vmMan, vmMan, []string{"db"}, []string{"db"}, first},
		"a guest gets a second volume":     {vmMan, vmMan, []string{"db"}, []string{"db", "files"}, first},
		"a guest gets its first":           {vmMan, vmMan, nil, []string{"db"}, first},
		"a guest becomes an ordinary one":  {vmMan, goMan, []string{"db"}, []string{"db"}, first},
		"an ordinary one becomes a guest":  {goMan, vmMan, []string{"db"}, []string{"db"}, first},
		"two guests without files":         {vmMan, vmMan, nil, nil, beside},
		"an ordinary one gets its first":   {goMan, goMan, nil, []string{"files"}, beside},
		"an ordinary one loses its volume": {goMan, goMan, []string{"db"}, nil, beside},
	} {
		for how, swap := range map[string]func(g *volRig) (built string){
			"a save": func(g *volRig) string { g.save(tc.is, tc.isFiles...); return bld },
			"a deploy": func(g *volRig) string {
				g.mans["c1"] = tc.is
				g.mu.Lock()
				g.files = tc.isFiles
				g.mu.Unlock()
				if err := g.deployPinned("c1"); err != nil {
					g.t.Error(err)
				}
				return c1b
			},
		} {
			t.Run(name+", "+how, func(t *testing.T) {
				g := newVolRig(t, tc.was, tc.wasFiles...)
				g.up()
				built := swap(g)
				g.settle()
				g.expectLog(append([]string{built}, tc.want...), false)
				g.end()
			})
		}
	}
}

// A version that serves nobody any more still has the files: one that a save
// replaced a moment ago and that still answers, one that is stopped for being
// idle while its next request comes. No guest starts beside it.
func TestAGuestStartsBesideNobody(t *testing.T) {
	t.Run("a replaced one that still answers", func(t *testing.T) {
		g := newVolRig(t, goMan, "db")
		ft := lingers(g.r)
		if got := g.ensure(); got != "g1" {
			t.Fatal(got)
		}
		g.save(goMan, "db")
		oneLinger(t, ft) // g2 serves, g1 isn't told to end yet
		g.takeAll()
		g.save(vmMan, "db")
		waitFor(t, "the guest to serve", func() bool { return g.served() == "healthy g3 work-tree" })
		log := g.f.takeLog()
		if i := slices.Index(log, st(3)); i < 0 || !slices.Contains(log[:i], sp(1)) || !slices.Contains(log[:i], sp(2)) {
			t.Errorf("the guest started beside another version: %q", log)
		}
		g.end()
	})
	for name, begins := range map[string]func(g *volRig){
		"an idle one that is being stopped": func(g *volRig) { g.f.advance(idleReap + time.Minute); g.r.reapOnce() },
		"one whose stop hasn't returned":    func(g *volRig) { go g.r.StopAsked("apps/x", "main") },
	} {
		t.Run(name, func(t *testing.T) {
			g := newVolRig(t, vmMan, "db")
			g.up()
			// g1 ends once the next version has its volumes, and could start
			ends, asked := make(chan struct{}), 0
			first, stop, told := g.r.state("apps/x").cur, g.r.engine.stop, g.vs.told
			g.r.engine.stop = func(inst *instance, d time.Duration) {
				if inst == first {
					<-ends
				}
				stop(inst, d)
			}
			g.vs.told = func(what string) {
				told(what)
				if asked++; asked == 2 { // (asked before it is built, too: nothing serves)
					close(ends)
				}
			}
			begins(g)
			waitFor(t, "the stop to begin", func() bool { return g.r.state("apps/x").idle() })
			if got := g.ensure(); got != "g2" {
				t.Fatalf("the next request is answered %s", got)
			}
			g.expectLog([]string{asks, bld, asks, sp(1), st(2)}, false)
			g.end()
		})
	}
}

// A setup script can take minutes, and whoever wants a volume of the tile
// meanwhile would wait for it: it runs before the volumes are had.
func TestTheSetupScriptRunsFirst(t *testing.T) {
	g := newVolRig(t, goMan, "db")
	g.r.Rootfs = t.TempDir()
	g.up()
	man := goMan
	man.Setup = "apt-get install -y ffmpeg"
	c := *g.c
	c.Manifest = man
	layer := g.r.envLayerDirIn(&c, g.r.envLayers(c.Path))
	if layer == "" {
		t.Fatal("the fixture has no layer")
	}
	runs := layerLock(layer) // somebody runs the same script
	runs.Lock()
	g.save(man, "db")
	waitFor(t, "the build", func() bool { return len(g.f.takeLogPeek()) > 0 })
	time.Sleep(20 * time.Millisecond) // for one that doesn't wait
	g.expectLog([]string{bld}, false)
	if err := errors.Join(os.MkdirAll(filepath.Join(layer, "upper"), 0o755), os.WriteFile(filepath.Join(layer, ".ok"), nil, 0o644)); err != nil {
		t.Error(err)
	}
	runs.Unlock()
	g.settle()
	g.expectLog([]string{asks, st(2), sp(1)}, false)
	g.end()
}

// A save can give the tile another resource right after the volumes were taken.
// The env names its folder then, and nobody has that mounted: what is written
// there would lie on the disk in plain. The start is refused, and tried again.
func TestAFolderWithoutAVolume(t *testing.T) {
	h := newHostWorld(t, 0) // (in a sandbox: TestResourceBindsBehind)
	vs := giveVolumes(t, h.r)
	files := []string{"files"}
	h.r.EnvForComponent = func(*registry.Component) (env []string) {
		for _, name := range files {
			env = append(env, "XBIN_RES_"+strings.ToUpper(name)+"="+vs.view("workspace", name))
		}
		return env
	}
	n := 0
	vs.told = func(string) {
		if n++; n == 2 { // (the first is only the question)
			files = []string{"files", "more"}
		}
	}
	if got := h.ensure(); !strings.Contains(got, "component apps/x is held: no data namespace for main's resource XBIN_RES_MORE") {
		t.Errorf("answered %s", got)
	}
	if got := h.ensure(); got != "g2" {
		t.Errorf("the next request is answered %s", got)
	}
	h.r.Stop("apps/x")
	vs.nobody()
}

// A stop forgets a person's state, and their next request makes a new one. It
// starts no guest while the one before runs, however far that had come.
func TestAPersonsGuestStartsBesideNobody(t *testing.T) {
	for _, stage := range []string{"serves", "starts", "is being spawned"} {
		t.Run("one that "+stage, func(t *testing.T) {
			w := newPartWorld(t, userOnly, vmMan)
			vs := giveVolumes(t, w.r)
			vs.sandboxes(w.r.engine, &w.f.ends)
			guests(w.r, w.f)
			w.r.PartitionEnv = func(*registry.Component, string, string) []string {
				return []string{"XBIN_RES_DB=" + vs.view("workspace", "db") + "/db.sqlite"}
			}
			// g1 stays at that stage, and takes its time to end
			there, goOn, ends := make(chan struct{}), make(chan struct{}), make(chan struct{})
			at := func(gen int, now string) {
				if gen == 1 && now == stage {
					close(there)
					<-goOn
				}
			}
			start, healthy, stop := w.r.engine.start, w.r.engine.healthy, w.r.engine.stop
			var second atomic.Bool
			w.r.engine.start = func(c *registry.Component, bin string, gen int) (*instance, error) {
				if gen == 2 {
					second.Store(true)
				}
				inst, err := start(c, bin, gen)
				at(gen, "is being spawned")
				return inst, err
			}
			w.r.engine.healthy = func(c *registry.Component, inst *instance) error {
				defer at(inst.gen, "starts")
				return healthy(c, inst)
			}
			w.r.engine.stop = func(inst *instance, d time.Duration) {
				if inst.gen == 1 {
					<-ends
				}
				stop(inst, d)
			}
			first, next := make(chan string, 1), make(chan string, 1)
			go func() { first <- w.ensure("user:ana") }()
			if stage == "serves" {
				<-first
			} else {
				<-there
			}
			w.r.stopPart(w.state("user:ana"), false) // put out, for want of room
			go func() { next <- w.ensure("user:ana") }()
			select {
			case got := <-next:
				t.Errorf("answered %s while g1 runs", got)
				next <- got
			case <-time.After(50 * time.Millisecond):
			}
			if second.Load() {
				t.Error("g2 started beside g1")
			}
			close(ends)
			close(goOn)
			if got := <-next; got != "g2" {
				t.Errorf("at last answered %s", got)
			}
			w.settleParts()
			w.r.StopPartition("apps/x", "main", "user:ana")
			vs.nobody()
		})
	}
}

// A view is in one mode at a time. When the mode changes (cap:containers was
// granted or taken), the new version is started once nobody has the view in the
// old one: its own version before it ends for that, and nobody else.
func TestTheOtherMode(t *testing.T) {
	flip := func(g *volRig) {
		g.vs.mu.Lock()
		g.vs.single = !g.vs.single
		g.vs.mu.Unlock()
	}
	mode := func(g *volRig) bool { // of what the version that serves has bound
		g.vs.mu.Lock()
		defer g.vs.mu.Unlock()
		return g.vs.binds[g.r.state("apps/x").cur][0].SingleTenant()
	}
	for how, swap := range map[string]func(g *volRig) (built string){
		"a grant":  func(g *volRig) string { g.r.ChangedTile(g.c); return bld },
		"a deploy": func(g *volRig) string { g.deployPinned("c1"); return c1b },
	} {
		t.Run("only its own version has it, "+how, func(t *testing.T) {
			g := newVolRig(t, goMan, "files")
			g.up()
			for i := 1; i <= 2; i++ { // there, and back
				flip(g)
				built := swap(g)
				g.settle()
				g.expectLog([]string{built, refused, sp(i), asksOwn, st(i + 1)}, false)
				if mode(g) != (i == 1) {
					t.Errorf("change %d: the new version has the view in the old mode", i)
				}
				if how == "a deploy" {
					return // (the same checkpoint again is no deploy)
				}
			}
			g.end()
		})
	}
	t.Run("its own version before that has it, too", func(t *testing.T) {
		g := newVolRig(t, goMan, "files")
		ft := lingers(g.r)
		g.ensure()
		g.save(goMan, "files")
		oneLinger(t, ft)
		flip(g)
		g.save(goMan, "files")
		waitFor(t, "the new version to serve", func() bool { return g.served() == "healthy g3 work-tree" })
		if !mode(g) {
			t.Error("the new version has the view in the old mode")
		}
		g.end()
	})
	t.Run("somebody else has it", func(t *testing.T) {
		g := newVolRig(t, goMan, "files")
		timers := &fakeTimers{}
		g.r.engine.after = timers.after
		g.up()
		other, err := g.vs.use(g.dir("files"), "sandbox s1", 0, false)
		if err != nil {
			t.Fatal(err)
		}
		flip(g)
		g.r.ChangedTile(g.c)
		g.settle()
		g.expectLog([]string{bld, refused}, false) // the old one wasn't stopped for nothing
		if got := statusOf(g.r, "apps/x"); !strings.HasPrefix(got, "healthy g1 · component apps/x is held: ") || !strings.Contains(got, "in use by apps/x, sandbox s1") {
			t.Errorf("the status: %s", got)
		}
		if got := g.ensure(); got != "g1" {
			t.Errorf("a request is answered %s", got)
		}
		other.Release()
		fire(t, g.f, timers, 10*time.Second)
		g.settle()
		if got := g.ensure(); got != "g2" || !mode(g) {
			t.Errorf("once the other has let go a request is answered %s", got)
		}
		g.end()
	})
	t.Run("a deploy that somebody else keeps out", func(t *testing.T) {
		g := newVolRig(t, goMan, "files")
		g.up()
		if err := g.pause("c1"); err != nil {
			t.Fatal(err)
		}
		g.settle()
		g.takeAll()
		other, err := g.vs.use(g.dir("files"), "apps/x/side", 0, false)
		if err != nil {
			t.Fatal(err)
		}
		defer other.Release()
		flip(g)
		if err := g.deployPinned("c2"); err == nil || !strings.HasPrefix(err.Error(), "component apps/x is held: ") || !strings.Contains(err.Error(), "apps/x/side") {
			t.Errorf("the deploy: %v", err)
		}
		g.settle()
		g.expectLog([]string{c2b, refused}, false)
		if got := g.served(); got != "healthy g2 c1" || g.record() != "c1" {
			t.Errorf("served by %s, the record says %s; want the version before", got, g.record())
		}
		if got := g.ensure(); got != "g2" {
			t.Errorf("a request is answered %s", got)
		}
	})
}

// fire has the one timer that waits for d come due.
func fire(t *testing.T, f *fakeEngine, ft *fakeTimers, d time.Duration) {
	t.Helper()
	live := slices.DeleteFunc(ft.live(), func(t *fakeTimer) bool { return t.d != d })
	if len(live) != 1 {
		t.Fatalf("%d timers of %s, want one", len(live), d)
	}
	f.advance(d)
	ft.fire(f, live[0])
}

// Whatever becomes of a start, its volumes are let go once and at its end: not
// before, or a sandbox writes to a view that is taken from it, and not never,
// or no reset of the tile goes through again.
func TestEveryEndLetsGo(t *testing.T) {
	ctx := context.Background()
	for name, tc := range map[string]struct {
		do     func(t *testing.T, g *volRig)
		serves string // what serves then
	}{
		"it isn't admitted": {func(t *testing.T, g *volRig) {
			build := g.r.engine.build
			g.r.engine.build = func(c *registry.Component) (string, error) {
				setMode(g.r, "apps/x", userOnly) // only people's instances run from here on
				return build(c)
			}
			g.r.Changed(g.c)
		}, "healthy g1 work-tree"},
		"it doesn't start": {func(t *testing.T, g *volRig) {
			start := g.r.engine.start
			g.r.engine.start = func(c *registry.Component, bin string, gen int) (*instance, error) {
				if gen == 2 {
					return nil, errors.New("fork failed")
				}
				return start(c, bin, gen)
			}
			g.r.Changed(g.c)
		}, "healthy g1 work-tree"},
		"it doesn't come up": {func(t *testing.T, g *volRig) {
			g.f.failNext("health", "apps/x", "main", 1)
			g.r.Changed(g.c)
		}, "healthy g1 work-tree"},
		"it is stopped as it starts": {func(t *testing.T, g *volRig) {
			healthy := g.r.engine.healthy
			g.r.engine.healthy = func(c *registry.Component, inst *instance) error {
				g.r.engine.healthy = healthy
				err := healthy(c, inst)
				g.r.Stop("apps/x")
				return err
			}
			g.r.Changed(g.c)
		}, "idle g2"},
		"it is stopped before it is started": {func(t *testing.T, g *volRig) {
			start := g.r.engine.start
			g.r.engine.start = func(c *registry.Component, bin string, gen int) (*instance, error) {
				g.r.engine.start = start
				g.r.Stop("apps/x") // between its volumes and its process
				return start(c, bin, gen)
			}
			g.r.Changed(g.c)
		}, "idle g2"},
		"it is stopped while it waits for its volumes": {func(t *testing.T, g *volRig) {
			told := g.vs.told
			g.vs.told = func(what string) {
				g.vs.mu.Lock()
				g.vs.told = told
				g.vs.mu.Unlock()
				g.r.Stop("apps/x") // a reset's, which goes on to take them
			}
			start := g.r.engine.start
			g.r.engine.start = func(c *registry.Component, bin string, gen int) (*instance, error) {
				t.Error("it is spawned all the same")
				return start(c, bin, gen)
			}
			g.r.Changed(g.c)
		}, "idle g2"},
		"its deployment is gone": {func(t *testing.T, g *volRig) {
			g.f.holdNextBuild()
			done := make(chan struct{})
			go func() { defer close(done); g.r.BuildNow(ctx, g.c, "main") }()
			g.waitParked()
			s := g.r.state("apps/x")
			g.r.dropState(s) // as StopDeployment does it for one that is removed
			g.r.stopState(s)
			g.f.releaseBuild()
			<-done
		}, "idle g0"},
		"live reload was paused meanwhile": {func(t *testing.T, g *volRig) {
			g.r.SettledCodeFor = func(string, string) (Code, error) { return Code{Tree: tree("c1")}, nil }
			g.r.Changed(g.c)
		}, "healthy g1 work-tree"},
		"a deploy that its record doesn't take": {func(t *testing.T, g *volRig) {
			if err := g.deploy(Code{Tree: tree("c1")}, func() error { return errors.New("the disk is full") }); err == nil {
				t.Error("deployed")
			}
		}, "healthy g1 work-tree"},
		"a deploy to a tile that was disabled as it built": {func(t *testing.T, g *volRig) {
			prepared := false
			g.r.Prepare = func(*registry.Component, string) (func(bool), error) { prepared = true; return func(bool) {}, nil }
			may := g.r.ShouldRun
			g.r.ShouldRun = func(comp string) bool { return !prepared && may(comp) }
			if err := g.deployPinned("c1"); err == nil {
				t.Error("deployed")
			}
			g.r.ShouldRun = may
		}, "healthy g1 work-tree"},
		"a crash": {func(t *testing.T, g *volRig) { g.f.crash("apps/x", "main") }, "idle g1"},
		"xbind stops": {func(t *testing.T, g *volRig) {
			start := g.r.engine.start
			g.r.engine.start = func(c *registry.Component, bin string, gen int) (*instance, error) {
				go g.r.live.stop() // it waits for this start
				return start(c, bin, gen)
			}
			g.r.Changed(g.c)
		}, "healthy g2 work-tree"},
	} {
		t.Run(name, func(t *testing.T) {
			g := newVolRig(t, goMan, "db", "files")
			g.up()
			tc.do(t, g)
			g.settle()
			if got := g.served(); got != tc.serves {
				t.Errorf("served by %s, want %s", got, tc.serves)
			}
			if who := g.heldBy(); strings.HasPrefix(tc.serves, "healthy") != (len(who) > 0) {
				t.Errorf("with %s the volumes are had by %q", tc.serves, who)
			}
			g.end()
		})
	}
}

// A deploy that had to end the guest before and then doesn't come up starts
// that one's checkpoint again. It has the volumes for itself: the one that
// failed has let them go. Where it can't have them, the tile isn't failed.
func TestAGuestThatFailsGivesWayToTheOneBefore(t *testing.T) {
	const c1 = "start apps/x main g"
	for name, tc := range map[string]struct {
		cant   bool // the volume can't be had once the new one has failed
		serves string
		log    []string
	}{
		"it can have them":   {false, "healthy g4 c1", []string{c2b, asks, sp(2), st(3), sp(3), asksOwn, c1 + "4"}},
		"it can't have them": {true, "idle g3", []string{c2b, asks, sp(2), st(3), sp(3), "apps/x, waiting 10s: refused"}},
	} {
		t.Run(name, func(t *testing.T) {
			g := newVolRig(t, vmMan, "db")
			g.mans["c1"], g.mans["c2"] = vmMan, vmMan
			g.up()
			if err := g.pause("c1"); err != nil {
				t.Fatal(err)
			}
			g.settle()
			g.takeAll()
			healthy, can := g.r.engine.healthy, func() {}
			g.r.engine.healthy = func(c *registry.Component, inst *instance) error {
				err := healthy(c, inst)
				if inst.gen == 3 {
					if tc.cant {
						can = g.cant()
					}
					return errors.New("it never answered")
				}
				return err
			}
			if err := g.deployPinned("c2"); err == nil || !strings.Contains(err.Error(), "it never answered") {
				t.Errorf("the deploy: %v", err)
			}
			g.settle()
			g.expectLog(tc.log, false)
			if got := g.served(); got != tc.serves {
				t.Errorf("served by %s, want %s", got, tc.serves)
			}
			can()
			if got := g.ensure(); got != "g4" {
				t.Errorf("a request is answered %s", got)
			}
			g.end()
		})
	}
}

// A deploy goes on after a stop, but where its tile may not run any more: then
// the stop ends the version it starts, too, and waits for no health check.
// Whatever comes of that, the tile isn't failed for it, and serves with its
// files or not at all: the next request starts what the record names. (Each of
// these left an error that answered every request until somebody saved or
// deployed, or a version that served without its files.)
func TestADeployThatMeetsAStop(t *testing.T) {
	// act is somebody who works on the tile's data for a moment
	act := func(g *volRig) {
		g.f.seal("apps/x", true)
		g.r.Stop("apps/x")
	}
	for name, tc := range map[string]struct {
		at      string // the step at which it happens; "": as its record is written, which fails
		meets   func(g *volRig)
		restart bool
		back    bool     // the version before gets its place back
		tape    []string // what a window hears: the end of what it heard began, and no failure
	}{
		"its data is reset as it builds":                                {at: PhaseStart, meets: act},
		"a restart, and its data is reset as it builds":                 {at: PhaseStart, meets: act, restart: true, tape: []string{bs, bo}},
		"its data is reset as it comes up":                              {at: PhaseSwap, meets: act},
		"a restart, and its data is reset as it comes up":               {at: PhaseSwap, meets: act, restart: true, tape: []string{bs, bo}},
		"its view goes as it is about to serve":                         {at: PhaseSwap, back: true, meets: func(g *volRig) { g.vs.k.Die(g.dir("db")) }}, // (or by a seal that is over again)
		"its data is reset as it is spawned":                            {at: "spawned", meets: act},
		"its data is reset as it starts":                                {at: "starts", meets: func(g *volRig) { act(g); g.vs.nobody() }},
		"a restart, and its data is reset as it starts":                 {at: "starts", meets: func(g *volRig) { act(g); g.vs.nobody() }, restart: true, tape: []string{bs, bo}},
		"it is stopped as its record is written, which doesn't take it": {meets: func(g *volRig) { g.r.Stop("apps/x") }},
		"it is stopped as the one before gets its place back":           {at: "back", meets: func(g *volRig) { g.r.Stop("apps/x") }},
	} {
		t.Run(name, func(t *testing.T) {
			g := newVolRig(t, goMan, "db")
			g.vs.mortal = true
			g.up()
			code, commit := Code{Tree: tree("c1")}, func() error { return nil }
			if tc.restart {
				code = Code{WorkTree: true}
			}
			start, healthy := g.r.engine.start, g.r.engine.healthy
			g.r.engine.start = func(c *registry.Component, bin string, gen int) (*instance, error) {
				inst, err := start(c, bin, gen)
				if tc.at == "spawned" && gen == 2 {
					tc.meets(g)
				}
				return inst, err
			}
			g.r.engine.healthy = func(c *registry.Component, inst *instance) error {
				if tc.at == "spawned" && inst.gen == 2 {
					t.Error("its health is waited for")
				}
				err := healthy(c, inst)
				if tc.at == "starts" && inst.gen == 2 {
					tc.meets(g) // before it answers
				}
				if !alive(inst) {
					return errExited // as waitHealthy says it
				}
				return err
			}
			switch tc.at {
			case "":
				commit = func() error { tc.meets(g); return errors.New("the disk is full") }
			case "back": // that one is given a moment then (linger)
				commit = func() error { return errors.New("the disk is full") }
				g.r.engine.linger, g.r.engine.after = lingerFor, func(_ time.Duration, f func()) func() bool {
					go func() { tc.meets(g); f() }()
					return func() bool { return true }
				}
			}
			met := false
			err := g.r.deploy(t.Context(), g.c, "main", code, commit, func(phase, result string, _ error) {
				if phase == tc.at && result == ResultRunning && !met {
					met = true
					tc.meets(g)
				}
			}, tc.restart)
			if err == nil {
				t.Error("deployed")
			}
			if !tc.back {
				waitFor(t, "every version to end", func() bool { g.r.live.mu.Lock(); defer g.r.live.mu.Unlock(); return len(g.r.live.insts) == 0 })
				g.vs.nobody()
			}
			g.f.seal("apps/x", false)
			if got := g.f.takeLog(); len(got) == 0 {
				t.Error("nothing was built")
			}
			g.expectTape(tc.tape)
			g.r.reapOnce() // (it had the same view: replaceBlind)
			if got := g.ensure(); !strings.HasPrefix(got, "g") {
				t.Errorf("the next request is answered %s", got)
			}
			g.settle()
			if s := g.r.state("apps/x"); s.cur == nil || s.cur.hold.Err() != nil {
				t.Error("the next request is served without its files")
			}
			g.end()
		})
	}
}

// Who waits for a version to end wants its volumes: a reset, or the next
// version in the other mode. They are let go before he hears of the end.
func TestLetGoBeforeTheEndIsHeard(t *testing.T) {
	r := &Runner{Root: t.TempDir(), states: map[string]*state{}}
	vs := giveVolumes(t, r)
	held, err := vs.use(vs.view("apps~x", "db"), "apps/x", 0, false)
	if err != nil {
		t.Fatal(err)
	}
	inst := &instance{waitCh: make(chan struct{}), hold: &VolumeHold{Held: []*resenc.Held{held}}}
	vs.m.SetClock(func() time.Time { // asked by the release, as it happens
		if closed(inst.waitCh) {
			t.Error("the end is told before the volumes are let go")
		}
		return time.Now()
	})
	inst.over()
	vs.nobody()
}

// What a reset does: it stops the tile and takes its volumes for itself. A save
// a moment before left the version it replaced answering.
func TestAResetAfterASave(t *testing.T) {
	g := newVolRig(t, goMan, "db")
	ft := lingers(g.r)
	if got := g.ensure(); got != "g1" {
		t.Fatal(got)
	}
	g.save(goMan, "db")
	oneLinger(t, ft)
	if _, err := g.vs.m.Exclude([]string{"workspace"}, "a reset", 0); !errors.Is(err, resenc.ErrInUse) {
		t.Fatalf("while it runs the volumes can be had alone: %v", err)
	}
	g.r.Stop("apps/x")
	done, err := g.vs.m.Exclude([]string{"workspace"}, "a reset", 0)
	if err != nil {
		t.Fatalf("after the stop: %v", err)
	}
	done()
	g.settle()
}

// xbind's stop waits for the starts under way, without a bound. A mount can
// hang, on storage that does: it isn't one of them.
func TestXbindStopsWhileAVolumeIsMounted(t *testing.T) {
	for at, name := range []string{"before it is built", "before it is started"} {
		t.Run(name, func(t *testing.T) {
			g := newVolRig(t, goMan, "db")
			in, hangs, n := make(chan struct{}), make(chan struct{}), 0
			g.vs.refuse = func(string) error {
				if n++; n == at+1 {
					close(in)
					<-hangs
				}
				return nil
			}
			got := make(chan string, 1)
			go func() { got <- g.ensure() }()
			<-in
			g.r.StopAll() // returns while the mount hangs
			close(hangs)
			if a := <-got; !strings.Contains(a, errStopping.Error()) {
				t.Errorf("the start that hung is answered %s", a)
			}
			g.expectLog([]string{asksOwn, bld, asksOwn}, false)
			g.vs.nobody()
		})
	}
}

// A seal takes every view, whoever has it, and somebody else can have the
// volume mounted again since, in the other mode. A version that was starting
// meanwhile may have bound either. It doesn't serve, and is started again. If
// it died of that, its code isn't at fault: nobody is told that it failed.
func TestAVolumeThatWentAsItStarted(t *testing.T) {
	for name, tc := range map[string]struct {
		man   registry.Manifest
		found error // what its health check finds
	}{
		"it came up":            {goMan, nil},
		"it died of it":         {goMan, errExited},
		"a guest that is stuck": {vmMan, errNeverListened},
	} {
		t.Run(name, func(t *testing.T) {
			g := newVolRig(t, tc.man, "files")
			g.r.Sandboxes = sbx.New()
			bound := g.r.engine.healthy
			n := 0
			g.r.engine.healthy = func(c *registry.Component, inst *instance) error {
				if n++; n > 1 {
					return bound(c, inst)
				}
				g.vs.k.Sealing(true)
				if err := g.vs.m.UnmountAll(); err != nil {
					t.Error(err)
				}
				g.vs.k.Sealing(false)
				return errors.Join(g.f.healthy(c, inst), tc.found)
			}
			if got := g.ensure(); !strings.HasPrefix(got, "error: component apps/x is held: ") {
				t.Errorf("answered %s", got)
			}
			g.settle()
			g.expectTape([]string{bs, bo})
			if got := statusOf(g.r, "apps/x"); got != "idle g1" {
				t.Errorf("the status: %s", got)
			}
			if fails := g.r.Sandboxes.Failures(sbx.Filter{}); len(fails) > 0 {
				t.Errorf("told of a sandbox that failed: %+v", fails)
			}
			if got := g.ensure(); got != "g2" {
				t.Errorf("the next request is answered %s", got)
			}
			g.end()
		})
	}
}

// Without --isolate a version's end isn't that of everything it started: a
// worker it left behind opens its files by their path, and under a view that
// went it would find the bare folder and write there, in plain. So the volumes
// stay when a version is replaced or dies, and go once the tile is stopped:
// who stops it wants them.
func TestWithoutASandboxTheVolumesStay(t *testing.T) {
	h := newHostWorld(t, 0)
	vs := giveVolumes(t, h.r)
	h.r.EnvForComponent = func(*registry.Component) []string {
		return []string{"XBIN_RES_FILES=" + vs.view("workspace", "files")}
	}
	stays := func(what string) {
		t.Helper()
		vs.m.CloseIdle(time.Now().Add(time.Hour))
		if n := vs.k.Mounts(); n != 1 || !vs.m.Mounted("workspace", "files") {
			t.Errorf("%s: the volume was mounted %d times, and is now: %v", what, n, vs.m.Mounted("workspace", "files"))
		}
	}
	if got := h.ensure(); got != "g1" {
		t.Fatal(got)
	}
	first := h.r.state("apps/x").cur
	h.r.Changed(h.c)
	waitUntil(t, "g2 to serve and g1 to end", func() bool { return statusOf(h.r, "apps/x") == "healthy g2" && !alive(first) })
	stays("a save")
	second := h.r.state("apps/x").cur
	_ = second.cmd.Process.Kill()
	waitUntil(t, "g2's death to be seen", func() bool { return h.r.state("apps/x").idle() })
	stays("a crash")
	if got := h.ensure(); got != "g3" {
		t.Fatal(got)
	}

	// a change of the mode has to end every version before, those that are gone
	// as well
	vs.mu.Lock()
	vs.single = true
	vs.mu.Unlock()
	h.r.ChangedTile(h.c)
	waitUntil(t, "g4 to serve", func() bool { return statusOf(h.r, "apps/x") == "healthy g4" })
	h.r.Stop("apps/x")
	vs.nobody()
}

// ...also when the stop came too early for a version that was just being
// spawned, or that a deploy starts. It ends a moment later, and who stopped the
// tile waits for its volumes.
func TestWithoutASandboxALateEndLetsGo(t *testing.T) {
	for name, tc := range map[string]struct {
		asks int // how often it asks for its volumes before it is spawned
		do   func(h *hostWorld)
	}{
		"a request": {2, func(h *hostWorld) { h.ensure() }},
		"a restart": {1, func(h *hostWorld) { _ = h.r.Restart(t.Context(), h.c, "main", nil) }},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHostWorld(t, 0)
			vs := giveVolumes(t, h.r)
			var asked, stopped atomic.Int32
			vs.told = func(string) { asked.Add(1) }
			h.r.ShouldRun = func(string) bool { return stopped.Load() == 0 }
			h.r.EnvForComponent = func(*registry.Component) []string {
				if asked.Load() == int32(tc.asks) && stopped.Add(1) == 1 { // it is about to have a process
					h.r.Stop("apps/x")
				}
				return []string{"XBIN_RES_FILES=" + vs.view("workspace", "files")}
			}
			tc.do(h)
			if stopped.Load() == 0 {
				t.Fatal("it wasn't stopped as it was spawned")
			}
			vs.nobody()
		})
	}
}

// What names a version to whoever has to wait for it.
func TestHolder(t *testing.T) {
	c := &registry.Component{Path: "apps/x"}
	for want, got := range map[string]string{
		"apps/x":              holder(c, "main"),
		"apps/x (dev)":        holder(nonPrimary(c, "dev"), "dev"),
		"apps/x of ada":       holder(partitionView(c, "user:ada", pkA), "main"),
		"apps/x (dev) of ada": holder(partitionView(c, "user:ada", pkA), "dev"),
	} {
		if got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
