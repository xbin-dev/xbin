package runner

// states.go — stopping backends (one, all, idle ones), reporting each
// component's backend state, and how a generation a deploy started ends: its
// crash watch, the breaker's words, the deployment's log (07-runtime §7, §8.4).

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/tilehist"
	"github.com/xbin-dev/xbin/internal/util"
)

func (r *Runner) stop(inst *instance, deadline time.Duration) {
	if inst.cmd.Process == nil {
		return
	}
	_ = inst.cmd.Process.Signal(syscall.SIGTERM)
	r.awaitEnd(inst, deadline)
	_ = os.Remove(inst.sock)
}

// killWait is how long a version may take to be gone once it was killed: a
// moment, but where the kernel doesn't let its process go, which waits for a
// disk or a gocryptfs that doesn't answer. Waiting for that one for good helps
// nobody: a seal would never come to the views, whose end is what frees it. It
// is one of those that run (live), and has its volumes, until it is gone.
var killWait = 10 * time.Second

// awaitEnd waits until inst, which was told to stop, has ended, and kills it
// at the deadline; one that was killed before is only waited for.
func (r *Runner) awaitEnd(inst *instance, deadline time.Duration) {
	if inst.killed.Load() {
		deadline = 0
	}
	if endsWithin(inst, deadline) || inst.cmd == nil || inst.cmd.Process == nil { // (an engine's, in tests: its stopper is all there is)
		return
	}
	inst.killed.Store(true)
	_ = inst.cmd.Process.Kill()
	if !endsWithin(inst, killWait) {
		slog.Error("a backend was killed and doesn't end: the kernel doesn't let its process go, which waits for a disk or an encrypted folder that doesn't answer", "component", inst.tile, "deployment", inst.dep, "gen", inst.gen, "pid", inst.cmd.Process.Pid)
	}
}

func endsWithin(inst *instance, d time.Duration) bool {
	late := time.NewTimer(d)
	defer late.Stop()
	select {
	case <-inst.waitCh:
		return true
	case <-late.C:
		return false
	}
}

// Stop terminates a component's running backends, every deployment's, if any
// (e.g. when the owner disables/offloads it: the lifecycle is the tile's), and
// returns when none of its processes runs, those of versions that others
// replaced included (stopState). A subsequent request re-spawns one (unless
// the caller has since gated it). No-op if none is running.
func (r *Runner) Stop(comp string) {
	var insts []*instance
	for _, s := range r.allStates(comp) {
		insts = append(insts, r.takeDown(s)...)
	}
	insts = r.andLeaving(insts, func(i *instance) bool { return i.tile == comp && i.part == "" }) // a removed deployment's, too
	var wg sync.WaitGroup
	wg.Go(func() { r.endAll(insts, stopWait) })
	r.stopParts(func(tile, _, _ string) bool { return tile == comp }, true) // people's partitions (partstop.go)
	wg.Wait()
	r.live.letLooseGo(comp)
}

// StopAll terminates all backends (xbind shutdown): starting ends first —
// no generation is spawned after it, and the spawns under way have returned
// — and then every generation the runner started and has not seen end is
// stopped, the ones that never became a state's current one included (one
// still waiting for health, one a swap is draining; live.go). Nothing of
// the runner's is left running when it returns.
func (r *Runner) StopAll() {
	live := r.live.stop()
	r.mu.Lock()
	states := make([]*state, 0, len(r.states))
	for _, s := range r.states {
		states = append(states, s)
	}
	states = append(states, r.parts.table.of("")...) // people's partitions (partitions.go)
	r.mu.Unlock()
	var wg sync.WaitGroup
	for _, s := range states {
		s.mu.Lock()
		inst := s.setCurLocked(nil)
		resetRetryLocked(s) // retry.go: no retry outlives xbind
		s.wakeLocked()      // together.go: what waits ends
		s.mu.Unlock()
		if inst != nil {
			r.histStopped(s, tilehist.CauseStop) // hist.go (D386)
			wg.Add(1)
			go func() { defer wg.Done(); r.stopGen(inst, stopWait) }()
		}
	}
	wg.Wait()
	r.endAll(live, stopWait) // what was started and is no state's current generation
}

// Status reports per-component backend state for /api/xbin/status: one row
// per tile, its primary's (11-contract §8); StatusDeployments has the others.
func (r *Runner) Status() map[string]any {
	out := map[string]any{}
	for _, s := range r.allStates("") {
		if s.dep == r.primary(s.comp) {
			out[s.comp] = r.statusRow(s)
		}
	}
	return out
}

