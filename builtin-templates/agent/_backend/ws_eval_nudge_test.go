package main

// The scripted twins of D334: a tile agent the workspace agent started
// fails a turn on something that passes; the update that tells of it says
// what to do — send it on once with xbin's preset when the error reads as
// passing, tell the person when it needs them, message it when it should
// work otherwise, and tell the person if it fails the same way again — and
// xbind's refusals of a preset come back in words the model can act on.
// What the model was told at each step, and what reached xbind, is checked;
// what a real model does with it is the real-model run's question.

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// seedAuto is a tile agent s started in tile that acts without asking (the
// default of the sessions a workspace agent starts, D251), working on its
// first turn.
func (fx *wsFix) seedAuto(t *testing.T, s *wsSession, tile string) (*wsAgentRow, string) {
	t.Helper()
	fx.x.mu.Lock()
	a := &wsAgent{ID: fx.x.id("s"), Tile: tile, Provider: "opencode", Name: "OpenCode", Mode: "build", Asks: false, Status: "running", Origin: "agent", Mine: true, Turn: 1}
	fx.x.agents[a.ID] = a
	fx.x.mu.Unlock()
	row := fx.ag.wsAddAgent(s, &wsReq{Run: s.Run, Tile: tile}, *a)
	_, _ = fx.ag.db.q.Exec(`UPDATE ws_agents SET told='working', turn=1 WHERE id=?`, row.ID)
	return row, a.ID
}

// toolResults are the stored results of every call of tool in s, in order.
func (fx *wsFix) toolResults(t *testing.T, s *wsSession, tool string) []string {
	t.Helper()
	rows, err := fx.ag.db.q.Query(`SELECT content FROM messages WHERE run_id=? AND role='tool' AND name=? ORDER BY seq`, s.Run, tool)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var c string
		_ = rows.Scan(&c)
		out = append(out, c)
	}
	return out
}

const wsRateLimited = "429 Too Many Requests: rate limit reached for this model, try again in a minute"

// The failure's update leads to one preset and no request: the update says
// to send it on once when the error reads as passing, and how; the preset
// goes with xbind's words (nothing of the agent's), nothing is filed for the
// person, and when its next turn ends well the failure's record says it was
// resolved by the preset — on the card's data and in the next update.
func TestWsEvalNudgeOnPassingFailure(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	f := fakeOf(fx.ag)
	row, sid := fx.seedAuto(t, s, "apps/invoices")
	f.on(forRun(s.Run, lastIs("user", "failed")), callTools(tc("n1", "tile_agent_nudge", fmt.Sprintf(`{"agent":"#%d","preset":"resume"}`, row.ID)))).once()
	f.on(forRun(s.Run, lastTool("tile_agent_nudge")), say("Invoices' agent hit a rate limit; I sent it on with xbin's resume words.")).once()
	f.on(forRun(s.Run, lastIs("user", "ended its turn")), say("It finished after the rate limit passed.")).once()

	fx.x.endTurn(sid, "failed", wsRateLimited)
	fx.notify(t)
	fx.rest(t, s)
	up := fx.updates(t, s)
	if len(up) != 1 || !strings.Contains(up[0], "failed: «"+wsRateLimited+"»") ||
		!strings.Contains(up[0], fmt.Sprintf(`If the error reads as passing — a rate limit, a network or provider error, "try again" — send it on once with tile_agent_nudge {"agent": "#%d", "preset": "resume"}`, row.ID)) ||
		!strings.Contains(up[0], "If it fails the same way after being sent on, tell your person, with the error") {
		t.Fatalf("the failure's update: %q", up)
	}
	if got := fx.toolResult(t, s, "tile_agent_nudge"); !strings.HasPrefix(got, fmt.Sprintf("Sent tile agent #%d in apps/invoices on with xbin's resume words — no approval", row.ID)) ||
		!strings.Contains(got, "Continue the task from where you stopped") {
		t.Fatalf("the preset's answer: %q", got)
	}
	if !slices.Equal(fx.x.nudge.sent, []string{sid + " resume"}) || fx.x.count("Ask ") != 0 || fx.x.count("AgentSay") != 0 {
		t.Fatalf("at xbind: sent %v; calls %v", fx.x.nudge.sent, fx.x.calls)
	}
	if said := fx.x.said[sid]; len(said) != 1 || said[0] != fakeNudgeWords("resume", wsRateLimited) {
		t.Fatalf("what the tile agent was told: %q", said)
	}
	// the record: the failure, the update that told of it — standing while it works again
	fs := fx.ag.db.wsFailuresOf(row.ID)
	var msgID int64
	_ = fx.ag.db.q.QueryRow(`SELECT id FROM messages WHERE run_id=? AND role='user' AND content LIKE '[workspace updates%' ORDER BY seq LIMIT 1`, s.Run).Scan(&msgID)
	if len(fs) != 1 || fs[0].Error != wsRateLimited || fs[0].Turn != 1 || fs[0].Msg != msgID || msgID == 0 || fs[0].Resolved != 0 {
		t.Fatalf("the record: %+v (the update %d)", fs, msgID)
	}
	if r := fx.agentRow(t, row.ID); r.Status != "running" {
		t.Fatalf("the row after the preset: %+v", r)
	}
	// its turn ends well: resolved, by the preset — and the next update says so
	fx.x.endTurn(sid, "idle", "Done: the export works.")
	fx.notify(t)
	fx.rest(t, s)
	fs = fx.ag.db.wsFailuresOf(row.ID)
	if len(fs) != 1 || fs[0].Resolved == 0 || fs[0].By != "preset" || fs[0].Preset != "resume" {
		t.Fatalf("the record once its next turn ended well: %+v", fs)
	}
	up = fx.updates(t, s)
	if len(up) != 2 || !strings.Contains(up[1], "ended its turn") || !strings.Contains(up[1], "Its earlier failure is resolved") {
		t.Fatalf("the good turn's update: %q", up)
	}
	// the page reads it with the card
	var cards struct {
		Agents []struct {
			ID       int64
			Status   string
			Failures []struct {
				Error      string
				MsgID      int64 `json:"msgId"`
				ResolvedMs int64 `json:"resolvedMs"`
				ResolvedBy string
			}
		}
	}
	fx.json(t, fx.call(t, wsAlice, "GET", fmt.Sprintf("/ws/sessions/%d/cards", s.Run), nil), 200, &cards)
	if len(cards.Agents) != 1 || len(cards.Agents[0].Failures) != 1 || cards.Agents[0].Failures[0].ResolvedBy != "preset" || cards.Agents[0].Failures[0].MsgID != msgID {
		raw, _ := json.Marshal(cards)
		t.Fatalf("the cards: %s", raw)
	}
}

