package main

// ci_reads_test.go — a CI read against the watch moving under it, and the
// work a commit starts against its engine's end: each order forced (the
// read's hooks, the fake's hold), never slept into.

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"
)

// ciHoldFirstLanding holds the first read whose answer is in, before its
// write: landed closes then, and the read writes once release closes.
func ciHoldFirstLanding(t *testing.T, waits func(int64)) (landed, release chan struct{}) {
	t.Helper()
	landed, release = make(chan struct{}), make(chan struct{})
	var once sync.Once
	ciReadSeam.Store(&ciReadHooks{Landed: func(int64) { once.Do(func() { close(landed); <-release }) }, Waits: waits})
	t.Cleanup(func() { ciReadSeam.Store(nil) })
	return landed, release
}

func ciWithin(t *testing.T, what string, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(10 * time.Second):
		t.Fatalf("%s: not within 10 s", what)
	}
}

// ciMove moves watch id to sha as a push does (its snapshot starts over).
func (fx *ciFix) ciMove(t *testing.T, id int64, sha string) {
	t.Helper()
	if err := fx.ag.db.Tx(func(t *DB) error {
		cur := t.ciWatchByID(id)
		cur.moveTo(sha)
		return t.ciSave(cur)
	}); err != nil {
		t.Fatal(err)
	}
}

// A read answered while the watch was on one head writes nothing once the
// watch moved to another meanwhile (a push, a task's merged pull request):
// the old head's checks never stand as the new head's — nor its outcome
// card, nor the old head itself.
func TestCIStaleReadWritesNothing(t *testing.T) {
	fx := newCIFix(t)
	root := fx.conv(t, "alice", true)
	fx.scm.SetChecks("acme/web", "feature", ciChecks(ciSHA1)) // SHA1's CI: failed
	w := fx.watchRow(t, root, "feature", ciSHA1, nil)
	landed, release := ciHoldFirstLanding(t, nil)
	done := make(chan struct{})
	go func() { _ = ciRead(t.Context(), fx.ag.db, w.ID); close(done) }()
	ciWithin(t, "the read's answer", landed)
	fx.ciMove(t, w.ID, ciSHA2) // pushed meanwhile
	close(release)
	ciWithin(t, "the read's end", done)
	if x := fx.ag.db.ciWatchByID(w.ID); x.SHA != ciSHA2 || x.Snapshot != "" || x.Carded != "" || x.FetchedMs != 0 {
		t.Fatalf("the old head's read landed on the new head: on %s, %s, carded %q, fetched %d", x.SHA, x.State, x.Carded, x.FetchedMs)
	}
}

// A read asked for after the watch moved to another head isn't answered by
// a read of the old head still in flight: it waits for that one (one
// upstream read per watch at a time), then reads the new head itself.
func TestCIReadAfterAMoveReadsTheNewHead(t *testing.T) {
	fx := newCIFix(t)
	root := fx.conv(t, "alice", true)
	fx.scm.SetChecks("acme/web", "feature", ciChecks(ciSHA1))
	w := fx.watchRow(t, root, "feature", ciSHA1, nil)
	waiting := make(chan struct{})
	var once sync.Once
	landed, release := ciHoldFirstLanding(t, func(int64) { once.Do(func() { close(waiting) }) })
	first, second := make(chan struct{}), make(chan struct{})
	go func() { _ = ciRead(t.Context(), fx.ag.db, w.ID); close(first) }()
	ciWithin(t, "the first read's answer", landed)
	fx.scm.SetChecks("acme/web", "feature", ciChecks(ciSHA2)) // the branch's head from here on
	fx.ciMove(t, w.ID, ciSHA2)
	go func() { _ = ciRead(t.Context(), fx.ag.db, w.ID); close(second) }() // the push's read
	ciWithin(t, "the second ask waiting for the first read", waiting)
	close(release)
	ciWithin(t, "the first read", first)
	ciWithin(t, "the second read", second)
	x := fx.ag.db.ciWatchByID(w.ID)
	if n := len(fx.scm.Requests("GET /checks")); n != 2 || x.SHA != ciSHA2 || x.FetchedMs == 0 {
		t.Fatalf("after the move: %d reads, on %s (fetched %d) — the new head unread", n, x.SHA, x.FetchedMs)
	}
}

// What a commit starts off its path (a read here; a setup, a renewal, an
// unsubscription, a detection alike) ends with its engine: BeginShutdown
// cuts the read short — the provider never answered, nothing is written —
// and once the engine is closing nothing more starts.
func TestCIWorkEndsWithItsEngine(t *testing.T) {
	fx := newCIFix(t)
	root := fx.conv(t, "alice", true)
	fx.scm.SetChecks("acme/web", "feature", ciChecks(ciSHA1))
	w := fx.watchRow(t, root, "feature", ciSHA1, nil)
	arrived, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	fx.scm.mu.Lock()
	fx.scm.Hold = func(route string, r *http.Request) {
		if route == "GET /checks" {
			once.Do(func() { close(arrived) })
			select { // the provider never answers this one
			case <-release:
			case <-r.Context().Done():
			}
		}
	}
	fx.scm.mu.Unlock()
	t.Cleanup(func() { close(release) }) // before the fake's server closes
	later := func() {
		if err := fx.ag.db.Tx(func(t *DB) error { ciReadLater(t, w.ID); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	later()
	ciWithin(t, "the read at the provider", arrived)
	fx.ag.eng.BeginShutdown()
	ended := make(chan struct{})
	go func() { ciBG.Wait(); close(ended) }()
	ciWithin(t, "the read ending with its engine", ended)
	if x := fx.ag.db.ciWatchByID(w.ID); x.FetchedMs != 0 || x.Snapshot != "" {
		t.Fatalf("a read cut short wrote: fetched %d", x.FetchedMs)
	}
	ran := make(chan struct{}, 1)
	ciGo(func(context.Context) { ran <- struct{}{} }) // the engine closing: nothing starts
	ciBG.Wait()
	if len(ran) != 0 {
		t.Fatal("work started after the engine began to stop")
	}
}
