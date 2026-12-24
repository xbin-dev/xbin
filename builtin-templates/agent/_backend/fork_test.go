package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func forkCall(id, task, more string) toolCall {
	return tc(id, "subagent_spawn", `{"task":"`+task+`","fork":true`+more+`}`)
}

// forkOne runs a conversation that makes one fork (task JOB) and rests;
// the fork's own script is the caller's.
func forkOne(t *testing.T, ag *Agent, cfg Config, more string) (run, fork int64) {
	t.Helper()
	fakeOf(ag).on(lastUser("split it"), callTools(forkCall("f1", "JOB", more))).once()
	cfg.Subagents = true
	run = newRun(t, ag, cfg, "split it")
	waitQuiet(t, ag)
	ids := forksOf(t, ag.db, run)
	if len(ids) != 1 {
		t.Fatalf("%d forks, want 1:\n%s", len(ids), transcript(ag.db, run))
	}
	return run, ids[0]
}

// A fork's answer comes back as any sub-agent's: into the call that waits
// for it, or as a message.
func TestForkAnswersItsParent(t *testing.T) {
	ag := newTestAgent(t, newTestDB(t))
	f := fakeOf(ag)
	f.on(lastUser("Your job: JOB"), say("THE FORK'S ANSWER"))
	run, id := forkOne(t, ag, Config{}, "")
	if got := resultIn(f.callsFor(run)[1], "f1"); !strings.Contains(got, "THE FORK'S ANSWER") || !strings.Contains(got, "(done)") {
		t.Fatalf("the waiting call was answered %q", got)
	}
	k, _ := ag.db.getRun(id)
	if k.Depth != 1 || k.ParentID != run || k.LLMCalls != 1 || k.Title != "fork: JOB" {
		t.Fatalf("the fork's run: %+v", k)
	}
	f.on(lastUser("in the background"), callTools(forkCall("f2", "JOB", `,"wait":false,"label":"side job"`))).once()
	f.on(lastUser("[subagent results"), say("noted"))
	send(t, ag, run, "in the background")
	waitQuiet(t, ag)
	if all := fullText(ag.db, run); !strings.Contains(all, "started fork #") || !strings.Contains(all, "side job (done) ---\nTHE FORK'S ANSWER") || !strings.Contains(transcript(ag.db, run), "A:noted") {
		t.Fatalf("the background fork's answer didn't arrive:\n%s", all)
	}
	assertTranscriptValid(t, ag.db, run)
	assertTranscriptValid(t, ag.db, id)
}

