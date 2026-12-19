package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp/acptest"
)

// The first thing a project task's coding agent is told is its brief: no
// prompt reaches it before its start (startFirst, project_gate.go), and a
// stop while it waits for its workspace starts nothing (projectGate).

// harnessParkFix is a project fixture whose manager has the fake coding
// agent and whose repo's setup holds a task's workspace preparing until
// the file release is made; policy is the project's (nil: the defaults).
func harnessParkFix(t *testing.T, policy map[string]any) (*projFix, ProjectView, string) {
	t.Helper()
	fx := newProjFix(t)
	fx.m.Caps = []string{"exec", "files", "tar"}
	argv := acptest.Command()
	fx.m.Harnesses = []fsbHarness{{ID: "fake", Title: "Fake agent (tests)", Argv: argv, Login: argv[0] + " acptest login"}}
	forgetHarnessProbes()
	t.Cleanup(func() { settleHarnesses(fx.ag.eng) })
	script, release := holdSetup(fx)
	more := map[string]any{"repos": []map[string]any{{"repo": "acme/web", "setup": script}}}
	if policy != nil {
		more["policy"] = policy
	}
	return fx, fx.newProject(t, asAlice, more), release
}

// userWords is run's user messages, oldest first.
func userWords(fx *projFix, run int64) []string {
	msgs, _ := fx.ag.db.messages(run, false)
	var out []string
	for _, m := range msgs {
		if m.Role == "user" {
			out = append(out, m.Content)
		}
	}
	return out
}

// briefedFirst fails t unless run's first user message is the brief, then
// the task's text, and its others are later.
func briefedFirst(t *testing.T, fx *projFix, run int64, task string, later ...string) {
	t.Helper()
	us := userWords(fx, run)
	if len(us) < 1+len(later) || !strings.HasPrefix(us[0], "# Project\n") || !strings.HasSuffix(us[0], "# Your task\n"+task) {
		t.Fatalf("the coding agent's first prompt isn't its brief and its task (%q); what it was told, in order:\n%s", task, strings.Join(us, "\n---\n"))
	}
	for i, w := range later {
		if !strings.Contains(us[1+i], w) {
			t.Fatalf("prompt %d: want %q; what it was told, in order:\n%s", i+2, w, strings.Join(us, "\n---\n"))
		}
	}
}

// answeredN: run's coding agent answered n prompts (the fake agent echoes
// each) and rests.
func answeredN(fx *projFix, run int64, n int) func() bool {
	return func() bool {
		return strings.Count(fullText(fx.ag.db, run), "echo: ") >= n && turnOver(fx.ag, run)()
	}
}

// A person's own message to a task whose start waits for a slot goes
// straight to its run — and waits there behind the start, which it brings
// (a message in the inbox holds the task a slot): the agent is told its
// brief and its task first, the person's words after.
func TestHarnessPersonsWordWaitsBehindTheStart(t *testing.T) {
	fx, p, release := harnessParkFix(t, map[string]any{"maxTasks": 1})
	_ = os.WriteFile(release, nil, 0o644) // no hold: the workspaces are ready at once
	_, run1 := fx.newTask(t, asAlice, p.ID, map[string]any{"text": "fix the header", "agent": map[string]any{"provider": "fake"}})
	hwait(t, "task 1's first turn", answeredN(fx, run1, 1))
	if err := fx.ag.db.setStatus(run1, statusWaiting, 0, "which one?", ""); err != nil { // task 1 holds the one slot
		t.Fatal(err)
	}
	_, run2 := fx.newTask(t, asAlice, p.ID, map[string]any{"text": "fix the footer", "agent": map[string]any{"provider": "fake"}})
	fx.waitWS(t, p.ID, 2, wsReady)
	if startDelivered(fx, p.ID, 2) {
		t.Fatal("task 2 started without a slot")
	}
	if w := callAs(t, fx.mux, asAlice, "POST", fmt.Sprintf("/runs/%d/message", run2), map[string]any{"text": "mind the links too"}); w.Code != 200 {
		t.Fatalf("a message to task 2: %d %s", w.Code, w.Body)
	}
	hwait(t, "task 2's two prompts answered", answeredN(fx, run2, 2))
	briefedFirst(t, fx, run2, "fix the footer", "mind the links too")
}

