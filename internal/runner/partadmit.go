package runner

// partadmit.go — who of the people gets an instance, and for how long
// (plans/partitions/03 §A.3, §A.5-§A.6; PD-18, PD-35):
//
//   - Caps. The instances of one tile's people, and of everybody's in the
//     workspace, are limited by the memory they take, or by a number an admin
//     or a tile manager set (PartitionCapsFor): partroom.go. The global
//     instance is a primary and never counts.
//   - Eviction. Where there is no room, an interactive start stops the least
//     recently used partition that isn't in use — no active connection or
//     hold, no interactive request in the last 2 minutes; passive streams
//     don't count — of the same tile, then of the workspace: one, or as many
//     as hold what the start will take. A background start (cron, bus, mail)
//     evicts only one that also holds no passive stream. Where that isn't
//     enough nobody is stopped: an interactive start is refused (sbx.Refuse,
//     the proxy's 503) and a background one deferred (ErrPartitionDeferred:
//     cron retries, mail rings again).
//   - Background cold starts: at most 4 at once workspace-wide, and mail
//     doorbell starts at most 6 a minute per tile.
//   - The idle stop: a user partition with no active connection stops 10
//     minutes after its last non-passive use; nothing starts one at boot or
//     keeps one up (alwaysOn is the global instance's).
//   - One build: a partitioned tile's work tree is built once per change
//     (a build sequence Changed advances) and every instance started for
//     that change reuses it, so N people's starts after a save never race
//     `go build` onto one output path. Checkpoint artifacts are already
//     shared per (tile, checkpoint).

import (
	"bufio"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/sbx"
	"github.com/xbin-dev/xbin/internal/tilehist"
)

const (
	partitionIdleReap     = 10 * time.Minute // a user partition's idle stop (PD-18)
	partitionInUse        = 2 * time.Minute  // an interactive request keeps a partition in use this long
	partitionHandoff      = 30 * time.Second // any start's answer keeps it from eviction until the proxy tracks it
	maxBackgroundStarts   = 4                // background cold starts at once, workspace-wide
	mailStartsPerMinute   = 6                // mail doorbell cold starts per tile per minute
	partitionSwapsPerTile = 4                // blue/green restarts of one tile's partitions at once
)

var (
	// ErrPartitionBusy refuses an interactive start past the caps with no
	// partition to evict; it is an sbx refusal, and the proxy's 503, whose
	// text is the error's: exactly "too many people's instances of <tile>
	// are running; try again shortly" (busyError).
	ErrPartitionBusy = errors.New("partition caps reached")
	// ErrPartitionDeferred defers a background start (cron, bus, mail)
	// that admission can't take now: the delivery waits and retries.
	ErrPartitionDeferred = errors.New("partition start deferred")
)

// partAdmission is the admission bookkeeping; the zero value is ready.
type partAdmission struct {
	mu       sync.Mutex             // taken before r.mu and any state's mu
	reserved map[string]string      // partStateKey → its tile: a cold start admitted, not yet live
	bg       int                    // background cold starts in flight
	mail     map[string][]time.Time // tile → its mail-started cold starts in the last minute
	hits     map[string]CapHit      // tile → the last time its starts met the caps (PartitionCapHits)
	takes    map[string]int64       // tile → what one more was last reckoned at (estimate, partroom.go)
	relieved time.Time              // when somebody was last stopped for want of memory (relieveMemory)
	memTotal atomic.Int64           // bytes; 0 = MemTotal's (tests set it)

	reading sync.Mutex                         // a look at what the instances take (readTakes); taken before mu
	read    func(*instance) (n int64, ok bool) // the tests' in place of the leaf or /proc

	places map[string]chan struct{} // tile, "" for all: holds one for each instance that is starting (startPlace)
}

// CapHit is the last time a tile's people's partitions met the running caps
// (03 §A.5) — bx doctor's "caps hit recently" (06 §7).
type CapHit struct {
	At time.Time
	// Kind of the last one: evicted (another person's idle instance stopped
	// for a start), refused (busy), deferred (a background start waits), or
	// memory: the server was short of it, and an idle instance of the tile
	// stopped for nobody's start (relieveMemory).
	Kind  string
	Count int // since xbind started
}

