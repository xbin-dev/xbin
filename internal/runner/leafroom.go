package runner

// leafroom.go — the memory a backend's leaf may hold while more than one of
// its versions lives. A new version starts beside the one that serves, and
// the one it replaces stays until its answers are over (lingerFor, then
// drainDeadline at most); all of them are in one cgroup leaf. With one
// version's memory.max on it, a tile that uses more than half of its limit
// is over it for that time: with swap it crawls, without swap the kernel
// kills one of them, and it chooses which.
//
// So a leaf's memory.max is the sum of what each version living in it may
// have for itself. It is written before a version joins and again once one is
// gone, by the two calls every version passes: joinLeaf at its start, noteExit
// when its process has ended, whatever ended it. What a version may have for
// itself is the tile's memory limit, the number people set and see: whoever
// shows or tells a limit asks ownMem, never the leaf.

import (
	"cmp"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/xbin-dev/xbin/internal/cgroup"
	"github.com/xbin-dev/xbin/internal/limits"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/sbx"
)

// roomVersions is how many versions a leaf's cap adds up at most. Starts wait
// for each other but not for a drain, so a tile saved again and again while
// it streams has more than two alive for a while. Without a bound a tile
// could take many times its limit from the machine by saving itself; past it
// the versions share the room of three.
const roomVersions = 3

// leafRoom is which versions live in which of the runner's leaves (the zero
// value is ready).
type leafRoom struct {
	mu     sync.Mutex // the map and every leaf's versions; never held over a write
	leaves map[string]*leafVersions
	// held is a test's: what a generation's processes hold (privateMem)
	held func(inst *instance) int64
}

type leafVersions struct {
	// writing is held from a change of versions to the end of the write it
	// asks for, so the last write is the newest sum. It is each leaf's own:
	// many kernels reclaim what is above a lowered cap before the write
	// returns, which can take seconds (newer ones at the next allocation).
	writing sync.Mutex
	users   int // who holds writing or waits for it: the entry stays for them

	tile, dep string
	versions  []*leafVersion // in the order they joined
	wrote     cgroup.Limits  // memory.max and memory.high as last written
}

// leafVersion is one living generation's place in its leaf (instance.seat) and
// what it may have for itself. The place is its name in these books: a number
// or a socket's path can come again while the one that had it still ends.
type leafVersion struct {
	pid       int
	mem, high int64 // memory.max and memory.high, bytes; 0 = none
	vm        bool
}

// sumRoom is the cap of a leaf these versions live in: MemMax 0 when one of
// them has no limit. A soft ceiling (memory.high), where every one has one, is
// added up the same way. A VM's guest holds its memory by design, so its leaf
// keeps room for two also while it is alone.
func sumRoom(vs []*leafVersion) cgroup.Limits {
	if slices.ContainsFunc(vs, func(v *leafVersion) bool { return v.mem <= 0 }) {
		return cgroup.Limits{}
	}
	vs = slices.SortedStableFunc(slices.Values(vs), func(a, b *leafVersion) int { return cmp.Compare(b.mem, a.mem) })
	vs = vs[:min(len(vs), roomVersions)]
	var room cgroup.Limits
	for _, v := range vs {
		room.MemMax += v.mem
		room.MemHigh += max(v.high, 0)
	}
	if slices.ContainsFunc(vs, func(v *leafVersion) bool { return v.high <= 0 }) {
		room.MemHigh = 0
	}
	for _, v := range vs {
		if v.vm {
			room.MemMax = max(room.MemMax, 2*v.mem)
		}
	}
	return room
}

// begin takes leaf's entry, made when missing, to change it; done gives it
// back, and drops it once nothing lives there and nobody waits.
func (o *leafRoom) begin(leaf string) *leafVersions {
	o.mu.Lock()
	if o.leaves == nil {
		o.leaves = map[string]*leafVersions{}
	}
	l := o.leaves[leaf]
	if l == nil {
		l = &leafVersions{}
		o.leaves[leaf] = l
	}
	l.users++
	o.mu.Unlock()
	l.writing.Lock()
	return l
}

