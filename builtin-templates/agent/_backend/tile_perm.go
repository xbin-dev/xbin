// tile_perm.go — what a tile's coding agent asks its person (D342).
//
// "Ask before changes" (mode ask): a step with a writing call — a file
// write or edit, a command, an MCP tool that doesn't say it only reads —
// parks for approval on the engine's own machinery (actor_tools.go
// parkApproval: the whole step, one park id), and the session asks the
// person through the client, one session/request_permission per writing
// call — all of a step's at once — with allow once, always allow in this
// session (tileRuleKey: what the person is shown, as xbind records it) and
// reject. The verdict goes back as the park's
// approve row; the calls rejected ride in it (inboxBody.Reject), and the
// engine answers each of those with a refusal the model reads and acts
// on, while the rest of the step runs. In mode auto nothing asks (D312:
// the sandbox is the boundary). A sub-agent's calls ask as the
// conversation's do, each headed with whose it is (tilePermMeta); an
// "always" holds for the session, whoever asked.
//
// A question (ask_user) parks the run for the person as well; the session
// asks it as an elicitation/create form — the question, its options as a
// single or multiple choice with an "Other" box, or a free answer — and
// the answer becomes their reply, the message the run resumes on.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// tileWrites are the built-in tools that change something.
var tileWrites = map[string]bool{"write": true, "edit": true, "bash": true}

// tileMCPReadOnly says whether an MCP tool declared itself read-only
// (its readOnlyHint). nil: none says so, and every MCP tool asks — the MCP
// client keeps no tool annotations yet; when it does, this is the lookup
// (by the tool's "mcp:<server>:<tool>" name).
var tileMCPReadOnly func(ag *Agent, name string) bool

// tileRuleWide are the tools whose "always" is kind-wide: a change to the
// tile's files, held and reviewed as a diff — "every edit". The request
// says so (`_meta.permission.rule: "kind"`), and xbind records its rule at
// that width (sdk/acp RuleFor, whose RuleWideKinds hold these tools'
// kinds). Every other call is allowed by its own words only: its kind and
// its title, as the card shows them and xbind's rule matches them — a
// different command asks again. (The coordinator's rule after the
// 2026-12-18 real run, where an "always" on ./flaky.sh let a git commit
// run unasked; the owner was asked and has not answered.)
var tileRuleWide = map[string]bool{"write": true, "edit": true}

// tileRuleKey is what "always allow in this session" remembers a call by —
// one meaning with xbind's rule (sdk/acp RuleFor): a kind-wide tool's kind;
// any other call's kind and title. A call this session does not ask about
// is one xbind's rule would have answered (TestTileRuleKeyIsXbindsRule).
// Keys an older session kept ("execute" for every command, an MCP tool's
// name) match no call any more: those calls ask again — the safe reading;
// "edit" keeps its meaning.
func tileRuleKey(name string, args map[string]any) string {
	if tileRuleWide[name] {
		return tileToolKind(name)
	}
	return tileToolKind(name) + "\x00" + tileToolTitle(name, args)
}

// tileAlways says whether an "always" can be offered for the call: a
// command only when its title is the whole command (one line, not
// clipped) — a rule matches titles, and a title that is not the command's
// own words would let another command through.
func tileAlways(name string, args map[string]any) bool {
	if name != "bash" {
		return true
	}
	cmd := argStr(args, "command")
	return cmd != "" && tileToolTitle(name, args) == cmd
}

// tilePermOptionsFor are the options a writing call is asked with, its
// "always" worded as what it allows.
func tilePermOptionsFor(name string, args map[string]any) []acp.PermissionOption {
	always := "Always allow this call in this session"
	switch {
	case tileRuleWide[name]:
		always = "Always allow edits in this session"
	case name == "bash":
		always = "Always allow this command in this session"
	}
	opts := []acp.PermissionOption{{OptionID: "allow", Name: "Allow", Kind: acp.AllowOnce}}
	if tileAlways(name, args) {
		opts = append(opts, acp.PermissionOption{OptionID: "allow_session", Name: always, Kind: acp.AllowAlways})
	}
	return append(opts, acp.PermissionOption{OptionID: "reject", Name: "Reject", Kind: acp.RejectOnce})
}

// writes: the call changes something (it asks in mode ask).
func (ss *tileSession) writes(name string) bool {
	if strings.HasPrefix(name, "mcp:") {
		return tileMCPReadOnly == nil || !tileMCPReadOnly(ss.ag, name)
	}
	if x := tileExtra(name); x != nil {
		return x.writes
	}
	return tileWrites[name]
}

