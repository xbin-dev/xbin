package runner

// retry.go — a failed start that can clear by itself is tried again (D242).
//
// A start failure was sticky until the next save: a backend that missed its
// health deadline once — a slow disk under its first write, a slow answer —
// stayed failed for days. Now a start that failed for a reason that can
// clear by itself (retryable) is started again after 10 s, 1 min and 5 min,
// then left failed with its last reason, as before. Each retry is a new
// generation through runCurrent, exactly as a request after a save starts
// one: the code the record names, its build, its launch spec. The timer is
// the alwaysOn backoff's mechanism (a one-shot AfterFunc per deployment,
// event-driven, nothing polls), on the engine's seam so the tests fire it.
// A save, a grant, a deploy or restart and a healthy start end the series; a
// stop and a hold cancel the pending one, and what was left of the series is
// the next request's (leaveRetryLocked). Xbind's shutdown cancels it, too. People's
// partitions are not timed: their next request already tries again
// (sticky, partstop.go).
//
// A version that can't have its volumes (volumes.go) is tried again after the
// same waits and then every five minutes, for as long as it takes: its code is
// as good as it was. But only where nobody else would try: while an older
// version serves, a person's too, no request does. Where nothing serves the
// next request tries, and only a backend that is to stay up is timed. Such a
// try first asks whether the volumes can be had, and builds and says nothing
// while they can't.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/tilehist"
)

const startRetries = 3

// startRetryDelays is the wait before each retry of a failed start.
var startRetryDelays = [startRetries]time.Duration{10 * time.Second, time.Minute, 5 * time.Minute}

// startRetry is a deployment's retries of its failed start.
type startRetry struct {
	n      int         // retries scheduled since the series began
	exited bool        // the last failed start's process exited by itself
	due    time.Time   // when the pending retry starts; zero: none pending
	stop   func() bool // the pending retry's timer
	epoch  int         // bumped by every reset: an older timer does nothing
}

// StartRetry is a pending retry of a failed start, as the status reports it
// (the row's state stays "failed").
type StartRetry struct {
	Attempt int    `json:"attempt"` // which retry is pending, 1…Of
	Of      int    `json:"of"`
	At      string `json:"at"`    // when it starts, RFC 3339
	InSec   int64  `json:"inSec"` // seconds until then
}

// transientErrnos are launch failures a moment later may not meet: a
// resource briefly short (processes, memory, file descriptors) or the
// binary still open for writing.
var transientErrnos = []error{syscall.EAGAIN, syscall.ENOMEM, syscall.EMFILE, syscall.ENFILE, syscall.ETXTBSY}

