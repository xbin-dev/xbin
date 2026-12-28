package push

// trail.go — what became of each notification's push (D391,
// docs/protocol/devices.md §The trail). A notification can be dropped at
// many points between a sender and a lock screen; each of them sets the
// notification's trail — a state, one code, xbind's sentence, the
// registrations it was handed to and accepted for — in three places:
//
//   - the person's own row (inbox.Row.Push): born with it in the row's own
//     write when the sender knew it then (its gate: push off, no phone… or
//     on its way); the relay's answers and an alert taken back land later,
//     gathered per person (trailWriter: one write a window, however many
//     rows changed in it);
//   - the person's push log: the last 200 notifications, newest first, each
//     with its registrations' results — kept in push.json with the rest of
//     the push state (written with it, or once 30 s after it changed, never
//     per notification: store.touchLocked);
//   - each registration: its last try, result and words, and its counts.
//
// Content-free throughout: ids, kinds, sources, codes, times — never a title
// or a body. A sender learns nothing of it (POST /notify answers as before);
// only the person reads it (GET /push/status, their rows), and an admin sees
// the registrations' failures (GET /push/config errors: user, device,
// code, words).

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/inbox"
	"github.com/xbin-dev/xbin/internal/util"
)

const (
	maxLog      = 200              // a person's log
	statusLog   = 50               // what GET /push/status lists of it
	maxErrors   = 20               // GET /push/config's errors
	stateEvery  = 30 * time.Second // the push state's writes for the log and the counters
	trailWindow = 2 * time.Second  // a person's later trail changes gather this long before their rows are written
	resultOK    = "ok"
)

// devResult is one registration's result for one notification.
type devResult struct {
	DeviceID string `json:"deviceId"`
	Result   string `json:"result"` // ok | a code (inbox.Why*)
	Words    string `json:"words"`
	At       int64  `json:"at"`
	handed   bool   // posted to the relay (not skipped before it)
}

// logEntry is one notification in its person's log.
type logEntry struct {
	ID      string      `json:"id"`
	At      int64       `json:"at"`
	Row     string      `json:"row,omitempty"`
	Kind    string      `json:"kind"`
	Source  string      `json:"source"`
	Push    inbox.Push  `json:"push"`
	Devices []devResult `json:"devices,omitempty"`

	// in memory: the registrations its fan-out posts to, whether it ran,
	// what the skipped ones say, and who waits for it to settle (every
	// posted registration answered: POST /push/test)
	expect  int
	fanned  bool
	logged  bool
	settled chan struct{}
	done    bool
}

func (e *logEntry) copy() logEntry {
	c := *e
	c.Devices = slices.Clone(e.Devices)
	if e.Push.Cleared != nil {
		x := *e.Push.Cleared
		c.Push.Cleared = &x
	}
	c.settled = nil
	return c
}

// settle recomputes e's trail from its registrations' results once its
// fan-out ran; true when the trail changed.
func (e *logEntry) settle(now int64) bool {
	if !e.fanned {
		return false
	}
	ok, answered := 0, 0
	var fails []devResult
	for _, d := range e.Devices {
		if !d.handed {
			continue
		}
		answered++
		if d.Result == resultOK {
			ok++
		} else {
			fails = append(fails, d)
		}
	}
	var t inbox.Push
	switch {
	case ok > 0:
		t = inbox.Push{State: inbox.PushPushed, Words: inbox.PushedWords(ok), Devices: e.expect, Delivered: ok}
	case answered < e.expect:
		t = inbox.PendingPush(e.expect, now)
	case e.expect > 0:
		f := worstFail(fails)
		t = inbox.Push{State: inbox.PushFailed, Why: f.Result, Words: f.Words, Devices: e.expect}
	default: // nothing was handed over: what the skipped registrations say
		why := inbox.WhyStale
		for _, d := range e.Devices {
			why = d.Result
		}
		t = inbox.NonePush(why, now)
	}
	if answered >= e.expect && !e.done {
		e.done = true
		if e.settled != nil {
			close(e.settled)
		}
	}
	t.At, t.Cleared = now, e.Push.Cleared
	if t.Same(&e.Push) {
		return false
	}
	e.Push = t
	return true
}

// failOrder: which of several registrations' failures a failed trail says.
var failOrder = []string{inbox.WhyApple, inbox.WhyGone, inbox.WhyRelay, inbox.WhyStale, inbox.WhyQueue}

