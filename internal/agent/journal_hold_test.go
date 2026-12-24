package agent

import (
	"path/filepath"
	"testing"
)

// covers D371 — HoldForJournal keeps the ring from the moment it is taken:
// events appended past the ring's bounds before the journal starts are
// still there for it (the kept log pages back to seq 1); a hold whose
// journal never starts lets the ring trim again.
func TestHoldForJournal(t *testing.T) {
	l := NewLog(10, 0)
	release := HoldForJournal(l)
	for i := 0; i < 25; i++ { // past the ring's 10, within holdFactor of it
		l.Append(ev(EvStatus, map[string]any{"status": "running", "i": i}))
	}
	if l.Last() <= 10 {
		t.Fatalf("premise: more than the ring's bounds appended (%d)", l.Last())
	}
	dir := filepath.Join(t.TempDir(), "s.events")
	j, err := StartJournal(dir, l, JournalOptions{})
	if err != nil {
		t.Fatal(err)
	}
	release() // the journal took the hold over: this changes nothing
	j.Close()
	p := Page{HasOlder: true}
	for before := uint64(0); p.HasOlder; before = p.NextBefore {
		p, _ = KeptPage(dir, PageAsk{Before: before, Limit: 50})
	}
	if p.Truncated || len(p.Events) == 0 || p.Events[0].Seq != 1 {
		t.Fatalf("the kept log of a journal started behind the hold: from %d, truncated %v by %q", firstOf(p), p.Truncated, p.TruncatedBy)
	}

	l2 := NewLog(10, 0)
	release2 := HoldForJournal(l2)
	for i := 0; i < 25; i++ {
		l2.Append(ev(EvStatus, map[string]any{"status": "running", "i": i}))
	}
	release2() // its journal never started
	if evs, _, _, _, held := l2.view(); held || len(evs) > 10 {
		t.Fatalf("a released hold: held %v, %d events in a ring of 10", held, len(evs))
	}
}

func firstOf(p Page) uint64 {
	if len(p.Events) == 0 {
		return 0
	}
	return p.Events[0].Seq
}
