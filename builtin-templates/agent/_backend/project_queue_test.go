package main

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// heldProject is a project whose workspace never gets ready (its setup
// waits for a file nobody makes): its tasks' runs park at the gate —
// holding their slots — so the queue is all that moves.
func heldProject(t *testing.T, fx *projFix, maxTasks int) ProjectView {
	t.Helper()
	script, _ := holdSetup(fx)
	return fx.newProject(t, asAlice, map[string]any{"repos": []map[string]any{{"repo": "acme/web", "setup": script}},
		"policy": map[string]any{"maxTasks": maxTasks}})
}

// startDelivered: task n's start reached its run's inbox (or the run took it).
func startDelivered(fx *projFix, pid, n int64) bool {
	for _, in := range fx.ag.db.queuedInputs(pid, n) {
		if in.Kind == "start" {
			return false
		}
	}
	return true
}

// Starts go oldest first, while fewer than maxTasks tasks hold a slot; a
// slot freed lets the next one in.
func TestQueueFIFOAndSlots(t *testing.T) {
	fx := newProjFix(t)
	p := heldProject(t, fx, 2)
	var runs []int64
	for i := 1; i <= 3; i++ {
		_, id := fx.newTask(t, asAlice, p.ID, map[string]any{"text": fmt.Sprintf("task %d", i)})
		runs = append(runs, id)
	}
	waitFor(t, "two tasks holding slots", func() bool { return fx.ag.db.slotsUsed(p.ID) == 2 })
	if !startDelivered(fx, p.ID, 1) || !startDelivered(fx, p.ID, 2) || startDelivered(fx, p.ID, 3) {
		t.Fatalf("starts: 1 %v, 2 %v, 3 %v", startDelivered(fx, p.ID, 1), startDelivered(fx, p.ID, 2), startDelivered(fx, p.ID, 3))
	}
	k3, _ := fx.ag.db.taskByN(p.ID, 3)
	if v := fx.ag.db.projTaskView(nil, k3); v.WaitingFor != "slot" || v.Column != colQueued {
		t.Fatalf("task 3 waits for: %q (%s)", v.WaitingFor, v.Column)
	}
	// the halt: nothing starts
	_ = fx.ag.db.putSetting("halt", "1")
	if w := callAs(t, fx.mux, asAlice, "POST", fmt.Sprintf("/projects/%d/tasks/1/cancel", p.ID), map[string]any{}); w.Code != 200 {
		t.Fatalf("cancel: %d %s", w.Code, w.Body)
	}
	waitForOr(t, "run #1 to be canceled", func() bool { return statusOf(fx.ag.db, runs[0]) == statusCanceled },
		func() string { return runDump(fx.ag.eng, fx.ag.db, runs[0]) })
	time.Sleep(50 * time.Millisecond)
	if startDelivered(fx, p.ID, 3) {
		t.Fatal("the pump started a task while the agent is halted")
	}
	// a person's message lifts the halt: the worker sees it and pumps the
	// queue (nothing here runs the pump by hand)
	if !fx.ag.resumeIfHalted(0) {
		t.Fatal("the halt stayed")
	}
	waitFor(t, "task 3's start", func() bool { return startDelivered(fx, p.ID, 3) })
	waitFor(t, "task 3 holding the freed slot", func() bool { return fx.ag.db.slotsUsed(p.ID) == 2 })
}