func (o *leafRoom) done(leaf string, l *leafVersions) {
	l.writing.Unlock()
	o.mu.Lock()
	defer o.mu.Unlock()
	if l.users--; l.users == 0 && len(l.versions) == 0 {
		delete(o.leaves, leaf)
	}
}

// add puts v into l, of deployment dep of tile, and answers the leaf's room
// with it.
func (o *leafRoom) add(l *leafVersions, tile, dep string, v *leafVersion) cgroup.Limits {
	o.mu.Lock()
	defer o.mu.Unlock()
	l.tile, l.dep = tile, dep
	l.versions = append(l.versions, v)
	l.wrote = sumRoom(l.versions)
	return l.wrote
}

// take takes v out of l and answers how many live on.
func (o *leafRoom) take(l *leafVersions, v *leafVersion) int {
	o.mu.Lock()
	defer o.mu.Unlock()
	l.versions = slices.DeleteFunc(l.versions, func(o *leafVersion) bool { return o == v })
	return len(l.versions)
}

// of lists the leaves deployments of tile have versions in, each with its
// deployment.
func (o *leafRoom) of(tile string) map[string]string {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := map[string]string{}
	for leaf, l := range o.leaves {
		if l.tile == tile && len(l.versions) > 0 {
			out[leaf] = l.dep
		}
	}
	return out
}

// raise gives every version in l but a VM's (its guest has the size it
// started with) limit own where that is more than it has.
func (o *leafRoom) raise(l *leafVersions, own cgroup.Limits) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, v := range l.versions {
		if !v.vm && v.mem > 0 && (own.MemMax <= 0 || own.MemMax > v.mem) {
			v.mem, v.high = max(own.MemMax, 0), own.MemHigh
		}
	}
}

// own is the limit of the version of leaf that seat or pid names, or of the
// one longest in it; ok=false when the runner has none there. A VM's is what
// its leaf has while it is alone.
func (o *leafRoom) own(leaf string, seat *leafVersion, pid int) (mem int64, ok bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	l := o.leaves[leaf]
	if l == nil || len(l.versions) == 0 {
		return 0, false
	}
	i := slices.IndexFunc(l.versions, func(v *leafVersion) bool { return v == seat || pid > 0 && v.pid == pid })
	v := l.versions[max(i, 0)]
	if v.vm {
		return 2 * v.mem, true
	}
	return v.mem, true
}

// fitLeaf writes leaf's cap when it isn't what the versions living there add
// up to: one is gone, or was given more. Lowered below what they hold, it
// makes the kernel reclaim, at once or when they next allocate, and kill when
// that isn't enough: a version left alone that outgrew the tile's limit while
// there was room for more ends as it would have without it, and its exit
// tells of the kill.
func (r *Runner) fitLeaf(cg cgroupOps, leaf string, own *cgroup.Limits) {
	l := r.room.begin(leaf)
	defer r.room.done(leaf, l)
	if own != nil {
		r.room.raise(l, *own)
	}
	r.room.mu.Lock()
	room, n := sumRoom(l.versions), len(l.versions)
	r.room.mu.Unlock()
	if n == 0 || room == l.wrote {
		return
	}
	if err := cg.Resize(leaf, room); err != nil {
		slog.Warn("a backend's memory cap couldn't be changed", "component", l.tile, "deployment", l.dep, "leaf", leaf, "versions", n, "err", err)
		return
	}
	l.wrote = room
}

// tooBigError is a new version stopped before it served anybody: it holds
// more than the tile's memory limit.
type tooBigError struct {
	tile      string
	own, held int64 // its limit and what it held, bytes
}

func (e *tooBigError) Error() string {
	return fmt.Sprintf("it needs more memory than the tile may have: %s before it answers anybody, and the tile's memory limit is %s%s",
		limits.Format(limits.MemMiB, e.heldMiB()), limits.Format(limits.MemMiB, e.own>>20), raiseWords(e.tile))
}

// heldMiB is held in whole MiB, never the limit's own number.
func (e *tooBigError) heldMiB() int64 { return (e.held + 1<<20 - 1) >> 20 }

