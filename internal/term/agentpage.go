package term

// Long conversations (D130): pages of an agent session's log, a command's
// output coalesced like the agent's text, and a resume's replay published
// as one event instead of hundreds.

import (
	"encoding/json"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	sdkacp "github.com/xbin-dev/xbin/sdk/acp"
)

// AgentPage is one page of a live session's log (agent.PageOf): the events
// before seq `before` (0 = the tail), about `limit` of them, cut where the
// clients' folds allow. The tail page carries the requests waiting now.
// The ring alone: AgentPageFor reads the kept log too (agentkept.go).
func (m *Manager) AgentPage(id string, before uint64, limit int) (agent.Page, error) {
	s, st, err := m.agentOf(id)
	if err != nil {
		return agent.Page{}, err
	}
	p := st.log.Page(agent.PageAsk{Before: before, Limit: limit}, st.snap.Open())
	m.tailState(s, st, before, &p)
	return p, nil
}

// tailState adds to the tail page (before 0) what waits now.
func (m *Manager) tailState(s *Session, st *agentState, before uint64, p *agent.Page) {
	if before != 0 {
		return
	}
	p.State.Permissions = st.perms.List()
	p.State.Elicitations = st.drv.PendingElicitations()
	p.State.LLM = st.llmServes() // who serves its model calls (llmhook.go)
	p.State.LLMOffered = st.llmOffered()
	s.mu.Lock() // what it signs in with (signin.go)
	if v := s.signinView(); v != nil {
		p.State.Signin = v
	}
	s.mu.Unlock()
	st.mu.Lock()
	if len(st.queue) > 0 {
		q, _ := json.Marshal(st.queuedLocked())
		p.State.Queue = q
	}
	if w := st.wishLocked(); w != nil {
		p.State.Restart = w
	}
	st.mu.Unlock()
}

// outputChunk reports whether e is a bare output chunk (sdk/acp's
// OutputChunk: a tool.update that carries nothing but outputDelta, and the
// subagent it runs under) — merging two of the same call appends their
// text, exactly what a fold does with the two.
func outputChunk(e agent.Event) (sdkacp.OutputChunk, bool) {
	if e.Type != agent.EvToolUpdate {
		return sdkacp.OutputChunk{}, false
	}
	d, ok := sdkacp.ParseToolEvent(e.Data)
	if !ok {
		return sdkacp.OutputChunk{}, false
	}
	return d.OutputChunk()
}

// replayState is a resumed session's replay: session/load streams the
// earlier turns back before the handshake ends. They are logged like any
// event, but the hub gets one `replayed` event when the replay is over
// (the first status that is not `starting`) instead of each — a replay of
// hundreds would evict every /ws/events subscriber (a 64-event buffer),
// and replayed prompts are not new ones (push, Live Activities).
type replayState struct {
	on          bool
	first, last uint64 // the replayed events held back
}

// replayed reports whether ev is held back from the hub (the replay is on),
// and ends the replay at the status that closes it, publishing `replayed`
// before that status goes out.
func (s *Session) replayed(m *Manager, ev agent.Event) bool {
	st := s.agent
	st.mu.Lock()
	if !st.replay.on {
		st.mu.Unlock()
		return false
	}
	if ev.Type != agent.EvStatus {
		if st.replay.first == 0 {
			st.replay.first = ev.Seq
		}
		st.replay.last = ev.Seq
		st.mu.Unlock()
		return true
	}
	var d struct{ Status string }
	_ = json.Unmarshal(ev.Data, &d)
	st.mu.Unlock()
	if d.Status != "" && d.Status != agent.StatusStarting {
		s.endReplay(m)
	}
	return false
}

// endReplay ends a replay: one `replayed` event on the hub ({first, last}:
// the seqs held back; the log has them), when anything was held back.
func (s *Session) endReplay(m *Manager) {
	st := s.agent
	st.mu.Lock()
	r := st.replay
	st.replay = replayState{}
	st.mu.Unlock()
	if !r.on || r.first == 0 || m.OnEvent == nil {
		return
	}
	data, _ := json.Marshal(map[string]uint64{"first": r.first, "last": r.last})
	s.publish(m, agent.Event{TS: time.Now().UnixMilli(), Type: agent.EvReplayed, Data: data})
}
