// ws_kids.go — what a workspace agent's conversation starts beside itself
// (D409–D411; docs/workspace-agent.md §Sub-agents): sub-agents, forks, a
// workflow's agents, research. They look and never act.
//
// The conversation holds a person's access, and that person's approvals
// are in it: they know what they asked and what waits for them. So nothing
// a child calls is written, filed, started, approved, sent or changed,
// whatever its name and its arguments: what should be done it says in its
// answer, and the conversation does it.
//
// Held in three places, none of which reads what a child was offered:
//
//   - wsRefuse, before a step's calls are parked, dispatched or run: a tool
//     is a child's when wsKidMay lists it for its kind, by the run's real
//     place (wsKid: its parent, its depth). A tool added later is refused
//     until someone lists it;
//   - wsKidTool and wsKidEngineTool, where the profile's tools run for a
//     child: the list again, on the arguments the tool gets — only those a
//     child is offered (wsKidArgs) — with the root's session, never a scope
//     the coordinator's own Resolve gave (it still refuses every child);
//   - the call's context (wsLook): a call to xbind made under it is a GET,
//     or the session's own record of what it holds (wsLookRefused, in
//     wsHTTP.do), and nothing is filed or reconciled (wsFile,
//     wsReconcileSession).
//
// A child works through the conversation's session: one handle at xbind,
// so one access, one record of what was read, one model.
package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// wsKid: run was started by a workspace agent's conversation, at whatever
// depth. (An analysis, trace_analyses.go, is not: it has tools of its own.)
func wsKid(run *Run) bool {
	return wsMode() && run != nil && run.Origin != analysisOrigin && (run.ParentID != 0 || run.Depth != 0)
}

// The kinds of child, as sets.
const (
	kidAgent    = 1 << iota // a sub-agent, a workflow's agent
	kidFork                 // a fork of the conversation
	kidResearch             // it reads one tile's code (ws_research.go)

	kidLooks = kidAgent | kidFork
	kidAll   = kidLooks | kidResearch
)

// wsKidKind is run's kind; 0: it calls no tool (a workflow's own run).
func wsKidKind(run *Run, cfg Config) int {
	switch {
	case run.Engine != "":
		return 0
	case cfg.CodeRead != nil:
		return kidResearch
	case cfg.Fork != nil:
		return kidFork
	}
	return kidAgent
}

// wsKidMay is every tool a child may call, and which kinds may. What is not
// here is refused. Each of the profile's was read for what it does beyond
// answering: a GET at xbind, the session's record of what it holds.
var wsKidMay = map[string]int{
	// its own: notes, transcript, end
	"memory_set": kidLooks, "memory_get": kidLooks, "memory_delete": kidLooks, "recall": kidLooks,
	"message_get": kidAll, "note": kidAll, "finish": kidAll,
	"ask_user": kidAll, // it asks nobody: the question ends the run and is its answer (controlTool)

	"workspace_map": kidLooks, "tile_status": kidLooks, "tile_logs": kidLooks, "tile_api_doc": kidLooks,
	"docs_search": kidLooks, "docs_read": kidLooks,
	"updates": kidLooks, "sessions": kidLooks, "screens": kidLooks,
	"tile_call":     kidLooks, // GET and HEAD (wsKidMethod)
	"notebook_read": kidLooks,
	// what the conversation has at hand and a fork was told of
	"notebook_search": kidFork, "file_read": kidFork,

	"research": kidLooks, "research_tiles": kidLooks, // (nothing is saved: wsKidRefusedArgs)
	// what it started, which is research: ids resolve below the caller only (node)
	"subagent_wait": kidLooks, "subagent_status": kidLooks, "subagent_result": kidLooks,

	"read": kidResearch, "ls": kidResearch, "glob": kidResearch, "grep": kidResearch,
	"pr_list": kidResearch, "pr_read": kidResearch, // the tile's pull requests (ws_prs.go)
}

