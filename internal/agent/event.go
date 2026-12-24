// Package agent is the model of an AGENT SESSION (D74): a terminal session
// whose sandbox runs a coding-agent CLI instead of a shell. The daemon
// drives the agent through a Driver, keeps every typed thing the agent said
// in an append-only Log any client replays by cursor, and holds the
// permission requests until a client answers. Nothing here knows about
// sandboxes, HTTP or a particular protocol — internal/agent/acp is the one
// Driver (sdk/acp's client, whose event, permission, attachment and
// provider types this package re-exports), internal/term wires a session
// around it, internal/server serves it. docs/protocol.md §/api/xbin
// (term/sessions) and §/ws/events describe the wire.
package agent

import (
	"os"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// Event types, as they appear on the wire (docs/protocol.md): the ACP
// client's (sdk/acp).
const (
	EvMessageDelta       = acp.EvMessageDelta       // {role, text, messageId?}
	EvThoughtDelta       = acp.EvThoughtDelta       // {text}
	EvPlan               = acp.EvPlan               // {entries:[{content, priority, status}]}
	EvToolCall           = acp.EvToolCall           // {id, title, kind, status, content, locations, rawInput}
	EvToolUpdate         = acp.EvToolUpdate         // {id, …partial}
	EvPermissionRequest  = acp.EvPermissionRequest  // {pid, toolCall, options}
	EvPermissionResolved = acp.EvPermissionResolved // {pid, optionId, by}
	EvElicitRequest      = acp.EvElicitRequest      // {eid, toolCallId?, message, schema}
	EvElicitResolved     = acp.EvElicitResolved     // {eid, action, by, content?}
	EvTurnEnd            = acp.EvTurnEnd            // {turn, stopReason, usage?}
	EvStatus             = acp.EvStatus             // {status, detail?, modes?, currentMode?, options?, usage?}
	// EvGap is never logged: a follow stream inserts it when the cursor
	// predates the ring, so a client shows "earlier events dropped".
	EvGap = "gap"
)

// Session statuses (SessionInfo.status, status events).
const (
	StatusStarting   = acp.StatusStarting
	StatusIdle       = acp.StatusIdle
	StatusRunning    = acp.StatusRunning
	StatusWaiting    = acp.StatusWaiting
	StatusCancelling = acp.StatusCancelling // session/cancel sent, the turn's end pending
	StatusError      = acp.StatusError
	StatusExited     = acp.StatusExited
)

// Event is one entry of a session's log. Seq is assigned by the Log (1, 2,
// …); TS is unix milliseconds; Data is the typed payload for Type.
type Event = acp.Event

// New builds an event with its payload marshalled; Seq/TS are set by the
// Log on Append (a driver never numbers).
func New(typ string, data any) Event { return acp.NewEvent(typ, data) }

// Log is a session's append-only event log: a ring bounded by bytes (and,
// far above what a stream reaches, by count), replayable by cursor. In
// memory — a Journal (journal.go) keeps it on disk as it goes, and holds
// back the trim of what it has not written yet.
type Log struct {
	mu       sync.Mutex
	events   []Event  // oldest first
	metas    []evMeta // events[i]'s cut-finder view, parsed on the first Page (page.go)
	bytes    int
	next     uint64
	maxCount int
	maxBytes int
	now      func() time.Time
	waiters  []chan struct{} // closed on the next append (Wait)
	// gone digests what the ring trimmed (statuses, turn ends): a page's
	// state header starts from it (page.go stateFrom), not from nothing
	gone stateDigest
	// hold: a journal keeps this log — nothing past durable (the newest seq
	// it wrote) is trimmed while the ring is under holdFactor × its bounds;
	// kick wakes its writer (never blocks)
	hold    bool
	durable uint64
	kick    func()
	// views is, by its call, the seq of each running workflow's newest view
	// (flowview.go)
	views map[string]uint64
}

// The ring's bounds (D130). An event costs its data and eventCost — the
// Event, its cut-finder meta, the slice slots: a stream's delta is a few
// dozen bytes of text, one per model chunk (the pump merges only chunks
// closer than deltaCoalesce), and counting each as a whole slot of a
// 5000-event ring held two or three minutes of streaming in well under a
// tenth of the byte bound.
const (
	defaultMaxCount = 40000
	defaultMaxBytes = 8 << 20
	eventCost       = 256
	// holdFactor: how far past its bounds the ring grows while its journal
	// lags (a slow disk) before it trims unwritten events anyway — the
	// journal then has a hole there, which a page from it says (journal.go)
	holdFactor = 4
)

// RingEnv bounds new logs' rings to that many events instead of the
// default: tests and the UI harness, to overflow a ring in a few turns;
// never set in a release (internal/boot's table lists it).
const RingEnv = "XBIN_TEST_AGENT_RING"

// NewLog bounds the ring; 0 for either means the default (40000 events,
// or RingEnv's; 8 MiB counted as data + eventCost each).
func NewLog(maxCount, maxBytes int) *Log {
	if maxCount <= 0 {
		maxCount = defaultMaxCount
		if n, err := strconv.Atoi(os.Getenv(RingEnv)); err == nil && n > 0 {
			maxCount = n
		}
	}
	if maxBytes <= 0 {
		maxBytes = defaultMaxBytes
	}
	return &Log{maxCount: maxCount, maxBytes: maxBytes, next: 1, now: time.Now}
}

// Append numbers and stores e (its Seq/TS are overwritten, its Wire
// dropped), trimming the oldest entries past the bounds, and wakes waiters
// (and a journal's writer). Returns the stored event. Never blocks on a
// journal: an unwritten event stays in the ring instead.
func (l *Log) Append(e Event) Event {
	e.Wire = nil // where on the wire it came from is the driver's business, never the log's
	flow, flowDone, isView := flowViewOf(e)
	l.mu.Lock()
	e.Seq = l.next
	l.next++
	e.TS = l.now().UnixMilli()
	l.events = append(l.events, e)
	l.bytes += len(e.Data) + eventCost
	if isView {
		l.keepView(flow, e.Seq, flowDone) // only a workflow's newest view stays whole
	}
	l.trimLocked()
	ws, kick := l.waiters, l.kick
	l.waiters = nil
	l.mu.Unlock()
	for _, w := range ws {
		close(w)
	}
	if kick != nil {
		kick()
	}
	return e
}

// trimLocked drops the oldest events past the bounds — while a journal
// keeps the log, only what it wrote, unless the ring is past holdFactor ×
// its bounds (l.mu held).
func (l *Log) trimLocked() {
	for len(l.events) > 1 && l.over(1) && (!l.hold || l.events[0].Seq <= l.durable || l.over(holdFactor)) {
		l.gone.add(l.events[0])
		l.bytes -= len(l.events[0].Data) + eventCost
		l.events = l.events[1:]
		if len(l.metas) > 0 {
			l.metas = l.metas[1:]
		}
	}
}

// over reports the ring past f times its bounds (l.mu held).
func (l *Log) over(f int) bool { return len(l.events) > f*l.maxCount || l.bytes > f*l.maxBytes }

// Since returns the events with Seq > cursor, oldest first, and whether the
// cursor predates the oldest kept event (the client should show a gap).
// Never nil.
func (l *Log) Since(cursor uint64) (out []Event, truncated bool) { return l.since(cursor, false) }

// SinceByRef is Since, the events' pictures by reference (refs.go).
func (l *Log) SinceByRef(cursor uint64) (out []Event, truncated bool) { return l.since(cursor, true) }

func (l *Log) since(cursor uint64, refs bool) (out []Event, truncated bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	out = []Event{}
	if len(l.events) > 0 && cursor+1 < l.events[0].Seq && cursor < l.events[0].Seq-1 {
		truncated = true
	}
	if refs {
		l.metasLocked()
	}
	for i, e := range l.events {
		if e.Seq > cursor {
			if refs {
				e.Data = l.metas[i].sent(e, true)
			}
			out = append(out, e)
		}
	}
	return out, truncated
}

// ByRef is e, one of this log's, with its pictures by reference: read once,
// whoever asks (a page, a follower, the events stream).
func (l *Log) ByRef(e Event) Event {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.metasLocked()
	i := sort.Search(len(l.events), func(i int) bool { return l.events[i].Seq >= e.Seq })
	if i < len(l.events) && l.events[i].Seq == e.Seq {
		e.Data = l.metas[i].sent(e, true)
	} else { // the ring let it go already
		e.Data = RefData(e)
	}
	return e
}

// Last is the newest Seq (0 when empty).
func (l *Log) Last() uint64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.next - 1
}

// Wait returns a channel closed on the next Append (for followers).
func (l *Log) Wait() <-chan struct{} {
	l.mu.Lock()
	defer l.mu.Unlock()
	ch := make(chan struct{})
	l.waiters = append(l.waiters, ch)
	return ch
}
