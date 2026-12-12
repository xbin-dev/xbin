package auth

// link.go — sessions the workspace's sign-in link opens for a temporary
// demo's account (XBIN_TEMP_DEMO, D304; server/firstrun_demo.go).
//
// Everywhere else the link's cookie IS the owner token, so rotating the
// token or turning token sign-in off ends every browser the link ever
// signed in, at once. In a demo the link hands out a session of the demo's
// account instead, and that property has to be kept on purpose: a link
// session is the link's own. It lives only while the link would still
// work — it is ended, with the frame tokens of the tiles it opened, the
// moment the owner token is rotated (RotateOwnerToken) or token sign-in is
// turned off (DropLinkSessions, called where that is switched), and a
// cookie that outlived either is refused when it is next shown
// (sessionUser). A session opened with the account's own password, SSO or
// a device is not a link session and is untouched by both.

import (
	"strings"
	"time"
)

// NewLinkSession is NewSession for a browser the sign-in link signed in as
// a temporary demo's account.
func (a *Auth) NewLinkSession(userID, ip string) string {
	now := time.Now()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.sweepSessionsLocked(now)
	id := a.addSessionLocked(&session{userID: userID, created: now, lastActive: now, ip: ip, lastIP: ip, link: a.ownerGenLocked()})
	a.warmLocked(ip, now)
	return id
}

// linkGoneLocked: s is a link session whose link no longer works — the
// owner token was rotated since, or token sign-in is off (caller holds
// a.mu and read tokenLoginOff before taking it).
func (a *Auth) linkGoneLocked(s *session, tokenLoginOff bool) bool {
	return s.link != "" && (tokenLoginOff || s.link != a.ownerGenLocked())
}

// dropLinkSessionsLocked ends every link session (caller holds a.mu).
func (a *Auth) dropLinkSessionsLocked() int {
	n := 0
	for id, s := range a.sessions {
		if s.link != "" {
			a.dropSessionLocked(id)
			n++
		}
	}
	return n
}

// DropLinkSessions ends every session the sign-in link opened — for the
// moment token sign-in is turned off. It answers how many.
func (a *Auth) DropLinkSessions() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.dropLinkSessionsLocked()
}

// OpenedByLink reports whether the login behind p — a person's own
// session, or a tile's frame under it — was opened by the sign-in link.
// What ends the link (rotating the token, turning token sign-in off) ends
// that login too, so the routes that do either refuse such a caller
// instead of signing it out under its own hands.
func (a *Auth) OpenedByLink(p Principal) bool {
	h, ok := strings.CutPrefix(p.Gen, "s.")
	if !ok || p.UserID == "" {
		return false
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	s := a.sessions[a.gens.sessions[h]]
	return s != nil && s.userID == p.UserID && s.link != ""
}

// LinkSessionOf reports whether id is a live link session of userID: the
// link, opened again in a browser it already signed in, keeps that session
// instead of opening another.
func (a *Auth) LinkSessionOf(id, userID string) bool {
	off := a.TokenLoginDisabled()
	a.mu.RLock()
	defer a.mu.RUnlock()
	s := a.sessions[id]
	return s != nil && !s.bearer && s.userID == userID && s.link != "" && s.impersonator == "" &&
		!a.expiredLocked(s, time.Now()) && !a.linkGoneLocked(s, off)
}
