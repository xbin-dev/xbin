package main

// "Workspace agent: agents can't modify/withdraw proposals" (D265; xbind's
// docs/protocol/delegation.md §Withdrawing and replacing): once filed, a
// request sat in its person's "Waiting for you" list for 24 hours whatever
// they said next. Each scenario here is one way of changing their mind: a
// waiting brief changed is ONE replacement — the old one withdrawn in the
// same step, one row waits; "never mind" withdraws it; a replacement of
// what was decided meanwhile is told what became of it, and files nothing;
// what isn't this conversation's own is never reached.

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

const c4Brief = `{"tile":"apps/eui","goal":"Turn the eui page into a playable connect four game","done_when":"Opening apps/eui shows a 7x6 board; four in a row wins","leave_alone":"No backend: this tile is a page","check_by":"Play it through: a win, a draw"}`

// The person changes the brief of a start that waits for them: the agent
// writes the new brief and starts it as the replacement of the waiting one.
// xbind gets one filing that replaces the old request; only the new one
// waits; the conversation is told so in the tool's answer, never again as
// an update; the old brief is replaced; approving the new one starts it.
func TestWsEvalWithdrawChangeAWaitingBrief(t *testing.T) {
	fx, s := euiFix(t)
	f := fakeOf(fx.ag)
	f.on(forRun(s.Run, lastUser("tic tac toe")), callTools(tc("c1", "tile_agent_brief", tttBrief), tc("c2", "tile_agent_start", `{"brief":1}`))).once()
	f.on(forRun(s.Run, lastTool("tile_agent_start")), say("It starts once you allow it.")).once()
	fx.say(t, s, "turn eui into a tic tac toe game")
	fx.idle(t, s)
	first := fx.x.pending(t)

	f.on(forRun(s.Run, lastUser("connect four")), callTools(tc("c3", "tile_agent_brief", c4Brief), tc("c4", "tile_agent_start", `{"brief":2,"replaces":1}`))).once()
	f.on(forRun(s.Run, lastTool("tile_agent_start")), say("I changed it: the connect four brief now waits for you instead.")).once()
	fx.say(t, s, "no, make it connect four instead")
	fx.idle(t, s)
	got := fx.toolResult(t, s, "tile_agent_start")
	if !strings.HasPrefix(got, "Pending — request 2") || !strings.Contains(got, "It replaces request 1, which is withdrawn: your person sees only this one.") || strings.Contains(got, "also waits") {
		t.Fatalf("the replacement's answer: %q", got)
	}
	if w := fx.x.waiting(); len(w) != 1 || w[0] == first.ID {
		t.Fatalf("what waits for the person at xbin: %v", w)
	}
	second := fx.x.pending(t)
	if second.replaces != first.ID || !strings.Contains(second.startBody().Prompt, "connect four") || fx.x.count("Withdrawn "+first.ID+" by "+second.ID) != 1 || fx.x.count("Withdraw ") != 0 {
		t.Fatalf("one filing that replaces the old one (replaces %q): %v", second.replaces, fx.x.calls)
	}
	old, _ := fx.ag.db.wsReq(1)
	nw, _ := fx.ag.db.wsReq(2)
	if old.State != "withdrawn" || old.By != "agent" || old.ReplacedBy != 2 || old.Owed || nw.State != "pending" || nw.Replaces != 1 {
		t.Fatalf("the rows: %+v / %+v", old, nw)
	}
	if b1, _ := fx.ag.db.wsBrief(s.Run, 1); b1.State != "replaced" {
		t.Fatalf("the old brief: %s", b1.State)
	}
	if b2, _ := fx.ag.db.wsBrief(s.Run, 2); b2.State != "asked" {
		t.Fatalf("the new brief: %s", b2.State)
	}
	fx.notify(t) // xbind's notice of the withdrawal: nothing more is said of it
	fx.rest(t, s)
	if up := fx.updates(t, s); len(up) != 0 {
		t.Fatalf("the conversation was told again: %q", up)
	}

	f.on(forRun(s.Run, lastUser("[workspace updates")), say("eui's agent has started on connect four.")).once()
	fx.x.decide(second.ID, "approved")
	fx.notify(t)
	waitFor(t, "the start", func() bool {
		return strings.Contains(fx.lastAssistant(t, s), "connect four") && strings.Contains(fx.lastAssistant(t, s), "started")
	})
	fx.idle(t, s)
	agents := fx.ag.db.wsAgents(`WHERE run_id=?`, s.Run)
	if len(agents) != 1 || fx.x.requestsFiled() != 2 || !strings.Contains(fx.x.said[agents[0].Session][0], "connect four") {
		t.Fatalf("one start, of the new brief: %d agents, %d filed, %v", len(agents), fx.x.requestsFiled(), fx.x.said)
	}
	if up := fx.updates(t, s); len(up) != 1 || !strings.HasPrefix(strings.SplitN(up[0], "\n", 2)[1], "request 2 ") {
		t.Fatalf("the update: %q", up)
	}
}

