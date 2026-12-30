package runner

// partroom.go: how many people's instances there is room for. One tile's
// people may have a quarter of the server's memory together, and everybody's
// half. What counts is what their instances hold now, so a small tile has
// hundreds of people where a large one has twenty.
//
//   - What one takes: the memory of its cgroup leaf that the kernel can't
//     take back (what /proc says where there are no cgroups), partitionOutside,
//     and partitionVolume for each encrypted volume of its own. It is read
//     when somebody is about to start, and stands for partitionTakeStands.
//   - What isn't there yet: an instance that is starting, and one younger than
//     partitionSettles, is reckoned at what others of its tile take
//     (estimate), or at PartitionInstanceEstimate while none was seen.
//   - A start takes more than either for a moment (partitionStarting), so of a
//     crowd that comes at once a few start at a time, and the others wait for
//     their turn (startPlace).
//   - Whoever got in before instances were weighed still does. Up to v0.3.111
//     each counted as 96 MB, and as many as fitted so (partitionLeast), four of
//     a tile and eight in all at least, start whatever they take.
//   - Whoever starts past those needs the memory to be there too: tiles,
//     terminals and VMs may have taken it (partitionMarks).
//   - Who doesn't fit takes the place of the longest quiet: of one, or of as
//     many as take what it will (partadmit.go).
//   - A number that an admin set is a number of people, and none of this
//     applies to it. A tile manager's only lowers what there is: it holds
//     beside the memory, or a tile that was small when it was set could have
//     all of the server's.
//
// And while the server is short of memory, the longest quiet stop by
// themselves (relieveMemory).

import (
	"log/slog"
	"math"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/limits"
)

const (
	// PartitionInstanceEstimate is what an instance is reckoned to take while
	// none of its tile was seen: more than one of the agent template with its
	// two volumes takes in ordinary use.
	PartitionInstanceEstimate = 96 << 20
	// partitionVolume is what an encrypted volume's gocryptfs holds while the
	// volume is in use, its buffers included.
	partitionVolume = 8 << 20
	// partitionOutside is what an instance costs outside its leaf: xbind's
	// connections to it and its relay, the leaf's own books in the kernel.
	partitionOutside = 1 << 20
	// partitionStarting is what a start takes until its sandbox has become the
	// backend, since what sets it up is xbind's own program: 12 MB on a small
	// server, 17 with 64 processors.
	partitionStarting = 16 << 20

	partitionTakeStands = 5 * time.Second  // how long a look at what an instance takes stands
	partitionSettles    = 10 * time.Second // until then a new instance hasn't taken what it will
	partitionLargeFades = 10 * time.Minute // for how long a large one is remembered (estimate)
	partitionLookEvery  = 10 * time.Second // how often memory is looked at, and how long those that were stopped may take to give theirs back
)

// partCap is what limits people's instances of one tile, or everybody's.
type partCap struct {
	least  int   // so many start, whatever they take
	budget int64 // past them, as many as take this together, bytes
	most   int   // and never more than this: a number that was set, else MaxInt
}

// set makes c the number n that an admin set, if one is: so many, and
// whatever they take.
func (c *partCap) set(n int) {
	if n > 0 {
		c.least, c.most = n, n
	}
}

type partCaps struct{ tile, all partCap }

func (c partCaps) half() partCaps { return partCaps{c.tile.half(), c.all.half()} }

// partTally is some people's instances together, as a start sees them.
type partTally struct {
	n     int
	takes int64 // what they are reckoned at
	freed int64 // what those took that go for this start
}

// lets: one more, reckoned at est, may start beside t; place is how much those
// must have taken that go for it.
func (c partCap) lets(t partTally, est, place int64) bool {
	return t.n < c.most && (t.n < c.least || t.takes+est <= c.budget || t.freed >= place)
}

// past: one more is past what starts in any case, so its memory has to be there.
func (c partCap) past(t partTally) bool { return t.n >= c.least }

// heads is how many start for certain, whatever they take.
func (c partCap) heads() int { return min(c.least, c.most) }

// half is c for a start ahead of its person: half of everything.
func (c partCap) half() partCap {
	return partCap{least: max(1, c.least/2), budget: c.budget / 2, most: max(1, c.most/2)}
}

// more is how many more could start beside t while spare is free for them.
func (c partCap) more(t partTally, est, spare int64) int {
	return max(0, min(c.most-t.n, max(c.least-t.n, int(min(c.budget-t.takes, spare)/est))))
}

// partitionLeast is how many people's instances start on a server with total
// memory whatever they take, of one tile and in all: as many as did before
// they were weighed.
func partitionLeast(total int64) (tile, all int) {
	clamp := func(n int64, lo, hi int) int { return max(lo, min(hi, int(n))) }
	return clamp(total/4/PartitionInstanceEstimate, 4, 32), clamp(total/2/PartitionInstanceEstimate, 8, 128)
}

// partitionMemory is the memory the budgets are parts of: the server's, or
// less where a cgroup around xbind caps it; 0: unknown.
func (r *Runner) partitionMemory() int64 {
	if m := r.parts.adm.memTotal.Load(); m > 0 {
		return m
	}
	if f := r.MemTotal; f != nil {
		return f()
	}
	return hostMemoryOnce()
}

