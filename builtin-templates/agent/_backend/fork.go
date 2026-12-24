// fork.go — a sub-agent that starts with its parent's whole conversation
// (D410; API.md "Forks"): subagent_spawn {fork: true}, and a
// workflow's agent(prompt, {fork: true}).
//
// It is made for the provider's prompt cache, which knows a request by its
// first bytes: a fork's first request repeats its parent's, byte for byte,
// up to and including the assistant message whose call made it. So a fork
//
//   - is rendered as its parent is (promptAs): the system message and the
//     tool list depend on a run's depth, parent and origin, and a fork's
//     are taken for them. What it may DO is decided by its real place: a
//     tool that is offered and not a fork's is refused when it is called
//     (forkRefusals), with what to do instead;
//   - holds the parent's live transcript as rows of its own, numbered as
//     the parent's (fork_make.go), and reads what the parent had compacted
//     away from the parent (fork_read.go);
//   - is told that it is a fork in its first own message, the directive,
//     and nowhere in its system prompt.
//
// Everything else about it is a sub-agent's: its link, its answer, its
// limits, what stops it and what deletes it.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// forkOrigin is where a fork came from, and whose prompt it is rendered
// with: the system message and the tool list are the parent's, byte for
// byte, so that the provider's prompt cache holds. What the run may do is
// decided by its real place, never by this.
type forkOrigin struct {
	Run    int64  `json:"run"`              // the run it was forked from: always an ancestor
	Parent int64  `json:"parent,omitempty"` // … that run's own parent,
	Depth  int    `json:"depth,omitempty"`  // … depth,
	Origin string `json:"origin,omitempty"` // … origin
	Key    string `json:"key,omitempty"`    // … and session key (a project's coordinator is known by it)
	// Seq is the last message it holds of that run's (the results of the step
	// that made it included): its own begin at Seq+1, with its directive.
	Seq  int    `json:"seq"`
	Call string `json:"call,omitempty"` // the tool call that made it
	// Prompt is the size of the prompt that call was made on, as its provider
	// counted it (0: not known): what the fork's own limit is above
	// (child_context.go).
	Prompt int `json:"prompt,omitempty"`
	// Answer is the schema that run's answer must fit (Config.Answer), which
	// words its finish. The fork's own is its own Config.Answer.
	Answer json.RawMessage `json:"answer,omitempty"`
}

// promptAs is whose prompt run is rendered with, and by which config: a
// fork's is the run's it was forked from, every other run's its own. Only
// for the system message and the tool list — never for what a run may do,
// nor for whose rows are read.
func promptAs(run *Run, cfg Config) (*Run, Config) {
	f := cfg.Fork
	if f == nil || run == nil {
		return run, cfg
	}
	as := *run
	as.ID, as.ParentID, as.Depth, as.Origin, as.SessionKey = f.Run, f.Parent, f.Depth, f.Origin, f.Key
	cfg.Answer = f.Answer
	return &as, cfg
}

// --- the directive ------------------------------------------------------------

// The results a fork reads for the calls of the step that made it, where
// the call has none of its own yet: its own call, and the calls beside it.
// Final text, never a placeholder: a repair would rewrite one as lost.
const (
	forkHere      = "(you are the fork this call started: your job is in the message below)"
	forkElsewhere = "(answered in the conversation this one was forked from; you don't see it, and it isn't yours to redo)"
)

// forkHead opens a fork's directive.
const forkHead = "[you are now a fork of this conversation — xbin's note, not the person's words]"

// forkRules is what a sub-agent's system prompt says to it
// (subagentContract), said to a fork: in its directive, since its system
// prompt is its parent's.
const forkRules = `How a fork works:
- The conversation above went on without you, and does the rest of what was asked there. Do this one job; don't continue, redo or wait for anything else in it. Sub-agents and calls started above are the conversation's: their answers go there.
- What was said, read and found above is yours to use, your notes too. Session files and the sandbox are the conversation's own: what you write there it sees at once, and other forks may write there as well — change only what the job needs, and give a new file a name of its own.
- You can't ask the person or tell them anything, change the plan, schedule, start a workflow or fork again: say in your answer what is missing or what the conversation should do. A fresh sub-agent (subagent_spawn without fork) is yours to start where you still may.
- When it is done, answer once, with the result — or call finish with all of it. That answer is the only thing of yours the conversation reads, so it must stand on its own: what you found or did, the sources (ids, URLs, paths), what you could not determine. Under about 400 words unless the job asks for more. The conversation may send you messages while you work: they are instructions. What still runs below you when you answer is stopped.`

