package boot

import (
	"github.com/xbin-dev/xbin/internal/agentprefs"
	"github.com/xbin-dev/xbin/internal/agenttools"
	"github.com/xbin-dev/xbin/internal/term"
)

// subagentTools registers the door's sub-agent tools (D345,
// term/subtools.go): agent_spawn, agent_message, agent_status,
// agent_cancel — offered to xbin Agent's sessions where the workspace's
// policy allows sub-agents (GET/PUT /agents/policy subagents) and the
// person switched them on (their agent preferences' subagents).
func (st *State) subagentTools(r *agenttools.Registry) {
	prefs := st.agentPrefs() // (a reader of the same files the server's store writes, atomically)
	sw := term.SubSwitches{
		Allowed: func() bool { return st.Users == nil || !st.Users.WorkspaceAgents().Subagents.IsOff() },
		Prefs: func(user string) term.SubPrefs {
			if user == "" || user == term.HomeKeyOf("") { // the root token's sessions: no person's switch
				return term.SubPrefs{}
			}
			return subPrefsOf(prefs, user)
		},
	}
	for _, t := range term.SubagentTools(func() *term.Manager { return st.Term }, sw) {
		r.MustRegister(t)
	}
}

// subPrefsOf is user's sub-agent preferences as the tools read them.
func subPrefsOf(prefs *agentprefs.Store, user string) term.SubPrefs {
	a, hidden := prefs.SubagentsOf(user)
	return term.SubPrefs{On: a.On, Harness: a.Harness, Use: a.Use, Hidden: hidden}
}
