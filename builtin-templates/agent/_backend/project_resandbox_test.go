package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// loseSandbox drops ref at the fixture's manager as a manager that lost it
// would: no delete through the agent, the sandbox is simply not there.
func (fx *projFix) loseSandbox(t *testing.T, ref string) {
	t.Helper()
	_, id, _ := splitSandboxRef(ref)
	fx.m.mu.Lock()
	defer fx.m.mu.Unlock()
	if fx.m.boxes[id] == nil {
		t.Fatalf("no sandbox %s at the manager", id)
	}
	delete(fx.m.boxes, id)
}

func TestRecreateGoneSandbox(t *testing.T) {
	fx := newProjFix(t)
	p := fx.newProject(t, asAlice, map[string]any{"sandbox": map[string]any{"new": map[string]any{"provider": "apps/cs"}}})
	fx.waitRepoReady(t, p.ID)
	tv, runID := fx.newTask(t, asAlice, p.ID, map[string]any{"text": "Fix the login page"})
	fx.waitWS(t, p.ID, 1, wsReady)
	// its first turn over and the refs fetch after it done before the
	// sandbox goes: a refs job that starts after would retry against the
	// gone sandbox, and the jobs would never go idle
	hwait(t, "the task's first turn", func() bool {
		r, err := fx.ag.db.getRun(runID)
		return err == nil && resting(r.Status) && strings.Contains(fullText(fx.ag.db, runID), "Fix the login page")
	})
	fx.waitJobsIdle(t, p.ID)
	before, _ := fx.ag.db.getProject(p.ID)
	old := before.SandboxRef

	fx.loseSandbox(t, old)
	w := callAs(t, fx.mux, asAlice, "GET", fmt.Sprintf("/projects/%d/status", p.ID), nil)
	var st ProjectStatus
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil || !st.Sandbox.Gone {
		t.Fatalf("the status should say the sandbox is gone: %d %s", w.Code, w.Body)
	}

	// only its owner recreates it
	if w := callAs(t, fx.mux, asBob, "POST", fmt.Sprintf("/projects/%d/sandbox/recreate", p.ID), map[string]any{}); w.Code != 404 {
		t.Fatalf("bob: %d %s", w.Code, w.Body)
	}
	fx.waitJobsIdle(t, p.ID) // a job at work (a refs fetch) refuses it as busy for its own reason
	w = callAs(t, fx.mux, asAlice, "POST", fmt.Sprintf("/projects/%d/sandbox/recreate", p.ID), map[string]any{})
	if w.Code != 202 {
		t.Fatalf("recreate: %d %s", w.Code, w.Body)
	}
	var out struct {
		Gone bool         `json:"gone"`
		Jobs []ProjectJob `json:"jobs"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || !out.Gone || len(out.Jobs) != 2 || out.Jobs[0].Kind != pjSandbox || out.Jobs[1].Kind != pjPrepare {
		t.Fatalf("the answer: %s", w.Body)
	}

	// a new sandbox (a fresh clientId: the manager doesn't hand back the lost one), the repo cloned again, the task prepared there
	fx.waitRepoReady(t, p.ID)
	k := fx.waitWS(t, p.ID, 1, wsReady)
	after, _ := fx.ag.db.getProject(p.ID)
	if after.SandboxRef == "" || after.SandboxRef == old || !after.SandboxMade || k.SandboxRef != after.SandboxRef {
		t.Fatalf("the new sandbox: project %q (made %v), task %q, old %q", after.SandboxRef, after.SandboxMade, k.SandboxRef, old)
	}
	if got := gitRun(t, filepath.Join(k.Dir, "web"), "branch", "--show-current"); got != tv.Branch {
		t.Fatalf("the checkout's branch: %s", got)
	}
	if _, err := os.Stat(filepath.Join(k.Dir, "web", "README.md")); err != nil {
		t.Fatalf("the checkout: %v", err)
	}
	_, id, _ := splitSandboxRef(after.SandboxRef)
	conn, _ := sbxDial("apps/cs", "alice")
	if box, err := conn.Get(context.Background(), id); err != nil || box.Labels[projectLabel] != after.UID {
		t.Fatalf("the new sandbox at its manager: %+v %v", box, err)
	}
	if v := fx.ag.db.getSetting(sbxNewKey(p.ID)); v != "" {
		t.Fatalf("the spec kept after the sandbox was made: %s", v)
	}
	var notes int
	_ = fx.ag.db.q.QueryRow(`SELECT count(*) FROM project_events WHERE project_id=? AND kind=? AND body LIKE '%recreated%'`, p.ID, pevNote).Scan(&notes)
	if notes != 1 {
		t.Fatalf("recreated notes: %d", notes)
	}

	// once more: another generation, another sandbox
	fx.loseSandbox(t, after.SandboxRef)
	fx.waitJobsIdle(t, p.ID) // a job at work (a refs fetch) refuses it as busy for its own reason
	if w := callAs(t, fx.mux, asAlice, "POST", fmt.Sprintf("/projects/%d/sandbox/recreate", p.ID), map[string]any{}); w.Code != 202 {
		t.Fatalf("recreate again: %d %s", w.Code, w.Body)
	}
	fx.waitWS(t, p.ID, 1, wsReady)
	third, _ := fx.ag.db.getProject(p.ID)
	if third.SandboxRef == after.SandboxRef || third.SandboxRef == old {
		t.Fatalf("the third sandbox: %s", third.SandboxRef)
	}
}

func TestRecreateLiveSandboxNeedsForce(t *testing.T) {
	fx := newProjFix(t)
	p := fx.newProject(t, asAlice, nil)
	fx.waitRepoReady(t, p.ID)
	old := sandboxRef("apps/cs", fx.box.ID)

	w := callAs(t, fx.mux, asAlice, "POST", fmt.Sprintf("/projects/%d/sandbox/recreate", p.ID), map[string]any{})
	if w.Code != 409 || !json.Valid(w.Body.Bytes()) {
		t.Fatalf("a live sandbox without force: %d %s", w.Code, w.Body)
	}
	var refused struct {
		Refusal string `json:"refusal"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &refused)
	if refused.Refusal != "exists" {
		t.Fatalf("the refusal: %s", w.Body)
	}
	if q, _ := fx.ag.db.getProject(p.ID); q.SandboxRef != old {
		t.Fatalf("a refusal changed the project: %s", q.SandboxRef)
	}

	fx.waitJobsIdle(t, p.ID) // a job at work (a refs fetch) refuses it as busy for its own reason
	w = callAs(t, fx.mux, asAlice, "POST", fmt.Sprintf("/projects/%d/sandbox/recreate", p.ID), map[string]any{"force": true})
	if w.Code != 202 {
		t.Fatalf("force: %d %s", w.Code, w.Body)
	}
	fx.waitRepoReady(t, p.ID)
	q, _ := fx.ag.db.getProject(p.ID)
	if q.SandboxRef == old || !q.SandboxMade {
		t.Fatalf("the new sandbox: %s (made %v)", q.SandboxRef, q.SandboxMade)
	}
	// the old one is left as it is
	conn, _ := sbxDial("apps/cs", "alice")
	if _, err := conn.Get(context.Background(), fx.box.ID); err != nil {
		t.Fatalf("the old sandbox: %v", err)
	}
}

