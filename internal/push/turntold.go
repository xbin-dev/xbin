package push

// turntold.go — the one fact the door's notify_user and xbind's automatic
// turn end share (D347, "each thing once"): a notification the session sent
// in this turn reached its person at normal or important — stored at that
// level (pushed, push being on) or, without an inbox, pushed at it. The
// door's POST /notify marks it (api.go notify); the session's next turn end
// takes it (AgentEvent), and an ordinary end (end_turn) then raises no
// "Agent finished" row: the agent's own opens the same session. A turn that
// ends in an error or another stop reason is still said ("Agent stopped" is
// news the agent's notification didn't carry). A call refused, sent quiet on
// purpose, or lowered to quiet by a budget, the flood bound or the person's
// cap marks nothing, so the automatic row goes out as before. A scheduled
// job's runs never reach AgentEvent (their own rule, D346); a mark of a
// session is forgotten when it closes.

import (
	"sync"

	"github.com/xbin-dev/xbin/internal/inbox"
)

// turnTold is the sessions whose current turn has notified their person.
type turnTold struct {
	mu sync.Mutex
	m  map[string]struct{}
}

func (t *turnTold) mark(session string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.m == nil {
		t.m = map[string]struct{}{}
	}
	t.m[session] = struct{}{}
}

// take reports whether session's turn notified its person, and forgets it:
// the next turn starts unmarked.
func (t *turnTold) take(session string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	_, ok := t.m[session]
	delete(t.m, session)
	return ok
}

// reachedAt reports whether a POST /notify that Add answered res (asked:
// the level the sender asked) reached its person at normal or important:
// its row stored at that level and pushable — or, without an inbox, pushed
// at the level asked.
func (s *Service) reachedAt(res inbox.Result, asked inbox.Level) bool {
	if s.o.Inbox == nil {
		return res.Push && asked != inbox.Quiet
	}
	return res.Stored && res.Push && res.Level != inbox.Quiet
}
