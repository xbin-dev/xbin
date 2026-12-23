package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// --- structured answers ------------------------------------------------------------

// finishWith is a finish call whose result is raw JSON.
func finishWith(result string) func(LLMRequest) (LLMReply, error) {
	return callTools(tc("", "finish", `{"result": `+result+`, "summary": "done"}`))
}

const pointSchema = `{ type: 'object', required: ['x'], properties: { x: { type: 'integer' } } }`

// An agent with a schema has a finish whose result is that schema; the
// script gets the object. One that doesn't fit is sent back twice with what
// is wrong; a plain reply is asked for a finish, or taken when it is the
// answer; after that the answer is null.
func TestWorkflowStructuredAnswers(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	f := fakeOf(ag)
	ag.eng.gate.setLimit(32)
	saidWrong := func(n int, s string) func(LLMRequest) bool {
		return func(r LLMRequest) bool {
			b, _ := json.Marshal(r.Msgs)
			return isSubagent(r) && strings.Count(string(b), "it does not fit its schema") == n && strings.Contains(string(b), s)
		}
	}
	f.on(anAgent("good"), finishWith(`{"x": 1}`))
	f.on(saidWrong(1, "corrected"), finishWith(`{"x": 2}`))
	f.on(anAgent("corrected"), finishWith(`{"x": "two"}`))
	f.on(saidWrong(1, "in words"), say("```json\n{\"x\": 3}\n```"))
	f.on(anAgent("in words"), say("It is three."))
	f.on(anAgent("as text"), finishWith(`"{\"x\": 4}"`))
	f.on(anAgent("never"), finishWith(`{}`))
	f.on(saidWrong(1, "never"), finishWith(`{}`))
	f.on(saidWrong(2, "never"), finishWith(`{}`))
	names := []string{"good", "corrected", "in words", "as text", "never"}
	_, wf := startWf(t, ag, Config{Subagents: true}, wfArgs(`return JSON.stringify(await parallel(args.map((x) => () => agent(x, { label: x, schema: `+pointSchema+` }))))`,
		map[string]any{"args": names}))
	v := wfDone(t, ag, wf)
	if v.Result != `[{"x":1},{"x":2},{"x":3},{"x":4},null]` {
		t.Fatalf("%s %s", v.Result, jsonText(v.Log))
	}
	if !strings.Contains(jsonText(v.Log), `never failed: no answer that fits its schema after 2 corrections: the answer needs \"x\"`) {
		t.Fatalf("log %s", jsonText(v.Log))
	}
	calls := map[string][]LLMRequest{}
	for _, k := range runsBelow(db, wf) {
		calls[k.Title] = f.callsFor(k.ID)
	}
	if len(calls["never"]) != 3 || len(calls["corrected"]) != 2 || len(calls["in words"]) != 2 {
		t.Fatalf("%d %d %d calls", len(calls["never"]), len(calls["corrected"]), len(calls["in words"]))
	}
	for _, s := range calls["good"][0].Tools {
		if s.Function.Name == "finish" {
			if got := jsonText(s.Function.Parameters); !strings.Contains(got, `"result":{"properties":{"x":{"type":"integer"}},"required":["x"],"type":"object"}`) {
				t.Fatalf("its finish: %s", got)
			}
		}
	}
	if !strings.Contains(asText(calls["good"][0].Msgs[0].Content), "Your answer is structured") {
		t.Fatal("its prompt doesn't say how to answer")
	}
	// a sub-agent of one of them has none of it
	// a schema's answer is shown as JSON, a text as itself, cut by characters and not inside a quote
	if a := v.Phases[0].Agents[0].Answer; a != `{"x":1}` {
		t.Fatalf("shown as %q", a)
	}
	long := strings.Repeat("é \"q\"\n", 600)
	_, _ = db.q.Exec(`UPDATE workflow_calls SET answer=? WHERE workflow=? AND n=1`, jsonText(long), wf)
	if a := wfView(t, db, wf).Phases[0].Agents[0].Answer; a != clip(long, workflowAnswerShown) {
		t.Fatalf("a long text is shown as %q", a)
	}
	cfg, _ := db.runConfig(runsBelow(db, wf)[0].ID)
	if len(cfg.Answer) == 0 || len(childConfig(cfg, "").Answer) != 0 {
		t.Fatal("the schema is inherited")
	}
}

