package term

import "github.com/xbin-dev/xbin/internal/agent"

// SessionEvent is one logged event as published on the hub (`session`
// events on /ws/events): the event, flattened, plus whose session it is
// and which. Owner is the events filter's hook.
type SessionEvent struct {
	agent.Event
	User string `json:"user"`
	ID   string `json:"id"`
	// private: the session is its person's alone (Session.theirsAlone: a
	// saved sign-in, their real home, a home in their encrypted volume) —
	// no admin follows it.
	private bool
	log     *agent.Log // the log it is of; nil: none
}

func (e SessionEvent) Owner() string { return e.User }

// PrivateSessionEvent is an event of a session that is its person's alone
// (Session.theirsAlone), for a consumer's tests of who may follow it.
func PrivateSessionEvent(user, id string) SessionEvent {
	return SessionEvent{User: user, ID: id, private: true}
}

// Private reports an event of a session only its person may follow
// (Session.theirsAlone).
func (e SessionEvent) Private() bool { return e.private }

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
		e := SessionEvent{Event: ev, User: s.homeKey, ID: s.ID, private: s.theirsAlone()}
		if s.agent != nil {
			e.log = s.agent.log
		}
		m.OnEvent(m.tileOf(s), e)
	}
}