// StatusDeployments reports the backend state of every deployment that isn't
// its tile's primary: tile → deployment → the row Status gives a primary.
// Empty while no tile runs one (every zero-state tile).
func (r *Runner) StatusDeployments() map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, s := range r.allStates("") {
		if s.dep == r.primary(s.comp) {
			continue
		}
		if out[s.comp] == nil {
			out[s.comp] = map[string]any{}
		}
		out[s.comp][s.dep] = r.statusRow(s)
	}
	return out
}

// statusRow is s's {state, gen, error?, retry?} (retry: a failed start's
// pending retry, retry.go).
func (r *Runner) statusRow(s *state) map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	e := map[string]any{"state": stateName(s), "gen": s.gen}
	if err := s.shownLocked(); err != nil {
		e["error"] = err.Error()
	}
	if rt := retryInfoLocked(s, r.now()); rt != nil {
		e["retry"] = rt
	}
	return e
}

// DeploymentState is one deployment's backend as the runner sees it: beside
// the record's pointer, what its current generation serves and the last
// error, so a status can say "pinned to c:3f2a1c9 — build failed; serving an
// earlier generation" (07-runtime §8.2).
type DeploymentState struct {
	State   string // idle | building | healthy | failed
	Gen     int    // the current generation's number; without one, the last spent
	Serving string // the current generation's code: "work-tree", or the checkpoint's full tree hash; "" without one
	Error   string
}

