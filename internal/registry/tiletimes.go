package registry

// tiletimes.go — when a tile last changed, as the admin console sorts by it
// (D323): the newest of the last save the workspace watcher saw in the tile
// while this xbind runs (kept here, in memory) and the modification times
// the last scan found on its xbin.json and index.html (Component.Modified).
// Nothing here reads the filesystem: the watcher's batches and the scan's
// lookups are made anyway.

import (
	"sync"
	"time"
)

// savedTimes is the last save the watcher saw in each tile.
type savedTimes struct {
	mu sync.Mutex
	at map[string]time.Time
}

// NoteSaved records that files of the tiles at paths were saved, the last
// of them at `at` (the watcher's batch: watch.Event.Last). A tile that is
// gone keeps its entry until the table holds more than twice as many as
// there are tiles; then the gone ones are dropped.
func (r *Registry) NoteSaved(paths []string, at time.Time) {
	if len(paths) == 0 || at.IsZero() {
		return
	}
	s := &r.saved
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.at == nil {
		s.at = map[string]time.Time{}
	}
	for _, p := range paths {
		if at.After(s.at[p]) {
			s.at[p] = at
		}
	}
	r.mu.RLock()
	n := len(r.components)
	if len(s.at) > 2*n+64 {
		for p := range s.at {
			if _, ok := r.components[p]; !ok {
				delete(s.at, p)
			}
		}
	}
	r.mu.RUnlock()
}

// LastChanged is when the tile at c's path last changed as far as xbind
// knows: the newest of the last save the watcher saw in it since xbind
// started and the modification times the last scan found on its xbin.json
// and index.html. Zero: nothing is known.
func (r *Registry) LastChanged(c *Component) time.Time {
	t := c.Modified
	s := &r.saved
	s.mu.Lock()
	if at := s.at[c.Path]; at.After(t) {
		t = at
	}
	s.mu.Unlock()
	return t
}
