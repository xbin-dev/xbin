// coord_research.go — a coordinator's research subagents (D222), whatever
// its profile (coord_profile.go): a coordinator has no reach into code of
// its own, so it asks a subagent that has — one whose config is built by
// the profile, never from the call's arguments: a CodeReadBinding
// (coord_reader.go) and a base prompt. The kit makes the run through the
// subagent machinery (it waits as a subagent does, or answers later as a
// message), holds it to its tools (runCodeReadTool) and to the profile's
// limits: so many at once, each with so long to answer — after that its
// tools refuse. Its class and lane are its parent's (childConfig), so it
// gains nothing the coordinator lacks but the code its binding names.
// Research children don't count against the coordinator tree's lifetime
// spawn budget (they can't spawn).
//
// A profile's research tool is its own (its arguments name what the
// profile coordinates): the kit resolves the coordinator, the tool decides
// the binding and calls researchSpawn.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// researchQMax is the most a research question holds (bytes).
const researchQMax = 8 << 10

// researchStart is one research subagent to start, as its profile decided
// it.
type researchStart struct {
	Question string           // checked: researchQuestion
	Label    string           // a short name for it (the call's)
	Wait     bool             // the call waits for its answer
	Binding  *CodeReadBinding // what it reads
	System   string           // its base prompt
	// Limit is how many run at once in Scope ("this project": the words of
	// the refusal), Running how many do now — asked again in the
	// transaction that makes one; Timeout is its time to answer.
	Limit   int
	Scope   string
	Running func(t *DB) int
	Timeout time.Duration
	// Config is the profile's last word on the child's config, after the
	// kit took its subagents, sandbox, coding agent and optional features
	// away (nil: none).
	Config func(child *Config)
	// Place, when set, decides where the run goes, in the transaction that
	// makes it — in place of Limit's refusal: nil to start now, the link of
	// a research subagent to queue behind (it waits, and starts when that
	// one has ended — without its answer: it was only behind it), or why it
	// can't (a full queue).
	Place func(t *DB) (after *Link, err error)
	// Link names the link it is made under ("": Label, else "research").
	Link string
}

// researchQuestion is a research call's question, trimmed, or why it won't
// do.
func researchQuestion(q string) (string, error) {
	q = strings.TrimSpace(q)
	switch {
	case q == "":
		return "", errors.New("question: what to find out")
	case len(q) > researchQMax:
		return "", fmt.Errorf("question: at most %d bytes", researchQMax)
	}
	return q, nil
}

// researchRoom refuses a research subagent while s.Limit of them run in
// s.Scope (hint: the refusal says what to do instead).
func researchRoom(t *DB, s researchStart, hint bool) error {
	n := s.Running(t)
	if n < s.Limit {
		return nil
	}
	if hint {
		return fmt.Errorf("%d research subagents of %s are running (at most %d): wait for one (subagent_wait), or ask one of them more (subagent_message)", n, s.Scope, s.Limit)
	}
	return fmt.Errorf("%d research subagents of %s are running (at most %d)", n, s.Scope, s.Limit)
}

// researchTimeoutOf is how long research subagent run has to answer: its
// coordinator's profile's limit (a subagent carries its root's origin).
func researchTimeoutOf(run *Run) time.Duration {
	if p := coordProfiles.byOrigin[run.Origin]; p != nil && p.Limits.ResearchTimeout > 0 {
		return p.Limits.ResearchTimeout
	}
	return 10 * time.Minute
}

// researchSpawn makes s's research subagent as a child of the turn's run
// and answers what the call says now: "" while it waits (its placeholder
// stands until resolveAwait answers it), else that it started.
func (e *Engine) researchSpawn(ts *turnState, tc toolCall, s researchStart) (string, error) {
	childID, _, after, err := e.researchMake(ts, tc, s, s.Wait)
	if err != nil {
		return "", err
	}
	if s.Wait {
		return "", nil // the placeholder waits; resolveAwait answers it
	}
	if after != 0 {
		return fmt.Sprintf("queued research subagent #%d: it starts when #%d has answered (at most %d run at once); its answer arrives as a message when it is done", childID, after, s.Limit), nil
	}
	return fmt.Sprintf("started research subagent #%d in the background; its answer arrives as a message when it is done", childID), nil
}

