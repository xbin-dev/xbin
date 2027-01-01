package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// openRow is the local row of tile agent id, as it stands now.
func (fx *wsFix) agentRow(t *testing.T, id int64) *wsAgentRow {
	t.Helper()
	rows := fx.ag.db.wsAgents(`WHERE id=?`, id)
	if len(rows) != 1 {
		t.Fatalf("no tile agent row %d", id)
	}
	return rows[0]
}

// idleAgent is a tile agent s started on tile, idle since at.
func (fx *wsFix) idleAgent(t *testing.T, s *wsSession, tile string, at time.Time) (*wsAgentRow, string) {
	t.Helper()
	row, sid := fx.seedAgent(t, s, tile)
	fx.x.setAgent(sid, func(a *wsAgent) { a.Status = "idle" })
	fx.x.lastIO(sid, at)
	_, _ = fx.ag.db.q.Exec(`UPDATE ws_agents SET status='idle', told='idle', turn=1, told_turn=1 WHERE id=?`, row.ID) // (its turn's end told already)
	return row, sid
}

// sessions (D321): the person's open sessions on the tiles the conversation
// is connected to — terminals and coding-agent sessions — who started each,
// working, waiting or idle, the count against the limit and what is only
// counted; the last line only of this conversation's own tile agents.
func TestWsSessionsListing(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	other := fx.session(t, map[string]any{"name": "Side"})
	now := time.Now()
	mine, mineID := fx.idleAgent(t, s, "apps/invoices", now.Add(-26*time.Hour))
	fx.x.setAgent(mineID, func(a *wsAgent) { a.Last = "filter done, tests pass" })
	_, theirsID := fx.idleAgent(t, other, "apps/orders", now.Add(-2*time.Hour))
	fx.x.setAgent(theirsID, func(a *wsAgent) { a.Last = "SECRET of the other conversation" })
	fx.x.mu.Lock()
	fx.x.agents["p-1"] = &wsAgent{ID: "p-1", Tile: "apps/orders", Provider: "codex", Name: "Codex", Status: "running", Turn: 2, Last: "SECRET of the person"}
	fx.x.agents["o-1"] = &wsAgent{ID: "o-1", Tile: "apps/invoices", Provider: "claude", Name: "Claude Code", Status: "running", Origin: "agent", Pending: 1}
	fx.x.sess.notListed = 3
	fx.x.mu.Unlock()
	fx.x.term("t-1", "apps/invoices", "deploy", now.Add(-5*time.Minute))
	out := fx.tool(t, s, "sessions", nil)
	for _, want := range []string{
		"8 of 32 sessions open for your person (terminals and coding-agent sessions together).",
		"3 more on tiles this conversation is not connected to (counted, not shown).",
		fmt.Sprintf("- #%d: Claude Code session, started by this conversation (tile agent #%d)", mine.ID, mine.ID),
		"idle since " + now.Add(-26*time.Hour).UTC().Format("2 Jan 15:04 UTC"),
		"; asks before acting; its last line «filter done, tests pass».",
		"- " + theirsID + ": Claude Code session, started by another conversation of yours",
		"- t-1: terminal, your person's own, named «deploy»", "last input or output " + now.Add(-5*time.Minute).UTC().Format("15:04 UTC") + " (whether something runs in it isn't known)",
		"- p-1: Codex session, your person's own", "working (a turn is running",
		"- o-1: Claude Code session, started by another agent", "waits for your person's answer to a permission request",
		"2 tile agents you started are idle (the oldest since " + now.Add(-26*time.Hour).UTC().Format("2 Jan 15:04 UTC") + "), each holding a slot: end the ones whose work you have reported",
		// a terminal is told of by what xbind knows (D329: a real model called one "empty")
		"\nDescribe a terminal only by its name, its tile and when bytes last went through it; xbin does not know what runs in it or whether it is empty.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the listing lacks %q:\n%s", want, out)
		}
	}
	for _, never := range []string{"SECRET", mineID} {
		if strings.Contains(out, never) {
			t.Errorf("the listing says %q:\n%s", never, out)
		}
	}
	// grouped by tile, the last active first: apps/invoices (5 minutes ago) before apps/orders
	if strings.Index(out, "apps/invoices:") > strings.Index(out, "apps/orders:") {
		t.Errorf("tiles out of order:\n%s", out)
	}
	if one := fx.tool(t, s, "sessions", map[string]any{"tile": "apps/orders"}); strings.Contains(one, "t-1") || !strings.Contains(one, "p-1") {
		t.Errorf("one tile: %s", one)
	}
	// at the limit, it says so
	fx.x.mu.Lock()
	fx.x.sess.limit = 8
	fx.x.mu.Unlock()
	if at := fx.tool(t, s, "sessions", nil); !strings.Contains(at, "8 of 8 sessions open") || !strings.Contains(at, "That is the limit: no new tile agent can start until a session ends.") {
		t.Errorf("at the limit: %s", at)
	}
}

