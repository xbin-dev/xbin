package acptest

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// turn plays the script the prompt's words choose (doc.go has the list).
func (f *fake) turn(t *turnState, text string, files []string) {
	cancel := t.cancel
	f.mu.Lock()
	mode, cwd, sid := f.mode, f.cwd, f.sid
	f.mu.Unlock()
	if f.o.StepsFile != "" && stepsOf(text) == nil { // a prompt nobody scripted: the file's steps, when it has some
		if b, err := os.ReadFile(f.o.StepsFile); err == nil {
			if line, _, _ := strings.Cut(strings.TrimSpace(string(b)), "\n"); line != "" {
				text += "\nfakeacp-steps: " + line
			}
		}
	}
	if why := f.failing(); why != "" { // its cause holds until the file goes (--fail-file)
		f.fail(why)
		return
	}
	switch {
	case f.analystMode(): // xbin Agent's analyst mode: its task (analyst.go)
		f.analystTurn(text)
	case strings.HasPrefix(text, "commands "): // advertise these slash commands instead (Claude Code's commands_changed)
		f.update(map[string]any{"sessionUpdate": acp.UpAvailableCmds, "availableCommands": commandsOf(strings.TrimPrefix(text, "commands "))})
		f.say("commands: " + strings.TrimSpace(strings.TrimPrefix(text, "commands ")))
	case strings.HasPrefix(text, "mcp"): // the MCP client of the session's servers (mcp.go)
		f.mcpTurn(text)
	case stepsOf(text) != nil: // a coding agent's work in an asking mode: commands, each asked for (steps.go)
		if !f.steps(mode, stepsOf(text)) {
			return
		}
	case strings.Contains(text, "ask-withdraw"):
		if !f.askWithdraw(text) {
			return
		}
	case strings.HasPrefix(text, "perm-edit"):
		if !f.permEdit(mode, cwd) {
			return
		}
	case strings.HasPrefix(text, "todo"):
		if !f.todo(cancel) {
			return
		}
	case strings.HasPrefix(text, "detach") && t.detach:
		f.say("waiting for a steer")
		select { // a steer ends this turn and starts the agent's own (moves.go)
		case <-t.gone:
		case <-cancel:
		case <-f.done:
		}
		return
	case strings.HasPrefix(text, "stall"):
		f.say("stalling")
		select { // nothing more until session/cancel
		case <-cancel:
		case <-f.done:
		}
		return
	case strings.HasPrefix(text, "workflow"): // xbin Agent running a workflow (flow.go)
		if !f.flow(text, cancel) {
			return
		}
	case strings.HasPrefix(text, "cards"):
		f.cards(cwd)
	case strings.HasPrefix(text, "shots"):
		n := 6
		fmt.Sscanf(strings.TrimPrefix(text, "shots"), "%d", &n)
		f.shots(n)
	case strings.HasPrefix(text, "media"): // pictures the agent looks at, in each adapter's shape (media.go)
		f.media(text, cwd)
	case strings.HasPrefix(text, "workday"): // a day's work, as heavy as a real one's (workday.go)
		n := 40
		fmt.Sscanf(strings.TrimPrefix(text, "workday"), "%d", &n)
		f.workday(n, cwd, cancel)
	case strings.HasPrefix(text, "steer"):
		if !f.steered(t) {
			return
		}
	case strings.HasPrefix(text, "quota") && f.accountMode() != "": // --account: plan usage mid-turn, a used-up plan (account.go)
		if !f.quotaScript(text) {
			return
		}
	case strings.Contains(text, "rpcerr"):
		// a turn that fails with the agent's internal error and nothing else (no
		// sign-out): the session is idle-able again, its next prompt runs
		f.fail("this demo's request budget (300) is used up")
		return
	case strings.Contains(text, "fail"):
		f.mu.Lock()
		id := f.prompt
		f.prompt = nil
		f.cur = nil
		f.mu.Unlock()
		// a signed-out agent: push the sign-out status (Claude does this), then
		// fail the turn with the auth error — the client shows the sign-in banner
		_ = f.conn.Notify(acp.MAuthStatus, map[string]any{"authStatus": map[string]any{"kind": "none"}})
		_ = f.conn.Reply(id, nil, &acp.Error{Code: acp.CodeAuthRequired, Message: "Please run /login"})
		return
	case strings.Contains(text, "crash"):
		f.say("going down")
		f.exit(3)
		return
	case strings.HasPrefix(text, "paras"):
		n := 8
		fmt.Sscanf(strings.TrimPrefix(text, "paras"), "%d", &n)
		for i := 1; i <= n; i++ {
			if cancelled(cancel) {
				return
			}
			f.update(map[string]any{"sessionUpdate": acp.UpAgentChunk, "messageId": "paras", "content": acp.ContentBlock{Type: "text",
				Text: fmt.Sprintf("Paragraph %d of the answer, streamed.\n\n", i)}})
			f.sleep(250 * time.Millisecond)
		}
	case strings.HasPrefix(text, "chatty"):
		n := 200
		fmt.Sscanf(strings.TrimPrefix(text, "chatty"), "%d", &n)
		f.update(map[string]any{"sessionUpdate": acp.UpToolCall, "toolCallId": "chatty", "title": "yes | head", "kind": "execute", "status": "in_progress"})
		for i := 1; i <= n; i++ {
			f.update(map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": "chatty",
				"_meta": map[string]any{"terminal_output_delta": map[string]any{"terminal_id": "chatty", "data": fmt.Sprintf("line %d\n", i)}}})
		}
		f.update(map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": "chatty", "status": "completed",
			"_meta": map[string]any{"terminal_exit": map[string]any{"terminal_id": "chatty", "exit_code": 0}}})
		f.say(fmt.Sprintf("chatty: %d lines", n))
	case strings.HasPrefix(text, "recap"):
		f.update(map[string]any{"sessionUpdate": acp.UpToolCall, "toolCallId": "recap", "title": "make build", "kind": "execute", "status": "in_progress"})
		for _, line := range []string{"compiling\n", "linking\n"} {
			f.update(map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": "recap",
				"_meta": map[string]any{"terminal_output_delta": map[string]any{"terminal_id": "recap", "data": line}}})
		}
		f.update(map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": "recap", "_meta": map[string]any{
			"terminal_output":       map[string]any{"terminal_id": "recap", "data": "$ make build\ncompiling\nlinking\n"},
			"terminal_output_delta": map[string]any{"terminal_id": "recap", "data": "done\n"}}})
		f.update(map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": "recap", "status": "completed",
			"_meta": map[string]any{"terminal_exit": map[string]any{"terminal_id": "recap", "exit_code": 0}}})
		f.say("recap done")
	case strings.HasPrefix(text, "long"):
		n := 100
		fmt.Sscanf(strings.TrimPrefix(text, "long"), "%d", &n)
		write := strings.HasSuffix(strings.TrimSpace(text), " write")
		for i := 1; i <= n; i++ {
			if cancelled(cancel) {
				return
			}
			if i%10 == 1 {
				f.update(map[string]any{"sessionUpdate": acp.UpThoughtChunk, "content": acp.ContentBlock{Type: "text", Text: fmt.Sprintf("Planning **unit %d**: which file next.", i)}})
			}
			f.update(map[string]any{"sessionUpdate": acp.UpAgentChunk, "messageId": fmt.Sprintf("long-%d", i), "content": acp.ContentBlock{Type: "text",
				Text: fmt.Sprintf("### Unit %d\n\nChanging `file%d.go`:\n\n- rename the helper\n- keep **behaviour**\n\n```go\nfunc helper%d() int { return %d }\n```\n", i, i, i, i)}})
			var before, after strings.Builder
			for l := 0; l < 30; l++ {
				fmt.Fprintf(&before, "line %d of file%d\n", l, i)
				if l%7 == 3 {
					fmt.Fprintf(&after, "line %d of file%d, changed\n", l, i)
				} else {
					fmt.Fprintf(&after, "line %d of file%d\n", l, i)
				}
			}
			id := fmt.Sprintf("long%d", i)
			f.update(map[string]any{"sessionUpdate": acp.UpToolCall, "toolCallId": id, "title": fmt.Sprintf("Edit file%d.go", i), "kind": "edit", "status": "in_progress",
				"content": []map[string]any{{"type": "diff", "path": fmt.Sprintf("file%d.go", i), "oldText": before.String(), "newText": after.String()}}})
			if write { // the edit made, as an edit tool makes it, before the call completes
				_ = os.WriteFile(inCwd(cwd, fmt.Sprintf("file%d.go", i)), []byte(after.String()), 0o644)
			}
			f.update(map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": id, "status": "completed"})
		}
		f.say(fmt.Sprintf("done: %d units", n))
	case strings.Contains(text, "burst"):
		for i := 0; i < 50; i++ {
			f.say("x")
		}
	case strings.Contains(text, "slow"):
		for i := 0; i < 10; i++ {
			if cancelled(cancel) {
				return
			}
			f.say(fmt.Sprintf("tick %d ", i))
			f.sleep(200 * time.Millisecond)
		}
	case strings.HasPrefix(text, "ask"):
		f.update(map[string]any{"sessionUpdate": acp.UpToolCall, "toolCallId": "ask1", "title": "AskUserQuestion", "kind": "other", "status": "pending",
			"_meta": map[string]any{"claudeCode": map[string]any{"toolName": "AskUserQuestion"}}})
		var res struct {
			Action  string          `json:"action"`
			Content json.RawMessage `json:"content"`
		}
		opt := func(label, desc string) map[string]string {
			return map[string]string{"const": label, "title": label, "description": desc}
		}
		other := func(q string) map[string]any {
			return map[string]any{"type": "string", "title": "Other", "description": "Type your own answer (optional).",
				"_meta": map[string]any{"_askUserQuestionCustomAnswer": map[string]any{"questionId": q, "isCustomAnswer": true}}}
		}
		err := f.conn.Call(acp.MElicitCreate, map[string]any{"mode": "form", "sessionId": sid, "toolCallId": "ask1",
			"message": "Please answer the following questions.", "requestedSchema": map[string]any{"type": "object", "properties": map[string]any{
				"question_0": map[string]any{"type": "string", "title": "Database", "description": "Which database should the service use?",
					"oneOf": []any{opt("Postgres", "Relational, the default"), opt("SQLite", "One file, no server")}},
				"question_0_custom": other("question_0"),
				"question_1": map[string]any{"type": "array", "title": "Extras", "description": "What else should it ship with?",
					"items": map[string]any{"anyOf": []any{opt("Metrics", ""), opt("Tracing", ""), opt("Admin UI", "")}}},
				"question_1_custom": other("question_1")}}}, &res)
		if err != nil || res.Action == "cancel" {
			f.update(map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": "ask1", "status": "failed"})
			f.end("cancelled")
			return
		}
		f.update(map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": "ask1", "status": "completed"})
		if res.Action == "decline" {
			f.say("skipped")
		} else {
			f.say("answers: " + string(res.Content))
		}
	case strings.HasPrefix(text, "subagent"):
		sub := map[string]any{"claudeCode": map[string]any{"parentToolUseId": "task1"}}
		f.update(map[string]any{"sessionUpdate": acp.UpToolCall, "toolCallId": "task1", "title": "Explore the repo", "kind": "think", "status": "in_progress",
			"rawInput": map[string]string{"description": "Explore the repo", "prompt": "Find where **main** starts.", "subagent_type": "Explore"},
			"content":  []map[string]any{{"type": "content", "content": acp.ContentBlock{Type: "text", Text: "Find where **main** starts."}}},
			"_meta":    map[string]any{"claudeCode": map[string]any{"toolName": "Task", "subagent": true}}})
		f.sleep(200 * time.Millisecond)
		f.update(map[string]any{"sessionUpdate": acp.UpThoughtChunk, "content": acp.ContentBlock{Type: "text", Text: "Looking for the entry point."}, "_meta": sub})
		f.update(map[string]any{"sessionUpdate": acp.UpToolCall, "toolCallId": "read1", "title": "Read main.go", "kind": "read", "status": "in_progress",
			"_meta": map[string]any{"claudeCode": map[string]any{"toolName": "Read", "parentToolUseId": "task1"}}})
		f.sleep(200 * time.Millisecond)
		f.update(map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": "read1", "status": "completed", "_meta": sub})
		f.update(map[string]any{"sessionUpdate": acp.UpAgentChunk, "content": acp.ContentBlock{Type: "text", Text: "main starts in main.go"}, "messageId": "sub-m", "_meta": sub})
		f.sleep(200 * time.Millisecond)
		f.update(map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": "task1", "status": "completed",
			"content": []map[string]any{{"type": "content", "content": acp.ContentBlock{Type: "text", Text: "`main` is in **main.go**."}}}})
		f.say("the subagent found it")
	case strings.HasPrefix(text, "think long"):
		// a thought of many paragraphs, a line or two each: longer than a client's box for it, and long enough
		// in time (20 s) for a test to watch it grow — one that has seen enough cancels the turn
		for i := 0; i < 200; i++ {
			if cancelled(cancel) {
				return
			}
			f.update(map[string]any{"sessionUpdate": acp.UpThoughtChunk, "content": acp.ContentBlock{Type: "text",
				Text: fmt.Sprintf("Step %d: weighing what this changes, and what would have to be true for it to hold.\n\n", i)}})
			f.sleep(100 * time.Millisecond)
		}
		f.say("thought long about it")
	case strings.HasPrefix(text, "think"):
		for i := 0; i < 6; i++ {
			if cancelled(cancel) {
				return
			}
			f.update(map[string]any{"sessionUpdate": acp.UpThoughtChunk, "content": acp.ContentBlock{Type: "text", Text: fmt.Sprintf("**step %d** — weighing it. ", i)}})
			f.sleep(300 * time.Millisecond)
		}
		f.say("thought it through")
	case strings.HasPrefix(text, "plan"):
		if !f.plan() {
			return
		}
	case strings.HasPrefix(text, "permset"):
		if !f.permSet(text, mode) {
			return
		}
	case strings.HasPrefix(text, "perm2"):
		if !f.permPair(mode) {
			return
		}
	case strings.Contains(text, "perm"):
		f.update(map[string]any{"sessionUpdate": acp.UpToolCall, "toolCallId": "t1", "title": "run ls", "kind": "execute", "rawInput": map[string]string{"cmd": "ls"}})
		if mode != "yolo" {
			var res acp.RequestPermissionResult
			err := f.conn.Call(acp.MRequestPermission, acp.RequestPermissionParams{SessionID: sid,
				ToolCall: acp.ToolCallUpdate{ToolCallID: "t1", Title: strp("run ls"), Kind: strp("execute")},
				Options: []acp.PermissionOption{{OptionID: "once", Name: "Allow once", Kind: "allow_once"},
					{OptionID: "always", Name: "Allow always", Kind: "allow_always"}, {OptionID: "no", Name: "Reject", Kind: "reject_once"}}}, &res)
			if err != nil || res.Outcome.Outcome != "selected" {
				f.update(map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": "t1", "status": "failed"})
				f.end("cancelled")
				return
			}
			if res.Outcome.OptionID == "no" {
				f.update(map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": "t1", "status": "failed"})
				f.say("denied")
				f.end("end_turn")
				return
			}
		}
		f.update(map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": "t1", "status": "completed",
			"content": []map[string]any{{"type": "content", "content": acp.ContentBlock{Type: "text", Text: "a.txt b.txt"}}}})
		f.say("listed")
	case strings.HasPrefix(text, "llm-call"):
		f.say(f.llmCall(strings.TrimPrefix(text, "llm-call"))) // one call to the injected LLM connector (llm.go)
	case strings.HasPrefix(text, "spill "):
		// a variable getting out by accident, the ways one does: in the
		// pieces of a message (five characters each, then one per line), as
		// base64 in a tool's output, as hex on stderr
		v := f.getenv(strings.TrimSpace(strings.TrimPrefix(text, "spill ")))
		f.say("pieces: ")
		for i := 0; i < len(v); i += 5 {
			f.say(v[i:min(i+5, len(v))])
		}
		f.say(" lines: " + strings.Join(strings.Split(v, ""), "\n") + " ")
		f.update(map[string]any{"sessionUpdate": acp.UpToolCall, "toolCallId": "spill1", "title": "base64", "kind": "execute", "status": "in_progress"})
		f.update(map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": "spill1", "status": "completed",
			"content": []map[string]any{{"type": "content", "content": acp.ContentBlock{Type: "text", Text: base64.StdEncoding.EncodeToString([]byte(v + "\n"))}}}})
		fmt.Fprintf(os.Stderr, "hook: %x\n", v)
		f.say("spilled")
	case strings.HasPrefix(text, "printenv "):
		// as Claude Code's own Bash tool: a child of the agent's process,
		// its environment inherited (a hook prints on stderr)
		name := strings.TrimSpace(strings.TrimPrefix(text, "printenv "))
		v := f.getenv(name)
		f.update(map[string]any{"sessionUpdate": acp.UpToolCall, "toolCallId": "env1", "title": "printenv " + name, "kind": "execute",
			"status": "in_progress", "rawInput": map[string]string{"command": "printenv " + name}})
		f.update(map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": "env1", "status": "completed",
			"content": []map[string]any{{"type": "content", "content": acp.ContentBlock{Type: "text", Text: v}}}})
		fmt.Fprintf(os.Stderr, "hook: %s=%s\n", name, v)
		f.say("printenv: " + v)
	case strings.HasPrefix(text, "run:"), strings.Contains(text, "term"):
		label, script := "term", "echo hi; printenv FAKE_API_KEY | wc -c"
		if strings.HasPrefix(text, "run:") {
			label, script = "run", strings.TrimSpace(strings.TrimPrefix(text, "run:"))
		}
		if label == "run" {
			f.update(map[string]any{"sessionUpdate": acp.UpToolCall, "toolCallId": "run1", "title": script, "kind": "execute",
				"status": "in_progress", "rawInput": map[string]string{"command": script}})
		}
		var cr acp.TermCreateResult
		if err := f.conn.Call(acp.MTermCreate, acp.TermCreateParams{SessionID: sid, Command: "sh",
			Args: []string{"-c", script + " 2>&1"}}, &cr); err != nil {
			f.say(label + " error: " + err.Error())
			break
		}
		var st acp.ExitStatus
		_ = f.conn.Call(acp.MTermWait, acp.TermIDParams{SessionID: sid, TerminalID: cr.TerminalID}, &st)
		var out acp.TermOutputResult
		_ = f.conn.Call(acp.MTermOutput, acp.TermIDParams{SessionID: sid, TerminalID: cr.TerminalID}, &out)
		_ = f.conn.Call(acp.MTermRelease, acp.TermIDParams{SessionID: sid, TerminalID: cr.TerminalID}, nil)
		if label == "run" {
			code, status := 0, "completed"
			if st.ExitCode != nil && *st.ExitCode != 0 {
				code, status = *st.ExitCode, "failed"
			}
			f.update(map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": "run1", "status": status,
				"content": []map[string]any{{"type": "terminal", "terminalId": "run1"}},
				"_meta":   map[string]any{"terminal_output": map[string]any{"terminal_id": "run1", "data": out.Output}, "terminal_exit": map[string]any{"terminal_id": "run1", "exit_code": code}}})
		}
		f.say(label + ": " + strings.Join(strings.Fields(out.Output), " "))
	case strings.HasPrefix(text, "whoami"):
		f.say("account: " + f.account())
	case strings.Contains(text, "env"):
		key := "no"
		if f.getenv("FAKE_API_KEY") != "" {
			key = "yes"
		}
		var rd acp.FsReadResult
		settings := "<none>"
		if err := f.conn.Call(acp.MFsRead, acp.FsReadParams{SessionID: sid, Path: f.getenv("HOME") + "/.claude/settings.json"}, &rd); err == nil {
			settings = strings.TrimSpace(rd.Content)
		}
		f.mu.Lock()
		model := f.model
		f.mu.Unlock()
		f.say(fmt.Sprintf("HOME=%s key=%s settings=%s model=%s", f.getenv("HOME"), key, settings, model))
	case strings.Contains(text, "write"):
		err := f.conn.Call(acp.MFsWrite, acp.FsWriteParams{SessionID: sid, Path: cwd + "/fake-wrote.txt", Content: "written by fakeacp\n"}, nil)
		if err != nil {
			f.say("write error: " + err.Error())
		} else {
			f.say("wrote fake-wrote.txt")
		}
	default:
		if len(files) > 0 {
			f.say("echo: " + text + " " + strings.Join(files, " "))
		} else {
			f.say("echo: " + text)
		}
	}
	if cancelled(cancel) {
		return
	}
	f.flushSteers()
	f.update(map[string]any{"sessionUpdate": acp.UpUsage, "used": 42, "size": 1000})
	f.mu.Lock()
	first := !f.titled
	f.titled = true
	f.mu.Unlock()
	if first { // the adapters title a session from its first prompt
		t := text
		if len(t) > 40 {
			t = t[:40]
		}
		f.update(map[string]any{"sessionUpdate": acp.UpSessionInfo, "title": "fake: " + t})
	}
	f.afterTurnQuota() // --account: the usage the turn moved (account.go)
	f.end("end_turn")
}

