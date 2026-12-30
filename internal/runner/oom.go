package runner

// oom.go — what a backend leaf's OOM kills leave behind (D203,
// plans/tile-limits.md §6): the kernel's oom_kill counter goes with the
// leaf, so an exiting generation reads it before its leaf may go
// (noteExit); its backend log says so; the crash watch's breaker names the
// cap and how to raise it; and the limits plane hears of it (OnOOM) as a
// hit at the tile's memory cap. A live leaf's kills (a child the killer
// took while the backend kept serving) are read by the limit alerts
// through AtLimitTile, against the same count, so each kill is told once.
//
// The kernel also ends a backend when memory runs out above its leaf, in the
// machine or in the cgroup xbind and its sandboxes are in: a backend rather
// than xbind (internal/sandbox/oomscore_linux.go). Then the leaf's own limit
// has nothing to do with it (Machine), and nobody is told to raise that.

import (
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/limits"
	"github.com/xbin-dev/xbin/internal/registry"
)

// LimitHooks are the tile-limits plane's, installed at boot
// (stepTileLimits); each nil-safe (Runner embeds them).
type LimitHooks struct {
	// OnOOM is told of an exited generation whose leaf the OOM killer took
	// processes in since the runner last looked, and of a new version refused
	// for its size (OOMEvent). It runs on the exit's goroutine before the
	// crash watch sees the exit, or on the start's: it must not block.
	OnOOM func(OOMEvent)
	// VMGrant is what decisions raise tile's VM backend to (vmMemMiB,
	// vmVCPUs; 0 = nothing raised): a guest's ceiling is the larger of the
	// policy's and the grant, which the manifest's "vm" sizes lower as
	// before (guestSize).
	VMGrant func(tile string) (memMiB, vcpus int)
	// MemFree is the memory that new processes in sandboxes can still have,
	// bytes: the machine's, within the limits of the cgroups xbind is in.
	// ok false: it can't be read (together_room.go).
	MemFree func() (n int64, ok bool)
	// MemTotal is all the memory of the machine MemFree is of, bytes, of
	// which people's instances may have a part (partroom.go). nil: HostMemory.
	MemTotal func() int64
}

// OOMEvent is a backend generation that met the tile's memory limit: one
// exit after the OOM killer took processes in its leaf, or a new version
// stopped because it holds more than the limit before it serves (tooBig).
type OOMEvent struct {
	Tile       string
	Deployment string // its deployment's name ("main" included)
	Partition  bool   // a person's partition's: who stays out of every alert (03 §A.9)
	Gen        int
	Kills      int64 // processes killed since the runner last looked
	LimitMiB   int64 // the tile's memory limit it ran with (ownMem); 0 when it had none or it couldn't be read
	HeldMiB    int64 // what a version stopped for its size held, with Kills 0; 0 for a kill
	Machine    bool  // the memory of the machine, or of xbind's cgroup, ran out: the tile may well have been far below its limit
}

// oomState is the runner's view of its leaves' oom_kill counters.
type oomState struct {
	mu sync.Mutex
	// seen is each leaf's counter as last read: an exit and the alerts'
	// poll take their deltas from it, so a kill is told once. A leaf the
	// runner made fresh starts at its own count; one it found (blue/green's
	// second generation, a leftover of an earlier xbind) keeps the count it
	// had or starts at the count it has, never reporting the past.
	seen map[string]oomCount
	// marks are each leaf's latest kill, which the crash watch's breaker
	// names; they outlive the leaf.
	marks map[string]oomMark
}

type oomMark struct {
	at       time.Time
	limitMiB int64
	machine  bool // OOMEvent.Machine
}

// oomCount is what a leaf's counters read: the processes the OOM killer took
// in it, and how often the leaf itself was full.
type oomCount struct{ kills, full int64 }

func countOOM(cg cgroupOps, leaf string) oomCount {
	return oomCount{kills: cg.OOMKills(leaf), full: cg.OOMs(leaf)}
}

// oomWindow is how recent a kill must be for a crash loop to name it: the
// breaker's own window.
const oomWindow = crashWindow * time.Duration(crashLimit)

// joined records a generation joining leaf, whose counters read now: a fresh
// leaf, or one the runner hasn't tracked, starts there.
func (o *oomState) joined(leaf string, now oomCount, fresh bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.seen == nil {
		o.seen = map[string]oomCount{}
	}
	if _, ok := o.seen[leaf]; fresh || !ok {
		o.seen[leaf] = now
	}
}

// delta is leaf's kills since last read, its counters reading now, and
// whether the leaf itself wasn't full in that time (OOMEvent.Machine). A
// leaf the runner never saw joined counts from zero when past is set (an
// exit: what it holds is this run's) and from now otherwise (a poll: a
// leftover's past isn't news). A counter below the last read is a new
// leaf's.
func (o *oomState) delta(leaf string, now oomCount, past bool) (kills int64, machine bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.seen == nil {
		o.seen = map[string]oomCount{}
	}
	prev, ok := o.seen[leaf]
	o.seen[leaf] = now
	switch {
	case !ok && !past:
		return 0, false
	case now.kills < prev.kills:
		prev = oomCount{}
	}
	kills = now.kills - prev.kills
	return kills, kills > 0 && now.full <= prev.full
}

// forget drops leaf's counter: the leaf is gone, and its count with it.
func (o *oomState) forget(leaf string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.seen, leaf)
}

