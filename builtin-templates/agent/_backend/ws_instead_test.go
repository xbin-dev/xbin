package main

// D335 (amends D302's S7): a person who chose "Or tell your agent what to do
// instead…" on xbin's docked approval and then sends a message has answered.
// The page sends xbind's ids of what waited then with the message
// (`instead`); before the message is queued, each one this conversation
// filed and holds as waiting is withdrawn at xbind and recorded as the
// person's doing, and the turn the message begins reads xbin's line saying
// so before their words — the truth about one decided meanwhile included.

import (
	"fmt"
	"strings"
	"sync"
	"testing"
)

// sayInstead sends alice's message with the ids she wrote instead of deciding, as the page does.
func (fx *wsFix) sayInstead(t *testing.T, s *wsSession, text string, ids ...string) {
	t.Helper()
	fx.json(t, fx.call(t, wsAlice, "POST", fmt.Sprintf("/runs/%d/message", s.Run), map[string]any{"text": text, "instead": ids}), 200, nil)
}

// seenBy keeps what the model was sent in the turn a rule answers.
type seenBy struct {
	mu   sync.Mutex
	last string
}

func (b *seenBy) reply(text string) func(LLMRequest) (LLMReply, error) {
	return func(r LLMRequest) (LLMReply, error) {
		for i := len(r.Msgs) - 1; i >= 0; i-- {
			if r.Msgs[i].Role == "user" {
				b.mu.Lock()
				b.last = stripReminder(asText(r.Msgs[i].Content))
				b.mu.Unlock()
				break
			}
		}
		return say(text)(r)
	}
}

func (b *seenBy) text() string { b.mu.Lock(); defer b.mu.Unlock(); return b.last }

