// context.go — what the model sees: context assembly, tool names on the
// wire, and compaction.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"regexp"
	"strings"
	"time"
)

// assembleContext builds the message list sent to the model: a system
// message (base prompt + the pinned task + date + sandbox + the model's notes
// + skills + running summary) followed by the live (uncompacted) transcript,
// masked tool results as their stubs, and — appended to the last message,
// never stored — a coordinator's live block (live_prompt.go), then the task
// reminder (asks.go). An assistant message carries its stored meta, so a
// wire can replay the reasoning it produced. Everything before that end
// changes only when a compaction runs, a note is written or the day turns —
// so the provider's prompt cache keeps hitting. A fork's system message is
// worded as the run's it was forked from (as; promptAs, fork.go), over rows
// of its own, so its first call hits that run's cache.
func (ag *Agent) assembleContext(ctx context.Context, run *Run, cfg Config) ([]wireMsg, error) {
	mem, err := ag.db.memory(run.ID)
	if err != nil {
		return nil, err
	}
	asks, err := ag.db.asks(run.ID)
	if err != nil {
		return nil, err
	}
	as, _ := promptAs(run, cfg)
	from := ag.forkSource(cfg) // whose messages a fork's copies are, for the trace
	// Each piece is a section of the trace (trace_sections.go, D354): its
	// kind and where it came from, by offset — the text is as it always was.
	var sys sysSecs
	base := ag.coordSystemFor(as, cfg) // cfg.System, or a coordinator profile's as this build words it (coord_prompt.go)
	sys.addSplit(base, baseSecs(as, cfg, base))
	sys.add("sys.task", from.askProv(asks), ownTagSafe(taskBlock(asks))) // D133: verbatim, before anything the model wrote
	sys.add("sys.rule", goProv("reminderRule"), "\n\n"+reminderRule)
	if ag.hasLive(as) { // what the live block is, on every call of a conversation that has one (live_prompt.go)
		sys.add("sys.rule", goProv("liveRule"), "\n\n"+liveRule)
	}
	// Date only (not a full timestamp) keeps the system prefix stable within a
	// day, so prompt caching keeps hitting.
	sys.add("sys.date", goProv("traceDateLine"), traceDateLine(time.Now()))
	sys.add("sys.rule", goProv("unwatchedLine"), unwatchedLine(as, cfg))                            // a schedule's, watcher's or trigger's run: how to tell the person (notify.go)
	sys.add("sys.sandbox", &traceProv{Kind: "live", Name: "sandbox"}, sandboxPrompt(cfg))           // the bound sandbox; "" when none (sandbox_tools.go)
	sys.add("sys.project", &traceProv{Kind: "live", Name: "project"}, ag.projectPromptFor(as, cfg)) // a project's task or coordinator: # Project (project_gate.go)
	// any other profile's coordinator: its block (coord_prompt.go), which changes from call to call — so not
	// here but at the end of the last message, with the reminder (live_prompt.go)
	liveBlock := liveText(ag.coordPromptFor(as, cfg))
	sys.add("sys.notes", &traceProv{Kind: "memory", Name: "notes"}, ownTagSafe(notesBlock(mem))) // sorted: the same bytes every call
	if cfg.feature("skills") {
		if skills := ag.db.visibleSkills(ag.scopeOf(run, cfg)); len(skills) > 0 {
			var b strings.Builder
			b.WriteString(traceSkillsHead)
			for _, s := range skills {
				fmt.Fprintf(&b, "- %s: %s\n", s.Name, s.Description)
			}
			sys.add("sys.skills", &traceProv{Kind: "skill", Name: "list"}, b.String())
		}
	}
	live, err := ag.db.messages(run.ID, true)
	if err != nil {
		return nil, err
	}
	// Who said what, once more than one person is in the conversation (D83):
	// each person's message carries their id.
	senders := senders(live)
	shared := false
	if as.ParentID == 0 && len(senders) > 0 {
		shared = len(senders) > 1 || (run.Owner != "" && !senders[run.Owner])
	}
	if shared {
		sys.add("sys.shared", goProv("traceSharedLine"), traceSharedLine)
	}
	if run.Summary != "" {
		sys.add("sys.summary", ag.summaryProv(run), traceSummaryHead+ownTagSafe(run.Summary))
	}

	out := []wireMsg{{Role: "system", Content: sys.b.String(), trace: &msgTrace{kind: "sys.base", src: &traceProv{Kind: "config", Name: "system"}, secs: sys.secs}}}
	pos := make([]int, len(live))
	var jobs map[string]int
	lastID := int64(0) // the newest message the model sees
	for i, m := range live {
		pos[i] = -1
		if m.Role == "system" {
			continue // the base/system prompt is rebuilt above
		}
		pos[i] = len(out)
		lastID = m.ID
		var content any = m.Content
		stub := m.Masked && m.Role == "tool"
		if stub {
			if jobs == nil {
				jobs = ag.db.jobsByCall(run.ID, live)
			}
			content = maskStub(m, jobs[m.ToolCallID])
		}
		if m.Role == "user" {
			content = contentValue(m.Content)
			if s, ok := content.(string); ok {
				if line := wsAboutLine(m); line != "" { // what the person attached to it (ws_context.go)
					s = line + "\n" + s
				}
				if line := wsInsteadLine(m); line != "" { // what it took the place of (ws_instead.go, D335)
					s = line + "\n" + s
				}
				if line := tileStoppedLine(m); line != "" { // the turn before it, stopped by the person (tile_session.go)
					s = line + "\n" + s
				}
				content = s
			}
			if s, ok := content.(string); ok && shared {
				if who := senderOf(m); who != "" {
					content = "[" + who + "] " + s
				}
			}
		}
		// xbin's own tags in anything that is not xbin's — a tool's result, a tile agent's words, a person's
		// paste — are defused here, where every message passes: only the reminder below is the reminder
		wm := wireMsg{Role: m.Role, Content: ownTagSafeContent(content), Name: m.Name, ToolCallID: m.ToolCallID, trace: from.msgTrace(m, stub)}
		if m.ToolCalls != "" {
			_ = json.Unmarshal([]byte(m.ToolCalls), &wm.ToolCalls)
		}
		if m.Role == "assistant" && len(m.Meta) > 0 {
			var meta msgMeta
			if json.Unmarshal(m.Meta, &meta) == nil && (len(meta.ReasoningRaw) > 0 || meta.ReplayField != "") {
				// the reasoning it was answered with rides with it (D249): a wire sends it back only to its source
				// (sameSource); a message compacted away takes its reasoning with it — it is never sent on its own
				meta.Reasoning = ownTagSafe(meta.Reasoning)
				wm.Replay = &meta
			}
		}
		out = append(out, wm)
	}
	// Images are added here, at assembly, and never stored (attach.go).
	out = ag.withImages(ctx, run, cfg, live, out, pos)
	// The live block, then the reminder: the task's title and latest
	// request, unless the last message is that request; the one-time note
	// after a compaction.
	var latest *Ask
	if len(asks) > 0 {
		latest = asks[len(asks)-1]
	}
	return withTail(out, liveBlock, reminderText(run.Title, latest, latest != nil && latest.MsgID != lastID, run.CompactNote, ag.standingLine(run, cfg))), nil
}

