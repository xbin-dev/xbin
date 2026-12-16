package auth

// ViaScheduled is the Via of a person acting through a scheduled tile-agent
// job of theirs (D346): the same word as a cron tick's, because both are
// xbind acting on a schedule rather than someone at a client — and every
// rule that refuses a scheduled act ("cron") refuses both. The two never
// meet: a cron tick is an element principal (Component xbin/cron, a Role),
// this one names a person and no component.
const ViaScheduled = "cron"

// ScheduledPrincipal is userID as a scheduled job's run sees them — xbind
// opening a tile agent session for them with nobody connected
// (internal/agentjobs start.go): their id, account and access as they are
// now, Via "cron", and nothing else — no component, no workspace agent, no
// view-as, never the root token. ok false: the account is gone or disabled.
//
// What it may do follows from that and from where it is used: it is never
// presented over HTTP (no credential carries it; FromRequest never makes
// one), and the scheduler uses it for exactly two calls — opening the run's
// session on the job's tile (term.Manager.OpenAgentWith, which judges it as
// the person: terminal level on the tile, their orgs' harness rules, their
// session pool, the connector's rules for them) and handing that session
// the job's prompt. What it can't: carry a saved sign-in (the sign-in rule
// serves only a person's own session, and refuses "cron"), pass as the
// person's own signed-in session (enabling a job, editing one or running
// it now want Via session, device or app: agentjobs personOwn), or reach
// anything as an element.
func (a *Auth) ScheduledPrincipal(userID string) (Principal, bool) {
	if userID == "" {
		return Principal{}, false
	}
	u, ok := a.userSnapshot(userID) // live: disabled or deleted is nobody
	if !ok {
		return Principal{}, false
	}
	return Principal{UserID: userID, User: u, Access: a.accessSnapshot(userID), Via: ViaScheduled}, true
}