// A run waiting for a person holds its slot.
//
// Task 1 is made to wait only once the engine is done with it: its first
// turn taken (nothing left in its inbox), no wake set and no actor on it.
// Forged earlier — parked at the setup gate with its start still in the
// inbox and the gate's wake armed — the engine woke it, took the start as
// the person's answer and rested it, freeing the slot by the rules (2 in
// 30 under -race).
func TestWaitingRunHoldsSlot(t *testing.T) {
	fx := newProjFix(t)
	p := fx.newProject(t, asAlice, map[string]any{"policy": map[string]any{"maxTasks": 1}})
	_, r1 := fx.newTask(t, asAlice, p.ID, map[string]any{"text": "one"})
	waitFor(t, "task 1's first turn", func() bool {
		r, _ := fx.ag.db.getRun(r1)
		return r.Status == statusIdle && len(fakeOf(fx.ag).callsFor(r1)) == 1
	})
	waitQuiet(t, fx.ag)
	// task 1 now waits for a person (an approval, say)
	if err := fx.ag.db.setStatus(r1, statusWaiting, 0, "may I?", `{"kind":"approval"}`); err != nil {
		t.Fatal(err)
	}
	fx.newTask(t, asAlice, p.ID, map[string]any{"text": "two"})
	projectPump(p.ID)
	time.Sleep(50 * time.Millisecond)
	if startDelivered(fx, p.ID, 2) {
		t.Fatal("a waiting task's slot was given away")
	}
	if s := statusOf(fx.ag.db, r1); s != statusWaiting {
		t.Fatalf("task 1 is %s, not waiting: the check above proved nothing", s)
	}
	// it takes its answer and rests: its slot is free, and the status
	// change runs the pump
	if err := fx.ag.db.setStatus(r1, statusIdle, 0, "", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "task 2's start", func() bool { return startDelivered(fx, p.ID, 2) })
}

