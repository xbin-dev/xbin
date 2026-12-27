// idle_compact.go — a conversation left idle is compacted before it goes on
// (D317; API.md "The task and compaction").
//
// A provider keeps a prompt cache for minutes, an hour at most: the first
// call after a long pause sends the whole context again at full price and
// is slow to answer. So a top-level conversation idle for idleCompactAfter
// has its older turns folded into the summary before it goes on — once per
// idle spell, and only when that is worth a model call. The threshold is the
// config's idleCompactAfter (a normal instance: off unless set); a
// workspace agent's is six hours, or its person's own (ws_idle.go).
//
// Idle: no message added to the transcript — a person's, an update from
// xbin or a tile agent, the model's own (every model call of a turn writes
// one) — and no turn started, for that long. The mark is read, never
// stored: the newest message's time and runs.turn_started. What was judged
// of it is the journal's: a compaction step carries the newest seq it saw,
// a skipped idle compaction is a step of kind idle with why — a debug line
// the chat never draws (model/fold.js shows the kinds it knows).
//
// When. The backend may not be running at the mark (a workspace agent's
// stops after three idle minutes, and xbind can't wake it at a time), so it
// is done when the conversation is next used after it:
//
//   - before the next turn that starts from rest or from a wait for a person
//     (a message, an answer, an update from xbin or a tile agent), in that
//     turn, before what woke it is delivered;
//   - when its person opens it (the workspace agent's page says which session
//     it shows: PUT /ws/prefs {lastSession}), so that it is done or under way
//     by the time they have typed: a row in the run's inbox (kind compact,
//     reason idle) that its actor takes in order — never beside a turn;
//   - and while this process happens to be up at the mark, at the mark: a
//     timer per resting conversation, armed when its actor goes quiet. Unlike
//     a wake's it holds nothing up: the process stops when it would have, and
//     the next use does the work instead.
//
// Never because the backend started: an old conversation is compacted when
// it is used, not swept.
//
// Worth a call. Skipped — said once in the journal, never in the chat —
// when nothing was added since the last compaction, when what would be
// folded is under idleFoldFloor tokens, when a workspace agent's switch is
// off or a quota stops its calls (ws_idle.go), or when the call fails (no
// model, a refusal): the turn then goes on uncompacted, as it would have.
// The first two hold until something is added; the others are judged again
// at the next use. A compaction its person undid (undo_compact.go) is a
// judgement too: the conversation stays as it is until something is added.
package main

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"
)

const (
	// idleReason is an idle compaction's: its inbox row's reason, its
	// step's detail.reason.
	idleReason = "idle"
	// idleStepKind is the journal's line for an idle compaction skipped.
	idleStepKind = "idle"
	// idleKeepTokens: an idle compaction keeps the newest messages that fit
	// in this many tokens verbatim (at least keepTailMsgs) — the few turns
	// its person comes back to — and folds the rest.
	idleKeepTokens = 8000
	// idleFoldFloor: what must be folded for it to be worth a call — 8 ×
	// summaryAllowance. The call reads about what it folds (tool outputs
	// cut to 1500 characters) and writes a summary of up to
	// summaryAllowance, which costs several times its size in input-token
	// prices; each later call saves what was folded less the summary. Under
	// this the first call after the pause saves less than the compaction
	// costs, and a few thousand tokens are read in a fraction of a second.
	idleFoldFloor = 8 * summaryAllowance
	// wsIdleDefault is a workspace agent's threshold unless its person
	// set another.
	wsIdleDefault = 6 * time.Hour
)

// Why an idle compaction was skipped (its step's detail.reason).
const (
	idleSkipUnchanged = "unchanged" // nothing added since the last compaction
	idleSkipSmall     = "small"     // what it would fold is under idleFoldFloor
	idleSkipOff       = "off"       // the agent's switch is off: no model call at all (ws_off.go)
	idleSkipQuota     = "quota"     // a quota stops its model calls (ws_context.go)
	idleSkipFailed    = "failed"    // the call failed: no model, a refusal
)

// idleLasting: a skip that holds until something is added; the others are
// judged again at the next use.
var idleLasting = map[string]bool{idleSkipUnchanged: true, idleSkipSmall: true}

