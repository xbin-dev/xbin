package broker

// nssweep.go — when the data namespaces are swept (D127t; PD-26). A sweep
// reads what every deployment's and every person's namespace says of itself,
// some files for each, and compares it with who is there to claim it: a crashed
// act becomes partial, a namespace nobody claims is marked, one whose claimant
// is back is cleared, one marked long enough ago is deleted. With thousands of
// people's partitions, or on a network file system, that is too much for each
// saved file, and nothing new comes of it: only a tile, a scope or a
// deployment that came or went, and time, change what a sweep decides. So
// there is one
//
//   - at boot;
//   - after a save, at once, if one of those came or went since the last sweep
//     (SweepMoved, for the watch loop): to ask that, no file is read;
//   - by the clock (StartNamespaceSweeps), once a day; and at its next look, a
//     minute apart, if one of them came or went without a save (a deployment
//     added or removed by the API), or if the last sweep left something over.
//
// Nothing gets lost in between: each sweep asks again who claims what, right
// before it marks, clears or deletes.

import (
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	nsSweepEvery = 24 * time.Hour // for the marks whose time is up (14 and 30 days: a day more or less is none)
	nsSweepLook  = time.Minute    // between two looks at whether something moved
	nsSweepAgain = time.Minute    // after a sweep that left something over; twice as long after each more of them
)

// claimant is a tile as the sweep's rules see it: a deployment's namespace is
// claimed by the scope's member tiles that have a deployment of its name
// (claimants), a person's by the tile at its scope (partitionOrphanEvent).
type claimant struct{ tile, scope, deployments string }

// claimantsNow is every tile as a claimant, sorted by path: from memory.
func (b *Broker) claimantsNow() []claimant {
	comps := b.Reg.Components()
	out := make([]claimant, len(comps))
	for i, c := range comps {
		_, names := b.deploymentsOf(c.Path)
		out[i] = claimant{c.Path, c.Scope, strings.Join(names, " ")}
	}
	return out
}

// nsSweeps is when the namespaces were swept, and for whom.
type nsSweeps struct {
	mu    sync.Mutex // one sweep at a time
	last  time.Time  // when the last one began
	there []claimant // who was there then …
	known bool       // … and what it did needs no second look
	over  int        // how many in a row left something over
	runs  int        // how many there were (tests)

	marked, left atomic.Uint64 // marks set or cleared; namespaces held by an act, or that failed

	ending atomic.Bool // xbind stops: a sweep under way skips the rest
	stop   chan struct{}
	done   chan struct{}
}

// SweepNamespaces reconciles the namespaces on disk with their claimants
// (08-data §9.3; NP-08-14), at boot after the plane's answers are installed,
// and then as said above. A crashed act becomes partial (§8.5); an unclaimed
// namespace is unmounted and marked orphaned, and deleted after nsOrphanGrace
// unless a claimant reappears. main's is never collected; without the plane's
// answers nothing is orphaned. People's partitions go by their own rules
// (partitionns.go).
func (b *Broker) SweepNamespaces() {
	b.sweeps.mu.Lock()
	defer b.sweeps.mu.Unlock()
	b.sweepLocked(time.Now())
}

// SweepMoved sweeps the namespaces if a tile, a scope or a deployment came or
// went since the last sweep: the watch loop's, after each batch of saves. While
// the clock's sweep runs it returns: what moved since that one began is found
// at the clock's next look, and no save waits for it.
func (b *Broker) SweepMoved() {
	if !b.sweeps.mu.TryLock() {
		return
	}
	defer b.sweeps.mu.Unlock()
	if b.claimantsMoved() {
		b.sweepLocked(time.Now())
	}
}

// lookAtNamespaces is the clock's look at now.
func (b *Broker) lookAtNamespaces(now time.Time) {
	s := &b.sweeps
	s.mu.Lock()
	defer s.mu.Unlock()
	wait := nsSweepEvery
	if s.over > 0 {
		wait = min(wait, nsSweepAgain<<min(s.over-1, 16))
	}
	if now.Sub(s.last) >= wait || b.claimantsMoved() {
		b.sweepLocked(now)
	}
}

// claimantsMoved reports whether the last sweep's answers may not hold any
// more. The caller holds sweeps.mu, as sweepLocked's does.
func (b *Broker) claimantsMoved() bool {
	return !b.sweeps.known || !slices.Equal(b.sweeps.there, b.claimantsNow())
}

func (b *Broker) sweepLocked(now time.Time) {
	s := &b.sweeps
	there := b.claimantsNow() // before anything is judged: who comes or goes meanwhile is a difference at the next look
	marked, left := s.marked.Load(), s.left.Load()
	b.eachNamespace(func(id nsID) {
		if s.ending.Load() {
			return
		}
		if err := b.sweepOne(id, now); err != nil {
			s.left.Add(1)
			slog.Warn("namespace sweep", "scope", id.scope, "deployment", id.dep, "err", err)
		}
	})
	b.sweepPartitionNamespaces(now) // user partitions' namespaces, by their own rules (partitionns.go)
	s.runs++
	s.last, s.there = now, there
	// A tile that went and came back while this ran may have been marked in
	// between, and nothing would show: what was marked is looked at once more.
	s.known = s.marked.Load() == marked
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

// StopNamespaceSweeps ends the clock and waits for it: a sweep under way
// finishes the namespace it is at.
func (b *Broker) StopNamespaceSweeps() {
	s := &b.sweeps
	if s.stop == nil {
		return
	}
	s.ending.Store(true)
	close(s.stop)
	<-s.done
	s.stop = nil
}
