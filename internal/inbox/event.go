package inbox

// event.go — the notifications event (docs/protocol/notifications.md
// §Event): after every change to a person's rows or preferences, one event
// to that person's own /ws/events sockets — never a tile's, an admin's,
// view-as or their workspace agent's (VisibleTo; the server's event filter
// asks it, server.go eventFilter).

import (
	"slices"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
)

// EventType is the event's type on /ws/events.
const EventType = "notifications"

// The event's ops.
const (
	opAdd    = "add"    // rows were added (and maybe others changed)
	opUpdate = "update" // a send collapsed into a row: new text, moved to the top, unread again
	opState  = "state"  // read, dismissed, restored, resolved, expired or pruned
	opPrefs  = "prefs"  // the preferences changed
)

// maxEventIDs bounds the ids one event names; past it the event says more.
const maxEventIDs = 100

// Event is the notifications event's data.
type Event struct {
	user   string
	Op     string   `json:"op"`
	IDs    []string `json:"ids,omitempty"`
	More   bool     `json:"more,omitempty"` // more rows changed than ids names: read the list again
	Counts Counts   `json:"counts"`
	Seq    uint64   `json:"seq"` // the person's change counter: GET /notifications?since= from an earlier one
}

// VisibleTo is the event's audience: the person's own connections.
func (e Event) VisibleTo(p auth.Principal) bool {
	u, ok := PersonOf(p)
	return ok && u == e.user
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

// announce publishes what a committed transaction changed.
func (s *Store) announce(p *person) {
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
	e := Event{user: p.user, Op: op, Counts: p.final, Seq: p.m.Seq}
	if len(ids) > maxEventIDs {
		e.More = true
	} else {
		e.IDs = ids
	}
	s.o.Hub.Publish(events.Event{Type: EventType, Data: e})
}
