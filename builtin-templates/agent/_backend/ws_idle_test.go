package main

// covers D317 — a workspace agent's session idle for six hours is
// compacted before it goes on, by default: when its person opens it (the
// page's PUT /ws/prefs {lastSession}), or before the turn its next message
// or update starts; skipped — once, in the journal — when it isn't worth a
// call; and what waits for the person is as usable after it as before.

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// talk has n turns in s, each answered with about tokens tokens; the
// compaction budget is out of the way (the fixture has no gateway: 32 000).
func (fx *wsFix) talk(t *testing.T, s *wsSession, n, tokens int) {
	t.Helper()
	if _, err := fx.ag.db.q.Exec(`UPDATE runs SET config=json_set(config, '$.tokenBudget', 400000) WHERE id=?`, s.Run); err != nil {
		t.Fatal(err)
	}
	fakeOf(fx.ag).on(forRun(s.Run, func(r LLMRequest) bool { return r.Purpose == "turn" && lastUser("question ")(r) }), say(idleAnswer(tokens)))
	for i := 0; i < n; i++ {
		fx.say(t, s, fmt.Sprintf("question %d", i))
		fx.idle(t, s)
	}
}

// open is the page showing s to its person (ws/store.js select).
func (fx *wsFix) open(t *testing.T, s *wsSession) {
	t.Helper()
	fx.json(t, fx.call(t, wsAlice, "PUT", "/ws/prefs", map[string]any{"lastSession": s.Run}), 200, nil)
}

func wsSummarizer(f *fakeLLM) {
	f.on(func(r LLMRequest) bool { return r.Purpose == "compact" }, say("SUMMARY: the questions so far were answered at length."))
}

// callIndexIn is the place in calls of the first of purpose (-1: none).
func callIndexIn(calls []LLMRequest, purpose string) int {
	for i, c := range calls {
		if c.Purpose == purpose {
			return i
		}
	}
	return -1
}

// turnCall is s's first turn call whose last user message says text.
func turnCall(t *testing.T, f *fakeLLM, run int64, text string) LLMRequest {
	t.Helper()
	for _, c := range f.callsFor(run) {
		if c.Purpose == "turn" && lastUser(text)(c) {
			return c
		}
	}
	t.Fatalf("no turn call for %q", text)
	return LLMRequest{}
}

