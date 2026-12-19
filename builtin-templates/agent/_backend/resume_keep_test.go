package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestKeepWakeUp: a person's partition keeps its way back registered while
// it idles (resume_keep.go) — xbind revokes a stopping partition's token
// before it exits, so leaveWakeUp's calls at the exit are refused. Once its
// takeover cleared the jobs it registers the `wake` a sleeping run needs,
// never twice, deletes it when nothing waits, registers nothing while an
// engine holds the partition, and an idle coding agent's reclaim is a
// `wake` too; unpartitioned and at the global instance it does nothing.
func TestKeepWakeUp(t *testing.T) {
	var mu sync.Mutex
	var calls []string
	fakeGateway(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == "PUT" && r.URL.Path == "/api/xbin/cron/jobs":
			var j map[string]any
			_ = json.NewDecoder(r.Body).Decode(&j)
			calls = append(calls, fmt.Sprintf("put %v %v", j["name"], j["schedule"]))
		case r.Method == "DELETE":
			calls = append(calls, "delete "+strings.TrimPrefix(r.URL.Path, "/api/xbin/cron/jobs/"))
		}
		w.WriteHeader(200)
	}))
	take := func() string {
		mu.Lock()
		defer mu.Unlock()
		out := strings.Join(calls, "; ")
		calls = nil
		return out
	}
	t.Setenv("XBIN_COMPONENT", "apps/agent")
	old := wakeKeepDelay
	wakeKeepDelay = time.Millisecond
	t.Cleanup(func() { wakeKeepDelay = old })

	// newTestAgent's, in alice's partition, with the gateway's calls on: its
	// takeover clears the jobs through the fake gateway, then keeps them
	setMode(t, modeUser, "alice")
	d := newTestDB(t)
	ag := &Agent{db: d, repl: newReplRegistry(), toolSem: make(chan struct{}, maxToolsGlobal),
		blobs: newMemBlobs(), blobCache: newBlobCache(8 << 20)}
	e := newEngine(d, ag, &fakeLLM{t: t, gates: map[string]chan struct{}{}}, "")
	ag.keepWakeUp(time.Now()) // before its takeover cleared the jobs: nothing
	e.takeOver()
	t.Cleanup(func() { e.Shutdown(2 * time.Second) })
	waitFor(t, "the takeover's clear, then the keeper ready", func() bool {
		ag.wakeKeep.mu.Lock()
		defer ag.wakeKeep.mu.Unlock()
		return ag.wakeKeep.ready && !ag.wakeKeep.pending
	})
	if got := take(); got != "delete resume; delete heartbeat; delete wake" {
		t.Fatalf("the takeover's calls: %s (nothing registered: nothing waits)", got)
	}
	now := time.Now()
	id, _ := d.createRun("x", "", 0)
	wake := now.Add(2 * time.Hour).Unix()
	_, _ = d.q.Exec(`UPDATE runs SET status='sleeping', wake_at=? WHERE id=?`, wake, id)
	ag.keepWakeUpSoon()
	want := "put wake " + wakeSchedule(wake)
	waitFor(t, "the sleeping run's wake, registered while idle", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return strings.Join(calls, "; ") == want
	})
	take()
	ag.keepWakeUp(now)
	if got := take(); got != "" {
		t.Fatalf("the same wake again: %s", got)
	}

	// while an engine holds the partition (a timer armed): nothing
	ag.eng.mu.Lock()
	ag.eng.timers[id] = time.NewTimer(time.Hour)
	ag.eng.mu.Unlock()
	ag.wakeKeep.run.Lock() // a look already past its busy check (the engine's hold releases schedule them) ends first
	ag.wakeKeep.run.Unlock()
	take()
	_, _ = d.q.Exec(`UPDATE runs SET status='waiting_input', wake_at=0 WHERE id=?`, id)
	ag.keepWakeUp(now)
	if got := take(); got != "" {
		t.Fatalf("while held: %s", got)
	}
	ag.eng.mu.Lock()
	ag.eng.timers[id].Stop()
	delete(ag.eng.timers, id)
	ag.eng.mu.Unlock()
	// nothing waits any more (a person's answer does): the wake goes
	ag.keepWakeUp(now)
	if got := take(); got != "delete wake" {
		t.Fatalf("nothing to wait for: %s", got)
	}

	// an idle coding agent: its reclaim's minute
	old2 := harnessIdleTest
	harnessIdleTest = 15 * time.Minute
	t.Cleanup(func() { harnessIdleTest = old2 })
	_, _ = d.q.Exec(`UPDATE runs SET engine='harness', status='idle' WHERE id=?`, id)
	last := now.Add(-time.Minute).UnixMilli()
	if _, err := d.q.Exec(`INSERT INTO harness_sessions (run_id, provider, ref, exec_id, state, last_active_ms) VALUES (?, 'fake', 'apps/cs|b', 'e1', 'live', ?)`,
		id, last); err != nil {
		t.Fatal(err)
	}
	ag.keepWakeUp(now)
	if got, w := take(), "put wake "+wakeSchedule(time.UnixMilli(last).Add(15*time.Minute).Unix()); got != w {
		t.Fatalf("an idle coding agent: %s (want %s)", got, w)
	}

	// the global instance: nothing
	setMode(t, modeGlobal, "")
	ag.keepWakeUp(now)
	ag.keepWakeUpSoon()
	time.Sleep(20 * time.Millisecond)
	if got := take(); got != "" {
		t.Fatalf("the global instance: %s", got)
	}
}