// A fork's tools and prompt are the conversation's to the byte, so its
// schema is in its directive, and its text is read as the answer.
func TestWorkflowForkedAgents(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	f := fakeOf(ag)
	f.on(lastUser("as a fork"), say("```json\n{\"x\": 7}\n```"))
	f.on(lastUser("that finishes"), func(LLMRequest) (LLMReply, error) {
		return LLMReply{Msg: wireMsg{Role: "assistant", Content: `{"x": 8}`, ToolCalls: []toolCall{tc("", "finish", `{"result": "Done."}`)}}, Wire: "chat"}, nil
	})
	conv, wf := startWf(t, ag, Config{Subagents: true}, wfArgs(`
const o = { fork: true, schema: `+pointSchema+` }
return (await agent('as a fork', o)).x + ' ' + ((await agent('that finishes', o)) || {}).x`, nil))
	v := wfDone(t, ag, wf)
	kid := runsBelow(db, wf)[0]
	if v.Result != "7 8" || !v.Phases[0].Agents[0].Fork {
		t.Fatalf("%+v", v)
	}
	if cfg, _ := db.runConfig(kid.ID); cfg.Fork == nil || cfg.Fork.Run != conv || cfg.Fork.Call != "w1" {
		t.Fatalf("it isn't forked from the conversation at the call: %+v", cfg.Fork)
	}
	mine, first := f.callsFor(conv)[0], f.callsFor(kid.ID)[0]
	if a, b := jsonText(mine.Tools), jsonText(first.Tools); a != b {
		t.Fatalf("its tools aren't the conversation's:\n%s\n%s", a, b)
	}
	if a, b := asText(mine.Msgs[0].Content), asText(first.Msgs[0].Content); a != b {
		t.Fatalf("its prompt isn't the conversation's")
	}
	// and so are its messages, up to the call: what the provider's cache is asked by
	for i := range mine.Msgs {
		if a, b := jsonText(noReminder(mine.Msgs)[i]), jsonText(first.Msgs[i]); a != b {
			t.Fatalf("message %d isn't the conversation's:\n%s\n%s", i, a, b)
		}
	}
	if last := asText(first.Msgs[len(first.Msgs)-1].Content); !strings.Contains(last, `{"type":"object","required":["x"]`) {
		t.Fatalf("its directive has no schema: %s", last)
	}
}

// A model, an effort: the agents that ask for one have it, where the mode
// lets them.
func TestWorkflowAgentModel(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	fakeOf(ag).on(isSubagent, say("x"))
	_, wf := startWf(t, ag, Config{Subagents: true, Model: "big"}, wfArgs(`
await agent('a'); await agent('b', { model: 'small', effort: 'low' })
const bad = async (o) => { try { await agent('c', o) } catch (e) { return e.message } }
return [await bad({ effort: 'huge' }), await bad({ fork: true, model: 'small' })]`, nil))
	v := wfDone(t, ag, wf)
	if !strings.Contains(v.Result, "agent(): effort: ") || !strings.Contains(v.Result, "agent(): fork: a fork runs as the conversation does") {
		t.Fatalf("%s %s", v.Result, v.Error)
	}
	kids := runsBelow(db, wf)
	if a, b := fakeOf(ag).callsFor(kids[0].ID)[0].Model, fakeOf(ag).callsFor(kids[1].ID)[0].Model; a != "big" || b != "small" {
		t.Fatalf("models %q %q", a, b)
	}
	if cfg, _ := db.runConfig(kids[1].ID); cfg.Effort != "low" {
		t.Fatalf("effort %q", cfg.Effort)
	}
	old := workflowPicksModel
	workflowPicksModel = func(Config) bool { return false }
	defer func() { workflowPicksModel = old }()
	if strings.Contains(workflowToolSpec(defaultConfig()).Function.Description, "model") {
		t.Fatal("the option is still described")
	}
	if err := checkAgentOpts(Config{})(workflowOpts{Model: "x"}); err == nil {
		t.Fatal("a model was taken")
	}
}

// --- resume ------------------------------------------------------------------------

