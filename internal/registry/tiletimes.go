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

// savedTimes is the last save the watcher saw in each tile, and each
// tile's save generation.
type savedTimes struct {
	mu sync.Mutex
	at map[string]time.Time
	// gen is the registry-wide count of noted batches when a tile was last
	// in one (SaveGen): never pruned, never reused for another save.
	gen   map[string]uint64
	count uint64
}

// NoteSaved records that files of the tiles at paths were saved, the last
// of them at `at`: NoteSavedAt with one time for all.
func (r *Registry) NoteSaved(paths []string, at time.Time) {
	each := make(map[string]time.Time, len(paths))
	for _, p := range paths {
		each[p] = at
	}
	r.NoteSavedAt(each)
}

// NoteSavedAt records one batch of saves: the tile at each key had files
// saved, the last of them at its time (that tile's own, from the watcher's
// batch: watch.Event.LastOf its paths — not the batch's Last, which another
// tile's later save moves). A tile that is gone keeps its entry until the
// table holds more than twice as many as there are tiles; then the gone
// ones are dropped.
func (r *Registry) NoteSavedAt(each map[string]time.Time) {
	if len(each) == 0 {
		return
	}
	s := &r.saved
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.gen == nil {
		s.gen = map[string]uint64{}
	}
	s.count++
	for p := range each {
		s.gen[p] = s.count
	}
	if s.at == nil {
		s.at = map[string]time.Time{}
	}
	for p, at := range each {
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

// SaveGen is tile's save generation: it changes whenever the watcher's
// save path notes a batch holding the tile (NoteSaved), so whatever is
// computed from a tile's files and kept under it (a native pack, D349)
// is computed again after a save without anything walking the tile.
func (r *Registry) SaveGen(tile string) uint64 {
	s := &r.saved
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gen[tile]
}
