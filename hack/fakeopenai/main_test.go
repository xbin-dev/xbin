package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// The coding-agent keywords (D147 §7.2) win over the words they hold
// ("steer", "fan out"), and follow the conversation: the spawn's answer
// line, three background coding agents, the newest one steered.
func TestHarnessKeywords(t *testing.T) {
	user := func(s string) turn { return turn{Role: "user", Text: s} }
	tool := func(name, s string) turn { return turn{Role: "tool", Tool: name, Text: s} }

	p := script([]turn{user("harness spawn")}, "")
	if len(p.Calls) != 1 || p.Calls[0].Name != "subagent_spawn" || p.Calls[0].Args["harness"] != "fake" || p.Calls[0].Args["task"] != "perm" ||
		p.Calls[0].Args["label"] != "fake coder" || p.Calls[0].Args["wait"] != nil {
		t.Fatalf("harness spawn: %+v", p)
	}
	p = script([]turn{user("harness spawn"), {Role: "assistant"}, tool("subagent_spawn", "--- #7 fake coder (done) ---\nlisted\nmore")}, "")
	if p.Text != "The coding agent said: listed" {
		t.Fatalf("harness spawn's answer: %q", p.Text)
	}

	p = script([]turn{user("Harness fan out please")}, "")
	var tasks []string
	for _, c := range p.Calls {
		if c.Name != "subagent_spawn" || c.Args["harness"] != "fake" || c.Args["wait"] != false {
			t.Fatalf("harness fan out: %+v", c)
		}
		tasks = append(tasks, c.Args["task"].(string))
	}
	if strings.Join(tasks, ",") != "perm,slow,todo" {
		t.Fatalf("harness fan out's tasks: %v", tasks)
	}
	if p = script([]turn{user("harness fan out"), {Role: "assistant"}, tool("subagent_spawn", "started coding agent #9 …")}, ""); p.Text != "Started three coding agents." {
		t.Fatalf("harness fan out's answer: %q", p.Text)
	}

	conv := []turn{user("harness fan out"), {Role: "assistant"},
		tool("subagent_spawn", "started coding agent #9 (Fake agent (tests)) in the background"),
		tool("subagent_spawn", "started coding agent #11 (Fake agent (tests)) in the background"),
		tool("subagent_spawn", "started coding agent #10 (Fake agent (tests)) in the background"),
		{Role: "assistant", Text: "Started three coding agents."}, user("harness steer")}
	p = script(conv, "")
	if len(p.Calls) != 1 || p.Calls[0].Name != "subagent_message" || p.Calls[0].Args["id"] != 11 || p.Calls[0].Args["text"] != "steer: use tabs" {
		t.Fatalf("harness steer: %+v", p)
	}
	if p = script(append(conv, turn{Role: "assistant"}, tool("subagent_message", "steered into #11's running turn")), ""); p.Text != "Steered it." {
		t.Fatalf("harness steer's answer: %q", p.Text)
	}
	// the plain words still play theirs
	if p = script([]turn{user("steer: faster")}, ""); !strings.HasPrefix(p.Text, "Got your steer") {
		t.Fatalf("steer: %q", p.Text)
	}
}

