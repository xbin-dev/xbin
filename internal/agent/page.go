package agent

// PAGES of a session's log (D130): a client that opens a long conversation
// asks for its tail and for older pages as the reader scrolls
// (`GET …/events?before=&limit=`), instead of replaying the whole ring.
//
// A page is folded on its own — the clients' folds (web/agent-fold.js, the
// app's) build one card per tool call, message run, permission request and
// so on, and later events update the card they belong to. So a page may
// only start where no card begun before it is touched after it: a SAFE CUT.
// safeCuts mirrors the fold's bookkeeping to find them — which event opened
// the card each later event lands on (for a tool call: the tool record's id
// rule, sdk/acp's ToolRecords) — and treats what can still change as
// open to the end of the log: the message or thought being written, a tool
// call of the running turn not finished yet, an unanswered request, the
// running turn's plan, and the snapshots the daemon has yet to report
// (Open). Folding the pages one by one, each after its predecessor's
// state header, gives exactly the blocks of folding the whole log.

import (
	"encoding/json"
	"net/url"
	"strconv"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// EvReplayed is never logged: when a resumed session's replay (session/load)
// is over, the live hub carries one `replayed` event instead of every
// replayed entry — clients re-read the tail (docs/protocol.md).
const EvReplayed = "replayed"

// evFilesChanged is internal/term's snapshot diff event, as the fold reads it.
const evFilesChanged = acp.EvFilesChanged

// DefaultPageLimit and MaxPageLimit bound a page's event count;
// MinPageBytes and MaxPageBytes what a client may bound its weight to.
const (
	DefaultPageLimit = 200
	MaxPageLimit     = 5000
	MinPageBytes     = 16 << 10
	MaxPageBytes     = 8 << 20
)

// PageAsk is what a page read asks for: the events before seq Before (0:
// the tail), at most about Limit of them (0: the default) and, with Bytes,
// at most about that many bytes of them, as they are sent — with Refs, their
// pictures by reference (refs.go).
type PageAsk struct {
	Before uint64
	Limit  int
	Bytes  int
	Refs   bool
}

// Page is one page of a log: events[lo:hi], oldest first, cut at a safe
// boundary (docs/protocol.md §Agent session events → Pages).
type Page struct {
	Events     []Event `json:"events"`
	HasOlder   bool    `json:"hasOlder"`   // the ring (or the kept log, journal.go) holds events before this page
	NextBefore uint64  `json:"nextBefore"` // before= for the next older page (the page's first seq; 0 when none)
	Truncated  bool    `json:"truncated"`  // the oldest page, and events before it are not there
	// TruncatedBy says why, with Truncated: "ring" — the ring's limit, and
	// nothing kept them (an entry an older xbind saved, a session whose
	// journal started late); "cap" — the kept log passed its limit and its
	// oldest part went; "reader" — they are kept, for the session's person
	// alone (an admin's pass, someone viewing as them); "disk" — the disk
	// refused them. Absent from an xbind before the kept log: "ring".
	TruncatedBy string    `json:"truncatedBy,omitempty"`
	Next        uint64    `json:"next"` // the page's newest seq (the tail page: the follow cursor)
	Last        uint64    `json:"last"` // the log's newest seq
	State       PageState `json:"state"`
}

// Why a page is truncated (Page.TruncatedBy).
const (
	CutRing   = "ring"
	CutCap    = "cap"
	CutReader = "reader"
	CutDisk   = "disk"
)

// PageState is what a fold needs besides the page's own events: the status
// digest and the last turn's usage and number as of the page's first event,
// and — on the tail page of a live session — the requests waiting now.
type PageState struct {
	// Status is a status event's data: the last status before the page, with
	// status, detail, currentMode, why, options, modes and commands each taken
	// from the latest earlier status that carried it (the fold's digest). A
	// client folds it first, as a status event, then the page.
	Status       json.RawMessage `json:"status,omitempty"`
	Usage        json.RawMessage `json:"usage,omitempty"` // the last turn.end's usage before the page
	Turn         uint64          `json:"turn"`            // the last turn number ended before the page
	Permissions  []Pending       `json:"permissions,omitempty"`
	Elicitations []Elicitation   `json:"elicitations,omitempty"`
	// LLM is who serves the session's model calls now — "connector" or
	// "own" — on the tail page of a live session the workspace's LLM
	// connector is offered to (term's llmhook.go, D226); "" otherwise.
	LLM string `json:"llm,omitempty"`
	// LLMOffered, with LLM "connector": the connector is offered to the CLI
	// as its default, not held (term's SessionInfo.LLMOffered).
	LLMOffered bool `json:"llmOffered,omitempty"`
	// Signin is what the session signs in with now (term's SessionInfo
	// .Signin, D230: {source, id?, name?, why?}) on the tail page of a live
	// session, once its sandbox settled it; nil otherwise.
	Signin any `json:"signin,omitempty"`
	// Queue is the messages held for the running turn's end now (the tail
	// page of a live session; term's queue, D197): the items a `queue`
	// event carries. A client takes it before the page's events, whose
	// queue events (newer) override it.
	Queue json.RawMessage `json:"queue,omitempty"`
	// Restart is the restart that waits for the running turn's end (the tail
	// page of a live session; term's restartwish.go): a `restart` event's
	// `waits`, and taken as Queue is.
	Restart any `json:"restart,omitempty"`
}

// Open names what may still touch the log's cards: the tool calls and turns
// whose files.changed snapshot the daemon has not reported yet.
type Open struct {
	Tools map[string]bool
	Turns map[uint64]bool
}

// evMeta is what the cut finder reads of an event (parsed once per event).
type evMeta struct {
	typ, id, parent, pid, eid, role, mid, status, toolCallID string
	turn                                                     uint64
	hasTurn, attach, subagent                                bool
	ref                                                      json.RawMessage // its data with the pictures by reference; nil: as it is (refs.go)
}

func metaOf(e Event) evMeta {
	m := evMeta{typ: e.Type, ref: refData(e)}
	if m.ref != nil { // the same but for the pictures: less to read
		e.Data = m.ref
	}
	switch e.Type {
	case EvMessageDelta, EvThoughtDelta, EvToolCall, EvToolUpdate, evFilesChanged, EvPermissionRequest,
		EvPermissionResolved, EvElicitRequest, EvElicitResolved, EvTurnEnd:
	default:
		return m
	}
	var d struct {
		ID          string          `json:"id"`
		Parent      string          `json:"parent"`
		PID         json.RawMessage `json:"pid"`
		EID         json.RawMessage `json:"eid"`
		Role        string          `json:"role"`
		MessageID   string          `json:"messageId"`
		Status      string          `json:"status"`
		ToolCallID  string          `json:"toolCallId"`
		Turn        *float64        `json:"turn"`
		Attachments json.RawMessage `json:"attachments"`
		Subagent    bool            `json:"subagent"`
	}
	_ = json.Unmarshal(e.Data, &d)
	m.id, m.parent, m.role, m.mid, m.status, m.toolCallID, m.subagent = d.ID, d.Parent, d.Role, d.MessageID, d.Status, d.ToolCallID, d.Subagent
	m.pid, m.eid = string(d.PID), string(d.EID) // raw: the fold keys its maps by the value as sent
	if m.role == "" {
		m.role = "agent"
	}
	m.attach = len(d.Attachments) > 0 && string(d.Attachments) != "null"
	if d.Turn != nil && *d.Turn > 0 {
		m.turn, m.hasTurn = uint64(*d.Turn), true
	}
	return m
}

func metasOf(evs []Event) []evMeta {
	ms := make([]evMeta, len(evs))
	for i, e := range evs {
		ms[i] = metaOf(e)
	}
	return ms
}

// safeCuts reports for every i in [0, len(ms)] whether a page may start at
// event i: no card opened before i is touched at or after i (nor may be,
// per open). safe[0] is true; safe[len] is false while anything is open.
func safeCuts(ms []evMeta, open Open) []bool { return safeCutsFrom(ms, open, false) }

// safeCutsFrom is safeCuts of a window that starts in the middle of a log
// when mid is true (the ring after its trim, a kept log's segments): what
// came before ms[0] is unknown, so an event that may touch a card from
// there — an update of a call the window never saw, an answer to a request
// it never saw, the first event after a message or thought that may have
// been running, a plan before the window's first turn end, a snapshot of
// a call or turn it never saw — makes every cut up to it unsafe, and
// safe[0] is false. Its cuts are a subset of the whole log's.
func safeCutsFrom(ms []evMeta, open Open, mid bool) []bool {
	n := len(ms)
	ext := make([]int, n) // ext[a]: the last event that touches the card event a opened
	for i := range ext {
		ext[i] = i
	}
	pre := -1 // mid: the last event that may touch a card opened before the window
	prior := func(j int) {
		if mid && j > pre {
			pre = j
		}
	}
	fresh, planFresh := mid, mid // mid: nothing but statuses seen yet; no turn end seen yet
	up := map[int]int{}          // a subagent's nested call → the subagent call (its card holds it)
	touch := func(a, j int) {
		for a >= 0 {
			if j > ext[a] {
				ext[a] = j
			}
			p, ok := up[a]
			if !ok {
				return
			}
			a = p
		}
	}
	type cur struct {
		idx          int
		thought      bool
		role, mid    string
		files, ended bool
	}
	var c *cur // the main thread's current message or thought
	// which call an id names now — the tool record's rule (an id used again
	// once its call is over, or in a later turn, is a new call) — and the
	// event that opened each call's card
	var recs acp.ToolRecords
	card := map[*acp.ToolEntry]int{}
	cardOf := func(id string) (int, bool) {
		if e := recs.Newest(id); e != nil && id != "" {
			return card[e], true
		}
		return 0, false
	}
	sub := map[int]bool{}
	perms, asks := map[string]int{}, map[string]int{}
	answered := map[int]bool{}
	turnEnds := map[uint64]int{}
	plan, lastEnd := -1, -1
	for j, m := range ms {
		if fresh && m.typ != EvStatus && m.typ != evFilesChanged {
			prior(j) // it may join, or end, a message or thought running before the window
			fresh = false
		}
		if m.typ != EvThoughtDelta && m.typ != EvStatus && m.typ != evFilesChanged && c != nil && c.thought && !c.ended {
			touch(c.idx, j) // anything else ends a thought: its duration
			c.ended = true
		}
		if m.parent != "" {
			if _, ok := cardOf(m.parent); !ok {
				prior(j) // under a call the window never saw
			}
		}
		switch m.typ {
		case EvMessageDelta, EvThoughtDelta:
			if b, ok := cardOf(m.parent); ok && sub[b] {
				touch(b, j) // a subagent's text lives in its call's card
				continue
			}
			thought := m.typ == EvThoughtDelta
			switch {
			case thought && c != nil && c.thought:
				touch(c.idx, j)
			case !thought && c != nil && !c.thought && c.role == m.role && c.mid == m.mid && !c.files && !m.attach:
				touch(c.idx, j)
			default:
				c = &cur{idx: j, thought: thought, role: m.role, mid: m.mid, files: m.attach}
			}
		case EvToolCall, EvToolUpdate:
			prev := recs.Newest(m.id)
			if prev == nil && m.typ == EvToolUpdate {
				prior(j) // an update of a call begun before the window
			}
			e, isNew := recs.Observe(m.typ, m.id, m.status)
			if e == nil { // names no call: no card
				c = nil
				continue
			}
			t := card[e]
			box := -1
			if b, ok := cardOf(m.parent); ok && sub[b] && (isNew || b != t) {
				box = b
			}
			if box >= 0 {
				touch(box, j)
			} else {
				c = nil
			}
			if isNew {
				t = j
				card[e] = j
				if box >= 0 {
					up[j] = box
				}
				if prev != nil && prev.Turn == e.Turn {
					// the id again in one turn, its earlier call over: a fold
					// from before the shared rule merged the two into the
					// earlier card — no cut between them (a client's fold may
					// be older than this daemon)
					touch(card[prev], j)
				}
			} else {
				touch(t, j)
			}
			if m.subagent {
				sub[t] = true
			}
		case evFilesChanged:
			if m.toolCallID != "" {
				if t, ok := cardOf(m.toolCallID); ok { // the newest call of the id: its turn may be over
					touch(t, j)
				} else {
					prior(j)
				}
			} else if k, ok := turnEnds[m.turn]; ok && m.hasTurn {
				touch(k, j) // the turn's changes card goes before its end marker
			} else if m.hasTurn {
				prior(j)
			}
		case EvPlan:
			c = nil
			if plan < 0 {
				if planFresh {
					prior(j) // the turn's plan may have begun before the window
				}
				plan = j
			} else {
				touch(plan, j)
			}
		case EvPermissionRequest:
			c = nil
			perms[m.pid] = j
		case EvElicitRequest:
			c = nil
			asks[m.eid] = j
		case EvPermissionResolved:
			if a, ok := perms[m.pid]; ok {
				touch(a, j)
				answered[a] = true
			} else {
				prior(j)
			}
		case EvElicitResolved:
			if a, ok := asks[m.eid]; ok {
				touch(a, j)
				answered[a] = true
			} else {
				prior(j)
			}
		case EvTurnEnd:
			c, plan, planFresh = nil, -1, false
			if m.hasTurn {
				turnEnds[m.turn] = j
			}
			recs.EndTurn(m.turn) // 0: a turn's end that names none
			lastEnd = j
		case EvGap:
			c = nil
		}
	}
	// what may still change: open to the end of the log
	if c != nil {
		touch(c.idx, n)
	}
	if plan >= 0 {
		touch(plan, n)
	}
	for e, t := range card {
		if t > lastEnd && !e.Rec.Done() {
			touch(t, n)
		}
	}
	for _, reqs := range []map[string]int{perms, asks} {
		for _, a := range reqs {
			if a > lastEnd && !answered[a] {
				touch(a, n)
			}
		}
	}
	for id := range open.Tools {
		if t, ok := cardOf(id); ok {
			touch(t, n)
		}
	}
	for tn := range open.Turns {
		if k, ok := turnEnds[tn]; ok {
			touch(k, n)
		}
	}
	safe := make([]bool, n+1)
	reach := pre
	for i := 0; i <= n; i++ {
		safe[i] = reach < i
		if i < n && ext[i] > reach {
			reach = ext[i]
		}
	}
	if mid {
		safe[0] = false
	}
	return safe
}

// PageOf cuts a page out of a log (evs oldest first; ms their metas, or nil
// to parse them): the events before seq a.Before, at most about a.Limit of
// them and about a.Bytes of their weight, starting at the latest safe cut
// that keeps the page within both — or, when a card spans more than that, at
// the safe cut before it (a page is never empty while there are events
// before a.Before). evs is the whole log, or what is left of it (Truncated).
func PageOf(evs []Event, ms []evMeta, a PageAsk, open Open) Page {
	p, _ := pageIn(window{evs: evs, ms: ms}, a, open)
	return p
}

// window is a run of consecutive events of a log a page is cut from: the
// whole log, the ring, or a kept log's segments and the ring after them
// (journal.go).
type window struct {
	evs  []Event
	ms   []evMeta    // their metas, or nil
	seed stateDigest // the state before evs[0]: the ring's trimmed part, a segment's header
	// mid: events before evs[0] exist and can be read (the ring of a kept
	// log, a kept log's later segments): the cut finder knows nothing of
	// them (safeCutsFrom), and a page reaching evs[0] has older ones still
	mid bool
}

// sent is e's data as an answer sends it: with refs, its pictures by
// reference.
func (m evMeta) sent(e Event, refs bool) json.RawMessage {
	if refs && m.ref != nil {
		return m.ref
	}
	return e.Data
}

func (a PageAsk) limit() int {
	if a.Limit <= 0 {
		return DefaultPageLimit
	}
	return min(a.Limit, MaxPageLimit)
}

func (a PageAsk) bytes() int { return min(max(a.Bytes, MinPageBytes), MaxPageBytes) }

// room is the first event of the longest page that ends before event hi and
// is within a's bounds.
func (w window) room(hi int, a PageAsk) int {
	lo := max(0, hi-a.limit())
	if a.Bytes <= 0 {
		return lo
	}
	for i, left := hi, a.bytes(); i > lo; i-- {
		e := w.evs[i-1]
		if left -= sentLen(e, w.ms[i-1].sent(e, a.Refs)); left < 0 {
			return i
		}
	}
	return lo
}

// pageIn cuts a page out of w. ok false: w.mid and no safe cut was found
// before a.Before — the window must reach further back.
func pageIn(w window, a PageAsk, open Open) (Page, bool) {
	if w.ms == nil {
		w.ms = metasOf(w.evs)
	}
	evs, ms := w.evs, w.ms
	hi := len(evs)
	if a.Before > 0 {
		for hi > 0 && evs[hi-1].Seq >= a.Before {
			hi--
		}
	}
	safe := safeCutsFrom(ms, open, w.mid)
	lo := 0
	if hi > 0 {
		lo = -1
		from := w.room(hi, a)
		for i := from; i < hi; i++ {
			if safe[i] {
				lo = i
				break
			}
		}
		for i := from - 1; lo < 0 && i >= 0; i-- {
			if safe[i] {
				lo = i
			}
		}
		if lo < 0 && w.mid {
			return Page{}, false
		}
		lo = max(lo, 0)
	} else if w.mid {
		return Page{}, false // nothing of the window lies before a.Before
	}
	p := Page{Events: append([]Event{}, evs[lo:hi]...), HasOlder: lo > 0 || w.mid}
	for i, e := range p.Events {
		p.Events[i].Data = ms[lo+i].sent(e, a.Refs)
	}
	if p.HasOlder && lo < len(evs) {
		p.NextBefore = evs[lo].Seq
	}
	if n := len(evs); n > 0 {
		p.Last = evs[n-1].Seq
		if p.Truncated = !p.HasOlder && evs[0].Seq > 1; p.Truncated {
			p.TruncatedBy = CutRing
		}
	}
	if hi > lo {
		p.Next = evs[hi-1].Seq
	}
	p.State = stateFrom(w.seed, evs[:lo])
	return p, true
}

// stateDigest folds the status events and turn ends of a log the way the
// fold does (web/agent-fold.js Fold.st): what a page's state header says
// of everything before the page.
type stateDigest struct {
	last   map[string]json.RawMessage // the last status's data
	digest map[string]json.RawMessage // the keys that stick: each from the latest status that carried it
	usage  json.RawMessage            // the last turn end's usage
	turn   uint64                     // the last turn number ended
}

// stickyStr and stickyList are the status keys the digest keeps: a
// non-empty string sticks, the last list sent sticks.
var (
	stickyStr  = []string{"status", "detail", "currentMode", "why"}
	stickyList = []string{"options", "modes", "commands"}
)

func (s *stateDigest) add(e Event) {
	switch e.Type {
	case EvStatus:
		var d map[string]json.RawMessage
		if json.Unmarshal(e.Data, &d) != nil {
			return
		}
		if s.digest == nil {
			s.digest = map[string]json.RawMessage{}
		}
		s.last = d
		// a detail says something of the status it came with (a failed turn's error, how a session ended): a
		// status that moves on without one ends it, the same status again without one leaves it — as the fold
		var now, was, det string
		_ = json.Unmarshal(d["status"], &now)
		_ = json.Unmarshal(s.digest["status"], &was)
		_ = json.Unmarshal(d["detail"], &det)
		if now != "" && now != was && det == "" {
			delete(s.digest, "detail")
		}
		for _, k := range stickyStr {
			var v string
			if json.Unmarshal(d[k], &v) == nil && v != "" {
				s.digest[k] = d[k]
			}
		}
		for _, k := range stickyList {
			if v := d[k]; len(v) > 0 && v[0] == '[' {
				s.digest[k] = v
			}
		}
	case EvTurnEnd:
		var d struct {
			Turn  uint64          `json:"turn"`
			Usage json.RawMessage `json:"usage"`
		}
		if json.Unmarshal(e.Data, &d) == nil {
			if d.Turn > 0 {
				s.turn = d.Turn
			}
			if len(d.Usage) > 0 && string(d.Usage) != "null" {
				s.usage = d.Usage
			}
		}
	}
}

// state is the digest as a page's header.
func (s stateDigest) state() PageState {
	st := PageState{Usage: s.usage, Turn: s.turn}
	if s.last != nil {
		m := make(map[string]json.RawMessage, len(s.last)+len(s.digest))
		for k, v := range s.last {
			m[k] = v
		}
		for k, v := range s.digest {
			m[k] = v
		}
		st.Status, _ = json.Marshal(m)
	}
	return st
}

// digestOf is the digest a header's state says: the merged status is the
// last status with the sticky keys over it, and every sticky key in it is
// the digest's (a sticky value of the last status is the digest's too).
func digestOf(st PageState) stateDigest {
	s := stateDigest{usage: st.Usage, turn: st.Turn}
	if len(st.Status) == 0 || json.Unmarshal(st.Status, &s.last) != nil || s.last == nil {
		s.last = nil
		return s
	}
	s.digest = map[string]json.RawMessage{}
	for _, k := range stickyStr {
		var v string
		if json.Unmarshal(s.last[k], &v) == nil && v != "" {
			s.digest[k] = s.last[k]
		}
	}
	for _, k := range stickyList {
		if v := s.last[k]; len(v) > 0 && v[0] == '[' {
			s.digest[k] = v
		}
	}
	return s
}

// clone is a copy the caller may add to (add replaces last, mutates digest).
func (s stateDigest) clone() stateDigest {
	c := s
	if s.digest != nil {
		c.digest = make(map[string]json.RawMessage, len(s.digest))
		for k, v := range s.digest {
			c.digest[k] = v
		}
	}
	return c
}

// stateFrom is the state after seed and then evs.
func stateFrom(seed stateDigest, evs []Event) PageState {
	s := seed.clone()
	for _, e := range evs {
		s.add(e)
	}
	return s.state()
}

// stateBefore digests the status events and turn ends of evs the way the
// fold does (web/agent-fold.js Fold.st).
func stateBefore(evs []Event) PageState { return stateFrom(stateDigest{}, evs) }

// view is the ring as a page reads it: its events and their metas (views
// of append-only slices: safe to read unlocked), the digest of what it
// trimmed, and the newest seq its journal wrote.
func (l *Log) view() (evs []Event, ms []evMeta, gone stateDigest, durable uint64, held bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.metasLocked()
	return l.events, l.metas, l.gone.clone(), l.durable, l.hold
}

// metasLocked parses what the ring holds that no one has read yet (l.mu
// held): once an event, however many pages it is in.
func (l *Log) metasLocked() {
	for len(l.metas) < len(l.events) {
		l.metas = append(l.metas, metaOf(l.events[len(l.metas)]))
	}
}

// Page cuts a page of this log (PageOf); open names the snapshots still to
// come. The events' metas are parsed once and kept beside the ring.
func (l *Log) Page(a PageAsk, open Open) Page {
	evs, ms, gone, _, _ := l.view()
	p, _ := pageIn(window{evs: evs, ms: ms, seed: gone}, a, open)
	return p
}

// ParsePageQuery reads ?before= and ?limit= (either one asks for a page) and,
// beside them, ?bytes= and ?images=ref; ok false when neither is present —
// the replay by ?since= answers, and of a then only Refs counts.
func ParsePageQuery(q url.Values) (a PageAsk, ok bool) {
	a.Refs = AsksRefs(q)
	if !q.Has("before") && !q.Has("limit") {
		return a, false
	}
	a.Before, _ = strconv.ParseUint(q.Get("before"), 10, 64)
	a.Limit, _ = strconv.Atoi(q.Get("limit"))
	a.Bytes, _ = strconv.Atoi(q.Get("bytes"))
	return a, true
}

// AsksRefs reads ?images=ref: the pictures by reference (refs.go).
func AsksRefs(q url.Values) bool { return q.Get("images") == "ref" }