// tooBig refuses a new version, up beside old, which serves, that already
// holds more than its own limit: it lives by the other's room, and would be
// killed once that is gone, with nobody left to serve. Refused, old goes on,
// as it does under one shared limit, where the kernel ends the larger. Where
// old serves nobody any more (crashed, stopped) there is nothing to save: the
// new one is the kernel's to judge, as one that starts alone is.
// Only what is certain counts: memory that can't be reclaimed, on a host that
// can't swap it out. Elsewhere it would live, slowly, and is let through; a
// VM's guest has its size.
func (r *Runner) tooBig(c *registry.Component, inst, old *instance) error {
	cg := r.cgroups()
	if cg == nil || inst.seat == nil || inst.seat.vm || old == nil || old.leaf != inst.leaf || old.retired.Load() || !alive(old) {
		return nil
	}
	own, _ := r.room.own(inst.leaf, inst.seat, 0)
	if u, _ := cg.Usage(inst.leaf); own <= 0 || u.MemCurrent <= own || cg.MaySwap(inst.leaf) {
		return nil
	}
	held := r.room.held
	if held == nil {
		held = privateMem
	}
	if n := held(inst); n > own {
		return &tooBigError{tile: c.Path, own: own, held: n}
	}
	return nil
}

// tellTooBig tells the limits plane of a version tooBig refused, as of a kill
// at the tile's limit: the approvers are asked to raise it.
func (r *Runner) tellTooBig(c *registry.Component, inst *instance, e *tooBigError) {
	if f := r.OnOOM; f != nil {
		f(OOMEvent{Tile: c.Path, Deployment: r.viewDeployment(c), Partition: c.Partition != "", Gen: inst.gen, LimitMiB: e.own >> 20, HeldMiB: e.heldMiB()})
	}
}

// fitsNow reports whether err refused a version of deployment dep of tile for
// its size (tooBig) and the limit has grown since. It asks LimitsFor: no
// state's lock may be held.
func (r *Runner) fitsNow(cg cgroupOps, tile, dep string, err error) bool {
	var e *tooBigError
	if cg == nil || !errors.As(err, &e) {
		return false
	}
	now := r.leafLimits(cg, tile, dep).MemMax
	return now <= 0 || now > e.own
}

// privateMem is what inst's processes hold in memory only a swap could take
// from them, bytes. A page that forked processes share counts once
// (Pss_Anon), one they gave back but still have (LazyFree) not at all, and a
// process that can't be read as nothing.
func privateMem(inst *instance) int64 { return privateMemIn(procChildren(), inst) }

func privateMemIn(children map[int][]int, inst *instance) int64 {
	if inst.cmd == nil || inst.cmd.Process == nil {
		return 0
	}
	var n int64
	for _, pid := range procDescendants(children, inst.cmd.Process.Pid) {
		b, _ := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/smaps_rollup")
		n += max(0, kibOf(b, "Pss_Anon")-kibOf(b, "LazyFree")) << 10
	}
	return n
}

// kibOf is field's number in a /proc file of "Field:   123 kB" lines.
func kibOf(b []byte, field string) (kib int64) {
	_, rest, _ := strings.Cut(string(b), "\n"+field+":")
	_, _ = fmt.Sscan(rest, &kib)
	return kib
}

// ownMem is the memory limit to show and tell for the generation of leaf that
// seat or pid names (nil and 0: for the leaf), whose memory.max reads has: the
// tile's own. has itself where the kernel holds the leaf to nothing, or the
// runner put no version there.
func (r *Runner) ownMem(leaf string, seat *leafVersion, pid int, has int64) int64 {
	if mem, ok := r.room.own(leaf, seat, pid); ok && mem > 0 && has > 0 {
		return mem
	}
	return has
}

// LeafCaps reads what e's cgroup leaf holds it to, a backend's memory as the
// tile's own limit (ownMem); ok=false without a leaf.
func (r *Runner) LeafCaps(e sbx.Entry) (cgroup.Caps, bool) {
	if e.Kind != sbx.Backend {
		return r.LeafCgroup(e).ReadCaps(e.Leaf)
	}
	cg := r.cgroups()
	if cg == nil {
		return cgroup.Caps{}, false
	}
	c, ok := cg.ReadCaps(e.Leaf)
	c.MemMax = r.ownMem(e.Leaf, nil, e.PID, c.MemMax)
	return c, ok
}
