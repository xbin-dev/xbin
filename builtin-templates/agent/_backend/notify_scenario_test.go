package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// systemHas matches a turn whose system prompt says s.
func systemHas(s string) func(LLMRequest) bool {
	return func(r LLMRequest) bool { return len(r.Msgs) > 0 && strings.Contains(asText(r.Msgs[0].Content), s) }
}

// waitAnswer waits for run's transcript to say s, or fails with it.
func waitAnswer(t *testing.T, db *DB, run int64, s string) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !strings.Contains(transcript(db, run), s); time.Sleep(2 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("run %d never said %q; its transcript:\n%s", run, s, fullText(db, run))
		}
	}
}

func both(a, b func(LLMRequest) bool) func(LLMRequest) bool {
	return func(r LLMRequest) bool { return a(r) && b(r) }
}

// The scripted model of a check: told how to tell the person (the prompt's
// line for a run nobody watches), it notifies when the goal's condition is
// met — at the level asked — and only answers otherwise.
func scriptCheck(f *fakeLLM) {
	f.on(both(systemHas("Nobody watches this run: notify_user"), lastIs("user", "condition: met")),
		callTools(tc("n1", "notify_user", `{"title":"ACME is below 100","body":"It trades at 99.","level":"important","key":"price-below-100"}`)))
	f.on(lastIs("tool", "Listed in"), say("ACME is at 99: I told you."))
	f.on(lastIs("user", "condition: not met"), say("ACME is at 120: nothing to tell."))
}

// A scheduled check whose condition is met notifies its owner once, at the
// level asked, opening the run; one whose condition is not met notifies
// nobody — and both answers are kept under Automations.
func TestScheduledCheckNotifiesWhenMet(t *testing.T) {
	ag, mux := accessFixture(t)
	l := withWire(ag, 0)
	scriptCheck(fakeOf(ag))
	fire := func(goal string) (int64, int64) {
		t.Helper()
		s := &Schedule{Name: "price", Cron: "@every 1h", Goal: goal, Owner: "alice", Visibility: visPrivate, Class: classInternal}
		id, err := ag.db.createSchedule(s)
		if err != nil {
			t.Fatal(err)
		}
		s.ID, s.Enabled = id, true
		ag.fireSchedule(s)
		var run int64
		waitFor(t, "the run", func() bool { s, _ = ag.db.getSchedule(id); run = s.LastRunID; return run != 0 })
		waitAnswer(t, ag.db, run, "ACME is at")
		waitQuiet(t, ag)
		return id, run
	}
	met, metRun := fire("Check ACME's price; tell me if it is below 100. condition: met")
	if got := l.notes("notify"); len(got) != 1 {
		t.Fatalf("a met condition: %d notifications (want 1): %+v", len(got), got)
	}
	n := l.notes("notify")[0]
	if n.User != "alice" || n.Level != xbin.NotificationImportant || n.Link != fmt.Sprintf("#c=%d", metRun) ||
		n.CollapseID != fmt.Sprintf("notify:schedule:%d:price-below-100", met) || n.Group != fmt.Sprintf("c=%d", metRun) {
		t.Fatalf("notification: %+v", n)
	}
	unmet, unmetRun := fire("Check ACME's price; tell me if it is below 100. condition: not met")
	if got := l.all(); len(got) != 1 {
		t.Fatalf("an unmet condition notified: %+v", got)
	}
	for sid, run := range map[int64]int64{met: metRun, unmet: unmetRun} {
		var page struct{ Items []map[string]any }
		w := callAs(t, mux, asAlice, "GET", fmt.Sprintf("/automations/schedule/%d/runs", sid), nil)
		if json.Unmarshal(w.Body.Bytes(), &page) != nil || len(page.Items) != 1 || int64(page.Items[0]["id"].(float64)) != run {
			t.Fatalf("schedule %d's runs under Automations: %d %s", sid, w.Code, w.Body)
		}
	}
	if !strings.Contains(transcript(ag.db, unmetRun), "nothing to tell") {
		t.Fatalf("the unmet run's answer: %s", transcript(ag.db, unmetRun))
	}
	// opening the automation reads its runs — and its notification, in alice's inbox
	if w := callAs(t, mux, asAlice, "POST", fmt.Sprintf("/automations/schedule/%d/read", met), nil); w.Code != 200 {
		t.Fatalf("read the automation: %d %s", w.Code, w.Body)
	}
	ag.needs.notifyWait()
	if r := l.resolved(); len(r) != 1 || r[0] != fmt.Sprintf("alice|notify:schedule:%d:price-below-100|read", met) {
		t.Fatalf("resolves: %q", r)
	}
}

