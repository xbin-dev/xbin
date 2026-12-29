package server

// agentrestart.go — an agent session opened again with other sandbox
// settings, tiles or another sign-in (term/agentrestart.go), at once or when
// its turn ends (term/restartwish.go), and what that means for a client that
// still names the session it was (term/restartmove.go).

import (
	"encoding/json"
	"net/http"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/term"
)

func (s *Server) registerAgentRestart() {
	s.RegisterAPI("POST /term/sessions/{id}/restart", s.apiAgentRestart)
	s.RegisterAPI("DELETE /term/sessions/{id}/restart", s.apiAgentUnrestart)
}

// now is the session a request about r's {id} is for — itself, or the one it
// was opened again as; it waits for a restart under way — and makes it the
// request's. For what a person says to a session or stops in it, never for a
// read of its log, which is that one session's.
func (s *Server) now(r *http.Request) string {
	id := r.PathValue("id")
	if s.Term != nil {
		id = s.Term.SessionNow(r.Context(), auth.PrincipalOf(r), id)
		r.SetPathValue("id", id)
	}
	return id
}

// apiAgentRestart restarts an agent session with other sandbox pickers
// {net?, api?, gpu?, vm?} (fixed when a sandbox starts; vm absent = keep): the session ends and a
// new one opens on the same tile with the same provider, mode, settings and
// name — resuming the conversation where the agent can reopen its own
// session, told what was said where it can't. Creator only (the new session
// is the caller's). ?deployment= names the new session's target (D127p),
// echoed in SessionInfo; a refused one leaves the session running. {signin}:
// the saved sign-in its person chose for this session on its own sign-in
// card (D267) — the person themselves only, judged by the sign-in rule,
// refused before the session ends (term/signinbind.go). → {session, resumed};
// {when: "idle"} while a turn runs: 202 {session, waits: true}, the session
// as it runs on, its row's restart what waits.
func (s *Server) apiAgentRestart(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Net, GPU string
		API, VM  *bool
		Signin   string
		Tiles    []string // a session on several tiles: all of them from here on (severalapi.go)
		Home     string   // "ask": as a start's, for the tiles it is given
		When     string   // "idle": not before the turn that runs has ended
	}
	if r.ContentLength != 0 && json.NewDecoder(r.Body).Decode(&body) != nil || body.When != "" && body.When != "idle" {
		apiErr(w, http.StatusBadRequest, `need {net?, api?, gpu?, vm?, signin?, tiles?, home?, when?: "idle"}`)
		return
	}
	if body.Signin != "" && !s.switchWho(w, r) { // a switch of its sign-in (D361): its person themselves, before anything else
		return
	}
	id, ok := s.driveOther(w, r)
	if !ok {
		return
	}
	info, resumed, code, err := s.Term.RestartAgentWith(auth.PrincipalOf(r), id, term.AgentRestart{Net: body.Net, GPU: body.GPU, API: body.API == nil || *body.API, VM: body.VM,
		Deployment: r.URL.Query().Get("deployment"), Signin: body.Signin, Tiles: body.Tiles, HomeAsk: body.Home == "ask", WhenIdle: body.When == "idle"}) // the new target (D127p); "" the default
	switch {
	case err != nil:
		agentOpenErr(w, code, err)
	case code == http.StatusAccepted:
		WriteJSON(w, code, map[string]any{"session": info, "waits": true})
	default:
		WriteJSON(w, http.StatusOK, map[string]any{"session": info, "resumed": resumed})
	}
}

// apiAgentUnrestart takes back the restart that waits for the turn's end: who
// may restart the session. 404 where none waits (any more).
func (s *Server) apiAgentUnrestart(w http.ResponseWriter, r *http.Request) {
	id, ok := s.driveOther(w, r)
	if !ok {
		return
	}
	if err := s.Term.CancelRestart(auth.PrincipalOf(r), id); err != nil {
		apiErr(w, agentStatus(err), err.Error())
		return
	}
	WriteOK(w)
}
