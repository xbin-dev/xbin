package push

// AgentRun is the one notification of a scheduled tile-agent job's run
// (D346, internal/agentjobs): how it ended — or that its agent waits for
// the person, which the end's notification then replaces (the same
// collapse id). It is an agent session's notification (kind agent.turn,
// the agent sessions' budget, like a turn's end); the run's session pushes
// nothing of its own. link is workspace-relative: agent/<session> (the
// session, live or in history), agent-jobs/<job> (a run with no session).
// Nothing is sent while push is off, or to a disabled or unknown account.
func (s *Service) AgentRun(user, title, body, link, collapse string) {
	if s == nil || user == "" || !s.Enabled() {
		return
	}
	if _, ok := s.account(user); !ok {
		return
	}
	s.agentPush(note{user: user, kind: KindAgentTurn, title: title, body: body, link: link, collapse: collapse}, collapse)
}
