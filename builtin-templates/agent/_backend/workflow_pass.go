// workflow_pass.go — a workflow's pass (D411): what runs its script.
//
// A workflow is a run like any other, with an actor of its own, and its pass
// decides from the database what is next. Only its VM is in memory
// (workflow_vm.go), and it may go at any time: opened again, the script runs
// from its top and is answered from the journal (workflow_store.go) until it
// asks for something new. One look is:
//
//	settle   the links of agents that are through → their journal rows, in one transaction
//	feed     each answer to the script, one at a time, in the order of `fed`
//	write    what the script did meanwhile: its new calls (queued), log, phases
//	start    queued calls, while fewer than maxWorkflowParallel work: each child with its journal row, in one transaction
//
// and again while there is something to feed; then the actor goes, and the
// next agent's settling link pokes the run. Nothing is started for the
// script before what made it ask is written, so whatever a crash cuts off is
// asked again, by the same number, and nothing is started twice.
//
// The run is parked awaiting from its first instant to its end (workflowPark
// says why), and every transaction looks first whether it is still to go on:
// a stop, or the conversation's deletion, may have come while the script ran.
package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"

	"modernc.org/sqlite"
)

const (
	// maxWorkflowCrashes is how often in a row a script may take the process
	// down with it (more memory than there is) before it isn't run again.
	maxWorkflowCrashes = 3
	// workflowRetry is when a pass the database didn't let write is tried
	// again, in seconds.
	workflowRetry = 5
)

// workflowsOff makes this process an older binary, which knows no workflow
// (a test's: TestOlderBinaryLeavesAWorkflowAtRest).
var workflowsOff atomic.Bool

// workflowSeam is a test's seam: a workflow's pass has settled what its
// agents answered ("settled") and is about to give it to the script; has
// written what the script asked for ("written"); has made a child ("made").
var workflowSeam = func(at string, run int64) {}

var (
	errWorkflowOver    = errors.New("the workflow is over, or being stopped")
	errWorkflowMessage = errors.New("a workflow runs its script and reads no messages: to change what it does, stop it (subagent_cancel) and start it again with resume and an edited script")
)

// workflowLoop is a workflow this process has open.
type workflowLoop struct {
	row   *workflowRow
	cfg   Config
	root  int64
	vm    *workflowVM
	calls map[int]*workflowOpenCall  // asked by this run of the script and not answered yet
	rows  map[int]*workflowCallRow   // the journal of its earlier runs, each until it is asked for again
	old   map[int]*workflowCallRow   // the resumed workflow's; nil once the script asked for something else
	live  map[int64]*workflowCallRow // at work, by child
	queue []*workflowOpenCall        // to be started, in order
	reuse []*workflowOpenCall        // answered in the resumed workflow
	ready []*workflowCallRow         // to be fed, in order
	dirty []*workflowCallRow         // to be written
	fed   int                        // answers the script was given, over all its runs
	drift int                        // the journal's rows from this call on are no longer its (0: none)

	used int64 // the eviction's: when a pass last had it
	busy bool  // … and that one has it now
}

// workflowOpenCall is a call the script waits on.
type workflowOpenCall struct {
	*workflowCall
	row    *workflowCallRow
	oldFed int // a reused answer's place among the resumed workflow's
}

