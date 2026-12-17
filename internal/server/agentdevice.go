package server

import (
	"net/http"

	"github.com/xbin-dev/xbin/internal/auth"
)

// A Codex session's "Sign in with ChatGPT" (term/signindevice.go): its
// adapter's device-code sign-in, for the session's own person alone — the
// page and the code are in these answers and nowhere else (never the
// session's events or history). docs/protocol/agents.md → "Device-code
// sign-in".

func (s *Server) registerDeviceSignin() {
	s.RegisterAPI("POST /term/sessions/{id}/signin/device", s.apiDeviceSignin)
	s.RegisterAPI("GET /term/sessions/{id}/signin/device", s.apiDeviceSigninGet)
	s.RegisterAPI("DELETE /term/sessions/{id}/signin/device", s.apiDeviceSigninCancel)
}

// apiDeviceSignin starts it (or, one of the caller's under way, gives its
// code again): 202 {state: waiting, device: {url, code, message, link},
// until}, or 200 with the state it ended in (done: the adapter was signed
// in already; failed: why, refused).
func (s *Server) apiDeviceSignin(w http.ResponseWriter, r *http.Request) {
	if s.Term == nil {
		apiErr(w, http.StatusNotImplemented, "no agent sessions here")
		return
	}
	st, code, err := s.Term.DeviceSignin(auth.PrincipalOf(r), r.PathValue("id"))
	if err != nil {
		apiErr(w, code, err.Error())
		return
	}
	if st.State != "waiting" {
		code = http.StatusOK
	}
	noStore(w)
	WriteJSON(w, code, st)
}

// apiDeviceSigninGet is the sign-in as the caller sees it: the code only
// for the person who started it.
func (s *Server) apiDeviceSigninGet(w http.ResponseWriter, r *http.Request) {
	if s.Term == nil {
		apiErr(w, http.StatusNotImplemented, "no agent sessions here")
		return
	}
	st, code, err := s.Term.DeviceSigninState(auth.PrincipalOf(r), r.PathValue("id"))
	if err != nil {
		apiErr(w, code, err.Error())
		return
	}
	noStore(w)
	WriteJSON(w, http.StatusOK, st)
}

// apiDeviceSigninCancel ends the sign-in under way (the adapter cancels
// its login); none under way is fine.
func (s *Server) apiDeviceSigninCancel(w http.ResponseWriter, r *http.Request) {
	if s.Term == nil {
		apiErr(w, http.StatusNotImplemented, "no agent sessions here")
		return
	}
	if code, err := s.Term.DeviceSigninCancel(auth.PrincipalOf(r), r.PathValue("id")); err != nil {
		apiErr(w, code, err.Error())
		return
	}
	WriteOK(w)
}

// noStore keeps an answer that carries a device code out of every cache.
func noStore(w http.ResponseWriter) { w.Header().Set("Cache-Control", "no-store") }
