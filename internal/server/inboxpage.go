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