// asks: in mode ask, the call needs the person's yes (not allowed for the
// session yet).
func (ss *tileSession) asks(name string, args map[string]any) bool {
	if ss.currentMode() != tileModeAsk || !ss.writes(name) {
		return false
	}
	ss.mu.Lock()
	defer ss.mu.Unlock()
	return !ss.rules[tileRuleKey(name, args)]
}

// tileParks is execTools' word in tile mode: the step parks for approval
// (a call in it asks). False outside tile mode.
func (e *Engine) tileParks(ts *turnState, calls []toolCall) bool {
	ss := tileSessOf(e.base)
	if ss == nil {
		return false
	}
	for _, tc := range calls {
		if ss.asks(tc.Function.Name, decodeArgs(tc.Function.Arguments)) {
			return true
		}
	}
	return false
}

// tileRejected is the refusal a rejected call is answered with.
const tileRejected = "error: the person rejected this call (the session asks before changes): it was not run. Do it another way, or ask them what they want instead."

// rejectedCall is the refusal of a call an approve row rejects ("": it
// isn't one of them) — the engine's per-call rejection (actor.go turn).
func rejectedCall(b inboxBody, id string) string {
	for _, r := range b.Reject {
		if r == id {
			return tileRejected
		}
	}
	return ""
}

// keptCalls are an approved step's calls less the rejected ones.
func keptCalls(calls []toolCall, b inboxBody) []toolCall {
	if len(b.Reject) == 0 {
		return calls
	}
	out := make([]toolCall, 0, len(calls))
	for _, tc := range calls {
		if rejectedCall(b, tc.ID) == "" {
			out = append(out, tc)
		}
	}
	return out
}

// askPermissions asks the person about a parked step's writing calls —
// all of them at once, each its own session/request_permission, so the
// person sees them together (xbind's clients draw two or more waiting
// requests as one approval) and answers in any order — and queues the
// verdict once every one is answered. Withdrawn (a cancel, a steer that
// answers instead), it queues nothing: the engine settles the park, and
// the asks still open are withdrawn too. A sub-agent's park that still
// waits then has nobody's message to settle it: its calls are refused.
func (ss *tileSession) askPermissions(ctx context.Context, run *Run, p pendingState) {
	type ask struct {
		tc toolCall
		c  *tileCall
	}
	var asks []ask
	defer func() { // none of them is the session's to withdraw any more
		ss.mu.Lock()
		for _, a := range asks {
			delete(ss.waiting, a.c)
		}
		ss.mu.Unlock()
	}()
	withdraw := func(rest []ask) {
		for _, a := range rest {
			a.c.withdraw()
		}
	}
	withdrawn := func(rest []ask) {
		withdraw(rest)
		if run.ID != ss.root && ctx.Err() == nil {
			var all []string
			for _, a := range asks {
				all = append(all, a.tc.ID)
			}
			ss.verdict(run.ID, p, all)
		}
	}
	for _, tc := range p.ToolCalls {
		args := decodeArgs(tc.Function.Arguments)
		if !ss.asks(tc.Function.Name, args) {
			continue // a reading call of the step, or allowed for the session
		}
		tool := ss.tr.toolCallFields(run.ID, tc.ID, tc.Function.Name, args, true)
		tool["status"] = "pending"
		req := map[string]any{"sessionId": ss.id, "toolCall": tool, "options": tilePermOptionsFor(tc.Function.Name, args)}
		if m := ss.permMeta(run.ID, tc.Function.Name, tool); len(m) > 0 {
			req["_meta"] = map[string]any{"permission": m}
		}
		c, err := ss.srv.call(acp.MRequestPermission, req)
		if err != nil {
			withdraw(asks)
			return
		}
		ss.mu.Lock()
		ss.waiting[c] = run.ID // a cancel or a steer withdraws it from now on
		ss.mu.Unlock()
		asks = append(asks, ask{tc, c})
	}
	var reject []string
	for i, a := range asks {
		var res acp.RequestPermissionResult
		err := a.c.wait(ctx, &res)
		switch {
		case errors.Is(err, errTileWithdrawn) || ctx.Err() != nil:
			withdrawn(asks[i+1:])
			return
		case err != nil:
			log.Printf("xbin agent: request_permission: %v — the call is rejected", err)
			reject = append(reject, a.tc.ID)
			continue
		}
		switch {
		case res.Outcome.Outcome == "cancelled":
			// the person dismissed it (or the turn is being cancelled): this
			// call and the rest of the step's asks are refused
			for _, rest := range asks[i:] {
				reject = append(reject, rest.tc.ID)
			}
			withdraw(asks[i+1:])
			ss.verdict(run.ID, p, reject)
			return
		case res.Outcome.OptionID == "allow_session":
			ss.allow(tileRuleKey(a.tc.Function.Name, decodeArgs(a.tc.Function.Arguments)))
		case res.Outcome.OptionID == "allow":
		default:
			reject = append(reject, a.tc.ID)
		}
	}
	ss.verdict(run.ID, p, reject)
}

