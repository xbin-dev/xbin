package term

// subtools.go — the door's four tools for sub-agents (D345;
// docs/agent-tools.md §Sub-agents): agent_spawn, agent_message,
// agent_status, agent_cancel. Offered only to a session of xbin Agent's
// provider that is no sub-agent itself and holds the tile API, whose
// workspace allows sub-agents and whose person switched them on (Offered,
// asked at every list and call). No call blocks long: a wait is 45 s by
// default (an MCP client may give up after about a minute), wait_seconds
// longer, at most ten minutes; what isn't there by then comes as a message.
//
// The parent never answers a child's permission request or question,
// changes its mode, reads its environment or reaches a session that is not
// its own child: no tool here does the first three, and every one that
// names a session finds it among the caller's children (childOf).

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/agenttools"
)

// SubSwitches are what the tools ask at each list and call: the
// workspace's policy, and a person's switch and choices.
type SubSwitches struct {
	Allowed func() bool                // the workspace lets coding agents start sub-agents (nil: yes)
	Prefs   func(user string) SubPrefs // the person's preferences (user: the session's home key; nil: off)
}

// subOffered is the tools' Offered: xbin Agent, no sub-agent, the tile
// API, the workspace's policy and the person's switch.
func (sw SubSwitches) subOffered(s agenttools.Session) bool {
	return s.Provider == subParentProvider && s.Parent == "" && s.API &&
		(sw.Allowed == nil || sw.Allowed()) && sw.Prefs != nil && sw.Prefs(s.Person).On
}

// subRules joins the door's instructions while the tools are offered.
const subRules = `Other coding agents (agent_spawn, agent_message, agent_status, agent_cancel): when the person asks for one (Claude Code, Codex, …), you can start it on this tile as a sub-agent in a session of its own, on the same files, for the same person. For help of your own use your own sub-agents (subagent_spawn). Such a sub-agent knows nothing of this conversation: its task must say everything. At most 3 work at once. A call waits about 45 seconds by default; what isn't done by then comes to you as a message from xbin when it is (marked as a sub-agent's, not the person's). A sub-agent that asks the person something waits for them: only they can answer it, in its own tab — you are told, once, and told again when it finishes. You can't answer its questions or approvals, change its mode or read its environment.`

// waitArgs is the waiting part of a call.
type waitArgs struct {
	Wait        *bool    `json:"wait"`
	WaitSeconds *float64 `json:"wait_seconds"`
}

// dur is how long the call waits (0: not at all).
func (a waitArgs) dur(waitByDefault bool) (time.Duration, error) {
	if a.Wait != nil && !*a.Wait {
		return 0, nil
	}
	if a.WaitSeconds != nil {
		s := *a.WaitSeconds
		if s < 0 || s > SubWaitMax.Seconds() {
			return 0, SubRefusal(fmt.Sprintf("wait_seconds: from 0 to %d", int(SubWaitMax.Seconds())))
		}
		return time.Duration(s * float64(time.Second)), nil
	}
	if a.Wait == nil && !waitByDefault {
		return 0, nil
	}
	return SubWaitDefault, nil
}

const waitSchema = `"wait": {"type": "boolean", "description": "wait for its result (default true): about 45 seconds, or wait_seconds"},
    "wait_seconds": {"type": "number", "minimum": 0, "maximum": 600, "description": "how long to wait, up to 600 (use more than 45 only if your MCP client waits that long for a tool)"}`