// noteCapHit records one (a.mu held).
func (a *partAdmission) noteCapHit(tile, kind string, now time.Time) {
	if a.hits == nil {
		a.hits = map[string]CapHit{}
	}
	h := a.hits[tile]
	a.hits[tile] = CapHit{At: now, Kind: kind, Count: h.Count + 1}
}

// PartitionCapHits are the tiles whose people's partitions met the caps
// since xbind started, each's last time.
func (r *Runner) PartitionCapHits() map[string]CapHit {
	a := &r.parts.adm
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make(map[string]CapHit, len(a.hits))
	for t, h := range a.hits {
		out[t] = h
	}
	return out
}

// busyError is ErrPartitionBusy for tile: its text is the 503's, exactly.
type busyError struct{ tile string }

func (e busyError) Error() string {
	return "too many people's instances of " + e.tile + " are running; try again shortly"
}
func (e busyError) Is(target error) bool { return target == ErrPartitionBusy }

// hostMemoryOnce is the memory the budgets derive from (partroom.go): the host's
// MemTotal, or less where xbind's own cgroup (or one above it) caps its
// memory — a container's limit, not the machine's RAM (I2 measures E there).
var hostMemoryOnce = sync.OnceValue(func() int64 {
	return hostMemory("/proc/meminfo", "/proc/self/cgroup", "/sys/fs/cgroup")
})

// hostMemory is min(MemTotal from meminfo, the lowest memory.max on the
// cgroup v2 path of this process from its own node up to the root under
// cgroupRoot); 0 when meminfo can't be read and nothing caps it.
func hostMemory(meminfo, selfCgroup, cgroupRoot string) int64 {
	m := memTotal(meminfo)
	b, err := os.ReadFile(selfCgroup)
	if err != nil {
		return m
	}
	for _, line := range strings.Split(string(b), "\n") {
		rel, ok := strings.CutPrefix(line, "0::")
		if !ok {
			continue
		}
		for dir := filepath.Join(cgroupRoot, filepath.FromSlash(rel)); ; dir = filepath.Dir(dir) {
			if v, err := os.ReadFile(filepath.Join(dir, "memory.max")); err == nil {
				if lim, err := strconv.ParseInt(strings.TrimSpace(string(v)), 10, 64); err == nil && lim > 0 && (m == 0 || lim < m) {
					m = lim
				}
			}
			if len(dir) <= len(cgroupRoot) || dir == filepath.Dir(dir) {
				break
			}
		}
	}
	return m
}

// memTotal is meminfo's MemTotal in bytes; 0 when it can't be read.
func memTotal(meminfo string) int64 {
	f, err := os.Open(meminfo)
	if err != nil {
		return 0
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if rest, ok := strings.CutPrefix(sc.Text(), "MemTotal:"); ok {
			if kb, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimSpace(rest), " kB"), 10, 64); err == nil {
				return kb << 10
			}
		}
	}
	return 0
}

// partitionIdle is how long tile's user partitions sit unused before they
// are stopped: the tile's own (PartitionIdleFor), else the default.
func (r *Runner) partitionIdle(tile string) time.Duration {
	if f := r.PartitionIdleFor; f != nil {
		if d := f(tile); d > 0 {
			return d
		}
	}
	return partitionIdleReap
}

// admitPartition admits a cold start of the user partition at key (03
// §A.5): the background limits, then the caps, evicting what the class
// may. It reserves key until the returned release, so concurrent starts
// count each other.
func (r *Runner) admitPartition(tile, key string, class StartClass) (func(), error) {
	r.readTakes()
	a := &r.parts.adm
	a.mu.Lock()
	defer a.mu.Unlock()
	now := r.now()
	if class != StartInteractive {
		if a.bg >= maxBackgroundStarts {
			return nil, fmt.Errorf("%w: %d background starts of people's partitions already run", ErrPartitionDeferred, a.bg)
		}
		if class == StartMail {
			recent := a.mail[tile][:0]
			for _, t := range a.mail[tile] {
				if now.Sub(t) < time.Minute {
					recent = append(recent, t)
				}
			}
			if a.mail == nil {
				a.mail = map[string][]time.Time{}
			}
			if a.mail[tile] = recent; len(recent) >= mailStartsPerMinute {
				return nil, fmt.Errorf("%w: %s's mail started %d partitions in the last minute", ErrPartitionDeferred, tile, len(recent))
			}
		}
	}
	if err := r.makeRoom(tile, key, class, now); err != nil {
		return nil, err
	}
	if a.reserved == nil {
		a.reserved = map[string]string{}
	}
	a.reserved[key] = tile
	if class != StartInteractive {
		a.bg++
	}
	if class == StartMail {
		a.mail[tile] = append(a.mail[tile], now)
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			a.mu.Lock()
			delete(a.reserved, key)
			if class != StartInteractive {
				a.bg--
			}
			a.mu.Unlock()
		})
	}, nil
}

