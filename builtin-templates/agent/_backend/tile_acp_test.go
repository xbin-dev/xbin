package main

// tile_acp_test.go — xbin Agent end to end (D342): the real tileServe over
// pipes, xbind's own ACP client, the scripted model over HTTP.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
)

func TestTileACPTurn(t *testing.T) {
	tileTest(t)
	f := newTileFakeModel(t, func(r *tileReq) tileReply {
		return tileReply{Think: "Let me think about the greeting.", Text: "Hello! I am xbin Agent."}
	})
	env := tileTestEnv(t, f)
	cwd := t.TempDir()
	writeFile(t, filepath.Join(cwd, "AGENTS.md"), "Use tabs in this tile.")
	// xbind's door, as it hands it over (a stdio server: taken once the stdio transport is in)
	door := acp.MCPServer{Name: "xbin", Command: "/opt/xbin/bin/bx", Args: []string{"__agent-mcp", "--sock", "/tmp/xbin-door-s1/mcp.sock"}, Env: []acp.EnvVar{}}
	h, err := startTile(t, env, cwd, tileStart{mcp: []acp.MCPServer{door}})
	if err != nil {
		t.Fatal(err)
	}
	sid, loadable := h.c.Session()
	if !strings.HasPrefix(sid, "xa-") || !loadable {
		t.Fatalf("session %q loadable=%v", sid, loadable)
	}
	if _, err := os.Stat(filepath.Join(env.StateDir, sid+".db")); err != nil {
		t.Fatalf("the session's database: %v", err)
	}
	if h.c.Mode() != tileModeAuto {
		t.Fatalf("mode %q, want auto", h.c.Mode())
	}
	stop, from, end := h.prompt("hello there")
	if stop != "end_turn" {
		t.Fatalf("stop %q", stop)
	}
	if got := h.text(from, end, false); got != "Hello! I am xbin Agent." {
		t.Fatalf("agent text %q", got)
	}
	if got := h.text(from, end, true); got != "Let me think about the greeting." {
		t.Fatalf("thought %q", got)
	}
	// streamed: more than one chunk each
	if n := len(h.ofType(from, end, acp.EvMessageDelta)); n < 3 { // the echo and two halves
		t.Fatalf("%d message deltas: the answer didn't stream", n)
	}
	var usage map[string]any
	for _, st := range h.ofType(from, end+1, acp.EvStatus) {
		if u, ok := st["usage"].(map[string]any); ok {
			usage = u
		}
	}
	if usage == nil || usage["used"].(float64) < 500 || usage["size"].(float64) != 128000 {
		t.Fatalf("usage %v", usage)
	}
	// named by the titler the turn's end starts: before the prompt's
	// answer or after it, whichever is first (the answer waits for that
	// end's follow-up hooks, the titler's start among them)
	h.waitEvent(from, 10*time.Second, "the session's title", func(e acp.Event, d map[string]any) bool {
		return e.Type == acp.EvStatus && d["title"] == "A test conversation"
	})
	turns := f.calls("turn")
	r := turns[0]
	if r.Model != "m1" || !r.Stream {
		t.Fatalf("model %q stream %v", r.Model, r.Stream)
	}
	sys := r.system()
	for _, want := range []string{"You are xbin Agent", "# Environment", "apps/demo", cwd, "## " + filepath.Join(cwd, "AGENTS.md"), "Use tabs in this tile."} {
		if !strings.Contains(sys, want) {
			t.Errorf("the system prompt lacks %q", want)
		}
	}
	tools := strings.Join(r.Tools, ",")
	for _, want := range []string{"todo", "ask_user", "memory_set", "recall", "finish", "web_fetch", "yield",
		"read", "write", "edit", "ls", "glob", "grep", "bash", "bash_output", "bash_kill", "jobs",
		"subagent_spawn", "subagent_wait", "subagent_status", "subagent_result", "subagent_message", "subagent_cancel"} {
		if !strings.Contains(","+tools+",", ","+want+",") {
			t.Errorf("tool %s not offered (%s)", want, tools)
		}
	}
	for _, no := range []string{"xbin_call", "note", "schedule", "file_read", "repl_eval", "thread_list",
		"browser_check", "sandbox_upload", "sandbox_create", "preview_port"} {
		if strings.Contains(","+tools+",", ","+no+",") {
			t.Errorf("tool %s offered to a tile agent", no)
		}
	}
}