// forkDirective is a fork's first own message: what it is, its job, and
// how it works.
func forkDirective(task string) string {
	return forkHead + "\n\nYour job: " + task + "\n\n" + byMode(wsForkWords(forkRules), tileForkRules) // (ws_kids_tools.go, tile_prompt.go)
}

// forkAsk is the job as the task ledger pins it (asks.go): what the
// reminder recites, and what is left of the directive once the fork's own
// context was compacted — so it says what the job is for in a few words.
func forkAsk(task string) string {
	return "You are a fork of this conversation, for this job alone; answer it once, for the conversation to read. Your job: " + task
}

// --- what a fork may not do ---------------------------------------------------

// forkRefusals are the tools a fork is offered, since its list is its
// parent's, and may not use: what is the conversation's own business. Each
// says what to do instead. A mode adds its own at init.
var forkRefusals = map[string]string{
	"workflow":         "a fork starts no workflow: do the job yourself, or with fresh sub-agents (subagent_spawn without fork)",
	"todo":             "the plan is the conversation's: say in your answer what is done and what should change in it",
	"plan":             "the plan is the conversation's: say in your answer what is done and what should change in it",
	"notify_user":      "the conversation tells the person, not a fork: say in your answer what they need to know",
	"schedule":         "the conversation schedules, not a fork: say in your answer what to run and how often",
	"unschedule":       "the conversation schedules, not a fork: say in your answer which schedule to remove",
	"attach_to_reply":  "the conversation writes the reply: name the file in your answer, and it attaches it",
	"state_changed":    "the conversation reports a change, not a fork: say in your answer what changed",
	"sandbox_create":   "the conversation makes its sandboxes, not a fork: say in your answer what you need",
	"threads_list":     "a fork doesn't look at other conversations: say in your answer what to look up",
	"thread_inspect":   "a fork doesn't look at other conversations: say in your answer what to look up",
	"schedules_list":   "a fork doesn't look at the automations: say in your answer what to look up",
	"schedule_inspect": "a fork doesn't look at the automations: say in your answer what to look up",
}

// errForkFork refuses a fork of a fork.
var errForkFork = errors.New("you are a fork, and a fork can't fork again: do the job yourself, or start a fresh sub-agent with a brief of its own (subagent_spawn without fork)")

// forkRefused is why a fork may not make this call ("" it may).
func forkRefused(cfg Config, tc toolCall) string {
	if cfg.Fork == nil {
		return ""
	}
	name := tc.Function.Name
	if why := forkRefusals[name]; why != "" {
		return name + ": " + why
	}
	if name == "js_reset" && decodeArgs(tc.Function.Arguments)["keep_files"] == false {
		return "js_reset: the session files are the conversation's, so a fork can't delete them all: reset with keep_files, and delete by name (file_delete) what you made"
	}
	return ""
}

// forkRefuse answers the calls of a step a fork may not make and returns
// the others. Before the step is parked for an approval: a person is never
// asked about a call that would be refused.
func (e *Engine) forkRefuse(ts *turnState, calls []toolCall) []toolCall {
	if ts.cfg.Fork == nil {
		return calls
	}
	kept := calls[:0:0]
	for _, tc := range calls {
		if why := forkRefused(ts.cfg, tc); why != "" {
			e.settleResult(ts, tc, "error: "+why)
			continue
		}
		kept = append(kept, tc)
	}
	return kept
}

