package server

import (
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/registry"
)

// setLifecycle writes tile's state into the workspace manifest, as POST
// /lifecycle does.
func setLifecycle(t *testing.T, w *assetWS, tile, state string) {
	t.Helper()
	if err := w.s.Reg.MutateWorkspace(func(ws *registry.WorkspaceManifest) {
		if state == registry.StateEnabled {
			delete(ws.Lifecycle, tile)
			return
		}
		if ws.Lifecycle == nil {
			ws.Lifecycle = map[string]string{}
		}
		ws.Lifecycle[tile] = state
	}); err != nil {
		t.Fatal(err)
	}
}

// covers D351 phase 0 (the owner's ruling of 2026-12-16) — a switched-off
// tile (disabled, hidden) is on no screen, so a direct URL to one of its
// documents — a bookmark, Open full page, an old shell or the app still
// drawing its card — is xbind's own page: 409, no-store, X-XBin-Lifecycle,
// a sandbox CSP without scripts, saying it is switched off, that its
// terminals and agent sessions keep working, and who switches it on again.
// Its other files, its HTML read as a file, other tiles, a non-reader and
// the essential tiles under tiles/ (the admin console: the way back) are as
// before; enabled again, the tile's own document.
func TestDisabledTilePage(t *testing.T) {
	for _, mode := range []string{TileAssetsLegacy, TileAssetsTokens} {
		t.Run(mode, func(t *testing.T) {
			w := newAssetWS(t, mode)
			ana := w.session("ana")
			for _, state := range []string{registry.StateDisabled, registry.StateHidden} {
				setLifecycle(t, w, "apps/a", state)
				for _, u := range []string{"/c/apps/a/", "/c/apps/a/sub/page.html", "/c/apps/a"} {
					rec := w.do(u, ana, hdr("Sec-Fetch-Dest", "iframe"))
					body := rec.Body.String()
					if rec.Code != 409 || !strings.Contains(body, "apps/a is switched off") {
						t.Fatalf("%s (%s): %d, want the switched-off page:\n%s", u, state, rec.Code, body)
					}
					for _, want := range []string{
						"<code>apps/a</code> is <b>" + state + "</b>: its backend is stopped, and it is on no one's screen. Its terminals and agent sessions keep working.",
						"Who switches it on again: a workspace admin",
						"in the admin console (Runtime → components: Enable), or with <code>bx enable apps/a</code>.",
					} {
						if !strings.Contains(body, want) {
							t.Errorf("%s: the page lacks %q:\n%s", u, want, body)
						}
					}
					if h := rec.Header(); h.Get("Cache-Control") != "no-store" || h.Get("Content-Security-Policy") != partitionPageCSP ||
						h.Get("X-Content-Type-Options") != "nosniff" || h.Get("X-XBin-Lifecycle") != state {
						t.Errorf("%s: headers %v", u, h)
					}
					const sheet = `<link rel="stylesheet" href="/vendor/theme.css">`
					if bad := regexp.MustCompile(`(?i)<script|<link|<img|<iframe|src=|href=|@import|url\(|<form|\son[a-z]+=`).FindString(strings.Replace(body, sheet, "", 1)); bad != "" {
						t.Errorf("%s: the page references or runs something (%q)", u, bad)
					}
				}
				// a subresource and the HTML read as a file are served as before; other tiles too
				if rec := w.do("/c/apps/a/app.js", ana, hdr("Sec-Fetch-Dest", "script")); rec.Code != 200 || strings.Contains(rec.Body.String(), "switched off") {
					t.Errorf("a subresource of a switched-off tile: %d", rec.Code)
				}
				if rec := w.do("/c/apps/a/index.html", ana, hdr("Sec-Fetch-Dest", "empty")); rec.Code != 200 || strings.Contains(rec.Body.String(), "switched off") {
					t.Errorf("its HTML fetched as a file: %d", rec.Code)
				}
				if rec := w.do("/c/apps/b/", ana, hdr("Sec-Fetch-Dest", "iframe")); rec.Code != 200 || strings.Contains(rec.Body.String(), "switched off") {
					t.Errorf("another tile: %d", rec.Code)
				}
				// someone who can't read the tile gets today's answer, not the page
				if rec := w.do("/c/apps/a/", w.session("bob"), hdr("Sec-Fetch-Dest", "iframe")); rec.Code == 409 || strings.Contains(rec.Body.String(), "switched off") {
					t.Errorf("a non-reader: %d %s", rec.Code, rec.Body.String())
				}
			}
			// enabled again: the tile's own document
			setLifecycle(t, w, "apps/a", registry.StateEnabled)
			if rec := w.do("/c/apps/a/", ana, hdr("Sec-Fetch-Dest", "iframe")); rec.Code != 200 || strings.Contains(rec.Body.String(), "switched off") {
				t.Errorf("an enabled tile: %d", rec.Code)
			}
		})
	}
}

// covers D351 phase 0 — the essential tiles (tiles/…: the admin console,
// where a switched-off tile is enabled again) and the chrome never get the
// page, whatever their state: switching one off must not take the way back.
func TestDisabledPageSparesTheWayBack(t *testing.T) {
	w := newAssetWS(t, TileAssetsLegacy)
	for _, tile := range []string{"tiles/admin", "tiles/manager", "shell", "root", "xbin/wsagent"} {
		setLifecycle(t, w, tile, registry.StateDisabled)
		req := httptest.NewRequest("GET", "/c/"+tile+"/", nil)
		req.Header.Set("Sec-Fetch-Dest", "iframe")
		req = req.WithContext(auth.WithPrincipal(req.Context(), auth.Principal{UserID: "ana", Via: "session"}))
		rec := httptest.NewRecorder()
		if w.s.serveDisabledPage(rec, req, tile, tile) {
			t.Errorf("%s: the switched-off page (%d)", tile, rec.Code)
		}
	}
	setLifecycle(t, w, "apps/a", registry.StateDisabled)
	req := httptest.NewRequest("GET", "/c/apps/a/", nil)
	req.Header.Set("Sec-Fetch-Dest", "iframe")
	req = req.WithContext(auth.WithPrincipal(req.Context(), auth.Principal{UserID: "ana", Via: "session"}))
	if !w.s.serveDisabledPage(httptest.NewRecorder(), req, "apps/a", "apps/a") {
		t.Error("apps/a, disabled: no page (the control)")
	}
}