func worstFail(fails []devResult) devResult {
	best := fails[0]
	rank := func(c string) int {
		if i := slices.Index(failOrder, c); i >= 0 {
			return i
		}
		return len(failOrder)
	}
	for _, f := range fails[1:] {
		if rank(f.Result) < rank(best.Result) {
			best = f
		}
	}
	return best
}

// trailRef names one notification's trail: its person, its log entry, its
// row ("" none).
type trailRef struct {
	user, id, row, source string
	settled               chan struct{} // closed once every registration answered (asked for: POST /push/test)
}

// pushError is one of GET /push/config's errors: a registration's failure
// (or a full queue), without anything of the notification.
type pushError struct {
	At       int64  `json:"at"`
	User     string `json:"user"`
	DeviceID string `json:"deviceId,omitempty"`
	Code     string `json:"code"`
	Words    string `json:"words"`
}

// ---- the store's side: the log and the registrations' counters (under s.mu) ----

// touchLocked marks the log or the counters changed: they ride the next
// write of the state, or one stateEvery after this (never one per
// notification).
func (s *store) touchLocked() {
	s.dirty = true
	if s.flushStop == nil && s.after != nil {
		s.flushStop = s.after(stateEvery, s.flush)
	}
}

// flush writes the state when the log or the counters changed since the
// last write.
func (s *store) flush() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.flushStop = nil
	if s.dirty {
		_ = s.saveLocked()
	}
}

// flushNow is flush at once (Close).
func (s *store) flushNow() {
	s.mu.Lock()
	if s.flushStop != nil {
		s.flushStop()
	}
	s.mu.Unlock()
	s.flush()
}

func (s *store) entryLocked(user, id string) *logEntry {
	for _, e := range s.st.Log[user] {
		if e.ID == id {
			return e
		}
	}
	return nil
}

// logStart puts e first in user's log (the oldest past maxLog go).
func (s *store) logStart(user string, e *logEntry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.st.Log == nil {
		s.st.Log = map[string][]*logEntry{}
	}
	l := append([]*logEntry{e}, s.st.Log[user]...)
	if len(l) > maxLog {
		l = l[:maxLog]
	}
	s.st.Log[user] = l
	s.touchLocked()
}

// logEdit runs fn on ref's entry; it answers the entry's trail after, and
// whether it changed.
func (s *store) logEdit(ref *trailRef, fn func(e *logEntry) bool) (inbox.Push, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.entryLocked(ref.user, ref.id)
	if e == nil {
		return inbox.Push{}, false
	}
	changed := fn(e)
	if changed {
		s.touchLocked()
	}
	return e.Push, changed
}

// markTry records a registration's result: its last try, result and words,
// and its counts.
func (s *store) markTry(user, deviceID string, r devResult) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.st.Devices {
		if x.User == user && x.DeviceID == deviceID {
			x.LastTry, x.LastResult, x.LastWords = r.At, r.Result, r.Words
			if r.Result == resultOK {
				x.Sent++
			} else {
				x.Failed++
			}
			s.touchLocked()
		}
	}
}

// logOf is the newest n of user's log, copied.
func (s *store) logOf(user string, n int) []logEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []logEntry{}
	for _, e := range s.st.Log[user] {
		if len(out) == n {
			break
		}
		out = append(out, e.copy())
	}
	return out
}

// trailOfRow is the trail of user's notification whose row is id (nil when
// the log no longer holds it).
func (s *store) trailOfRow(user, id string) *inbox.Push {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.st.Log[user] {
		if e.Row == id {
			c := e.copy()
			return &c.Push
		}
	}
	return nil
}

// entry is ref's entry, copied.
func (s *store) entry(ref *trailRef) (logEntry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := s.entryLocked(ref.user, ref.id); e != nil {
		return e.copy(), true
	}
	return logEntry{}, false
}

// ---- the Service's side ----

// gate is what a push of kind to user would be before any budget: why it
// can't go (push off, no registration, none taking the kind, every one
// needing a new handle), or on its way to the registrations that take it.
func (s *Service) gate(user, kind string) inbox.Push {
	now := s.o.Now().Unix()
	if !s.Enabled() {
		return inbox.NonePush(inbox.WhyOff, now)
	}
	devs := s.devices(user)
	if len(devs) == 0 {
		return inbox.NonePush(inbox.WhyNoDevice, now)
	}
	e, takers, fresh := s.currentEpoch(), 0, 0
	for _, d := range devs {
		if kindAllowed(d.Kinds, kind) {
			takers++
			if !d.stale(e) {
				fresh++
			}
		}
	}
	switch {
	case takers == 0:
		return inbox.NonePush(inbox.WhyKinds, now)
	case fresh == 0:
		return inbox.NonePush(inbox.WhyStale, now)
	}
	return inbox.PendingPush(fresh, now)
}

