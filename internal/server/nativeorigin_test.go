package server

import (
	"os"
	"strings"
	"testing"
)

// covers D348 — a tile's native runtime document is a tile document in
// origins mode too: a browser framing /c/<tile>/?native=1 from the workspace
// origin (the mobile screen editor's live cards, &preview=1&card=) is sent
// to the tile's own origin with the query kept, as its index.html is, and
// served there sandboxed with allow-same-origin, its modules loading with
// the tile origin's cookie; a client with a header credential (the app's
// scheme handler, bx) still gets the document on the workspace; legacy and
// tokens modes serve it in place as before.
func TestNativeDocumentOnTileOrigin(t *testing.T) {
	const q = "?native=1&preview=1&card=2x3&width=390"
	for _, mode := range []string{TileAssetsLegacy, TileAssetsTokens, TileAssetsOrigins} {
		t.Run(mode, func(t *testing.T) {
			w := newAssetWS(t, mode)
			writeWS(t, w.root, map[string]string{"apps/a/native.js": `import './app.js';`})
			if err := w.s.Reg.Rescan(); err != nil {
				t.Fatal(err)
			}
			w.s.WebFS = os.DirFS(webDir())
			rec := w.do("/c/apps/a/"+q, append(shellNav, w.session("ana"))...)
			if mode != TileAssetsOrigins {
				if rec.Code != 200 || !strings.Contains(rec.Body.String(), `name="xbin-native-preview"`) {
					t.Fatalf("%s: framed native document: %d %s", mode, rec.Code, rec.Body.String())
				}
				return
			}
			loc := rec.Header().Get("Location")
			if rec.Code != 302 || !strings.HasPrefix(loc, "http://"+w.originHost("apps/a")+"/c/apps/a/"+q+"&"+beginParam+"=") {
				t.Fatalf("framed from the workspace: %d %q (want the tile origin, the query kept)", rec.Code, loc)
			}
			u, rec := w.ticketURL("/c/apps/a/"+q, w.session("ana"))
			if u == nil {
				t.Fatalf("exchange: %d %v", rec.Code, rec.Header())
			}
			c, rec := w.exchangeURL(u)
			if c == nil {
				t.Fatalf("no tile cookie: %d %v", rec.Code, rec.Header())
			}
			doc := w.do("/c/apps/a/"+q, host(u.Host), cookie(c.Name, c.Value), hdr("Sec-Fetch-Mode", "navigate"), hdr("Sec-Fetch-Dest", "iframe"), hdr("Sec-Fetch-Site", "same-site"))
			if doc.Code != 200 || !strings.Contains(doc.Body.String(), `name="xbin-native-preview"`) || !strings.Contains(doc.Body.String(), "boot(") {
				t.Fatalf("on the tile origin: %d %s", doc.Code, doc.Body.String())
			}
			if csp := doc.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "allow-same-origin") || !strings.Contains(csp, "sandbox") {
				t.Errorf("tile origin document CSP %q: want its sandbox with allow-same-origin", csp)
			}
			if sub := w.do("/c/apps/a/native.js", host(u.Host), cookie(c.Name, c.Value), sameOrig, hdr("Sec-Fetch-Dest", "script")); sub.Code != 200 {
				t.Errorf("its entry on the tile origin: %d", sub.Code)
			}
			if r := w.do("/c/apps/a/"+q, hdr("Accept", "text/html"), w.frame("apps/a", "ana")); r.Code != 200 || !strings.Contains(r.Body.String(), "boot(") {
				t.Errorf("a header-credentialed client (the app): %d", r.Code)
			}
			if r := w.do("/c/apps/a/?native=pack", w.session("ana")); r.Code != 200 {
				t.Errorf("the pack manifest (not a document): %d", r.Code)
			}
		})
	}
}