// validateWire checks the provider's contract before a request goes out:
// every assistant tool_calls block is followed immediately by exactly one
// tool message per call, and no tool message appears anywhere else.
func validateWire(msgs []wireMsg) error {
	for i := 0; i < len(msgs); i++ {
		m := msgs[i]
		switch m.Role {
		case "tool":
			return fmt.Errorf("message %d: a tool result with no call before it (%s)", i, m.ToolCallID)
		case "assistant":
			if len(m.ToolCalls) == 0 {
				continue
			}
			want := map[string]bool{}
			for _, c := range m.ToolCalls {
				if c.ID == "" {
					return fmt.Errorf("message %d: a tool call without an id", i)
				}
				want[c.ID] = true
			}
			j := i + 1
			for ; j < len(msgs) && msgs[j].Role == "tool"; j++ {
				if !want[msgs[j].ToolCallID] {
					return fmt.Errorf("message %d: result %s answers no call of this block (or answers one twice)", j, msgs[j].ToolCallID)
				}
				delete(want, msgs[j].ToolCallID)
			}
			if len(want) > 0 {
				return fmt.Errorf("message %d: %d tool call(s) without a result", i, len(want))
			}
			i = j - 1
		}
	}
	return nil
}

// --- tool names on the wire ---------------------------------------------------

