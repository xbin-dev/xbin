// actor.go — one look at a run (a pass) and the turn it may lead to.
//
// A pass reads the run and its undelivered inbox and decides, by status, what
// the run needs: nothing (it parks — a timer is armed if it waits for a
// time), a state change (an approval, a resolved wait), or a turn. Inputs are
// handled in priority order: cancel > interrupt > approve/deny > awaited
// subagents and deadlines > messages (the steer) > compaction > wake.
//
// A TURN is the model working: step after step (model call → tools) until it
// answers without calling a tool, parks (ask_user, yield, approval, waiting on
// subagents) or ends (finish, error, the step cap). Messages that arrive
// meanwhile are delivered at the next step boundary — after the tool results
// of the step in flight, before the next model call — which is the only place
// the transcript can take a user message without breaking the provider's
// "tool results immediately follow their calls" rule.
package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// pendingState is runs.pending: what a parked run is parked on.
type pendingState struct {
	Kind      string     `json:"kind"`                // approval | await | deps | sleep
	ToolCalls []toolCall `json:"toolCalls,omitempty"` // approval: the parked calls
	// Grant, on an approval, is the capability the calls need from the
	// conversation's owner (grants.go): only they may allow it. GrantAsk is
	// what they are asked: stored when the capability words each ask
	// (grantDef.AskFor), else the registry's words, filled in when read.
	Grant    string      `json:"grant,omitempty"`
	GrantAsk string      `json:"grantAsk,omitempty"`
	Waits    []waitEntry `json:"waits,omitempty"` // await: subagent_wait calls
	// Park, on an approval, names this park: a verdict carries the park it
	// answers (inboxBody.Park) and is applied to that park only — never to a
	// later one. A park stored by an older process has none; it reads as
	// its calls' ids (unique in a run), so it can still be answered.
	Park string `json:"park,omitempty"`
	// Job and Since, on a sleep (yield, sandbox_wait.go): the job it waits
	// for (0: any job the run started), and when it went to sleep (unix ms).
	// Since, on a park for a person (an approval, a coding agent's question
	// or sign-in): when it began waiting (needs_text.go; none on an older one).
	Job   int   `json:"job,omitempty"`
	Since int64 `json:"since,omitempty"`
	// Harness, on a harness run's park (approval, question, login): the
	// card data (harness_view.go, D147 §4.3.4).
	Harness *hPark       `json:"harness,omitempty"`
	Project *ProjectPark `json:"project,omitempty"` // kind "project": the workspace gate's park (project_gate.go)
	// Quiet, on kind "deps": the run starts without the results of the runs
	// it waited for — it was only queued behind them (a research subagent
	// waiting its turn, coord_research.go).
	Quiet bool `json:"quiet,omitempty"`
}

// waitEntry is one subagent_wait call the run is parked on — or a tool
// that waits for several subagents as one call (research_tiles): Head then
// opens its result and Budget is the bytes its answers share (0: the
// default split, inlineBudget).
type waitEntry struct {
	TC       string  `json:"tc"`
	Links    []int64 `json:"links"`
	Need     string  `json:"need"` // all | any
	Deadline int64   `json:"deadline"`
	Head     string  `json:"head,omitempty"`
	Budget   int     `json:"budget,omitempty"`
}

func parsePending(s string) pendingState {
	var p pendingState
	if s != "" {
		_ = json.Unmarshal([]byte(s), &p)
	}
	if p.Grant != "" && p.GrantAsk == "" {
		p.GrantAsk = grantOf(p.Grant).Ask
	}
	if p.Kind == "approval" && p.Park == "" && len(p.ToolCalls) > 0 {
		ids := make([]string, len(p.ToolCalls))
		for i, tc := range p.ToolCalls {
			ids[i] = tc.ID
		}
		p.Park = "calls:" + strings.Join(ids, ",")
	}
	return p
}

// newPark is a fresh park id (pendingState.Park).
func newPark() string {
	var b [9]byte
	_, _ = rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}

// turnState is what a turn carries between steps.
type turnState struct {
	run  *Run
	cfg  Config
	root int64
	mcp  []toolSpec
	own  map[string]bool // tools whose OWN schema has a summary field
	// waits registered by subagent_wait calls in the current step.
	waits []waitEntry
	// spawnedThisStep counts subagent_spawn calls in the current step (the cap).
	spawnedThisStep int
	lastLatency     time.Duration
	back            map[string]string // wire tool name → internal (this step)
	// sbx collects what the step's sandbox tools changed in the bindings
	// (sandbox_create.go); execTools applies it to cfg after each batch.
	sbx *sbxTurn
	// overflowRetried: the turn compacted once on a context overflow (tile_llm.go).
	overflowRetried bool
	msgKey          string   // the answer in flight's key: its draft's, then its row's meta (draft.go)
	leak            turnLeak // a tool call the model wrote as text (leaked_call.go)
	more            string   // the refusal its turn stopped on, as it came (llm_refused.go)
}

// --- the pass ------------------------------------------------------------------