// permMeta is what a request says beside its call (_meta.permission, which
// no rule reads): whose it is when a sub-agent asks, before what it asks
// for — the person sees several of these at once — and the width of its
// "always" when that is every edit.
func (ss *tileSession) permMeta(run int64, name string, tool map[string]any) map[string]any {
	m := map[string]any{}
	if tileRuleWide[name] { // xbind records the rule at that width
		m["rule"] = "kind"
	}
	if run != ss.root {
		title, _ := tool["title"].(string)
		m["title"] = ss.kidLabel(run) + ": " + title
	}
	return m
}

// verdict queues the park's approve row, for the run that is parked.
func (ss *tileSession) verdict(run int64, p pendingState, reject []string) {
	if _, _, err := ss.ag.queue(run, inboxApprove, inboxBody{Approve: true, Park: p.Park, Reject: reject}, ""); err != nil {
		log.Printf("xbin agent: approve: %v", err)
	}
}

// waitAsk waits for the client's answer to c, counted among the session's
// open asks (cancel and steer withdraw them).
func (ss *tileSession) waitAsk(ctx context.Context, c *tileCall, out any) error {
	ss.mu.Lock()
	ss.waiting[c] = ss.root // the conversation's question
	ss.mu.Unlock()
	defer func() {
		ss.mu.Lock()
		delete(ss.waiting, c)
		ss.mu.Unlock()
	}()
	return c.wait(ctx, out)
}

// allow remembers a rule for the rest of the session (and a reload).
func (ss *tileSession) allow(key string) {
	ss.mu.Lock()
	ss.rules[key] = true
	keys := make([]string, 0, len(ss.rules))
	for k := range ss.rules {
		keys = append(keys, k)
	}
	ss.mu.Unlock()
	raw, _ := json.Marshal(keys)
	_ = ss.db.putSetting(setTileAllow, string(raw))
}

func (ss *tileSession) loadRules() {
	var keys []string
	_ = json.Unmarshal([]byte(ss.db.getSetting(setTileAllow)), &keys)
	ss.mu.Lock()
	for _, k := range keys {
		ss.rules[k] = true
	}
	ss.mu.Unlock()
}

// --- questions -------------------------------------------------------------------------

// tileAsk is an ask_user call: its id and what it asks.
type tileAsk struct {
	ID       string
	Question string
	Options  []string
	Multiple bool
}

// askCall is the ask_user call the run is parked on (its last one).
func (ss *tileSession) askCall() tileAsk {
	rows, err := ss.db.q.Query(`SELECT tool_calls FROM messages WHERE run_id=? AND role='assistant' AND tool_calls<>'' ORDER BY seq DESC, id DESC LIMIT 4`, ss.root)
	if err != nil {
		return tileAsk{}
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		var calls []toolCall
		if rows.Scan(&raw) != nil || json.Unmarshal([]byte(raw), &calls) != nil {
			continue
		}
		for i := len(calls) - 1; i >= 0; i-- {
			if calls[i].Function.Name == "ask_user" {
				return tileAskOf(calls[i])
			}
		}
	}
	return tileAsk{}
}

func tileAskOf(tc toolCall) tileAsk {
	args := decodeArgs(tc.Function.Arguments)
	a := tileAsk{ID: tc.ID, Multiple: args["multiple"] == true}
	a.Question, _ = args["question"].(string)
	if list, ok := args["options"].([]any); ok {
		for _, o := range list {
			if s, ok := o.(string); ok && strings.TrimSpace(s) != "" {
				a.Options = append(a.Options, strings.TrimSpace(s))
			}
		}
	}
	return a
}

