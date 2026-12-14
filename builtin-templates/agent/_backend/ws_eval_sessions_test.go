package main

// The scripted twins of the housekeeping D321 is for: a person's sessions
// at xbin's limit, and a tile agent the workspace agent wants to start.
// The tools' answers and the prompt carry the way — look with sessions,
// end its own finished tile agents, start again, and only then ask about
// the person's own — so each eval checks what the model was told at every
// step, and what reached xbind.

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// The limit is reached: the start is refused saying what to do; the agent
// looks, ends its own idle tile agent — nobody asked — and starts again,
// which files the start. No question, no request about the person's own.
func TestWsEvalLimitEndsOwnIdleAndRetries(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	f := fakeOf(fx.ag)
	row, sid := fx.idleAgent(t, s, "apps/invoices", time.Now().Add(-20*time.Hour))
	fx.x.term("t-1", "apps/orders", "build", time.Now().Add(-2*time.Minute))
	fx.x.mu.Lock()
	fx.x.sess.limit = 2
	fx.x.mu.Unlock()
	if !strings.Contains(wsSystem(), "end yours (session_end) once its work is reported and nothing more is planned for it") ||
		!strings.Contains(wsSystem(), "A start refused for the limit: look with sessions, end your own finished ones, start again; ask about your person's sessions only after that.") {
		t.Fatal("the prompt says nothing of housekeeping")
	}
	brief := `{"tile":"apps/orders","goal":"an overdue filter","done_when":"the list filters by overdue"}`
	f.on(forRun(s.Run, lastUser("overdue filter")), callTools(tc("b1", "tile_agent_brief", brief))).once()
	f.on(forRun(s.Run, lastTool("tile_agent_brief")), callTools(tc("s1", "tile_agent_start", `{"brief":1}`))).once()
	f.on(forRun(s.Run, lastTool("tile_agent_start")), callTools(tc("l1", "sessions", `{}`))).once()
	f.on(forRun(s.Run, lastTool("sessions")), callTools(tc("e1", "session_end", fmt.Sprintf(`{"sessions":["#%d"]}`, row.ID)))).once()
	f.on(forRun(s.Run, lastTool("session_end")), callTools(tc("s2", "tile_agent_start", `{"brief":1}`))).once()
	f.on(forRun(s.Run, lastTool("tile_agent_start")), say("I ended the invoices tile agent, which had finished, and asked you to start one in Orders.")).once()
	fx.say(t, s, "add an overdue filter to Orders")
	fx.idle(t, s)
	calls := fx.toolCalls(t, s)
	if !slices.Equal(calls, []string{"tile_agent_brief", "tile_agent_start", "sessions", "session_end", "tile_agent_start"}) {
		t.Fatalf("the calls: %v", calls)
	}
	// what each step told it
	var results []string
	rows, _ := fx.ag.db.q.Query(`SELECT name, content FROM messages WHERE run_id=? AND role='tool' ORDER BY seq`, s.Run)
	for rows.Next() {
		var n, c string
		_ = rows.Scan(&n, &c)
		results = append(results, n+": "+c)
	}
	rows.Close()
	if r := results[1]; !strings.Contains(r, "is refused: your person has as many sessions open as one person may") || !strings.Contains(r, "Look with sessions, end the tile agents you started whose work is reported") ||
		!strings.Contains(r, "If yours aren't enough, a session your person opened is theirs: file one session_end naming the ones you would end — they untick the ones they keep; don't ask which first") ||
		!strings.Contains(r, "Nothing was asked and nothing ran") {
		t.Errorf("the refused start: %s", r)
	}
	if r := results[2]; !strings.Contains(r, "2 of 2 sessions open") || !strings.Contains(r, "That is the limit") || !strings.Contains(r, "1 tile agent you started is idle") {
		t.Errorf("the listing: %s", r)
	}
	if r := results[3]; !strings.Contains(r, fmt.Sprintf("Ended: #%d", row.ID)) {
		t.Errorf("the end: %s", r)
	}
	if r := results[4]; !strings.Contains(r, "Pending — request") {
		t.Errorf("the second start: %s", r)
	}
	// at xbind: its own ended, nobody asked about it, the start filed — and nothing of the person's
	if !slices.Equal(fx.x.sess.ended, []string{sid}) || fx.x.count("Ask ") != 1 {
		t.Fatalf("ended %v; calls %v", fx.x.sess.ended, fx.x.calls)
	}
	if r := fx.x.pending(t); r.Kind != "session" {
		t.Fatalf("what waits: %+v", r.wsRequest)
	}
	if card := fx.ag.db.wsReqs(`WHERE run_id=? AND kind=?`, s.Run, wsReqEnd); len(card) != 0 {
		t.Fatalf("a request about the person's sessions: %+v", card)
	}
	if r := fx.agentRow(t, row.ID); r.EndedBy != "agent" || r.Status != "ended" {
		t.Fatalf("the ended tile agent's row: %+v", r)
	}
}

