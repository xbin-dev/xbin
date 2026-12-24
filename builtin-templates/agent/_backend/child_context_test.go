package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// A sub-agent's, a fork's and a workflow agent's context has
// a limit of its own (child_context.go).

const bigModel = "deepseek/deepseek-v4.1-flash"

// aChild is a run under another, at rest, on bigModel.
func aChild(t *testing.T, ag *Agent, cfg Config, task string) *Run {
	t.Helper()
	parent := askRun(t, ag, "the person's request")
	if cfg.System == "" {
		cfg.System = "test sub-agent"
	}
	cfg.Model = bigModel
	raw, _ := json.Marshal(cfg)
	id, err := ag.db.createRun("child", string(raw), parent.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = ag.db.q.Exec(`UPDATE runs SET status='idle' WHERE id=?`, id)
	m := &Message{RunID: id, Role: "user", Content: task}
	if _, err := ag.db.addMessage(m); err != nil {
		t.Fatal(err)
	}
	if err := ag.db.recordAsk(m, "parent", "#1"); err != nil {
		t.Fatal(err)
	}
	run, _ := ag.db.getRun(id)
	return run
}

// childStep adds one step of a run: its call, with the reasoning it came
// with, and what it returned.
func childStep(t *testing.T, db *DB, run int64, c toolCall, thought, result string) {
	t.Helper()
	calls, _ := json.Marshal([]toolCall{c})
	_, id := splitModelRef(bigModel)
	meta, _ := json.Marshal(msgMeta{Reasoning: thought, ReplayField: "reasoning_content", Model: id, Via: "p|" + id, Wire: "chat"})
	if _, err := db.addMessage(&Message{RunID: run, Role: "assistant", ToolCalls: string(calls), Meta: meta}); err != nil {
		t.Fatal(err)
	}
	addToolResult(t, db, run, c, result)
}

// compactAt runs what a step does before its call, the last prompt counted
// at n tokens, and returns the compaction's step (nil: none ran).
func compactAt(t *testing.T, ag *Agent, run *Run, n int) map[string]any {
	t.Helper()
	steps := func() (n int, detail map[string]any) {
		var raw string
		_ = ag.db.q.QueryRow(`SELECT count(*) FROM steps WHERE run_id=? AND kind='compaction'`, run.ID).Scan(&n)
		if ag.db.q.QueryRow(`SELECT detail FROM steps WHERE run_id=? AND kind='compaction' ORDER BY id DESC LIMIT 1`, run.ID).Scan(&raw) == nil {
			_ = json.Unmarshal([]byte(raw), &detail)
		}
		return n, detail
	}
	before, _ := steps()
	ag.db.setPromptTokens(run.ID, n)
	r, _ := ag.db.getRun(run.ID)
	cfg, err := ag.db.runConfig(run.ID)
	if err != nil {
		t.Fatal(err)
	}
	ag.eng.maybeCompact(context.Background(), &turnState{run: r, cfg: cfg, root: rootOf(r)}, false)
	if after, d := steps(); after > before {
		return d
	}
	return nil
}

func maskedCalls(t *testing.T, db *DB, run int64) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	msgs, _ := db.messages(run, false)
	for _, m := range msgs {
		if m.Masked {
			out[m.ToolCallID] = true
		}
	}
	return out
}

