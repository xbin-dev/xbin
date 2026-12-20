package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

// newTestAgent is an Agent with a live engine that already owns its (in-memory)
// database, driven by a scripted fake model. Tests act through the same entry
// points production uses — handlers, the inbox, Poke — and wait for state.
func newTestAgent(t *testing.T, db *DB) *Agent {
	t.Helper()
	return newTestAgentWith(t, db, nil)
}

// newTestAgentWith is newTestAgent with the scripted model's rules set
// before the engine takes over: a database seeded with runs that have work
// is recovered at the takeover, and a rule added after it came too late on
// a loaded machine (TestLegacyDatabaseMigratesAndCompletes).
func newTestAgentWith(t *testing.T, db *DB, script func(f *fakeLLM)) *Agent {
	t.Helper()
	return newTestAgentMade(t, db, script, nil)
}

// newTestAgentMade is newTestAgentWith with made applied to the agent
// before its engine takes over. A field of the agent is the test's to set
// only there: the goroutines the takeover starts read the agent (its
// clearing of the wake jobs, the owner loops), and a test that turned
// noGateway off afterwards raced them.
func newTestAgentMade(t *testing.T, db *DB, script func(f *fakeLLM), made func(ag *Agent)) *Agent {
	t.Helper()
	resetModelCaches()
	ag := &Agent{db: db, repl: newReplRegistry(), toolSem: make(chan struct{}, maxToolsGlobal),
		blobs: newMemBlobs(), blobCache: newBlobCache(8 << 20), noGateway: true}
	if made != nil {
		made(ag)
	}
	f := &fakeLLM{t: t, gates: map[string]chan struct{}{}}
	if script != nil {
		script(f)
	}
	e := newEngine(db, ag, f, "")
	prevAg, prevEng := projAgent.Load(), projEngine.Load()
	e.takeOver() // (it makes ag and e the project worker's agent and engine)
	t.Cleanup(func() {
		drainEngine(t, e)
		e.Shutdown(2 * time.Second)
		// put back what its takeover replaced — never nil: a timer of this test's that fires later reads these,
		// and with none it would read the package's agent, which the next test swaps (a race, and that test's run)
		if prevAg != nil && projAgent.CompareAndSwap(ag, prevAg) {
			projEngine.CompareAndSwap(e, prevEng)
		}
	})
	return ag
}

// resetModelCaches forgets the package's cached model resolution — the
// preferred model per use (prefCache, kept 60 s) and the providers' merged
// catalog — so a test resolves models against the providers it binds, not
// what an earlier test's providers answered. The connector rig prefers
// up/m1 for every use: for the next minute a later test's conversation had
// a summarizing model, so its judge ran (an LLM call that test never
// scripted) — TestCleanupRefusesUnpushed failed after
// TestHarnessOnConnectorWithoutEgress whenever the two ran within a minute,
// which one process in file order never did; tile-check's shards did.
func resetModelCaches() {
	prefMu.Lock()
	clear(prefCache)
	prefMu.Unlock()
	catalogMu.Lock()
	catalogCache = nil
	catalogMu.Unlock()
}

// engineDrain bounds how long a test's end waits for its engine's actors,
// project work and background goroutines to stop.
const engineDrain = 20 * time.Second

