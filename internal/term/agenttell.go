package term

// agenttell.go — what xbind tells an agent by itself after its turn ended.
// A session on several tiles ends its turn, its tiles build and take over,
// and one of them doesn't build: nobody asked for that build, so nobody
// would learn of it, and the tiles that did go live meet its old version.
// So xbind puts it into the conversation, marked as its own (from "xbin"),
// and the agent goes on. That is for an agent at rest alone: one whose turn
// ended by itself, not in an error and not because its person stopped it,
// that waits for nobody, and to which nobody wrote meanwhile. And at most
// tellRow times in a row: an agent that can't mend it doesn't go on for
// good.

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
)

// FromXbin is a prompt's From when xbind sent it by itself (AgentTell).
const FromXbin = "xbin"

const (
	// tellRow is how many turns in a row xbind starts by itself.
	tellRow = 2
	// restartWait bounds the wait for a session that is being opened again:
	// the end of the one before it, and the start of the next.
	restartWait = time.Minute
)

// tellState is what decides whether xbind may tell a session something
// (under the agentState's mu).
type tellState struct {
	heard uint64 // the messages that went in, whoever sent them
	row   int    // AgentTell's since the last message somebody else thought of
	well  bool   // its last turn ended by itself
}

// noteTell keeps tellState; noteSaid calls it for each logged event.
func (st *agentState) noteTell(e agent.Event) {
	t := &st.hold.tell
	switch e.Type {
	case agent.EvMessageDelta:
		var d struct{ Role, Parent, From string }
		if json.Unmarshal(e.Data, &d) != nil || d.Parent != "" || d.Role != "user" {
			return
		}
		st.mu.Lock()
		defer st.mu.Unlock()
		t.heard++
		switch d.From {
		case FromXbin:
			t.row++
		case FromSubagent: // its own sub-agent's: nobody else's thought
		default:
			t.row = 0
		}
	case agent.EvTurnEnd:
		var d struct{ StopReason string }
		well := json.Unmarshal(e.Data, &d) == nil && d.StopReason != "error" && d.StopReason != "cancelled"
		st.mu.Lock()
		t.well = well
		st.mu.Unlock()
	}
}

// restsLocked: the last turn ended by itself, nothing goes in next, and the
// session goes on (st.mu held).
func (st *agentState) restsLocked() bool {
	h := &st.hold
	return h.tell.well && !h.open && h.pending == 0 && !h.ended && !st.killed.Load() &&
		len(st.queue) == 0 && !st.flushing && !st.det.Running()
}

// AgentRest says whether agent session id rests after a turn that ended by
// itself, and marks the moment for AgentTell; or whether its turn goes on (it
// may wait for its person), or the next one is about to begin with messages
// that are held. Asked after the session let go of its tiles, when its status
// may not say idle yet. Of one that is being opened again it is asked once
// that is done, of the session that goes on for it (StandsFor).
func (m *Manager) AgentRest(id string) (mark uint64, rests, inTurn bool) {
	ctx, cancel := context.WithTimeout(context.Background(), restartWait)
	defer cancel()
	_, st, err := m.agentOf(m.standsFor(ctx, id, true))
	if err != nil {
		return 0, false, false
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	h := &st.hold
	return h.tell.heard, st.restsLocked(), !h.ended && !st.killed.Load() && (h.open || h.pending > 0 || len(st.queue) > 0 || st.flushing)
}

// AgentTell starts a turn of session id with text, xbind's own words, unless
// anything went in since AgentRest answered mark, the session doesn't rest
// any more, or xbind has started its last tellRow turns. It says whether the
// agent was told.
func (m *Manager) AgentTell(ctx context.Context, id string, mark uint64, text string) bool {
	if now := m.standsFor(ctx, id, true); now != id {
		id, mark = now, 0 // what was asked of the other one says nothing of this one
		mark, _, _ = m.AgentRest(id)
	}
	_, st, err := m.agentOf(id)
	if err != nil {
		return false
	}
	may := func() bool {
		st.mu.Lock()
		defer st.mu.Unlock()
		t := &st.hold.tell
		return st.restsLocked() && t.heard == mark && t.row < tellRow
	}
	for { // the turn.end is logged a moment before the status that says idle
		next := st.log.Wait()
		if !may() {
			return false
		}
		if !st.busy() {
			break
		}
		select {
		case <-next:
		case <-st.done:
			return false
		case <-ctx.Done():
			return false
		}
	}
	release, err := m.ReservePrompt(id) // a message that comes now goes in after this one
	if err != nil {
		return false
	}
	defer release()
	if !may() {
		return false
	}
	if _, err := m.AgentPromptWith(ctx, id, agent.Prompt{Text: text, From: FromXbin}); err != nil {
		slog.Info("agent session: xbind's message was not taken", "id", id, "err", err)
		return false
	}
	return true
}
