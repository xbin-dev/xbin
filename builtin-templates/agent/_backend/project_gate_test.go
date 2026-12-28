package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A setup script that waits for a file the test makes: the workspace stays
// preparing until the test says so.
func holdSetup(fx *projFix) (script, release string) {
	release = filepath.Join(fx.box.Home, "go-on")
	return fmt.Sprintf("while [ ! -e %q ]; do sleep 0.05; done; echo prepared", release), release
}

// The gate parks a task's turn while its workspace is prepared — status
// sleeping, pendingState {kind: project}, its message left in the inbox,
// no model call — and lets it run once the workspace is ready.
func TestGateParksAndResumes(t *testing.T) {
	fx := newProjFix(t)
	script, release := holdSetup(fx)
	p := fx.newProject(t, asAlice, map[string]any{"repos": []map[string]any{{"repo": "acme/web", "setup": script}}})
	_, runID := fx.newTask(t, asAlice, p.ID, map[string]any{"text": "do the thing"})
	waitFor(t, "the gate's park", func() bool {
		r, _ := fx.ag.db.getRun(runID)
		ps := parsePending(r.Pending)
		return r.Status == statusSleep && ps.Kind == pendKindProject && ps.Project != nil && ps.Project.N == 1
	})
	time.Sleep(50 * time.Millisecond)
	if n := len(fakeOf(fx.ag).callsFor(runID)); n != 0 {
		t.Fatalf("a parked task called the model %d times", n)
	}
	if rows := fx.ag.db.undelivered(runID); len(rows) == 0 || rows[0].Body.Text != "do the thing" {
		t.Fatalf("the start isn't waiting in the inbox: %+v", rows)
	}
	// a person's own message waits too
	if w := callAs(t, fx.mux, asAlice, "POST", fmt.Sprintf("/runs/%d/message", runID), map[string]any{"text": "and this"}); w.Code != 200 {
		t.Fatalf("a message to a parked task: %d %s", w.Code, w.Body)
	}
	if err := os.WriteFile(release, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	fx.waitWS(t, p.ID, 1, wsReady)
	waitFor(t, "the turn after the park", func() bool {
		r, _ := fx.ag.db.getRun(runID)
		return r != nil && resting(r.Status) && len(fakeOf(fx.ag).callsFor(runID)) > 0
	})
	r, _ := fx.ag.db.getRun(runID)
	if parsePending(r.Pending).Kind != "" {
		t.Fatalf("still parked: %s", r.Pending)
	}
	msgs, _ := fx.ag.db.messages(runID, false)
	var users []string
	for _, m := range msgs {
		if m.Role == "user" {
			users = append(users, m.Content)
		}
	}
	if len(users) != 2 || users[0] != "do the thing" || users[1] != "and this" {
		t.Fatalf("what reached the model: %q", users)
	}
}

// A cancel always passes the gate, and a parked task stops for good: the
// start the gate kept in its inbox goes with the turn that never began, so
// nothing parks it again at the gate's next look and nothing runs once the
// workspace is ready. (Left there, the run was canceled only until its next
// pass — any step of its workspace pokes it — and then sleeping again: the
// cancel didn't stick, and the turn ran when the workspace was ready.)
func TestGateLetsCancelThrough(t *testing.T) {
	fx := newProjFix(t)
	script, release := holdSetup(fx)
	p := fx.newProject(t, asAlice, map[string]any{"repos": []map[string]any{{"repo": "acme/web", "setup": script}}})
	_, runID := fx.newTask(t, asAlice, p.ID, map[string]any{"text": "do the thing"})
	waitStatus(t, fx.ag.db, runID, statusSleep)
	if w := callAs(t, fx.mux, asAlice, "POST", fmt.Sprintf("/runs/%d/cancel", runID), nil); w.Code != 200 {
		t.Fatalf("cancel: %d %s", w.Code, w.Body)
	}
	// the cancel's own note: a later park, were there one, leaves it alone
	waitFor(t, "the cancel to stop the parked turn", func() bool {
		steps, _ := fx.ag.db.steps(runID)
		for _, s := range steps {
			if s.Kind == "note" && strings.Contains(s.Detail, `"cancelled"`) {
				return true
			}
		}
		return false
	})
	// nothing of the parked turn waits any more: neither the cancel nor the
	// start (which would park it again)
	if rows := fx.ag.db.undelivered(runID); len(rows) != 0 {
		t.Fatalf("after the cancel the task's inbox still holds %d rows (the first: %s %q): the gate parks it again", len(rows), rows[0].Kind, rows[0].Body.Text)
	}
	// the workspace becomes ready, and the gate looks again: still canceled
	if err := os.WriteFile(release, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	fx.waitWS(t, p.ID, 1, wsReady)
	fx.ag.eng.Poke(runID) // its actor is there from here on, until the pass this asks for is done
	waitFor(t, "the gate's look after the workspace was ready", func() bool {
		fx.ag.eng.mu.Lock()
		defer fx.ag.eng.mu.Unlock()
		return fx.ag.eng.actors[runID] == nil
	})
	if r, _ := fx.ag.db.getRun(runID); r == nil || r.Status != statusCanceled || parsePending(r.Pending).Kind != "" {
		t.Fatalf("the cancelled task after its workspace was ready: %+v", r)
	}
	if n := len(fakeOf(fx.ag).callsFor(runID)); n != 0 {
		t.Fatalf("the model was called %d times", n)
	}
	var tv TaskView
	w := callAs(t, fx.mux, asAlice, "GET", fmt.Sprintf("/projects/%d/tasks/1", p.ID), nil)
	if json.Unmarshal(w.Body.Bytes(), &tv) != nil || tv.RunStatus != statusCanceled {
		t.Fatalf("the task: %s", w.Body)
	}
}

// A built-in task takes a subagent's place at the model-call gate — never a
// person's last slot; a coordinator and an ordinary conversation are
// top-level.
func TestTaskClassAtModelGate(t *testing.T) {
	ag, _ := accessFixture(t)
	p := insertTestProject(t, ag.db, "alice")
	mk := func(st runStamp, cfg Config) *Run {
		r, err := ag.startRunOpts(runOpts{Title: "x", Cfg: cfg, Hold: true, Stamp: st})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	tc := defaultConfig()
	tc.Project = &ProjectRef{ID: p.ID, Role: projRoleTask, N: 1}
	task := mk(runStamp{Owner: "alice", Origin: originProject, OriginID: p.ID}, tc)
	cc := defaultConfig()
	cc.Project = &ProjectRef{ID: p.ID, Role: projRoleCoordinator}
	coord := mk(runStamp{Owner: "alice", Origin: originProject, OriginID: p.ID, SessionKey: coordSessionKey(p.ID, "alice")}, cc)
	chat := mk(runStamp{Owner: "alice", Origin: "chat"}, defaultConfig())
	kid, _ := ag.db.createRun("kid", "{}", chat.ID)
	kidRun, _ := ag.db.getRun(kid)
	for _, c := range []struct {
		name string
		run  *Run
		top  bool
	}{{"task", task, false}, {"coordinator", coord, true}, {"chat", chat, true}, {"subagent", kidRun, false}} {
		if got := ag.eng.modelGateTop(c.run); got != c.top {
			t.Errorf("%s: top-level at the model-call gate = %v, want %v", c.name, got, c.top)
		}
	}
}

// A sign-in the provider asks for parks the task (waiting for a person,
// /needs reason project) until it is done; then the workspace is made.
func TestSigninParksTask(t *testing.T) {
	var signin atomic.Bool
	signin.Store(true)
	old := scmEnsureCreds
	scmEnsureCreds = func(ctx context.Context, p *Project, k *ProjectTask, ref string, left time.Duration) error {
		if k != nil && signin.Load() {
			return &scmError{Status: 409, Refusal: scmRefSignin, Message: "sign in to GitHub"}
		}
		return old(ctx, p, k, ref, left) // signed in: the credential is written (scmCredsDue reads it)
	}
	t.Cleanup(func() { scmEnsureCreds = old }) // registered first: runs after the engine stops
	fx := newProjFix(t)
	l := withWire(fx.ag, 0)
	p := fx.newProject(t, asAlice, nil)
	_, runID := fx.newTask(t, asAlice, p.ID, map[string]any{"text": "go"})
	fx.waitWS(t, p.ID, 1, wsSignin)
	waitFor(t, "the sign-in park", func() bool {
		r, _ := fx.ag.db.getRun(runID)
		ps := parsePending(r.Pending)
		return r.Status == statusWaiting && ps.Kind == pendKindProject && ps.Project.WS == wsSignin
	})
	w := callAs(t, fx.mux, asAlice, "GET", "/needs", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"reason":"project"`) {
		t.Fatalf("/needs: %d %s", w.Code, w.Body)
	}
	r, _ := fx.ag.db.getRun(runID)
	if !strings.Contains(r.Result, "sign in to github.com") {
		t.Fatalf("the park's words: %q", r.Result)
	}
	// alice is told, and it stands until she signed in (D438)
	ref := fmt.Sprintf("needs:%d", runID)
	waitFor(t, "alice told", func() bool { return l.stands("alice") == "login "+ref })
	if n := l.row("alice", ref); !strings.HasPrefix(n.Title, "Sign in to github.com — ") || !n.Needs || n.Level != "important" {
		t.Fatalf("what alice is told: %+v", n)
	}
	// its start waits in the inbox, yet is no work of the engine's: the
	// person's sign-in ends the park (hasWork, userWake count the job)
	var all, work int
	_ = fx.ag.db.q.QueryRow(`SELECT count(*) FROM inbox i WHERE i.run_id=? AND i.delivered_at=0`, runID).Scan(&all)
	_ = fx.ag.db.q.QueryRow(`SELECT count(*) FROM inbox i WHERE i.run_id=? AND i.delivered_at=0 AND `+fx.ag.db.gateHeld(), runID).Scan(&work)
	if all == 0 || work != 0 {
		t.Fatalf("the parked start: %d in the inbox, %d counted as work", all, work)
	}
	signin.Store(false)
	_, _ = fx.ag.db.q.Exec(`UPDATE project_jobs SET next_ms=0 WHERE state='waiting'`)
	kickProjectWorker()
	fx.waitWS(t, p.ID, 1, wsReady)
	waitFor(t, "the turn after the sign-in", func() bool { return len(fakeOf(fx.ag).callsFor(runID)) > 0 })
	fx.ag.needs.notifyWait()
	if got := l.stands("alice"); got != "" {
		t.Fatalf("signed in, and still asked: %q", got)
	}
}

// The device code is in the view of the person who must sign in, and in no
// one else's — nor in a stream event.
func TestDeviceCodeOnlyToRequester(t *testing.T) {
	old, oldP := scmEnsureCreds, scmPendingSignin
	scmEnsureCreds = func(_ context.Context, _ *Project, k *ProjectTask, _ string, _ time.Duration) error {
		if k != nil {
			return &scmError{Status: 409, Refusal: scmRefSignin, Message: "sign in"}
		}
		return nil
	}
	scmPendingSignin = func(user, scm string) *scmSignin {
		if user == "alice" && scm == "apps/scm-github" {
			return &scmSignin{URL: "https://github.com/login/device", UserCode: "WDJB-MJHT"}
		}
		return nil
	}
	t.Cleanup(func() { scmEnsureCreds, scmPendingSignin = old, oldP })
	fx := newProjFix(t)
	p := fx.newProject(t, asAlice, map[string]any{"share": map[string]any{"members": []map[string]any{{"user": "carol", "role": "participant"}}}})
	_, runID := fx.newTask(t, asAlice, p.ID, map[string]any{"text": "go"})
	waitStatus(t, fx.ag.db, runID, statusWaiting)
	for _, path := range []string{"/runs/%d/view", "/runs/%d/task", "/runs/%d"} {
		u := fmt.Sprintf(path, runID)
		if w := callAs(t, fx.mux, asAlice, "GET", u, nil); w.Code != 200 || !strings.Contains(w.Body.String(), "WDJB-MJHT") {
			t.Errorf("alice's %s lacks her code: %d %s", u, w.Code, clip(w.Body.String(), 400))
		}
		if w := callAs(t, fx.mux, asCarol, "GET", u, nil); w.Code != 200 || strings.Contains(w.Body.String(), "WDJB-MJHT") {
			t.Errorf("carol's %s: %d (the code shown: %v)", u, w.Code, strings.Contains(w.Body.String(), "WDJB-MJHT"))
		}
	}
	r, _ := fx.ag.db.getRun(runID)
	if b, _ := json.Marshal(runSummary(r)); strings.Contains(string(b), "WDJB") || strings.Contains(r.Pending, "WDJB") {
		t.Fatal("the stored park or the run event carries the code")
	}
}

// A sign-in park holds while the prepare step looks again (every 10 s, and
// whenever another job of the project ends): the task never goes back to
// preparing for the look, so its run never leaves the park that shows the
// device code.
func TestSigninParkHoldsThroughPrepare(t *testing.T) {
	old, oldHooks := scmEnsureCreds, taskChangedHooks
	scmEnsureCreds = func(_ context.Context, _ *Project, k *ProjectTask, _ string, _ time.Duration) error {
		if k != nil {
			return &scmError{Status: 409, Refusal: scmRefSignin, Message: "sign in"}
		}
		return nil
	}
	var mu sync.Mutex
	var moves []string
	taskChangedHooks = append(append([]func(*DB, *Project, *ProjectTask, string){}, oldHooks...), func(_ *DB, _ *Project, k *ProjectTask, what string) {
		if what == "ws" {
			mu.Lock()
			moves = append(moves, k.WS)
			mu.Unlock()
		}
	})
	t.Cleanup(func() { scmEnsureCreds, taskChangedHooks = old, oldHooks }) // registered first: runs after the engine stops
	fx := newProjFix(t)
	p := fx.newProject(t, asAlice, nil)
	_, runID := fx.newTask(t, asAlice, p.ID, map[string]any{"text": "go"})
	waitStatus(t, fx.ag.db, runID, statusWaiting)
	prep := func() *ProjectJob {
		js := fx.ag.db.jobsWhere(`WHERE project_id=? AND kind=? ORDER BY id DESC LIMIT 1`, p.ID, pjPrepare)
		if len(js) == 0 {
			t.Fatalf("no prepare job: %s", jobsDump(fx.ag.db, p.ID))
		}
		return js[0]
	}
	before := prep().Updated
	waitFor(t, "the clock past the park", func() bool { return nowMs() > before })
	mu.Lock()
	moves = nil
	mu.Unlock()
	// the step's next look, now
	_, _ = fx.ag.db.q.Exec(`UPDATE project_jobs SET next_ms=0 WHERE project_id=? AND kind=? AND state='waiting'`, p.ID, pjPrepare)
	kickProjectWorker()
	waitForOr(t, "the prepare step's next look", func() bool {
		j := prep()
		return j.Updated > before && j.State == pjWaiting
	}, func() string { return workerDump(fx.ag.eng, fx.ag.db, p.ID, before) })
	mu.Lock()
	defer mu.Unlock()
	if len(moves) != 0 {
		t.Fatalf("the task's workspace moved while it waited for the sign-in: %v", moves)
	}
	if r, _ := fx.ag.db.getRun(runID); r.Status != statusWaiting || parsePending(r.Pending).Project.WS != wsSignin {
		t.Fatalf("the park: %s %s", r.Status, r.Pending)
	}
}

// A task's brief is the same bytes from one turn to the next (the prompt
// cache stays warm); a failed setup's output is in it, framed untrusted.
func TestProjectPromptStable(t *testing.T) {
	fx := newProjFix(t)
	p := fx.newProject(t, asAlice, map[string]any{"repos": []map[string]any{{"repo": "acme/web", "setup": "echo boom-from-setup; exit 3"}},
		"policy": map[string]any{"instructions": "Use tabs.", "checks": []string{"go test ./..."}}})
	_, runID := fx.newTask(t, asAlice, p.ID, map[string]any{"text": "first"})
	waitFor(t, "the first turn", func() bool {
		r, _ := fx.ag.db.getRun(runID)
		return resting(r.Status) && len(fakeOf(fx.ag).callsFor(runID)) == 1
	})
	if w := callAs(t, fx.mux, asAlice, "POST", fmt.Sprintf("/runs/%d/message", runID), map[string]any{"text": "second"}); w.Code != 200 {
		t.Fatal(w.Body)
	}
	waitFor(t, "the second turn", func() bool {
		r, _ := fx.ag.db.getRun(runID)
		return resting(r.Status) && len(fakeOf(fx.ag).callsFor(runID)) == 2
	})
	calls := fakeOf(fx.ag).callsFor(runID)
	a, b := asString(calls[0].Msgs[0].Content), asString(calls[1].Msgs[0].Content)
	if a != b {
		t.Fatalf("the system prompt changed between turns:\n%s\n---\n%s", a, b)
	}
	for _, want := range []string{"Use tabs.", "`go test ./...`", "The setup script failed for web (exit 3)", "[untrusted", "boom-from-setup"} {
		if !strings.Contains(a, want) {
			t.Errorf("the brief lacks %q:\n%s", want, a)
		}
	}
}

// A provider whose fresh credential lasts 16 minutes with its refresh due in
// 6 (scm-github's shape, late in a person's sign-in) mustn't park the turn:
// the gate used to call it due (its refresh inside the 10-minute margin)
// while the renewal called it fresh and minted nothing — the run slept for
// good. The credential's expiry alone decides, as the renewal judges it.
func TestCredsShortRefreshDoesNotStrand(t *testing.T) {
	old := scmEnsureCreds
	scmEnsureCreds = func(ctx context.Context, p *Project, k *ProjectTask, ref string, left time.Duration) error {
		err := old(ctx, p, k, ref, left)
		if err == nil { // as the provider hands it out late in a sign-in
			_, _ = projAg().db.q.Exec(`UPDATE project_creds SET expires_ms=?, refresh_ms=?`, nowMs()+16*60*1000, nowMs()+6*60*1000)
		}
		return err
	}
	t.Cleanup(func() { scmEnsureCreds = old })
	fx := newProjFix(t)
	p := fx.newProject(t, asAlice, nil)
	_, runID := fx.newTask(t, asAlice, p.ID, map[string]any{"text": "go"})
	fx.waitWS(t, p.ID, 1, wsReady)
	waitFor(t, "the task's turn", func() bool { return len(fakeOf(fx.ag).callsFor(runID)) > 0 })
	r, _ := fx.ag.db.getRun(runID)
	if ps := parsePending(r.Pending); ps.Kind == pendKindProject {
		t.Fatalf("still parked: %s %s", r.Status, r.Pending)
	}
}

// waitForOr is waitFor, saying dump() when the deadline passes: what a
// wait that timed out was stuck behind, for a run nobody can repeat.
func waitForOr(t *testing.T, what string, cond func() bool, dump func() string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s; %s", what, dump())
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// runDump is what the engine and the database say of run id at a wait's
// give-up: its row, every inbox row (taken or not), its journal, whether
// an actor is on it (dirty: another pass due) or a timer armed, the halt.
func runDump(e *Engine, d *DB, id int64) string {
	var b strings.Builder
	r, err := d.getRun(id)
	if err != nil {
		return fmt.Sprintf("run #%d: %v", id, err)
	}
	fmt.Fprintf(&b, "run #%d: status %s, pending %s, result %q, wake %d, cancel_req %d, updated %d; halted %v",
		id, r.Status, r.Pending, clip(r.Result, 100), r.WakeAt, r.CancelReq, r.Updated, e.halted())
	e.mu.Lock()
	a, timer := e.actors[id], e.timers[id] != nil
	fmt.Fprintf(&b, "; actor %v", a != nil)
	if a != nil {
		fmt.Fprintf(&b, " (dirty %v)", a.dirty)
	}
	fmt.Fprintf(&b, ", timer %v", timer)
	e.mu.Unlock()
	for _, row := range d.inboxRows(`WHERE run_id=? ORDER BY id`, id) {
		fmt.Fprintf(&b, "\n  inbox %d %s %q client=%q reason=%q delivered=%d", row.ID, row.Kind, clip(row.Body.Text, 60), row.ClientID, row.Body.Reason, row.DeliveredAt)
	}
	steps, _ := d.steps(id)
	for _, st := range steps {
		fmt.Fprintf(&b, "\n  step %s %s", st.Kind, clip(st.Detail, 120))
	}
	return b.String()
}

// workerDump is the project worker's view of project pid: its jobs (state,
// next look, last update against since), what it runs and locks, and the
// stacks of the goroutines in its code.
func workerDump(e *Engine, d *DB, pid, since int64) string {
	var b strings.Builder
	fmt.Fprintf(&b, "now %d, since %d, halted %v; jobs:", nowMs(), since, e.halted())
	for _, j := range d.jobsWhere(`WHERE project_id=? ORDER BY id`, pid) {
		fmt.Fprintf(&b, "\n  #%d %s task=%d %s next=%d updated=%d epoch=%d attempts=%d step=%q err=%q",
			j.ID, j.Kind, j.Task, j.State, j.NextMs, j.Updated, j.Epoch, j.Attempts, j.Step, j.Error)
	}
	projWorkers.Lock()
	w := projWorkers.m[e]
	projWorkers.Unlock()
	if w == nil {
		b.WriteString("\nno worker registered for the engine")
	} else {
		w.mu.Lock()
		fmt.Fprintf(&b, "\nworker: busy %v, locked %v, pending %v, kick queued %d", w.busy, w.locked, w.pending, len(w.kick))
		w.mu.Unlock()
	}
	buf := make([]byte, 1<<20)
	buf = buf[:runtime.Stack(buf, true)]
	for _, g := range strings.Split(string(buf), "\n\n") {
		if strings.Contains(g, "project_worker.go") || strings.Contains(g, "project_jobs") || strings.Contains(g, "project_steps.go") {
			b.WriteString("\n" + g)
		}
	}
	return b.String()
}