// TestTileACPPromptBeforeTurn: a prompt's follower reads the run still
// resting from before its turn; the engine then starts that turn and
// delivers the prompt's message before the follower acts on what it read.
// The prompt still ends with its turn, the answer inside it — it once
// ended at once ("end_turn", nothing said; TestTileACPLoadMidTurn's "1
// model calls" under load), the turn running on with no prompt open.
func TestTileACPPromptBeforeTurn(t *testing.T) {
	tileTest(t)
	answer := make(chan struct{})
	var answerOnce sync.Once
	let := func() { answerOnce.Do(func() { close(answer) }) }
	t.Cleanup(let)
	f := newTileFakeModel(t, func(r *tileReq) tileReply { return tileReply{Text: "back", Gate: answer} })
	env := tileTestEnv(t, f)
	start := make(chan struct{}) // the turn's actor waits here before its first pass
	var hold atomic.Bool
	tileOpened = func(ss *tileSession) {
		ss.eng.scope = func(int64) bool { // every run, as with none; first held while hold is set
			if hold.Load() {
				<-start
			}
			return true
		}
	}
	t.Cleanup(func() { tileOpened, tileTurnRead = nil, nil })
	h, err := startTile(t, env, t.TempDir(), tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	hold.Store(true)
	reads := 0
	tileTurnRead = func(ss *tileSession, run *Run, waiting bool) {
		reads++
		switch reads {
		case 1: // the run as it was before the turn; now the engine starts it
			if !resting(run.Status) {
				t.Errorf("the first read found the run %s: its actor ran", run.Status)
			}
			hold.Store(false)
			close(start)
			deadline := time.Now().Add(15 * time.Second)
			for len(f.calls("turn")) == 0 && time.Now().Before(deadline) {
				time.Sleep(5 * time.Millisecond) // the message is delivered before the model is called
			}
		case 2:
			let() // the follower read again: the model answers
		}
	}
	stop, from, end := h.prompt("hello")
	if got := h.text(from, end, false); stop != "end_turn" || got != "back" {
		t.Fatalf("the prompt ended %q with %q said in it (%d reads); events:\n%s", stop, got, reads, dumpEvents(h.events()[from:]))
	}
}

// TestTileACPTurnEndAfterItsWords: a turn that ends in words its end
// commits with the status — an error's "**The turn stopped.** …", the step
// cap's note card — answers its prompt only after those went out, also
// when the follower (runTurn) reads the resting run before the commit's
// follow-up hooks published them: here the step's publication is held, and
// the follower kicked, until the client has the turn's end or the follower
// waits for the hooks. Before, the prompt was answered first: the words
// came after the turn's end, outside it (TestTileACPOverflow's second
// prompt and TestTileACPStepCap's card, under load).
func TestTileACPTurnEndAfterItsWords(t *testing.T) {
	for _, c := range []struct {
		name, kind, word, stop string
		reply                  func(r *tileReq) tileReply
		said                   func(h *tileHarness, from, end int) bool
	}{
		{"error", "error", "prompt is too long", "end_turn", func(r *tileReq) tileReply {
			return tileReply{Status: 400, Body: `{"error":{"message":"prompt is too long: 300000 tokens > 200000 maximum"}}`}
		}, func(h *tileHarness, from, end int) bool {
			got := h.text(from, end, false)
			return strings.Contains(got, "The turn stopped.") && strings.Contains(got, "prompt is too long")
		}},
		{"cap", "note", "maxTurnSteps", "max_turn_requests", func(r *tileReq) tileReply {
			return tileReply{Calls: []tileFakeCall{fcall("", "memory_get", map[string]any{"key": "x", "summary": "Look"})}}
		}, func(h *tileHarness, from, end int) bool {
			for _, c := range h.ofType(from, end, acp.EvToolCall) {
				if strings.Contains(c["title"].(string), "maxTurnSteps") {
					return true
				}
			}
			return false
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			tileTest(t)
			f := newTileFakeModel(t, c.reply)
			var h *tileHarness
			var held atomic.Bool
			tileOpened = func(ss *tileSession) {
				tap := ss.eng.hub.tap
				ss.eng.hub.tap = func(ev *Event) {
					if st, ok := ev.Data.(*Step); ok && ev.Type == evStep && st.Kind == c.kind && strings.Contains(st.Detail, c.word) && held.CompareAndSwap(false, true) {
						ss.kickTurn() // the follower reads the run now: resting, these words not out yet
						deadline := time.Now().Add(20 * time.Second)
						for h.c.Status() != acp.StatusIdle && !ss.db.statusSettling(ss.root) && time.Now().Before(deadline) {
							time.Sleep(time.Millisecond)
						}
					}
					tap(ev)
				}
			}
			t.Cleanup(func() { tileOpened = nil })
			var err error
			h, err = startTile(t, tileTestEnv(t, f), t.TempDir(), tileStart{})
			if err != nil {
				t.Fatal(err)
			}
			stop, from, end := h.prompt("go")
			if stop != c.stop || !held.Load() || !c.said(h, from, end) {
				t.Fatalf("the prompt ended %q (held %v) without its words; events:\n%s", stop, held.Load(), dumpEvents(h.events()[from:]))
			}
		})
	}
}

func TestTileACPTodoAskTools(t *testing.T) {
	tileTest(t)
	f := newTileFakeModel(t, func(r *tileReq) tileReply {
		switch {
		case r.lastUser() == "blue" || r.lastUser() == "blue\nmaybe teal":
			return tileReply{Text: "Blue it is."}
		case strings.HasPrefix(r.lastTool(), "Plan saved") || r.lastTool() == "stored color":
			return tileReply{Calls: []tileFakeCall{fcall("c_ask", "ask_user", map[string]any{"question": "Which color?", "options": []string{"red", "blue"}, "summary": "Ask for the color"})}}
		}
		return tileReply{Text: "Planning.", Calls: []tileFakeCall{
			fcall("c_todo", "todo", map[string]any{"summary": "Plan the work", "items": []map[string]any{
				{"content": "Read the code", "status": "completed"},
				{"content": "Write the fix", "status": "in_progress", "activeForm": "Writing the fix"},
				{"content": "Run the tests", "status": "pending"}}}),
			fcall("c_mem", "memory_set", map[string]any{"key": "color", "value": "unknown", "summary": "Remember the color"}),
		}}
	})
	h, err := startTile(t, tileTestEnv(t, f), t.TempDir(), tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	from := len(h.events())
	if err := h.c.Send(context.Background(), "plan this"); err != nil {
		t.Fatal(err)
	}
	ev, _ := h.waitEvent(from, 20*time.Second, "the question", func(e acp.Event, _ map[string]any) bool { return e.Type == acp.EvElicitRequest })
	var q acp.Elicitation
	_ = json.Unmarshal(ev.Data, &q)
	if q.Message != "Which color?" || q.ToolCallID != "c_ask" || !strings.Contains(string(q.Schema), `"oneOf"`) || !strings.Contains(string(q.Schema), "_askUserQuestionCustomAnswer") {
		t.Fatalf("question %+v schema %s", q, q.Schema)
	}
	if err := h.c.RespondElicitation(q.EID, "accept", json.RawMessage(`{"answer":"blue","other":"maybe teal"}`), "user:t"); err != nil {
		t.Fatal(err)
	}
	stop, end := h.turnEnd(from)
	if stop != "end_turn" || !strings.Contains(h.text(from, end, false), "Blue it is.") {
		t.Fatalf("stop %q text %q", stop, h.text(from, end, false))
	}
	plans := h.ofType(from, end, acp.EvPlan)
	if len(plans) != 1 {
		t.Fatalf("%d plan events", len(plans))
	}
	entries := plans[0]["entries"].([]any)
	if len(entries) != 3 || entries[1].(map[string]any)["content"] != "Writing the fix" || entries[1].(map[string]any)["status"] != "in_progress" {
		t.Fatalf("plan entries %v", entries)
	}
	kinds := map[string]string{}
	for _, c := range h.ofType(from, end, acp.EvToolCall) {
		kinds[c["id"].(string)] = c["kind"].(string)
	}
	if kinds["c_todo"] != "think" || kinds["c_mem"] != "other" || kinds["c_ask"] != "other" {
		t.Fatalf("kinds %v", kinds)
	}
	done := map[string]string{}
	for _, u := range h.ofType(from, end, acp.EvToolUpdate) {
		if s, _ := u["status"].(string); s == "completed" || s == "failed" {
			done[u["id"].(string)] = s
		}
	}
	if done["c_todo"] != "completed" || done["c_mem"] != "completed" || done["c_ask"] != "completed" {
		t.Fatalf("tool results %v", done)
	}
	// the summary is the call's headline (rawInput.description)
	for _, c := range h.ofType(from, end, acp.EvToolCall) {
		if c["id"] == "c_mem" && c["rawInput"].(map[string]any)["description"] != "Remember the color" {
			t.Fatalf("rawInput %v", c["rawInput"])
		}
	}
	// the stored plan (one per session)
	h.close()
}

// touchTools are writing test tools: what they were called with.
func touchTools(t *testing.T) *[]string {
	var mu sync.Mutex
	var did []string
	mk := func(name string) tileExtraTool {
		return tileExtraTool{writes: true,
			spec: toolSpec{Type: "function", Function: funcDef{Name: name, Description: "test tool",
				Parameters: obj([]string{"what"}, map[string]any{"what": strProp("what")})}},
			run: func(ctx context.Context, args map[string]any) (string, error) {
				mu.Lock()
				defer mu.Unlock()
				did = append(did, name+" "+argStr(args, "what"))
				return name + "ed " + argStr(args, "what"), nil
			}}
	}
	tileExtraTools = append(tileExtraTools, mk("touch"), mk("poke"))
	return &did
}

func TestTileACPPermissions(t *testing.T) {
	tileTest(t)
	did := touchTools(t)
	f := newTileFakeModel(t, func(r *tileReq) tileReply {
		if res := r.lastTool(); res != "" {
			return tileReply{Text: "result: " + res}
		}
		verb, what, _ := strings.Cut(r.lastUser(), " ")
		return tileReply{Calls: []tileFakeCall{fcall("c_"+what, verb, map[string]any{"what": what, "summary": verb + " " + what})}}
	})
	h, err := startTile(t, tileTestEnv(t, f), t.TempDir(), tileStart{mode: tileModeAsk})
	if err != nil {
		t.Fatal(err)
	}
	if h.c.Mode() != tileModeAsk {
		t.Fatalf("mode %q", h.c.Mode())
	}
	answer := func(from int, decision string) {
		t.Helper()
		ev, _ := h.waitEvent(from, 20*time.Second, "a permission request", func(e acp.Event, _ map[string]any) bool { return e.Type == acp.EvPermissionRequest })
		var p struct {
			PID      string                 `json:"pid"`
			Options  []acp.PermissionOption `json:"options"`
			ToolCall acp.ToolCallRef        `json:"toolCall"`
		}
		_ = json.Unmarshal(ev.Data, &p)
		if len(p.Options) != 3 || p.Options[1].Kind != acp.AllowAlways || p.ToolCall.ID == "" {
			t.Fatalf("request %s", ev.Data)
		}
		res, err := h.perms.Resolve(p.PID, "", decision, "user:t")
		if err != nil {
			t.Fatal(err)
		}
		if err := h.c.RespondPermission(res); err != nil {
			t.Fatal(err)
		}
	}
	run := func(text, decision string) (string, int, int) {
		t.Helper()
		from := len(h.events())
		if err := h.c.Send(context.Background(), text); err != nil {
			t.Fatal(err)
		}
		if decision != "" {
			answer(from, decision)
		}
		stop, end := h.turnEnd(from)
		return stop, from, end
	}
	// allowed once
	if stop, from, end := run("touch a", acp.AllowOnce); stop != "end_turn" || h.text(from, end, false) != "result: touched a" {
		t.Fatalf("allow once: %q %q", stop, h.text(from, end, false))
	}
	// allowed for the session: the next touch doesn't ask
	run("touch b", acp.AllowAlways)
	_, from, end := run("touch c", "")
	if n := len(h.ofType(from, end, acp.EvPermissionRequest)); n != 0 {
		t.Fatalf("%d requests after allow for the session", n)
	}
	// rejected: a tool error the model reads, and the turn goes on
	stop, from, end := run("poke d", acp.RejectOnce)
	if stop != "end_turn" || !strings.HasPrefix(h.text(from, end, false), "result: error: the person rejected this call") {
		t.Fatalf("reject: %q %q", stop, h.text(from, end, false))
	}
	failed := false
	for _, u := range h.ofType(from, end, acp.EvToolUpdate) {
		failed = failed || (u["id"] == "c_d" && u["status"] == "failed")
	}
	if !failed {
		t.Fatalf("a rejected call isn't failed: %s", dumpEvents(h.events()[from:end]))
	}
	// mode auto: nothing asks
	if err := h.c.SetOption(context.Background(), "mode", tileModeAuto); err != nil {
		t.Fatal(err)
	}
	_, from, end = run("poke e", "")
	if n := len(h.ofType(from, end, acp.EvPermissionRequest)); n != 0 {
		t.Fatalf("%d requests in mode auto", n)
	}
	if got := strings.Join(*did, ","); got != "touch a,touch b,touch c,poke e" {
		t.Fatalf("ran %q", got)
	}
}

func TestTileACPCancel(t *testing.T) {
	tileTest(t)
	never := make(chan struct{})
	t.Cleanup(func() { close(never) })
	slowRan := make(chan struct{}, 1)
	tileExtraTools = append(tileExtraTools, tileExtraTool{
		spec: toolSpec{Type: "function", Function: funcDef{Name: "slow", Description: "test", Parameters: obj(nil, map[string]any{})}},
		run: func(ctx context.Context, _ map[string]any) (string, error) {
			tileToolOutput(ctx, "compiling…\n")
			slowRan <- struct{}{}
			<-ctx.Done()
			return "", ctx.Err()
		}})
	f := newTileFakeModel(t, func(r *tileReq) tileReply {
		switch {
		case r.lastUser() == "wait":
			return tileReply{Gate: never}
		case r.lastUser() == "slow" && r.lastTool() == "":
			return tileReply{Calls: []tileFakeCall{fcall("c_slow", "slow", map[string]any{"summary": "Build"})}}
		}
		return tileReply{Text: "fine"}
	})
	env, cwd := tileTestEnv(t, f), t.TempDir()
	h, err := startTile(t, env, cwd, tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	// mid model call
	from := len(h.events())
	if err := h.c.Send(context.Background(), "wait"); err != nil {
		t.Fatal(err)
	}
	tileWait(t, "the model call", func() bool { return len(f.calls("turn")) == 1 })
	if err := h.c.Cancel(); err != nil {
		t.Fatal(err)
	}
	if stop, _ := h.turnEnd(from); stop != "cancelled" {
		t.Fatalf("stop %q", stop)
	}
	if stop, _, _ := h.prompt("hi"); stop != "end_turn" {
		t.Fatalf("after a cancel: %q", stop)
	}
	// mid tool, with its output live
	from = len(h.events())
	if err := h.c.Send(context.Background(), "slow"); err != nil {
		t.Fatal(err)
	}
	<-slowRan
	h.waitEvent(from, 10*time.Second, "the command's live output", func(e acp.Event, d map[string]any) bool {
		return e.Type == acp.EvToolUpdate && d["id"] == "c_slow" && d["outputDelta"] == "compiling…\n"
	})
	if err := h.c.Cancel(); err != nil {
		t.Fatal(err)
	}
	if stop, _ := h.turnEnd(from); stop != "cancelled" {
		t.Fatalf("stop %q", stop)
	}
	if stop, _, _ := h.prompt("hi again"); stop != "end_turn" {
		t.Fatalf("after a cancel mid tool: %q", stop)
	}
	last := f.calls("turn")
	if r := last[len(last)-1]; !r.has("(interrupted by the owner)") {
		t.Fatalf("the interrupted call's result isn't in the transcript")
	}
	// the message after a stopped turn says so to the model, once and at its
	// place (a real model carried the stopped task on); the next one doesn't
	stoppedBefore := func(r *tileReq, text string) bool {
		for _, m := range r.Msgs {
			if s := stripReminder(msgText(m)); m["role"] == "user" && strings.HasSuffix(s, text) {
				return strings.HasPrefix(s, tileStoppedNote+"\n")
			}
		}
		t.Fatalf("no user message %q in the request", text)
		return false
	}
	if r := last[len(last)-1]; !stoppedBefore(r, "hi again") || !stoppedBefore(r, "hi") {
		t.Fatalf("the messages after a cancel don't carry xbin's note: %v", r.Msgs)
	}
	h.prompt("and now")
	last = f.calls("turn")
	if r := last[len(last)-1]; stoppedBefore(r, "and now") || !stoppedBefore(r, "hi again") {
		t.Fatalf("a message after a turn that ended by itself carries the note, or the earlier one lost it: %v", r.Msgs)
	}
	// the person's own words, as a resumed session replays them
	sid, _ := h.c.Session()
	h.close()
	h2, err := startTile(t, env, cwd, tileStart{resume: sid})
	if err != nil {
		t.Fatal(err)
	}
	var said []string
	for _, e := range h2.events() {
		var d map[string]any
		_ = json.Unmarshal(e.Data, &d)
		if e.Type == acp.EvMessageDelta && d["role"] == "user" {
			s, _ := d["text"].(string)
			said = append(said, s)
		}
	}
	if txt := strings.Join(said, "|"); !strings.Contains(txt, "hi again") || strings.Contains(txt, "xbin:") {
		t.Fatalf("the replayed prompts: %q", txt)
	}
}

func TestTileACPSteer(t *testing.T) {
	tileTest(t)
	gate := make(chan struct{})
	f := newTileFakeModel(t, func(r *tileReq) tileReply {
		if r.lastUser() == "also check the tests" {
			return tileReply{Text: " Checked the tests too."}
		}
		return tileReply{Text: "First answer.", Gate: gate}
	})
	h, err := startTile(t, tileTestEnv(t, f), t.TempDir(), tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	from := len(h.events())
	if err := h.c.Send(context.Background(), "start"); err != nil {
		t.Fatal(err)
	}
	tileWait(t, "the model call", func() bool { return len(f.calls("turn")) == 1 })
	out, err := h.c.Steer(context.Background(), acp.Prompt{Text: "also check the tests"})
	if err != nil || out != acp.SteerInjected {
		t.Fatalf("steer: %q %v", out, err)
	}
	close(gate)
	stop, end := h.turnEnd(from)
	if stop != "end_turn" || h.text(from, end, false) != "First answer. Checked the tests too." {
		t.Fatalf("stop %q text %q", stop, h.text(from, end, false))
	}
	steered := false
	for _, d := range h.ofType(from, end, acp.EvMessageDelta) {
		steered = steered || (d["steered"] == true && d["text"] == "also check the tests")
	}
	if !steered {
		t.Fatal("no steered echo")
	}
	// no turn running: handed back
	if out, err := h.c.Steer(context.Background(), acp.Prompt{Text: "late"}); err != nil || out != acp.SteerPromptRequired {
		t.Fatalf("steer with no turn: %q %v", out, err)
	}
}

func TestTileACPModelEffortError(t *testing.T) {
	tileTest(t)
	f := newTileFakeModel(t, func(r *tileReq) tileReply {
		if r.lastUser() == "fail" {
			return tileReply{Status: 400, Body: `{"error":{"message":"the provider refused: bad thing in the request"}}`}
		}
		return tileReply{Text: "fine"}
	})
	h, err := startTile(t, tileTestEnv(t, f), t.TempDir(), tileStart{options: map[string]string{"model": "m2"}})
	if err != nil {
		t.Fatal(err)
	}
	h.prompt("one")
	if m := f.calls("turn")[0].Model; m != "m2" {
		t.Fatalf("model %q, want m2", m)
	}
	if err := h.c.SetOption(context.Background(), "model", "m1"); err != nil {
		t.Fatal(err)
	}
	if err := h.c.SetOption(context.Background(), "effort", "high"); err != nil {
		t.Fatal(err)
	}
	if err := h.c.SetOption(context.Background(), "model", "nope"); err == nil {
		t.Fatal("a model the connector doesn't offer was taken")
	}
	h.prompt("two")
	calls := f.calls("turn")
	if r := calls[len(calls)-1]; r.Model != "m1" || r.Effort != "high" {
		t.Fatalf("model %q effort %q", r.Model, r.Effort)
	}
	stop, from, end := h.prompt("fail")
	text := h.text(from, end, false)
	if stop != "end_turn" || !strings.Contains(text, "The turn stopped.") || !strings.Contains(text, "bad thing in the request") ||
		!strings.Contains(text, "refused the request (400: ") || strings.ContainsAny(text, "{}") {
		t.Fatalf("stop %q text %q", stop, text)
	}
	if st := h.c.Status(); st != acp.StatusIdle {
		t.Fatalf("status after an error %q: the session must go on", st)
	}
	if stop, _, _ := h.prompt("again"); stop != "end_turn" {
		t.Fatalf("after an error: %q", stop)
	}
}

func TestTileACPNoModel(t *testing.T) {
	tileTest(t)
	env := tileTestEnv(t, nil)
	_, err := startTile(t, env, t.TempDir(), tileStart{})
	if err == nil || !strings.Contains(err.Error(), "no model to work with") {
		t.Fatalf("start with no connector: %v", err)
	}
	// a connector with no model to offer
	f := newTileFakeModel(t, nil)
	env = tileTestEnv(t, f)
	env.LLMModels = []acp.ConnectorModel{}
	if _, err := startTile(t, env, t.TempDir(), tileStart{}); err == nil || !strings.Contains(err.Error(), "no model to work with") {
		t.Fatalf("start with no models: %v", err)
	}
}

func tileWait(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("no %s within 15s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
