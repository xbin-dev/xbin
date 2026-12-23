// tile_kids.go — a tile agent's sub-agents as its client sees them (D409).
//
// A sub-agent is a run of the session's own engine, below the conversation
// (links.go, child_make.go). What it does nests under the card of the call
// that started it, as Claude Code's do:
//
//	tool_call        {toolCallId: C, _meta.xbin.subagent, rawInput {description, prompt}}   the card, first
//	…                {_meta.xbin.parentToolUseId: C}        its text, thoughts and calls (ids "<run>-<id>")
//	tool_call_update {toolCallId: C, _meta.xbin.stats}      after each of its steps
//	tool_call_update {toolCallId: C, status: "pending"}     it waits for the person ("in_progress" again after)
//	tool_call_update {toolCallId: C, status, content}       its end: the last of it, with its answer
//
// The card follows the sub-agent, not the call: a background start is
// answered to the model at once, and its card ends when the sub-agent does.
// A finished sub-agent set to work again (subagent_message) works under the
// card of that message, whose turn is the one that runs: clients name a
// call by its turn, and the first card may be an earlier one's.
//
// A workflow (tile_kids_flow.go) is one card too, and its agents none.
package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// tileKid is a sub-agent (or a workflow) and the card it works under. The
// translator's lock guards it.
type tileKid struct {
	run, link int64
	card      string // the card's id on the wire
	from      int    // its messages up to this one aren't this card's: a fork's copy of the conversation, earlier work
	waiting   bool   // it waits for the person: the card is "pending"
	ended     bool
	// what it had used when the card began (it worked before: subagent_message)
	steps0  int
	tokens0 int64
	next    *tileAgain // …and when its next card began (a replay)

	flow *tileFlow // a workflow's (tile_kids_flow.go)
}

// tileKidAnswer bounds the answer on a card; subagent_result has the whole.
const tileKidAnswer = 32 << 10

// setTileAgain + link id: the subagent_message call a finished sub-agent
// works again under (tileAgain), for a replay.
const setTileAgain = "tile_again:"

type tileAgain struct {
	Call   string `json:"call"`
	Run    int64  `json:"run"`
	From   int    `json:"from"` // the last message it had
	Steps  int    `json:"steps"`
	Tokens int64  `json:"tokens"`
}

// kidCard makes a subagent_spawn call's fields its card's: marked, headed
// by its label (what the person knows it by, also in what it asks), its
// task as the prompt.
func kidCard(f, raw map[string]any) {
	xbinMeta(f)["subagent"] = true
	if raw["fork"] == true || raw["fork"] == "true" { // (as fork.go reads it)
		xbinMeta(f)["fork"] = true
	}
	if task, ok := raw["task"]; ok {
		raw["prompt"] = task
		delete(raw, "task")
	}
	if l := strings.TrimSpace(argStr(raw, "label")); l != "" {
		raw["description"] = l
	}
	delete(raw, "label")
}

// kidSpawned is the conversation's "spawn" step: a child was made, before
// anything of it is published (child_make.go).
func (t *tileTranslator) kidSpawned(parent int64, d map[string]any) {
	v := t.view(parent)
	call := argStr(d, "toolCallId")
	if v == nil || v.kid != nil || call == "" {
		return // a workflow's agent: the workflow's card says it
	}
	t.bindKid(v, call, tileKid{run: int64(toInt(d["runId"])), link: int64(toInt(d["linkId"]))})
}

// bindKid puts k's work under the conversation's call.
func (t *tileTranslator) bindKid(v *tileRunView, call string, k tileKid) *tileKid {
	st := v.calls[call]
	if st == nil {
		st = &tileCallState{name: "subagent_spawn", args: map[string]any{}}
		v.calls[call] = st
	}
	if st.kid != nil {
		return st.kid // a replay bound it with its call
	}
	kid := &k
	kid.card = v.wire(call)
	u := map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": kid.card, "status": "in_progress"}
	if r, err := t.s.db.getRun(kid.run); err == nil && r.Engine == engineWorkflow {
		kid.flow = &tileFlow{}
		if tileFlowView != nil {
			kid.flow.view, _ = tileFlowView(t.s.db, kid.run, false)
		}
		if words := t.flowInto(kid, u); words != "" {
			u["content"] = textContent(words)
		}
	} else {
		if st.name == "subagent_message" { // the card of a sub-agent set to work again: the message is its prompt
			u["rawInput"] = map[string]any{"description": t.s.kidLabel(kid.run), "prompt": argStr(st.args, "text"), "id": kid.run}
		}
		if f := t.s.db.forkOf(kid.run); f != nil {
			kid.from = max(kid.from, f.Seq)
			t.s.files.forked(f.Run, kid.run)
		}
		xbinMeta(u)["subagent"] = true
	}
	st.kid, st.status = kid, "in_progress"
	if t.runs == nil {
		t.runs = map[int64]*tileRunView{}
	}
	t.runs[kid.run] = &tileRunView{run: kid.run, kid: kid, calls: map[string]*tileCallState{}}
	t.send(u)
	return kid
}

