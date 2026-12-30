package runner

// limits.go — a tile's cgroup leaves: which leaf a backend generation
// starts in, with which caps, and which leaves hit their caps, for the
// workspace's limit alerts. Today a tile has one flat leaf, comp-<CompKey>,
// which every generation shares; a tile that runs a deployment beyond main
// moves to a per-tile parent with a leaf per deployment (07-runtime §10.3),
// so a generation keeps the leaf it started in (instance.leaf), the alerts
// ask for the tile's hits rather than for one leaf, and each hit names the
// deployment whose leaf it is (D127q).

import (
	"strings"

	"github.com/xbin-dev/xbin/internal/cgroup"
	"github.com/xbin-dev/xbin/internal/util"
)

// cgroupOps is what the runner asks of the cgroup manager: *cgroup.Manager,
// or a test's model of the tree (Runner.cgOps).
type cgroupOps interface {
	Enabled() bool
	Limits() cgroup.Limits // the caps installed on it: every leaf's without LimitsFor
	AddLimited(name string, pid int, l cgroup.Limits)
	AddMemLimited(name string, pid int, l cgroup.Limits, memMax int64)
	Remove(name string)
	Usage(name string) (cgroup.Usage, bool)
	AtLimit(name string) (mem, pids int64, ok bool)
	Procs(name string) ([]int, bool)
	TileProcs(compKey string) ([]int, bool)
	TileUsage(compKey string) (cgroup.Usage, bool)
	TileLeaves(compKey string) []cgroup.Leaf
	ReadCaps(name string) (cgroup.Caps, bool)
	OOMKills(name string) int64                // read before Remove: the counter goes with the leaf (oom.go)
	OOMs(name string) int64                    // how often the leaf itself was full (oom.go)
	Resize(name string, l cgroup.Limits) error // a live leaf's memory caps (leafroom.go)
	MaySwap(name string) bool                  // whether what a leaf holds may be swapped out
	Held(name string) (int64, bool)            // what it holds that only a swap could take from it, bytes (together_room.go)
	Taken(name string) (int64, bool)           // the same without what the kernel set aside for it (partroom.go)
}

// cgroups is the runner's cgroup manager; nil without one.
func (r *Runner) cgroups() cgroupOps {
	if r.cgOps != nil {
		return r.cgOps
	}
	if r.Cgroup == nil {
		return nil // never a typed nil in the interface
	}
	return r.Cgroup
}

// chooseLeaf is the leaf a generation of deployment dep of tile starts in,
// chosen once, at its start (07-runtime §10.3). main keeps the flat leaf,
// util.CompKey(tile), while it runs alone: a zero-state or main-only tile
// never gets the per-tile parent, and a record alone changes nothing (D119c).
// Any other deployment starts in its own leaf under the parent, which its
// start creates; main moves in at its first generation after that, while
// its old one drains in the flat leaf. No live process ever moves, and a
// tile whose parent emptied starts main flat again.
func (r *Runner) chooseLeaf(tile, dep string) string {
	key, nested := util.CompKey(tile), false
	if cg := r.cgroups(); cg != nil && dep == util.MainDeployment {
		_, nested = cg.Usage(cgroup.TileNode(key))
	}
	return leafFor(key, dep, nested) // sbx.go: the one leaf rule
}

// joinLeaf puts pid, of the generation of deployment dep of tile that listens
// on sock, into leaf with that deployment's caps: LimitsFor's, which default
// to the tile's and never exceed its ceilings (D127n), with the primary's node
// weighted first (D127q). The leaf's memory is the room of every version that
// lives in it, this one included, written before pid is in it (leafroom.go).
// It answers the generation's place there, which its exit gives back; nil
// without cgroups.
func (r *Runner) joinLeaf(tile, dep, leaf, sock string, pid int) *leafVersion {
	cg := r.cgroups()
	if cg == nil {
		return nil
	}
	l := r.leafLimits(cg, tile, dep)
	v := &leafVersion{pid: pid, mem: max(l.MemMax, 0), high: l.MemHigh}
	if b, isVM := r.vmLeafBytes(sock); isVM {
		v.mem, v.high, v.vm = b, -1, true
	}
	in := r.room.begin(leaf)
	room := r.room.add(in, tile, dep, v)
	u, existed := cg.Usage(leaf)
	if existed && room.MemMax == 0 && u.MemMax > 0 { // a join without a cap leaves the one that is there
		_ = cg.Resize(leaf, room)
	}
	if v.vm {
		cg.AddMemLimited(leaf, pid, l, room.MemMax)
	} else {
		l.MemMax, l.MemHigh = room.MemMax, room.MemHigh
		cg.AddLimited(leaf, pid, l)
	}
	r.oom.joined(leaf, countOOM(cg, leaf), !existed) // oom.go: its kills count from here
	r.room.done(leaf, in)
	// A raise that landed after the limit was read above and before this
	// version was in the leaf's books passed it by (ApplyLimits).
	r.raiseLeaf(cg, tile, dep, leaf)
	return v
}

