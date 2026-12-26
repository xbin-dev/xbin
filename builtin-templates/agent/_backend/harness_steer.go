// harness_steer.go — a message while a coding agent's turn runs (D147
// §3.5): an adapter that steers (initialize's _meta.steering, harness
// .steering) takes it into the running turn (_session/steering with
// idleBehavior promptRequired); one that doesn't gets it as the next prompt
// once the turn ends. Also the ends of a turn AgTT asks for: an interrupt
// (session/cancel — an adapter that doesn't end its turn within
// hCancelGrace is stopped) and the turn codex starts on its own.
//
// codex's detached turn (A2): codex-acp ignores idleBehavior, so a steer
// that lands just after its turn ended starts a turn of its own
// (startedNewTurn) whose end no session/prompt answer reports. The policy:
// the run follows it as working — its events are applied as a turn's — and
// its turn ends once the adapter has gone quiet for hDetachedQuiet (no
// event), the draft flushed as the answer. A message meanwhile waits (a
// steer answers promptRequired while no prompt runs); an interrupt ends it
// in AgTT's view only (the client has no prompt of its own to cancel).
//
// Which of prompt, steer and wait a message gets, what a steer's answer
// means and when a detached turn is over are sdk/acp's rules (queue.go:
// QueueState.Message, SteerOutcome, DetachedTurn) — the ones xbind's tile
// agent sessions follow; this file is what the engine does with them: the
// inbox rows, the steer marked on its way, the user row, the run's status.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// hDetachedQuiet: a detached turn is over after this long without an event
// (a var: tests shorten it).
var hDetachedQuiet = acp.DetachedQuiet

// hNow is the detached turn's clock (a var: tests drive it).
var hNow = time.Now

// hCancelGrace: an adapter that doesn't end its turn this long after
// session/cancel is stopped.
const hCancelGrace = 15 * time.Second

// steers: the adapter takes messages mid-turn.
func (s *hsess) steers() bool { return s.c != nil && s.c.State().Steering }

// hSteerFor bounds a steer's answer (a var: tests shorten it). One that
// doesn't come in time may still reach the turn: it is settled as unsure.
var hSteerFor = 30 * time.Second

// harnessSteer gives the running turn row's message: injected → the user
// row is written now; promptRequired → it waits for the turn's end, which
// pokes the run; startedNewTurn → the user row, and the run follows the
// adapter's own turn. At most once, as a prompt: the row is marked on its
// way first (harness_sessions.steer_row). One that never left, or that the
// adapter refused, waits for the turn's end; one whose answer is lost — a
// handoff, a stdio drop, no answer in hSteerFor — may have joined the turn:
// never sent again, it is written as the run's user message with a note
// (steerUnsure; a successor that finds the mark does the same).
func (e *Engine) harnessSteer(ctx context.Context, run *Run, row *InboxRow) {
	s := e.harnessOf(run.ID)
	if s == nil || s.isHalted() || !s.steers() {
		return // no steering: it is the next prompt
	}
	if err := e.harnessRights(ctx, run, s); err != nil {
		return
	}
	files, err := e.ag.checkAttachments(run.ID, row.Body.Files)
	if err != nil {
		files = nil
	}
	text := promptText(row.Body.Text, files)
	s.flushDraft() // the text before it is a row of its own
	if !e.markSteer(run.ID, row.ID) {
		return
	}
	s.steerGoing(nil)
	sctx, cancel := context.WithTimeout(ctx, hSteerFor)
	out, err := s.c.Steer(sctx, acp.Prompt{Text: text})
	cancel()
	id := s.steerWent()
	next, detached := acp.SteerOutcome(out, err)
	if err != nil {
		var re *acp.Error
		why := s.takeAbandoned(id)
		if len(id) == 0 || refusedBeforeSending(err) || (why == "" && errors.As(err, &re)) {
			// it never left, or the adapter answered it with an error (it
			// didn't take it): it waits for the turn's end
			logf("run #%d: steering %s: %v — the message waits for the turn's end", run.ID, s.prov.Name, err)
			e.unmarkSteer(run.ID, row.ID)
			return
		}
		logf("run #%d: steering %s: %v — it may have reached the turn; not sent again", run.ID, s.prov.Name, err)
		switch {
		case why != "": // the pipe gave up on it (a stdio drop)
		case s.isHalted() || ctx.Err() != nil:
			why = "the backend was replaced while it was on its way"
		case errors.Is(err, context.DeadlineExceeded):
			why = fmt.Sprintf("no answer within %s", hSteerFor)
		default:
			why = err.Error()
		}
		e.steerUnsure(run, row.ID, why)
		return
	}
	if next != acp.MessageDelivered { // promptRequired: no turn runs any more — it is the next prompt, at the pass the turn's end pokes
		e.unmarkSteer(run.ID, row.ID)
		return
	}
	begun := false
	_ = e.fenced(func(t *DB) error {
		if err := clearSteerTx(t, run.ID, row.ID); err != nil {
			return err
		}
		m, err := e.userRowTx(t, run, row)
		if err != nil {
			return err
		}
		if !detached {
			return nil
		}
		// followed from inside this step: the prompt's end, which the
		// consumer applies in a step of its own (onTurnEnd, harness_map.go),
		// comes before it — the run rests, and is set running below — or
		// after it, and finds the adapter's own turn followed (it goes on)
		if !begun {
			s.beginDetached()
			begun = true
		}
		cur, err := t.getRun(run.ID)
		if err != nil || cur.Status == statusRunning || cur.Status == statusWaiting {
			return err
		}
		// the adapter's own turn begins at this message: its answer is what follows
		if _, err := t.q.Exec(`UPDATE harness_sessions SET turn_seq=? WHERE run_id=?`, m.Seq, run.ID); err != nil {
			return err
		}
		if _, err := t.q.Exec(`UPDATE runs SET status=?, pending='', turn_started=?, settled_at=0, outcome='', updated=? WHERE id=?`,
			statusRunning, e.unix(), e.unix(), run.ID); err != nil {
			return err
		}
		turnBegan(t, run.ID)
		e.emitRun(t, run.ID)
		return nil
	})
	e.delivered(row.ID)
	if detached {
		if h := testSteerFollows.Load(); h != nil {
			(*h)()
		}
		if !begun { // the step didn't run (this process no longer owns the run)
			s.beginDetached()
		}
		s.detachedAtWork()
	}
}

