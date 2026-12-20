package main

// Session files, scripted end to end (D379): the owner's request — "so that
// the agent can dry run huge plans then quickly iterate, re-dry-run and
// then run for real without rewriting constantly" — and, of plan drafts:
// "general session files make more sense, less new tools and more
// general". The model's calls are scripted; everything else (the backend,
// its database, the fake xbind's plans, requests and decisions, the
// reconcile) is real.

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// the plan of the loop: a notes tile, its tile agent, an archive tile — the
// last line without its why, as a model sends one in a hurry
const wsFileLoopPlan = `{"title":"Notes with an archive","dry_run":true,"changes":[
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
// no why is refused and kept as plan-1.json; file_edit mends that line;
// plan_propose {from, dry_run} describes it again; plan_propose {from}
// proposes it — the plan is never sent a second time. The person applies
// it; the file is gone.
func TestWsEvalSessFileLoop(t *testing.T) {
	driveFileClock(t)
	fx := newWsFix(t)
	s := fx.main(t)
	f := fakeOf(fx.ag)
	f.on(forRun(s.Run, lastUser("archive")), callTools(tc("d1", "plan_propose", wsFileLoopPlan))).once()
	f.on(forRun(s.Run, lastTool("plan_propose")), callTools(tc("d2", "file_edit", `{"name":"plan-1.json","old":"\"why\": \"\"","new":"\"why\": \"old notes go there\""}`))).once()
	f.on(forRun(s.Run, lastTool("file_edit")), callTools(tc("d3", "plan_propose", `{"from":"plan-1.json","dry_run":true}`))).once()
	f.on(forRun(s.Run, lastTool("plan_propose")), callTools(tc("d4", "plan_propose", `{"from":"plan-1.json"}`))).once()
	f.on(forRun(s.Run, lastTool("plan_propose")), say("One plan of three changes waits for you: the notes tile, its tile agent and an archive.")).once()
	fx.say(t, s, "Make me a notes tile with an archive; check the plan first.")
	fx.idle(t, s)

	results := fx.toolResults(t, s, "plan_propose")
	if len(results) != 3 {
		t.Fatalf("plan_propose answered %d times: %q", len(results), results)
	}
	mustContain(t, "the dry run with a bad line", results[0], `line 3 has no "why"`, `Kept as plan-1.json: mend it with file_edit, then plan_propose {from: "plan-1.json"}.`)
	mustContain(t, "the mend", fx.toolResult(t, s, "file_edit"), "Changed plan-1.json: 1 replacement", "It is still valid JSON.")
	mustContain(t, "the dry run again", results[1], "As xbin would describe it", "3. [tile.create] Create the tile apps/archive", `plan_propose {from: "plan-1.json"} proposes exactly this.`)
	mustContain(t, "the proposal", results[2], "Proposed as one plan", "It is request 1; plan-1.json is kept while it waits")
	// the plan went to xbind once, as mended; the calls that used the file carried no plan
	calls := callArgsOf(t, fx, s, "plan_propose")
	if len(calls) != 3 || calls[2]["changes"] != nil || calls[2]["title"] != nil || calls[2]["from"] != "plan-1.json" || calls[1]["changes"] != nil {
		t.Fatalf("the calls: %v", calls)
	}
	if fx.x.count("ProposePlan") != 1 || fx.x.count("Ask") != 0 {
		t.Fatalf("what was filed: %v", fx.x.calls)
	}
	cs := planOf(t, fx)
	if len(cs.Items) != 3 || cs.Items[2].Line != "Create the tile apps/archive from the template starter — yours" || !strings.Contains(fileText(t, fx, s.Run, "plan-1.json"), `"why": "old notes go there"`) {
		t.Fatalf("the plan as proposed: %+v", cs.Items)
	}
	if fileRows(t, fx, s.Run) != "plan-1.json:1" {
		t.Fatalf("the file while its plan waits: %s", fileRows(t, fx, s.Run))
	}

	// decided: the file goes with it, and what the model is told is xbind's
	f.on(forRun(s.Run, lastUser("your person decided")), say("Applied: Notes and Archive exist; the tile agent is building the page.")).once()
	fx.x.applyPlan(cs.ID, []int{1, 2, 3}, 0)
	fx.notify(t)
	waitFor(t, "the decision's update", func() bool { return strings.HasPrefix(fx.lastAssistant(t, s), "Applied:") })
	fx.idle(t, s)
	if fileRows(t, fx, s.Run) != "" {
		t.Fatalf("the file after its plan was decided: %s", fileRows(t, fx, s.Run))
	}
	if got := fx.tool(t, s, "plan_propose", map[string]any{"from": "plan-1.json"}); !strings.Contains(got, "there is no session file plan-1.json in this conversation") {
		t.Fatalf("a decided plan's file used again: %s", got)
	}
}

// Scenario — "drop the archive": the person changes their mind about a plan
// that waits. The model cuts the line out of the held file and proposes it
// with replaces — xbin withdraws the old plan in the same step, one plan
// waits, the file stays held for it — and when the person rejects that one
// the file goes.
func TestWsEvalSessFileReplaces(t *testing.T) {
	driveFileClock(t)
	fx := newWsFix(t)
	s := fx.main(t)
	f := fakeOf(fx.ag)
	plan := strings.Replace(strings.Replace(wsFileLoopPlan, `"dry_run":true,`, "", 1), `"name":"Archive"}}`, `"name":"Archive"},"why":"old notes go there"}`, 1)
	f.on(forRun(s.Run, lastUser("archive")), callTools(tc("r1", "plan_propose", plan))).once()
	f.on(forRun(s.Run, lastTool("plan_propose")), say("One plan waits for you.")).once()
	fx.say(t, s, "Make me a notes tile with an archive.")
	fx.idle(t, s)
	first := planOf(t, fx)
	mustContain(t, "the proposal", fx.toolResult(t, s, "plan_propose"), "It is request 1; plan-1.json is kept while it waits")

	cut, _ := json.Marshal(map[string]any{"name": "plan-1.json",
		"old": ",\n    {\n      \"kind\": \"tile.create\",\n      \"args\": {\n        \"name\": \"Archive\",\n        \"template\": \"starter\"\n      },\n      \"why\": \"old notes go there\"\n    }",
		"new": ""})
	f.on(forRun(s.Run, lastUser("without the archive")), callTools(tc("r2", "file_edit", string(cut)))).once()
	f.on(forRun(s.Run, lastTool("file_edit")), callTools(tc("r3", "plan_propose", `{"from":"plan-1.json","replaces":1}`))).once()
	f.on(forRun(s.Run, lastTool("plan_propose")), say("Changed: the plan that waits for you now has two lines, without the archive.")).once()
	fx.say(t, s, "Actually, without the archive.")
	fx.idle(t, s)
	mustContain(t, "the cut", fx.toolResult(t, s, "file_edit"), "Changed plan-1.json: 1 replacement", "It is still valid JSON.",
		`It is held for request 1, which waits for your person: what they review doesn't change until you file it again — plan_propose {from: "plan-1.json", replaces: 1}.`)
	mustContain(t, "the replacement", fx.toolResult(t, s, "plan_propose"), "It is request 2; plan-1.json is kept while it waits", "It replaces request 1, which is withdrawn: your person sees only this one.")
	next := planOf(t, fx)
	if next.ID == first.ID || len(next.Items) != 2 || strings.Contains(fmt.Sprint(next.Items), "archive") {
		t.Fatalf("the plan that waits: %+v", next)
	}
	if old, _ := fx.ag.db.wsReq(1); old.State != "withdrawn" || old.ReplacedBy != 2 || fileRows(t, fx, s.Run) != "plan-1.json:2" {
		t.Fatalf("the old request %s (replaced by %d), the files %s", old.State, old.ReplacedBy, fileRows(t, fx, s.Run))
	}
	if second := callArgsOf(t, fx, s, "plan_propose")[1]; fx.x.count("ProposePlan") != 2 || second["changes"] != nil || second["from"] != "plan-1.json" {
		t.Fatalf("filed: %v; the second call: %v", fx.x.calls, second)
	}

	f.on(forRun(s.Run, lastUser("your person decided")), say("You turned the plan down: nothing was made.")).once()
	fx.x.mu.Lock()
	fx.x.sets[next.ID].State = "rejected"
	fx.x.mu.Unlock()
	fx.notify(t)
	waitFor(t, "the rejection's update", func() bool { return strings.HasPrefix(fx.lastAssistant(t, s), "You turned the plan down") })
	fx.idle(t, s)
	if fileRows(t, fx, s.Run) != "" {
		t.Fatalf("the file after its plan was rejected: %s", fileRows(t, fx, s.Run))
	}
}