// idleRowSQL matches an idle compaction's inbox row (alias-free: inbox) —
// not an undo's, which has its reason (undo_compact.go).
const idleRowSQL = `(COALESCE(CASE WHEN json_valid(body) THEN json_extract(body, '$.reason') END, '') = 'idle' AND NOT ` + undoRowSQL + `)`

// parseIdleAfter reads an idleCompactAfter: a duration ("6h", "90m",
// "1h30m", "2d"), or "off" / "0" for never. set is false for "" — the
// mode's default. A value under a minute or over a year is an error.
func parseIdleAfter(s string) (d time.Duration, set bool, err error) {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "":
		return 0, false, nil
	case "off", "0", "never":
		return 0, true, nil
	}
	if n, ok := strings.CutSuffix(s, "d"); ok {
		days, perr := strconv.ParseFloat(n, 64)
		if perr != nil {
			return 0, false, errIdleAfter
		}
		d = time.Duration(days * float64(24*time.Hour))
	} else if d, err = time.ParseDuration(s); err != nil {
		return 0, false, errIdleAfter
	}
	if d < time.Minute || d > 366*24*time.Hour {
		return 0, false, errIdleAfter
	}
	return d, true, nil
}

var errIdleAfter = errors.New(`a duration from a minute to a year, like "6h", "90m" or "2d" — or "off"`)

// idleAfter is how long a conversation must be idle before it is compacted
// (0: never): the config's idleCompactAfter — a workspace agent's own rule
// over it (ws_idle.go) —, unset off. A host's engine drives conversations
// of a team: never there.
func (e *Engine) idleAfter() time.Duration {
	d, _, _ := e.idleSetting()
	return d
}

// idleSetting is idleAfter, the value it was read from as written ("" none)
// and where that is: "config", or "default" (off) — in workspace mode the
// person's own rule's answer (ws_idle.go: "xbin", "agent", "config",
// "default").
func (e *Engine) idleSetting() (time.Duration, string, string) { return e.idleSettingBy(wsIdleOfXbin) }

// idleSettingSeen is idleSetting for a reader that has just read xbind's
// state itself (GET /ws/state): the person's preference as that read left
// it, and no read of its own (ws_idle.go wsIdleSeen).
func (e *Engine) idleSettingSeen() (time.Duration, string, string) {
	return e.idleSettingBy(wsIdleSeen)
}

func (e *Engine) idleSettingBy(xbind func() (string, bool)) (time.Duration, string, string) {
	if e.scope != nil || e.db == nil {
		return 0, "", wsIdleFromDefault
	}
	raw := parseConfig(e.db.getSetting("config")).IdleCompactAfter
	d, set, err := parseIdleAfter(raw)
	if err != nil {
		d, set = 0, false // stored before it was checked: the mode's default
	}
	if wsMode() {
		return wsIdleResolve(e.db, raw, d, set, xbind)
	}
	if !set {
		return 0, "", wsIdleFromDefault
	}
	return d, raw, wsIdleFromConfig
}

// idleKind: run is a conversation the rule is about — top-level, the
// built-in engine's (a coding agent compacts its own), not a draft.
func idleKind(run *Run) bool {
	return run.ParentID == 0 && run.Engine != engineHarness && run.Origin != heldOrigin && run.Origin != analysisOrigin
}

// idleWaits: run rests, or waits for a person — never mid-turn.
func idleWaits(run *Run) bool { return resting(run.Status) || run.Status == statusWaiting }

// idleMark is what the rule reads of a run.
type idleMark struct {
	last     int64  // unix seconds: the newest message, or the latest turn's start
	seq      int    // the newest message's seq (-1: none)
	compSeq  int    // the newest seq the latest compaction saw (-1: none, or one from before D317)
	compIdle bool   // …and it was an idle one
	skipSeq  int    // the newest seq the latest skipped idle compaction saw (-1: none)
	skipWhy  string // …and why
	undoSeq  int    // the newest seq when its person last undid a compaction (-1: never)
}