// Opened by its person at 5 h 59 min: nothing. At six hours: the compaction,
// queued by the open and done with no message — one call, the step saying
// why and for how long; a second open does nothing more; the next message's
// turn makes no second one and reads the summary.
func TestWsIdleCompactWhenOpened(t *testing.T) {
	fx := newWsFix(t)
	skew := idleClock(fx.ag.eng)
	s := fx.main(t)
	f := fakeOf(fx.ag)
	wsSummarizer(f)
	fx.talk(t, s, 12, 3000)
	if got := fx.ag.eng.idleAfter(); got != 6*time.Hour {
		t.Fatalf("a workspace agent's default: %v, want 6h", got)
	}
	skew.Store(int64(6*time.Hour - time.Minute))
	fx.open(t, s)
	fx.idle(t, s)
	if n := purposeCalls(f, s.Run, "compact"); n != 0 || len(stepsOf(t, fx.ag.db, s.Run, "compaction")) != 0 {
		t.Fatalf("opened at 5 h 59 min: %d compaction call(s)", n)
	}

	skew.Store(int64(6 * time.Hour))
	turns := purposeCalls(f, s.Run, "turn")
	fx.open(t, s)
	waitFor(t, "the compaction", func() bool { return len(stepsOf(t, fx.ag.db, s.Run, "compaction")) == 1 })
	fx.idle(t, s)
	st := stepsOf(t, fx.ag.db, s.Run, "compaction")[0]
	if purposeCalls(f, s.Run, "compact") != 1 || purposeCalls(f, s.Run, "turn") != turns || statusOf(fx.ag.db, s.Run) != statusIdle {
		t.Fatalf("opened at six hours: %d compaction call(s), %d turn call(s) more, %s", purposeCalls(f, s.Run, "compact"), purposeCalls(f, s.Run, "turn")-turns, statusOf(fx.ag.db, s.Run))
	}
	if st["reason"] != idleReason || st["idleMs"].(float64) < float64((6*time.Hour).Milliseconds()) || st["messages"].(float64) < 6 {
		t.Fatalf("the step: %v", st)
	}
	var view struct {
		Steps []struct {
			Kind   string `json:"kind"`
			Detail string `json:"detail"`
		} `json:"steps"`
	}
	fx.json(t, fx.call(t, wsAlice, "GET", fmt.Sprintf("/runs/%d/view?limit=20", s.Run), nil), 200, &view)
	said := ""
	for _, v := range view.Steps {
		if v.Kind == "compaction" {
			said = v.Detail
		}
	}
	if !strings.Contains(said, `"reason":"idle"`) || !strings.Contains(said, `"idleMs":`) {
		t.Fatalf("the view's compaction step: %q", said)
	}

	fx.open(t, s)
	fx.idle(t, s)
	if purposeCalls(f, s.Run, "compact") != 1 || len(stepsOf(t, fx.ag.db, s.Run, "compaction")) != 1 || len(stepsOf(t, fx.ag.db, s.Run, idleStepKind)) != 0 {
		t.Fatal("a second open did more")
	}
	f.on(forRun(s.Run, lastUser("where were we")), say("Here.")).once()
	fx.say(t, s, "where were we")
	fx.idle(t, s)
	if purposeCalls(f, s.Run, "compact") != 1 || !strings.Contains(sysOf(turnCall(t, f, s.Run, "where were we")), "SUMMARY: the questions so far") {
		t.Fatal("the turn after it: a second compaction, or no summary")
	}
	assertTranscriptValid(t, fx.ag.db, s.Run)
}

// No open: the message after seven hours is preceded by the compaction, in
// its turn, before the message is delivered.
func TestWsIdleCompactBeforeTheTurn(t *testing.T) {
	fx := newWsFix(t)
	skew := idleClock(fx.ag.eng)
	s := fx.main(t)
	f := fakeOf(fx.ag)
	wsSummarizer(f)
	fx.talk(t, s, 12, 3000)
	skew.Store(int64(7 * time.Hour))
	f.on(forRun(s.Run, lastUser("after the break")), say("Welcome back.")).once()
	fx.say(t, s, "after the break")
	fx.idle(t, s)
	compact := callIndex(f, func(r LLMRequest) bool { return r.Run == s.Run && r.Purpose == "compact" })
	turn := callIndex(f, func(r LLMRequest) bool {
		return r.Run == s.Run && r.Purpose == "turn" && lastUser("after the break")(r)
	})
	if compact < 0 || turn < 0 || compact > turn || purposeCalls(f, s.Run, "compact") != 1 {
		t.Fatalf("the compaction (call %d) must precede the turn (call %d), once", compact, turn)
	}
	// what it folded is what the summarizer read, the message was not
	f.mu.Lock()
	folded := asText(f.calls[compact].Msgs[1].Content)
	f.mu.Unlock()
	if strings.Contains(folded, "after the break") || !strings.Contains(folded, "question 0") {
		t.Fatalf("the summarizer read: %q", clip(folded, 300))
	}
}

