package server

// delegaterole.go — who the person behind a delegation actor is, as their
// agent's state says it (delegateapi.go's GET /delegate/state).

import "github.com/xbin-dev/xbin/internal/auth"

// mayOptInAdmin: a workspace admin or an org's admin.
func mayOptInAdmin(p auth.Principal) bool {
	p.Agent = "" // the person behind a delegate
	return p.IsAdmin() || p.Access != nil && len(p.Access.AdminOrgs()) > 0
}

// workspaceAdmin: the person behind p (their agent included) is a
// workspace admin — whose acts a wipe at once and the admin console are.
func workspaceAdmin(p auth.Principal) bool {
	p.Agent = ""
	return p.IsAdmin()
}