// Scenario — a large body written once: the model writes the body as a
// session file and calls the tile with body_from — a call that carries no
// body. The person approves it; the call is made with exactly the file's
// text, and the file is gone.
func TestWsEvalSessFileBody(t *testing.T) {
	driveFileClock(t)
	fx := newWsFix(t)
	s := fx.main(t)
	var made []byte
	fx.x.mu.Lock()
	fx.x.api["POST /api/apps/invoices/invoices/paid"] = func(body []byte) (int, string) { made = body; return 200, `{"paid":3}` }
	fx.x.mu.Unlock()
	body := "{\n  \"ids\": [5, 6, 7],\n  \"note\": \"paid by transfer\"\n}\n"
	write, _ := json.Marshal(map[string]any{"name": "paid.json", "text": body})
	f := fakeOf(fx.ag)
	f.on(forRun(s.Run, lastUser("as paid")), callTools(tc("b1", "file_write", string(write)))).once()
	f.on(forRun(s.Run, lastTool("file_write")), callTools(tc("b2", "tile_call", `{"tile":"apps/invoices","method":"POST","path":"/invoices/paid","body_from":"paid.json","why":"Mark invoices 5, 6 and 7 as paid"}`))).once()
	f.on(forRun(s.Run, lastTool("tile_call")), say("Marking the three invoices as paid waits for your approval.")).once()
	fx.say(t, s, "Mark invoices 5, 6 and 7 as paid, by transfer.")
	fx.idle(t, s)
	mustContain(t, "the call", fx.toolResult(t, s, "tile_call"), "Pending — request 1 (", `Its body is paid.json, kept while request 1 waits`)
	calls := callArgsOf(t, fx, s, "tile_call")
	if len(calls) != 1 || calls[0]["body"] != nil || calls[0]["body_from"] != "paid.json" {
		t.Fatalf("the call: %v", calls)
	}
	req := fx.x.pending(t)
	if string(req.call.Body) != body || fileRows(t, fx, s.Run) != "paid.json:1" {
		t.Fatalf("the request's body %q, the files %s", req.call.Body, fileRows(t, fx, s.Run))
	}

	f.on(forRun(s.Run, lastUser("approved by your person")), say("Done: the three invoices are marked as paid.")).once()
	fx.x.decide(req.ID, "approved")
	fx.notify(t)
	waitFor(t, "the outcome's update", func() bool { return strings.HasPrefix(fx.lastAssistant(t, s), "Done:") })
	fx.idle(t, s)
	if string(made) != body || fileRows(t, fx, s.Run) != "" {
		t.Fatalf("the call made with %q; the files after: %s", made, fileRows(t, fx, s.Run))
	}
}
