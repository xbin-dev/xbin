package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// wfSeam puts f at the workflow pass's seam for the test.
func wfSeam(t *testing.T, f func(at string, run int64)) {
	t.Helper()
	old := workflowSeam
	workflowSeam = f
	t.Cleanup(func() { workflowSeam = old })
}

// anAgent matches a sub-agent's turn on a task that holds s (a notice to the
// conversation holds its agents' words too).
func anAgent(s string) func(LLMRequest) bool {
	return func(r LLMRequest) bool { return isSubagent(r) && lastUser(s)(r) }
}

// wfStarted are the prompts a workflow's agents were made with, in order.
func wfStarted(db *DB, wf int64) []string {
	var out []string
	for _, k := range runsBelow(db, wf) {
		var task string
		_ = db.q.QueryRow(`SELECT content FROM messages WHERE run_id=? AND role='user' ORDER BY seq LIMIT 1`, k.ID).Scan(&task)
		out = append(out, task)
	}
	return out
}

const wfTwoStages = `
log('go')
const out = await pipeline(['a', 'b', 'c'], (x) => agent('one ' + x, { label: x, phase: 'One' }), (r, x) => agent('two ' + r, { label: x + x, phase: 'Two' }))
return agent('sum ' + out.join('+'))`

func scriptStages(f *fakeLLM) {
	usage := func(text string) func(LLMRequest) (LLMReply, error) {
		return func(LLMRequest) (LLMReply, error) {
			r := LLMReply{Msg: wireMsg{Role: "assistant", Content: text}, Wire: "chat"}
			r.Usage.PromptTokens, r.Usage.CompletionTokens = 100, 10
			r.CachedTokens, r.CachedKnown = 60, true
			return r, nil
		}
	}
	for _, x := range []string{"a", "b", "c"} {
		f.on(lastUser("one "+x), usage(x+"1"))
		f.on(lastUser("two "+x+"1"), usage(x+"2"))
	}
	f.on(lastUser("sum a2+b2+c2"), usage("all"))
	f.on(lastUser("[subagent results"), say("heard"))
	f.on(lastIs("tool", "started workflow"), say("started"))
	f.on(func(r LLMRequest) bool { return lastUser("begin")(r) && !toolSaid("w1", "")(r) }, callTools(tc("w1", "workflow", wfArgs(wfTwoStages, nil))))
}

// Whatever instant the process dies at, its successor ends the workflow with
// the same result, and no agent is made twice. The death is forced at every
// boundary of the pass in turn: another process takes the database over
// there, so nothing this one does after it is ever written.
func TestWorkflowSurvivesADeathAtEveryBoundary(t *testing.T) {
	seen := map[string]bool{}
	for k := int64(1); ; k++ {
		reached := false
		t.Run(fmt.Sprintf("boundary %d", k), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "agent.db")
			a, b := fileAgent(t, path), fileAgent(t, path)
			scriptStages(fakeOf(a))
			scriptStages(fakeOf(b))
			a.eng.lockPath, b.eng.lockPath = "", ""
			var n atomic.Int64
			var where atomic.Value
			wfSeam(t, func(at string, _ int64) {
				if n.Add(1) == k {
					where.Store(at)
					b.eng.takeOver()
				}
			})
			a.eng.takeOver()
			conv := newRun(t, a, Config{Subagents: true}, "begin")
			var wf int64
			waitFor(t, "the workflow to end", func() bool {
				_ = b.db.q.QueryRow(`SELECT id FROM runs WHERE engine='workflow' AND status IN ('done','error','canceled')`).Scan(&wf)
				return wf != 0
			})
			waitFor(t, "the conversation to hear", func() bool { return strings.Contains(transcript(b.db, conv), "A:heard") })
			reached = where.Load() != nil
			if reached {
				seen[where.Load().(string)] = true
			}
			v := wfView(t, b.db, wf)
			if v.State != "done" || v.Result != "all" {
				t.Fatalf("%s %q %q", v.State, v.Result, v.Error)
			}
			got := wfStarted(b.db, wf)
			slices.Sort(got)
			if want := "one a|one b|one c|sum a2+b2+c2|two a1|two b1|two c1"; strings.Join(got, "|") != want {
				t.Fatalf("agents made: %v", got)
			}
			if len(v.Log) != 1 || v.Log[0].Text != "go" {
				t.Fatalf("the log: %v", v.Log)
			}
			if n := strings.Count(fullText(b.db, conv), "--- #"); n != 1 {
				t.Fatalf("the result was told %d times:\n%s", n, fullText(b.db, conv))
			}
			for _, e := range []*Engine{a.eng, b.eng} {
				drainEngine(t, e)
				e.Shutdown(time.Second)
			}
		})
		if t.Failed() {
			return
		}
		if !reached {
			if k < 10 || !seen["settled"] || !seen["written"] || !seen["made"] {
				t.Fatalf("only %d boundaries, of %v", k-1, seen)
			}
			return
		}
	}
}