// SubagentTools are the four tools, for boot's registry: of answers the
// term manager at each call (boot registers the door's tools before the
// manager is in place).
func SubagentTools(of func() *Manager, sw SubSwitches) []agenttools.Tool {
	off := sw.subOffered
	return []agenttools.Tool{
		{Name: "agent_spawn", Title: "Start a sub-agent", Offered: off, Rules: subRules,
			Description: "Start another coding agent (Claude Code, Codex, Gemini CLI, OpenCode, xbin Agent — what this tile and the person allow) as a sub-agent on this tile, on a task: when the person asks for one. It is a session of its own on the same files: it knows nothing of this conversation, so the task must say everything it needs. Answers its id and, when it finished within the wait, its answer and the files its turn changed.",
			Schema: json.RawMessage(`{"type": "object", "properties": {
    "task": {"type": "string", "description": "the whole task: what to do, where, what done looks like"},
    "harness": {"type": "string", "description": "the coding agent: claude, codex, gemini, opencode, xbin (default: the person's choice for sub-agents, else the first that can run)"},
    "label": {"type": "string", "description": "a few words people see for it"},
    ` + waitSchema + `}, "required": ["task"], "additionalProperties": false}`),
			Handle: func(ctx context.Context, s agenttools.Session, args json.RawMessage) (agenttools.Result, error) {
				m := of()
				if m == nil {
					return agenttools.Errorf("sub-agents aren't available in this xbind yet"), nil
				}
				var a struct {
					Task, Harness, Label string
					waitArgs
				}
				if err := decodeSub(args, &a); err != nil {
					return agenttools.Result{}, err
				}
				d, err := a.dur(true)
				if err != nil {
					return agenttools.Errorf("%s", err.Error()), nil
				}
				v, err := m.SubSpawn(s.ID, SubSpawnReq{Harness: a.Harness, Task: a.Task, Label: a.Label, Prefs: sw.Prefs(s.Person)})
				if err != nil {
					return agenttools.Errorf("%s", err.Error()), nil
				}
				if d == 0 {
					return viewResult(v, "started"), nil
				}
				return m.subWaitResult(ctx, s.ID, []string{v.ID}, d, false), nil
			}},
		{Name: "agent_message", Title: "Message a sub-agent", Offered: off,
			Description: "Send a follow-up to one of this session's sub-agents: it goes in as its next prompt (taken at its next step, or held for its turn's end, if it is working).",
			Schema: json.RawMessage(`{"type": "object", "properties": {
    "id": {"type": "string", "description": "the sub-agent's id"},
    "text": {"type": "string", "description": "the message"},
    ` + waitSchema + `}, "required": ["id", "text"], "additionalProperties": false}`),
			Handle: func(ctx context.Context, s agenttools.Session, args json.RawMessage) (agenttools.Result, error) {
				m := of()
				if m == nil {
					return agenttools.Errorf("sub-agents aren't available in this xbind yet"), nil
				}
				var a struct {
					ID, Text string
					waitArgs
				}
				if err := decodeSub(args, &a); err != nil {
					return agenttools.Result{}, err
				}
				d, err := a.dur(true)
				if err != nil {
					return agenttools.Errorf("%s", err.Error()), nil
				}
				outcome, err := m.SubMessage(ctx, s.ID, a.ID, a.Text)
				if err != nil {
					return agenttools.Errorf("%s", err.Error()), nil
				}
				if d == 0 {
					v, _ := m.SubStatus(s.ID, a.ID)
					return viewResult(v, outcome), nil
				}
				return m.subWaitResult(ctx, s.ID, []string{a.ID}, d, false), nil
			}},
		{Name: "agent_status", Title: "Sub-agents' state", Offered: off,
			Description: "One sub-agent's state, last answer and changed files — or, without an id, every sub-agent of this session. With wait_seconds, waits for a change first.",
			Schema: json.RawMessage(`{"type": "object", "properties": {
    "id": {"type": "string", "description": "the sub-agent's id (absent: all of them)"},
    "wait_seconds": {"type": "number", "minimum": 0, "maximum": 600, "description": "wait up to this long for a change in its state (or any one's) first"}}, "additionalProperties": false}`),
			Handle: func(ctx context.Context, s agenttools.Session, args json.RawMessage) (agenttools.Result, error) {
				m := of()
				if m == nil {
					return agenttools.Errorf("sub-agents aren't available in this xbind yet"), nil
				}
				var a struct {
					ID          string
					WaitSeconds *float64 `json:"wait_seconds"`
				}
				if err := decodeSub(args, &a); err != nil {
					return agenttools.Result{}, err
				}
				d, err := waitArgs{WaitSeconds: a.WaitSeconds}.dur(false)
				if err != nil {
					return agenttools.Errorf("%s", err.Error()), nil
				}
				ids := []string{a.ID}
				if a.ID == "" {
					vs, err := m.SubList(s.ID)
					if err != nil {
						return agenttools.Errorf("%s", err.Error()), nil
					}
					if d == 0 || len(vs) == 0 {
						return listResult(vs), nil
					}
					ids = ids[:0]
					for _, v := range vs {
						ids = append(ids, v.ID)
					}
				} else if d == 0 {
					v, err := m.SubStatus(s.ID, a.ID)
					if err != nil {
						return agenttools.Errorf("%s", err.Error()), nil
					}
					return viewResult(v, ""), nil
				}
				return m.subWaitResult(ctx, s.ID, ids, d, true), nil
			}},
		{Name: "agent_cancel", Title: "Stop a sub-agent", Offered: off,
			Description: "Stop one of this session's sub-agents: its running turn (it stays, for a follow-up), or — with end — the sub-agent itself (its transcript stays in the person's history).",
			Schema: json.RawMessage(`{"type": "object", "properties": {
    "id": {"type": "string", "description": "the sub-agent's id"},
    "end": {"type": "boolean", "description": "end the sub-agent, not only its turn"}}, "required": ["id"], "additionalProperties": false}`),
			Handle: func(ctx context.Context, s agenttools.Session, args json.RawMessage) (agenttools.Result, error) {
				m := of()
				if m == nil {
					return agenttools.Errorf("sub-agents aren't available in this xbind yet"), nil
				}
				var a struct {
					ID  string
					End bool
				}
				if err := decodeSub(args, &a); err != nil {
					return agenttools.Result{}, err
				}
				text, err := m.SubCancel(s.ID, a.ID, a.End)
				if err != nil {
					return agenttools.Errorf("%s", err.Error()), nil
				}
				return agenttools.Result{Text: text}, nil
			}},
	}
}