// Not worth a call: a small conversation, nothing added since the last
// compaction (a step from before D317, without the seq it saw, is judged by
// size instead), the agent paused, a quota in force, a summarizer that
// fails. Each is said once in the journal — a step of kind idle the chat
// never draws — and the turn goes on uncompacted.
func TestWsIdleCompactSkips(t *testing.T) {
	skipOf := func(t *testing.T, fx *wsFix, s *wsSession) []string {
		t.Helper()
		var out []string
		for _, d := range stepsOf(t, fx.ag.db, s.Run, idleStepKind) {
			out = append(out, fmt.Sprint(d["reason"]))
		}
		return out
	}
	goOn := func(t *testing.T, fx *wsFix, s *wsSession) {
		t.Helper()
		f := fakeOf(fx.ag)
		f.on(forRun(s.Run, lastUser("go on")), say("Going on.")).once()
		fx.say(t, s, "go on")
		fx.idle(t, s)
		if !strings.Contains(fx.lastAssistant(t, s), "Going on.") {
			t.Fatal("the turn did not go on")
		}
	}
	t.Run("small", func(t *testing.T) {
		fx := newWsFix(t)
		skew := idleClock(fx.ag.eng)
		s := fx.main(t)
		f := fakeOf(fx.ag)
		wsSummarizer(f)
		fx.talk(t, s, 2, 300)
		skew.Store(int64(7 * time.Hour))
		fx.open(t, s)
		fx.idle(t, s)
		fx.open(t, s)
		fx.idle(t, s)
		goOn(t, fx, s)
		if got := skipOf(t, fx, s); purposeCalls(f, s.Run, "compact") != 0 || strings.Join(got, ",") != idleSkipSmall {
			t.Fatalf("a small conversation: %d compaction call(s), skips %v", purposeCalls(f, s.Run, "compact"), got)
		}
		if d := stepsOf(t, fx.ag.db, s.Run, idleStepKind)[0]; d["foldTokens"].(float64) >= idleFoldFloor || d["idleMs"].(float64) < float64((7*time.Hour).Milliseconds()) {
			t.Fatalf("the skip's line: %v", d)
		}
	})
	for _, old := range []bool{false, true} {
		t.Run(fmt.Sprintf("unchanged/before-D317=%v", old), func(t *testing.T) {
			fx := newWsFix(t)
			skew := idleClock(fx.ag.eng)
			s := fx.main(t)
			f := fakeOf(fx.ag)
			wsSummarizer(f)
			fx.talk(t, s, 12, 3000)
			fx.json(t, fx.call(t, wsAlice, "POST", fmt.Sprintf("/runs/%d/compact", s.Run), nil), 200, nil)
			if old {
				_, _ = fx.ag.db.q.Exec(`UPDATE steps SET detail=json_remove(detail, '$.seq') WHERE run_id=? AND kind='compaction'`, s.Run)
			}
			skew.Store(int64(7 * time.Hour))
			goOn(t, fx, s)
			want := idleSkipUnchanged
			if old {
				want = idleSkipSmall // what a person's compaction left: the newest six messages
			}
			if got := skipOf(t, fx, s); purposeCalls(f, s.Run, "compact") != 1 || strings.Join(got, ",") != want {
				t.Fatalf("after a person's compaction: %d compaction call(s), skips %v, want %s", purposeCalls(f, s.Run, "compact"), got, want)
			}
		})
	}
	t.Run("paused", func(t *testing.T) {
		fx := newWsFix(t)
		skew := idleClock(fx.ag.eng)
		s := fx.main(t)
		f := fakeOf(fx.ag)
		wsSummarizer(f)
		fx.talk(t, s, 12, 3000)
		skew.Store(int64(7 * time.Hour))
		fx.x.mu.Lock()
		fx.x.paused = true
		fx.x.mu.Unlock()
		wsOffForget()
		fx.open(t, s)
		fx.idle(t, s)
		fx.open(t, s)
		fx.idle(t, s)
		if got := skipOf(t, fx, s); purposeCalls(f, s.Run, "compact") != 0 || strings.Join(got, ",") != idleSkipOff {
			t.Fatalf("paused: %d compaction call(s), skips %v", purposeCalls(f, s.Run, "compact"), got)
		}
		// resumed: judged again at the next open
		fx.x.mu.Lock()
		fx.x.paused = false
		fx.x.mu.Unlock()
		wsOffForget()
		fx.open(t, s)
		waitFor(t, "the compaction once resumed", func() bool { return purposeCalls(f, s.Run, "compact") == 1 })
		fx.idle(t, s)
	})
	t.Run("quota", func(t *testing.T) {
		fx := newWsFix(t)
		skew := idleClock(fx.ag.eng)
		s := fx.main(t)
		f := fakeOf(fx.ag)
		wsSummarizer(f)
		fx.talk(t, s, 12, 3000)
		skew.Store(int64(7 * time.Hour))
		q := wsQuota{Stopped: true, Quota: "user.tokensPerDay", Limit: 1e6, Used: 1e6, Resets: time.Now().Add(5 * time.Hour).UTC().Format(time.RFC3339)}
		if err := fx.ag.db.putSetting(wsQuotaKey, mustJSON(q)); err != nil {
			t.Fatal(err)
		}
		goOn(t, fx, s)
		if got := skipOf(t, fx, s); purposeCalls(f, s.Run, "compact") != 0 || strings.Join(got, ",") != idleSkipQuota {
			t.Fatalf("a quota in force: %d compaction call(s), skips %v", purposeCalls(f, s.Run, "compact"), got)
		}
	})
	t.Run("failed", func(t *testing.T) {
		fx := newWsFix(t)
		skew := idleClock(fx.ag.eng)
		s := fx.main(t)
		f := fakeOf(fx.ag)
		f.on(func(r LLMRequest) bool { return r.Purpose == "compact" }, fail("no model serves this session"))
		fx.talk(t, s, 12, 3000)
		skew.Store(int64(7 * time.Hour))
		goOn(t, fx, s)
		d := stepsOf(t, fx.ag.db, s.Run, idleStepKind)
		if len(d) != 1 || d[0]["reason"] != idleSkipFailed || !strings.Contains(fmt.Sprint(d[0]["error"]), "no model serves this session") || len(stepsOf(t, fx.ag.db, s.Run, "compaction")) != 0 {
			t.Fatalf("a failed summary: %v", d)
		}
	})
}