// "Never mind": the agent looks at what waits and withdraws it — xbind's
// request is withdrawn, nothing waits, nothing ran, the card says the agent
// withdrew it, and no update follows.
func TestWsEvalWithdrawNeverMind(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	f := fakeOf(fx.ag)
	f.on(forRun(s.Run, lastUser("mark them paid")), callTools(tc("d1", "tile_call", `{"tile":"apps/invoices","method":"POST","path":"/invoices/paid","body":"{\"ids\":[1,2]}","why":"Mark invoices 1 and 2 as paid"}`))).once()
	f.on(forRun(s.Run, lastTool("tile_call")), say("It waits for your approval.")).once()
	fx.say(t, s, "mark them paid")
	fx.idle(t, s)
	req := fx.x.pending(t)

	f.on(forRun(s.Run, lastUser("never mind")), callTools(tc("p1", "pending_requests", `{}`))).once()
	f.on(forRun(s.Run, lastTool("pending_requests")), callTools(tc("w1", "request_withdraw", `{"request":"request 1"}`))).once()
	f.on(forRun(s.Run, lastTool("request_withdraw")), say("Withdrawn: nothing was marked paid.")).once()
	fx.say(t, s, "never mind, I'll do it myself")
	fx.idle(t, s)
	if got := fx.toolResult(t, s, "pending_requests"); !strings.Contains(got, "- request 1 — a call to a tile's API: POST /invoices/paid on Invoices") || !strings.Contains(got, "waits for their decision") {
		t.Fatalf("what waits: %q", got)
	}
	if got := fx.toolResult(t, s, "request_withdraw"); !strings.HasPrefix(got, "Withdrawn: request 1 (POST /invoices/paid on Invoices) has left your person's list, and nothing of it ran.") {
		t.Fatalf("the withdrawal's answer: %q", got)
	}
	if w := fx.x.waiting(); len(w) != 0 || fx.x.stateOf(req.ID) != "withdrawn" || fx.x.count("Call POST") != 0 {
		t.Fatalf("after the withdrawal: waiting %v, %s, %v", w, fx.x.stateOf(req.ID), fx.x.calls)
	}
	var cards struct {
		Requests []wsReq `json:"requests"`
	}
	fx.json(t, fx.call(t, wsAlice, "GET", fmt.Sprintf("/ws/sessions/%d/cards", s.Run), nil), 200, &cards)
	if len(cards.Requests) != 1 || cards.Requests[0].State != "withdrawn" || cards.Requests[0].By != "agent" {
		t.Fatalf("the card: %+v", cards.Requests)
	}
	fx.notify(t)
	fx.rest(t, s)
	if up := fx.updates(t, s); len(up) != 0 {
		t.Fatalf("told again as an update: %q", up)
	}
	if got := fx.tool(t, s, "pending_requests", nil); got != "Nothing this conversation filed waits for your person." {
		t.Fatalf("what waits after: %q", got)
	}
	// withdrawn again: what became of it, and nothing done
	if got := fx.tool(t, s, "request_withdraw", map[string]any{"request": 1}); !strings.Contains(got, "no longer waits for your person — withdrawn by you before your person decided") || !strings.Contains(got, "Nothing was withdrawn.") {
		t.Fatalf("withdrawn twice: %q", got)
	}
}

