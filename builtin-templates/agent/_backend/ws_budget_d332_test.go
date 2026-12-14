package main

// covers D332 — what a conversation's budget is, said on the step, when the
// model's window is listed, set by an admin, not listed, or not learned yet.
// The owner's run (v0.3.95): a workspace agent on a 1 048 576-token model,
// through an LLM connector whose upstream answered its model list with 429s
// (a per-minute token limit), summarised its conversation on every other
// message — the connector listed the model by name alone, the agent took
// that for "its provider doesn't say" and a 32 000-token budget, under its
// own ~31 000-token prompt.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// What the LLM connector answers for its models (GET /v1/models), as its
// upstream's own list stands.
const (
	connGood      int32 = iota // the upstream's list read: the window, from the upstream
	connStale                  // its refreshes fail (429): the last good list, and the failure (D332)
	connNotRead                // never read (xbind started while the upstream answers 429): names, described false
	connBare                   // read, and it says no window
	connAdmin                  // an admin set the window
	connListed32k              // read: a 32 768-token window
)

type fakeConnector struct {
	mode  atomic.Int32
	asked atomic.Int32
}

// newFakeConnector is the agent's one provider, the LLM connector, offering
// the upstream main's model flash and the role model alias (the session's
// model) for it.
func newFakeConnector(t *testing.T, alias string) *fakeConnector {
	t.Helper()
	c := &fakeConnector{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		c.asked.Add(1)
		model := map[string]any{"id": "main/flash", "object": "model"}
		var top map[string]any
		switch c.mode.Load() {
		case connGood:
			model["context_length"], model["contextWindow"], model["contextWindowFrom"] = 1_048_576, 1_048_576, "upstream"
		case connStale:
			model["context_length"], model["contextWindow"], model["contextWindowFrom"] = 1_048_576, 1_048_576, "upstream"
			top = map[string]any{"upstream_errors": map[string]string{"main": "429 Too Many Requests: rate limit"}}
		case connNotRead:
			model["described"] = false
			top = map[string]any{"upstream_errors": map[string]string{"main": "429 Too Many Requests: rate limit"}, "upstreams_not_read": []string{"main"}}
		case connAdmin:
			model["contextWindow"], model["contextWindowFrom"] = 200_000, "admin"
		case connListed32k:
			model["contextWindow"], model["contextWindowFrom"] = 32_768, "upstream"
		}
		aliasEntry := map[string]any{"id": alias, "object": "model", "owned_by": "alias", "alias_of": "main/flash"}
		for _, k := range []string{"contextWindow", "contextWindowFrom", "described"} {
			if v, ok := model[k]; ok {
				aliasEntry[k] = v
			}
		}
		out := map[string]any{"object": "list", "data": []any{model, aliasEntry}}
		for k, v := range top {
			out[k] = v
		}
		b, _ := json.Marshal(out)
		_, _ = w.Write(b)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("XBIN_IFACE_LLM", `[{"provider":"xbin:llm","url":"`+srv.URL+`","service":"openai"}]`)
	old := llmClient
	llmClient = func() *http.Client { return http.DefaultClient }
	dropCatalog()
	t.Cleanup(func() { llmClient = old; dropCatalog() })
	return c
}

// countedReply answers like a provider: the prompt's size as it counts it —
// every message and the tools' definitions, which the agent's own estimate
// leaves out — then calls.
func countedReply(next func(LLMRequest) (LLMReply, error)) func(LLMRequest) (LLMReply, error) {
	return func(r LLMRequest) (LLMReply, error) {
		rep, err := next(r)
		msgs, _ := json.Marshal(r.Msgs)
		tools, _ := json.Marshal(r.Tools)
		rep.Usage.PromptTokens = estimateTokens(string(msgs)) + estimateTokens(string(tools))
		return rep, err
	}
}

// turnsWithTools has n turns in s, from turn first on: each looks at the
// workspace (a tool call), then answers with about tokens tokens.
func (fx *wsFix) turnsWithTools(t *testing.T, s *wsSession, first, n, tokens int) {
	t.Helper()
	f := fakeOf(fx.ag)
	for i := first; i < first+n; i++ {
		q := fmt.Sprintf("question %d", i)
		f.on(forRun(s.Run, lastUser(q)), countedReply(callTools(tc(fmt.Sprintf("m%d", i), "workspace_map", `{}`)))).once()
		f.on(forRun(s.Run, lastTool("workspace_map")), countedReply(say(fmt.Sprintf("Answer %d: %s", i, idleAnswer(tokens))))).once()
		fx.say(t, s, q)
		fx.idle(t, s)
	}
}

// wsBudget is the workspace's context budget as xbind's state says it.
func (fx *wsFix) wsBudget(t *testing.T, n int) {
	t.Helper()
	fx.x.mu.Lock()
	fx.x.state.ContextBudget = n
	fx.x.mu.Unlock()
	wsOffForget()
	t.Cleanup(func() { wsBudgetSet.Store(0) })
}

// restart is the template's backend started again: a fresh process knows
// nothing of the providers' lists until it reads them (the conversations,
// the providers' last reported prompt sizes, are in its database).
func restart() {
	dropCatalog()
	wsBudgetSet.Store(0)
	wsOffForget()
}

// The owner's run, deterministically: the window listed, then the
// connector's upstream answering 429 for the rest of the test — the
// connector keeping its last good list, and later started again itself,
// never having read it (described false) — the agent's backend started
// again twice; twelve turns with tool calls; never a compaction for size.
// Before D332 the agent read "described: false" as a model listed without a
// window: 32 000 tokens, under its own prompt — a summary every other turn.
func TestWsBudgetHisRun(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	conn := newFakeConnector(t, s.Model)
	fx.ag.noGateway = false // the budget reads the connector's list (nothing else here calls out)
	t.Cleanup(func() { fx.ag.noGateway = true })
	fx.wsBudget(t, 1_000_000) // the default setting, as xbind says it
	f := fakeOf(fx.ag)
	wsSummarizer(f)

	fx.turnsWithTools(t, s, 1, 3, 1500) // the list read
	conn.mode.Store(connStale)          // its upstream answers 429 from here on: the connector keeps its last good list
	fx.turnsWithTools(t, s, 4, 3, 1500)
	restart()
	fx.turnsWithTools(t, s, 7, 3, 1500)
	conn.mode.Store(connNotRead) // xbind started again: the connector never read the list, its backends start fresh
	restart()
	fx.turnsWithTools(t, s, 10, 3, 1500)

	run, _ := fx.ag.db.getRun(s.Run)
	steps := stepsOf(t, fx.ag.db, s.Run, "compaction")
	if len(steps) != 0 || purposeCalls(f, s.Run, "compact") != 0 {
		t.Fatalf("twelve turns on a 1 048 576-token model (the last prompt %d tokens): %d compaction step(s), %d summarizer call(s) — first: %v",
			run.LastPromptTokens, len(steps), purposeCalls(f, s.Run, "compact"), steps[0])
	}
	t.Logf("twelve turns, the last prompt %d tokens as the provider counted it: no compaction", run.LastPromptTokens)
	if run.LastPromptTokens < 32_000 {
		t.Fatalf("the prompt the provider counted (%d tokens) never passed the old fallback: the test shows nothing", run.LastPromptTokens)
	}
	// …and the page says why: the window isn't known yet, nothing is folded for size meanwhile
	var conn2 struct {
		Budget map[string]any `json:"budget"`
	}
	fx.json(t, fx.call(t, wsAlice, "GET", fmt.Sprintf("/ws/sessions/%d/connection", s.Run), nil), 200, &conn2)
	if b := conn2.Budget; b["windowFrom"] != windowUnknown || b["known"] != false || b["tokens"] != 0.0 || b["inUse"].(float64) < 32_000 {
		t.Fatalf("the connection's budget while the window isn't known: %v", b)
	}
	// once the connector reads the list again, the window is back (and the 984 576 the workspace's setting allows)
	conn.mode.Store(connGood)
	expireCatalog()
	conn2.Budget = nil
	fx.json(t, fx.call(t, wsAlice, "GET", fmt.Sprintf("/ws/sessions/%d/connection", s.Run), nil), 200, &conn2)
	if b := conn2.Budget; b["windowFrom"] != windowListed || b["window"] != 1_048_576.0 || b["tokens"] != 984_576.0 {
		t.Fatalf("the connection's budget once the list is read: %v", b)
	}
}

// A provider that answers and lists no window: a workspace agent's budget is
// assumed — 32 000, raised to its own prompt and 24 000 of conversation — so
// twelve short turns bring no compaction at all, and a long conversation
// only the ones its size calls for, never one a turn. An ordinary instance
// with a small prompt keeps 32 000.
func TestWsBudgetAssumed(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	conn := newFakeConnector(t, s.Model)
	conn.mode.Store(connBare)
	fx.ag.noGateway = false
	t.Cleanup(func() { fx.ag.noGateway = true })
	fx.wsBudget(t, 1_000_000)
	f := fakeOf(fx.ag)
	wsSummarizer(f)

	fx.turnsWithTools(t, s, 1, 12, 300)
	run, _ := fx.ag.db.getRun(s.Run)
	if steps := stepsOf(t, fx.ag.db, s.Run, "compaction"); len(steps) != 0 {
		t.Fatalf("twelve short turns (the last prompt %d tokens) on an assumed budget: %d compaction(s) — first %v", run.LastPromptTokens, len(steps), steps[0])
	}
	var c struct {
		Budget map[string]any `json:"budget"`
	}
	fx.json(t, fx.call(t, wsAlice, "GET", fmt.Sprintf("/ws/sessions/%d/connection", s.Run), nil), 200, &c)
	over := int(c.Budget["overheadTokens"].(float64))
	if c.Budget["windowFrom"] != windowAssumed || c.Budget["assumed"] != true || int(c.Budget["tokens"].(float64)) != max(budgetFloor, over+assumedRoom) ||
		over < 8_000 || !strings.Contains(c.Budget["from"].(string), "doesn't list its window") {
		t.Fatalf("the connection's budget on a provider that lists no window: %v", c.Budget)
	}

	// a long one: twelve more turns of ~3 000 tokens — the compactions its size calls for, each keeping room
	fx.turnsWithTools(t, s, 13, 12, 3000)
	steps := stepsOf(t, fx.ag.db, s.Run, "compaction")
	t.Logf("the assumed budget %v (fixed prompt %d): twelve short turns, none; twelve of ~3 000 tokens, %d compaction(s)", c.Budget["tokens"], over, len(steps))
	if len(steps) == 0 || len(steps) > 4 {
		t.Fatalf("twelve turns of ~3 000 tokens on an assumed budget: %d compaction(s), want a few, never one a turn", len(steps))
	}
	for _, st := range steps {
		if st["reason"] != compactBudget || st["windowFrom"] != windowAssumed || st["tight"] != nil || st["overheadTokens"].(float64) < 8_000 ||
			st["budget"].(float64) <= float64(budgetFloor) || !strings.Contains(st["budgetFrom"].(string), "an assumed") {
			t.Fatalf("a compaction step on an assumed budget: %v", st)
		}
	}

	// an ordinary instance: a small prompt keeps today's 32 000
	setWsMode(t, false)
	e := &Engine{ag: &Agent{}}
	if b := e.budget(context.Background(), Config{Model: s.Model}, 2_000); b.Budget != budgetFloor || !b.Assumed || b.Window.From != windowAssumed {
		t.Fatalf("an ordinary instance's assumed budget: %+v", b)
	}
	if b := e.budget(context.Background(), Config{Model: s.Model, TokenBudget: 20_000}, 31_000); b.Budget != 20_000 || b.Assumed || !strings.Contains(b.From, "configured token budget (20000)") {
		t.Fatalf("a configured budget is never raised: %+v", b)
	}
}

// A window that is known is a fact: never raised. Where it leaves no room
// beyond the agent's own prompt the compaction still runs — and says so
// (tight), so the page can say why every turn is summarised. An admin's
// window is the budget's, said as an admin's.
func TestWsBudgetKnownWindow(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	conn := newFakeConnector(t, s.Model)
	conn.mode.Store(connListed32k)
	fx.ag.noGateway = false
	t.Cleanup(func() { fx.ag.noGateway = true })
	fx.wsBudget(t, 1_000_000)
	f := fakeOf(fx.ag)
	wsSummarizer(f)

	fx.turnsWithTools(t, s, 1, 4, 3000)
	steps := stepsOf(t, fx.ag.db, s.Run, "compaction")
	if len(steps) == 0 {
		t.Fatal("a 32 768-token window under the agent's own prompt: no compaction")
	}
	st := steps[len(steps)-1]
	if st["tight"] != true || st["windowFrom"] != windowListed || st["window"] != 32_768.0 || st["budget"].(float64) > 32_768 || st["reason"] != compactBudget {
		t.Fatalf("the step on a window that leaves no room: %v", st)
	}

	conn.mode.Store(connAdmin)
	dropCatalog()
	b := fx.ag.eng.budget(context.Background(), Config{Model: s.Model}, 31_000)
	if b.Window != (windowFact{Tokens: 200_000, From: windowAdmin}) || b.Budget != wsEffectiveBudget(wsBudgetSetting(), 200_000) || !strings.Contains(b.From, "as an admin set it") || b.Assumed {
		t.Fatalf("an admin's window: %+v", b)
	}
	ms, err := wsHTTP{}.Models(context.Background()) // what GET /ws/state lists (the fixture's xbind stands in for it there)
	found := false
	for _, m := range ms.Models {
		if m.Name == "main/flash" {
			found = m.Window == 200_000 && m.WindowFrom == windowAdmin
		}
	}
	if err != nil || !found {
		t.Fatalf("the state's models don't say the admin's window: %v %+v", err, ms.Models)
	}
}

// The step says why: a person's /compact is "asked".
func TestCompactionSaysWhy(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	run := askRun(t, ag, "look through the logs")
	for k := 1; k <= 8; k++ {
		c := tc(fmt.Sprintf("c%d", k), "bash", fmt.Sprintf(`{"command":"cat log%d"}`, k))
		addAssistantCalls(t, db, run.ID, c)
		addToolResult(t, db, run.ID, c, strings.Repeat(fmt.Sprintf("line %d of the log\n", k), 400))
	}
	fakeOf(ag).on(func(r LLMRequest) bool { return r.Purpose == "compact" }, say("SUMMARY"))
	run, _ = db.getRun(run.ID)
	ag.eng.maybeCompact(context.Background(), &turnState{run: run, cfg: Config{System: "test agent"}, root: run.ID}, true)
	steps := stepsOf(t, db, run.ID, "compaction")
	if len(steps) != 1 || steps[0]["reason"] != compactAsked || steps[0]["tight"] != nil || steps[0]["windowFrom"] != windowAssumed {
		t.Fatalf("a person's compaction: %v", steps)
	}
}
