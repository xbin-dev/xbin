package server

import (
	"bytes"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

// covers D355 — the context debugger's page is xbind's own: GET
// /xbin/trace serves web/trace.html byte for byte to every signed-in
// principal (no HTML transform), top-level only (frame-ancestors 'none',
// X-Frame-Options DENY, COOP) under a CSP of 'self' alone with the kit's
// module worker allowed, and nothing more; a signed-out browser goes to
// sign in and back here; /vendor/ never serves the page, while its modules
// (the opener, /vendor/trace/open.js, which xbind's chrome loads too) come
// from /vendor/; an embedded tree without the page answers 404.
func TestTracePage(t *testing.T) {
	page := []byte("<!doctype html><title>Diagnose context</title><script type=\"module\" src=\"/vendor/trace-page.js\"></script>\n")
	for _, mode := range []string{TileAssetsLegacy, TileAssetsTokens, TileAssetsOrigins} {
		t.Run(mode, func(t *testing.T) {
			w := newAssetWS(t, mode)
			w.s.WebFS = fstest.MapFS{
				tracePageFile:     {Data: page},
				"trace-page.js":   {Data: []byte("export {};\n")},
				"trace/open.js":   {Data: []byte("export {};\n")},
				"partitions.html": {Data: []byte("<p>partitions</p>")},
			}
			w.do("/healthz") // builds the handler
			if !slices.Contains(w.s.CoreRoutes(), "GET "+TracePagePath) {
				t.Fatalf("GET %s isn't a core route: %v", TracePagePath, w.s.CoreRoutes())
			}
			for _, who := range []string{"ana", "bob"} {
				rec := w.do(TracePagePath, w.session(who), hdr("Accept", "text/html"), hdr("Sec-Fetch-Dest", "document"))
				if rec.Code != 200 || !bytes.Equal(rec.Body.Bytes(), page) {
					t.Fatalf("%s: %d %q (a transform?)", who, rec.Code, rec.Body.String())
				}
				h := rec.Header()
				csp := h.Get("Content-Security-Policy")
				for _, d := range []string{"frame-ancestors 'none'", "script-src 'self'", "default-src 'self'", "worker-src 'self'", "object-src 'none'", "base-uri 'none'", "connect-src 'self'"} {
					if !strings.Contains(csp, d) {
						t.Errorf("%s: CSP %q lacks %q", who, csp, d)
					}
				}
				for _, bad := range []string{"unsafe-eval", "script-src 'self' 'unsafe-inline'", "blob:", "http:", "https:", "*"} {
					if strings.Contains(csp, bad) {
						t.Errorf("%s: CSP %q allows %q", who, csp, bad)
					}
				}
				if h.Get("X-Frame-Options") != "DENY" || h.Get("Cross-Origin-Opener-Policy") != "same-origin" ||
					h.Get("X-Content-Type-Options") != "nosniff" || !strings.HasPrefix(h.Get("Content-Type"), "text/html") {
					t.Errorf("%s: headers %v", who, h)
				}
			}
			if rec := w.do(TracePagePath, hdr("Accept", "text/html")); rec.Code != 302 || rec.Header().Get("Location") != "/login?next=%2Fxbin%2Ftrace" {
				t.Errorf("signed out: %d %v", rec.Code, rec.Header())
			}
			if rec := w.do(TracePagePath); rec.Code != 401 {
				t.Errorf("signed out, no browser: %d", rec.Code)
			}
			for _, u := range []string{"/vendor/trace.html", "/vendor/vendor/trace.html"} {
				if rec := w.do(u); rec.Code != 404 {
					t.Errorf("%s: %d, want 404 (the page is served only at %s)", u, rec.Code, TracePagePath)
				}
			}
			for _, m := range []string{"/vendor/trace-page.js", "/vendor/trace/open.js"} {
				if rec := w.do(m); rec.Code != 200 || !strings.Contains(rec.Header().Get("Content-Type"), "javascript") {
					t.Errorf("%s: %d %q", m, rec.Code, rec.Header().Get("Content-Type"))
				}
			}
			w.s.WebFS = fstest.MapFS{"partitions.html": {Data: []byte("<p>x</p>")}}
			if rec := w.do(TracePagePath, w.session("ana"), hdr("Accept", "text/html")); rec.Code != 404 {
				t.Errorf("no page file: %d", rec.Code)
			}
		})
	}
}