func (e *Engine) pass(a *actor) {
	if e.scope != nil && !e.scope(a.id) {
		return // a host's engine: not a conversation its own hosted table lets it drive (hosted_engine.go)
	}
	run, err := e.db.getRun(a.id)
	if err != nil {
		e.disarmTimer(a.id)
		e.wf.forget(a.id)
		return // deleted
	}
	if run.Status == statusQueued || run.Status == statusBlocked ||
		(run.CancelReq != 0 && run.SettledAt == 0 && !resting(run.Status)) {
		if e.fenced(func(t *DB) error { return t.normalizeLegacy(run) }) != nil {
			return
		}
		if run, err = e.db.getRun(a.id); err != nil {
			return
		}
	}
	rows := e.db.undelivered(run.ID)
	passInboxRead(run, rows)
	if run.ParentID == 0 && run.Origin == originProject { // a task's workspace first, then its start, briefed (project_gate.go)
		if !e.projectGate(run, rows) {
			return
		}
		rows = e.startFirst(run, rows)
	}
	if run.Engine == engineHarness { // a coding agent answers it (harness_pass.go)
		e.harnessPass(run, rows)
		return
	}
	if run.Engine == engineWorkflow && !workflowsOff.Load() { // its script does (workflow_pass.go)
		e.workflowPass(run, rows)
		return
	}
	in := sortInbox(rows)

	if len(in.cancel) > 0 {
		e.stopRun(run, in, statusCanceled)
		return
	}
	if len(in.interrupt) > 0 {
		e.stopRun(run, in, statusIdle)
		if run, err = e.db.getRun(a.id); err != nil {
			return
		}
		in = sortInbox(e.db.undelivered(run.ID))
	}
	if len(in.undo) > 0 { // a compaction taken back: no turn runs now, and none has begun (undo_compact.go)
		if run.Status == statusRunning {
			defer e.undoAfter(a.id)
		} else {
			e.undoNow(run, in.undo)
			if run, err = e.db.getRun(a.id); err != nil {
				return
			}
		}
	}
	// The owner's brake: nothing starts or continues while it is on. A human
	// message clears it before it is queued (resumeIfHalted), so a prompt is
	// never swallowed.
	if e.halted() {
		e.onBrake(run) // a person's partition reads it from conf (brake.go)
		return
	}

	switch run.Status {
	case statusWaiting:
		p := parsePending(run.Pending)
		if p.Kind == "approval" {
			if len(in.approve) > 0 {
				if row := e.verdictFor(run, p, in.approve); row != nil {
					a.idleBefore = snapRun(run)
					e.turn(a, run, &verdict{row: row, all: in.approve})
					return
				}
				e.consumeStale(run, in.approve) // none answers this park
			}
			if len(in.user) > 0 {
				// Replying instead of approving DENIES the parked calls — the
				// transcript must answer them before the reply is delivered.
				before := snapRun(run)
				if e.denyParked(run, p, "(not executed: you replied instead of approving — ask again if you still need it)") {
					a.idleBefore = before
					e.turn(a, run, nil)
				}
				return
			}
			e.idleNow(run, in.idle) // opened by its person while it waits (idle_compact.go)
			return
		}
		e.consumeStale(run, in.approve)
		if len(in.user) > 0 || len(in.wake) > 0 {
			before := snapRun(run)
			if e.setRunning(run, in.wake) {
				a.idleBefore = before
				e.turn(a, run, nil)
			}
			return
		}
		e.idleNow(run, in.idle)
		return

	case statusAwait:
		if e.resolveAwait(run, len(in.user) > 0) {
			e.turn(a, run, nil)
		}
		return

	case statusSleep:
		if run.WakeAt <= e.unix() || len(in.user) > 0 || len(in.wake) > 0 || len(in.watch) > 0 ||
			(run.ParentID == 0 && e.db.hasNotices(run.ID)) || e.jobWake(run) || coordWakes(e.db, run) {
			if e.setRunning(run, in.wake) {
				e.turn(a, run, nil)
			}
			return
		}
		e.armTimer(run.ID, run.WakeAt)
		e.watchJobs(run)
		return

	case statusRunning:
		e.consumeStale(run, in.approve)
		e.turn(a, run, nil)
		return
	}

	// Resting: idle, done, canceled, error.
	e.consumeStale(run, in.approve)
	wantTurn := len(in.user) > 0 || len(in.wake) > 0 || len(in.watch) > 0 ||
		(run.Status != statusError && run.ParentID == 0 && !e.tileCapped(run) && (e.db.hasNotices(run.ID) || coordWakes(e.db, run)))
	if wantTurn {
		before := snapRun(run) // its last turn's start: startTurn writes this one's
		if e.startTurn(run, in.wake) {
			a.idleBefore = before
			e.turn(a, run, nil)
		}
		return
	}
	if len(in.compact) > 0 {
		e.compactNow(run, in.compact) // a person's: it takes the idle rows with it
	} else {
		e.idleNow(run, in.idle)
	}
}

// stepBoundary is a test's seam: a turn of run is at a step boundary,
// about to move what waits into its transcript (deliverBoundary) and call
// the model.
var stepBoundary = func(run *Run) {}

// verdict is the approve row a pass applies to the park in force, and every
// approve row it read: all of them are consumed with it, so no verdict is
// left over to be spent on a later park.
type verdict struct {
	row *InboxRow
	all []*InboxRow
}

// verdictFor is the approve row that answers the park in force: the latest
// one naming this park (pendingState.Park) — for a grant, an allow counts
// only from the conversation's owner (grantOwner, checked again here: who
// may allow is the park's question, not the request's). A row without a
// park (queued by an older process) answers none: the safe side — the card
// is still up, and a click sends a fresh one. nil: no row answers it.
func (e *Engine) verdictFor(run *Run, p pendingState, rows []*InboxRow) *InboxRow {
	if p.Kind != "approval" || p.Park == "" {
		return nil
	}
	root := run
	if p.Grant != "" && run.ParentID != 0 {
		var err error
		if root, err = e.db.getRun(rootOf(run)); err != nil {
			return nil
		}
	}
	for i := len(rows) - 1; i >= 0; i-- {
		r := rows[i]
		if r.Kind != inboxApprove || r.Body.Park != p.Park {
			continue
		}
		if p.Grant != "" && r.Body.Approve && !grantOwner(who{kind: whoUser, user: r.Body.Sender}, root) {
			continue
		}
		return r
	}
	return nil
}

// consumeStale drops approve rows that no longer apply (the approval was
// already decided some other way, or they answer another park).
func (e *Engine) consumeStale(run *Run, rows []*InboxRow) {
	if len(rows) == 0 {
		return
	}
	_ = e.fenced(func(t *DB) error {
		for _, r := range rows {
			t.consume(r.ID, 0)
		}
		return nil
	})
}