// A coding CLI's turn (coder.go): the shell tool the request offers, then
// the tool's output read back; the template's own turns are untouched.
func TestCoderKeyword(t *testing.T) {
	user := func(s string) turn { return turn{Role: "user", Text: s} }
	for tools, want := range map[string]string{"read,bash,edit": "bash", "shell,apply_patch": "shell", "exec_command": "exec_command", "local_shell": "local_shell"} {
		p := pick([]turn{user("Please shell echo now")}, "You are a coding agent", strings.Split(tools, ","))
		if len(p.Calls) != 1 || p.Calls[0].Name != want {
			t.Fatalf("tools %s: %+v", tools, p)
		}
	}
	if p := pick([]turn{user("shell echo")}, "", []string{"note"}); p.Text != "No shell tool offered." {
		t.Fatalf("no shell tool: %+v", p)
	}
	conv := []turn{user("shell echo"), {Role: "assistant"}, {Role: "tool", Tool: "bash", Text: "<stdout>\nconnector-tool-ok\n</stdout>"}}
	if p := pick(conv, "", []string{"bash"}); p.Text != "Shell said: connector-tool-ok" {
		t.Fatalf("the answer: %q", p.Text)
	}
	if p := pick([]turn{user("hello")}, "", []string{"bash"}); p.Text != "Hello from the fake model." {
		t.Fatalf("hello: %+v", p)
	}
	// the door's xbin_docs, whatever the agent calls it (D343)
	for _, name := range []string{"mcp__xbin__xbin_docs", "xbin_xbin_docs", "mcp_xbin_xbin_docs_1a2b3c4d"} {
		if p := pick([]turn{user("call xbin docs")}, "", []string{"bash", name}); len(p.Calls) != 1 || p.Calls[0].Name != name {
			t.Fatalf("xbin docs as %s: %+v", name, p)
		}
	}
	if p := pick([]turn{user("xbin docs"), {Role: "assistant"}, {Role: "tool", Text: "16 page(s) hold all of\nmore"}}, "", nil); p.Text != "Docs said: 16 page(s) hold all of" {
		t.Fatalf("the docs answer: %q", p.Text)
	}
	// Codex heads an MCP tool's output with its wall time
	if p := pick([]turn{user("xbin docs"), {Role: "assistant"}, {Role: "tool", Text: "Wall time: 0.0261 seconds\nOutput:17 page(s) hold all of\nmore"}}, "", nil); p.Text != "Docs said: 17 page(s) hold all of" {
		t.Fatalf("the docs answer through Codex: %q", p.Text)
	}
	if p := pick([]turn{user("xbin docs")}, "", []string{"bash", "execute"}); len(p.Calls) != 1 || p.Calls[0].Name != "execute" ||
		!strings.Contains(fmt.Sprint(p.Calls[0].Args), `tools["xbin"]["xbin_docs"]`) {
		t.Fatalf("through execute: %+v", p)
	}
	if p := pick([]turn{user("xbin docs")}, "", []string{"bash"}); p.Text != "No xbin_docs tool offered: bash" {
		t.Fatalf("no docs tool: %q", p.Text)
	}
	// a title request that quotes the message is still a title
	if p := pick([]turn{user("First message:\nshell echo")}, "Name this conversation", []string{"bash"}); !strings.HasPrefix(p.Text, "Titled") {
		t.Fatalf("title: %+v", p)
	}
}

// A "ws:" line of a person's message is a script of tool calls (ws.go):
// one a request, in order, then a summary of what each answered.
func TestWsScript(t *testing.T) {
	msg := "[context your person attached to this message: the tile \"Orders\" (apps/orders)]\nws: workspace_map ;; tile_call {\"tile\":\"apps/Orders\",\"method\":\"GET\",\"path\":\"/Note\"}"
	conv := []turn{{Role: "user", Text: "hello"}, {Role: "assistant", Text: "Hello"}, {Role: "user", Text: msg}}
	p := script(conv, "")
	if len(p.Calls) != 1 || p.Calls[0].Name != "workspace_map" || len(p.Calls[0].Args) != 0 {
		t.Fatalf("the first step: %+v", p)
	}
	conv = append(conv, turn{Role: "tool", Tool: "workspace_map", Text: "5 tiles\nmore"})
	p = script(conv, "")
	if len(p.Calls) != 1 || p.Calls[0].Name != "tile_call" || p.Calls[0].Args["tile"] != "apps/Orders" || p.Calls[0].Args["path"] != "/Note" {
		t.Fatalf("the second step (arguments keep their case): %+v", p)
	}
	conv = append(conv, turn{Role: "tool", Tool: "tile_call", Text: "200 note=first"})
	if p = script(conv, ""); len(p.Calls) != 0 || p.Text != "Done: 5 tiles | 200 note=first" {
		t.Fatalf("the summary: %+v", p)
	}
	// a later message that is no script is answered as any other
	conv = append(conv, turn{Role: "assistant", Text: p.Text}, turn{Role: "user", Text: "[workspace updates] a request was approved"})
	if p = script(conv, ""); len(p.Calls) != 0 || !strings.HasPrefix(p.Text, "ok: ") {
		t.Fatalf("a message after the script: %+v", p)
	}
	// the agent's own message landing after the script — at the turn's first
	// step boundary, or between two steps — doesn't end it
	mid := []turn{{Role: "user", Text: "ws: tile_agents ;; workspace_map"}, {Role: "user", Text: "[workspace updates] a tile agent waits"}}
	if p = script(mid, ""); len(p.Calls) != 1 || p.Calls[0].Name != "tile_agents" {
		t.Fatalf("a script with the agent's updates after it: %+v", p)
	}
	mid = append(mid, turn{Role: "tool", Tool: "tile_agents", Text: "none"}, turn{Role: "user", Text: "[workspace updates] it ended its turn"})
	if p = script(mid, ""); len(p.Calls) != 1 || p.Calls[0].Name != "workspace_map" {
		t.Fatalf("updates between two steps: %+v", p)
	}
	mid = append(mid, turn{Role: "tool", Tool: "workspace_map", Text: "5 tiles"})
	if p = script(mid, ""); p.Text != "Done: none | 5 tiles" {
		t.Fatalf("the summary past the updates: %+v", p)
	}
	if p = script([]turn{{Role: "user", Text: "ws: tile_call {not json"}}, ""); len(p.Calls) != 1 || p.Calls[0].Name != "invalid_ws_script" {
		t.Fatalf("a script that doesn't parse: %+v", p)
	}
}