func TestChildLimit(t *testing.T) {
	limit := func(ag *Agent, run *Run, cfg Config) budgetFacts {
		live, _ := ag.db.messages(run.ID, true)
		_, _, b := ag.eng.contextNow(context.Background(), run, cfg, live, nil, nil)
		return b
	}
	prov := newWindowProvider(t, bigModel, 1_048_576)
	ag := newTestAgentMade(t, newTestDB(t), nil, withLists)
	run := aChild(t, ag, Config{}, "look")
	main, _ := ag.db.getRun(run.ParentID)
	cfg := Config{System: "x", Model: bigModel}

	if b := limit(ag, main, cfg); b.Budget != 629_145 || b.Child {
		t.Errorf("the conversation itself: %+v — its budget is its model's", b)
	}
	if b := limit(ag, run, cfg); b.Budget != childContext || !b.Child || !strings.Contains(b.From, "a sub-agent's own 100000, under its model's 629145") {
		t.Errorf("a sub-agent: %+v", b)
	}
	own := cfg
	own.TokenBudget = 300_000
	if b := limit(ag, run, own); b.Budget != 300_000 || !strings.Contains(b.From, "configured") {
		t.Errorf("a manager's own tokenBudget: %+v", b)
	}
	own.TokenBudget = legacyTokenBudget // reads as unset
	if b := limit(ag, run, own); b.Budget != childContext {
		t.Errorf("the old default stored as tokenBudget: %+v", b)
	}
	for _, other := range []Run{{ID: run.ID, ParentID: 1, Engine: engineHarness}, {ID: run.ID, ParentID: 1, Engine: engineWorkflow}, {ID: run.ID, ParentID: 1, Origin: analysisOrigin}} {
		if b := limit(ag, &other, cfg); b.Child {
			t.Errorf("a %q %q run: %+v", other.Engine, other.Origin, b)
		}
	}
	// a window not known yet: the limit holds without it
	dropCatalog()
	prov.mode.Store(windowFails)
	if b := limit(ag, run, cfg); b.Budget != childContext {
		t.Errorf("a window not known yet: %+v", b)
	}
	prov.mode.Store(windowOK)
	dropCatalog()
	// a fixed prompt (many MCP tools) that would leave no room: room is made
	r, _ := ag.db.getRun(run.ID)
	r.LastPromptTokens = 90_000
	if b := limit(ag, r, cfg); b.Budget < 90_000+childRoom-100 {
		t.Errorf("a fixed part of 90000: %+v", b)
	}
	// a workspace agent's child: under the workspace's setting too
	setWsMode(t, true)
	t.Cleanup(func() { wsBudgetSet.Store(0) })
	for set, want := range map[int64]int{1_000_000: childContext, 60_000: 60_000} {
		wsBudgetSet.Store(set)
		if b := limit(ag, run, cfg); b.Budget != want || !b.Child {
			t.Errorf("a workspace's setting of %d: %+v", set, b)
		}
	}
}

func TestChildLimitUnderASmallWindow(t *testing.T) {
	newWindowProvider(t, bigModel, 128_000)
	ag := newTestAgentMade(t, newTestDB(t), nil, withLists)
	run := aChild(t, ag, Config{}, "look")
	live, _ := ag.db.messages(run.ID, true)
	if _, _, b := ag.eng.contextNow(context.Background(), run, Config{System: "x", Model: bigModel}, live, nil, nil); b.Budget != 76_800 || !b.Child {
		t.Fatalf("a 128000-token window: %+v", b)
	}
}