func (d *DB) idleMarkOf(run *Run) idleMark {
	m := idleMark{last: run.TurnStarted, seq: -1, compSeq: -1, skipSeq: -1, undoSeq: -1}
	var created int64
	if d.q.QueryRow(`SELECT created, seq FROM messages WHERE run_id=? ORDER BY seq DESC, id DESC LIMIT 1`, run.ID).Scan(&created, &m.seq) == nil && created > m.last {
		m.last = created
	}
	var why string
	_ = d.q.QueryRow(`SELECT COALESCE(json_extract(detail, '$.seq'), -1), COALESCE(json_extract(detail, '$.reason'), '') FROM steps
		WHERE run_id=? AND kind='compaction' AND json_valid(detail) ORDER BY seq DESC LIMIT 1`, run.ID).Scan(&m.compSeq, &why)
	m.compIdle = why == idleReason
	_ = d.q.QueryRow(`SELECT COALESCE(json_extract(detail, '$.seq'), -1), COALESCE(json_extract(detail, '$.reason'), '') FROM steps
		WHERE run_id=? AND kind=? AND json_valid(detail) ORDER BY seq DESC LIMIT 1`, run.ID, idleStepKind).Scan(&m.skipSeq, &m.skipWhy)
	_ = d.q.QueryRow(`SELECT COALESCE(json_extract(detail, '$.seq'), -1) FROM steps
		WHERE run_id=? AND kind=? AND json_valid(detail) ORDER BY seq DESC LIMIT 1`, run.ID, undoStepKind).Scan(&m.undoSeq)
	return m
}

// judged: this idle spell is decided — compacted for it, skipped for a
// reason that holds until something is added, or a compaction undone since
// the last thing was.
func (m idleMark) judged() bool {
	return m.compIdle && m.compSeq >= m.seq || idleLasting[m.skipWhy] && m.skipSeq >= m.seq || m.undoSeq >= m.seq
}

// idleDue reads run's mark against the threshold: due when it has been idle
// that long and nothing judged this spell yet.
func (e *Engine) idleDue(run *Run) (m idleMark, idle time.Duration, due bool) {
	after := e.idleAfter()
	if after <= 0 || !idleKind(run) {
		return m, 0, false
	}
	m = e.db.idleMarkOf(run)
	if m.seq < 0 {
		return m, 0, false // nothing to compact
	}
	idle = time.Duration(e.unix()-m.last) * time.Second
	return m, idle, idle >= after && !m.judged()
}

// snapRun is a copy of run as a pass found it (the idle mark of a turn
// about to start is read from it: its last turn's start, not this one's).
func snapRun(run *Run) *Run {
	c := *run
	return &c
}

// idleCompact judges the idle spell of ts's run, as before shows it, and
// compacts it when it is due and worth a call: at the start of a turn from
// rest or a wait for a person (ctx the turn's: an interrupt stops the call),
// or from the pass that takes an idle row (idleNow). It writes nothing when
// it isn't due.
func (e *Engine) idleCompact(ctx context.Context, ts *turnState, before *Run) {
	run := ts.run
	m, idle, due := e.idleDue(before)
	if !due {
		return
	}
	ms := idle.Milliseconds()
	var r compactDone
	switch {
	case m.compSeq >= m.seq:
		r.skip = idleSkipUnchanged
	case wsMode():
		r.skip = wsIdleBlocked(e.db, run) // the agent's switch, a quota (ws_idle.go)
	}
	if r.skip == "" {
		r = e.compactRun(ctx, ts, compactHow{idleMs: ms})
	}
	if r.skip == "" || ctx.Err() != nil {
		return // compacted — or stopped (an interrupt, the handoff): the next use judges it again
	}
	if r.skip == m.skipWhy && m.skipSeq >= m.seq {
		return // said already for this spell
	}
	detail := map[string]any{"reason": r.skip, "seq": m.seq, "idleMs": ms, "foldTokens": r.folded}
	if r.err != nil {
		detail["error"] = clip(r.err.Error(), 300)
	}
	_ = e.fenced(func(t *DB) error {
		t.journal(run.ID, idleStepKind, detail) // a debug line: never drawn, so never emitted
		return nil
	})
}

// idleNow takes a resting or waiting run's idle rows: its idle compaction
// when it is due and worth it, then the rows. The call is the run's step
// in flight: an interrupt (or the handoff) stops it.
func (e *Engine) idleNow(run *Run, rows []*InboxRow) {
	if len(rows) == 0 {
		return
	}
	if cfg, err := e.db.runConfig(run.ID); err == nil {
		ctx, cancel := context.WithCancelCause(e.base)
		e.setStepCancel(run.ID, cancel)
		tctx, stop := context.WithTimeout(ctx, 2*time.Minute)
		e.idleCompact(tctx, &turnState{run: run, cfg: cfg, root: rootOf(run)}, run)
		stop()
		e.setStepCancel(run.ID, nil)
		cancel(nil)
	}
	e.consumeIdle(run.ID)
}

