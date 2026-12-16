package server

// harnessapi.go — the coding agents' managed versions (D339; the store:
// internal/harness; docs/protocol/harnesses.md):
//
//	GET  /api/xbin/agent/harnesses                 the store: each harness's built-in, active and latest versions, its state, its kept releases
//	POST /api/xbin/agent/harnesses/check           check every harness's latest now
//	POST /api/xbin/agent/harnesses/{id}/update     install the latest and activate it (202; 409 while an install runs)
//	POST /api/xbin/agent/harnesses/{id}/use        {"release": "builtin" | "<id>"}: switch, no download
//	POST /api/xbin/agent/harnesses/alert/dismiss   end the admins' alert of a failed auto-update
//
// A workspace admin's, in their own session (personAdmin: a cookie, a
// device, the root token; the admin console's frame driven by one) — never
// a tile's credential, a terminal or coding agent, a person's workspace
// agent, someone viewing as another, an org's admin who isn't the
// workspace's. The alert's dismissal also takes the shell an admin drives,
// which shows it (AdminShell, as the LLM connector's setup alert).

import (
	"errors"
	"net/http"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/harness"
)

const harnessDocs = "/docs/protocol/harnesses.md"

func (s *Server) registerHarnessesAPI() {
	s.RegisterAPI("GET /agent/harnesses", s.apiHarnesses)
	s.RegisterAPI("POST /agent/harnesses/check", s.apiHarnessesCheck)
	s.RegisterAPI("POST /agent/harnesses/{id}/update", s.apiHarnessUpdate)
	s.RegisterAPI("POST /agent/harnesses/{id}/use", s.apiHarnessUse)
	s.RegisterAPI("POST /agent/harnesses/alert/dismiss", s.apiHarnessAlertDismiss)
}

// harnessAdmin is personAdmin, or a 403 (answered).
func (s *Server) harnessAdmin(w http.ResponseWriter, r *http.Request) bool {
	if s.personAdmin(r) {
		return true
	}
	WriteError(w, http.StatusForbidden, "the coding agents' versions are a workspace admin's, in their own session: the settings window, the admin console, or bx signed in as them — never a tile's credential, a terminal, a coding agent or a workspace agent", harnessDocs)
	return false
}

// harnessErr answers one of the store's errors.
func (s *Server) harnessErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, harness.ErrPartOfXbin):
		WriteError(w, http.StatusConflict, "this coding agent is part of xbin: its version is xbind's own, so it updates when xbin does — nothing to install or switch", harnessDocs)
	case errors.Is(err, harness.ErrUnknown):
		WriteError(w, http.StatusNotFound, "no such coding agent (GET /api/xbin/agent/harnesses lists them)", harnessDocs)
	case errors.Is(err, harness.ErrNoRelease):
		WriteError(w, http.StatusNotFound, "no such release of this coding agent: \"builtin\", or the id of one it keeps (GET /api/xbin/agent/harnesses lists them)", harnessDocs)
	case errors.Is(err, harness.ErrBusy):
		WriteError(w, http.StatusConflict, "another coding agent is being installed: one install runs at a time, try again when it is done", harnessDocs)
	case errors.Is(err, harness.ErrUnavailable):
		WriteError(w, http.StatusServiceUnavailable, s.Harnesses.View().Reason, harnessDocs)
	default:
		WriteError(w, http.StatusInternalServerError, err.Error(), harnessDocs)
	}
}

// apiHarnesses: the store; an admin opening it checks again when the last
// check is over 6 hours old (in the background) — but not a peek
// (?peek=1: the settings window's navigation badge, which is no visit to
// the section, D340).
func (s *Server) apiHarnesses(w http.ResponseWriter, r *http.Request) {
	if !s.harnessAdmin(w, r) {
		return
	}
	if r.URL.Query().Get("peek") != "1" {
		s.Harnesses.Opened()
	}
	WriteJSON(w, http.StatusOK, s.Harnesses.View())
}

// apiHarnessesCheck: every harness's latest now → the store.
func (s *Server) apiHarnessesCheck(w http.ResponseWriter, r *http.Request) {
	if !s.harnessAdmin(w, r) {
		return
	}
	if err := s.Harnesses.Check(r.Context()); err != nil {
		s.harnessErr(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, s.Harnesses.View())
}

// apiHarnessUpdate: install {id}'s latest and activate it → 202, the store
// (its state follows on the `harnesses` event).
func (s *Server) apiHarnessUpdate(w http.ResponseWriter, r *http.Request) {
	if !s.harnessAdmin(w, r) {
		return
	}
	if err := s.Harnesses.Update(r.PathValue("id")); err != nil {
		s.harnessErr(w, err)
		return
	}
	WriteJSON(w, http.StatusAccepted, s.Harnesses.View())
}

// apiHarnessUse: {"release": "builtin" | "<id>"} → the store.
func (s *Server) apiHarnessUse(w http.ResponseWriter, r *http.Request) {
	if !s.harnessAdmin(w, r) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	var body struct {
		Release string `json:"release"`
	}
	if err := DecodeJSON(r, &body); err != nil || body.Release == "" {
		WriteError(w, http.StatusBadRequest, `need {"release": "builtin" | "<release id>"}`, harnessDocs)
		return
	}
	if err := s.Harnesses.Use(r.PathValue("id"), body.Release); err != nil {
		s.harnessErr(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, s.Harnesses.View())
}

// apiHarnessAlertDismiss: the alert is gone (each harness's failure stays
// in GET /agent/harnesses) → {dismissed: bool}.
func (s *Server) apiHarnessAlertDismiss(w http.ResponseWriter, r *http.Request) {
	if p := auth.PrincipalOf(r); s.AdminShell == nil || !s.AdminShell(p) {
		if !s.harnessAdmin(w, r) {
			return
		}
	}
	WriteJSON(w, http.StatusOK, map[string]bool{"dismissed": s.Harnesses.DismissAlert()})
}

// HarnessesChanged is the store's Changed hook: one `harnesses` event,
// which says only that GET /agent/harnesses changed — to workspace admins.
func (s *Server) HarnessesChanged() {
	if s.Hub != nil {
		s.Hub.Publish(events.Event{Type: "harnesses", Data: harnessesEvent{}})
	}
}

// harnessesEvent carries nothing: a client reads GET /agent/harnesses. It
// reaches workspace admins' own sockets only.
type harnessesEvent struct{}

func (harnessesEvent) VisibleTo(p auth.Principal) bool {
	return p.IsAdmin() && p.Component == "" && p.Agent == ""
}

// MarshalJSON keeps the event's data an empty object.
func (harnessesEvent) MarshalJSON() ([]byte, error) { return []byte(`{}`), nil }
