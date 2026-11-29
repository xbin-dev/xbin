package term

// signinwait.go — a session the person's workspace agent started that turns
// out signed out (D267; docs/agent-signins.md). Its coding agent says so —
// the status carries the login (sdk/acp: a session refused as signed out, a
// prompt answered -32000, the vendor refusing the credential it was
// started on) — and only its person can sign it in: the agent can't, and
// must never be handed the link, the code or a key. So xbind:
//
//   - marks the session as waiting for its person's sign-in: its row says
//     needsSignin (GET /term/sessions, the compact read the agent polls),
//     its status change says it (the dock's Waiting for you, the agent's
//     backend is told), and it clears once the coding agent works again;
//   - keeps the brief: the first prompt the person approved the start with
//     is held while a turn of it hasn't run — refused signed out, it waits
//     here, and goes in once the session is signed in: the restart that
//     brings the sign-in in (signinbind.go, the card) sends it, and so does
//     the first turn that works without one (a sign-in of the CLI's own).
//
// Only a session the agent started waits: one the person opened shows them
// the sign-in card, and they send their message again themselves.

import (
	"context"
	"encoding/json"

	"github.com/xbin-dev/xbin/internal/agent"
)

// briefHold is a workspace agent's start's first prompt, kept until a turn
// of it ran (agentState.brief, under its mu).
type briefHold struct {
	p    agent.Prompt
	sent bool   // handed to the agent: the end of its turn decides
	mark uint64 // the log's last event before it was handed over
	seen bool   // its user message was logged after mark: the next turn's end is its own
}

// holdBrief keeps p as the brief of agent session id, as it is handed over.
func (m *Manager) holdBrief(id string, p agent.Prompt) {
	s, st, err := m.agentOf(id)
	if err != nil || s.origin == "" {
		return
	}
	st.mu.Lock()
	st.brief = &briefHold{p: p, sent: true, mark: st.log.Last()}
	st.mu.Unlock()
}

// heldBrief is the brief s holds for its person's sign-in (nil: none): what
// a restart carries into the session that takes its place.
func (s *Session) heldBrief() *agent.Prompt {
	st := s.agent
	if st == nil || s.origin == "" {
		return nil
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if b := st.brief; b != nil && !b.sent && st.wait {
		p := b.p
		return &p
	}
	return nil
}

// carryBrief gives the session a restart opened (id) the brief the one it
// replaced held, and sends it.
func (m *Manager) carryBrief(id string, p agent.Prompt) {
	s, st, err := m.agentOf(id)
	if err != nil || s.origin == "" {
		return
	}
	st.mu.Lock()
	st.brief = &briefHold{p: p}
	st.mu.Unlock()
	go m.sendBrief(s)
}

// sendBrief hands the held brief to the agent (once it is up).
func (m *Manager) sendBrief(s *Session) {
	st := s.agent
	st.mu.Lock()
	b := st.brief
	if b == nil || b.sent {
		st.mu.Unlock()
		return
	}
	b.sent, b.seen, b.mark = true, false, st.log.Last()
	p := b.p
	st.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), flushTimeout)
	defer cancel()
	if _, err := m.AgentQueue(ctx, s.ID, p, false); err != nil {
		st.mu.Lock()
		if st.brief == b {
			b.sent = false // still held: the next turn that works sends it
		}
		st.mu.Unlock()
		s.logEvent(m, agent.New(EvNotice, noticeData{Text: "The brief your person approved for this session was not sent yet: " + err.Error()}))
	}
}

// noteWait follows what a logged event says of the session's sign-in: a
// status says whether the coding agent is signed out (its login), and a
// turn's end decides the held brief. It runs as the event is logged
// (logOne), after the log has it.
func (s *Session) noteWait(m *Manager, e agent.Event) {
	st := s.agent
	if s.origin == "" || st == nil {
		return
	}
	switch e.Type {
	case agent.EvMessageDelta:
		var d struct{ Role string }
		if json.Unmarshal(e.Data, &d) != nil || d.Role != "user" {
			return
		}
		st.mu.Lock()
		if b := st.brief; b != nil && b.sent && !b.seen && e.Seq > b.mark {
			b.seen = true
		}
		st.mu.Unlock()
	case agent.EvStatus:
		var d struct {
			Status string
			Login  *struct{ Needed bool } `json:"login"`
		}
		_ = json.Unmarshal(e.Data, &d)
		out := d.Login != nil && d.Login.Needed
		over := d.Status == agent.StatusIdle || d.Status == agent.StatusError
		st.mu.Lock()
		was := st.wait
		st.wait = out
		send := false
		if b := st.brief; b != nil && over {
			switch {
			case b.sent && b.seen && out:
				b.sent, b.seen = false, false // refused signed out: held for its person's sign-in
			case b.sent && b.seen:
				st.brief = nil // its turn ran — or failed for another reason, which the session says
			case !b.sent && !out && d.Status == agent.StatusIdle:
				send = true // a turn worked since (the CLI's own sign-in): it goes now
			}
		}
		st.mu.Unlock()
		if was != out {
			m.changed("rename", s) // the row's needsSignin moved: clients read it again
		}
		if send {
			go m.sendBrief(s)
		}
	}
}

// waitsSignin reports a session its person's workspace agent started whose
// coding agent says it is signed out (st.mu held).
func (st *agentState) waitsSigninLocked(origin string) bool { return origin != "" && st.wait }