func (e *Engine) workflowPass(run *Run, rows []*InboxRow) {
	in := sortInbox(rows)
	if stop := append(slices.Clone(in.cancel), in.interrupt...); len(stop) > 0 {
		e.stopWorkflow(run, stop)
		return
	}
	if len(rows) > 0 {
		e.consumeWithNote(run, rows, "a workflow runs its script: nothing but a stop reaches it")
	}
	if run.Status != statusAwait {
		e.wf.close(run.ID)
		return
	}
	if e.halted() {
		e.onBrake(run)
		return
	}
	ctx, cancel := context.WithCancelCause(e.base)
	e.setStepCancel(run.ID, cancel)
	done := false
	defer func() {
		e.setStepCancel(run.ID, nil)
		cancel(nil)
		if !done {
			// Stopped, deleted, handed over, a database that didn't answer:
			// the VM may be ahead of the journal now, so it goes, and
			// whoever has the run next starts from what is written.
			e.wf.close(run.ID)
		}
	}()
	err := e.runWorkflow(ctx, run)
	if done = err == nil; !done && ctx.Err() == nil && !errors.Is(err, errWorkflowOver) && !errors.Is(err, errFenced) {
		logf("workflow #%d: %v (tried again in %ds)", run.ID, err, workflowRetry)
		e.armTimer(run.ID, e.unix()+workflowRetry)
	}
	e.wf.release(run.ID)
}

// runWorkflow takes a workflow as far as it goes now. An error is none of
// the workflow's own: those end it.
func (e *Engine) runWorkflow(ctx context.Context, run *Run) error {
	w := e.wf.take(run.ID)
	var start func() error
	if w == nil {
		var err error
		if w, start, err = e.openWorkflow(run); err != nil || w == nil {
			return err
		}
	}
	for {
		first := start != nil
		over, err := e.settleAgents(run, w, first)
		if err != nil {
			return err
		}
		workflowSeam("settled", run.ID)
		if first {
			w.run(ctx, start)
			start = nil
			for _, r := range w.rows { // as it was answered before
				if r.Fed > 0 && !slices.Contains(over, r) {
					w.ready = append(w.ready, r)
				}
			}
			slices.SortFunc(w.ready, func(a, b *workflowCallRow) int { return a.Fed - b.Fed })
		}
		w.ready = append(w.ready, over...)
		e.feedWorkflow(ctx, w)
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		if w.vm.ended || w.vm.failed != nil {
			return e.endWorkflow(run, w)
		}
		if err := e.writeWorkflow(run, w); err != nil {
			return err
		}
		workflowSeam("written", run.ID)
		if err := e.startAgents(run, w); err != nil {
			return err
		}
		if len(w.ready) == 0 {
			break
		}
	}
	if len(w.live) > 0 || len(w.queue) > 0 {
		return nil // the next one through pokes it
	}
	msg := "the script waits for something that never comes: none of its agents is at work, and it asks for no other"
	if lost := w.vm.uncaught(); len(lost) > 0 {
		msg += ". It never caught: " + strings.Join(lost[:min(len(lost), 3)], "; ")
	}
	w.vm.failed = &workflowError{Msg: msg}
	return e.endWorkflow(run, w)
}

// openWorkflow makes a workflow's VM, from what is written. A workflow that
// can't be opened has failed (nil, no error).
func (e *Engine) openWorkflow(run *Run) (*workflowLoop, func() error, error) {
	row, err := e.db.workflow(run.ID)
	if err != nil {
		return nil, nil, e.closeWorkflow(run, nil, &workflowError{Msg: "its script is lost: " + err.Error()})
	}
	if row.Busy >= maxWorkflowCrashes {
		return nil, nil, e.closeWorkflow(run, row, &workflowError{Msg: fmt.Sprintf("the agent's process ended %d times while the script ran, as when it holds more memory than there is: keep lists and texts small", row.Busy)})
	}
	sc, err := parseWorkflow(row.Script)
	if err != nil {
		return nil, nil, e.closeWorkflow(run, row, &workflowError{Msg: err.Error()})
	}
	cfg, err := e.db.runConfig(run.ID)
	if err != nil {
		return nil, nil, err
	}
	rows, err := e.db.workflowCalls(run.ID, "answer")
	if err != nil {
		return nil, nil, err
	}
	w := &workflowLoop{row: row, cfg: cfg, root: rootOf(run), calls: map[int]*workflowOpenCall{}, rows: map[int]*workflowCallRow{}, live: map[int64]*workflowCallRow{}}
	for _, r := range rows {
		w.rows[r.N] = r
		w.fed = max(w.fed, r.Fed)
		if r.State == callRunning {
			w.live[r.Child] = r
		}
	}
	if row.Resumes != 0 {
		olds, err := e.db.workflowCalls(row.Resumes, "answer")
		if err != nil {
			return nil, nil, err
		}
		w.old = map[int]*workflowCallRow{}
		for _, r := range olds {
			w.old[r.N] = r
		}
	}
	vm, start, err := newWorkflowVM(sc, row.Args, workflowLimits{Agents: cfg.maxWorkflowAgents(), Budget: row.Budget, MemMB: cfg.replMemMB(), Check: checkAgentOpts(cfg)})
	if err != nil {
		return nil, nil, e.closeWorkflow(run, row, &workflowError{Msg: err.Error()})
	}
	w.vm = vm
	e.wf.add(run.ID, w)
	return w, start, nil
}

