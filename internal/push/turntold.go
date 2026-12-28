package push

// turntold.go — the one fact the door's notify_user and xbind's automatic
// turn end share (D347, "each thing once"): a notification the session sent
// in this turn reached its person as it was meant. The door's POST /notify
// marks it (api.go notify); the session's next turn end takes it
// (AgentEvent), and an ordinary end (end_turn) then raises no "Agent
// finished" row: the agent's own opens the same session — a quiet one too,
// which is what a result it finished is told at (D438). A turn that ends in
// an error or another stop reason is still said ("Agent stopped" is news the
// agent's notification didn't carry). A call refused, or kept from them — by
// a budget, the flood bound, the person's cap for the tile — marks nothing,
// so the automatic row goes out. A scheduled job's runs never reach
// AgentEvent (their own rule, D346); a mark of a session is forgotten when
// it closes.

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

// reached reports whether a POST /notify that Add answered res (asked: the
// level the sender asked) reached its person as it was asked: its row stored
// and nothing kept it from them — or, without an inbox, pushed.
func (s *Service) reached(res inbox.Result, asked inbox.Level) bool {
	switch {
	case s.o.Inbox == nil:
		return res.Push && asked != inbox.Quiet
	case !res.Stored || res.Level == inbox.Quiet && asked != inbox.Quiet:
		return false
	}
	return res.Trail == nil || res.Trail.Why != inbox.WhyMuted && res.Trail.Why != inbox.WhyBudget
}