// AgentBorn is the trail a workspace agent's row is born with (the server
// writes it: delegatepush.go): its gate — held until the agent's turn ends
// when turn says the thing waits to be announced (D383).
func (s *Service) AgentBorn(user, kind string, turn bool) *inbox.Push {
	if s == nil {
		return nil
	}
	g := s.gate(user, kind)
	if turn && g.State == inbox.PushPending {
		g = inbox.TurnPush(g.Devices, g.At)
	}
	return &g
}

// AgentHeld says what became of a workspace agent's notification the
// server held back or dropped before the push plane saw it: turn (held
// until its agent's turn ends), budget (past the server's budget for the
// person: one summary goes later), resolved (it stopped waiting while held
// for the turn: it is never sent). row is its inbox row (nil: none, the log
// alone).
func (s *Service) AgentHeld(user string, row *inbox.Result, kind, why string) {
	if s == nil || user == "" {
		return
	}
	rowID := ""
	if row != nil && row.Stored {
		rowID = row.ID
	}
	now := s.o.Now().Unix()
	var t inbox.Push
	switch why {
	case inbox.WhyTurn:
		if t = s.gate(user, kind); t.State == inbox.PushPending {
			t = inbox.TurnPush(t.Devices, now)
		}
	case inbox.WhyBudget, inbox.WhyResolved:
		t = inbox.NonePush(why, now)
	default:
		return
	}
	s.trailFor(user, rowID, kind, inbox.SenderWSAgent, t)
}

// trailFor goes on with the trail of user's row in the log, or starts one
// (its row then written): a workspace agent's notification held, then sent,
// is one entry.
func (s *Service) trailFor(user, row, kind, source string, t inbox.Push) *trailRef {
	if row != "" {
		s.st.mu.Lock()
		var ref *trailRef
		for _, e := range s.st.st.Log[user] {
			if e.Row == row {
				ref = &trailRef{user: user, id: e.ID, row: row, source: source}
				break
			}
		}
		s.st.mu.Unlock()
		if ref != nil {
			s.trailSet(ref, t)
			return ref
		}
	}
	return s.trailStart(user, row, kind, source, t, true, false)
}

// trailMuted puts a notification of source that has no row — the person
// turned the source off, or muted it on an xbind without the inbox — in
// their log as muted. A run of them from one source is one entry (its
// time the newest's): a muted tile can't push the rest of the log out.
func (s *Service) trailMuted(user, kind, source string) {
	t := inbox.NonePush(inbox.WhyMuted, s.o.Now().Unix())
	s.st.mu.Lock()
	if l := s.st.st.Log[user]; len(l) > 0 && l[0].Row == "" && l[0].Source == source && l[0].Push.Why == inbox.WhyMuted {
		l[0].At, l[0].Push.At, l[0].Kind = t.At, t.At, kind
		s.st.touchLocked()
		s.st.mu.Unlock()
		return
	}
	s.st.mu.Unlock()
	s.trailStart(user, "", kind, source, t, false, false)
}

// logShown is the newest n of user's log as it reads now (inbox.Push.Shown:
// a pending trail past pendingFor was cut off by a restart).
func (s *Service) logShown(user string, n int) []logEntry {
	l, now := s.st.logOf(user, n), s.o.Now().Unix()
	for i := range l {
		l[i].Push = *l[i].Push.Shown(now, int64(pendingFor/time.Second))
	}
	return l
}

// rowTrail is the trail a note's row was born with, else — with no row
// (no inbox, or it failed) — gate, or why for one held back.
func rowTrail(res inbox.Result, gate inbox.Push, why string, now int64) inbox.Push {
	switch {
	case res.Trail != nil:
		return *res.Trail
	case why != "":
		return inbox.NonePush(why, now)
	}
	return gate
}

var logIDs struct {
	mu sync.Mutex
	n  uint64
}

func newLogID() string {
	logIDs.mu.Lock()
	logIDs.n++
	n := logIDs.n
	logIDs.mu.Unlock()
	return "t_" + util.RandomToken(6) + strconv.FormatUint(n%1000, 36)
}