// checkAgentOpts refuses, at the agent() that asks, what this conversation's
// agents can't be given.
func checkAgentOpts(cfg Config) func(o workflowOpts) error {
	return func(o workflowOpts) error {
		switch {
		case o.Fork && !cfg.feature("forks"):
			return errors.New("fork: forks are turned off for this agent")
		case o.Fork && (o.Model != "" || o.Effort != ""):
			return errors.New("fork: a fork runs as the conversation does, with no model or effort of its own")
		case o.Model != "" && !workflowPicksModel(cfg):
			return errors.New("model: every agent here runs on the conversation's model")
		case !validPick(o.Model):
			return errors.New("model: that is no model's id")
		case !validEffort(o.Effort):
			return errors.New(effortWords)
		}
		return nil
	}
}

// workflowGoes is the first line of every transaction of a pass: the run is
// there, works, and nobody has asked it to stop.
func (d *DB) workflowGoes(run int64) error {
	var stops int
	err := d.q.QueryRow(`SELECT (SELECT count(*) FROM inbox i WHERE i.run_id=r.id AND i.delivered_at=0 AND i.kind IN ('cancel','interrupt'))
		FROM runs r WHERE r.id=? AND r.status='awaiting'`, run).Scan(&stops)
	if err != nil || stops > 0 {
		return errWorkflowOver
	}
	return nil
}

// settleAgents reads what its agents answered since the last look: rows
// with their place among the answers, to be fed. first is a VM just opened,
// about to run: `busy` counts the times that began and never got to write.
func (e *Engine) settleAgents(run *Run, w *workflowLoop, first bool) (over []*workflowCallRow, err error) {
	const settled = `WHERE parent_id=? AND mode='fg' AND delivered=0 AND state<>'running' ORDER BY settled, id`
	gone := e.db.workflowGone(run.ID)
	if !first && len(gone) == 0 && len(e.db.queryLinks(settled, run.ID)) == 0 {
		return nil, nil
	}
	err = e.fenced(func(t *DB) error {
		if err := t.workflowGoes(run.ID); err != nil {
			return err
		}
		if _, err := t.q.Exec(`UPDATE workflows SET busy=busy+1 WHERE run_id=?`, run.ID); err != nil {
			return err
		}
		stats := t.workflowLive(run.ID, true)
		end := func(r *workflowCallRow, state, answer, why string) error {
			delete(w.live, r.Child)
			w.fed++
			r.State, r.Answer, r.Why, r.Fed, r.Ended = state, answer, clip(why, 2000), w.fed, e.unix()
			if s := stats[r.Child]; s != nil {
				r.Steps, r.Tokens, r.Last = s.Steps, s.Tokens, s.Last
			}
			if state != callDone {
				w.say(e.unix(), agentLostWords(r))
			}
			over = append(over, r)
			return t.putWorkflowCall(run.ID, r)
		}
		for _, l := range t.queryLinks(settled, run.ID) {
			if _, err := t.q.Exec(`UPDATE links SET delivered=1 WHERE id=?`, l.ID); err != nil {
				return err
			}
			r := w.live[l.ChildID]
			if r == nil {
				continue // of a call the script no longer makes
			}
			state, answer, why := t.agentAnswer(l)
			if err := end(r, state, answer, why); err != nil {
				return err
			}
		}
		for _, id := range gone {
			if r := w.live[id]; r != nil {
				if err := end(r, callCanceled, "", "it was deleted"); err != nil {
					return err
				}
			}
		}
		if spent := t.workflowSpent(run.ID); !w.row.Large && w.row.Warn > 0 && spent >= w.row.Warn {
			w.row.Large = true
			w.say(e.unix(), fmt.Sprintf("a large workflow: %s tokens spent, past %s", shortCount(spent), shortCount(w.row.Warn)))
		}
		if err := t.putWorkflowShown(w.row); err != nil {
			return err
		}
		e.emitWorkflow(t, w.root, run.ID)
		return nil
	})
	return over, err
}