// mark notes a kill in leaf at now, dropping marks past the window.
func (o *oomState) mark(leaf string, now time.Time, limitMiB int64, machine bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.marks == nil {
		o.marks = map[string]oomMark{}
	}
	for l, m := range o.marks {
		if now.Sub(m.at) >= oomWindow {
			delete(o.marks, l)
		}
	}
	o.marks[leaf] = oomMark{at: now, limitMiB: limitMiB, machine: machine}
}

// recent is leaf's kill within the window before now, if any.
func (o *oomState) recent(leaf string, now time.Time) (oomMark, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	m, ok := o.marks[leaf]
	return m, ok && now.Sub(m.at) < oomWindow
}

// noteExit is an exited generation inst's leaf bookkeeping, of deployment
// dep of view c, whose backend log is log: the leaf's OOM kills read first
// — the counter goes with the leaf — then the generation taken out of it
// (leaveLeaf). A kill since the runner last looked is written to the log, marked
// for the crash watch and, but for a VM's leaf (the guest's memory is the
// VM's size, a kind of its own), told to OnOOM. It runs before the exit
// closes waitCh, so the crash watch sees the mark.
func (r *Runner) noteExit(c *registry.Component, dep string, inst *instance, log io.Writer) {
	cg := r.cgroups()
	if cg == nil || inst.leaf == "" {
		return
	}
	u, _ := cg.Usage(inst.leaf)
	if kills, machine := r.oom.delta(inst.leaf, countOOM(cg, inst.leaf), true); kills > 0 {
		limitMiB := max(r.ownMem(inst.leaf, inst.seat, 0, u.MemMax), 0) >> 20
		if machine {
			fmt.Fprintf(log, "--- gen %d: ended by the kernel: the machine had no memory left ---\n", inst.gen)
		} else {
			fmt.Fprintf(log, "--- gen %d: OOM-killed at memory.max %s ---\n", inst.gen, memWords(limitMiB))
		}
		if _, isVM := r.vmLeafBytes(inst.sock); !isVM {
			r.oom.mark(inst.leaf, r.now(), limitMiB, machine)
			if f := r.OnOOM; f != nil {
				f(OOMEvent{Tile: c.Path, Deployment: dep, Partition: c.Partition != "", Gen: inst.gen, Kills: kills, LimitMiB: limitMiB, Machine: machine})
			}
		}
	}
	r.leaveLeaf(cg, inst.leaf, inst.seat)
}

// memWords is a memory cap in MiB for people: "2 GiB"; "its limit" when
// it isn't known.
func memWords(mib int64) string {
	if mib <= 0 {
		return "its limit"
	}
	return limits.Format(limits.MemMiB, mib)
}

// loopError is the crash watch's breaker error: the backend's or a
// person's partition's (Unwrap), with what the OOM killer did, if it did.
type loopError struct {
	error
	oom string
}

func (e *loopError) Error() string { return e.error.Error() + e.oom }
func (e *loopError) Unwrap() error { return e.error }

// looped is the breaker's error err for generation inst of tile: when the
// OOM killer took processes in its leaf inside the breaker's window, it
// says so — the cap, and the three ways to raise it (the tile's ⚙, the
// xbind page, bx). A person's instance that the machine had no memory for
// isn't given up until the code changes (sticky): there is nothing to mend in
// it, and theirs are the first to be ended (sandbox.Spec.FirstToGo).
func (r *Runner) looped(err error, tile string, inst *instance) error {
	e := &loopError{error: err}
	switch m, ok := r.oom.recent(inst.leaf, r.now()); {
	case !ok:
	case m.machine:
		e.oom = "; the kernel ended it because the machine had no memory left"
		if errors.As(err, new(partCrashLoop)) {
			e.error = errors.New("the person's instance ended several times in a row; their next request starts it again")
		}
	default:
		at := "its memory limit"
		if m.limitMiB > 0 {
			at = "its " + limits.Format(limits.MemMiB, m.limitMiB) + " memory limit"
		}
		e.oom = "; it was OOM-killed at " + at + raiseWords(tile)
	}
	return e
}

// raiseWords is how a person raises tile's memory limit, after a sentence
// that names it.
func raiseWords(tile string) string {
	return fmt.Sprintf(" — raise it (the tile's ⚙ → Limits, /xbin/limits, `bx limits raise %s memory`)", tile)
}

// crashLooped reports whether err is the breaker's.
func crashLooped(err error) bool {
	var le *loopError
	return errors.As(err, &le)
}

// oomOf is a live leaf of tile's OOM kills since the runner last looked:
// the alerts' poll (AtLimitTile). A leaf the runner never saw joined
// counts from what it has now. A kill marks the leaf for the crash watch;
// a VM generation's leaf's are taken and told as none, as at its exit.
func (r *Runner) oomOf(cg cgroupOps, tile, leaf string) (kills, limitMiB int64, machine bool) {
	u, _ := cg.Usage(leaf)
	limitMiB = max(r.ownMem(leaf, nil, 0, u.MemMax), 0) >> 20
	if kills, machine = r.oom.delta(leaf, countOOM(cg, leaf), false); kills > 0 && r.vmLeaf(tile, leaf) {
		kills = 0
	}
	if kills > 0 {
		r.oom.mark(leaf, r.now(), limitMiB, machine)
	}
	return kills, limitMiB, machine
}

// vmLeaf reports whether a running generation of tile in leaf is a VM's.
func (r *Runner) vmLeaf(tile, leaf string) bool {
	for _, s := range append(r.allStates(tile), r.partStates(tile)...) {
		s.mu.Lock()
		inst := s.cur
		s.mu.Unlock()
		if inst != nil && inst.leaf == leaf {
			if _, isVM := r.vmLeafBytes(inst.sock); isVM {
				return true
			}
		}
	}
	return false
}
