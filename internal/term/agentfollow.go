package term

import "github.com/xbin-dev/xbin/internal/agent"

// AgentFollow is a session's log for somebody who reads it as it grows
// (GET …/events?follow=1). It holds the log itself: a session leaves the
// directory right after its last event, and who is still writing out the one
// before it reads that one too.
type AgentFollow struct {
	st *agentState
}

// AgentFollow is id's, as long as the caller keeps it.
func (m *Manager) AgentFollow(id string) (*AgentFollow, error) {
	_, st, err := m.agentOf(id)
	if err != nil {
		return nil, err
	}
	return &AgentFollow{st}, nil
}

// Wait is Manager.AgentWait's two channels: take them before Since.
func (f *AgentFollow) Wait() (next, done <-chan struct{}) { return f.st.log.Wait(), f.st.done }

// Since is Manager.AgentEventsAs's events after cursor.
func (f *AgentFollow) Since(cursor uint64, refs bool) (evs []agent.Event, truncated bool) {
	if refs {
		return f.st.log.SinceByRef(cursor)
	}
	return f.st.log.Since(cursor)
}
