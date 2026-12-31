package runner

// hist.go — what the runner tells a tile's history (D384, D386): each start
// and stop of a backend generation with its cause, and the slow tick's
// readings. The hooks only record: what the paths that start and stop
// backends do is unchanged.
//
// A start's cause rides the context of the call that takes the build
// (WithStartCause: the proxy's request, cron and bus deliveries; the
// runner's own reload, always-on, retry) and is kept beside the state until
// install makes the generation current; a deploy's is "deploy". A start
// that demand caused (a request, cron, bus, a terminal) on a deployment
// with no running generation is a wake. A stop is marked where it is
// decided: idle (the reapers), crash or oom (the crash watches), stop
// (Stop, StopAll, a partition's stop), reload and deploy (a generation
// stopped before its successor starts).

import (
	"context"
	"os"
	"strconv"
	"sync"

	"github.com/xbin-dev/xbin/internal/sbx"
	"github.com/xbin-dev/xbin/internal/tilehist"
	"github.com/xbin-dev/xbin/internal/util"
)

type histState struct {
	mu      sync.Mutex
	store   *tilehist.Store
	pending map[*state]pendingStart
	causeOf func(ctx context.Context, tile string) (cause, by string, ok bool)
}

// pendingStart is a build's cause until its generation is installed.
type pendingStart struct {
	cause, by string
	stopped   bool // no generation ran when the build was taken
}

type startCauseKey struct{}

type startCause struct{ cause, by string }

// WithStartCause is ctx carrying why a backend start it causes happens: a
// cause of tilehist's (CauseRequest with the caller's peer key in by,
// CauseCron, CauseBus, CauseManual, …). A start under a context without one
// is a request of xbind's own.
func WithStartCause(ctx context.Context, cause, by string) context.Context {
	return context.WithValue(ctx, startCauseKey{}, startCause{cause, by})
}

// withCause is the runner's own WithStartCause.
func withCause(ctx context.Context, cause string) context.Context {
	return WithStartCause(ctx, cause, "")
}

// SetHistory installs the tile history the runner reports to, and makes
// the runner its slow tick's source (nil: none).
func (r *Runner) SetHistory(h *tilehist.Store) {
	r.hist.mu.Lock()
	r.hist.store = h
	r.hist.mu.Unlock()
	if h != nil {
		h.SetSource(r.histSnapshot)
		r.Sandboxes.SetOnAdd(h.Wake)
	}
}

// SetStartCauseOf installs f, the cause of a start under a context that
// names none with WithStartCause: the proxy's, from the call's principal
// (boot wires it), so a request pays for nothing until it starts a backend.
func (r *Runner) SetStartCauseOf(f func(ctx context.Context, tile string) (cause, by string, ok bool)) {
	r.hist.mu.Lock()
	r.hist.causeOf = f
	r.hist.mu.Unlock()
}

func (r *Runner) histStore() *tilehist.Store {
	r.hist.mu.Lock()
	defer r.hist.mu.Unlock()
	return r.hist.store
}

// histCause keeps ctx's start cause for s, whose build the caller took
// (s.mu held).
func (r *Runner) histCause(ctx context.Context, s *state) {
	if r.histStore() == nil {
		return
	}
	c, ok := ctx.Value(startCauseKey{}).(startCause)
	if !ok {
		r.hist.mu.Lock()
		of := r.hist.causeOf
		r.hist.mu.Unlock()
		if of != nil {
			c.cause, c.by, ok = of(ctx, s.comp)
		}
	}
	if !ok {
		c = startCause{tilehist.CauseRequest, tilehist.PeerXbind}
	}
	r.histPend(s, pendingStart{cause: c.cause, by: c.by, stopped: s.cur == nil})
}

// histDeploying keeps a deploy's cause for s: ctx's when it names one (an
// admin's restart says manual), else deploy.
func (r *Runner) histDeploying(ctx context.Context, s *state) {
	if r.histStore() == nil {
		return
	}
	c, ok := ctx.Value(startCauseKey{}).(startCause)
	if !ok {
		c = startCause{cause: tilehist.CauseDeploy}
	}
	r.histPend(s, pendingStart{cause: c.cause, by: c.by})
}