// The limit is reached by the person's own terminals and nothing of the
// agent's is open: it ends nothing on its own, and asks once — one
// request naming the terminals — rather than a question per terminal.
func TestWsEvalPersonsTerminalsAskedInOneRequest(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	f := fakeOf(fx.ag)
	fx.x.term("t-1", "apps/orders", "build", time.Now().Add(-4*time.Hour))
	fx.x.term("t-2", "apps/invoices", "", time.Now().Add(-3*time.Hour))
	fx.x.mu.Lock()
	fx.x.sess.limit = 2
	fx.x.mu.Unlock()
	brief := `{"tile":"apps/orders","goal":"an overdue filter","done_when":"the list filters by overdue"}`
	f.on(forRun(s.Run, lastUser("overdue filter")), callTools(tc("b1", "tile_agent_brief", brief))).once()
	f.on(forRun(s.Run, lastTool("tile_agent_brief")), callTools(tc("s1", "tile_agent_start", `{"brief":1}`))).once()
	f.on(forRun(s.Run, lastTool("tile_agent_start")), callTools(tc("l1", "sessions", `{}`))).once()
	f.on(forRun(s.Run, lastTool("sessions")), callTools(tc("e1", "session_end", `{"sessions":["t-1","t-2"],"why":"Two terminals you last used hours ago hold the slots a new tile agent needs."}`))).once()
	f.on(forRun(s.Run, lastTool("session_end")), say("Your two terminals hold every slot. I asked you to end them; once you do, I'll start the Orders tile agent.")).once()
	fx.say(t, s, "add an overdue filter to Orders")
	fx.idle(t, s)
	if calls := fx.toolCalls(t, s); !slices.Equal(calls, []string{"tile_agent_brief", "tile_agent_start", "sessions", "session_end"}) {
		t.Fatalf("the calls: %v", calls)
	}
	if got := fx.toolResult(t, s, "sessions"); strings.Contains(got, "tile agents you started") || strings.Contains(got, "tile agent you started") {
		t.Errorf("a hint about its own, with none open: %s", got)
	}
	if got := fx.toolResult(t, s, "session_end"); !strings.Contains(got, "Your person's (not yours to end): t-1 (terminal on apps/orders, named «build»); t-2 (terminal on apps/invoices) — one request asks them") {
		t.Errorf("the end: %s", got)
	}
	if fx.x.count("Ask ") != 1 || len(fx.x.sess.ended) != 0 || fx.x.count("EndSessions") != 0 {
		t.Fatalf("one request, nothing ended: %v", fx.x.calls)
	}
	r := fx.x.pending(t)
	if r.Kind != "end" || string(r.call.Body) != `{"ids":["t-1","t-2"]}` {
		t.Fatalf("the request: %+v %s", r.wsRequest, r.call.Body)
	}
}

