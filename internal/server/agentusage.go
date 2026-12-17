package server

// agentusage.go — the account and plan usage a person's coding agents
// reported over ACP (term/agentaccount.go, D358; docs/protocol/signins.md
// "Plan usage and the account"):
//
//	GET /api/xbin/agent/usage                the caller's, per sign-in source
//	GET /api/xbin/agent/usage?session=<id>   the one their own session reports into
//
// and the `agent-usage` event, each change, to the person's own sockets.
//
// Theirs alone: the route is the saved sign-ins' (signinsTruster — a
// person's own session, app or device, or the root token for its own home;
// never a tile's credentials, a terminal's or an agent session's token,
// view-as, an admin for someone else, or their workspace agent), and the
// event's audience is the same rule (usageEvent.VisibleTo → signinsSelf).
// Nothing of it goes into a session's events or history (term).

import (
	"net/http"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/signins"
	"github.com/xbin-dev/xbin/internal/term"
)

func (s *Server) registerAgentUsageAPI() {
	s.RegisterAPI("GET /agent/usage", s.apiAgentUsage)
}

// apiAgentUsage — GET /agent/usage[?session=<id>]: {usage: [snapshot…]},
// or, for a session, {key, usage: snapshot|null} (key "": not the caller's
// session, or one nothing is kept for — the workspace's LLM connector).
func (s *Server) apiAgentUsage(w http.ResponseWriter, r *http.Request) {
	user := s.signinsTruster(w, r, false)
	if user == "" {
		return
	}
	person := term.HomeKeyOf(user)
	if id := r.URL.Query().Get("session"); id != "" {
		var key string
		var snap *term.AccountSnapshot
		if s.Term != nil {
			key, snap = s.Term.AccountOf(person, id)
		}
		WriteJSON(w, http.StatusOK, map[string]any{"key": key, "usage": snap})
		return
	}
	out := []term.AccountSnapshot{}
	if s.Term != nil {
		kept := map[string]bool{} // a removed sign-in's last word is not answered
		if all, _, err := s.Signins.List(user); err == nil {
			for _, sg := range all {
				kept[sg.ID] = true
			}
		}
		for _, snap := range s.Term.AccountsOf(person) {
			if snap.Source != term.AccountSaved || kept[snap.Signin] {
				out = append(out, snap)
			}
		}
	}
	WriteJSON(w, http.StatusOK, map[string]any{"usage": out})
}

// usageEvent is an `agent-usage` event's data: the snapshot that changed,
// for its person's own sockets.
type usageEvent struct {
	person string
	term.AccountSnapshot
}

// VisibleTo: the person themselves (signinsSelf), or the root token for its
// own home — never an admin, view-as, a tile, a session's token or their
// workspace agent.
func (e usageEvent) VisibleTo(p auth.Principal) bool {
	return e.person != "" && usagePerson(p) == e.person
}

// usagePerson is whose usage p may follow ("": nobody's).
func usagePerson(p auth.Principal) string {
	if term.RootTokenAsks(p) {
		return term.HomeKeyOf(signins.RootTokenUser)
	}
	if u := signinsSelf(p); u != "" {
		return term.HomeKeyOf(u)
	}
	return ""
}

// AgentUsage is the Manager.OnAccount hook: one `agent-usage` event.
func (s *Server) AgentUsage(person string, snap term.AccountSnapshot) {
	if s.Hub == nil {
		return
	}
	s.Hub.Publish(events.Event{Type: "agent-usage", Data: usageEvent{person: person, AccountSnapshot: snap}})
}
