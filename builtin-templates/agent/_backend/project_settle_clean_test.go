package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// cleanupJobs is task k's cleanup jobs, as "state" each, oldest first.
func cleanupJobs(d *DB, k *ProjectTask) []string {
	var out []string
	for _, j := range d.jobsWhere(`WHERE task_id=? AND kind=? ORDER BY id`, k.ID, pjCleanup) {
		out = append(out, j.State)
	}
	return out
}

// A task settled done ends like a closed one (D272): its workspace is
// cleaned up as policy cleanup.onClose says — the same cleanup job, the
// same refusal of work that isn't pushed — once doneCleanHold is over, and
// kept when the policy keeps a closed task's. Back to work on it: a
// cleanup still queued (the hold) is dropped; a refused one is over (its
// workspace was never touched: ready again); one under way, or a workspace
// already gone, is refused in words — the gone one with a new task's form,
// its answer attached. A person writing to a task whose workspace is gone
// talks to it as to a merged one's: it stays done.
func TestSettleDoneCleansUp(t *testing.T) {
	fx := newCoordFix(t)
	d := fx.ag.db
	fx.p, _ = d.getProject(fx.p.ID)
	hold := doneCleanHold
	doneCleanHold = 0 // its cleanup at once (the hold: below)
	t.Cleanup(func() { doneCleanHold = hold })
	coord := fx.coordinator(t, asAlice, fx.p.ID)
	holdCoordinator(t, d, coord)
	for n := int64(1); n <= 5; n++ {
		fx.addTask(t, fx.p, n, "alice")
		restTask(t, d, fx.p, n)
	}

	// the coordinator settles #1 done: its cleanup runs (no checkout here: nothing to remove)
	if _, err := fx.tool(t, coord, "task_settle", map[string]any{"task": 1, "state": "done", "note": "the flake is a race in the cache"}); err != nil {
		t.Fatal(err)
	}
	k1, _ := d.taskByN(fx.p.ID, 1)
	if js := cleanupJobs(d, k1); len(js) != 1 {
		t.Fatalf("done: its cleanup, as a closed task's: %v", js)
	}
	hwait(t, "#1's workspace cleaned up", func() bool { k, _ := d.taskByN(fx.p.ID, 1); return k.WS == wsCleaned })
	_, _ = d.q.Exec(`UPDATE project_tasks SET last=? WHERE id=?`, "The cache's lock is taken twice; see cache.go:88.", k1.ID)

	// Back to work on it: refused in words, with a new task's form, its answer attached
	w := callAs(t, fx.mux, asAlice, "POST", fmt.Sprintf("/runs/%d/task/settle", k1.RunID), map[string]any{"state": "open"})
	var refused struct {
		Error    string `json:"error"`
		Refusal  string `json:"refusal"`
		FollowUp struct {
			Title, Text, Deliver, Size string
			Repos                      []string
		} `json:"followUp"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &refused)
	if w.Code != 409 || refused.Refusal != "cleaned" || !strings.Contains(refused.Error, "#1's workspace was cleaned up") ||
		refused.FollowUp.Title != "Follow-up: Task 1" || !strings.HasPrefix(refused.FollowUp.Text, "Follow-up to task 1 (Task 1)") ||
		!strings.Contains(refused.FollowUp.Text, "The cache's lock is taken twice; see cache.go:88.") ||
		!strings.Contains(refused.FollowUp.Text, "the flake is a race in the cache") || refused.FollowUp.Deliver != deliverPR ||
		len(refused.FollowUp.Repos) != 1 || refused.FollowUp.Repos[0] != "web" {
		t.Fatalf("Back to work on a cleaned task: %d %s", w.Code, w.Body)
	}
	if k, _ := d.taskByN(fx.p.ID, 1); k.Phase != phaseDone {
		t.Fatalf("refused, yet opened: %s", k.Phase)
	}
	// writing to it: a conversation about a done task, as a merged one's — it stays done
	r1, _ := d.getRun(k1.RunID)
	projectHumanMessage(r1, who{kind: whoUser, user: "alice"})
	if k, _ := d.taskByN(fx.p.ID, 1); k.Phase != phaseDone {
		t.Fatalf("a message opened a task whose workspace is gone: %s", k.Phase)
	}

	// done with its cleanup still queued (held here): Back to work drops it
	settleDoneHeld := func(n int64, jobState string) *ProjectTask {
		t.Helper()
		var k *ProjectTask
		fx.ag.eng.mu.Lock()
		epoch := fx.ag.eng.epoch
		fx.ag.eng.mu.Unlock()
		if err := d.Tx(func(tx *DB) error {
			k, _ = tx.taskByN(fx.p.ID, n)
			settleDoneTx(tx, fx.p, k, "alice", "")
			_, err := tx.q.Exec(`UPDATE project_jobs SET next_ms=?, state=?, epoch=? WHERE task_id=? AND kind=?`, nowMs()+3600e3, jobState, epoch, k.ID, pjCleanup)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return k
	}
	k2 := settleDoneHeld(2, pjQueued)
	if w := callAs(t, fx.mux, asAlice, "POST", fmt.Sprintf("/runs/%d/task/settle", k2.RunID), map[string]any{"state": "open"}); w.Code != 200 {
		t.Fatalf("Back to work with its cleanup queued: %d %s", w.Code, w.Body)
	}
	if k, _ := d.taskByN(fx.p.ID, 2); k.Phase != phaseOpen || k.WS != wsReady || k.Settle != settlePerson {
		t.Fatalf("opened again: %s %s %s", k.Phase, k.WS, k.Settle)
	}
	if js := cleanupJobs(d, k2); len(js) != 1 || js[0] != pjDone {
		t.Fatalf("its queued cleanup is dropped: %v", js)
	}
	// its cleanup under way: refused, said so
	k3 := settleDoneHeld(3, pjRunning)
	if w := callAs(t, fx.mux, asAlice, "POST", fmt.Sprintf("/runs/%d/task/settle", k3.RunID), map[string]any{"state": "open"}); w.Code != 409 ||
		!strings.Contains(w.Body.String(), "is being cleaned up") {
		t.Fatalf("Back to work while its cleanup runs: %d %s", w.Code, w.Body)
	}
	_, _ = d.q.Exec(`UPDATE project_jobs SET state=? WHERE task_id=? AND kind=?`, pjDone, k3.ID, pjCleanup)
	// its cleanup refused (work that isn't pushed — nothing was removed): ready again, by Back to work or a message
	for _, n := range []int64{4, 5} {
		k := settleDoneHeld(n, pjDone)
		_ = d.Tx(func(tx *DB) error {
			setWS(tx, fx.p, k, wsBlocked, `{"repos":[{"slug":"web","dirty":1,"unpushed":0}]}`)
			return nil
		})
	}
	k4, _ := d.taskByN(fx.p.ID, 4)
	if w := callAs(t, fx.mux, asAlice, "POST", fmt.Sprintf("/runs/%d/task/settle", k4.RunID), map[string]any{"state": "open"}); w.Code != 200 {
		t.Fatalf("Back to work after a refused cleanup: %d %s", w.Code, w.Body)
	}
	k5, _ := d.taskByN(fx.p.ID, 5)
	r5, _ := d.getRun(k5.RunID)
	projectHumanMessage(r5, who{kind: whoUser, user: "alice"})
	for _, n := range []int64{4, 5} {
		if k, _ := d.taskByN(fx.p.ID, n); k.Phase != phaseOpen || k.WS != wsReady || k.Error != "" {
			t.Fatalf("#%d opened again after a refused cleanup: %s %s %q", n, k.Phase, k.WS, k.Error)
		}
	}

	// the hold: a done task's cleanup waits doneCleanHold
	doneCleanHold = time.Hour
	fx.addTask(t, fx.p, 7, "alice")
	restTask(t, d, fx.p, 7)
	if _, err := fx.tool(t, coord, "task_settle", map[string]any{"task": 7, "state": "done", "note": "answered"}); err != nil {
		t.Fatal(err)
	}
	k7, _ := d.taskByN(fx.p.ID, 7)
	if js := d.jobsWhere(`WHERE task_id=? AND kind=?`, k7.ID, pjCleanup); len(js) != 1 || js[0].State != pjQueued || js[0].NextMs < nowMs()+59*60e3 {
		t.Fatalf("its cleanup held: %s", jobsDump(d, fx.p.ID))
	}

	// the policy keeps a closed task's workspace: a done one's is kept too
	_, _ = d.q.Exec(`UPDATE projects SET policy=? WHERE id=?`, `{"cleanup":{"onMerge":true,"onClose":false}}`, fx.p.ID)
	fx.p, _ = d.getProject(fx.p.ID)
	fx.addTask(t, fx.p, 6, "alice")
	restTask(t, d, fx.p, 6)
	if _, err := fx.tool(t, coord, "task_settle", map[string]any{"task": 6, "state": "done", "note": "nothing to change"}); err != nil {
		t.Fatal(err)
	}
	if k6, _ := d.taskByN(fx.p.ID, 6); len(cleanupJobs(d, k6)) != 0 || k6.WS != wsReady {
		t.Fatalf("onClose off: %v %s", cleanupJobs(d, k6), k6.WS)
	}
}
