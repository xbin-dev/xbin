package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// wfArgs is a workflow call's arguments.
func wfArgs(script string, more map[string]any) string {
	a := map[string]any{"script": wfMeta + script}
	for k, v := range more {
		a[k] = v
	}
	return jsonText(a)
}

// startWf makes a conversation call `workflow` and answer "started", and
// returns it and the workflow's run. What the conversation says of the
// result is "heard: " and nothing more.
func startWf(t *testing.T, ag *Agent, cfg Config, args string) (conv, wf int64) {
	t.Helper()
	f := fakeOf(ag)
	word := fmt.Sprintf("go %d", time.Now().UnixNano())
	f.on(lastUser(word), callTools(tc("w1", "workflow", args))).once()
	f.on(lastIs("tool", "started workflow"), say("started"))
	f.on(lastUser("[subagent results"), say("heard"))
	conv = newRun(t, ag, cfg, word)
	waitFor(t, "the workflow's run", func() bool {
		_ = ag.db.q.QueryRow(`SELECT id FROM runs WHERE parent_id=? AND engine='workflow' ORDER BY id DESC LIMIT 1`, conv).Scan(&wf)
		if wf == 0 && resting(statusOf(ag.db, conv)) {
			t.Fatalf("no workflow: %s", fullText(ag.db, conv))
		}
		return wf != 0
	})
	return conv, wf
}