// workflowGone are the agents at work that no longer exist (their run was
// deleted): no link of theirs will ever settle.
func (d *DB) workflowGone(run int64) []int64 {
	return scanIDs(d.q.Query(`SELECT child FROM workflow_calls c WHERE workflow=? AND state='running'
		AND NOT EXISTS (SELECT 1 FROM links l WHERE l.child_id=c.child)`, run))
}

// agentAnswer is what a settled link is to the script: an answer as JSON, or
// null ("") and why.
func (d *DB) agentAnswer(l *Link) (state, answer, why string) {
	switch {
	case l.State == linkCanceled:
		return callCanceled, "", l.Result
	case l.State == linkError || l.Outcome == outcomeIncomplete: // failed; out of steps, blocked, or with no answer that fits
		return callFailed, "", l.Result
	}
	if cfg, err := d.runConfig(l.ChildID); err == nil && len(cfg.Answer) > 0 {
		fits, faults := structuredAnswer(cfg.Answer, l.Result)
		if len(faults) > 0 {
			return callFailed, "", faultWords(faults)
		}
		return callDone, fits, ""
	}
	return callDone, jsonText(clip(l.Result, maxWorkflowResult)), ""
}

func agentLostWords(r *workflowCallRow) string {
	how := "failed"
	if r.State == callCanceled {
		how = "was stopped"
	}
	if r.Why == "" {
		return r.Label + " " + how
	}
	return r.Label + " " + how + ": " + flatClip(r.Why, 300)
}

// feedWorkflow gives the script its answers until none is left, noting what
// it asks for in between.
func (e *Engine) feedWorkflow(ctx context.Context, w *workflowLoop) {
	for {
		w.hear(e.unix())
		if ctx.Err() != nil || w.vm.ended || w.vm.failed != nil {
			return
		}
		var r *workflowCallRow
		if len(w.ready) > 0 {
			r, w.ready = w.ready[0], w.ready[1:]
		} else if r = w.nextReused(); r == nil {
			return
		}
		c := w.calls[r.N]
		if c == nil || c.row != r {
			continue // of a call the script no longer makes
		}
		delete(w.calls, r.N)
		if r.Fed == 0 {
			w.fed++
			r.Fed = w.fed
			w.dirty = append(w.dirty, r)
		}
		w.vm.spent += r.Tokens
		give := w.vm.answer(c.workflowCall, r.Answer)
		if r.State == callRefused {
			give = w.vm.refuse(c.workflowCall, r.Why)
		}
		w.run(ctx, give)
	}
}

// run is a stretch of the script. Its failure is vm.failed.
func (w *workflowLoop) run(ctx context.Context, fn func() error) {
	if err := w.vm.stretch(ctx, fn); err == errWorkflowStuck {
		w.vm = &workflowVM{failed: &workflowError{Msg: err.Error()}}
	}
}