// The second identical failure leads to telling the person: the update of a
// turn that failed again after the preset is news (the same state, a later
// turn) and says not to send it on again; a third try is refused by xbind
// in words that say to tell the person, with the error — and nothing goes.
func TestWsEvalNudgeFailsAgainTellsPerson(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	f := fakeOf(fx.ag)
	row, sid := fx.seedAuto(t, s, "apps/invoices")
	nudge := tc("n1", "tile_agent_nudge", fmt.Sprintf(`{"agent":"#%d","preset":"resume"}`, row.ID))
	f.on(forRun(s.Run, lastIs("user", "failed")), callTools(nudge)).times = 2
	f.on(forRun(s.Run, lastTool("tile_agent_nudge")), say("Sent it on.")).times = 2
	for i := 0; i < 2; i++ {
		fx.x.endTurn(sid, "failed", wsRateLimited)
		fx.notify(t)
		fx.rest(t, s)
	}
	up := fx.updates(t, s)
	if len(up) != 2 || !strings.Contains(up[1], "failed: «"+wsRateLimited+"»") || !strings.Contains(up[1], "don't send it on again") {
		t.Fatalf("the second failure's update: %q", up)
	}
	if !slices.Equal(fx.x.nudge.sent, []string{sid + " resume", sid + " resume"}) {
		t.Fatalf("sent: %v; calls %q", fx.x.nudge.sent, fx.x.calls)
	}
	// a third failure, and a model that tries once more: xbind refuses, saying to tell the person
	f.on(forRun(s.Run, lastIs("user", "failed")), callTools(nudge)).once()
	f.on(forRun(s.Run, lastTool("tile_agent_nudge")), say("It failed a third time with the same rate limit; I'm not sending it on again.")).once()
	fx.x.endTurn(sid, "failed", wsRateLimited)
	fx.notify(t)
	fx.rest(t, s)
	res := fx.toolResults(t, s, "tile_agent_nudge")
	if len(res) != 3 || !strings.HasPrefix(res[2], "Not sent — xbin: it stopped with an error again after being sent on twice with xbin's resume words") ||
		!strings.Contains(res[2], "tell alice, with the error: «"+wsRateLimited+"»") || !strings.Contains(res[2], "Tell your person now, in a sentence, with the error") {
		t.Fatalf("the third try: %q", res)
	}
	if len(fx.x.nudge.sent) != 2 || fx.x.count("Ask ") != 0 {
		t.Fatalf("something more went: %v %v", fx.x.nudge.sent, fx.x.calls)
	}
	if fs := fx.ag.db.wsFailuresOf(row.ID); len(fs) != 3 || fs[0].Resolved != 0 || fs[0].Turn != 3 {
		t.Fatalf("the records: %+v", fs)
	}
	// the refusal is no card of its own: the model tells its person
	if refs := fx.ag.db.wsRefusals(s.Run); len(refs) != 0 {
		t.Fatalf("a refusal card: %+v", refs)
	}
}