// The same for a workflow that resumes another: what the earlier one
// answered is asked again by neither process, and what it didn't by one.
func TestWorkflowResumedSurvivesADeath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "first.db")
	first := fileAgent(t, path)
	first.eng.lockPath = ""
	f := fakeOf(first)
	f.on(anAgent("two b1"), fail("down"))
	scriptStages(f)
	first.eng.takeOver()
	conv := newRun(t, first, Config{Subagents: true}, "begin")
	var old int64
	waitFor(t, "the first workflow", func() bool {
		_ = first.db.q.QueryRow(`SELECT id FROM runs WHERE engine='workflow'`).Scan(&old)
		return old != 0 && resting(statusOf(first.db, old)) && strings.Contains(transcript(first.db, conv), "A:heard")
	})
	drainEngine(t, first.eng)
	first.eng.Shutdown(time.Second)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for k := int64(1); ; k++ {
		reached := false
		t.Run(fmt.Sprintf("boundary %d", k), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "agent.db")
			if err := os.WriteFile(path, before, 0o600); err != nil {
				t.Fatal(err)
			}
			a, b := fileAgent(t, path), fileAgent(t, path)
			for _, ag := range []*Agent{a, b} {
				f := fakeOf(ag)
				f.on(func(r LLMRequest) bool { return lastUser("again")(r) && !toolSaid("w2", "")(r) }, callTools(tc("w2", "workflow", fmt.Sprintf(`{"resume": %d}`, old))))
				scriptStages(f)
				ag.eng.lockPath = ""
			}
			var n atomic.Int64
			var hit atomic.Bool
			wfSeam(t, func(string, int64) {
				if n.Add(1) == k {
					hit.Store(true)
					b.eng.takeOver()
				}
			})
			a.eng.takeOver()
			send(t, a, conv, "again")
			var wf int64
			waitFor(t, "the resumed workflow to end", func() bool {
				_ = b.db.q.QueryRow(`SELECT max(id) FROM runs WHERE engine='workflow'`).Scan(&wf)
				return wf > old && resting(statusOf(b.db, wf))
			})
			reached = hit.Load()
			v := wfView(t, b.db, wf)
			if v.State != "done" || v.Result != "all" || v.Agents != 7 || v.Done != 7 {
				t.Fatalf("%s %q %q %s", v.State, v.Result, v.Error, wfAgents(v))
			}
			if got := strings.Join(wfStarted(b.db, wf), "|"); got != "two b1|sum a2+b2+c2" {
				t.Fatalf("agents made: %s", got)
			}
			for _, e := range []*Engine{a.eng, b.eng} {
				drainEngine(t, e)
				e.Shutdown(time.Second)
			}
		})
		if t.Failed() || !reached {
			if k < 6 {
				t.Fatalf("only %d boundaries", k-1)
			}
			return
		}
	}
}