// memoryCaps are what the server's memory allows, of any tile and in all.
func (r *Runner) memoryCaps() partCaps {
	total := r.partitionMemory()
	tile, all := partitionLeast(total)
	return partCaps{partCap{tile, total / 4, math.MaxInt}, partCap{all, total / 2, math.MaxInt}}
}

// partitionCaps are what limits a start on tile: that, and the numbers that
// were set.
func (r *Runner) partitionCaps(tile string) partCaps {
	c := r.memoryCaps()
	if f := r.PartitionCapsFor; f != nil {
		mine, all := f(tile)
		c.tile.set(mine)
		c.all.set(all)
	}
	if f := r.PartitionLoweredFor; f != nil {
		if n := f(tile); n > 0 {
			c.tile.most = min(c.tile.most, n)
		}
	}
	return c
}

// partitionMarks are the marks of free memory on a server with total: below
// short it is short of it, and enough is what is worth reaching then. That is
// twice as much, so that a server near the mark doesn't cross it again with
// the next start.
//
// A sixteenth, 128 MB at least and 1 GB at most. What the kernel calls
// available includes the pages of the programs that run, 6 to 11 MB for each
// tile, which it may drop and read again. On a server with 4 GB and thirty
// tiles they are what the last 256 MB consist of. Below that nothing fails at
// first: everything crawls, and then the kernel ends somebody.
func partitionMarks(total int64) (short, enough int64) {
	short = min(max(total/16, 128<<20), 1<<30)
	return short, 2 * short
}

// startsAtOnce is how many people's instances start at the same moment on a
// server with total memory and procs processors: as many as the memory that is
// to stay free carries, and as come up well within their time (healthTimeout),
// at a fifth of a second of one processor each.
func startsAtOnce(total int64, procs int) int {
	_, enough := partitionMarks(total)
	return min(int(enough/partitionStarting), 8*procs)
}

// startPlace waits until an instance of one of tile's people is one of those
// that start at the same moment (startsAtOnce). One tile has three quarters of
// the places, so that one whose backend hangs at its start keeps nobody else's
// waiting. done gives the place to the next. After healthTimeout it is given in
// any case, for a backend may call another before it listens, and then its
// start waits for the other's.
func (r *Runner) startPlace(tile string) (done func()) {
	a := &r.parts.adm
	a.mu.Lock()
	if a.places == nil {
		a.places = map[string]chan struct{}{"": make(chan struct{}, startsAtOnce(r.partitionMemory(), runtime.GOMAXPROCS(0)))}
	}
	all, own := a.places[""], a.places[tile]
	if own == nil {
		own = make(chan struct{}, cap(all)*3/4)
		a.places[tile] = own
	}
	a.mu.Unlock()
	own <- struct{}{}
	all <- struct{}{}
	give := sync.OnceFunc(func() { <-all; <-own })
	stop := r.afterFunc(healthTimeout, give)
	return func() { stop(); give() }
}

// leavePlace gives the place back that s started in (partBegin), if any.
func (s *state) leavePlace() {
	if s.pt != nil && s.pt.leave != nil {
		s.pt.leave()
	}
}

// tileTakes is what a tile's instances were last seen to take.
type tileTakes struct {
	each  int64     // what one more was reckoned at then
	large int64     // what nine of ten took at most
	at    time.Time // and when
}

// estimate is what one more instance of tile is reckoned at. takes is what
// those there take: their average counts, or a recent large one if that is
// more. Large is what nine of ten stay under, and not the largest: one
// person's long conversation would turn everybody else away. Callers hold a.mu.
func (a *partAdmission) estimate(tile string, takes []int64, now time.Time) int64 {
	t := a.takes[tile]
	if len(takes) == 0 {
		if t == nil {
			return PartitionInstanceEstimate
		}
		return t.each
	}
	if t == nil {
		t = &tileTakes{}
		if a.takes == nil {
			a.takes = map[string]*tileTakes{}
		}
		a.takes[tile] = t
	}
	slices.Sort(takes)
	var sum int64
	for _, n := range takes {
		sum += n
	}
	large := takes[(len(takes)*9-1)/10]
	faded := int64(float64(t.large) * max(0, 1-now.Sub(t.at).Seconds()/partitionLargeFades.Seconds()))
	if large >= faded {
		t.large, t.at = large, now
	} else {
		large = faded
	}
	t.each = max(sum/int64(len(takes)), large, partitionOutside)
	return t.each
}

