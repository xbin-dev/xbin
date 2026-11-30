package term

// agentended.go — the agent sessions that ended, this boot, without a
// transcript saved (history.go keeps none of a session that never took a
// prompt: one whose start failed — a resume whose coding agent couldn't
// reopen its conversation, a harness that wouldn't open signed out — or
// that was closed unused). Without this, the directory's compact read
// (GET /term/sessions?ids=) said of such an id what it says of one an
// earlier xbind never saved: "restart" — and a workspace agent offered to
// continue a session that had simply failed, which nothing can resume.
// Kept in memory, the newest endedKeep: an xbind that restarts knows only
// what it saved.

import (
	"sync"
	"time"
)

const endedKeep = 512

// endedRec is one such session's end: whose, when (RFC 3339), and the last
// line it said (its error, for one whose start failed: agentstatus.go).
type endedRec struct {
	home, at, last string
}

type endedSessions struct {
	mu    sync.Mutex
	recs  map[string]endedRec
	order []string // oldest first
}

// note records that session id of homeKey ended unsaved.
func (e *endedSessions) note(id, homeKey, last string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.recs == nil {
		e.recs = map[string]endedRec{}
	}
	if _, ok := e.recs[id]; !ok {
		e.order = append(e.order, id)
	}
	e.recs[id] = endedRec{home: homeKey, at: time.Now().UTC().Format(time.RFC3339), last: last}
	for len(e.order) > endedKeep {
		delete(e.recs, e.order[0])
		e.order = e.order[1:]
	}
}

// of is id's record, when it is homeKey's.
func (e *endedSessions) of(id, homeKey string) (endedRec, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	r, ok := e.recs[id]
	return r, ok && r.home == homeKey
}

// noteUnsaved records s's end when it left no transcript (saved false).
func (m *Manager) noteUnsaved(s *Session, saved bool) {
	if saved || s.agent == nil {
		return
	}
	st := s.agent
	st.mu.Lock()
	last := lastLine(st.said)
	st.mu.Unlock()
	m.ended.note(s.ID, s.homeKey, last)
}
