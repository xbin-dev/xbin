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
// What a sub-agent does goes out the same way, tagged with the card of the
// call that started it (tile_kids.go).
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
	runs  map[int64]*tileRunView // the conversation's, and each of its sub-agents'
	kids  map[string]*tileKid    // while a stored conversation is replayed: its delegations, by their call
	title string
	used  int // the last call's tokens (prompt and completion)
	in    int // …its prompt tokens (said to xbind in analyst mode: tile_analyst.go)
	model string
	quiet bool // a session being reopened: nothing is said until its replay
}

// tileRunView is one run as the session tells it: what its draft streamed,
// its calls, and — a sub-agent's — the card it works under (tile_kids.go).
type tileRunView struct {
	run   int64
	kid   *tileKid // nil: the conversation itself
	text  string   // what the draft in flight streamed of the answer
	think string   // and of the thinking
	calls map[string]*tileCallState
}

// tileCallState is a tool call as the session told it.
type tileCallState struct {
	name    string
	args    map[string]any
	status  string
	old     string // a write's or an edit's file before it
	hasOld  bool
	changed *tileChange // what the call itself wrote (tile_kids_files.go)
	kid     *tileKid    // the sub-agent (or workflow) the call started: its card ends with that one's work
}

// view is run's view (t.mu held); nil: a run whose words the session
// doesn't tell (a workflow, whose card is its view, and its agents; one
// whose card isn't known).
func (t *tileTranslator) view(run int64) *tileRunView {
	if v := t.runs[run]; v != nil {
		if v.kid != nil && v.kid.flow != nil {
			return nil
		}
		return v
	}
	if run != t.s.root {
		return nil
	}
	v := &tileRunView{run: run, calls: map[string]*tileCallState{}}
	if t.runs == nil {
		t.runs = map[int64]*tileRunView{}
	}
	t.runs[run] = v
	return v
}

// wire is a call's id on the wire, the session's own: a sub-agent's call is
// named with its run, since two runs may use one id.
func (v *tileRunView) wire(id string) string {
	if v.kid == nil {
		return id
	}
	return fmt.Sprintf("%d-%s", v.run, id)
}

// onEvent is the session engine's hub tap.
func (ss *tileSession) onEvent(ev *Event) {
	if ss.root == 0 || ev.Root != ss.root {
		return
	}
	switch ev.Type {
	case evRun:
		ss.kickTurn()
		if ev.Run == ss.root {
			ss.tr.runChanged(ev.Data)
		} else {
			ss.tr.kidMoved(ev.Run)
		}
	case evInbox:
		ss.kickTurn()
	case evLink:
		ss.kickTurn()
		v, _ := ev.Data.(map[string]any)
		id, _ := v["id"].(int64)
		if l, err := ss.db.getLink(id); err == nil {
			ss.tr.linkMoved(l)
		}
	case evWorkflow:
		ss.tr.workflowMoved(ev)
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
			ss.tr.step(st)
		}
	}
}

// send is one session/update of v's (t.mu held): a sub-agent's says whose
// card it belongs under.
func (t *tileTranslator) sendOf(v *tileRunView, u map[string]any) {
	if v.kid != nil {
		xbinMeta(u)["parentToolUseId"] = v.kid.card
	}
	t.send(u)
}

