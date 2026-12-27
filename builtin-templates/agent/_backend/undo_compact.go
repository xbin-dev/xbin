// undo_compact.go — a compaction taken back (API.md "Undoing a compaction").
//
// A compaction rewrites no message. It flags the ones it folded (compacted)
// and the tool results it cut to stubs (masked), puts a summary on the run
// and has the next call say so once. Undone, the flags go, the summary
// before it returns (or none) and the note with it: the next prompt is what
// it would have been, and what was written since stays after it.
//
// Which: the newest compaction that folded turns and stands — its summary
// merged the one before. Undone, the one before it is the newest. What it
// takes was written with it: the step's foldedIds and maskedIds, and on its
// summaries row the run's summary before it (prior) and whether the note
// waited then (prior_note). One from before foldedIds can't be undone; one
// from before prior has the earlier summary's text, or none where nothing
// else is folded.
//
// Whether it makes sense: a conversation that whole is over its budget (or
// the model's window) would be folded again before its next call. The view
// says so (`undo`: ok, why), an `undo` event when that changes — a
// compaction, an undo, a turn's end, the model's window read — and the call
// is refused.
//
// How: POST /runs/{id}/compact {"undo": <step id>} is a row in the run's
// inbox, taken by its actor when no turn runs, before one begins: a message
// sent right after it is answered from the whole conversation. While one
// runs it waits for its end. It stays undone: the idle rule takes it for a
// judgement (idle_compact.go judged).
//
// The compaction's step says it (detail.undone), so a page of the transcript
// that holds the step holds the word; a step of its own, undoStepKind, says
// when, for the trace. The summary leaves the search index and keeps its
// row, for the trace of the calls it was in.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

const (
	// undoStepKind is the journal's step of a compaction undone: {step, seq,
	// promptTokens, afterTokens, messages, masked?}. The chat doesn't draw it.
	undoStepKind = "compaction_undo"
	// undoRowSQL matches an undo's inbox row (alias-free: inbox).
	undoRowSQL = `(COALESCE(CASE WHEN json_valid(body) THEN json_extract(body, '$.undo') END, 0) <> 0)`
	// standsSQL: a compaction step that wasn't undone (alias-free: steps).
	standsSQL = `(CASE WHEN json_valid(detail) THEN json_extract(detail, '$.undone') END IS NULL)`
	// summaryOfStep is a compaction step's summaries row, one that stands: by
	// its id (?2, the step's summaryId), else — a step from before it — as
	// many messages (?3) in the same second as the step, or the one before (?4).
	summaryOfStep = `run_id=?1 AND undone=0 AND (?2>0 AND id=?2 OR ?2=0 AND messages=?3 AND at BETWEEN ?4-2 AND ?4)`
	// undoWait bounds how long the call waits to answer that it is done.
	undoWait = 5 * time.Second
)

// foldStep is a compaction that folded turns, as its step says it and with
// what an undo puts back.
type foldStep struct {
	ID      int64 `json:"-"`
	Order   int   `json:"-"` // steps.seq
	Created int64 `json:"-"`

	Seq       int             `json:"seq"`          // the newest message it saw
	Prompt    int             `json:"promptTokens"` // the prompt's size before it
	After     int             `json:"afterTokens"`
	Overhead  int             `json:"overheadTokens"`
	Messages  int             `json:"messages"`
	Folded    []int64         `json:"foldedIds"`
	Masked    []int64         `json:"maskedIds"`
	SummaryID int64           `json:"summaryId"`
	Undone    json.RawMessage `json:"undone"`

	prior     string // runs.summary before it
	priorNote bool   // …and whether the one-time note waited
	whole     bool   // everything an undo needs is known
}

