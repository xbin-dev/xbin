// events.go — the live feed behind GET /stream (stream.go).
//
// Every change the engine commits becomes an event: a run's summary moved, a
// message was added or rewritten, a journal step, the inbox queue, a link,
// and — not durable — the draft of a model call in flight (text, thinking,
// tool arguments). Events carry a process-wide seq; a subscriber gives back
// the last one it saw and gets what it missed from a per-tree ring, or a
// `reset` when the ring no longer has it (or the process changed: the cursor
// is "<gen>.<seq>"), and re-snapshots.
//
// Drafts are the hot path and are COALESCED per subscriber: a draft event
// replaces the not-yet-written one for the same run and kind in place, so a
// client that keeps up sees every token and one that falls behind sees the
// latest text — never a backlog, never a timer.
package main

import (
	"strconv"
	"strings"
	"sync"
	"time"
)

type Event struct {
	Seq  int64  `json:"seq"`
	Type string `json:"type"`
	Run  int64  `json:"run"`
	Root int64  `json:"root"`
	TS   int64  `json:"ts"` // ms
	Data any    `json:"data,omitempty"`
	// key identifies a coalescable draft event ("" = never coalesced).
	key string
	// acl is who may see a run-list event (a root's summary): it reaches
	// only subscribers with at least viewer access (D83). Loaded before the
	// hub's lock is taken.
	acl *rootACL
}

// Event types.
const (
	evRun      = "run"      // a run's summary row changed
	evMessage  = "message"  // a message added or rewritten (upsert by id)
	evStep     = "step"     // a journal step
	evInbox    = "inbox"    // the run's queued inputs changed
	evLink     = "link"     // a subagent link changed
	evUndo     = "undo"     // {undo}: which compaction of the run can be undone now (undo_compact.go)
	evText     = "text"     // draft: accumulated answer text
	evThinking = "thinking" // draft: accumulated reasoning
	evToolArgs = "tool"     // draft: a tool call being written
	evDraftEnd = "draft.end"
	evReset    = "reset"
	evBye      = "bye"
	evRevoked  = "revoked" // {id}: you can no longer see this conversation
	evUState   = "ustate"  // your own pin/archive/read state of a conversation
)

const ringSize = 4000

type eventHub struct {
	gen string
	// tap sees every published event (nil: none) — a host's engine forwards
	// its hosted conversations' events to the global instance (hosted_engine.go).
	tap func(*Event)
	// card sees every published event too (nil: none): the card's changed
	// signal picks out what the card shows (card.go).
	card func(*Event)

	mu    sync.Mutex
	seq   int64
	rings map[int64]*ring // per root
	subs  map[*subscriber]bool
}

type ring struct {
	evs     []*Event
	evicted int64 // highest seq dropped from this ring (0 = none)
	used    time.Time
}

type subscriber struct {
	root int64 // the tree it follows (0 = run list only)
	w    who   // who is watching (D83)
	mu   sync.Mutex
	q    []*Event
	pos  map[string]int // draft key → index in q
	wake chan struct{}
	dead bool
	full bool
}

func newEventHub(gen string) *eventHub {
	return &eventHub{gen: gen, rings: map[int64]*ring{}, subs: map[*subscriber]bool{}}
}

func (h *eventHub) cursor(seq int64) string { return h.gen + "." + strconv.FormatInt(seq, 10) }

// parseCursor returns the seq a cursor names, or -1 when it belongs to
// another process (or is not a cursor).
func (h *eventHub) parseCursor(c string) int64 {
	g, s, ok := strings.Cut(c, ".")
	if !ok || g != h.gen {
		return -1
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return -1
	}
	return n
}

func (h *eventHub) now() int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.seq
}

// publish stamps and fans out one event. Run-list events (evRun of a root)
// reach every subscriber; the rest reach the subscribers of their tree.
func (h *eventHub) publish(ev *Event) {
	h.mu.Lock()
	h.seq++
	ev.Seq = h.seq
	ev.TS = time.Now().UnixMilli()
	if ev.key == "" {
		r := h.rings[ev.Root]
		if r == nil {
			r = &ring{}
			h.rings[ev.Root] = r
		}
		r.evs = append(r.evs, ev)
		if len(r.evs) > ringSize {
			drop := len(r.evs) - ringSize
			r.evicted = r.evs[drop-1].Seq
			r.evs = append([]*Event(nil), r.evs[drop:]...)
		}
		r.used = time.Now()
	}
	var targets []*subscriber
	for s := range h.subs {
		if s.root == ev.Root || (ev.Type == evRun && ev.Run == ev.Root && ev.visibleTo(s.w)) {
			targets = append(targets, s)
		}
	}
	h.gcLocked()
	h.mu.Unlock()
	for _, s := range targets {
		s.push(ev)
	}
	if h.tap != nil {
		h.tap(ev)
	}
	if h.card != nil {
		h.card(ev)
	}
}

