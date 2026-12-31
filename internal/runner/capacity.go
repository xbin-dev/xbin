package runner

// capacity.go: what the server's figures (GET /capacity, internal/boot
// capacity.go) ask of the runner: how many people's instances run, and what
// all backends hold.

// PeopleRunning is how many people's instances run now.
func (r *Runner) PeopleRunning() (n int) {
	for _, s := range r.partStates("") {
		if !s.idle() {
			n++
		}
	}
	return n
}

// BackendsHeld is the memory all running backends hold together, bytes
// (heldBy). It reads a file for each.
func (r *Runner) BackendsHeld() int64 {
	var insts []*instance
	for _, s := range append(r.allStates(""), r.partStates("")...) {
		s.mu.Lock()
		if s.cur != nil {
			insts = append(insts, s.cur)
		}
		s.mu.Unlock()
	}
	return r.heldBy(insts)
}
