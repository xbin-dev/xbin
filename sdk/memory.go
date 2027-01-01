package xbin

import (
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
// for each person, and nearly all of them are idle.
//
// What tells is how much the program allocates, not its requests: a job
// allocates without any, and a page that asks every two seconds, or has a
// stream or a WebSocket open all day, hardly does. And nothing looks at it by
// the clock: a program that has worked has had a collection, so each one
// leads to the next look. Idle, it has one in two minutes, Go's own.

// idleFor is how long the program has allocated next to nothing before it is
// taken for idle. Collecting takes 0.3 ms of a processor for each MB in use,
// and taking the memory again 0.2 ms: at most once in so long that is little.
const idleFor = 10 * time.Second

// much is what counts as work, in bytes allocated, for a program that has live
// in use: a quarter of it. At less than that in idleFor what is given back
// lasts for the better part of a minute.
func much(live uint64) uint64 { return max(1<<20, live/4) }

// idleMemory gives back what an idle program holds and doesn't need: once
// after it has worked.
type idleMemory struct {
	use   func() memoryUse
	free  func()                      // collects, and gives back all that is free
	after func(time.Duration, func()) // time.AfterFunc

	mu    sync.Mutex
	due   bool   // look is going to be called
	seen  uint64 // what was allocated when that was decided
	freed uint64 // and when memory was last given back
}

// keepSmall begins to keep the program small.
func keepSmall() {
	m := &idleMemory{use: useOfMemory, free: debug.FreeOSMemory, after: func(d time.Duration, f func()) { time.AfterFunc(d, f) }}
	given, _ := strconv.ParseInt(os.Getenv("GOMEMLIMIT"), 10, 64) // (in bytes, as xbind writes it)
	f := &followLimit{given: given, set: given}
	afterEach(func() {
		use := m.use()
		m.collected(use)
		f.collected(int64(use.needed))
	})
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
	m.after(idleFor, m.look)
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
	m.due, m.freed = false, use.allocated
	m.mu.Unlock()
	m.free()
}

// memoryUse is what the runtime says, in bytes.
type memoryUse struct {
	live      uint64 // the program's things in use, at the last collection
	needed    uint64 // all that Go holds but for garbage and what is free
	allocated uint64 // all there ever was of the program's things
}

func useOfMemory() memoryUse {
	s := []metrics.Sample{{Name: "/gc/heap/live:bytes"}, {Name: "/gc/heap/allocs:bytes"}, {Name: "/memory/classes/total:bytes"},
		{Name: "/memory/classes/heap/released:bytes"}, {Name: "/memory/classes/heap/free:bytes"}, {Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(s)
	n := func(i int) uint64 { return s[i].Value.Uint64() }
	return memoryUse{live: n(0), needed: n(2) - n(3) - n(4) - n(5) + n(0), allocated: n(1)}
}

// followLimit keeps the collector's target where it is of use. xbind starts a
// Go backend with GOMEMLIMIT at 80 % of the tile's memory limit. Two things
// that can't know:
//
//   - With more than 70 % of the limit in use next to nothing is left below
//     the target. The program would collect all the time, and be a hundred
//     times slower, to stay away from a limit it is allowed to come near. So
//     there the target is halfway between what is needed and the limit.
//   - The limit can be raised while the program runs, whose environment nobody
//     can change. One that needs more than the limit it knows would have been
//     ended at that: so it was raised, and a quarter above what is needed is
//     taken for it.
type followLimit struct {
	given int64 // xbind's figure, in bytes; 0: there is none, or it is another's
	set   int64 // the target now
}

// collected is called after each collection.
func (f *followLimit) collected(needed int64) {
	if f.given <= 0 {
		return
	}
	needed += needed / 32 // (the collector keeps 3 % below its target)
	if needed > f.given/4*5 {
		f.given = needed
	}
	target := f.given
	if needed > f.given/4*3 { // (60 % of the limit: from here on halfway is above 80 %)
		target = max(f.given, (needed+f.given/4*5)/2)
	}
	if target == f.set || debug.SetMemoryLimit(-1) != f.set { // (the second: the program has set its own)
		return
	}
	debug.SetMemoryLimit(target)
	f.set = target
}
