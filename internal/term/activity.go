package term

// activity.go — what xbind says of a live session's activity to its
// person's workspace agent (D321): when bytes last went through it — a
// time, to the second, never the bytes — whether its name is its coding
// agent's own title, and how many sessions its person holds against the
// per-person limit. Nothing here reads a sandbox: the time is the one the
// terminal's hub keeps as its output and input pass (termwire.Hub.LastIO).

import (
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
)

// LastIO is when bytes last went to or came from live session id's
// terminal — its output, a client's input — or, for an agent session, when
// its coding agent last reported an event; to the second. ok false for no
// such session.
func (m *Manager) LastIO(id string) (time.Time, bool) {
	m.mu.Lock()
	s := m.sessions[id]
	m.mu.Unlock()
	if s == nil {
		return time.Time{}, false
	}
	return s.hub.LastIO(), true
}

// NamedByProgram reports that live session id's name is its coding agent's
// own title — set when nobody had named it — rather than words a person or
// a start gave it. A program's title is drawn from the conversation, so a
// person's agent is never shown it for a session it didn't start.
func (m *Manager) NamedByProgram(id string) bool {
	m.mu.Lock()
	s := m.sessions[id]
	m.mu.Unlock()
	return s != nil && s.agent != nil && s.agent.titled.Load()
}

// PerUserLimit is how many sessions — terminals and agent sessions
// together — p may have open at once in the workspace: their own limit,
// else the workspace's for each person (D320; prepare.go refuses the next
// — an org's limit on its tiles and the workspace's total can refuse one
// sooner: SessionRefusal).
func (m *Manager) PerUserLimit(p auth.Principal) int { return m.personLimit(p) }

// OpenCount is how many live sessions homeKey holds: what PerUserLimit
// counts, every one of them (on any tile, a guided sign-in's shell too).
func (m *Manager) OpenCount(homeKey string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, s := range m.sessions {
		if s.homeKey == homeKey {
			n++
		}
	}
	return n
}
