package term

// agenthold.go — an agent session holds its tile while it works (D344): the
// tile's saves then neither reload its frames nor rebuild its backend
// (internal/turnhold, the save router). Manager.TurnHold is told when a
// session starts and stops working, once per change, in the order the
// session moved.
//
// A session works from the moment a turn starts — a prompt being handed to
// the agent (AgentPromptWith: from before the agent has it, so nothing of
// its turn can reach the log first), or a turn the agent runs on its own
// (codex's detached turn, whose running status opens it) — until the turn
// ends (its turn.end), the agent stops to wait for the person (status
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
// off the status would let go in between, and the tile would build. Nor
// from the prompt's return: a short turn can have ended, its turn.end
// logged, before the caller of Prompt runs again.

import (
	"encoding/json"
	"sync"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
)

// turnHold is an agent session's hold on its tile.
type turnHold struct {
	mu      sync.Mutex // one report at a time
	open    bool       // a turn runs: its running status was logged, its turn.end not yet (under the agentState's mu)
	pending int        // prompts being handed to the agent whose turn's first status isn't logged yet (under the agentState's mu)
	holding bool       // what TurnHold was last told
	ended   bool       // the session ended: it never holds again
	tell    tellState  // what xbind tells the agent by itself after a turn (agenttell.go; under the agentState's mu)
}

// worksLocked reports whether the session works on its tile (st.mu held):
// a turn runs and doesn't wait for the person, or messages held for the
// turn's end go in next (and no one waits for the person either).
func (st *agentState) worksLocked() bool {
	if st.killed.Load() || st.status == agent.StatusWaiting {
		return false
	}
	return st.hold.open || st.hold.pending > 0 || len(st.queue) > 0 || st.flushing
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
		m.TurnHold(s.ID, m.heldTiles(s), on)
	}
}

// HeldTile is a tile an agent session works on, and which of the session's
// tokens is that tile's: auth.TerminalRef of it, "" without the tile API.
type HeldTile struct{ Tile, Ref string }

// heldTiles are s's tiles, the first first: held and let go together.
func (m *Manager) heldTiles(s *Session) []HeldTile {
	out := []HeldTile{{m.tileOf(s), auth.TerminalRef(s.token)}}
	for i := range s.others {
		out = append(out, HeldTile{s.others[i].tile, auth.TerminalRef(s.others[i].token)})
	}
	return out
}

// takePrompt hands the agent a prompt (prompt: the driver's Prompt) as a
// turn the session holds its tile for — held before the agent has it; a
// prompt refused lets go (unless another turn holds).
func (s *Session) takePrompt(m *Manager, prompt func() error) error {
	shut := false
	s.rehold(m, func(h *turnHold) {
		if shut = s.agent.move.to != ""; !shut {
			h.pending++
		}
	})
	if shut { // its restart has begun: nothing more goes in (restartmove.go)
		return agent.ErrBusy
	}
	err := prompt()
	if err != nil {
		s.rehold(m, func(h *turnHold) { h.pending = max(h.pending-1, 0) })
	}
	return err
}

// noteHold is a logged event's part (logOne, after the session's fields
// took it): a status that says a turn runs opens one (and is the first word
// of a prompt being taken), a turn.end closes it, the agent waiting for the
// person lets go, and a change of the held messages may move the hold. A
// status that says idle never closes a turn: one can be logged after the
// next prompt was taken.
func (s *Session) noteHold(m *Manager, e agent.Event) {
	switch e.Type {
	case agent.EvTurnEnd:
		s.rehold(m, func(h *turnHold) { h.open, h.pending = false, 0 })
	case agent.EvStatus:
		var d struct{ Status string }
		_ = json.Unmarshal(e.Data, &d)
		switch d.Status {
		case agent.StatusRunning, agent.StatusCancelling:
			s.rehold(m, func(h *turnHold) { h.open, h.pending = true, 0 })
		case agent.StatusWaiting:
			s.rehold(m, func(h *turnHold) { h.pending = 0 })
		default:
			s.rehold(m, nil)
		}
	case EvQueue:
		s.rehold(m, nil)
	}
}

// letGo: the session ended (its pump's end — a crash included): it holds
// its tile no more, and never again.
func (s *Session) letGo(m *Manager) {
	s.rehold(m, func(h *turnHold) { h.ended, h.open, h.pending = true, false, 0 })
}