// setRunning moves a parked run back to running (a wake, an answer).
func (e *Engine) setRunning(run *Run, wakes []*InboxRow) bool {
	err := e.fenced(func(t *DB) error {
		for _, r := range wakes {
			t.consume(r.ID, 0)
		}
		if err := t.setStatus(run.ID, statusRunning, 0, run.Result, ""); err != nil {
			return err
		}
		e.emitRun(t, run.ID)
		return nil
	})
	if err == nil {
		e.disarmTimer(run.ID)
		e.stopJobWatch(run.ID, nil)
		run.Status = statusRunning
	}
	return err == nil
}

// startTurn opens a new turn on a resting run.
func (e *Engine) startTurn(run *Run, wakes []*InboxRow) bool {
	err := e.fenced(func(t *DB) error {
		for _, r := range wakes {
			t.consume(r.ID, 0)
		}
		if _, err := t.q.Exec(`UPDATE runs SET status=?, wake_at=0, pending='', turn_steps=0, turn_started=?,
			settled_at=0, outcome='', cancel_req=0, updated=? WHERE id=?`, statusRunning, e.unix(), e.unix(), run.ID); err != nil {
			return err
		}
		turnBegan(t, run.ID)
		e.emitRun(t, run.ID)
		coordTurnMoved(t, run) // a coordinator's turn began: its project's page hears (project_goal.go)
		return nil
	})
	if err == nil {
		run.Status = statusRunning
		run.TurnSteps = 0
	}
	return err == nil
}

// stopRun applies an interrupt (→ idle) or a cancel (→ canceled): whatever
// the run was doing is abandoned, and every unsettled tool result says so.
func (e *Engine) stopRun(run *Run, in inboxSet, to string) {
	reason := "interrupted by the owner"
	rows := in.interrupt
	if to == statusCanceled {
		reason = "cancelled"
		rows = append(in.cancel, in.interrupt...)
		if len(in.cancel) > 0 && in.cancel[0].Body.Reason != "" {
			reason = in.cancel[0].Body.Reason
		}
	}
	wasActive := active(run.Status)
	_ = e.fenced(func(t *DB) error {
		for _, r := range rows {
			t.consume(r.ID, 0)
		}
		if !wasActive {
			return nil // nothing in flight; a resting run stays as it is
		}
		// Every unsettled result in the transcript — running tools, parked
		// approvals, waits — is answered now, so the transcript stays valid:
		// a sub-agent's that had answered while others were waited for with
		// its answer, the rest with why there is none.
		fg := t.queryLinks(`WHERE parent_id=? AND mode='fg' AND delivered=0 AND state<>'running' ORDER BY id`, run.ID)
		for _, l := range fg {
			e.deliverFg(t, run, rootOf(run), l, formatLinkResult(t, l, inlineBudget(len(fg))))
		}
		e.settlePlaceholders(t, run, "("+reason+")")
		_, _ = t.q.Exec(`UPDATE links SET delivered=1 WHERE parent_id=? AND mode='fg' AND delivered=0`, run.ID)
		if err := t.setStatus(run.ID, to, 0, reason, ""); err != nil {
			return err
		}
		e.emitStep(t, run.RootID, t.journal(run.ID, "note", map[string]string{"text": reason}))
		e.sayAnswered(t, run, nil)
		if run.ParentID != 0 {
			outcome := outcomeCanceled
			if to == statusIdle {
				outcome = outcomeInterrupted
			}
			e.settleOwnLink(t, run, linkCanceled, outcome, reason)
		}
		runStopEnd(t, run, to, reason) // turnEndHooks (project_events.go)
		e.finishWatchRound(t, run)
		e.emitRun(t, run.ID)
		return nil
	})
	for _, r := range rows { // whoever waits for the stop hears it (subagent_cancel: cancelWait)
		e.delivered(r.ID)
	}
	e.disarmTimer(run.ID)
}

// settlePlaceholders answers every unsettled tool result of a run.
func (e *Engine) settlePlaceholders(t *DB, run *Run, text string) {
	rows, err := t.q.Query(`SELECT id, content FROM messages WHERE run_id=? AND role='tool'`, run.ID)
	if err != nil {
		return
	}
	type pr struct {
		id int64
		c  string
	}
	var ps []pr
	for rows.Next() {
		var p pr
		if rows.Scan(&p.id, &p.c) == nil && isPlaceholder(p.c) {
			ps = append(ps, p)
		}
	}
	rows.Close()
	for _, p := range ps {
		_ = t.rewriteMessage(run.ID, p.id, text)
		e.emitMessageID(t, rootOf(run), run.ID, p.id)
	}
}

// denyParked answers a parked approval's calls with a refusal and resumes.
func (e *Engine) denyParked(run *Run, p pendingState, text string) bool {
	err := e.fenced(func(t *DB) error {
		for _, tc := range p.ToolCalls {
			if ok, _ := t.casToolResult(run.ID, tc.ID, text); ok {
				if id, _, err := t.toolResultRow(run.ID, tc.ID); err == nil {
					e.emitMessageID(t, rootOf(run), run.ID, id)
				}
			}
		}
		e.emitStep(t, rootOf(run), t.journal(run.ID, "note", map[string]string{"text": "pending tool call(s) denied"}))
		if err := t.setStatus(run.ID, statusRunning, 0, "", ""); err != nil {
			return err
		}
		e.emitRun(t, run.ID)
		return nil
	})
	if err == nil {
		run.Status, run.Pending = statusRunning, ""
	}
	return err == nil
}

// --- the turn ------------------------------------------------------------------

