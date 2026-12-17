// tile_updates.go — a tile session's engine events as ACP session/update
// notifications (D342), in the shapes xbind's client reads (sdk/acp
// updates.go, toolmeta.go) — so the Agent tab, the tile strip, the iOS
// screen and history work unchanged:
//
//	agent_message_chunk / agent_thought_chunk   the answer and the thinking as they stream
//	tool_call {toolCallId, title, kind, status:"pending", rawInput, locations}
//	tool_call_update {status:"in_progress"}      the call runs (or waits for approval: "pending")
//	tool_call_update {_meta.terminal_output_delta}   a command's output, live (tileToolOutput)
//	tool_call_update {status:"completed"|"failed", content:[diff?, text], _meta.terminal_output/terminal_exit}
//	plan {entries}                               the todo list
//	usage_update {used, size}                    after each model call
//	session_info_update {title}                  once the conversation is named
//	user_message_chunk                           on replay only (live, the client echoes its own prompt)
//
// The engine's events come from its hub's tap — synchronously, in the
// order it publishes them — never from a subscriber queue, whose drafts
// are coalesced. session/load replays the stored transcript through the
// same functions, so a reopened session reads as the live one did.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/xbin-dev/xbin/sdk/acp"
)

type tileTranslator struct {
	s     *tileSession
	mu    sync.Mutex
	text  string // what the draft in flight streamed of the answer
	think string // and of the thinking
	calls map[string]*tileCallState
	title string
	used  int // the last call's tokens (prompt and completion)
	in    int // …its prompt tokens (said to xbind in analyst mode: tile_analyst.go)
	model string
	quiet bool // a session being reopened: nothing is said until its replay
}

// tileCallState is a tool call as the session told it.
type tileCallState struct {
	name   string
	args   map[string]any
	status string
	old    string // a write's or an edit's file before it
	hasOld bool
}

// onEvent is the session engine's hub tap.
func (ss *tileSession) onEvent(ev *Event) {
	if ss.root == 0 || ev.Run != ss.root {
		return
	}
	switch ev.Type {
	case evRun:
		ss.kickTurn()
		ss.tr.runChanged(ev.Data)
	case evInbox:
		ss.kickTurn()
	case evText, evThinking:
		ss.tr.draft(ev)
	case evMessage:
		v, _ := ev.Data.(map[string]any)
		id, _ := v["id"].(int64)
		if m, err := ss.db.messageByID(id); err == nil {
			ss.tr.message(m, false)
		}
	case evStep:
		if st, ok := ev.Data.(*Step); ok {
			ss.tr.step(st, false)
		}
	}
}

// send is one session/update (t.mu held).
func (t *tileTranslator) send(u map[string]any) {
	if t.quiet {
		return
	}
	_ = t.s.srv.conn.Notify(acp.MSessionUpdate, map[string]any{"sessionId": t.s.id, "update": u})
}

func chunkUpdate(kind, text string) map[string]any {
	return map[string]any{"sessionUpdate": kind, "content": map[string]any{"type": "text", "text": text}}
}

// msgChunk is a chunk of message id: its ACP messageId is what the trace
// names the message by (traceMsgID: an answer's key, else its row id), so
// "Inspect request" on it finds its call (D354).
func msgChunk(kind, text, id string) map[string]any {
	u := chunkUpdate(kind, text)
	if id != "" {
		u["messageId"] = id
	}
	return u
}

// draft streams what a model call adds to its answer or thinking (the
// draft's text is the whole so far).
func (t *tileTranslator) draft(ev *Event) {
	d, _ := ev.Data.(map[string]any)
	text, _ := d["text"].(string)
	msgID, _ := d["msgId"].(string)
	t.mu.Lock()
	defer t.mu.Unlock()
	cur, kind := &t.text, acp.UpAgentChunk
	if ev.Type == evThinking {
		cur, kind = &t.think, acp.UpThoughtChunk
	}
	if text == "" {
		t.text, t.think = "", "" // a call begins (draftStart); what the last one streamed is its message's
		return
	}
	if !strings.HasPrefix(text, *cur) {
		*cur = text // never a retraction: what was said stays said
		return
	}
	if delta := text[len(*cur):]; delta != "" {
		*cur = text
		t.send(msgChunk(kind, delta, msgID))
	}
}

// rest is what the final text adds to what was streamed of it.
func rest(final, streamed string) string {
	switch {
	case streamed == "":
		return final
	case strings.HasPrefix(final, streamed):
		return final[len(streamed):]
	}
	return ""
}

