package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// covers D438 — what is stuck on a person, or what they must know, stays in
// front of them until it is done: reading its conversation ends none of it,
// and each kind is ended wherever the thing gets done.

// notesFix is an agent whose notifications go to a stand-in that keeps each
// person's inbox by xbind's rules (wireLog.stands).
type notesFix struct {
	*testing.T
	ag *Agent
	l  *wireLog
	do func(c caller, method, path string, body any, want int) map[string]any
}

func newNotesFix(t *testing.T) *notesFix {
	ag, mux := accessFixture(t)
	fx := &notesFix{T: t, ag: ag, l: withWire(ag, 0)}
	fx.do = func(c caller, method, path string, body any, want int) map[string]any {
		t.Helper()
		w := callAs(t, mux, c, method, path, body)
		if w.Code != want {
			t.Fatalf("%s %s: %d %s (want %d)", method, path, w.Code, w.Body, want)
		}
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}
	return fx
}

func (fx *notesFix) run(origin string, id int64, members bool) int64 {
	fx.Helper()
	return runAs(fx.T, fx.ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: origin, OriginID: id}, members)
}

func (fx *notesFix) status(run int64, status, result, pending string) {
	fx.Helper()
	if err := fx.ag.db.setStatus(run, status, 0, result, pending); err != nil {
		fx.Fatal(err)
	}
}

// told: run's moment, and that it stands before who now.
func (fx *notesFix) told(run int64, want string, who ...string) {
	fx.Helper()
	fx.ag.needs.check(fx.ag, run)
	for _, u := range who {
		fx.stands(u, want)
	}
}

func (fx *notesFix) stands(user, want string) {
	fx.Helper()
	fx.ag.needs.notifyWait()
	if got := fx.l.stands(user); got != want {
		fx.Fatalf("in front of %s: %q (want %q); resolves %q", user, got, want, fx.l.resolved())
	}
}

func parkOn(kind, park string) string {
	b, _ := json.Marshal(pendingState{Kind: kind, Park: park, ToolCalls: []toolCall{{ID: park}}})
	return string(b)
}

// Reading a conversation ends nothing of what waits in it, for anyone; an
// answer by one of them ends it for all.
func TestReadingEndsOnlyQuiet(t *testing.T) {
	fx := newNotesFix(t)
	id := fx.run("chat", 0, true)
	ask := fmt.Sprintf("question needs:%d", id)
	fx.status(id, statusWaiting, "Which day?", "")
	fx.told(id, ask, "alice", "carol")
	// alice opens it, looks at it again, and her list of the automation…
	for i := 0; i < 2; i++ {
		fx.do(asAlice, "POST", fmt.Sprintf("/runs/%d/read", id), nil, 200)
	}
	fx.stands("alice", ask)
	fx.stands("carol", ask)
	if r := fx.l.row("alice", fmt.Sprintf("needs:%d", id)); !r.opened || r.sends != 1 {
		t.Fatalf("xbind was not told she saw it, or it was sent again: %+v", r)
	}
	// …and carol answers
	fx.do(asCarol, "POST", fmt.Sprintf("/runs/%d/answer", id), map[string]any{"text": "Monday"}, 200)
	waitFor(t, "carol's answer to begin a turn", func() bool { r, _ := fx.ag.db.getRun(id); return r.Status != statusWaiting })
	waitQuiet(t, fx.ag)
	fx.stands("alice", "")
	fx.stands("carol", "")
}

// Whatever takes a run out of its wait ends what it asked, by whatever way:
// a turn, a stop, a sign-in that leaves it at rest, an error — and a new
// request in place of the last one ends that one at once, before it is told
// itself.
func TestAsksEndHoweverTheWaitDoes(t *testing.T) {
	for _, status := range []string{statusRunning, statusQueued, statusCanceled, statusIdle, statusDone, statusError, statusSleep} {
		t.Run(status, func(t *testing.T) {
			fx := newNotesFix(t)
			id := fx.run("chat", 0, false)
			fx.status(id, statusWaiting, "", parkOn("approval", "p1"))
			fx.told(id, fmt.Sprintf("approval needs:%d", id), "alice")
			fx.status(id, status, "", "")
			fx.stands("alice", "")
		})
	}
	fx := newNotesFix(t)
	id := fx.run("chat", 0, false)
	fx.status(id, statusWaiting, "", parkOn("approval", "p1"))
	fx.told(id, fmt.Sprintf("approval needs:%d", id), "alice")
	fx.status(id, statusWaiting, "", parkOn("approval", "p1")) // the same one, written again
	fx.stands("alice", fmt.Sprintf("approval needs:%d", id))
	fx.status(id, statusWaiting, "", parkOn("approval", "p2")) // allowed, and it wants the next thing
	fx.stands("alice", "")
	fx.told(id, fmt.Sprintf("approval needs:%d", id), "alice")
}

