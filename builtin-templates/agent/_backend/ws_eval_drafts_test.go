package main

// Plan drafts, scripted end to end (D379): the owner's request — "so that
// the agent can dry run huge plans then quickly iterate, re-dry-run and
// then run for real without rewriting constantly" — after a real model's
// "I need paste the whole JSON again. Sigh huge." The model's calls are
// scripted; everything else (the backend, its database, the fake xbind's
// plans and decisions, the reconcile) is real.

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// the plan of the loop: a notes tile, its tile agent, an archive tile — the
// last line without its why, as a model sends one in a hurry
const wsDraftLoopPlan = `{"title":"Notes with an archive","dry_run":true,"changes":[
	{"kind":"tile.create","args":{"template":"starter","name":"Notes"},"why":"a place for the notes"},
	{"kind":"agent.start","args":{"tile":"Notes","goal":"a notes page","done_when":"the page lists notes"},"why":"its tile agent builds the page"},
	{"kind":"tile.create","args":{"template":"starter","name":"Archive"}}]}`

// callArgsOf is the arguments of each call of tool the conversation made, in order.
func callArgsOf(t *testing.T, fx *wsFix, s *wsSession, tool string) []map[string]any {
	t.Helper()
	rows, err := fx.ag.db.q.Query(`SELECT tool_calls FROM messages WHERE run_id=? AND role='assistant' AND tool_calls<>'' ORDER BY seq`, s.Run)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var raw string
		_ = rows.Scan(&raw)
		var calls []toolCall
		_ = json.Unmarshal([]byte(raw), &calls)
		for _, c := range calls {
			if c.Function.Name == tool {
				var a map[string]any
				_ = json.Unmarshal([]byte(c.Function.Arguments), &a)
				out = append(out, a)
			}
		}
	}
	return out
}

// Scenario — the whole loop in one turn: an inline dry run whose line 3 has
// no why is refused and kept as p1; plan_draft mends that line and describes
// the plan again; plan_propose {from: "p1"} proposes it — the plan is never
// sent a second time. The person applies it; the draft is gone.
func TestWsEvalDraftLoop(t *testing.T) {
	driveDraftClock(t)
	fx := newWsFix(t)
	s := fx.main(t)
	f := fakeOf(fx.ag)
	f.on(forRun(s.Run, lastUser("archive")), callTools(tc("d1", "plan_propose", wsDraftLoopPlan))).once()
	f.on(forRun(s.Run, lastTool("plan_propose")), callTools(tc("d2", "plan_draft", `{"draft":"p1","ops":[{"line":3,"why":"old notes go there"}]}`))).once()
	f.on(forRun(s.Run, lastTool("plan_draft")), callTools(tc("d3", "plan_propose", `{"from":"p1"}`))).once()
	f.on(forRun(s.Run, lastTool("plan_propose")), say("One plan of three changes waits for you: the notes tile, its tile agent and an archive.")).once()
	fx.say(t, s, "Make me a notes tile with an archive; check the plan first.")
	fx.idle(t, s)

	results := fx.toolResults(t, s, "plan_propose")
	if len(results) != 2 {
		t.Fatalf("plan_propose answered %d times: %q", len(results), results)
	}
	mustContain(t, "the dry run with a bad line", results[0], `line 3 has no "why"`, `Kept as draft p1: mend it with plan_draft {draft: "p1", ops: […]}, which describes it again; then plan_propose {from: "p1"}.`)
	mustContain(t, "the mend", fx.toolResult(t, s, "plan_draft"), "Draft p1 changed — now 3 line(s)", "As xbin would describe it",
		"3. [tile.create] Create the tile apps/archive", `plan_propose {from: "p1"} proposes exactly this.`)
	mustContain(t, "the proposal", results[1], "Proposed as one plan", "It is request 1, kept as draft p1")
	// the plan went to xbind once, as mended; the call that proposed it carried no plan
	calls := callArgsOf(t, fx, s, "plan_propose")
	if len(calls) != 2 || calls[1]["changes"] != nil || calls[1]["title"] != nil || calls[1]["from"] != "p1" {
		t.Fatalf("the calls: %v", calls)
	}
	if fx.x.count("ProposePlan") != 1 || fx.x.count("Ask") != 0 {
		t.Fatalf("what was filed: %v", fx.x.calls)
	}
	cs := planOf(t, fx)
	if len(cs.Items) != 3 || cs.Items[2].Line != "Create the tile apps/archive from the template starter — yours" || draftPlanOf(t, fx, s.Run, 1).Changes[2].Why != "old notes go there" {
		t.Fatalf("the plan as proposed: %+v", cs.Items)
	}
	if draftRows(t, fx, s.Run) != "p1:1" {
		t.Fatalf("the draft while its plan waits: %s", draftRows(t, fx, s.Run))
	}

	// decided: the draft goes with it, and what the model is told is xbind's
	f.on(forRun(s.Run, lastUser("your person decided")), say("Applied: Notes and Archive exist; the tile agent is building the page.")).once()
	fx.x.applyPlan(cs.ID, []int{1, 2, 3}, 0)
	fx.notify(t)
	waitFor(t, "the decision's update", func() bool { return strings.HasPrefix(fx.lastAssistant(t, s), "Applied:") })
	fx.idle(t, s)
	if draftRows(t, fx, s.Run) != "" {
		t.Fatalf("the draft after its plan was decided: %s", draftRows(t, fx, s.Run))
	}
	if got := fx.tool(t, s, "plan_propose", map[string]any{"from": "p1"}); !strings.Contains(got, "there is no draft p1 in this conversation") {
		t.Fatalf("a decided plan's draft used again: %s", got)
	}
}

