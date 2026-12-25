// workflow_tool.go — the `workflow` tool (D411): a script the model writes
// that starts and combines many sub-agents. It makes the workflow's run and
// answers; workflow_pass.go runs it. A workflow has no other tool of its
// own: its id is a sub-agent's (subagent_wait, _status, _result, _cancel).
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const workflowToolName = "workflow"

// maxWorkflowsAtOnce is how many workflows of one conversation work at once.
const maxWorkflowsAtOnce = 2

const (
	defaultWorkflowAgents   = 200
	defaultWorkflowParallel = 8
	defaultWorkflowWarn     = 3_000_000
	workflowTokensMost      = 1_000_000_000 // of either setting
)

func (c Config) maxWorkflowAgents() int {
	return clampCfg(c.MaxWorkflowAgents, defaultWorkflowAgents, 1000)
}
func (c Config) maxWorkflowParallel() int {
	return clampCfg(c.MaxWorkflowParallel, defaultWorkflowParallel, 16)
}

// workflowTokens are the tokens past which a conversation's workflow is
// called large, and those past which it starts no more agents (0: no such
// limit), as they are set now (D418). The workspace agent's are its
// person's (ws_kids_flow.go); a tile agent's too, in its config.
var workflowTokens = func(c Config) (warn, most int64) {
	return int64(clampCfg(c.WorkflowWarnTokens, defaultWorkflowWarn, workflowTokensMost)), int64(clampCfg(c.MaxWorkflowTokens, 0, workflowTokensMost))
}

var (
	// workflowFile reads the script a call names by path: one of the
	// conversation's session files. A tile agent's is a file of its tile.
	workflowFile = func(_ context.Context, ag *Agent, run *Run, _ Config, path string) (string, error) {
		p, err := normReplPath(path)
		if err != nil {
			return "", err
		}
		f, err := ag.db.replFile(run.ID, p)
		if err != nil {
			return "", err
		}
		if f.Binary {
			return "", fmt.Errorf("%s is no script: at most %d KiB of text", p, maxWorkflowScript>>10)
		}
		return f.Content, nil
	}
	// workflowPicksModel: may a script name its agents' model? Where a
	// conversation runs on a model of its own choosing: not a tile agent's or
	// the workspace agent's, whose model is their person's pick.
	workflowPicksModel = func(Config) bool { return !tileMode() && !wsMode() }
)

// workflowOffered: the tool is the conversation's own, never a sub-agent's.
// One that may not spawn (a channel's profile that denies subagent_spawn)
// has no workflow either: it would start the same sub-agents.
func workflowOffered(cfg Config, depth int) bool {
	return cfg.Subagents && depth == 0 && cfg.feature("scripts") && !cfg.denied("subagent_spawn")
}

const workflowToolWords = `Run a JavaScript you write that starts and combines many sub-agents. ` +
	`For work in many independent pieces, or in stages over a list, and when the person asks for a workflow or thoroughness; for a few sub-agents use subagent_spawn. ` +
	`It answers at once with an id (for subagent_status, _wait, _result, _cancel); the result comes as a message.

The script is the body of an async function, plain JavaScript without imports, files or network:
export const meta = { name: 'review', description: 'Review the change', phases: [{ title: 'Find' }, { title: 'Check' }] }
const BUGS = { type: 'object', required: ['bugs'], properties: { bugs: { type: 'array', items: { type: 'string' } } } }
const found = await pipeline(['a.js','b.js'],
  (f) => agent(` + "`Look for bugs in ${f}. Answer with …`" + `, { label: f, phase: 'Find', schema: BUGS }),
  (r, f) => r && parallel(r.bugs.map((b) => () => agent(` + "`In ${f}, is this real? ${b}`" + `, { phase: 'Check' }))))
return found.filter(Boolean)

- meta comes first, a plain literal.
- agent(prompt, {label, phase, schema, FORKeffort}): a promise of its answer, text or, with schema (JSON Schema), an object that fits; null when it failed or was stopped, so check. An agent starts BLANKFILES: its prompt says all it needs and what to answer.FORKED
- pipeline(items, ...stages): each item goes through the stages by itself, each called with (previous, item, index). Prefer it: parallel(functions) waits for all: when the next step needs every answer. What throws is null.
- phase(title) and log(text) are what the person sees. args: this call's. budget.remaining(): tokens left, or Infinity; past it agent() throws.
- Date.now(), new Date() and Math.random() throw. What it returns (JSON) is the result: keep it short; past 12 KB subagent_result reads the rest.
No two agents write the same file. Size it to what was asked: a few agents for a check, dozens for an audit, AGENTS at most.`