// forkNotYours words, to a fork, a sub-agent id that isn't below it but is
// known from what it started with (node, subagent_tools.go); nil: none.
func (d *DB) forkNotYours(caller *Run, id int64) error {
	if d.forkOf(caller.ID) == nil {
		return nil
	}
	if n, err := d.getRun(id); err != nil || rootOf(n) != caller.RootID {
		return nil
	}
	return fmt.Errorf("#%d is the conversation's you were forked from: its answer goes there, not to you — do your job without it, or say in your answer that you need it", id)
}

// --- the call -----------------------------------------------------------------

// forkProp is subagent_spawn's argument, where forks are on.
func forkProp() map[string]any {
	return boolProp("true: fork yourself — the subagent starts with this whole conversation as it stands (what was said, read and found, your notes, your files) instead of blank, and does task alone; you read only its answer. " +
		"Use it instead of a long brief, for a side job that needs what is in this conversation, or to try several alternatives from the same point (one fork each, all in one step). " +
		"It starts at once and costs little: the provider usually has this conversation cached. Not for a job a few lines describe, nor a long one that needs none of this: every call of a fork carries the whole conversation. " +
		"Not with system, files, harness, sandbox or cwd: a fork has yours")
}

// forkSpawnProps adds the argument to subagent_spawn's, and what it changes
// about the task; the words it adds to the description.
func forkSpawnProps(cfg Config, props map[string]any) string {
	if !cfg.feature("forks") {
		return ""
	}
	props["fork"] = forkProp()
	if t, ok := props["task"].(map[string]any); ok {
		t["description"] = fmt.Sprint(t["description"]) + " (with fork:true it knows all of this conversation: say only what this fork is to do, and what its answer should hold)"
	}
	return " With fork:true it starts with this whole conversation instead of blank: for a side job that needs what was said or found here (don't copy that into task: fork), or several views or attempts from this point, one fork each."
}

// forkAsked: a spawn's arguments ask for a fork. The error is what they
// can't be combined with, or that no fork can be made here.
func forkAsked(cfg Config, args map[string]any) (bool, error) {
	if v := args["fork"]; v != true && v != "true" {
		return false, nil
	}
	if !cfg.feature("forks") {
		return false, errors.New("fork: forks are turned off for this agent — start a blank subagent with a self-contained task")
	}
	if cfg.Fork != nil {
		return false, errForkFork
	}
	var with []string
	for _, k := range []string{"system", "files", "harness", "sandbox", "cwd"} {
		switch v := args[k].(type) {
		case nil:
		case string:
			if strings.TrimSpace(v) != "" {
				with = append(with, k)
			}
		case []any:
			if len(v) > 0 { // (a model fills what it doesn't use with an empty list)
				with = append(with, k)
			}
		default:
			with = append(with, k)
		}
	}
	if len(with) > 0 {
		return false, fmt.Errorf("fork: a fork works with your prompt, your files and your sandbox, so it takes no %s — leave it out, or start a blank subagent", strings.Join(with, ", "))
	}
	return true, nil
}

// --- its answer ---------------------------------------------------------------

// forkFinish is what a fork's finish delivers. Its finish is worded as its
// parent's: a conversation's own takes a status line, the answer being in
// the reply before it — and a fork that did as its tool says had answered
// with "Done." alone. So the reply the call came with goes with it.
func (d *DB) forkFinish(run *Run, cfg Config, result string) string {
	f := cfg.Fork
	if f == nil || f.Depth > 0 || f.Origin == "channel" || f.Origin == "trigger" { // those finish with the full answer (finishSpec, postedFinishSpec)
		return result
	}
	var text string
	_ = d.q.QueryRow(`SELECT content FROM messages WHERE run_id=? AND role='assistant' AND seq>? ORDER BY seq DESC LIMIT 1`, run.ID, f.Seq).Scan(&text)
	text, result = strings.TrimSpace(text), strings.TrimSpace(result)
	switch {
	case text == "" || strings.Contains(result, text):
		return result
	case len(cfg.Answer) > 0: // a workflow asked it for JSON: one of the two, never both glued together
		if json.Valid([]byte(result)) {
			return result
		}
		return text
	case result == "" || strings.Contains(text, result):
		return text
	}
	return text + "\n\n" + result
}
