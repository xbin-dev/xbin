// inbox.go — every input to a run is a row first.
//
// A human message, an approval, an interrupt, a cancel, a compaction request,
// a watcher's "check now", a parent's message to its subagent: each is
// INSERTed here and the run poked. The engine consumes a row exactly once, in
// a transaction that also writes what the row caused (the user message, the
// status change), so a crash either did both or neither. A message sent while
// a turn runs simply waits in the inbox until the next step boundary — that is
// the steer — and until then it can be taken back (DELETE).
package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

const (
	inboxUser      = "user"      // a message for the model (human, parent, learn, schedule)
	inboxApprove   = "approve"   // a verdict on a parked approval
	inboxWake      = "wake"      // continue now (the Resume button)
	inboxInterrupt = "interrupt" // stop the turn, keep the run
	inboxCancel    = "cancel"    // stop the run (and, via fan-out, its subtree)
	inboxCompact   = "compact"   // compact the context now (reason "idle": if it is due and worth it, idle_compact.go; undo: take one back, undo_compact.go)
	inboxWatch     = "watch"     // a watcher round's "check now"
)

type inboxBody struct {
	Text   string   `json:"text,omitempty"`
	Files  []string `json:"files,omitempty"`
	Source string   `json:"source,omitempty"` // human | parent | learn | schedule | watch
	From   int64    `json:"from,omitempty"`   // the parent run, for source=parent
	// Sender is the person who wrote it (source=human, D83); OriginID and
	// Label name the automation that delivered it (source=schedule/…).
	Sender   string `json:"sender,omitempty"`
	OriginID int64  `json:"originId,omitempty"`
	Label    string `json:"label,omitempty"`
	// Addr is where a reply to this message goes (source=channel: the
	// adapter's channelAddr, JSON; D86).
	Addr string `json:"addr,omitempty"`
	// Context is what the person attached to the message — the tile or the
	// screen it is about (a workspace agent's session only; ws_context.go).
	Context *msgAbout `json:"context,omitempty"`
	// Instead is what waited for the person that this message took the
	// place of: they chose to tell their agent what to do instead of
	// deciding, and xbin withdrew it before the message was queued (a
	// workspace agent's session only; ws_instead.go, D335).
	Instead []wsInstead `json:"instead,omitempty"`
	// Stopped is xbin's line for the turn before this message, which the
	// person stopped (a tile agent's session/cancel; tile_session.go).
	Stopped string `json:"stopped,omitempty"`
	Approve bool   `json:"approve,omitempty"`
	// Park is the park a verdict answers (pendingState.Park): applied to
	// that park only, and dropped once it is gone.
	Park string `json:"park,omitempty"`
	// Reject, on an approve row: the parked calls the person rejected one
	// by one — answered with a refusal while the rest run (a tile agent's
	// "Ask before changes", tile_perm.go).
	Reject []string `json:"reject,omitempty"`
	// Grant is how a grant was allowed (grants.go): "once" | "hour".
	Grant  string `json:"grant,omitempty"`
	Reason string `json:"reason,omitempty"`
	// Undo, on a compact row: the compaction step to take back
	// (undo_compact.go). Its reason is "idle": a backend from before Undo
	// takes the row for that, which does nothing where nothing is due.
	Undo int64 `json:"undo,omitempty"`
	// Rest, on a cancel a task's cancel queued (cancelTask): the run was
	// resting with input it hadn't taken up, which went with the cancel —
	// its turn never began. The run's pass rests it cancelled, as that
	// turn would have been (project_gate.go cancelParked); one a pass
	// moved meanwhile (parked it, or began the turn) is stopped as every
	// cancel stops a run.
	Rest bool `json:"rest,omitempty"`
	// Watcher rounds: the transcript mark before the round, whether it is the
	// open round, and whether state_changed was called in it.
	Mark    int  `json:"mark,omitempty"`
	Open    bool `json:"open,omitempty"`
	Changed bool `json:"changed,omitempty"`
	// Jump, on a coding agent's prompt (hprompt) sent with interrupt: it
	// goes before the ones queued earlier (harness_pass.go).
	Jump bool `json:"jump,omitempty"`
	// BriefDue, on a project task's start for a coding agent (client id
	// startClientID): Text is the task's own words, and the task's brief
	// goes in front of them as the agent is given the start (startFirst,
	// project_gate.go).
	BriefDue bool `json:"briefDue,omitempty"`
	// Option is the harness permission option an approve row picks (an
	// optionId of pendingState.harness.options; "" with approve false: the
	// cancelled outcome). Action and Content are an hanswer row's answer to
	// a coding agent's question: accept (with the form's values) | decline |
	// cancel (D147 §4.2.5, §4.2.9).
	Option  string          `json:"option,omitempty"`
	Action  string          `json:"action,omitempty"`
	Content json.RawMessage `json:"content,omitempty"`
}

