package term

import (
	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
)

// SessionEvent is one logged event as published on the hub (`session`
// events on /ws/events): the event, flattened, plus whose session it is
// and which. Owner is the events filter's hook.
type SessionEvent struct {
	agent.Event
	User string `json:"user"`
	ID   string `json:"id"`
	// Tiles: every tile of a session on several, the first first; absent
	// for one on a single tile.
	Tiles []string `json:"tiles,omitempty"`
	// private: the session is its person's alone (Session.theirsAlone: a
	// saved sign-in, their real home, a home in their encrypted volume) —
	// no admin follows it.
	private bool
	unview  bool                      // its routes refuse whoever views as its person (viewAsBarred)
	sees    func(auth.Principal) bool // a session on several tiles: who may see it (severalBar); nil otherwise
	log     *agent.Log                // the log it is of; nil: none
}

func (e SessionEvent) Owner() string { return e.User }

// PrivateSessionEvent is an event of a session that carries its person's
// saved sign-in, for a consumer's tests of who may follow it.
func PrivateSessionEvent(user, id string) SessionEvent {
	return SessionEvent{User: user, ID: id, private: true, unview: true}
}

// Private reports an event of a session only its person may follow
// (Session.theirsAlone).
func (e SessionEvent) Private() bool { return e.private }

// Unviewed reports an event of a session that an admin viewing as its
// person may not open: they don't follow it either.
func (e SessionEvent) Unviewed() bool { return e.unview }

// SeenBy answers, for an event of a session on several tiles (ok), whether
// p may see it: its person and its own tokens, by the rule of its routes —
// never whoever the event's tile alone would let in.
func (e SessionEvent) SeenBy(p auth.Principal) (sees, ok bool) {
	return e.sees != nil && e.sees(p), e.sees != nil
}

// ByRef is e with its pictures by reference (agent/refs.go).
func (e SessionEvent) ByRef() SessionEvent {
	if e.log != nil && e.Seq > 0 {
		e.Event = e.log.ByRef(e.Event)
	} else {
		e.Data = agent.RefData(e.Event)
	}
	return e
}

// publish hands one of s's events to the hub (OnEvent), marked as its
// person's alone when the session is: the one place a session's event
// leaves for the events stream.
func (s *Session) publish(m *Manager, ev agent.Event) {
	if m.OnEvent != nil {
		e := SessionEvent{Event: ev, User: s.homeKey, ID: s.ID, Tiles: s.set().named(), private: s.theirsAlone(), unview: s.viewerBar() != "", sees: m.seenBy(s)}
		if s.agent != nil {
			e.log = s.agent.log
		}
		m.OnEvent(m.tileOf(s), e)
	}
}