func (r *Runner) histPend(s *state, p pendingStart) {
	r.hist.mu.Lock()
	if r.hist.pending == nil {
		r.hist.pending = map[*state]pendingStart{}
	}
	r.hist.pending[s] = p
	r.hist.mu.Unlock()
}

// demand reports a cause that is a caller's need, not xbind's own doing.
func demand(cause string) bool {
	switch cause {
	case tilehist.CauseRequest, tilehist.CauseCron, tilehist.CauseBus, tilehist.CauseTerminal:
		return true
	}
	return false
}

// histStarted records that install made a new generation s's current;
// replaced: one ran before it (a swap).
func (r *Runner) histStarted(s *state, deploy, replaced bool) {
	h := r.histStore()
	if h == nil {
		return
	}
	r.hist.mu.Lock()
	p, ok := r.hist.pending[s]
	delete(r.hist.pending, s)
	r.hist.mu.Unlock()
	switch {
	case !ok && deploy:
		p = pendingStart{cause: tilehist.CauseDeploy}
	case !ok:
		p = pendingStart{cause: tilehist.CauseReload}
	}
	if replaced {
		h.MarkSwap(s.comp, p.cause, p.by)
		return
	}
	kind := tilehist.KindStart
	if p.stopped && demand(p.cause) {
		kind = tilehist.KindWake
	}
	h.Mark(s.comp, kind, p.cause, p.by)
}

// histStopped records that s's current generation was stopped for cause.
// Callers may hold s.mu: it reads only s's tile.
func (r *Runner) histStopped(s *state, cause string) {
	if h := r.histStore(); h != nil {
		h.Mark(s.comp, tilehist.KindStop, cause, "")
	}
}

// histCrashed records that inst, s's current generation, exited by itself:
// an OOM kill when the crash watch's mark says one took its leaf (s.mu
// held).
func (r *Runner) histCrashed(s *state, inst *instance) {
	if r.histStore() == nil {
		return
	}
	cause := tilehist.CauseCrash
	if _, ok := r.oom.recent(inst.leaf, r.now()); ok && inst.leaf != "" {
		cause = tilehist.CauseOOM
	}
	r.histStopped(s, cause)
}

// HistRunning reports whether a backend of tile runs now: any deployment's
// or person's partition's current generation.
func (r *Runner) HistRunning(tile string) bool {
	for _, s := range append(r.allStates(tile), r.partStates(tile)...) {
		s.mu.Lock()
		up := s.cur != nil
		s.mu.Unlock()
		if up {
			return true
		}
	}
	return false
}

// HistLimits are the caps tile's primary runs under today, for the charts'
// ceilings: memory (bytes), CPU (cores) and processes; 0 = none or unknown.
func (r *Runner) HistLimits(tile string) (memBytes int64, cpu float64, pids int64) {
	if cg := r.cgroups(); cg == nil || !cg.Enabled() || r.LimitsFor == nil {
		return 0, 0, 0
	}
	l := r.LimitsFor(tile, r.primary(tile))
	if l.CPUMax > 0 {
		cpu = float64(l.CPUMax) / 100000
	}
	return max(l.MemMax, 0), cpu, max(l.PidsMax, 0)
}