// tileAskSchema is a question's form (ACP form mode, what xbind's clients
// draw: /vendor/chat/ask.js formFields).
func tileAskSchema(a tileAsk) map[string]any {
	q := orStr(a.Question, "Your answer")
	if len(a.Options) == 0 {
		return map[string]any{"type": "object", "required": []string{"answer"},
			"properties": map[string]any{"answer": map[string]any{"type": "string", "title": q}}}
	}
	choices := make([]map[string]any, len(a.Options))
	for i, o := range a.Options {
		choices[i] = map[string]any{"const": o, "title": o}
	}
	answer := map[string]any{"type": "string", "title": q, "oneOf": choices}
	if a.Multiple {
		answer = map[string]any{"type": "array", "title": q, "items": map[string]any{"anyOf": choices}}
	}
	return map[string]any{"type": "object", "properties": map[string]any{
		"answer": answer,
		"other": map[string]any{"type": "string", "title": "Other", "description": "Something else",
			"_meta": map[string]any{"_askUserQuestionCustomAnswer": map[string]any{"questionId": "answer"}}},
	}}
}

// tileAskAnswer is a form's values as the person's reply.
func tileAskAnswer(content json.RawMessage) string {
	var v map[string]any
	_ = json.Unmarshal(content, &v)
	var parts []string
	switch a := v["answer"].(type) {
	case string:
		if strings.TrimSpace(a) != "" {
			parts = append(parts, a)
		}
	case []any:
		var picked []string
		for _, x := range a {
			if s, ok := x.(string); ok {
				picked = append(picked, s)
			}
		}
		if len(picked) > 0 {
			parts = append(parts, strings.Join(picked, ", "))
		}
	}
	if o, _ := v["other"].(string); strings.TrimSpace(o) != "" {
		parts = append(parts, strings.TrimSpace(o))
	}
	if len(parts) == 0 {
		return "(no answer)"
	}
	return strings.Join(parts, "\n")
}

// askQuestion asks the person the run's question. false: they declined —
// the turn ends, and their next message is the reply. A cancel the turn
// is ending on (the client cancels its open questions first) leaves the
// run to the interrupt that follows.
func (ss *tileSession) askQuestion(ctx context.Context, run *Run, a tileAsk, cancelCh <-chan struct{}) bool {
	if a.Question == "" {
		a.Question = run.Result
	}
	if !ss.srv.forms.Load() {
		// a client that takes no forms: the question in words, and the
		// person's next message is the answer
		ss.tr.say("\n\n" + orStr(a.Question, "The agent has a question."))
		return false
	}
	c, err := ss.srv.call(acp.MElicitCreate, map[string]any{"sessionId": ss.id, "mode": "form", "toolCallId": a.ID,
		"message": orStr(a.Question, "The agent has a question"), "requestedSchema": tileAskSchema(a)})
	if err != nil {
		return false
	}
	var res struct {
		Action  string          `json:"action"`
		Content json.RawMessage `json:"content"`
	}
	err = ss.waitAsk(ctx, c, &res)
	switch {
	case errors.Is(err, errTileWithdrawn) || ctx.Err() != nil:
		return true // a steer answers it, or the turn is cancelled
	case err != nil:
		log.Printf("xbin agent: elicitation: %v", err)
		return false
	}
	switch res.Action {
	case "accept":
		if _, _, err := ss.ag.queue(ss.root, inboxUser, inboxBody{Text: tileAskAnswer(res.Content), Source: "human"}, ""); err != nil {
			log.Printf("xbin agent: answer: %v", err)
			return false
		}
		return true
	case "cancel":
		t := time.NewTimer(time.Second)
		defer t.Stop()
		select {
		case <-cancelCh:
			return true
		case <-t.C:
		}
	}
	return false
}

// askUserSpec is ask_user as a tile agent has it: one question, with
// options when there are a few.
func askUserSpec() toolSpec {
	return toolSpec{Type: "function", Function: funcDef{
		Name: "ask_user",
		Description: "Ask the person one question and wait for the answer — only when the request is ambiguous and a wrong guess would be costly, " +
			"or you need something only they have (not for anything you can find out or decide yourself). " +
			"With options, they pick one (or several, with multiple:true) or write their own answer.",
		Parameters: obj([]string{"question"}, map[string]any{
			"question": strProp("the question, self-contained and short"),
			"options":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "2–6 short answers to choose from (optional)"},
			"multiple": boolProp("more than one option may be picked"),
		}),
	}}
}

// tileAskText is an ask_user call as one line, for its card.
func tileAskText(args map[string]any) string {
	q, _ := args["question"].(string)
	return fmt.Sprintf("Question: %s", orStr(strings.TrimSpace(q), "(none)"))
}
