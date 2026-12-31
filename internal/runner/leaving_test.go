package runner

// Whoever stops a backend goes on when the stop returns: he resets its data,
// restores it, seals the vault. So a stop ends every version that still runs,
// not only the one that serves (live.leaving). The fake engine has the test
// say when a version is told to stop, and how long it then takes.

import (
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/registry"
)

// slowToEnd has the stop of inst take a moment longer than anybody needs who
// doesn't wait for it.
func slowToEnd(e *engine, inst *instance) {
	stop := e.stop
	e.stop = func(i *instance, d time.Duration) {
		if i == inst {
			time.Sleep(30 * time.Millisecond)
		}
		stop(i, d)
	}
}

// goneAfter runs stop and then wants none of insts to run.
func goneAfter(t *testing.T, stop func(), insts ...*instance) {
	t.Helper()
	stop()
	for _, inst := range insts {
		if alive(inst) {
			t.Errorf("the stop has returned, and g%d still runs", inst.gen)
		}
	}
}

func TestAStopEndsWhatWasReplaced(t *testing.T) {
	for name, stop := range map[string]func(r *Runner){
		"the tile's":       func(r *Runner) { r.Stop("apps/x") },
		"the deployment's": func(r *Runner) { r.StopDeployment("apps/x", "main") },
		"an admin's":       func(r *Runner) { r.StopAsked("apps/x", "main") },
	} {
		for _, told := range []bool{false, true} {
			t.Run(name+map[bool]string{false: ", while it answers", true: ", while it ends"}[told], func(t *testing.T) {
				c := &registry.Component{Path: "apps/x", Manifest: registry.Manifest{Runtime: "go"}}
				r, f, _ := newSeamRunner(t, c)
				ft := lingers(r)
				first, err := r.ensurePrimary(t.Context(), c, "main")
				if err != nil {
					t.Fatal(err)
				}
				slowToEnd(r.engine, first)
				r.Changed(c)
				timer := oneLinger(t, ft) // the new version serves, and the old one isn't told yet
				second := r.state("apps/x").cur
				if told {
					go ft.fire(f, timer)
					for !first.retired.Load() {
						time.Sleep(time.Millisecond)
					}
				}
				goneAfter(t, func() { stop(r) }, first, second)
				settle(t, r, f)
			})
		}
	}
}

// People's partitions end the same way, whichever call stops them, and none
// of their tokens authenticates once it returns: a person who is deleted or
// loses the tile is out with every version of their instance.
func TestAStopEndsAPersonsReplacedVersion(t *testing.T) {
	for name, stop := range map[string]func(r *Runner){
		"the partition's":   func(r *Runner) { r.StopPartition("apps/x", "main", "user:ana") },
		"the person's":      func(r *Runner) { r.StopPartitionsOf("ana") },
		"all of the tile's": func(r *Runner) { r.StopPartitions("apps/x") },
		"the tile's":        func(r *Runner) { r.Stop("apps/x") },
	} {
		t.Run(name, func(t *testing.T) {
			w := newTokenWorld(t, userOnly, registry.Manifest{})
			ft := lingers(w.r)
			if got := w.ensure("user:ana"); got != "g1" {
				t.Fatal(got)
			}
			first, old := w.state("user:ana").cur, w.lastToken()
			slowToEnd(w.r.engine, first)
			w.r.Changed(w.c)
			oneLinger(t, ft)
			second := w.state("user:ana").cur
			if !w.authn(old) {
				t.Fatal("the replaced version, which still answers, has lost its token already")
			}
			goneAfter(t, func() { stop(w.r) }, first, second)
			if w.authn(old) || w.authn(w.lastToken()) {
				t.Error("a token of theirs still authenticates")
			}
		})
	}
	t.Run("a change of the tile's mode revokes it at once", func(t *testing.T) {
		w := newTokenWorld(t, userOnly, registry.Manifest{})
		ft := lingers(w.r)
		w.ensure("user:ana")
		old := w.lastToken()
		w.r.Changed(w.c)
		oneLinger(t, ft)
		w.r.PartitionsChanged(w.c, userOnly, registry.PartitionSpec{})
		if w.authn(old) || w.authn(w.lastToken()) {
			t.Error("a token of theirs still authenticates")
		}
		w.settleParts()
	})
}