// A request and a plan wait; the person sets them aside and writes. Both are
// withdrawn at xbind before the turn, recorded as the person's (no update
// owed), and the model reads one line of xbin's before their words. An id
// of another conversation's, a made-up one and a repeat do nothing.
func TestWsInsteadWithdrawsWhatWaitedBeforeTheTurn(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	f := fakeOf(fx.ag)
	f.on(forRun(s.Run, lastUser("mark them paid")), callTools(tc("d1", "tile_call", `{"tile":"apps/invoices","method":"POST","path":"/invoices/paid","body":"{\"ids\":[1,2]}","why":"Mark invoices 1 and 2 as paid"}`))).once()
	f.on(forRun(s.Run, lastTool("tile_call")), say("It waits for your approval.")).once()
	fx.say(t, s, "mark them paid")
	fx.idle(t, s)
	req := fx.x.pending(t)
	f.on(forRun(s.Run, lastUser("rolls dice")), callTools(tc("p1", "plan_propose", wsDicePlan))).once()
	f.on(forRun(s.Run, lastTool("plan_propose")), say("One plan waits for you.")).once()
	fx.say(t, s, "Make a tool that rolls dice and give it to a new assistant")
	fx.idle(t, s)
	plan := planOf(t, fx)

	// another conversation's request: never reached from this one
	var made struct {
		Session struct{ ID int64 } `json:"session"`
	}
	fx.json(t, fx.call(t, wsAlice, "POST", "/ws/sessions", map[string]any{}), 200, &made)
	s2, err := fx.ag.db.wsSession(made.Session.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.on(forRun(s2.Run, lastUser("archive")), callTools(tc("e1", "tile_call", `{"tile":"apps/invoices","method":"POST","path":"/invoices/archive","body":"{}","why":"Archive the paid invoices"}`))).once()
	f.on(forRun(s2.Run, lastTool("tile_call")), say("It waits for your approval.")).once()
	fx.say(t, s2, "archive the paid ones")
	fx.idle(t, s2)
	var otherRef string
	for _, r := range fx.ag.db.wsReqs(`WHERE run_id=?`, s2.Run) {
		otherRef = r.Ref
	}

	seen := &seenBy{}
	f.on(forRun(s.Run, lastUser("only mark invoice 1")), seen.reply("Understood: only invoice 1.")).once()
	fx.sayInstead(t, s, "no — only mark invoice 1, and no assistant", req.ID, plan.ID, "made-up", req.ID, otherRef)
	// withdrawn at xbind by the time the message was taken
	if st := fx.x.stateOf(req.ID); st != "withdrawn" {
		t.Fatalf("the request at xbind: %s", st)
	}
	if fx.x.count("Withdraw "+req.ID) != 1 || fx.x.count("WithdrawSet "+plan.ID) != 1 || fx.x.count("Withdraw "+otherRef) != 0 || fx.x.count("Withdraw made-up") != 0 {
		t.Fatalf("what was withdrawn at xbind: %v", fx.x.calls)
	}
	if w := fx.x.waiting(); len(w) != 1 || w[0] != otherRef {
		t.Fatalf("what still waits at xbind: %v (the other conversation's %s)", w, otherRef)
	}
	for _, id := range []int64{1, 2} {
		r, _ := fx.ag.db.wsReq(id)
		if r.State != "withdrawn" || r.By != "person" || r.Owed || r.Outcome != wsInsteadOutcome {
			t.Fatalf("request %d's row: %+v", id, r)
		}
	}
	fx.idle(t, s)
	got := seen.text()
	t.Logf("what the model read:\n%s", got)
	want := "[xbin: your person wrote this message instead of deciding what waited for them, so xbin withdrew request 1 (a call to a tile's API: POST /invoices/paid on Invoices) and request 2 ("
	if !strings.HasPrefix(got, want) || !strings.Contains(got, "They no longer wait for them, and replaces: can't name them. File new ones only if they are still wanted after what they say.]\nno — only mark invoice 1, and no assistant") || strings.Contains(got, "Not withdrawn") {
		t.Fatalf("what the model read:\n%s", got)
	}
	// the cards say it was the person's; nothing more is owed or told
	var cards struct {
		Requests []wsReq `json:"requests"`
	}
	fx.json(t, fx.call(t, wsAlice, "GET", fmt.Sprintf("/ws/sessions/%d/cards", s.Run), nil), 200, &cards)
	for _, c := range cards.Requests {
		if c.State != "withdrawn" || c.By != "person" {
			t.Fatalf("a card: %+v", c)
		}
	}
	fx.notify(t)
	fx.rest(t, s)
	if up := fx.updates(t, s); len(up) != 0 {
		t.Fatalf("told again as an update: %q", up)
	}
	// a message without the field changes nothing (S7 for every other message)
	fx.say(t, s2, "and what else?")
	fx.idle(t, s2)
	if w := fx.x.waiting(); len(w) != 1 {
		t.Fatalf("a plain message withdrew something: %v", w)
	}
}

// Decided meanwhile: the person allowed — no, denied — it elsewhere a moment
// before; xbind refuses the withdrawal, the message still goes, and the model
// reads what became of it instead.
func TestWsInsteadTellsTheTruthAboutOneDecidedMeanwhile(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	f := fakeOf(fx.ag)
	f.on(forRun(s.Run, lastUser("mark them paid")), callTools(tc("d1", "tile_call", `{"tile":"apps/invoices","method":"POST","path":"/invoices/paid","body":"{\"ids\":[1,2]}","why":"Mark invoices 1 and 2 as paid"}`))).once()
	f.on(forRun(s.Run, lastTool("tile_call")), say("It waits for your approval.")).once()
	fx.say(t, s, "mark them paid")
	fx.idle(t, s)
	req := fx.x.pending(t)
	fx.x.decide(req.ID, "denied") // at xbind, not yet read here

	seen := &seenBy{}
	f.on(forRun(s.Run, lastUser("forget the invoices")), seen.reply("Fine.")).once()
	fx.sayInstead(t, s, "forget the invoices", req.ID)
	fx.idle(t, s)
	got := seen.text()
	if !strings.HasPrefix(got, "[xbin: your person wrote this message instead of deciding what waited for them. Not withdrawn: Request 1 (POST /invoices/paid on Invoices) no longer waits for your person") || !strings.HasSuffix(got, "\nforget the invoices") {
		t.Fatalf("what the model read:\n%s", got)
	}
	r, _ := fx.ag.db.wsReq(1)
	if r.State != "denied" || r.Owed {
		t.Fatalf("the row: %+v (told in the line, not again)", r)
	}
}

// A brief's start that waits: withdrawn, and the brief is set aside with it —
// not started, and no longer waiting for the person either.
func TestWsInsteadSetsABriefAside(t *testing.T) {
	fx, s := euiFix(t)
	f := fakeOf(fx.ag)
	f.on(forRun(s.Run, lastUser("tic tac toe")), callTools(tc("c1", "tile_agent_brief", tttBrief), tc("c2", "tile_agent_start", `{"brief":1}`))).once()
	f.on(forRun(s.Run, lastTool("tile_agent_start")), say("It starts once you allow it.")).once()
	fx.say(t, s, "turn eui into a tic tac toe game")
	fx.idle(t, s)
	start := fx.x.pending(t)
	if b, _ := fx.ag.db.wsBrief(s.Run, 1); b.State != "asked" {
		t.Fatalf("the brief before: %s", b.State)
	}
	seen := &seenBy{}
	f.on(forRun(s.Run, lastUser("snake")), seen.reply("A snake game, then.")).once()
	fx.sayInstead(t, s, "actually, make it snake", start.ID)
	fx.idle(t, s)
	if fx.x.stateOf(start.ID) != "withdrawn" {
		t.Fatalf("the start at xbind: %s", fx.x.stateOf(start.ID))
	}
	if b, _ := fx.ag.db.wsBrief(s.Run, 1); b.State != "aside" {
		t.Fatalf("the brief after: %s", b.State)
	}
	if got := seen.text(); !strings.Contains(got, "so xbin withdrew request 1 (a tile agent's start: ") || !strings.Contains(got, "It no longer waits for them, and replaces: can't name it.") {
		t.Fatalf("what the model read:\n%s", got)
	}
}