// leafLimits are deployment dep of tile's caps, one version's, and its node's
// CPU weight: the primary's above the others' (D127q). A flat leaf has no such
// node. Without LimitsFor they are the caps installed on the manager.
func (r *Runner) leafLimits(cg cgroupOps, tile, dep string) cgroup.Limits {
	if r.LimitsFor == nil {
		return cg.Limits()
	}
	l := r.LimitsFor(tile, dep)
	l.NodeWeight = cgroup.DeploymentWeight(dep == r.primary(tile))
	return l
}

// leaveLeaf takes the generation at seat, whose process is gone, out of its
// leaf. The last one's leaf is removed, and then its empty parents; never
// another deployment's (cgroup.Remove). While others live in it the leaf
// stays, with its kill counter, and its cap comes down to their room. That
// runs on its own: it can take the kernel a while, and the exit isn't to be
// told later for it.
// Once xbind is stopping the others too, nothing is lowered under them.
func (r *Runner) leaveLeaf(cg cgroupOps, leaf string, seat *leafVersion) {
	in := r.room.begin(leaf)
	left := r.room.take(in, seat)
	if left == 0 {
		cg.Remove(leaf)
		if _, live := cg.Usage(leaf); !live {
			r.oom.forget(leaf)
		}
	}
	r.room.done(leaf, in)
	if left > 0 && !r.live.isStopping() {
		go r.fitLeaf(cg, leaf, nil)
	}
}

// LimitHit is one leaf of a tile that hit its memory or pids cap: the
// cumulative counters cgroup keeps (memory.events "max", pids.events
// "max"), which the caller compares with the ones it saw last.
type LimitHit struct {
	// Deployment names the deployment whose leaf this is; "" for the flat
	// leaf, which zero-state and main-only tiles keep (D119c).
	Deployment string
	// Leaf is the cgroup leaf's name, the key its counters are tracked by:
	// util.CompKey(tile) for the flat leaf.
	Leaf string
	// Partition: the leaf is a person's partition's (tile-<key>/p-<hash>/,
	// partitionLeaf) — whose it is stays out of alerts (admins see "a
	// person's partition"; plans/partitions/03 §A.9).
	Partition bool
	Mem, Pids int64
	// OOMKills is how many processes the OOM killer took in the leaf
	// since the runner last looked — at an exit or at this poll, one count
	// (oom.go), so a kill is told once; LimitMiB is the memory limit it
	// happened at, the tile's own (0: none, or unread; ownMem). AtLimitTile
	// reads it, and takes it.
	OOMKills, LimitMiB int64
	// Machine: they were for memory that ran out above the leaf (OOMEvent).
	Machine bool
}

// AtLimitTile reports tile's leaves whose limit-hit counters cgroup can
// read, the flat leaf first, with their OOM kills since the runner last
// looked (taken: the next call, or the leaf's exit, counts from here); nil
// without cgroup accounting. A tile with
// only the flat leaf answers it alone, exactly as
// Cgroup.AtLimit(util.CompKey(tile)) does. A tile with the per-tile parent
// answers each leaf beneath it too (and the flat one while main's old
// generation drains there), each naming its deployment (D127q).
func (r *Runner) AtLimitTile(tile string) []LimitHit {
	cg := r.cgroups()
	if cg == nil {
		return nil
	}
	var hits []LimitHit
	node := cgroup.TileNode(util.CompKey(tile))
	for _, l := range cg.TileLeaves(util.CompKey(tile)) {
		if mem, pids, ok := cg.AtLimit(l.Name); ok {
			rest, nested := strings.CutPrefix(l.Name, node)
			kills, limitMiB, machine := r.oomOf(cg, tile, l.Name)
			hits = append(hits, LimitHit{Deployment: l.Deployment, Leaf: l.Name, Partition: nested && strings.HasPrefix(rest, "p-"), Mem: mem, Pids: pids,
				OOMKills: kills, LimitMiB: limitMiB, Machine: machine})
		}
	}
	return hits
}