// tileWorksAgain: a subagent_message set a finished sub-agent to work again
// on link: from here its work is under that message's card. In the
// message's transaction, before the link is published.
func (e *Engine) tileWorksAgain(t *DB, ts *turnState, call string, run, link int64) {
	ss := tileSessOf(e.base)
	if ss == nil {
		return
	}
	a := tileAgain{Call: call, Run: run, From: t.maxMessageSeq(run)}
	a.Steps, a.Tokens = t.runSpend(run)
	raw, _ := json.Marshal(a)
	_ = t.putSetting(setTileAgain+itoa(link), string(raw))
	t.AfterCommit(func() {
		ss.tr.mu.Lock()
		defer ss.tr.mu.Unlock()
		if v := ss.tr.view(ts.run.ID); v != nil && v.kid == nil {
			ss.tr.bindKid(v, call, a.kid(link))
		}
	})
}

func (a tileAgain) kid(link int64) tileKid {
	return tileKid{run: a.Run, link: link, from: a.From, steps0: a.Steps, tokens0: a.Tokens}
}

// kidOf is the card run works under now (nil: none, or it is the
// conversation).
func (t *tileTranslator) kidOf(run int64) *tileKid {
	if v := t.runs[run]; v != nil {
		return v.kid
	}
	return nil
}

// cardAbove is the card of the nearest run above run that has one: a
// workflow's agent has none of its own.
func (t *tileTranslator) cardAbove(run int64) string {
	for run != 0 && run != t.s.root {
		if k := t.kidOf(run); k != nil {
			return k.card
		}
		r, err := t.s.db.getRun(run)
		if err != nil {
			break
		}
		run = r.ParentID
	}
	return ""
}

// kidMoved: a sub-agent's row changed — it waits for the person, or goes on.
func (t *tileTranslator) kidMoved(run int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	k := t.kidOf(run)
	if k == nil || k.ended {
		return
	}
	r, err := t.s.db.getRun(run)
	if err != nil || !active(r.Status) {
		return
	}
	if w := r.Status == statusWaiting; w != k.waiting {
		k.waiting = w
		t.send(map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": k.card, "status": pickWord(w, "pending", "in_progress")})
	}
}

// kidStats says what a sub-agent used so far, on its card.
func (t *tileTranslator) kidStats(k *tileKid) {
	if k.ended {
		return
	}
	u := map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": k.card}
	xbinMeta(u)["stats"] = t.statsOf(k)
	t.send(u)
}

func (t *tileTranslator) statsOf(k *tileKid) map[string]any {
	steps, tokens := t.s.db.runSpend(k.run)
	if k.next != nil {
		steps, tokens = k.next.Steps, k.next.Tokens
	}
	return map[string]any{"steps": steps - k.steps0, "tokens": tokens - k.tokens0}
}

// runSpend is what a run used: its model calls, and the tokens that count —
// what it wrote and what it read uncached (a cached prefix is read again at
// every step: counted, it would say how long a run took, not what it cost).
func (d *DB) runSpend(run int64) (steps int, tokens int64) {
	_ = d.q.QueryRow(`SELECT count(*), COALESCE(SUM(MAX(COALESCE(json_extract(detail,'$.promptTokens'),0)-COALESCE(json_extract(detail,'$.cachedTokens'),0),0)
		+COALESCE(json_extract(detail,'$.completionTokens'),0)),0) FROM steps WHERE run_id=? AND kind='llm_call' AND json_valid(detail)`, run).Scan(&steps, &tokens)
	return steps, tokens
}

// linkMoved: a delegation changed; settled, its card ends — after
// everything the sub-agent said, which its earlier commits published.
func (t *tileTranslator) linkMoved(l *Link) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if k := t.kidOf(l.ChildID); k != nil && k.link == l.ID && l.State != linkRunning {
		t.endKid(k, l)
	}
}

