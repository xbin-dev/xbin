package runner

// A version of a backend has its volumes for as long as it runs (volumes.go):
// what a start does in which order, and that every way it can end lets them
// go. The engine is fake, the volumes are had for real over a map
// (volumes_fake_test.go), and each version's sandbox binds them once it is up:
// a view that goes from under one fails the test.

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/resenc"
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
	// what startDeployment books of a guest, and gives back at its end
	start, ends := g.r.engine.start, g.f.ends
	g.r.engine.start = func(c *registry.Component, bin string, gen int) (*instance, error) {
		inst, err := start(c, bin, gen)
		if err == nil && g.r.wantsVM(c) {
			g.r.vms.mu.Lock()
			if g.r.vms.res == nil {
				g.r.vms.res = map[string]vmRes{}
			}
			g.r.vms.res[inst.sock] = vmRes{release: func() {}, leafMiB: 512}
			g.r.vms.mu.Unlock()
		}
		return inst, err
	}
	g.f.ends = func(inst *instance) {
		g.r.vmRelease(inst.sock)
		ends(inst)
	}
	return g
}

// dir is the folder of the tile's resource name (it has no scope of its own).
func (g *volRig) dir(name string) string { return g.vs.view("workspace", name) }

// save is a save that gives the tile man and files.
func (g *volRig) save(man registry.Manifest, files ...string) {
	c := *g.c
	c.Manifest = man
	g.c = &c
	g.mu.Lock()
	g.files = files
	g.mu.Unlock()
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
			slowToEnd(g.r.engine, g.r.state("apps/x").cur)
			begins(g)
			waitFor(t, "the stop to begin", func() bool { return g.r.state("apps/x").idle() })
			if got := g.ensure(); got != "g2" {
				t.Fatalf("the next request is answered %s", got)
			}
			g.expectLog([]string{asks, bld, asks, sp(1), st(2)}, false) // (asked before it is built, too: nothing serves)
			g.end()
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
// meanwhile may have bound either. It doesn't serve, and is started again.
func TestAVolumeThatWentAsItStarted(t *testing.T) {
	g := newVolRig(t, goMan, "files")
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
		return g.f.healthy(c, inst)
	}
	if got := g.ensure(); !strings.HasPrefix(got, "error: component apps/x is held: ") {
		t.Errorf("answered %s", got)
	}
	g.settle()
	if got := statusOf(g.r, "apps/x"); got != "idle g1" {
		t.Errorf("the status: %s", got)
	}
	if got := g.ensure(); got != "g2" {
		t.Errorf("the next request is answered %s", got)
	}
	g.end()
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