// foldStep reads run's compaction step id — 0: the newest that stands — if
// it folded turns (nil: none such).
func (d *DB) foldStep(run, id int64) *foldStep {
	q, args := `id=?2`, []any{run, id}
	if id == 0 {
		q, args = standsSQL, args[:1]
	}
	f := &foldStep{Seq: -1}
	var raw string
	if d.q.QueryRow(`SELECT id, seq, created, detail FROM steps WHERE run_id=?1 AND kind='compaction' AND json_valid(detail)
		AND json_extract(detail, '$.messages')>0 AND `+q+` ORDER BY seq DESC LIMIT 1`, args...).Scan(&f.ID, &f.Order, &f.Created, &raw) != nil ||
		json.Unmarshal([]byte(raw), f) != nil {
		return nil
	}
	f.whole = f.Undone == nil && len(f.Folded) > 0 && f.Seq >= 0 && d.priorOf(run, f)
	return f
}

// priorOf reads what stood before f: false when it isn't known.
func (d *DB) priorOf(run int64, f *foldStep) bool {
	var prior *string
	if d.q.QueryRow(`SELECT id, prior, prior_note<>0 FROM summaries WHERE `+summaryOfStep+` ORDER BY id DESC LIMIT 1`,
		run, f.SummaryID, f.Messages, f.Created).Scan(&f.SummaryID, &prior, &f.priorNote) != nil {
		return false
	}
	if prior != nil {
		f.prior = *prior
		return true
	}
	// from before prior was kept: the earlier summary's text, where it had one
	if d.q.QueryRow(`SELECT text FROM summaries WHERE run_id=? AND id<? AND undone=0 ORDER BY id DESC LIMIT 1`, run, f.SummaryID).Scan(&f.prior) == nil {
		return true
	}
	// …else there was none, unless the conversation came with one (a fork's, an imported one's)
	var folded int
	_ = d.q.QueryRow(`SELECT count(*) FROM messages WHERE run_id=? AND compacted=1`, run).Scan(&folded)
	return folded <= len(f.Folded) && d.forkOf(run) == nil
}

// summaryNow is run's summary and whether its one-time note waits.
func (d *DB) summaryNow(run int64) (summary string, note bool) {
	_ = d.q.QueryRow(`SELECT summary, compact_note<>0 FROM runs WHERE id=?`, run).Scan(&summary, &note)
	return summary, note
}

// undoView is which compaction of a run can be undone, and whether now: the
// view's `undo`, and the `undo` event's.
type undoView struct {
	Step   int64  `json:"step"`             // the compaction's step
	OK     bool   `json:"ok"`               // it can be undone
	Why    string `json:"why,omitempty"`    // …or why not, a sentence
	Tokens int    `json:"tokens"`           // what the prompt would come to
	Limit  int    `json:"limit,omitempty"`  // what it may: the budget, or the model's window (0: not known)
	Queued bool   `json:"queued,omitempty"` // it was asked for, and waits for the turn's end

	fold  *foldStep
	now   int  // what the prompt comes to as it is
	known bool // the model's window is known, or needn't be
}

// undoOf is run's undoView (nil: no compaction of it can be undone).
func (e *Engine) undoOf(ctx context.Context, run *Run) *undoView {
	if run.Engine != "" { // a coding agent's context is its own
		return nil
	}
	f := e.db.foldStep(run.ID, 0)
	if f == nil || !f.whole {
		return nil
	}
	cfg, err := e.db.runConfig(run.ID)
	if err != nil {
		return nil
	}
	ctx = e.ag.personalCtx(ctx, run)
	added := e.db.sizeSince(run.ID, f.Seq, e.carryFor(ctx, run, cfg))
	v := &undoView{Step: f.ID, OK: true, Tokens: f.Prompt + added, Queued: e.db.undoQueued(run.ID, f.ID) != 0, fold: f, now: run.LastPromptTokens}
	if v.now <= promptStale { // no call since: as the compaction left it
		v.now = f.After + added
	}
	var live []*Message
	if cfg.Fork != nil { // (a fork's limit is over what it began with)
		live, _ = e.db.messages(run.ID, true)
	}
	b := e.childBudget(run, cfg, live, f.Overhead, e.budget(ctx, cfg, f.Overhead))
	v.known = b.Budget > 0 || b.Window.known()
	what := "its context budget"
	if v.Limit = b.Budget; b.Window.Tokens > 0 && (v.Limit <= 0 || v.Limit > b.Window.Tokens) {
		v.Limit, what = b.Window.Tokens, "the model's window"
	}
	if v.Limit > 0 && v.Tokens > v.Limit {
		v.OK = false
		v.Why = fmt.Sprintf("The whole conversation would be %s tokens, and %s is %s.", amountWords(v.Tokens), what, amountWords(v.Limit))
	}
	return v
}

