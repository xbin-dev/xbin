package tilehist

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// noon is a time on the machine's own clock: a day is one of its days, which
// begins at its midnight.
func noon(day int) time.Time { return time.Date(2026, 12, day, 12, 0, 0, 0, time.Local) }

func (r *rig) high(figure string) Peak { high, _ := r.Highs(); return high[figure] }

func (r *rig) wrote(name string) (n int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, w := range r.writes {
		if w == name {
			n++
		}
	}
	return n
}

// The highest of each day is kept with its time, the highest of thirty days
// out of those, and a count adds up; a day older than that is gone.
func TestHighsOfTheDays(t *testing.T) {
	r := newRig(t, "", noon(1))
	if h, n := r.Highs(); len(h)+len(n) != 0 {
		t.Fatalf("before anything: %v, %v", h, n)
	}
	r.NoteHigh("people", 9, r.Now())
	r.AddCount("capsHit", 2, r.Now())
	r.clock.Advance(24 * time.Hour) // the 2nd
	r.NoteHigh("people", 4, r.Now())
	r.clock.Advance(time.Hour)
	at := r.Now()
	r.NoteHigh("people", 6, at)
	r.AddCount("capsHit", 1, at)
	r.clock.Advance(time.Hour)
	r.NoteHigh("people", 6, r.Now()) // as high: the first time stays
	r.NoteHigh("people", 5, r.Now())
	r.NoteHigh("volumes", 0, r.Now()) // nothing isn't a high
	r.AddCount("capsHit", 0, r.Now())
	high, count := r.Highs()
	if got, want := high["people"], (Peak{9, noon(1).Unix()}); got != want {
		t.Errorf("people: %+v, want %+v", got, want)
	}
	if got, want := count["capsHit"], (Peak{3, at.Unix()}); got != want {
		t.Errorf("caps hit: %+v, want %+v", got, want)
	}
	if p, ok := high["volumes"]; ok {
		t.Errorf("a figure that was never above 0 has a high: %+v", p)
	}
	// what was noted late counts for its own day
	r.NoteHigh("people", 8, noon(1).Add(-time.Hour))
	if p := r.high("people"); p.V != 9 {
		t.Errorf("a late one: %+v", p)
	}
	// the 30th: the 1st is the thirtieth day back and still counts
	r.clock.Advance(noon(30).Sub(r.Now()))
	if p := r.high("people"); p.V != 9 {
		t.Errorf("on the thirtieth day: %+v", p)
	}
	r.clock.Advance(24 * time.Hour)
	if p := r.high("people"); p != (Peak{6, at.Unix()}) {
		t.Errorf("a day later the 1st is gone: %+v", p)
	}
}

// Midnight is the machine's, whatever is noted around it.
func TestHighsAtMidnight(t *testing.T) {
	r := newRig(t, "", time.Date(2026, 12, 30, 23, 59, 50, 0, time.Local))
	before := r.Now()
	r.NoteHigh("requests", 70, before)
	r.clock.Advance(20 * time.Second)
	r.NoteHigh("requests", 60, r.Now())
	r.NoteHigh("requests", 90, before) // counted before midnight, told after it
	if p := r.high("requests"); p != (Peak{90, before.Unix()}) {
		t.Errorf("told after midnight: %+v", p)
	}
	r.clock.Advance(29 * 24 * time.Hour) // thirty days after the first of the two
	if p := r.high("requests"); p.V != 60 {
		t.Errorf("once that day is gone: %+v", p)
	}
}

// The file is written once in ten minutes at most, and only when a high or a
// count grew; it outlives xbind; a boot and a stop that saw nothing neither
// read nor write it.
func TestHighsKept(t *testing.T) {
	root := t.TempDir()
	r := newRig(t, root, noon(10))
	for i := range 30 {
		r.NoteHigh("volumes", int64(i+1), r.Now())
		r.clock.Advance(20 * time.Second)
	}
	if n := r.wrote("capacity.json"); n != 1 {
		t.Fatalf("30 new highs in ten minutes: %d writes, want 1", n)
	}
	r.clock.Advance(time.Hour)
	for range 100 {
		r.NoteHigh("volumes", 5, r.Now()) // nothing new
		r.clock.Advance(time.Minute)
	}
	if n := r.wrote("capacity.json"); n != 1 {
		t.Fatalf("no new high in 100 minutes: %d writes, want still 1", n)
	}
	r.AddCount("capsHit", 3, r.Now())
	r.Close()
	if n := r.wrote("capacity.json"); n != 2 {
		t.Fatalf("a stop with something new: %d writes, want 2", n)
	}

	idle := newRig(t, root, r.Now())
	idle.Close()
	if reads, writes := idle.counts(); reads != 0 || writes != 0 {
		t.Fatalf("a boot and a stop: %d reads, %d writes", reads, writes)
	}

	b := newRig(t, root, noon(12))
	if high, count := b.Highs(); high["volumes"].V != 30 || count["capsHit"].V != 3 {
		t.Fatalf("after a restart two days later: %v, %v", high, count)
	}
	b.NoteHigh("volumes", 12, b.Now())
	b.Close()
	if reads, writes := b.counts(); reads != 1 || writes != 1 {
		t.Errorf("a run with one new high: %d reads, %d writes, want 1 and 1", reads, writes)
	}
	st, err := os.Stat(filepath.Join(root, ".xbin", "hist", "capacity.json"))
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("the file: %v, %v", st, err)
	}
}