// makeRoom answers nil when a start of class on tile may be made: there is
// room, or who goes for it was stopped. Callers hold a.mu.
func (r *Runner) makeRoom(tile, key string, class StartClass, now time.Time) error {
	a, caps, l := &r.parts.adm, r.partitionCaps(tile), r.partitionLoad(tile, key, now, class)
	if class == StartWarm {
		if !l.fits(caps.half()) {
			return fmt.Errorf("%w: no room to start one ahead (%d of %s, %d in the workspace)", ErrPartitionDeferred, l.tile.n, tile, l.all.n)
		}
		return nil
	}
	tileN, wsN := l.tile.n, l.all.n
	var out []partCand
	for !l.fits(caps) {
		c, ok := l.next(caps)
		if !ok {
			if class != StartInteractive {
				a.noteCapHit(tile, "deferred", now)
				return fmt.Errorf("%w: people's partitions are at their cap (%d of %s, %d in the workspace)", ErrPartitionDeferred, tileN, tile, wsN)
			}
			a.noteCapHit(tile, "refused", now)
			return sbx.Refuse(busyError{tile})
		}
		out = append(out, c)
	}
	for _, c := range out {
		if !r.putOut(c.s, class) {
			return r.makeRoom(tile, key, class, now) // its person just came back: once more, without it
		}
		a.noteCapHit(tile, "evicted", now)
		slog.Info("partition evicted", "component", c.s.comp, "for", tile, "class", class)
	}
	return nil
}

// quiet: s may go for want of room, for a start of class. Its instance runs
// and isn't in use. Callers hold s.mu.
func (s *state) quiet(class StartClass, now time.Time) bool {
	return s.cur != nil && !s.building && s.active == 0 && now.Sub(s.pt.lastInteractive) >= partitionInUse &&
		now.Sub(s.pt.handoff) >= partitionHandoff && (class == StartInteractive || s.pt.passive == 0)
}

// partLoad is what a start on one tile finds: how many people's instances
// there are and what they take, and who may go for it.
type partLoad struct {
	tile, all    partTally
	est          int64      // what the start is reckoned at
	place        int64      // … and what makes a place for it where there is none
	spare        int64      // what is free beyond what should stay so, less what is spoken for
	mine, others []partCand // not in use, the longest quiet first: of the tile, and of the rest
}

// partCand is an instance that may go.
type partCand struct {
	s     *state
	last  time.Time // when something last asked for it
	takes int64     // what it is reckoned at
	back  int64     // … and of that, what is free as soon as it has ended
}

// fits: the start may be made.
func (l *partLoad) fits(c partCaps) bool {
	if !c.tile.lets(l.tile, l.est, l.place) || !c.all.lets(l.all, l.est, l.place) {
		return false
	}
	if !c.tile.past(l.tile) && !c.all.past(l.all) {
		return true
	}
	return max(l.spare, 0) >= l.est-l.all.freed || l.all.freed >= l.place
}

// next takes the one out of l that goes first: of the tile if there is one —
// the only kind that makes room under the tile's own cap — else of the
// workspace, unless the tile's cap is the one reached.
func (l *partLoad) next(c partCaps) (v partCand, ok bool) {
	switch {
	case len(l.mine) > 0:
		v, l.mine = l.mine[0], l.mine[1:]
		l.tile.n, l.tile.takes, l.tile.freed = l.tile.n-1, l.tile.takes-v.takes, l.tile.freed+v.takes
	case len(l.others) > 0 && c.tile.lets(l.tile, l.est, l.place):
		v, l.others = l.others[0], l.others[1:]
	default:
		return v, false
	}
	l.all.n, l.all.takes, l.all.freed = l.all.n-1, l.all.takes-v.takes, l.all.freed+v.takes
	return v, true
}