// ApplyLimits makes a decision on tile's limits take effect (D203,
// plans/tile-limits.md §5), once LimitsFor answers it: every living
// generation that isn't a VM's — every deployment's, every person's
// partition's, one still starting, one draining — has its memory limit raised
// live, and its leaf with it. A lower limit than a living one has waits for
// the next start: a decision never OOM-kills. A state the crash watch's
// breaker stopped, one whose new version was refused for its size under a
// lower limit (tooBig), or restart (a VM's size, which applies at a start;
// "restart now"), restarts the tile's generations as a change does
// (ChangedTile), and each new one joins with the new caps.
func (r *Runner) ApplyLimits(tile string, restart bool) {
	cg := r.cgroups()
	if cg != nil {
		for leaf, dep := range r.room.of(tile) {
			r.raiseLeaf(cg, tile, dep, leaf)
		}
	}
	for _, s := range append(r.allStates(tile), r.partStates(tile)...) {
		s.mu.Lock()
		down, err := s.cur == nil, s.lastErr
		s.mu.Unlock()
		restart = restart || down && crashLooped(err) || r.fitsNow(cg, tile, s.dep, err)
	}
	if !restart || r.Reg == nil {
		return
	}
	if c, ok := r.Reg.Component(tile); ok {
		r.ChangedTile(c)
	}
}

// raiseLeaf gives every generation in leaf, of deployment dep of tile, the
// memory limit of now where it is above what it has; never a VM's (sized to
// its guest) and never down.
func (r *Runner) raiseLeaf(cg cgroupOps, tile, dep, leaf string) {
	if r.LimitsFor == nil {
		return // the manager's caps are set once, at boot
	}
	own := r.leafLimits(cg, tile, dep) // asked with no lock held: it takes the planes'
	r.fitLeaf(cg, leaf, &own)
}

// HostMemory is the memory this host gives xbind, bytes: MemTotal, or less
// where its own cgroup or one above it caps it (a container's limit) — the
// most memory a tile's backend may be granted (D203).
func HostMemory() int64 { return hostMemoryOnce() }

// TileMem is tile's backend memory as the stats sampler last read it
// (bytes; 0 when it hasn't): a tile's usage beside its memory limit
// (D203). Asking keeps the sampler running.
func (r *Runner) TileMem(tile string) int64 {
	r.statsWanted()
	r.stats.mu.Lock()
	defer r.stats.mu.Unlock()
	if ser := r.stats.series[tile]; len(ser) > 0 {
		return ser[len(ser)-1].Mem
	}
	return 0
}

// AppliedMem is the memory cap tile's primary runs with now, MiB, when it
// differs from what its next start gets (LimitsFor): a lower cap waiting
// for that start, since ApplyLimits never cuts a live leaf (D203). 0 when
// the same, or unknown: nothing running, no cgroups, a VM, no cap. It asks
// LimitsFor, so the tile-limits store's lock must not be held.
func (r *Runner) AppliedMem(tile string) int64 {
	cg, s := r.cgroups(), r.existingState(tile)
	if cg == nil || s == nil || r.LimitsFor == nil {
		return 0
	}
	s.mu.Lock()
	inst, dep := s.cur, s.dep
	s.mu.Unlock()
	if inst == nil || inst.leaf == "" {
		return 0
	}
	if _, isVM := r.vmLeafBytes(inst.sock); isVM {
		return 0
	}
	u, ok := cg.Usage(inst.leaf)
	has := r.ownMem(inst.leaf, inst.seat, 0, u.MemMax)
	if !ok || has <= 0 || has == r.leafLimits(cg, tile, dep).MemMax {
		return 0
	}
	return has >> 20
}

// AppliedVM is the size tile's primary's running VM has, when it differs
// from what its next start gets (guestSize with the tile's grant): a size
// that waits for a restart (D203). 0 for each that is the same, or
// unknown. It asks VMGrant: the store's lock must not be held.
func (r *Runner) AppliedVM(tile string) (memMiB, vcpus int) {
	s := r.existingState(tile)
	if s == nil || r.VM == nil || r.Reg == nil {
		return 0, 0
	}
	s.mu.Lock()
	inst := s.cur
	s.mu.Unlock()
	c, ok := r.Reg.Component(tile)
	if inst == nil || !ok {
		return 0, 0
	}
	v, ok := r.vmInfo(inst.sock)
	if !ok {
		return 0, 0
	}
	mem, cpus := guestSize(r.VM.Policy(), c.Manifest.VM, r.vmGrant(tile))
	if v.MemMiB != mem {
		memMiB = v.MemMiB
	}
	if v.VCPUs != cpus {
		vcpus = v.VCPUs
	}
	return memMiB, vcpus
}