// xbinMeta is u's _meta.xbin, made when it has none.
func xbinMeta(u map[string]any) map[string]any {
	meta, _ := u["_meta"].(map[string]any)
	if meta == nil {
		meta = map[string]any{}
		u["_meta"] = meta
	}
	x, _ := meta["xbin"].(map[string]any)
	if x == nil {
		x = map[string]any{}
		meta["xbin"] = x
	}
	return x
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
	v := t.view(ev.Run)
	if v == nil {
		return
	}
	cur, kind := &v.text, acp.UpAgentChunk
	if ev.Type == evThinking {
		cur, kind = &v.think, acp.UpThoughtChunk
	}
	if text == "" {
		v.text, v.think = "", "" // a call begins (draftStart); what the last one streamed is its message's
		return
	}
	if !strings.HasPrefix(text, *cur) {
		*cur = text // never a retraction: what was said stays said
		return
	}
	if delta := text[len(*cur):]; delta != "" {
		*cur = text
		t.sendOf(v, msgChunk(kind, delta, msgID))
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
	t.messageLocked(m, replay)
}

func (t *tileTranslator) messageLocked(m *Message, replay bool) {
	v := t.view(m.RunID)
	if v == nil || v.kid != nil && (v.kid.ended || m.Seq <= v.kid.from) {
		return
	}
	switch m.Role {
	case "user": // a sub-agent's: its task and its messages are on its card already
		if replay && v.kid == nil && strings.TrimSpace(m.Content) != "" {
			t.send(msgChunk(acp.UpUserChunk, userText(m.Content), traceMsgID(m)))
		}
	case "assistant":
		var meta msgMeta
		_ = json.Unmarshal(m.Meta, &meta)
		if r := rest(meta.Reasoning, v.think); r != "" {
			t.sendOf(v, msgChunk(acp.UpThoughtChunk, r, traceMsgID(m)))
		}
		if r := rest(m.Content, v.text); strings.TrimSpace(r) != "" {
			t.sendOf(v, msgChunk(acp.UpAgentChunk, r, traceMsgID(m)))
		}
		v.text, v.think = "", ""
		var calls []toolCall
		_ = json.Unmarshal([]byte(m.ToolCalls), &calls)
		for _, tc := range calls {
			args := decodeArgs(tc.Function.Arguments)
			st := &tileCallState{name: tc.Function.Name, args: args, status: "pending"}
			if !replay && (st.name == "write" || st.name == "edit") {
				st.old, st.hasOld = tileOldText(tileAbs(t.s.cwd, t.s.srv.env.Home, argStr(args, "path")))
			}
			v.calls[tc.ID] = st
			f := t.toolCallFieldsLocked(v, tc.ID, st.name, args, false)
			f["sessionUpdate"], f["status"] = acp.UpToolCall, "pending"
			t.sendOf(v, f)
			if replay && v.kid == nil {
				t.replayKid(v, tc.ID)
			}
		}
		if v.kid != nil {
			if !replay {
				t.kidStats(v.kid) // its tokens are its card's, never the session's context figure
			}
		} else if meta.Usage != nil {
			t.used, t.in, t.model = meta.Usage.PromptTokens+meta.Usage.CompletionTokens, meta.Usage.PromptTokens, meta.Model
			if !replay {
				t.sendUsage()
			}
		}
	case "tool":
		t.toolResult(v, m, replay)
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
func (t *tileTranslator) toolCallFields(run int64, id, name string, args map[string]any, withDiff bool) map[string]any {
	t.mu.Lock()
	defer t.mu.Unlock()
	v := t.view(run)
	if v == nil { // a workflow's agent: no card of its own, but what it asks is asked (tile_perm.go)
		v = &tileRunView{run: run, kid: &tileKid{run: run, card: t.cardAbove(run)}, calls: map[string]*tileCallState{}}
	}
	f := t.toolCallFieldsLocked(v, id, name, args, withDiff)
	if v.kid != nil && v.kid.card != "" {
		xbinMeta(f)["parentToolUseId"] = v.kid.card
	}
	return f
}

func (t *tileTranslator) toolCallFieldsLocked(v *tileRunView, id, name string, args map[string]any, withDiff bool) map[string]any {
	raw := map[string]any{}
	for k, v := range args {
		if k != summaryParam {
			raw[k] = v
		}
	}
	if s := strings.TrimSpace(argStr(args, summaryParam)); s != "" && raw["description"] == nil {
		raw["description"] = s // the call's one line for the person: the clients' headline
	}
	f := map[string]any{"toolCallId": v.wire(id), "title": tileToolTitle(name, args), "kind": tileToolKind(name), "rawInput": raw, "name": name}
	switch {
	case name == "subagent_spawn":
		kidCard(f, raw)
	case name == "workflow" && raw["description"] == nil:
		raw["description"] = "Run a workflow" // never without one: a client would head the card with the script
	}
	if locs := tileLocations(name, args, t.s.cwd, t.s.srv.env.Home); locs != nil {
		f["locations"] = locs
	}
	if withDiff {
		st := v.calls[id]
		if st == nil {
			st = &tileCallState{name: name, args: args}
			st.old, st.hasOld = tileOldText(tileAbs(t.s.cwd, t.s.srv.env.Home, argStr(args, "path")))
		}
		if d := t.diff(v.wire(id), st, false); d != nil {
			f["content"] = []any{d}
		}
	}
	return f
}

// diff is a write's or an edit's change as an ACP diff block: the whole
// file before and after where the session read it, else the edit's own
// two texts. done: the call ran — what it wrote is what the call itself
// said it replaced and with what (tileWrote), never the file as it is now:
// another run may have changed it since.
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
	case done && st.changed != nil:
		d["oldText"], d["newText"] = nil, clipDiff(st.changed.now)
		if st.changed.had {
			d["oldText"] = clipDiff(st.changed.old)
		}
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
func (t *tileTranslator) toolResult(v *tileRunView, m *Message, replay bool) {
	st := v.calls[m.ToolCallID]
	if st == nil && v.kid != nil {
		return // no call this card told of: a fork's copy of the conversation's
	}
	if st == nil {
		st = &tileCallState{name: m.Name, args: map[string]any{}}
		v.calls[m.ToolCallID] = st
	}
	if st.kid != nil {
		return // what the model is told of the start, or of the answer: the card follows the sub-agent (tile_kids.go)
	}
	id := v.wire(m.ToolCallID)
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
			t.sendOf(v, map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": id, "status": status})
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
	t.sendOf(v, u)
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
func (t *tileTranslator) output(run int64, id, chunk string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	v := t.view(run)
	if v == nil || v.kid != nil && v.kid.ended {
		return
	}
	t.sendOf(v, map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": v.wire(id),
		"_meta": map[string]any{"terminal_output_delta": map[string]any{"data": chunk}}})
}

// tileQuietNotes are the engine's notes that say nothing a person needs
// in this product (their effect shows on the calls themselves).
var tileQuietNotes = []string{"tool call(s) approved", "pending tool call(s) denied", "interrupted by the owner", "cancelled",
	"allowed once", "allowed for an hour in this conversation"}

// step is one journal step as an update: a compaction or a note as a
// finished card, a turn's error in words.
func (t *tileTranslator) step(st *Step) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.stepLocked(st)
}

func (t *tileTranslator) stepLocked(st *Step) {
	var d map[string]any
	_ = json.Unmarshal([]byte(st.Detail), &d)
	if st.Kind == "spawn" {
		t.kidSpawned(st.RunID, d)
		return
	}
	v := t.view(st.RunID)
	if v == nil {
		return
	}
	switch st.Kind {
	case "compaction":
		t.noticeCard(v, fmt.Sprintf("xa-compact-%d", st.ID), "Compacted the conversation", compactionText(d))
	case "note":
		text, _ := d["text"].(string)
		if t.quietKidNote(v, text) {
			return
		}
		for _, q := range tileQuietNotes {
			if text == q {
				return
			}
		}
		if text != "" {
			more, _ := d["more"].(string)
			t.noticeCard(v, fmt.Sprintf("xa-note-%d", st.ID), firstLineOf(text), orStr(more, text))
		}
	case "error":
		if v.kid != nil {
			return // its card ends with it
		}
		msg, _ := d["error"].(string)
		t.send(chunkUpdate(acp.UpAgentChunk, "\n\n**The turn stopped.** "+tileWords(msg)))
		if more, _ := d["more"].(string); more != "" {
			t.noticeCard(v, fmt.Sprintf("xa-note-%d", st.ID), "Details", "```\n"+more+"\n```")
		}
	}
}

// noticeCard is something xbin says (not the model) as a finished card.
func (t *tileTranslator) noticeCard(v *tileRunView, id, title, text string) {
	t.sendOf(v, map[string]any{"sessionUpdate": acp.UpToolCall, "toolCallId": id, "title": title, "kind": "other", "status": "completed",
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
		if after := n("afterTokens"); after > 0 {
			parts = append(parts, fmt.Sprintf("%s tokens → %s tokens.", amountWords(n("promptTokens")), amountWords(after)))
		}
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