type InboxRow struct {
	ID          int64     `json:"id"`
	RunID       int64     `json:"runId"`
	Kind        string    `json:"kind"`
	Body        inboxBody `json:"body"`
	ClientID    string    `json:"clientId,omitempty"`
	Created     int64     `json:"created"`
	DeliveredAt int64     `json:"deliveredAt"`
	MsgID       int64     `json:"msgId"`
}

// enqueue inserts a row. A repeated client id (a retried POST) returns the
// row that is already there, with dup=true.
func (d *DB) enqueue(runID int64, kind string, body inboxBody, clientID string) (id int64, dup bool, err error) {
	raw, _ := json.Marshal(body)
	err = d.q.QueryRow(`INSERT INTO inbox (run_id, kind, body, client_id, created) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT DO NOTHING RETURNING id`, runID, kind, string(raw), clientID, now()).Scan(&id)
	if err == sql.ErrNoRows && clientID != "" {
		err = d.q.QueryRow(`SELECT id FROM inbox WHERE run_id=? AND client_id=?`, runID, clientID).Scan(&id)
		return id, true, err
	}
	return id, false, err
}

const inboxCols = `id, run_id, kind, body, client_id, created, delivered_at, msg_id`

func scanInbox(scan func(dest ...any) error) (*InboxRow, error) {
	r := &InboxRow{}
	var body string
	if err := scan(&r.ID, &r.RunID, &r.Kind, &body, &r.ClientID, &r.Created, &r.DeliveredAt, &r.MsgID); err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(body), &r.Body)
	return r, nil
}