// DeploymentStatus is deployment dep of tile's DeploymentState: idle
// without runner state.
func (r *Runner) DeploymentStatus(tile, dep string) DeploymentState {
	s := r.existingStateOf(tile, dep)
	if s == nil {
		return DeploymentState{State: "idle"}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d := DeploymentState{State: stateName(s), Gen: s.gen}
	if s.cur != nil {
		d.Gen, d.Serving = s.cur.gen, "work-tree"
		if code := s.cur.served(); !code.WorkTree {
			d.Serving = code.Tree
		}
	}
	if err := s.shownLocked(); err != nil {
		d.Error = err.Error()
	}
	return d
}

func (r *Runner) reaper() {
	go r.watchMemory() // partroom.go
	for range time.Tick(time.Minute) {
		r.reapOnce()
	}
}

// reapOnce stops every backend that has served nothing for idleReap: no
// in-flight connection, not kept up by effective alwaysOn, which is per
// deployment (keptUp, alwayson.go; 07-runtime §11: the primary's own code's
// flag, a non-primary deployment's flag and its switch together). The next
// request restarts it lazily. The alwaysOn question may resolve a deployment
// view, so it is asked outside the state's lock, and the idleness checked
// again under it. A backend that can't reach its files any more is replaced in
// the same round.
func (r *Runner) reapOnce() {
	for _, s := range r.allStates("") {
		s.mu.Lock()
		comp, idle := s.comp, r.idle(s)
		s.mu.Unlock()
		if !idle || r.keptUp(comp, s.dep) {
			continue
		}
		s.mu.Lock()
		if !r.idle(s) {
			s.mu.Unlock()
			continue
		}
		inst := s.setCurLocked(nil)
		s.dirty = true                       // next request restarts lazily
		s.wakeLocked()                       // together.go
		r.histStopped(s, tilehist.CauseIdle) // hist.go (D386)
		s.mu.Unlock()
		slog.Info("reaping idle backend", "component", comp, "deployment", s.dep)
		go r.stopGen(inst, stopWait)
	}
	r.reapPartitions() // people's partitions: after 10 idle minutes (partadmit.go)
	r.replaceBlind()   // volumes.go
}

// idle: a running generation that has served nothing for idleReap; callers
// hold s.mu.
func (r *Runner) idle(s *state) bool {
	return s.cur != nil && s.active == 0 && r.now().Sub(s.lastReq) > idleReap
}

// watchOwn is the crash watch of a generation buildAndStart installed: if
// the healthy process dies without being replaced, it marks the state so the
// next request rebuilds (and breaks crash loops). release drops what the
// generation holds in RootsInUse.
func (r *Runner) watchOwn(c *registry.Component, s *state, code Code, inst *instance, release func()) {
	<-inst.waitCh
	release() // it binds its tree and runs its artifact no more
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cur != inst {
		return // replaced normally
	}
	s.setCurLocked(nil)
	s.wakeLocked()         // together.go: a version that waits serves now
	r.histCrashed(s, inst) // hist.go: crash or oom (D386)
	s.crashes = append(s.crashes, r.now())
	recent := 0
	for _, t := range s.crashes {
		if r.now().Sub(t) < crashWindow*time.Duration(crashLimit) {
			recent++
		}
	}
	r.partitionExited(s, recent >= crashLimit)
	if recent >= crashLimit { // a save never reaches pinned code (07-runtime §7)
		s.lastErr = r.looped(r.crashLoop(s, code, recent), c.Path, inst) // oom.go: an OOM kill says so
		r.emitState(s, "build-error", s.lastErr.Error())
	} else {
		s.dirty = true       // transparent restart on next request
		go r.afterExit(c, s) // alwaysOn: each deployment's own (alwayson.go); never a partition's
	}
}

// watchGen is the crash watch of a generation a deploy started, as
// buildAndStart's is of its own: a generation that exits without being
// replaced leaves the state dirty, so the next request restarts the code the
// record names; crashLimit exits inside the window trip the breaker, which
// a deploy or restart clears (§7 row 3). release drops what the generation
// holds in RootsInUse once it exits.
func (r *Runner) watchGen(c *registry.Component, s *state, dep string, inst *instance, release func()) {
	go func() {
		<-inst.waitCh
		release()
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.cur != inst {
			return // replaced, or stopped
		}
		s.setCurLocked(nil)
		s.wakeLocked()         // together.go: a version that waits serves now
		r.histCrashed(s, inst) // hist.go: crash or oom (D386)
		s.crashes = append(s.crashes, r.now())
		recent := 0
		for _, t := range s.crashes {
			if r.now().Sub(t) < crashWindow*time.Duration(crashLimit) {
				recent++
			}
		}
		if recent >= crashLimit {
			s.lastErr = r.looped(crashLoopError(c.Path, dep, inst.served(), recent), c.Path, inst) // oom.go
			r.emit(c.Path, dep, "build-error", s.lastErr.Error())
		} else {
			s.dirty = true           // transparent restart on the next request
			go r.afterExitOf(c, dep) // alwaysOn: each deployment's own (alwayson.go)
		}
	}()
}

// crashLoopError is the breaker's error for deployment dep running code,
// naming what clears it and the deployment's log.
func crashLoopError(tile, dep string, code Code, n int) error {
	if code.WorkTree {
		return fmt.Errorf("backend crash-looping (%d exits); fix the code and save to retry — see %s", n, deploymentLog(tile, dep))
	}
	return fmt.Errorf("backend crash-looping (%d exits); deploy a fixed checkpoint or restart it — see %s", n, deploymentLog(tile, dep))
}

// deploymentLog is deployment dep's backend log, workspace-relative: main
// keeps today's .xbin/log/<CompKey>.log; any other deployment's lives under
// the tile's deploy state (07-runtime §9).
func deploymentLog(tile, dep string) string {
	if dep == util.MainDeployment {
		return ".xbin/log/" + util.CompKey(tile) + ".log"
	}
	return ".xbin/deploy/" + util.TileKey(tile) + "/d/" + dep + "/backend.log"
}

// logDeployFailure appends a failed checkpoint deploy, with the compiler
// output of a failed build, to the deployment's log (§8.4); the deploy log
// gets its first 500 bytes from the plane.
func (r *Runner) logDeployFailure(tile, dep string, code Code, err error) {
	text := err.Error()
	var be *BuildError
	if errors.As(err, &be) {
		text = be.Output
	}
	p := filepath.Join(r.Root, filepath.FromSlash(deploymentLog(tile, dep)))
	if os.MkdirAll(filepath.Dir(p), 0o755) != nil {
		return
	}
	f, ferr := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if ferr != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "--- deploy of %s failed %s ---\n%s\n", codeName(code), r.now().Format(time.RFC3339), strings.TrimRight(text, "\n"))
}

// codeName is code as the deployments wire names it: "work-tree", or c: and
// the tree hash's first 7 digits.
func codeName(code Code) string {
	if code.WorkTree || code.Tree == "" {
		return "work-tree"
	}
	if len(code.Tree) > 7 {
		return "c:" + code.Tree[:7]
	}
	return "c:" + code.Tree
}