// partitionLoad looks at the user partitions running, building or reserved,
// leaving out self, for a start of class on tile. Callers hold a.mu.
func (r *Runner) partitionLoad(tile, self string, now time.Time, class StartClass) *partLoad {
	a := &r.parts.adm
	type part struct {
		partCand
		key         string
		seen, young bool // it was looked at; it hasn't settled
		quiet       bool
	}
	var parts []part
	takes := map[string][]int64{} // tile → what those take that have settled
	for _, s := range r.partStates("") {
		p := part{partCand: partCand{s: s}, key: partStateKey(s.comp, s.dep, s.pt.pkey)}
		if p.key == self {
			continue
		}
		s.mu.Lock()
		live := s.live()
		p.seen, p.young = s.cur != nil && s.pt.takeOf == s.cur, now.Sub(s.pt.since) < partitionSettles
		if p.seen {
			p.takes, p.back = s.pt.takes(), s.pt.held
		}
		p.quiet, p.last = s.quiet(class, now), s.lastReq
		s.mu.Unlock()
		if !live {
			continue
		}
		if p.seen && !p.young {
			takes[s.comp] = append(takes[s.comp], p.takes)
		}
		parts = append(parts, p)
	}
	each := map[string]int64{} // tile → what one more takes
	estimate := func(tile string) int64 {
		if _, ok := each[tile]; !ok {
			each[tile] = a.estimate(tile, takes[tile])
		}
		return each[tile]
	}
	l := &partLoad{est: estimate(tile), spare: math.MaxInt64}
	if l.place = l.est; a.takes[tile] == 0 {
		l.place = 1 // the estimate is a guess: one goes for one, whatever it took
	}
	var coming int64 // what is spoken for and not taken yet
	count := func(of string, n int64) {
		l.all.n, l.all.takes = l.all.n+1, l.all.takes+n
		if of == tile {
			l.tile.n, l.tile.takes = l.tile.n+1, l.tile.takes+n
		}
	}
	counted := map[string]bool{}
	for _, p := range parts {
		counted[p.key] = true
		if has := p.takes; !p.seen || p.young {
			p.takes = max(has, estimate(p.s.comp))
			coming += p.takes - has
		}
		count(p.s.comp, p.takes)
		switch {
		case !p.quiet:
		case p.s.comp == tile:
			l.mine = append(l.mine, p.partCand)
		default:
			l.others = append(l.others, p.partCand)
		}
	}
	for k, t := range a.reserved {
		if k != self && !counted[k] { // a start that went live is counted once
			n := estimate(t)
			coming += n
			count(t, n)
		}
	}
	for _, cs := range [][]partCand{l.mine, l.others} {
		slices.SortStableFunc(cs, func(a, b partCand) int { return a.last.Compare(b.last) })
	}
	if r.MemFree != nil {
		if free, ok := r.MemFree(); ok {
			_, enough := partitionMarks(r.partitionMemory())
			l.spare = free - enough - coming
		}
	}
	return l
}

// reapPartitions stops every user partition idle for partitionIdleReap: a
// running generation with no active connection and no non-passive use
// since (03 §A.6). Its state stays, dirty: the next request starts it. A
// state that ran nothing for as long — reaped, or failed — is forgotten
// with its run dir, unless its failure is sticky (a build's, a crash
// loop's: it answers until the tile's code changes).
func (r *Runner) reapPartitions() {
	now := r.now()
	for _, s := range r.partStates("") {
		idle := r.partitionIdle(s.comp)
		s.mu.Lock()
		inst := s.cur
		if inst == nil && !s.building && s.active == 0 && s.pt.passive == 0 && s.pt.spawning == nil &&
			now.Sub(s.lastReq) > idle && (s.lastErr == nil || s.dirty || !sticky(s.lastErr)) {
			s.mu.Unlock()
			r.stopPart(s, false)
			continue
		}
		if inst == nil || s.building || s.active > 0 || now.Sub(s.lastReq) <= idle {
			s.mu.Unlock()
			continue
		}
		s.setCurLocked(nil)
		s.dirty = true
		r.histStopped(s, tilehist.CauseIdle) // hist.go (D386)
		s.mu.Unlock()
		slog.Info("reaping idle partition", "component", s.comp, "deployment", s.dep)
		if r.Auth != nil {
			r.Auth.RevokeInstance(inst.token)
		}
		go r.stopGen(inst, stopWait)
	}
}