// turn runs steps until the run parks, ends or is stopped. v, when set, is a
// verdict on the parked approval: its row and every other approve row the
// pass read are consumed (with pending cleared and the calls marked running,
// in one transaction — so an approved call runs at most once even across a
// crash) before anything else happens — provided it still answers the park
// in force (read again here); else they are dropped and the run stays parked.
func (e *Engine) turn(a *actor, run *Run, v *verdict) {
	idleBefore := a.idleBefore // this turn's alone (idle_compact.go), whatever way it ends
	a.idleBefore = nil
	ctx, cancel := context.WithCancelCause(e.base)
	ctx = e.ag.personalCtx(ctx, run) // a person's own providers in their own conversations (iface_personal.go)
	e.setStepCancel(run.ID, cancel)
	defer func() {
		e.setStepCancel(run.ID, nil)
		cancel(nil)
	}()
	var approval *InboxRow
	if v != nil {
		fresh, err := e.db.getRun(run.ID)
		if err != nil {
			return
		}
		run = fresh
		if approval = e.verdictFor(run, parsePending(run.Pending), []*InboxRow{v.row}); approval == nil {
			e.consumeStale(run, v.all)
			return
		}
	}
	cfg, err := e.db.runConfig(run.ID)
	if err != nil || run.Engine == engineHarness { // a coding agent's run never reaches a model here
		return
	}
	ts := &turnState{run: run, cfg: cfg, root: rootOf(run)}
	e.repairTranscript(run.ID)

	var approved []toolCall
	grantCtx := ctx // the approved calls' context: carries a grant allowed once
	if approval != nil {
		p := parsePending(run.Pending)
		others := func(t *DB) {
			for _, r := range v.all {
				if r.ID != approval.ID {
					t.consume(r.ID, 0)
				}
			}
		}
		if !approval.Body.Approve {
			_ = e.fenced(func(t *DB) error { t.consume(approval.ID, 0); others(t); return nil })
			denied := "(denied by user)"
			if d := grantOf(p.Grant).Denied; p.Grant != "" && d != "" {
				denied = d
			}
			if !e.denyParked(run, p, denied) {
				return
			}
		} else {
			err := e.fenced(func(t *DB) error {
				if !t.consume(approval.ID, 0) {
					return fmt.Errorf("approval already consumed")
				}
				others(t)
				for _, tc := range p.ToolCalls {
					if why := rejectedCall(approval.Body, tc.ID); why != "" { // rejected alone (tile_perm.go)
						e.settleCall(t, ts, tc, why)
						continue
					}
					_, _ = t.setToolPlaceholder(run.ID, tc.ID, toolRunning)
				}
				note := "tool call(s) approved"
				if p.Grant != "" && approval.Body.Grant == "hour" {
					// kept for this conversation until it expires (grants.go)
					if err := t.setGrant(ts.root, p.Grant, approval.Body.Sender, nowMs()+grantFor.Milliseconds()); err != nil {
						return err
					}
					note = "allowed for an hour in this conversation"
					if ts.root != run.ID {
						e.emitRun(t, ts.root)
					}
				} else if p.Grant != "" {
					note = "allowed once"
				}
				e.emitStep(t, ts.root, t.journal(run.ID, "note", map[string]string{"text": note}))
				if err := t.setStatus(run.ID, statusRunning, 0, "", ""); err != nil {
					return err
				}
				e.emitRun(t, run.ID)
				return nil
			})
			if err != nil {
				return
			}
			approved = keptCalls(p.ToolCalls, approval.Body)
			if p.Grant != "" {
				grantCtx = withGrantAsked(withGrantOnce(ctx, p.Grant), p.Grant, p.GrantAsk)
			}
		}
	}

	ts.mcp = e.ag.mcpTools(withMCPConversation(ctx, ts.root), cfg) // with its session's servers (tile mode: mcp_session.go)
	if ctx.Err() != nil {
		return
	}
	if len(approved) > 0 {
		if e.execTools(grantCtx, ts, approved, true) {
			return
		}
	}
	first := true
	for {
		if run, err = e.db.getRun(run.ID); err != nil {
			return
		}
		ts.run = run
		if run.Status != statusRunning || ctx.Err() != nil {
			return
		}
		if e.controlQueued(run.ID) {
			return // the next pass applies it
		}
		if e.brakeInTurn(run) {
			return // a person's partition learns of a halt from conf, step by step (brake.go)
		}
		if e.scope != nil && !e.scope(run.ID) {
			return // a host's engine: paused or dropped mid-turn — no further step (hosted.go)
		}
		if run.TurnSteps >= cfg.maxTurnSteps() {
			e.endTurn(ts, endCap, fmt.Sprintf("stopped after %d steps in one turn (maxTurnSteps) — send a message to continue", run.TurnSteps))
			return
		}
		if first {
			// a conversation idle past its mark is compacted before what woke
			// it is delivered (idle_compact.go); the idle rows go either way
			first = false
			if idleBefore != nil {
				e.idleCompact(ctx, ts, idleBefore)
				if ctx.Err() != nil {
					return
				}
			}
			e.consumeIdle(run.ID)
		}
		stepBoundary(run)
		if !e.deliverBoundary(ts) {
			return
		}
		if e.forceCompactQueued(run.ID) {
			e.maybeCompact(ctx, ts, true)
		} else {
			e.maybeCompact(ctx, ts, false)
		}
		if ctx.Err() != nil {
			return
		}
		reply, specsOK := e.modelStep(ctx, ts)
		if !specsOK {
			return
		}
		if fam := ts.leak.of(reply); fam != "" { // a call written as text: the step again, the model told once (leaked_call.go)
			if e.leakRetry(ctx, ts, reply, fam) {
				continue
			}
			return
		}
		calls := e.uniqueCallIDs(run, reply.Msg.ToolCalls)
		if !e.recordAssistant(ts, reply, calls) {
			return
		}
		if len(calls) == 0 {
			if e.endAnswer(ts, asString(reply.Msg.Content)) { // endTurnIfQuiet, or sent back: an answer that must fit a schema (answer_turn.go)
				return
			}
			continue // a message arrived while it was answering: answer that too
		}
		if e.scope != nil && !e.scope(run.ID) {
			return // a host's engine: no tool runs with the host's resources for a wider audience (hosted.go)
		}
		if e.execTools(ctx, ts, calls, false) {
			return
		}
	}
}

