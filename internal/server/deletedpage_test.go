package server

import (
	"strings"
	"testing"
	"time"
)

// covers D352 — a deleted tile's path, nothing standing there: a person's
// document request (a page, a frame) is xbind's own page — 410, no-store,
// X-XBin-Lifecycle: deleted, no script — saying it was deleted and when,
// nothing of who or what; its other files, a tile's frame, a subresource
// and a path no record names are as before (nothing); a tile standing at
// the path serves its own page.
func TestDeletedTilePage(t *testing.T) {
	w := newAssetWS(t, TileAssetsLegacy)
	at := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	asked := 0
	w.s.DeletedTile = func(p string) (string, time.Time, bool) {
		asked++
		for _, tile := range []string{"apps/gone", "apps/a"} {
			if p == tile || strings.HasPrefix(p, tile+"/") {
				return tile, at, true
			}
		}
		return "", time.Time{}, false
	}
	ana := w.session("ana")
	for _, u := range []string{"/c/apps/gone/", "/c/apps/gone/sub/page.html"} {
		rec := w.do(u, ana, hdr("Sec-Fetch-Dest", "iframe"))
		body := rec.Body.String()
		if rec.Code != 410 || rec.Header().Get("X-XBin-Lifecycle") != "deleted" || rec.Header().Get("Cache-Control") != "no-store" ||
			!strings.Contains(body, "<code>apps/gone</code> was deleted on 16 Dec 2026") || strings.Contains(body, "<script") {
			t.Fatalf("%s: %d %v\n%s", u, rec.Code, rec.Header(), body)
		}
		if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'none'") && !strings.Contains(csp, "default-src 'none'") {
			t.Errorf("%s: its CSP lets scripts run: %q", u, csp)
		}
	}
	for _, c := range []struct {
		name string
		url  string
		opts []reqOpt
	}{
		{"a script of it", "/c/apps/gone/app.js", []reqOpt{ana, hdr("Sec-Fetch-Dest", "script")}},
		{"a file of it, no document", "/c/apps/gone/app.js", []reqOpt{ana}},
		{"a tile's frame", "/c/apps/gone/", []reqOpt{w.frame("apps/b", "ana"), hdr("Sec-Fetch-Dest", "iframe")}},
		{"a path no record names", "/c/apps/never/", []reqOpt{ana, hdr("Sec-Fetch-Dest", "iframe")}},
	} {
		if rec := w.do(c.url, c.opts...); rec.Code == 410 {
			t.Errorf("%s: the deleted page", c.name)
		}
	}
	// a tile stands at a path a record names: its own page, the hook not asked
	asked = 0
	if rec := w.do("/c/apps/a/", ana, hdr("Sec-Fetch-Dest", "iframe")); rec.Code != 200 || asked != 0 {
		t.Errorf("a tile standing at the path: %d (asked %d)", rec.Code, asked)
	}
}
