package runner

// stopped.go — a backend that is stopped while a new version of it is on its
// way: its tile was disabled, offloaded, deleted or held, its data is about to
// be replaced, or an admin stopped it. That version never serves, however far
// it has come: one that compiles isn't started, one that starts is stopped by
// the stop itself. That is no failure, and the next request starts the backend
// again where its tile may run.
//
// A person's partition has its own (partstart.go). A deploy goes on after a
// stop that only stopped: it was asked for. Where the stop was made because
// the tile may not run any more, it fails.

import (
	"context"
	"fmt"
	"time"

	"github.com/xbin-dev/xbin/internal/util"
)

// errStoppedWait is a start's answer once its backend was stopped.
var errStoppedWait = fmt.Errorf("%w: the backend was stopped meanwhile", errRetryStart)

// stops is what a state knows of its stops; under the state's mu.
type stops struct {
	n     int       // how often it was stopped
	began int       // …and had been when its build, or its deploy, was taken
	comes *instance // the version that build, or that deploy, has spawned and not installed
	// deploys: a deploy has. A stop ends that one only where its tile may not
	// run any more (takeDown).
	deploys bool
}

// A rebuild that a change asks for follows what runs. Where that has been
// stopped since, nobody asks for another, and it would start what whoever
// stopped it wants down: it goes on neither with the build it waited for nor
// after one of its own. A request does, somebody waits for its answer.

type followsKey struct{}

// followLocked is ctx for such a rebuild of s; the caller holds s.mu.
func (s *state) followLocked(ctx context.Context) context.Context {
	return context.WithValue(ctx, followsKey{}, s.stops.n)
}

// followsNoneLocked: ctx is such a rebuild's, and s was stopped since.
func (s *state) followsNoneLocked(ctx context.Context) bool {
	n, ok := ctx.Value(followsKey{}).(int)
	return ok && n != s.stops.n
}

// takenLocked: a build of s, or a deploy, begins.
func (s *state) takenLocked() { s.stops.began = s.stops.n }

// stoppedLocked: s was stopped since then.
func (s *state) stoppedLocked() bool { return s.pt == nil && s.stops.n != s.stops.began }

// unwanted is why what is being built of s isn't started: its deployment was
// removed, its tile may not run (also before whoever disabled it has come to
// stopping it), or it was stopped. An errStoppedWait; nil: it is started.
func (r *Runner) unwanted(s *state) error {
	s.mu.Lock()
	gone, stopped := s.gone, s.stoppedLocked()
	s.mu.Unlock()
	switch {
	case s.pt != nil:
		return nil // partBegin asks
	case gone:
		return fmt.Errorf("%w: %w", errStoppedWait, util.NoDeployment(s.comp, s.dep))
	case !r.shouldRun(s.comp, s.dep):
		return fmt.Errorf("%w: %w", errStoppedWait, r.notRunning(s.comp, s.dep))
	case stopped:
		return errStoppedWait
	}
	return nil
}

// spawned is s's new version, inst, right after it was spawned: from here on
// a stop finds it (stopState); one that came before it ends it here.
func (r *Runner) spawned(s *state, inst *instance) error {
	s.mu.Lock()
	stopped := s.stoppedLocked()
	if !stopped && s.pt == nil {
		s.stops.comes, s.stops.deploys = inst, false
	}
	s.mu.Unlock()
	if !stopped {
		return nil
	}
	r.endLate(s, inst)
	return errStoppedWait
}

// endLate ends inst, a version of s that a stop came too early for: whoever
// stopped it goes on already.
func (r *Runner) endLate(s *state, inst *instance) {
	r.revoke(inst.token)
	r.stopGen(inst, 2*time.Second)
	r.live.letLooseGo(s.comp) // volumes.go: he wants its volumes
}

// stoppedOf: a stop has found inst, and ends it.
func (s *state) stoppedOf(inst *instance) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pt == nil && s.stops.comes != inst
}

// cameOver: the build that spawned inst is over; inst serves, or is gone.
func (s *state) cameOver(inst *instance) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stops.comes == inst {
		s.stops.comes = nil
	}
}

// refusedLocked is install's: whether s's new version may not serve since s
// was stopped. A deploy's may, where the tile still runs; that is asked until
// no stop came while it was. The caller holds s.mu, which is given up for the
// question.
func (r *Runner) refusedLocked(s *state, deploy bool) (refused bool) {
	if !deploy {
		return s.stoppedLocked()
	}
	for seen := s.stops.began; s.pt == nil && seen != s.stops.n; {
		seen = s.stops.n
		s.mu.Unlock()
		refused = !r.shouldRun(s.comp, s.dep)
		s.mu.Lock()
	}
	return refused
}