// decodeSub decodes a call's arguments, refusing unknown keys.
func decodeSub(args json.RawMessage, v any) error { return agenttools.DecodeArgs(args, v) }

// SubMessage sends text to child id of caller as its next prompt — from
// the parent, not its person — and answers how it was taken. A child that
// rests counts as working from here: refused past SubWorkingMax.
func (m *Manager) SubMessage(ctx context.Context, callerID, id, text string) (string, error) {
	child, err := m.childOf(callerID, id)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(text) == "" {
		return "", SubRefusal("text is empty")
	}
	if len(text) > maxSubTask {
		return "", SubRefusal(fmt.Sprintf("text is over the %d bytes a message may be", maxSubTask))
	}
	subMu.Lock()
	c, pn := nodeOf(child), nodeOf(child.parentLocked())
	state := c.state
	working, _ := pn.counts()
	subMu.Unlock()
	switch {
	case state == SubEnded:
		return "", SubRefusal("that sub-agent has ended: start a new one (agent_spawn)")
	case state != SubWorking && state != SubNeeds && state != SubStarting && working >= SubWorkingMax:
		return "", SubRefusal(fmt.Sprintf("this session has %d sub-agents working, the most at once: wait for one to finish first", working))
	}
	res, err := m.AgentQueue(ctx, child.ID, agent.Prompt{Text: text, From: FromParent}, false)
	if err != nil {
		return "", SubRefusal("the message didn't go in: " + err.Error())
	}
	switch res.Outcome {
	case QueueSteered:
		return "taken in at its next step", nil
	case QueueHeld:
		return "held: it goes in when its turn ends", nil
	}
	return "sent: it works on it now", nil
}

