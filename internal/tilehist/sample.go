package tilehist

// sample.go — the slow tick (D384): every 10 s, aligned to the wall clock,
// while anything runs, the source (the runner) reads the cgroup leaves of
// the tiles that have something running and the counters of their relays
// and splicers; the tick turns those cumulative counters into the
// interval's numbers, per source, and adds them to each tile's buckets.
// The tick is a chain of AfterFuncs: a tick re-arms the next only while
// the source says something runs, and a start (Mark, Wake) arms it again.
// Nothing ticks while no tile runs.

import (
	"sync"
	"time"
)

// Tick is the slow tick's period, and the 1h ring's step.
const Tick = 10 * time.Second

// Reading is one source of one tile at the tick: a cgroup leaf (a tile's
// backends, a terminal's, an agent session's, a tile sandbox's) or a
// process tree. Counters are cumulative; Mem and Pids are now.
type Reading struct {
	Tile    string
	Source  string // unique while it runs: what the counters' deltas follow
	CPUUsec int64
	RChar   int64 // bytes read (syscall level, /proc/<pid>/io)
	WChar   int64
	Mem     int64 // bytes
	Pids    int64
}

// NetReading is one egress counter of a tile: its own relay (To
// PeerInternet) or its splice to a provider tile (To the provider's path).
// Cumulative, per source.
type NetReading struct {
	Tile, Source, To string
	Conns, Denied    int64
	Tx, Rx           int64 // bytes out of and into the tile
}

// Snapshot is what the source answers at a tick.
type Snapshot struct {
	Readings []Reading
	Net      []NetReading
	Running  []string // tiles with a backend running now: their active time
	Busy     bool     // anything runs at all: the tick goes on
	// how many backends run, every deployment's and every person's instance,
	// and how many of them are a person's (the server's figures: OnTick's)
	Backends, People int
}

type prevReading struct {
	at time.Time
	Reading
}

type prevNet struct{ NetReading }

type sampler struct {
	mu     sync.Mutex
	source func() Snapshot
	onTick func(now time.Time, snap Snapshot) // SetOnTick
	armed  bool
	stop   func() bool
	prev   map[string]prevReading
	pnet   map[string]prevNet
	ticks  int // how many ticks ran (tests)
}

// SetSource installs what the tick reads (the runner's).
func (s *Store) SetSource(f func() Snapshot) {
	s.samp.mu.Lock()
	s.samp.source = f
	s.samp.mu.Unlock()
}

// SetOnTick installs f, told what each tick read once the tiles' histories
// have it, on the tick's own goroutine, and once more, that nothing runs, as
// the store closes: what else wants a slow clock that stops while nothing
// runs (the server's figures, internal/boot capacity.go).
func (s *Store) SetOnTick(f func(now time.Time, snap Snapshot)) {
	s.samp.mu.Lock()
	s.samp.onTick = f
	s.samp.mu.Unlock()
}

// Wake arms the tick if it isn't: something started.
func (s *Store) Wake() {
	if s == nil || s.closed.Load() {
		return
	}
	s.samp.mu.Lock()
	defer s.samp.mu.Unlock()
	if s.samp.armed || s.samp.source == nil {
		return
	}
	s.armTickLocked()
}

// armTickLocked arms the next tick at the next 10 s boundary.
func (s *Store) armTickLocked() {
	now := s.clock.Now()
	d := Tick - time.Duration(now.UnixNano()%int64(Tick))
	if d < time.Second {
		d += Tick
	}
	s.samp.armed = true
	s.samp.stop = s.clock.AfterFunc(d, s.tick)
}

// Ticks is how many ticks ran (tests).
func (s *Store) Ticks() int {
	s.samp.mu.Lock()
	defer s.samp.mu.Unlock()
	return s.samp.ticks
}

// TickArmed reports whether a tick is waiting (tests).
func (s *Store) TickArmed() bool {
	s.samp.mu.Lock()
	defer s.samp.mu.Unlock()
	return s.samp.armed
}

func (s *Store) tick() {
	s.samp.mu.Lock()
	src, onTick := s.samp.source, s.samp.onTick
	s.samp.armed = false
	s.samp.mu.Unlock()
	if src == nil || s.closed.Load() {
		return
	}
	snap := src()
	now := s.clock.Now()
	s.sampleAt(now, snap)
	if onTick != nil {
		onTick(now, snap)
	}
	s.samp.mu.Lock()
	s.samp.ticks++
	if snap.Busy && !s.samp.armed && !s.closed.Load() {
		s.armTickLocked()
	}
	if !snap.Busy {
		s.samp.prev, s.samp.pnet = nil, nil // nothing runs: the next start counts from its first reading
	}
	s.samp.mu.Unlock()
}

// tileSample is one tile's numbers of one tick.
type tileSample struct {
	cpu        float64 // cores, over the interval
	mem, pids  int64
	ioR, ioW   int64
	tx, rx     int64
	hasReading bool
}