// sizeSince is what run's live messages after seq cost in its prompt.
func (d *DB) sizeSince(run int64, seq int, carry replayCarry) int {
	rows, err := d.q.Query(`SELECT id, run_id, seq, role, CASE WHEN masked<>0 THEN content ELSE '' END, name, tool_call_id, '', tokens, compacted, created,
		CASE WHEN role='assistant' THEN meta ELSE '' END, masked FROM messages WHERE run_id=? AND compacted=0 AND seq>?`, run, seq)
	if err != nil {
		return 0
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		if m, err := scanMessage(rows.Scan); err == nil {
			n += sentTokens(m, nil) + replayTokens(m, carry)
		}
	}
	return n
}

// undoQueued is the inbox row that waits to undo step (0: none).
func (d *DB) undoQueued(run, step int64) (id int64) {
	_ = d.q.QueryRow(`SELECT id FROM inbox WHERE run_id=? AND kind='compact' AND delivered_at=0 AND `+undoRowSQL+` AND json_extract(body, '$.undo')=? LIMIT 1`, run, step).Scan(&id)
	return id
}

// amountWords is a figure in short, as the pages write it (model/
// compacted.js amount): 980, 41.2k, 985k, 1.05M.
func amountWords(n int) string {
	v := float64(max(n, 0))
	short := func(x, per float64) string {
		return strconv.FormatFloat(math.Round(x*per)/per, 'f', -1, 64)
	}
	switch {
	case v < 1000:
		return strconv.Itoa(int(v))
	case v < 99950:
		return short(v/1000, 10) + "k"
	case v < 999500:
		return short(v/1000, 1) + "k"
	}
	return short(v/1e6, 100) + "M"
}

// --- what the page is told ------------------------------------------------------

// seenOnlyKey marks a context whose reads of a model's window ask nobody: a
// page isn't held up for a provider's list (llm_providers.go fullCatalog).
type seenOnlyKey struct{}

func seenOnly(ctx context.Context) bool { return ctx.Value(seenOnlyKey{}) != nil }

// undoSeen is undoOf from what this process knows. Where the model's window
// isn't known yet it is read in the background, and an `undo` event says so
// if it changes the answer.
func (e *Engine) undoSeen(run *Run) *undoView {
	v := e.undoOf(context.WithValue(e.base, seenOnlyKey{}, true), run)
	if v != nil && !v.known {
		e.undoLearn(run)
	}
	return v
}

func (e *Engine) undoLearn(run *Run) {
	if _, busy := e.undoLearning.LoadOrStore(run.ID, true); busy {
		return
	}
	e.mu.Lock()
	if e.closing {
		e.mu.Unlock()
		e.undoLearning.Delete(run.ID)
		return
	}
	e.bg.Add(1) // before closing is set: who waits for the engine's end waits for this too
	e.mu.Unlock()
	go func() {
		defer e.bg.Done()
		defer e.undoLearning.Delete(run.ID)
		ctx, cancel := context.WithTimeout(e.base, 10*time.Second)
		defer cancel()
		if v := e.undoOf(ctx, run); v != nil && !v.OK {
			e.publishUndo(run, v)
		}
	}()
}

func (e *Engine) publishUndo(run *Run, v *undoView) {
	e.hub.publish(&Event{Type: evUndo, Run: run.ID, Root: rootOf(run), Data: map[string]any{"undo": v}})
}

// emitUndo tells the open pages, once t commits, which compaction of the
// run can be undone now, null included.
func (e *Engine) emitUndo(t *DB, runID int64) { e.emitUndoIf(t, runID, true) }