// What serves nobody and ends in the background already is waited for, too:
// an idle version, one of a deployment that is being removed, an instance that
// made room for somebody else.
func TestAStopWaitsForWhatEndsAlready(t *testing.T) {
	t.Run("an idle one", func(t *testing.T) {
		c := &registry.Component{Path: "apps/x", Manifest: registry.Manifest{Runtime: "go"}}
		r, f, _ := newSeamRunner(t, c)
		first, err := r.ensurePrimary(t.Context(), c, "main")
		if err != nil {
			t.Fatal(err)
		}
		slowToEnd(r.engine, first)
		f.advance(idleReap + time.Minute)
		r.reapOnce()
		goneAfter(t, func() { r.Stop("apps/x") }, first)
	})
	t.Run("a removed deployment's", func(t *testing.T) {
		f, _ := newDepFake(t, "apps/x")
		f.set("apps/x", "dev", "worktree")
		f.ensure("apps/x", "dev")
		first := f.r.existingStateOf("apps/x", "dev").cur
		slowToEnd(f.r.engine, first)
		go f.r.StopDeployment("apps/x", "dev")
		for !first.retired.Load() {
			time.Sleep(time.Millisecond)
		}
		goneAfter(t, func() { f.r.Stop("apps/x") }, first)
	})
	t.Run("a person's that made room", func(t *testing.T) {
		w := newPartWorld(t, userOnly, registry.Manifest{})
		w.ensure("user:ana")
		s := w.state("user:ana")
		first := s.cur
		slowToEnd(w.r.engine, first)
		w.r.stopPart(s, false)
		goneAfter(t, func() { w.r.StopPartition("apps/x", "main", "user:ana") }, first)
	})
}

// A deploy that its record doesn't take gives the place back: the version that
// serves again is none of those that leave.
func TestAVersionThatServesAgain(t *testing.T) {
	g := newDeployRig(t, registry.Manifest{Runtime: "go"})
	first, err := g.r.ensurePrimary(t.Context(), g.c, "main")
	if err != nil {
		t.Fatal(err)
	}
	all := func(*instance) bool { return true }
	if err := g.deploy(Code{Tree: tree("c1")}, func() error {
		if left := g.r.live.leaving(all); len(left) != 1 || left[0] != first {
			t.Errorf("while the new version serves, %d leave, want the old one", len(left))
		}
		return errors.New("the disk is full")
	}); err == nil {
		t.Fatal("deployed")
	}
	g.settle()
	if left := g.r.live.leaving(all); len(left) != 0 || g.r.state("apps/x").cur != first {
		t.Errorf("%d leave, though the old version serves again", len(left))
	}
	goneAfter(t, func() { g.r.Stop("apps/x") }, first)
}

// A process can be stuck in the kernel, on a disk or an encrypted folder that
// doesn't answer: killing it changes nothing. Who stops it doesn't wait for
// good. (A seal did, and what it does next is what frees such a process.)
func TestAVersionThatCantBeEnded(t *testing.T) {
	defer func(d time.Duration) { killWait = d }(killWait)
	killWait = 20 * time.Millisecond
	cmd := exec.Command("sleep", "60")
	if err := cmd.Start(); err != nil {
		t.Skip("no sleep:", err)
	}
	r := &Runner{Root: t.TempDir(), states: map[string]*state{}}
	inst := &instance{cmd: cmd, waitCh: make(chan struct{})} // its end isn't seen
	r.stopGen(inst, time.Millisecond)
	r.stopGen(inst, time.Millisecond) // somebody else's stop, meanwhile
	if err := cmd.Wait(); err == nil || !strings.Contains(err.Error(), "signal") {
		t.Errorf("it wasn't told, or killed: %v", err)
	}

	// it still has its files: no guest starts beside it
	g := newVolRig(t, vmMan, "db")
	g.up()
	first, start, stop := g.r.state("apps/x").cur, g.r.engine.start, g.r.engine.stop
	g.r.engine.stop = func(inst *instance, d time.Duration) {
		if inst != first {
			stop(inst, d)
		}
		inst.killed.Store(inst == first)
	}
	g.r.engine.start = func(c *registry.Component, bin string, gen int) (*instance, error) {
		if alive(first) {
			t.Errorf("g%d starts beside g1", gen)
		}
		return start(c, bin, gen)
	}
	g.save(vmMan, "db")
	waitFor(t, "the save's build to end", func() bool { busy, _ := g.r.Activity(); return !busy })
	if got := g.ensure(); !strings.HasPrefix(got, "error: component apps/x is held: its version before can't be ended") {
		t.Errorf("a request is answered %s", got)
	}
	if got := statusOf(g.r, "apps/x"); got != "idle g1" {
		t.Errorf("the status: %s", got)
	}
	stop(first, 0)
	if got := g.ensure(); got != "g2" {
		t.Errorf("once it has ended a request is answered %s", got)
	}
	g.end()
}

// A setup script that hangs is ended: its tile couldn't be built any more, and at a
// turn of the build limiter no other tile's deployments either.
func TestASetupScriptHasAnEnd(t *testing.T) {
	cmd := exec.Command("sleep", "60")
	if err := cmd.Start(); err != nil {
		t.Skip("no sleep:", err)
	}
	if err := endsBy(cmd, time.Millisecond); err == nil || err.Error() != "it didn't end within 1ms and was ended" {
		t.Errorf("one that hangs: %v", err)
	}
	if cmd.ProcessState == nil {
		t.Error("it still runs")
	}
	cmd = exec.Command("false")
	must := cmd.Start()
	if err := endsBy(cmd, time.Minute); must != nil || err == nil || !strings.Contains(err.Error(), "exit status 1") {
		t.Errorf("one that fails: %v, %v", must, err)
	}
}