// A resumed workflow asks again only what the earlier one didn't answer, or
// what the script asks for differently, and everything after that.
func TestWorkflowResume(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	f := fakeOf(ag)
	broken := true
	var mu sync.Mutex
	f.on(anAgent("two b1"), func(r LLMRequest) (LLMReply, error) {
		mu.Lock()
		defer mu.Unlock()
		if broken {
			return LLMReply{}, fmt.Errorf("down")
		}
		return say("b2")(r)
	})
	for _, x := range []string{"a", "b", "c"} {
		f.on(anAgent("one "+x), say(x+"1"))
		f.on(anAgent("two "+x+"1"), say(x+"2"))
	}
	f.on(anAgent("sum"), func(r LLMRequest) (LLMReply, error) {
		return say("sum of " + strings.TrimPrefix(asText(r.Msgs[1].Content), "sum "))(r)
	})
	script := `
const one = await parallel(['a', 'b', 'c'].map((x) => () => agent('one ' + x, { phase: 'One' })))
const two = await parallel(one.map((x) => () => agent('two ' + x, { phase: 'Two' })))
if (two.includes(null)) throw new Error('one is missing')
return agent('sum ' + two.join('+'))`
	conv, first := startWf(t, ag, Config{Subagents: true}, wfArgs(script, nil))
	if v := wfDone(t, ag, first); v.State != "failed" || v.Error != "Error: one is missing (line 5)" {
		t.Fatalf("%+v", v)
	}
	mu.Lock()
	broken = false
	mu.Unlock()
	again := func(args string) (*workflowView, []string) {
		t.Helper()
		word := fmt.Sprintf("again %d", time.Now().UnixNano())
		f.mu.Lock()
		f.rules = append([]*fakeRule{{match: lastUser(word), reply: callTools(tc("", "workflow", args)), times: 1}}, f.rules...)
		f.mu.Unlock()
		waitQuiet(t, ag)
		send(t, ag, conv, word)
		var id int64
		waitFor(t, "the next workflow", func() bool {
			_ = db.q.QueryRow(`SELECT max(id) FROM runs WHERE parent_id=? AND engine='workflow'`, conv).Scan(&id)
			return id > first
		})
		v := wfDone(t, ag, id)
		first = id
		return v, wfStarted(db, id)
	}
	// the same script: the five that answered are reused, the one that failed is asked again
	v, made := again(fmt.Sprintf(`{"resume": %d}`, first))
	if v.Result != "sum of a2+b2+c2" || strings.Join(made, "|") != "two b1|sum a2+b2+c2" {
		t.Fatalf("%s %s %v", v.Result, v.Error, made)
	}
	if got := wfAgents(v); !strings.HasPrefix(got, "One[one a:reused one b:reused one c:reused] Two[two a1:reused two b1:done two c1:reused") || v.Done != 7 {
		t.Fatal(got)
	}
	if v.Phases[0].Agents[0].Run != 0 || v.Phases[0].Agents[0].Tokens != 0 {
		t.Fatalf("%+v", v.Phases[0].Agents[0])
	}
	// resumed from the resumed one, edited in its second stage: from there on all are new
	v, made = again(wfArgs(strings.Replace(script, "'two ' + x", "'two ' + x + '!'", 1), map[string]any{"resume": first}))
	if v.State != "done" || strings.Join(made, "|") != "two a1!|two b1!|two c1!|sum a2+b2+c2" {
		t.Fatalf("%s %s %v", v.State, v.Error, made)
	}
	// nothing changed and nothing missing: nothing is asked
	v, made = again(fmt.Sprintf(`{"resume": %d}`, first))
	if v.State != "done" || len(made) != 0 || v.Tokens != 0 {
		t.Fatalf("%s %s %v", v.State, v.Error, made)
	}
}

// The order the earlier answers came in is kept, so a pipeline that wasn't
// changed is reused whole.
func TestWorkflowResumeKeepsTheOrder(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	f := fakeOf(ag)
	f.on(anAgent("one a"), say("a1")).block("a")
	f.on(anAgent("one b"), say("b1"))
	f.on(anAgent("two"), say("ok"))
	f.on(anAgent("last"), say("late")).block("never")
	script := `
await pipeline(['a', 'b'], (x) => agent('one ' + x), (r) => agent('two ' + r))
return agent('last')`
	conv, wf := startWf(t, ag, Config{Subagents: true}, wfArgs(script, nil))
	waitFor(t, "b to be through", func() bool { return strings.Contains(wfAgents(wfView(t, db, wf)), "two b1:done") })
	f.release("a")
	waitFor(t, "the last to work", func() bool { return strings.Contains(wfAgents(wfView(t, db, wf)), "last:running") })
	waitStatus(t, db, conv, statusIdle)
	f.on(lastUser("stop it"), callTools(tc("c", "subagent_cancel", fmt.Sprintf(`{"ids": [%d]}`, wf)), tc("r", "workflow", fmt.Sprintf(`{"resume": %d}`, wf)))).once()
	send(t, ag, conv, "stop it")
	var next int64
	waitForOr(t, "the resumed one", func() bool {
		_ = db.q.QueryRow(`SELECT max(id) FROM runs WHERE parent_id=? AND engine='workflow'`, conv).Scan(&next)
		return next > wf && strings.Contains(wfAgents(wfView(t, db, next)), "last:running")
	}, func() string { return fullText(db, conv) })
	if made := wfStarted(db, next); strings.Join(made, "|") != "last" {
		t.Fatalf("asked again: %v", made)
	}
}