// hear takes up what the script asked for in a stretch: each call is one its
// journal knows, one the resumed workflow answered, or a new one, queued.
func (w *workflowLoop) hear(now int64) {
	for _, c := range w.vm.asked {
		w.row.addPhase(c.Phase, "")
		open := &workflowOpenCall{workflowCall: c}
		w.calls[c.N] = open
		if w.old != nil && (w.old[c.N] == nil || w.old[c.N].Hash != c.Hash) {
			w.old = nil // it asks for something else from here on: nothing after it is what it was
		}
		r := w.rows[c.N]
		if delete(w.rows, c.N); r != nil && r.Hash != c.Hash && w.drift == 0 {
			// (a script asks for the same things in every run of it: only an
			// engine that reads one differently comes here)
			w.drift = c.N
			w.say(now, fmt.Sprintf("the script asks for something else than before from agent %d on: those are started anew", c.N))
		}
		if w.drift != 0 && c.N >= w.drift {
			r = nil
		}
		if r != nil {
			open.row = r
			if r.State == callQueued {
				w.queue = append(w.queue, open)
			}
			continue // at work, or among the ready
		}
		r = &workflowCallRow{N: c.N, Hash: c.Hash, Label: c.Label, Phase: c.Phase, Fork: c.Opts.Fork, State: callQueued}
		open.row = r
		if o := w.old[c.N]; w.old != nil && o.Answer != "" { // (one that failed there is tried again)
			r.State, r.Answer, r.Last, r.Started, r.Ended = callReused, o.Answer, o.Last, now, now
			open.oldFed = o.Fed
			w.reuse = append(w.reuse, open)
			continue
		}
		w.queue = append(w.queue, open)
		w.dirty = append(w.dirty, r)
	}
	w.vm.asked = nil
	for _, p := range w.vm.phases {
		w.row.addPhase(p, "")
	}
	w.vm.phases = nil
	// log() lines of an earlier run of the script are there already
	if fresh := min(w.vm.logs-w.row.Logs, len(w.vm.lines)); fresh > 0 {
		for _, l := range w.vm.lines[len(w.vm.lines)-fresh:] {
			w.say(now, l)
		}
	}
	w.row.Logs, w.vm.lines = max(w.row.Logs, w.vm.logs), nil
}

// say adds a line to the log people see.
func (w *workflowLoop) say(now int64, line string) { w.row.say(now, line) }

func (w *workflowRow) say(now int64, line string) {
	w.Log = append(w.Log, workflowLog{At: now, Text: clip(strings.TrimSpace(line), workflowLogLine)})
	if len(w.Log) > workflowLogTail {
		w.Log = slices.Clone(w.Log[len(w.Log)-workflowLogTail:])
	}
}

// nextReused is the reused answer to give next: the one the resumed script
// was given first, so that a script that wasn't changed goes the same way.
func (w *workflowLoop) nextReused() *workflowCallRow {
	if len(w.reuse) == 0 {
		return nil
	}
	at := 0
	for i, c := range w.reuse {
		if c.oldFed < w.reuse[at].oldFed {
			at = i
		}
	}
	r := w.reuse[at].row
	w.reuse = slices.Delete(w.reuse, at, at+1)
	return r
}

// writeWorkflow writes what the script did since the last write.
func (e *Engine) writeWorkflow(run *Run, w *workflowLoop) error {
	return e.fenced(func(t *DB) error {
		if err := t.workflowGoes(run.ID); err != nil {
			return err
		}
		if err := e.writeWorkflowTx(t, run, w); err != nil {
			return err
		}
		e.emitWorkflow(t, w.root, run.ID)
		return nil
	})
}

func (e *Engine) writeWorkflowTx(t *DB, run *Run, w *workflowLoop) error {
	if w.drift != 0 {
		if err := e.dropCallsFrom(t, run, w); err != nil {
			return err
		}
	}
	for _, r := range w.dirty {
		if err := t.putWorkflowCall(run.ID, r); err != nil {
			return err
		}
	}
	w.dirty = nil
	if err := t.putWorkflowShown(w.row); err != nil {
		return err
	}
	_, err := t.q.Exec(`UPDATE workflows SET busy=0 WHERE run_id=? AND busy<>0`, run.ID)
	return err
}

