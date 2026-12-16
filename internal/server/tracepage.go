package server

// tracepage.go — the context debugger's page, GET /xbin/trace (D355,
// docs/protocol/trace.md; "Diagnose context"): a tile agent session's
// trajectory as a page of xbind's own — #s=<session> or #h=<history id>,
// then what to show first — for a deep link and a new tab. The overlay the
// Agent tab opens (/vendor/trace/open.js) is the same debugger over the
// page it is opened from.
//
// The same contract as the inbox and settings pages: web/trace.html served
// byte for byte (no HTML transform, no principal-specific bytes), reading
// through /api/xbin/term/sessions/<id>/trace/… and
// /api/xbin/agent/history/<id>/trace/… with the signed-in person's session
// (who may read a trajectory is those routes' to say); top-level only, and
// no copy under /vendor/ (topLevelPage). Its CSP is the partitions page's
// with what the debugger's kit needs beside it, said outright: a module
// worker of 'self' (the graph's layout off the main thread) — WebGL needs
// no directive — and nothing else: no inline script, no other origin.

import (
	"io/fs"
	"net/http"
)

const (
	// TracePagePath is where the context debugger's page is served.
	TracePagePath = "/xbin/trace"
	tracePageFile = "trace.html" // in the web assets (xbin.WebFS)
	tracePageCSP  = "default-src 'self'; script-src 'self'; worker-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; " +
		"connect-src 'self'; object-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
)

// handleTracePage serves the page to any signed-in principal: the page
// itself holds nothing of anyone's (the routes it reads answer only who may
// read that trajectory).
func (s *Server) handleTracePage(w http.ResponseWriter, r *http.Request) {
	b, err := fs.ReadFile(s.WebFS, tracePageFile)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-cache") // revalidate: it changes on upgrade
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Content-Security-Policy", tracePageCSP)
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
	h.Set("Referrer-Policy", "same-origin")
	serveValidated(w, r, b) // its ETag: a reload unchanged is a 304 (D299)
}