// trailStart records a notification in its person's log with trail t (its
// row's, when it has one: writeRow false) and answers its handle; wait asks
// for its settled channel.
func (s *Service) trailStart(user, row, kind, source string, t inbox.Push, writeRow, wait bool) *trailRef {
	ref := &trailRef{user: user, id: newLogID(), row: row, source: source}
	e := &logEntry{ID: ref.id, At: t.At, Row: row, Kind: kind, Source: source, Push: t}
	if wait {
		ref.settled = make(chan struct{})
		e.settled = ref.settled
		if t.State != inbox.PushPending {
			e.done = true
			close(e.settled)
		}
	}
	s.st.logStart(user, e)
	s.trailSaid(ref, t)
	if writeRow && row != "" {
		s.tw.put(user, row, nil)
	}
	return ref
}

// trailSet sets ref's trail outright (held back before the sender: a
// budget, the queue; or by the sender before any registration).
func (s *Service) trailSet(ref *trailRef, t inbox.Push) {
	if ref == nil {
		return
	}
	got, changed := s.st.logEdit(ref, func(e *logEntry) bool {
		t.Cleared = e.Push.Cleared
		if t.Same(&e.Push) {
			return false
		}
		e.Push = t
		if !e.done && e.settled != nil && t.State != inbox.PushPending {
			e.done = true
			close(e.settled)
		}
		return true
	})
	if changed {
		s.trailChanged(ref, got)
	}
}

// trailFanOut says the sender hands ref's notification to expect
// registrations; skipped are those it could not even be sealed for.
func (s *Service) trailFanOut(ref *trailRef, expect int, skipped []devResult) {
	if ref == nil {
		return
	}
	now := s.o.Now().Unix()
	for _, d := range skipped {
		s.st.markTry(ref.user, d.DeviceID, d)
		s.noteError(ref.user, d)
	}
	t, changed := s.st.logEdit(ref, func(e *logEntry) bool {
		e.fanned, e.expect = true, expect
		e.Devices = append(e.Devices, skipped...)
		return e.settle(now) || len(skipped) > 0
	})
	if changed {
		s.trailChanged(ref, t)
	}
}

// trailDevice records one registration's final answer for ref's
// notification.
func (s *Service) trailDevice(ref *trailRef, deviceID, result, detail string) {
	if ref == nil {
		return
	}
	now := s.o.Now().Unix()
	d := devResult{DeviceID: deviceID, Result: result, Words: deviceWords(result, detail), At: now, handed: true}
	s.st.markTry(ref.user, deviceID, d)
	s.noteError(ref.user, d)
	t, changed := s.st.logEdit(ref, func(e *logEntry) bool {
		e.Devices = append(e.Devices, d)
		e.settle(now)
		return true
	})
	if changed {
		s.trailChanged(ref, t)
	}
}

// trailCleared marks user's rows ids — their alerts taken back from the
// phones (an inbox.clear the relay took) — by via (id → who changed the
// row).
func (s *Service) trailCleared(user string, ids []string, via map[string]string) {
	now := s.o.Now().Unix()
	for _, id := range ids {
		c := &inbox.PushCleared{At: now, Via: via[id], Words: inbox.ClearedWords(via[id])}
		s.st.mu.Lock()
		for _, e := range s.st.st.Log[user] {
			if e.Row == id && e.Push.Cleared == nil {
				x := *c
				e.Push.Cleared = &x
				s.st.touchLocked()
			}
		}
		s.st.mu.Unlock()
		s.tw.put(user, id, c)
		if s.onTrail != nil {
			s.onTrail(user, id, inbox.Push{Cleared: c})
		}
	}
}

// trailChanged is what follows a change of ref's trail: its row's write
// (gathered), and the Debug line of a none or a failed.
func (s *Service) trailChanged(ref *trailRef, t inbox.Push) {
	if ref.row != "" {
		s.tw.put(ref.user, ref.row, nil)
	}
	s.trailSaid(ref, t)
	if s.onTrail != nil {
		s.onTrail(ref.user, ref.id, t)
	}
}

// trailSaid logs a none or a failed once at Debug: its code, the person and
// the source — never anything the notification says.
func (s *Service) trailSaid(ref *trailRef, t inbox.Push) {
	if t.State != inbox.PushNone && t.State != inbox.PushFailed {
		return
	}
	first := false
	s.st.logEdit(ref, func(e *logEntry) bool {
		first = !e.logged
		e.logged = true
		return false
	})
	if first {
		s.o.Log.Debug("push: a notification did not reach a phone", "state", t.State, "code", t.Why, "user", ref.user, "source", ref.source)
	}
}

// noteError keeps a registration's failure for the admin (GET /push/config
// errors): the person, the device, the code, the words.
func (s *Service) noteError(user string, d devResult) {
	if d.Result == resultOK {
		return
	}
	s.emu.Lock()
	defer s.emu.Unlock()
	s.errs = append([]pushError{{At: d.At, User: user, DeviceID: d.DeviceID, Code: d.Result, Words: d.Words}}, s.errs...)
	if len(s.errs) > maxErrors {
		s.errs = s.errs[:maxErrors]
	}
}

