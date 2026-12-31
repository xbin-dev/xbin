package main

// tile_turn_test.go — when a prompt's turn is over with sub-agents below it
// (D409, tile_turn.go): not while one works or an answer is owed, and
// always once all is at rest; Stop, a crash, the step cap, an error and a
// steer with sub-agents at work.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// send starts a prompt; where its events begin.
func (h *tileHarness) send(text string) int {
	h.t.Helper()
	from := len(h.events())
	if err := h.c.Send(context.Background(), text); err != nil {
		h.t.Fatal(err)
	}
	return from
}

// said waits until the conversation said s.
func (h *tileHarness) said(from int, s string) {
	h.t.Helper()
	h.waitEvent(from, 20*time.Second, "“"+s+"”", func(acp.Event, map[string]any) bool {
		return strings.Contains(h.topText(from, len(h.events())), s)
	})
}

// waitTool waits until call id has the status.
func (h *tileHarness) waitTool(from int, id, status string) {
	h.t.Helper()
	h.waitEvent(from, 20*time.Second, id+" "+status, func(e acp.Event, d map[string]any) bool {
		return (e.Type == acp.EvToolUpdate || e.Type == acp.EvToolCall) && d["id"] == id && d["status"] == status
	})
}

// tileOpen catches the sessions as they open.
func tileOpen(t *testing.T) func() *tileSession {
	var p atomic.Pointer[tileSession]
	tileOpened = func(ss *tileSession) { p.Store(ss) }
	t.Cleanup(func() { tileOpened = nil })
	return p.Load
}

// quiet fails when the session does anything on its own: it is at rest, and
// after a poke of every run it still is.
func (h *tileHarness) quiet(f *tileFakeModel, ss *tileSession) {
	h.t.Helper()
	calls := len(f.calls("turn"))
	runs, _ := ss.db.queryRuns(`ORDER BY id`)
	for _, r := range runs {
		ss.eng.Poke(r.ID)
	}
	deadline := time.Now().Add(15 * time.Second)
	for { // the pokes' passes are over
		ss.eng.mu.Lock()
		n := len(ss.eng.actors)
		ss.eng.mu.Unlock()
		if n == 0 {
			break
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("%d runs still work after the prompt", n)
		}
		time.Sleep(time.Millisecond)
	}
	s, err := ss.db.treeState(ss.root)
	if err != nil || s.live != 0 || !resting(s.status) && s.status != statusWaiting {
		h.t.Fatalf("not at rest: %+v %v", s, err)
	}
	if n := len(f.calls("turn")); n != calls {
		h.t.Fatalf("%d model calls with no prompt open", n-calls)
	}
}

