package server

// agentprefsapi.go — a person's agent preferences (D229; the store and the
// shape: internal/agentprefs; docs/protocol/agents.md):
//
//	GET /api/xbin/agent/prefs   the caller's preferences, defaults filled in
//	PUT /api/xbin/agent/prefs   a JSON merge patch of them → the preferences now
//	DELETE /api/xbin/agent/requests  every model request kept of the caller's
//	                            agent sessions goes (D354; keepRequests off offers it)
//
// Both are a person's own act (partitionclass.go: PersonOnly — their
// session, app or device; never a tile's credentials, view-as or the root
// token): the preferences say what the person's workspace agent may start
// without asking, so nothing but the person writes them, and the agent is
// handed them by xbind (agentprefs.Store), never over this route.

import (
	"io"
	"net/http"

	"github.com/xbin-dev/xbin/internal/agentprefs"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/term"
)

const agentPrefsDocs = "/docs/protocol/agents.md"

func (s *Server) registerAgentPrefsAPI() {
	s.RegisterAPI("GET /agent/prefs", s.apiAgentPrefsGet)
	s.RegisterAPI("PUT /agent/prefs", s.apiAgentPrefsPut)
	s.RegisterAPI("DELETE /agent/requests", s.apiAgentRequestsDelete)
}

// apiAgentRequestsDelete — DELETE /agent/requests: the model requests the
// LLM connector kept of the caller's agent sessions, for their Diagnose
// context (D354), deleted — every session's, running or ended; their
// transcripts stay. The person's own act, as their preferences are.
func (s *Server) apiAgentRequestsDelete(w http.ResponseWriter, r *http.Request) {
	if id := s.agentPrefsPerson(w, r); id != "" {
		if s.Term != nil {
			s.Term.DropPersonTraces(term.HomeKey(auth.PrincipalOf(r)))
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// agentPrefsPerson is the person the request is, or "" after it answered
// why there is none. The partition table already refused every credential
// that isn't a person's own; this holds when the handler is reached some
// other way.
func (s *Server) agentPrefsPerson(w http.ResponseWriter, r *http.Request) string {
	p := auth.PrincipalOf(r)
	switch {
	case s.AgentPrefs == nil:
		WriteError(w, http.StatusNotImplemented, "agent preferences are not enabled", agentPrefsDocs)
	case p.Component != "" || p.Impersonator != "" || p.UserID == "" || p.Via == "terminal" || p.Via == "instance" || p.Via == "frame":
		// (a terminal's or an agent session's token names its person, and is
		// never their own session: an agent must not set what it may do)
		WriteError(w, http.StatusForbidden, "agent preferences are a person's own: sign in and set them yourself — a tile's credentials can't", agentPrefsDocs)
	default:
		return p.UserID
	}
	return ""
}

func (s *Server) apiAgentPrefsGet(w http.ResponseWriter, r *http.Request) {
	if id := s.agentPrefsPerson(w, r); id != "" {
		WriteJSON(w, http.StatusOK, saidPrefs(s.AgentPrefs.Get(id)))
	}
}

func (s *Server) apiAgentPrefsPut(w http.ResponseWriter, r *http.Request) {
	id := s.agentPrefsPerson(w, r)
	if id == "" {
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil {
		WriteError(w, http.StatusRequestEntityTooLarge, "agent preferences are at most 64 KiB", agentPrefsDocs)
		return
	}
	out, err := s.AgentPrefs.Update(id, body)
	if err != nil {
		WriteError(w, http.StatusBadRequest, err.Error(), agentPrefsDocs)
		return
	}
	if s.Term != nil && out.Subagents != nil { // a sub-agent on their sign-in whose basis they just took away ends (D345)
		s.Term.SubagentsChanged(id, term.SubPrefs{On: out.Subagents.On, Use: out.Subagents.Use})
	}
	if s.Term != nil { // their running sessions keep their model requests, or stop, at once (D354)
		s.Term.KeepRequestsChanged(id, out.KeepRequests == nil || *out.KeepRequests)
	}
	WriteJSON(w, http.StatusOK, saidPrefs(out))
}

// saidPrefs is p as the routes answer it: the switch for workflows is always
// said, on too — the app shows it only where xbind knows it (D411).
func saidPrefs(p agentprefs.Prefs) agentprefs.Prefs {
	if p.Workflows == "" {
		p.Workflows = agentprefs.WorkflowsOn
	}
	return p
}

// agentPrefsState adds to a person's delegation state (GET /delegate/state)
// the one preference of theirs their workspace agent follows from it: after
// how long at rest it summarises a conversation (D327), when they set one —
// absent: never set, six hours. The agent reads it there, at most a second
// old, and never reads or writes /agent/prefs.
func (s *Server) agentPrefsState(out map[string]any, user string) map[string]any {
	if v := s.AgentPrefs.IdleCompact(user); v != "" {
		out["idleCompact"] = v
	}
	// …and whether it may send its tile agents on with xbin's presets (D334): said only when they turned it off —
	// absent is yes. The agent is told so before it tries; xbind refuses a preset anyway
	if !s.AgentPrefs.NudgeAllowed(user) {
		out["nudge"] = false
	}
	// …and whether it may see and arrange their own screens (D362): said only when they turned it off — the map
	// leaves their screens out then, and xbind refuses a line on one
	if !s.AgentPrefs.ScreensAllowed(user) {
		out["screens"] = false
	}
	// …and whether it may run workflows (D411): said only when they turned them off
	if !s.AgentPrefs.WorkflowsAllowed(user) {
		out["workflows"] = agentprefs.WorkflowsOff
	}
	// …and past how many tokens one is large, and stops starting agents (D418): said only when set
	if t := s.AgentPrefs.WorkflowTokensOf(user); t != (agentprefs.WorkflowTokens{}) {
		out["workflowTokens"] = t
	}
	return out
}