func (s *Service) errors() []pushError {
	s.emu.Lock()
	defer s.emu.Unlock()
	return append([]pushError{}, s.errs...)
}

// detailRe is what of a relay's code or Apple's reason a sentence carries.
var detailRe = regexp.MustCompile(`[^A-Za-z0-9_.: -]+`)

func cleanDetail(s string) string {
	s = detailRe.ReplaceAllString(s, "")
	return s[:min(len(s), 64)]
}

// deviceWords is a registration's result in words.
func deviceWords(result, detail string) string {
	switch result {
	case resultOK:
		return inbox.DeviceOKWords
	case inbox.PushPending:
		return inbox.NoAnswerWords
	}
	return inbox.PushWords(result, cleanDetail(detail))
}

// ---- the rows' later trail changes, gathered per person ----

// trailWriter writes a person's rows whose trail changed after they were
// made, at most once a trailWindow: the first change opens the window, the
// rows it gathered are written in one transaction at its end, with the
// trail the log holds then.
type trailWriter struct {
	s      *Service
	mu     sync.Mutex
	rows   map[string]map[string]*inbox.PushCleared // person → row → its alert taken back (nil: not)
	timers map[string]func() bool
	closed bool
	after  func(time.Duration, func()) func() bool
}

func newTrailWriter(s *Service) *trailWriter {
	return &trailWriter{s: s, rows: map[string]map[string]*inbox.PushCleared{}, timers: map[string]func() bool{},
		after: func(d time.Duration, f func()) func() bool { return time.AfterFunc(d, f).Stop }}
}

// put says user's row id changed (cleared: its alert was taken back).
func (w *trailWriter) put(user, id string, cleared *inbox.PushCleared) {
	if w.s.o.Inbox == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return
	}
	m := w.rows[user]
	if m == nil {
		m = map[string]*inbox.PushCleared{}
		w.rows[user] = m
	}
	if cleared != nil || m[id] == nil {
		m[id] = cleared
	}
	if w.timers[user] == nil {
		w.timers[user] = w.after(trailWindow, func() { w.flush(user) })
	}
}

// flush writes what user's window gathered.
func (w *trailWriter) flush(user string) {
	w.mu.Lock()
	m := w.rows[user]
	delete(w.rows, user)
	delete(w.timers, user)
	w.mu.Unlock()
	if len(m) == 0 {
		return
	}
	ch := make([]inbox.PushChange, 0, len(m))
	for id, cl := range m {
		ch = append(ch, inbox.PushChange{ID: id, Push: w.s.st.trailOfRow(user, id), Cleared: cl})
	}
	slices.SortFunc(ch, func(a, b inbox.PushChange) int { return strings.Compare(a.ID, b.ID) })
	if _, err := w.s.o.Inbox.SetPush(user, ch); err != nil {
		w.s.o.Log.Warn("inbox: a push trail could not be written", "user", user, "err", err)
	}
}

// close writes what every window gathered, now (Close: before the inbox
// closes).
func (w *trailWriter) close() {
	w.mu.Lock()
	w.closed = true
	var users []string
	for u, stop := range w.timers {
		stop()
		users = append(users, u)
	}
	w.mu.Unlock()
	for _, u := range users {
		w.flush(u)
	}
}

// spend charges lim's bucket key the posts a note makes (a relay post per
// registration) and hands it to the sender: over the budget it is dropped
// (counted limited), and so with a full queue — each said in its trail.
// A quiet one spends only from the half of it nothing else needs.
func (s *Service) spend(n note, lim *limiter, key string, posts int) bool {
	if ok, _ := lim.allowFor(key, posts, n.row.quiet()); !ok {
		s.snd.limited.Add(1)
		s.trailSet(n.trail, inbox.NonePush(inbox.WhyBudget, s.o.Now().Unix()))
		return false
	}
	return s.handOver(n)
}

// handOver queues n for the sender; a full queue drops it, said in its
// trail and among the admin's errors.
func (s *Service) handOver(n note) bool {
	if s.enqueue(n) {
		return true
	}
	t := inbox.NonePush(inbox.WhyQueue, s.o.Now().Unix())
	s.trailSet(n.trail, t)
	s.noteError(n.user, devResult{Result: inbox.WhyQueue, Words: t.Words, At: t.At})
	return false
}