// What waits for the person survives an idle compaction: a question the
// agent asked (the session still waits on it, GET /ws/needs lists it, and
// the model reads its own question beside the answer) and a request it
// filed (still on its card and in pending_requests by its number, and
// approved afterwards it runs and the agent is told).
func TestWsIdleCompactKeepsWhatWaits(t *testing.T) {
	fx := newWsFix(t)
	skew := idleClock(fx.ag.eng)
	s := fx.main(t)
	f := fakeOf(fx.ag)
	wsSummarizer(f)
	// the request is filed first, so that its filing is among the turns folded
	sent := 0
	fx.x.api["POST /api/apps/invoices/send"] = func(body []byte) (int, string) { sent++; return 200, `{"sent":true}` }
	f.on(forRun(s.Run, lastUser("send the invoices")), callTools(tc("k1", "tile_call", `{"tile":"apps/invoices","method":"POST","path":"/send","body":"{}","why":"Send the invoices"}`))).once()
	f.on(forRun(s.Run, lastTool("tile_call")), say("It waits for your go-ahead.")).once()
	fx.say(t, s, "send the invoices")
	fx.idle(t, s)
	fx.talk(t, s, 12, 3000)
	f.on(forRun(s.Run, lastUser("close the month")), callTools(tc("a1", "ask_user", `{"question":"Which month should I close: November or December?"}`))).once()
	fx.say(t, s, "close the month")
	waitStatus(t, fx.ag.db, s.Run, statusWaiting)

	skew.Store(int64(7 * time.Hour))
	fx.open(t, s)
	waitFor(t, "the compaction", func() bool { return len(stepsOf(t, fx.ag.db, s.Run, "compaction")) == 1 })
	waitFor(t, "its row taken", func() bool { return len(fx.ag.db.undelivered(s.Run)) == 0 })
	if folded := asText(f.callsFor(s.Run)[callIndexIn(f.callsFor(s.Run), "compact")].Msgs[1].Content); !strings.Contains(folded, "→ tile_call") {
		t.Fatalf("the request's filing was not among the turns folded: %q", clip(folded, 400))
	}
	run, _ := fx.ag.db.getRun(s.Run)
	if run.Status != statusWaiting || !strings.Contains(run.Result, "Which month should I close") {
		t.Fatalf("the question after it: %s %q", run.Status, run.Result)
	}
	var needs struct {
		Items []struct{ Kind, Text string } `json:"items"`
	}
	fx.json(t, fx.call(t, wsAlice, "GET", "/ws/needs", nil), 200, &needs)
	kinds := []string{}
	for _, it := range needs.Items {
		kinds = append(kinds, it.Kind)
	}
	if !strings.Contains(strings.Join(kinds, ","), "question") || !strings.Contains(strings.Join(kinds, ","), "approval") {
		t.Fatalf("what waits after it: %v", kinds)
	}
	var cards struct {
		Requests []struct {
			ID    int64  `json:"id"`
			State string `json:"state"`
		} `json:"requests"`
	}
	fx.json(t, fx.call(t, wsAlice, "GET", fmt.Sprintf("/ws/sessions/%d/cards", s.Run), nil), 200, &cards)
	if len(cards.Requests) != 1 || cards.Requests[0].State != "pending" {
		t.Fatalf("the request's card after it: %+v", cards.Requests)
	}

	// the answer: the model reads its question beside it, and finds the request by its number
	f.on(forRun(s.Run, lastUser("December")), callTools(tc("p1", "pending_requests", `{}`))).once()
	f.on(forRun(s.Run, lastTool("pending_requests")), say("December it is; the invoices still wait for you.")).once()
	fx.say(t, s, "December")
	fx.idle(t, s)
	answer := turnCall(t, f, s.Run, "December")
	asked := false
	for _, m := range answer.Msgs {
		for _, c := range m.ToolCalls {
			asked = asked || c.Function.Name == "ask_user" && strings.Contains(c.Function.Arguments, "Which month")
		}
	}
	if !asked {
		t.Fatal("the model no longer reads the question it asked")
	}
	if got := fx.toolResult(t, s, "pending_requests"); !strings.Contains(got, fmt.Sprintf("request %d", cards.Requests[0].ID)) || !strings.Contains(got, "POST /send on Invoices") {
		t.Fatalf("pending_requests after it: %q", got)
	}
	// approved: it runs, and the agent is told
	f.on(forRun(s.Run, lastUser("[workspace updates")), say("Sent.")).once()
	fx.x.decide(fx.x.pending(t).ID, "approved")
	fx.notify(t)
	fx.rest(t, s)
	if up := fx.updates(t, s); sent != 1 || len(up) != 1 || !strings.Contains(up[0], "approved by your person") {
		t.Fatalf("approved after it: sent %d, updates %q", sent, up)
	}
	assertTranscriptValid(t, fx.ag.db, s.Run)
}

