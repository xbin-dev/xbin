package main

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// detachedPark is a detached turn that waits on a person, made the way an
// adapter makes one: a steer lands as the prompt's turn ends (the scripted
// agent's detach…, answered startedNewTurn) and the agent's own turn asks
// a permission — the run parked on it. The clock is the test's (add moves
// it; the real quiet is an hour, so no timer of the session's looks) and
// the adapter's events note nothing (testQuietAdapter): every move of the
// turn's quiet time is a look or an answer, at a time the test sets.
type detachedPark struct {
	ag   *Agent
	run  *Run
	s    *hsess
	park pendingState
	add  func(time.Duration)
	post func(path string, body map[string]any) int // POST /runs/{run}/<path> as alice
}

const detachedWaitQuiet = time.Hour

func newDetachedPark(t *testing.T) *detachedPark {
	t.Helper()
	old := hDetachedQuiet
	hDetachedQuiet = detachedWaitQuiet
	var mu sync.Mutex
	at := time.Now()
	hNow = func() time.Time { mu.Lock(); defer mu.Unlock(); return at }
	t.Cleanup(func() { hDetachedQuiet = old; hNow = time.Now }) // after the fixture's engine stops (cleanups run last first)
	ag, mux, box := harnessFixture(t, false, "--steer")
	run := askHarness(t, mux, box, "detach")
	d := &detachedPark{ag: ag, run: run,
		add: func(d time.Duration) { mu.Lock(); at = at.Add(d); mu.Unlock() },
		post: func(path string, body map[string]any) int {
			return callAs(t, mux, asAlice, "POST", fmt.Sprintf("/runs/%d/%s", run.ID, path), body).Code
		}}
	hwait(t, "the prompt's turn waiting for a steer", func() bool { return strings.Contains(draftText(ag.eng, run.ID), "waiting for a steer") })
	testQuietAdapter.Store(true)
	t.Cleanup(func() { testQuietAdapter.Store(false) })
	if c := d.post("message", map[string]any{"text": "perm please"}); c != 200 {
		t.Fatalf("the steer: %d", c)
	}
	d.park = parkOf(t, ag, run.ID, "approval")
	d.s = ag.eng.harnessOf(run.ID)
	hwait(t, "the agent's own turn followed", d.s.isDetached)
	return d
}

// answered waits for what a person's answer brings: the park ended (its
// resolution applied — after answering noted the answer) and the agent's
// events after it, its last word included, applied.
func (d *detachedPark) answered(t *testing.T) {
	t.Helper()
	hwait(t, "the park ended", func() bool { return statusOf(d.ag.db, d.run.ID) == statusRunning })
	hwait(t, "the agent's events after the answer", func() bool { return strings.Contains(draftText(d.ag.eng, d.run.ID), "listed") })
}

// over: the engine's pass, poked with the clock where it is, ends the turn
// — every look from here finds it quiet (nothing moves the clock) — with
// its text as the answer.
func (d *detachedPark) over(t *testing.T) {
	t.Helper()
	d.ag.eng.Poke(d.run.ID)
	hwait(t, "the quiet end", func() bool { return !d.s.isDetached() && statusOf(d.ag.db, d.run.ID) == statusIdle })
	if !strings.Contains(transcript(d.ag.db, d.run.ID), "A:listed") {
		t.Fatalf("the agent's own turn's answer: %s", transcript(d.ag.db, d.run.ID))
	}
}

// closed: ch is closed.
func closed(ch <-chan struct{}) func() bool {
	return func() bool {
		select {
		case <-ch:
			return true
		default:
			return false
		}
	}
}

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

// A look that read the run parked before the answer and notes only after
// the answer and a whole quiet period since — held there by the seam, as a
// pass's look is when descheduled between its read and its note (the pass
// that makes the answer reads the park its resolution hasn't cleared yet)
// — notes it as of its read: the turn is over a whole period after the
// answer. Before, it noted at the clock of its note and the turn went on.
func TestHarnessDetachedLookHeldAcrossTheAnswer(t *testing.T) {
	const q = detachedWaitQuiet
	d := newDetachedPark(t)
	d.add(2 * q)
	reached, release, noted := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var armed atomic.Bool
	armed.Store(true)
	hold := func(parked bool) func() {
		if !parked || !armed.CompareAndSwap(true, false) {
			return nil
		}
		close(reached)
		<-release
		return func() { close(noted) }
	}
	testDetachedLook.Store(&hold)
	var let sync.Once
	letGo := func() { let.Do(func() { close(release) }) }
	t.Cleanup(func() { testDetachedLook.Store(nil); letGo() }) // a failure before the release holds nothing
	// the first look to read the park from here is held: this one, or a pass's
	go d.s.detachedQuiet()
	hwait(t, "a look held after its read", closed(reached))
	d.add(q - time.Millisecond)
	// the answer, made as the pass makes it (harnessApprove): no pass waits
	// behind the held look, which may be one
	d.s.answerPermission(d.park.Harness, "once", "user:alice")
	d.answered(t)
	d.add(q + time.Millisecond)
	letGo()
	hwait(t, "the held look's note", closed(noted))
	d.over(t)
}