// message is one transcript row as updates: live (as the engine wrote
// it) or replayed.
func (t *tileTranslator) message(m *Message, replay bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.calls == nil {
		t.calls = map[string]*tileCallState{}
	}
	switch m.Role {
	case "user":
		if replay && strings.TrimSpace(m.Content) != "" {
			t.send(msgChunk(acp.UpUserChunk, userText(m.Content), traceMsgID(m)))
		}
	case "assistant":
		var meta msgMeta
		_ = json.Unmarshal(m.Meta, &meta)
		if r := rest(meta.Reasoning, t.think); r != "" {
			t.send(msgChunk(acp.UpThoughtChunk, r, traceMsgID(m)))
		}
		if r := rest(m.Content, t.text); strings.TrimSpace(r) != "" {
			t.send(msgChunk(acp.UpAgentChunk, r, traceMsgID(m)))
		}
		t.text, t.think = "", ""
		var calls []toolCall
		_ = json.Unmarshal([]byte(m.ToolCalls), &calls)
		for _, tc := range calls {
			args := decodeArgs(tc.Function.Arguments)
			st := &tileCallState{name: tc.Function.Name, args: args, status: "pending"}
			if !replay && (st.name == "write" || st.name == "edit") {
				st.old, st.hasOld = tileOldText(tileAbs(t.s.cwd, t.s.srv.env.Home, argStr(args, "path")))
			}
			t.calls[tc.ID] = st
			f := t.toolCallFieldsLocked(tc.ID, st.name, args, false)
			f["sessionUpdate"], f["status"] = acp.UpToolCall, "pending"
			t.send(f)
		}
		if meta.Usage != nil {
			t.used, t.in, t.model = meta.Usage.PromptTokens+meta.Usage.CompletionTokens, meta.Usage.PromptTokens, meta.Model
			if !replay {
				t.sendUsage()
			}
		}
	case "tool":
		t.toolResult(m, replay)
	}
}

// userText is a person's message as the transcript shows it (a
// multimodal one: its text).
func userText(content string) string {
	if raw, ok := contentValue(content).(json.RawMessage); ok {
		var parts []struct{ Type, Text string }
		if json.Unmarshal(raw, &parts) == nil {
			var b []string
			for _, p := range parts {
				if p.Type == "text" {
					b = append(b, p.Text)
				}
			}
			return strings.Join(b, "\n")
		}
	}
	return content
}

func (t *tileTranslator) sendUsage() {
	u := map[string]any{"sessionUpdate": acp.UpUsage, "used": t.used, "size": 0}
	if w := tileWindow(t.model); w > 0 {
		u["size"] = w
	}
	if analystMode() { // the call's prompt tokens, which xbind counts against the analysis's ceiling (D356)
		u["_meta"] = map[string]any{acp.TraceAnalystMetaKey: map[string]any{"in": t.in}}
	}
	t.send(u)
}

// toolCallFields is a call's ACP fields (a tool_call's, a permission
// request's toolCall); withDiff adds the change it would make.
func (t *tileTranslator) toolCallFields(id, name string, args map[string]any, withDiff bool) map[string]any {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.toolCallFieldsLocked(id, name, args, withDiff)
}

func (t *tileTranslator) toolCallFieldsLocked(id, name string, args map[string]any, withDiff bool) map[string]any {
	raw := map[string]any{}
	for k, v := range args {
		if k != summaryParam {
			raw[k] = v
		}
	}
	if s := strings.TrimSpace(argStr(args, summaryParam)); s != "" && raw["description"] == nil {
		raw["description"] = s // the call's one line for the person: the clients' headline
	}
	f := map[string]any{"toolCallId": id, "title": tileToolTitle(name, args), "kind": tileToolKind(name), "rawInput": raw, "name": name}
	if locs := tileLocations(name, args, t.s.cwd, t.s.srv.env.Home); locs != nil {
		f["locations"] = locs
	}
	if withDiff {
		st := t.calls[id]
		if st == nil {
			st = &tileCallState{name: name, args: args}
			st.old, st.hasOld = tileOldText(tileAbs(t.s.cwd, t.s.srv.env.Home, argStr(args, "path")))
		}
		if d := t.diff(id, st, false); d != nil {
			f["content"] = []any{d}
		}
	}
	return f
}

// diff is a write's or an edit's change as an ACP diff block: the whole
// file before and after where the session read it, else the edit's own
// two texts. done: the call ran (the file is as it left it).
func (t *tileTranslator) diff(id string, st *tileCallState, done bool) map[string]any {
	if st.name != "write" && st.name != "edit" {
		return nil
	}
	path := tileAbs(t.s.cwd, t.s.srv.env.Home, argStr(st.args, "path"))
	if kept := t.keptDiff(id); kept != nil {
		return kept
	}
	d := map[string]any{"type": "diff", "path": path}
	oldS, newS := argStr(st.args, "old_string"), argStr(st.args, "new_string")
	switch {
	case st.name == "write" && st.hasOld:
		d["oldText"], d["newText"] = clipDiff(st.old), clipDiff(argStr(st.args, "content"))
	case st.name == "write":
		d["oldText"], d["newText"] = nil, clipDiff(argStr(st.args, "content"))
	case st.hasOld && done:
		now, ok := tileOldText(path)
		if !ok {
			now = st.old
		}
		d["oldText"], d["newText"] = clipDiff(st.old), clipDiff(now)
	case st.hasOld && oldS != "" && strings.Contains(st.old, oldS):
		n := 1
		if st.args["replace_all"] == true {
			n = -1
		}
		d["oldText"], d["newText"] = clipDiff(st.old), clipDiff(strings.Replace(st.old, oldS, newS, n))
	default:
		d["oldText"], d["newText"] = oldS, newS
	}
	return d
}

