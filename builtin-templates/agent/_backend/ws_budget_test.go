package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// covers D246 — a workspace agent's context budget: min(setting, what the
// model's window allows) with the vectors xbind's TestEffectiveBudget
// holds (delegation/budget.go) — the default on a 1M-window model keeps up
// to the window less 64 000, a 256k model what its window allows, a small
// window and an unknown one today's rule — and xbind's setting reaches the
// compaction trigger through the state read (an xbind before it: today's
// rule alone).
func TestWsContextBudget(t *testing.T) {
	for _, c := range []struct{ setting, window, want int }{
		{1_000_000, 1_048_576, 984_576},
		{1_000_000, 262_144, 198_144},
		{1_000_000, 131_072, 78_643},
		{1_000_000, 32_768, 26_214},
		{1_000_000, 0, 32_000},
		{200_000, 1_048_576, 200_000},
		{40_000, 0, 32_000},
		{10_000_000, 2_000_000, 1_936_000},
	} {
		if got := wsEffectiveBudget(c.setting, c.window); got != c.want {
			t.Errorf("wsEffectiveBudget(%d, %d) = %d, want %d", c.setting, c.window, got, c.want)
		}
	}
	prov := newWindowProvider(t, wsFakeModel, 131_072) // bound before the engine runs, put back once it stopped
	t.Cleanup(func() { wsBudgetSet.Store(0) })
	fx := newWsFixMade(t, withLists) // the view reads the provider's list (nothing else here calls out)
	s := fx.main(t)
	wsBudgetSet.Store(0)
	e := &Engine{ag: &Agent{noGateway: true}}
	if got, why := e.tokenBudget(context.Background(), Config{}); got != budgetFloor || why != assumedFrom("", budgetFloor, 0) {
		t.Fatalf("no setting from xbind (an older one): %d %q", got, why)
	}
	fx.x.mu.Lock()
	fx.x.state.ContextBudget = 150_000
	fx.x.mu.Unlock()
	wsOffForget()
	_ = wsOffCached() // what a model call checks first: the state read, which carries the setting
	if wsBudgetSetting() != 150_000 {
		t.Fatalf("the setting xbind says: %d", wsBudgetSetting())
	}
	if got, why := (&Engine{ag: &Agent{}}).tokenBudget(context.Background(), Config{Model: s.Model}); got != 78_643 || !strings.Contains(why, "131072-token window less 64000") {
		t.Errorf("the compaction trigger under the setting: %d %q", got, why)
	}
	var conn struct {
		Budget struct {
			Tokens, Window, Setting, InUse, OverheadTokens int
			WindowFrom, From                               string
			Known                                          *bool
		} `json:"budget"`
	}
	fx.json(t, fx.call(t, wsAlice, "GET", fmt.Sprintf("/ws/sessions/%d/connection", s.Run), nil), 200, &conn)
	if b := conn.Budget; b.Setting != 150_000 || b.Tokens != 78_643 || b.Window != 131_072 || b.Known != nil || b.WindowFrom != windowListed ||
		b.InUse <= 0 || !strings.Contains(b.From, "131072-token window less 64000") {
		t.Errorf("the scope panel's line: %+v", conn.Budget)
	}
	// a window not learned yet (its provider's list fails, and nothing was learned before): no budget — and the
	// panel says so, never "its provider doesn't say"
	dropCatalog()
	prov.mode.Store(windowFails)
	conn.Budget.Known = nil
	fx.json(t, fx.call(t, wsAlice, "GET", fmt.Sprintf("/ws/sessions/%d/connection", s.Run), nil), 200, &conn)
	if conn.Budget.Tokens != 0 || conn.Budget.Known == nil || *conn.Budget.Known || conn.Budget.WindowFrom != windowUnknown {
		t.Errorf("the scope panel's line while the window isn't known: %+v", conn.Budget)
	}
	if got, why := (&Engine{ag: &Agent{}}).tokenBudget(context.Background(), Config{Model: s.Model}); got != 0 || !strings.Contains(why, "isn't known yet") || strings.Contains(why, "doesn't say") {
		t.Errorf("the compaction trigger while the window isn't known: %d %q", got, why)
	}
}

