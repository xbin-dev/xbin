package server

// inboxpage.go — the inbox page, GET /xbin/inbox (D347,
// docs/elements.md §The notification inbox): the person's notification
// inbox as a page of xbind's own — the list, its filters, history and
// Restore, a row opening its place in the workspace — for a shell without
// the top bar's chip (a scaffold from before it) and for a direct link.
//
// The same contract as the settings page: web/inbox.html served byte for
// byte (no HTML transform, no principal-specific bytes), reading and acting
// through /api/xbin/notifications… with the signed-in person's session;
// top-level only, a CSP of 'self' alone, and no copy under /vendor/
// (topLevelPage).

import (
	"io/fs"
	"net/http"
)

const (
	// InboxPagePath is where the inbox page is served.
	InboxPagePath = "/xbin/inbox"
	inboxPageFile = "inbox.html" // in the web assets (xbin.WebFS)
)

// A shell without the inbox's chip (a scaffold from before it: the
// workspace keeps its copy until `bx builtin update`) learns of the page
// through one alert a person, as the workspace agent's page was introduced
// (agentpage.go, D232): GET /alerts carries kind inbox-page — the person's
// own session, the shell they drive — and its message names /xbin/inbox in
// words, all such a shell reads of an alert; its Dismiss posts the route.
// xbind can't tell a shell with the chip from one without (a workspace's
// shell is its own copy, and a shell with the chip leaves the alert out by
// itself), so the alert is raised only while it matters: the person has an
// unread important row, or one that waits for them — and never again once
// they opened /xbin/inbox (the page posts the same route as it loads) or
// dismissed it (D347).
const (
	InboxPageAlertKind    = "inbox-page"
	InboxPageDismissRoute = "/notifications/page/dismiss"
	inboxPageAlertMessage = "Notifications wait for you: something important, or something that needs your answer. " +
		"Every notification you get is at " + InboxPagePath + " — what waits for you first, then each tile, with 30 days of history. Dismiss this once you know the way"
)

// InboxPageNotice is the alert's message for user, a person; ok false when
// they get none: no inbox here, they found the page already, or nothing
// important or waiting is unread (the broker's GET /alerts asks, and judges
// who the person behind a request is).
func (s *Server) InboxPageNotice(user string) (message string, ok bool) {
	if user == "" || s.Inbox == nil || s.Inbox.PointerDone(user) {
		return "", false
	}
	c, err := s.Inbox.Counts(user)
	if err != nil || (c.Important == 0 && c.Needs == 0) {
		return "", false
	}
	return inboxPageAlertMessage, true
}

// InboxPageSeen ends the alert for user, for good (the broker's POST
// /notifications/page/dismiss: the alert's Dismiss, and the page itself as
// it loads).
func (s *Server) InboxPageSeen(user string) error {
	return s.Inbox.EndPointer(user)
}

// handleInboxPage serves the page to any signed-in principal: the page
// itself holds nothing of anyone's (the routes it reads answer the person's
// own inbox alone).
func (s *Server) handleInboxPage(w http.ResponseWriter, r *http.Request) {
	b, err := fs.ReadFile(s.WebFS, inboxPageFile)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-cache") // revalidate: it changes on upgrade
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Content-Security-Policy", personPageCSP)
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
	h.Set("Referrer-Policy", "same-origin")
	serveValidated(w, r, b) // its ETag: a reload unchanged is a 304 (D299)
}