// parentLocked is a child's parent session. subMu held.
func (s *Session) parentLocked() *Session {
	if n := nodeOf(s); n != nil {
		return n.parent
	}
	return nil
}

// SubStatus is child id of caller as the parent reads it.
func (m *Manager) SubStatus(callerID, id string) (SubView, error) {
	child, err := m.childOf(callerID, id)
	if err != nil {
		return SubView{}, err
	}
	subMu.Lock()
	defer subMu.Unlock()
	return nodeOf(child).view(child.ID), nil
}

// SubList is every child caller has (ended ones too, the newest kept).
func (m *Manager) SubList(callerID string) ([]SubView, error) {
	parent, err := m.subParentOf(callerID)
	if err != nil {
		return nil, err
	}
	subMu.Lock()
	defer subMu.Unlock()
	out := []SubView{}
	if pn := nodeOf(parent); pn != nil {
		for _, k := range pn.kids {
			out = append(out, nodeOf(k).view(k.ID))
		}
	}
	return out, nil
}

// SubCancel stops child id's running turn, or (end) ends it.
func (m *Manager) SubCancel(callerID, id string, end bool) (string, error) {
	child, err := m.childOf(callerID, id)
	if err != nil {
		return "", err
	}
	turn := child.agent.turnNow()
	subMu.Lock()
	c := nodeOf(child)
	state, label := c.state, c.label
	if state != SubEnded {
		c.quiet = turn // its stop is the parent's own doing: no news to it
	}
	subMu.Unlock()
	if state == SubEnded {
		return fmt.Sprintf("Sub-agent %s (%q) has ended already.", child.ID, label), nil
	}
	if end {
		m.endChild(child, "This sub-agent was ended by the session that started it.")
		return fmt.Sprintf("Sub-agent %s (%q) is ending; its transcript stays in the person's history.", child.ID, label), nil
	}
	if state == SubIdle || state == SubError {
		return fmt.Sprintf("Sub-agent %s (%q) has no turn running.", child.ID, label), nil
	}
	if err := m.AgentCancel(child.ID); err != nil {
		return "", SubRefusal("its turn couldn't be stopped: " + err.Error())
	}
	return fmt.Sprintf("Sub-agent %s (%q): its turn is being stopped. It stays for a follow-up (agent_message), or end it (agent_cancel with end).", child.ID, label), nil
}

// turnNow is the turn the session is on.
func (st *agentState) turnNow() uint64 {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.turn
}

// subWaitResult waits on children ids of caller (subAwait) and says what
// came — change: a status call's wait, for which any move counts.
func (m *Manager) subWaitResult(ctx context.Context, callerID string, ids []string, d time.Duration, change bool) agenttools.Result {
	var kids []*Session
	for _, id := range ids {
		k, err := m.childOf(callerID, id)
		if err != nil {
			return agenttools.Errorf("%s", err.Error())
		}
		kids = append(kids, k)
	}
	parent, _ := m.subParentOf(callerID)
	got, all := m.subAwait(ctx, parent, kids, d, change)
	if len(got) == 0 { // the time ran out
		if len(all) == 1 {
			return viewResult(all[0], "waiting")
		}
		return listResult(all)
	}
	if len(got) == 1 {
		return viewResult(got[0], "")
	}
	return listResult(got)
}

