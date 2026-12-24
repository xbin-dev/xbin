package server

// agentwarm.go — a person's workspace agent is started a moment before they
// ask for it (D415): when their shell reads whether they have one (GET
// /delegate/state, on every load and after every restart of xbind), when
// the dock opens (the same read) and when the agent's page is served to
// them. What starts, and within which bounds, is boot's (AgentWarm); here is
// only who: a person whose agent could act for them now.

// AgentWarmHooks are boot's part, each optional.
type AgentWarmHooks struct {
	// AgentWarm starts user's workspace agent in the background, when theirs
	// is one to start ahead; it answers whether it is.
	AgentWarm func(user string) bool
	// AgentSwitched is told that agents were turned on in the workspace.
	AgentSwitched func()
}

// WarmAgent starts user's workspace agent ahead of their first request, if
// they have one that is on, not paused and not held, and it is one to start
// ahead: true then, and their shell makes the dock ready too (GET
// /delegate/state's ahead). It returns at once.
func (s *Server) WarmAgent(user string) bool {
	h := s.agentHolder()
	if s.AgentWarm == nil || user == "" || h == "" || s.Delegation == nil || !s.Delegation.Workspace().Enabled ||
		s.Delegation.State(user).Paused || !s.userHasAgent(user, h) || s.agentHeldKind(h) != "" {
		return false
	}
	return s.AgentWarm(user)
}