// The ordinary hand-over: the successor waits for the lock, and takes over
// a workflow with agents that are through, at work and queued.
func TestWorkflowHandoffBetweenProcesses(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent.db")
	a := fileAgent(t, path)
	fa := fakeOf(a)
	fa.on(lastUser("one b"), say("b1")).block("never")
	scriptStages(fa)
	a.eng.Start()
	waitFor(t, "A to own", func() bool { a.eng.mu.Lock(); defer a.eng.mu.Unlock(); return a.eng.owned })
	newRun(t, a, Config{Subagents: true, MaxWorkflowParallel: 2}, "begin")
	var wf int64
	waitFor(t, "b to be all that is at work", func() bool {
		_ = a.db.q.QueryRow(`SELECT id FROM runs WHERE engine='workflow'`).Scan(&wf)
		if wf == 0 {
			return false
		}
		v := wfView(t, a.db, wf)
		return v.Running == 1 && v.Done == 4 && v.Queued == 0
	})
	waitFor(t, "A to have nothing else to do", func() bool { return fa.inFlight() == 1 })
	b := fileAgent(t, path)
	scriptStages(fakeOf(b))
	b.eng.Start()
	a.eng.Shutdown(time.Second)
	v := wfDone(t, b, wf)
	if v.Result != "all" || len(wfStarted(b.db, wf)) != 7 {
		t.Fatalf("%q %q %v", v.Result, v.Error, wfStarted(b.db, wf))
	}
	waitQuiet(t, b)
	b.eng.Shutdown(time.Second)
}

// A script that takes the process down each time it runs is not run for ever.
func TestWorkflowCrashLoopEnds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent.db")
	a := fileAgent(t, path)
	a.eng.takeOver()
	var died atomic.Bool
	wfSeam(t, func(at string, run int64) {
		if at == "settled" && !died.Swap(true) { // (as the script begins: what a process killed there leaves)
			_, _ = a.db.q.Exec(`UPDATE workflows SET busy=3 WHERE run_id=?`, run)
			a.eng.lostOwnership()
		}
	})
	fa := fakeOf(a)
	fa.on(lastUser("begin"), callTools(tc("w1", "workflow", wfArgs("return 1", nil)))).once()
	newRun(t, a, Config{Subagents: true}, "begin")
	waitFor(t, "the death", died.Load)
	drainEngine(t, a.eng)
	a.eng.Shutdown(time.Second)
	b := fileAgent(t, path)
	b.eng.takeOver()
	var wf int64
	_ = b.db.q.QueryRow(`SELECT id FROM runs WHERE engine='workflow'`).Scan(&wf)
	if v := wfDone(t, b, wf); v.State != "failed" || !strings.Contains(v.Error, "process ended 3 times") {
		t.Fatalf("%+v", v)
	}
	drainEngine(t, b.eng)
	b.eng.Shutdown(time.Second)
}

// oldBinary makes the engines of this test ones from before workflows.
func oldBinary(t *testing.T, on bool) {
	workflowsOff.Store(on)
	t.Cleanup(func() { workflowsOff.Store(false) })
}

// A binary from before workflows (v0.3.106: its pass is this one without the
// line for them) finds a working workflow and leaves it alone, whatever
// comes for it: no model call is made for it, then or after its end. Its
// agents go on, since they are sub-agents as any. The next binary that knows
// it goes on where it was.
func TestOlderBinaryLeavesAWorkflowAtRest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent.db")
	a := fileAgent(t, path)
	fa := fakeOf(a)
	fa.on(lastUser("one b"), say("b1")).block("never")
	scriptStages(fa)
	a.eng.takeOver()
	newRun(t, a, Config{Subagents: true}, "begin")
	var wf int64
	waitFor(t, "b to be all that is at work", func() bool {
		_ = a.db.q.QueryRow(`SELECT id FROM runs WHERE engine='workflow'`).Scan(&wf)
		return wf != 0 && wfView(t, a.db, wf).Done == 4 && fa.inFlight() == 1
	})
	a.eng.Shutdown(time.Second)

	oldBinary(t, true)
	o := fileAgent(t, path)
	fo := fakeOf(o)
	scriptStages(fo)
	o.eng.takeOver()
	waitFor(t, "b to answer in the older binary", func() bool {
		l := o.db.latestLink(runsBelow(o.db, wf)[1].ID)
		return l.State == linkDone
	})
	for _, kind := range []string{inboxUser, inboxWake, inboxCompact, inboxApprove} {
		if _, _, err := o.queue(wf, kind, inboxBody{Text: "are you there?"}, ""); err != nil {
			t.Fatal(err)
		}
	}
	waitQuiet(t, o)
	if n := len(fo.callsFor(wf)); n != 0 || statusOf(o.db, wf) != statusAwait {
		t.Fatalf("the older binary made %d model calls for it, and it is %s", n, statusOf(o.db, wf))
	}
	o.eng.Shutdown(time.Second)

	workflowsOff.Store(false)
	b := fileAgent(t, path)
	scriptStages(fakeOf(b))
	b.eng.takeOver()
	if v := wfDone(t, b, wf); v.Result != "all" || len(wfStarted(b.db, wf)) != 7 {
		t.Fatalf("%q %q %v", v.Result, v.Error, wfStarted(b.db, wf))
	}
	waitQuiet(t, b)
	b.eng.Shutdown(time.Second)

	// over, and written to in an older binary: a turn begins there, and is
	// at its step cap before its first model call
	oldBinary(t, true)
	o = fileAgent(t, path)
	o.eng.takeOver()
	if _, _, err := o.queue(wf, inboxUser, inboxBody{Text: "and now?"}, ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the message to be taken", func() bool { return len(o.db.undelivered(wf)) == 0 || resting(statusOf(o.db, wf)) })
	waitQuiet(t, o)
	if n := len(fakeOf(o).callsFor(wf)); n != 0 || !resting(statusOf(o.db, wf)) {
		t.Fatalf("%d model calls, %s", n, statusOf(o.db, wf))
	}
	o.eng.Shutdown(time.Second)
}