// TestTileTurnKidsEndTogether: two background sub-agents end at the same
// moment, and the conversation gets both answers, once each, inside the
// prompt.
func TestTileTurnKidsEndTogether(t *testing.T) {
	tileTest(t)
	open := tileOpen(t)
	let := make(chan struct{})
	f := newTileFakeModel(t, nil)
	f.script = func(r *tileReq) tileReply {
		switch {
		case r.kid():
			return tileReply{Text: "answer of " + r.task(), Gate: let}
		case r.has("answer of one") && r.has("answer of two"):
			return tileReply{Text: "Both are in."}
		case r.has("[subagent results"):
			return tileReply{Text: "One is in."}
		case r.lastTool() == "":
			return tileReply{Calls: []tileFakeCall{spawn("a", "first", "one", true), spawn("b", "second", "two", true)}}
		}
		return tileReply{Text: "Waiting for them."}
	}
	h, err := startTile(t, tileTestEnv(t, f), t.TempDir(), tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	from := h.send("do both")
	h.said(from, "Waiting for them.")
	close(let)
	stop, end := h.turnEnd(from)
	if text := h.topText(from, end); stop != "end_turn" || !strings.HasSuffix(text, "Both are in.") {
		t.Fatalf("stop %q, said %q", stop, text)
	}
	for id, want := range map[string]string{"a": "answer of one", "b": "answer of two"} {
		if c := h.tool(from, end, id); c.statuses[len(c.statuses)-1] != "completed" || firstTextOf(c.merged) != want {
			t.Fatalf("card %s: %v %v", id, c.statuses, c.merged)
		}
	}
	last := f.calls("turn")
	if n := strings.Count(string(last[len(last)-1].raw), "answer of one"); n != 1 {
		t.Fatalf("an answer reached the model %d times", n)
	}
	h.quiet(f, open())
}

// TestTileTurnStopReachesKids: Stop with one sub-agent at work, one that has
// finished and wasn't read, and the conversation at rest: the prompt ends
// cancelled with all of them stopped, nothing starts the conversation
// again, and its next message says what was stopped and what wasn't read.
func TestTileTurnStopReachesKids(t *testing.T) {
	tileTest(t)
	open := tileOpen(t)
	never := make(chan struct{})
	defer close(never)
	hold := make(chan struct{})
	f := newTileFakeModel(t, nil)
	f.script = func(r *tileReq) tileReply {
		switch {
		case r.kid() && r.task() == "quick":
			return tileReply{Text: "quick answer"}
		case r.kid():
			return tileReply{Gate: never}
		case r.has("again, please"):
			return tileReply{Text: "Fine."}
		case r.lastTool() == "":
			return tileReply{Calls: []tileFakeCall{spawn("a", "slow one", "slow", true), spawn("b", "quick one", "quick", true)}}
		}
		return tileReply{Text: "Now I think.", Gate: hold}
	}
	h, err := startTile(t, tileTestEnv(t, f), t.TempDir(), tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	from := h.send("go")
	h.waitTool(from, "b", "completed")
	h.waitTool(from, "a", "in_progress")
	if err := h.c.Cancel(); err != nil {
		t.Fatal(err)
	}
	stop, end := h.turnEnd(from)
	if stop != "cancelled" {
		t.Fatalf("stop %q", stop)
	}
	if c := h.tool(from, end, "a"); c.statuses[len(c.statuses)-1] != "cancelled" || !strings.Contains(firstTextOf(c.merged), "the person stopped the turn") {
		t.Fatalf("the stopped one's card %v %v", c.statuses, c.merged)
	}
	h.quiet(f, open())
	if stop, _, _ := h.prompt("again, please"); stop != "end_turn" {
		t.Fatalf("after: %q", stop)
	}
	last := f.calls("turn")
	msg := msgText(last[len(last)-1].Msgs[len(last[len(last)-1].Msgs)-1])
	for _, want := range []string{"the person stopped your previous turn", "Your sub-agents were stopped too: #2 (slow one).", "their answers not read yet: #3 (quick one).", "--- #3 quick one (done) ---\nquick answer", "again, please"} {
		if !strings.Contains(msg, want) {
			t.Errorf("the next message lacks %q:\n%s", want, msg)
		}
	}
}

// TestTileTurnStopWhileStarting: the Stop comes while the step that starts a
// sub-agent runs, so it finds none to stop; the one made after it is
// stopped as well.
func TestTileTurnStopWhileStarting(t *testing.T) {
	tileTest(t)
	var h *tileHarness
	f := newTileFakeModel(t, nil)
	f.script = func(r *tileReq) tileReply {
		if r.kid() {
			return tileReply{Gate: make(chan struct{})}
		}
		return tileReply{Calls: []tileFakeCall{spawn("a", "late", "late", true)}}
	}
	var ss *tileSession
	var once sync.Once
	tileOpened = func(s *tileSession) {
		ss = s
		tap := s.eng.hub.tap
		s.eng.hub.tap = func(ev *Event) {
			tap(ev)
			if st, ok := ev.Data.(*Step); ok && ev.Type == evStep && st.Kind == "spawn" {
				// the child is made, its commit's hooks run: undo what the stop
				// would have seen by stopping before it — the same end state as a
				// stop whose look came first
				once.Do(func() {
					_ = h.c.Cancel()
					waitFor(t, "the stop", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.cancelled })
					_, _ = s.db.q.Exec(`DELETE FROM inbox WHERE kind='cancel' AND delivered_at=0`)
					_, _ = s.db.q.Exec(`UPDATE links SET delivered=0`)
				})
			}
		}
	}
	t.Cleanup(func() { tileOpened = nil })
	var err error
	h, err = startTile(t, tileTestEnv(t, f), t.TempDir(), tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	from := h.send("go")
	if stop, _ := h.turnEnd(from); stop != "cancelled" {
		t.Fatalf("stop %q", stop)
	}
	h.quiet(f, ss)
}

// TestTileTurnErrorAndCap: the conversation's own turn stops — on an error,
// at its step cap — while a sub-agent works. The sub-agent's work isn't
// lost: the prompt waits for it, takes no turn for its answer, and the
// person's next message brings it.
func TestTileTurnErrorAndCap(t *testing.T) {
	for _, c := range []struct {
		name, stop, word string
		reply            func() tileReply
	}{
		{"error", "end_turn", "The turn stopped.", func() tileReply {
			return tileReply{Status: 400, Body: `{"error":{"message":"the model says no"}}`}
		}},
		{"cap", "max_turn_requests", "", func() tileReply {
			return tileReply{Calls: []tileFakeCall{fcall("", "memory_get", map[string]any{"key": "x", "summary": "Look"})}}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			tileTest(t)
			open := tileOpen(t)
			let := make(chan struct{})
			f := newTileFakeModel(t, nil)
			f.script = func(r *tileReq) tileReply {
				switch {
				case r.kid():
					return tileReply{Text: "its answer", Gate: let}
				case r.has("go on, please"):
					return tileReply{Text: "I have it: " + pickWord(r.has("its answer"), "yes", "no")}
				case len(r.Msgs) == 2:
					return tileReply{Calls: []tileFakeCall{spawn("a", "helper", "help", true)}}
				}
				return c.reply()
			}
			h, err := startTile(t, tileTestEnv(t, f), t.TempDir(), tileStart{})
			if err != nil {
				t.Fatal(err)
			}
			ss := open()
			if err := ss.updateConfig(func(c *Config) { c.MaxTurnSteps = 4 }); err != nil {
				t.Fatal(err)
			}
			from := h.send("go")
			waitFor(t, "the conversation's rest", func() bool {
				s, _ := ss.db.treeState(ss.root)
				return resting(s.status) && s.live == 1
			})
			if h.c.Status() != acp.StatusRunning {
				t.Fatalf("the prompt ended over a sub-agent: %s", h.c.Status())
			}
			close(let)
			stop, end := h.turnEnd(from)
			if stop != c.stop || !strings.Contains(h.topText(from, end), c.word) {
				t.Fatalf("stop %q, said %q", stop, h.topText(from, end))
			}
			if card := h.tool(from, end, "a"); card.statuses[len(card.statuses)-1] != "completed" {
				t.Fatalf("card %v", card.statuses)
			}
			h.quiet(f, ss)
			_, from, end = h.prompt("go on, please")
			if got := h.topText(from, end); got != "I have it: yes" {
				t.Fatalf("the next message: %q", got)
			}
		})
	}
}

// TestTileTurnFinishKeepsKids: models end most turns with finish, "started
// it, I'll report" among them: a sub-agent in the background works on, and
// its answer starts the conversation again, inside the prompt.
func TestTileTurnFinishKeepsKids(t *testing.T) {
	tileTest(t)
	open := tileOpen(t)
	let := make(chan struct{})
	f := newTileFakeModel(t, nil)
	f.script = func(r *tileReq) tileReply {
		switch {
		case r.kid():
			return tileReply{Text: "ripe plums", Gate: let}
		case r.has("ripe plums"):
			return tileReply{Text: "It is in."}
		case r.results() == 0:
			return tileReply{Calls: []tileFakeCall{spawn("a", "helper", "help", true)}}
		}
		return tileReply{Calls: []tileFakeCall{fcall("f", "finish", map[string]any{"result": "Started it.", "summary": "End"})}}
	}
	h, err := startTile(t, tileTestEnv(t, f), t.TempDir(), tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	from := h.send("go")
	h.waitTool(from, "f", "completed")
	ss := open()
	waitFor(t, "the finish", func() bool { s, _ := ss.db.treeState(ss.root); return s.status == statusDone && s.live == 1 })
	close(let)
	stop, end := h.turnEnd(from)
	if c := h.tool(from, end, "a"); stop != "end_turn" || h.topText(from, end) != "It is in." || c.statuses[len(c.statuses)-1] != "completed" {
		t.Fatalf("stop %q said %q card %v", stop, h.topText(from, end), c.statuses)
	}
	h.quiet(f, ss)
}

// TestTileTurnSteerWithKids: a message while the conversation waits on a
// sub-agent reaches it at once: the wait goes to the background, said to
// the model, and the sub-agent works on; its answer comes in the same
// prompt.
func TestTileTurnSteerWithKids(t *testing.T) {
	tileTest(t)
	let := make(chan struct{})
	f := newTileFakeModel(t, nil)
	f.script = func(r *tileReq) tileReply {
		switch {
		case r.kid():
			return tileReply{Text: "the slow answer", Gate: let}
		case r.has("the slow answer"):
			return tileReply{Text: "And the answer is in."}
		case strings.HasSuffix(r.lastUser(), "make it blue"):
			return tileReply{Text: "Blue, noted."}
		}
		return tileReply{Calls: []tileFakeCall{spawn("a", "helper", "help", false)}}
	}
	h, err := startTile(t, tileTestEnv(t, f), t.TempDir(), tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	from := h.send("go")
	h.waitTool(from, "a", "in_progress")
	waitFor(t, "the sub-agent's call", func() bool { return len(f.calls("turn")) == 2 })
	if out, err := h.c.Steer(context.Background(), acp.Prompt{Text: "make it blue"}); err != nil || out != acp.SteerInjected {
		t.Fatalf("steer %q %v", out, err)
	}
	h.said(from, "Blue, noted.")
	if h.c.Status() != acp.StatusRunning {
		t.Fatal("the prompt ended over the sub-agent")
	}
	turns := f.calls("turn")
	if r := turns[len(turns)-1]; !r.has("moved to the background — the person sent a new message. #2 keeps working") {
		b, _ := json.Marshal(r.Msgs[2:])
		t.Fatalf("the model wasn't told: %s", b)
	}
	close(let)
	stop, end := h.turnEnd(from)
	if text := h.topText(from, end); stop != "end_turn" || !strings.HasSuffix(text, "And the answer is in.") {
		t.Fatalf("stop %q said %q", stop, text)
	}
	c := h.tool(from, end, "a")
	if fmt.Sprint(c.statuses) != "[pending in_progress completed]" || firstTextOf(c.merged) != "the slow answer" {
		t.Fatalf("card %v %v", c.statuses, c.merged)
	}
	for _, d := range h.ofType(from, end, acp.EvToolCall) {
		if strings.HasPrefix(fmt.Sprint(d["id"]), "xa-note") {
			t.Fatalf("a note's card for the move: %v", d)
		}
	}
}

// TestTileTurnQuestionDeclinedWithKids: the person declines the
// conversation's question while a sub-agent works: the prompt waits for the
// sub-agent, then ends; their next message answers.
func TestTileTurnQuestionDeclinedWithKids(t *testing.T) {
	tileTest(t)
	open := tileOpen(t)
	let := make(chan struct{})
	f := newTileFakeModel(t, nil)
	f.script = func(r *tileReq) tileReply {
		switch {
		case r.kid():
			return tileReply{Text: "its answer", Gate: let}
		case r.has("red, please"):
			return tileReply{Text: "Red. " + pickWord(r.has("its answer"), "And I have the answer.", "No answer.")}
		case r.lastTool() == "":
			return tileReply{Calls: []tileFakeCall{spawn("a", "helper", "help", true)}}
		}
		return tileReply{Calls: []tileFakeCall{fcall("q", "ask_user", map[string]any{"question": "Which?", "summary": "Ask"})}}
	}
	h, err := startTile(t, tileTestEnv(t, f), t.TempDir(), tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	from := h.send("go")
	ev, _ := h.waitEvent(from, 20*time.Second, "the question", func(e acp.Event, _ map[string]any) bool { return e.Type == acp.EvElicitRequest })
	var q acp.Elicitation
	_ = json.Unmarshal(ev.Data, &q)
	if err := h.c.RespondElicitation(q.EID, "decline", nil, "user:t"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the running status", func() bool { return h.c.Status() == acp.StatusRunning })
	close(let)
	if stop, _ := h.turnEnd(from); stop != "end_turn" {
		t.Fatalf("stop %q", stop)
	}
	h.quiet(f, open())
	_, from, end := h.prompt("red, please")
	if got := h.topText(from, end); got != "Red. And I have the answer." {
		t.Fatalf("said %q", got)
	}
}

// TestTileTurnCutSaysWhatWasAnswered: the conversation's model call is
// refused (a used-up allowance) with one sub-agent's answer read and another
// one failed: the end says so without the provider's JSON, which is in a
// card, and has the answer in a card of its own; a reopened session has the
// same; and "go on" finds everything in its prompt. Either sub-agent may be
// the first to end.
func TestTileTurnCutSaysWhatWasAnswered(t *testing.T) {
	t.Run("the answer first", func(t *testing.T) { testTileTurnCut(t, false) })
	t.Run("the failure first", func(t *testing.T) { testTileTurnCut(t, true) })
}

func testTileTurnCut(t *testing.T, failureFirst bool) {
	tileTest(t)
	open := tileOpen(t)
	const refusal = `{"error":{"code":"insufficient_quota","message":"the test allowance is used up","type":"insufficient_quota"}}`
	var on atomic.Bool
	read := make(chan struct{}) // the conversation has read of the one that ended first: the other one may end
	readOne := sync.OnceFunc(func() { close(read) })
	f := newTileFakeModel(t, nil)
	f.script = func(r *tileReq) tileReply {
		var second <-chan struct{}
		if failureFirst == (r.task() == "stores") {
			second = read
		}
		switch {
		case r.kid() && r.task() == "stores":
			return tileReply{Text: "1. **boundNotices** keeps the oldest.", Gate: second}
		case r.kid() && r.lastTool() == "":
			return tileReply{Calls: []tileFakeCall{fcall("k", "ls", map[string]any{})}}
		case r.kid():
			return tileReply{Status: 402, Body: refusal, Gate: second}
		case !on.Load() && r.has("boundNotices"):
			readOne()
			return tileReply{Status: 402, Body: refusal}
		case on.Load():
			return tileReply{Text: "One finding."}
		case r.has("[subagent results"): // the failure alone: both were started already
			readOne()
			return tileReply{Text: "One has failed."}
		case r.lastTool() == "":
			return tileReply{Calls: []tileFakeCall{spawn("a", "stores", "stores", true), spawn("b", "helpers", "helpers", true)}}
		}
		return tileReply{Text: "They work."}
	}
	dir := t.TempDir()
	env := tileTestEnv(t, f)
	h, err := startTile(t, env, dir, tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	stop, from, end := h.prompt("audit")
	text := h.topText(from, end)
	if stop != "end_turn" || !strings.Contains(text, "**The turn stopped.** The allowance of the account at the model's provider is used up. The provider says: the test allowance is used up.") ||
		strings.ContainsAny(text, "{}") {
		t.Fatalf("stop %q, said %q", stop, text)
	}
	cards := func(h *tileHarness, from, end int) map[string]string {
		out := map[string]string{}
		for _, e := range h.ofType(from, end, acp.EvToolCall) {
			if id := str(e["id"]); strings.HasPrefix(id, "xa-note-") {
				out[str(e["title"])] = firstTextOf(e)
			}
		}
		return out
	}
	check := func(what string, got map[string]string) {
		t.Helper()
		if !strings.Contains(got["Details"], `"code": "insufficient_quota"`) {
			t.Errorf("%s: the refusal's card: %v", what, got)
		}
		if a := got["Answered before it stopped: stores"]; !strings.Contains(a, "### stores\n\n1. **boundNotices** keeps the oldest.") || strings.Contains(a, "subagent_") {
			t.Errorf("%s: the answers' card: %v", what, got)
		}
	}
	check("at the end", cards(h, from, end))
	h.quiet(f, open())

	on.Store(true)
	if stop, from, end = h.prompt("go on"); stop != "end_turn" || h.topText(from, end) != "One finding." {
		t.Fatalf("go on: %q %q", stop, h.topText(from, end))
	}
	last := f.calls("turn")
	raw := string(last[len(last)-1].raw)
	for _, want := range []string{"boundNotices** keeps the oldest", "(failed) ---", "sets it on from there"} {
		if n := strings.Count(raw, want); n != 1 {
			t.Errorf("the next prompt has %q %d times", want, n)
		}
	}
	if len(cards(h, from, end)) != 0 {
		t.Errorf("a turn that answered says it again: %v", cards(h, from, end))
	}

	sid, _ := h.c.Session()
	h.close()
	h2, err := startTile(t, env, dir, tileStart{resume: sid})
	if err != nil {
		t.Fatal(err)
	}
	check("reopened", cards(h2, 0, len(h2.events())))
}
