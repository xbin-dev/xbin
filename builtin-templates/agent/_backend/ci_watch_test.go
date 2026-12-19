package main

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

// The refresher — the engine's own, an ownerLoops entry its takeover
// started — re-reads a pending watch nobody's events moved at the cadence
// after its push: not one an event moved lately, not a finished one, not
// one past the cadence (a day after its push: left until someone looks).
// It stops with its engine and decides nothing after. Its clock is the
// test's (installed before the takeover): each pass is a tick the test
// sends, run to its end, at a time the test set — so each count below is
// what the passes decided, exactly. (It once ran a second refresher of its
// own on a 20 ms tick and slept to see what both did: the engine's, started
// late, took that tick too and read on after the test stopped its own.)
func TestCIBackgroundRefresh(t *testing.T) {
	clk := newCIStepClock(t, 400*time.Millisecond, 150*time.Millisecond)
	fx := newCIFix(t)
	root := fx.conv(t, "alice", true)
	pending := &scmChecks{SHA: ciSHA1, Checks: []scmCheck{{ID: "1", Name: "slow", Status: "in_progress"}}, Statuses: []scmStatus{}}
	for _, ref := range []string{"fresh", "older", "stale", "done"} {
		fx.scm.SetChecks("acme/web", ref, pending)
	}
	fresh := fx.watchRow(t, root, "fresh", ciSHA1, pending)
	older := fx.watchRow(t, root, "older", ciSHA1, pending)
	stale := fx.watchRow(t, root, "stale", ciSHA1, pending)
	done := fx.watchRow(t, root, "done", ciSHA1, &scmChecks{SHA: ciSHA1, Checks: []scmCheck{{ID: "2", Name: "ok", Status: "completed", Conclusion: "success"}}, Statuses: []scmStatus{}})
	set := func(id int64, since time.Duration) {
		at := clk.now().Add(-since).UnixMilli()
		if _, err := fx.ag.db.q.Exec(`UPDATE ci_watch SET since=?, fetched_ms=? WHERE id=?`, at, at, id); err != nil {
			t.Fatal(err)
		}
	}
	set(fresh.ID, time.Second)  // pushed a second ago: every 150 ms
	set(older.ID, 2*time.Hour)  // two hours: hourly, read 2 h ago… once
	set(stale.ID, 25*time.Hour) // past the cadence: left alone
	set(done.ID, time.Second)   // nothing pending
	reads := func() string {
		n := map[string]int{}
		for _, r := range fx.scm.Requests("GET /checks") {
			for _, ref := range []string{"fresh", "older", "stale", "done"} {
				if containsQuery(r.Query, "ref", ref) {
					n[ref]++
				}
			}
		}
		return fmt.Sprintf("fresh %d, older %d, stale %d, done %d", n["fresh"], n["older"], n["stale"], n["done"])
	}
	pass := func(after time.Duration, want, what string) {
		t.Helper()
		clk.advance(after)
		clk.step(t)
		if got := reads(); got != want {
			t.Fatalf("%s: read %s (want %s)", what, got, want)
		}
	}
	pass(0, "fresh 1, older 1, stale 0, done 0", "the first pass (the older watch's hour had passed; past the cadence or finished: never)")
	pass(100*time.Millisecond, "fresh 1, older 1, stale 0, done 0", "100 ms after the fresh watch's read")
	pass(50*time.Millisecond, "fresh 2, older 1, stale 0, done 0", "150 ms after it: its turn")
	// an event moved it just now: left alone while the hold lasts
	ciEvented.Store(ciKey{fx.ag.db.sql, fresh.ID}, clk.now().UnixMilli())
	pass(399*time.Millisecond, "fresh 2, older 1, stale 0, done 0", "its turn, 1 ms before the event's hold ends")
	pass(time.Millisecond, "fresh 3, older 1, stale 0, done 0", "the hold over")
	// the engine stops (BeginShutdown cancels its owner loops' context;
	// Shutdown waits for them): the refresher returns, asking no next tick
	before := reads()
	fx.ag.eng.BeginShutdown()
	returned := make(chan struct{})
	go func() { fx.ag.eng.projWG.Wait(); close(returned) }()
	select {
	case <-returned:
	case <-time.After(10 * time.Second):
		t.Fatal("the refresher didn't stop with its engine")
	}
	if n := len(clk.ticks); n != 0 || reads() != before {
		t.Fatalf("after it stopped: %d ticks asked for, read %s (was %s)", n, reads(), before)
	}
}

// ciStepClock is the refresher's clock in a test (ciTimes.Now and After),
// installed before the fixture's engine takes over — so the refresher its
// takeover starts asks it for every tick: now moves only when the test
// advances it, and a pass runs only when the test steps it.
type ciStepClock struct {
	mu    sync.Mutex
	at    time.Time
	ticks chan chan time.Time // the ticks the refresher asked for, not yet taken
	next  chan time.Time      // the one it waits for now (the test's goroutine only)
}