// subAwait waits up to d for something kids (children of parent) have for
// it: a result nobody was given (taken for this call), a wait for the
// person it wasn't told of — or, with change, any move. It answers what
// came (nil when the time ran out or ctx ended) and every kid as it stands.
func (m *Manager) subAwait(ctx context.Context, parent *Session, kids []*Session, d time.Duration, change bool) (got, all []SubView) {
	type was struct {
		state, needs string
		turn, res    uint64
	}
	subMu.Lock()
	pn := nodeOf(parent)
	seen := make([]was, len(kids))
	for i, k := range kids {
		c := nodeOf(k)
		c.waiting++
		seen[i] = was{c.state, c.needs, c.turn, 0}
		if c.res != nil {
			seen[i].res = c.res.Turn
		}
	}
	subMu.Unlock()
	var taken []func() // what this call took, to give back if its answer can't go out
	defer func() {
		var sends [][2]string
		subMu.Lock()
		if ctx.Err() != nil {
			for _, undo := range taken {
				undo()
			}
		}
		for _, k := range kids {
			c := nodeOf(k)
			c.waiting--
			if msg := c.news(k.ID); msg != "" { // what came while it waited and it didn't take
				sends = append(sends, [2]string{k.ID, msg})
			}
		}
		subMu.Unlock()
		for _, s := range sends {
			m.subSend(parent, s[0], s[1])
		}
	}()
	timer := time.NewTimer(d)
	defer timer.Stop()
	for {
		subMu.Lock()
		got, all = nil, nil
		for i, k := range kids {
			c := nodeOf(k)
			v := c.view(k.ID)
			all = append(all, v)
			switch {
			case c.res != nil && c.delivered < c.res.Turn:
				prev := c.delivered
				c.delivered, c.idleSince = c.res.Turn, time.Now()
				taken = append(taken, func() { c.delivered = prev })
				got = append(got, v)
			case c.state == SubNeeds && c.told < c.turn:
				prev := c.told
				c.told = c.turn
				taken = append(taken, func() { c.told = prev })
				got = append(got, v)
			case change && (seen[i] != was{c.state, c.needs, c.turn, v.ResultTurn}):
				got = append(got, v)
			case c.state == SubEnded && seen[i].state != SubEnded:
				got = append(got, v)
			}
		}
		ch := pn.waitCh()
		subMu.Unlock()
		if len(got) > 0 {
			return got, all
		}
		select {
		case <-ch:
		case <-timer.C:
			return nil, all
		case <-ctx.Done():
			return nil, all
		}
	}
}

// ---- the words ----

// viewResult is one child as a tool's answer: its words and the view as
// structured content. how: what the call did ("started", "waiting", …).
func viewResult(v SubView, how string) agenttools.Result {
	return agenttools.Result{Text: statusWords(v, how), Structured: map[string]any{"subagent": v}}
}

// listResult is several children as a tool's answer.
func listResult(vs []SubView) agenttools.Result {
	if len(vs) == 0 {
		return agenttools.Result{Text: "This session has no sub-agents.", Structured: map[string]any{"subagents": vs}}
	}
	var b strings.Builder
	for i, v := range vs {
		if i > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(statusWords(v, ""))
	}
	return agenttools.Result{Text: b.String(), Structured: map[string]any{"subagents": vs}}
}

// whoWords names a child: `Sub-agent 3f9a2c1b "Fix the parser" (Claude Code)`.
func whoWords(v SubView) string {
	return fmt.Sprintf("Sub-agent %s %q (%s)", v.ID, v.Label, v.HarnessName)
}

// statusWords is a child's state in a tool's answer.
func statusWords(v SubView, how string) string {
	var b strings.Builder
	b.WriteString(whoWords(v))
	switch {
	case v.State == SubStarting:
		b.WriteString(" is starting.")
	case v.State == SubWorking && how == "waiting":
		b.WriteString(" is still working. You will be told when it finishes (a message from xbin in this conversation); agent_status {\"id\": \"" + v.ID + "\"} shows its progress, with wait_seconds it waits for it.")
	case v.State == SubWorking:
		fmt.Fprintf(&b, " is working (turn %d).", v.Turn)
	case v.State == SubNeeds:
		b.WriteString(" waits for the person: " + needsPhrase(v.Needs) + ". Only they can answer it, in its own tab; you can't. You will be told when it finishes.")
	case v.State == SubEnded && v.ResultTurn == 0:
		b.WriteString(" has ended.")
	case v.State == SubEnded:
		b.WriteString(" has ended. " + resultHead(v))
	default: // `Sub-agent … (Codex): It finished turn 1.`, as the result's message says it
		b.WriteString(": " + resultHead(v))
	}
	if how == "started" {
		b.WriteString(" Its task goes in once it is up; you will be told when it finishes.")
	} else if how != "" && how != "waiting" {
		b.WriteString(" The message was " + how + ".")
	}
	b.WriteString("\nRuns on: " + runsOnWords(v))
	if v.ResultTurn > 0 && v.State != SubWorking && v.State != SubNeeds {
		b.WriteString("\n" + resultBody(v))
	}
	return b.String()
}

