package server

// settingspage.go — the settings page, GET /xbin/settings (D341,
// docs/elements.md §The settings window): the settings window's content as
// a page of its own, with xbind's own sections (sign-ins, the workspace
// agent's preferences, the admin console's row; deep links by fragment,
// /xbin/settings#sign-ins) — for any shell, an old one included, whose
// settings menu has none of them. A shell's own sections (appearance,
// account, devices, notifications, this screen) live in the shell.
//
// The same contract as the LLM connector's page: web/settings.html served
// byte for byte (no HTML transform, no principal-specific bytes), reading
// and acting through /api/xbin with the signed-in person's session;
// top-level only, a CSP of 'self' alone, and no copy under /vendor/
// (topLevelPage).

import (
	"io/fs"
	"net/http"
)

const (
	// SettingsPagePath is where the settings page is served.
	SettingsPagePath = "/xbin/settings"
	settingsPageFile = "settings.html" // in the web assets (xbin.WebFS)
)

// handleSettingsPage serves the page to any signed-in principal: the page
// itself holds nothing of anyone's.
func (s *Server) handleSettingsPage(w http.ResponseWriter, r *http.Request) {
	b, err := fs.ReadFile(s.WebFS, settingsPageFile)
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