// endKid is the last word on a card: how the work ended, its answer, what
// it used.
func (t *tileTranslator) endKid(k *tileKid, l *Link) {
	if k.ended {
		return
	}
	k.ended = true
	text := strings.TrimSpace(l.Result)
	if len(text) > tileKidAnswer {
		text = strings.ToValidUTF8(text[:tileKidAnswer], "") + "\n…"
	}
	u := map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": k.card, "status": kidStatus(l)}
	if k.flow != nil {
		text = t.endFlow(k, u, text)
	} else {
		xbinMeta(u)["stats"] = t.statsOf(k)
	}
	if text != "" {
		u["content"] = textContent(text)
	}
	t.send(u)
}

// textContent is text as a call's content.
func textContent(text string) []any {
	return []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": text}}}
}

// kidStatus is a settled delegation as a card's status. One that couldn't
// finish (blocked, out of steps) failed; one stopped on purpose is
// "cancelled", as the client marks the calls of a stopped turn.
func kidStatus(l *Link) string {
	switch {
	case l.State == linkCanceled:
		return acp.ToolCancelled
	case l.State == linkError || l.Outcome == outcomeIncomplete:
		return acp.ToolFailed
	}
	return acp.ToolCompleted
}

// quietKidNote: a note of the engine's that a card says already.
func (t *tileTranslator) quietKidNote(v *tileRunView, text string) bool {
	if v.kid == nil {
		return strings.HasPrefix(text, "subagent #") // moved to the background: the card works on
	}
	l, err := t.s.db.getLink(v.kid.link)
	return err == nil && l.State != linkRunning && text != "" && strings.HasPrefix(l.Result, text) // how it ended: the end of its card says so
}

// kidSpecs says subagent_spawn as it is in a tile's session: the sub-agent
// works on the same files, by the same instructions, and has no system
// prompt of its own to set.
func kidSpecs(specs []toolSpec) []toolSpec {
	for i := range specs {
		f := &specs[i].Function
		if isSubagentTool(f.Name) {
			f.Description = strings.ReplaceAll(f.Description, "the owner", "the person")
		}
		if f.Name != "subagent_spawn" {
			continue
		}
		props, _ := f.Parameters["properties"].(map[string]any)
		delete(props, "system")
		props["task"] = strProp("the complete task. The sub-agent starts BLANK: it doesn't see this conversation. It has this session's directory, " +
			"files, commands, MCP tools and instruction files (AGENTS.md), so name paths instead of pasting files; say everything else: what is wanted, " +
			"what is decided, which files are its alone to change, and the answer you want back." +
			pickWord(props["fork"] != nil, " (With fork:true it knows this conversation: say only what this fork is to do, and what its answer should hold.)", ""))
		props["label"] = strProp("two or three words the person knows it by, e.g. 'icon' or 'API tests'")
	}
	return specs
}

// kidTitle is a delegation call's title.
func kidTitle(name string, args map[string]any) string {
	ids := func(k string) string {
		if l := toInt64Slice(args[k]); len(l) > 0 {
			return " " + idList(l)
		}
		return ""
	}
	switch name {
	case "subagent_spawn":
		what := orStr(strings.TrimSpace(argStr(args, "label")), oneLineClip(argStr(args, "task"), 80))
		return pickWord(args["fork"] == true, "Fork: ", "Sub-agent: ") + orStr(what, "(no task)")
	case "subagent_wait":
		return "Wait for sub-agent" + ids("ids")
	case "subagent_status":
		return "Look at the sub-agents" + ids("ids")
	case "subagent_result":
		return "Read the answer of sub-agent" + ids("id")
	case "subagent_message":
		return "Message to sub-agent" + ids("id")
	case "subagent_cancel":
		return "Stop sub-agent" + ids("ids")
	case "workflow":
		if p := argStr(args, "path"); p != "" {
			return "Workflow " + p
		}
		return "Workflow"
	}
	return name
}

// kidLabel is what the person knows a run below the conversation by: its
// link's label, else its title; a workflow's agent by the workflow's name
// too ("review, main.go").
func (ss *tileSession) kidLabel(run int64) string {
	r, err := ss.db.getRun(run)
	name := fmt.Sprintf("Sub-agent #%d", run)
	if err == nil && r.Title != "" {
		name = r.Title
	}
	if l := ss.db.latestLink(run); l != nil && strings.TrimSpace(l.Label) != "" {
		name = strings.TrimSpace(l.Label)
	}
	if err == nil {
		if p, err := ss.db.getRun(r.ParentID); err == nil && p.Engine == engineWorkflow {
			return p.Title + ", " + name
		}
	}
	return name
}