func clipDiff(s string) string {
	if len(s) > tileDiffMax {
		return strings.ToValidUTF8(s[:tileDiffMax], "")
	}
	return s
}

// A finished write's or edit's diff is kept with the session (up to
// tileKeepDiff a text), so a replay shows it as it was shown live.
const tileKeepDiff = 64 << 10

func diffKey(id string) string { return "tile_diff:" + id }

func (t *tileTranslator) keepDiff(id string, d map[string]any) {
	o, _ := d["oldText"].(string)
	n, _ := d["newText"].(string)
	if len(o) > tileKeepDiff || len(n) > tileKeepDiff {
		return
	}
	raw, _ := json.Marshal(d)
	_ = t.s.db.putSetting(diffKey(id), string(raw))
}

func (t *tileTranslator) keptDiff(id string) map[string]any {
	raw := t.s.db.getSetting(diffKey(id))
	if raw == "" {
		return nil
	}
	var d map[string]any
	if json.Unmarshal([]byte(raw), &d) != nil {
		return nil
	}
	return d
}

// toolResult is a tool row as an update: the call running, waiting for an
// approval, or done.
func (t *tileTranslator) toolResult(m *Message, replay bool) {
	id := m.ToolCallID
	st := t.calls[id]
	if st == nil {
		st = &tileCallState{name: m.Name, args: map[string]any{}}
		t.calls[id] = st
	}
	if isPlaceholder(m.Content) {
		status := "in_progress"
		if m.Content == toolAwaitingApproval {
			status = "pending"
		}
		if replay {
			status = "failed" // a call that never finished
		}
		if status != st.status {
			st.status = status
			t.send(map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": id, "status": status})
		}
		return
	}
	status := "completed"
	if tileFailed(m.Content) {
		status = "failed"
	}
	st.status = status
	text := m.Content
	switch st.name {
	case "ask_user":
		text = argStr(st.args, "question")
	case "finish":
		text = orStr(argStr(st.args, "result"), "Done.")
	}
	content := []any{}
	if d := t.diff(id, st, true); d != nil && status == "completed" {
		content = append(content, d)
		if !replay {
			t.keepDiff(id, d)
		}
	}
	if strings.TrimSpace(text) != "" {
		content = append(content, map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": text}})
	}
	u := map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": id, "status": status, "content": content}
	if st.name == "bash" || st.name == "bash_output" || st.name == "bash_kill" { // a command's output, as a terminal's
		meta := map[string]any{"terminal_output": map[string]any{"data": m.Content}}
		if code, ok := tileExitCode(m.Content); ok {
			meta["terminal_exit"] = map[string]any{"exit_code": code}
		}
		u["_meta"] = meta
	}
	t.send(u)
	if st.name == "todo" && status == "completed" {
		if items, err := parsePlan(st.args); err == nil {
			t.send(map[string]any{"sessionUpdate": acp.UpPlan, "entries": planEntries(items)})
		}
	}
}

// say is a line of the agent's, said outside a model's answer.
func (t *tileTranslator) say(text string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.send(chunkUpdate(acp.UpAgentChunk, text))
}

// output is a running call's output, live (tileToolOutput).
func (t *tileTranslator) output(id, chunk string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.send(map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": id,
		"_meta": map[string]any{"terminal_output_delta": map[string]any{"data": chunk}}})
}

// tileQuietNotes are the engine's notes that say nothing a person needs
// in this product (their effect shows on the calls themselves).
var tileQuietNotes = []string{"tool call(s) approved", "pending tool call(s) denied", "interrupted by the owner", "cancelled",
	"allowed once", "allowed for an hour in this conversation"}

// step is one journal step as an update: a compaction or a note as a
// finished card, a turn's error in words.
func (t *tileTranslator) step(st *Step, replay bool) {
	var d map[string]any
	_ = json.Unmarshal([]byte(st.Detail), &d)
	t.mu.Lock()
	defer t.mu.Unlock()
	switch st.Kind {
	case "compaction":
		t.noticeCard(fmt.Sprintf("xa-compact-%d", st.ID), "Compacted the conversation", compactionText(d))
	case "note":
		text, _ := d["text"].(string)
		for _, q := range tileQuietNotes {
			if text == q {
				return
			}
		}
		if text != "" {
			t.noticeCard(fmt.Sprintf("xa-note-%d", st.ID), firstLineOf(text), text)
		}
	case "error":
		msg, _ := d["error"].(string)
		t.send(chunkUpdate(acp.UpAgentChunk, "\n\n**The turn stopped.** "+tileWords(msg)))
	}
}

// noticeCard is something xbin says (not the model) as a finished card.
func (t *tileTranslator) noticeCard(id, title, text string) {
	t.send(map[string]any{"sessionUpdate": acp.UpToolCall, "toolCallId": id, "title": title, "kind": "other", "status": "completed",
		"content": []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": text}}}})
}

func firstLineOf(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return oneLineClip(s, 140)
}

// tileWords is an engine error as the person reads it here.
func tileWords(msg string) string {
	msg = strings.ReplaceAll(msg, "llm-gw ", "LLM connector ")
	return strings.TrimSpace(msg)
}

// compactionText says what a compaction did and why, with its numbers.
func compactionText(d map[string]any) string {
	n := func(k string) int { return toInt(d[k]) }
	var parts []string
	switch d["reason"] {
	case compactAsked:
		parts = append(parts, "Compacted on request.")
	case idleReason:
		parts = append(parts, "Compacted after a long pause.")
	default:
		parts = append(parts, fmt.Sprintf("The context reached %d tokens, past its budget of %d.", n("promptTokens"), n("budget")))
	}
	if s, _ := d["budgetFrom"].(string); s != "" {
		parts = append(parts, "Budget: "+s+".")
	}
	if m := n("masked"); m > 0 {
		parts = append(parts, fmt.Sprintf("%d old tool results shortened (about %d tokens saved; message_get restores one).", m, n("savedTokens")))
	}
	if m := n("messages"); m > 0 {
		parts = append(parts, fmt.Sprintf("%d earlier messages summarized.", m))
	}
	return strings.Join(parts, " ")
}

// runChanged follows the conversation's name.
func (t *tileTranslator) runChanged(data any) {
	d, _ := data.(map[string]any)
	title, _ := d["title"].(string)
	src, _ := d["titleSrc"].(string)
	if title == "" || (src != "auto" && src != "user") {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if title != t.title {
		t.title = title
		t.send(map[string]any{"sessionUpdate": acp.UpSessionInfo, "title": title})
	}
}

// replay streams the stored conversation back (session/load): its
// messages and the steps a person saw, in the order they were made, then
// its plan, usage and name as they stand.
func (ss *tileSession) replay() {
	msgs, _ := ss.db.messages(ss.root, false)
	steps, _ := ss.db.steps(ss.root)
	ss.tr.mu.Lock()
	ss.tr.text, ss.tr.think, ss.tr.calls, ss.tr.quiet = "", "", map[string]*tileCallState{}, false
	ss.tr.mu.Unlock()
	i, j := 0, 0
	for i < len(msgs) || j < len(steps) {
		if j >= len(steps) || (i < len(msgs) && msgs[i].Created <= steps[j].Created) {
			if msgs[i].Role != "system" {
				ss.tr.message(msgs[i], true)
			}
			i++
			continue
		}
		ss.tr.step(steps[j], true)
		j++
	}
	ss.tr.mu.Lock()
	if ss.tr.used > 0 {
		ss.tr.sendUsage()
	}
	ss.tr.mu.Unlock()
	if run, err := ss.db.getRun(ss.root); err == nil {
		ss.tr.runChanged(map[string]any{"title": run.Title, "titleSrc": run.TitleSrc})
	}
}

// --- a prompt's images --------------------------------------------------------------

// tileBlobs keeps the bytes of a session's binary files (a prompt's
// images) in the session's own folder beside its database.
type tileBlobs struct{ dir string }

func (b tileBlobs) path(p string) (string, error) {
	full := filepath.Join(b.dir, filepath.FromSlash(p))
	if !strings.HasPrefix(full, filepath.Clean(b.dir)+string(filepath.Separator)) {
		return "", fmt.Errorf("bad blob path %q", p)
	}
	return full, nil
}

func (b tileBlobs) Put(_ context.Context, p string, data []byte, _ string) error {
	full, err := b.path(p)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
		return err
	}
	return os.WriteFile(full, data, 0o600)
}

func (b tileBlobs) Get(_ context.Context, p string) ([]byte, error) {
	full, err := b.path(p)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(full)
}

func (b tileBlobs) Delete(_ context.Context, p string) error {
	full, err := b.path(p)
	if err != nil {
		return err
	}
	return os.Remove(full)
}