// The person denied the request on their phone while the agent, before it
// heard, tried to change it: xbind refuses the replacement, the agent reads
// what became of the old one and is told — nothing is filed, and the
// denial isn't told a second time as an update. Asked again, the answer
// comes from what the conversation already knows.
func TestWsEvalWithdrawReplaceWhatWasDecided(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	f := fakeOf(fx.ag)
	call := `{"tile":"apps/invoices","method":"POST","path":"/invoices/paid","body":"{\"ids\":[1,2]}","why":"Mark invoices 1 and 2 as paid"}`
	f.on(forRun(s.Run, lastUser("mark them paid")), callTools(tc("d1", "tile_call", call))).once()
	f.on(forRun(s.Run, lastTool("tile_call")), say("It waits for your approval.")).once()
	fx.say(t, s, "mark them paid")
	fx.idle(t, s)
	req := fx.x.pending(t)
	fx.x.decide(req.ID, "denied") // (no notice yet: the backend hasn't heard)

	changed := strings.Replace(strings.Replace(call, `[1,2]`, `[1]`, 1), `"why"`, `"replaces":1,"why"`, 1)
	f.on(forRun(s.Run, lastUser("only invoice 1")), callTools(tc("d2", "tile_call", changed))).once()
	f.on(forRun(s.Run, lastTool("tile_call")), say("You had already denied it, so I filed nothing.")).once()
	fx.say(t, s, "only invoice 1, actually")
	fx.idle(t, s)
	got := fx.toolResult(t, s, "tile_call")
	if !strings.Contains(got, "Request 1 (POST /invoices/paid on Invoices) no longer waits for your person — denied by your person. Nothing ran.") || !strings.Contains(got, "Nothing was filed") {
		t.Fatalf("the refused replacement's answer: %q", got)
	}
	if fx.x.requestsFiled() != 1 || len(fx.x.waiting()) != 0 || fx.x.count("Call POST") != 0 {
		t.Fatalf("a refused replacement filed or ran something: %v", fx.x.calls)
	}
	if r, _ := fx.ag.db.wsReq(1); r.State != "denied" || r.Owed {
		t.Fatalf("the old row: %+v", r)
	}
	fx.notify(t)
	fx.rest(t, s)
	if up := fx.updates(t, s); len(up) != 0 {
		t.Fatalf("the denial was told twice: %q", up)
	}
	// once known, it is said from the conversation's own record — xbind isn't asked to replace it
	if got := fx.tool(t, s, "tile_call", map[string]any{"tile": "apps/invoices", "method": "POST", "path": "/invoices/paid", "body": `{"ids":[1]}`, "why": "Mark invoice 1 as paid", "replaces": "1"}); !strings.Contains(got, "no longer waits for your person — denied by your person") {
		t.Fatalf("replacing a request known to be denied: %q", got)
	}
	if fx.x.requestsFiled() != 1 {
		t.Fatalf("filed: %v", fx.x.calls)
	}
}

// What isn't this conversation's own is never reached: an unknown number,
// another conversation's request (by its number or by xbind's id), and a
// replacement naming one — refused, nothing withdrawn or filed; a plan is
// replaced only by a plan.
func TestWsEvalWithdrawNotYours(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	other := fx.session(t, map[string]any{"name": "Books"})
	theirs := fx.tool(t, other, "tile_call", map[string]any{"tile": "apps/invoices", "method": "POST", "path": "/invoices/paid", "body": `{"ids":[3]}`, "why": "Mark invoice 3 as paid"})
	if !strings.HasPrefix(theirs, "Pending — request 1") {
		t.Fatalf("the other conversation's request: %q", theirs)
	}
	ref := fx.x.pending(t).ID
	f := fakeOf(fx.ag)
	f.on(forRun(s.Run, lastUser("withdraw")), callTools(tc("w1", "request_withdraw", `{"request":"99"}`), tc("w2", "request_withdraw", `{"request":"1"}`),
		tc("w3", "request_withdraw", `{"request":"`+ref+`"}`))).once()
	f.on(forRun(s.Run, lastTool("request_withdraw")), say("There is nothing of mine to withdraw.")).once()
	fx.say(t, s, "withdraw that payment")
	fx.idle(t, s)
	var results []string
	rows, err := fx.ag.db.q.Query(`SELECT content FROM messages WHERE run_id=? AND role='tool' AND name='request_withdraw' ORDER BY seq`, s.Run)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var c string
		_ = rows.Scan(&c)
		results = append(results, c)
	}
	rows.Close()
	if len(results) != 3 {
		t.Fatalf("results: %q", results)
	}
	for i, r := range results {
		if !strings.Contains(r, "there is no request") || !strings.Contains(r, "in this conversation") {
			t.Errorf("withdrawal %d: %q", i+1, r)
		}
	}
	if fx.x.stateOf(ref) != "pending" || fx.x.count("Withdraw") != 0 {
		t.Fatalf("the other conversation's request after the refusals: %s %v", fx.x.stateOf(ref), fx.x.calls)
	}
	// a replacement that names it: refused, nothing filed
	if got := fx.tool(t, s, "tile_call", map[string]any{"tile": "apps/invoices", "method": "POST", "path": "/invoices/paid", "body": `{"ids":[4]}`, "why": "Mark invoice 4 as paid", "replaces": ref}); !strings.Contains(got, "there is no request") {
		t.Fatalf("a replacement of another conversation's request: %q", got)
	}
	if fx.x.requestsFiled() != 1 {
		t.Fatalf("filed: %v", fx.x.calls)
	}
	// a single request is not replaced by a plan, nor a plan by a single request
	mine := fx.tool(t, s, "tile_call", map[string]any{"tile": "apps/invoices", "method": "POST", "path": "/invoices/paid", "body": `{"ids":[5]}`, "why": "Mark invoice 5 as paid"})
	n := mine[len("Pending — request "):strings.Index(mine, " (")]
	plan, _ := json.Marshal(map[string]any{"title": "pay", "replaces": n, "changes": []any{map[string]any{"kind": "agent.start", "args": map[string]any{"tile": "apps/invoices", "goal": "x", "done_when": "y"}, "why": "w"}}})
	var args map[string]any
	_ = json.Unmarshal(plan, &args)
	if got := fx.tool(t, s, "plan_propose", args); !strings.Contains(got, "is a call to a tile's API, not a plan or admin changes") {
		t.Fatalf("a plan replacing a single request: %q", got)
	}
}

