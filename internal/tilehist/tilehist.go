// Package tilehist keeps what a tile did over time (D384, D385, D386): its
// resource use, requests and lifecycle in rollup rings of buckets aligned to
// the wall clock, the marks of its starts and stops with their causes, and
// one bounded table of edges between a tile and its peers. Everything is
// in memory; the 24h and 30d rings, the marks and the edge table are kept
// in .xbin/hist/ (persist.go), read the first time they are needed — never
// at boot, never by listing the directory. Beside the tiles' it keeps the
// whole server's highest values of each day (highs.go).
//
// The proxy counts each request it forwards (Request), the runner reports
// each start and stop with its cause (Mark), and one slow tick samples the
// tiles that have something running while any does (sample.go). Time comes
// from a Clock, so tests drive it.
package tilehist

import (
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/util"
)

// Clock is the store's time: now, and a function run once after d (stop
// cancels it). Real time unless a test puts its own in.
type Clock interface {
	Now() time.Time
	AfterFunc(d time.Duration, f func()) (stop func() bool)
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }
func (realClock) AfterFunc(d time.Duration, f func()) func() bool {
	return time.AfterFunc(d, f).Stop
}

// Mark kinds (D386).
const (
	KindStart = "start"
	KindStop  = "stop"
	KindWake  = "wake" // a start demand caused on a stopped backend
)

// Causes of a start, then of a stop (D386).
const (
	CauseRequest  = "request" // with the caller's peer key
	CauseCron     = "cron"
	CauseBus      = "bus"
	CauseAlwaysOn = "always-on"
	CauseDeploy   = "deploy"
	CauseReload   = "reload"
	CauseRetry    = "retry"
	CauseTerminal = "terminal"
	CauseManual   = "manual"
	CauseIdle     = "idle"
	CauseCrash    = "crash"
	CauseOOM      = "oom"
	CauseStop     = "stop"
)

// Peer keys of callers that aren't tiles (D385). A tile is its path.
const (
	PeerPeople   = "people"
	PeerAgents   = "agents"
	PeerCron     = "cron"
	PeerBus      = "bus"
	PeerXbind    = "xbind"
	PeerInternet = "internet"
	PeerOther    = "other"
)

// MaxMarks is how many marks a tile keeps, the newest.
const MaxMarks = 200

// FlushEvery is the most often a changed history is written.
const FlushEvery = 10 * time.Minute

// MarkRec is one lifecycle mark: when (unix seconds), what, why, and the
// caller's peer key for a start a request caused.
type MarkRec struct {
	T     int64  `json:"t"`
	Kind  string `json:"kind"`
	Cause string `json:"cause"`
	By    string `json:"by,omitempty"`
}

// tile is one tile's history in memory.
type tile struct {
	mu      sync.Mutex
	path    string
	r       rings
	marks   []MarkRec // oldest first, at most MaxMarks
	lastReq int64     // unix seconds of the last request; 0 none
	loaded  bool      // its file was read (or found missing, or damaged)
	dirty   bool      // changed since it was last written
	// running: how many backends its marks say run, since when the tile
	// runs at all, and up to when its active time is counted (sample.go)
	runN     int
	runSince time.Time
	acctAt   time.Time
}

// Store is every tile's history and the edge table.
type Store struct {
	root   string // the workspace; "" keeps nothing on disk
	clock  Clock
	bootAt time.Time

	mu    sync.RWMutex
	tiles map[string]*tile

	edges  edgeTable
	disk   diskState   // persist.go
	samp   sampler     // sample.go
	highs  highs       // the server's daily highs (highs.go)
	minute minuteCount // … one of which is the proxy's busiest minute

	flushArmed atomic.Bool
	closed     atomic.Bool

	// read and write are the store's file access (tests count them).
	read  func(path string) ([]byte, error)
	write func(path string, data []byte) error
	// logged keeps "logged once" per file
	logged sync.Map
}

// New is an empty store for the workspace at root (none: memory only). It
// reads nothing: each file is read the first time it is needed.
func New(root string, clock Clock) *Store {
	if clock == nil {
		clock = realClock{}
	}
	s := &Store{root: root, clock: clock, tiles: map[string]*tile{}}
	s.bootAt = clock.Now()
	s.edges.init()
	s.read = os.ReadFile
	s.write = func(path string, data []byte) error { return fsutil.WriteFileAtomicIn(path, data, 0o600) }
	return s
}

// Now is the store's clock.
func (s *Store) Now() time.Time { return s.clock.Now() }