func (d *DB) inboxRows(where string, args ...any) []*InboxRow {
	rows, err := d.q.Query(`SELECT `+inboxCols+` FROM inbox `+where, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []*InboxRow
	for rows.Next() {
		if r, err := scanInbox(rows.Scan); err == nil {
			out = append(out, r)
		}
	}
	return out
}

// undelivered is a run's pending input, oldest first.
func (d *DB) undelivered(runID int64) []*InboxRow {
	return d.inboxRows(`WHERE run_id=? AND delivered_at=0 ORDER BY id`, runID)
}

// consume marks a row delivered; false if something else already did.
func (d *DB) consume(id, msgID int64) bool {
	res, err := d.q.Exec(`UPDATE inbox SET delivered_at=?, msg_id=? WHERE id=? AND delivered_at=0`, now(), msgID, id)
	return err == nil && rowsAffected(res) == 1
}

// consumed: row id has been delivered (a row that is gone was not).
func (d *DB) consumed(id int64) bool {
	var at int64
	return d.q.QueryRow(`SELECT delivered_at FROM inbox WHERE id=?`, id).Scan(&at) == nil && at > 0
}

// setInboxBody rewrites a row's body (a watcher round's bookkeeping).
func (d *DB) setInboxBody(id int64, b inboxBody) {
	raw, _ := json.Marshal(b)
	_, _ = d.q.Exec(`UPDATE inbox SET body=? WHERE id=?`, string(raw), id)
}

// removeQueued takes back a message that has not been delivered yet.
func (d *DB) removeQueued(runID, id int64) (removed, exists bool) {
	res, err := d.q.Exec(`DELETE FROM inbox WHERE id=? AND run_id=? AND kind IN ('user','hprompt') AND delivered_at=0`, id, runID)
	if err == nil && rowsAffected(res) == 1 {
		return true, true
	}
	var n int
	_ = d.q.QueryRow(`SELECT count(*) FROM inbox WHERE id=? AND run_id=?`, id, runID).Scan(&n)
	return false, n > 0
}

// queuedView is what the tile shows above the composer: messages sent but
// not yet delivered to the model.
func (d *DB) queuedView(runID int64) []map[string]any {
	out := []map[string]any{}
	for _, r := range d.inboxRows(`WHERE run_id=? AND delivered_at=0 AND kind IN ('user','hprompt') ORDER BY id`, runID) {
		out = append(out, map[string]any{"id": r.ID, "text": r.Body.Text, "files": r.Body.Files,
			"source": r.Body.Source, "sender": r.Body.Sender, "created": r.Created})
	}
	return out
}

// inboxSet sorts a run's pending rows by what they are. idle: compaction
// rows of reason idle — the idle compaction's, done only when it is due and
// worth it (idle_compact.go); undo: a compaction to take back
// (undo_compact.go); compact holds the others, a person's.
type inboxSet struct {
	user, approve, wake, interrupt, cancel, compact, watch, idle, undo []*InboxRow
}

func sortInbox(rows []*InboxRow) inboxSet {
	var s inboxSet
	for _, r := range rows {
		switch r.Kind {
		case inboxUser:
			s.user = append(s.user, r)
		case inboxApprove:
			s.approve = append(s.approve, r)
		case inboxWake:
			s.wake = append(s.wake, r)
		case inboxInterrupt:
			s.interrupt = append(s.interrupt, r)
		case inboxCancel:
			s.cancel = append(s.cancel, r)
		case inboxCompact:
			switch {
			case r.Body.Undo != 0:
				s.undo = append(s.undo, r)
			case r.Body.Reason == idleReason:
				s.idle = append(s.idle, r)
			default:
				s.compact = append(s.compact, r)
			}
		case inboxWatch:
			s.watch = append(s.watch, r)
		}
	}
	return s
}

// active reports statuses a turn or a wait is in progress in.
func active(status string) bool {
	switch status {
	case statusRunning, statusAwait, statusSleep, statusWaiting, statusQueued, statusBlocked:
		return true
	}
	return false
}

// --- handlers --------------------------------------------------------------

// queue inserts a row for a run from a handler, then pokes. Emits the queue
// change so every open tile shows it at once.
func (ag *Agent) queue(runID int64, kind string, body inboxBody, clientID string) (int64, bool, error) {
	var id int64
	var dup bool
	err := ag.db.Tx(func(t *DB) error {
		var err error
		id, dup, err = t.enqueue(runID, kind, body, clientID)
		if err != nil {
			return err
		}
		if (kind == inboxUser || kind == inboxHPrompt) && ag.eng != nil {
			if r, err := t.getRun(runID); err == nil {
				ag.eng.emitInbox(t, rootOf(r), runID)
			}
		}
		return nil
	})
	if err == nil && ag.eng != nil {
		ag.eng.Poke(runID)
	}
	return id, dup, err
}

func handleMessage(w http.ResponseWriter, r *http.Request) {
	id := pathID(r)
	var body struct {
		Text     string   `json:"text"`
		Files    []string `json:"files"` // session-file paths uploaded for this message
		ClientID string   `json:"clientId"`
		// Interrupt stops a coding agent's running turn first (the message
		// is its next prompt); ignored on a built-in run (D147 §4.2.10).
		Interrupt bool `json:"interrupt"`
		// Context is the tile or the screen the message is about, attached by
		// the person's page: {tile} or {screen}. Taken in a workspace agent's
		// session only (ws_context.go); ignored anywhere else.
		Context *msgAbout `json:"context"`
		// Instead is xbind's ids of what waited for the person when they
		// chose to tell their agent what to do instead of deciding (xbin's
		// docked approval, D335): each this workspace session filed and
		// still holds as waiting is withdrawn before the message is queued.
		// Ignored anywhere else (ws_instead.go).
		Instead []string `json:"instead"`
		// Asked names the built-in agent's question the text answers
		// (askedMark, needs_acts.go: a notification's Reply…): 409 when that
		// one is no longer asked, where the words would begin a turn of their own.
		Asked string `json:"asked"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	body.Text = strings.TrimSpace(body.Text)
	if body.Text == "" && len(body.Files) == 0 {
		xbin.WriteError(w, 400, "need {text} or {files}")
		return
	}
	run, err := agent.db.getRun(id)
	if err != nil {
		xbin.WriteError(w, 404, "no such run")
		return
	}
	if body.Asked != "" && (run.Status != statusWaiting || run.Pending != "" || askedMark(run.Result) != body.Asked) {
		xbin.WriteError(w, http.StatusConflict, "that question is no longer asked: it was answered, or the agent asks something else now")
		return
	}
	if run.Engine == engineWorkflow { // a script reads no messages (workflow_pass.go)
		xbin.WriteError(w, http.StatusConflict, "a workflow runs its script and takes no messages: write to the conversation it belongs to")
		return
	}
	// Check attachments BEFORE writing anything, so a bad path fails the
	// request instead of leaving half a message behind.
	if _, err := agent.checkAttachments(id, body.Files); err != nil {
		xbin.WriteError(w, 400, err.Error())
		return
	}
	if haltBlocks(w, r, id) {
		return
	}
	if wsOffKeeps(w, r, run) { // a workspace agent whose switch is off: answered without the model, nothing queued (ws_off.go)
		return
	}
	sender := callerOf(r).user
	kind, in := inboxUser, inboxBody{Text: body.Text, Files: body.Files, Source: "human", Sender: sender}
	in.Context = wsAboutOf(r.Context(), run, body.Context)   // nil outside a workspace agent's session
	in.Instead = wsInsteadOf(r.Context(), run, body.Instead) // (the same; withdrawn here, before the turn it begins)
	if run.Engine == engineHarness {                         // a coding agent's prompt (harness_pass.go)
		kind, in.Jump = inboxHPrompt, body.Interrupt
		if body.Interrupt {
			agent.interruptHarness(run)
		}
	}
	told := agent.db.lastNote()
	iid, dup, err := agent.queue(id, kind, in, body.ClientID)
	if c := callerOf(r); err == nil && !dup && run.Engine == engineHarness && run.ParentID != 0 && c.kind == whoUser && c.viewedBy == "" {
		// a person's word to a coding agent the agent started: its parent is
		// told at its next step (D147 §4.3.13, harness_spawn.go)
		if nerr := agent.db.Tx(func(t *DB) error { return agent.noteParentTx(t, run, c.user, body.Text, body.Files) }); nerr != nil {
			logf("run #%d: telling its parent about a direct message: %v", id, nerr)
		}
	}
	if err == nil && !dup {
		agent.db.notifyRetried(run, sender, told) // what failed is in hand (notify_ends.go)
		projectHumanMessage(run, callerOf(r))     // a person wrote to a project's task directly (project_events.go)
	}
	if err == nil {
		agent.db.bumpActivity(id)
		if run, err := agent.db.getRun(id); err == nil {
			agent.markRead(rootOf(run), sender) // you have seen what you just wrote
		}
	}
	if err != nil {
		xbin.WriteError(w, 500, err.Error())
		return
	}
	xbin.WriteJSON(w, 200, map[string]any{"ok": "true", "inboxId": iid, "queued": active(run.Status)})
}

// handleApprove is a verdict on a parked approval.
//
//	POST /runs/{id}/approve {approve, grant?: "once"|"hour", park?, option?, feedback?}
//
// A coding agent's park (pendingState.harness) is answered with one of its
// own options (harnessVerdict: option, feedback — D147 §4.2.9).
//
// A parked call that needs a grant (pendingState.grant, grants.go) is the
// conversation owner's to allow — anyone who may steer it may still deny it;
// grant says for how long ("once" when absent). park names the park the
// verdict answers (pendingState.park): 409 when that one is no longer
// pending (decided, or the agent asks something else now); absent, the one pending now. Either way the verdict is applied to
// that park only — a verdict queued for one park is never spent on the next.
func handleApprove(w http.ResponseWriter, r *http.Request) {
	id := pathID(r)
	var body struct {
		Approve  bool
		Grant    string
		Park     string
		Option   string
		Feedback string
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	run, err := agent.db.getRun(id)
	if err != nil {
		xbin.WriteError(w, 404, "no such run")
		return
	}
	p := parsePending(run.Pending)
	if p.Kind != "approval" {
		code := 400
		if body.Park != "" { // one that was: a notification's button, a page a moment behind
			code = http.StatusConflict
		}
		xbin.WriteError(w, code, "no pending approval")
		return
	}
	if body.Park != "" && body.Park != p.Park {
		xbin.WriteError(w, 409, "that approval is no longer pending — the agent is asking something else now")
		return
	}
	c := callerOf(r)
	if p.Harness != nil {
		approveHarness(w, c, run, p, body.Approve, body.Option, body.Feedback)
		return
	}
	if body.Option != "" {
		xbin.WriteError(w, 400, "option is for a coding agent's permission request")
		return
	}
	verdict := inboxBody{Approve: body.Approve, Sender: c.tag(), Park: p.Park}
	if p.Grant != "" && body.Approve {
		root := run
		if run.ParentID != 0 {
			if root, err = agent.db.getRun(rootOf(run)); err != nil {
				xbin.WriteError(w, 404, "no such run")
				return
			}
		}
		if !grantOwner(c, root) {
			xbin.WriteError(w, 403, "only "+orStr(root.Owner, "the conversation's owner")+" can allow this ("+orStr(p.GrantAsk, p.Grant)+")")
			return
		}
		switch body.Grant {
		case "", "once":
			verdict.Grant = "once"
		case "hour":
			verdict.Grant = "hour"
		default:
			xbin.WriteError(w, 400, `grant is "once" or "hour"`)
			return
		}
	}
	if _, _, err := agent.queue(id, inboxApprove, verdict, ""); err != nil {
		xbin.WriteError(w, 500, err.Error())
		return
	}
	xbin.WriteJSON(w, 200, map[string]string{"ok": "true"})
}

// handleInterrupt stops the turn in flight and keeps the run: it goes idle,
// its subagents are cancelled, and messages still queued for it come back in
// the response so the tile can put them back in the composer — they are not
// sent to a run the owner just stopped.
func handleInterrupt(w http.ResponseWriter, r *http.Request) {
	id := pathID(r)
	run, err := agent.db.getRun(id)
	if err != nil {
		xbin.WriteError(w, 404, "no such run")
		return
	}
	var returned []map[string]any
	stopped := 0
	c, lv := callerOf(r), levelOf(r)
	// Only your own queued messages come back to you; other people's stay
	// queued and become the next turn (D83).
	mine := func(b inboxBody) bool {
		return c.kind != whoUser || b.Sender == c.user || (b.Sender == "" && lv >= lvOwner)
	}
	err = agent.db.Tx(func(t *DB) error {
		for _, q := range t.undelivered(id) {
			if (q.Kind == inboxUser || q.Kind == inboxHPrompt) && q.Body.Source == "human" && mine(q.Body) {
				if ok, _ := t.removeQueued(id, q.ID); ok {
					returned = append(returned, map[string]any{"text": q.Body.Text, "files": q.Body.Files})
				}
			}
		}
		if active(run.Status) {
			if _, _, err := t.enqueue(id, inboxInterrupt, inboxBody{Reason: "interrupted by the owner"}, ""); err != nil {
				return err
			}
		}
		stopped = agent.cancelBelow(t, id, stoppedWithParent)
		if agent.eng != nil {
			agent.eng.emitInbox(t, rootOf(run), id)
		}
		return nil
	})
	if err != nil {
		xbin.WriteError(w, 500, err.Error())
		return
	}
	if agent.eng != nil {
		agent.eng.Signal(id, errInterrupt)
	}
	if returned == nil {
		returned = []map[string]any{}
	}
	xbin.WriteJSON(w, 200, map[string]any{"ok": "true", "cancelledDescendants": stopped, "returned": returned})
}

// handleCancel is the durable stop. scope "subtree" (the default) takes the
// whole tree below the run; "node" stops just that one.
func handleCancel(w http.ResponseWriter, r *http.Request) {
	id := pathID(r)
	var body struct{ Scope, Reason string }
	_ = json.NewDecoder(r.Body).Decode(&body)
	if _, err := agent.db.getRun(id); err != nil {
		xbin.WriteError(w, 404, "no such run")
		return
	}
	var stopped []int64
	_ = agent.db.Tx(func(t *DB) error {
		stopped = agent.cancelRuns(t, id, body.Scope != "node", body.Reason)
		return nil
	})
	if stopped == nil {
		stopped = []int64{}
	}
	xbin.WriteJSON(w, 200, map[string]any{"ok": "true", "cancelled": stopped})
}

// handleResume drives the run again now (retry after an error, continue
// after an interrupt).
func handleResume(w http.ResponseWriter, r *http.Request) {
	id := pathID(r)
	run, err := agent.db.getRun(id)
	if err != nil {
		xbin.WriteError(w, 404, "no such run")
		return
	}
	if haltBlocks(w, r, id) {
		return
	}
	told := agent.db.lastNote()
	if _, _, err := agent.queue(id, inboxWake, inboxBody{}, ""); err != nil {
		xbin.WriteError(w, 500, err.Error())
		return
	}
	agent.db.notifyRetried(run, callerOf(r).user, told) // what failed is in hand (notify_ends.go)
	xbin.WriteJSON(w, 200, map[string]string{"ok": "true"})
}

// handleCompact asks for a compaction and waits (bounded) for the engine to
// do it, so the response still means "done". {"undo": <step id>}: takes one
// back instead (undo_compact.go).
func handleCompact(w http.ResponseWriter, r *http.Request) {
	id := pathID(r)
	run, err := agent.db.getRun(id)
	if err != nil {
		xbin.WriteError(w, 404, "no such run")
		return
	}
	var body struct {
		Undo int64 `json:"undo"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if body.Undo != 0 {
		handleUndoCompact(w, r, run, body.Undo)
		return
	}
	if run.Engine == engineHarness && !harnessHasCommand(run, "compact") { // D147 §4.2.11
		name := "the coding agent"
		if h := harnessSummaryOf(run); h != nil {
			name, _ = h["name"].(string)
		}
		xbin.WriteError(w, 409, name+" has no /compact")
		return
	}
	iid, _, err := agent.queue(id, inboxCompact, inboxBody{}, "")
	if err != nil {
		xbin.WriteError(w, 500, err.Error())
		return
	}
	if agent.eng != nil && !agent.eng.waitDelivered(iid, 2*time.Minute) {
		xbin.WriteJSON(w, 202, map[string]string{"ok": "true", "queued": "true"})
		return
	}
	xbin.WriteJSON(w, 200, map[string]string{"ok": "true"})
}

// handleLearn asks the run to distill itself into a skill (the /learn flow).
func handleLearn(w http.ResponseWriter, r *http.Request) {
	id := pathID(r)
	if _, err := agent.db.getRun(id); err != nil {
		xbin.WriteError(w, 404, "no such run")
		return
	}
	if refuseOnHarness(w, id, "a coding agent can't learn a skill") { // D147 §4.2.11
		return
	}
	if _, _, err := agent.queue(id, inboxUser, inboxBody{Text: learnPrompt, Source: "learn"}, ""); err != nil {
		xbin.WriteError(w, 500, err.Error())
		return
	}
	xbin.WriteJSON(w, 200, map[string]string{"ok": "true"})
}

// handleRemoveQueued takes back a queued message: 200 when removed, 409 when
// it was already delivered to the model, 404 when there is no such row.
func handleRemoveQueued(w http.ResponseWriter, r *http.Request) {
	id := pathID(r)
	iid, _ := strconv.ParseInt(r.PathValue("iid"), 10, 64)
	var removed, exists bool
	if c, lv := callerOf(r), levelOf(r); lv < lvOwner {
		// A participant takes back only what they sent.
		rows := agent.db.inboxRows(`WHERE id=? AND run_id=?`, iid, id)
		if len(rows) == 1 && rows[0].Body.Sender != c.user {
			xbin.WriteError(w, 403, "only the conversation's owner can take back someone else's message")
			return
		}
	}
	_ = agent.db.Tx(func(t *DB) error {
		removed, exists = t.removeQueued(id, iid)
		if removed && agent.eng != nil {
			if run, err := t.getRun(id); err == nil {
				agent.eng.emitInbox(t, rootOf(run), id)
			}
		}
		return nil
	})
	switch {
	case removed:
		xbin.WriteJSON(w, 200, map[string]string{"ok": "true"})
	case exists:
		xbin.WriteError(w, 409, "already delivered to the agent")
	default:
		xbin.WriteError(w, 404, "no such queued message")
	}
}

// --- cancellation fan-out ------------------------------------------------------

// cancelRuns writes a cancel row for a run (and, with subtree, every live run
// below it) and signals each after the commit. Fanning out from here — not
// run by run down the tree — means a slow actor in the middle cannot keep the
// leaves spending. Returns the runs that were live.
func (ag *Agent) cancelRuns(t *DB, id int64, subtree bool, reason string) []int64 {
	targets := []int64{id}
	if subtree {
		if kids, err := t.descendants(id); err == nil {
			targets = append(targets, kids...)
		}
	}
	msg := strings.TrimSpace(reason)
	if msg == "" {
		msg = "cancelled"
	}
	var stopped []int64
	for _, rid := range targets {
		r, err := t.getRun(rid)
		if err != nil || (!active(r.Status) && !t.harnessAdapterUp(r)) {
			continue
		}
		if _, _, err := t.enqueue(rid, inboxCancel, inboxBody{Reason: msg}, ""); err == nil {
			stopped = append(stopped, rid)
		}
	}
	if ag.eng != nil {
		t.AfterCommit(func() {
			for _, rid := range stopped {
				ag.eng.Signal(rid, errCancel)
			}
		})
	}
	return stopped
}

// disown: run ended, or a person stopped it, and the sub-agents it has
// working in the background are cancelled with it. A background result
// wakes the run it is for, which would begin a turn of its own to read
// "cancelled", right after it finished or was stopped: it is told with its
// next message instead. (A workflow says so itself.)
func (d *DB) disown(run int64, reason string) {
	var told []string
	for _, l := range d.queryLinks(`WHERE parent_id=? AND mode='bg' AND state='running' AND delivered=0
		AND child_id NOT IN (SELECT id FROM runs WHERE engine=?) ORDER BY id`, run, engineWorkflow) {
		if _, err := d.q.Exec(`UPDATE links SET delivered=1 WHERE id=?`, l.ID); err != nil {
			continue
		}
		l.State, l.Result = linkCanceled, reason
		told = append(told, formatLinkResult(d, l, 512))
	}
	if len(told) > 0 {
		_ = d.addHarnessNote(run, inboxBody{Text: "[stopped with your turn]\n" + strings.Join(told, "\n"), Source: "parent"})
	}
}

// cancelBelow cancels a run's live descendants (not the run itself).
func (ag *Agent) cancelBelow(t *DB, id int64, reason string) int {
	kids, err := t.descendants(id)
	if err != nil {
		return 0
	}
	t.disown(id, reason)
	n := 0
	for _, k := range kids {
		n += len(ag.cancelRuns(t, k, false, reason))
	}
	return n
}