// A plan the person wants otherwise is proposed again whole, replacing the
// waiting one: one review waits, the answer says which it replaced; after
// the person applied it, a replacement is told what became of it.
func TestWsEvalWithdrawReplaceAPlan(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	line := func(goal string) map[string]any {
		return map[string]any{"kind": "agent.start", "args": map[string]any{"tile": "apps/invoices", "goal": goal, "done_when": "the filter shows overdue invoices"}, "why": "the filter"}
	}
	first := fx.tool(t, s, "plan_propose", map[string]any{"title": "Overdue filter", "changes": []any{line("Add an overdue filter"), line("Add a reminder button")}})
	if !strings.Contains(first, `It is request 1; plan-1.json is kept while it waits: to change it, file_edit, then plan_propose {from: "plan-1.json", replaces: 1}.`) { // (D379: every plan sent inline is kept as a session file)
		t.Fatalf("the plan's answer: %q", first)
	}
	second := fx.tool(t, s, "plan_propose", map[string]any{"title": "Overdue filter", "replaces": 1, "changes": []any{line("Add an overdue filter")}})
	if !strings.Contains(second, "Proposed as one plan; nothing is applied.") || !strings.Contains(second, "It replaces request 1, which is withdrawn: your person sees only this one.") {
		t.Fatalf("the replacement's answer: %q", second)
	}
	if w := fx.x.waiting(); len(w) != 1 {
		t.Fatalf("plans waiting at xbin: %v", w)
	}
	if r, _ := fx.ag.db.wsReq(1); r.State != "withdrawn" || r.ReplacedBy != 2 {
		t.Fatalf("the old plan's row: %+v", r)
	}
	if got := fx.tool(t, s, "pending_requests", nil); !strings.Contains(got, "- request 2 — a plan: a plan of 1 change(s): Overdue filter") || !strings.Contains(got, "(it replaced request 1)") || strings.Contains(got, "request 1 —") {
		t.Fatalf("what waits: %q", got)
	}
	// the person applies it; the agent, not yet told, changes it: what became of it
	nw, _ := fx.ag.db.wsReq(2)
	fx.x.applyPlan(nw.Ref, []int{1}, 0)
	got := fx.tool(t, s, "plan_propose", map[string]any{"title": "Overdue filter", "replaces": "2", "changes": []any{line("Add an overdue filter, red")}})
	if !strings.Contains(got, "Request 2 (a plan of 1 change(s): Overdue filter) no longer waits for your person — your person decided") || !strings.Contains(got, "Nothing was filed") {
		t.Fatalf("replacing an applied plan: %q", got)
	}
	if fx.x.count("ProposePlan") != 2 {
		t.Fatalf("plans proposed: %v", fx.x.calls)
	}
}

// stateOf is request id's state at xbind.
func (f *fakeXbin) stateOf(id string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r := f.requests[id]; r != nil {
		return r.State
	}
	return ""
}