// failedWorkspace makes a project whose sandbox the manager refused to
// create: its sandbox job failed, no sandbox, the spec still waiting.
func (fx *projFix) failedWorkspace(t *testing.T, newSpec map[string]any) ProjectView {
	t.Helper()
	fx.m.FailNext("create", 429, "limit", "at the limit of sandboxes")
	p := fx.newProject(t, asAlice, map[string]any{"sandbox": map[string]any{"new": newSpec}})
	hwait(t, "the sandbox job to fail", func() bool {
		js := fx.ag.db.jobsWhere(`WHERE project_id=? AND kind=?`, p.ID, pjSandbox)
		return len(js) == 1 && js[0].State == pjFailed
	})
	w := callAs(t, fx.mux, asAlice, "GET", fmt.Sprintf("/projects/%d/status", p.ID), nil)
	var st ProjectStatus
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil || st.Workspace == nil || !st.Workspace.Failed || st.Sandbox.Ref != "" {
		t.Fatalf("the status should say the workspace failed: %d %s", w.Code, w.Body)
	}
	return p
}

// A project whose sandbox could not be created is retried with the same
// settings: its sandbox job queued again with the same clientId (a create
// whose answer was lost is taken up, never made twice) — not 409 "being made".
func TestRecreateRetriesAFailedWorkspace(t *testing.T) {
	fx := newProjFix(t)
	p := fx.failedWorkspace(t, map[string]any{"provider": "apps/cs", "egress": "internet"})
	recreate := fmt.Sprintf("/projects/%d/sandbox/recreate", p.ID)

	// while its sandbox job is really queued (here: not due for an hour), it is being made: 409, with or without new
	held, err := fx.ag.db.queueJob(p.ID, 0, "", pjSandbox, "alice", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range []map[string]any{{}, {"new": map[string]any{"provider": "apps/cs", "egress": "none"}}} {
		if w := callAs(t, fx.mux, asAlice, "POST", recreate, b); w.Code != 409 || !strings.Contains(w.Body.String(), "being made") {
			t.Fatalf("a live sandbox job, %v: %d %s", b, w.Code, w.Body)
		}
	}
	if _, err := fx.ag.db.q.Exec(`UPDATE project_jobs SET state='failed' WHERE id=?`, held.ID); err != nil {
		t.Fatal(err)
	}

	w := callAs(t, fx.mux, asAlice, "POST", recreate, map[string]any{})
	if w.Code != 202 {
		t.Fatalf("Retry of a failed workspace: %d %s", w.Code, w.Body)
	}
	fx.waitRepoReady(t, p.ID)
	if g := sbxGen(p.ID, fx.ag.db); g != 0 {
		t.Fatalf("a plain retry bumped the generation to %d: its clientId changed", g)
	}
	q, _ := fx.ag.db.getProject(p.ID)
	if q.SandboxRef == "" || !q.SandboxMade {
		t.Fatalf("no sandbox after the retry: %+v", q)
	}
	var creates []string
	for _, c := range fx.m.Calls() {
		if c.Method == "POST" && strings.HasSuffix(c.Path, "/sandboxes") {
			creates = append(creates, c.Body)
		}
	}
	// the fixture's own sandbox, the refused create, the retry: one clientId for both of the project's
	if len(creates) != 3 || !strings.Contains(creates[1], `"clientId":"agent:proj:`) || clientIDOf(creates[1]) != clientIDOf(creates[2]) {
		t.Fatalf("the creates: %q", creates)
	}
	if v := fx.ag.db.getSetting(sbxNewKey(p.ID)); v != "" {
		t.Fatalf("the spec kept after the sandbox was made: %s", v)
	}
	var notes int
	_ = fx.ag.db.q.QueryRow(`SELECT count(*) FROM project_events WHERE project_id=? AND kind=? AND body LIKE '%tried again with the same settings%'`, p.ID, pevNote).Scan(&notes)
	if notes != 1 {
		t.Fatalf("retry notes: %d", notes)
	}
}

func clientIDOf(body string) string {
	var b struct {
		ClientID string `json:"clientId"`
	}
	_ = json.Unmarshal([]byte(body), &b)
	return b.ClientID
}

// waitJobsIdle waits for project pid to have no job queued or at work: a
// recreate refuses while one is (busy), and the project queues its own (a
// refs fetch after a turn, a prepare after a sandbox).
func (fx *projFix) waitJobsIdle(t *testing.T, pid int64) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for len(fx.ag.db.jobsWhere(`WHERE project_id=? AND state IN ('queued','running')`, pid)) != 0 {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for the project's jobs:\n%s", jobsDump(fx.ag.db, pid))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// holdCreates is a manager handler wrap that holds its creates (POST
// …/sbx/sandboxes) while hold names a channel, until that channel closes.
func holdCreates(hold *atomic.Pointer[chan struct{}]) func(http.Handler) http.Handler {
	return func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if g := hold.Load(); g != nil && r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/sbx/sandboxes") {
				<-*g
			}
			h.ServeHTTP(w, r)
		})
	}
}