// A message sent with "interrupt" (it jumps the queue) to a task that waits
// for its workspace, its start in the inbox: the stop starts nothing, and
// once the workspace is ready the start goes first, the message after it.
func TestHarnessJumpingWordWaitsBehindTheStart(t *testing.T) {
	fx, p, release := harnessParkFix(t, nil)
	_, run := fx.newTask(t, asAlice, p.ID, map[string]any{"text": "fix the header", "agent": map[string]any{"provider": "fake"}})
	waitStatus(t, fx.ag.db, run, statusSleep) // parked: its workspace is being prepared
	if w := callAs(t, fx.mux, asAlice, "POST", fmt.Sprintf("/runs/%d/message", run), map[string]any{"text": "mind the links too", "interrupt": true}); w.Code != 200 {
		t.Fatalf("a message with interrupt: %d %s", w.Code, w.Body)
	}
	passesOver(t, fx, run)
	if us := userWords(fx, run); len(us) != 0 {
		t.Fatalf("the coding agent was told %q before its workspace was ready", us)
	}
	if err := os.WriteFile(release, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	fx.waitWS(t, p.ID, 1, wsReady)
	hwait(t, "the two prompts answered", answeredN(fx, run, 2))
	briefedFirst(t, fx, run, "fix the header", "mind the links too")
}

// A person stops a task that waits for its workspace, its start the
// coordinator's (so not handed back to their composer): no turn runs to
// stop, and none starts — the coding agent isn't started in a workspace
// that isn't there. The task still waits for it, and starts, briefed, once
// it is ready.
func TestHarnessStopOfAParkedTaskStartsNothing(t *testing.T) {
	fx, p, release := harnessParkFix(t, nil)
	coord, err := fx.ag.db.createRun("coordinator", "{}", 0)
	if err != nil {
		t.Fatal(err)
	}
	pr, err := fx.ag.db.getProject(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, r, err := fx.ag.createTask(context.Background(), coordWho("alice"), pr, TaskSpec{Text: "fix the header", Agent: &TaskAgent{Provider: "fake"}, From: coord})
	if err != nil {
		t.Fatal(err)
	}
	run := r.ID
	waitStatus(t, fx.ag.db, run, statusSleep)
	w := callAs(t, fx.mux, asAlice, "POST", fmt.Sprintf("/runs/%d/interrupt", run), nil)
	if w.Code != 200 || strings.Contains(w.Body.String(), "fix the header") {
		t.Fatalf("the stop: %d %s", w.Code, w.Body)
	}
	passesOver(t, fx, run)
	if us := userWords(fx, run); len(us) != 0 {
		cur, _ := fx.ag.db.getRun(run)
		t.Fatalf("the stop started the coding agent before its workspace was ready (the run: %s %q), telling it %q", cur.Status, cur.Result, us)
	}
	if hs, _ := fx.ag.db.harnessSession(run); hs != nil {
		t.Fatalf("a coding agent was started for the stopped task: %+v", hs)
	}
	if cur, _ := fx.ag.db.getRun(run); cur.Status != statusSleep || parsePending(cur.Pending).Kind != pendKindProject {
		t.Fatalf("after the stop the task should still wait for its workspace: %s %s", cur.Status, cur.Pending)
	}
	if err := os.WriteFile(release, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	fx.waitWS(t, p.ID, 1, wsReady)
	hwait(t, "the task's first turn", answeredN(fx, run, 1))
	briefedFirst(t, fx, run, coordFrame+"fix the header")
}

// passesOver waits until run's inbox holds no interrupt and no pass of it
// is on: what the stop's pass did is committed.
func passesOver(t *testing.T, fx *projFix, run int64) {
	t.Helper()
	hwait(t, "the stop's pass", func() bool {
		if len(fx.ag.db.inboxRows(`WHERE run_id=? AND delivered_at=0 AND kind=?`, run, inboxInterrupt)) > 0 {
			return false
		}
		fx.ag.eng.mu.Lock()
		defer fx.ag.eng.mu.Unlock()
		return fx.ag.eng.actors[run] == nil
	})
}

// Starts an older backend wrote carry no BriefDue mark. One it left bare
// whose own words are shaped like a brief ("# Project", then "# Your task")
// is still briefed; one it briefed — this task's own brief line first — is
// not briefed twice.
func TestHarnessUnmarkedStarts(t *testing.T) {
	fx, p, release := harnessParkFix(t, nil)
	own := "# Project\nThe site's redesign, part one.\n\n# Your task\nfix the header"
	_, run1 := fx.newTask(t, asAlice, p.ID, map[string]any{"text": own, "agent": map[string]any{"provider": "fake"}})
	_, run2 := fx.newTask(t, asAlice, p.ID, map[string]any{"text": "fix the footer", "agent": map[string]any{"provider": "fake"}})
	waitStatus(t, fx.ag.db, run1, statusSleep)
	waitStatus(t, fx.ag.db, run2, statusSleep)
	pr, _ := fx.ag.db.getProject(p.ID)
	unmark := func(run, n int64, text func(string) string) { // the start as an older backend wrote it
		rows := fx.ag.db.inboxRows(`WHERE run_id=? AND client_id=?`, run, startClientID(p.ID, n))
		if len(rows) != 1 || !rows[0].Body.BriefDue {
			t.Fatalf("task %d's start: %+v", n, rows)
		}
		b := rows[0].Body
		b.BriefDue, b.Text = false, text(b.Text)
		fx.ag.db.setInboxBody(rows[0].ID, b)
	}
	unmark(run1, 1, func(s string) string { return s })
	unmark(run2, 2, func(s string) string { return harnessBrief(fx.ag.db, pr, fx.ag.db.taskByRun(run2), s) })
	if err := os.WriteFile(release, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	hwait(t, "both first turns", func() bool { return answeredN(fx, run1, 1)() && answeredN(fx, run2, 1)() })
	briefedFirst(t, fx, run1, own)
	if us := userWords(fx, run1); !strings.HasPrefix(us[0], briefOpening(pr, fx.ag.db.taskByRun(run1))) {
		t.Fatalf("task 1 wasn't given its brief: %q", us[0])
	}
	briefedFirst(t, fx, run2, "fix the footer")
	if us := userWords(fx, run2); strings.Count(us[0], "# Project\n") != 1 {
		t.Fatalf("task 2's start was briefed twice: %q", us[0])
	}
}

// A handoff cuts a project task's start off between "sending" and its
// frame: the successor can't tell whether the coding agent has it, so it
// never sends it by itself — the turn fails once, and the start, its brief
// and its task, is kept: Resume sends it as it was. (Nobody typed it, so
// nobody could send it again: it was spent, the task left in error.)
func TestHarnessStartCutOffByAHandoffIsKept(t *testing.T) {
	held, release := make(chan struct{}), make(chan struct{})
	var holdOnce, freeOnce sync.Once
	free := func() { freeOnce.Do(func() { close(release) }) }
	old := promptGoing
	promptGoing = func(run *Run) {
		if run.Origin == originProject {
			holdOnce.Do(func() { close(held); <-release })
		}
	}
	t.Cleanup(func() { promptGoing = old }) // registered first: runs after the engines stop
	fx, run := harnessTaskFix(t, "fix the header", nil)
	t.Cleanup(free)
	select {
	case <-held:
	case <-time.After(30 * time.Second):
		t.Fatal("the start's frame never came near")
	}
	a := fx.ag.eng
	a.BeginShutdown() // the handoff: the predecessor writes nothing more
	free()
	hwait(t, "the predecessor's pass", func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.actors[run] == nil
	})
	if hs, _ := fx.ag.db.harnessSession(run); hs == nil || hs.PromptState != "sending" {
		t.Fatalf("the cut start's record: %+v", hs)
	}
	b := successor(t, fx.ag)
	hwait(t, "the cut start's turn failed", func() bool { return statusOf(fx.ag.db, run) == statusError && b.harnessOf(run) != nil })
	r, _ := fx.ag.db.getRun(run)
	hs, _ := fx.ag.db.harnessSession(run)
	if !strings.Contains(r.Result, "Resume") || hs == nil || !strings.Contains(hs.Held, `# Project\n`) || !strings.Contains(hs.Held, "fix the header") {
		t.Fatalf("the cut start isn't kept for Resume: %q held %q", r.Result, hs.Held)
	}
	if w := callAs(t, fx.mux, asAlice, "POST", fmt.Sprintf("/runs/%d/resume", run), nil); w.Code != 200 {
		t.Fatalf("resume: %d %s", w.Code, w.Body)
	}
	hwait(t, "the start sent again, answered", func() bool {
		return strings.Contains(fullText(fx.ag.db, run), "echo: # Project") && turnOver(fx.ag, run)()
	})
	briefedFirst(t, fx, run, "fix the header")
}