// A journal that doesn't match the script any more (an engine that reads a
// script differently): from the first call that differs everything is
// started anew, and what was at work for the old ones is stopped.
func TestWorkflowDrift(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent.db")
	a := fileAgent(t, path)
	fa := fakeOf(a)
	fa.on(lastUser("one b"), say("b1")).block("never")
	fa.on(lastUser("one c"), say("c1")).block("never")
	scriptStages(fa)
	a.eng.takeOver()
	newRun(t, a, Config{Subagents: true}, "begin")
	var wf int64
	waitFor(t, "b and c to be at work", func() bool {
		_ = a.db.q.QueryRow(`SELECT id FROM runs WHERE engine='workflow'`).Scan(&wf)
		return wf != 0 && wfView(t, a.db, wf).Done == 2 && fa.inFlight() == 2
	})
	a.eng.Shutdown(time.Second)
	b := fileAgent(t, path)
	if _, err := b.db.q.Exec(`UPDATE workflow_calls SET hash='other' WHERE n=3`); err != nil {
		t.Fatal(err)
	}
	kids := runsBelow(b.db, wf)
	fakeOf(b).on(forRun(kids[2].ID, nil), say("c1")).block("never")
	scriptStages(fakeOf(b))
	b.eng.takeOver()
	v := wfDone(t, b, wf)
	if v.State != "done" || v.Result != "all" || !strings.Contains(jsonText(v.Log), "from agent 3 on") || v.Agents != 7 || v.Done != 7 {
		t.Fatalf("%+v", v)
	}
	waitStatus(t, b.db, kids[2].ID, statusCanceled)
	if n := len(runsBelow(b.db, wf)); n != 9 { // c and "two a1" again
		t.Fatalf("%d made", n)
	}
	drainEngine(t, b.eng)
	b.eng.Shutdown(time.Second)
}

// --- what people and the model see --------------------------------------------------

// The stream carries the view: one at the start, then no more often than
// workflowEventGap however much happens, what was held back when the gap is
// over, and the last state always, at once.
func TestWorkflowEvents(t *testing.T) {
	old := workflowEventGap
	t.Cleanup(func() { workflowEventGap = old })
	run := func(gap time.Duration, script string, then func(ag *Agent, views func() []*workflowView, wf int64)) {
		workflowEventGap = gap
		ag := newTestAgent(t, newTestDB(t))
		var mu sync.Mutex
		var seen []*workflowView
		ag.eng.hub.tap = func(ev *Event) {
			if ev.Type == evWorkflow {
				mu.Lock()
				seen = append(seen, ev.Data.(map[string]any)["view"].(*workflowView))
				mu.Unlock()
			}
		}
		f := fakeOf(ag)
		ag.eng.gate.setLimit(32)
		f.on(anAgent("held"), say("y")).block("held")
		f.on(isSubagent, say("x"))
		_, wf := startWf(t, ag, Config{Subagents: true}, wfArgs(script, nil))
		then(ag, func() []*workflowView { mu.Lock(); defer mu.Unlock(); return append([]*workflowView(nil), seen...) }, wf)
	}
	const many = `await parallel(new Array(10).fill(0).map((_, i) => () => agent('go ' + i)))` + "\n"
	run(time.Hour, many+`return 'over'`, func(ag *Agent, views func() []*workflowView, wf int64) {
		wfDone(t, ag, wf)
		waitQuiet(t, ag)
		vs := views()
		if len(vs) != 2 || vs[0].State != "running" || vs[0].Agents != 0 {
			t.Fatalf("%d views, the first %+v", len(vs), vs[0])
		}
		if v := vs[1]; v.State != "done" || v.Result != "over" || v.Done != 10 || v.Script != "" || v.Phases[0].Agents[0].Answer != "" {
			t.Fatalf("the last: %+v", v)
		}
	})
	run(5*time.Millisecond, many+`return agent('held')`, func(ag *Agent, views func() []*workflowView, wf int64) {
		waitForOr(t, "the view of the last agent at work, which nothing follows", func() bool {
			vs := views()
			return len(vs) > 0 && vs[len(vs)-1].Done == 10 && vs[len(vs)-1].Running == 1
		}, func() string {
			vs := views()
			now := wfView(t, ag.db, wf)
			return fmt.Sprintf("%d views, the last with %d done and %d running; it stands at %d and %d", len(vs), vs[len(vs)-1].Done, vs[len(vs)-1].Running, now.Done, now.Running)
		})
		fakeOf(ag).release("held")
		wfDone(t, ag, wf)
		waitFor(t, "its end", func() bool { vs := views(); return vs[len(vs)-1].State == "done" })
	})
}