// OpenAI-compatible providers accept tool names matching this; MCP tools are
// named "mcp:<server>:<tool>" internally (routing needs the server), so the
// name is translated at the wire boundary, both ways, per request.
var wireNameOK = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
var wireNameBad = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

func wireToolName(name string) string {
	if wireNameOK.MatchString(name) {
		return name
	}
	s := wireNameBad.ReplaceAllString(name, "_")
	if len(s) > 64 || s != name {
		h := fnv.New32a()
		_, _ = h.Write([]byte(name))
		suffix := fmt.Sprintf("_%08x", h.Sum32())
		if len(s) > 64-len(suffix) {
			s = s[:64-len(suffix)]
		}
		s += suffix
	}
	return s
}

// wireNames rewrites the tool names in a request; back maps a wire name to
// the internal one for the reply.
func wireNames(msgs []wireMsg, specs []toolSpec) ([]wireMsg, []toolSpec, map[string]string) {
	back := map[string]string{}
	name := func(n string) string {
		w := wireToolName(n)
		if w != n {
			back[w] = n
		}
		return w
	}
	outSpecs := make([]toolSpec, len(specs))
	for i, s := range specs {
		outSpecs[i] = s
		outSpecs[i].Function.Name = name(s.Function.Name)
	}
	outMsgs := make([]wireMsg, len(msgs))
	for i, m := range msgs {
		outMsgs[i] = m
		if len(m.ToolCalls) > 0 {
			calls := make([]toolCall, len(m.ToolCalls))
			copy(calls, m.ToolCalls)
			for j := range calls {
				calls[j].Function.Name = name(calls[j].Function.Name)
			}
			outMsgs[i].ToolCalls = calls
		}
		if m.Role == "tool" && m.Name != "" {
			outMsgs[i].Name = name(m.Name)
		}
	}
	return outMsgs, outSpecs, back
}

// --- compaction (compact.go) ---------------------------------------------------

// consumeCompact marks the compaction requests queued for a run delivered
// (an undo's row is its own: undo_compact.go).
func (e *Engine) consumeCompact(runID int64) {
	var ids []int64
	_ = e.fenced(func(t *DB) error {
		for _, r := range t.inboxRows(`WHERE run_id=? AND kind='compact' AND delivered_at=0 AND NOT `+undoRowSQL, runID) {
			if t.consume(r.ID, 0) {
				ids = append(ids, r.ID)
			}
		}
		return nil
	})
	for _, id := range ids {
		e.delivered(id)
	}
}

// senderOf is who wrote a user message ("" for the agent's own prompts).
func senderOf(m *Message) string {
	if m.Role != "user" || len(m.Meta) == 0 {
		return ""
	}
	var meta msgMeta
	_ = json.Unmarshal(m.Meta, &meta)
	return meta.Sender
}

func senders(msgs []*Message) map[string]bool {
	out := map[string]bool{}
	for _, m := range msgs {
		if s := senderOf(m); s != "" {
			out[s] = true
		}
	}
	return out
}
