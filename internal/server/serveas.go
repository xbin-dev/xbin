package server

// serveas.go — what authed admits once a credential resolved to a
// principal, and xbind's API served in-process as a principal a caller of
// xbind's own vouches for (the door's tools, D343).

import (
	"net/http"
	"strings"

	"github.com/xbin-dev/xbin/internal/auth"
)

// admit is what authed asks of a principal once a credential resolved to
// it, before anything serves the request: false when it answered r itself
// (a refusal).
func (s *Server) admit(w http.ResponseWriter, r *http.Request, p auth.Principal) bool {
	// An admin viewing as a user reads everything the user reads and
	// changes nothing (impersonate.go).
	if p.ReadOnly() && !readOnlyAllowed(r, p) {
		refuseReadOnly(w, r)
		return false
	}
	if s.sealedViewAs(r, p) { // a view-as session opens nothing of a sealed component (sealed.go)
		refuseSealedViewAs(w, r)
		return false
	}
	// A sealed component's page holds a viewer's token: its own backend
	// and nothing of xbind's or another tile's (sealed.go).
	if SealedViewer(p) && !s.sealedViewerAllowed(r, p) {
		refuseSealedViewer(w, r, p)
		return false
	}
	return true
}

// ServeAPIAs serves r, a request for xbind's own API (/api/xbin/…), as p —
// exactly as the API serves it once a credential authenticated as p: the
// admission authed makes, then every gate and handler behind /api/. It is
// for xbind's own callers acting for a credential they hold, never a wider
// one: the door's tools (D343) pass what the agent session's terminal
// token authenticates as at that moment (auth.TerminalPrincipal), so a tool
// is judged as the same `bx` command from that session. Nothing in r
// authenticates it: its credentials are ignored, and so is any X-XBin-*
// header it carries.
func (s *Server) ServeAPIAs(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	if !strings.HasPrefix(r.URL.Path, "/api/xbin/") {
		WriteError(w, http.StatusBadRequest, "ServeAPIAs serves xbind's own API (/api/xbin/…) only")
		return
	}
	for k := range r.Header {
		if k == "Authorization" || k == "Cookie" || strings.HasPrefix(http.CanonicalHeaderKey(k), "X-Xbin-") {
			r.Header.Del(k)
		}
	}
	if s.admit(w, r, p) {
		s.handleAPI(w, r.WithContext(auth.WithPrincipal(r.Context(), p)))
	}
}