// passHold holds, once armed, the first pass of run that reaches its gate's
// credential check (scmCredsDue) with an input waiting: the pass has read the
// task's workspace ready there and not yet written its turn's start.
type passHold struct {
	run     int64
	armed   atomic.Bool
	entered chan struct{}
	release chan struct{}
}

// holdPassAtGate swaps the gate's credential check for one that holds a
// pass as the passHold stored says — before the fixture is made, so the
// swap is the engine's from its start and is put back after it stops
// (stopEngineFirst).
func holdPassAtGate(t *testing.T) *atomic.Pointer[passHold] {
	t.Helper()
	var at atomic.Pointer[passHold]
	old := scmCredsDue
	scmCredsDue = func(d *DB, p *Project, k *ProjectTask) bool {
		if h := at.Load(); h != nil && k != nil && k.RunID == h.run && d.turnInputWaits(h.run) && h.armed.CompareAndSwap(true, false) {
			close(h.entered)
			<-h.release
		}
		return old(d, p, k)
	}
	t.Cleanup(func() { scmCredsDue = old })
	return &at
}

// waitRefsJobs waits for project pid's nth refs job to be over and no job
// queued or at work. A task's turn queues its refs job in the transaction
// that writes the turn's end, so counting them says that turn's job has
// come and gone; "none right now" alone can be read before a turn ends.
func (fx *projFix) waitRefsJobs(t *testing.T, pid int64, n int) {
	t.Helper()
	hwait(t, fmt.Sprintf("the project's refs job #%d over and no job at work", n), func() bool {
		return len(fx.ag.db.jobsWhere(`WHERE project_id=? AND kind=? AND state IN ('done','failed')`, pid, pjRefs)) >= n &&
			len(fx.ag.db.jobsWhere(`WHERE project_id=? AND state IN ('queued','running')`, pid)) == 0
	})
	if got := len(fx.ag.db.jobsWhere(`WHERE project_id=? AND kind=?`, pid, pjRefs)); got != n {
		t.Fatalf("%d refs jobs, not %d: a turn nobody asked for ran%s", got, n, jobsDump(fx.ag.db, pid))
	}
}

