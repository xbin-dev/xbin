package runner

// sealed.go — how a sealed component's backend comes to be (D227): the
// release's own build of it, never a compile on a production host
// (build.go asks these).

import (
	"errors"

	"github.com/xbin-dev/xbin/internal/registry"
)

// errRetryStart marks a start that failed for a reason the next start may
// not meet (SealedVerify): the state keeps no sticky error for it.
var errRetryStart = errors.New("this start failed")

// built records the end of the build s's caller took, and reports a
// failure that is no verdict on the code (errRetryStart, and volumes that
// can't be had while nothing serves): the state is left dirty, so the next
// request starts again.
func (r *Runner) built(s *state, err error) (retry bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stopped, waits := errors.Is(err, errStoppedWait), s.waitsLocked(err) // volumes.go
	if (err == errGivenBack || stopped || waits) && s.tog.said {
		r.emitState(s, "build-ok", "") // no failure to tell, but whoever heard of a build hears of its end
	}
	if err == errGivenBack { // together.go: nothing was built, all is as it was
		s.building, s.phase = false, ""
		close(s.buildDone)
		return false
	}
	s.failedIn = ""
	if err != nil {
		s.failedIn = s.phase // the phase it failed in, for BuildNow's result (buildnow.go)
	}
	s.building, s.phase = false, ""
	s.failedLocked(err)
	if stopped { // stopped.go: no failure, and none of its code's
		s.lastErr, s.failedIn = nil, "starting"
	}
	if retry = errors.Is(err, errRetryStart) || waits; retry {
		s.dirty = true
	}
	close(s.buildDone)
	return retry
}

// SealedHooks is what boot tells the runner about sealed components.
type SealedHooks struct {
	// SealedPrebuilt answers the release's prebuilt backend of a sealed
	// component, when the install has one (bin/sealed/<name>-<digest>
	// beside xbind); nil or false = none.
	SealedPrebuilt func(c *registry.Component) (bin string, ok bool)
	// SealedCompile lets a sealed component without one be compiled from
	// its materialized source: a development xbind's alone.
	SealedCompile bool
	// SealedVerify checks what is about to run of a sealed component — its
	// tree, its build — where a backend of it is spawned (startFor), never
	// on a request an instance already serves. An error fails that start
	// and is not kept: the next request starts, and checks, again.
	SealedVerify func(c *registry.Component) error
}