// dropCallsFrom forgets the journal from call w.drift on, and stops what it
// had started.
func (e *Engine) dropCallsFrom(t *DB, run *Run, w *workflowLoop) error {
	for _, id := range scanIDs(t.q.Query(`SELECT child FROM workflow_calls WHERE workflow=? AND n>=? AND state='running'`, run.ID, w.drift)) {
		delete(w.live, id)
		e.ag.cancelRuns(t, id, true, "its workflow asks for something else now")
	}
	for n := range w.rows {
		if n >= w.drift {
			delete(w.rows, n)
		}
	}
	_, err := t.q.Exec(`DELETE FROM workflow_calls WHERE workflow=? AND n>=?`, run.ID, w.drift)
	w.drift = 0
	return err
}

// putWorkflowShown writes the part of a workflow's row that moves.
func (d *DB) putWorkflowShown(w *workflowRow) error {
	_, err := d.q.Exec(`UPDATE workflows SET phases=?, log=?, logs=?, large=? WHERE run_id=?`, mustJSON(orEmpty(w.Phases)), mustJSON(orEmpty(w.Log)), w.Logs, w.Large, w.Run)
	return err
}

// startAgents starts queued calls while there is room and budget. A call
// that can't be started is answered (ready): past the budget, or refused by
// makeChild.
func (e *Engine) startAgents(run *Run, w *workflowLoop) error {
	for len(w.queue) > 0 && len(w.live) < w.cfg.maxWorkflowParallel() {
		if spent := e.db.workflowSpent(run.ID); w.row.Budget > 0 && spent >= w.row.Budget {
			for _, c := range w.queue {
				c.row.State, c.row.Ended = callRefused, e.unix()
				c.row.Why = fmt.Sprintf("the workflow's budget is spent: %d of %d tokens", spent, w.row.Budget)
				w.ready = append(w.ready, c.row)
			}
			line := fmt.Sprintf("the budget of %d tokens is spent: no more agents are started", w.row.Budget)
			if !slices.ContainsFunc(w.row.Log, func(l workflowLog) bool { return l.Text == line }) { // once, however often the script asks
				w.say(e.unix(), line)
			}
			w.queue = nil
			return nil
		}
		c := w.queue[0]
		var refused error
		err := e.fenced(func(t *DB) error {
			if err := t.workflowGoes(run.ID); err != nil {
				return err
			}
			made, err := e.makeChild(t, run, w.root, w.cfg, childSpec{Task: c.Prompt, Label: c.Label, Fork: c.Opts.Fork,
				Answer: c.Opts.Schema, Pick: c.Opts.Model, Effort: c.Opts.Effort, Mode: "fg"})
			if err != nil {
				refused = err
				return err
			}
			c.row.Child, c.row.State, c.row.Started = made.Run, callRunning, e.unix()
			e.emitWorkflow(t, w.root, run.ID)
			return t.putWorkflowCall(run.ID, c.row)
		})
		var dbErr *sqlite.Error
		switch {
		case refused != nil && !errors.As(refused, &dbErr):
			c.row.State, c.row.Why, c.row.Ended = callFailed, clip(refused.Error(), 2000), e.unix()
			w.say(e.unix(), agentLostWords(c.row))
			w.ready = append(w.ready, c.row)
		case err != nil:
			return err
		default:
			w.live[c.row.Child] = c.row
			workflowSeam("made", run.ID)
		}
		w.queue = w.queue[1:]
	}
	return nil
}

// --- the end -----------------------------------------------------------------------