// ---- one build per change (03 §A.3) ----

// partBuilds is the shared work-tree build of partitioned tiles.
type partBuilds struct {
	mu      sync.Mutex
	seq     map[string]uint64       // tile → its build sequence, advanced by every change
	flights map[string]*buildFlight // stateKey(tile, dep) → the latest build
	waves   map[string]int          // tile → restarts of its last change still to come (changedPartitions, followPrimary)
}

// buildFlight is one shared build.
type buildFlight struct {
	seq  uint64
	done chan struct{}
	bin  string
	err  error
}

// nextBuild advances tile's build sequence: the next generation of any of
// its instances builds anew (Changed, a work-tree deploy).
func (r *Runner) nextBuild(tile string) {
	b := &r.parts.builds
	b.mu.Lock()
	if b.seq == nil {
		b.seq = map[string]uint64{}
	}
	b.seq[tile]++
	b.mu.Unlock()
}

// landed: the build finished.
func (f *buildFlight) landed() bool {
	select {
	case <-f.done:
		return true
	default:
		return false
	}
}

// waveAdd counts n restarts of tile's last change in (or, negative, out of)
// its wave: while any is still to come, a start reuses the change's build
// even once it landed.
func (r *Runner) waveAdd(tile string, n int) {
	b := &r.parts.builds
	b.mu.Lock()
	if b.waves == nil {
		b.waves = map[string]int{}
	}
	if b.waves[tile] += n; b.waves[tile] <= 0 {
		delete(b.waves, tile)
	}
	b.mu.Unlock()
}

// buildWorkTree builds the work tree of deployment dep of c from view v:
// the primary's through the tile's shared build while it runs user
// partitions, anything else through buildGen, today's. A start joins the
// latest build of the current sequence while it is in progress, and while
// the restarts of the change it is for are still coming (the wave) — so
// one change builds once however many instances it restarts — and reuses
// its bin, or its error, sticky as today's. Any other start builds anew,
// as the primary's always did (go.work and dependency tiles don't fire a
// change of their own), after the build before it: one `go build` at a
// time onto the tile's one output path. The caller is the state's single
// flight; requests wait for it with their own contexts (ensureState).
func (r *Runner) buildWorkTree(c *registry.Component, dep string, v *registry.Component) (string, error) {
	if _, ok := r.partitionSpec(c.Path); !ok || dep != r.primary(c.Path) {
		return r.buildGen(v)
	}
	b, k := &r.parts.builds, stateKey(c.Path, dep)
	b.mu.Lock()
	seq, prev := b.seq[c.Path], b.flights[k]
	if prev != nil && prev.seq == seq && (!prev.landed() || b.waves[c.Path] > 0) {
		b.mu.Unlock()
		<-prev.done
		return prev.bin, prev.err
	}
	f := &buildFlight{seq: seq, done: make(chan struct{})}
	if b.flights == nil {
		b.flights = map[string]*buildFlight{}
	}
	b.flights[k] = f
	b.mu.Unlock()
	if prev != nil {
		<-prev.done
	}
	f.bin, f.err = r.buildGen(v)
	close(f.done)
	return f.bin, f.err
}

// followPrimary is told deploy p of c — a swap, or a deploy that prepared
// without a generation — ended with err, and answers err: a successful one
// on a partitioned tile's primary moves every person's partition onto what
// it runs now (restartParts), on the build the deploy already made (deploy
// advanced the sequence before it). A deploy of the code a partition
// already runs leaves that one be; a restart restarts them all.
func (r *Runner) followPrimary(c *registry.Component, p *deployPlan, err error) error {
	if err != nil || p.dep != r.primary(c.Path) {
		return err
	}
	if _, ok := r.partitionSpec(c.Path); ok {
		r.restartParts(c, func(inst *instance) bool { return !p.restart && inst.served() == p.code })
	}
	return nil
}