func workflowToolSpec(cfg Config) toolSpec {
	fork, forked := "", ""
	if cfg.feature("forks") {
		fork, forked = "fork, ", " fork: true starts it with this conversation instead."
	}
	if workflowPicksModel(cfg) {
		fork += "model, "
	}
	files := ""
	if givesFiles(cfg) {
		files = ", without your session files"
	}
	limit := "a limit on the tokens its agents may spend together, output and uncached input: only where the person named one"
	if _, most := workflowTokens(cfg); most > 0 {
		limit += fmt.Sprintf(" (without it, and at most: %d)", most)
	}
	desc := strings.NewReplacer("FILES", files, "FORKED", forked, "FORK", fork, "AGENTS", fmt.Sprint(cfg.maxWorkflowAgents())).Replace(workflowToolWords)
	return toolSpec{Type: "function", Function: funcDef{Name: workflowToolName, Description: desc, Parameters: obj(nil, map[string]any{
		"script":        strProp("the script"),
		"args":          map[string]any{"type": "object", "description": "the script's args, as JSON and not as text, e.g. {\"files\": [\"a.go\", \"b.go\"]}"}, // (any value is taken; a provider wants a type)
		"path":          strProp("instead of script: a file that holds it"),
		"resume":        intProp("an earlier workflow's id: the agents it finished are not run again while the script asks for the same ones in the same order. Without script, its script again"),
		"wait":          boolProp("true: wait for the result here (default false)"),
		"budget_tokens": intProp(limit),
	})}}
}

// workflowTool starts a workflow.
func (e *Engine) workflowTool(ctx context.Context, ts *turnState, tc toolCall) (string, error) {
	run, cfg := ts.run, ts.cfg
	switch {
	case !cfg.feature("scripts") || cfg.denied("subagent_spawn"):
		return "", errors.New("workflows are turned off for this agent: do the work yourself, or with subagent_spawn where you have it")
	case run.Depth != 0 || cfg.Fork != nil:
		return "", errors.New("only the conversation itself can start a workflow, not a sub-agent: do your own part of the work")
	case e.halted():
		return "", errors.New("the owner has halted this agent: no workflow until they resume it")
	case workflowsStuck.Load() >= maxWorkflowsStuck:
		return "", errors.New("earlier workflows' scripts are stuck in this process: use subagent_spawn")
	}
	// args as it was written: its numbers and the order of its keys are the script's
	var raw struct{ Args json.RawMessage }
	if err := json.Unmarshal([]byte(tc.Function.Arguments), &raw); err != nil {
		return "", errors.New("the arguments are not a JSON object")
	}
	args, _ := callArgs(tc, ts.own)
	wait := args["wait"] == true || !cfg.feature("workflow") // that key: nothing in the background, as subagent_spawn has it
	w := &workflowRow{Script: str(args["script"]), Call: tc.ID, Started: e.unix()}
	w.Warn, w.Budget = workflowTokens(cfg)
	if n := int64(toInt(args["budget_tokens"])); n > 0 && (w.Budget == 0 || n < w.Budget) {
		w.Budget = n
	}
	var err error
	if path := strings.TrimSpace(str(args["path"])); path != "" {
		if strings.TrimSpace(w.Script) != "" {
			return "", errors.New("give script or path, not both")
		}
		if w.Script, err = workflowFile(ctx, e.ag, run, cfg, path); err != nil {
			return "", fmt.Errorf("path: %w", err)
		}
	}
	if w.Args, err = workflowArgs(raw.Args); err != nil {
		return "", err
	}
	if id := int64(toInt(args["resume"])); id != 0 {
		old, err := e.resumable(run, id)
		if err != nil {
			return "", fmt.Errorf("resume: %w", err)
		}
		w.Resumes = old.Run
		if strings.TrimSpace(w.Script) == "" {
			w.Script = old.Script
		}
		if w.Args == "" {
			w.Args = old.Args
		}
	}
	sc, err := parseWorkflow(w.Script)
	if err != nil {
		return "", err
	}
	if argsLeftOut(w.Script, w.Args) {
		return "", errArgsLeft
	}
	w.Name, w.Description = sc.Meta.Name, sc.Meta.Description
	for _, p := range sc.Meta.Phases {
		w.addPhase(p.Title, p.Detail)
	}
	err = e.fenced(func(t *DB) error {
		if n := t.workflowsRunning(ts.root); n >= maxWorkflowsAtOnce {
			return fmt.Errorf("%d workflows of this conversation are running, the most at once: wait for one (subagent_wait) or stop one (subagent_cancel)", n)
		}
		return e.makeWorkflow(t, ts, tc, w, wait)
	})
	if err != nil {
		return "", err
	}
	if wait {
		return "", nil // the placeholder waits; resolveAwait answers it
	}
	return fmt.Sprintf("started workflow #%d (%s) in the background; its result will arrive as a message when it ends", w.Run, w.Name), nil
}

