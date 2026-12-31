package runner

// capacity.go: what the server's figures (GET /capacity, internal/boot
// capacity.go) ask of the runner: how many people's instances run, and what
// all backends hold.

import (
	"github.com/xbin-dev/xbin/internal/cgroup"
	"github.com/xbin-dev/xbin/internal/util"
)

// PeopleRunning is how many people's instances run now.
func (r *Runner) PeopleRunning() (n int) {
	for _, s := range r.partStates("") {
		if !s.idle() {
			n++
		}
	}
	return n
}

// BackendsHeld is the memory all running backends hold together, bytes, but
// for what the kernel takes back when it needs room: their programs' pages
// and the files they read. It reads a few files for each tile that runs. With
// cgroups it is each running tile's own, whose per-tile node counts every
// deployment's and every person's instance beneath it. Without them it is their
// processes', found in one look at the process table; not heldBy, whose exact
// reading of a process costs some twenty times as much and is for the moment
// tiles go live together.
func (r *Runner) BackendsHeld() (n int64) {
	var insts []*instance
	tiles := map[string]bool{}
	for _, s := range append(r.allStates(""), r.partStates("")...) {
		s.mu.Lock()
		inst := s.cur
		s.mu.Unlock()
		if inst != nil {
			insts = append(insts, inst)
			tiles[s.comp] = true
		}
	}
	if len(insts) == 0 {
		return 0
	}
	cg := r.cgroups()
	if cg == nil || !cg.Enabled() {
		children := procChildren()
		for _, inst := range insts {
			if inst.cmd == nil || inst.cmd.Process == nil {
				continue
			}
			for _, pid := range procDescendants(children, inst.cmd.Process.Pid) {
				n += procAnonBytes(pid)
			}
		}
		return n
	}
	for tile := range tiles {
		key := util.CompKey(tile)
		flat, _ := cg.Held(key)
		node, _ := cg.Held(cgroup.TileNode(key))
		n += flat + node
	}
	return n
}