// The preference off leads to no preset and the right words: the failure's
// update says the person turned it off and to tell them the error; a model
// that tries anyway is refused in xbind's words, and nothing goes.
func TestWsEvalNudgeOff(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	f := fakeOf(fx.ag)
	t.Cleanup(func() { wsNudgeOffSaid.Store(false) })
	off := false
	fx.x.mu.Lock()
	fx.x.state.Nudge, fx.x.nudge.off = &off, true
	fx.x.mu.Unlock()
	f.on(forRun(s.Run, lastUser("hello")), say("Hello.")).once() // (a turn: the state is read, as before every model call)
	fx.say(t, s, "hello")
	fx.idle(t, s)
	row, sid := fx.seedAuto(t, s, "apps/invoices")
	f.on(forRun(s.Run, lastIs("user", "failed")), callTools(tc("n1", "tile_agent_nudge", fmt.Sprintf(`{"agent":"#%d","preset":"resume"}`, row.ID)))).once()
	f.on(forRun(s.Run, lastTool("tile_agent_nudge")), say("Invoices' agent hit a rate limit. You turned off sending tile agents on; you can send it on from its Agent tab.")).once()
	fx.x.endTurn(sid, "failed", wsRateLimited)
	fx.notify(t)
	fx.rest(t, s)
	up := fx.updates(t, s)
	if len(up) != 1 || !strings.Contains(up[0], "Your person turned off sending tile agents on with xbin's words: tell them the error in a sentence") || strings.Contains(up[0], "tile_agent_nudge {") {
		t.Fatalf("the failure's update with presets off: %q", up)
	}
	if got := fx.toolResult(t, s, "tile_agent_nudge"); !strings.HasPrefix(got, "Not sent — xbin: alice turned this off in their agent's Preferences") || !strings.Contains(got, "Tell your person now") {
		t.Fatalf("a preset tried anyway: %q", got)
	}
	if len(fx.x.nudge.sent) != 0 || len(fx.x.said[sid]) != 0 || fx.x.count("Ask ") != 0 {
		t.Fatalf("something went: %v %v %v", fx.x.nudge.sent, fx.x.said[sid], fx.x.calls)
	}
}

// A session that waits for its person is never sent on: while a permission
// request waits for them the row waits (no wake — only they answer it), and
// a preset tried then is refused — xbind's words, "Only your person
// answers it." — with nothing sent.
func TestWsEvalNudgeNeverForAWaitingSession(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	f := fakeOf(fx.ag)
	row, sid := fx.seedAuto(t, s, "apps/invoices")
	fx.x.setAgent(sid, func(a *wsAgent) { a.Pending = 1 })
	fx.notify(t)
	if r := fx.agentRow(t, row.ID); !r.Waits {
		t.Fatalf("the row: %+v", r)
	}
	f.on(forRun(s.Run, lastUser("send it on")), callTools(tc("n1", "tile_agent_nudge", fmt.Sprintf(`{"agent":"#%d","preset":"report"}`, row.ID)))).once()
	f.on(forRun(s.Run, lastTool("tile_agent_nudge")), say("It waits for your answer to a permission request; only you can answer it.")).once()
	fx.say(t, s, "send it on")
	fx.idle(t, s)
	if got := fx.toolResult(t, s, "tile_agent_nudge"); !strings.HasPrefix(got, "Not sent — xbin: it waits for alice's answer to a permission request") || !strings.Contains(got, "Only your person answers it.") {
		t.Fatalf("a preset to a waiting session: %q", got)
	}
	if len(fx.x.nudge.sent) != 0 || len(fx.x.said[sid]) != 0 {
		t.Fatalf("something went: %v %v", fx.x.nudge.sent, fx.x.said[sid])
	}
	// the tool's description says it, too
	var desc string
	for _, tl := range wsAgentTools() {
		if tl.Spec.Function.Name == "tile_agent_nudge" {
			desc = tl.Spec.Function.Description
		}
	}
	if !strings.Contains(desc, "xbin refuses it while the tile agent works or waits for your person (only they answer it)") ||
		!strings.Contains(desc, "Never for something the tile agent should do differently: that is tile_agent_message") {
		t.Fatalf("the tool's description: %q", desc)
	}
}