// wsKidInstead is what a child reads for a tool that isn't its own: what to
// do instead. Every other name gets wsKidOther.
var wsKidInstead = map[string]string{
	"tile_create":        "say in your answer which tile to make, from which template and why; the conversation asks for it",
	"plan_propose":       "say in your answer what to propose, line by line (kind, args, why); the conversation proposes it",
	"admin_propose":      "say in your answer what to propose, line by line (kind, args, why); the conversation proposes it",
	"admin_changes":      "what the conversation proposed is its own to follow: do your job without it",
	"pending_requests":   "what waits for the person is the conversation's to follow: do your job without it",
	"request_withdraw":   "say in your answer which request to take back and why; the conversation does it",
	"tile_agent_brief":   "say in your answer what a tile agent should be told (the tile, the goal, done when, what you found); the conversation briefs it",
	"tile_agent_start":   "say in your answer which tile needs a tile agent and for what; the conversation starts it, once its person allows it",
	"tile_agent_message": "say in your answer what to tell the tile agent; the conversation sends it",
	"tile_agent_nudge":   "tile agents are the conversation's: say in your answer which one needs a word, and why",
	"tile_agent_cancel":  "say in your answer which tile agent to stop and why; the conversation does it",
	"tile_agent_status":  "tile agents are the conversation's to follow (sessions says which are open and where they stand)",
	"tile_agent_result":  "tile agents are the conversation's: it reads their reports",
	"tile_agents":        "tile agents are the conversation's to follow (sessions says which are open and where they stand)",
	"session_end":        "say in your answer which session to end and why; the conversation does it",
	"preview":            "say in your answer which tile's page to look at, and for what; the conversation opens it",
	"web_read":           "the web is the conversation's to read, page by page: say in your answer which address, and what to look for",
	"mcp_tools":          "an assistant's tools are the conversation's to use: say in your answer which server you need, and for what",
	"mcp_call":           "say in your answer which tool to call, with which arguments; the conversation calls it",
	"repo_look":          "say in your answer which repository to look at, and for what; the conversation does it",
	"import_check":       "say in your answer which imported tile to check; the conversation does it (updates says what xbin has seen)",
	"account_lookup":     "say in your answer whose account to look up, and for what; the conversation does it",
	"file_write":         "the session files are the conversation's to write: put the text in your answer",
	"file_edit":          "the session files are the conversation's to write: say in your answer what to change in which",
	"file_read":          "you have no session files: what you need of them the conversation puts in your job",
	"notebook_search":    "read the pages your job names (notebook_read), or say in your answer which you miss",
	"notebook_write":     "the notebook is the conversation's to write: say in your answer what is worth keeping",
	"notebook_edit":      "the notebook is the conversation's to write: say in your answer what to change on which page",
	"notebook_archive":   "the notebook is the conversation's to write: say in your answer which page is out of date, and why",
	"plan":               "the plan is the conversation's: say in your answer what is done and what should change in it",
	"subagent_spawn":     "only the conversation starts sub-agents: do the job yourself (research reads a tile's code for you)",
	"subagent_message":   "a sub-agent's answer is final here: ask again with a new research call",
	"subagent_cancel":    "what you started is stopped when you answer: leave it, and answer",
	"workflow":           "only the conversation starts a workflow: do the job yourself",
}

const wsKidOther = "say in your answer what to do, with everything it needs; the conversation does it"

// wsKidRefusedArgs are the arguments that make one of its tools do more
// than look, by tool. Said to it, not dropped: it would report as done what
// wasn't.
var wsKidRefusedArgs = map[string]map[string]string{
	"tile_call": {
		"body":      "a GET takes no body",
		"body_from": "a GET takes no body",
		"replaces":  "you file nothing, so you replace nothing: say in your answer what to change about that request",
	},
	"research": {"save_as": "the notebook is the conversation's to write: leave save_as out, and say in your answer what is worth keeping"},
}

// wsKidRefused is why run, a child, may not make this call (nil: it may).
// name is the call's as the model wrote it: an old name of a tool is that
// tool.
func wsKidRefused(run *Run, cfg Config, name string, args map[string]any) error {
	if canon, ok := subagentAliases[name]; ok {
		name = canon
	}
	kind := wsKidKind(run, cfg)
	if kind == kidResearch && wsKidMay[name]&kind == 0 {
		return fmt.Errorf("%s is not available to a research subagent: it reads %s, and changes nothing else", name, codeReaderKinds[wsReaderKind].What)
	}
	if kind == 0 || wsKidMay[name]&kind == 0 {
		return fmt.Errorf("%s: you look here and never act: %s", name, orStr(wsKidInstead[name], wsKidOther))
	}
	if name == "tile_call" && wsKidMethod(args) == "" {
		return errors.New("tile_call: you look here and never act: GET (or HEAD) only. Say in your answer which call to make (tile, method, path, body) and why; the conversation asks its person for it")
	}
	for arg, why := range wsKidRefusedArgs[name] {
		if wsArgGiven(args[arg]) {
			return fmt.Errorf("%s with %s: %s", name, arg, why)
		}
	}
	return nil
}