// A "wait" step ends the turn until xbin's update arrives — with the words
// the step names, when it names some — and the script goes on from there.
func TestWsScriptWait(t *testing.T) {
	user := func(s string) turn { return turn{Role: "user", Text: s} }
	tool := func(name, s string) turn { return turn{Role: "tool", Tool: name, Text: s} }
	update := func(s string) turn {
		return user(wsUpdatesLead + " — xbin and tile agents reporting, not your person]\n" + s)
	}
	conv := []turn{user(`ws: tile_create {"template":"starter","name":"Dice"} ;; wait now exists ;; workspace_map`)}
	if p := script(conv, ""); len(p.Calls) != 1 || p.Calls[0].Name != "tile_create" {
		t.Fatalf("the first step: %+v", p)
	}
	conv = append(conv, turn{Role: "assistant"}, tool("tile_create", "Pending — request 1 (create the tile) waits for your person's decision in xbin."))
	if p := script(conv, ""); p.Text != wsWaitWords || len(p.Calls) != 0 {
		t.Fatalf("at the wait: %+v", p)
	}
	conv = append(conv, turn{Role: "assistant", Text: wsWaitWords}, update("Tile agent #1 ended its turn."))
	if p := script(conv, ""); p.Text != wsWaitWords {
		t.Fatalf("an update without the words ends no wait: %+v", p)
	}
	conv = append(conv, turn{Role: "assistant", Text: wsWaitWords}, update("approved by your person — the tile apps/dice now exists, made from starter."))
	if p := script(conv, ""); len(p.Calls) != 1 || p.Calls[0].Name != "workspace_map" {
		t.Fatalf("after the update: %+v", p)
	}
	conv = append(conv, turn{Role: "assistant"}, tool("workspace_map", "This session: 3 tiles"))
	if p := script(conv, ""); p.Text != wsDone+wsPendingWords+" | This session: 3 tiles" {
		t.Fatalf("the summary: %q", p.Text)
	}
}

// A "sleep <ms>" step takes no turn of its own: the model's next answer —
// the next call, or the summary — comes that much later (the approvalDock
// pass: a turn still running after it filed a request).
func TestWsScriptSleep(t *testing.T) {
	user := func(s string) turn { return turn{Role: "user", Text: s} }
	tool := func(name, s string) turn { return turn{Role: "tool", Tool: name, Text: s} }
	conv := []turn{user(`ws: sleep 200 ;; tile_call {"tile":"apps/x","method":"PUT","path":"/note"} ;; sleep 3000 ;; sleep 500 ;; workspace_map ;; sleep 1500`)}
	if p := script(conv, ""); len(p.Calls) != 1 || p.Calls[0].Name != "tile_call" || p.Delay != 200*time.Millisecond {
		t.Fatalf("the first call, after its sleep: %+v", p)
	}
	conv = append(conv, turn{Role: "assistant"}, tool("tile_call", "Pending — request 1 waits for your person's decision in xbin."))
	if p := script(conv, ""); len(p.Calls) != 1 || p.Calls[0].Name != "workspace_map" || p.Delay != 3500*time.Millisecond {
		t.Fatalf("the next call, the sleeps before it added: %+v", p)
	}
	conv = append(conv, turn{Role: "assistant"}, tool("workspace_map", "This session: 3 tiles"))
	if p := script(conv, ""); p.Text != wsDone+wsPendingWords+" | This session: 3 tiles" || p.Delay != 1500*time.Millisecond {
		t.Fatalf("the summary, late: %+v", p)
	}
	for _, bad := range []string{"ws: sleep", "ws: sleep x", "ws: sleep -1", "ws: sleep 60001"} {
		if p := script([]turn{user(bad)}, ""); len(p.Calls) != 1 || p.Calls[0].Name != "invalid_ws_script" {
			t.Fatalf("%q: %+v", bad, p)
		}
	}
}