// busy follows the hold's rule: the project worker's live jobs keep the
// partition up, so the keeper leaves its jobs alone meanwhile.
func TestBusyCountsProjectJobs(t *testing.T) {
	e := &Engine{owned: true}
	if e.busy() {
		t.Fatal("an idle engine is busy")
	}
	w := &projWorker{e: e, busy: map[int64]bool{}}
	projWorkers.Lock()
	projWorkers.m[e] = w
	projWorkers.Unlock()
	t.Cleanup(func() {
		projWorkers.Lock()
		delete(projWorkers.m, e)
		projWorkers.Unlock()
	})
	w.mu.Lock()
	w.pending = true
	w.mu.Unlock()
	if !e.busy() {
		t.Fatal("live project jobs: not busy")
	}
	w.mu.Lock()
	w.pending, w.busy[7] = false, true
	w.mu.Unlock()
	if !e.busy() {
		t.Fatal("a running project job: not busy")
	}
}

// covers the takeover's clearing against the exit's way back (owner.go
// clearWakeJobs, Engine.Shutdown): a backend stopped while its takeover's
// delete of the last owner's `resume` is still on its way leaves its own
// `resume` only once that delete is answered, and the clearing sends
// nothing after the stop — the way back stays registered. Before, nothing
// waited for the clearing: the exit registered `resume`, the delete landed
// after it (then `heartbeat`'s), and a backend stopped right after its
// takeover, with work pending, was never started again.
func TestTakeoverClearingEndsBeforeTheExitsWakeUp(t *testing.T) {
	var mu sync.Mutex
	jobs := map[string]bool{"resume": true, "heartbeat": true} // what the last owner left
	var calls []string
	onItsWay, answer := make(chan struct{}), make(chan struct{})
	var held, answered sync.Once
	fakeGateway(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/api/xbin/cron/jobs/")
		if r.Method == "PUT" {
			var j map[string]any
			_ = json.NewDecoder(r.Body).Decode(&j)
			name, _ = j["name"].(string)
		}
		if name != "resume" && name != "heartbeat" { // the scm loop's `wake` (scm_poll.go): not the clearing's
			w.WriteHeader(200)
			return
		}
		if r.Method == "DELETE" && name == "resume" {
			first := false
			held.Do(func() { first = true })
			if first { // a gateway slow to answer the clearing's first delete — until the exit registers, if it does
				close(onItsWay)
				select {
				case <-answer:
				case <-time.After(300 * time.Millisecond):
				}
			}
		}
		mu.Lock()
		defer mu.Unlock()
		if r.Method == "PUT" {
			jobs[name] = true
			calls = append(calls, "put "+name)
			answered.Do(func() { close(answer) })
		} else {
			delete(jobs, name)
			calls = append(calls, "delete "+name)
		}
		w.WriteHeader(200)
	}))
	t.Setenv("XBIN_COMPONENT", "apps/agent")
	d := newTestDB(t)
	ag := &Agent{db: d, repl: newReplRegistry(), toolSem: make(chan struct{}, maxToolsGlobal),
		blobs: newMemBlobs(), blobCache: newBlobCache(8 << 20)}
	e := newEngine(d, ag, &fakeLLM{t: t, gates: map[string]chan struct{}{}}, "")
	prevAg, prevEng := projAgent.Load(), projEngine.Load()
	t.Cleanup(func() {
		if prevAg != nil && projAgent.CompareAndSwap(ag, prevAg) {
			projEngine.CompareAndSwap(e, prevEng)
		}
	})
	e.takeOver()
	select {
	case <-onItsWay:
	case <-time.After(10 * time.Second):
		t.Fatal("the takeover never cleared the last owner's resume job")
	}
	e.BeginShutdown() // the stop, while that delete is on its way…
	id, _ := d.createRun("x", "", 0)
	_, _ = d.q.Exec(`UPDATE runs SET status='queued' WHERE id=?`, id) // …with work that needs the way back (no actor takes it: the engine stops)
	e.Shutdown(2 * time.Second)
	e.clearing.Wait()
	mu.Lock()
	got, kept := strings.Join(calls, "; "), jobs["resume"]
	mu.Unlock()
	if got != "delete resume; put resume" || !kept {
		t.Fatalf("the gateway's calls: %s (resume kept: %v) — want the clearing's delete answered first, the exit's resume after, nothing more", got, kept)
	}
}