// wsArgGiven: a model gave the argument something. What a model fills an
// argument with that it doesn't use (null, "", 0, false, an empty list) is
// nothing.
func wsArgGiven(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case string:
		return strings.TrimSpace(x) != ""
	case bool:
		return x
	case float64:
		return x != 0
	case []any:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	}
	return true
}

// wsKidMethod is a child's tile_call's method when it is a read ("" when
// not, or not text).
func wsKidMethod(args map[string]any) string {
	switch m := strings.ToUpper(strings.TrimSpace(str(args["method"]))); m {
	case http.MethodGet, http.MethodHead:
		return m
	}
	return ""
}

// wsKidArgs is args as a child's call of one of the profile's tools runs
// with them: the ones the tool offers a child, the method of a call as it
// was judged.
func wsKidArgs(name string, args map[string]any) map[string]any {
	spec, ok := wsKidSpec(name)
	if !ok {
		return map[string]any{}
	}
	props, _ := spec.Function.Parameters["properties"].(map[string]any)
	out := make(map[string]any, len(args))
	for k, v := range args {
		if _, offered := props[k]; offered {
			out[k] = v
		}
	}
	if name == "tile_call" {
		out["method"] = wsKidMethod(args)
	}
	return out
}

// wsRefuse answers the calls of a step a workspace agent's run may not
// make, and returns the others: a child's by wsKidRefused, the
// conversation's own where a sub-agent is asked for that it can't have.
// First in execTools, before a step is parked for anyone.
func (e *Engine) wsRefuse(ts *turnState, calls []toolCall) []toolCall {
	if !wsMode() {
		return calls
	}
	kept := calls[:0:0]
	for _, tc := range calls {
		args, _ := callArgs(tc, ts.own)
		var err error
		switch {
		case wsKid(ts.run):
			err = wsKidRefused(ts.run, ts.cfg, tc.Function.Name, args)
		case ts.run.Origin == originWorkspace:
			if err = wsSpawnRefused(tc.Function.Name, args); err == nil {
				err = wsFlowRefused(tc.Function.Name) // (ws_kids_flow.go)
			}
		}
		if err != nil {
			e.settleResult(ts, tc, "error: "+err.Error())
			continue
		}
		kept = append(kept, tc)
	}
	return kept
}

// wsSpawnRefused is why the conversation may not start the sub-agent it
// asks for (nil: it may): one of its own takes no prompt, files or sandbox
// of the caller's, and is no coding agent.
func wsSpawnRefused(name string, args map[string]any) error {
	if canon, ok := subagentAliases[name]; ok {
		name = canon
	}
	if name != "subagent_spawn" {
		return nil
	}
	for _, a := range []struct{ arg, why string }{
		{"harness", "a coding agent works in a tile: tile_agent_brief and tile_agent_start"},
		{"harness_mode", "a coding agent works in a tile: tile_agent_brief and tile_agent_start"},
		{"sandbox", "a sub-agent of yours has no sandbox: it looks, through xbin"},
		{"cwd", "a sub-agent of yours has no sandbox: it looks, through xbin"},
		{"files", "a sub-agent of yours has no files: put what it needs in task"},
		{"system", "a sub-agent of yours has a prompt of its own: put what it needs in task"},
	} {
		if wsArgGiven(args[a.arg]) {
			return fmt.Errorf("subagent_spawn with %s: %s", a.arg, a.why)
		}
	}
	return nil
}

// --- where a child's calls run --------------------------------------------------

// wsKidTool is runTool for a child: refused by the list, or one of the
// profile's tools run for it (done), else its own (a note, its transcript),
// which runTool runs as any run's.
func (ag *Agent) wsKidTool(ctx context.Context, run *Run, cfg Config, name string, args map[string]any) (out string, done bool, err error) {
	if err := wsKidRefused(run, cfg, name, args); err != nil {
		return "", true, err
	}
	tool := coordWorkspace.tools[name]
	if tool == nil || cfg.CodeRead != nil {
		return "", false, nil
	}
	if tool.Run == nil {
		return "", true, fmt.Errorf("unknown tool %q", name) // (one that needs the turn: wsKidEngineTool)
	}
	s, err := ag.wsKidSession(ag.db, run)
	if err != nil {
		return "", true, err
	}
	out, err = tool.Run(ctx, ag, coordCall{Run: run, Cfg: cfg, Scope: s, Args: wsKidArgs(name, args)})
	return out, true, err
}

