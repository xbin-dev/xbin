package term

// agenthold.go — an agent session holds its tile while it works (D344): the
// tile's saves then neither reload its frames nor rebuild its backend
// (internal/turnhold, the save router). Manager.TurnHold is told when a
// session starts and stops working, once per change, in the order the
// session moved.
//
// A session works from the moment a turn starts — a prompt the agent took
// (AgentPromptWith), or a turn the agent runs on its own (codex's detached
// turn, whose running status opens it) — until the turn ends (its
// turn.end), the agent stops to wait for the person (status
// waiting_permission: a permission request or a question; an answer makes
// it running again), or the session ends, however (its pump's end: a crash
// says no turn.end). A cancel ends the turn when the agent says so (the
// cancelled turn's turn.end); until then it is still writing. A turn that
// ends with messages held (D197) is followed at once by the turn they make:
// the session keeps holding across the gap, until they are sent (that turn
// started) or dropped.
//
// Why not the status alone: a status that says idle can be logged after
// the next prompt was taken (an update the agent made at the turn's end,
// a title, rides a status with the old word), and the turn's own running
// status reaches the log a moment after the prompt returned; a hold read
// off the status would let go in between, and the tile would build.

import (
	"encoding/json"
	"sync"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
)

// turnHold is an agent session's hold on its tile.
type turnHold struct {
	mu      sync.Mutex // one report at a time
	open    bool       // a turn runs: taken, or running, and not yet ended (under the agentState's mu)
	holding bool       // what TurnHold was last told
	ended   bool       // the session ended: it never holds again
}

// worksLocked reports whether the session works on its tile (st.mu held):
// a turn runs and doesn't wait for the person, or messages held for the
// turn's end go in next (and no one waits for the person either).
func (st *agentState) worksLocked() bool {
	if st.killed.Load() || st.status == agent.StatusWaiting {
		return false
	}
	return st.hold.open || len(st.queue) > 0 || st.flushing
}

// rehold applies move (under st.mu; nil: nothing) and tells TurnHold
// whether the session works now, when that changed.
func (s *Session) rehold(m *Manager, move func(h *turnHold)) {
	st := s.agent
	if st == nil {
		return
	}
	h := &st.hold
	h.mu.Lock()
	defer h.mu.Unlock()
	st.mu.Lock()
	if move != nil {
		move(h)
	}
	on := !h.ended && st.worksLocked()
	st.mu.Unlock()
	if on == h.holding {
		return
	}
	h.holding = on
	if m.TurnHold != nil {
		m.TurnHold(m.tileOf(s), s.ID, auth.TerminalRef(s.token), on)
	}
}

// turnBegan: the agent took a prompt (AgentPromptWith).
func (s *Session) turnBegan(m *Manager) {
	s.rehold(m, func(h *turnHold) { h.open = true })
}

// noteHold is a logged event's part (logOne, after the session's fields
// took it): a status that says a turn runs opens one, a turn.end closes it,
// and a status or a change of the held messages may move the hold.
func (s *Session) noteHold(m *Manager, e agent.Event) {
	switch e.Type {
	case agent.EvTurnEnd:
		s.rehold(m, func(h *turnHold) { h.open = false })
	case agent.EvStatus:
		var d struct{ Status string }
		_ = json.Unmarshal(e.Data, &d)
		if d.Status == agent.StatusRunning || d.Status == agent.StatusCancelling {
			s.rehold(m, func(h *turnHold) { h.open = true })
			return
		}
		s.rehold(m, nil)
	case EvQueue:
		s.rehold(m, nil)
	}
}

// letGo: the session ended (its pump's end — a crash included): it holds
// its tile no more, and never again.
func (s *Session) letGo(m *Manager) {
	s.rehold(m, func(h *turnHold) { h.ended, h.open = true, false })
}