// emitUndoIf is emitUndo; with none false it says nothing where none can be.
func (e *Engine) emitUndoIf(t *DB, runID int64, none bool) {
	t.AfterCommit(func() {
		if run, err := e.db.getRun(runID); err == nil {
			if v := e.undoSeen(run); v != nil || none {
				e.publishUndo(run, v)
			}
		}
	})
}

// --- the call --------------------------------------------------------------------

// undoRefused is why a compaction isn't undone: the answer's status, a code
// for the page and the words.
type undoRefused struct {
	status int
	code   string
	words  string
}

// mayUndo judges run's compaction step now: the view of it, or why not.
func (e *Engine) mayUndo(ctx context.Context, run *Run, step int64) (*undoView, *undoRefused) {
	f := e.db.foldStep(run.ID, step)
	if f == nil {
		return nil, &undoRefused{404, "none", "no such summary in this conversation"}
	}
	if f.Undone != nil {
		return nil, &undoRefused{409, "undone", "That summary was undone already."}
	}
	if newest := e.db.foldStep(run.ID, 0); newest == nil || newest.ID != step {
		return nil, &undoRefused{409, "newer", "Earlier turns were summarised again since. Undo that first."}
	}
	v := e.undoOf(ctx, run)
	switch {
	case v == nil:
		return nil, &undoRefused{409, "old", "This summary is from before one could be undone."}
	case !v.OK:
		return nil, &undoRefused{409, "size", v.Why}
	}
	return v, nil
}

// handleUndoCompact is POST /runs/{id}/compact {"undo": step}: 200 once it
// is undone, 202 {queued} while a turn runs, 409 with why. A second press
// waits for the first one's row.
func handleUndoCompact(w http.ResponseWriter, r *http.Request, run *Run, step int64) {
	if wsMode() { // a workspace agent's conversation: its person's alone to take back
		if _, ok := wsCaller(w, r); !ok {
			return
		}
	}
	e := agent.eng
	if e == nil || run.Engine != "" {
		xbin.WriteError(w, 409, "this conversation's context isn't the agent's to change")
		return
	}
	refuse := func(no *undoRefused) {
		xbin.WriteJSON(w, no.status, map[string]string{"error": no.words, "code": no.code})
	}
	if _, no := e.mayUndo(r.Context(), run, step); no != nil {
		refuse(no)
		return
	}
	var row int64
	err := agent.db.Tx(func(t *DB) error {
		if row = t.undoQueued(run.ID, step); row != 0 {
			return nil
		}
		var err error
		if row, _, err = t.enqueue(run.ID, inboxCompact, inboxBody{Reason: idleReason, Undo: step}, ""); err == nil {
			e.emitUndo(t, run.ID)
		}
		return err
	})
	if err != nil {
		xbin.WriteError(w, 500, err.Error())
		return
	}
	e.Poke(run.ID)
	if now, err := agent.db.getRun(run.ID); err == nil && now.Status == statusRunning || !e.waitDelivered(row, undoWait) {
		xbin.WriteJSON(w, 202, map[string]string{"ok": "true", "queued": "true"})
		return
	}
	if f := agent.db.foldStep(run.ID, step); f != nil && f.Undone != nil {
		xbin.WriteJSON(w, 200, map[string]string{"ok": "true", "undone": "true"})
		return
	}
	if _, no := e.mayUndo(r.Context(), run, step); no != nil {
		refuse(no)
		return
	}
	xbin.WriteError(w, 500, "it was not undone: try again")
}

// --- the actor's -------------------------------------------------------------------

// undoNow takes run's undo rows, in order, while no turn of it runs. One
// that can't be done any more (the turn it waited for summarised again, or
// made the conversation too large) is said in the conversation: who asked
// was told it would be.
func (e *Engine) undoNow(run *Run, rows []*InboxRow) {
	ctx := context.WithValue(e.base, seenOnlyKey{}, true) // (the call asked for the model's window: a turn may wait behind this)
	for _, r := range rows {
		run, err := e.db.getRun(run.ID)
		if err != nil {
			return
		}
		v, no := e.mayUndo(ctx, run, r.Body.Undo)
		err = e.fenced(func(t *DB) error {
			switch {
			case !t.consume(r.ID, 0):
				return nil
			case no == nil:
				return e.undoFold(t, run, v)
			case no.code == "newer" || no.code == "size":
				e.emitStep(t, rootOf(run), t.journal(run.ID, "note", map[string]string{"text": "The summary was not undone. " + no.words}))
			}
			e.emitUndo(t, run.ID)
			return nil
		})
		if err == nil {
			e.delivered(r.ID)
		}
	}
}

