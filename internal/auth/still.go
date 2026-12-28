package auth

// Still is p as its credential stands now: its person with the rights they
// have at this moment. false: what let p in is over — the sign-in ended, the
// owner token was rotated, the terminal or agent session closed, the account
// was deleted or disabled. What lasts longer than the check it was let in on
// asks it (an open socket, a call that runs on: internal/server stands.go).
//
// It asks for the credential's generation, not for the token a page sent: a
// page's token is short-lived and the socket it opened isn't. It is no
// activity of the login (CredentialLive). An instance's or a delivery's
// principal has no generation and stands: it ends with its process.
func (a *Auth) Still(p Principal) (Principal, bool) {
	if a.noAuth {
		return p, true
	}
	if p.Via == "terminal" {
		a.mu.RLock()
		id, live := a.terminals[a.termRefs[p.TermRef]]
		a.mu.RUnlock()
		if !live || id.userID != p.UserID {
			return Principal{}, false
		}
	} else if p.Gen != "" && !a.CredentialLive(p.Gen, p.UserID) {
		return Principal{}, false
	}
	if p.UserID == "" {
		return p, true
	}
	u, ok := a.userSnapshot(p.UserID)
	if !ok {
		return Principal{}, false
	}
	if p.User != nil {
		p.User = u
	}
	p.Access = a.accessSnapshot(p.UserID)
	return p, true
}
