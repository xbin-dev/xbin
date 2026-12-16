package server

// deletedpage.go — the page a deleted tile's documents are (D352, after
// the switched-off tile's, disabledpage.go). A shell or an app that still
// draws a deleted tile's card — another person's, who was never told —
// loads its page from a path nothing stands at: xbind answers that it was
// deleted, and when, so the card says so instead of a bare 404. Only while
// a record for the path stands (until its wipe ends) and no tile is there
// (a new tile at the path serves its own); only to a person's document
// request (a page or a frame, a session's cookie); nothing about who
// deleted it or what it held. No script, no form; 410, no-store,
// X-XBin-Lifecycle: deleted.

import (
	"net/http"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
)

// serveDeletedPage answers a person's document request under a deleted
// tile's path with the deleted page, and reports whether it did.
func (s *Server) serveDeletedPage(w http.ResponseWriter, r *http.Request, cleaned string) bool {
	if s.DeletedTile == nil || r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	switch r.Header.Get("Sec-Fetch-Dest") {
	case "document", "iframe", "frame", "":
	default:
		return false
	}
	if p := auth.PrincipalOf(r); p.Component != "" || p.Via != "session" && p.Via != "cookie" {
		return false
	}
	if _, _, ok := s.Reg.Resolve(cleaned); ok {
		return false // a tile stands there: its own
	}
	tile, at, ok := s.DeletedTile(cleaned)
	if !ok {
		return false
	}
	rel := strings.TrimPrefix(strings.TrimPrefix(cleaned, tile), "/")
	if !strings.HasSuffix(r.URL.Path, "/") && rel != "" && !isHTMLName(rel) {
		return false // its other files: as before (nothing)
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-XBin-Lifecycle", "deleted")
	s.setDocCSP(w, r, partitionPageCSP)
	w.WriteHeader(http.StatusGone)
	_, _ = w.Write([]byte(s.deletedPage(r, tile, at)))
	return true
}

// deletedPage is the page's HTML; every value it shows is escaped.
func (s *Server) deletedPage(r *http.Request, tile string, at time.Time) string {
	var b strings.Builder
	b.WriteString(themed(deletedPageHead, r))
	b.WriteString(`<div class="plate wide notice" role="alert"><div class="logo">` + brandLogo(s.brand(), false) + `</div><div class="main">`)
	b.WriteString(`<h1 class="status">` + svgWarning + htmlEscape(tile) + ` was deleted</h1>`)
	b.WriteString(`<p><code>` + htmlEscape(tile) + `</code> was deleted on ` + htmlEscape(at.UTC().Format("2 Jan 2006")) +
		`. Nothing of it is served any more.</p>`)
	b.WriteString(`<p class="who">Its managers and the workspace's admins can restore it until its data is wiped.</p></div></div></body></html>`)
	return b.String()
}

// deletedPageHead: the page's head and its own rules.
const deletedPageHead = pageOpen + `{{THEME}}
<title>tile deleted</title>
<style>` + pageCSS + `
.who{color:var(--bx-muted)}
</style></head><body class="bx">
`