// testSteerFollows, in tests: called once a steer that started the
// adapter's own turn is stored, before the run follows that turn at work.
var testSteerFollows atomic.Pointer[func()]

// testTurnEnd, in tests: called as the consumer starts to apply a turn's
// end (onTurnEnd, harness_map.go).
var testTurnEnd atomic.Pointer[func()]

// refusedBeforeSending: the pipe refused the frame before a byte of it
// left — this process no longer owns the session (hpTarget.Guard), or the
// adapter's stdin is closed.
func refusedBeforeSending(err error) bool {
	return errors.Is(err, errHandoff) || errors.Is(err, errFenced) || errors.Is(err, errHarnessGone) || errors.Is(err, errStdinClosed)
}

// markSteer marks row's steer on its way (false: not stored — this process
// no longer owns the run).
func (e *Engine) markSteer(run, row int64) bool {
	return e.fenced(func(t *DB) error {
		_, err := t.q.Exec(`UPDATE harness_sessions SET steer_row=? WHERE run_id=?`, row, run)
		return err
	}) == nil
}

// unmarkSteer: row's steer didn't reach the turn — it stays queued.
func (e *Engine) unmarkSteer(run, row int64) {
	_ = e.fenced(func(t *DB) error { return clearSteerTx(t, run, row) })
}

func clearSteerTx(t *DB, run, row int64) error {
	_, err := t.q.Exec(`UPDATE harness_sessions SET steer_row=0 WHERE run_id=? AND steer_row=?`, run, row)
	return err
}

// steerUnsure settles the steer of inbox row id marked on its way whose
// outcome isn't known (why): never sent again — the row, when still
// queued, is written as the run's user message, with a note that the agent
// may not have it.
func (e *Engine) steerUnsure(run *Run, id int64, why string) {
	_ = e.fenced(func(t *DB) error {
		var cur int64
		_ = t.q.QueryRow(`SELECT steer_row FROM harness_sessions WHERE run_id=?`, run.ID).Scan(&cur)
		if cur != id {
			return nil // settled already
		}
		if err := clearSteerTx(t, run.ID, id); err != nil {
			return err
		}
		rows := t.inboxRows(`WHERE id=? AND run_id=? AND delivered_at=0`, id, run.ID)
		if len(rows) == 0 {
			return nil // taken back meanwhile
		}
		if _, err := e.userRowTx(t, run, rows[0]); err != nil {
			return err
		}
		e.emitStep(t, rootOf(run), t.journal(run.ID, "note", map[string]string{"text": fmt.Sprintf(
			"%s may not have received this message (%s) — send it again if it doesn't act on it",
			t.harnessRunName(run.ID, harnessProviderOf(t, run.ID)), why)}))
		return nil
	})
	e.delivered(id)
}

// steerGoing records the request id of the steer frame about to go on the
// adapter's stdin (nil: none yet — harnessSteer's start); steerWent reads it.
func (s *hsess) steerGoing(id json.RawMessage) {
	s.mu.Lock()
	s.steerOut = id
	s.mu.Unlock()
}