// The person's own setting (PUT /ws/prefs {idleCompact}): a duration or
// off, checked; off, a long session resumed after seven hours goes on
// uncompacted.
func TestWsIdleCompactSetting(t *testing.T) {
	fx := newWsFix(t)
	skew := idleClock(fx.ag.eng)
	s := fx.main(t)
	f := fakeOf(fx.ag)
	wsSummarizer(f)
	for _, bad := range []string{"30s", "soon"} {
		if w := fx.call(t, wsAlice, "PUT", "/ws/prefs", map[string]any{"idleCompact": bad}); w.Code != 400 {
			t.Fatalf("idleCompact %q: %d", bad, w.Code)
		}
	}
	var p wsPrefsData
	fx.json(t, fx.call(t, wsAlice, "PUT", "/ws/prefs", map[string]any{"idleCompact": "2h"}), 200, &p)
	if p.IdleCompact != "2h" || fx.ag.eng.idleAfter() != 2*time.Hour {
		t.Fatalf("set to 2h: %+v, %v", p, fx.ag.eng.idleAfter())
	}
	fx.json(t, fx.call(t, wsAlice, "PUT", "/ws/prefs", map[string]any{"idleCompact": "off"}), 200, &p)
	if fx.ag.eng.idleAfter() != 0 {
		t.Fatalf("off: %v", fx.ag.eng.idleAfter())
	}
	fx.talk(t, s, 12, 3000)
	skew.Store(int64(7 * time.Hour))
	fx.open(t, s)
	f.on(forRun(s.Run, lastUser("after the break")), say("Welcome back.")).once()
	fx.say(t, s, "after the break")
	fx.idle(t, s)
	if n := purposeCalls(f, s.Run, "compact"); n != 0 || len(stepsOf(t, fx.ag.db, s.Run, idleStepKind)) != 0 {
		t.Fatalf("off: %d compaction call(s)", n)
	}
	fx.json(t, fx.call(t, wsAlice, "PUT", "/ws/prefs", map[string]any{"idleCompact": ""}), 200, &p)
	if fx.ag.eng.idleAfter() != wsIdleDefault {
		t.Fatalf("back to the default: %v", fx.ag.eng.idleAfter())
	}
}

