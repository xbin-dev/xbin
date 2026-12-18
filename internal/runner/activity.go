package runner

// activity.go — what a test reads to know the runner has nothing left that
// a change asked of it (internal/boot's end-to-end tests wait on it instead
// of sleeping): a build under way on any deployment's state, or a rebuild a
// save asked for (Changed, ChangedSaved, ChangedDeployment) whose goroutine
// has not ended. Nothing of xbind's own reads it.

import (
	"sync/atomic"
)

// activity is the runner's part of Activity.
type activity struct {
	bg  atomic.Int64  // rebuilds a change started in the background, not ended
	seq atomic.Uint64 // moves with each build taken or settled, each background rebuild started or ended
}

// Activity reports whether a build runs on any deployment of any tile, or a
// rebuild a change asked for has not ended, and a count that moves with each
// of those starting and ending: two reads with the same count, not busy, saw
// no build in between. People's partitions are not counted.
func (r *Runner) Activity() (busy bool, seq uint64) {
	seq = r.act.seq.Load()
	if r.act.bg.Load() > 0 {
		return true, seq
	}
	for _, s := range r.allStates("") {
		s.mu.Lock()
		b := s.building
		s.mu.Unlock()
		if b {
			return true, seq
		}
	}
	return false, seq
}

// background runs a rebuild a change asked for, counted (Activity).
func (r *Runner) background(f func()) {
	r.act.bg.Add(1)
	r.act.seq.Add(1)
	go func() {
		defer func() {
			r.act.seq.Add(1)
			r.act.bg.Add(-1)
		}()
		f()
	}()
}

// moved counts a build taken or settled (Activity).
func (r *Runner) moved() { r.act.seq.Add(1) }