// sampleAt adds snap, taken at now, to the tiles' buckets: the interval's
// numbers go to the bucket the interval ends in (a second before now, so
// a tick on a boundary fills the bucket it measured).
func (s *Store) sampleAt(now time.Time, snap Snapshot) {
	per := map[string]*tileSample{}
	get := func(tile string) *tileSample {
		ts := per[tile]
		if ts == nil {
			ts = &tileSample{}
			per[tile] = ts
		}
		return ts
	}
	s.samp.mu.Lock()
	prev, pnet := s.samp.prev, s.samp.pnet
	next := make(map[string]prevReading, len(snap.Readings))
	nextNet := make(map[string]prevNet, len(snap.Net))
	for _, rd := range snap.Readings {
		key := rd.Tile + "\x00" + rd.Source
		ts := get(rd.Tile)
		ts.hasReading = true
		ts.mem += rd.Mem
		ts.pids += rd.Pids
		if p, ok := prev[key]; ok {
			if dt := now.Sub(p.at).Seconds(); dt > 0 {
				ts.cpu += float64(delta(rd.CPUUsec, p.CPUUsec)) / 1e6 / dt
			}
			ts.ioR += delta(rd.RChar, p.RChar)
			ts.ioW += delta(rd.WChar, p.WChar)
		}
		next[key] = prevReading{at: now, Reading: rd}
	}
	type netDelta struct {
		key edgeKey
		c   edgeCounts
	}
	var edges []netDelta
	for _, nr := range snap.Net {
		key := nr.Tile + "\x00" + nr.Source + "\x00" + nr.To
		if p, ok := pnet[key]; ok {
			tx, rx := delta(nr.Tx, p.Tx), delta(nr.Rx, p.Rx)
			c := edgeCounts{conns: uint32(delta(nr.Conns, p.Conns)), denied: uint32(delta(nr.Denied, p.Denied)), bytes: uint64(tx + rx)}
			ts := get(nr.Tile)
			ts.tx += tx
			ts.rx += rx
			if !c.zero() {
				edges = append(edges, netDelta{edgeKey{from: nr.Tile, to: nr.To, kind: kindEgress}, c})
			}
		} else if nr.Conns > 0 || nr.Denied > 0 || nr.Tx > 0 || nr.Rx > 0 {
			// a source first seen: everything it counted is new since its
			// generation began, at most one tick ago
			c := edgeCounts{conns: uint32(nr.Conns), denied: uint32(nr.Denied), bytes: uint64(nr.Tx + nr.Rx)}
			ts := get(nr.Tile)
			ts.tx += nr.Tx
			ts.rx += nr.Rx
			edges = append(edges, netDelta{edgeKey{from: nr.Tile, to: nr.To, kind: kindEgress}, c})
		}
		nextNet[key] = prevNet{nr}
	}
	s.samp.prev, s.samp.pnet = next, nextNet
	s.samp.mu.Unlock()

	at := now.Add(-time.Second).Unix()
	running := map[string]bool{}
	for _, p := range snap.Running {
		running[p] = true
		get(p)
	}
	// tiles whose marks say they run but the runner says not: their stop
	// was missed; counted up to now and ended
	s.mu.RLock()
	for p, t := range s.tiles {
		if _, ok := per[p]; !ok {
			t.mu.Lock()
			if t.runN > 0 {
				per[p] = &tileSample{}
			}
			t.mu.Unlock()
		}
	}
	s.mu.RUnlock()
	for p, ts := range per {
		t := s.tileFor(p)
		t.mu.Lock()
		switch {
		case running[p] && t.runN == 0: // a start no mark told of
			t.runN, t.runSince, t.acctAt = 1, now, now
		case !running[p] && t.runN > 0:
			s.accrue(t, now)
			t.runN = 0
		default:
			s.accrue(t, now)
		}
		if ts.hasReading || ts.tx != 0 || ts.rx != 0 {
			t.r.each(at, func(b *bucket) {
				if ts.hasReading {
					b.n++
					cpu := float32(ts.cpu)
					b.cpuSum += cpu
					b.cpuMax = max(b.cpuMax, cpu)
					b.memSum += uint64(max(ts.mem, 0))
					b.memMax = max(b.memMax, uint64(max(ts.mem, 0)))
					b.procsMax = max(b.procsMax, uint32(max(ts.pids, 0)))
					b.ioR += uint64(ts.ioR)
					b.ioW += uint64(ts.ioW)
				}
				b.netTx += uint64(ts.tx)
				b.netRx += uint64(ts.rx)
			})
		}
		s.changed(t)
		t.mu.Unlock()
	}
	for _, e := range edges {
		s.edges.add(e.key, at, e.c)
	}
}

// delta is a cumulative counter's growth from was to cur. A counter that
// went back was made anew (a leaf of a restarted backend) or lost a part
// (a process that exited, a leaf removed): the interval counts nothing,
// rather than a spike of what the rest held all along.
func delta(cur, was int64) int64 {
	if cur < was {
		return 0
	}
	return cur - was
}

// accrue counts t's active time from t.acctAt up to now while a backend
// of it runs, split at the 10 s boundaries so every ring's bucket gets its
// part. Called with t.mu held.
func (s *Store) accrue(t *tile, now time.Time) {
	if t.runN <= 0 || !now.After(t.acctAt) {
		if t.runN <= 0 {
			t.acctAt = now
		}
		return
	}
	from := t.acctAt
	if lim := now.Add(-30 * 24 * time.Hour); from.Before(lim) {
		from = lim // a clock jump: no more than a ring holds
	}
	for from.Before(now) {
		edge := time.Unix((from.Unix()/10+1)*10, 0)
		end := now
		if edge.Before(end) {
			end = edge
		}
		ms := uint32(end.Sub(from).Milliseconds())
		sec := from.Unix()
		t.r.each(sec, func(b *bucket) { b.activeMs += ms })
		from = end
	}
	t.acctAt = now
}

// forget drops a deleted tile's previous readings.
func (sp *sampler) forget(tile string) {
	sp.mu.Lock()
	defer sp.mu.Unlock()
	for k, p := range sp.prev {
		if p.Tile == tile {
			delete(sp.prev, k)
		}
	}
	for k, p := range sp.pnet {
		if p.Tile == tile {
			delete(sp.pnet, k)
		}
	}
}
