package inbox

// event.go — the notifications event (docs/protocol/notifications.md
// §Event): after every change to a person's rows or preferences, one event
// to that person's own /ws/events sockets — never a tile's, an admin's,
// view-as or their workspace agent's (VisibleTo; the server's event filter
// asks it, server.go eventFilter), its counts as the socket's own surface has
// them (DataFor). And the rows whose alert a change takes off the phones, to
// the push plane's hook (OnCleared): its clearing push.

import (
	"slices"
	"strings"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
)

// EventType is the event's type on /ws/events.
const EventType = "notifications"

// The event's ops.
const (
	opAdd    = "add"    // rows were added (and maybe others changed)
	opUpdate = "update" // a send collapsed into a row: new text, moved to the top, unread again
	opState  = "state"  // opened, read, put away, restored, resolved, expired or pruned
	opPrefs  = "prefs"  // the preferences changed
	opPush   = "push"   // a row's push trail changed (trail.go): nothing else of it
)

// maxEventIDs bounds the ids one event names; past it the event says more.
const maxEventIDs = 100

// Event is the notifications event's data.
type Event struct {
	user   string
	tally  Tally
	Op     string   `json:"op"`
	IDs    []string `json:"ids,omitempty"`
	More   bool     `json:"more,omitempty"` // more rows changed than ids names: read the list again
	Counts Counts   `json:"counts"`         // the web's (DataFor: the reader's own)
	Seq    uint64   `json:"seq"`            // the person's change counter: GET /notifications?since= from an earlier one
}

// VisibleTo is the event's audience: the person's own connections.
func (e Event) VisibleTo(p auth.Principal) bool {
	u, ok := PersonOf(p)
	return ok && u == e.user
}

// DataFor is the event as p's socket gets it: the counts of the surface p
// signed in on.
func (e Event) DataFor(p auth.Principal) any {
	e.Counts = e.tally.On(SurfaceOf(ViaOf(p)))
	return e
}

// PersonOf is the inbox a principal reads: a person in their own session
// (a browser's, the app's, a device's), their id, or "owner" for the root
// token. Never a tile's credential (frame, instance, terminal), an admin's
// view of someone (view-as, a preview) or a person's workspace agent.
func PersonOf(p auth.Principal) (string, bool) {
	switch {
	case p.Component != "", p.ViewAs(), p.Preview(), p.Agent != "":
		return "", false
	case p.UserID != "":
		return p.UserID, true
	case p.Owner:
		return OwnerUser, true
	}
	return "", false
}

// OwnerUser is the root token's person (the push plane's key for it).
const OwnerUser = "owner"

// Cleared is what one committed change took off a person's phones (the push
// plane's inbox.clear, native/spec/push.md §4.1): their rows that may have
// been pushed and whose alert is to go — done, expired, put away on a phone,
// a quiet one read or put away anywhere; never one the change itself added
// — and their badge and seq after it. A row deleted from history ended
// before, so pruning adds none.
type Cleared struct {
	User  string
	Rows  []ClearedRow // in id (creation) order, each once
	Badge int          // counts.badge after the change
	Seq   uint64       // the person's seq after the change
}

// ClearedRow is one row of a Cleared and who changed it (Row.Via):
// device:<id> when an enrolled device's session did — that device knows
// ("" for a button's act that ended after its device stopped waiting:
// FinishAct).
type ClearedRow struct{ ID, Via string }

// OnCleared sets the hook that hears, after each committed change that
// takes alerts off the phones, which (nil: none). It runs on the change's
// own path — a route calls it before it answers — so it must not block or
// do I/O: the push plane hands the change to a worker of its own.
func (s *Store) OnCleared(fn func(Cleared)) {
	if s == nil {
		return
	}
	if fn == nil {
		s.cleared.Store(nil)
		return
	}
	s.cleared.Store(&fn)
}

// tellCleared calls the OnCleared hook with what p's transaction takes off
// the phones.
func (s *Store) tellCleared(p *person) {
	fn := s.cleared.Load()
	if fn == nil || len(p.cleared) == 0 {
		return
	}
	rows := make([]ClearedRow, 0, len(p.cleared))
	for _, c := range p.cleared {
		if !slices.Contains(p.added, c.ID) {
			rows = append(rows, c)
		}
	}
	slices.SortStableFunc(rows, func(a, b ClearedRow) int { return strings.Compare(a.ID, b.ID) })
	rows = slices.CompactFunc(rows, func(a, b ClearedRow) bool { return a.ID == b.ID })
	if len(rows) > 0 {
		(*fn)(Cleared{User: p.user, Rows: rows, Badge: p.final.app.Badge, Seq: p.m.Seq})
	}
}

// announce publishes what a committed transaction changed.
func (s *Store) announce(p *person) {
	s.tellCleared(p)
	if s.o.Hub == nil {
		return
	}
	ids := append(slices.Clone(p.added), p.changed...)
	slices.Sort(ids)
	ids = slices.Compact(ids)
	op := p.op
	switch {
	case op == opPrefs:
	case len(ids) == 0:
		return
	case len(p.added) > 0:
		op = opAdd
	case op == "":
		op = opState
	}
	e := Event{user: p.user, tally: p.final, Op: op, Counts: p.final.On(Web), Seq: p.m.Seq}
	if len(ids) > maxEventIDs {
		e.More = true
	} else {
		e.IDs = ids
	}
	s.o.Hub.Publish(events.Event{Type: EventType, Data: e})
}
