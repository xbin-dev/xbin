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
// demo made is ever signed in to this way (its id and its uid are kept
// with the demo's state, internal/tempdemo): a
// workspace whose accounts were made by people keeps signing them in at
// /login, with the knob set or not. And the sessions opened here stay the
// link's own (auth/link.go): rotating the owner token or turning token
// sign-in off ends them, as either ends the token's cookie elsewhere.
// The vault's half is boot's (internal/boot/tempdemo.go).

import (
	"errors"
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
//
// Which account is the demo's is kept by id AND by uid: an id can be given
// out again, and its uid is what tells one account of a name from the next
// (users/uid.go — store-owned, never taken from an API body, gone with the
// record). An `admin` that a person made after the demo's was removed is
// theirs, never the link's.
func (s *Server) demoUser(create bool) (u users.User, why string, err error) {
	if s.TempDemo == nil || s.Auth == nil || s.Auth.NoAuth() || s.Auth.Users == nil {
		return u, "this workspace is not a temporary demo", nil
	}
	s.demoMu.Lock()
	defer s.demoMu.Unlock()
	st := s.Auth.Users
	id, uid := s.TempDemo.Account()
	if got, ok := st.Get(id); id != "" && ok {
		switch {
		case uid == "" && st.Count() == 1 && got.LastLogin == 0:
			// xbind stopped between making the account and recording its
			// uid: the workspace's only account, never signed in to
			if got, err = s.demoRecord(got.ID); err != nil {
				return u, "", err
			}
		case uid == "" || got.UID != uid:
			return u, "the demo's account was removed, and the account of its name was made by a person: sign in at /login", nil
		}
		if !got.IsAdmin() || got.Disabled {
			return u, "the demo's account is no longer an enabled admin: sign in at /login", nil
		}
		return *got, "", nil
	}
	// none recorded, or the one recorded is gone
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
	// recorded as being made first: a stop between the two is picked up above
	if err := s.TempDemo.SetAccount(demoID, ""); err != nil {
		return u, "", err
	}
	// the first account or nothing: what a person made meanwhile is never replaced
	if _, err := st.CreateFirst(users.User{ID: demoID, Name: demoID, Role: users.RoleAdmin}, pass); err != nil {
		_ = s.TempDemo.SetAccount("", "")
		if errors.Is(err, users.ErrNotFirst) {
			return u, "this workspace's accounts were not made by the demo: sign in at /login", nil
		}
		return u, "", err
	}
	made, err := s.demoRecord(demoID)
	if err != nil {
		return u, "", err
	}
	slog.Info("temporary demo: made the demo's account (its password is random and kept nowhere: the sign-in link signs in as it)", "user", made.ID)
	if s.PeopleChanged != nil {
		s.PeopleChanged()
	}
	return *made, "", nil
}

// demoRecord gives the demo's account its uid and records it as the demo's.
func (s *Server) demoRecord(id string) (*users.User, error) {
	uid, err := s.Auth.Users.EnsureUID(id, "")
	if err != nil {
		return nil, err
	}
	if err := s.TempDemo.SetAccount(id, uid); err != nil {
		return nil, err
	}
	u, ok := s.Auth.Users.Get(id)
	if !ok {
		return nil, errors.New("the demo's account was removed while it was being made")
	}
	return u, nil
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
// account, so the link leads to the same person from any browser. It is a
// link session (auth/link.go): rotating the owner token or turning token
// sign-in off ends it, as they end the link. A browser the link already
// signed in keeps its session: opening the link again opens no second one.
func (s *Server) linkSession(r *http.Request, tok string) string {
	u, why, err := s.demoUser(false)
	if why != "" || err != nil {
		return tok
	}
	if c, err := s.Auth.SessionCookie(r); err == nil && s.Auth.LinkSessionOf(c.Value, u.ID) {
		return c.Value
	}
	ip := s.ClientIP(r)
	s.touchLogin(u.ID, "demo")
	slog.Info("temporary demo: the sign-in link signed a browser in as the demo's account", "user", u.ID, "ip", ip)
	return s.Auth.NewLinkSession(u.ID, ip)
}

// demoLoginNote is what the sign-in page adds in a temporary demo whose
// account the link signs in to: its person has no password to type there
// (their session ended, or the token was rotated under them), and without
// it the page is a dead end for them.
func (s *Server) demoLoginNote() string {
	if _, why, err := s.demoUser(false); why != "" || err != nil || s.Auth.TokenLoginDisabled() {
		return ""
	}
	return pageAlert("info", "This is a temporary demo workspace: open its sign-in link to get back in. If that link no longer works, whoever set the demo up has a new one.")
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
	s.setSessionCookie(w, r, s.Auth.NewLinkSession(u.ID, ip)) // replaces this browser's copy of the token, and ends when the link does (auth/link.go)
	slog.Info("temporary demo: this browser now signs in as the demo's account", "user", u.ID, "ip", ip)
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, http.StatusOK, map[string]any{"user": map[string]string{"id": u.ID, "name": u.Name, "role": u.Role}})
}