// A damaged file, or one of a later xbind, is an empty history, and never
// why something else doesn't work.
func TestHighsUnreadable(t *testing.T) {
	for _, text := range []string{"{", `{"v":2,"days":[{"day":"2026-12-09","high":{"people":{"v":7,"at":1}}}]}`, `[]`} {
		root := t.TempDir()
		p := filepath.Join(root, ".xbin", "hist", "capacity.json")
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		r := newRig(t, root, noon(10))
		if high, _ := r.Highs(); len(high) != 0 {
			t.Errorf("%q: %v", text, high)
		}
		r.NoteHigh("people", 2, r.Now())
		r.Close()
		if p := newRig(t, root, noon(10)).high("people"); p.V != 2 {
			t.Errorf("%q: what came after it isn't kept: %+v", text, p)
		}
	}
}

// A server that starts with a wrong clock, years behind or ahead until it is
// set, keeps the days it had, and leaves none of the wrong time behind.
func TestHighsWrongClockAtTheStart(t *testing.T) {
	for _, years := range []int{-2, 4} {
		root := t.TempDir()
		r := newRig(t, root, noon(10))
		r.NoteHigh("people", 50, r.Now())
		r.AddCount("capsHit", 2, r.Now())
		r.Close()
		b := newRig(t, root, noon(12).AddDate(years, 0, 0))
		b.NoteHigh("people", 90, b.Now())
		if p := b.high("people"); p.V != 90 {
			t.Errorf("%d years off, before the clock is set: %+v", years, p)
		}
		b.clock.mu.Lock()
		b.clock.now = noon(12) // set, not passed: no timer goes off
		b.clock.mu.Unlock()
		b.NoteHigh("people", 3, b.Now())
		check := func(when string, s *Store) {
			t.Helper()
			if high, count := s.Highs(); high["people"] != (Peak{50, noon(10).Unix()}) || count["capsHit"].V != 2 {
				t.Errorf("%d years off, %s: %v, %v", years, when, high, count)
			}
		}
		check("once it is set", b.Store)
		b.Close()
		check("after the next start", newRig(t, root, noon(12)).Store)
	}
}

// The calls of the last whole minute of the wall clock, all tiles together.
// One that is counted a moment after its minute was over still belongs to it.
func TestMinute(t *testing.T) {
	r := newRig(t, "", t0) // on a minute
	call := func(n int) {
		for i := range n {
			r.Request([]string{"apps/a", "apps/b"}[i%2], PeerPeople, 200, time.Millisecond, 0)
		}
	}
	want := func(when string, n int64, start time.Time) {
		t.Helper()
		if got, at := r.Minute(); got != n || !at.Equal(start) {
			t.Errorf("%s: %d calls in the minute from %v, want %d from %v", when, got, at, n, start)
		}
	}
	call(3)
	r.clock.Advance(59 * time.Second)
	call(4)
	want("in the first minute", 0, t0.Add(-time.Minute))
	r.clock.Advance(time.Second)
	call(1)
	r.clock.Advance(-time.Second)
	call(1) // it read the clock before the minute turned
	r.clock.Advance(2 * time.Second)
	call(1)
	want("the minute after", 8, t0)
	r.clock.Advance(time.Minute)
	want("two minutes later", 2, t0.Add(time.Minute))
	r.clock.Advance(time.Minute)
	want("after a quiet minute", 0, t0.Add(2*time.Minute))
}

// Whoever asked is told of each slow tick. A boot and a stop where nothing ran
// tell and write nothing.
func TestOnTick(t *testing.T) {
	r := newRig(t, "", t0)
	src := &fakeSource{}
	r.SetSource(src.snap)
	var at []time.Time
	r.SetOnTick(func(now time.Time) { at = append(at, now) })
	src.add("apps/x", "leaf", 1, 1, 1, 1<<20, 1)
	r.Mark("apps/x", KindStart, CauseAlwaysOn, "")
	r.clock.Advance(3 * Tick)
	if len(at) != 3 || !at[0].Equal(t0.Add(Tick)) {
		t.Fatalf("told of %d ticks: %v", len(at), at)
	}
	idle := newRig(t, t.TempDir(), t0)
	idle.SetSource(func() Snapshot { return Snapshot{} })
	idle.SetOnTick(func(now time.Time) { idle.NoteHigh("fuseMounts", 14, now) }) // other programs' are there all along
	idle.Close()
	if n := idle.wrote("capacity.json"); n != 0 {
		t.Errorf("a boot and a stop: the highs were written %d times", n)
	}
}
