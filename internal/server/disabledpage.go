package server

// disabledpage.go — the page a switched-off tile's documents are (D351,
// phase 0; the owner's ruling of 2026-12-16). A disabled or hidden tile is
// out of every listing the shell draws and on no screen; its backend is
// stopped and every API call to it answers 409 (proxy). A direct URL to one
// of its pages — a bookmark, "Open full page", a link someone sent, an old
// shell or the app still drawing its card — would otherwise load a page
// whose calls all fail. Instead, while the tile is switched off, a document
// of the tile is xbind's own page saying so and who switches it on again:
// the partition switch page's precedent (partitionpage.go, itself D36's), not
// an HTML transform — no tile HTML is read or touched. The tile's other
// files (scripts, styles, images, which other tiles may import), and its
// HTML read as a file (a fetch, a bearer, another tile's code grant), are
// served as before.
//
// The workspace chrome (root, shell) and the essential tiles under tiles/
// (the admin console, where a tile is enabled again) never get the page:
// switching one of them off must not take away the way back. Nor does a
// system component (xbin/…, docs/sealed.md): it is switched on and off on
// the system page, whose own words say so.
//
// The page informs only: no script, no form (its own CSP says so). It
// follows the theme the viewer's hint cookie names.

import (
	"net/http"
	"strings"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/util"
)

// serveDisabledPage answers a document request for owner's files with the
// switched-off page while owner is disabled or hidden, and reports whether
// it did.
func (s *Server) serveDisabledPage(w http.ResponseWriter, r *http.Request, owner, rel string) bool {
	if owner == "" || isChrome(owner) || strings.HasPrefix(owner, "tiles/") || util.SealedPath(owner) || !partitionDocument(r, owner, rel) {
		return false
	}
	st := s.Reg.LifecycleState(owner)
	if st != registry.StateDisabled && st != registry.StateHidden {
		return false
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-XBin-Lifecycle", st) // as the proxy answers its API calls
	s.setDocCSP(w, r, partitionPageCSP)
	w.WriteHeader(http.StatusConflict)
	_, _ = w.Write([]byte(s.disabledPage(r, owner, st)))
	return true
}

// disabledPage is the page's HTML; every value it shows is escaped.
func (s *Server) disabledPage(r *http.Request, tile, state string) string {
	t := "<code>" + htmlEscape(tile) + "</code>"
	who := "a workspace admin"
	switch owner := s.policy().OwnerOf(tile); {
	case strings.HasPrefix(owner, "org:"):
		who = "a workspace admin, or an admin of <code>" + htmlEscape(owner) + "</code>, which owns it"
	case strings.HasPrefix(owner, "user:"):
		who = "a workspace admin, or its owner, <code>" + htmlEscape(owner) + "</code>"
	}
	var b strings.Builder
	b.WriteString(themed(disabledPageHead, r))
	b.WriteString(`<div class="plate wide notice" role="alert"><div class="logo">` + brandLogo(s.brand(), false) + `</div><div class="main">`)
	b.WriteString(`<h1 class="status">` + svgWarning + htmlEscape(tile) + ` is switched off</h1>`)
	b.WriteString(`<p>` + t + ` is <b>` + htmlEscape(state) + `</b>: its backend is stopped, and it is on no one's screen. Its terminals and agent sessions keep working.</p>`)
	b.WriteString(`<p class="who">Who switches it on again: ` + who + ` — in the admin console (Runtime → components: Enable), or with <code>bx enable ` +
		htmlEscape(tile) + `</code>.</p></div></div></body></html>`)
	return b.String()
}

// disabledPageHead: the page's head and its own rules.
const disabledPageHead = pageOpen + `{{THEME}}
<title>tile switched off</title>
<style>` + pageCSS + `
.who{color:var(--bx-muted)}
</style></head><body class="bx">
`
