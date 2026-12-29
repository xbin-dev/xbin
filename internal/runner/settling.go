package runner

// settling.go — whether what was saved in a tile is still on its way: a
// build runs, or a save asked for one that hasn't begun or ended. Between a
// save's word and the build it asks for the state still says what the
// version before it said, so who wants to know what became of a save (the
// workspace agent, once its tile agent's turn is over) asks this first.

// askedRebuild counts a rebuild that a save asked for, if it asked for one,
// until ended is called.
func (s *state) askedRebuild(asked bool) (ended func()) {
	if !asked {
		return func() {}
	}
	s.mu.Lock()
	s.asked++
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		s.asked--
		s.mu.Unlock()
	}
}

// Settling reports whether deployment dep of tile is being built or started,
// or is about to be.
func (r *Runner) Settling(tile, dep string) bool {
	s := r.existingStateOf(tile, dep)
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.building || s.asked > 0
}