// session_end of its own (D321): ended at once, nobody asked; the local
// row says ended by the agent (its card, the strip), and nothing more is
// told of it. A working one only with even_if_working; dry_run does
// nothing; an id it can't see is said so.
func TestWsSessionEndOwn(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	row, sid := fx.idleAgent(t, s, "apps/invoices", time.Now().Add(-time.Hour))
	busy, busyID := fx.seedAgent(t, s, "apps/orders") // running
	if got := fx.tool(t, s, "session_end", map[string]any{"sessions": []any{fmt.Sprintf("#%d", row.ID)}, "dry_run": true}); !strings.Contains(got, "these you started would end at once, nobody asked") || !strings.Contains(got, "Nothing was done.") {
		t.Fatalf("dry run: %s", got)
	}
	if fx.x.count("EndSessions") != 0 || fx.x.count("Ask") != 0 {
		t.Fatal("the dry run ended or asked something")
	}
	got := fx.tool(t, s, "session_end", map[string]any{"sessions": []any{fmt.Sprintf("#%d", row.ID)}})
	if !strings.Contains(got, fmt.Sprintf("Ended: #%d (Claude Code session on apps/invoices).", row.ID)) || !strings.Contains(got, "no longer count toward your person's limit") {
		t.Fatalf("ending its own: %s", got)
	}
	if fx.x.count("Ask") != 0 || len(fx.x.sess.ended) != 1 || fx.x.sess.ended[0] != sid {
		t.Fatalf("asked, or ended the wrong thing: %v %v", fx.x.calls, fx.x.sess.ended)
	}
	r := fx.agentRow(t, row.ID)
	if r.Status != "ended" || r.EndedBy != "agent" || r.EndedMs == 0 || r.live() {
		t.Fatalf("the row after: %+v", r)
	}
	fx.notify(t)
	if r := fx.agentRow(t, row.ID); r.Status != "ended" || r.Owed {
		t.Fatalf("the row after a reconcile: %+v", r)
	}
	// working: refused without even_if_working, ended with it, saying what it interrupted
	if got := fx.tool(t, s, "session_end", map[string]any{"sessions": []any{busyID}}); !strings.Contains(got, "nothing was ended") || !strings.Contains(got, "even_if_working") {
		t.Fatalf("a working one: %s", got)
	}
	if got := fx.tool(t, s, "session_end", map[string]any{"sessions": []any{busyID}, "even_if_working": true}); !strings.Contains(got, fmt.Sprintf("#%d (Claude Code session on apps/orders) — interrupted: a turn was running", busy.ID)) {
		t.Fatalf("even_if_working: %s", got)
	}
	if got := fx.tool(t, s, "session_end", map[string]any{"sessions": []any{"nope", fmt.Sprintf("#%d", row.ID)}}); !strings.Contains(got, "nope, #") || !strings.Contains(got, "not an open session this conversation can see") {
		t.Fatalf("one it can't see, and one that ended: %s", got)
	}
}