// --- how it ends -------------------------------------------------------------------

// blockedWf is a workflow with one agent through, two at work and one queued.
func blockedWf(t *testing.T, ag *Agent) (conv, wf int64) {
	t.Helper()
	f := fakeOf(ag)
	f.on(lastUser("job 0"), say("zero"))
	f.on(lastUser("job"), say("late")).block("never")
	conv, wf = startWf(t, ag, Config{Subagents: true, MaxWorkflowParallel: 2}, wfArgs(`return parallel([0, 1, 2, 3].map((i) => () => agent('job ' + i, { label: 'j' + i })))`, nil))
	waitForOr(t, "two at work", func() bool { return wfAgents(wfView(t, ag.db, wf)) == "[j0:done j1:running j2:running j3:queued]" },
		func() string { return wfAgents(wfView(t, ag.db, wf)) })
	waitStatus(t, ag.db, conv, statusIdle)
	return conv, wf
}

func wfStopped(t *testing.T, ag *Agent, wf int64) *workflowView {
	t.Helper()
	v := wfDone(t, ag, wf)
	if v.State != "canceled" || wfAgents(v) != "[j0:done j1:canceled j2:canceled j3:canceled]" || v.Running != 0 || v.Queued != 0 || v.Failed != 3 {
		t.Fatalf("%s %s %+v", v.State, wfAgents(v), v)
	}
	for _, k := range runsBelow(ag.db, wf) {
		waitFor(t, "its agents to stop", func() bool { return resting(statusOf(ag.db, k.ID)) })
	}
	waitQuiet(t, ag)
	if n := len(runsBelow(ag.db, wf)); n != 3 {
		t.Fatalf("%d agents were made", n)
	}
	return v
}

