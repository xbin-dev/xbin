// card.go — what the tile's card on the xbin app's mobile screens shows
// (native/card.js; docs/native.md §The control kit, D350): one small read,
// GET /card, for the person asking, and the changed signal that tells the
// app to read it again (xbin.TileChanged, D349) — only when something the
// card shows changed, at most once a second.
//
//		GET /card → {needs, needsTop: [row], running, runningTop: [row], last: row|null, answers: [row], halted}
//		row = {run, open, title, reason?, text?, at, agent?, approve?}
//
//	  - needs: what waits for the caller — GET /needs's items (the same
//	    reasons, the same rules: questions and approvals they may answer, a
//	    sign-in, a turn that stopped part-way, a failed automation of theirs, a
//	    task to review) — the count and the newest four.
//	  - running: their own conversations and automations at work now (the
//	    list's own scope: theirs, the ones they joined, unowned ones): the
//	    root, or a run below it, owes the engine work (or a coding agent below
//	    it works), and nothing in it waits for a person — the count and the
//	    four most recently active.
//	  - last: their newest conversation whose turn ended with an answer — its
//	    first words; answers: the newest four such.
//
// `open` is the address the card's row opens (#c=<id>, model/router.js):
// the run that waits — a subagent's own, where its card is — else the
// conversation. `at` is unix ms: since when it waits, when its turn began,
// when it answered. Answered under an ETag of its bytes (xbin.JSONETag): an
// unchanged card is a 304. A partitioned instance answers from the
// person's own partition, which is where their frame's calls go.
package main

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// cardTop is how many rows of each kind the card is given; cardTextMax
// bounds a row's words (a card shows one line or two of them).
const (
	cardTop     = 4
	cardTextMax = 160
)

type cardRow struct {
	Run    int64  `json:"run"`
	Open   string `json:"open"`
	Title  string `json:"title"`
	Reason string `json:"reason,omitempty"`
	Text   string `json:"text,omitempty"`
	At     int64  `json:"at"`
	Agent  string `json:"agent,omitempty"` // the coding agent that waits or works, by name
	// Approve, on an approval whose words say all of what would run: it may
	// be given from the card (needs_acts.go).
	Approve *needApprove `json:"approve,omitempty"`
}

type cardView struct {
	Needs      int       `json:"needs"`
	NeedsTop   []cardRow `json:"needsTop"`
	Running    int       `json:"running"`
	RunningTop []cardRow `json:"runningTop"`
	Last       *cardRow  `json:"last"`
	Answers    []cardRow `json:"answers"`
	Halted     bool      `json:"halted"`
}

// handleCard answers GET /card for the caller (needAny: the handler reads
// only what they may see).
func handleCard(w http.ResponseWriter, r *http.Request) {
	v, err := cardFor(callerOf(r))
	if err != nil {
		xbin.WriteError(w, 500, err.Error())
		return
	}
	_, _ = xbin.JSONETag(w, r, v)
}

// cardScope is the conversation list's own scope (handleConversations'
// default): a person's own conversations, the ones they joined and the
// unowned ones; any other caller, what it may see.
func cardScope(c who) (string, []any) {
	where, args := aclWhere(c)
	if c.kind == whoUser && c.viewedBy == "" {
		where += " AND (r.owner=? OR r.owner='' OR EXISTS (SELECT 1 FROM run_members m WHERE m.run_id=r.id AND m.user=?))"
		args = append(args, c.user, c.user)
	}
	return where, args
}

// busy are the statuses of a run that owes the engine work (db.go; the
// legacy queued and blocked included).
const cardBusy = `('running', 'awaiting', 'queued', 'blocked')`

func cardFor(c who) (cardView, error) {
	v := cardView{NeedsTop: []cardRow{}, RunningTop: []cardRow{}, Answers: []cardRow{}}
	if agent.eng != nil {
		v.Halted = agent.eng.halted()
	}
	needs, err := needsItems(c, "")
	if err != nil {
		return v, err
	}
	v.Needs = len(needs)
	for _, it := range needs {
		if len(v.NeedsTop) == cardTop {
			break
		}
		v.NeedsTop = append(v.NeedsTop, cardNeedRow(it))
	}
	where, args := cardScope(c)
	busy, err := agent.db.queryRuns(`r WHERE r.parent_id=0 AND r.origin<>'analysis' AND `+where+` AND (r.status IN `+cardBusy+`
		OR EXISTS (SELECT 1 FROM runs x WHERE x.root_id=r.id AND x.parent_id<>0 AND (x.status IN `+cardBusy+`
			OR (x.engine='harness' AND x.status IN ('running', 'waiting_input')))))
		AND NOT EXISTS (SELECT 1 FROM runs x WHERE x.root_id=r.id AND x.status='waiting_input')
		ORDER BY r.activity_ms DESC, r.id DESC LIMIT 100`, args...)
	if err != nil {
		return v, err
	}
	v.Running = len(busy)
	for _, x := range busy {
		if len(v.RunningTop) == cardTop {
			break
		}
		row := cardRow{Run: x.ID, Open: "c=" + strconv.FormatInt(x.ID, 10), Title: cardTitle(x), At: x.TurnStarted * 1000}
		if row.At == 0 {
			row.At = x.ActivityMs
		}
		if h := harnessSummaryOf(x); h != nil {
			row.Agent, _ = h["name"].(string)
		}
		v.RunningTop = append(v.RunningTop, row)
	}
	// the newest conversations at rest whose turn ended with an answer: their last words to the person
	// (a coding agent's turn: its own text) — a run's result is no answer (it holds a park's question, an error)
	last, err := agent.db.queryRuns(`r WHERE r.parent_id=0 AND r.origin<>'analysis' AND `+where+` AND r.status IN ('idle', 'done')
		AND NOT EXISTS (SELECT 1 FROM runs x WHERE x.root_id=r.id AND x.parent_id<>0 AND x.status IN `+cardBusy+`)
		ORDER BY r.activity_ms DESC, r.id DESC LIMIT 8`, args...)
	if err != nil {
		return v, err
	}
	for _, x := range last {
		text := agent.db.lastAssistant(x.ID)
		if x.Engine == engineHarness {
			if t := agent.db.harnessTurnText(x.ID); t != "(no answer)" {
				text = t
			}
		}
		if text = plainText(text); text == "" {
			continue
		}
		at := x.ActivityMs
		if at == 0 {
			at = x.Updated * 1000
		}
		v.Answers = append(v.Answers, cardRow{Run: x.ID, Open: "c=" + strconv.FormatInt(x.ID, 10), Title: cardTitle(x), Text: clip(text, cardTextMax), At: at})
		if len(v.Answers) == cardTop {
			break
		}
	}
	if len(v.Answers) > 0 {
		v.Last = &v.Answers[0]
	}
	return v, nil
}