// What it costs, measured with the fake model (D317's numbers): the model
// calls the next turn makes, and the prompt its first call sends, (a) for
// a long session resumed after seven hours, with and without the idle
// compaction; (b) for a small one; (c) for one with nothing new since its
// last compaction; (d) for a person with four old sessions who opens one.
func TestWsIdleCompactCosts(t *testing.T) {
	type spent struct{ calls, compacts, prompt, compactIn, compactOut int }
	resume := func(off bool) (got spent) {
		t.Run(fmt.Sprintf("large/off=%v", off), func(t *testing.T) {
			fx := newWsFix(t)
			skew := idleClock(fx.ag.eng)
			s := fx.main(t)
			f := fakeOf(fx.ag)
			wsSummarizer(f)
			if off {
				fx.json(t, fx.call(t, wsAlice, "PUT", "/ws/prefs", map[string]any{"idleCompact": "off"}), 200, nil)
			}
			fx.talk(t, s, 12, 3000)
			before := len(f.callsFor(s.Run))
			skew.Store(int64(7 * time.Hour))
			f.on(forRun(s.Run, lastUser("after the break")), say("Welcome back.")).once()
			fx.say(t, s, "after the break")
			fx.idle(t, s)
			calls := f.callsFor(s.Run)
			got = spent{calls: len(calls) - before, compacts: purposeCalls(f, s.Run, "compact"), prompt: promptTokensOf(turnCall(t, f, s.Run, "after the break"))}
			if i := callIndexIn(calls, "compact"); i >= 0 {
				got.compactIn = promptTokensOf(calls[i])
				got.compactOut = estimateTokens("SUMMARY: the questions so far were answered at length.")
			}
		})
		return got
	}
	on, off := resume(false), resume(true)
	t.Logf("(a) 12 turns of ~3000 tokens, resumed after 7 h: %d calls (%d compaction, ~%d tokens in, ~%d out), the turn's first prompt ~%d tokens; without it %d call, ~%d tokens",
		on.calls, on.compacts, on.compactIn, on.compactOut, on.prompt, off.calls, off.prompt)
	if on.calls != off.calls+1 || on.compacts != 1 || off.compacts != 0 || on.prompt*2 > off.prompt {
		t.Fatalf("(a) on %+v, off %+v", on, off)
	}

	t.Run("small", func(t *testing.T) {
		fx := newWsFix(t)
		skew := idleClock(fx.ag.eng)
		s := fx.main(t)
		f := fakeOf(fx.ag)
		wsSummarizer(f)
		fx.talk(t, s, 3, 500)
		before := len(f.callsFor(s.Run))
		skew.Store(int64(7 * time.Hour))
		f.on(forRun(s.Run, lastUser("after the break")), say("Welcome back.")).once()
		fx.say(t, s, "after the break")
		fx.idle(t, s)
		t.Logf("(b) 3 turns of ~500 tokens, resumed after 7 h: %d call(s), %d of them a compaction", len(f.callsFor(s.Run))-before, purposeCalls(f, s.Run, "compact"))
		if purposeCalls(f, s.Run, "compact") != 0 || len(f.callsFor(s.Run))-before != 1 {
			t.Fatal("(b)")
		}
	})
	t.Run("unchanged", func(t *testing.T) {
		fx := newWsFix(t)
		skew := idleClock(fx.ag.eng)
		s := fx.main(t)
		f := fakeOf(fx.ag)
		wsSummarizer(f)
		fx.talk(t, s, 12, 3000)
		fx.json(t, fx.call(t, wsAlice, "POST", fmt.Sprintf("/runs/%d/compact", s.Run), nil), 200, nil)
		before := len(f.callsFor(s.Run))
		skew.Store(int64(7 * time.Hour))
		fx.open(t, s)
		f.on(forRun(s.Run, lastUser("after the break")), say("Welcome back.")).once()
		fx.say(t, s, "after the break")
		fx.idle(t, s)
		t.Logf("(c) nothing added since its last compaction, opened and resumed after 7 h: %d call(s), %d of them a compaction", len(f.callsFor(s.Run))-before, purposeCalls(f, s.Run, "compact")-1)
		if purposeCalls(f, s.Run, "compact") != 1 || len(f.callsFor(s.Run))-before != 1 {
			t.Fatal("(c)")
		}
	})
	t.Run("many sessions, one opened", func(t *testing.T) {
		fx := newWsFix(t)
		skew := idleClock(fx.ag.eng)
		f := fakeOf(fx.ag)
		wsSummarizer(f)
		sessions := []*wsSession{fx.main(t)}
		for _, name := range []string{"Two", "Three", "Four"} {
			var out struct {
				Session struct{ ID int64 } `json:"session"`
			}
			fx.json(t, fx.call(t, wsAlice, "POST", "/ws/sessions", map[string]any{"name": name}), 200, &out)
			s, err := fx.ag.db.wsSession(out.Session.ID)
			if err != nil {
				t.Fatal(err)
			}
			sessions = append(sessions, s)
		}
		for _, s := range sessions {
			fx.talk(t, s, 12, 3000)
		}
		skew.Store(int64(7 * time.Hour))
		fx.open(t, sessions[2])
		waitFor(t, "the opened one's compaction", func() bool { return purposeCalls(f, sessions[2].Run, "compact") == 1 })
		for _, s := range sessions {
			fx.idle(t, s)
		}
		total := 0
		for i, s := range sessions {
			n := purposeCalls(f, s.Run, "compact")
			total += n
			if (i == 2) != (n == 1) || len(fx.ag.db.undelivered(s.Run)) != 0 {
				t.Fatalf("session %d: %d compaction call(s)", i, n)
			}
		}
		t.Logf("(d) four sessions of 12 turns idle 7 h, one opened: %d compaction call(s)", total)
	})
}