// uniqueCallIDs gives every call an id no other call in the run has. Some
// providers omit ids, and some (small local models) reuse "call_0" every
// step — either would make a result answer the wrong call, and a bash call
// find an earlier call's job (sandbox_jobs keys jobs by call). Ids are
// replayed from storage, so renaming here is safe. A generated id is checked
// like a given one: the step counter restarts every turn, so the same
// candidate comes round again.
func (e *Engine) uniqueCallIDs(run *Run, in []toolCall) []toolCall {
	calls := make([]toolCall, len(in))
	copy(calls, in)
	seen := map[string]bool{}
	taken := func(id string) bool { return id == "" || seen[id] || e.db.callIDUsed(run.ID, id) }
	for i := range calls {
		id := calls[i].ID
		if taken(id) {
			base := fmt.Sprintf("call_%d_%d_%d_%s", run.ID, run.TurnSteps, i, e.gen)
			id = base
			for n := 2; taken(id); n++ {
				id = fmt.Sprintf("%s_%d", base, n)
			}
		}
		seen[id] = true
		calls[i].ID = id
		if calls[i].Type == "" {
			calls[i].Type = "function"
		}
	}
	return calls
}

// callIDUsed: a call of the run already has this id — it has a result (or
// its placeholder), or it started a sandbox job.
func (d *DB) callIDUsed(runID int64, id string) bool {
	var n int
	_ = d.q.QueryRow(`SELECT EXISTS(SELECT 1 FROM messages WHERE run_id=?1 AND role='tool' AND tool_call_id=?2)
		OR EXISTS(SELECT 1 FROM sandbox_jobs WHERE run_id=?1 AND tool_call_id=?2)`, runID, id).Scan(&n)
	return n > 0
}

// controlQueued reports an interrupt or cancel waiting to be applied.
func (e *Engine) controlQueued(runID int64) bool {
	var n int
	_ = e.db.q.QueryRow(`SELECT count(*) FROM inbox WHERE run_id=? AND delivered_at=0 AND kind IN ('interrupt','cancel')`, runID).Scan(&n)
	return n > 0
}

// forceCompactQueued: a person asked for a compaction (an idle one's row is
// not that: idle_compact.go; nor an undo's: undo_compact.go).
func (e *Engine) forceCompactQueued(runID int64) bool {
	var n int
	_ = e.db.q.QueryRow(`SELECT count(*) FROM inbox WHERE run_id=? AND delivered_at=0 AND kind='compact' AND NOT `+idleRowSQL+` AND NOT `+undoRowSQL, runID).Scan(&n)
	return n > 0
}

// modelStep assembles the context and makes one model call under the gate.
// false means the turn ended (the call failed or the step was cancelled).
func (e *Engine) modelStep(ctx context.Context, ts *turnState) (LLMReply, bool) {
	run, cfg := ts.run, ts.cfg
	actx, shown := withShownNotes(ctx) // the pictures this request carries, and whose they are (files_shown.go)
	msgs, err := e.ag.assembleContext(actx, run, cfg)
	if err == nil {
		if verr := validateWire(msgs); verr != nil {
			logf("run #%d: transcript invalid before a model call (%v) — repairing", run.ID, verr)
			e.repairTranscript(run.ID)
			actx, shown = withShownNotes(ctx)
			if msgs, err = e.ag.assembleContext(actx, run, cfg); err == nil {
				if verr = validateWire(msgs); verr != nil {
					err = fmt.Errorf("the transcript cannot be sent to the model: %w", verr)
				}
			}
		}
	}
	if err != nil {
		e.failTurn(ctx, ts, "assemble context: "+err.Error())
		return LLMReply{}, false
	}
	e.markShown(ts, shown)
	msgs = ts.leak.told(msgs) // the retry of a step whose reply wrote its call as text (leaked_call.go)
	specs, own := injectSummaries(runToolSpecs(cfg, run, ts.mcp))
	ts.own = own
	toolSrc := toolSources(specs) // each tool's origin, by its name before the wire's (the trace's, D354)
	msgs, specs, ts.back = wireNames(msgs, specs)
	ts.leak.offer(specs, ts.back)
	model := visionModelFor(ctx, cfg, msgs)
	var reply LLMReply
	var t0 time.Time
	// The call — made again by the turn itself when the provider failed with something that may be gone a
	// moment later (llm_failed.go): a bounded number of times, said in the transcript each time. The gate is
	// not held while it waits.
	var failedAt time.Time // the call's first failure
	attempts := 0          // the times it went out, each call's own retries counted
	req := LLMRequest{
		Run: run.ID, Purpose: "turn",
		Model: model, Msgs: msgs, Tools: specs, Stream: cfg.feature("streaming"),
		Wire: cfg.Wire, ToolSrc: toolSrc,
		Trace: e.traceFor(run.ID, "turn"), // one chain: a turn's retry names its first call (trace_capture.go)
	}
	e.withEffort(ctx, &req, cfg) // the level, and whether the model reasons (llm_effort.go, D249)
	for try := 0; ; try++ {
		release, err := e.acquireLLM(ctx, e.modelGateTop(run)) // a built-in task takes a subagent's place (project_gate.go)
		if err != nil {
			e.failTurn(ctx, ts, err.Error())
			return LLMReply{}, false
		}
		e.draftStart(ts, model)
		t0 = time.Now()
		reply, err = e.chat(ctx, req, func(ev LLMEvent) { e.draftEvent(ts, ev) })
		release()
		e.draftEnd(ts)
		if err == nil {
			break
		}
		if failedAt.IsZero() {
			failedAt = time.Now()
		}
		attempts += callAttempts(err)
		wait, again := turnRetry(err, try, time.Since(failedAt))
		if !again || ctx.Err() != nil {
			if e.tileOverflowRetry(ctx, ts, err) { // a tile agent: compact once and call again (tile_llm.go)
				return e.modelStep(ctx, ts)
			}
			words := llmStopWords(err, try+1, attempts)
			if cfg.Analysis != nil { // an analysis is no chat to write again in (ws_analyses.go, D365)
				words = analysisStopWords(err, words)
			}
			ts.more = refusalDetails(err, words)
			e.failTurn(ctx, ts, words)
			return LLMReply{}, false
		}
		note := heldNote(err, wait, try)
		_ = e.fenced(func(t *DB) error {
			e.emitStep(t, ts.root, t.journal(run.ID, "note", map[string]string{"text": note}))
			return nil
		})
		if !waitCtx(ctx, wait) {
			e.failTurn(ctx, ts, err.Error()) // cancelled on purpose: failTurn writes nothing
			return LLMReply{}, false
		}
	}
	if reply.Model == "" {
		reply.Model = model
	}
	e.effortNotes(ts, req, reply)
	for i, c := range reply.Msg.ToolCalls {
		if n, ok := ts.back[c.Function.Name]; ok {
			reply.Msg.ToolCalls[i].Function.Name = n
		}
	}
	ts.lastLatency = time.Since(t0)
	return reply, true
}

