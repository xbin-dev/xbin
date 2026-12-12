package server

// firstrun_demo.go — a temporary demo workspace's first run (XBIN_TEMP_DEMO,
// D304; docs/auth.md §Temporary demo workspaces, docs/protocol/users.md
// §First run): nobody is asked for an account. xbind makes one admin
// account, with a password nobody knows, and the workspace's sign-in link
// is how its person gets in — from any browser, as that same account:
//
//	POST /first-run/demo   the owner token's browser session becomes a
//	                       session of the demo's account, which this makes
//	                       when the workspace has no accounts at all — the
//	                       first-run sheet's one call in a demo
//	GET  /login?token=…    the link signs in as the demo's account once it
//	                       exists (linkSession); before, as the token, and
//	                       the sheet makes the call above
//
// Neither gives anything the link's holder didn't have: the owner token is
// the workspace's bootstrap credential and outranks an admin. What changes
// is who its browser sessions are — one account, with a home, a workspace
// agent and tiles of its own, instead of the token. Only the account the
// demo made is ever signed in to this way (its id is kept with the demo's
// state, internal/tempdemo): a workspace whose accounts were made by
// people keeps signing them in at /login, with the knob set or not.
// The vault's half is boot's (internal/boot/tempdemo.go).

import (
	"log/slog"
	"net/http"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/tempdemo"
	"github.com/xbin-dev/xbin/internal/users"
)

// demoID is the account a temporary demo's first run makes: the id the
// first-run sheet starts with.
const demoID = "admin"

// demoUser answers the account a temporary demo signs its link's browsers
// in as, or why there is none (why, for the caller; err, a failure to make
// it). create makes it when the workspace has no accounts at all — the
// sheet's POST; the link itself makes nothing.
func (s *Server) demoUser(create bool) (u users.User, why string, err error) {
	if s.TempDemo == nil || s.Auth == nil || s.Auth.NoAuth() || s.Auth.Users == nil {
		return u, "this workspace is not a temporary demo", nil
	}
	s.demoMu.Lock()
	defer s.demoMu.Unlock()
	st, id := s.Auth.Users, s.TempDemo.Account()
	if got, ok := st.Get(id); id != "" && ok {
		if !got.IsAdmin() || got.Disabled {
			return u, "the demo's account is no longer an enabled admin: sign in at /login", nil
		}
		return *got, "", nil
	}
	// none recorded, or the one recorded is gone (deleted — or xbind
	// stopped between recording it and making it)
	switch {
	case st.Count() > 0 && id == "":
		return u, "this workspace's accounts were not made by the demo: sign in at /login", nil
	case st.Count() > 0:
		return u, "the demo's account was removed: sign in at /login", nil
	case !create:
		return u, "the demo's account is not made yet", nil
	}
	pass, err := tempdemo.Random()
	if err != nil {
		return u, "", err
	}
	if id == "" { // recorded first: a stop between the two is picked up above
		if err := s.TempDemo.SetAccount(demoID); err != nil {
			return u, "", err
		}
	}
	made, err := st.Upsert(users.User{ID: demoID, Name: demoID, Role: users.RoleAdmin}, pass)
	if err != nil {
		return u, "", err
	}
	slog.Info("temporary demo: made the demo's account (its password is random and kept nowhere: the sign-in link signs in as it)", "user", made.ID)
	if s.PeopleChanged != nil {
		s.PeopleChanged()
	}
	return *made, "", nil
}

// demoBootstrap: in a temporary demo, a browser on the owner token is sent
// through the sheet again whenever the demo's account can take it — a
// cookie from before the account was made (another tab), where the link
// itself was not what brought it here.
func (s *Server) demoBootstrap(p auth.Principal) bool {
	if s.TempDemo == nil || !tokenSession(p) {
		return false
	}
	_, why, err := s.demoUser(false)
	return why == "" && err == nil
}

// linkSession is the cookie the sign-in link sets: the owner token itself
// — or, in a temporary demo whose account exists, a session of that
// account, so the link leads to the same person from any browser.
func (s *Server) linkSession(r *http.Request, tok string) string {
	u, why, err := s.demoUser(false)
	if why != "" || err != nil {
		return tok
	}
	ip := s.ClientIP(r)
	s.touchLogin(u.ID, "demo")
	slog.Info("temporary demo: the sign-in link signed a browser in as the demo's account", "user", u.ID, "ip", ip)
	return s.Auth.NewSession(u.ID, ip)
}

// apiFirstRunDemo — POST /first-run/demo: the first run of a temporary
// demo (file comment). 200 {user: {id, name, role}} with this browser's
// cookie now the account's session. The password it gives a new account
// is answered to nobody.
func (s *Server) apiFirstRunDemo(w http.ResponseWriter, r *http.Request) {
	p, ip := auth.PrincipalOf(r), s.ClientIP(r)
	switch {
	case s.TempDemo == nil:
		WriteError(w, http.StatusConflict, "this workspace is not a temporary demo (XBIN_TEMP_DEMO): its first account is made on the first-run sheet", firstRunDocs)
		return
	case !tokenSession(p):
		WriteError(w, http.StatusForbidden, "only the owner token's browser session is signed in to a demo's account this way; everyone else signs in at /login", firstRunDocs)
		return
	case !firstRunSameOrigin(r):
		WriteError(w, http.StatusForbidden, "a first-run sign-in comes from this workspace's own page", firstRunDocs)
		return
	}
	u, why, err := s.demoUser(true)
	if err != nil {
		slog.Error("temporary demo: the demo's account could not be made", "err", err)
		WriteError(w, http.StatusInternalServerError, "the demo's account could not be made: "+err.Error(), firstRunDocs)
		return
	}
	if why != "" {
		WriteError(w, http.StatusConflict, why, firstRunDocs)
		return
	}
	s.touchLogin(u.ID, "demo")
	s.setSessionCookie(w, r, s.Auth.NewSession(u.ID, ip)) // replaces this browser's copy of the token; the token itself stays valid
	slog.Info("temporary demo: this browser now signs in as the demo's account", "user", u.ID, "ip", ip)
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, http.StatusOK, map[string]any{"user": map[string]string{"id": u.ID, "name": u.Name, "role": u.Role}})
}
