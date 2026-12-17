package server

// deletedtilespage.go — the deleted tiles page, GET /xbin/deleted
// (nx-fix-b B2, docs/protocol/tiles.md §Deleting a tile): the deleted tiles
// a person may see — every one for a workspace admin, the tiles they
// managed for anyone else, the ones holding their partition data — with the
// acts xbind allows them (web/deleted-page.js hosts <bx-tiles-deleted>;
// /xbin/deleted#deleted=<id> opens one record). A tile's manager who is no
// workspace admin can't open the admin console's Deleted tiles: this is
// where xbind's notices and words send them, and it works whatever the
// workspace's shell — an old one included: it is xbind's own page. (Not
// deletedpage.go: that is the 410 page a deleted tile's own path answers.)
//
// The same contract as the inbox page: web/deleted.html served byte for
// byte (no HTML transform, no principal-specific bytes), reading and acting
// through /api/xbin/tiles/deleted… with the signed-in person's session (the
// routes judge who may do what); top-level only, a CSP of 'self' alone, and
// no copy under /vendor/ (topLevelPage).

import (
	"io/fs"
	"net/http"
)

const (
	// DeletedTilesPagePath is where the deleted tiles page is served.
	DeletedTilesPagePath = "/xbin/deleted"
	deletedTilesPageFile = "deleted.html" // in the web assets (xbin.WebFS)
)

// handleDeletedTilesPage serves the page to any signed-in principal: the
// page itself holds nothing of anyone's.
func (s *Server) handleDeletedTilesPage(w http.ResponseWriter, r *http.Request) {
	b, err := fs.ReadFile(s.WebFS, deletedTilesPageFile)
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