// A fork's finish is worded as its parent's: at the top a status line after
// a reply. The reply is what the parent needs.
func TestForkFinishDeliversItsReply(t *testing.T) {
	ag := newTestAgent(t, newTestDB(t))
	f := fakeOf(ag)
	f.on(lastUser("Your job: JOB"), func(LLMRequest) (LLMReply, error) {
		return LLMReply{Msg: wireMsg{Role: "assistant", Content: "The whole report.", ToolCalls: []toolCall{tc("x", "finish", `{"result":"Reported."}`)}}, Wire: "chat"}, nil
	})
	run, _ := forkOne(t, ag, Config{}, "")
	if got := resultIn(f.callsFor(run)[1], "f1"); !strings.Contains(got, "The whole report.\n\nReported.") {
		t.Fatalf("the parent got %q", got)
	}
	for _, c := range []struct {
		name, text, result, want string
		cfg                      Config
	}{
		{"nothing said before", "", "All of it.", "All of it.", Config{Fork: &forkOrigin{Run: 1}}},
		{"said twice", "All of it.", "All of it.", "All of it.", Config{Fork: &forkOrigin{Run: 1}}},
		{"no result", "All of it.", "", "All of it.", Config{Fork: &forkOrigin{Run: 1}}},
		{"a sub-agent's fork: its finish takes the full answer", "On it.", "All of it.", "All of it.", Config{Fork: &forkOrigin{Run: 1, Depth: 1}}},
		{"a channel's: the result is what is posted", "On it.", "All of it.", "All of it.", Config{Fork: &forkOrigin{Run: 1, Origin: "channel"}}},
		{"asked for JSON", `{"a":1}`, "Done.", `{"a":1}`, Config{Fork: &forkOrigin{Run: 1}, Answer: json.RawMessage(`{}`)}},
		{"asked for JSON, in the result", "Here:", `{"a":1}`, `{"a":1}`, Config{Fork: &forkOrigin{Run: 1}, Answer: json.RawMessage(`{}`)}},
		{"no fork", "The report.", "Done.", "Done.", Config{}},
	} {
		id, _ := ag.db.createRun("x", "{}", 0)
		if _, err := ag.db.addMessage(&Message{RunID: id, Role: "system", Content: "s"}); err != nil {
			t.Fatal(err)
		}
		if _, err := ag.db.addMessage(&Message{RunID: id, Role: "assistant", Content: c.text, ToolCalls: `[]`}); err != nil {
			t.Fatal(err)
		}
		if got := ag.db.forkFinish(&Run{ID: id}, c.cfg, c.result); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// What is the conversation's own is offered to a fork and refused, in a
// sentence that says what to do; a step's other calls run. Nothing of it
// is asked of a person first.
func TestForkRefusals(t *testing.T) {
	ag := newTestAgent(t, newTestDB(t))
	f := fakeOf(ag)
	f.on(lastUser("Your job: JOB"), callTools(
		tc("r1", "schedule", `{"cron":"@every 1h","goal":"x"}`), tc("r2", "notify_user", `{"title":"x"}`), tc("r3", "threads_list", `{"scope":"all"}`),
		tc("r4", "workflow", `{"script":"return 1"}`), forkCall("r5", "again", ""), tc("r6", "js_reset", `{"keep_files":false}`),
		tc("r7", "state_changed", `{"summary":"x"}`), tc("ok", "memory_get", `{"key":"k"}`))).once()
	f.on(forkReq(toolSaid("ok", "no such memory block")), say("refused, then done"))
	run, id := forkOne(t, ag, Config{Approve: true}, "")
	offered := map[string]bool{}
	for _, s := range f.callsFor(id)[0].Tools {
		offered[s.Function.Name] = true
	}
	for _, n := range []string{"schedule", "notify_user", "threads_list", "ask_user", "subagent_spawn"} {
		if !offered[n] {
			t.Errorf("%s isn't offered to the fork: its list is its parent's", n)
		}
	}
	second := f.callsFor(id)[1]
	for call, want := range map[string]string{
		"r1": "error: schedule: the conversation schedules, not a fork", "r2": "error: notify_user: the conversation tells the person",
		"r3": "error: threads_list: a fork doesn't look at other conversations", "r4": "error: workflow: a fork starts no workflow",
		"r5": "error: you are a fork, and a fork can't fork again", "r6": "error: js_reset: the session files are the conversation's",
		"r7": "error: state_changed: the conversation reports a change",
	} {
		if got := resultIn(second, call); !strings.HasPrefix(got, want) {
			t.Errorf("%s answered %q, want %q…", call, got, want)
		}
	}
	if n, _ := ag.db.queryRuns(`WHERE root_id=?`, run); len(n) != 2 {
		t.Errorf("%d runs, want the conversation and its fork", len(n))
	}
	if ss, _ := ag.db.listSchedules(); len(ss) != 0 {
		t.Error("the fork made a schedule")
	}
	if len(stepsOf(t, ag.db, id, "ask")) != 0 {
		t.Error("a person was asked about a fork's refused call")
	}
}

// forkReq is m for a fork's requests: the directive is among its messages.
func forkReq(m func(LLMRequest) bool) func(LLMRequest) bool {
	return func(r LLMRequest) bool {
		for _, x := range r.Msgs {
			if x.Role == "user" && strings.HasPrefix(asText(x.Content), forkHead) {
				return m(r)
			}
		}
		return false
	}
}

// A question ends a fork's turn as it ends a sub-agent's: its parent
// decides.
func TestForkAskIsBlocked(t *testing.T) {
	ag := newTestAgent(t, newTestDB(t))
	f := fakeOf(ag)
	f.on(lastUser("Your job: JOB"), callTools(tc("q", "ask_user", `{"question":"which one?"}`)))
	run, id := forkOne(t, ag, Config{}, "")
	if got := resultIn(f.callsFor(run)[1], "f1"); !strings.Contains(got, "BLOCKED: which one?") || !strings.Contains(got, "incomplete") {
		t.Fatalf("the parent got %q", got)
	}
	if statusOf(ag.db, id) != statusDone {
		t.Fatalf("the fork is %s", statusOf(ag.db, id))
	}
}

// A fork may start a fresh sub-agent where its real depth may: that one is
// blank, and no fork.
func TestForkStartsAFreshSubagentByItsRealDepth(t *testing.T) {
	for _, c := range []struct {
		name  string
		depth int
		ok    bool
	}{{"room below", 3, true}, {"at the limit", 1, false}} {
		t.Run(c.name, func(t *testing.T) {
			ag := newTestAgent(t, newTestDB(t))
			f := fakeOf(ag)
			f.on(isSubagent, say("LOOKED"))
			f.on(lastUser("Your job: JOB"), callTools(tc("s", "subagent_spawn", `{"task":"look"}`))).once()
			f.on(forkReq(lastIs("tool", "")), say("done"))
			_, id := forkOne(t, ag, Config{MaxDepth: c.depth}, "")
			kids := children(ag.db, id)
			got := resultIn(f.callsFor(id)[1], "s")
			if !c.ok {
				if len(kids) != 0 || !strings.Contains(got, "delegation depth limit (1)") {
					t.Fatalf("%d sub-agents, %q", len(kids), got)
				}
				return
			}
			if len(kids) != 1 || !strings.Contains(got, "LOOKED") {
				t.Fatalf("%d sub-agents, %q", len(kids), got)
			}
			cfg, _ := ag.db.runConfig(kids[0].ID)
			first := f.callsFor(kids[0].ID)[0]
			if cfg.Fork != nil || ag.db.forkOf(kids[0].ID) != nil || len(first.Msgs) != 2 || strings.Contains(asText(first.Msgs[1].Content), "split it") {
				t.Fatalf("a fork's fresh sub-agent starts blank: %+v, %d messages", cfg.Fork, len(first.Msgs))
			}
		})
	}
}

// What a fork can't be combined with is refused, naming it; an empty
// argument is none. A switched-off forks feature drops the argument.
func TestForkArguments(t *testing.T) {
	ag := newTestAgent(t, newTestDB(t))
	f := fakeOf(ag)
	f.on(lastUser("Your job: JOB"), say("ok"))
	run := newRun(t, ag, Config{Subagents: true}, "hello")
	waitQuiet(t, ag)
	for more, want := range map[string]string{
		`,"system":"be brief"`: "it takes no system", `,"files":[{"path":"a","mode":"ro"}]`: "it takes no files",
		`,"harness":"codex","sandbox":"b"`: "it takes no harness, sandbox", `,"cwd":"/w"`: "it takes no cwd",
	} {
		f.on(forRun(run, lastUser("try "+more)), callTools(forkCall("x"+more, "JOB", more))).once()
		send(t, ag, run, "try "+more)
		waitQuiet(t, ag)
		if all := fullText(ag.db, run); !strings.Contains(all, want) {
			t.Errorf("%s: not refused with %q", more, want)
		}
	}
	if n := len(children(ag.db, run)); n != 0 {
		t.Fatalf("%d runs made", n)
	}
	f.on(forRun(run, lastUser("now")), callTools(forkCall("y", "JOB", `,"system":" ","files":[],"harness":""`))).once()
	send(t, ag, run, "now")
	waitQuiet(t, ag)
	if len(forksOf(t, ag.db, run)) != 1 {
		t.Fatalf("empty arguments refused the fork:\n%s", fullText(ag.db, run))
	}

	off := Config{Class: classInternal, Subagents: true, Features: map[string]bool{"forks": false}}
	if p := spawnSpec(toolSpecs(off, 0, nil)); p == nil || p["fork"] != nil {
		t.Errorf("forks off: subagent_spawn's arguments are %v", p)
	}
	if on := spawnSpec(toolSpecs(Config{Class: classInternal, Subagents: true}, 0, nil)); on["fork"] == nil {
		t.Error("forks on: no fork argument")
	}
	if _, err := forkAsked(off, map[string]any{"fork": true}); err == nil || !strings.Contains(err.Error(), "turned off") {
		t.Errorf("forks off, asked anyway: %v", err)
	}
}

// subagent_message wakes a finished fork with its own transcript — the
// conversation it started with, its job, its answer — and its second
// answer comes back.
func TestForkIsMessagedAgain(t *testing.T) {
	ag := newTestAgent(t, newTestDB(t))
	f := fakeOf(ag)
	f.on(lastUser("Your job: JOB"), say("FIRST"))
	run, id := forkOne(t, ag, Config{}, "")
	f.on(lastUser("message from your parent"), say("SECOND")).once()
	f.on(forRun(run, lastUser("ask it more")), callTools(tc("m", "subagent_message", fmt.Sprintf(`{"id":%d,"text":"and why?","wait":true}`, id)),
		tc("st", "subagent_status", `{}`))).once()
	send(t, ag, run, "ask it more")
	waitQuiet(t, ag)
	calls := f.callsFor(id)
	if len(calls) != 2 {
		t.Fatalf("the fork made %d calls, want 2:\n%s", len(calls), transcript(ag.db, run))
	}
	var b strings.Builder
	for _, m := range calls[1].Msgs[1:] {
		b.WriteString(m.Role + ":" + clip(stripReminder(asText(m.Content)), 60) + "\n")
	}
	want := "user:split it\nassistant:\ntool:" + clip(forkHere, 60) + "\nuser:" + clip(forkDirective("JOB"), 60) + "\nassistant:FIRST\nuser:" +
		clip(fmt.Sprintf("[message from your parent run #%d]\nand why?", run), 60) + "\n"
	if b.String() != want {
		t.Errorf("its second turn's messages:\n%s\nwant:\n%s", b.String(), want)
	}
	last := f.callsFor(run)
	if got := resultIn(last[len(last)-1], "m"); !strings.Contains(got, "SECOND") {
		t.Errorf("its second answer: %q", got)
	}
	// its digest is of what it did, not of what its parent did before it
	if got := resultIn(last[len(last)-1], "st"); strings.Contains(got, "subagent_spawn") || strings.Contains(got, "recent:") {
		t.Errorf("its digest claims its parent's calls: %q", got)
	}
}

// Stopping a fork, and a fork that ends with no words of its own: its
// parent's last words are not its answer.
func TestForkStoppedAndSilent(t *testing.T) {
	ag := newTestAgent(t, newTestDB(t))
	f := fakeOf(ag)
	f.on(lastUser("Your job: JOB"), say("LATE")).block("held")
	f.on(lastUser("split it"), func(LLMRequest) (LLMReply, error) {
		return LLMReply{Msg: wireMsg{Role: "assistant", Content: "PARENT'S WORDS", ToolCalls: []toolCall{forkCall("f1", "JOB", `,"wait":false`)}}, Wire: "chat"}, nil
	}).once()
	f.on(toolSaid("f1", "started fork"), func(r LLMRequest) (LLMReply, error) {
		return callTools(tc("k", "subagent_cancel", fmt.Sprintf(`{"ids":[%d]}`, forksOf(t, ag.db, r.Run)[0])))(r)
	}).once()
	run := newRun(t, ag, Config{Subagents: true}, "split it")
	waitQuiet(t, ag)
	id := forksOf(t, ag.db, run)[0]
	if statusOf(ag.db, id) != statusCanceled || ag.db.latestLink(id).State != linkCanceled {
		t.Fatalf("the fork is %s", statusOf(ag.db, id))
	}
	if got := ag.db.lastAssistant(id); got != "" {
		t.Errorf("the fork's last words are %q: its parent's", got)
	}

	f.on(lastUser("Your job: QUIET"), say(""))
	f.on(forRun(run, lastUser("again")), callTools(forkCall("f2", "QUIET", ""))).once()
	send(t, ag, run, "again")
	waitQuiet(t, ag)
	if l := ag.db.latestLink(forksOf(t, ag.db, run)[1]); l.Result != "" {
		t.Errorf("a silent fork answered %q", l.Result)
	}
}

// A fork compacts when its parent would, not at its start because its own
// count is empty: here the provider counted far fewer tokens than the
// estimate, which is over the budget.
func TestForkDoesNotCompactAtItsStart(t *testing.T) {
	ag := newTestAgent(t, newTestDB(t))
	f := fakeOf(ag)
	counted := func(rep LLMReply) func(LLMRequest) (LLMReply, error) {
		rep.Usage = usageBlock{PromptTokens: 500, CompletionTokens: 5}
		return func(LLMRequest) (LLMReply, error) { return rep, nil }
	}
	f.on(func(r LLMRequest) bool { return r.Purpose == "compact" }, say("SUMMARY"))
	f.on(lastUser("Your job: JOB"), say("done"))
	for i := range 8 {
		f.on(lastUser(fmt.Sprintf("part %d", i)), counted(LLMReply{Msg: wireMsg{Role: "assistant", Content: "noted"}}))
	}
	run := newRun(t, ag, Config{Subagents: true, TokenBudget: 4000}, "hello")
	waitQuiet(t, ag)
	for i := range 8 {
		send(t, ag, run, fmt.Sprintf("part %d ", i)+strings.Repeat("long ", 600))
		waitQuiet(t, ag)
	}
	f.on(forRun(run, lastUser("split it")), counted(LLMReply{Msg: wireMsg{Role: "assistant", ToolCalls: []toolCall{forkCall("f1", "JOB", "")}}})).once()
	send(t, ag, run, "split it")
	waitQuiet(t, ag)
	id := forksOf(t, ag.db, run)[0]
	r, _ := ag.db.getRun(run)
	cfg, _ := ag.db.runConfig(run)
	live, _ := ag.db.messages(run, true)
	if est, _ := promptSize(cfg, &Run{Summary: r.Summary}, live, nil, nil); est < 4000 {
		t.Fatalf("the estimate is %d: the scene proves nothing", est)
	}
	if n := purposeCalls(f, run, "compact"); n != 0 {
		t.Fatalf("the parent compacted %d times", n)
	}
	if n := purposeCalls(f, id, "compact"); n != 0 {
		t.Fatalf("the fork compacted %d times before its first call", n)
	}
}

// What the parent had compacted away is found and read from the fork, up to
// where it was forked: nothing said in the conversation since.
func TestForkRecallsWhatWasCompacted(t *testing.T) {
	s := newForkScene(t, Config{Class: classInternal, Toolset: "private", Subagents: true})
	s.forkStep(t)
	id := forksOf(t, s.ag.db, s.run)[0]
	s.f.on(forRun(s.run, lastUser("zebra")), say("a zebra since")).once()
	send(t, s.ag, s.run, "zebra: said after the fork")
	waitQuiet(t, s.ag)
	fork, _ := s.ag.db.getRun(id)
	recall := func(q string) string {
		out, err := s.ag.toolRecall(fork, map[string]any{"query": q, "order": "oldest"})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	mine, _ := s.ag.db.getRun(s.run)
	theirs, _ := s.ag.toolRecall(mine, map[string]any{"query": "delivery", "order": "oldest"})
	if got := recall("delivery"); got != theirs || !strings.Contains(got, "what about delivery?") {
		t.Errorf("a compacted turn: the fork finds %q, its parent %q", got, theirs)
	}
	if got := recall("compared"); !strings.Contains(got, "they «compared» two plans.") {
		t.Errorf("the summary: %q", got)
	}
	if got := recall("JOB-ONE"); !strings.Contains(got, "argue for plan A") {
		t.Errorf("its own directive: %q", got)
	}
	if got := recall("zebra"); got != "(no matches)" {
		t.Errorf("the fork reads what was said since: %q", got)
	}
	f := s.ag.db.forkOf(id)
	for seq := 1; seq <= f.Seq; seq++ {
		a, errA := s.ag.toolMessageGet(mine, map[string]any{"seq": seq})
		b, errB := s.ag.toolMessageGet(fork, map[string]any{"seq": seq})
		if at := s.ag.db.forkAt(id, f); seq > at { // the step's results: its own
			if errB != nil {
				t.Errorf("message #%d: %v", seq, errB)
			}
			continue
		}
		if a != b || (errA == nil) != (errB == nil) {
			t.Errorf("message #%d: the fork reads %q (%v), its parent %q (%v)", seq, clip(b, 80), errB, clip(a, 80), errA)
		}
	}
	if _, err := s.ag.toolMessageGet(fork, map[string]any{"seq": f.Seq + 40}); err == nil {
		t.Error("the fork reads a message of the conversation's from after it")
	}
}

// Session files: a fork works on its parent's, both ways and neither held
// up; what it gives a fresh sub-agent is the parent's too. Its JavaScript
// session is its own, and says so.
func TestForkWorksOnItsParentsFiles(t *testing.T) {
	ag := newTestAgent(t, newTestDB(t))
	f := fakeOf(ag)
	f.on(lastUser("write a note"), callTools(tc("w", "file_write", `{"path":"note.md","content":"one"}`), tc("j", "js_eval", `{"code":"var n = 41"}`))).once()
	f.on(isSubagent, func(r LLMRequest) (LLMReply, error) {
		if lastIs("user", "")(r) {
			return callTools(tc("sr", "file_read", `{"path":"note.md"}`), tc("sw", "file_write", `{"path":"out/sub.md","content":"by the sub-agent"}`))(r)
		}
		return say("SUB: " + resultIn(r, "sr"))(r)
	})
	f.on(lastUser("Your job: JOB"), callTools(tc("a", "file_write", `{"path":"note.md","content":"two, by the fork"}`), tc("b", "file_write", `{"path":"fork.md","content":"new"}`),
		tc("c", "js_eval", `{"code":"typeof n"}`),
		tc("s", "subagent_spawn", `{"task":"read it","files":[{"path":"note.md","mode":"ro"},{"path":"out/","mode":"rw"}]}`),
		tc("d", "js_eval", `{"code":"1+1"}`))).once()
	f.on(forkReq(toolSaid("s", "SUB:")), say("done")).block("fork")
	run := newRun(t, ag, Config{Subagents: true}, "write a note")
	waitQuiet(t, ag)
	f.on(lastUser("split it"), callTools(forkCall("f1", "JOB", `,"wait":false`))).once()
	f.on(forRun(run, toolSaid("f1", "started fork")), say("meanwhile")).once()
	send(t, ag, run, "split it")
	waitFor(t, "the fork's second step", func() bool {
		ids := forksOf(t, ag.db, run)
		return len(ids) == 1 && len(f.callsFor(ids[0])) == 2 && statusOf(ag.db, run) == statusIdle
	})
	id := forksOf(t, ag.db, run)[0]
	content := func(run int64, p string) string {
		x, err := ag.db.replFile(run, p)
		if err != nil {
			return err.Error()
		}
		return x.Content
	}
	for _, p := range []struct{ path, want string }{{"note.md", "two, by the fork"}, {"fork.md", "new"}, {"out/sub.md", "by the sub-agent"}} {
		if got := content(run, p.path); got != p.want {
			t.Errorf("the conversation's %s: %q, want %q", p.path, got, p.want)
		}
		if got := content(id, p.path); got != p.want {
			t.Errorf("the fork's %s: %q", p.path, got)
		}
	}
	if x, _ := ag.db.replFile(run, "note.md"); x.Source == nil || x.Source.Run != id {
		t.Errorf("who wrote note.md: %+v, want the fork", x.Source)
	}
	// the fork still works: the conversation is not held up, and it sees that
	if _, err := ag.db.replPutFile(run, "note.md", "three", 0); err != nil {
		t.Errorf("the conversation's write while the fork works: %v", err)
	}
	if got := content(id, "note.md"); got != "three" {
		t.Errorf("the fork reads %q", got)
	}
	if n := len(ag.db.runBlobs([]int64{id})); n != 0 {
		t.Errorf("the fork owns %d objects", n)
	}
	second := f.callsFor(id)[1]
	if got := resultIn(second, "c"); !strings.Contains(got, "this JavaScript session is your own and starts empty") || !strings.Contains(got, "undefined") {
		t.Errorf("the fork's first js_eval: %q", got)
	}
	if got := resultIn(second, "d"); strings.Contains(got, "starts empty") {
		t.Errorf("said twice: %q", got)
	}
	if got := resultIn(second, "s"); !strings.Contains(got, "two, by the fork") {
		t.Errorf("the fork's sub-agent read %q", got)
	}
	f.release("fork")
	waitQuiet(t, ag)
}

// What a run learned about sending reasoning back goes with its fork: its
// first request would otherwise send what the run's no longer does.
func TestForkSendsBackWhatItsParentDoes(t *testing.T) {
	ag := newTestAgent(t, newTestDB(t))
	f := fakeOf(ag)
	f.on(lastUser("Your job: JOB"), say("done"))
	run := newRun(t, ag, Config{Subagents: true}, "hello")
	waitQuiet(t, ag)
	ag.eng.replayLearn(LLMRequest{Run: run, Model: "m"}, LLMReply{Via: "p|m", ReplayRefused: "reasoning_content"})
	f.on(lastUser("split it"), callTools(forkCall("f1", "JOB", ""))).once()
	send(t, ag, run, "split it")
	waitQuiet(t, ag)
	id := forksOf(t, ag.db, run)[0]
	got := f.callsFor(id)[0].ReplayMemo["p|m"]
	if want := (replayState{Off: "reasoning_content"}); got != want {
		t.Fatalf("the fork's first call sends back by %+v, want %+v", got, want)
	}
	ag.eng.replayLearn(LLMRequest{Run: id, Model: "m"}, LLMReply{Via: "p|m", ReplayBack: true}) // its own from here on
	req := LLMRequest{Run: run}
	ag.eng.replayOf(&req)
	if req.ReplayMemo["p|m"].Off != "reasoning_content" {
		t.Error("what the fork learned changed its parent's")
	}
}

// Runs whose prompt is worded by what they are: a sub-agent's fork, a
// project's coordinator's, a task's, a scheduled run's.
func TestForkOfOtherRuns(t *testing.T) {
	t.Run("a sub-agent's", func(t *testing.T) {
		ag := newTestAgent(t, newTestDB(t))
		f := fakeOf(ag)
		f.on(lastUser("Your job: JOB"), say("forked"))
		f.on(taskIs("dig"), func(r LLMRequest) (LLMReply, error) {
			if lastIs("user", "")(r) {
				return callTools(tc("n", "memory_set", `{"key":"k","value":"v"}`), forkCall("f1", "JOB", ""))(r)
			}
			return say("dug")(r)
		})
		f.on(lastUser("delegate"), callTools(tc("s", "subagent_spawn", `{"task":"dig"}`))).once()
		run := newRun(t, ag, Config{Subagents: true}, "delegate")
		waitQuiet(t, ag)
		sub := children(ag.db, run)[0].ID
		ids := forksOf(t, ag.db, sub)
		if len(ids) != 1 {
			t.Fatalf("the sub-agent made %d forks:\n%s", len(ids), transcript(ag.db, sub))
		}
		assertForkPrefix(t, "a sub-agent's fork", f.callsFor(sub)[1], f.callsFor(ids[0])[0], "f1")
		if k, _ := ag.db.getRun(ids[0]); k.Depth != 2 {
			t.Errorf("its depth is %d", k.Depth)
		}
	})
	t.Run("a scheduled run's", func(t *testing.T) {
		ag := newTestAgent(t, newTestDB(t))
		f := fakeOf(ag)
		f.on(lastUser("Your job: JOB"), say("forked"))
		f.on(lastUser("check it"), callTools(forkCall("f1", "JOB", ""))).once()
		r, err := ag.startRunOpts(runOpts{Title: "nightly", Cfg: Config{System: "test agent", Subagents: true, Features: map[string]bool{"streaming": false}}, Text: "check it",
			Stamp: runStamp{Owner: "alice", Origin: "schedule", OriginID: 3}, Meta: msgMeta{Origin: "schedule", Label: "nightly"}})
		if err != nil {
			t.Fatal(err)
		}
		waitQuiet(t, ag)
		id := forksOf(t, ag.db, r.ID)[0]
		said := assertForkPrefix(t, "a scheduled run's fork", f.callsFor(r.ID)[1], f.callsFor(id)[0], "f1")
		if !strings.Contains(said, "Nobody watches this run") {
			t.Error("the prompt lacks a scheduled run's line")
		}
	})
	t.Run("a coordinator's", func(t *testing.T) {
		fx := newCoordFix(t)
		run := fx.coordinator(t, asAlice, fx.p.ID)
		f := fakeOf(fx.ag)
		f.on(lastUser("Your job: JOB"), callTools(tc("c", "task_create", `{"title":"x","goal":"y"}`))).once()
		f.on(forkReq(toolSaid("c", "")), say("forked"))
		f.on(forRun(run.ID, lastUser("two ways")), callTools(forkCall("f1", "JOB", ""))).once()
		send(t, fx.ag, run.ID, "two ways")
		waitQuiet(t, fx.ag)
		ids := forksOf(t, fx.ag.db, run.ID)
		if len(ids) != 1 {
			t.Fatalf("%d forks:\n%s", len(ids), transcript(fx.ag.db, run.ID))
		}
		said := assertForkPrefix(t, "a coordinator's fork", f.callsFor(run.ID)[1], f.callsFor(ids[0])[0], "f1")
		if !strings.Contains(said, `"name":"task_create"`) || !strings.Contains(said, `# Project\n`) {
			t.Error("the prompt lacks the coordinator's tools or its block")
		}
		if got := resultIn(f.callsFor(ids[0])[1], "c"); !strings.Contains(got, "error: ") {
			t.Errorf("a fork steers the project: %q", got)
		}
	})
}

// An older binary doesn't know Config.Fork: it drops the field when it
// writes a config, renders the run as any sub-agent's, and goes on with it.
func TestForkOnAnOlderBinary(t *testing.T) {
	s := newForkScene(t, Config{Class: classInternal, Toolset: "private", Subagents: true})
	s.forkStep(t)
	id := forksOf(t, s.ag.db, s.run)[0]
	if _, err := s.ag.db.q.Exec(`UPDATE runs SET config=json_remove(config, '$.fork') WHERE id=?`, id); err != nil {
		t.Fatal(err)
	}
	n := len(s.f.callsFor(id))
	s.f.on(forRun(id, lastUser("go on")), callTools(tc("mg", "message_get", `{"seq":1}`), tc("rc", "recall", `{"query":"delivery"}`), tc("mm", "memory_get", `{"key":"alpha"}`))).once()
	s.f.on(forRun(id, toolSaid("mm", "plan A")), say("went on"))
	if _, _, err := s.ag.queue(id, inboxUser, inboxBody{Text: "go on", Source: "human"}, ""); err != nil {
		t.Fatal(err)
	}
	waitQuiet(t, s.ag)
	if got := s.f.callsFor(id); len(got) != n+2 || statusOf(s.ag.db, id) != statusIdle {
		t.Fatalf("%d calls, the run is %s:\n%s", len(got)-n, statusOf(s.ag.db, id), transcript(s.ag.db, id))
	}
	assertTranscriptValid(t, s.ag.db, id)
	if _, err := s.ag.eng.runView(id); err != nil {
		t.Error(err)
	}
	if len(stepsOf(t, s.ag.db, id, "error")) != 0 || len(stepsOf(t, s.ag.db, id, "note")) != 0 {
		t.Error("the run has an error or a repair")
	}
}

// A repair of a fork's own turn keeps the numbers of what it started with:
// they are its parent's, in stubs and for message_get.
func TestForkRepairKeepsItsNumbers(t *testing.T) {
	s := newForkScene(t, Config{Class: classInternal, Toolset: "private", Subagents: true})
	s.forkStep(t)
	db := s.ag.db
	id := forksOf(t, db, s.run)[0]
	calls, _ := json.Marshal([]toolCall{tc("z1", "memory_get", `{"key":"a"}`), tc("z2", "memory_get", `{"key":"b"}`)})
	for _, m := range []*Message{{Role: "user", Content: "more"}, {Role: "assistant", ToolCalls: string(calls)}, {Role: "tool", Name: "memory_get", ToolCallID: "z2", Content: "b"}, {Role: "assistant", Content: "so"}} {
		m.RunID = id
		if _, err := db.addMessage(m); err != nil {
			t.Fatal(err)
		}
	}
	before, _ := db.messages(id, false)
	if s.ag.eng.repairTranscript(id) == 0 {
		t.Fatal("nothing to repair")
	}
	after, _ := db.messages(id, false)
	own := db.forkOf(id).Seq
	last := -1
	for i, m := range after {
		if m.Seq <= last {
			t.Fatalf("message %d has #%d after #%d", i, m.Seq, last)
		}
		last = m.Seq
		if m.Seq <= own+1 && (before[i].ID != m.ID || before[i].Seq != m.Seq) {
			t.Errorf("message #%d became #%d", before[i].Seq, m.Seq)
		}
	}
	assertTranscriptValid(t, db, id)
}

// Deleting the conversation takes its forks and everything of theirs; a
// copy of it carries its own transcript, as with any sub-agent's.
func TestForkGoesWithItsParent(t *testing.T) {
	s := newForkScene(t, Config{Class: classInternal, Toolset: "private", Subagents: true})
	s.forkStep(t)
	db := s.ag.db
	b, err := s.ag.exportConv(context.Background(), s.run, true)
	if err != nil {
		t.Fatal(err)
	}
	mine, _ := db.messages(s.run, false)
	if len(b.Messages) != len(mine)-1 || len(b.Files) != 1 {
		t.Errorf("the bundle has %d messages and %d files, want %d and 1", len(b.Messages), len(b.Files), len(mine)-1)
	}
	if err := s.ag.deleteRunTree(s.run); err != nil {
		t.Fatal(err)
	}
	for _, tab := range []string{"runs", "messages", "messages_fts", "asks", "memory", "message_files", "links", "steps", "inbox", "repl_files", "summaries", "trace_req"} {
		var n int
		if err := db.q.QueryRow(`SELECT count(*) FROM ` + tab).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s: %d rows left (%v)", tab, n, err)
		}
	}
}

// Who a fork is shows where runs are shown: its link, the tree, its config.
func TestForkInTheViews(t *testing.T) {
	ag := newTestAgent(t, newTestDB(t))
	prev := agent
	agent = ag
	t.Cleanup(func() { agent = prev })
	fakeOf(ag).on(lastUser("Your job: JOB"), say("done"))
	run, id := forkOne(t, ag, Config{}, "")
	v, err := ag.eng.runView(run)
	if err != nil {
		t.Fatal(err)
	}
	if ls := v["links"].([]map[string]any); len(ls) != 1 || ls[0]["fork"] != true {
		t.Errorf("the link: %v", ls)
	}
	fv, err := ag.eng.runView(id)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(fv["config"])
	var cfg struct {
		Fork *forkOrigin `json:"fork"`
	}
	if json.Unmarshal(raw, &cfg) != nil || cfg.Fork == nil || cfg.Fork.Run != run || cfg.Fork.Call != "f1" {
		t.Errorf("the fork's config: %+v", cfg.Fork)
	}
	msgs := fv["messages"].([]map[string]any)
	if at := cfg.Fork.Seq + 1; msgs[len(msgs)-2]["seq"] != at {
		t.Errorf("its own messages begin at #%d; its directive is #%v", at, msgs[len(msgs)-2]["seq"])
	}
	var tree struct {
		Nodes []struct {
			ID   int64
			Fork bool
		}
	}
	w := serve(handleRunTree, "GET", "/runs/x/tree", run, nil, "")
	if err := json.Unmarshal(w.Body.Bytes(), &tree); err != nil || len(tree.Nodes) != 2 || tree.Nodes[0].Fork || !tree.Nodes[1].Fork {
		t.Errorf("the tree: %s", w.Body)
	}
	if st := stepsOf(t, ag.db, run, "spawn"); len(st) != 1 || st[0]["fork"] != true {
		t.Errorf("the spawn step: %v", st)
	}
}

// A workflow's agent({fork: true}) is the workflow's child and a fork of
// the conversation that called it, at that call — whatever the
// conversation has said since.
func TestForkUnderAWorkflow(t *testing.T) {
	ag := newTestAgent(t, newTestDB(t))
	f := fakeOf(ag)
	f.on(lastUser("Your job: JOB"), say("done"))
	f.on(lastUser("run a workflow"), callTools(tc("n", "memory_set", `{"key":"k","value":"v"}`), tc("w1", "memory_get", `{"key":"k"}`))).once()
	run := newRun(t, ag, Config{Subagents: true}, "run a workflow")
	waitQuiet(t, ag)
	cfg, _ := ag.db.runConfig(run)
	var wf madeChild
	err := ag.eng.fenced(func(t *DB) error {
		id, err := t.createRunStamped("review", string(mustJSON(childConfig(cfg, ""))), run, statusWaiting, runStamp{Engine: engineWorkflow})
		wf.Run = id
		t.journal(run, "spawn", map[string]any{"runId": id, "toolCallId": "w1"})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	send(t, ag, run, "and something else since")
	waitQuiet(t, ag)
	w, _ := ag.db.getRun(wf.Run)
	wcfg, _ := ag.db.runConfig(wf.Run)
	var made madeChild
	if err := ag.eng.fenced(func(t *DB) error {
		var err error
		made, err = ag.eng.makeChild(t, w, run, wcfg, childSpec{Task: "JOB", Fork: true, Mode: "fg"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	waitQuiet(t, ag)
	first := f.callsFor(made.Run)[0]
	assertForkPrefix(t, "a workflow's fork", f.callsFor(run)[1], first, "w1")
	for _, m := range first.Msgs {
		if strings.Contains(asText(m.Content), "something else since") {
			t.Error("the fork holds what was said after the call")
		}
	}
	if got := resultIn(first, "w1"); got != forkHere {
		t.Errorf("the workflow's call reads %q", got)
	}
	k, _ := ag.db.getRun(made.Run)
	if o := ag.db.forkOf(made.Run); k.ParentID != wf.Run || k.Depth != 2 || o == nil || o.Run != run || o.Depth != 0 {
		t.Errorf("the fork: %+v, from %+v", k, o)
	}
}

// Where a fork is made: at the call that asks, wherever the conversation is
// by then; once that call was compacted, at its newest turn. Each call of
// the step is answered once.
func TestForkPoint(t *testing.T) {
	call := func(ids ...string) string {
		var cs []toolCall
		for _, id := range ids {
			cs = append(cs, tc(id, "memory_get", "{}"))
		}
		b, _ := json.Marshal(cs)
		return string(b)
	}
	live := []*Message{{Seq: 0, Role: "system"}, {Seq: 5, Role: "user"}, {Seq: 6, Role: "assistant", ToolCalls: call("a", "b")}, {Seq: 7, Role: "tool", ToolCallID: "a"},
		{Seq: 8, Role: "tool", ToolCallID: "b"}, {Seq: 9, Role: "assistant", Content: "so"}, {Seq: 10, Role: "user"}}
	for _, c := range []struct {
		call  string
		live  []*Message
		at    int
		calls int
	}{{"b", live, 2, 2}, {"gone", live, 5, 0}, {"", live, 5, 0}, {"b", live[:2], -1, 0}} {
		if at, calls := forkPoint(c.live, c.call); at != c.at || len(calls) != c.calls {
			t.Errorf("call %q: message %d with %d calls, want %d with %d", c.call, at, len(calls), c.at, c.calls)
		}
	}
	ag := newTestAgent(t, newTestDB(t))
	run, _ := ag.db.createRun("new", `{}`, 0)
	r, _ := ag.db.getRun(run)
	err := ag.eng.fenced(func(tx *DB) error {
		_, err := ag.eng.makeChild(tx, r, run, Config{}, childSpec{Task: "JOB", Fork: true, Mode: "bg"})
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "nothing to fork") {
		t.Errorf("a fork of nothing: %v", err)
	}
	if n := len(children(ag.db, run)); n != 0 {
		t.Errorf("it left %d runs", n)
	}
}

// A fork's own compaction: what it started with is folded in its own rows
// alone, its job stays pinned, and all of it can be read again.
func TestForkCompactsItsOwn(t *testing.T) {
	s := newForkScene(t, Config{Class: classInternal, Toolset: "private", Subagents: true})
	s.forkStep(t)
	db := s.ag.db
	id := forksOf(t, db, s.run)[0]
	theirs, _ := db.messages(s.run, true)
	s.f.on(func(r LLMRequest) bool { return r.Purpose == "compact" && r.Run == id }, say("OWN SUMMARY: argued for plan A.")).once()
	if _, _, err := s.ag.queue(id, inboxCompact, inboxBody{}, ""); err != nil {
		t.Fatal(err)
	}
	waitQuiet(t, s.ag)
	for i := range 4 { // its directive leaves the window too
		s.f.on(forRun(id, lastUser(fmt.Sprintf("more %d", i))), say("yes")).once()
		if _, _, err := s.ag.queue(id, inboxUser, inboxBody{Text: fmt.Sprintf("more %d", i), Source: "parent", From: s.run}, ""); err != nil {
			t.Fatal(err)
		}
		waitQuiet(t, s.ag)
	}
	s.f.on(func(r LLMRequest) bool { return r.Purpose == "compact" && r.Run == id }, say("OWN SUMMARY, again.")).once()
	if _, _, err := s.ag.queue(id, inboxCompact, inboxBody{}, ""); err != nil {
		t.Fatal(err)
	}
	waitQuiet(t, s.ag)
	s.f.on(forRun(id, lastUser("last")), say("yes")).once()
	if _, _, err := s.ag.queue(id, inboxUser, inboxBody{Text: "last", Source: "parent", From: s.run}, ""); err != nil {
		t.Fatal(err)
	}
	waitQuiet(t, s.ag)
	calls := s.f.callsFor(id)
	sys := systemOf(calls[len(calls)-1])
	for _, w := range []string{"OWN SUMMARY, again.", "compare the two plans", "You are a fork of this conversation, for this job alone; answer it once, for the conversation to read. Your job: JOB-ONE: argue for plan A"} {
		if !strings.Contains(sys, w) {
			t.Errorf("its system message lacks %q", w)
		}
	}
	if strings.Contains(sys, "they compared two plans") {
		t.Error("its parent's summary stands beside its own")
	}
	now, _ := db.messages(s.run, true)
	if r, _ := db.getRun(s.run); len(now) != len(theirs) || !strings.Contains(r.Summary, "they compared") {
		t.Error("the fork's compaction touched its parent")
	}
	fork, _ := db.getRun(id)
	out, err := s.ag.toolRecall(fork, map[string]any{"query": "delivery"})
	if err != nil || strings.Count(out, "what about delivery?") != 1 {
		t.Errorf("recall after it: %q %v", out, err)
	}
	if out, err := s.ag.toolMessageGet(fork, map[string]any{"seq": 1}); err != nil || !strings.Contains(out, "compare the two plans") {
		t.Errorf("message_get after it: %q %v", clip(out, 100), err)
	}
}

// In a non-secure conversation, driven over the shared database by its
// host's partition — and in that person's own.
func TestForkInAPartition(t *testing.T) {
	ag, _, tdb, _ := hostAgent(t)
	tr := tdb.runs
	f := fakeOf(ag)
	f.on(lastUser("Your job: JOB"), say("the fork's answer"))
	// (asked, not answered yet: by what the call holds, not the first two of them — one conversation's second call may come before the other's first)
	asked := func(r LLMRequest) bool { return lastUser("split it")(r) && r.Msgs[len(r.Msgs)-1].Role == "user" }
	f.on(asked, callTools(tc("n", "memory_set", `{"key":"k","value":"v"}`), forkCall("f1", "JOB", ""))).block("ready")
	hosted := hostedRun(t, tr, "bob", map[string]string{"alice": roleParticipant}, "user:alice", "split it")
	ag.hostSnapshot(t, tr, hosted)
	ensureHostEngine()
	own, err := ag.startRunOpts(runOpts{Title: "mine", Cfg: Config{System: "test agent", Subagents: true, Features: map[string]bool{"streaming": false}}, Text: "split it", Stamp: runStamp{Owner: "alice", Visibility: visPrivate, Origin: "chat"}})
	if err != nil {
		t.Fatal(err)
	}
	f.release("ready")
	for _, c := range []struct {
		what string
		db   *DB
		run  int64
	}{{"a hosted conversation's fork", tr, hosted}, {"a person's own", ag.db, own.ID}} {
		waitFor(t, c.what+"'s parent to go on", func() bool { return len(f.callsFor(c.run)) >= 2 })
		ids := forksOf(t, c.db, c.run)
		if len(ids) != 1 {
			t.Fatalf("%s: %d forks:\n%s", c.what, len(ids), transcript(c.db, c.run))
		}
		next := f.callsFor(c.run)[1]
		assertForkPrefix(t, c.what, next, f.callsFor(ids[0])[0], "f1")
		if got := resultIn(next, "f1"); !strings.Contains(got, "the fork's answer") {
			t.Errorf("%s answered %q", c.what, got)
		}
	}
}

// A sub-agent the conversation started before the fork isn't the fork's to
// wait for: refused, with where its answer goes.
func TestForkDoesNotReachItsParentsSubagents(t *testing.T) {
	ag := newTestAgent(t, newTestDB(t))
	f := fakeOf(ag)
	f.on(isSubagent, say("late")).block("sub")
	f.on(lastUser("start"), callTools(tc("s", "subagent_spawn", `{"task":"slow","wait":false}`), forkCall("f1", "JOB", ""))).once()
	f.on(lastUser("Your job: JOB"), func(r LLMRequest) (LLMReply, error) {
		var sub int64
		fmt.Sscanf(resultIn(r, "s"), "started subagent #%d", &sub)
		return callTools(tc("w", "subagent_wait", fmt.Sprintf(`{"ids":[%d]}`, sub)), tc("w2", "subagent_result", `{"id":999}`))(r)
	}).once()
	f.on(forkReq(lastIs("tool", "")), say("done"))
	run := newRun(t, ag, Config{Subagents: true}, "start")
	waitFor(t, "the fork's answer", func() bool { return len(f.callsFor(run)) == 2 })
	calls := f.callsFor(forksOf(t, ag.db, run)[0])
	if got := resultIn(calls[1], "w"); !strings.Contains(got, "is the conversation's you were forked from: its answer goes there") {
		t.Errorf("waiting for the parent's sub-agent: %q", got)
	}
	if got := resultIn(calls[1], "w2"); !strings.Contains(got, "no subagent #999") {
		t.Errorf("an id of nobody's: %q", got)
	}
	f.release("sub")
	waitQuiet(t, ag)
}

// A workspace agent's session, whose prompt is its profile's and ends with
// a live block: a fork of it is offered the same tools under the same
// words, and refused by its place. (Which tools a fork of one may use:
// ws_kids_test.go.)
func TestForkOfAWorkspaceSession(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	f := fakeOf(fx.ag)
	f.on(lastUser("Your job: JOB"), callTools(tc("p", "plan", `{"steps":[{"text":"x","kind":"reads","state":"todo"}]}`), tc("m", "workspace_map", `{}`))).once()
	f.on(forkReq(toolSaid("m", "")), say("forked"))
	f.on(forRun(s.Run, lastUser("look around")), callTools(tc("p1", "plan", `{"steps":[{"text":"Look","kind":"reads","state":"working"}]}`), tc("m1", "workspace_map", `{}`))).once()
	f.on(forRun(s.Run, toolSaid("m1", "")), say("Two tiles."))
	fx.say(t, s, "look around")
	fx.idle(t, s)
	waitQuiet(t, fx.ag)
	parent, _ := fx.ag.db.getRun(s.Run)
	cfg, _ := fx.ag.db.runConfig(s.Run)
	var made madeChild
	if err := fx.ag.eng.fenced(func(t *DB) error {
		var err error
		made, err = fx.ag.eng.makeChild(t, parent, s.Run, cfg, childSpec{Task: "JOB", Fork: true, Mode: "bg", StepCall: "m1"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the fork's answer", func() bool { return len(f.callsFor(made.Run)) == 2 })
	calls := f.callsFor(made.Run)
	said := assertForkPrefix(t, "a workspace session's fork", f.callsFor(s.Run)[1], calls[0], "m1")
	if !strings.Contains(said, `"name":"tile_create"`) || liveOf(calls[0]) == "" {
		t.Error("the fork's request lacks the session's tools or its live block")
	}
	if got := resultIn(calls[1], "p"); !strings.HasPrefix(got, "error: plan: ") || !strings.Contains(got, "the plan is the conversation's") {
		t.Errorf("the fork writes the plan: %q", got)
	}
	if got := resultIn(calls[1], "m"); strings.HasPrefix(got, "error: ") {
		t.Errorf("a fork can't look: %q", clip(got, 200))
	}
}