// cardNeedRow is one /needs item as a card's row.
func cardNeedRow(it map[string]any) cardRow {
	run, _ := it["run"].(map[string]any)
	id, _ := run["id"].(int64)
	title, _ := run["title"].(string)
	row := cardRow{Run: id, Title: title, Open: "c=" + strconv.FormatInt(id, 10)}
	row.Reason, _ = it["reason"].(string)
	if sub, _ := it["subRun"].(int64); sub != 0 && sub != id {
		row.Open = "c=" + strconv.FormatInt(sub, 10) // a subagent's question: its own run, where its card is
	}
	if t, _ := it["text"].(string); t != "" {
		row.Text = clip(t, cardTextMax)
	}
	row.Approve, _ = it["approve"].(*needApprove)
	row.At, _ = it["since"].(int64)
	if row.At == 0 {
		row.At, _ = run["activityMs"].(int64)
	}
	if h, ok := it["harness"].(map[string]any); ok {
		row.Agent, _ = h["name"].(string)
	}
	if row.Title == "" {
		row.Title = "Untitled conversation"
	}
	return row
}

func cardTitle(r *Run) string {
	if r.Title != "" {
		return r.Title
	}
	return "Untitled conversation"
}

// --- the changed signal ----------------------------------------------------------------

// cardSignal tells xbind — and through it the app — that the card may
// show something else now (POST /tile-changed, keys ["card"]): a
// conversation's state, title or what waits in it changed, one was made
// or went, a person's own state of one (read, pinned) changed. Never for
// a message's words or a step: those are no part of the card. At most one
// call a second (xbind merges them too), and a call after every change: one
// due now goes at once, and what changes after it went waits for the next,
// a gap after it. Best effort — an xbind before D349 answers 404, which
// changes nothing.
type cardSignal struct {
	send  func(ctx context.Context, keys ...string) error // nil: off (tests, a workspace agent)
	gap   time.Duration                                   // the least time between two calls
	after func(time.Duration, func()) func() bool         // schedules a call, gives its stop: nil is time.AfterFunc (a test drives its own clock)
	now   func() time.Time                                // nil is time.Now

	mu      sync.Mutex
	seen    map[int64]string // a conversation → what the card last saw of it
	pending func() bool      // the scheduled call's stop (nil: none)
	last    time.Time
	sent    int // calls made (tests)
}

func newCardSignal(send func(ctx context.Context, keys ...string) error) *cardSignal {
	return &cardSignal{send: send, gap: time.Second, seen: map[int64]string{}}
}

// event is the hub's hook (eventHub.card): every event it publishes.
func (s *cardSignal) event(ev *Event) {
	if s == nil {
		return
	}
	switch ev.Type {
	case evUState, evRevoked:
		s.poke()
	case evRun:
		if ev.Run != ev.Root {
			return // a run below a conversation: its root's summary says what the card needs (followTreeWait)
		}
		d, _ := ev.Data.(map[string]any)
		if d == nil {
			return
		}
		mark := cardMark(d)
		s.mu.Lock()
		was, ok := s.seen[ev.Root]
		if mark == "" {
			delete(s.seen, ev.Root)
		} else {
			s.seen[ev.Root] = mark
		}
		s.mu.Unlock()
		if !ok || was != mark {
			s.poke()
		}
	}
}

// cardMark is what of a conversation's summary the card shows ("": it went).
func cardMark(d map[string]any) string {
	if del, _ := d["deleted"].(bool); del {
		return ""
	}
	kids := ""
	if k, ok := d["kids"].(map[string]int); ok {
		kids = fmt.Sprint(k["harness"], "/", k["waiting"])
	}
	return fmt.Sprint(d["status"], "\x00", d["title"], "\x00", d["waiting"], "\x00", d["unfinished"] != nil, "\x00", kids,
		"\x00", d["visibility"], "\x00", d["owner"])
}

func (s *cardSignal) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// poke schedules a call: now, or a second after the last one.
func (s *cardSignal) poke() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.send == nil || s.pending != nil {
		return
	}
	wait := s.last.Add(s.gap).Sub(s.clock())
	if wait < 0 {
		wait = 0
	}
	if s.after != nil {
		s.pending = s.after(wait, s.fire)
	} else {
		s.pending = time.AfterFunc(wait, s.fire).Stop
	}
}

func (s *cardSignal) fire() {
	s.mu.Lock()
	s.pending = nil
	s.last = s.clock()
	s.sent++
	send := s.send
	s.mu.Unlock()
	if send == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = send(ctx, "card")
}

// stop: no more calls (a test's end).
func (s *cardSignal) stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.send = nil
	if s.pending != nil {
		s.pending()
		s.pending = nil
	}
}