// What the model writes beside a call and before it, and the script's own last words (D425: a turn shaped as a real
// model's): they stand in the plan, never in the tool's arguments, and the script is over once its answer is said.
func TestWsScriptSay(t *testing.T) {
	conv := []turn{{Role: "user", Text: `ws: note {"text":"a","$think":"Where to start?","$say":"I'll note it."} ;; answer {"text":"Noted."}`}}
	p, ok := wsScript(conv)
	if !ok || p.Text != "I'll note it." || strings.Join(p.Thinking, "") != "Where to start?" || len(p.Calls) != 1 || len(p.Calls[0].Args) != 1 {
		t.Fatalf("a call with words beside it: %+v %v", p, ok)
	}
	conv = append(conv, turn{Role: "assistant", Text: "I'll note it."}, turn{Role: "tool", Tool: "note", Text: "noted"})
	if p, ok = wsScript(conv); !ok || p.Text != "Noted." || len(p.Calls) != 0 {
		t.Fatalf("the answer: %+v %v", p, ok)
	}
	if p, ok = wsScript(append(conv, turn{Role: "assistant", Text: "Noted."}, turn{Role: "user", Text: "thanks"})); ok {
		t.Fatalf("over once it is said: %+v", p)
	}
}

// "$filed" in a step's arguments is what the script filed last — a
// request's number, a change set's id — and "$filed<N>" the Nth: a turn that
// files and then withdraws or replaces what it filed (earlyApproval, D381).
func TestWsScriptFiled(t *testing.T) {
	user := func(s string) turn { return turn{Role: "user", Text: s} }
	tool := func(name, s string) turn { return turn{Role: "tool", Tool: name, Text: s} }
	const cs = "0123456789abcdef01234567"
	conv := []turn{user(`ws: request_withdraw {"request":"$filed"} ;; plan_propose {"title":"P"} ;; tile_call {"tile":"apps/x"} ;; plan_propose {"title":"Q","replaces":"$filed1"} ;; request_withdraw {"request":"$filed"} ;; x {"a":"$filed9","b":"$filedx","c":1}`)}
	if p := script(conv, ""); len(p.Calls) != 1 || p.Calls[0].Args["request"] != "$filed" {
		t.Fatalf("nothing filed yet: it stays as it is: %+v", p)
	}
	conv = append(conv, turn{Role: "assistant"}, tool("request_withdraw", "error: no such request"))
	conv = append(conv, turn{Role: "assistant"}, tool("plan_propose", "Change set "+cs+` — "P": proposed.`+"\n1. [tile.create] Create the tile"))
	conv = append(conv, turn{Role: "assistant"}, tool("tile_call", "Pending — request 7 (PUT /note on apps/x) waits for your person's decision in xbin."))
	p := script(conv, "")
	if len(p.Calls) != 1 || p.Calls[0].Name != "plan_propose" || p.Calls[0].Args["replaces"] != cs || p.Calls[0].Args["title"] != "Q" {
		t.Fatalf("$filed1: the change set filed first: %+v", p)
	}
	conv = append(conv, turn{Role: "assistant"}, tool("plan_propose", "Change set fedcba9876543210fedcba98 — \"Q\": proposed."))
	if p = script(conv, ""); len(p.Calls) != 1 || p.Calls[0].Args["request"] != "fedcba9876543210fedcba98" {
		t.Fatalf("$filed: the newest: %+v", p)
	}
	conv = append(conv, turn{Role: "assistant"}, tool("request_withdraw", "Withdrawn."))
	if p = script(conv, ""); len(p.Calls) != 1 || p.Calls[0].Args["a"] != "$filed9" || p.Calls[0].Args["b"] != "$filedx" || p.Calls[0].Args["c"] != float64(1) {
		t.Fatalf("what names nothing filed stays: %+v", p)
	}
	// the request's number, not the change set, when the newest is a request
	two := []turn{user(`ws: tile_call {} ;; request_withdraw {"request":"$filed"}`), {Role: "assistant"}, tool("tile_call", "Pending — request 12 (x) waits.")}
	if p = script(two, ""); len(p.Calls) != 1 || p.Calls[0].Args["request"] != "12" {
		t.Fatalf("a request's number: %+v", p)
	}
}