// readTakes brings what people's instances take up to date: of those that
// have settled and weren't looked at lately. Whoever starts meanwhile waits
// for it, and finds it done.
func (r *Runner) readTakes() {
	a := &r.parts.adm
	a.reading.Lock()
	defer a.reading.Unlock()
	now := r.now()
	var due []*state
	var insts []*instance
	for _, s := range r.partStates("") {
		s.mu.Lock()
		if s.cur != nil && now.Sub(s.pt.since) >= partitionSettles && (s.pt.takeOf != s.cur || now.Sub(s.pt.takeAt) >= partitionTakeStands) {
			due, insts = append(due, s), append(insts, s.cur)
		}
		s.mu.Unlock()
	}
	if len(due) == 0 {
		return
	}
	held := r.takesReader()
	for i, s := range due {
		n, ok := held(insts[i])
		if !ok {
			continue // it ended meanwhile, or can't be read: reckoned as before
		}
		s.mu.Lock()
		if s.cur == insts[i] {
			s.pt.held, s.pt.takeAt, s.pt.takeOf = n, now, insts[i]
		}
		s.mu.Unlock()
	}
}

// takes is what a person's instance is reckoned at: what its processes held
// when they were last looked at, and what it costs beside them.
func (p *partInfo) takes() int64 {
	return p.held + partitionOutside + int64(p.volumes)*partitionVolume
}

// takesReader is how what an instance's processes hold is read, bytes: from
// its leaf, else from /proc, whose process tree is read once for all.
func (r *Runner) takesReader() func(*instance) (int64, bool) {
	if f := r.parts.adm.read; f != nil {
		return f
	}
	if cg := r.cgroups(); cg != nil && cg.Enabled() {
		return func(inst *instance) (int64, bool) { return cg.Held(inst.leaf) }
	}
	children := procChildren()
	return func(inst *instance) (int64, bool) {
		n := privateMemIn(children, inst)
		return n, n > 0
	}
}

// PartitionRoom is how many people's instances run, and how many could at
// once as things are now: of one tile and in all. The partitions API, bx and
// the admin console show it.
type PartitionRoom struct {
	Tile, All PartitionRoomOf
	Each      int64 // what one more of the tile is reckoned to take, bytes
}

// PartitionRoomOf is one half of a PartitionRoom.
type PartitionRoomOf struct {
	Running int   // run now, or start
	Fits    int   // those and as many more as there is memory for: what limits them where nobody set a number
	Takes   int64 // what those that run are reckoned to take, bytes
	Budget  int64 // what they may take together
}

// PartitionRoom looks at what there is room for now on tile, "" for a tile
// nothing is known of; everybody's is then of such as run now. A number that
// was set for the tile isn't in it; the workspace's is.
func (r *Runner) PartitionRoom(tile string) PartitionRoom {
	r.readTakes()
	a := &r.parts.adm
	a.mu.Lock()
	defer a.mu.Unlock()
	c, l := r.memoryCaps(), r.partitionLoad(tile, "", r.now(), StartInteractive)
	inAll, each := r.partitionCaps(tile).all.more(l.all, l.est, l.spare), l.est
	if tile == "" && l.all.takes > 0 {
		each = l.all.takes / int64(l.all.n)
	}
	return PartitionRoom{
		Tile: PartitionRoomOf{Running: l.tile.n, Fits: l.tile.n + min(inAll, c.tile.more(l.tile, l.est, l.spare)), Takes: l.tile.takes, Budget: c.tile.budget},
		All:  PartitionRoomOf{Running: l.all.n, Fits: l.all.n + c.all.more(l.all, each, l.spare), Takes: l.all.takes, Budget: c.all.budget},
		Each: l.est,
	}
}

// relieveMemory stops the longest quiet people's instances while the server
// (or the cgroup around xbind) is short of memory, until enough is free. It
// takes only who is not in use, as a start past the caps does, and of those
// only who won't be back at once: whose page isn't open somewhere (it would
// connect again), and whom nothing asked for in the last partitionInUse, a
// cron job of theirs neither. It counts on what their processes held; their
// volumes follow within a minute. What it stopped may take a moment to end, so
// it doesn't do it twice within partitionLookEvery.
func (r *Runner) relieveMemory() {
	if r.MemFree == nil || !r.anyPartition() {
		return
	}
	free, ok := r.MemFree()
	short, enough := partitionMarks(r.partitionMemory())
	if !ok || free >= short {
		return
	}
	r.readTakes()
	a := &r.parts.adm
	a.mu.Lock()
	defer a.mu.Unlock()
	now := r.now()
	if now.Sub(a.relieved) < partitionLookEvery {
		return
	}
	l := r.partitionLoad("", "", now, StartBackground)
	had, n := free, 0
	for _, c := range l.others {
		if free >= enough || now.Sub(c.last) < partitionInUse {
			break
		}
		if !r.putOut(c.s, StartBackground) {
			continue // its person just came back
		}
		a.noteCapHit(c.s.comp, "memory", now)
		free += c.back
		n++
	}
	if n == 0 {
		return
	}
	a.relieved = now
	slog.Warn("memory is short: people's instances that nobody used for the longest were stopped", "instances", n,
		"free", limits.Format(limits.MemMiB, had>>20), "short", limits.Format(limits.MemMiB, short>>20))
}

// anyPartition: a person's instance runs, or did a moment ago.
func (r *Runner) anyPartition() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.parts.table.byKey) > 0
}

// watchMemory looks at the memory for as long as xbind runs.
func (r *Runner) watchMemory() {
	for range time.Tick(partitionLookEvery) {
		r.relieveMemory()
	}
}