// The same question asked again after it was answered is another one.
func TestAnsweredAskedAgainIsNews(t *testing.T) {
	fx := newNotesFix(t)
	id := fx.run("chat", 0, false)
	for i := 1; i <= 2; i++ {
		fx.status(id, statusWaiting, "Go on?", "")
		fx.told(id, fmt.Sprintf("question needs:%d", id), "alice")
		if r := fx.l.row("alice", fmt.Sprintf("needs:%d", id)); r.sends != i {
			t.Fatalf("round %d: sent %d times", i, r.sends)
		}
		fx.status(id, statusRunning, "", "")
		fx.stands("alice", "")
	}
}

// A turn that stopped part-way: a new turn ends it, and so does someone's
// "it is finished".
func TestUnfinishedEnds(t *testing.T) {
	fx := newNotesFix(t)
	f := fakeOf(fx.ag)
	f.on(lastUser("plan it"), say("Here is the plan."))
	stop := func(id int64) {
		t.Helper()
		if _, err := fx.ag.db.q.Exec(`INSERT INTO run_verdicts (run_id, delivered, reason, judged_ms) VALUES (?, 0, 'only a plan', ?)`, id, nowMs()); err != nil {
			t.Fatal(err)
		}
		fx.told(id, fmt.Sprintf("unfinished needs:%d", id), "alice", "carol")
	}
	id := fx.run("chat", 0, true)
	send(t, fx.ag, id, "plan it") // told as finished first: the judge takes its time
	waitFor(t, "the turn's end told", func() bool { return fx.l.has("alice", true) != "" })
	stop(id)
	if got := fx.l.has("alice", true); got != "" {
		t.Fatalf("said twice, finished and stopped part-way: %q", got)
	}
	fx.do(asAlice, "POST", fmt.Sprintf("/runs/%d/read", id), nil, 200)
	fx.stands("alice", fmt.Sprintf("unfinished needs:%d", id))
	fx.status(id, statusRunning, "", "")
	fx.stands("alice", "")
	fx.stands("carol", "")

	id = fx.run("chat", 0, true)
	stop(id)
	fx.do(asCarol, "POST", fmt.Sprintf("/runs/%d/unfinished/dismiss", id), nil, 200)
	fx.stands("alice", "")
}

// A schedule that fails is one notification, whichever of its runs failed;
// one of its runs that ends well makes it good, and it is told anew when it
// fails after that.
func TestScheduleFailureEndsWithAGoodRun(t *testing.T) {
	fx := newNotesFix(t)
	f := fakeOf(fx.ag)
	f.on(lastUser("bad"), fail("upstream 500"))
	f.on(lastUser("good"), say("done"))
	const failed = "failed failed:schedule:7"
	fire := func(text, status string) int64 {
		t.Helper()
		id := fx.run("schedule", 7, false)
		send(t, fx.ag, id, text)
		waitStatus(t, fx.ag.db, id, status)
		waitQuiet(t, fx.ag)
		return id
	}
	first := fire("bad", statusError)
	waitFor(t, "the failure told", func() bool { return fx.l.stands("alice") != "" })
	fx.stands("alice", failed)
	fire("bad", statusError)
	fx.do(asAlice, "POST", fmt.Sprintf("/runs/%d/read", first), nil, 200)
	fx.stands("alice", failed)
	if r := fx.l.row("alice", "failed:schedule:7"); r.sends != 1 || r.Level != xbin.NotificationNormal || r.Title != "Failed — t" {
		t.Fatalf("the failure of a schedule: %+v", r)
	}
	if other := fx.run("schedule", 8, false); other != 0 { // another schedule's good end says nothing of it
		send(t, fx.ag, other, "good")
		waitStatus(t, fx.ag.db, other, statusIdle)
		waitQuiet(t, fx.ag)
	}
	fx.stands("alice", failed)
	fire("good", statusIdle)
	fx.stands("alice", "")
	fire("bad", statusError)
	waitFor(t, "the next failure is news", func() bool { return fx.l.stands("alice") == failed })
}

