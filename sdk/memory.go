package xbin

import (
	"math"
	"os"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"strconv"
	"sync"
	"time"
)

// memory.go: what Serve does so that a backend holds the memory it needs, and
// little once it is idle.
//
// Go collects when as much again is in use as was left the last time, and
// what it doesn't use any more it gives back slowly, minutes after its own
// next collections. There is a backend for each tile, and for some tiles one
// for each person, and nearly all of them are idle. Nor does it know the
// tile's memory limit, which xbind says in XBIN_MEMORY_LIMIT.
//
// What tells is how much the program allocates, not its requests: a job
// allocates without any, and a page that asks every two seconds, or has a
// stream or a WebSocket open all day, hardly does. And nothing looks at it by
// the clock: a program that has worked has had a collection, so each one
// leads to the next look. Idle, it has one in two minutes, Go's own.

// idleFor is how long the program has allocated next to nothing before it is
// taken for idle.
const idleFor = 10 * time.Second

// rest is how long a program that held so many bytes isn't made to give memory
// back again. One that works for a moment every 15 seconds is idle each time
// by idleFor, and what it gave back it takes again. Collecting takes 0.3 ms of
// a processor for each MB in use, and taking a MB again 0.2 ms: so this is a
// thousandth of a processor, up to 1.2 GB. Above that it is the five minutes
// in which Go gives memory back by itself.
func rest(held uint64) time.Duration {
	return min(time.Duration(held>>20)*time.Second/4, 5*time.Minute)
}

// much is what counts as work, in bytes allocated, for a program that has live
// in use: a quarter of it. At less than that in idleFor what is given back
// lasts for the better part of a minute.
func much(live uint64) uint64 { return max(1<<20, live/4) }

// idleMemory gives back what an idle program holds and doesn't need: once
// after it has worked, and not again before it has rested.
type idleMemory struct {
	use   func() memoryUse
	free  func()                      // collects, and gives back all that is free
	after func(time.Duration, func()) // time.AfterFunc
	now   func() time.Time

	mu    sync.Mutex
	due   bool   // look is going to be called
	seen  uint64 // what was allocated when that was decided
	freed uint64 // and when memory was last given back

	rested time.Time // memory isn't given back again before this
}

// keepSmall begins to keep the program small.
func keepSmall() {
	m := &idleMemory{use: useOfMemory, free: giveBack, after: func(d time.Duration, f func()) { time.AfterFunc(d, f) }, now: time.Now}
	f := followTheLimit()
	afterEach(func() {
		use := m.use()
		m.collected(use)
		f.collected(int64(use.needed))
	})
}

// giveBack collects, and gives back all that is free. The timer is for a fault
// of Go 1.26 and 1.27: when a thread goes into a system call that waits just as
// the collector stops everybody, nothing runs until the next timer is due, or
// for a minute where there is none, as in an idle program. So it is a second.
// Go has mended it (go.dev/issue/81759).
func giveBack() {
	due := time.AfterFunc(time.Second, func() {})
	debug.FreeOSMemory()
	due.Stop()
}

// afterEach calls f now and after each collection: what nothing refers to is
// found by the next one.
func afterEach(f func()) {
	f()
	runtime.AddCleanup(new([4]uint64), afterEach, f)
}

// collected is called after each collection: if the program has worked since
// memory was given back, look is called in a while.
func (m *idleMemory) collected(use memoryUse) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.due || use.allocated-m.freed < much(use.live) {
		return
	}
	m.due, m.seen = true, use.allocated
	m.after(max(idleFor, m.rested.Sub(m.now())), m.look)
}

// look gives memory back if the program has been idle since this was decided.
// One that still works is looked at again later.
func (m *idleMemory) look() {
	use := m.use()
	m.mu.Lock()
	if use.allocated-m.seen >= much(use.live) {
		m.seen = use.allocated
		m.after(idleFor, m.look)
		m.mu.Unlock()
		return
	}
	m.due, m.freed, m.rested = false, use.allocated, m.now().Add(rest(use.held))
	m.mu.Unlock()
	m.free()
}

// memoryUse is what the runtime says, in bytes.
type memoryUse struct {
	live      uint64 // the program's things in use, at the last collection
	held      uint64 // all that Go holds
	needed    uint64 // that, but for garbage and what is free
	allocated uint64 // all there ever was of the program's things
}

func useOfMemory() memoryUse {
	s := []metrics.Sample{{Name: "/gc/heap/live:bytes"}, {Name: "/gc/heap/allocs:bytes"}, {Name: "/memory/classes/total:bytes"},
		{Name: "/memory/classes/heap/released:bytes"}, {Name: "/memory/classes/heap/free:bytes"}, {Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(s)
	n := func(i int) uint64 { return s[i].Value.Uint64() }
	held := n(2) - n(3)
	return memoryUse{live: n(0), held: held, needed: held - n(4) - n(5) + n(0), allocated: n(1)}
}

// followLimit keeps the collector's target (debug.SetMemoryLimit) where it is
// of use: at 80 % of the tile's memory limit. What is above is for what Go
// doesn't count, such as the program's file, its children and memory it maps
// itself. Two things move it:
//
//   - With more than 70 % of the limit in use next to nothing is left below
//     the target. The program would collect all the time, and be a hundred
//     times slower, to stay away from a limit it is allowed to come near. So
//     there the target is halfway between what is needed and the limit.
//   - The limit can be raised while the program runs, whose environment nobody
//     can change. One that needs more than the limit it knows would have been
//     ended at that: so it was raised, and a quarter above what is needed is
//     taken for it.
//
// xbind doesn't set GOMEMLIMIT for this: that reaches a program without the
// first of the two as well, such as one that was built with an older SDK. One
// with 1.7 GB of 2 in use, which had been fine, took 2.6 processors for good.
type followLimit struct {
	limit int64 // the tile's memory limit, in bytes; 0: not known, or the target is the program's own
	set   int64 // the target now
}

// followTheLimit is for a program that hasn't set a target of its own.
func followTheLimit() *followLimit {
	f := &followLimit{set: debug.SetMemoryLimit(-1)}
	if f.set == math.MaxInt64 {
		f.limit, _ = strconv.ParseInt(os.Getenv("XBIN_MEMORY_LIMIT"), 10, 64)
	}
	if f.limit < 16<<20 { // (Go itself holds 8 MB: below it there is no room, and it collected ten times as often)
		f.limit = 0
	}
	return f
}

// collected is called at the start, and after each collection.
func (f *followLimit) collected(needed int64) {
	if f.limit <= 0 {
		return
	}
	needed += needed / 32 // (the collector keeps 3 % below its target)
	if needed > f.limit {
		f.limit = needed + needed/4
	}
	target := max(f.limit/10*8, (needed+f.limit)/2)           // (the second is more from 60 % of the limit on)
	if target == f.set || debug.SetMemoryLimit(-1) != f.set { // (the second: the program has set its own)
		return
	}
	debug.SetMemoryLimit(target)
	f.set = target
}