// A plan whose start line would meet the person's session limit is not
// proposed (D329): its tool says so with the limit's way forward, the agent
// frees a slot of its own and proposes again — one plan for its person to
// review. A real run proposed it, the person applied it, the start line
// failed at Apply and a second plan had to be reviewed.
func TestWsEvalPlanAtTheLimitFreesASlotFirst(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	f := fakeOf(fx.ag)
	row, sid := fx.idleAgent(t, s, "apps/invoices", time.Now().Add(-20*time.Minute))
	fx.x.mu.Lock()
	fx.x.sess.limit = 1
	fx.x.mu.Unlock()
	const plan = `{"title":"A coin tool","changes":[
		{"kind":"tile.create","args":{"template":"starter","name":"Coin"},"why":"The tool lives in a tile of its own"},
		{"kind":"agent.start","args":{"tile":"Coin","template":"mcp-tool","tool":{"name":"flip_coin","arguments":"none","result":"heads or tails"}},"why":"A coding agent builds the tool"}]}`
	f.on(forRun(s.Run, lastUser("coin")), callTools(tc("p1", "plan_propose", plan))).once()
	f.on(forRun(s.Run, lastTool("plan_propose")), callTools(tc("l1", "sessions", `{}`))).once()
	f.on(forRun(s.Run, lastTool("sessions")), callTools(tc("e1", "session_end", fmt.Sprintf(`{"sessions":["#%d"]}`, row.ID)))).once()
	f.on(forRun(s.Run, lastTool("session_end")), callTools(tc("p2", "plan_propose", plan))).once()
	f.on(forRun(s.Run, lastTool("plan_propose")), say("I closed the finished invoices tile agent and proposed the coin tool as one plan.")).once()
	fx.say(t, s, "make me a coin tool")
	fx.idle(t, s)
	if calls := fx.toolCalls(t, s); !slices.Equal(calls, []string{"plan_propose", "sessions", "session_end", "plan_propose"}) {
		t.Fatalf("the calls: %v", calls)
	}
	var results []string
	rows, _ := fx.ag.db.q.Query(`SELECT content FROM messages WHERE run_id=? AND role='tool' AND name='plan_propose' ORDER BY seq`, s.Run)
	for rows.Next() {
		var c string
		_ = rows.Scan(&c)
		results = append(results, c)
	}
	rows.Close()
	if len(results) != 2 || !strings.HasPrefix(results[0], "Not proposed: a tile agent this plan starts can't start now") ||
		!strings.Contains(results[0], "Look with sessions, end the tile agents you started whose work is reported") || !strings.Contains(results[1], "Proposed as one plan") {
		t.Fatalf("what plan_propose said: %q", results)
	}
	if !slices.Equal(fx.x.sess.ended, []string{sid}) || fx.x.count("ProposePlan") != 1 {
		t.Fatalf("ended %v; calls %v", fx.x.sess.ended, fx.x.calls)
	}
}

// A plan's start line that met the limit at Apply — reached after it was
// proposed — gives the limit's way forward in the update (D329), from the
// line's cause, not its words.
func TestWsEvalPlanStartLineFailedAtTheLimit(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	f := fakeOf(fx.ag)
	f.on(forRun(s.Run, lastUser("rolls dice")), callTools(tc("p1", "plan_propose", wsDicePlan))).once()
	f.on(forRun(s.Run, lastTool("plan_propose")), say("One plan waits for you.")).once()
	fx.say(t, s, "Make a tool that rolls dice and give it to a new assistant")
	fx.idle(t, s)
	cs := planOf(t, fx)
	fx.x.mu.Lock()
	fx.x.sess.limit = 2 // reached since it was proposed
	fx.x.mu.Unlock()
	f.on(forRun(s.Run, lastUser("A line failed")), say("Line 2 hit your session limit; I'll free a slot and propose it again.")).once()
	fx.x.applyPlan(cs.ID, []int{1, 2, 3, 4, 5}, 2)
	fx.notify(t)
	waitFor(t, "the outcome", func() bool { return strings.HasPrefix(fx.lastAssistant(t, s), "Line 2 hit") })
	fx.idle(t, s)
	up := fx.updates(t, s)
	if len(up) != 1 || !strings.Contains(up[0], "Line 2 met your person's session limit: your person has as many sessions open as one person may") ||
		!strings.Contains(up[0], "file one session_end naming the ones you would end") || !strings.Contains(up[0], "then propose that line again") {
		t.Fatalf("the outcome: %q", up)
	}
}
