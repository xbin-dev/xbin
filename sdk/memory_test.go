package xbin

import (
	"math"
	"runtime/debug"
	"strconv"
	"testing"
	"time"
)

// An idle program gives its memory back once after it has worked, whatever
// else goes on around it, and a busy one never has to.
func TestIdleGivesMemoryBackOnce(t *testing.T) {
	var use memoryUse
	var due func()
	freed := 0
	m := &idleMemory{use: func() memoryUse { return use }, free: func() { freed++ }, after: func(d time.Duration, f func()) {
		if d != idleFor || due != nil {
			t.Fatalf("looks in %v, one is due: %v", d, due != nil)
		}
		due = f
	}, now: time.Now}
	works := func(mb uint64) { use.allocated += mb << 20 }
	collected := func() { m.collected(use) }
	look := func() { f := due; due = nil; f() }

	use.live = 40 << 20
	if collected(); due != nil {
		t.Fatal("a program that has done nothing is looked at")
	}
	works(100)
	collected()
	collected() // another collection asks for no second look
	works(50)
	if look(); freed != 0 || due == nil {
		t.Fatalf("a program at work: given back %d times, looked at again: %v", freed, due != nil)
	}
	works(3) // a page that asks now and then
	if look(); freed != 1 || due != nil {
		t.Fatalf("idle: given back %d times, looked at again: %v", freed, due != nil)
	}
	works(5)
	if collected(); due != nil {
		t.Fatal("next to nothing since, and it is looked at again")
	}
	works(100)
	collected()
	if look(); freed != 2 {
		t.Fatalf("idle after more work: given back %d times", freed)
	}
}

// A program that works for a moment every 15 seconds isn't made to take its
// memory again each time, and gives it back once that is over.
func TestMomentsOfWorkDontGiveBackEachTime(t *testing.T) {
	for _, tc := range []struct{ heldMB, most, least int }{
		{20, 240, 240}, // little costs little: after each of them
		{420, 34, 20},
		{2000, 12, 10}, // every five minutes
		{9000, 12, 10},
	} {
		now := time.Unix(0, 0)
		use := memoryUse{live: 4 << 20, held: uint64(tc.heldMB) << 20}
		var at time.Time
		var due func()
		freed := 0
		m := &idleMemory{use: func() memoryUse { return use }, free: func() { freed++ }, now: func() time.Time { return now },
			after: func(d time.Duration, f func()) { at, due = now.Add(d), f }}
		until := func(end time.Time) {
			for due != nil && !at.After(end) {
				f := due
				now, due = at, nil
				f()
			}
			now = end
		}
		for range 240 { // an hour
			use.allocated += 200 << 20
			m.collected(use)
			until(now.Add(15 * time.Second))
		}
		if freed < tc.least || freed > tc.most {
			t.Errorf("%d MB held: given back %d times in an hour, want %d to %d", tc.heldMB, freed, tc.least, tc.most)
		}
		was, waits := freed, due != nil
		if until(now.Add(5 * time.Minute)); waits != (freed == was+1) || due != nil {
			t.Errorf("%d MB held: the work is over, and it was given back %d times after it (one was due: %v)", tc.heldMB, freed-was, waits)
		}
	}
}

// The target is 80 % of the tile's limit until more is needed than leaves the
// collector room below it.
func TestTargetFollowsWhatIsNeeded(t *testing.T) {
	const mb = 1 << 20
	const limit, usual = 2000 * mb, 1600 * mb
	defer debug.SetMemoryLimit(debug.SetMemoryLimit(math.MaxInt64))
	t.Setenv("XBIN_MEMORY_LIMIT", strconv.Itoa(limit))
	f := followTheLimit()
	for _, step := range []struct{ needed, atLeast, atMost int64 }{
		{200 * mb, usual, usual},
		{1100 * mb, usual, usual},
		{1500 * mb, 1740 * mb, 1800 * mb}, // halfway to the limit
		{1900 * mb, 1950 * mb, limit},
		{300 * mb, usual, usual},          // and back
		{2600 * mb, 2700 * mb, 3100 * mb}, // it lives with more than the limit: that was raised
		{300 * mb, 2600 * mb, 2700 * mb},
	} {
		f.collected(step.needed)
		if got := debug.SetMemoryLimit(-1); got < step.atLeast || got > step.atMost {
			t.Errorf("%d MB needed: the target is %d MB, want %d to %d", step.needed/mb, got/mb, step.atLeast/mb, step.atMost/mb)
		}
	}
	untouched := func(f *followLimit, want int64, whose string) {
		t.Helper()
		if f.collected(1900 * mb); debug.SetMemoryLimit(-1) != want {
			t.Errorf("%s: the target is %d now", whose, debug.SetMemoryLimit(-1))
		}
	}
	debug.SetMemoryLimit(700 * mb)
	untouched(f, 700*mb, "one that the program set while it served")
	untouched(followTheLimit(), 700*mb, "one that it set before, or its GOMEMLIMIT")
	debug.SetMemoryLimit(math.MaxInt64)
	t.Setenv("XBIN_MEMORY_LIMIT", "")
	untouched(followTheLimit(), math.MaxInt64, "without a limit")
	t.Setenv("XBIN_MEMORY_LIMIT", strconv.Itoa(8*mb))
	untouched(followTheLimit(), math.MaxInt64, "a limit that Go itself fills")
}