// --- a reopened session -----------------------------------------------------------

// storedKids are the conversation's delegations by the call that made each.
func (ss *tileSession) storedKids(steps []*Step) map[string]*tileKid {
	out := map[string]*tileKid{}
	last := map[int64]*tileKid{}
	add := func(call string, k tileKid, again *tileAgain) {
		if call == "" || k.run == 0 || k.link == 0 {
			return
		}
		if p := last[k.run]; p != nil {
			p.next = again
		}
		out[call], last[k.run] = &k, &k
	}
	for _, st := range steps {
		if st.Kind == "spawn" {
			var d struct {
				RunID, LinkID int64
				ToolCallID    string
			}
			if json.Unmarshal([]byte(st.Detail), &d) == nil {
				add(d.ToolCallID, tileKid{run: d.RunID, link: d.LinkID}, nil)
			}
		}
	}
	rows, err := ss.db.q.Query(`SELECT l.id, s.v FROM links l JOIN settings s ON s.k=?||l.id WHERE l.parent_id=? ORDER BY l.id`, setTileAgain, ss.root)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var link int64
		var raw string
		var a tileAgain
		if rows.Scan(&link, &raw) == nil && json.Unmarshal([]byte(raw), &a) == nil {
			add(a.Call, a.kid(link), &a)
		}
	}
	return out
}

// replay streams the stored conversation back (session/load): its
// messages and the steps a person saw, in the order they were made — a
// sub-agent's work whole, where the call that started it stands — then its
// plan, usage and name as they stand.
func (ss *tileSession) replay() {
	msgs, _ := ss.db.messages(ss.root, false)
	steps, _ := ss.db.steps(ss.root)
	kids := ss.storedKids(steps)
	ss.tr.mu.Lock()
	ss.tr.runs, ss.tr.kids, ss.tr.quiet = nil, kids, false
	ss.tr.mu.Unlock()
	ss.tr.replayRun(msgs, steps)
	ss.tr.mu.Lock()
	ss.tr.kids = nil
	if ss.tr.used > 0 {
		ss.tr.sendUsage()
	}
	ss.tr.mu.Unlock()
	if run, err := ss.db.getRun(ss.root); err == nil {
		ss.tr.runChanged(map[string]any{"title": run.Title, "titleSrc": run.TitleSrc})
	}
}

func (t *tileTranslator) replayRun(msgs []*Message, steps []*Step) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.replayLocked(msgs, steps)
}

func (t *tileTranslator) replayLocked(msgs []*Message, steps []*Step) {
	i, j := 0, 0
	for i < len(msgs) || j < len(steps) {
		if j >= len(steps) || (i < len(msgs) && msgs[i].Created <= steps[j].Created) {
			if msgs[i].Role != "system" {
				t.messageLocked(msgs[i], true)
			}
			i++
			continue
		}
		t.stepLocked(steps[j])
		j++
	}
}

// replayKid is a stored delegation under its call, just told: what the
// sub-agent did, and its end.
func (t *tileTranslator) replayKid(v *tileRunView, call string) {
	ref := t.kids[call]
	if ref == nil {
		return
	}
	k := t.bindKid(v, call, *ref)
	l, err := t.s.db.getLink(k.link)
	if err != nil { // the sub-agent's rows are gone
		l = &Link{State: linkCanceled}
	}
	if k.flow == nil {
		all, _ := t.s.db.messages(k.run, false)
		var msgs []*Message
		for _, m := range all {
			if m.Seq > k.from && (k.next == nil || m.Seq <= k.next.From) {
				msgs = append(msgs, m)
			}
		}
		var steps []*Step
		if len(msgs) > 0 {
			all, _ := t.s.db.steps(k.run)
			for _, st := range all {
				if (st.Kind == "compaction" || st.Kind == "note") && st.Created >= msgs[0].Created && (k.next == nil || st.Created <= msgs[len(msgs)-1].Created) {
					steps = append(steps, st)
				}
			}
		}
		t.replayLocked(msgs, steps)
	}
	if l.State == linkRunning { // it can't be: a reopened session's sub-agents have ended (reopen)
		c := *l
		c.State, c.Outcome = linkCanceled, outcomeCanceled
		l = &c
	}
	t.endKid(k, l)
}
