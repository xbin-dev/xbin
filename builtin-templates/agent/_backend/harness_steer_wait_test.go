package main

import (
	"sync"
	"testing"
	"time"
)

// covers D374's detached turn — the adapter's own turn waits on a person
// (the run parked on its request): a look at the deadline, however late,
// finds it not quiet; the answer, 1 ms before the next look, starts the
// quiet time again, so that look doesn't end the turn either before the
// adapter's next event; quiet a whole period after the answer, it is over.
// Before, the detached turn was found quiet while it waited (and ended,
// unfollowed, under a parked run), and an answer noted nothing. The clock
// is the test's and every look is made by the test (the real quiet is an
// hour).
func TestHarnessDetachedTurnWaitsOnAPerson(t *testing.T) {
	const q = time.Hour
	old := hDetachedQuiet
	hDetachedQuiet = q
	var mu sync.Mutex
	at := time.Now()
	hNow = func() time.Time { mu.Lock(); defer mu.Unlock(); return at }
	add := func(d time.Duration) { mu.Lock(); at = at.Add(d); mu.Unlock() }
	t.Cleanup(func() { hDetachedQuiet = old; hNow = time.Now })
	ag, mux, box := harnessFixture(t, false)
	run := askHarness(t, mux, box, "echo one")
	hwait(t, "the turn", turnOver(ag, run.ID))
	s := ag.eng.harnessOf(run.ID)
	hwait(t, "the turn's end applied", func() bool { return s.activityNow().Kind == "idle" })
	setStatus := func(st string) {
		if _, err := ag.db.q.Exec(`UPDATE runs SET status=? WHERE id=?`, st, run.ID); err != nil {
			t.Fatal(err)
		}
	}
	setStatus(statusRunning)
	testQuietAdapter.Store(true) // what "echo one" still sends never reaches the turn: every look is the test's
	t.Cleanup(func() { testQuietAdapter.Store(false) })
	s.followDetached()
	setStatus(statusWaiting) // the adapter asked a person: the run is parked
	add(2 * q)
	if s.detachedQuiet() {
		t.Fatal("a detached turn that waits on a person was found quiet")
	}
	add(q - time.Millisecond) // the answer, 1 ms before the next look
	s.answer(hAnswer{Kind: "approval", Park: &hPark{CallID: "h1:t9"}, Option: "once", By: "user:test"})
	setStatus(statusRunning) // (its park ended with the answer)
	add(time.Millisecond)
	if s.detachedQuiet() {
		t.Fatal("a detached turn was found quiet 1 ms after a person's answer, before the adapter's next event")
	}
	add(q)
	// over: this look says so — or the engine's own pass, which looks too,
	// already ended it
	if !s.detachedQuiet() && s.isDetached() {
		t.Fatal("quiet a whole period after the answer, the detached turn isn't over")
	}
}