// visibleTo: a run-list event reaches only those who may see the run.
func (ev *Event) visibleTo(w who) bool {
	if ev.acl == nil {
		return w.kind == whoSystem
	}
	return ev.acl.sees(w)
}

// publishTo sends an event that is nobody else's business (and not replayed)
// to the subscribers match picks.
func (h *eventHub) publishTo(match func(*subscriber) bool, ev *Event) {
	h.mu.Lock()
	h.seq++
	ev.Seq = h.seq
	ev.TS = time.Now().UnixMilli()
	var targets []*subscriber
	for s := range h.subs {
		if match(s) {
			targets = append(targets, s)
		}
	}
	h.mu.Unlock()
	for _, s := range targets {
		s.push(ev)
	}
	if h.card != nil {
		h.card(ev)
	}
}

// revalidate applies a conversation's new ACL to the live streams: a follower
// who lost access is told and cut off; a list subscriber who lost it is told
// to drop the row. Those who gained it get the run through emitRun.
func (h *eventHub) revalidate(root int64, acl *rootACL) {
	h.mu.Lock()
	var cut, drop []*subscriber
	for s := range h.subs {
		if acl.sees(s.w) { // no database read under the hub's lock
			continue
		}
		if s.root == root {
			cut = append(cut, s)
		} else {
			drop = append(drop, s)
		}
	}
	h.mu.Unlock()
	ev := &Event{Type: evRevoked, Run: root, Root: root, TS: time.Now().UnixMilli(), Data: map[string]any{"id": root}}
	for _, s := range drop {
		s.push(ev)
	}
	for _, s := range cut {
		s.push(ev)
		s.push(&Event{Type: evBye})
		s.close()
	}
}

// gcLocked forgets rings nobody has touched for a while (a deleted tree).
func (h *eventHub) gcLocked() {
	if len(h.rings) < 256 {
		return
	}
	cut := time.Now().Add(-30 * time.Minute)
	for root, r := range h.rings {
		if r.used.Before(cut) {
			delete(h.rings, root)
		}
	}
}

// subscribe registers a subscriber for a tree and returns what it missed
// since `since` (-1: nothing to replay) — or ok=false when the ring no longer
// holds it and the client must re-snapshot. The replay and the registration
// happen under one lock, so no event falls between them.
func (h *eventHub) subscribe(root, since int64, w who) (s *subscriber, missed []*Event, ok bool) {
	s = &subscriber{root: root, w: w, pos: map[string]int{}, wake: make(chan struct{}, 1)}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.subs[s] = true
	if since < 0 || since > h.seq {
		return s, nil, false // another process's cursor (or garbage)
	}
	if r := h.rings[root]; r != nil {
		if r.evicted > since {
			return s, nil, false // what it missed is no longer held
		}
		for _, ev := range r.evs {
			if ev.Seq > since {
				missed = append(missed, ev)
			}
		}
	}
	// Run summaries of OTHER trees are not replayed: the client re-reads its
	// run list whenever it (re)connects.
	return s, missed, true
}

func (h *eventHub) unsubscribe(s *subscriber) {
	h.mu.Lock()
	delete(h.subs, s)
	h.mu.Unlock()
	s.close()
}

// closeAll tells every subscriber to go away (shutdown): they get `bye` and
// reconnect — to the successor process.
func (h *eventHub) closeAll() {
	h.mu.Lock()
	subs := make([]*subscriber, 0, len(h.subs))
	for s := range h.subs {
		subs = append(subs, s)
	}
	h.mu.Unlock()
	for _, s := range subs {
		s.push(&Event{Type: evBye})
		s.close()
	}
}