func (s *hsess) steerWent() json.RawMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.steerOut
}

// userRowTx writes row as the run's user message — its files linked, the
// task ledger's entry, the events — and consumes the row.
func (e *Engine) userRowTx(t *DB, run *Run, row *InboxRow) (*Message, error) {
	files, _ := e.ag.checkAttachmentsTx(t, run.ID, row.Body.Files)
	m := &Message{RunID: run.ID, Role: "user", Content: promptText(row.Body.Text, files)}
	if b := row.Body; b.Sender != "" || (b.Source != "" && b.Source != "human") {
		meta := msgMeta{Sender: b.Sender, OriginID: b.OriginID, Label: b.Label}
		if b.Source != "human" {
			meta.Origin = b.Source
		}
		m.Meta, _ = json.Marshal(meta)
	}
	if _, err := t.addMessage(m); err != nil {
		return nil, err
	}
	if !t.consume(row.ID, m.ID) {
		return nil, fmt.Errorf("inbox row %d consumed twice", row.ID)
	}
	src, who := askSource(row.Body)
	if err := t.recordAsk(m, src, who); err != nil {
		return nil, err
	}
	if err := e.ag.linkMessageFilesTx(t, run.ID, m.ID, files); err != nil {
		return nil, err
	}
	e.emitMessage(t, rootOf(run), m)
	e.emitInbox(t, rootOf(run), run.ID)
	return m, nil
}

// --- the detached turn ------------------------------------------------------------------

// detachedStored: the stored run is in a detached turn — running with no
// prompt of AgTT's in flight once a turn has begun (turn_seq: a new run is
// running before its first prompt goes, and that isn't one). Only this
// process's memory follows one (s.detached): a successor that attaches
// the adapter follows it again (attachHarness).
func detachedStored(run *Run, hs *harnessSession) bool {
	return hs != nil && run.Status == statusRunning && hs.PromptState == "" && hs.TurnSeq > 0
}

// followDetached: the adapter runs a turn of its own (startedNewTurn).
func (s *hsess) followDetached() {
	s.beginDetached()
	s.detachedAtWork()
}

// beginDetached starts following the adapter's own turn (its quiet time
// from now); a turn's end applied after it finds the turn followed.
func (s *hsess) beginDetached() {
	s.mu.Lock()
	s.det.Begin(hNow())
	s.quietLocked()
	s.mu.Unlock()
}

// detachedAtWork: the followed turn is at work.
func (s *hsess) detachedAtWork() {
	s.toWork(false) // at work: it keeps a person's partition up (harness_partition.go)
	s.activity("thinking", "")
}

func (s *hsess) isDetached() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.det.Running()
}

// quietLocked (re)arms the look at the detached turn's deadline (s.mu
// held): gone quiet by then, the pass ends it (serialized with prompts).
func (s *hsess) quietLocked() {
	if s.quiet != nil {
		s.quiet.Stop()
		s.quiet = nil
	}
	if s.halted || !s.det.Running() {
		return
	}
	s.det.Quiet = hDetachedQuiet
	s.quiet = time.AfterFunc(time.Until(s.det.Deadline()), func() {
		if s.detachedQuiet() {
			s.e.Poke(s.run)
		}
	})
}