// endWorkflow ends a workflow whose script did: with its result, or its
// failure.
func (e *Engine) endWorkflow(run *Run, w *workflowLoop) error {
	err := e.fenced(func(t *DB) error {
		if err := t.workflowGoes(run.ID); err != nil {
			return err
		}
		w.hear(e.unix())
		if err := e.writeWorkflowTx(t, run, w); err != nil {
			return err
		}
		if w.vm.failed == nil {
			for _, l := range w.vm.uncaught() {
				w.say(e.unix(), "an error nobody caught: "+l)
			}
			return e.closeWorkflowTx(t, run, w.row, statusDone, w.vm.result, nil)
		}
		return e.closeWorkflowTx(t, run, w.row, statusError, "", w.vm.failed)
	})
	if err == nil {
		e.wf.close(run.ID)
	}
	return err
}

// closeWorkflow fails a workflow that has no VM. row nil: it has no row.
func (e *Engine) closeWorkflow(run *Run, row *workflowRow, why *workflowError) error {
	if row == nil {
		row = &workflowRow{Run: run.ID, Name: run.Title}
	}
	return e.fenced(func(t *DB) error {
		if err := t.workflowGoes(run.ID); err != nil {
			return err
		}
		return e.closeWorkflowTx(t, run, row, statusError, "", why)
	})
}

// stoppedWithParent is the reason on what a person's Stop of a conversation
// cancels below it (handleInterrupt).
const stoppedWithParent = "parent interrupted by the owner"

// toldLater makes the result run settled with one its conversation hears
// with its next message, and that starts no turn: a person who pressed Stop
// is not answered by the agent going on about what they stopped.
func (d *DB) toldLater(run *Run) error {
	l := d.latestLink(run.ID)
	if l == nil || l.Mode != "bg" || l.Delivered {
		return nil
	}
	if _, err := d.q.Exec(`UPDATE links SET delivered=1 WHERE id=?`, l.ID); err != nil {
		return err
	}
	return d.addHarnessNote(run.ParentID, inboxBody{Text: "[the person stopped this with your turn]\n" + formatLinkResult(d, l, maxChildResult), Source: "parent", From: run.ID})
}

// stopWorkflow is a stop of the workflow: the conversation's, its own
// (subagent_cancel, the page's), the owner's halt. Its agents stop with it:
// the ones cancelRuns had listed, and any made since.
func (e *Engine) stopWorkflow(run *Run, rows []*InboxRow) {
	why := &workflowError{Msg: orStr(rows[0].Body.Reason, "cancelled")}
	_ = e.fenced(func(t *DB) error {
		for _, r := range rows {
			t.consume(r.ID, 0)
		}
		if run.Status != statusAwait {
			return nil
		}
		row, err := t.workflow(run.ID)
		if err != nil {
			row = &workflowRow{Run: run.ID, Name: run.Title}
		}
		if err := e.closeWorkflowTx(t, run, row, statusCanceled, "", why); err != nil || why.Msg != stoppedWithParent {
			return err
		}
		return t.toldLater(run)
	})
	for _, r := range rows { // whoever waits for the stop hears it (cancelTool)
		e.delivered(r.ID)
	}
	e.wf.close(run.ID)
}