// makeWorkflow makes a workflow's run, its row and its link in the caller's
// transaction, and wakes it at the commit. It isn't makeChild's: it has no
// system prompt and no task, and holds its conversation's config as it is,
// for the agents it makes (childConfig).
func (e *Engine) makeWorkflow(t *DB, ts *turnState, tc toolCall, w *workflowRow, wait bool) error {
	run, cfg := ts.run, ts.cfg
	if ok, n, most := t.reserveSpawn(ts.root, cfg.maxSpawn()); !ok {
		return fmt.Errorf("this conversation has already created %d runs (its lifetime budget of %d): ask the owner to raise maxSpawn", n, most)
	}
	cfgJSON, _ := json.Marshal(cfg)
	id, err := t.createRunStamped(w.Name, string(cfgJSON), run.ID, statusAwait, runStamp{Engine: engineWorkflow})
	if err != nil {
		return err
	}
	w.Run = id
	if _, err := t.q.Exec(`UPDATE runs SET pending=? WHERE id=?`, workflowPark, id); err != nil {
		return err
	}
	// what a page that knows no workflow shows of the run
	if _, err := t.addMessage(&Message{RunID: id, Role: "user", Content: strings.TrimSpace("Workflow " + w.Name + "\n" + w.Description)}); err != nil {
		return err
	}
	if err := t.addWorkflow(w); err != nil {
		return err
	}
	mode, call, deadline := "bg", "", int64(0)
	if wait {
		mode, call, deadline = "fg", tc.ID, e.unix()+int64(cfg.subagentTimeout())
	}
	var link int64
	if err := t.q.QueryRow(`INSERT INTO links (parent_id, child_id, tool_call_id, mode, deadline, label, created)
		VALUES (?, ?, ?, ?, ?, ?, ?) RETURNING id`, run.ID, id, call, mode, deadline, w.Name, e.unix()).Scan(&link); err != nil {
		return err
	}
	if err := t.parkWorkflow(id, link); err != nil {
		return err
	}
	if wait {
		if ok, _ := t.setToolPlaceholder(run.ID, tc.ID, fmt.Sprintf("(waiting for workflow #%d…)", id)); ok {
			if mid, _, err := t.toolResultRow(run.ID, tc.ID); err == nil {
				e.emitMessageID(t, ts.root, run.ID, mid)
			}
		}
	}
	e.emitStep(t, ts.root, t.journal(run.ID, "spawn", map[string]any{"runId": id, "linkId": link, "toolCallId": tc.ID,
		"task": orStr(w.Description, w.Name), "mode": mode, "after": []int64{}, "workflow": w.Name}))
	e.emitRun(t, id)
	e.emitLink(t, ts.root, link)
	e.emitWorkflow(t, ts.root, id)
	t.AfterCommit(func() { e.Poke(id) })
	return nil
}

// resumable is the earlier workflow a call resumes: one of this
// conversation, and over.
func (e *Engine) resumable(run *Run, id int64) (*workflowRow, error) {
	n, err := e.node(run, id, true)
	if err != nil {
		return nil, err
	}
	w, err := e.db.workflow(id)
	if n.Engine != engineWorkflow || err != nil {
		return nil, fmt.Errorf("#%d is not a workflow", id)
	}
	if !resting(n.Status) {
		return nil, fmt.Errorf("workflow #%d is still running: stop it first (subagent_cancel)", id)
	}
	return w, nil
}

// addPhase adds a phase to the ones shown, once.
func (w *workflowRow) addPhase(title, detail string) bool {
	for _, p := range w.Phases {
		if p.Title == title {
			return false
		}
	}
	if len(w.Phases) >= maxWorkflowPhases {
		return false
	}
	w.Phases = append(w.Phases, workflowPhaseRow{Title: title, Detail: detail})
	return true
}
