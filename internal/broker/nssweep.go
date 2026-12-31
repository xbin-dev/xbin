package broker

// nssweep.go — when the data namespaces are swept (D127t; PD-26). A sweep
// reads what every deployment's and every person's namespace says of itself,
// some files for each, and compares it with who is there to claim it: a crashed
// act becomes partial, a namespace nobody claims is marked, one whose claimant
// is back is cleared, one marked long enough ago is deleted. With thousands of
// people's partitions, or on a network file system, that is too much for each
// saved file and for a timer, and nearly always nothing comes of it: only a
// tile, a scope or a deployment that came or went changes what a sweep decides,
// and a mark whose time is up. So there is one
//
//   - at boot;
//   - after a save, at once, if a tile, a scope or a deployment came or went
//     since the last sweep (SweepMoved, for the watch loop);
//   - by the clock (StartNamespaceSweeps), if one of them came or went without a
//     save (a deployment added or removed by the API), if something was left
//     over, and, once a day at most, if a mark's time is up. In a workspace
//     where nothing is marked and nothing moves, the clock sweeps never. It
//     looks every minute, and like a save it reads no file for that.
//
// Nothing gets lost in between: each sweep asks again who claims what, right
// before it marks, clears or deletes. (One thing waits for a sweep with another
// reason, or the next start: somebody new under the id of an account that was
// deleted without a tombstone, by an old xbind or by hand.)

import (
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	nsSweepLook  = time.Minute    // between two looks at whether there is something to sweep for
	nsSweepAgain = time.Minute    // until what a sweep left over is tried again; twice as long after each more of them
	nsSweepRest  = 24 * time.Hour // the longest of those waits, and the shortest between two sweeps for marks whose time is up
)

// claimant is a tile as the sweep's rules see it: a deployment's namespace is
// claimed by the scope's member tiles that have a deployment of its name
// (claimants), a person's by the tile at its scope (partitionOrphanEvent), and
// nothing goes of a paused one until a manager decided, nor of one whose
// deployment record can't be used until it can.
type claimant struct {
	tile, scope, deployments string
	paused, held             bool
}

// claimantsNow is every tile as a claimant, sorted by path: from memory.
func (b *Broker) claimantsNow() []claimant {
	comps := b.Reg.Components()
	out := make([]claimant, len(comps))
	for i, c := range comps {
		_, names := b.deploymentsOf(c.Path)
		mode, _, _ := c.PartitionState()
		out[i] = claimant{c.Path, c.Scope, strings.Join(names, " "), mode.Held(), b.recordHeld(c.Path)}
	}
	return out
}

// nsSweeps is when the namespaces were swept, and for whom.
type nsSweeps struct {
	mu    sync.Mutex  // one sweep at a time
	last  time.Time   // when the last one began
	there []claimant  // who was there then …
	known atomic.Bool // … and since then nothing was marked, cleared or left half done, by it or beside it
	over  int         // how many in a row left something over
	runs  int         // how many there were (tests)

	due  atomic.Int64  // when the time of the first mark is up (Unix nanoseconds); 0: nothing is marked
	left atomic.Uint64 // what an act held, or could not be read or written, while a sweep was at it

	ending atomic.Bool // xbind stops: a sweep under way skips the rest
	stop   chan struct{}
	done   chan struct{}
}

// SweepNamespaces reconciles the namespaces on disk with their claimants
// (08-data §9.3; NP-08-14), at boot after the plane's answers are installed,
// and then as said above. A crashed act becomes partial (§8.5); an unclaimed
// namespace is marked orphaned, and deleted after nsOrphanGrace unless a
// claimant reappears. main's is never collected; without the plane's
// answers nothing is orphaned. People's partitions go by their own rules
// (partitionns.go).
func (b *Broker) SweepNamespaces() {
	b.sweeps.mu.Lock()
	defer b.sweeps.mu.Unlock()
	b.sweepLocked(time.Now())
}

// SweepMoved sweeps the namespaces if a tile, a scope or a deployment came or
// went since the last sweep: the watch loop's, after each batch of saves. While
// another sweep runs it returns: what moved since that one began is found at the
// clock's next look. And one that takes long goes on beside the saves, so that
// none waits for it (sweepBeside).
func (b *Broker) SweepMoved() {
	s := &b.sweeps
	if !s.mu.TryLock() {
		return
	}
	if !b.claimantsMoved() {
		s.mu.Unlock()
		return
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer s.mu.Unlock()
		b.sweepLocked(time.Now())
	}()
	select {
	case <-done:
	case <-time.After(sweepBeside):
	}
}