// Calls joined by " ++ " are one step, made in one request (several
// approvals waiting at once, D372's real-model rehearsal); a "~part" name is
// the offered tool holding part; escaped separators inside an argument stay
// the argument's.
func TestWsScriptStepOfSeveralCalls(t *testing.T) {
	user := func(s string) turn { return turn{Role: "user", Text: s} }
	tool := func(name, s string) turn { return turn{Role: "tool", Tool: name, Text: s} }
	conv := []turn{user(`ws: bash {"command":"./a.sh"} ++ bash {"command":"./a.sh"} ++ write {"path":"n.txt","content":"x\u003b\u003b y \u002b\u002b z"} ;; ~agent_spawn {"task":"t"}`)}
	p := pick(conv, "", []string{"bash", "write", "mcp_xbin_agent_spawn_1a2b", "mcp_xbin_agent_list_3c4d"})
	if len(p.Calls) != 3 || p.Calls[0].Name != "bash" || p.Calls[1].Name != "bash" || p.Calls[2].Name != "write" || p.Calls[2].Args["content"] != "x;; y ++ z" {
		t.Fatalf("the step of three calls: %+v", p)
	}
	conv = append(conv, turn{Role: "assistant"}, tool("bash", "pass"), tool("bash", "fail"), tool("write", "wrote n.txt"))
	if p = pick(conv, "", []string{"bash", "mcp_xbin_agent_spawn_1a2b"}); len(p.Calls) != 1 || p.Calls[0].Name != "mcp_xbin_agent_spawn_1a2b" || p.Calls[0].Args["task"] != "t" {
		t.Fatalf("the next step, its tool named as offered: %+v", p)
	}
	conv = append(conv, turn{Role: "assistant"}, tool("mcp_xbin_agent_spawn_1a2b", "started"))
	if p = pick(conv, "", nil); p.Text != "Done: pass | fail | wrote n.txt | started" {
		t.Fatalf("the summary: %+v", p)
	}
	if p = pick([]turn{user("ws: ~nothing_like_it {}")}, "", []string{"bash"}); len(p.Calls) != 1 || p.Calls[0].Name != "~nothing_like_it" {
		t.Fatalf("a name no offered tool holds stays as it is: %+v", p)
	}
	for _, bad := range []string{"ws: bash {} ++ sleep 10", "ws: wait x ++ bash {}", "ws: bash {} ++ bash {not json"} {
		if p := script([]turn{user(bad)}, ""); len(p.Calls) != 1 || p.Calls[0].Name != "invalid_ws_script" {
			t.Fatalf("%q: %+v", bad, p)
		}
	}
}

// A "leak" step writes the next call out as text (DSML) and calls nothing;
// xbin's word on it moves the script on to the call itself.
func TestWsScriptLeak(t *testing.T) {
	user := func(s string) turn { return turn{Role: "user", Text: s} }
	conv := []turn{user(`ws: leak ;; note {"text":"x"}`)}
	p := script(conv, "")
	if len(p.Calls) != 0 || !strings.Contains(p.Text, "<｜DSML｜ invoke name=\"note\">") || !strings.Contains(p.Text, `{"text":"x"}`) {
		t.Fatalf("the leak: %+v", p)
	}
	conv = append(conv, user(wsLeakTold+". It held a tool call written out as text …]"))
	if p = script(conv, ""); len(p.Calls) != 1 || p.Calls[0].Name != "note" {
		t.Fatalf("after xbin's word: %+v", p)
	}
	// a later call's history keeps no word of xbin's (it is the retry's alone): the call's result moves past the leak
	later := []turn{user(`ws: leak ;; note {"text":"x"} ;; note {"text":"y"}`), {Role: "assistant"}, {Role: "tool", Tool: "note", Text: "noted"}}
	if p = script(later, ""); len(p.Calls) != 1 || p.Calls[0].Args["text"] != "y" {
		t.Fatalf("a later call, without xbin's word in its history: %+v", p)
	}
	twice := []turn{user(`ws: leak twice ;; note {}`), user(wsLeakTold + " …]")}
	if p = script(twice, ""); len(p.Calls) != 0 || !strings.Contains(p.Text, "DSML") {
		t.Fatalf("a second leak: %+v", p)
	}
}