// A view that is held up on its way out is never followed by one read before
// it: the last a page is told is how the workflow stands.
func TestWorkflowViewsInOrder(t *testing.T) {
	old := workflowEventGap
	workflowEventGap = 0
	t.Cleanup(func() { workflowEventGap = old })
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	conv, _ := db.createRun("c", "", 0)
	wf, _ := db.createRunStamped("w", "", conv, statusAwait, runStamp{Engine: engineWorkflow})
	if err := db.addWorkflow(&workflowRow{Run: wf, Name: "w"}); err != nil {
		t.Fatal(err)
	}
	held, free := make(chan struct{}), make(chan struct{})
	var first atomic.Bool
	var mu sync.Mutex
	var seen []int
	ag.eng.hub.tap = func(ev *Event) {
		if ev.Type != evWorkflow {
			return
		}
		if !first.Swap(true) {
			close(held)
			<-free
		}
		mu.Lock()
		seen = append(seen, ev.Data.(map[string]any)["view"].(*workflowView).Agents)
		mu.Unlock()
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); ag.eng.workflowMoved(conv, wf, true) }()
	<-held
	if err := db.putWorkflowCall(wf, &workflowCallRow{N: 1, State: callQueued}); err != nil {
		t.Fatal(err)
	}
	second := make(chan struct{})
	go func() { defer wg.Done(); defer close(second); ag.eng.workflowMoved(conv, wf, true) }()
	select {
	case <-second: // it went past the first
	case <-time.After(100 * time.Millisecond):
	}
	close(free)
	wg.Wait()
	if fmt.Sprint(seen) != "[0 1]" {
		t.Fatalf("agents in the views, in the order they were told: %v", seen)
	}
}

func TestWorkflowPresentOnConnect(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	conv, wf := blockedWf(t, ag)
	evs := ag.eng.workflowsNow(conv)
	if len(evs) != 1 || evs[0].Run != wf || evs[0].Root != conv || evs[0].key == "" {
		t.Fatalf("%+v", evs)
	}
	b, _ := json.Marshal(evs[0])
	if !strings.Contains(string(b), fmt.Sprintf(`"data":{"run":%d,"view":{"id":%d,"name":"t"`, wf, wf)) {
		t.Fatalf("%s", b)
	}
}

// The view of 200 agents is a handful of queries, not one an agent.
func TestWorkflowViewIsCheap(t *testing.T) {
	db := newTestDB(t)
	conv, _ := db.createRun("c", "", 0)
	wf, _ := db.createRunStamped("w", "", conv, statusAwait, runStamp{Engine: engineWorkflow})
	if err := db.addWorkflow(&workflowRow{Run: wf, Name: "w", Budget: 10}); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 200; i++ {
		kid, _ := db.createRunStatus("k", "", wf, statusRunning)
		_, _ = db.addMessage(&Message{RunID: kid, Role: "assistant", Content: "text", ToolCalls: jsonText([]toolCall{tc("a", "read", `{"summary": "read it"}`)})})
		db.addRunCost(kid, 100, 5)
		db.addRunCached(kid, 40)
		_ = db.putWorkflowCall(wf, &workflowCallRow{N: i, Label: "k", Child: kid, State: callRunning})
	}
	if r, _ := db.getRun(runsBelow(db, wf)[0].ID); runSummary(r)["cachedTokens"] != 40 {
		t.Fatalf("a run's summary: %v", runSummary(r)["cachedTokens"])
	}
	n := 0
	counted := *db
	counted.q = countingQueryer{db.q, &n}
	v, err := counted.workflowViewOf(wf, false)
	if err != nil || v.Running != 200 || v.Tokens != 200*65 || v.Phases[0].Agents[7].Last != "read it" || v.Phases[0].Agents[7].Steps != 1 {
		t.Fatalf("%v %+v", err, v)
	}
	if n > 6 {
		t.Fatalf("%d queries", n)
	}
	start := time.Now()
	for i := 0; i < 20; i++ {
		_, _ = db.workflowViewOf(wf, false)
	}
	t.Logf("a view of 200 agents at work: %v", time.Since(start)/20)
}