// recordAssistant writes the model's message and a placeholder result for
// every call it made, in ONE transaction: the transcript is valid at every
// instant, including the one right after this commit.
func (e *Engine) recordAssistant(ts *turnState, reply LLMReply, calls []toolCall) bool {
	run := ts.run
	tcJSON := ""
	if len(calls) > 0 {
		b, _ := json.Marshal(calls)
		tcJSON = string(b)
	}
	meta := msgMeta{Reasoning: reply.Reasoning, ReasoningRaw: reply.ReasoningRaw, ReasoningMs: reply.ReasoningMs,
		Wire: reply.Wire, Model: reply.Model, Finish: reply.Finish, Key: ts.msgKey}
	if reply.Reasoning != "" && reply.ReplayField != "" { // where it goes back, and to whom (D249)
		meta.ReplayField, meta.Via = reply.ReplayField, reply.Via
		if e := reply.ThinkEdge; e != (thinkEdge{}) {
			meta.ThinkEdge = &e
		}
	} else if len(reply.ReasoningRaw) > 0 {
		meta.Via = reply.Via
	}
	if reply.Usage.PromptTokens > 0 || reply.Usage.CompletionTokens > 0 {
		u := reply.Usage
		meta.Usage = &u
	}
	metaJSON, _ := json.Marshal(meta)
	err := e.fenced(func(t *DB) error {
		m := &Message{RunID: run.ID, Role: "assistant", Content: asString(reply.Msg.Content), ToolCalls: tcJSON, Meta: metaJSON}
		if _, err := t.addMessage(m); err != nil {
			return err
		}
		e.emitMessage(t, ts.root, m)
		for _, tc := range calls {
			pm := &Message{RunID: run.ID, Role: "tool", Name: tc.Function.Name, ToolCallID: tc.ID, Content: toolRunning}
			if _, err := t.addMessage(pm); err != nil {
				return err
			}
			e.emitMessage(t, ts.root, pm)
		}
		t.setPromptTokens(run.ID, reply.Usage.PromptTokens)
		t.addRunCost(run.ID, reply.Usage.PromptTokens, reply.Usage.CompletionTokens)
		t.addRunCached(run.ID, reply.CachedTokens)
		if run.CompactNote { // the call that carried the compaction note is answered
			e.countedAfter(t, run, m, reply.Usage.PromptTokens) // …and says what the compaction came to (compact_measure.go)
			_, _ = t.q.Exec(`UPDATE runs SET compact_note=0 WHERE id=?`, run.ID)
		}
		if _, err := t.q.Exec(`UPDATE runs SET turn_steps=turn_steps+1 WHERE id=?`, run.ID); err != nil {
			return err
		}
		call := map[string]any{
			"model": reply.Model, "wire": reply.Wire, "latencyMs": ts.lastLatency.Milliseconds(),
			"promptTokens": reply.Usage.PromptTokens, "completionTokens": reply.Usage.CompletionTokens,
			"reasoningTokens": reply.Usage.ReasoningTokens, "toolCalls": len(calls), "finishReason": reply.Finish,
		}
		if reply.Effort != "" {
			call["effort"] = reply.Effort // what the LLM connector sent the model (X-XBin-LLM-Effort, D249)
		}
		if reply.HeldMs > 0 || reply.HeldTries > 1 { // the connector held it for a rate limit or a slot (X-XBin-LLM-Held, D333)
			call["heldMs"], call["heldTries"] = reply.HeldMs, reply.HeldTries
		}
		traceJournal(call, reply, m.ID) // cached tokens, the call's trace and the message it became (trace_capture.go)
		t.journal(run.ID, "llm_call", call)
		e.emitRun(t, run.ID)
		if run.ParentID != 0 && len(calls) > 0 {
			e.rowSoon(t, ts.root) // what the conversation is at is this now
		}
		return nil
	})
	return err == nil
}

// failTurn ends a turn on an error — unless the step was cancelled on
// purpose (a handoff writes nothing; an interrupt or cancel is applied by
// the pass that consumes its row).
func (e *Engine) failTurn(ctx context.Context, ts *turnState, msg string) {
	if ctx.Err() != nil {
		return
	}
	e.endTurn(ts, endError, msg)
}

// Why a turn ended.
const (
	endAnswered = "answered"
	endFinished = "finished"
	endError    = "error"
	endCap      = "cap"
	endAsked    = "asked"
)

