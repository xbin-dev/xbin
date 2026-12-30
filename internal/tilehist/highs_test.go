package tilehist

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// noon is a time on the machine's own clock: a day is one of its days, which
// begins at its midnight.
func noon(day int) time.Time     { return time.Date(2026, 12, day, 12, 0, 0, 0, time.Local) }
func midnight(day int) time.Time { return time.Date(2026, 12, day, 0, 0, 0, 0, time.Local) }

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
	if v := r.Highs(); v.Since != 0 || v.High["people"] != (HighRange{}) {
		t.Fatalf("before anything: %+v", v)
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
	r.NoteHigh("backends", 0, r.Now()) // nothing isn't a high
	r.AddCount("capsHit", 0, r.Now())
	v := r.Highs()
	if got, want := v.High["people"], (HighRange{Today: Peak{6, at.Unix()}, Days30: Peak{9, noon(1).Unix()}}); got != want {
		t.Errorf("people: %+v, want %+v", got, want)
	}
	if got, want := v.Count["capsHit"], (HighRange{Today: Peak{1, at.Unix()}, Days30: Peak{3, at.Unix()}}); got != want {
		t.Errorf("caps hit: %+v, want %+v", got, want)
	}
	if _, ok := v.High["backends"]; ok {
		t.Errorf("a figure that was never above 0 has a high: %+v", v.High["backends"])
	}
	if v.Since != midnight(1).Unix() {
		t.Errorf("since %d, want %d", v.Since, midnight(1).Unix())
	}
	// what was noted late counts for its own day
	r.NoteHigh("people", 8, noon(1).Add(-time.Hour))
	if v := r.Highs(); v.High["people"].Today.V != 6 || v.High["people"].Days30.V != 9 {
		t.Errorf("a late one: %+v", v)
	}
	// the 30th: the 1st is the thirtieth day back and still counts
	r.clock.Advance(noon(30).Sub(r.Now()))
	if v := r.Highs().High["people"]; v.Days30.V != 9 || v.Today.V != 0 {
		t.Errorf("on the thirtieth day: %+v", v)
	}
	r.clock.Advance(24 * time.Hour)
	r.NoteHigh("people", 1, r.Now())
	if v := r.Highs(); v.High["people"].Days30.V != 6 || v.High["people"].Today.V != 1 || v.Since != midnight(2).Unix() {
		t.Errorf("a day later the 1st is gone: %+v", v)
	}
}

// Midnight is the machine's, whatever is noted around it.
func TestHighsAtMidnight(t *testing.T) {
	r := newRig(t, "", time.Date(2026, 12, 30, 23, 59, 50, 0, time.Local))
	before := r.Now()
	r.NoteHigh("requests", 70, before)
	r.clock.Advance(20 * time.Second)
	if v := r.Highs().High["requests"]; v.Today.V != 0 || v.Days30 != (Peak{70, before.Unix()}) {
		t.Errorf("after midnight: %+v", v)
	}
	r.NoteHigh("requests", 90, before) // counted before midnight, told after it
	if v := r.Highs().High["requests"]; v.Today.V != 0 || v.Days30.V != 90 {
		t.Errorf("told after midnight: %+v", v)
	}
}

// The file is written once in ten minutes at most, and only when a high or a
// count grew; it outlives xbind; a boot and a stop that saw nothing neither
// read nor write it.
func TestHighsKept(t *testing.T) {
	root := t.TempDir()
	r := newRig(t, root, noon(10))
	for i := range 30 {
		r.NoteHigh("backends", int64(i+1), r.Now())
		r.clock.Advance(20 * time.Second)
	}
	if n := r.wrote("capacity.json"); n != 1 {
		t.Fatalf("30 new highs in ten minutes: %d writes, want 1", n)
	}
	r.clock.Advance(time.Hour)
	for range 100 {
		r.NoteHigh("backends", 5, r.Now()) // nothing new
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
	v := b.Highs()
	if v.High["backends"].Days30.V != 30 || v.Count["capsHit"].Days30.V != 3 || v.High["backends"].Today.V != 0 || v.Since != midnight(10).Unix() {
		t.Fatalf("after a restart two days later: %+v", v)
	}
	b.NoteHigh("backends", 12, b.Now())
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
		if v := r.Highs(); len(v.High) != 0 {
			t.Errorf("%q: %+v", text, v)
		}
		r.NoteHigh("people", 2, r.Now())
		r.Close()
		if v := newRig(t, root, noon(10)).Highs(); v.High["people"].Today.V != 2 {
			t.Errorf("%q: what came after it isn't kept: %+v", text, v)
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
		if v := b.Highs().High["people"]; v.Days30.V != 90 {
			t.Errorf("%d years off, before the clock is set: %+v", years, v)
		}
		b.clock.mu.Lock()
		b.clock.now = noon(12) // set, not passed: no timer goes off
		b.clock.mu.Unlock()
		b.NoteHigh("people", 3, b.Now())
		check := func(when string, s *Store) {
			t.Helper()
			v := s.Highs()
			if h := v.High["people"]; h.Days30 != (Peak{50, noon(10).Unix()}) || h.Today.V != 3 || v.Count["capsHit"].Days30.V != 2 || v.Since != midnight(10).Unix() {
				t.Errorf("%d years off, %s: %+v", years, when, v)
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

// Whoever asked is told each slow tick and what it read. A boot and a stop
// where nothing ran tell and write nothing.
func TestOnTick(t *testing.T) {
	r := newRig(t, "", t0)
	src := &fakeSource{}
	r.SetSource(func() Snapshot {
		s := src.snap()
		s.Backends, s.People = 5, 3
		return s
	})
	var told []Snapshot
	var at []time.Time
	r.SetOnTick(func(now time.Time, s Snapshot) { told, at = append(told, s), append(at, now) })
	src.add("apps/x", "leaf", 1, 1, 1, 1<<20, 1)
	r.Mark("apps/x", KindStart, CauseAlwaysOn, "")
	r.clock.Advance(3 * Tick)
	if len(told) != 3 || told[2].Backends != 5 || told[2].People != 3 || !at[0].Equal(t0.Add(Tick)) {
		t.Fatalf("told %d ticks (%v): %+v", len(told), at, told)
	}
	idle := newRig(t, t.TempDir(), t0)
	idle.SetSource(func() Snapshot { return Snapshot{} })
	idle.SetOnTick(func(now time.Time, _ Snapshot) { idle.NoteHigh("fuseMounts", 14, now) }) // other programs' are there all along
	idle.Close()
	if n := idle.wrote("capacity.json"); n != 0 {
		t.Errorf("a boot and a stop: the highs were written %d times", n)
	}
}