type countingQueryer struct {
	queryer
	n *int
}

func (q countingQueryer) Query(s string, a ...any) (rows *sql.Rows, err error) {
	*q.n++
	return q.queryer.Query(s, a...)
}

func (q countingQueryer) QueryRow(s string, a ...any) *sql.Row {
	*q.n++
	return q.queryer.QueryRow(s, a...)
}

// subagent_status, _wait, _result, _message and the tree on a workflow's id.
func TestWorkflowByItsId(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	useGlobalAgent(t, ag)
	conv, wf := blockedWf(t, ag)
	f := fakeOf(ag)
	ask := func(name, args string) string {
		t.Helper()
		word := fmt.Sprintf("ask %d", time.Now().UnixNano())
		id := fmt.Sprintf("c%d", time.Now().UnixNano())
		f.on(lastUser(word), callTools(tc(id, name, args))).once()
		send(t, ag, conv, word)
		var out string
		waitFor(t, name+"'s answer", func() bool {
			_, out, _ = db.toolResultRow(conv, id)
			return out != "" && !isPlaceholder(out)
		})
		waitStatus(t, db, conv, statusIdle)
		return out
	}
	if got := ask("subagent_status", fmt.Sprintf(`{"ids": [%d]}`, wf)); got != fmt.Sprintf("#%d workflow t: running, 4 agents (1 done, 2 running, 1 queued)\n  Agents: 1 of 4 through; at work: j1, j2", wf) {
		t.Errorf("status: %q", got)
	}
	if got := ask("subagent_wait", fmt.Sprintf(`{"ids": [%d], "timeout_s": 0}`, wf)); !strings.Contains(got, "workflow t: running") {
		t.Errorf("wait: %q", got)
	}
	if got := ask("subagent_result", fmt.Sprintf(`{"id": %d}`, wf)); !strings.HasPrefix(got, "still working — no answer yet\n#") {
		t.Errorf("result: %q", got)
	}
	if got := ask("subagent_message", fmt.Sprintf(`{"id": %d, "text": "hurry"}`, wf)); !strings.Contains(got, "a workflow runs its script and reads no messages") {
		t.Errorf("message: %q", got)
	}
	if w := serve(handleMessage, "POST", "/x", wf, []byte(`{"text": "hurry"}`), "application/json"); w.Code != 409 {
		t.Errorf("a person's message: %d %s", w.Code, w.Body)
	}
	w := serve(handleRunTree, "GET", "/x", conv, nil, "")
	var tree struct{ Nodes []map[string]any }
	_ = json.Unmarshal(w.Body.Bytes(), &tree)
	for _, n := range tree.Nodes {
		if int64(n["id"].(float64)) != wf {
			continue
		}
		if n["status"] != "running" || n["phase"] != "working" || n["blockReason"] != "" || len(n["blockedOn"].([]any)) != 0 ||
			jsonText(n["workflow"]) != `{"agents":4,"done":1,"failed":0,"name":"t","queued":1,"running":2,"state":"running"}` {
			t.Errorf("its node: %s", jsonText(n))
		}
	}
	if w := serve(handleWorkflow, "GET", "/x", conv, nil, ""); w.Code != http.StatusNotFound {
		t.Errorf("a conversation as a workflow: %d", w.Code)
	}
	if w := serve(handleWorkflow, "GET", "/x", wf, nil, ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"script":"export const meta`) {
		t.Errorf("the route: %d %s", w.Code, w.Body)
	}
}

func TestWorkflowWords(t *testing.T) {
	v := &workflowView{Name: "review", State: "running", Agents: 9, Done: 2, Running: 7, Tokens: 512_300, Budget: 3_000_000,
		Log: []workflowLog{{Text: "12 files"}}, Phases: []workflowPhase{{Title: "Find"}, {Title: "Check"}}}
	for i := 0; i < 9; i++ {
		a := workflowAgent{Label: fmt.Sprintf("a%d", i), State: callRunning}
		if i < 2 {
			a.State = callDone
		}
		v.Phases[1].Agents = append(v.Phases[1].Agents, a)
	}
	want := "review: running, 9 agents (2 done, 7 running), 512k of 3M tokens\nCheck: 2 of 9 through; at work: a2, a3, a4, a5, a6, a7, and 1 more\n12 files"
	if got := workflowWords(v); got != want {
		t.Fatalf("%q", got)
	}
}

