package broker

// agentpagealert.go — the one notice that names the workspace agent's page
// (D232; internal/server agentpage.go): a shell from before the agent's
// chip shows GET /alerts' messages and their Dismiss, so that is how its
// person learns /xbin/agent exists. The server decides whether a person
// gets it (workspace agents on, an agent to show, not dismissed by them);
// the broker decides who the person behind a request is. The notice that
// names the inbox's page, /xbin/inbox, travels the same way (D347;
// internal/server inboxpage.go).

import (
	"errors"
	"net/http"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/inbox"
	"github.com/xbin-dev/xbin/internal/server"
)

// alertPerson is the person a request's alerts are for: their own session,
// app or device, or a trusted chrome frame minted under their own login —
// the shell they drive (chromeFrameDriver). Not the root token (it is
// nobody's agent's person), a view-as session, a tile's frame, a terminal,
// or the agent itself.
func (b *Broker) alertPerson(p auth.Principal) (user string, ok bool) {
	if p.Agent != "" {
		return "", false
	}
	if ownSession(p) { // (agentpolicy.go: not a view-as session, a terminal's or an agent session's token)
		return p.UserID, p.UserID != ""
	}
	if d, ok := b.chromeFrameDriver(p); ok && d.UserID != "" {
		return d.UserID, true
	}
	return "", false
}

func (b *Broker) agentPageAlert(p auth.Principal) []Alert {
	user, ok := b.alertPerson(p)
	if !ok || b.agentPage == nil {
		return nil
	}
	msg, ok := b.agentPage.AgentPageNotice(user)
	if !ok {
		return nil
	}
	return []Alert{{Level: "warn", Kind: server.AgentPageAlertKind, Message: msg, Dismiss: server.AgentPageDismissRoute}}
}

// apiAgentPageDismiss — POST /delegate/page/dismiss: the notice is gone for
// the person, for good. Their own session, or the shell they drive (which
// shows the alert with its Dismiss and posts with its own token). Nothing
// else of their agent changes.
func (b *Broker) apiAgentPageDismiss(w http.ResponseWriter, r *http.Request) {
	user, ok := b.alertPerson(auth.PrincipalOf(r))
	if !ok || b.agentPage == nil {
		server.WriteError(w, http.StatusForbidden, "a person dismisses their own notice: sign in, or use the shell", "/docs/protocol/delegation.md")
		return
	}
	if err := b.agentPage.AgentPageSeen(user); err != nil {
		server.WriteError(w, http.StatusInternalServerError, "the notice can't be dismissed: the agent's settings can't be written", "/docs/protocol/delegation.md")
		return
	}
	server.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (b *Broker) inboxPageAlert(p auth.Principal) []Alert {
	user, ok := b.alertPerson(p)
	if !ok || b.inboxPage == nil {
		return nil
	}
	msg, ok := b.inboxPage.InboxPageNotice(user)
	if !ok {
		return nil
	}
	return []Alert{{Level: "warn", Kind: server.InboxPageAlertKind, Message: msg, Dismiss: server.InboxPageDismissRoute}}
}

// apiInboxPageDismiss — POST /notifications/page/dismiss: the person found
// their inbox's page (the alert's Dismiss, or /xbin/inbox as it loads);
// the alert that names it is never raised for them again. Their own
// session, or the shell they drive.
func (b *Broker) apiInboxPageDismiss(w http.ResponseWriter, r *http.Request) {
	user, ok := b.alertPerson(auth.PrincipalOf(r))
	if !ok || b.inboxPage == nil {
		server.WriteError(w, http.StatusForbidden, "a person dismisses their own notice: sign in, or use the shell", "/docs/protocol/notifications.md")
		return
	}
	if err := b.inboxPage.InboxPageSeen(user); err != nil {
		code := http.StatusInternalServerError
		if errors.Is(err, inbox.ErrOff) {
			code = http.StatusServiceUnavailable
		}
		server.WriteError(w, code, "the notice can't be dismissed: "+err.Error(), "/docs/protocol/notifications.md")
		return
	}
	server.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}