// consumeIdle marks run's idle rows delivered.
func (e *Engine) consumeIdle(runID int64) {
	var n int
	_ = e.db.q.QueryRow(`SELECT count(*) FROM inbox WHERE run_id=? AND kind='compact' AND delivered_at=0 AND `+idleRowSQL, runID).Scan(&n)
	if n == 0 {
		return
	}
	var ids []int64
	_ = e.fenced(func(t *DB) error {
		for _, r := range t.inboxRows(`WHERE run_id=? AND kind='compact' AND delivered_at=0 AND `+idleRowSQL, runID) {
			if t.consume(r.ID, 0) {
				ids = append(ids, r.ID)
			}
		}
		return nil
	})
	for _, id := range ids {
		e.delivered(id)
	}
}

// queueIdle puts an idle compaction in run's inbox and pokes it — unless a
// compaction already waits there (a person's covers it).
func (e *Engine) queueIdle(runID int64) bool {
	queued := false
	err := e.db.Tx(func(t *DB) error {
		var n int
		_ = t.q.QueryRow(`SELECT count(*) FROM inbox WHERE run_id=? AND kind='compact' AND delivered_at=0`, runID).Scan(&n)
		if n > 0 {
			return nil
		}
		if _, _, err := t.enqueue(runID, inboxCompact, inboxBody{Reason: idleReason}, ""); err != nil {
			return err
		}
		queued = true
		return nil
	})
	if err == nil && queued {
		e.Poke(runID)
	}
	return queued
}

// idleOpened: runID's person opened it. When it rests or waits for them,
// its idle mark has passed and nothing judged this spell, its idle
// compaction is queued — done in order by its actor, so it is usually done
// or under way by the time they have typed. A second open adds nothing.
func (ag *Agent) idleOpened(runID int64) bool {
	e := ag.eng
	if e == nil {
		return false
	}
	run, err := ag.db.getRun(runID)
	if err != nil || !idleWaits(run) {
		return false
	}
	if _, _, due := e.idleDue(run); !due {
		return false
	}
	return e.queueIdle(run.ID)
}

// --- at the mark, while this process is up -------------------------------------

// idleTimer is a resting run's idle mark (unix seconds) and its timer.
type idleTimer struct {
	at int64
	t  *time.Timer
}

// idleArm: run's actor went quiet. While this process is up, a run that
// rests or waits for a person is compacted at its idle mark — a timer that,
// unlike a wake's (armTimer), holds nothing up: updateHoldLocked never
// counts it. A mark already past arms nothing (the next use does it).
func (e *Engine) idleArm(id int64) {
	after := e.idleAfter()
	var at int64
	if after > 0 {
		if run, err := e.db.getRun(id); err == nil && idleKind(run) && idleWaits(run) {
			if m := e.db.idleMarkOf(run); m.seq >= 0 && !m.judged() {
				at = m.last + int64(after/time.Second)
			}
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if old := e.idle[id]; old != nil {
		if old.at == at {
			return
		}
		old.t.Stop()
		delete(e.idle, id)
	}
	if at <= e.unix() || e.closing || !e.owned {
		return
	}
	it := &idleTimer{at: at}
	it.t = time.AfterFunc(time.Duration(at-e.unix())*time.Second, func() { e.idleFire(id, it) })
	e.idle[id] = it
}

// idleFire is run's idle mark reached in this process: its idle compaction
// is queued when it is still due — else the mark moved, and is armed again.
func (e *Engine) idleFire(id int64, it *idleTimer) {
	e.mu.Lock()
	if e.idle[id] != it {
		e.mu.Unlock()
		return // replaced or stopped meanwhile
	}
	delete(e.idle, id)
	off := e.closing || !e.owned
	e.mu.Unlock()
	if off {
		return
	}
	run, err := e.db.getRun(id)
	if err != nil {
		return
	}
	if _, _, due := e.idleDue(run); due && idleWaits(run) {
		e.queueIdle(id)
		return
	}
	e.idleArm(id)
}
