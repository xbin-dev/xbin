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
