package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// cardRun makes a top-level run in a status, owned as the stamp says, with
// its activity at ms (the card orders by it).
func cardRun(t *testing.T, ag *Agent, title, status string, st runStamp, ms int64, result, pending string) int64 {
	t.Helper()
	id, err := ag.db.createRunStamped(title, "{}", 0, status, st)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ag.db.q.Exec(`UPDATE runs SET activity_ms=?, result=?, pending=?, turn_started=? WHERE id=?`, ms, result, pending, ms/1000, id); err != nil {
		t.Fatal(err)
	}
	ag.acl.flush(id)
	return id
}

// sayAnswer: the agent's answer in a run's transcript
func sayAnswer(t *testing.T, ag *Agent, run int64, text string) {
	t.Helper()
	if _, err := ag.db.addMessage(&Message{RunID: run, Role: "assistant", Content: text}); err != nil {
		t.Fatal(err)
	}
}

func cardOf(t *testing.T, mux *http.ServeMux, c caller, etag string) (cardView, string, int) {
	t.Helper()
	req := httptest.NewRequest("GET", "/card", nil)
	req.Header.Set("X-XBin-From", c.from)
	req.Header.Set("X-XBin-Role", "admin")
	req.Header.Set("X-XBin-User", c.user)
	req.Header.Set("X-XBin-User-Level", c.level)
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	r := httptest.NewRecorder()
	mux.ServeHTTP(r, req)
	var v cardView
	if r.Code == 200 {
		if err := json.Unmarshal(r.Body.Bytes(), &v); err != nil {
			t.Fatalf("GET /card: %v: %s", err, r.Body.String())
		}
	}
	return v, r.Header().Get("ETag"), r.Code
}

// D350: GET /card is the caller's own glance — what waits for them (as
// GET /needs says it), their conversations at work now, their newest
// answer — and nobody else's; an unchanged card is a 304.
func TestCardIsTheCallersOwn(t *testing.T) {
	ag, mux := accessFixture(t)
	alice := runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}
	bob := runStamp{Owner: "bob", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}
	bobTeam := runStamp{Owner: "bob", Visibility: visTeam, TeamRole: roleParticipant, Origin: "chat"}
	asks := cardRun(t, ag, "Release notes", statusWaiting, alice, 5_000_000, "Which branch should I tag?", `{"kind":"question","since":4900000}`)
	works := cardRun(t, ag, "Fix the flaky test", statusRunning, alice, 4_000_000, "", "")
	done := cardRun(t, ag, "Summarise the incident", statusIdle, alice, 3_000_000, "", "")
	sayAnswer(t, ag, done, "**Root cause**: a full disk on db-2.\n\nThree steps follow.")
	_ = cardRun(t, ag, "Older answer", statusIdle, alice, 1_000_000, "", "")
	// at rest with no answer of its own (a run's result is a park's words, not an answer): never the last answer
	_ = cardRun(t, ag, "Nothing said yet", statusIdle, alice, 3_500_000, "a parked question's words", "")
	_ = cardRun(t, ag, "Bob's private work", statusRunning, bob, 6_000_000, "", "")
	_ = cardRun(t, ag, "Bob's team work", statusRunning, bobTeam, 6_500_000, "", "")
	// a conversation idle at its root while a subagent works below it is at work, not an answer
	parent := cardRun(t, ag, "Research", statusIdle, alice, 2_000_000, "partial", "")
	if _, err := ag.db.createRunStamped("sub", "{}", parent, statusRunning, alice); err != nil {
		t.Fatal(err)
	}

	v, tag, code := cardOf(t, mux, asAlice, "")
	if code != 200 || tag == "" {
		t.Fatalf("GET /card as alice: %d, ETag %q", code, tag)
	}
	if v.Needs != 1 || len(v.NeedsTop) != 1 || v.NeedsTop[0].Run != asks || v.NeedsTop[0].Reason != "question" ||
		v.NeedsTop[0].Text != "Which branch should I tag?" || v.NeedsTop[0].At != 4_900_000 || v.NeedsTop[0].Open != "c="+itoa(asks) {
		t.Errorf("needs: %d %+v", v.Needs, v.NeedsTop)
	}
	if v.Running != 2 || len(v.RunningTop) != 2 || v.RunningTop[0].Run != works || v.RunningTop[1].Run != parent || v.RunningTop[0].At != 4_000_000 {
		t.Errorf("running (alice's own two, newest first; neither of bob's): %d %+v", v.Running, v.RunningTop)
	}
	if v.Last == nil || v.Last.Run != done || v.Last.Text != "Root cause: a full disk on db-2. Three steps follow." || v.Last.At != 3_000_000 {
		t.Errorf("last: %+v", v.Last)
	}
	if v.Halted {
		t.Error("halted on a running agent")
	}
	if _, _, code := cardOf(t, mux, asAlice, tag); code != 304 {
		t.Errorf("GET /card again with its ETag: %d, want 304", code)
	}

	// bob: his own work only (his team conversation too: it is his), nothing waits for him
	vb, tagB, _ := cardOf(t, mux, asBob, "")
	if vb.Needs != 0 || vb.Running != 2 || vb.Last != nil || tagB == tag {
		t.Errorf("bob's card: %+v (ETag %q vs alice's %q)", vb, tagB, tag)
	}
	// carol sees bob's team conversation in her list's shared scope — never on her card
	if vc, _, _ := cardOf(t, mux, asCarol, ""); vc.Running != 0 || vc.Needs != 0 {
		t.Errorf("carol's card: %+v", vc)
	}

	// it answers: the card changes (a new ETag), and says so
	sayAnswer(t, ag, asks, "Tagged v2.")
	if err := ag.db.setStatus(asks, statusIdle, 0, "Which branch should I tag?", ""); err != nil {
		t.Fatal(err)
	}
	v2, tag2, code := cardOf(t, mux, asAlice, tag)
	if code != 200 || tag2 == tag || v2.Needs != 0 || v2.Last == nil || v2.Last.Run != asks || v2.Last.Text != "Tagged v2." {
		t.Errorf("after the answer: %d %+v", code, v2)
	}
	if len(v2.Answers) != 2 || v2.Answers[0].Run != asks || v2.Answers[1].Run != done {
		t.Errorf("the last answers, newest first, each that has one: %+v", v2.Answers)
	}
}