// session_end of the person's (D321): ONE request that names them all;
// approved with one unticked, exactly the ticked one ends and the agent is
// told which; a mixed list ends its own at once and asks for the rest.
func TestWsSessionEndPersons(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	row, sid := fx.idleAgent(t, s, "apps/invoices", time.Now().Add(-time.Hour))
	fx.x.term("t-1", "apps/invoices", "deploy", time.Now().Add(-time.Minute))
	fx.x.term("t-2", "apps/invoices", "", time.Now().Add(-3*time.Hour))
	got := fx.tool(t, s, "session_end", map[string]any{"sessions": []any{fmt.Sprintf("#%d", row.ID), "t-1", "t-2"}, "why": "two old terminals hold your slots"})
	if !strings.Contains(got, fmt.Sprintf("Ended: #%d", row.ID)) || !strings.Contains(got, "Your person's (not yours to end): t-1 (terminal on apps/invoices, named «deploy»); t-2 (terminal on apps/invoices) — one request asks them, every one ticked") ||
		!strings.Contains(got, "Pending — request") {
		t.Fatalf("a mixed list: %s", got)
	}
	if fx.x.count("Ask ") != 1 || len(fx.x.sess.ended) != 1 || fx.x.sess.ended[0] != sid {
		t.Fatalf("one request, its own ended: %v ended %v", fx.x.calls, fx.x.sess.ended)
	}
	r := fx.x.pending(t)
	if r.Kind != "end" || r.call.Path != wsEndPath || string(r.call.Body) != `{"ids":["t-1","t-2"]}` || r.summary != "two old terminals hold your slots" {
		t.Fatalf("the request: %+v %s", r.wsRequest, r.call.Body)
	}
	fx.x.tick(r.ID, "t-1")
	fx.notify(t)
	if len(fx.x.sess.ended) != 2 || fx.x.sess.ended[1] != "t-1" {
		t.Fatalf("the approved end: %v", fx.x.sess.ended)
	}
	req := fx.ag.db.wsReqs(`WHERE kind=?`, wsReqEnd)
	if len(req) != 1 || req[0].State != "used" || !strings.Contains(req[0].Outcome, "approved by your person — ended: t-1 (terminal on apps/invoices)") ||
		!strings.Contains(req[0].Outcome, "Not ended: t-2: your person unticked it: it stays open") || req[0].Result != "1 ended, 1 not" {
		t.Fatalf("what the conversation is told: %+v", req)
	}
	if got := wsReqKind(req[0]); got != "ending your person's sessions" {
		t.Errorf("its kind: %s", got)
	}
}

// A session's id is sixteen random hex digits, and one in some 1,800 has no
// letter among them: it is that session's id still, never a tile agent's
// number (session_end said of such a terminal that it isn't open).
func TestWsSessionIDOfDigits(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	const term, agent = "0347518468578851", "0000000000000001"
	fx.x.term(term, "apps/invoices", "", time.Now().Add(-time.Hour))
	first, _ := fx.idleAgent(t, s, "apps/orders", time.Now().Add(-time.Hour)) // #1, what the digits of the other's id say as a number
	row, sid := fx.idleAgent(t, s, "apps/invoices", time.Now().Add(-time.Hour))
	fx.x.mu.Lock()
	a := fx.x.agents[sid]
	delete(fx.x.agents, sid)
	a.ID = agent
	fx.x.agents[agent] = a
	fx.x.mu.Unlock()
	if _, err := fx.ag.db.q.Exec(`UPDATE ws_agents SET session=? WHERE id=?`, agent, row.ID); err != nil {
		t.Fatal(err)
	}
	if first.ID != 1 {
		t.Fatalf("the first tile agent is #%d", first.ID)
	}
	for name, want := range map[string]int64{agent: row.ID, "1": first.ID, "#1": first.ID, fmt.Sprintf("#%d", row.ID): row.ID} {
		if got, err := fx.ag.db.wsAgentOf(s.Run, name); err != nil || got.ID != want {
			t.Errorf("tile agent %q: %+v %v, want #%d", name, got, err, want)
		}
	}
	got := fx.tool(t, s, "session_end", map[string]any{"sessions": []any{term, agent}, "dry_run": true})
	if !strings.Contains(got, fmt.Sprintf("nobody asked: #%d (Claude Code session on apps/invoices)", row.ID)) || !strings.Contains(got, term+" (terminal on apps/invoices)") {
		t.Fatalf("named by their ids: %s", got)
	}
	got = fx.tool(t, s, "session_end", map[string]any{"sessions": []any{term}, "why": "an old terminal holds a slot"})
	if !strings.Contains(got, "one request asks them") {
		t.Fatalf("the person's terminal: %s", got)
	}
	if r := fx.x.pending(t); r.Kind != "end" || string(r.call.Body) != `{"ids":["`+term+`"]}` {
		t.Fatalf("the request: %+v %s", r.wsRequest, r.call.Body)
	}
}