// One large step, not a little at each call: the oldest results go until
// about half the limit is left. An error, a file the newest steps still
// speak of and the newest steps stay whole; the task is not touched; a
// stub says how to read the rest.
func TestChildStubsOldResults(t *testing.T) {
	newWindowProvider(t, bigModel, 1_048_576)
	ag := newTestAgentMade(t, newTestDB(t), nil, withLists)
	db := ag.db
	task := "TASK " + strings.Repeat("audit it all. ", 300)
	run := aChild(t, ag, Config{}, task)
	body := func(k int, n int) string { return strings.Repeat(fmt.Sprintf("result %d, a line of it\n", k), n) }
	childStep(t, db, run.ID, tc("used", "read", `{"path":"/w/lib/used.js"}`), "", body(100, 500))
	childStep(t, db, run.ID, tc("done", "read", `{"path":"/w/lib/done.js"}`), "", body(101, 500))
	childStep(t, db, run.ID, tc("err", "bash", `{"command":"node t.mjs"}`), "", body(102, 200)+"[exit 1 · 0s · job 1]")
	for k := 1; k <= 14; k++ {
		thought := ""
		if k == 12 {
			thought = "so in used.js the bound is wrong"
		}
		childStep(t, db, run.ID, tc(fmt.Sprintf("c%d", k), "bash", `{"command":"cat log"}`), thought, body(k, 1000))
	}
	if d := compactAt(t, ag, run, 60_000); d != nil {
		t.Fatalf("under the limit: %v", d)
	}
	d := compactAt(t, ag, run, 96_000) // the last step's 6000 come on top
	if d == nil || d["messages"] != nil || d["budget"].(float64) != childContext {
		t.Fatalf("the compaction: %v", d)
	}
	masked := maskedCalls(t, db, run.ID)
	for id, want := range map[string]bool{"used": false, "done": true, "err": false, "c1": true, "c5": true, "c10": false, "c14": false} {
		if masked[id] != want {
			t.Errorf("%s hidden: %v, want %v (hidden: %v)", id, masked[id], want, masked)
		}
	}
	r, _ := db.getRun(run.ID)
	cfg, _ := db.runConfig(run.ID)
	live, _ := db.messages(run.ID, true)
	total, _, _ := ag.eng.contextNow(context.Background(), r, cfg, live, nil, nil)
	if total > 60_000 {
		t.Errorf("cut to %d tokens, not to about half the limit", total)
	}
	msgs, err := ag.assembleContext(context.Background(), r, cfg)
	if err != nil {
		t.Fatal(err)
	}
	assertWireValid(t, msgs)
	all := ""
	for _, m := range msgs {
		all += asText(m.Content) + "\n"
	}
	for _, want := range []string{task, `message_get {"seq": `, body(14, 1000)} {
		if !strings.Contains(all, want) {
			t.Errorf("the next request lacks %.60q", want)
		}
	}
	// room again: the next steps compact nothing
	for k := 15; k <= 18; k++ {
		childStep(t, db, run.ID, tc(fmt.Sprintf("c%d", k), "bash", `{"command":"cat log"}`), "", body(k, 1000))
		if d := compactAt(t, ag, run, 55_000+(k-14)*6000); d != nil {
			t.Fatalf("again after %d step(s): %v", k-14, d)
		}
	}
}

// The newest results are too much by themselves: all but the newest two
// steps' go too, before anything is summarised.
func TestChildStubsWhenTheNewestAreTooMuch(t *testing.T) {
	newWindowProvider(t, bigModel, 1_048_576)
	ag := newTestAgentMade(t, newTestDB(t), nil, withLists)
	run := aChild(t, ag, Config{}, "read the docs")
	for k := 1; k <= 6; k++ {
		childStep(t, ag.db, run.ID, tc(fmt.Sprintf("c%d", k), "mcp:x:docs", `{}`), "", strings.Repeat("a page of docs\n", 4800)) // 18000 tokens
	}
	d := compactAt(t, ag, run, 95_000)
	if d == nil || d["messages"] != nil {
		t.Fatalf("the compaction: %v", d)
	}
	if masked := maskedCalls(t, ag.db, run.ID); !masked["c1"] || !masked["c3"] || masked["c5"] || masked["c6"] {
		t.Fatalf("hidden: %v", masked)
	}
}