// closeWorkflowTx is a workflow's end, whatever ended it: what still works
// below it is stopped, its row says how it went, and its link carries the
// result to whoever waits for it.
func (e *Engine) closeWorkflowTx(t *DB, run *Run, w *workflowRow, status, result string, why *workflowError) error {
	left := 0
	for id, s := range t.workflowLive(run.ID, true) {
		left++
		if _, err := t.q.Exec(`UPDATE workflow_calls SET state=?, why='its workflow ended', steps=?, tokens=?, last=?, ended=? WHERE workflow=? AND child=?`,
			callCanceled, s.Steps, s.Tokens, s.Last, e.unix(), run.ID, id); err != nil {
			return err
		}
	}
	if _, err := t.q.Exec(`UPDATE workflow_calls SET state=?, ended=? WHERE workflow=? AND ended=0`, callCanceled, e.unix(), run.ID); err != nil {
		return err
	}
	if _, err := t.q.Exec(`UPDATE links SET delivered=1 WHERE parent_id=? AND delivered=0`, run.ID); err != nil {
		return err
	}
	e.ag.cancelBelow(t, run.ID, "its workflow ended")
	if left > 0 && status == statusDone {
		w.say(e.unix(), fmt.Sprintf("%d agents nobody waited for were stopped", left))
	}
	errText, link, outcome := "", linkDone, outcomeDone
	if why != nil {
		errText, link, outcome = why.Error(), linkError, outcomeError
	}
	if status == statusCanceled {
		link, outcome = linkCanceled, outcomeCanceled
	}
	if err := t.putWorkflowShown(w); err != nil {
		return err
	}
	if _, err := t.q.Exec(`UPDATE workflows SET error=?, busy=0, ended=? WHERE run_id=?`, errText, e.unix(), run.ID); err != nil {
		return err
	}
	if err := t.setStatus(run.ID, status, 0, result, ""); err != nil {
		return err
	}
	report := t.workflowReport(run.ID, result, errText, status)
	m := &Message{RunID: run.ID, Role: "assistant", Content: clip(report, maxChildResult)} // what a page that knows no workflow shows
	if _, err := t.addMessage(m); err != nil {
		return err
	}
	e.emitMessage(t, rootOf(run), m)
	e.settleOwnLink(t, run, link, outcome, report)
	e.emitRun(t, run.ID)
	e.emitWorkflow(t, rootOf(run), run.ID)
	return nil
}

// workflowReport is what the conversation is told: the result, after what is
// missing from it; or what went wrong and how to go on from what there is.
func (d *DB) workflowReport(run int64, result, errText, status string) string {
	rows, _ := d.workflowCalls(run, "''")
	answered, lost := 0, []string{}
	var who []string
	for _, r := range rows {
		switch r.State {
		case callDone, callReused:
			answered++
			who = append(who, r.Label)
		case callFailed, callCanceled, callRefused:
			if r.Why != "" {
				lost = append(lost, r.Label+": "+flatClip(r.Why, 120))
			} else {
				lost = append(lost, r.Label)
			}
		}
	}
	if status == statusDone {
		if result == "" {
			result = "(the script returned nothing)"
		}
		if len(lost) == 0 {
			return result
		}
		return fmt.Sprintf("[%d of %d agents gave no answer: %s]\n\n%s", len(lost), len(rows), lostWords(lost), result)
	}
	out := "the script failed: " + errText
	if status == statusCanceled {
		out = "the workflow was stopped: " + errText
	}
	if answered > 0 {
		const shown = 12
		if len(who) > shown {
			who = append(who[:shown], fmt.Sprintf("%d more", len(who)-shown))
		}
		out += fmt.Sprintf("\n%d of its %d agents had answered (%s). workflow with resume: %d runs the script again (or an edited one, given as script) and doesn't ask those again.", answered, len(rows), strings.Join(who, ", "), run)
	}
	return out
}

func lostWords(lost []string) string {
	const shown = 5
	if len(lost) > shown {
		return strings.Join(lost[:shown], "; ") + fmt.Sprintf("; and %d more", len(lost)-shown)
	}
	return strings.Join(lost, "; ")
}

// cancelBelowFinished stops what works below a run whose turn ended with it
// (endTurnTx): everything below a sub-agent; below a conversation that
// called finish, everything but its workflows. A finish there only ends the
// turn, and models end most turns with one, "started it, I'll report" among
// them: the workflow's result starts the next turn, whatever ended this one.
func (ag *Agent) cancelBelowFinished(t *DB, run *Run, reason string) {
	if run.ParentID != 0 {
		ag.cancelBelow(t, run.ID, reason)
		return
	}
	t.disown(run.ID, reason)
	for _, id := range scanIDs(t.q.Query(`SELECT id FROM runs WHERE parent_id=? AND engine<>'workflow' ORDER BY id`, run.ID)) {
		ag.cancelRuns(t, id, true, reason)
	}
}
