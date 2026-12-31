package runner

// together_room.go — a group in a machine without room for it. Tiles that
// take over together all run twice until the last of them is up: for that
// long they hold as much memory again as they hold now. Where that isn't
// there the kernel would end some of them, new or old, whichever it finds
// (internal/sandbox/oomscore_linux.go: never xbind). So there they take over
// one after the other, as they would after saves without a session. All are
// compiled first, as ever. Then one starts, takes over as soon as it is up,
// and is told of; the next starts once the version it replaced has ended.

import (
	"log/slog"

	"github.com/xbin-dev/xbin/internal/limits"
)

// tight says that what states hold now isn't free once more. cs are their
// changes; a state may be nil.
func (r *Runner) tight(cs []Change, states []*state) bool {
	if r.MemFree == nil {
		return false
	}
	var twice []*instance
	for i, s := range states {
		if s == nil {
			continue
		}
		s.mu.Lock()
		inst := s.cur
		s.mu.Unlock()
		if inst != nil && !((r.wantsVM(cs[i].C) || r.isVM(inst)) && r.namesFiles(cs[i].C)) { // (else it ends first: makeWay)
			twice = append(twice, inst)
		}
	}
	if len(twice) < 2 { // one alone runs twice after any save
		return false
	}
	free, ok := r.MemFree()
	if !ok {
		return false
	}
	need := r.heldBy(twice)
	if need <= free {
		return false
	}
	slog.Info("several tiles take over one after the other: together they would need more memory than is free", "tiles", len(twice), "need", limits.Format(limits.MemMiB, need>>20), "free", limits.Format(limits.MemMiB, free>>20))
	return true
}

// heldBy is the memory insts hold together, bytes, but for what the kernel
// can take back without a swap. What can't be read counts as nothing.
func (r *Runner) heldBy(insts []*instance) (n int64) {
	held := r.heldReader()
	for _, inst := range insts {
		m, _ := held(inst)
		n += m
	}
	return n
}

// heldReader is how what an instance's processes hold is read, bytes: from its
// leaf, else from /proc, whose process tree is read once for all.
func (r *Runner) heldReader() func(*instance) (int64, bool) {
	if cg := r.cgroups(); cg != nil && cg.Enabled() {
		return func(inst *instance) (int64, bool) { return cg.Held(inst.leaf) }
	}
	held := r.room.held
	if held == nil {
		children := procChildren()
		held = func(inst *instance) int64 { return privateMemIn(children, inst) }
	}
	return func(inst *instance) (int64, bool) { n := held(inst); return n, n > 0 }
}

func (t *together) isTight(g *group) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return g.root().tight
}

// passes says that m, which is up, takes over whatever the others do.
func (t *together) passes(m *groupMember) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	g := m.g.root()
	g.took = g.took || g.tight
	return g.tight
}

// loneTurn is the turn of the one that may start, whichever group it is of.
func (t *together) loneTurn() chan struct{} {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.lone == nil {
		t.lone = make(chan struct{}, 1)
	}
	return t.lone
}

// keepLone keeps the turn that done ends for longer than s's start: until the
// version it replaces has ended (stopReplaced), it was stopped itself
// (stopGen), or it didn't start (notStarted).
func (s *state) keepLone(done func()) (turnOver func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tog.lone = done
	return func() {}
}

// letNext ends inst's turn, if it has one.
func (inst *instance) letNext() {
	if done := inst.lone.Load(); done != nil {
		(*done)()
	}
}