// A person who starts it again has it in hand: Retry, a message to it, Run
// now. Deleting the automation, or its owner switching it off, ends it too; a
// manager's hand on the switch does not.
func TestFailureEndsWhenTakenUp(t *testing.T) {
	fx := newNotesFix(t)
	gate := make(chan struct{})
	t.Cleanup(func() { close(gate) })
	fakeOf(fx.ag).on(lastUser("go"), func(LLMRequest) (LLMReply, error) { <-gate; return LLMReply{}, errors.New("the test is over") }) // a turn that goes on
	mk := func() (sid, run int64) {
		t.Helper()
		id, err := fx.ag.db.createSchedule(&Schedule{Name: "digest", Cron: "@every 1h", Goal: "go", Owner: "alice", Visibility: visTeam, Class: classInternal})
		if err != nil {
			t.Fatal(err)
		}
		run = fx.run("schedule", id, false)
		fx.status(run, statusError, "upstream 500", "")
		fx.told(run, fmt.Sprintf("failed failed:schedule:%d", id), "alice")
		return id, run
	}
	for name, act := range map[string]func(sid, run int64){
		"retry": func(_, run int64) { fx.do(asAlice, "POST", fmt.Sprintf("/runs/%d/resume", run), nil, 200) },
		"a message": func(_, run int64) {
			fx.do(asAlice, "POST", fmt.Sprintf("/runs/%d/message", run), map[string]any{"text": "go"}, 200)
		},
		"run now": func(sid, _ int64) { fx.do(asAlice, "POST", fmt.Sprintf("/schedules/%d/trigger", sid), nil, 200) },
		"off": func(sid, _ int64) {
			fx.do(asAlice, "PUT", fmt.Sprintf("/schedules/%d", sid), map[string]any{"enabled": false}, 200)
		},
		"deleted": func(sid, _ int64) { fx.do(asMgr, "DELETE", fmt.Sprintf("/schedules/%d", sid), nil, 200) },
		"put away": func(_, run int64) {
			fx.do(asAlice, "PATCH", fmt.Sprintf("/runs/%d", run), map[string]any{"archived": true}, 200)
		},
		"thrown out": func(_, run int64) { fx.do(asAlice, "DELETE", fmt.Sprintf("/runs/%d", run), nil, 200) },
	} {
		t.Run(name, func(t *testing.T) {
			sid, run := mk()
			act(sid, run)
			fx.stands("alice", "")
		})
	}
	sid, _ := mk()
	fx.do(asMgr, "PUT", fmt.Sprintf("/schedules/%d", sid), map[string]any{"enabled": false}, 200)
	fx.stands("alice", fmt.Sprintf("failed failed:schedule:%d", sid))
}

// Each of a trigger's events is its own work: another that ends well leaves
// the failure of the first.
func TestTriggerFailuresAreEachTheirOwn(t *testing.T) {
	fx := newNotesFix(t)
	a, b, c := fx.run("trigger", 3, false), fx.run("trigger", 3, false), fx.run("trigger", 3, false)
	for _, id := range []int64{a, b} {
		fx.status(id, statusError, "upstream 500", "")
		fx.ag.needs.check(fx.ag, id)
	}
	both := fmt.Sprintf("failed needs:%d, failed needs:%d", a, b)
	fx.stands("alice", both)
	_ = fx.ag.db.Tx(func(t *DB) error { r, _ := t.getRun(c); runTurnEnd(t, r, turnAnswered, "", ""); return nil })
	fx.stands("alice", both)
	_ = fx.ag.db.Tx(func(t *DB) error { r, _ := t.getRun(a); runTurnEnd(t, r, turnAnswered, "", ""); return nil })
	fx.stands("alice", fmt.Sprintf("failed needs:%d", b))
}

// Put away by one of them, a conversation's question still waits for the other.
func TestArchivedForOneOnly(t *testing.T) {
	fx := newNotesFix(t)
	id := fx.run("chat", 0, true)
	fx.status(id, statusWaiting, "Which day?", "")
	ask := fmt.Sprintf("question needs:%d", id)
	fx.told(id, ask, "alice", "carol")
	fx.do(asAlice, "PATCH", fmt.Sprintf("/runs/%d", id), map[string]any{"archived": true}, 200)
	fx.stands("alice", "")
	fx.stands("carol", ask)
	fx.do(asCarol, "PATCH", fmt.Sprintf("/runs/%d", id), map[string]any{"archived": false}, 200)
	fx.stands("carol", ask)
}