// endTurnIfQuiet ends a turn on a plain answer — unless a message or a
// subagent result arrived while the model was answering, in which case the
// turn goes on (false). Checked inside the ending transaction, so a message
// can never slip between "nothing queued" and "idle".
func (e *Engine) endTurnIfQuiet(ts *turnState, answer string) bool {
	quiet := false
	_ = e.fenced(func(t *DB) error {
		var n int
		_ = t.q.QueryRow(`SELECT count(*) FROM inbox WHERE run_id=? AND delivered_at=0 AND kind IN ('user','watch')`, ts.run.ID).Scan(&n)
		if n > 0 || t.hasNotices(ts.run.ID) {
			return nil
		}
		quiet = true
		return e.endTurnTx(t, ts, endAnswered, answer)
	})
	return quiet
}

// endTurn ends a turn unconditionally (finish, error, the cap).
func (e *Engine) endTurn(ts *turnState, why, result string) {
	_ = e.fenced(func(t *DB) error { return e.endTurnTx(t, ts, why, result) })
}

func (e *Engine) endTurnTx(t *DB, ts *turnState, why, result string) error {
	run := ts.run
	status, outcome, linkState := statusIdle, outcomeAnswered, linkDone
	switch why {
	case endFinished:
		status, outcome = statusDone, outcomeDone
	case endError:
		status, outcome, linkState = statusError, outcomeError, linkError
	case endCap:
		outcome = outcomeIncomplete
	}
	keep := run.Result
	if why != endAnswered {
		keep = result
	}
	if err := t.setStatus(run.ID, status, 0, keep, ""); err != nil {
		return err
	}
	switch why {
	case endError:
		d := map[string]string{"error": result}
		if ts.more != "" {
			d["more"] = ts.more
		}
		e.emitStep(t, ts.root, t.journal(run.ID, "error", d))
	case endCap:
		e.emitStep(t, ts.root, t.journal(run.ID, "note", map[string]string{"text": result}))
	case endFinished:
		e.emitStep(t, ts.root, t.journal(run.ID, "finish", map[string]string{"result": result}))
	}
	if why == endError || why == endCap {
		e.sayAnswered(t, run, nil) // what its sub-agents had answered, which nobody has told the person (answered.go)
	}
	// Interrupts that arrived for a turn that has now ended are moot.
	_, _ = t.q.Exec(`UPDATE inbox SET delivered_at=? WHERE run_id=? AND kind='interrupt' AND delivered_at=0`, now(), run.ID)
	if !e.finishWatchRound(t, run) && run.ParentID == 0 {
		t.bumpActivity(run.ID) // a discarded watcher round is not news
	}
	if run.ParentID != 0 {
		res := result
		if why == endAnswered && strings.TrimSpace(res) == "" {
			res = t.lastAssistant(run.ID)
		}
		e.settleOwnLink(t, run, linkState, outcome, res)
	}
	runTurnEnd(t, run, turnWhy(why), outcome, result) // turnEndHooks (project_events.go)
	if wsDoneAt(run, why) {
		t.AfterCommit(func() { e.ag.wsDoneMoment(run.ID) }) // "finished" for the person's phone, once a request (ws_done.go)
	}
	e.judgeTurn(t, run, turnWhy(why)) // a project's turn that stopped part-way (judge.go, D198)
	// Nothing below a run outlives the turn that was going to consume it —
	// except below a top-level run that errored: its subagents' results are
	// delivered when the owner resumes it.
	// A top-level finish leaves its workflows: their result starts its next turn.
	// In a tile's session it leaves the sub-agents too: the prompt is held for
	// them, and their answers start the next turn (tile_turn.go).
	if run.ParentID != 0 || why == endFinished && !tileMode() {
		e.ag.cancelBelowFinished(t, run, "its parent's turn ended")
	}
	e.emitRun(t, run.ID)
	e.emitUndoIf(t, run.ID, false) // what the turn added may have made the whole conversation too large
	if run.ParentID == 0 && run.OriginID != 0 && (run.Origin == "schedule" || run.Origin == "watcher") {
		status := map[string]string{endAnswered: "ok", endFinished: "done", endError: "error: " + clip(result, 200), endCap: "incomplete"}[why]
		_, _ = t.q.Exec(`UPDATE schedules SET last_status=CASE WHEN last_status=? THEN ?||' ('||last_status||')' ELSE ? END WHERE id=?`, scheduleGoneNote, status, status, run.OriginID) // its fallback's note stays (schedule.go)
	}
	if run.ParentID == 0 && (run.Origin == "channel" || run.Origin == "trigger") {
		e.channelTurnEnd(t, run, why, result) // the reply or announcement, in this transaction (outbox.go)
	}
	if run.ParentID == 0 && run.TitleSrc == "clip" && (why == endAnswered || why == endFinished) {
		t.AfterCommit(func() { e.maybeTitle(run.ID) })
	}
	switch why {
	case endFinished:
		t.AfterCommit(func() { publishEvent(run.ID, "done") })
	case endError:
		t.AfterCommit(func() { publishEvent(run.ID, "error") })
		if run.ParentID == 0 && automationOrigin(run.Origin) {
			t.AfterCommit(func() { e.ag.needsMoment(run.ID) })
		}
	}
	return nil
}

// --- the step boundary ---------------------------------------------------------

