package boot

// agentwarm.go — whose workspace agent xbind starts ahead of their first
// click, and when (D415). Two sorts of people, and nobody else, so that a
// workspace that gives everyone an agent makes nothing for those who never
// open theirs:
//
//   - who has used theirs: their partition of it exists. It starts when
//     their shell loads, the dock opens or its page is served
//     (server.WarmAgent) — after a restart of xbind too, which every open
//     shell's reconnect tells. Nothing is looked up or walked at boot;
//   - who was given one by name: an access entry of their own (the admin who
//     turned agents on for themselves, a person an admin chose). It starts,
//     and makes its store, the moment it is theirs — the longest start there
//     is, over before they come.
//
// How many run ahead at once is the runner's (WarmPartition): two at a time,
// up to half of what the caps allow, evicting nobody. One nobody comes to
// stops after the agent's idle time, three minutes.

import (
	"sync"

	"github.com/xbin-dev/xbin/internal/server"
)

// agentGiven is who had an agent by name when last looked at.
type agentGiven struct {
	mu  sync.Mutex
	has map[string]bool
}

// setupAgentWarm wires it, once the server knows which component is the
// agent (AgentHolder).
func (st *State) setupAgentWarm(srv *server.Server) {
	h := st.Sealed.Agent()
	if h == "" || st.Users == nil || st.Hub == nil {
		return
	}
	srv.AgentWarm = st.warmAgent
	srv.AgentSwitched = func() { st.warmGiven(srv, true) }
	st.given.has = map[string]bool{}
	for _, u := range st.Users.GivenByName(h) { // had it before this boot: their shell says when they come
		st.given.has[u] = true
	}
	go st.onUsersEvents(func() { st.warmGiven(srv, false) })
}

// warmGiven starts the agent of each person who has been given one by name
// since the last look; all: of each who has one (agents were just turned
// on).
func (st *State) warmGiven(srv *server.Server, all bool) {
	g := &st.given
	g.mu.Lock()
	defer g.mu.Unlock()
	now := map[string]bool{}
	for _, u := range st.Users.GivenByName(st.Sealed.Agent()) {
		now[u] = true
		if all || !g.has[u] {
			srv.WarmAgent(u)
		}
	}
	g.has = now
}

// warmAgent is Server.AgentWarm.
func (st *State) warmAgent(user string) bool {
	c, ok := st.Reg.Component(st.Sealed.Agent())
	if !ok || st.LLM == nil || !st.LLM.Configured() || !st.startsAhead(user) {
		return false // (no model: the dock shows what is missing, not the agent)
	}
	if _, on := c.Partitioned(); !on {
		return false
	}
	st.Run.WarmPartition(c, "user:"+user)
	return true
}

// startsAhead: user is one of the two sorts of people whose agent does.
func (st *State) startsAhead(user string) bool {
	h := st.Sealed.Agent()
	return st.Broker.HasPartition(h, user) || st.Users.IsGivenByName(user, h)
}