// Scenario — "drop the archive": the person changes their mind about a plan
// that waits. The model drops the line from the draft and proposes it with
// replaces — xbin withdraws the old plan in the same step, one plan waits,
// the draft stays bound to it — and when the person rejects that one the
// draft goes.
func TestWsEvalDraftReplaces(t *testing.T) {
	driveDraftClock(t)
	fx := newWsFix(t)
	s := fx.main(t)
	f := fakeOf(fx.ag)
	plan := strings.Replace(strings.Replace(wsDraftLoopPlan, `"dry_run":true,`, "", 1), `"name":"Archive"}}`, `"name":"Archive"},"why":"old notes go there"}`, 1)
	f.on(forRun(s.Run, lastUser("archive")), callTools(tc("r1", "plan_propose", plan))).once()
	f.on(forRun(s.Run, lastTool("plan_propose")), say("One plan waits for you.")).once()
	fx.say(t, s, "Make me a notes tile with an archive.")
	fx.idle(t, s)
	first := planOf(t, fx)
	mustContain(t, "the proposal", fx.toolResult(t, s, "plan_propose"), "It is request 1, kept as draft p1")

	f.on(forRun(s.Run, lastUser("without the archive")), callTools(tc("r2", "plan_draft", `{"draft":"p1","ops":[{"line":3,"drop":true}]}`))).once()
	f.on(forRun(s.Run, lastTool("plan_draft")), callTools(tc("r3", "plan_propose", `{"from":"p1","replaces":1}`))).once()
	f.on(forRun(s.Run, lastTool("plan_propose")), say("Changed: the plan that waits for you now has two lines, without the archive.")).once()
	fx.say(t, s, "Actually, without the archive.")
	fx.idle(t, s)
	mustContain(t, "the change", fx.toolResult(t, s, "plan_draft"), "Draft p1 changed — now 2 line(s)", `plan_propose {from: "p1", replaces: 1} files this in place of request 1.`)
	mustContain(t, "the replacement", fx.toolResult(t, s, "plan_propose"), "It is request 2, kept as draft p1", "It replaces request 1, which is withdrawn: your person sees only this one.")
	next := planOf(t, fx)
	if next.ID == first.ID || len(next.Items) != 2 || strings.Contains(fmt.Sprint(next.Items), "archive") {
		t.Fatalf("the plan that waits: %+v", next)
	}
	if old, _ := fx.ag.db.wsReq(1); old.State != "withdrawn" || old.ReplacedBy != 2 || draftRows(t, fx, s.Run) != "p1:2" {
		t.Fatalf("the old request %s (replaced by %d), the drafts %s", old.State, old.ReplacedBy, draftRows(t, fx, s.Run))
	}
	if second := callArgsOf(t, fx, s, "plan_propose")[1]; fx.x.count("ProposePlan") != 2 || second["changes"] != nil || second["from"] != "p1" {
		t.Fatalf("filed: %v; the second call: %v", fx.x.calls, second)
	}

	f.on(forRun(s.Run, lastUser("your person decided")), say("You turned the plan down: nothing was made.")).once()
	fx.x.mu.Lock()
	fx.x.sets[next.ID].State = "rejected"
	fx.x.mu.Unlock()
	fx.notify(t)
	waitFor(t, "the rejection's update", func() bool { return strings.HasPrefix(fx.lastAssistant(t, s), "You turned the plan down") })
	fx.idle(t, s)
	if draftRows(t, fx, s.Run) != "" {
		t.Fatalf("the draft after its plan was rejected: %s", draftRows(t, fx, s.Run))
	}
}
