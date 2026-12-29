package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// starterRows are the starter messages in run's inbox (delivered or not).
func starterRows(d *DB, runID int64) []*InboxRow {
	var out []*InboxRow
	for _, r := range d.inboxRows(`WHERE run_id=? AND kind='user'`, runID) {
		if r.Body.Source == srcStarter {
			out = append(out, r)
		}
	}
	return out
}

// starterEvents is pid's events whose text starts "starter:".
func starterEvents(d *DB, pid int64) []string {
	var out []string
	for _, ev := range d.projectEvents(pid, 0, 500) {
		var b struct {
			Text string `json:"text"`
		}
		_ = json.Unmarshal(ev.Body, &b)
		if strings.HasPrefix(b.Text, "starter:") {
			out = append(out, b.Text)
		}
	}
	return out
}

func newStarterProject(t *testing.T, fx *projFix, starter map[string]any) (ProjectView, map[string]any) {
	t.Helper()
	body := fx.projBody(map[string]any{})
	if starter != nil {
		body["starter"] = starter
	}
	w := callAs(t, fx.mux, asAlice, "POST", "/projects", body)
	if w.Code != 201 {
		t.Fatalf("POST /projects: %d %s", w.Code, w.Body)
	}
	var out struct {
		Project ProjectView    `json:"project"`
		Starter map[string]any `json:"starter"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out.Project, out.Starter
}

// Both: once the workspace is ready, task #1 — the builds and tests, its
// brief built in, as the project's creator; its first turn ends, it dreams
// (policy dream on), and once that round is over the creator's coordinator
// gets exactly one starter message, from the platform; the triggers run
// again (a restart) neither make a second task nor send it again.
func TestProjectStarterBuildThenWiki(t *testing.T) {
	fx := newProjFix(t)
	coordWakerReset()
	t.Cleanup(coordWakerReset)
	d := fx.ag.db
	p, st := newStarterProject(t, fx, map[string]any{"build": true, "wiki": true})
	if st["build"] != true || st["wiki"] != true {
		t.Fatalf("the answer's starter: %v", st)
	}
	if r, ok := d.starterOf(p.ID); !ok || r.Build != stWait || r.Wiki != stWait || r.By != "alice" {
		t.Fatalf("the record: %+v %v", r, ok)
	}
	var k *ProjectTask
	hwait(t, "task #1", func() bool { k, _ = d.taskByN(p.ID, 1); return k != nil })
	if k.Title != starterTitle || k.CreatedBy != "alice" || k.TurnBy != srcHuman {
		t.Fatalf("task #1: %+v", k)
	}
	if !d.workspaceReadyFor(p.ID) {
		t.Fatalf("task #1 made before the workspace was ready (jobs %s)", jobsDump(d, p.ID))
	}
	waitFor(t, "task #1's first turn", func() bool { return len(fakeOf(fx.ag).callsFor(k.RunID)) > 0 })
	first := userTexts(fakeOf(fx.ag).callsFor(k.RunID)[0])
	if got := first[len(first)-1]; !strings.HasSuffix(got, starterBrief) || !strings.Contains(starterBrief, "work it out from its manifests") {
		t.Fatalf("task #1's prompt doesn't end with the brief:\n%s", got)
	}
	var coord int64
	hwait(t, "the coordinator's starter message", func() bool {
		coord = d.coordRunOf(p.ID, "alice")
		return coord != 0 && len(starterRows(d, coord)) == 1
	})
	// its dream round went first, and was over
	dreams := dreamsIn(d, k.RunID)
	if len(dreams) != 1 || dreams[0].DeliveredAt == 0 || !strings.Contains(dreams[0].Body.Text, "Your builds and tests are done.") {
		t.Fatalf("task #1's dream round before the message: %+v", dreams)
	}
	if dr := d.dreamOf(k.ID); dr.Active || !dr.LastDream || dr.Dreams != 1 {
		t.Fatalf("the dream row when the message went: %+v", dr)
	}
	row := starterRows(d, coord)[0]
	for _, want := range []string{starterHead, "task_result 1", "kept what it verified in the wiki", "research subagents", "(slug `index`)", "(as task #1 verified)"} {
		if !strings.Contains(row.Body.Text, want) {
			t.Errorf("the starter message lacks %q:\n%s", want, row.Body.Text)
		}
	}
	if row.Body.Sender != "" || row.Body.Source != srcStarter {
		t.Fatalf("the message is a person's: %+v", row.Body)
	}
	waitFor(t, "the coordinator's turn with it", func() bool {
		for _, c := range fakeOf(fx.ag).callsFor(coord) {
			for _, s := range userTexts(c) {
				if strings.Contains(s, starterHead) {
					return true
				}
			}
		}
		return false
	})
	if r, _ := d.starterOf(p.ID); r.Build != stDone || r.Wiki != stDone || r.Task != 1 || r.DreamMs == 0 {
		t.Fatalf("the record at the end: %+v", r)
	}
	if evs := starterEvents(d, p.ID); strings.Join(evs, "|") != "starter: task #1 created|starter: the coordinator builds the initial wiki" {
		t.Fatalf("the starter's events: %q", evs)
	}

	// a restart: every trigger runs again, the job too — nothing twice
	run, _ := d.getRun(k.RunID)
	_ = d.Tx(func(tx *DB) error {
		starterJobDone(tx, p.ID)
		starterTurnEnd(tx, run, turnAnswered, "", "")
		starterDreamOver(tx, p.ID, 1)
		starterKick(tx, p.ID, "alice")
		return nil
	})
	successor(t, fx.ag)
	waitWorkDone(t, fx, p.ID)
	time.Sleep(100 * time.Millisecond)
	var tasks int
	_ = d.q.QueryRow(`SELECT count(*) FROM project_tasks WHERE project_id=?`, p.ID).Scan(&tasks)
	if n := len(starterRows(d, coord)); tasks != 1 || n != 1 {
		t.Fatalf("after a restart: %d task(s), %d starter message(s)", tasks, n)
	}
	if evs := starterEvents(d, p.ID); len(evs) != 2 {
		t.Fatalf("the starter's events after a restart: %q", evs)
	}
}

// workspaceReadyFor: project pid's workspace is ready (the test's view).
func (d *DB) workspaceReadyFor(pid int64) bool {
	p, err := d.getProject(pid)
	return err == nil && workspaceReady(d, p)
}

// The wiki alone: no task; once the workspace is ready the coordinator is
// asked at once, without the task's part. Dream off with both: no round,
// the message right after task #1's turn.
func TestProjectStarterWikiOnly(t *testing.T) {
	fx := newProjFix(t)
	coordWakerReset()
	t.Cleanup(coordWakerReset)
	d := fx.ag.db
	p, st := newStarterProject(t, fx, map[string]any{"wiki": true})
	if st["build"] != false || st["wiki"] != true {
		t.Fatalf("the answer's starter: %v", st)
	}
	var coord int64
	hwait(t, "the coordinator's starter message", func() bool {
		coord = d.coordRunOf(p.ID, "alice")
		return coord != 0 && len(starterRows(d, coord)) == 1
	})
	if !d.workspaceReadyFor(p.ID) {
		t.Fatal("the message went before the workspace was ready")
	}
	text := starterRows(d, coord)[0].Body.Text
	if strings.Contains(text, "task_result") || strings.Contains(text, "task #1") || !strings.Contains(text, "Build this project's initial wiki.") {
		t.Fatalf("the wiki-only message:\n%s", text)
	}
	waitWorkDone(t, fx, p.ID)
	if _, err := d.taskByN(p.ID, 1); err == nil {
		t.Fatal("a task was made with the wiki alone")
	}

	// both, dream off: task #1's turn, then the message at once
	body := fx.projBody(map[string]any{"name": "Web two", "starter": map[string]any{"build": true, "wiki": true}, "policy": map[string]any{"dream": false}})
	w := callAs(t, fx.mux, asAlice, "POST", "/projects", body)
	if w.Code != 201 {
		t.Fatalf("POST /projects: %d %s", w.Code, w.Body)
	}
	var out struct{ Project ProjectView }
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	pid := out.Project.ID
	var k *ProjectTask
	hwait(t, "task #1", func() bool { k, _ = d.taskByN(pid, 1); return k != nil })
	hwait(t, "the coordinator's starter message", func() bool {
		coord = d.coordRunOf(pid, "alice")
		return coord != 0 && len(starterRows(d, coord)) == 1
	})
	if n := len(dreamsIn(d, k.RunID)); n != 0 {
		t.Fatalf("a dream round with policy dream off: %d", n)
	}
	if r, _ := d.starterOf(pid); r.DreamMs != 0 || r.Wiki != stDone {
		t.Fatalf("the record: %+v", r)
	}
	if text := starterRows(d, coord)[0].Body.Text; !strings.Contains(text, "Task #1 ran the builds and tests: read its answer (task_result 1).") {
		t.Fatalf("the message after a turn without a dream:\n%s", text)
	}
}

// Refused: a team project's definition (no tasks, no coordinator), no
// sandbox, the wiki for a component or where the coordinator's class is
// the managers' — each before anything is made.
func TestProjectStarterRefused(t *testing.T) {
	t.Run("team definition", func(t *testing.T) {
		setMode(t, modeGlobal, "")
		fx := newProjFix(t)
		body := fx.projBody(map[string]any{"kind": "team", "sandbox": nil, "share": map[string]any{"visibility": "team", "teamRole": "participant"},
			"starter": map[string]any{"build": true}})
		w := callAs(t, fx.mux, asAlice, "POST", "/projects", body)
		if w.Code != 409 || !strings.Contains(w.Body.String(), `"refusal":"starter"`) {
			t.Fatalf("a team definition with a starter: %d %s", w.Code, w.Body)
		}
		var n int
		_ = fx.ag.db.q.QueryRow(`SELECT count(*) FROM projects`).Scan(&n)
		if n != 0 {
			t.Fatalf("%d project(s) made", n)
		}
		// without it, as ever
		body["starter"] = map[string]any{"build": false, "wiki": false}
		if w := callAs(t, fx.mux, asAlice, "POST", "/projects", body); w.Code != 201 {
			t.Fatalf("a team definition with nothing asked: %d %s", w.Code, w.Body)
		}
	})
	t.Run("no sandbox", func(t *testing.T) {
		pol := defaultProjectPolicy()
		err := checkStarter(who{kind: whoUser, user: "alice", level: "read"}, projPersonal, false, pol, nil, &starterReq{Build: true})
		if pe, ok := err.(*projErr); !ok || pe.code != 409 || pe.refusal != "starter" {
			t.Fatalf("no sandbox: %v", err)
		}
	})
	t.Run("a component's wiki", func(t *testing.T) {
		err := checkStarter(who{kind: whoElement, el: "apps/other"}, projPersonal, true, defaultProjectPolicy(), nil, &starterReq{Wiki: true})
		if pe, ok := err.(*projErr); !ok || pe.code != 409 || !strings.Contains(pe.msg, "a person's own") {
			t.Fatalf("a component's wiki: %v", err)
		}
		if err := checkStarter(who{kind: whoElement, el: "apps/other"}, projPersonal, true, defaultProjectPolicy(), nil, &starterReq{Build: true}); err != nil {
			t.Fatalf("a component's build: %v", err)
		}
	})
	t.Run("the coordinator's class kept for managers", func(t *testing.T) {
		fx := newProjFix(t)
		st := currentClasses()
		var list []agentClass
		for _, c := range st.list {
			if c.ID == classWeb {
				c.Who = "managers"
			}
			list = append(list, c)
		}
		old := classStore.Load()
		t.Cleanup(func() { classStore.Store(old) })
		classStore.Store(&classState{list: list, stored: st.stored, def: st.def})
		w := callAs(t, fx.mux, asAlice, "POST", "/projects", fx.projBody(map[string]any{"starter": map[string]any{"wiki": true}}))
		if w.Code != 403 || !strings.Contains(w.Body.String(), "for the agent's managers only") {
			t.Fatalf("the wiki without a coordinator: %d %s", w.Code, w.Body)
		}
	})
}

// No starter, or nothing asked: as before — no record, no task, no
// coordinator, no `starter` in the answer.
func TestProjectStarterOptional(t *testing.T) {
	fx := newProjFix(t)
	d := fx.ag.db
	for i, starter := range []map[string]any{nil, {"build": false, "wiki": false}} {
		p, st := newStarterProject(t, fx, starter)
		if st != nil {
			t.Fatalf("%d: the answer's starter: %v", i, st)
		}
		fx.waitRepoReady(t, p.ID)
		waitWorkDone(t, fx, p.ID)
		if _, ok := d.starterOf(p.ID); ok {
			t.Fatalf("%d: a starter record", i)
		}
		if _, err := d.taskByN(p.ID, 1); err == nil {
			t.Fatalf("%d: a task", i)
		}
		if id := d.coordRunOf(p.ID, "alice"); id != 0 {
			t.Fatalf("%d: a coordinator", i)
		}
		if evs := starterEvents(d, p.ID); len(evs) != 0 {
			t.Fatalf("%d: starter events %q", i, evs)
		}
	}
}

// The message never waits for good: a dream round that doesn't end is
// waited for starterDreamWait at most; a coding agent's round is over when
// its ingest is (starterDreamOver), never at its dream turn's end.
func TestProjectStarterDreamWaits(t *testing.T) {
	oldWait, oldPoll := starterDreamWait, starterPoll
	starterDreamWait, starterPoll = time.Hour, 50*time.Millisecond // up when the test says so, however slow the machine is
	t.Cleanup(func() { starterDreamWait, starterPoll = oldWait, oldPoll })
	fx := newProjFix(t)
	coordWakerReset()
	t.Cleanup(coordWakerReset)
	d := fx.ag.db
	fake := fakeOf(fx.ag)
	fake.on(func(r LLMRequest) bool {
		u := userTexts(r)
		return len(u) > 0 && strings.HasPrefix(u[len(u)-1], "[dream round")
	}, nil).block("dream")
	t.Cleanup(func() { fake.release("dream") })
	p, _ := newStarterProject(t, fx, map[string]any{"build": true, "wiki": true})
	var k *ProjectTask
	hwait(t, "task #1", func() bool { k, _ = d.taskByN(p.ID, 1); return k != nil })
	hwait(t, "its dream round to start", func() bool { return d.dreamOf(k.ID).Active })
	hwait(t, "the starter's job, waiting for the round", func() bool {
		j := d.liveJob(p.ID, 0, "", pjStarter)
		return j != nil && j.State == pjWaiting
	})
	if r, _ := d.starterOf(p.ID); r.Wiki != stDream || r.DreamMs == 0 || d.coordRunOf(p.ID, "alice") != 0 {
		t.Fatalf("the record while it dreams, its wait not up: %+v (coordinator %d)", r, d.coordRunOf(p.ID, "alice"))
	}
	if err := d.Tx(func(tx *DB) error { // the wait is up, the round under way
		r, _ := tx.starterOf(p.ID)
		r.DreamMs -= starterDreamWait.Milliseconds()
		return tx.putStarter(p.ID, r)
	}); err != nil {
		t.Fatal(err)
	}
	var coord int64
	hwait(t, "the coordinator's starter message", func() bool {
		coord = d.coordRunOf(p.ID, "alice")
		return coord != 0 && len(starterRows(d, coord)) == 1
	})
	if !d.dreamOf(k.ID).Active {
		t.Fatal("the round ended: the wait wasn't what sent it")
	}

	// a coding agent's dream turn ending isn't its pages being in: its
	// ingest is. Each step is read in the transaction that made it: once it
	// is committed the starter's job takes it on (due, and sent)
	run, _ := d.getRun(k.RunID)
	run.Engine = engineHarness
	var turn, other, over starterRec
	if err := d.Tx(func(tx *DB) error {
		if err := tx.putStarter(p.ID, starterRec{By: "alice", Build: stDone, Wiki: stDream, Task: 1, Dream: drAsked, DreamMs: nowMs()}); err != nil {
			return err
		}
		starterTurnEnd(tx, run, turnAnswered, "", "")
		turn, _ = tx.starterOf(p.ID)
		starterDreamOver(tx, p.ID, 2)
		other, _ = tx.starterOf(p.ID)
		starterDreamOver(tx, p.ID, 1)
		over, _ = tx.starterOf(p.ID)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if turn.Wiki != stDream {
		t.Fatalf("a coding agent's dream turn moved it: %+v", turn)
	}
	if other.Wiki != stDream {
		t.Fatalf("another task's ingest moved it: %+v", other)
	}
	if over.Wiki != stDue {
		t.Fatalf("its ingest over: %+v", over)
	}
	hwait(t, "the record's message sent", func() bool { r, _ := d.starterOf(p.ID); return r.Wiki == stDone })
	if n := len(starterRows(d, coord)); n != 1 {
		t.Fatalf("%d starter messages: one coordinator inbox row per project, whatever the record says", n)
	}
}

// Task #1's dream round ends while the starter's job runs, having read
// that the round goes first: the round's end kicks the running job, and
// the job looks again at once — it doesn't sleep out the poll it was about
// to write (starterPoll: 30 s, an hour here), the coordinator's message
// due. The kick's mark was kept, but only a done or failed end ran once
// more: a wait kept its whole length (a whole-backend run on a starved
// machine timed out waiting for the message). Forced: task #1's first
// turn is held until the job's step that made it is over; the next step
// — the one the turn's end queues, reading the round asked — is held
// before its end is written until the round is over.
func TestProjectStarterKickWhileItWaits(t *testing.T) {
	held, let, written := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var armed, after atomic.Bool
	var heldWiki atomic.Value
	oldEnd, oldPoll := projStepEnd, starterPoll
	starterPoll = time.Hour // only the kick brings the message in time
	projStepEnd = func(j *ProjectJob, w bool) {
		if j.Kind != pjStarter {
			return
		}
		if w {
			if after.CompareAndSwap(true, false) {
				close(written)
			}
			return
		}
		if armed.CompareAndSwap(true, false) {
			r, _ := projAg().db.starterOf(j.Project)
			heldWiki.Store(r.Wiki)
			close(held)
			<-let
			after.Store(true)
		}
	}
	t.Cleanup(func() { projStepEnd, starterPoll = oldEnd, oldPoll }) // before the fixture: put back after its engine stops
	var letOnce sync.Once
	t.Cleanup(func() { letOnce.Do(func() { close(let) }) })
	fx := newProjFix(t)
	coordWakerReset()
	t.Cleanup(coordWakerReset)
	d := fx.ag.db
	fake := fakeOf(fx.ag)
	fake.on(func(r LLMRequest) bool {
		u := userTexts(r)
		return len(u) > 0 && strings.HasSuffix(u[len(u)-1], starterBrief)
	}, nil).once().block("build")
	fake.on(func(r LLMRequest) bool {
		u := userTexts(r)
		return len(u) > 0 && strings.HasPrefix(u[len(u)-1], "[dream round")
	}, nil).block("dream")
	var buildOnce, dreamOnce sync.Once
	t.Cleanup(func() { buildOnce.Do(func() { fake.release("build") }); dreamOnce.Do(func() { fake.release("dream") }) })
	p, _ := newStarterProject(t, fx, map[string]any{"build": true, "wiki": true})
	var k *ProjectTask
	hwait(t, "task #1 at work, the step that made it over", func() bool {
		k, _ = d.taskByN(p.ID, 1)
		return k != nil && len(fake.callsFor(k.RunID)) > 0 && d.liveJob(p.ID, 0, "", pjStarter) == nil
	})
	armed.Store(true)
	buildOnce.Do(func() { fake.release("build") })
	select {
	case <-held:
	case <-time.After(30 * time.Second):
		t.Fatalf("the turn's end queued no starter step: %s", jobsDump(d, p.ID))
	}
	if w := heldWiki.Load(); w != stDream {
		t.Fatalf("the held step read the wiki step %v, not its round under way", w)
	}
	dreamOnce.Do(func() { fake.release("dream") })
	hwait(t, "the round's end, its kick on the running job", func() bool {
		r, _ := d.starterOf(p.ID)
		j := d.liveJob(p.ID, 0, "", pjStarter)
		return r.Wiki == stDue && j != nil && j.State == pjRunning && j.ClientID == starterAgain
	})
	letOnce.Do(func() { close(let) })
	select {
	case <-written:
	case <-time.After(30 * time.Second):
		t.Fatalf("the held step's end was never written: %s", jobsDump(d, p.ID))
	}
	if j := d.liveJob(p.ID, 0, "", pjStarter); j != nil && j.State == pjWaiting && j.NextMs > nowMs() {
		t.Fatalf("the kicked job sleeps its poll out (%d ms more), the message due: %s", j.NextMs-nowMs(), jobsDump(d, p.ID))
	}
	var coord int64
	hwait(t, "the coordinator's starter message", func() bool {
		coord = d.coordRunOf(p.ID, "alice")
		return coord != 0 && len(starterRows(d, coord)) == 1
	})
	if r, _ := d.starterOf(p.ID); r.Wiki != stDone || r.Dream != drOver {
		t.Fatalf("the record: %+v", r)
	}
}

// A person's Stop isn't the builds' end: an interrupted first turn leaves
// the starter waiting — no dream, no message — and the next turn's end
// counts; one that ended at its limit dreams told it stopped part-way, and
// the coordinator's message says so.
func TestProjectStarterStoppedTurn(t *testing.T) {
	fx := newProjFix(t)
	coordWakerReset()
	t.Cleanup(coordWakerReset)
	d := fx.ag.db
	fake := fakeOf(fx.ag)
	fake.on(func(r LLMRequest) bool {
		u := userTexts(r)
		return len(u) > 0 && strings.HasSuffix(u[len(u)-1], starterBrief)
	}, nil).once().block("build")
	t.Cleanup(func() { fake.release("build") })
	p, _ := newStarterProject(t, fx, map[string]any{"build": true, "wiki": true})
	var k *ProjectTask
	hwait(t, "task #1 at work", func() bool { k, _ = d.taskByN(p.ID, 1); return k != nil && len(fake.callsFor(k.RunID)) > 0 })
	if w := callAs(t, fx.mux, asAlice, "POST", fmt.Sprintf("/runs/%d/interrupt", k.RunID), nil); w.Code != 200 {
		t.Fatalf("Stop: %d %s", w.Code, w.Body)
	}
	hwait(t, "the stopped turn's end", func() bool { r, _ := d.getRun(k.RunID); return r != nil && resting(r.Status) })
	waitWorkDone(t, fx, p.ID)
	if r, _ := d.starterOf(p.ID); r.Wiki != stWait || r.Dream != "" {
		t.Fatalf("a stopped turn moved the starter: %+v", r)
	}
	if q := dreamTexts(d, p.ID, k.RunID); len(q) != 0 || d.coordRunOf(p.ID, "alice") != 0 {
		t.Fatalf("a stopped turn dreamed (%d) or asked the coordinator", len(q))
	}
	// its next turn ends at its limit
	run, _ := d.getRun(k.RunID)
	_ = d.Tx(func(tx *DB) error { starterTurnEnd(tx, run, turnIncomplete, "", ""); return nil })
	projectPump(p.ID)
	var coord int64
	hwait(t, "the coordinator's starter message", func() bool {
		coord = d.coordRunOf(p.ID, "alice")
		return coord != 0 && len(starterRows(d, coord)) == 1
	})
	dreams := dreamsIn(d, k.RunID)
	if len(dreams) != 1 || !strings.Contains(dreams[0].Body.Text, "Your builds and tests stopped part-way (your turn hit its limit)") {
		t.Fatalf("the dream round of a turn at its limit: %+v", dreams)
	}
	if r, _ := d.starterOf(p.ID); !r.Partial || r.Dream != drOver || r.Wiki != stDone {
		t.Fatalf("the record: %+v", r)
	}
	if text := starterRows(d, coord)[0].Body.Text; !strings.Contains(text, "ran the builds and tests but stopped part-way (its turn hit its limit)") ||
		!strings.Contains(text, "what it didn't get to") {
		t.Fatalf("the message of a turn at its limit:\n%s", text)
	}
}

// With the build alone task #1 still dreams after its first turn — its
// round depends on nothing the wiki step keeps — and no coordinator is asked.
func TestProjectStarterBuildOnlyDreams(t *testing.T) {
	fx := newProjFix(t)
	d := fx.ag.db
	p, _ := newStarterProject(t, fx, map[string]any{"build": true})
	var k *ProjectTask
	hwait(t, "task #1", func() bool { k, _ = d.taskByN(p.ID, 1); return k != nil })
	hwait(t, "its dream round, over", func() bool { r, _ := d.starterOf(p.ID); return r.Dream == drOver })
	dreams := dreamsIn(d, k.RunID)
	if len(dreams) != 1 || dreams[0].DeliveredAt == 0 || !strings.Contains(dreams[0].Body.Text, "Your builds and tests are done.") {
		t.Fatalf("task #1's dream round with the build alone: %+v", dreams)
	}
	waitWorkDone(t, fx, p.ID)
	if r, _ := d.starterOf(p.ID); r.Wiki != "" || d.coordRunOf(p.ID, "alice") != 0 {
		t.Fatalf("the build alone asked for a wiki: %+v", r)
	}
}

// The starter never waits silently: a workspace job that failed is said,
// and Warm goes on from it; an archived project's starter is queued all
// the same and runs once it is active; a starter job that failed is said,
// and Warm queues it again.
func TestProjectStarterWaitsSaid(t *testing.T) {
	old := jobBackoffBase
	jobBackoffBase = time.Millisecond
	t.Cleanup(func() { jobBackoffBase = old })
	fx := newProjFix(t)
	coordWakerReset()
	t.Cleanup(coordWakerReset)
	d := fx.ag.db
	warm := func(pid int64) {
		t.Helper()
		if w := callAs(t, fx.mux, asAlice, "POST", fmt.Sprintf("/projects/%d/warm", pid), nil); w.Code >= 300 {
			t.Fatalf("Warm: %d %s", w.Code, w.Body)
		}
	}
	saidIt := func(pid int64, want string) bool {
		for _, e := range starterEvents(d, pid) {
			if strings.Contains(e, want) {
				return true
			}
		}
		return false
	}

	// (a) a repo that can't be cloned: said; once it can, Warm goes on
	fx.scm.addRepo("acme/gone", "file:///nonexistent/gone.git", "main", nil)
	body := fx.projBody(map[string]any{"name": "Gone", "repos": []map[string]any{{"repo": "acme/gone"}}, "starter": map[string]any{"build": true}})
	w := callAs(t, fx.mux, asAlice, "POST", "/projects", body)
	if w.Code != 201 {
		t.Fatalf("POST /projects: %d %s", w.Code, w.Body)
	}
	var out struct{ Project ProjectView }
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	gone := out.Project.ID
	hwait(t, "the failed clone said", func() bool { return saidIt(gone, "starter: waits for the project's workspace (its repo job failed)") })
	if _, err := d.taskByN(gone, 1); err == nil {
		t.Fatal("task #1 made without its repo")
	}
	if _, err := d.q.Exec(`UPDATE project_repos SET url=? WHERE project_id=?`, fx.origin, gone); err != nil {
		t.Fatal(err)
	}
	warm(gone)
	for i := 0; i < 300; i++ {
		if _, err := d.taskByN(gone, 1); err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if _, err := d.taskByN(gone, 1); err != nil {
		r, _ := d.starterOf(gone)
		t.Fatalf("no task #1 once the repo is cloned: %+v %q (jobs %s)", r, starterEvents(d, gone), jobsDump(d, gone))
	}

	// (b) archived when its workspace is ready: queued, held, run once active
	p, _ := newStarterProject(t, fx, nil)
	fx.waitRepoReady(t, p.ID)
	waitWorkDone(t, fx, p.ID)
	pv, _ := d.getProject(p.ID)
	if w := callAs(t, fx.mux, asAlice, "PATCH", fmt.Sprintf("/projects/%d", p.ID), map[string]any{"state": "archived", "version": pv.Version}); w.Code != 200 {
		t.Fatalf("archive: %d %s", w.Code, w.Body)
	}
	_ = d.Tx(func(tx *DB) error {
		if err := tx.putStarter(p.ID, starterRec{By: "alice", Build: stWait}); err != nil {
			return err
		}
		starterJobDone(tx, p.ID)
		return nil
	})
	if d.liveJob(p.ID, 0, "", pjStarter) == nil {
		t.Fatal("an archived project's starter wasn't queued")
	}
	pv, _ = d.getProject(p.ID)
	if w := callAs(t, fx.mux, asAlice, "PATCH", fmt.Sprintf("/projects/%d", p.ID), map[string]any{"state": "active", "version": pv.Version}); w.Code != 200 {
		t.Fatalf("unarchive: %d %s", w.Code, w.Body)
	}
	hwait(t, "task #1 once active again", func() bool { _, err := d.taskByN(p.ID, 1); return err == nil })

	// (c) a starter job that gave up: said; Warm queues it again
	q, _ := newStarterProject(t, fx, nil)
	fx.waitRepoReady(t, q.ID)
	waitWorkDone(t, fx, q.ID)
	_ = d.Tx(func(tx *DB) error {
		if err := tx.putStarter(q.ID, starterRec{By: "alice", Wiki: stDue}); err != nil {
			return err
		}
		long := nowMs() - projJobMaxAge.Milliseconds() - 60000 // queued too long ago: the worker gives up on it
		_, err := tx.q.Exec(`INSERT INTO project_jobs (project_id, task_id, repo_slug, kind, state, next_ms, by_user, created_ms, updated_ms)
			VALUES (?, 0, '', ?, 'queued', 0, 'alice', ?, ?)`, q.ID, pjStarter, long, long)
		tx.AfterCommit(kickProjectWorker)
		return err
	})
	hwait(t, "the failed starter job said", func() bool { return saidIt(q.ID, "starter: its work failed") })
	if r, _ := d.starterOf(q.ID); r.Wiki != stDue || d.coordRunOf(q.ID, "alice") != 0 {
		t.Fatalf("the record after its job failed: %+v", r)
	}
	warm(q.ID)
	hwait(t, "the coordinator's starter message after Warm", func() bool {
		id := d.coordRunOf(q.ID, "alice")
		return id != 0 && len(starterRows(d, id)) == 1
	})
}

// A kick that lands while the starter job runs isn't lost: the job runs
// once more (rerunMarks).
func TestProjectStarterKickWhileRunning(t *testing.T) {
	if rerunMarks[pjStarter] != starterAgain {
		t.Fatalf("pjStarter isn't in rerunMarks: %v", rerunMarks)
	}
	fx := newProjFix(t)
	d := fx.ag.db
	p, _ := newStarterProject(t, fx, nil)
	waitWorkDone(t, fx, p.ID)
	var id int64
	_ = d.Tx(func(tx *DB) error {
		res, err := tx.q.Exec(`INSERT INTO project_jobs (project_id, task_id, repo_slug, kind, state, next_ms, by_user, created_ms, updated_ms)
			VALUES (?, 0, '', ?, 'running', 0, 'alice', ?, ?)`, p.ID, pjStarter, nowMs(), nowMs())
		id, _ = res.LastInsertId()
		return err
	})
	_ = d.Tx(func(tx *DB) error { starterKick(tx, p.ID, "alice"); return nil })
	j, _ := d.getJob(id)
	if j.ClientID != starterAgain {
		t.Fatalf("the running job isn't marked: %+v", j)
	}
}