// covers D329 (round three) — a model's window not learned yet is never
// taken for one its provider doesn't say. A real run's first conversation
// compacted at a 32 000-token budget on a 1 M-token model ("under
// deepseek-v4.1-flash's window, which its provider doesn't say") while later
// steps knew the window: a catalog read cut off by its asker (a page that
// went away while it asked) was kept a minute as a provider failure, and the
// budget took the missing window for an unsaid one. Now such a read isn't
// kept, a list that fails is asked again at once, a window once learned
// stays learned, and a window still not known means no compaction for size
// — in a workspace agent and in an ordinary instance alike.
func TestBudgetWindowNotLearnedYet(t *testing.T) {
	const model = "deepseek/deepseek-v4.1-flash"
	prov := newWindowProvider(t, model, 1_048_576)
	e := &Engine{ag: &Agent{}}
	cfg := Config{Model: model}
	share := fmt.Sprintf("60%% of deepseek-v4.1-flash's 1048576-token window")

	// the page's read, cut off as its tab closed — then a turn's step
	dropCatalog()
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	_ = fullCatalog(gone)
	if got, why := e.tokenBudget(context.Background(), cfg); got != 629_145 || why != share {
		t.Fatalf("after a read cut off by its asker: %d %q — want the window's budget", got, why)
	}

	// a list that fails before anything was learned: no budget, said so; then it answers and the window is learned
	dropCatalog()
	prov.mode.Store(windowFails)
	if got, why := e.tokenBudget(context.Background(), cfg); got != 0 || why != windowNotKnown(model) {
		t.Fatalf("while the list fails and nothing was learned: %d %q — want none yet", got, why)
	}
	asked := prov.asked.Load()
	if got, _ := e.tokenBudget(context.Background(), cfg); got != 0 || prov.asked.Load() < asked+1 {
		t.Fatalf("the next step asks the list again (asked %d → %d)", asked, prov.asked.Load())
	}
	prov.mode.Store(windowOK)
	if got, why := e.tokenBudget(context.Background(), cfg); got != 629_145 || why != share {
		t.Fatalf("once the list answers: %d %q", got, why)
	}

	// learned once, it stays learned when a later list fails or names the model alone (the connector's, while its
	// upstream's own list fails)
	for _, mode := range []int32{windowFails, windowBare} {
		prov.mode.Store(mode)
		expireCatalog()
		if got, why := e.tokenBudget(context.Background(), cfg); got != 629_145 || why != share {
			t.Fatalf("mode %d after the window was learned: %d %q", mode, got, why)
		}
	}

	// a provider that answers and doesn't say: today's rule for a small prompt, as before (D332: an assumed budget)
	dropCatalog()
	prov.mode.Store(windowBare)
	if got, why := e.tokenBudget(context.Background(), cfg); got != budgetFloor || why != assumedFrom(model, budgetFloor, 0) {
		t.Fatalf("a provider that doesn't say the window: %d %q", got, why)
	}
	// …and one with no list for us at all (its own answer, a 404): the same
	dropCatalog()
	prov.mode.Store(windowNoList)
	if got, why := e.tokenBudget(context.Background(), cfg); got != budgetFloor || why != assumedFrom(model, budgetFloor, 0) {
		t.Fatalf("a provider with no model list: %d %q", got, why)
	}

	// a workspace agent: the setting under the window, and no budget while the window isn't known
	setWsMode(t, true)
	wsBudgetSet.Store(1_000_000)
	t.Cleanup(func() { wsBudgetSet.Store(0) })
	dropCatalog()
	prov.mode.Store(windowFails)
	if got, why := e.tokenBudget(context.Background(), cfg); got != 0 || !strings.Contains(why, "isn't known yet") || strings.Contains(why, "doesn't say") {
		t.Fatalf("a workspace agent while the window isn't known: %d %q", got, why)
	}
	prov.mode.Store(windowOK)
	if got, why := e.tokenBudget(context.Background(), cfg); got != 984_576 || !strings.Contains(why, "1048576-token window less 64000") {
		t.Fatalf("a workspace agent once the window is known: %d %q", got, why)
	}
}