// tileFor is tile path's history, made (empty, not yet loaded) on first use.
func (s *Store) tileFor(path string) *tile {
	s.mu.RLock()
	t := s.tiles[path]
	s.mu.RUnlock()
	if t != nil {
		return t
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if t = s.tiles[path]; t == nil {
		t = &tile{path: path, r: newRings()}
		s.tiles[path] = t
	}
	return t
}

// existing is tile path's history if it has one in memory.
func (s *Store) existing(path string) *tile {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.tiles[path]
}

// changed marks t (held) dirty and arms the flush.
func (s *Store) changed(t *tile) {
	t.dirty = true
	s.armFlush()
}

// Request counts one call the proxy forwarded to tile's backend: its
// status (5xx = error), how long it took, the body bytes whose length was
// declared, and the edge from the caller's peer key. The hot path: two
// short locks, no allocation once the tile and the edge exist.
func (s *Store) Request(tilePath, peer string, status int, dur time.Duration, bytes int64) {
	if s == nil || tilePath == "" {
		return
	}
	now := s.clock.Now()
	sec := now.Unix()
	isErr := status >= 500
	us := uint64(max(dur.Microseconds(), 0))
	t := s.tileFor(tilePath)
	t.mu.Lock()
	for i := range t.r {
		b := t.r[i].at(sec / t.r[i].step)
		b.req++
		if isErr {
			b.err++
		}
		b.durUs += us
	}
	t.lastReq = sec
	t.dirty = true
	t.mu.Unlock()
	var e uint32
	if isErr {
		e = 1
	}
	s.edges.add(edgeKey{from: peer, to: tilePath, kind: kindAPI}, sec, edgeCounts{req: 1, err: e, bytes: uint64(max(bytes, 0))})
	s.minute.add(sec)
	s.armFlush()
}

// Mark records a lifecycle mark of tile now: a start or a wake counts one
// more backend running (a wake also counts in the wakes series), a stop
// one fewer; the active time is counted up to now first.
func (s *Store) Mark(tilePath, kind, cause, by string) {
	if s == nil || tilePath == "" {
		return
	}
	now := s.clock.Now()
	t := s.tileFor(tilePath)
	t.mu.Lock()
	s.accrue(t, now)
	switch kind {
	case KindStart, KindWake:
		if t.runN == 0 {
			t.runSince, t.acctAt = now, now
		}
		t.runN++
		if kind == KindWake {
			t.r.each(now.Unix(), func(b *bucket) { b.wakes++ })
		}
	case KindStop:
		if t.runN > 0 {
			t.runN--
		}
	}
	t.marks = appendMark(t.marks, MarkRec{T: now.Unix(), Kind: kind, Cause: cause, By: by})
	s.changed(t)
	t.mu.Unlock()
	if kind != KindStop {
		s.Wake() // something runs: the slow tick samples it
	}
}

// MarkSwap records a start that replaced a running generation (blue/green:
// a reload, a deploy): a start mark, the count of running backends as it
// was — the replaced generation's end is part of it.
func (s *Store) MarkSwap(tilePath, cause, by string) {
	if s == nil || tilePath == "" {
		return
	}
	now := s.clock.Now()
	t := s.tileFor(tilePath)
	t.mu.Lock()
	s.accrue(t, now)
	if t.runN == 0 {
		t.runN, t.runSince, t.acctAt = 1, now, now
	}
	t.marks = appendMark(t.marks, MarkRec{T: now.Unix(), Kind: KindStart, Cause: cause, By: by})
	s.changed(t)
	t.mu.Unlock()
	s.Wake()
}

// appendMark adds m, the oldest giving way past MaxMarks.
func appendMark(ms []MarkRec, m MarkRec) []MarkRec {
	if len(ms) >= MaxMarks {
		ms = append(ms[:0], ms[len(ms)-MaxMarks+1:]...)
	}
	return append(ms, m)
}

// Forget is a deleted tile's end here: its history leaves memory, its file
// is removed and every edge to or from it is dropped (D384).
func (s *Store) Forget(tilePath string) {
	if s == nil || tilePath == "" {
		return
	}
	s.mu.Lock()
	delete(s.tiles, tilePath)
	s.mu.Unlock()
	s.samp.forget(tilePath)
	if s.root != "" {
		if err := os.Remove(s.tileFile(tilePath)); err != nil && !os.IsNotExist(err) {
			slog.Warn("tile history: removing a deleted tile's file", "tile", tilePath, "err", err)
		}
	}
	if s.edges.forget(tilePath) {
		s.armFlush()
	}
}

// tileFile is where tile's history is kept.
func (s *Store) tileFile(tilePath string) string {
	return filepath.Join(s.root, ".xbin", "hist", util.CompKey(tilePath)+".bin")
}

// edgesFile is where the edge table (and when xbind was observing) is kept.
func (s *Store) edgesFile() string { return filepath.Join(s.root, ".xbin", "hist", "edges.bin") }

// logOnce logs a damaged or unreadable file once per file.
func (s *Store) logOnce(path string, msg string, args ...any) {
	if _, dup := s.logged.LoadOrStore(path, true); dup {
		return
	}
	slog.Warn(msg, append([]any{"file", path}, args...)...)
}