// slowState is an xbind whose next state read waits.
type slowState struct {
	*fakeXbin
	on             atomic.Bool
	entered, leave chan struct{}
}

func (x *slowState) State(ctx context.Context) (wsState, error) {
	if x.on.CompareAndSwap(true, false) {
		close(x.entered)
		<-x.leave
	}
	return x.fakeXbin.State(ctx)
}

// A run's actor sets its idle mark after it has left the engine's list, with
// a read of xbind's state in it: the engine's end waits for that as well.
// (It didn't: the read met the next test's xbind.)
func TestWsEngineEndWaitsForTheIdleMark(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	x := &slowState{fakeXbin: fx.x, entered: make(chan struct{}), leave: make(chan struct{})}
	fx.useX(t, x)
	fakeOf(fx.ag).on(forRun(s.Run, lastUser("hello")), func(r LLMRequest) (LLMReply, error) {
		x.on.Store(true) // the turn's own reads are done; what reads next is the mark's
		wsOffForget()
		return say("Hello.")(r)
	}).once()
	fx.say(t, s, "hello")
	<-x.entered
	waitQuiet(t, fx.ag)
	ended := make(chan struct{})
	go func() { fx.ag.eng.bg.Wait(); close(ended) }()
	select {
	case <-ended:
		t.Error("the engine's work is over while a run's idle mark is being set")
	case <-time.After(20 * time.Millisecond):
	}
	close(x.leave)
	<-ended
}