// covers D329 (round three) — no budget means no compaction for size: a
// conversation far past 32 000 tokens on a model whose window isn't known
// yet keeps every message and tool result, and nothing is journaled.
func TestNoCompactionWhileTheWindowIsNotKnown(t *testing.T) {
	const model = "deepseek/deepseek-v4.1-flash"
	prov := newWindowProvider(t, model, 1_048_576)
	prov.mode.Store(windowFails)
	db := newTestDB(t)
	ag := newTestAgentMade(t, db, nil, withLists) // the budget asks the providers (and nothing else here calls out)
	run := askRun(t, ag, "look through the logs")
	for k := 1; k <= 8; k++ {
		c := tc(fmt.Sprintf("c%d", k), "bash", fmt.Sprintf(`{"command":"cat log%d"}`, k))
		addAssistantCalls(t, db, run.ID, c)
		addToolResult(t, db, run.ID, c, strings.Repeat(fmt.Sprintf("line %d of the log\n", k), 400))
	}
	db.setPromptTokens(run.ID, 50_000)
	run, _ = db.getRun(run.ID)
	ag.eng.maybeCompact(context.Background(), &turnState{run: run, cfg: Config{System: "test agent", Model: model}, root: run.ID}, false)
	var steps, masked int
	_ = db.q.QueryRow(`SELECT count(*) FROM steps WHERE run_id=? AND kind='compaction'`, run.ID).Scan(&steps)
	_ = db.q.QueryRow(`SELECT count(*) FROM messages WHERE run_id=? AND (masked=1 OR compacted=1)`, run.ID).Scan(&masked)
	if steps != 0 || masked != 0 {
		t.Fatalf("a window not known yet compacted: %d step(s), %d message(s) masked or folded", steps, masked)
	}
}

const (
	windowOK     int32 = iota // the list names the model with its window
	windowBare                // …by name alone
	windowFails               // 503
	windowNoList              // 404: no list here
)

type windowProvider struct {
	mode  atomic.Int32
	asked atomic.Int32
}

// withLists makes a test's agent read its providers' model lists, as the
// budget does in production (Agent.readsLists: set before its takeover).
func withLists(ag *Agent) { ag.readsLists = true }

// newWindowProvider is the agent's one provider (XBIN_IFACE_LLM), listing
// model with window as mode says. Its seams (llmClient) are bound before a
// test's engine starts and put back after it stopped: called before the
// fixture, its cleanup runs after the fixture's.
func newWindowProvider(t *testing.T, model string, window int) *windowProvider {
	t.Helper()
	p := &windowProvider{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		p.asked.Add(1)
		switch p.mode.Load() {
		case windowFails:
			http.Error(w, "upstream busy", http.StatusServiceUnavailable)
		case windowNoList:
			http.NotFound(w, r)
		case windowBare:
			_, _ = io.WriteString(w, fmt.Sprintf(`{"data":[{"id":%q}]}`, model))
		default:
			_, _ = io.WriteString(w, fmt.Sprintf(`{"data":[{"id":%q,"context_length":%d}]}`, model, window))
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv("XBIN_IFACE_LLM", `[{"provider":"xbin:llm","url":"`+srv.URL+`","service":"openai"}]`)
	old := llmClient
	llmClient = func() *http.Client { return http.DefaultClient }
	dropCatalog()
	t.Cleanup(func() { llmClient = old; dropCatalog() })
	return p
}

// expireCatalog makes the cached catalog old enough to be read again.
func expireCatalog() {
	catalogMu.Lock()
	if catalogCache != nil {
		catalogCache.at = time.Now().Add(-time.Hour)
	}
	catalogMu.Unlock()
}