// needsPhrase is what a child waits on its person for.
func needsPhrase(n string) string {
	switch n {
	case "signin":
		return "it needs them to sign in"
	case "question":
		return "it asked them a question"
	}
	return "it asks them to approve a step"
}

// runsOnWords says what a child's model calls run on (never which sign-in).
func runsOnWords(v SubView) string {
	if v.RunsOn == SubUseSignin {
		return "the person's own sign-in"
	}
	if v.Why != "" {
		return "the workspace's models (the person's sign-in isn't used: " + v.Why + ")"
	}
	return "the workspace's models"
}

// resultHead is how a child's last turn ended, in a sentence.
func resultHead(v SubView) string {
	switch v.Stop {
	case "end_turn", "":
		return fmt.Sprintf("It finished turn %d.", v.ResultTurn)
	case "cancelled":
		return fmt.Sprintf("Its turn %d was stopped.", v.ResultTurn)
	case "max_tokens":
		return fmt.Sprintf("Its turn %d stopped at its output limit.", v.ResultTurn)
	case "max_turn_requests":
		return fmt.Sprintf("Its turn %d stopped at its step limit.", v.ResultTurn)
	case "refusal":
		return fmt.Sprintf("It declined the task (turn %d).", v.ResultTurn)
	case "ended":
		return fmt.Sprintf("Its session ended during turn %d: %s.", v.ResultTurn, strings.TrimSuffix(v.Error, "."))
	}
	return fmt.Sprintf("Its turn %d stopped on an error: %s.", v.ResultTurn, strings.TrimSuffix(v.Error, "."))
}

// resultBody is a result's answer and files.
func resultBody(v SubView) string {
	var b strings.Builder
	if v.Answer != "" {
		b.WriteString("Its answer:\n" + v.Answer)
		if v.Cut {
			b.WriteString("\n[cut at " + fmt.Sprint(subAnswerMax>>10) + " KiB: the whole transcript is session " + v.ID + "'s, in the tile's Agent tab]")
		}
	} else {
		b.WriteString("It wrote no answer.")
	}
	b.WriteString("\nFiles its turn changed: ")
	switch {
	case !v.FilesKnown:
		b.WriteString("not known (" + v.FilesWhy + ").")
	case len(v.Files) == 0:
		b.WriteString("none.")
	default:
		for i, f := range v.Files {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(f.Path + " (" + f.Status)
			if !f.Binary {
				fmt.Fprintf(&b, " +%d -%d", f.Add, f.Del)
			}
			b.WriteString(")")
		}
		if v.FilesMore > 0 {
			fmt.Fprintf(&b, ", and %d more", v.FilesMore)
		}
		b.WriteString(".")
	}
	return b.String()
}

// resultWords is a child's result as the message xbind puts into its
// parent's conversation.
func resultWords(v SubView) string {
	return "[xbin, not the person] " + whoWords(v) + ": " + resultHead(v) + "\n" + resultBody(v) +
		"\nFollow up with agent_message {\"id\": \"" + v.ID + "\", \"text\": …}."
}

// needsWords is a child's wait for its person, as that message.
func needsWords(v SubView) string {
	return "[xbin, not the person] " + whoWords(v) + " waits for the person: " + needsPhrase(v.Needs) +
		". Only they can answer it, in its own tab; you can't. You will be told when it finishes."
}