// push queues an event for this subscriber, coalescing drafts. The wake-up
// is sent under the lock close() takes, so it can never hit a closed channel.
func (s *subscriber) push(ev *Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dead {
		return
	}
	if i, ok := s.pos[ev.key]; ev.key != "" && ok {
		s.q[i] = ev
	} else {
		if ev.key != "" {
			s.pos[ev.key] = len(s.q)
		}
		s.q = append(s.q, ev)
		if len(s.q) > 20000 { // a client that stopped reading: make it re-snapshot
			s.q = []*Event{{Type: evReset}}
			s.pos = map[string]int{}
			s.full = true
		}
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// drain takes everything queued.
func (s *subscriber) drain() []*Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	q := s.q
	s.q = nil
	s.pos = map[string]int{}
	return q
}

func (s *subscriber) close() {
	s.mu.Lock()
	if !s.dead {
		s.dead = true
		close(s.wake)
	}
	s.mu.Unlock()
}

// --- what the engine publishes ------------------------------------------------

// emitRun publishes a run's summary after the enclosing commit — for a root,
// with its ACL, so the run list reaches only those who may see it.
func (e *Engine) emitRun(t *DB, runID int64) {
	t.AfterCommit(func() { e.publishRun(runID) })
}

func (e *Engine) publishRun(runID int64) {
	r, err := e.db.getRun(runID)
	if err != nil {
		return
	}
	e.db.fillLast([]*Run{r})
	data := runSummary(r)
	data["task"] = e.db.taskView(r.ID) // the pinned task (D133)
	if cfg, err := e.db.runConfig(r.ID); err == nil {
		data["sandbox"], data["attached"] = sandboxSummary(cfg)
	}
	ev := &Event{Type: evRun, Run: r.ID, Root: rootOf(r), Data: data}
	if r.ParentID == 0 {
		data["grants"] = e.db.liveGrants(r.ID)
		if e.ag != nil && r.Origin != analysisOrigin { // an analysis is no conversation: its row reaches no list (trace_analyses.go)
			ev.acl, _ = e.ag.aclOf(r.ID)
		}
		e.withTreeWaitLive(r.ID, data)
		withVerdict(e.db, r.ID, data) // the judge's "not finished" (judge.go, D198)
	}
	if e.decorate != nil {
		e.decorate(r, data) // the global instance's team view: a hosted conversation's hosting (hosted_global.go)
	}
	e.hub.publish(ev)
	if r.ParentID == 0 {
		now, _ := data["now"].(string)
		e.rowSaid(r.ID, now, !resting(r.Status))
	}
	if r.ParentID != 0 {
		e.followTreeWait(rootOf(r))
		e.followWorkflow(r)
	}
}

// A conversation row's `waiting` and `kids` (D147 §4.3.8) on the stream as
// well as in GET /conversations (D198): a root's summary carries them —
// `waiting` always, as a bool, and `kids` or null, so a row that stops
// waiting stops showing it — and a run below the root that starts or stops
// waiting republishes the root's summary, so the row's ?, its place, Needs
// you and the native list follow at once instead of at the next reload.
// treeSeen keeps what each root's summary last said, so a child's other
// changes (a result, a step) publish nothing more.
func (e *Engine) withTreeWaitLive(root int64, data map[string]any) {
	tw := e.db.treeWaits([]int64{root})[root]
	withTreeWait(data, tw)
	data["waiting"] = tw.waiting
	if _, ok := data["kids"]; !ok {
		data["kids"] = nil
	}
	e.treeMu.Lock()
	if e.treeSeen == nil {
		e.treeSeen = map[int64]treeWait{}
	}
	e.treeSeen[root] = tw
	e.treeMu.Unlock()
}

// followTreeWait republishes root's summary when what it says about the
// runs below it changed.
func (e *Engine) followTreeWait(root int64) {
	tw := e.db.treeWaits([]int64{root})[root]
	e.treeMu.Lock()
	last, seen := e.treeSeen[root]
	e.treeMu.Unlock()
	if seen && last == tw {
		return
	}
	if !seen && !tw.waiting && tw.kidsWaiting == 0 && tw.harness == 0 {
		return // nothing to say that a reload wouldn't
	}
	e.publishRun(root)
}

func (e *Engine) emitMessage(t *DB, root int64, m *Message) {
	t.AfterCommit(func() {
		e.hub.publish(&Event{Type: evMessage, Run: m.RunID, Root: root, Data: e.messageEvent(m)})
	})
}

// emitMessageID re-reads a rewritten message (a settled tool result).
func (e *Engine) emitMessageID(t *DB, root, runID, msgID int64) {
	t.AfterCommit(func() {
		if m, err := e.db.messageByID(msgID); err == nil {
			e.hub.publish(&Event{Type: evMessage, Run: runID, Root: root, Data: e.messageEvent(m)})
		}
	})
}

func (e *Engine) emitStep(t *DB, root int64, s *Step) {
	if s == nil {
		return
	}
	t.AfterCommit(func() {
		e.hub.publish(&Event{Type: evStep, Run: s.RunID, Root: root, Data: s})
	})
}

func (e *Engine) emitInbox(t *DB, root, runID int64) {
	t.AfterCommit(func() {
		e.hub.publish(&Event{Type: evInbox, Run: runID, Root: root, Data: map[string]any{"queued": e.db.queuedView(runID)}})
	})
}

func (e *Engine) emitLink(t *DB, root, linkID int64) {
	t.AfterCommit(func() {
		if l, err := e.db.getLink(linkID); err == nil {
			e.hub.publish(&Event{Type: evLink, Run: l.ParentID, Root: root, Data: e.linkView(l)})
		}
	})
}

// runSummary is the list/stream shape of a run (no transcript).
func runSummary(r *Run) map[string]any {
	v := map[string]any{
		"id": r.ID, "title": r.Title, "kind": r.Kind, "status": r.Status, "parentId": r.ParentID,
		"rootId": r.RootID, "depth": r.Depth, "wakeAt": r.WakeAt, "result": clip(r.Result, 400),
		"pending": r.Pending != "", "llmCalls": r.LLMCalls, "promptTokens": r.PromptTokens,
		"completionTokens": r.CompletionTokens, "cachedTokens": r.CachedTokens, "turnSteps": r.TurnSteps, "turnStarted": r.TurnStarted,
		"created": r.Created, "updated": r.Updated, "pendingState": parsePending(r.Pending),
		"owner": r.Owner, "visibility": r.Visibility, "teamRole": r.TeamRole, "origin": r.Origin,
		"originId": r.OriginID, "sessionKey": r.SessionKey, "titleSrc": r.TitleSrc, "activityMs": r.ActivityMs,
		"engine": r.Engine,
	}
	if h := harnessSummaryOf(r); h != nil { // a coding agent's run (D147 §4.3.2)
		v["harness"] = h
	}
	lastView(r, v) // the last thing said, what it is at (last_said.go)
	return v
}

// sandboxSummary is a run's active sandbox as run events carry it — {ref,
// name, cwd, egress, manager}, or nil — and how many it has attached, so a
// view follows a rebind without reading the view again.
func sandboxSummary(cfg Config) (any, int) {
	if cfg.Sandbox == nil {
		return nil, len(cfg.Attached)
	}
	b := cfg.Sandbox
	return map[string]any{"ref": b.Ref, "name": b.Name, "cwd": b.Cwd, "egress": b.Egress, "manager": b.Manager}, len(cfg.Attached)
}

func rootOf(r *Run) int64 {
	if r.RootID != 0 {
		return r.RootID
	}
	return r.ID
}

// --- what a status write's commit publishes -------------------------------------

// statusTrack is, by run, the status writes (setStatus, setStatusOnly)
// whose transactions aren't done: still open, or committed with their
// follow-up hooks (AfterCommit: the events of what the transaction wrote
// with the status — a turn's last words, its run event) still running. A
// reader that found a run resting reads the database between a commit and
// its hooks as easily as after them; statusSettled lets it wait for them,
// so what it answers (a tile session's prompt: tile_session.go runTurn)
// never goes out ahead of the words the turn ended with. It cannot hang on
// a write that never comes: it waits only for writes already made, each
// let go when its transaction ends — after its hooks, or rolled back.
type statusTrack struct {
	mu      sync.Mutex
	cond    *sync.Cond
	open    map[int64]int // run → its status writes in transactions not done
	waiting map[int64]int // run → readers in statusSettled (statusSettling)
}

func newStatusTrack() *statusTrack {
	k := &statusTrack{open: map[int64]int{}, waiting: map[int64]int{}}
	k.cond = sync.NewCond(&k.mu)
	return k
}

// trackStatus: a status write of run id in this transaction, let go when
// the transaction is done (Tx: after its hooks, or as it rolls back). One
// outside a transaction is committed already, with nothing to wait for.
func (d *DB) trackStatus(id int64) {
	if d.tx == nil || d.track == nil {
		return
	}
	k := d.track
	k.mu.Lock()
	k.open[id]++
	k.mu.Unlock()
	var once sync.Once
	done := func() {
		once.Do(func() {
			k.mu.Lock()
			if k.open[id]--; k.open[id] <= 0 {
				delete(k.open, id)
			}
			k.cond.Broadcast()
			k.mu.Unlock()
		})
	}
	d.tx.last = append(d.tx.last, done)
	d.tx.undo = append(d.tx.undo, done)
}

// statusSettled waits until no transaction that wrote run id's status is
// still open or still running its hooks: whatever status the caller read
// before, what its commit published came first.
func (d *DB) statusSettled(id int64) {
	k := d.track
	if k == nil {
		return
	}
	k.mu.Lock()
	k.waiting[id]++
	for k.open[id] > 0 {
		k.cond.Wait()
	}
	if k.waiting[id]--; k.waiting[id] <= 0 {
		delete(k.waiting, id)
	}
	k.mu.Unlock()
}

// statusSettling: a reader waits in statusSettled for run id.
func (d *DB) statusSettling(id int64) bool {
	k := d.track
	if k == nil {
		return false
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.waiting[id] > 0
}