// detachedQuiet: the detached turn went quiet — the pass ends it. One
// that waits on a person (the run parked on the adapter's request) is not
// quiet, however long the answer takes: each look meanwhile counts as an
// event, and the answer starts the quiet time again (answering). The look
// is made at the time it reads the run (acp.DetachedTurn.Waiting): one that
// found the park before an answer and notes it after the answer moves
// nothing — it would otherwise start the quiet time again past the answer,
// on a turn no longer waiting on anyone.
func (s *hsess) detachedQuiet() bool {
	now := hNow()
	run, err := s.e.db.getRun(s.run)
	parked := err == nil && run.Status == statusWaiting
	skip := false
	if h := testDetachedLook.Load(); h != nil {
		var noted func()
		if skip, noted = (*h)(parked); noted != nil {
			defer noted()
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.halted || !s.det.Running() {
		return false
	}
	if parked {
		if !skip {
			s.det.Waiting(now)
		}
		s.quietLocked()
		return false
	}
	return s.det.Over(now)
}

// testQuietAdapter, in tests: touchDetached notes nothing — an adapter
// that sends nothing more (what the turn before it still sends included).
var testQuietAdapter atomic.Bool

// testDetachedLook, in tests: called by each look at the detached turn
// between its read of the run (parked: it found it waiting on a person)
// and what it notes. skip: a look that found the run parked notes nothing
// (it still finds the turn not quiet) — as if it hadn't been made then;
// noted (nil: none) runs once the look has noted.
var testDetachedLook atomic.Pointer[func(parked bool) (skip bool, noted func())]

// touchDetached: an event of the detached turn — it goes on.
func (s *hsess) touchDetached() {
	if testQuietAdapter.Load() {
		return
	}
	s.mu.Lock()
	if s.det.Event(hNow()) {
		s.quietLocked()
	}
	s.mu.Unlock()
}

// answering: a person answers one of the adapter's requests (answer — every
// answer, an approval or a question, goes through it), noted before the
// answer is made: the quiet time of a detached turn starts again from it.
// The park ends with the answer, and the adapter's next event reaches the
// turn later: a look in between would find a turn that waits on no one
// and has been quiet since the look before.
func (s *hsess) answering() {
	s.mu.Lock()
	if s.det.Event(hNow()) {
		s.quietLocked()
	}
	s.mu.Unlock()
}

// endDetached ends the detached turn (why: end_turn when it went quiet,
// cancelled for an interrupt): the draft flushed as the answer, the run's
// turn over unless a prompt of its own runs (its answer ends it).
func (s *hsess) endDetached(why string) {
	s.mu.Lock()
	if s.halted || !s.det.End() {
		s.mu.Unlock()
		return
	}
	if s.quiet != nil {
		s.quiet.Stop()
		s.quiet = nil
	}
	s.mu.Unlock()
	s.turnOver()
	rests := false
	mark := s.workMark() // the end's poke may send a queued prompt before the rest (harness_partition.go)
	_ = s.commit(nil, func(t *DB, hs *harnessSession) error {
		if err := s.flushAllTx(t); err != nil {
			return err
		}
		run, err := t.getRun(s.run)
		if err != nil || hs.PromptState != "" || run.Status != statusRunning {
			return err
		}
		rests = true
		return s.e.endHarnessTurnTx(t, s.run, why, "")
	})
	s.activity("idle", "")
	s.publishSummary()
	if rests {
		s.armIdleFrom(time.Time{}, mark)
	}
}

// --- interrupt --------------------------------------------------------------------------

// harnessInterrupt is session/cancel for the turn in flight: the parked
// request settles "(interrupted)" at once, the adapter ends the turn
// (turn.end cancelled → idle, interrupted); one that doesn't within
// hCancelGrace is stopped (its turn ends with a note).
func (e *Engine) harnessInterrupt(ctx context.Context, run *Run, rows []*InboxRow) {
	e.consumeRows(rows)
	hs, _ := e.db.harnessSession(run.ID)
	s := e.harnessOf(run.ID)
	if detachedLeft(run, hs, s) { // a predecessor's detached turn: taken over (and followed) first
		if s, _ = e.ensureHarnessAt(ctx, run, true); s == nil {
			return
		}
	}
	detached := s != nil && s.isDetached()
	parked := run.Status == statusWaiting && parsePending(run.Pending).Kind != "login"
	if hs == nil || (hs.PromptState == "" && !parked && !detached) {
		return
	}
	if s == nil {
		var err error
		if s, err = e.ensureHarness(ctx, run); err != nil {
			return
		}
	}
	_ = s.commit(nil, func(t *DB, cur *harnessSession) error {
		r, err := t.getRun(run.ID)
		if err != nil {
			return err
		}
		p := parsePending(r.Pending)
		if r.Status != statusWaiting || p.Harness == nil || p.Kind == "login" {
			return nil
		}
		s.settleParkTx(t, r, "(interrupted)")
		cur.Queue = ""
		if cur.PromptState == "" && !detached {
			return e.endHarnessTurnTx(t, r.ID, "cancelled", "")
		}
		if err := t.setStatus(r.ID, statusRunning, 0, r.Result, ""); err != nil {
			return err
		}
		e.emitRun(t, r.ID)
		return nil
	})
	if detached {
		s.endDetached("cancelled")
		return
	}
	if err := s.c.Cancel(); err != nil {
		logf("run #%d: session/cancel: %v", run.ID, err)
	}
	s.cancelGrace(hs.PromptRPC)
}

// cancelGrace stops the adapter when the turn rpc names is still in flight
// hCancelGrace after session/cancel.
func (s *hsess) cancelGrace(rpc string) {
	if rpc == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.halted {
		return
	}
	if s.graceT != nil {
		s.graceT.Stop()
	}
	s.graceT = time.AfterFunc(hCancelGrace, func() {
		hs, _ := s.e.db.harnessSession(s.run)
		if s.isHalted() || hs == nil || hs.Gen != s.gen || hs.PromptState == "" || idKey(hs.PromptRPC) != idKey(rpc) {
			return
		}
		s.endWith(fmt.Sprintf("%s didn't stop its turn when asked — it was stopped; send a message to go on", s.prov.Name), false)
		s.pipe.Kill()
	})
}
