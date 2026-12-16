package server

// mobilepage.go — the mobile screens page, GET /xbin/mobile (D348,
// docs/elements.md §The mobile screen editor): the xbin app's mobile
// screens of the signed-in person and the editor of one
// (web/bx-mobile-screen.js; /xbin/mobile#<screen> shows that screen) — for
// any shell, an old one included, which has no mobile screens of its own,
// and the link the app's "Edit on the web" opens.
//
// The same contract as the workspace agent's page: web/mobile.html served
// byte for byte (no HTML transform, no principal-specific bytes), reading
// and writing through /api/xbin (the layout pref, /screens) with the
// signed-in person's session; top-level only (frame-ancestors 'none',
// X-Frame-Options DENY, COOP), and no copy under /vendor/ (topLevelPage).
// Its CSP, like the agent page's, may FRAME and nothing more: each card is
// a tile's native runtime document in a sandboxed frame (another origin in
// origins mode); script, style and connect stay 'self'.

import (
	"io/fs"
	"net/http"
)

const (
	// MobilePagePath is where the mobile screens page is served.
	MobilePagePath = "/xbin/mobile"
	mobilePageFile = "mobile.html" // in the web assets (xbin.WebFS)
)

// handleMobilePage serves the page to any signed-in principal (authed): the
// page itself holds nothing of anyone's.
func (s *Server) handleMobilePage(w http.ResponseWriter, r *http.Request) {
	b, err := fs.ReadFile(s.WebFS, mobilePageFile)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-cache") // revalidate: it changes on upgrade
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Content-Security-Policy", agentPageCSP) // 'self' and the frames of tile documents
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
	h.Set("Referrer-Policy", "same-origin")
	serveValidated(w, r, b) // its ETag: a reload unchanged is a 304 (D299)
}