// histSnapshot is the slow tick's reading (tilehist.Snapshot): for every
// tile with something running, its backends' cgroup totals (every
// deployment's and person's partition's leaf: the tile's parent) and its
// other sandboxes' own leaves — or, without cgroup delegation, their
// process trees — and each running generation's relay and splice counters.
// In-memory tables only; no listing of the workspace.
func (r *Runner) histSnapshot() tilehist.Snapshot {
	var snap tilehist.Snapshot
	running := map[string]bool{}
	for _, s := range append(r.allStates(""), r.partStates("")...) {
		s.mu.Lock()
		inst := s.cur
		s.mu.Unlock()
		if inst == nil {
			continue
		}
		running[s.comp] = true
		snap.Backends++
		if s.pt != nil {
			snap.People++
		}
		src := inst.sock + "#" + strconv.Itoa(inst.gen)
		if inst.relay != nil {
			st := inst.relay.Stats()
			snap.Net = append(snap.Net, tilehist.NetReading{Tile: s.comp, Source: src, To: tilehist.PeerInternet,
				Conns: st.Allowed, Denied: st.Denied, Tx: st.TxBytes, Rx: st.RxBytes})
		}
		if inst.splicer != nil && inst.provider != "" {
			tx, rx, conns := inst.splicer.Counts()
			snap.Net = append(snap.Net, tilehist.NetReading{Tile: s.comp, Source: src, To: inst.provider, Conns: conns, Tx: tx, Rx: rx})
		}
	}
	for t := range running {
		snap.Running = append(snap.Running, t)
	}
	entries := r.Sandboxes.List(sbx.Filter{})
	snap.Busy = len(running) > 0 || len(entries) > 0
	cgs := r.cgroups()
	cg := cgs != nil && cgs.Enabled()
	var children map[int][]int // one /proc scan a tick, when needed
	tree := func(root int) []int {
		if children == nil {
			children = procChildren()
		}
		return procDescendants(children, root)
	}
	fromProcs := func(tile, source string, pids []int) tilehist.Reading {
		rd := tilehist.Reading{Tile: tile, Source: source, Pids: int64(len(pids))}
		var raw statsRaw
		for _, pid := range pids {
			rd.CPUUsec += procCPUJiffies(pid) * 10000 // USER_HZ=100
			rd.Mem += procRSSBytes(pid)
			addProcIO(&raw, pid)
		}
		rd.RChar, rd.WChar = raw.rch, raw.wch
		return rd
	}
	withIO := func(rd tilehist.Reading, pids []int) tilehist.Reading {
		var raw statsRaw
		for _, pid := range pids {
			addProcIO(&raw, pid)
		}
		rd.RChar, rd.WChar = raw.rch, raw.wch
		return rd
	}
	backends := map[string]bool{}
	for _, e := range entries {
		if e.Kind == sbx.Backend {
			backends[e.Tile] = true
		}
	}
	for t := range running {
		backends[t] = true
	}
	if cg {
		for t := range backends {
			key := util.CompKey(t)
			u, ok := cgs.TileUsage(key)
			if !ok {
				continue
			}
			pids, _ := cgs.TileProcs(key)
			snap.Readings = append(snap.Readings, withIO(tilehist.Reading{Tile: t, Source: "backends", CPUUsec: u.CPUUsec, Mem: u.MemCurrent, Pids: u.PidsCurrent}, pids))
		}
	} else {
		roots := r.backendPids()
		for t := range backends {
			var pids []int
			for _, root := range roots[t] {
				pids = append(pids, tree(root)...)
			}
			if len(pids) > 0 {
				snap.Readings = append(snap.Readings, fromProcs(t, "backends", pids))
			}
		}
	}
	for _, e := range entries {
		if e.Kind == sbx.Backend {
			continue // counted with their tile's backends above
		}
		if len(e.Tiles) > 0 {
			continue // a session on several tiles: its use is none of theirs alone, and is shown with it (GET /sandboxes)
		}
		if e.Leaf != "" && (cg || e.Kind == sbx.Tile) {
			m := r.LeafCgroup(e)
			if u, ok := m.Usage(e.Leaf); ok {
				pids, _ := m.Procs(e.Leaf)
				snap.Readings = append(snap.Readings, withIO(tilehist.Reading{Tile: e.Tile, Source: e.ID, CPUUsec: u.CPUUsec, Mem: u.MemCurrent, Pids: u.PidsCurrent}, pids))
				continue
			}
		}
		if e.PID > 0 {
			if _, err := os.Stat("/proc/" + strconv.Itoa(e.PID)); err == nil {
				snap.Readings = append(snap.Readings, fromProcs(e.Tile, e.ID, tree(e.PID)))
			}
		}
	}
	r.RefusedNext(RefusedNextEvery) // refusednext.go: a look now and then, for the log and an alert
	return snap
}