// drainEngine stops e and waits — within engineDrain, or the test FAILS,
// never silently — until its actors, its project work, its titler
// (Engine.bg) and its takeover's clearing of the wake jobs have ended: a
// turn left running past its test acts through the package's globals on
// the next test's run (run ids restart at 1 in each test's database; the
// flake "no plan waits", D250 re-review item 7), and a seam a test puts
// back is put back under no reader only after this.
func drainEngine(t *testing.T, e *Engine) {
	t.Helper()
	e.BeginShutdown()
	deadline := time.Now().Add(engineDrain)
	for {
		e.mu.Lock()
		n := len(e.actors)
		e.mu.Unlock()
		if n == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Errorf("%d actor(s) of this test's engine still run %v after its end: one would act on the next test's run", n, engineDrain)
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	done := make(chan struct{})
	go func() { e.projWG.Wait(); e.bg.Wait(); e.clearing.Wait(); close(done) }() // (each Add came before closing was set)
	select {
	case <-done:
	case <-time.After(time.Until(deadline)):
		t.Errorf("this test's engine's project work, titler or wake-job clearing still runs %v after its end", engineDrain)
	}
	if !e.hkills.wait(time.Until(deadline)) { // their DELETE would land on the next test's gateway
		t.Errorf("a kill of this test's engine's coding agent still runs %v after its end", engineDrain)
	}
}

// waitIdle is waitQuiet and the work a turn's end leaves running (the
// titler, the judge): once it returns, nothing the engine started reads its
// fields (its llm) until the test starts something again.
func waitIdle(t *testing.T, ag *Agent) {
	t.Helper()
	waitQuiet(t, ag)
	waitFor(t, "the engine's titling and judging to end", func() bool {
		ag.eng.titleMu.Lock()
		defer ag.eng.titleMu.Unlock()
		return len(ag.eng.titling) == 0 && len(ag.eng.judging) == 0
	})
}

func fakeOf(ag *Agent) *fakeLLM { return ag.eng.llm.(*fakeLLM) }

// --- the scripted model ------------------------------------------------------

type fakeRule struct {
	match  func(req LLMRequest) bool
	reply  func(req LLMRequest) (LLMReply, error)
	events []LLMEvent
	gate   string // block until released (or the call's context ends)
	times  int    // 0 = unlimited
	used   int
}

type fakeLLM struct {
	t     *testing.T
	mu    sync.Mutex
	rules []*fakeRule
	calls []LLMRequest
	gates map[string]chan struct{}
	// inflight counts calls currently inside Chat (for the gate tests).
	inflight int
}

// on adds a rule; the first matching, unexhausted rule answers a call. With
// no match the model says "ok".
func (f *fakeLLM) on(match func(LLMRequest) bool, reply func(LLMRequest) (LLMReply, error)) *fakeRule {
	r := &fakeRule{match: match, reply: reply}
	f.mu.Lock()
	f.rules = append(f.rules, r)
	f.mu.Unlock()
	return r
}

func (r *fakeRule) once() *fakeRule             { r.times = 1; return r }
func (r *fakeRule) block(gate string) *fakeRule { r.gate = gate; return r }
func (r *fakeRule) emit(evs ...LLMEvent) *fakeRule {
	r.events = append(r.events, evs...)
	return r
}

func (f *fakeLLM) gate(name string) chan struct{} {
	f.mu.Lock()
	defer f.mu.Unlock()
	g := f.gates[name]
	if g == nil {
		g = make(chan struct{})
		f.gates[name] = g
	}
	return g
}

func (f *fakeLLM) release(name string) { close(f.gate(name)) }

func (f *fakeLLM) Chat(ctx context.Context, req LLMRequest, onEvent func(LLMEvent)) (LLMReply, error) {
	if err := validateWire(req.Msgs); err != nil {
		f.t.Errorf("run #%d sent an invalid transcript: %v", req.Run, err)
	}
	if why := wsCallCheck(req); why != "" { // every workspace agent's call, in every test (live_shape_test.go)
		f.t.Errorf("run #%d: a workspace agent's call: %s", req.Run, why)
	}
	f.mu.Lock()
	f.calls = append(f.calls, req)
	var rule *fakeRule
	for _, r := range f.rules {
		if (r.times == 0 || r.used < r.times) && (r.match == nil || r.match(req)) {
			r.used++
			rule = r
			break
		}
	}
	f.inflight++
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.inflight--
		f.mu.Unlock()
	}()
	if rule == nil {
		return LLMReply{Msg: wireMsg{Role: "assistant", Content: "ok"}, Model: req.Model, Wire: "chat"}, nil
	}
	for _, ev := range rule.events {
		if onEvent != nil {
			onEvent(ev)
		}
	}
	if rule.gate != "" {
		select {
		case <-f.gate(rule.gate):
		case <-ctx.Done():
			return LLMReply{}, context.Cause(ctx)
		}
	}
	if rule.reply == nil {
		return LLMReply{Msg: wireMsg{Role: "assistant", Content: "ok"}, Model: req.Model, Wire: "chat"}, nil
	}
	rep, err := rule.reply(req)
	if rep.Model == "" {
		rep.Model = req.Model
	}
	return rep, err
}

func (f *fakeLLM) callsFor(run int64) []LLMRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []LLMRequest
	for _, c := range f.calls {
		if c.Run == run {
			out = append(out, c)
		}
	}
	return out
}

func (f *fakeLLM) inFlight() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.inflight
}

// --- matchers and replies ---------------------------------------------------------

// lastUser matches a turn whose last user message contains s.
func lastUser(s string) func(LLMRequest) bool {
	return func(r LLMRequest) bool {
		for i := len(r.Msgs) - 1; i >= 0; i-- {
			if r.Msgs[i].Role == "user" {
				return strings.Contains(stripReminder(asText(r.Msgs[i].Content)), s)
			}
		}
		return false
	}
}

// lastIs matches a turn whose last message has this role (and contains s).
func lastIs(role, s string) func(LLMRequest) bool {
	return func(r LLMRequest) bool {
		if len(r.Msgs) == 0 {
			return false
		}
		m := r.Msgs[len(r.Msgs)-1]
		return m.Role == role && strings.Contains(stripReminder(asText(m.Content)), s)
	}
}

// toolSaid: the request holds call id's result, saying s — wherever it is
// (what a step boundary delivered after it, a subagent's notice, comes
// later).
func toolSaid(id, s string) func(LLMRequest) bool {
	return func(r LLMRequest) bool {
		for _, m := range r.Msgs {
			if m.Role == "tool" && m.ToolCallID == id && strings.Contains(stripReminder(asText(m.Content)), s) {
				return true
			}
		}
		return false
	}
}

func forRun(id int64, m func(LLMRequest) bool) func(LLMRequest) bool {
	return func(r LLMRequest) bool { return r.Run == id && (m == nil || m(r)) }
}

func isSubagent(r LLMRequest) bool {
	return len(r.Msgs) > 0 && strings.Contains(asString(r.Msgs[0].Content), "You are a subagent")
}