// The editor assistant's keyword (assist.go, D287) reads main.go, proposes
// the edit, then says what it proposed — or that the edit didn't apply —
// and only for a request that offers its tools.
func TestAssistKeyword(t *testing.T) {
	user := func(s string) turn { return turn{Role: "user", Text: s} }
	tool := func(name, s string) turn { return turn{Role: "tool", Tool: name, Text: s} }
	tools := []string{"list_files", "read_file", "edit_file", "create_file"}
	msg := "<editor>\nTile: apps/x\n</editor>\n\nSay hi instead of hello"
	p := pick([]turn{user(msg)}, "", tools)
	if len(p.Calls) != 1 || p.Calls[0].Name != "read_file" || p.Calls[0].Args["path"] != "main.go" {
		t.Fatalf("first step: %+v", p)
	}
	p = pick([]turn{user(msg), {Role: "assistant"}, tool("read_file", `<file path="main.go">`)}, "", tools)
	if len(p.Calls) != 1 || p.Calls[0].Name != "edit_file" || p.Calls[0].Args["old_text"] != `println("Hello")` || p.Calls[0].Args["new_text"] != `println("Hi")` {
		t.Fatalf("second step: %+v", p)
	}
	p = pick([]turn{user(msg), {Role: "assistant"}, tool("read_file", "x"), {Role: "assistant"}, tool("edit_file", "Proposed an edit to main.go (+1 −1).")}, "", tools)
	if !strings.HasPrefix(p.Text, "I proposed the change in `main.go`") || len(p.Calls) != 0 {
		t.Fatalf("the answer: %+v", p)
	}
	p = pick([]turn{user(msg), {Role: "assistant"}, tool("read_file", "x"), {Role: "assistant"}, tool("edit_file", "Error: old_text was not found in main.go.\nmore")}, "", tools)
	if p.Text != "The edit didn't apply: Error: old_text was not found in main.go." {
		t.Fatalf("a failed edit's answer: %q", p.Text)
	}
	if p = pick([]turn{user(msg)}, "", nil); len(p.Calls) != 0 {
		t.Fatalf("without the assistant's tools: %+v", p)
	}
	if p = pick([]turn{user("ws: list_files {}\nsay hi instead")}, "", tools); len(p.Calls) != 1 || p.Calls[0].Name != "list_files" {
		t.Fatalf("a ws: line answers first: %+v", p)
	}
}

// The "tile build fix" turn (coder.go): tile_build, an edit after its
// failure, tile_build again, then both answers read back.
func TestBuildFixKeyword(t *testing.T) {
	user := turn{Role: "user", Text: "tile build fix"}
	tools := []string{"edit", "mcp_xbin_tile_build_1a2b3c4d"}
	if p := pick([]turn{user}, "", tools); len(p.Calls) != 1 || p.Calls[0].Name != tools[1] {
		t.Fatalf("the first step: %+v", p)
	}
	failed := turn{Role: "tool", Tool: tools[1], Text: "The build of apps/xb failed (phase build): no generation serves.\n./main.go:10:18: cannot use \"not an int\"\nFix it"}
	conv := []turn{user, {Role: "assistant"}, failed}
	if p := pick(conv, "", tools); len(p.Calls) != 1 || p.Calls[0].Name != "edit" || p.Calls[0].Args["new_string"] != "42" {
		t.Fatalf("after the failed build: %+v", p)
	}
	conv = append(conv, turn{Role: "assistant"}, turn{Role: "tool", Tool: "edit", Text: "Edited backend/main.go"})
	if p := pick(conv, "", tools); len(p.Calls) != 1 || p.Calls[0].Name != tools[1] {
		t.Fatalf("after the edit: %+v", p)
	}
	conv = append(conv, turn{Role: "assistant"}, turn{Role: "tool", Tool: tools[1], Text: "Built and reloaded apps/xb: generation 1 serves now (2s)."})
	want := "First build: The build of apps/xb failed (phase build): no generation serves.\nCompiler: ./main.go:10:18: cannot use \"not an int\"\nSecond build: Built and reloaded apps/xb: generation 1 serves now (2s)."
	if p := pick(conv, "", tools); p.Text != want {
		t.Fatalf("the answer: %q", p.Text)
	}
	if p := pick([]turn{user}, "", []string{"edit"}); p.Text != "No tile_build tool offered: edit" {
		t.Fatalf("no tile_build: %+v", p)
	}
}