func TestWorkflowStops(t *testing.T) {
	post := func(t *testing.T, h http.HandlerFunc, id int64) {
		t.Helper()
		if w := serve(h, "POST", "/x", id, []byte("{}"), "application/json"); w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
	}
	for _, c := range []struct {
		name string
		stop func(t *testing.T, ag *Agent, conv, wf int64)
	}{
		{"a Stop on the conversation", func(t *testing.T, _ *Agent, conv, _ int64) {
			post(t, handleInterrupt, conv)
		}},
		{"the page's Stop on it", func(t *testing.T, _ *Agent, _, wf int64) {
			post(t, handleCancel, wf)
		}},
		{"an interrupt of it", func(t *testing.T, _ *Agent, _, wf int64) {
			post(t, handleInterrupt, wf)
		}},
		{"the owner's halt", func(t *testing.T, ag *Agent, _, _ int64) {
			_ = ag.db.putSetting("halt", "1")
			ag.haltStop()
		}},
		{"subagent_cancel", func(t *testing.T, ag *Agent, conv, wf int64) {
			fakeOf(ag).on(lastUser("enough"), callTools(tc("c1", "subagent_cancel", fmt.Sprintf(`{"ids": [%d]}`, wf)))).once()
			send(t, ag, conv, "enough")
			waitFor(t, "the tool's answer", func() bool { return strings.Contains(fullText(ag.db, conv), "stopped #") })
			if statusOf(ag.db, wf) != statusCanceled {
				t.Fatal("it answered before the workflow had stopped")
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			db := newTestDB(t)
			ag := newTestAgent(t, db)
			useGlobalAgent(t, ag)
			conv, wf := blockedWf(t, ag)
			c.stop(t, ag, conv, wf)
			wfStopped(t, ag, wf)
			if c.name == "a Stop on the conversation" {
				if got := transcript(db, conv); !strings.HasSuffix(got, "A:started | ") {
					t.Fatalf("the Stop was answered with a turn: %s", got)
				}
				fakeOf(ag).on(lastUser("what now"), say("nothing"))
				send(t, ag, conv, "what now")
				waitFor(t, "the next turn", func() bool { return strings.Contains(transcript(db, conv), "A:nothing") })
				if got := fullText(db, conv); !strings.Contains(got, fmt.Sprintf("[the person stopped this with your turn]\n--- #%d t (cancelled) ---", wf)) {
					t.Fatalf("it isn't told of what was stopped: %s", got)
				}
			}
			l := db.latestLink(wf)
			if l.State != linkCanceled || !strings.Contains(l.Result, fmt.Sprintf("1 of its 4 agents had answered (j0). workflow with resume: %d", wf)) {
				t.Fatalf("%+v", l)
			}
		})
	}
}

// A deleted conversation takes its workflow, the agents and the journal
// with it, and a pass that was under way makes nothing after it.
func TestWorkflowDeletedConversation(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	useGlobalAgent(t, ag)
	conv, wf := blockedWf(t, ag)
	// an agent answers just as the conversation goes: the pass has settled
	// it and is about to start the queued one
	held, gone := make(chan struct{}), make(chan struct{})
	wfSeam(t, func(at string, run int64) {
		if at == "written" && run == wf {
			close(held)
			<-gone
		}
	})
	_ = ag.db.Tx(func(t *DB) error { ag.cancelRuns(t, runsBelow(t, wf)[1].ID, false, "that one"); return nil })
	<-held
	if w := serve(handleDeleteRun, "DELETE", "/x", conv, nil, ""); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	close(gone)
	waitQuiet(t, ag)
	for _, table := range []string{"runs", "workflows", "workflow_calls", "links", "link_deps", "messages"} {
		var n int
		if err := db.q.QueryRow(`SELECT count(*) FROM ` + table).Scan(&n); err != nil || n != 0 {
			t.Errorf("%d rows left in %s (%v)", n, table, err)
		}
	}
	ag.eng.wf.mu.Lock()
	defer ag.eng.wf.mu.Unlock()
	if len(ag.eng.wf.open) != 0 || len(ag.eng.wf.feeds) != 0 {
		t.Error("its VM is still held")
	}
}

// A conversation's plain answer, and its finish, leave a workflow working:
// its result starts the next turn. A sub-agent beside it ends with a finish,
// as ever.
func TestWorkflowOutlivesTheTurn(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	f := fakeOf(ag)
	f.on(anAgent("slow"), say("slowly")).block("slow")
	f.on(anAgent("other"), say("never said")).block("never")
	f.on(lastUser("both"), callTools(tc("w1", "workflow", wfArgs(`return agent('slow')`, nil)), tc("s1", "subagent_spawn", `{"task": "other", "wait": false}`))).once()
	f.on(lastIs("tool", "started subagent"), callTools(tc("f1", "finish", `{"result": "started both"}`))).once()
	f.on(lastUser("slowly"), say("it says slowly"))
	conv := newRun(t, ag, Config{Subagents: true}, "both")
	waitFor(t, "the conversation to finish", func() bool {
		steps, _ := db.steps(conv)
		return slices.ContainsFunc(steps, func(s *Step) bool { return s.Kind == "finish" }) && statusOf(db, conv) == statusDone
	})
	kids := runsBelow(db, conv)
	waitStatus(t, db, kids[1].ID, statusCanceled)
	if statusOf(db, kids[0].ID) != statusAwait {
		t.Fatalf("the workflow is %s", statusOf(db, kids[0].ID))
	}
	f.release("slow")
	waitFor(t, "the result's turn", func() bool { return strings.Contains(transcript(db, conv), "A:it says slowly") })
	if got := fullText(db, conv); !strings.Contains(got, "[stopped with your turn]") {
		t.Fatalf("it isn't told of the stopped one: %s", got)
	}
	waitQuiet(t, ag)
}

// What an agent of it may come to: failed, stopped, out of steps, blocked,
// deleted. Each is null to the script, and said with its reason in the log
// and to the conversation.
func TestWorkflowAgentsThatDontAnswer(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	useGlobalAgent(t, ag)
	f := fakeOf(ag)
	ag.eng.gate.setLimit(32)
	f.on(anAgent("fails"), fail("the provider is on fire"))
	f.on(anAgent("asks"), callTools(tc("q", "ask_user", `{"question": "which one?"}`)))
	f.on(anAgent("walks on"), callTools(tc("", "note", `{"text": "again"}`)))
	f.on(func(r LLMRequest) bool { return isSubagent(r) && lastIs("tool", "")(r) }, callTools(tc("", "note", `{"text": "again"}`)))
	f.on(anAgent("is stopped"), say("no")).block("never")
	f.on(anAgent("is deleted"), say("no")).block("never")
	f.on(anAgent("answers"), say("yes"))
	names := []string{"fails", "asks", "walks on", "is stopped", "is deleted", "answers"}
	conv, wf := startWf(t, ag, Config{Subagents: true, MaxTurnSteps: 3}, wfArgs(`return parallel(args.map((x) => () => agent(x, { label: x })))`, map[string]any{"args": names}))
	waitFor(t, "two to be left", func() bool { v := wfView(t, db, wf); return v.Done+v.Failed == 4 && v.Running == 2 })
	byLabel := map[string]int64{}
	for _, k := range runsBelow(db, wf) {
		byLabel[k.Title] = k.ID
	}
	if w := serve(handleCancel, "POST", "/x", byLabel["is stopped"], []byte(`{"reason": "not that one"}`), "application/json"); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if w := serve(handleDeleteRun, "DELETE", "/x", byLabel["is deleted"], nil, ""); w.Code != 200 {
		t.Fatal(w.Body)
	}
	v := wfDone(t, ag, wf)
	if v.State != "done" || strings.Join(strings.Fields(v.Result), "") != `[null,null,null,null,null,"yes"]` || v.Failed != 5 || v.Done != 1 {
		t.Fatalf("%s %s %s", v.State, v.Result, wfAgents(v))
	}
	log := jsonText(v.Log)
	for _, want := range []string{"fails failed: ", "the provider is on fire", "asks failed: BLOCKED: which one?", "walks on failed: stopped after 3 steps", "is stopped was stopped: not that one", "is deleted was stopped: "} {
		if !strings.Contains(log, want) {
			t.Errorf("no %q in the log %s", want, log)
		}
	}
	waitFor(t, "the conversation to hear", func() bool { return strings.Contains(transcript(db, conv), "A:heard") })
	if got := fullText(db, conv); !strings.Contains(got, "[5 of 6 agents gave no answer: fails: ") {
		t.Errorf("the notice: %s", got)
	}
}

// Past its budget no agent starts: agent() throws, in the script's words
// for it or as its end.
func TestWorkflowBudget(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	f := fakeOf(ag)
	f.on(isSubagent, func(LLMRequest) (LLMReply, error) {
		r := LLMReply{Msg: wireMsg{Role: "assistant", Content: "x"}, Wire: "chat"}
		r.Usage.PromptTokens, r.Usage.CompletionTokens, r.CachedTokens, r.CachedKnown = 1000, 50, 900, true
		return r, nil
	})
	_, wf := startWf(t, ag, Config{Subagents: true}, wfArgs(`
let n = 0
while (budget.remaining() > 0) { await agent('go ' + n); n++ }
let threw = ''
try { await agent('one more') } catch (e) { threw = e.message }
return [n, budget.total, budget.spent(), budget.remaining(), threw, await parallel([() => agent('again')])]`, map[string]any{"budget_tokens": 400}))
	v := wfDone(t, ag, wf)
	if got := strings.Join(strings.Fields(v.Result), " "); v.State != "done" || !strings.HasPrefix(got, `[ 3, 400, 450, 0, "the workflow's budget is spent: 450 of 400 tokens (the agent() on line 6)", [ null ] ]`) {
		t.Fatalf("%s %s %s", v.State, got, v.Error)
	}
	if n := strings.Count(jsonText(v.Log), "the budget of 400 tokens is spent: no more agents are started"); n != 1 {
		t.Fatalf("said %d times: %s", n, jsonText(v.Log))
	}
	if len(runsBelow(db, wf)) != 3 || v.Tokens != 450 || v.Budget != 400 {
		t.Fatalf("%d agents, %+v", len(runsBelow(db, wf)), v)
	}
	_, wf = startWf(t, ag, Config{Subagents: true, MaxWorkflowTokens: 100}, wfArgs(`await agent('a'); return await agent('b')`, map[string]any{"budget_tokens": 1e6}))
	if v := wfDone(t, ag, wf); v.State != "failed" || !strings.Contains(v.Error, "budget is spent: 150 of 100 tokens (the agent() on line 2)") {
		t.Fatalf("%+v", v)
	}
}

// covers D418 — with nothing set a workflow has no limit of tokens
// (budget.remaining() is Infinity): past the soft one it is large, which its
// log says once and its view and words show, and it goes on to its end.
func TestWorkflowLarge(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	fakeOf(ag).on(isSubagent, func(LLMRequest) (LLMReply, error) {
		r := LLMReply{Msg: wireMsg{Role: "assistant", Content: "x"}, Wire: "chat"}
		r.Usage.PromptTokens, r.Usage.CompletionTokens, r.CachedTokens, r.CachedKnown = 1000, 50, 900, true
		return r, nil
	})
	const five = `
for (let i = 0; i < 5; i++) await agent('go ' + i)
return [budget.total, budget.spent(), budget.remaining() === Infinity]`
	_, wf := startWf(t, ag, Config{Subagents: true, WorkflowWarnTokens: 400}, wfArgs(five, nil))
	v := wfDone(t, ag, wf)
	if got := strings.Join(strings.Fields(v.Result), " "); v.State != "done" || got != "[ null, 750, true ]" || v.Tokens != 750 || v.Budget != 0 || v.Warn != 400 {
		t.Fatalf("%s %s %+v", v.State, got, v)
	}
	if n := strings.Count(jsonText(v.Log), "a large workflow: 450 tokens spent, past 400"); n != 1 || len(v.Log) != 1 {
		t.Fatalf("said %d times: %s", n, jsonText(v.Log))
	}
	if w := workflowWords(v); !strings.Contains(w, "750 tokens, a large workflow (past 400)") {
		t.Fatal(w)
	}
	// nothing set: large at 3,000,000, and no limit; a limit alone keeps that figure
	for _, c := range []struct {
		cfg        Config
		warn, most int64
	}{{Config{}, 3_000_000, 0}, {Config{MaxWorkflowTokens: 9}, 3_000_000, 9}, {Config{WorkflowWarnTokens: -1, MaxWorkflowTokens: 2_000_000_000}, 3_000_000, 1_000_000_000}} {
		if warn, most := workflowTokens(c.cfg); warn != c.warn || most != c.most {
			t.Errorf("%+v: %d, %d", c.cfg, warn, most)
		}
	}
	_, wf = startWf(t, ag, Config{Subagents: true}, wfArgs(five, nil))
	if v := wfDone(t, ag, wf); v.State != "done" || len(v.Log) != 0 || strings.Contains(workflowWords(v), "large") || v.Warn != 3_000_000 {
		t.Fatalf("%+v", v)
	}
	// the tool says of a limit what is so
	for most, want := range map[int]string{0: "only where the person named one", 500: "(without it, and at most: 500)"} {
		if s := jsonText(workflowToolSpec(Config{MaxWorkflowTokens: most})); !strings.Contains(s, want) || strings.Contains(s, "at most: ") != (most > 0) {
			t.Errorf("%d: %s", most, s)
		}
	}
}

// A result of some length comes whole with its message; a longer one says
// how to read the rest.
func TestWorkflowResultInline(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	for n, cut := range map[int]string{900: "", 2000: `…[7715 bytes left out here: subagent_result {"id": %d} reads all of it]`} {
		conv, wf := startWf(t, ag, Config{Subagents: true}, wfArgs(fmt.Sprintf(`return 'ten chars '.repeat(%d) + 'END'`, n), nil))
		wfDone(t, ag, wf)
		waitFor(t, "the conversation to hear", func() bool { return strings.Contains(transcript(db, conv), "A:heard") })
		got := fullText(db, conv)
		if whole := strings.Contains(got, "ten chars END"); whole != (cut == "") || cut != "" && !strings.Contains(got, fmt.Sprintf(cut, wf)) {
			t.Errorf("%d: whole %v: …%s", n, whole, got[max(0, len(got)-300):])
		}
	}
}

func TestWorkflowAgentCap(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	fakeOf(ag).on(isSubagent, say("x"))
	conv, wf := startWf(t, ag, Config{Subagents: true, MaxWorkflowAgents: 3}, wfArgs(`
let n = 0
for (;;) { await agent('go ' + n); n++ }`, nil))
	v := wfDone(t, ag, wf)
	if v.State != "failed" || v.Error != "TypeError: agent(): this workflow has had its 3 agents, the most it may start (line 4)" || len(runsBelow(db, wf)) != 3 {
		t.Fatalf("%+v", v)
	}
	waitFor(t, "the conversation to hear", func() bool { return strings.Contains(transcript(db, conv), "A:heard") })
	if got := fullText(db, conv); !strings.Contains(got, "t (failed) ---\nthe script failed: TypeError") || !strings.Contains(got, fmt.Sprintf("resume: %d", wf)) {
		t.Fatal(got)
	}
	// "until the tokens are used up", as a model wrote it (glm-5.2): parallel()
	// makes null of the agents past the cap, so only remaining() can end it
	_, wf = startWf(t, ag, Config{Subagents: true, MaxWorkflowAgents: 3}, wfArgs(`
let n = 0
while (budget.remaining() > 1000) { await parallel([1, 2].map((i) => () => agent('go ' + n + i))); n++ }
return n`, nil))
	if v := wfDone(t, ag, wf); v.State != "done" || v.Result != "2" || len(runsBelow(db, wf)) != 3 {
		t.Fatalf("%+v", v)
	}
}

// A script that waits for nothing that can come, and one that ends while
// agents work.
func TestWorkflowDanglingPromises(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	f := fakeOf(ag)
	f.on(lastUser("quick"), say("done"))
	f.on(lastUser("slow"), say("late")).block("never")
	_, wf := startWf(t, ag, Config{Subagents: true}, wfArgs(`
agent('quick').then(() => { throw new Error('oh') })
await new Promise(() => {})`, nil))
	if v := wfDone(t, ag, wf); v.State != "failed" || !strings.Contains(v.Error, "waits for something that never comes") || !strings.Contains(v.Error, "It never caught: Error: oh (line 3)") {
		t.Fatalf("%+v", v)
	}
	_, wf = startWf(t, ag, Config{Subagents: true}, wfArgs(`
agent('slow'); agent('slow too')
return agent('quick')`, nil))
	v := wfDone(t, ag, wf)
	if v.State != "done" || v.Result != "done" || !strings.Contains(jsonText(v.Log), "2 agents nobody waited for were stopped") {
		t.Fatalf("%+v", v)
	}
	for _, k := range runsBelow(db, wf) {
		waitFor(t, "its agents to stop", func() bool { return resting(statusOf(db, k.ID)) })
	}
}