// sweepBeside is how long the next saves wait for a sweep that one of them
// caused. It reads some files of each person's data: with thousands of them on a
// network file system, or on a slow drive, that is half a minute, in which no
// saved file was reloaded. A variable, for tests.
var sweepBeside = time.Second

// lookAtNamespaces is the clock's look at now.
func (b *Broker) lookAtNamespaces(now time.Time) {
	s := &b.sweeps
	s.mu.Lock()
	defer s.mu.Unlock()
	switch due, rested := s.due.Load(), now.Sub(s.last); {
	case b.claimantsMoved():
	case s.over > 0 && rested >= min(nsSweepRest, nsSweepAgain<<min(s.over-1, 16)): // what was left over
	case rested < nsSweepRest:
		return
	case due != 0 && now.UnixNano() >= due: // a mark's time is up
	default:
		return
	}
	b.sweepLocked(now)
}

// keeps tells the clock of a mark that a sweep found, set at stamp and kept for
// keep. (One whose stamp can't be read is kept for good.)
func (s *nsSweeps) keeps(stamp string, keep time.Duration) {
	since, err := time.Parse(time.RFC3339, stamp)
	if err != nil {
		return
	}
	at := since.Add(keep).UnixNano()
	for {
		if first := s.due.Load(); first != 0 && first <= at || s.due.CompareAndSwap(first, at) {
			return
		}
	}
}

// again asks for a sweep at the next look, or with the next save: a mark was
// set or cleared, which is looked at once more, or an act could not finish.
func (s *nsSweeps) again() { s.known.Store(false) }

// claimantsMoved reports whether the last sweep's answers may not hold any
// more. The caller holds sweeps.mu, as sweepLocked's does.
func (b *Broker) claimantsMoved() bool {
	return !b.sweeps.known.Load() || !slices.Equal(b.sweeps.there, b.claimantsNow())
}

func (b *Broker) sweepLocked(now time.Time) {
	s := &b.sweeps
	if s.ending.Load() {
		return
	}
	there := b.claimantsNow() // before anything is judged: who comes or goes meanwhile is a difference at the next look
	s.due.Store(0)            // each mark that stays says when its time is up (keeps)
	// A tile that went and came back while this runs may be marked in between,
	// and nothing would show: whatever is marked from here on asks for one more.
	s.known.Store(true)
	left := s.left.Load()
	err := b.eachNamespace(func(id nsID) {
		if s.ending.Load() {
			return
		}
		if err := b.sweepOne(id, now); err != nil {
			s.left.Add(1)
			slog.Warn("namespace sweep", "scope", id.scope, "deployment", id.dep, "err", err)
		}
	})
	if err != nil {
		s.left.Add(1)
	}
	b.sweepPartitionNamespaces(now) // user partitions' namespaces, by their own rules (partitionns.go)
	s.runs++
	s.last, s.there = now, there
	if s.left.Load() == left {
		s.over = 0
	} else {
		s.over++
	}
}

// StartNamespaceSweeps starts the clock: once the workspace is served.
func (b *Broker) StartNamespaceSweeps() {
	s := &b.sweeps
	s.stop, s.done = make(chan struct{}), make(chan struct{})
	go func() {
		defer close(s.done)
		look := time.NewTicker(nsSweepLook)
		defer look.Stop()
		for {
			select {
			case <-s.stop:
				return
			case now := <-look.C:
				b.lookAtNamespaces(now)
			}
		}
	}()
}

// sweepEnds is how long the end of xbind waits for a sweep under way. To remove
// all the files of a namespace on a slow drive can take minutes, and the rest of
// that end (backends that save, shells, encrypted homes) has only as long as the
// service manager gives it. What is left of the namespace nobody claims either: a
// later sweep takes it. A variable, for tests.
var sweepEnds = 5 * time.Second

// StopNamespaceSweeps ends the clock and waits for it, for sweepEnds at most: a
// sweep under way, a save's too, finishes the namespace it is at, and none comes
// after it.
func (b *Broker) StopNamespaceSweeps() {
	s := &b.sweeps
	if s.stop == nil {
		return
	}
	s.ending.Store(true)
	close(s.stop)
	over := make(chan struct{})
	go func() {
		<-s.done
		s.mu.Lock() // a save's sweep can go on beside the watch loop
		defer s.mu.Unlock()
		close(over)
	}()
	select {
	case <-over:
	case <-time.After(sweepEnds):
		slog.Warn("data that nobody claims is still being removed as xbind stops: a later sweep takes what is left")
	}
	s.stop = nil
}