// Whether the tool is there, and what its description promises.
func TestWorkflowToolOffered(t *testing.T) {
	has := func(cfg Config, depth int) bool {
		for _, s := range toolSpecs(cfg, depth, nil) {
			if s.Function.Name == workflowToolName {
				return true
			}
		}
		return false
	}
	cfg := defaultConfig()
	if !has(cfg, 0) || has(cfg, 1) {
		t.Fatal("offered to the conversation, and to it alone")
	}
	cfg.Features = map[string]bool{"scripts": false}
	if has(cfg, 0) {
		t.Fatal("scripts off")
	}
	cfg.Features, cfg.Deny = nil, []string{"subagent_*"}
	if has(cfg, 0) {
		t.Fatal("a conversation that may not spawn may start a workflow")
	}
	cfg.Deny = nil
	d := workflowToolSpec(defaultConfig()).Function.Description
	i := strings.Index(d, "export const meta")
	j := strings.Index(d, "\n\n- meta comes")
	if _, err := parseWorkflow(d[i:j]); err != nil {
		t.Fatalf("the example in its description: %v", err)
	}
	if n := len(strings.Fields(d)); n > 330 {
		t.Errorf("%d words, sent with every request", n)
	}
	cfg.Features = map[string]bool{"forks": false}
	if d := workflowToolSpec(cfg).Function.Description; strings.Contains(d, "fork") || strings.Contains(d, "FORK") {
		t.Error("forks off, and described")
	}
}

// --- a process that goes ------------------------------------------------------------

// What a person's partition leaves behind when it goes: a workflow that can
// take a step by itself brings it back at once; one that waits for its
// agents is brought back by them.
func TestWorkflowWakesAPartition(t *testing.T) {
	db := newTestDB(t)
	conv, _ := db.createRun("c", "", 0)
	wf, _ := db.createRunStamped("w", "", conv, statusAwait, runStamp{Engine: engineWorkflow})
	if !db.workflowsReady("") || !db.userWake(time.Now()).runnable || !db.hasWork() || !db.hostedWake([]int64{conv}, time.Now()).runnable {
		t.Fatal("one that never began")
	}
	kid, _ := db.createRunStatus("k", "", wf, statusWaiting)
	if _, err := db.q.Exec(`INSERT INTO links (parent_id, child_id, created) VALUES (?, ?, 1)`, wf, kid); err != nil {
		t.Fatal(err)
	}
	if db.userWake(time.Now()).runnable || db.hostedWake([]int64{conv}, time.Now()).runnable {
		t.Fatal("one whose agent waits for a person")
	}
	_, _ = db.q.Exec(`UPDATE links SET state='done'`)
	if !db.userWake(time.Now()).runnable || !db.hostedWake([]int64{conv}, time.Now()).runnable {
		t.Fatal("one whose agent is through")
	}
	if db.hostedWake([]int64{conv + 999}, time.Now()).runnable {
		t.Fatal("another conversation's")
	}
	_ = db.setStatus(wf, statusDone, 0, "", "")
	_, _ = db.q.Exec(`UPDATE links SET delivered=1`)
	if db.workflowsReady("") {
		t.Fatal("one that is over")
	}
}

// More workflows open than VMs are kept: the one longest unused is put away
// and goes on from its journal.
func TestWorkflowVMsArePutAway(t *testing.T) {
	var s workflowSet
	for i := int64(1); i <= maxWorkflowVMs+3; i++ {
		s.add(i, &workflowLoop{})
		if i != 2 {
			s.release(i) // (2 is in its pass)
		}
	}
	if len(s.open) != maxWorkflowVMs || s.open[1] != nil || s.open[2] == nil || s.open[3] != nil || s.open[4] != nil || s.open[5] == nil {
		t.Fatalf("%d open", len(s.open))
	}
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	f := fakeOf(ag)
	f.on(anAgent("a"), say("A"))
	f.on(anAgent("b"), say("B")).block("b")
	_, wf := startWf(t, ag, Config{Subagents: true}, wfArgs(`log('hi'); return (await agent('a')) + (await agent('b'))`, nil))
	waitFor(t, "b at work", func() bool { v := wfView(t, db, wf); return v.Running == 1 && v.Done == 1 })
	waitFor(t, "its pass to end", func() bool {
		ag.eng.wf.mu.Lock()
		defer ag.eng.wf.mu.Unlock()
		w := ag.eng.wf.open[wf]
		return w != nil && !w.busy
	})
	ag.eng.wf.close(wf)
	f.release("b")
	if v := wfDone(t, ag, wf); v.Result != "AB" || len(v.Log) != 1 {
		t.Fatalf("%+v", v)
	}
}