// undoAfter: the pass found an undo waiting while a turn ran. The turn
// over, another pass takes it.
func (e *Engine) undoAfter(id int64) {
	if run, err := e.db.getRun(id); err == nil && run.Status != statusRunning {
		e.Poke(id)
	}
}

// undoFold puts run back as it was before v's compaction, in t.
func (e *Engine) undoFold(t *DB, run *Run, v *undoView) error {
	f := v.fold
	for flag, ids := range map[string][]int64{"compacted": f.Folded, "masked": f.Masked} {
		for _, id := range ids {
			if _, err := t.q.Exec(`UPDATE messages SET `+flag+`=0 WHERE id=? AND run_id=?`, id, run.ID); err != nil {
				return err
			}
		}
	}
	if err := t.setSummary(run.ID, f.prior); err != nil {
		return err
	}
	if _, err := t.q.Exec(`UPDATE summaries SET undone=? WHERE id=?`, now(), f.SummaryID); err != nil {
		return err
	}
	if _, err := t.q.Exec(`DELETE FROM summaries_fts WHERE sum_id=? AND run_id=?`, f.SummaryID, run.ID); err != nil {
		return err
	}
	// The note: still waiting, it is this compaction's — unless it waited
	// before it, or a masking since is what it would say.
	if _, err := t.q.Exec(`UPDATE runs SET compact_note=? WHERE id=? AND compact_note<>0
		AND NOT EXISTS (SELECT 1 FROM steps WHERE run_id=runs.id AND kind='compaction' AND seq>? AND `+standsSQL+`)`,
		b2i(f.priorNote), run.ID, f.Order); err != nil {
		return err
	}
	// The size the next turn is judged by, until its call is counted: what
	// this undo was judged by.
	size := v.Tokens
	if ownLimit(run) { // (contextNow adds what came since the last call to a child's)
		if live, err := t.messages(run.ID, true); err == nil {
			cfg, _ := t.runConfig(run.ID)
			size -= sinceLast(live, e.carryFor(context.WithValue(e.base, seenOnlyKey{}, true), run, cfg))
		}
	}
	t.setPromptTokens(run.ID, max(size, promptStale))
	detail := map[string]any{"step": f.ID, "seq": t.maxMessageSeq(run.ID), "promptTokens": v.now, "afterTokens": v.Tokens, "messages": f.Messages}
	if len(f.Masked) > 0 {
		detail["masked"] = len(f.Masked)
	}
	st := t.journal(run.ID, undoStepKind, detail)
	if st == nil {
		return fmt.Errorf("the undo of step %d could not be journaled", f.ID)
	}
	if _, err := t.q.Exec(`UPDATE steps SET detail=json_set(detail, '$.undone', json(?)) WHERE id=?`,
		mustJSON(map[string]any{"at": st.Created, "step": st.ID, "promptTokens": v.now, "afterTokens": v.Tokens}), f.ID); err != nil {
		return err
	}
	e.emitStep(t, rootOf(run), st)
	e.emitRun(t, run.ID)
	e.emitUndo(t, run.ID)
	// the turns are whole again: whoever holds the conversation reads it again
	t.AfterCommit(func() { e.hub.publish(&Event{Type: evResync, Run: run.ID, Root: rootOf(run)}) })
	return nil
}

// undoWords is a compaction's undo as the trace says it.
func undoWords(d map[string]any) string {
	w := fmt.Sprintf("Compaction %d was undone", detInt(d, "step"))
	if n, m := detInt(d, "promptTokens"), detInt(d, "afterTokens"); m > 0 {
		w += fmt.Sprintf(": %s tokens → %s tokens", amountWords(n), amountWords(m))
	}
	return strings.TrimSpace(w)
}