// researchMake makes the run and its link — a foreground one, the call's,
// when fg — and says which run it is queued behind (0: none, it starts now).
func (e *Engine) researchMake(ts *turnState, tc toolCall, s researchStart, fg bool) (childID, linkID, after int64, err error) {
	run, cfg := ts.run, ts.cfg
	q := s.Question
	label := clip(oneLineTitle(s.Label), 80)
	title := "research: " + orStr(label, clip(oneLineTitle(q), 60))
	child := childConfig(cfg, s.System)
	child.CodeRead = s.Binding
	child.Subagents, child.Sandbox, child.Attached, child.Engine, child.Harness = false, nil, nil, "", nil
	if child.Features == nil {
		child.Features = map[string]bool{}
	}
	for _, f := range []string{"skills", "files", "repl", "workflow", "watcher", "threads"} {
		child.Features[f] = false
	}
	if s.Config != nil {
		s.Config(&child)
	}
	err = e.fenced(func(t *DB) error {
		var behind *Link
		if s.Place != nil {
			var err error
			if behind, err = s.Place(t); err != nil {
				return err
			}
		} else if err := researchRoom(t, s, false); err != nil { // again, in the transaction
			return err
		}
		status, pending := statusRunning, ""
		if behind != nil {
			status, pending = statusAwait, `{"kind":"deps","quiet":true}`
		}
		cfgJSON, _ := json.Marshal(child)
		var err error
		if childID, err = t.createRunStamped(title, string(cfgJSON), run.ID, status, runStamp{}); err != nil {
			return err
		}
		if pending != "" {
			if _, err := t.q.Exec(`UPDATE runs SET pending=? WHERE id=?`, pending, childID); err != nil {
				return err
			}
		}
		if _, err := t.addMessage(&Message{RunID: childID, Role: "system", Content: child.System}); err != nil {
			return err
		}
		tm := &Message{RunID: childID, Role: "user", Content: q}
		if _, err := t.addMessage(tm); err != nil {
			return err
		}
		if err := t.recordAsk(tm, "parent", fmt.Sprintf("#%d", run.ID)); err != nil {
			return err
		}
		mode, tcID, deadline := "bg", "", int64(0)
		if fg {
			// queued: its wait is the ones ahead of it as well (each at most its timeout)
			ahead := int64(1)
			if behind != nil {
				ahead += 1 + int64(t.researchQueueDepth(behind.ChildID))
			}
			mode, tcID, deadline = "fg", tc.ID, e.unix()+ahead*int64(s.Timeout/time.Second)+30
		}
		if err := t.q.QueryRow(`INSERT INTO links (parent_id, child_id, tool_call_id, mode, deadline, label, created)
			VALUES (?, ?, ?, ?, ?, ?, ?) RETURNING id`, run.ID, childID, tcID, mode, deadline, orStr(s.Link, orStr(label, "research")), e.unix()).Scan(&linkID); err != nil {
			return err
		}
		if behind != nil {
			if _, err := t.q.Exec(`INSERT OR IGNORE INTO link_deps (child_id, dep_link, dep_run) VALUES (?, ?, ?)`, childID, behind.ID, behind.ChildID); err != nil {
				return err
			}
			after = behind.ChildID
		}
		e.emitStep(t, ts.root, t.journal(run.ID, "spawn", map[string]any{"runId": childID, "linkId": linkID, "toolCallId": tc.ID,
			"task": clip(q, 200), "mode": mode, "research": true}))
		if fg {
			wait := fmt.Sprintf("(waiting for research subagent #%d…)", childID)
			if after != 0 {
				wait = fmt.Sprintf("(research subagent #%d is queued behind #%d…)", childID, after)
			}
			if ok, _ := t.setToolPlaceholder(run.ID, tc.ID, wait); ok {
				if id, _, err := t.toolResultRow(run.ID, tc.ID); err == nil {
					e.emitMessageID(t, ts.root, run.ID, id)
				}
			}
		}
		e.emitRun(t, childID)
		e.emitLink(t, ts.root, linkID)
		t.AfterCommit(func() { e.Poke(childID) })
		return nil
	})
	return childID, linkID, after, err
}

// researchQueueDepth is how many queued runs are ahead of run in its line
// (0: run itself starts when it is started, or runs).
func (d *DB) researchQueueDepth(run int64) int {
	n := 0
	for n < 64 {
		var dep int64
		if d.q.QueryRow(`SELECT ld.dep_run FROM link_deps ld JOIN runs r ON r.id=ld.child_id
			WHERE ld.child_id=? AND r.status=?`, run, statusAwait).Scan(&dep) != nil || dep == 0 {
			return n
		}
		n, run = n+1, dep
	}
	return n
}

// researchStartedAt is when run began its research (unix seconds): when it
// was made, or — queued behind another — when the last one ahead of it
// ended, or when it was asked more after it had answered (a new link,
// subagent_message). Its time to answer counts from then (runCodeReadTool).
func (d *DB) researchStartedAt(run *Run) int64 {
	var settled, asked int64
	_ = d.q.QueryRow(`SELECT COALESCE(MAX(created), 0) FROM links WHERE child_id=?`, run.ID).Scan(&asked)
	_ = d.q.QueryRow(`SELECT COALESCE(MAX(l.settled), 0) FROM link_deps ld JOIN links l ON l.id=ld.dep_link WHERE ld.child_id=?`, run.ID).Scan(&settled)
	return max(run.Created, settled, asked)
}

// researchTool is a profile's research tool as execTools runs it
// (coordTool.Engine): f does the call for the scope the coordinator
// resolved to (through researchSpawn) and this settles what it answers.
func researchTool(f func(e *Engine, ctx context.Context, ts *turnState, tc toolCall, scope any, args map[string]any) (string, error)) func(*Engine, context.Context, *turnState, toolCall, any) {
	return func(e *Engine, ctx context.Context, ts *turnState, tc toolCall, scope any) {
		args, _ := callArgs(tc, ts.own)
		out, err := f(e, ctx, ts, tc, scope, args)
		if err != nil {
			out = "error: " + err.Error()
		}
		if out != "" {
			e.settleResult(ts, tc, out)
		}
	}
}