// --- homes ---------------------------------------------------------------------------

// A hosted conversation's workflow runs in its host's engine over team: its
// rows are there, and the members read it at the global instance.
func TestWorkflowInAHostedConversation(t *testing.T) {
	ag, _, tdb, fwd := hostAgent(t)
	tr := tdb.runs
	f := fakeOf(ag)
	f.on(anAgent("look"), say("seen"))
	f.on(lastIs("tool", "started workflow"), say("started"))
	f.on(lastUser("[subagent results"), say("the workflow said seen"))
	f.on(lastUser("begin"), callTools(tc("w1", "workflow", wfArgs(`return agent('look')`, nil))))
	conv := hostedRun(t, tr, "alice", map[string]string{"bob": roleParticipant}, "user:alice", "begin")
	ag.hostSnapshot(t, tr, conv)
	if e := ensureHostEngine(); e == nil {
		t.Fatal("no host engine")
	}
	waitForOr(t, "the workflow's result", func() bool { return answered(tr, conv, "the workflow said seen") }, func() string { return fullText(tr, conv) })
	wf := runsBelow(tr, conv)[0].ID
	if v := wfView(t, tr, wf); v.State != "done" || v.Result != "seen" || len(runsBelow(ag.db, 0)) != 0 {
		t.Fatalf("%+v", v)
	}
	waitFor(t, "its view to be told to the global instance", func() bool { return fwd.count(conv, evWorkflow) > 0 })
}

func TestWorkflowOfAHostedConversationAtGlobal(t *testing.T) {
	ag, h := globalAgent(t)
	tdb := withTeam(t)
	tr := tdb.runs
	stubMail(t)
	quickWakes(t)
	conv := hostedRun(t, tr, "alice", map[string]string{"bob": roleParticipant}, "user:alice", "begin")
	wf, _ := tr.createRunStamped("w", "", conv, statusAwait, runStamp{Engine: engineWorkflow})
	if err := tr.addWorkflow(&workflowRow{Run: wf, Name: "w", Script: "s", Budget: 10}); err != nil {
		t.Fatal(err)
	}
	var v workflowView
	serveJSON(t, h, as("GET", fmt.Sprintf("/runs/%d/workflow", wf), "", f5("bob", "read")), 200, &v)
	if v.Name != "w" || v.Script != "s" {
		t.Fatalf("%+v", v)
	}
	serveJSON(t, h, as("GET", fmt.Sprintf("/runs/%d/workflow", wf), "", f5("dave", "read")), 404, nil)
	bob := followAs(t, h, fmt.Sprintf("/stream?run=%d", conv), f5("bob", "read"))
	has := func(n int) func() bool {
		return func() bool {
			bob.mu.Lock()
			defer bob.mu.Unlock()
			for _, ev := range bob.evs {
				if ev.Type == evWorkflow && ev.Run == wf {
					n--
				}
			}
			return n <= 0
		}
	}
	waitFor(t, "the present view as bob connects", has(1))
	b, _ := json.Marshal(map[string]any{"events": []fwdEvent{{Type: evWorkflow, Run: wf, Root: conv}, {Type: evWorkflow, Run: conv, Root: conv}}})
	var out map[string]int
	serveJSON(t, h, as("POST", "/hosted/events", string(b), f5("alice", "read")), 200, &out)
	if out["published"] != 1 || out["refused"] != 1 {
		t.Fatalf("%v", out)
	}
	waitFor(t, "the host's event", has(2))

	// a conversation isn't hosted while a workflow of it works: the result would have nowhere to go
	var run Run
	serveJSON(t, h, as("POST", "/ask", `{"text":"plan it","share":{"members":[{"user":"bob","role":"participant"}]}}`, f5("alice", "read")), 200, &run)
	waitStatus(t, ag.db, run.ID, statusIdle)
	waitQuiet(t, ag)
	mine, _ := ag.db.createRunStamped("w", "", run.ID, statusSleep, runStamp{Engine: engineWorkflow})
	_, _ = ag.db.q.Exec(`UPDATE runs SET status='awaiting' WHERE id=?`, mine)
	serveJSON(t, h, as("POST", "/hosted", fmt.Sprintf(`{"conversation":%d}`, run.ID), f5("alice", "read")), 409, nil)
	_ = ag.db.setStatus(mine, statusDone, 0, "", "")
	serveJSON(t, h, as("POST", "/hosted", fmt.Sprintf(`{"conversation":%d}`, run.ID), f5("alice", "read")), 200, nil)
}