// wsKidEngineTool is coordEngineTool for a child: research, which waits as
// a sub-agent does.
func (e *Engine) wsKidEngineTool(ctx context.Context, ts *turnState, tc toolCall) {
	args, _ := callArgs(tc, ts.own)
	name := tc.Function.Name
	err := wsKidRefused(ts.run, ts.cfg, name, args)
	tool := coordWorkspace.tools[name]
	if err == nil && (tool == nil || tool.Engine == nil) {
		err = fmt.Errorf("unknown tool %q", name)
	}
	var s *wsSession
	if err == nil {
		s, err = e.ag.wsKidSession(e.db, ts.run)
	}
	if err != nil {
		e.settleResult(ts, tc, "error: "+err.Error())
		return
	}
	tool.Engine(e, wsLook(ctx), ts, tc, s)
}

// wsKidSession is the session a child works through: its conversation's,
// under the rules the conversation's own calls have (wsSessionAt).
func (ag *Agent) wsKidSession(t *DB, run *Run) (*wsSession, error) {
	if !wsKid(run) {
		return nil, errors.New("the workspace tools are a workspace agent's own")
	}
	root, err := t.getRun(rootOf(run))
	if err != nil || root.Owner != run.Owner {
		return nil, errors.New("the conversation that started you is gone: nothing of it can be read any more")
	}
	return wsSessionAt(t, root)
}

// wsWorking: the conversation run, or something it started, is at work.
func (d *DB) wsWorking(run int64) bool {
	rows, err := d.queryRuns(`WHERE root_id=?`, run)
	for _, r := range rows {
		if active(r.Status) {
			return true
		}
	}
	return err != nil
}

func init() { llmRefuseHooks = append(llmRefuseHooks, wsKidLLMRefuse) }

// wsKidLLMRefuse (llmRefuseHooks): a child makes no model call without its
// conversation's session — the handle its call is judged by (wsLLMHeader).
// One that is deleted takes its children with it; a call that was on its
// way then stops here.
func wsKidLLMRefuse(req LLMRequest) error {
	ag := projAg()
	if !wsMode() || ag == nil || ag.db == nil || req.Run == 0 {
		return nil
	}
	run, err := ag.db.getRun(req.Run)
	if err == nil && (!wsKid(run) || ag.wsSessionOfText(run) != nil) {
		return nil
	}
	return errors.New("the conversation this was for is gone: nothing is sent to its model any more")
}

// --- a call that looks ------------------------------------------------------------

type wsLookKey struct{}

// wsLook marks ctx as a child's: what runs under it reads, and does nothing
// else, whatever code it reaches.
func wsLook(ctx context.Context) context.Context { return context.WithValue(ctx, wsLookKey{}, true) }

// wsLooks: ctx is a child's.
func wsLooks(ctx context.Context) bool { on, _ := ctx.Value(wsLookKey{}).(bool); return on }

// errWsLooks: a child's call reached something that acts. Never by a tool
// it may call (the tests hold that): a mistake, stopped here.
var errWsLooks = errors.New("a sub-agent only looks: this would change something, so it was not done")

// wsLookRefused is why the call to xbind may not be made in ctx (nil: it
// may): a child's is a GET, or the record of the session it looks through —
// a new handle where xbind forgot the old one, the orgs whose data it now
// holds, what its model may read.
func wsLookRefused(ctx context.Context, method, path string) error {
	if !wsLooks(ctx) || method == http.MethodGet || method == http.MethodHead {
		return nil
	}
	if rest, ok := strings.CutPrefix(path, wsSessionsPath); ok {
		id, what, _ := strings.Cut(strings.TrimPrefix(rest, "/"), "/")
		if u, err := url.PathUnescape(id); err != nil || strings.ContainsAny(u, "/?#") {
			return errWsLooks
		}
		switch {
		case method == http.MethodPost && rest == "",
			method == http.MethodPost && id != "" && (what == "taint" || what == "allows"),
			method == http.MethodDelete && id != "" && what == "": // a new handle that may not hold what the session does (wsOpenHolding)
			return nil
		}
	}
	return errWsLooks
}