// deliverBoundary moves what is waiting into the transcript, in one
// transaction: queued messages (in order, with their attachments), watcher
// rounds, a person's word to a coding agent below (hnote: a notice, never a
// request — D147 §4.3.13; kept in harness_notes, harness_spawn.go),
// and one notice for every background subagent that finished. False means
// the engine lost ownership.
func (e *Engine) deliverBoundary(ts *turnState) bool {
	run := ts.run
	var delivered []int64
	err := e.fenced(func(t *DB) error {
		asked, noted := false, false
		rows := t.undeliveredWithNotes(run.ID)
		for _, r := range rows {
			switch r.Kind {
			case inboxUser, inboxWatch:
			case inboxHNote:
				m := &Message{RunID: run.ID, Role: "user", Content: r.Body.Text}
				if _, err := t.addMessage(m); err != nil {
					return err
				}
				if !t.consumeHarnessNote(r.ID, m.ID) {
					return fmt.Errorf("harness note %d consumed twice", r.ID)
				}
				noted = true
				e.emitMessage(t, ts.root, m)
				continue
			default:
				continue
			}
			text := r.Body.Text
			if r.Kind == inboxWatch {
				r.Body.Mark = t.maxMessageSeq(run.ID)
				r.Body.Open = true
				t.setInboxBody(r.ID, r.Body)
			}
			files, _ := e.ag.checkAttachmentsTx(t, run.ID, r.Body.Files)
			if text == "" && len(files) > 0 {
				text = "(see attached)"
			}
			if r.Body.Source == "parent" {
				text = fmt.Sprintf("[message from your parent run #%d]\n%s", r.Body.From, text)
			}
			m := &Message{RunID: run.ID, Role: "user", Content: text + attachmentNote(files)}
			if b := r.Body; b.Sender != "" || b.Stopped != "" || (b.Source != "" && b.Source != "human" && b.Source != "parent") {
				meta := msgMeta{Sender: b.Sender, OriginID: b.OriginID, Label: b.Label, Context: b.Context, Instead: b.Instead, Stopped: b.Stopped}
				if b.Source != "human" {
					meta.Origin = b.Source
				}
				m.Meta, _ = json.Marshal(meta)
			}
			if _, err := t.addMessage(m); err != nil {
				return err
			}
			// every request joins the task ledger as it is delivered (D133);
			// a watcher's "check now" is not one (its job is its system prompt)
			if r.Kind == inboxUser {
				src, who := askSource(r.Body)
				if err := t.recordAsk(m, src, who); err != nil {
					return err
				}
				asked = true
			}
			if err := e.ag.linkMessageFilesTx(t, run.ID, m.ID, files); err != nil {
				return err
			}
			if !t.consume(r.ID, m.ID) {
				return fmt.Errorf("inbox row %d consumed twice", r.ID)
			}
			delivered = append(delivered, r.ID)
			e.emitMessage(t, ts.root, m)
		}
		noted = e.deliverCoordUpdates(t, ts) || noted // a coordinator's updates, by its profile (coord_wake.go)
		if n := e.deliverNotices(t, ts); n > 0 || len(delivered) > 0 || noted {
			e.emitInbox(t, ts.root, run.ID)
		}
		if asked {
			e.emitRun(t, run.ID) // its pinned task changed
		}
		return nil
	})
	for _, id := range delivered {
		e.delivered(id)
	}
	return err == nil
}

// --- compaction outside a turn -------------------------------------------------

// compactNow runs a requested compaction on a resting run.
func (e *Engine) compactNow(run *Run, _ []*InboxRow) {
	cfg, err := e.db.runConfig(run.ID)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(e.base, 2*time.Minute)
	defer cancel()
	e.maybeCompact(ctx, &turnState{run: run, cfg: cfg, root: rootOf(run)}, true)
}

// --- watcher rounds ------------------------------------------------------------

// finishWatchRound closes an open watcher round when a turn ends: a round that
// reported no change (no state_changed) is rolled back, so history keeps only
// the rounds that mattered — unless a human spoke during it. True when the
// round was discarded.
func (e *Engine) finishWatchRound(t *DB, run *Run) bool {
	rows := t.inboxRows(`WHERE run_id=? AND kind='watch' AND delivered_at<>0 ORDER BY id DESC LIMIT 1`, run.ID)
	if len(rows) == 0 || !rows[0].Body.Open {
		return false
	}
	w := rows[0]
	w.Body.Open = false
	t.setInboxBody(w.ID, w.Body)
	if w.Body.Changed {
		return false
	}
	var human int
	_ = t.q.QueryRow(`SELECT count(*) FROM inbox WHERE run_id=? AND kind='user' AND delivered_at<>0 AND id>?`, run.ID, w.ID).Scan(&human)
	if human > 0 {
		return false
	}
	t.deleteMessagesAfter(run.ID, w.Body.Mark)
	e.emitStep(t, rootOf(run), t.journal(run.ID, "note", map[string]string{"text": "watcher: no change — round discarded"}))
	return true
}

// markWatchChanged is state_changed: keep the open round.
func (d *DB) markWatchChanged(runID int64) {
	rows := d.inboxRows(`WHERE run_id=? AND kind='watch' AND delivered_at<>0 ORDER BY id DESC LIMIT 1`, runID)
	if len(rows) == 1 && rows[0].Body.Open {
		rows[0].Body.Changed = true
		d.setInboxBody(rows[0].ID, rows[0].Body)
	}
}

// --- halt ------------------------------------------------------------------------

// halted reports the owner's global brake: while it is on, only a human
// message moves anything (and clears it).
func (e *Engine) halted() bool { return e.db.getSetting("halt") == "1" }

// resumeIfHalted clears the brake when a human explicitly asks for work: a
// halt that silently swallows prompts is indistinguishable from a broken
// agent. false: it is on and couldn't be taken off (a person's partition:
// the shared instance didn't take it — clearHalt, partition_routes.go).
func (ag *Agent) resumeIfHalted(runID int64) bool {
	if ag.db.getSetting("halt") != "1" {
		return true
	}
	if !ag.clearHalt() {
		return false
	}
	if runID != 0 {
		ag.db.journal(runID, "note", map[string]string{"text": "halt cleared: you sent a message, which resumes the agent"})
	}
	if ag.eng != nil {
		go ag.eng.recover()
	}
	return true
}