// Stubs are not enough where the reasoning is what is long: the oldest
// turns are summarised, and the summarizer reads the reasoning that goes —
// what a sub-agent has found is nowhere else. No message that stays loses
// the reasoning it came with.
func TestChildSummaryReadsTheReasoning(t *testing.T) {
	newWindowProvider(t, bigModel, 1_048_576)
	ag := newTestAgentMade(t, newTestDB(t), nil, withLists)
	f := fakeOf(ag)
	f.on(func(r LLMRequest) bool { return r.Purpose == "compact" }, say("SUMMARY"))
	run := aChild(t, ag, Config{}, "audit")
	long := strings.Repeat("and then I looked at the next line of it. ", 1200) // 12600 tokens
	for k := 1; k <= 7; k++ {
		childStep(t, ag.db, run.ID, tc(fmt.Sprintf("c%d", k), "bash", `{}`), fmt.Sprintf("FOUND-%d a bug. %s CONCLUDED-%d", k, long, k), "ok")
	}
	d := compactAt(t, ag, run, 90_000)
	if d == nil || d["messages"] == nil {
		t.Fatalf("the compaction: %v", d)
	}
	var read string
	for _, c := range f.callsFor(run.ID) {
		read = asText(c.Msgs[1].Content)
	}
	if !strings.Contains(read, "FOUND-1 a bug.") || !strings.Contains(read, "CONCLUDED-1") || len(read) > foldMaxChars+10_000 {
		t.Fatalf("the summarizer read %d characters: %.300s", len(read), read)
	}
	r, _ := ag.db.getRun(run.ID)
	cfg, _ := ag.db.runConfig(run.ID)
	msgs, _ := ag.assembleContext(context.Background(), r, cfg)
	for _, m := range msgs {
		if m.Role == "assistant" && (m.Replay == nil || !strings.Contains(m.Replay.Reasoning, "CONCLUDED-")) {
			t.Errorf("a message that stays lost its reasoning: %+v", m)
		}
	}
	// another model writes the summary: it isn't shown what this one thought
	if th := foldThoughts([]*Message{{ID: 1, Role: "assistant", Meta: json.RawMessage(`{"reasoning":"x","model":"m"}`)}}, "p/other", 0); th != nil {
		t.Errorf("reasoning for another model: %v", th)
	}
}

// A fork of a large conversation: never compacted for its limit before its
// first request, which repeats its parent's; then it may add forkRoom to
// what it began with; compacted once, it has a sub-agent's limit.
func TestForkLimit(t *testing.T) {
	newWindowProvider(t, bigModel, 1_048_576)
	ag := newTestAgentMade(t, newTestDB(t), nil, withLists)
	db := ag.db
	run := aChild(t, ag, Config{}, "the conversation's request")
	for k := 1; k <= 20; k++ {
		childStep(t, db, run.ID, tc(fmt.Sprintf("p%d", k), "bash", `{}`), "", strings.Repeat("what the parent read\n", 2000)) // 10500 tokens
	}
	msgs, _ := db.messages(run.ID, true)
	last := msgs[len(msgs)-1].Seq
	cfg, _ := db.runConfig(run.ID)
	cfg.Fork = &forkOrigin{Run: run.ParentID, Seq: last, Call: "p20", Prompt: 230_000}
	raw, _ := json.Marshal(cfg)
	_, _ = db.q.Exec(`UPDATE runs SET config=? WHERE id=?`, string(raw), run.ID)
	if _, err := db.addMessage(&Message{RunID: run.ID, Role: "user", Content: "your job"}); err != nil {
		t.Fatal(err)
	}
	if d := compactAt(t, ag, run, 230_000); d != nil {
		t.Fatalf("before its first answer: %v", d)
	}
	childStep(t, db, run.ID, tc("f1", "bash", `{}`), "", strings.Repeat("what the fork read\n", 2000))
	if d := compactAt(t, ag, run, 241_000); d != nil {
		t.Fatalf("with room left: %v", d)
	}
	for k := 2; k <= 5; k++ {
		childStep(t, db, run.ID, tc(fmt.Sprintf("f%d", k), "bash", `{}`), "", strings.Repeat("what the fork read\n", 2000))
	}
	d := compactAt(t, ag, run, 285_000)
	if d == nil || d["messages"] != nil || !strings.Contains(d["budgetFrom"].(string), "a fork's own 290") {
		t.Fatalf("past its room: %v", d)
	}
	r, _ := db.getRun(run.ID)
	live, _ := db.messages(run.ID, true)
	total, _, b := ag.eng.contextNow(context.Background(), r, cfg, live, nil, nil)
	if b.Budget != childContext || total > childContext*maskEnough/100 {
		t.Fatalf("after it: %d tokens under %+v", total, b)
	}
}