func wfView(t *testing.T, db *DB, id int64) *workflowView {
	t.Helper()
	v, err := db.workflowViewOf(id, true)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// wfAgents are a view's agents as "label:state", by phase.
func wfAgents(v *workflowView) string {
	var out []string
	for _, p := range v.Phases {
		var as []string
		for _, a := range p.Agents {
			as = append(as, a.Label+":"+a.State)
		}
		out = append(out, p.Title+"["+strings.Join(as, " ")+"]")
	}
	return strings.Join(out, " ")
}

// wfDone waits for a workflow's end and returns its view.
func wfDone(t *testing.T, ag *Agent, id int64) *workflowView {
	t.Helper()
	waitForOr(t, "the workflow to end", func() bool { return resting(statusOf(ag.db, id)) },
		func() string { v := wfView(t, ag.db, id); return wfAgents(v) + "\n" + jsonText(v.Log) })
	return wfView(t, ag.db, id)
}

// kids are a run's children, oldest first.
func runsBelow(db *DB, id int64) []*Run {
	rs, _ := db.queryRuns(`WHERE parent_id=? ORDER BY id`, id)
	return rs
}

// A conversation starts a workflow and goes on; its agents run, side by
// side and stage after stage; the result comes to the conversation as a
// message and wakes it.
func TestWorkflowEndToEnd(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	f := fakeOf(ag)
	f.on(lastUser("find in a"), say("bug in a"))
	f.on(lastUser("find in b"), say("bug in b"))
	f.on(lastUser("check bug in a"), say("real"))
	f.on(lastUser("check bug in b"), say("not real"))
	conv, wf := startWf(t, ag, Config{Subagents: true}, wfArgs(`
phase('Find')
log('two files')
return pipeline(args, (x) => agent('find in ' + x, { label: x }), (r, x) => agent('check ' + r, { label: 'check ' + x, phase: 'Check' }))`,
		map[string]any{"args": []string{"a", "b"}}))
	v := wfDone(t, ag, wf)
	if v.State != "done" || v.Result != "[\n  \"real\",\n  \"not real\"\n]" {
		t.Fatalf("%s: %q %q", v.State, v.Result, v.Error)
	}
	if v.Agents != 4 || v.Done != 4 || v.Name != "t" || wfAgents(v)[:18] != "Find[a:done b:done" {
		t.Fatalf("%+v %s", v, wfAgents(v))
	}
	if len(v.Log) != 1 || v.Log[0].Text != "two files" || v.Phases[0].Agents[0].Answer != "bug in a" || !strings.Contains(v.Script, "pipeline") || v.Args != `["a","b"]` {
		t.Fatalf("log %v, detail %q %q", v.Log, v.Phases[0].Agents[0].Answer, v.Args)
	}
	waitFor(t, "the conversation to hear", func() bool { return strings.Contains(transcript(db, conv), "A:heard") })
	if got := fullText(db, conv); !strings.Contains(got, fmt.Sprintf("--- #%d t (done) ---\n[\n  \"real\"", wf)) {
		t.Fatalf("the notice:\n%s", got)
	}
	waitQuiet(t, ag)
	for _, k := range runsBelow(db, wf) {
		if k.Depth != 2 || !strings.Contains(asString(fakeOf(ag).callsFor(k.ID)[0].Msgs[0].Content), "You are a subagent") {
			t.Fatalf("agent %+v", k)
		}
	}
}

// wait: true parks the conversation on it, as a sub-agent's wait does.
func TestWorkflowWaitedFor(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	f := fakeOf(ag)
	f.on(lastUser("one"), say("1"))
	f.on(lastIs("tool", "--- #"), say("got it"))
	for _, c := range []struct {
		cfg  Config
		more map[string]any
	}{
		{Config{Subagents: true}, map[string]any{"wait": true}},
		{Config{Subagents: true, Features: map[string]bool{"workflow": false}}, nil}, // nothing in the background
	} {
		conv, _ := startWf(t, ag, c.cfg, wfArgs(`return agent('one')`, c.more))
		waitStatus(t, db, conv, statusIdle)
		if got := transcript(db, conv); !strings.Contains(got, "(done) ---\n1 | A:got it") {
			t.Fatal(got)
		}
	}
}

// What can't be a workflow is refused in the call, with what to change, and
// nothing is made.
func TestWorkflowRefusals(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	f := fakeOf(ag)
	try := func(cfg Config, args string) string {
		word := fmt.Sprintf("go %d", time.Now().UnixNano())
		f.on(lastUser(word), callTools(tc("w1", "workflow", args))).once()
		id := newRun(t, ag, cfg, word)
		waitStatus(t, db, id, statusIdle)
		if n := len(runsBelow(db, id)); n != 0 {
			t.Fatalf("%d runs made", n)
		}
		msgs, _ := db.messages(id, false)
		for _, m := range msgs {
			if m.Role == "tool" {
				return m.Content
			}
		}
		return ""
	}
	on := Config{Subagents: true}
	for _, c := range []struct {
		cfg  Config
		args string
		want string
	}{
		{on, `{}`, "the script is empty"},
		{on, `{"script": "return 1"}`, "needs its meta first"},
		{on, `{"script": "const meta = { name: 'a' }\nreturn args.files.length"}`, "this call gives none: pass them beside the script"},
		{on, jsonText(map[string]any{"script": wfMeta + "const x = {"}), "the script ends on line 2 inside something it never closes"},
		{on, wfArgs("return 1", map[string]any{"path": "x.js"}), "script or path, not both"},
		{on, `{"path": "x.js"}`, "path: "},
		{on, wfArgs("return 1", map[string]any{"resume": 999}), "resume: no subagent #999"},
		{Config{Subagents: true, Features: map[string]bool{"scripts": false}}, wfArgs("return 1", nil), "turned off"},
		{Config{Subagents: true, Deny: []string{"subagent_spawn"}}, wfArgs("return 1", nil), "turned off"},
		{Config{Subagents: false}, wfArgs("return 1", nil), "subagents are turned off"},
	} {
		if got := try(c.cfg, c.args); !strings.Contains(got, c.want) || !strings.HasPrefix(got, "error: ") {
			t.Errorf("%s: %q, want %q", clip(c.args, 80), got, c.want)
		}
	}
}

// The script may be a session file.
func TestWorkflowFromAFile(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	f := fakeOf(ag)
	f.on(lastUser("write it"), callTools(tc("f1", "file_write", jsonText(map[string]any{"path": "wf/audit.js", "content": wfMeta + "return args.n + 1"})))).once()
	f.on(lastIs("tool", "wf/audit.js"), callTools(tc("w1", "workflow", `{"path": "wf/audit.js", "args": "{\"n\": 1}", "wait": true}`)))
	f.on(lastIs("tool", "(done) ---\n2"), say("two"))
	id := newRun(t, ag, Config{Subagents: true}, "write it")
	waitStatus(t, db, id, statusIdle)
	if got := transcript(db, id); !strings.HasSuffix(got, "A:two | ") {
		t.Fatal(got)
	}
}

// No more than maxWorkflowParallel work at once, the rest wait in order;
// a third workflow of the conversation is refused while two work.
func TestWorkflowParallelBound(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	f := fakeOf(ag)
	ag.eng.gate.setLimit(32)
	for i := 0; i < 6; i++ {
		f.on(lastUser(fmt.Sprintf("job %d", i)), say("ok")).block(fmt.Sprintf("job%d", i))
	}
	cfg := Config{Subagents: true, MaxWorkflowParallel: 2}
	_, wf := startWf(t, ag, cfg, wfArgs(`return (await parallel([0,1,2,3,4,5].map((i) => () => agent('job ' + i, { label: 'j' + i })))).length`, nil))
	at := func(want string) {
		t.Helper()
		waitForOr(t, want, func() bool { return wfAgents(wfView(t, db, wf)) == want }, func() string { return wfAgents(wfView(t, db, wf)) })
	}
	at("[j0:running j1:running j2:queued j3:queued j4:queued j5:queued]")
	f.release("job1")
	at("[j0:running j1:done j2:running j3:queued j4:queued j5:queued]")
	f.release("job0")
	at("[j0:done j1:done j2:running j3:running j4:queued j5:queued]")
	for i := 2; i < 6; i++ {
		f.release(fmt.Sprintf("job%d", i))
	}
	if v := wfDone(t, ag, wf); v.Result != "6" {
		t.Fatalf("%+v", v)
	}
}

func TestWorkflowTwoAtOnce(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	f := fakeOf(ag)
	ag.eng.gate.setLimit(32)
	f.on(lastUser("slow"), say("ok")).block("slow")
	call := func(id string) toolCall { return tc(id, "workflow", wfArgs(`return agent('slow')`, nil)) }
	f.on(lastUser("three"), callTools(call("a"), call("b"), call("c"))).once()
	conv := newRun(t, ag, Config{Subagents: true}, "three")
	waitStatus(t, db, conv, statusIdle)
	if got := fullText(db, conv); strings.Count(got, "started workflow") != 2 || !strings.Contains(got, "2 workflows of this conversation are running") {
		t.Fatal(got)
	}
	f.release("slow")
	for _, k := range runsBelow(db, conv) {
		wfDone(t, ag, k.ID)
	}
	waitQuiet(t, ag)
}

// Numbers and the order of keys in args are as the model wrote them.
func TestWorkflowArgsAsWritten(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	_, wf := startWf(t, ag, Config{Subagents: true}, `{"script": `+jsonText(wfMeta+`return Object.keys(args).join() + args.b`)+`, "args": {"b": 9007199254740991, "a": 1}}`)
	if v := wfDone(t, ag, wf); v.Result != "b,a9007199254740991" {
		t.Fatalf("%+v", v)
	}
	var x json.RawMessage
	if err := json.Unmarshal([]byte(wfView(t, db, wf).Args), &x); err != nil {
		t.Fatal(err)
	}
}