// D369: icon check says what the session's prompt told it of its tile's
// icon.
func TestIconCheckScript(t *testing.T) {
	user := turn{Role: "user", Text: "icon check"}
	if p := script([]turn{user}, "# MCP servers\n## xbin\nThis server is xbind's own.\n\nThis tile has no icon of its own yet: the shell shows a grey plate with the letter P, which reads as not finished. Every tile has an icon."); p.Text != "Told: no icon: the shell shows a grey plate with the letter P, which reads as not finished." {
		t.Fatalf("told: %+v", p)
	}
	if p := script([]turn{user}, "# MCP servers\n## xbin\nThis server is xbind's own."); p.Text != "Told nothing of the icon." {
		t.Fatalf("not told: %+v", p)
	}
}

// D347: a check tells its person only when its prompt says nobody watches
// the run; not met, it tells nobody.
func TestNotifyCheckScript(t *testing.T) {
	user := func(s string) turn { return turn{Role: "user", Text: s} }
	tool := func(name, s string) turn { return turn{Role: "tool", Tool: name, Text: s} }
	unwatched := "…\n\nNobody watches this run: notify_user is how you tell the person something; your answer is kept under Automations either way."
	p := script([]turn{user("Price watch. notify check: met")}, unwatched)
	if len(p.Calls) != 1 || p.Calls[0].Name != "notify_user" || p.Calls[0].Args["level"] != "important" || p.Calls[0].Args["key"] != "acme-below-100" {
		t.Fatalf("met, unwatched: %+v", p)
	}
	if p = script([]turn{user("Price watch. notify check: met"), {Role: "assistant"}, tool("notify_user", "Sent to admin as important. Opening it opens this conversation.")},
		unwatched); p.Text != "Told: Sent to admin as important. Opening it opens this conversation." {
		t.Fatalf("after the call: %+v", p)
	}
	if p = script([]turn{user("Price watch. notify check: met")}, "a chat"); len(p.Calls) != 0 {
		t.Fatalf("met, watched: %+v", p)
	}
	if p = script([]turn{user("Price watch. notify check: not met")}, unwatched); len(p.Calls) != 0 || p.Text != "ACME is at 120: nothing to tell." {
		t.Fatalf("not met: %+v", p)
	}
	// one it told stands still, by the agent's closing note: not met, or seen to, it is over (D438)
	note := `<task-reminder>
You told admin, and it still stands in front of them: acme-below-100 ("ACME is below 100", 3 h ago). notify_user {"key": …, "done": true} ends one that is settled.
</task-reminder>`
	for _, said := range []string{"Price watch. notify check: not met", "Thanks, I saw to it."} {
		p = script([]turn{{Role: "user", Text: said, Note: note}}, unwatched)
		if len(p.Calls) != 1 || p.Calls[0].Name != "notify_user" || p.Calls[0].Args["key"] != "acme-below-100" || p.Calls[0].Args["done"] != true {
			t.Fatalf("%s: %+v", said, p)
		}
	}
	if p = script([]turn{user("I saw to it")}, unwatched); len(p.Calls) != 0 || p.Text != "Nothing stands." {
		t.Fatalf("nothing stands: %+v", p)
	}
}

// The end the agent appends to a call's last message: its live block, then
// the task reminder — each cut off the message's text, in a string or in a
// parts array's text (joined with no separator), and a text with neither
// left as it is.
func TestCutTail(t *testing.T) {
	live := liveOpen + "\n(xbin's own)\n# This session\nSession \"x\".\n</live-prompt>"
	rem := reminderOpen + "\n(xbin's own note)\nCurrent task.\n</task-reminder>"
	for _, c := range []struct{ in, text, live, rem string }{
		{"why did it stop?\n\n" + live + "\n\n" + rem, "why did it stop?", live, rem},
		{"why did it stop?" + live + rem, "why did it stop?", live, rem},
		{"a tool's result\n\n" + live, "a tool's result", live, ""},
		{"a tool's result\n\n" + rem, "a tool's result", "", rem},
		{"plain\n\n", "plain\n\n", "", ""},
	} {
		text, l, r := cutTail(c.in)
		if text != c.text || l != c.live || r != c.rem {
			t.Errorf("cutTail(%q) = %q, %q, %q", c.in, text, l, r)
		}
		if text2, r2 := cutReminder(c.in); text2 != c.text || r2 != c.rem {
			t.Errorf("cutReminder(%q) = %q, %q", c.in, text2, r2)
		}
	}
}
