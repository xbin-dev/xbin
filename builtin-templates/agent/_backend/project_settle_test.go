package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// --- helpers --------------------------------------------------------------------------------

// restTask puts task n's run at rest (idle) and has its rest looked at, as
// a turn's end does once the platform's part is over.
func restTask(t *testing.T, d *DB, p *Project, n int64) *ProjectTask {
	t.Helper()
	k, err := d.taskByN(p.ID, n)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Tx(func(tx *DB) error {
		if err := tx.setStatus(k.RunID, statusIdle, 0, "", ""); err != nil {
			return err
		}
		settleCheck(tx, p, k)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return k
}

// taskViewN is task n as the API shows it.
func taskViewN(t *testing.T, d *DB, p *Project, n int64) TaskView {
	t.Helper()
	k, err := d.taskByN(p.ID, n)
	if err != nil {
		t.Fatal(err)
	}
	return d.projTaskView(p, k)
}

// holdCoordinator makes run wait for its person: it takes no wake (its
// events stop asking for one) and its turn never ends on its own — what a
// tool test calls is all that happens.
func holdCoordinator(t *testing.T, d *DB, run *Run) {
	t.Helper()
	if err := d.Tx(func(tx *DB) error { return tx.setStatus(run.ID, statusWaiting, 0, "", "") }); err != nil {
		t.Fatal(err)
	}
}

// eventTexts is pid's events of kind for task n, oldest first ("" kind: all).
func eventTexts(d *DB, pid, n int64, kind string) []string {
	var out []string
	for _, ev := range d.projectEvents(pid, 0, 1000) {
		if ev.N != n || (kind != "" && ev.Kind != kind) {
			continue
		}
		var b struct {
			Text string `json:"text"`
		}
		_ = json.Unmarshal(ev.Body, &b)
		out = append(out, b.Text)
	}
	return out
}

func setDeliver(t *testing.T, d *DB, p *Project, n int64, deliver string) {
	t.Helper()
	if _, err := d.q.Exec(`UPDATE project_tasks SET deliver=? WHERE project_id=? AND n=?`, deliver, p.ID, n); err != nil {
		t.Fatal(err)
	}
}

// --- the coordinator's decision ------------------------------------------------------------------

// A rest nothing decides is the coordinator's: "to settle" under Working
// (not Needs you), its update saying the decision is its own. task_settle
// settles it done with a line (the Done card's), hands it to the person
// (Needs you, counted as asking them), blocks it on a task (Working, a chip)
// — looked at again when that task settles — or on a pull request a task
// follows (again when it merges); a cycle goes to the person; work is a
// message back. What can't be settled says why.
func TestTaskSettleTool(t *testing.T) {
	fx := newCoordFix(t)
	d := fx.ag.db
	fx.p, _ = d.getProject(fx.p.ID) // as stored (its state filled)
	coord := fx.coordinator(t, asAlice, fx.p.ID)
	holdCoordinator(t, d, coord)
	for n := int64(1); n <= 5; n++ {
		fx.addTask(t, fx.p, n, "alice")
	}
	setDeliver(t, d, fx.p, 1, deliverAnswer)
	for n := int64(1); n <= 5; n++ {
		restTask(t, d, fx.p, n)
	}
	v := taskViewN(t, d, fx.p, 1)
	if v.Column != colWorking || v.State != taskToSettle || v.WaitingFor != "coordinator" || v.Settle == nil || v.Settle.State != settleCoord ||
		!strings.Contains(v.Settle.Note, "it delivers an answer") || v.Deliver != deliverAnswer {
		t.Fatalf("an answer task at rest: %s %s %s %+v %s", v.Column, v.State, v.WaitingFor, v.Settle, v.Deliver)
	}
	if v2 := taskViewN(t, d, fx.p, 2); v2.State != taskToSettle || v2.Deliver != deliverPR || !strings.Contains(v2.Settle.Note, "no pull request open (policy autoPR is off") {
		t.Fatalf("a PR task at rest with no PR: %s %+v", v2.State, v2.Settle)
	}
	ups := eventTexts(d, fx.p.ID, 1, pevTaskSettle)
	if len(ups) != 1 || !strings.HasPrefix(ups[0], "to settle — its turn ended with its answer ready") || !strings.Contains(ups[0], "task_settle (done, work, blocked or you") ||
		!strings.Contains(ups[0], "alice's Needs you") {
		t.Fatalf("the coordinator's update: %q", ups)
	}
	if c := d.projectView(fx.p, lvOwner).Counts; c[colNeedsYou] != 0 || c[countAsks] != 0 || c[colWorking] != 5 {
		t.Fatalf("to settle isn't Needs you: %v", c)
	}
	if line, _ := fx.tool(t, coord, "task_list", map[string]any{"state": taskToSettle}); !strings.Contains(line, "#1 Task 1 — to settle — its turn ended with its answer ready") ||
		!strings.Contains(line, "yours to decide (task_settle)") || !strings.Contains(line, "delivers an answer") {
		t.Fatalf("task_list: %s", line)
	}

	tool := func(args map[string]any) (string, error) { t.Helper(); return fx.tool(t, coord, "task_settle", args) }
	if _, err := tool(map[string]any{"task": 1, "state": "done"}); err == nil || !strings.Contains(err.Error(), "what it delivered") {
		t.Fatalf("done without its line: %v", err)
	}
	out, err := tool(map[string]any{"task": 1, "state": "done", "note": "Builds pass; the recipe is in the wiki"})
	if err != nil || !strings.Contains(out, "#1 settled done") {
		t.Fatalf("done: %v %s", err, out)
	}
	if v := taskViewN(t, d, fx.p, 1); v.Column != colDone || v.State != taskDone || v.Phase != phaseDone || v.Settle == nil ||
		v.Settle.Note != "Builds pass; the recipe is in the wiki" || v.Settle.By != srcCoordinator {
		t.Fatalf("settled done: %s %s %+v", v.Column, v.State, v.Settle)
	}

	// blocked on a task: Working, a chip, its block in the view
	if out, err := tool(map[string]any{"task": 2, "state": "blocked", "on": "#3", "note": "it needs #3's API"}); err != nil || !strings.Contains(out, "you get an update when #3 settles") {
		t.Fatalf("blocked on #3: %v %s", err, out)
	}
	if v := taskViewN(t, d, fx.p, 2); v.Column != colWorking || v.State != taskBlockedOn || v.WaitingFor != blockTask || v.Blocked == nil || v.Blocked.Task != 3 ||
		v.Blocked.Why != "it needs #3's API" || v.Settle != nil {
		t.Fatalf("blocked on a task: %s %s %s %+v %+v", v.Column, v.State, v.WaitingFor, v.Blocked, v.Settle)
	}
	// a cycle never unblocks itself: the one closing it goes to its person
	out, err = tool(map[string]any{"task": 3, "state": "blocked", "on": "2", "note": "it needs #2's UI"})
	if err != nil || !strings.Contains(out, "cycle (#3 → #2 → #3)") {
		t.Fatalf("a cycle: %v %s", err, out)
	}
	if v := taskViewN(t, d, fx.p, 3); v.Column != colNeedsYou || v.State != taskBlockedOn || v.WaitingFor != "you" || v.Blocked.On != blockPerson ||
		!strings.Contains(v.Blocked.Why, "a person decides which goes first") {
		t.Fatalf("the cycle's task: %s %s %+v", v.Column, v.State, v.Blocked)
	}
	// handed to the person: Needs you, asking them
	if _, err := tool(map[string]any{"task": 4, "state": "you", "note": "pick the API's shape: REST or RPC"}); err != nil {
		t.Fatal(err)
	}
	if v := taskViewN(t, d, fx.p, 4); v.Column != colNeedsYou || v.State != taskNeedsYou || v.Settle.State != settleYou || v.Settle.Note != "pick the API's shape: REST or RPC" {
		t.Fatalf("handed to the person: %s %s %+v", v.Column, v.State, v.Settle)
	}
	if c := d.projectView(fx.p, lvOwner).Counts; c[colNeedsYou] != 2 || c[countAsks] != 2 {
		t.Fatalf("what asks the person: %v", c)
	}
	// …and the project's Waiting for you lists them, with what they need
	w := callAs(t, fx.mux, asAlice, "GET", fmt.Sprintf("/projects/%d/needs", fx.p.ID), nil)
	var needs struct {
		Items []map[string]any `json:"items"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &needs)
	got := map[string]string{}
	for _, it := range needs.Items {
		got[fmt.Sprint(it["reason"])] = fmt.Sprint(it["text"])
	}
	if w.Code != 200 || got["handed"] != "pick the API's shape: REST or RPC" || !strings.Contains(got["blocked"], "a person decides which goes first") {
		t.Fatalf("GET needs: %d %v", w.Code, got)
	}
	if rows := needsByReason(t, fx, asCarol, "/needs", fx.p.ID); len(rows["handed"])+len(rows["blocked"]) != 0 {
		t.Fatalf("someone who can't act in it sees %v", rows)
	}
	// #3 settles: #2, blocked on it, is to settle again — said why
	if _, err := tool(map[string]any{"task": 3, "state": "done", "note": "the UI landed elsewhere"}); err != nil {
		t.Fatal(err)
	}
	if v := taskViewN(t, d, fx.p, 2); v.State != taskToSettle || v.Blocked != nil || !strings.Contains(v.Settle.Note, "what it was blocked on happened: #3 is done (the UI landed elsewhere)") {
		t.Fatalf("unblocked: %s %+v %+v", v.State, v.Blocked, v.Settle)
	}
	if ups := eventTexts(d, fx.p.ID, 2, pevTaskSettle); !strings.HasPrefix(ups[len(ups)-1], "to settle again — what it was blocked on happened: #3 is done") {
		t.Fatalf("#2's update: %q", ups)
	}
	// back to work: a message, its settling over
	if out, err := tool(map[string]any{"task": 5, "state": "work", "text": "also add the tests"}); err != nil || !strings.Contains(out, "task #5") {
		t.Fatalf("work: %v %s", err, out)
	}
	if k, _ := d.taskByN(fx.p.ID, 5); k.Settle != "" {
		t.Fatalf("sent back to work, still settling: %q", k.Settle)
	}
	// a pull request a task follows: blocked on it until it merges
	for n := int64(6); n <= 8; n++ {
		fx.addTask(t, fx.p, n, "alice")
	}
	k7, _ := d.taskByN(fx.p.ID, 7)
	b, _ := json.Marshal([]TaskPR{{Repo: "acme/web", Number: 12, State: "open", URL: "https://github.com/acme/web/pull/12"}})
	_ = d.setTask(k7.ID, map[string]any{"phase": phasePR, "prs": string(b)})
	restTask(t, d, fx.p, 6)
	if out, err := tool(map[string]any{"task": 6, "state": "blocked", "on": "acme/web#12", "note": "it builds on #12"}); err != nil || !strings.Contains(out, "when it merges or closes") {
		t.Fatalf("blocked on a PR: %v %s", err, out)
	}
	if v := taskViewN(t, d, fx.p, 6); v.State != taskBlockedOn || v.WaitingFor != blockPR || v.Blocked.PR != "https://github.com/acme/web/pull/12" {
		t.Fatalf("blocked on a PR: %s %s %+v", v.State, v.WaitingFor, v.Blocked)
	}
	_ = d.Tx(func(tx *DB) error {
		k, _ := tx.taskByN(fx.p.ID, 7)
		if err := mergeTaskPRs(tx, k, []TaskPR{{Repo: "acme/web", Number: 12, State: "merged", URL: "https://github.com/acme/web/pull/12"}}); err != nil {
			return err
		}
		k, _ = tx.taskByN(fx.p.ID, 7)
		onTaskChange(tx, fx.p, k, "prs")
		return nil
	})
	if v := taskViewN(t, d, fx.p, 6); v.State != taskToSettle || !strings.Contains(v.Settle.Note, "https://github.com/acme/web/pull/12 merged") {
		t.Fatalf("the PR merged: %s %+v", v.State, v.Settle)
	}
	// what can't be settled says why
	for _, c := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"task": 7, "state": "done", "note": "x"}, "its pull request settles it"},
		{map[string]any{"task": 1, "state": "done", "note": "x"}, "is done already"},
		{map[string]any{"task": 8, "state": "blocked", "on": "#1", "note": "x"}, "#1 is done already"},
		{map[string]any{"task": 8, "state": "blocked", "on": "#8", "note": "x"}, "isn't blocked on itself"},
		{map[string]any{"task": 8, "state": "blocked", "on": "acme/web#12", "note": "x"}, "merged already"},
		{map[string]any{"task": 8, "state": "maybe", "note": "x"}, "done, work, blocked or you"},
	} {
		if _, err := tool(c.args); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: %v, want %q", c.args, err, c.want)
		}
	}
	_ = d.Tx(func(tx *DB) error {
		k, _ := tx.taskByN(fx.p.ID, 8)
		return tx.setStatus(k.RunID, statusRunning, 0, "", "")
	})
	if _, err := tool(map[string]any{"task": 8, "state": "done", "note": "x"}); err == nil || !strings.Contains(err.Error(), "settle it once its turn has ended") {
		t.Fatalf("a working task settled: %v", err)
	}
}

// The coordinator doesn't decide: its turn that saw the update ended
// without settling — the task goes to its person now, said so; one that is
// never woken (it waits for its person) is bounded by settleBound. Never
// silently done, never stuck "to settle".
func TestSettleCoordinatorUndecided(t *testing.T) {
	fx := newCoordFix(t)
	d := fx.ag.db
	fx.p, _ = d.getProject(fx.p.ID) // as stored (its state filled)
	coord := fx.coordinator(t, asAlice, fx.p.ID)
	fakeOf(fx.ag).on(forRun(coord.ID, lastUser("#1 task.settle: to settle")), say("Noted, I'll look later."))
	fx.addTask(t, fx.p, 1, "alice")
	restTask(t, d, fx.p, 1)
	hwait(t, "the task handed to its person", func() bool { k, _ := d.taskByN(fx.p.ID, 1); return k.Settle == settleYou })
	v := taskViewN(t, d, fx.p, 1)
	if v.Column != colNeedsYou || v.State != taskNeedsYou || !strings.HasPrefix(v.Settle.Note, "the coordinator's turn ended without settling it") || v.Settle.By != "platform" {
		t.Fatalf("undecided: %s %s %+v", v.Column, v.State, v.Settle)
	}
	if c := d.projectView(fx.p, lvOwner).Counts; c[countAsks] != 1 {
		t.Fatalf("it asks its person: %v", c)
	}
	if ups := eventTexts(d, fx.p.ID, 1, pevTaskSettle); !strings.Contains(ups[len(ups)-1], "it waits in alice's Needs you now") {
		t.Fatalf("the coordinator isn't told: %q", ups)
	}

	// never woken: the bound
	holdCoordinator(t, d, coord)
	old := settleBound
	settleBound = 20 * time.Millisecond
	t.Cleanup(func() { settleBound = old })
	fx.addTask(t, fx.p, 2, "alice")
	restTask(t, d, fx.p, 2)
	if v := taskViewN(t, d, fx.p, 2); v.State != taskToSettle {
		t.Fatalf("not to settle: %s", v.State)
	}
	time.Sleep(40 * time.Millisecond)
	settlePass(fx.ag.eng)
	if v := taskViewN(t, d, fx.p, 2); v.State != taskNeedsYou || !strings.HasPrefix(v.Settle.Note, "the coordinator didn't settle it within") {
		t.Fatalf("past the bound: %s %+v", v.State, v.Settle)
	}
	// no coordinator: its person's at once (its answer is theirs, not counted as asking)
	other := insertTestProject(t, d, "bob")
	other, _ = d.getProject(other.ID)
	fx.addTask(t, other, 1, "bob")
	restTask(t, d, other, 1)
	if v := taskViewN(t, d, other, 1); v.Column != colNeedsYou || v.Settle == nil || v.Settle.State != settlePerson || !strings.Contains(v.Settle.Note, "no coordinator settles it") {
		t.Fatalf("no coordinator: %s %+v", v.Column, v.Settle)
	}
	if c := d.projectView(other, lvOwner).Counts; c[countAsks] != 0 || c[colNeedsYou] != 1 {
		t.Fatalf("no coordinator's counts: %v", c)
	}
}

// A person settles any task from the board, whatever its coordinator did:
// done from its rest (refused while it works, and for a PR's task), open a
// done one again (its next turn theirs); a person's own message to a task
// makes its rest theirs, and opens a done one.
func TestSettleByPerson(t *testing.T) {
	fx := newCoordFix(t)
	d := fx.ag.db
	fx.p, _ = d.getProject(fx.p.ID) // as stored (its state filled)
	coord := fx.coordinator(t, asAlice, fx.p.ID)
	holdCoordinator(t, d, coord)
	_, r1 := fx.addTask(t, fx.p, 1, "alice")
	restTask(t, d, fx.p, 1)
	settle := func(c caller, run int64, body map[string]any) (int, TaskView) {
		t.Helper()
		w := callAs(t, fx.mux, c, "POST", fmt.Sprintf("/runs/%d/task/settle", run), body)
		var out struct {
			Task TaskView `json:"task"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out.Task
	}
	if code, _ := settle(asCarol, r1.ID, map[string]any{"state": "done"}); code != 403 && code != 404 {
		t.Fatalf("someone else settles it: %d", code)
	}
	if code, _ := settle(asAlice, r1.ID, map[string]any{"state": "later"}); code != 400 {
		t.Fatalf("a state that isn't one: %d", code)
	}
	code, v := settle(asAlice, r1.ID, map[string]any{"state": "done", "note": "read it, all good"})
	if code != 200 || v.Phase != phaseDone || v.Column != colDone || v.Settle.By != "alice" || v.Settle.Note != "read it, all good" {
		t.Fatalf("done by a person: %d %+v", code, v)
	}
	code, v = settle(asAlice, r1.ID, map[string]any{"state": "open"})
	if code != 200 || v.Phase != phaseOpen || v.Column != colNeedsYou || v.Settle.State != settlePerson {
		t.Fatalf("open again: %d %s %s %+v", code, v.Phase, v.Column, v.Settle)
	}
	if c := d.projectView(fx.p, lvOwner).Counts; c[countAsks] != 0 {
		t.Fatalf("its person's own rest asks them: %v", c)
	}
	// refused: working, a PR's
	_, r2 := fx.addTask(t, fx.p, 2, "alice")
	_ = d.Tx(func(tx *DB) error { return tx.setStatus(r2.ID, statusRunning, 0, "", "") })
	if code, _ := settle(asAlice, r2.ID, map[string]any{"state": "done"}); code != 409 {
		t.Fatalf("a working task settled done: %d", code)
	}
	k3, r3 := fx.addTask(t, fx.p, 3, "alice")
	openPRs(t, d, k3)
	if code, _ := settle(asAlice, r3.ID, map[string]any{"state": "done"}); code != 409 {
		t.Fatalf("a PR's task settled done: %d", code)
	}
	// a person's own message: a done task opens, its rest is theirs
	if code, _ := settle(asAlice, r1.ID, map[string]any{"state": "done"}); code != 200 {
		t.Fatalf("done again: %d", code)
	}
	projectHumanMessage(r1, who{kind: whoUser, user: "alice"})
	if k, _ := d.taskByN(fx.p.ID, 1); k.Phase != phaseOpen || k.Settle != settlePerson {
		t.Fatalf("written to: %s %s", k.Phase, k.Settle)
	}
}

// The owner's stuck task #1 (v0.3.87): made before D272 — no deliverable
// recorded — its turn answered, its dream round wrote two pages and
// answered, no pull request, and it sat in Needs you with "answered" told
// to the coordinator twice. After the upgrade the settle loop's first look
// offers it to the coordinator, which settles it done: nothing in Needs you.
func TestSettleLegacyStuckTask(t *testing.T) {
	fx := newCoordFix(t)
	d := fx.ag.db
	// the takeover's own first look ran beside the planting below and,
	// on a loaded machine, after part of it: it settled the task before
	// the "before" check. Planted after it, the look below is the first.
	select {
	case <-fx.ag.eng.settleLooked:
	case <-time.After(engineDrain):
		t.Fatal("the settle loop's first look never ended")
	}
	fx.p, _ = d.getProject(fx.p.ID) // as stored (its state filled)
	coord := fx.coordinator(t, asAlice, fx.p.ID)
	k, run := fx.addTask(t, fx.p, 1, "alice")
	// the shape: idle with its answer, a dream round over, two answered updates delivered, the round's note
	_ = d.Tx(func(tx *DB) error { return tx.setStatus(run.ID, statusIdle, 0, "", "") })
	_ = d.setTask(k.ID, map[string]any{"last": "web: `make test` passed (412 tests, 3m10s)", "turn_by": srcDream})
	d.putDream(k, dreamRow{Dreams: 1, LastDream: true, StartedMs: nowMs() - 60000})
	for _, text := range []string{"answered (web: `make test` passed)", "answered (Wrote build-and-test and index.)"} {
		addProjectEventTx(t, d, fx.p.ID, 1, pevTaskState, text, false)
	}
	addProjectEventTx(t, d, fx.p.ID, 1, pevNote, "the dream round wrote the wiki: build-and-test (v1), index (v1)", false)
	_, _ = d.q.Exec(`UPDATE project_events SET delivered=? WHERE project_id=?`, nowMs(), fx.p.ID)
	if v := taskViewN(t, d, fx.p, 1); v.Column != colNeedsYou || v.State != taskNeedsYou || v.Settle != nil || v.Deliver != deliverPR {
		t.Fatalf("the stuck task before the upgrade's first look: %s %s %+v", v.Column, v.State, v.Settle)
	}
	fakeOf(fx.ag).on(forRun(coord.ID, lastUser("#1 task.settle: to settle")),
		callTools(tc("s1", "task_settle", `{"task": 1, "state": "done", "note": "ran the builds and tests; the wiki has the recipe"}`))).once()
	settleRecover(context.Background(), fx.ag.eng)
	hwait(t, "the coordinator settling #1", func() bool { k, _ := d.taskByN(fx.p.ID, 1); return k.Phase == phaseDone })
	v := taskViewN(t, d, fx.p, 1)
	if v.Column != colDone || v.Settle.Note != "ran the builds and tests; the wiki has the recipe" {
		t.Fatalf("after: %s %+v", v.Column, v.Settle)
	}
	if c := d.projectView(fx.p, lvOwner).Counts; c[colNeedsYou] != 0 || c[countAsks] != 0 {
		t.Fatalf("Needs you after: %v", c)
	}
	ups := eventTexts(d, fx.p.ID, 1, pevTaskSettle)
	if len(ups) != 2 || !strings.HasPrefix(ups[0], "to settle — its turn ended with no pull request open") || !strings.HasPrefix(ups[1], "settled done by coordinator") {
		t.Fatalf("the updates: %q", ups)
	}
	// a second look changes nothing
	settleRecover(context.Background(), fx.ag.eng)
	if n := len(eventTexts(d, fx.p.ID, 1, pevTaskSettle)); n != 2 {
		t.Fatalf("looked at twice: %d updates", n)
	}
}

// A PR task is as before: told the platform opens its pull request, and
// with one open its pull request's states decide — never "to settle".
// The settle columns arrive on a database from before (the migration is
// idempotent).
func TestSettlePRTaskUnchanged(t *testing.T) {
	fx := newCoordFix(t)
	d := fx.ag.db
	fx.p, _ = d.getProject(fx.p.ID) // as stored (its state filled)
	coord := fx.coordinator(t, asAlice, fx.p.ID)
	holdCoordinator(t, d, coord)
	k, _ := fx.addTask(t, fx.p, 1, "alice")
	openPRs(t, d, k)
	restTask(t, d, fx.p, 1)
	if v := taskViewN(t, d, fx.p, 1); v.Column != colPR || v.State != taskAwaitingReview || v.Settle != nil {
		t.Fatalf("a PR's task at rest: %s %s %+v", v.Column, v.State, v.Settle)
	}
	if ups := eventTexts(d, fx.p.ID, 1, pevTaskSettle); len(ups) != 0 {
		t.Fatalf("a PR's task to settle: %q", ups)
	}
	pr := projectPrompt(d, fx.p, k, false)
	if !strings.Contains(pr, "commit to it and push it") || strings.Contains(pr, "delivers its answer") {
		t.Fatalf("a PR task's brief:\n%s", pr)
	}
	setDeliver(t, d, fx.p, 1, deliverAnswer)
	k, _ = d.taskByN(fx.p.ID, 1)
	pr = projectPrompt(d, fx.p, k, false)
	if !strings.Contains(pr, "This task delivers its answer, not a pull request") || strings.Contains(pr, "opens its pull request") || strings.Contains(pr, "push it (`git push`)") {
		t.Fatalf("an answer task's brief:\n%s", pr)
	}
	if err := d.addSettleColumns(); err != nil {
		t.Fatalf("the migration twice: %v", err)
	}
	if _, _, err := fx.ag.createTask(context.Background(), coordWho("alice"), fx.p, TaskSpec{Text: "x", Deliver: "a-zip"}); err == nil || !strings.Contains(err.Error(), "deliver:") {
		t.Fatalf("a deliverable that isn't one: %v", err)
	}
}

// A coding agent's wiki with no page yet: the brief and the dream round
// say its copy appears with the first — no folder is missing.
func TestSettleWikiWordsEmpty(t *testing.T) {
	fx, runID := harnessTaskFix(t, "fix the header", nil)
	d := fx.ag.db
	hwait(t, "the coding agent's first turn", turnOver(fx.ag, runID))
	k := d.taskByRun(runID)
	p, _ := d.getProject(k.ProjectID)
	brief := wikiBrief(d, p, k, false)
	if !strings.Contains(brief, "the project wiki has no pages yet") || !strings.Contains(brief, "nothing is missing") || strings.Contains(brief, "index.md is the map") {
		t.Fatalf("an empty wiki's brief:\n%s", brief)
	}
	dream := dreamText(d, p, k, true, false)
	if !strings.Contains(dream, "The wiki has no pages yet: its read-only copy, "+wikiDir(p)+", appears with the first.") || strings.Contains(dream, "The wiki's pages are in") {
		t.Fatalf("an empty wiki's dream round:\n%s", dream)
	}
	zero := int64(0)
	if _, err := d.wikiPut(p.ID, wikiActor{By: "alice"}, wikiChange{Slug: "notes", Title: "Notes", Body: "Build with make.", Base: &zero}); err != nil {
		t.Fatal(err)
	}
	if dream := dreamText(d, p, k, true, false); !strings.Contains(dream, "The wiki's pages are in "+wikiDir(p)) {
		t.Fatalf("a wiki with a page's dream round:\n%s", dream)
	}
}

// The dream round's page files: a header gone wrong is refused with why
// (never a page by the file's name, never page text), a header naming
// another page than its file too.
func TestSettleDreamPageHeaders(t *testing.T) {
	for _, c := range []struct {
		file, text, slug, err string
	}{
		{"notes.md", "<!-- wiki: notes version 3 -->\n# Notes\n\nbody", "notes", ""},
		{"notes.md", "# Notes\n\nno header: a new page", "notes", ""},
		{"notes.md", "<!-- wiki: notes v3 -->\n# Notes\n\nbody", "notes", "isn't the header"},
		{"notes.md", "<!--wiki:notes-->\nbody", "notes", "isn't the header"},
		{"notes.md", "<!-- wiki: other version 1 -->\nbody", "other", "names the page \"other\" but the file is notes.md"},
	} {
		pg := parseDreamPage(c.file, c.text)
		if pg.slug != c.slug || (c.err == "") != (pg.err == "") || (c.err != "" && !strings.Contains(pg.err, c.err)) || (c.err == "" && strings.Contains(pg.body, "<!--")) {
			t.Errorf("%q: slug %q err %q body %q", c.text, pg.slug, pg.err, pg.body)
		}
	}
}

// The starter's task #1 rests before its coordinator is made (the starter
// makes it with its message, after the dream round): its rest waits for
// that step — never "no coordinator: yours" — and is the coordinator's
// once the message went (the race a loaded run found).
func TestSettleWaitsForStarterCoordinator(t *testing.T) {
	fx := newCoordFix(t)
	d := fx.ag.db
	fx.p, _ = d.getProject(fx.p.ID)
	fx.addTask(t, fx.p, 1, "alice")
	setDeliver(t, d, fx.p, 1, deliverAnswer)
	if err := d.putStarter(fx.p.ID, starterRec{By: "alice", Build: stDone, Wiki: stDue, Task: 1, Dream: drOver}); err != nil {
		t.Fatal(err)
	}
	restTask(t, d, fx.p, 1)
	if v := taskViewN(t, d, fx.p, 1); v.State != taskWorking || v.Settle != nil {
		t.Fatalf("before the starter's message: %s %+v", v.State, v.Settle)
	}
	coord := fx.coordinator(t, asAlice, fx.p.ID)
	holdCoordinator(t, d, coord)
	_ = d.Tx(func(tx *DB) error {
		r, _ := tx.starterOf(fx.p.ID)
		r.Wiki = stDone
		_ = tx.putStarter(fx.p.ID, r)
		starterSettle(tx, fx.p, r)
		return nil
	})
	if v := taskViewN(t, d, fx.p, 1); v.State != taskToSettle {
		t.Fatalf("after the starter's message: %s %+v", v.State, v.Settle)
	}
}

// A task that delivers an answer settles itself done (D282): the starter's
// task #1 once its wiki step is over, an answer task nobody's coordinator
// watches; not one a coordinator reads, nor one with no answer, a question,
// a pull request, or a dream round still pending.
func TestSettleAnswerTaskSettlesItself(t *testing.T) {
	fx := newCoordFix(t)
	d := fx.ag.db
	fx.p, _ = d.getProject(fx.p.ID)
	setLast := func(n int64, last string) {
		k, _ := d.taskByN(fx.p.ID, n)
		_ = d.setTask(k.ID, map[string]any{"last": last})
	}
	// 1: the starter's task, answer recorded, wiki step over → done
	fx.addTask(t, fx.p, 1, "alice")
	setDeliver(t, d, fx.p, 1, deliverAnswer)
	setLast(1, "go test ./... passed")
	if err := d.putStarter(fx.p.ID, starterRec{By: "alice", Build: stDone, Wiki: stWait, Task: 1, Dream: drOver}); err != nil {
		t.Fatal(err)
	}
	restTask(t, d, fx.p, 1)
	if v := taskViewN(t, d, fx.p, 1); v.State != taskWorking {
		t.Fatalf("before the starter's wiki step: %s", v.State)
	}
	_ = d.Tx(func(tx *DB) error {
		r, _ := tx.starterOf(fx.p.ID)
		r.Wiki = stDone
		_ = tx.putStarter(fx.p.ID, r)
		starterSettle(tx, fx.p, r)
		return nil
	})
	k, _ := d.taskByN(fx.p.ID, 1)
	if k.Phase != phaseDone || k.SettleNote == "" {
		t.Fatalf("the starter's task: phase %s note %q", k.Phase, k.SettleNote)
	}
	// 2: no answer → not done
	fx.addTask(t, fx.p, 2, "")
	setDeliver(t, d, fx.p, 2, deliverAnswer)
	restTask(t, d, fx.p, 2)
	if k, _ := d.taskByN(fx.p.ID, 2); k.Phase != phaseOpen {
		t.Fatalf("no answer: %s", k.Phase)
	}
	// 3: answer, no coordinator (creator "") → done
	fx.addTask(t, fx.p, 3, "")
	setDeliver(t, d, fx.p, 3, deliverAnswer)
	setLast(3, "the answer")
	restTask(t, d, fx.p, 3)
	if k, _ := d.taskByN(fx.p.ID, 3); k.Phase != phaseDone {
		t.Fatalf("no coordinator: %s", k.Phase)
	}
	// 4: a pull-request task with an answer is untouched
	fx.addTask(t, fx.p, 4, "")
	setLast(4, "the answer")
	restTask(t, d, fx.p, 4)
	if k, _ := d.taskByN(fx.p.ID, 4); k.Phase != phaseOpen {
		t.Fatalf("a PR task: %s", k.Phase)
	}
	// 5: its creator has a coordinator: done all the same, the coordinator told
	coord := fx.coordinator(t, asAlice, fx.p.ID)
	holdCoordinator(t, d, coord)
	fx.addTask(t, fx.p, 5, "alice")
	setDeliver(t, d, fx.p, 5, deliverAnswer)
	setLast(5, "the answer")
	restTask(t, d, fx.p, 5)
	if k, _ := d.taskByN(fx.p.ID, 5); k.Phase != phaseDone || k.SettleBy != "platform" {
		t.Fatalf("a coordinated answer task: %s by %q", k.Phase, k.SettleBy)
	}
	if ups := eventTexts(d, fx.p.ID, 5, pevTaskSettle); len(ups) != 1 || !strings.HasPrefix(ups[0], "settled done by platform") {
		t.Fatalf("the coordinator's update: %q", ups)
	}
	// 6: waiting on a question: untouched, Needs you
	fx.addTask(t, fx.p, 6, "alice")
	setDeliver(t, d, fx.p, 6, deliverAnswer)
	setLast(6, "which one?")
	k6, _ := d.taskByN(fx.p.ID, 6)
	_ = d.Tx(func(tx *DB) error {
		if err := tx.setStatus(k6.RunID, statusWaiting, 0, "", ""); err != nil {
			return err
		}
		settleCheck(tx, fx.p, k6)
		return nil
	})
	if k, _ := d.taskByN(fx.p.ID, 6); k.Phase != phaseOpen {
		t.Fatalf("a waiting task: %s", k.Phase)
	}
	if v := taskViewN(t, d, fx.p, 6); v.State != taskNeedsYou {
		t.Fatalf("a waiting task: %s", v.State)
	}
	// 7: its dream round is active: Waiting (Working), not done
	fx.addTask(t, fx.p, 7, "alice")
	setDeliver(t, d, fx.p, 7, deliverAnswer)
	setLast(7, "the answer")
	k7, _ := d.taskByN(fx.p.ID, 7)
	d.putDream(k7, dreamRow{Active: true})
	restTask(t, d, fx.p, 7)
	if k, _ := d.taskByN(fx.p.ID, 7); k.Phase != phaseOpen || k.Settle != settleWait {
		t.Fatalf("a pending dream round: %s %q", k.Phase, k.Settle)
	}
	if v := taskViewN(t, d, fx.p, 7); v.Column != colWorking {
		t.Fatalf("a pending dream round: %s %s", v.Column, v.State)
	}
}