// A turn at work in a sandbox that is still there refuses a recreate, force
// or not: it would go on in the old sandbox while its task is prepared
// again in the new one and its credentials are revoked (unpushed work lost).
// So does a turn about to start there: a pass that read the workspace ready
// at its gate writes the turn's start after — a recreate taken in between
// left that turn bound to the old sandbox. Both are the engine's own states,
// held (the pass at its gate, the turn at the model): a run's status written
// here under the live engine was taken up by it as a turn to resume — its
// end put the status back and queued a refs job that refused the recreate
// for its own reason (20 of 120 runs).
func TestRecreateRefusesATurnAtWork(t *testing.T) {
	gate := holdPassAtGate(t)
	var creates atomic.Pointer[chan struct{}]
	fx := newProjFixWith(t, holdCreates(&creates))
	fakeOf(fx.ag).on(lastUser("Now the footer"), say("The footer is fixed.")).block("footer")
	p := fx.newProject(t, asAlice, nil)
	fx.waitRepoReady(t, p.ID)
	_, runID := fx.newTask(t, asAlice, p.ID, map[string]any{"text": "Fix the login page"})
	fx.waitWS(t, p.ID, 1, wsReady)
	hwait(t, "the task's first turn over", func() bool {
		r, err := fx.ag.db.getRun(runID)
		return err == nil && resting(r.Status) && strings.Contains(fullText(fx.ag.db, runID), "Fix the login page")
	})
	fx.waitRefsJobs(t, p.ID, 1)
	old := sandboxRef("apps/cs", fx.box.ID)
	refused := func(what string) {
		t.Helper()
		w := callAs(t, fx.mux, asAlice, "POST", fmt.Sprintf("/projects/%d/sandbox/recreate", p.ID), map[string]any{"force": true})
		var out struct {
			Refusal string `json:"refusal"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		if w.Code != 409 || out.Refusal != "busy" || !strings.Contains(w.Body.String(), "task #1") {
			t.Fatalf("%s: %d %s", what, w.Code, w.Body)
		}
		if q, _ := fx.ag.db.getProject(p.ID); q.SandboxRef != old || fx.ag.db.getSetting(sbxNewKey(p.ID)) != "" {
			t.Fatalf("%s: a refusal changed the project: %s", what, q.SandboxRef)
		}
	}

	// a person's message: its pass held at the gate, the workspace read ready, the turn's start not written
	h := &passHold{run: runID, entered: make(chan struct{}), release: make(chan struct{})}
	h.armed.Store(true)
	gate.Store(h)
	releasePass := sync.OnceFunc(func() { close(h.release) })
	t.Cleanup(releasePass)
	send(t, fx.ag, runID, "Now the footer")
	select {
	case <-h.entered:
	case <-time.After(30 * time.Second):
		t.Fatal("the message's pass never reached the gate")
	}
	refused("a turn about to start")

	// its turn at work, held at the model: the run's status is the engine's
	releasePass()
	hwait(t, "the turn at the model", func() bool {
		asked := false
		for _, c := range fakeOf(fx.ag).callsFor(runID) {
			asked = asked || lastUser("Now the footer")(c)
		}
		return asked && fakeOf(fx.ag).inFlight() > 0 && statusOf(fx.ag.db, runID) == statusRunning
	})
	refused("a turn at work")

	// the turn over, and the refs job its end queued come and gone
	fakeOf(fx.ag).release("footer")
	hwait(t, "the turn over", func() bool { return resting(statusOf(fx.ag.db, runID)) })
	fx.waitRefsJobs(t, p.ID, 2)
	// the new sandbox's create held until the second recreate is answered:
	// made before, the project would have a sandbox again to judge it by
	held := make(chan struct{})
	creates.Store(&held)
	releaseCreate := sync.OnceFunc(func() { creates.Store(nil); close(held) })
	t.Cleanup(releaseCreate)
	if w := callAs(t, fx.mux, asAlice, "POST", fmt.Sprintf("/projects/%d/sandbox/recreate", p.ID), map[string]any{"force": true}); w.Code != 202 {
		t.Fatalf("once the turn ended: %d %s", w.Code, w.Body)
	}
	// a second one at once is refused, not a second sandbox
	if w := callAs(t, fx.mux, asAlice, "POST", fmt.Sprintf("/projects/%d/sandbox/recreate", p.ID), map[string]any{"force": true}); w.Code != 409 {
		t.Fatalf("a second recreate at once: %d %s", w.Code, w.Body)
	}
	releaseCreate()
	fx.waitRepoReady(t, p.ID)
}

// sizesSL: the fixture manager's sizes for these tests, small the default.
func (fx *projFix) sizesSL(t *testing.T) {
	t.Helper()
	fx.m.SetSizes(fsbSize{ID: "small", MemMiB: 2048, VCPUs: 2, DiskGiB: 20}, fsbSize{ID: "large", MemMiB: 8192, VCPUs: 8, DiskGiB: 80})
	forgetHellos()
}

// statusSandbox is GET /projects/{pid}/status's sandbox.
func (fx *projFix) statusSandbox(t *testing.T, pid int64) StatusSandbox {
	t.Helper()
	w := callAs(t, fx.mux, asAlice, "GET", fmt.Sprintf("/projects/%d/status", pid), nil)
	var st ProjectStatus
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil {
		t.Fatalf("status: %d %s", w.Code, w.Body)
	}
	return st.Sandbox
}

func (fx *projFix) keptSpec(t *testing.T, pid int64) sandboxNew {
	t.Helper()
	var s sandboxNew
	_ = json.Unmarshal([]byte(fx.ag.db.getSetting(sbxSpecKey(pid))), &s)
	return s
}

// "Recreate with a bigger size": new is checked against what the manager
// offers, the sandbox job makes what it says, the project keeps it — Settings
// shows it, and a later recreate without new makes the same again (never the
// manager's default).
func TestRecreateWithAnotherSize(t *testing.T) {
	// The manager's create is held while the test reads what the status
	// says "while it is made": unheld, the sandbox job could make the new
	// sandbox before that read (the status then named it already — one run
	// in a loaded tile-check), and the read was of whichever moment won.
	var hold atomic.Pointer[chan struct{}]
	fx := newProjFixWith(t, holdCreates(&hold))
	fx.sizesSL(t)
	p := fx.newProject(t, asAlice, map[string]any{"sandbox": map[string]any{"new": map[string]any{"provider": "apps/cs", "egress": "internet"}}})
	fx.waitRepoReady(t, p.ID)
	fx.waitJobsIdle(t, p.ID)
	small := sandboxNew{Provider: "apps/cs", Image: "base", Size: "small", Egress: "internet"}
	if sb := fx.statusSandbox(t, p.ID); (sandboxNew{sb.Provider, sb.Image, sb.Size, sb.Egress}) != small {
		t.Fatalf("the status's settings: %+v", sb)
	}
	if got := fx.keptSpec(t, p.ID); got != small {
		t.Fatalf("the settings kept: %+v", got)
	}
	first, _ := fx.ag.db.getProject(p.ID)

	recreate := fmt.Sprintf("/projects/%d/sandbox/recreate", p.ID)
	for _, bad := range []map[string]any{
		{"provider": "apps/cs", "size": "xl"},
		{"provider": "apps/cs", "image": "gpu"},
		{"provider": "apps/cs", "egress": "open"},
	} {
		w := callAs(t, fx.mux, asAlice, "POST", recreate, map[string]any{"new": bad, "force": true})
		if w.Code != 400 || !strings.Contains(w.Body.String(), "new.") || !strings.Contains(w.Body.String(), "it has") {
			t.Fatalf("%v: %d %s", bad, w.Code, w.Body)
		}
	}
	if q, _ := fx.ag.db.getProject(p.ID); q.SandboxRef != first.SandboxRef || sbxGen(p.ID, fx.ag.db) != 0 {
		t.Fatalf("a refused new changed the project: %s", q.SandboxRef)
	}
	// a sandbox still there: force (the form says it stays), the bigger size
	large := sandboxNew{Provider: "apps/cs", Image: "base", Size: "large", Egress: "internet"}
	held := make(chan struct{})
	hold.Store(&held)
	release := sync.OnceFunc(func() { hold.Store(nil); close(held) })
	t.Cleanup(release) // a failure before the release below must not leave the job waiting
	w := callAs(t, fx.mux, asAlice, "POST", recreate, map[string]any{"new": large, "force": true})
	if w.Code != 202 {
		t.Fatalf("recreate with size large: %d %s", w.Code, w.Body)
	}
	var out struct {
		New sandboxNew `json:"new"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || out.New != large {
		t.Fatalf("the answer's new: %s", w.Body)
	}
	if sb := fx.statusSandbox(t, p.ID); sb.Size != "large" || sb.Ref != "" {
		t.Fatalf("while it is made the status says the settings it waits with: %+v", sb)
	}
	release()
	fx.waitRepoReady(t, p.ID)
	fx.waitJobsIdle(t, p.ID)
	second, _ := fx.ag.db.getProject(p.ID)
	_, id, _ := splitSandboxRef(second.SandboxRef)
	if b, ok := fx.m.Box(id); !ok || b.Size.ID != "large" || b.Egress != "internet" || second.SandboxRef == first.SandboxRef {
		t.Fatalf("the new sandbox at its manager: %+v (%v)", b, ok)
	}
	if _, oldID, _ := splitSandboxRef(first.SandboxRef); func() bool { _, ok := fx.m.Box(oldID); return !ok }() {
		t.Fatal("the old sandbox was deleted: it is left as it is")
	}
	if sb := fx.statusSandbox(t, p.ID); sb.Size != "large" || sb.Provider != "apps/cs" {
		t.Fatalf("Settings shows: %+v", sb)
	}
	if got := fx.keptSpec(t, p.ID); got != large {
		t.Fatalf("the settings kept: %+v", got)
	}
	var note string
	_ = fx.ag.db.q.QueryRow(`SELECT body FROM project_events WHERE project_id=? AND kind=? AND body LIKE '%recreated%' ORDER BY id DESC LIMIT 1`, p.ID, pevNote).Scan(&note)
	if !strings.Contains(note, "size large") {
		t.Fatalf("the note: %s", note)
	}

	// gone, recreated without new (as the Retry of a lost one is): the size kept, not the manager's default
	fx.loseSandbox(t, second.SandboxRef)
	if sb := fx.statusSandbox(t, p.ID); !sb.Gone || sb.Size != "large" {
		t.Fatalf("a gone sandbox's settings are the ones kept: %+v", sb)
	}
	if w := callAs(t, fx.mux, asAlice, "POST", recreate, map[string]any{}); w.Code != 202 {
		t.Fatalf("recreate without new: %d %s", w.Code, w.Body)
	}
	fx.waitRepoReady(t, p.ID)
	third, _ := fx.ag.db.getProject(p.ID)
	_, id3, _ := splitSandboxRef(third.SandboxRef)
	if b, ok := fx.m.Box(id3); !ok || b.Size.ID != "large" || third.SandboxRef == second.SandboxRef {
		t.Fatalf("the third sandbox: %+v (%v)", b, ok)
	}

	// a size the manager no longer offers: dropped for its default when kept, refused when named
	fx.m.SetSizes(fsbSize{ID: "small", MemMiB: 2048, VCPUs: 2, DiskGiB: 20})
	forgetHellos()
	fx.waitJobsIdle(t, p.ID)
	if w := callAs(t, fx.mux, asAlice, "POST", recreate, map[string]any{"force": true}); w.Code != 202 || strings.Contains(w.Body.String(), `"size":"large"`) {
		t.Fatalf("recreate with a kept size no longer offered: %d %s", w.Code, w.Body)
	}
	fx.waitRepoReady(t, p.ID)
	fourth, _ := fx.ag.db.getProject(p.ID)
	_, id4, _ := splitSandboxRef(fourth.SandboxRef)
	if b, ok := fx.m.Box(id4); !ok || b.Size.ID != "small" {
		t.Fatalf("the fourth sandbox: %+v (%v)", b, ok)
	}
}

// Another manager: the new sandbox is made there, its repos cloned there,
// and the project keeps that manager.
func TestRecreateOnAnotherManager(t *testing.T) {
	fx := newProjFixWith(t, nil, "apps/cs2")
	p := fx.newProject(t, asAlice, nil)
	fx.waitRepoReady(t, p.ID)
	fx.waitJobsIdle(t, p.ID)
	old := sandboxRef("apps/cs", fx.box.ID)
	if sb := fx.statusSandbox(t, p.ID); sb.Provider != "apps/cs" || sb.Egress != "internet" || sb.Size != "small" {
		t.Fatalf("a sandbox named by ref: its settings as its manager says them: %+v", sb)
	}
	w := callAs(t, fx.mux, asAlice, "POST", fmt.Sprintf("/projects/%d/sandbox/recreate", p.ID),
		map[string]any{"new": map[string]any{"provider": "apps/cs2", "egress": "none"}, "force": true})
	if w.Code != 202 {
		t.Fatalf("recreate on apps/cs2: %d %s", w.Code, w.Body)
	}
	fx.waitRepoReady(t, p.ID)
	q, _ := fx.ag.db.getProject(p.ID)
	prov, id, _ := splitSandboxRef(q.SandboxRef)
	if prov != "apps/cs2" || q.SandboxRef == old {
		t.Fatalf("the new sandbox: %s", q.SandboxRef)
	}
	if b, ok := fx.ms["apps/cs2"].Box(id); !ok || b.Egress != "none" {
		t.Fatalf("at apps/cs2: %+v (%v)", b, ok)
	}
	if sb := fx.statusSandbox(t, p.ID); sb.Provider != "apps/cs2" || sb.Egress != "none" {
		t.Fatalf("Settings shows: %+v", sb)
	}
	if got := fx.keptSpec(t, p.ID); got.Provider != "apps/cs2" || got.Egress != "none" {
		t.Fatalf("the settings kept: %+v", got)
	}
	if _, ok := fx.m.Box(fx.box.ID); !ok {
		t.Fatal("the old sandbox at apps/cs was deleted: it is left as it is")
	}
}

// A project whose sandbox could not be made, recreated with other settings
// (the size a create was refused for, say): a new generation, so a new
// clientId — and what the failed generation may have made (a create whose
// answer was lost) is deleted, never left at the manager.
func TestRecreateAFailedWorkspaceWithOtherSettings(t *testing.T) {
	fx := newProjFix(t)
	fx.sizesSL(t)
	p := fx.failedWorkspace(t, map[string]any{"provider": "apps/cs", "size": "small", "egress": "internet"})
	pv, _ := fx.ag.db.getProject(p.ID)
	lost := mkSandbox(t, "apps/cs", "alice", sbxCreate{Name: "web", Size: "small", Egress: "internet",
		Labels: map[string]string{projectLabel: pv.UID, projectMadeLabel: pv.UID + ".0"}})
	if sb := fx.statusSandbox(t, p.ID); sb.Ref != "" || sb.Size != "small" || sb.Provider != "apps/cs" {
		t.Fatalf("a failed workspace's settings are the ones it waits with: %+v", sb)
	}
	recreate := fmt.Sprintf("/projects/%d/sandbox/recreate", p.ID)
	if w := callAs(t, fx.mux, asAlice, "POST", recreate, map[string]any{"new": map[string]any{"provider": "apps/cs", "size": "xl"}}); w.Code != 400 {
		t.Fatalf("a size not offered: %d %s", w.Code, w.Body)
	}
	large := map[string]any{"provider": "apps/cs", "image": "base", "size": "large", "egress": "internet"}
	if w := callAs(t, fx.mux, asAlice, "POST", recreate, map[string]any{"new": large}); w.Code != 202 {
		t.Fatalf("recreate with size large: %d %s", w.Code, w.Body)
	}
	fx.waitRepoReady(t, p.ID)
	fx.waitJobsIdle(t, p.ID)
	if g := sbxGen(p.ID, fx.ag.db); g != 1 {
		t.Fatalf("other settings: generation %d", g)
	}
	q, _ := fx.ag.db.getProject(p.ID)
	_, id, _ := splitSandboxRef(q.SandboxRef)
	if b, ok := fx.m.Box(id); !ok || b.Size.ID != "large" || id == lost.ID {
		t.Fatalf("the new sandbox: %+v (%v)", b, ok)
	}
	if _, ok := fx.m.Box(lost.ID); ok {
		t.Fatal("what the failed generation made is left at the manager")
	}
}

// The Retry takes up what the failed create made after all (its answer
// lost): the same clientId's sandbox, never a second one.
func TestRetryTakesUpWhatTheFailedCreateMade(t *testing.T) {
	fx := newProjFix(t)
	p := fx.failedWorkspace(t, map[string]any{"provider": "apps/cs", "egress": "internet"})
	pv, _ := fx.ag.db.getProject(p.ID)
	made := mkSandbox(t, "apps/cs", "alice", sbxCreate{Name: "web", Egress: "internet",
		Labels: map[string]string{projectLabel: pv.UID, projectMadeLabel: pv.UID + ".0"}})
	creates := fx.m.count("POST", "/sbx/sandboxes")
	if w := callAs(t, fx.mux, asAlice, "POST", fmt.Sprintf("/projects/%d/sandbox/recreate", p.ID), map[string]any{}); w.Code != 202 {
		t.Fatalf("Retry: %d %s", w.Code, w.Body)
	}
	fx.waitRepoReady(t, p.ID)
	q, _ := fx.ag.db.getProject(p.ID)
	if q.SandboxRef != sandboxRef("apps/cs", made.ID) || fx.m.count("POST", "/sbx/sandboxes") != creates {
		t.Fatalf("the Retry made another sandbox: %s (creates %d → %d)", q.SandboxRef, creates, fx.m.count("POST", "/sbx/sandboxes"))
	}
}