func say(text string) func(LLMRequest) (LLMReply, error) {
	return func(LLMRequest) (LLMReply, error) {
		return LLMReply{Msg: wireMsg{Role: "assistant", Content: text}, Wire: "chat"}, nil
	}
}

func fail(msg string) func(LLMRequest) (LLMReply, error) {
	return func(LLMRequest) (LLMReply, error) { return LLMReply{}, fmt.Errorf("%s", msg) }
}

// tc builds a tool call; args is JSON.
func tc(id, name, args string) toolCall {
	c := toolCall{ID: id, Type: "function"}
	c.Function.Name = name
	c.Function.Arguments = args
	return c
}

func callTools(calls ...toolCall) func(LLMRequest) (LLMReply, error) {
	return func(LLMRequest) (LLMReply, error) {
		return LLMReply{Msg: wireMsg{Role: "assistant", ToolCalls: calls}, Wire: "chat"}, nil
	}
}

// --- driving and waiting ---------------------------------------------------------

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func statusOf(db *DB, id int64) string {
	r, err := db.getRun(id)
	if err != nil {
		return "gone"
	}
	return r.Status
}

// waitStatus waits until run id is want; one that never is says what it
// is at the give-up (the status read as the wait began once read as the
// run's last: "(is sleeping)" after a cancel, TestQueueFIFOAndSlots).
func waitStatus(t *testing.T, db *DB, id int64, want string) {
	t.Helper()
	waitForOr(t, fmt.Sprintf("run #%d to be %s", id, want), func() bool { return statusOf(db, id) == want },
		func() string { return "it is " + statusOf(db, id) })
}

// idleWithEngine waits until no actor is working on anything.
func waitQuiet(t *testing.T, ag *Agent) {
	t.Helper()
	waitFor(t, "the engine to go quiet", func() bool {
		ag.eng.mu.Lock()
		defer ag.eng.mu.Unlock()
		return len(ag.eng.actors) == 0
	})
}

// newRun starts a top-level run with a first message, like POST /runs.
func newRun(t *testing.T, ag *Agent, cfg Config, text string) int64 {
	t.Helper()
	if cfg.System == "" {
		cfg.System = "test agent"
	}
	cfg.Features = mergeFeatures(cfg.Features, map[string]bool{"streaming": false})
	r, err := ag.startRun(clip(text, 40), "", cfg, text, false, "")
	if err != nil {
		t.Fatal(err)
	}
	return r.ID
}

func mergeFeatures(a, b map[string]bool) map[string]bool {
	out := map[string]bool{}
	for k, v := range b {
		out[k] = v
	}
	for k, v := range a {
		out[k] = v
	}
	return out
}

// send queues a human message, like POST /runs/{id}/message.
func send(t *testing.T, ag *Agent, id int64, text string) int64 {
	t.Helper()
	iid, _, err := ag.queue(id, inboxUser, inboxBody{Text: text, Source: "human"}, "")
	if err != nil {
		t.Fatal(err)
	}
	return iid
}

func transcript(db *DB, id int64) string {
	msgs, _ := db.messages(id, true)
	var b strings.Builder
	for _, m := range msgs {
		switch m.Role {
		case "assistant":
			fmt.Fprintf(&b, "A:%s", m.Content)
			if m.ToolCalls != "" {
				var calls []toolCall
				_ = json.Unmarshal([]byte(m.ToolCalls), &calls)
				for _, c := range calls {
					fmt.Fprintf(&b, "[%s]", c.Function.Name)
				}
			}
		case "tool":
			fmt.Fprintf(&b, "T:%s", clip(m.Content, 40))
		case "user":
			fmt.Fprintf(&b, "U:%s", clip(m.Content, 40))
		default:
			continue
		}
		b.WriteString(" | ")
	}
	return b.String()
}

// noReminder takes the task reminder (asks.go) — and the live block before
// it (live_prompt.go) — off the last message, for tests that compare what
// a request carries.
func noReminder(msgs []wireMsg) []wireMsg {
	if len(msgs) == 0 {
		return msgs
	}
	out := append([]wireMsg(nil), msgs...)
	last := &out[len(out)-1]
	switch c := last.Content.(type) {
	case string:
		last.Content = stripReminder(c)
	case json.RawMessage:
		var parts []json.RawMessage
		if json.Unmarshal(c, &parts) == nil {
			kept := parts[:0:0]
			for _, p := range parts {
				var tp struct{ Text string }
				if json.Unmarshal(p, &tp) != nil || !strings.HasPrefix(tp.Text, reminderOpen) && !strings.HasPrefix(tp.Text, liveOpen) {
					kept = append(kept, p)
				}
			}
			b, _ := json.Marshal(kept)
			last.Content = json.RawMessage(b)
		}
	}
	return out
}

// fullText is every message's content, unclipped.
func fullText(db *DB, id int64) string {
	msgs, _ := db.messages(id, false)
	var b strings.Builder
	for _, m := range msgs {
		b.WriteString(m.Content)
		b.WriteString("\n")
	}
	return b.String()
}
