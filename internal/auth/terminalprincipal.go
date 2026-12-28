package auth

// TerminalPrincipal is what a bearer of a terminal token authenticates as —
// the very principal a Bearer request with it gets — for xbind's own work
// done as a session: a tile agent's tools (D343) are judged as that
// session's `bx` would be. ok false: no live terminal's token, or one
// naming a user who no longer exists or is disabled.
func (a *Auth) TerminalPrincipal(token string) (Principal, bool) {
	id, ok := a.lookupTerminal(token)
	if !ok {
		return Principal{}, false
	}
	return a.terminalPrincipal(id, token)
}

// RevokeTerminal drops a terminal token (the session ended), and with it the
// frame tokens it minted (terminalGen).
func (a *Auth) RevokeTerminal(token string) {
	a.mu.Lock()
	a.dropTerminalLocked(token)
	a.mu.Unlock()
}

func (a *Auth) dropTerminalLocked(token string) {
	delete(a.terminals, token)
	delete(a.termRefs, TerminalRef(token))
}

func (a *Auth) lookupTerminal(token string) (termID, bool) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	id, ok := a.terminals[token]
	return id, ok
}

// terminalPrincipal builds the element principal for a terminal token. Like a
// frame token, one naming a user who no longer exists (or is disabled) is
// rejected — deleting/disabling a user kills their live shells' API access.
// The user's Access rides along so per-tile gates beyond the terminal's own
// tile follow the DRIVING human, not a blanket element pass.
func (a *Auth) terminalPrincipal(id termID, token string) (Principal, bool) {
	p := Principal{Component: id.component, UserID: id.userID, Via: "terminal", Deployment: id.deployment, TermRef: TerminalRef(token)}
	if id.userID != "" {
		if _, found := a.userSnapshot(id.userID); !found {
			return Principal{}, false
		}
		p.Access = a.accessSnapshot(id.userID)
	}
	return p, true
}