// A project's task: handed or blocked goes when it is settled or works again —
// not with a dream round of its own —; a stuck CI with checks that pass, new
// commits or the merge; a failure with a turn that ends well, a workspace's
// with the workspace.
func TestProjectNotesEnd(t *testing.T) {
	fx := newCoordFix(t)
	l := withWire(fx.ag, 0)
	d, pid := fx.ag.db, fx.p.ID
	stands := func(what, want string) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(2 * time.Millisecond) {
			fx.ag.needs.notifyWait()
			got := l.stands("alice")
			if got == want {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: in front of alice: %q (want %q)", what, got, want)
			}
		}
	}
	tx := func(fn func(t *DB, p *Project, k *ProjectTask), n int64) {
		t.Helper()
		if err := d.Tx(func(t *DB) error {
			p, err := t.getProject(pid)
			if err != nil {
				return err
			}
			k, err := t.taskByN(pid, n)
			if err == nil {
				fn(t, p, k)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	rest := func(n int64) int64 {
		k, r := fx.addTask(t, fx.p, n, "alice")
		_ = d.setTask(k.ID, map[string]any{"ws": wsReady, "phase": phaseOpen})
		return r.ID
	}
	hand := func(n int64) {
		tx(func(t *DB, p *Project, k *ProjectTask) { settleYouTx(t, p, k, srcCoordinator, "look at it") }, n)
	}

	one := rest(1)
	handed := fmt.Sprintf("handed needs:%d", one)
	hand(1)
	stands("handed", handed)
	if _, err := d.q.Exec(`INSERT INTO wiki_dreams (task_id, project_id, n, active) SELECT id, project_id, n, 1 FROM project_tasks WHERE run_id=?`, one); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{statusRunning, statusIdle} {
		_ = d.setStatus(one, s, 0, "", "")
	}
	stands("a dream round", handed)
	_, _ = d.q.Exec(`UPDATE wiki_dreams SET active=0`)
	tx(func(t *DB, p *Project, k *ProjectTask) {
		settleBlockTx(t, p, k, TaskBlock{On: blockPerson, By: srcCoordinator, Why: "the password"})
	}, 1)
	stands("blocked on them instead", fmt.Sprintf("blocked needs:%d", one))
	tx(func(t *DB, p *Project, k *ProjectTask) { settleDoneTx(t, p, k, "bob", "settled by bob") }, 1)
	stands("settled by another person", "")
	hand(1)
	_ = d.setTask(1, map[string]any{"phase": phaseOpen})

	rest(2)
	pr := func(sha, checks string) {
		raw, _ := json.Marshal([]TaskPR{{Repo: "acme/web", Number: 4, State: "open", HeadSHA: sha, Checks: checks}})
		tx(func(t *DB, p *Project, k *ProjectTask) {
			_ = t.setTask(k.ID, map[string]any{"phase": phasePR, "prs": string(raw)})
			k, _ = t.taskByN(pid, 2)
			onTaskChange(t, p, k, "prs")
		}, 2)
	}
	event := func(n int64, kind string, body map[string]any) {
		tx(func(t *DB, p *Project, _ *ProjectTask) { addProjectEvent(t, pid, n, kind, body, true, "") }, n)
	}
	stuck := fmt.Sprintf("ci-stuck project:%d:2:ci-stuck", pid)
	_ = l // (alice's first task stands handed or not: only the second's are looked at)
	d.endNotes("", `run=?`, one)
	pr("AAA1", "failure")
	event(2, pevCIStuck, map[string]any{"text": "CI failed again", "sha": "aaa1"})
	stands("stuck", stuck)
	pr("aaa1", "pending")
	stands("the same commit, read again", stuck)
	pr("bbb2", "pending")
	stands("new commits", "")
	event(2, pevCIStuck, map[string]any{"text": "CI failed again", "sha": "bbb2"})
	stands("stuck on them too", stuck)
	event(2, pevPRReady, map[string]any{"text": "checks passed", "sha": "bbb2"})
	ready := fmt.Sprintf("pr-ready project:%d:2:pr-ready", pid)
	stands("its checks pass: theirs to review", ready)
	tx(func(t *DB, p *Project, k *ProjectTask) {
		k.Phase = phaseMerged
		_ = t.setTask(k.ID, map[string]any{"phase": k.Phase})
		onTaskChange(t, p, k, "phase")
	}, 2)
	stands("merged: nothing to review", "")

	three := rest(3)
	tx(func(t *DB, p *Project, k *ProjectTask) {
		setWS(t, p, k, wsFailed, "no sandbox")
		addProjectEvent(t, pid, 3, pevWorkspace, map[string]any{"text": "its workspace failed"}, true, "")
	}, 3)
	failed := fmt.Sprintf("task-failed project:%d:3:task-failed", pid)
	stands("its workspace failed", failed)
	tx(func(t *DB, _ *Project, _ *ProjectTask) {
		r, _ := t.getRun(three)
		notifyTurnEnded(t, r, turnAnswered, "", "")
	}, 3)
	stands("a turn makes no workspace", failed)
	tx(func(t *DB, p *Project, k *ProjectTask) { setWS(t, p, k, wsReady, "") }, 3)
	stands("the workspace is there", "")
	if _, err := d.q.Exec(`UPDATE runs SET engine=? WHERE id=?`, engineHarness, three); err != nil {
		t.Fatal(err)
	}
	event(3, pevTaskState, map[string]any{"text": "failed", "why": turnError})
	stands("its coding agent failed", failed)
	tx(func(t *DB, _ *Project, _ *ProjectTask) {
		r, _ := t.getRun(three)
		notifyTurnEnded(t, r, turnAnswered, "", "")
	}, 3)
	stands("a turn that ends well", "")
}

// The model ends what it told, by its key: later in the conversation, or a
// later run of the same automation — and only there. One it gave no key it
// ends by the one its answer named.
func TestNotifyDoneByKey(t *testing.T) {
	fx := newNotesFix(t)
	tool := func(run int64, args map[string]any) string {
		t.Helper()
		r, err := fx.ag.db.getRun(run)
		if err != nil {
			t.Fatal(err)
		}
		out, err := fx.ag.toolNotify(context.Background(), r, defaultConfig(), args)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	mon, tue, other := fx.run("schedule", 5, false), fx.run("schedule", 5, false), fx.run("schedule", 6, false)
	out := tool(mon, map[string]any{"title": "Pay invoice 17 by Friday", "needs": true, "key": "invoice-17"})
	if !strings.HasPrefix(out, "Listed in alice's notifications as important.") || !strings.HasSuffix(out, stays("invoice-17")) {
		t.Fatalf("something to do: %q", out)
	}
	due := "notify notify:schedule:5:invoice-17"
	if n := fx.l.row("alice", "notify:schedule:5:invoice-17"); !n.Needs || n.Level != xbin.NotificationImportant {
		t.Fatalf("sent: %+v", n)
	}
	fx.do(asAlice, "POST", fmt.Sprintf("/runs/%d/read", mon), nil, 200)
	fx.do(asAlice, "POST", "/automations/schedule/5/read", nil, 404) // (no such schedule here: its runs alone)
	fx.stands("alice", due)
	if out := tool(other, map[string]any{"key": "invoice-17", "done": true}); !strings.HasPrefix(out, "Nothing stands under the key invoice-17") {
		t.Fatalf("another automation's: %q", out)
	}
	if out := tool(tue, map[string]any{"key": "invoice-71", "done": true}); !strings.Contains(out, `What stands: invoice-17 ("Pay invoice 17 by Friday", in the last hour).`) {
		t.Fatalf("a wrong key: %q", out)
	}
	fx.stands("alice", due)
	if out := tool(tue, map[string]any{"key": "invoice-17", "done": true, "title": "Invoice 17 is paid"}); out != "Ended invoice-17: it is off their screens." {
		t.Fatalf("done: %q", out)
	}
	fx.stands("alice", "")
	if got := len(fx.l.notes("notify")); got != 1 {
		t.Fatalf("done sent a notification of its own: %d", got)
	}
	chat := fx.run("chat", 0, false)
	out = tool(chat, map[string]any{"title": "Your card was declined"})
	var key string
	if _, err := fmt.Sscanf(out[strings.Index(out, `{"key": `):], `{"key": %q`, &key); err != nil || !strings.HasPrefix(key, "_") {
		t.Fatalf("the key of a call without one: %q in %q", key, out)
	}
	fx.stands("alice", fmt.Sprintf("notify notify:c%d:%s", chat, key))
	if out := tool(chat, map[string]any{"key": key, "done": "true"}); !strings.HasPrefix(out, "Ended ") {
		t.Fatalf("done by its own key: %q", out)
	}
	fx.stands("alice", "")
	// "the export is done": done sends nothing, and the answer says so
	if out := tool(chat, map[string]any{"key": "export", "done": true, "level": "quiet", "title": "The export is ready"}); !strings.HasPrefix(out, "Not sent: done only ends") || !strings.Contains(out, "without done") {
		t.Fatalf("something to tell, with done: %q", out)
	}
	r, _ := fx.ag.db.getRun(chat)
	for _, args := range []map[string]any{{"done": true}, {"done": true, "key": "Has Spaces"}, {"done": true, "key": "_"}, {"done": true, "key": "_1:x"}} {
		if _, err := fx.ag.toolNotify(context.Background(), r, defaultConfig(), args); err == nil {
			t.Errorf("%v: accepted", args)
		}
	}
}

// What stands goes with every call of its place's runs — the run a week later
// that never saw it told included — and no longer once it is done. What an
// automation told quietly goes with them too, so that no run tells it again.
func TestStandingGoesWithTheCall(t *testing.T) {
	fx := newNotesFix(t)
	last := func(run int64) string {
		t.Helper()
		r, _ := fx.ag.db.getRun(run)
		msgs, err := fx.ag.assembleContext(context.Background(), r, defaultConfig())
		if err != nil {
			t.Fatal(err)
		}
		return asText(msgs[len(msgs)-1].Content)
	}
	mk := func(schedule int64) int64 {
		id := fx.run("schedule", schedule, false)
		if _, err := fx.ag.db.addMessage(&Message{RunID: id, Role: "user", Content: "check the invoices"}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	mon, tue, other := mk(5), mk(5), mk(6)
	r, _ := fx.ag.db.getRun(mon)
	for _, args := range []map[string]any{{"title": "Pay invoice 17", "needs": true, "key": "invoice-17"}, {"title": "The report is ready", "level": "quiet", "key": "report"}} {
		if _, err := fx.ag.toolNotify(context.Background(), r, defaultConfig(), args); err != nil {
			t.Fatal(err)
		}
	}
	const quietly = `You told alice before, quietly: report ("The report is ready", in the last hour). The same thing isn't told twice; a new one, such as the next report, is.`
	got := last(tue)
	if !strings.Contains(got, `You told alice, and it still stands in front of them: invoice-17 ("Pay invoice 17", in the last hour). notify_user {"key": …, "done": true} ends one`) || !strings.Contains(got, quietly) {
		t.Fatalf("Tuesday's run reads: %q", got)
	}
	if !strings.Contains(got, reminderOpen) || strings.Contains(last(other), "You told") {
		t.Fatalf("outside xbin's own note, or in another automation's run: %q / %q", got, last(other))
	}
	r, _ = fx.ag.db.getRun(tue)
	if _, err := fx.ag.toolNotify(context.Background(), r, defaultConfig(), map[string]any{"key": "invoice-17", "done": true}); err != nil {
		t.Fatal(err)
	}
	if got := last(tue); strings.Contains(got, "still stands") || !strings.Contains(got, quietly) {
		t.Fatalf("done, and still said; or the quiet one is not: %q", got)
	}
	// looked at, it was told all the same; a week later it no longer matters
	_, _ = fx.ag.db.q.Exec(`UPDATE notify_log SET state='resolved' WHERE title='The report is ready'`)
	if got := last(tue); !strings.Contains(got, quietly) {
		t.Fatalf("seen, and not said: %q", got)
	}
	_, _ = fx.ag.db.q.Exec(`UPDATE notify_log SET at_ms=at_ms-? WHERE title='The report is ready'`, 8*24*time.Hour.Milliseconds())
	if got := last(tue); strings.Contains(got, "You told") {
		t.Fatalf("a week later: %q", got)
	}
	// a conversation has it in its own transcript
	chat := fx.run("chat", 0, false)
	if _, err := fx.ag.db.addMessage(&Message{RunID: chat, Role: "user", Content: "and now?"}); err != nil {
		t.Fatal(err)
	}
	r, _ = fx.ag.db.getRun(chat)
	if _, err := fx.ag.toolNotify(context.Background(), r, defaultConfig(), map[string]any{"title": "The page is ready", "level": "quiet"}); err != nil {
		t.Fatal(err)
	}
	if got := last(chat); strings.Contains(got, "You told") {
		t.Fatalf("a chat is told what it told: %q", got)
	}
}

// The card: how what it told stands, said by the page's own view and events;
// who may talk in the conversation may say it is done, others not.
func TestNoticeOnItsCard(t *testing.T) {
	fx := newNotesFix(t)
	db := fx.ag.db
	f := fakeOf(fx.ag)
	f.on(lastUser("tell me"), callTools(tc("n1", "notify_user", `{"title":"Pay invoice 17","needs":true,"key":"invoice-17"}`), tc("n2", "notify_user", `{"title":"The report is ready","level":"quiet"}`))).once()
	f.on(lastUser("again"), callTools(tc("n3", "notify_user", `{"title":"Pay invoice 17 today","needs":true,"key":"invoice-17"}`))).once()
	f.on(lastIs("tool", ""), say("told"))
	id := fx.run("chat", 0, true)
	ask := func(text string, call string) {
		send(t, fx.ag, id, text)
		toolResultOf(t, db, id, call)
		waitQuiet(t, fx.ag)
	}
	notice := func(call string) map[string]any {
		t.Helper()
		for _, m := range fx.do(asAlice, "GET", fmt.Sprintf("/runs/%d/view?limit=50", id), nil, 200)["messages"].([]any) {
			if m := m.(map[string]any); m["role"] == "tool" && m["toolCallId"] == call {
				n, _ := m["notice"].(map[string]any)
				return n
			}
		}
		t.Fatalf("no result of %s", call)
		return nil
	}
	ask("tell me", "n1")
	first := notice("n1")
	if first["state"] != "open" || first["level"] != "important" || first["needs"] != true || notice("n2") != nil {
		t.Fatalf("the cards: %v, the quiet one's %v", first, notice("n2"))
	}
	ask("again", "n3")
	if n := notice("n1"); n["state"] != "again" {
		t.Fatalf("one sent again since: %v", n)
	}
	path := func(n map[string]any) string { return fmt.Sprintf("/runs/%d/notices/%.0f/done", id, n["id"]) }
	fx.do(asAlice, "POST", path(first), nil, 409)
	now := notice("n3")
	fx.do(asDave, "POST", path(now), nil, 403) // a viewer
	fx.do(asBob, "POST", path(now), nil, 404)
	fx.do(asViewAs, "POST", path(now), nil, 404) // an admin looking as alice
	fx.stands("alice", fmt.Sprintf("notify notify:c%d:invoice-17", id))
	sub, _, _ := fx.ag.eng.hub.subscribe(id, fx.ag.eng.hub.now(), who{kind: whoUser, user: "alice", level: "read"})
	defer fx.ag.eng.hub.unsubscribe(sub)
	fx.do(asCarol, "POST", path(now), nil, 200)
	fx.do(asCarol, "POST", path(now), nil, 200)
	fx.stands("alice", "")
	if n := notice("n3"); n["state"] != "done" || n["by"] != "carol" || n["at"].(float64) <= 0 {
		t.Fatalf("done by carol: %v", n)
	}
	seen := false
	for _, ev := range sub.drain() {
		if d, ok := ev.Data.(map[string]any); ok && ev.Type == evMessage && d["toolCallId"] == "n3" {
			n, _ := d["notice"].(map[string]any)
			seen = seen || n["state"] == "done"
		}
	}
	if !seen {
		t.Fatal("who has it open was not told")
	}
	fx.do(asAlice, "POST", fmt.Sprintf("/runs/%d/notices/999/done", id), nil, 404)
}

// One with something to do is never made quiet by this agent's budgets,
// however much came before it, nor by asking for quiet.
func TestNeedsNeverQuiet(t *testing.T) {
	fx := newNotesFix(t)
	id := fx.run("chat", 0, false)
	r, _ := fx.ag.db.getRun(id)
	tool := func(args map[string]any) string {
		t.Helper()
		out, err := fx.ag.toolNotify(context.Background(), r, defaultConfig(), args)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	for i := 0; i < 8; i++ {
		tool(map[string]any{"title": "x"})
	}
	if out := tool(map[string]any{"title": "x"}); !strings.HasPrefix(out, "Kept in alice's inbox as quiet") {
		t.Fatalf("over the budgets: %q", out)
	}
	for i := 0; i < 4; i++ {
		if out := tool(map[string]any{"title": "Approve it", "needs": true}); !strings.HasPrefix(out, "Listed in alice's notifications as ") {
			t.Fatalf("something to do, %d: %q", i, out)
		}
	}
	if out := tool(map[string]any{"title": "Approve it", "needs": true, "level": "quiet"}); !strings.HasPrefix(out, "Listed in alice's notifications as normal. You asked quiet: what they have to do something about is never quiet.") {
		t.Fatalf("something to do, asked quiet: %q", out)
	}
}

// A chat's turn that ended while its person wasn't looking: quiet when it
// finished, something they must know when it failed; nothing when they saw it.
func TestTurnEndedUnseen(t *testing.T) {
	fx := newNotesFix(t)
	db := fx.ag.db
	f := fakeOf(fx.ag)
	f.on(lastUser("fine"), say("It is **ready**: three pages."))
	f.on(lastUser("bad"), fail("upstream 500"))
	id := fx.run("chat", 0, true)
	ref := fmt.Sprintf("needs:%d", id)
	ask := func(c caller, text string) {
		t.Helper()
		fx.do(c, "POST", fmt.Sprintf("/runs/%d/message", id), map[string]any{"text": text}, 200)
	}
	ask(asCarol, "fine")
	waitFor(t, "carol told", func() bool { return fx.l.has("carol", true) == "done done:"+fmt.Sprint(id) })
	n := fx.l.row("carol", fmt.Sprintf("done:%d", id))
	if n.Title != "Finished — t" || n.Body != "It is ready: three pages." || n.Link != fmt.Sprintf("#c=%d", id) || n.Needs || fx.l.has("alice", true) != "" {
		t.Fatalf("who asked is told: %+v; alice has %q", n, fx.l.has("alice", true))
	}
	fx.do(asCarol, "POST", fmt.Sprintf("/runs/%d/read", id), nil, 200)
	fx.ag.needs.notifyWait()
	if got := fx.l.has("carol", true); got != "" {
		t.Fatalf("seen, it is over: %q", got)
	}
	ask(asAlice, "bad")
	waitFor(t, "alice told", func() bool { return fx.l.stands("alice") == "failed "+ref })
	if n := fx.l.row("alice", ref); n.Title != "Failed — t" || !strings.Contains(n.Body, "upstream 500") {
		t.Fatalf("a failure: %+v", n)
	}
	fx.do(asAlice, "POST", fmt.Sprintf("/runs/%d/read", id), nil, 200)
	fx.stands("alice", "failed "+ref)
	ask(asAlice, "fine")
	waitFor(t, "a turn that ends well", func() bool { return strings.Count(transcript(db, id), "three pages") == 2 })
	waitQuiet(t, fx.ag)
	fx.stands("alice", "")

	// on screen: read as it came
	waitFor(t, "the last one told", func() bool { return fx.l.has("alice", true) != "" })
	sends := len(fx.l.all())
	_, _ = db.q.Exec(`UPDATE run_user_state SET read_ms=? WHERE run_id=?`, nowMs()+3600000, id)
	r, _ := db.getRun(id)
	fx.ag.turnCheck(r.ID, turnAnswered)
	// from an xbind that knows no quiet push, a turn's end was never told
	_, _ = db.q.Exec(`UPDATE run_user_state SET read_ms=1 WHERE run_id=?`, id)
	fx.l.mu.Lock()
	fx.l.old = true
	fx.l.mu.Unlock()
	fx.ag.needs.mu.Lock()
	fx.ag.needs.inboxAt = time.Time{}
	fx.ag.needs.mu.Unlock()
	fx.ag.turnCheck(r.ID, turnAnswered)
	if got := len(fx.l.all()); got != sends {
		t.Fatalf("told of what they saw, or to an old xbind: %d sent (want %d)", got, sends)
	}
}

// An end xbind didn't take is said until it does — after a restart too; one
// that is slow to be taken never lands on what is told next.
func TestEndsAreOwedAndInOrder(t *testing.T) {
	fx := newNotesFix(t)
	id := fx.run("chat", 0, false)
	ask := fmt.Sprintf("question needs:%d", id)
	fx.status(id, statusWaiting, "One?", "")
	fx.told(id, ask, "alice")
	old := notifyRetry
	notifyRetry = nil
	defer func() { notifyRetry = old }()
	fx.l.mu.Lock()
	fx.l.resolveErr = errors.New("502 xbind restarts")
	fx.l.mu.Unlock()
	fx.status(id, statusRunning, "", "")
	fx.stands("alice", ask)
	if n := len(fx.ag.db.owed()); n != 1 {
		t.Fatalf("%d ends owed (want 1)", n)
	}
	fx.l.mu.Lock()
	fx.l.resolveErr = nil
	fx.l.mu.Unlock()
	fx.ag.notifyBoot(context.Background())
	fx.stands("alice", "")
	if n := len(fx.ag.db.owed()); n != 0 {
		t.Fatalf("%d ends owed after xbind took it", n)
	}
	// slow: the next question goes after it
	fx.status(id, statusWaiting, "Two?", "")
	fx.told(id, ask, "alice")
	gate := make(chan struct{})
	fx.l.mu.Lock()
	fx.l.slow = func(string, string) { <-gate }
	fx.l.mu.Unlock()
	fx.status(id, statusRunning, "", "")
	fx.status(id, statusWaiting, "Three?", "")
	sent := make(chan struct{})
	go func() { fx.ag.needs.check(fx.ag, id); close(sent) }()
	close(gate)
	<-sent
	fx.stands("alice", ask)
	if n := fx.l.row("alice", fmt.Sprintf("needs:%d", id)); n.Body != "Three?" {
		t.Fatalf("in front of alice: %+v", n)
	}
}

// What was answered while this agent was down is ended as it starts, and what
// began to wait in its last seconds is told — once, however often it starts.
func TestNotifyBoot(t *testing.T) {
	fx := newNotesFix(t)
	gone, waits, old := fx.run("chat", 0, false), fx.run("chat", 0, false), fx.run("chat", 0, false)
	fx.status(gone, statusWaiting, "Which day?", "")
	fx.told(gone, fmt.Sprintf("question needs:%d", gone), "alice")
	_, _ = fx.ag.db.q.Exec(`UPDATE runs SET status='idle' WHERE id=?`, gone) // written by nobody here
	_, _ = fx.ag.db.q.Exec(`UPDATE runs SET status='waiting_input', result='Now?', updated=? WHERE id=?`, now(), waits)
	_, _ = fx.ag.db.q.Exec(`UPDATE runs SET status='waiting_input', result='Long ago?', updated=? WHERE id=?`, now()-90000, old)
	for i := 0; i < 2; i++ {
		fx.ag.needs.sent = map[string]time.Time{} // a new process
		fx.ag.notifyBoot(context.Background())
		want := fmt.Sprintf("question needs:%d", waits)
		waitFor(t, "what waits", func() bool { return fx.l.stands("alice") == want })
	}
	fx.ag.needs.sent = map[string]time.Time{}
	fx.ag.notifyBoot(context.Background())
	time.Sleep(20 * time.Millisecond) // (its moment has no grace here: nothing more is on its way)
	if n := fx.l.row("alice", fmt.Sprintf("needs:%d", waits)); n.sends != 1 {
		t.Fatalf("told %d times", n.sends)
	}
}

// What is said about one notification goes in the order it was asked for,
// whatever is said about others: many times over, a second word that didn't
// wait for the first would be ahead of it at least once.
func TestInLine(t *testing.T) {
	p := newNeedsPusher(nil)
	for i := 0; i < 2000; i++ {
		wait1, leave1 := p.inLine("a", "b")
		wait1()
		wait2, leave2 := p.inLine("b")
		first := make(chan bool)
		var over atomic.Bool
		go func() { wait2(); first <- over.Load() }()
		other, leave3 := p.inLine("c")
		other() // (another's: at once)
		leave3()
		runtime.Gosched()
		over.Store(true)
		leave1()
		if !<-first {
			t.Fatalf("round %d: the second went before the first was over", i)
		}
		leave2()
	}
	if len(p.lines) != 0 {
		t.Fatalf("%d lines kept", len(p.lines))
	}
}