// newCIStepClock installs the clock: an event holds a watch for hold, and a
// watch pushed within the hour is read every every (then hourly, to a day).
func newCIStepClock(t *testing.T, hold, every time.Duration) *ciStepClock {
	t.Helper()
	c := &ciStepClock{at: time.UnixMilli(time.Now().UnixMilli()), ticks: make(chan chan time.Time, 1)}
	old := ciClock.Load()
	ciClock.Store(&ciTimes{Tick: time.Minute, EventHold: hold,
		Cadence: []struct{ Until, Every time.Duration }{{time.Hour, every}, {24 * time.Hour, time.Hour}},
		GoneFor: old.GoneFor, KeptFor: old.KeptFor, Now: c.now, After: c.after})
	t.Cleanup(func() { ciClock.Store(old) })
	return c
}

func (c *ciStepClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *ciStepClock) advance(d time.Duration) {
	c.mu.Lock()
	c.at = c.at.Add(d)
	c.mu.Unlock()
}

// after is the refresher asking for its next tick; it never blocks there
// (the loop waits for the tick in its select, beside its context).
func (c *ciStepClock) after(time.Duration) <-chan time.Time {
	ch := make(chan time.Time, 1)
	c.ticks <- ch
	return ch
}

// step gives the refresher its tick and returns when that pass ended: when
// the loop asks for its next one.
func (c *ciStepClock) step(t *testing.T) {
	t.Helper()
	if c.next == nil {
		c.next = c.asked(t)
	}
	c.next <- c.now()
	c.next = c.asked(t)
}

func (c *ciStepClock) asked(t *testing.T) chan time.Time {
	t.Helper()
	select {
	case ch := <-c.ticks:
		return ch
	case <-time.After(10 * time.Second):
		t.Fatal("the refresher didn't ask for its next tick")
		return nil
	}
}

func containsQuery(raw, k, v string) bool {
	for _, kv := range splitAmp(raw) {
		if kv == k+"="+v {
			return true
		}
	}
	return false
}

func splitAmp(s string) []string {
	var out []string
	start := 0
	for i := 0; i <= len(s); i++ {
		if i == len(s) || s[i] == '&' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return out
}

// A task's CI asked for makes its watches once: a visit to a task whose
// watch went and ended (its pull request merged a day ago) makes none again
// and posts no subscription; a done or closed task never had one made.
func TestCITaskLazyOnce(t *testing.T) {
	fx := newCIFix(t)
	fx.scm.SetChecks("acme/web", "xbin/k3x9/1-fix-login", ciChecks(ciSHA1))
	_, k := fx.ciTask(t, ciSHA1, []TaskPR{{Repo: "acme/web", Number: 42, State: "merged", HeadSHA: ciSHA1}})
	ciGET(t, fx.mux, asAlice, fmt.Sprintf("/runs/%d/ci", k.RunID), nil)
	ws := fx.live(k.RunID)
	if len(ws) != 1 || ws[0].State != ciGone {
		t.Fatalf("the merged task's watch: %s", ciDump(ws))
	}
	ciBG.Wait() // the setup's whole work — its subscription, then its read — before the counts below
	if n := len(fx.scm.Requests("POST /subscriptions")); n != 1 {
		t.Fatalf("its setup posted %d subscriptions", n)
	}
	if _, err := fx.ag.db.q.Exec(`UPDATE ci_watch SET updated_ms=? WHERE id=?`, time.Now().Add(-25*time.Hour).UnixMilli(), ws[0].ID); err != nil {
		t.Fatal(err)
	}
	ciPass(t.Context(), fx.ag.db) // a day after it went: ended
	if n := len(fx.live(k.RunID)); n != 0 {
		t.Fatalf("%d live after a day", n)
	}
	subs, reads := len(fx.scm.Requests("POST /subscriptions")), len(fx.scm.Requests("GET /checks"))
	for i := 0; i < 3; i++ {
		ciGET(t, fx.mux, asAlice, fmt.Sprintf("/runs/%d/ci", k.RunID), nil)
	}
	// the refs job again, nothing moved: no new gone watch either
	p, _ := fx.ag.db.getProject(k.ProjectID)
	if err := fx.ag.db.Tx(func(t *DB) error { ciTaskRefs(t, p, k); return nil }); err != nil {
		t.Fatal(err)
	}
	ciBG.Wait() // whatever the visits and the refs job started after their commits (a setup, a read) has ended
	if ws := fx.ag.db.ciWatchesWhere(`WHERE root_run=?`, k.RunID); len(ws) != 1 {
		t.Fatalf("a finished task's visits made watches: %s", ciDump(ws))
	}
	if len(fx.scm.Requests("POST /subscriptions")) != subs || len(fx.scm.Requests("GET /checks")) != reads {
		t.Fatal("a finished task's visit subscribed or read")
	}
	// a done task with no watch: none made
	if _, err := fx.ag.db.q.Exec(`DELETE FROM ci_watch WHERE root_run=?`, k.RunID); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.ag.db.q.Exec(`UPDATE project_tasks SET phase=? WHERE id=?`, phaseDone, k.ID); err != nil {
		t.Fatal(err)
	}
	ciGET(t, fx.mux, asAlice, fmt.Sprintf("/runs/%d/ci", k.RunID), nil)
	if ws := fx.ag.db.ciWatchesWhere(`WHERE root_run=?`, k.RunID); len(ws) != 0 {
		t.Fatalf("a done task's visit: %s", ciDump(ws))
	}
}