// D428: an approval whose words say all of what would run may be given from
// the card (and from Needs you) — by who may answer it; one that doesn't is
// opened.
func TestCardApprove(t *testing.T) {
	ag, mux := accessFixture(t)
	st := runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}
	park := func(name, args, grant string) string {
		raw, _ := json.Marshal(pendingState{Kind: "approval", Park: "p-" + name, Since: 5, Grant: grant, ToolCalls: []toolCall{callOf(name, args)}})
		return string(raw)
	}
	short := cardRun(t, ag, "Deploy", statusWaiting, st, 5_000_000, "", park("bash", `{"command":"make deploy"}`, ""))
	_ = cardRun(t, ag, "Write", statusWaiting, st, 4_000_000, "", park("write", `{"path":"a","content":"b\nc"}`, ""))
	_ = cardRun(t, ag, "Read", statusWaiting, st, 3_000_000, "", park("xbin_call", `{"method":"GET","path":"/x"}`, "chats"))
	v, _, _ := cardOf(t, mux, asAlice, "")
	if len(v.NeedsTop) != 3 || v.NeedsTop[1].Approve != nil || v.NeedsTop[2].Approve != nil {
		t.Fatalf("needs: %+v", v.NeedsTop)
	}
	if a := v.NeedsTop[0].Approve; a == nil || *a != (needApprove{Run: short, Park: "p-bash", Title: "Run a command", Says: "$ make deploy"}) {
		t.Fatalf("approve: %+v", a)
	}
	var needs struct {
		Items []struct {
			Approve *needApprove `json:"approve"`
		} `json:"items"`
	}
	if w := callAs(t, mux, asAlice, "GET", "/needs", nil); json.Unmarshal(w.Body.Bytes(), &needs) != nil || len(needs.Items) != 3 || needs.Items[0].Approve == nil || needs.Items[1].Approve != nil {
		t.Fatalf("GET /needs: %s", w.Body)
	}
}

// sends records the card signal's calls.
type sends struct {
	mu   sync.Mutex
	keys [][]string
}

func (s *sends) send(_ context.Context, keys ...string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keys = append(s.keys, keys)
	return nil
}

func (s *sends) n() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.keys)
}

// cardClock is a card signal's clock that the test drives: a call the
// signal schedules waits, its wait recorded, until the test runs it.
type cardClock struct {
	mu    sync.Mutex
	at    time.Time
	calls []*cardCall
}

type cardCall struct {
	wait    time.Duration
	f       func()
	stopped bool
}

func (c *cardClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *cardClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(d)
}

func (c *cardClock) after(d time.Duration, f func()) func() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	k := &cardCall{wait: d, f: f}
	c.calls = append(c.calls, k)
	return func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		was := k.f != nil && !k.stopped
		k.stopped = true
		return was
	}
}

// due is the scheduled calls neither run nor stopped.
func (c *cardClock) due() []*cardCall {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []*cardCall
	for _, k := range c.calls {
		if k.f != nil && !k.stopped {
			out = append(out, k)
		}
	}
	return out
}

// runOne: exactly one call is scheduled, wait after the last; the clock
// moves on by it and the call goes.
func (c *cardClock) runOne(t *testing.T, wait time.Duration, what string) {
	t.Helper()
	due := c.due()
	if len(due) != 1 || due[0].wait != wait {
		var waits []time.Duration
		for _, k := range due {
			waits = append(waits, k.wait)
		}
		t.Fatalf("%s: scheduled %v, want one call in %v", what, waits, wait)
	}
	c.mu.Lock()
	k := due[0]
	f := k.f
	k.f = nil
	c.at = c.at.Add(k.wait)
	c.mu.Unlock()
	f()
}