// An input held for a park (the coordinator's, an event's) waits while its
// run waits for a person, and is delivered once it doesn't.
func TestHoldParkInput(t *testing.T) {
	fx := newProjFix(t)
	p := fx.newProject(t, asAlice, nil)
	_, r1 := fx.newTask(t, asAlice, p.ID, map[string]any{"text": "one"})
	waitFor(t, "the first turn", func() bool {
		r, _ := fx.ag.db.getRun(r1)
		return r.Status == statusIdle && len(fakeOf(fx.ag).callsFor(r1)) == 1
	})
	// it asks the person something (ask_user's park)
	if err := fx.ag.db.setStatus(r1, statusWaiting, 0, "which one?", ""); err != nil {
		t.Fatal(err)
	}
	err := fx.ag.db.Tx(func(t2 *DB) error {
		_, err := queueTaskInput(t2, taskInput{Project: p.ID, N: 1, Kind: "input", Text: "the coordinator says hi", Source: srcCoordinator, HoldPark: true})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if ins := fx.ag.db.queuedInputs(p.ID, 1); len(ins) != 1 {
		r, _ := fx.ag.db.getRun(r1)
		var b strings.Builder
		for _, row := range fx.ag.db.inboxRows(`WHERE run_id=? ORDER BY id`, r1) {
			fmt.Fprintf(&b, "\n  inbox %d %s %q delivered=%d", row.ID, row.Kind, clip(row.Body.Text, 60), row.DeliveredAt)
		}
		steps, _ := fx.ag.db.steps(r1)
		for _, st := range steps {
			fmt.Fprintf(&b, "\n  step %s %s", st.Kind, clip(st.Detail, 100))
		}
		t.Fatalf("the held input left the queue while its run waits for a person: %+v; run %s %q%s", ins, r.Status, r.Pending, b.String())
	}
	// a dedupe key queues once
	_ = fx.ag.db.Tx(func(t2 *DB) error {
		for i := 0; i < 2; i++ {
			_, _ = queueTaskInput(t2, taskInput{Project: p.ID, N: 1, Kind: "input", Text: "ci failed", Source: srcEvent, HoldPark: true, Dedupe: "ci:1:abc"})
		}
		return nil
	})
	if ins := fx.ag.db.queuedInputs(p.ID, 1); len(ins) != 2 {
		t.Fatalf("a dedupe key queued twice: %d", len(ins))
	}
	if err := fx.ag.db.setStatus(r1, statusIdle, 0, "", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the held inputs delivered", func() bool { return len(fx.ag.db.queuedInputs(p.ID, 1)) == 0 })
	var framed bool
	for _, r := range fx.ag.db.inboxRows(`WHERE run_id=?`, r1) {
		framed = framed || (r.Body.Source == srcCoordinator && r.Body.Text == "[message from the project coordinator]\nthe coordinator says hi")
	}
	if !framed {
		t.Fatalf("the coordinator's input, framed: %+v", fx.ag.db.inboxRows(`WHERE run_id=?`, r1))
	}
	k, _ := fx.ag.db.taskByN(p.ID, 1)
	if k.TurnBy != srcEvent {
		t.Fatalf("turn_by: %q", k.TurnBy)
	}
}

// Pumps back to back never give out more than maxTasks slots: a start
// delivered but not yet taken up by its run holds its slot.
func TestPumpsBackToBack(t *testing.T) {
	fx := newProjFix(t)
	p := heldProject(t, fx, 2)
	for i := 1; i <= 6; i++ {
		fx.newTask(t, asAlice, p.ID, map[string]any{"text": fmt.Sprintf("task %d", i)})
	}
	waitFor(t, "two runs parked", func() bool { return fx.ag.db.slotsUsed(p.ID) == 2 })
	delivered := func() int { return 6 - len(fx.ag.db.queuedInputs(p.ID, 0)) }
	if n := delivered(); n != 2 {
		t.Fatalf("delivered with two slots: %d", n)
	}
	// two more slots, written past the route (whose change would pump):
	// three pumps at once fill them, and no more
	if _, err := fx.ag.db.q.Exec(`UPDATE projects SET policy=json_set(policy, '$.maxTasks', 4) WHERE id=?`, p.ID); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		projectPump(p.ID)
	}
	if n, used := delivered(), fx.ag.db.slotsUsed(p.ID); n != 4 || used != 4 {
		t.Fatalf("three pumps at once: %d starts delivered, %d slots used (max 4)", n, used)
	}
	waitFor(t, "four runs parked", func() bool {
		n := 0
		ks, _ := fx.ag.db.tasksWhere(`WHERE project_id=?`, p.ID)
		for _, k := range ks {
			if r, err := fx.ag.db.getRun(k.RunID); err == nil && r.Status == statusSleep {
				n++
			}
		}
		return n == 4
	})
	for i := 0; i < 3; i++ {
		projectPump(p.ID)
	}
	if n := delivered(); n != 4 {
		t.Fatalf("after the runs took their starts: %d delivered", n)
	}
}

// A task cancelled once its start is in its run's inbox but before the run
// took it — its pass not come yet, as on a loaded machine — has its run
// cancelled, as when the turn had begun (the gate's park). Before, the
// start was dropped and the run left idle as if nothing had been asked.
// No pass of the run comes between the test's write and the cancel — the
// engine owns nothing until then (a pass that read the start before the
// cancel: TestCancelWhileAPassParksTheStart) — and the cancel writes no
// status of the run's: its pass, once the engine takes over again, rests
// it cancelled.
func TestCancelBeforeTheStartIsTaken(t *testing.T) {
	fx := newProjFix(t)
	p := heldProject(t, fx, 1)
	_, runID := fx.newTask(t, asAlice, p.ID, map[string]any{"text": "task 1"})
	waitStatus(t, fx.ag.db, runID, statusSleep)                    // parked by the gate, its start in the inbox
	fx.newTask(t, asAlice, p.ID, map[string]any{"text": "task 2"}) // queued behind it: one slot
	if startDelivered(fx, p.ID, 2) {
		t.Fatal("task 2 started with task 1 holding the one slot")
	}
	pauseEngine(t, fx.ag.eng)
	if _, err := fx.ag.db.q.Exec(`UPDATE runs SET status=?, pending='', wake_at=0 WHERE id=?`, statusIdle, runID); err != nil {
		t.Fatal(err) // as before its pass took the start
	}
	if len(fx.ag.db.undelivered(runID)) == 0 {
		t.Fatal("no start waiting in the inbox")
	}
	pr, _ := fx.ag.db.getProject(p.ID)
	k, _ := fx.ag.db.taskByN(p.ID, 1)
	if err := fx.ag.cancelTask(pr, k, who{kind: whoUser, user: "alice"}, ""); err != nil {
		t.Fatal(err)
	}
	rows := fx.ag.db.undelivered(runID)
	if st := statusOf(fx.ag.db, runID); st != statusIdle || len(rows) != 1 || rows[0].Kind != inboxCancel || !rows[0].Body.Rest {
		t.Fatalf("the run after the cancel, before its pass: %s; %s", st, runDump(fx.ag.eng, fx.ag.db, runID))
	}
	resumeEngine(fx.ag.eng)
	waitForOr(t, "task 1's run cancelled by its pass", func() bool { return statusOf(fx.ag.db, runID) == statusCanceled },
		func() string { return runDump(fx.ag.eng, fx.ag.db, runID) })
	waitQuiet(t, fx.ag)
	if st, n := statusOf(fx.ag.db, runID), len(fx.ag.db.undelivered(runID)); st != statusCanceled || n != 0 {
		t.Fatalf("the run after its pass: %s, %d rows waiting", st, n)
	}
	// its turn's end as a stop's: the slot it held goes to the next task
	waitFor(t, "task 2's start, in the freed slot", func() bool { return startDelivered(fx, p.ID, 2) })
}

// pauseEngine has e own nothing — no pass starts (Engine.Poke) — once its
// actors have ended, until resumeEngine.
func pauseEngine(t *testing.T, e *Engine) {
	t.Helper()
	e.mu.Lock()
	e.owned = false
	e.mu.Unlock()
	waitFor(t, "the engine's actors to end", func() bool { e.mu.Lock(); defer e.mu.Unlock(); return len(e.actors) == 0 })
}

// resumeEngine gives e its ownership back, and it looks at every run with
// something to do, as a takeover does (Engine.recover).
func resumeEngine(e *Engine) {
	e.mu.Lock()
	e.owned = true
	e.mu.Unlock()
	e.recover()
}

// A task cancelled while its run's first pass is between reading the start
// from the inbox and the workspace gate's park — the seam holds it there,
// the order a loaded machine gave TestQueueFIFOAndSlots — ends cancelled,
// its slot freed. The cancel found the run resting with its start not yet
// taken; the pass, going on from what it had read, parked the run over the
// cancel: it slept on, its inbox empty, holding the slot.
func TestCancelWhileAPassParksTheStart(t *testing.T) {
	var target atomic.Int64 // the project whose task 1's start the seam holds
	held, release := make(chan int64, 1), make(chan struct{})
	var holdOnce, freeOnce sync.Once
	free := func() { freeOnce.Do(func() { close(release) }) }
	old := passInboxRead
	passInboxRead = func(run *Run, rows []*InboxRow) {
		pid := target.Load()
		if pid == 0 || !slices.ContainsFunc(rows, func(r *InboxRow) bool { return r.ClientID == startClientID(pid, 1) }) {
			return
		}
		holdOnce.Do(func() { held <- run.ID; <-release })
	}
	t.Cleanup(func() { passInboxRead = old }) // registered first: runs after the engine stops
	fx := newProjFix(t)
	t.Cleanup(free) // before the fixture's own end: a held pass never outlives the test
	p := heldProject(t, fx, 1)
	target.Store(p.ID)
	_, runID := fx.newTask(t, asAlice, p.ID, map[string]any{"text": "task 1"})
	select {
	case id := <-held:
		if id != runID {
			t.Fatalf("the seam held run #%d, not task 1's #%d", id, runID)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("no pass of task 1's run read its start")
	}
	if st := statusOf(fx.ag.db, runID); st != statusIdle {
		t.Fatalf("task 1's run before its pass parks it: %s", st)
	}
	fx.newTask(t, asAlice, p.ID, map[string]any{"text": "task 2"}) // queued behind it: one slot
	if startDelivered(fx, p.ID, 2) {
		t.Fatal("task 2 started with task 1 holding the one slot")
	}
	_ = fx.ag.db.putSetting("halt", "1") // as in TestQueueFIFOAndSlots
	if w := callAs(t, fx.mux, asAlice, "POST", fmt.Sprintf("/projects/%d/tasks/1/cancel", p.ID), map[string]any{}); w.Code != 200 {
		t.Fatalf("cancel: %d %s", w.Code, w.Body)
	}
	free() // the pass goes on with the start it read
	waitQuiet(t, fx.ag)
	if st, n := statusOf(fx.ag.db, runID), len(fx.ag.db.undelivered(runID)); st != statusCanceled || n != 0 {
		t.Fatalf("task 1's run after the cancel and the pass: %s, %d rows waiting; %s", st, n, runDump(fx.ag.eng, fx.ag.db, runID))
	}
	if !fx.ag.resumeIfHalted(0) {
		t.Fatal("the halt stayed")
	}
	waitFor(t, "task 2's start, in the freed slot", func() bool { return startDelivered(fx, p.ID, 2) })
}