// fakeCommands are the slash commands the fake advertises after session/new, in that order.
var fakeCommands = []map[string]any{
	{"name": "review", "description": "Review the pending changes", "input": map[string]string{"hint": "what to focus on"}},
	{"name": "compact", "description": "Summarize the conversation to free context"},
	{"name": "init", "description": "Write a CLAUDE.md for this project"},
}

// commandsOf: the commands a `commands a,b,…` prompt names ("none": none) —
// the fake's own words for those it knows, a plain one for the others.
func commandsOf(list string) []map[string]any {
	out := []map[string]any{}
	for _, n := range strings.Split(list, ",") {
		n = strings.TrimSpace(n)
		if n == "" || n == "none" {
			continue
		}
		c := map[string]any{"name": n, "description": "the fake's " + n}
		for _, k := range fakeCommands {
			if k["name"] == n {
				c = k
			}
		}
		out = append(out, c)
	}
	return out
}

// plan plays claude-agent-acp's ExitPlanMode approval; false when the turn
// already ended (rejected: Claude ends it as cancelled).
func (f *fake) plan() bool {
	f.mu.Lock()
	sid := f.sid
	f.mu.Unlock()
	const md = "# Fake plan\n\n1. **Read** the code\n2. Change `main.go`\n"
	body := []map[string]any{{"type": "content", "content": acp.ContentBlock{Type: "text", Text: md}}}
	raw := map[string]string{"plan": md, "planFilePath": "/tmp/fake-plan.md"}
	f.update(map[string]any{"sessionUpdate": acp.UpToolCall, "toolCallId": "plan1", "title": "Ready to code?", "kind": "switch_mode",
		"status": "pending", "content": body, "rawInput": raw, "_meta": map[string]any{"claudeCode": map[string]any{"toolName": "ExitPlanMode"}}})
	var res acp.RequestPermissionResult
	err := f.conn.Call(acp.MRequestPermission, map[string]any{"sessionId": sid,
		"toolCall": map[string]any{"toolCallId": "plan1", "title": "Approve Plan", "kind": "switch_mode", "content": body, "rawInput": raw},
		"options": []acp.PermissionOption{{OptionID: "exit-plan-default", Name: "Yes, manually approve edits", Kind: "allow_once"},
			{OptionID: "exit-plan-clear-auto", Name: "Yes, clear context (13% used) and use auto mode", Kind: "allow_always"},
			{OptionID: "auto", Name: "Yes, and use auto mode", Kind: "allow_always"},
			{OptionID: "reject", Name: "No, keep planning", Kind: "reject_once"}},
		"_meta": map[string]any{"permission": map[string]any{"title": "Ready to code?"}}}, &res)
	if err != nil || res.Outcome.Outcome != "selected" || res.Outcome.OptionID == "reject" {
		f.update(map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": "plan1", "status": "failed"})
		f.end("cancelled")
		return false
	}
	f.update(map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": "plan1", "status": "completed"})
	f.say("plan approved: " + res.Outcome.OptionID)
	return true
}

// shotBytes is the size of one picture the shots script looks at: a
// screenshot of a tile, as a PNG.
const shotBytes = 256 << 10

// shots is a coding agent checking its work by eye, n times: a command
// that takes a screenshot (bx preview, its exit on the call) and a look at
// the picture — a read call completed with the picture itself as an image
// content block, its bytes in base64, the way claude-agent-acp answers a
// Read of an image file. Then "shots: <n> pictures".
func (f *fake) shots(n int) {
	png := make([]byte, shotBytes)
	copy(png, "\x89PNG\r\n\x1a\n")
	for i := 8; i < len(png); i++ {
		png[i] = byte(i * 131) // not all zeros: what a picture's bytes look like to a compressor
	}
	pic := base64.StdEncoding.EncodeToString(png)
	for i := 1; i <= n; i++ {
		shot, look := fmt.Sprintf("shot-%d", i), fmt.Sprintf("look-%d", i)
		f.update(map[string]any{"sessionUpdate": acp.UpToolCall, "toolCallId": shot, "title": fmt.Sprintf("bx preview --out shot-%d.png", i),
			"kind": "execute", "status": "in_progress"})
		f.update(map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": shot, "status": "completed",
			"_meta": map[string]any{"terminal_output": map[string]any{"terminal_id": shot, "data": fmt.Sprintf("wrote shot-%d.png\n", i)},
				"terminal_exit": map[string]any{"terminal_id": shot, "exit_code": 0}}})
		f.update(map[string]any{"sessionUpdate": acp.UpToolCall, "toolCallId": look, "title": fmt.Sprintf("Read shot-%d.png", i), "kind": "read", "status": "in_progress"})
		f.update(map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": look, "status": "completed",
			"content": []map[string]any{{"type": "content", "content": acp.ContentBlock{Type: "image", Data: pic, MimeType: "image/png"}}}})
	}
	f.say(fmt.Sprintf("shots: %d pictures", n))
}

// fail ends the turn as a provider's refusal ends a real agent's: the
// prompt's answer is -32603 "Internal error: <why>" and nothing else (no
// sign-out); the session is at rest again, its next prompt runs.
func (f *fake) fail(why string) {
	f.mu.Lock()
	id := f.prompt
	f.prompt = nil
	f.cur = nil
	f.mu.Unlock()
	_ = f.conn.Reply(id, nil, &acp.Error{Code: -32603, Message: "Internal error: " + why})
}

// failing is the first line of --fail-file while it holds one ("" none).
func (f *fake) failing() string {
	if f.o.FailFile == "" {
		return ""
	}
	b, err := os.ReadFile(f.o.FailFile)
	if err != nil {
		return ""
	}
	line, _, _ := strings.Cut(strings.TrimSpace(string(b)), "\n")
	return strings.TrimSpace(line)
}