// D349/D350: the card's changed signal is sent when what the card shows
// changed — a conversation's state, title, what waits in it, one made or
// gone, a person's own state of one — never for a message or a step; at
// most once per gap, and after every change: one due goes at once, and the
// changes that come after it went are merged into the next call, a gap
// after it. The test drives the signal's clock: a call goes when the test
// runs it. (It slept through real gaps and counted on a call due at once
// going after the two changes that followed: on a starved machine the
// call went between them, the other two made a third — "three changes in
// one gap: 3 calls, want 2" — which is the signal keeping its promise.)
func TestCardSignalOnlyOnARealChange(t *testing.T) {
	var got sends
	clk := &cardClock{at: time.Unix(1_800_000_000, 0)}
	s := newCardSignal(got.send)
	s.after, s.now = clk.after, clk.now
	t.Cleanup(s.stop)
	gap := s.gap
	root := func(status, title string, waiting bool) *Event {
		return &Event{Type: evRun, Run: 7, Root: 7, Data: map[string]any{"status": status, "title": title, "waiting": waiting, "kids": nil, "unfinished": nil}}
	}
	calls := func(n int, what string) {
		t.Helper()
		if got.n() != n {
			t.Fatalf("%s: %d calls, want %d", what, got.n(), n)
		}
	}
	s.event(root(statusRunning, "t", false))
	clk.runOne(t, 0, "a new conversation")
	calls(1, "a new conversation")
	if k := got.keys[0]; len(k) != 1 || k[0] != "card" {
		t.Fatalf("keys %v", k)
	}
	// the same summary again, a message, a step, a run below the root: nothing
	clk.advance(3 * gap)
	s.event(root(statusRunning, "t", false))
	s.event(&Event{Type: evMessage, Run: 7, Root: 7, Data: map[string]any{"text": "hello"}})
	s.event(&Event{Type: evStep, Run: 7, Root: 7})
	s.event(&Event{Type: evRun, Run: 8, Root: 7, Data: map[string]any{"status": statusRunning}})
	if due := clk.due(); len(due) != 0 {
		t.Fatalf("no change scheduled %d call(s)", len(due))
	}
	calls(1, "no change")
	// three changes before the call due at once goes: that one call
	s.event(root(statusWaiting, "t", true))
	s.event(root(statusWaiting, "t2", true))
	s.event(&Event{Type: evUState, Run: 7, Root: 7})
	clk.runOne(t, 0, "three changes at once")
	calls(2, "three changes at once")
	// the call goes between the first change and the next two: those two
	// are the next call's, a gap after it — never lost, never sooner
	clk.advance(3 * gap)
	s.event(root(statusIdle, "t2", false))
	clk.runOne(t, 0, "a change")
	clk.advance(gap / 4)
	s.event(root(statusIdle, "t3", false))
	s.event(&Event{Type: evUState, Run: 7, Root: 7})
	clk.runOne(t, gap-gap/4, "two changes just after a call")
	calls(4, "a change, a call, two changes")
	// deleted, revoked: a change each
	clk.advance(3 * gap)
	s.event(&Event{Type: evRun, Run: 7, Root: 7, Data: map[string]any{"id": int64(7), "deleted": true}})
	clk.runOne(t, 0, "a deleted conversation")
	s.event(&Event{Type: evRevoked, Run: 9, Root: 9})
	clk.runOne(t, gap, "a revoked one")
	calls(6, "deleted, revoked")
	// stopped: the call it scheduled doesn't go, and nothing more is
	s.event(root(statusRunning, "again", false))
	s.stop()
	s.event(root(statusIdle, "again", false))
	if due := clk.due(); len(due) != 0 {
		t.Fatalf("after the stop: %d call(s) due", len(due))
	}
	calls(6, "stopped")

	// off: nothing (a workspace agent, tests)
	var none *cardSignal
	none.event(root(statusIdle, "x", false))
}

// The wiring: the engine's hub hands its events to the card's signal — a
// conversation's summary on the stream (emitRun), a person's own state of
// one (POST /runs/{id}/read) — and an unchanged summary sends nothing.
func TestCardSignalFollowsTheEngine(t *testing.T) {
	ag, mux := accessFixture(t)
	var got sends
	ag.card = newCardSignal(got.send)
	ag.card.gap = 10 * time.Millisecond
	ag.eng.hub.card = ag.card.event
	t.Cleanup(ag.card.stop)
	settle := func(n int, what string) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for got.n() < n && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		time.Sleep(5 * ag.card.gap)
		if got.n() != n {
			t.Fatalf("%s: %d calls, want %d", what, got.n(), n)
		}
	}
	id := cardRun(t, ag, "Plan the week", statusIdle, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, 1_000, "ok", "")
	ag.eng.publishRun(id)
	settle(1, "a conversation's first summary")
	ag.eng.publishRun(id)
	settle(1, "the same summary again")
	if _, err := ag.db.q.Exec(`UPDATE runs SET title='Plan the month' WHERE id=?`, id); err != nil {
		t.Fatal(err)
	}
	ag.eng.publishRun(id)
	settle(2, "a new title")
	if w := callAs(t, mux, asAlice, "POST", "/runs/"+itoa(id)+"/read", nil); w.Code != 200 {
		t.Fatalf("read: %d %s", w.Code, w.Body.String())
	}
	settle(3, "alice read it")
}