// A triggered run likewise: met → one notification to the trigger's owner;
// not met → none, and the run is kept.
func TestTriggeredCheckNotifiesWhenMet(t *testing.T) {
	ag, mux := chanFixture(t)
	l := withWire(ag, 0)
	scriptCheck(fakeOf(ag))
	tr := mkTrigger(t, mux, asAlice, map[string]any{"name": "prices", "source": "push", "sourceRef": "apps/webhooks", "match": "price",
		"goal": "A price moved: {{text}}. Tell me if ACME is below 100.", "dataClass": "private"})
	run := func(id, text string) int64 {
		t.Helper()
		_, res := pushEvent(t, mux, "apps/webhooks", map[string]any{"topic": "price/acme", "eventId": id, "text": text, "dataClass": "private"})
		if len(res) != 1 || !res[0].Accepted {
			t.Fatalf("push %s: %+v", id, res)
		}
		waitAnswer(t, ag.db, res[0].RunID, "ACME is at")
		waitQuiet(t, ag)
		return res[0].RunID
	}
	r1 := run("e1", "condition: met")
	if got := l.notes("notify"); len(got) != 1 || got[0].User != "alice" || got[0].Link != fmt.Sprintf("#c=%d", r1) ||
		got[0].CollapseID != fmt.Sprintf("notify:trigger:%d:price-below-100", tr.ID) {
		t.Fatalf("a met condition: %+v", got)
	}
	r2 := run("e2", "condition: not met")
	if got := l.all(); len(got) != 1 {
		t.Fatalf("an unmet condition notified: %+v", got)
	}
	if run, err := ag.db.getRun(r2); err != nil || run.Origin != "trigger" {
		t.Fatalf("the unmet run is not kept: %+v %v", run, err)
	}
}

// A project's task notifies the task's person and opens the task; its
// coordinator notifies its own person and opens the project.
func TestNotifyUserProjectTargets(t *testing.T) {
	fx := newProjFix(t)
	ag := fx.ag
	l := withWire(ag, 0)
	p := fx.newProject(t, asAlice, nil)
	_, taskRun := fx.newTask(t, asAlice, p.ID, map[string]any{"title": "Fix the header", "text": "Fix the header."})
	root, _ := ag.db.getRun(taskRun)
	tgt := ag.notifyTargetOf(root)
	if tgt.user != "alice" || tgt.link != fmt.Sprintf("#c=%d", taskRun) || tgt.group != fmt.Sprintf("c=%d", taskRun) ||
		!strings.HasPrefix(tgt.groupTitle, "Web — ") {
		t.Fatalf("a task's target: %+v", tgt)
	}
	pr, err := ag.db.getProject(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	coord, _, err := ag.ensureCoordinator(who{kind: whoUser, user: "alice", level: "read"}, pr)
	if err != nil {
		t.Fatal(err)
	}
	out, err := ag.toolNotify(context.Background(), coord, defaultConfig(), map[string]any{"title": "Two tasks wait for review"})
	if err != nil || out != "Listed in alice's notifications as normal. Opening it opens this project."+stays("_1") {
		t.Fatalf("the coordinator's answer: %q %v", out, err)
	}
	n := l.notes("notify")[0]
	if n.User != "alice" || n.Link != fmt.Sprintf("#proj=%d", p.ID) || n.Group != fmt.Sprintf("proj=%d", p.ID) || n.GroupTitle != "Web" {
		t.Fatalf("the coordinator's notification: %+v", n)
	}
}