// retryable says whether a start that failed with err can clear by itself:
// the process was alive at the health deadline (it never listened, or never
// accepted — also when it was waiting on xbind), it exited before it
// listened and the start before it in this series didn't (exited), or the
// launch met a transient errno. A build error, a manifest error, a refusal
// by policy, a hold or a limit, and anything else a person must fix, are
// not.
func retryable(err error, exited bool) bool {
	var be *BuildError
	switch {
	case err == nil || errors.As(err, &be):
		return false
	case errors.Is(err, errNeverListened), errors.Is(err, errNeverAccepted):
		return true
	case errors.Is(err, errExited):
		return !exited
	}
	for _, e := range transientErrnos {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}

// startEnded is ensureState's, after the start it took ended in err: a
// healthy start ends the series; a failure that can clear by itself, while
// retries remain, schedules the next one, writes one line into the
// deployment's log and announces it. epoch is the series' when that start
// began: after a reset since (a save, a deploy, a stop) the failure is left
// to whatever reset it.
func (r *Runner) startEnded(s *state, err error, epoch int) {
	waits := isNotHad(err)
	if s.pt != nil && err != nil && !waits {
		return
	}
	up := waits && r.staysUp(s) // (not under s.mu)
	s.mu.Lock()
	if err == nil {
		resetRetryLocked(s)
		s.mu.Unlock()
		return
	}
	if s.retry.epoch != epoch || s.dirty && !waits || s.building || s.gone {
		s.mu.Unlock()
		return // something moved on since: a save, a deploy, a stop
	}
	rt := &s.retry
	if waits && (s.cur == nil && !up || !rt.due.IsZero()) {
		s.mu.Unlock()
		return // the next request tries; or the next try is set already
	}
	if !waits && (!retryable(err, rt.exited) || rt.n >= startRetries) {
		last := rt.n >= startRetries && retryable(err, rt.exited)
		resetRetryLocked(s)
		s.mu.Unlock()
		if last {
			r.retryLog(s, fmt.Sprintf("the start failed again after %d retries: it stays failed until a save, a restart or a deploy", startRetries))
		}
		return
	}
	d := startRetryDelays[min(rt.n, startRetries-1)]
	rt.n++
	rt.exited = errors.Is(err, errExited)
	rt.due = r.now().Add(d)
	n := rt.n
	rt.stop = r.afterFunc(d, func() { r.retryStart(s, epoch) })
	info := retryInfoLocked(s, r.now())
	if waits && s.cur == nil {
		info = nil // its row says so; no window was told of a build
	}
	s.mu.Unlock()
	if waits {
		r.retryLog(s, fmt.Sprintf("it can't start: %v; trying again in %s", err, d))
	} else {
		r.retryLog(s, fmt.Sprintf("the start failed; retrying in %s (%d of %d)", d, n, startRetries))
	}
	if info != nil && s.pt == nil && s.dep == r.primary(s.comp) && r.Hub != nil {
		r.Hub.Publish(events.Event{Type: "backend-retry", Component: s.comp, Data: info})
	}
}

// waitsOn has the version of s that can't have its volumes, if there is one
// after a deploy or a restart, tried again: that ended the tries there were
// (epoch is the series since). asked: it is what a restart asked for, or it
// waited before the deploy. What a deploy alone asked for isn't tried again by
// itself: it was told that it failed, and what serves is what the record names.
func (r *Runner) waitsOn(s *state, epoch int, asked bool) {
	s.mu.Lock()
	why, idle := s.notHad, s.cur == nil
	s.mu.Unlock()
	if why != nil && (asked || idle) {
		r.startEnded(s, why, epoch)
	}
}

// retryStart is a pending retry come due: unless the series was reset
// meanwhile, or the deployment builds, went, may not run (disabled, held,
// sealed) or xbind is shutting down, it starts a new generation as a
// request after a save would.
func (r *Runner) retryStart(s *state, epoch int) {
	s.mu.Lock()
	waits := s.lastErr == nil && s.notHad != nil
	if s.retry.epoch != epoch || s.gone || s.building || s.lastErr == nil && !waits {
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()
	c, ok := r.Reg.Component(s.comp)
	may := ok && c.HasBackend() && (waits || r.shouldRun(s.comp, s.dep)) && !r.live.isStopping() // (not under s.mu)
	s.mu.Lock()
	if s.retry.epoch != epoch {
		s.mu.Unlock()
		return
	}
	if !may {
		leaveRetryLocked(s)
		s.mu.Unlock()
		return
	}
	s.retry.due, s.retry.stop = time.Time{}, nil
	s.mu.Unlock()
	if waits {
		if err := r.stillWaits(c, s); err != nil {
			r.startEnded(s, err, epoch)
			return
		}
		if s.idle() && !r.staysUp(s) {
			return // what served has ended meanwhile: its next request starts it
		}
	}
	s.mu.Lock()
	if s.retry.epoch != epoch || s.building {
		s.mu.Unlock()
		return
	}
	s.dirty = true // the start a request would take now
	s.mu.Unlock()
	r.startNext(c, s)
}

// startNext starts the next version of s, which was marked dirty, as a request
// would, by xbind's own doing.
func (r *Runner) startNext(c *registry.Component, s *state) {
	ctx, cancel := context.WithTimeout(withCause(context.Background(), tilehist.CauseRetry), 10*time.Minute)
	defer cancel()
	if s.pt != nil {
		_, _ = r.ensureState(ctx, c, s) // as a change of the code starts it again (restartParts)
		return
	}
	_, _ = r.EnsureDeployment(ctx, c, s.dep) // deployment: s's own (the primary's included)
}

// leaveRetryLocked ends s's series with a try pending: s was stopped, or may not
// run now, and no timer starts it then. But the failure is no answer for good
// either, for xbind had not given up: the next request tries, and whoever wakes
// what is to stay up. The caller holds s.mu.
func leaveRetryLocked(s *state) {
	if !s.retry.due.IsZero() && !s.building {
		s.dirty = true
	}
	resetRetryLocked(s)
}

// resetRetryLocked ends s's series: the pending retry, if any, never starts, and
// the next failure begins a new one. The caller holds s.mu.
func resetRetryLocked(s *state) {
	if s.retry.stop != nil {
		s.retry.stop()
	}
	s.retry = startRetry{epoch: s.retry.epoch + 1}
}

// retryInfoLocked is s's pending retry for a status row; nil without one. One
// that goes on for as long as it takes says the last attempt of the three each
// time: every client writes "3 of 3".
func retryInfoLocked(s *state, now time.Time) *StartRetry {
	rt := s.retry
	if rt.due.IsZero() || s.shownLocked() == nil {
		return nil
	}
	in := rt.due.Sub(now)
	if in < 0 {
		in = 0
	}
	return &StartRetry{Attempt: min(rt.n, startRetries), Of: startRetries, At: rt.due.UTC().Format(time.RFC3339), InSec: int64((in + time.Second - 1) / time.Second)}
}

// retryLog appends one line about s's retries to its deployment's log. What a
// person's instance waits for is no line of the tile's.
func (r *Runner) retryLog(s *state, line string) {
	if r.Root == "" || s.pt != nil {
		return
	}
	p := filepath.Join(r.Root, filepath.FromSlash(deploymentLog(s.comp, s.dep)))
	f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o644) // a start wrote it: never created here
	if err != nil {
		return
	}
	fmt.Fprintf(f, "--- %s %s ---\n", line, r.now().UTC().Format(time.RFC3339))
	f.Close()
}
