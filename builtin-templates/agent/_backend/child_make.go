// child_make.go — how a child run comes to be, whatever asked for it: a
// subagent_spawn (subagent_tools.go), a fork (fork.go), an agent() call of a
// workflow's script (workflow_*.go). One transaction: the run with its
// config, system prompt and first message, its link to the parent, its
// dependencies, the parent's step. What differs is in childSpec.
package main

import (
	"encoding/json"
	"fmt"
	"strings"
)

// childSpec is a child to make. The zero value of a field is "as the
// parent's" or "none".
type childSpec struct {
	Task   string // its first message
	Label  string // the link's: a few words people see
	Title  string // the run's ("" = the label, else the task's start)
	System string // a system prompt of its own (never with a fork)

	Fork   bool            // it starts with the parent's conversation (fork.go, D410); Task is its directive
	Answer json.RawMessage // the JSON schema its answer must fit (answer_schema.go, D411)
	Pick   string          // a model other than the parent's
	Effort string          // … or another effort

	Sandbox *SandboxBinding
	Coder   *harnessSpawn // a coding agent
	Files   *filePlan     // the session files it is given; the caller drops the plan when the transaction fails
	After   []*Run        // starts once these finished, with their results

	// Its link: "fg" (the parent is parked on it: ToolCall is the call it
	// answers, Deadline when it moves to the background) or "bg".
	Mode     string
	ToolCall string
	Deadline int64
	StepCall string // the call that asked for it, for the parent's step

	Counted bool // it takes one of the tree's maxSpawn (a workflow counts its own)
}

type madeChild struct{ Run, Link int64 }

// makeChild makes s under parent (root: the conversation's), whose config is
// cfg, inside the caller's fenced transaction, and wakes it at the commit.
func (e *Engine) makeChild(t *DB, parent *Run, root int64, cfg Config, s childSpec) (madeChild, error) {
	var made madeChild
	if s.Coder != nil && t.runningHarnesses(root) >= cfg.maxHarness() {
		return made, errMaxHarness(cfg)
	}
	if s.Counted {
		ok, spawned, max := t.reserveSpawn(root, cfg.maxSpawn())
		if !ok {
			return made, fmt.Errorf("this workflow has already created %d runs (its lifetime budget of %d) — finish with what you have, or ask the owner to raise maxSpawn", spawned, max)
		}
	}
	title := s.Title
	if title == "" {
		if title = strings.TrimSpace(s.Label); title == "" {
			title = "subagent: " + clip(s.Task, 60)
			if s.Fork {
				title = "fork: " + clip(s.Task, 60)
			}
		}
	}
	child := childConfig(cfg, s.System)
	wsKidConfig(&child, parent) // a workspace agent's looks (ws_kids_tools.go, D409)
	var fork *forkStart
	if s.Fork {
		if s.System != "" || s.Sandbox != nil || s.Coder != nil || s.Files != nil {
			return made, fmt.Errorf("a fork works with its parent's prompt, sandbox and files")
		}
		var err error
		if fork, err = e.forkFrom(t, parent, cfg, s.StepCall); err != nil { // (fork_make.go)
			return made, err
		}
		child = fork.cfg
	}
	if s.Sandbox != nil {
		child.Sandbox = s.Sandbox
	}
	var stamp runStamp
	if s.Coder != nil {
		s.Coder.apply(&child, cfg)
		stamp.Engine = engineHarness
	}
	if s.Pick != "" {
		child.Pick = s.Pick
	}
	if s.Effort != "" {
		child.Effort = s.Effort
	}
	if len(s.Answer) > 0 { // asked for where it is read last: a fork's prompt is its parent's (answer_turn.go)
		child.Answer = s.Answer
		if s.Fork {
			s.Task += answerDirective(s.Answer)
		} else {
			child.System += answerContract
		}
	}
	cfgJSON, _ := json.Marshal(child)
	status, pending := statusRunning, ""
	var depLinks []*Link
	for _, d := range s.After {
		if l := t.latestLink(d.ID); l != nil {
			depLinks = append(depLinks, l)
			if l.State == linkRunning {
				status, pending = statusAwait, `{"kind":"deps"}`
			}
		}
	}
	childID, err := t.createRunStamped(title, string(cfgJSON), parent.ID, status, stamp)
	if err != nil {
		return made, err
	}
	made.Run = childID
	if pending != "" {
		_, _ = t.q.Exec(`UPDATE runs SET pending=? WHERE id=?`, pending, childID)
	}
	if fork == nil {
		if _, err := t.addMessage(&Message{RunID: childID, Role: "system", Content: child.System}); err != nil {
			return made, err
		}
	}
	if err := s.Files.apply(t, childID); err != nil {
		return made, err
	}
	switch {
	case fork != nil:
		// the conversation as it stands, then its job (fork_make.go)
		if err := fork.write(e, t, childID, parent.ID, s.Task); err != nil {
			return made, err
		}
	case s.Coder != nil:
		// a coding agent's task is its first prompt: its user row and the
		// ledger's entry are written as it is delivered (harness_pass.go)
		if _, _, err := t.enqueue(childID, inboxHPrompt, inboxBody{Text: s.Task, Source: "parent", From: parent.ID}, ""); err != nil {
			return made, err
		}
		e.emitInbox(t, root, childID)
	default:
		tm := &Message{RunID: childID, Role: "user", Content: s.Task + s.Files.words(true)}
		if _, err := t.addMessage(tm); err != nil {
			return made, err
		}
		if err := t.recordAsk(tm, "parent", fmt.Sprintf("#%d", parent.ID)); err != nil { // its task, pinned (D133)
			return made, err
		}
	}
	if err := t.q.QueryRow(`INSERT INTO links (parent_id, child_id, tool_call_id, mode, deadline, label, created)
		VALUES (?, ?, ?, ?, ?, ?, ?) RETURNING id`, parent.ID, childID, s.ToolCall, s.Mode, s.Deadline, s.Label, e.unix()).Scan(&made.Link); err != nil {
		return made, err
	}
	for _, l := range depLinks {
		_, _ = t.q.Exec(`INSERT OR IGNORE INTO link_deps (child_id, dep_link, dep_run) VALUES (?, ?, ?)`, childID, l.ID, l.ChildID)
	}
	if status == statusRunning && len(depLinks) > 0 {
		// Every dependency already finished: hand over their results now.
		_, _ = t.q.Exec(`UPDATE runs SET status=?, pending='{"kind":"deps"}' WHERE id=?`, statusAwait, childID)
	}
	step := map[string]any{"runId": childID, "linkId": made.Link, "toolCallId": s.StepCall, "task": clip(s.Task, 200),
		"mode": s.Mode, "after": idsOf(s.After)}
	if s.Coder != nil {
		step["harness"] = s.Coder.prov.ID
	}
	if s.Files != nil {
		step["files"] = s.Files.grants
	}
	if s.Fork {
		step["fork"] = true
	}
	e.emitStep(t, root, t.journal(parent.ID, "spawn", step))
	e.emitRun(t, childID)
	e.emitLink(t, root, made.Link)
	t.AfterCommit(func() { e.Poke(childID) })
	return made, nil
}
