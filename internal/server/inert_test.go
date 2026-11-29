package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/users"
)

// Review F5: a nested tile refused for its storage name (here one ground to
// another tile's: the pair from TestCollidingPairsCollide, internal/registry)
// is inert — never folded into the tile it sits in. A nested tile with an
// ACL stricter than its parent's (only nia reads it) must not become
// readable by the parent's readers through /c/, nor get the parent's frame.
func TestRefusedNestedTileIsInert(t *testing.T) {
	const victim, parent, nested = "apps/customer-support-desk", "apps/customer-support-desk-notes", "apps/customer-support-desk-notes/nbab02it0"
	w := newAssetWS(t, TileAssetsLegacy)
	writeWS(t, w.root, map[string]string{
		victim + "/xbin.json":        `{}`,
		parent + "/xbin.json":        `{}`,
		parent + "/index.html":       assetPage,
		nested + "/xbin.json":        `{}`,
		nested + "/index.html":       `<!doctype html><html><head></head><body>nia's private page</body></html>`,
		nested + "/secret/notes.txt": "nia's notes",
	})
	if err := w.s.Reg.Rescan(); err != nil { // the victim, already claimed, keeps its name
		t.Fatal(err)
	}
	if _, refused := w.s.Reg.NameRefusalOf(nested); !refused {
		t.Fatalf("premise: %s is not refused", nested)
	}
	for _, u := range []users.User{
		{ID: "pat", Role: users.RoleUser, Tiles: map[string]string{parent: users.LevelRead}},
		{ID: "nia", Role: users.RoleUser, Tiles: map[string]string{nested: users.LevelRead}},
	} {
		if _, err := w.st.Upsert(u, "password1"); err != nil {
			t.Fatal(err)
		}
	}
	// every plane reaches a tile through Resolve: at the inert directory and
	// beneath it, it answers nothing — never the parent (a terminal session's
	// tile, a backend, the static plane all start there)
	for _, p := range []string{nested, nested + "/index.html", nested + "/secret/notes.txt"} {
		if c, _, ok := w.s.Reg.Resolve(p); ok {
			t.Errorf("Resolve(%s) = %s", p, c.Path)
		}
	}
	if k, ok := w.s.Reg.LayerKey(nested + "/secret"); ok {
		t.Errorf("a terminal layer (%s) inside the inert directory", k)
	}
	pat := w.session("pat")
	if r := w.do("/c/"+parent+"/", pat); r.Code != 200 {
		t.Fatalf("premise: the parent's reader reads the parent: %d", r.Code)
	}
	for _, p := range []string{"/c/" + nested + "/", "/c/" + nested + "/index.html", "/c/" + nested + "/secret/notes.txt"} {
		for who, opts := range map[string][]reqOpt{"the parent's reader": {pat}, "the nested tile's own reader": {w.session("nia")}, "the parent's frame": {w.frame(parent, "pat")}} {
			if r := w.do(p, opts...); r.Code != http.StatusNotFound || strings.Contains(r.Body.String(), "nia's") {
				t.Errorf("%s: %s answers %d %.80q", who, p, r.Code, r.Body.String())
			}
		}
	}
	// no frame token for it, nor for anything in it
	for _, comp := range []string{nested, nested + "/secret"} {
		r := httptest.NewRequest("GET", "/api/xbin/frame-token?component="+comp, nil)
		acc, _ := w.st.Access("pat")
		r = r.WithContext(auth.WithPrincipal(r.Context(), auth.Principal{UserID: "pat", Access: acc, Via: "session"}))
		rec := httptest.NewRecorder()
		w.s.apiFrameToken(rec, r)
		var out struct{ Token string }
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		if rec.Code == 200 || out.Token != "" {
			t.Errorf("a frame token for %s: %d", comp, rec.Code)
		}
	}
	// its reason, to whoever reads the tile it sits in
	r := httptest.NewRequest("GET", "/api/xbin/components/"+nested, nil)
	r.SetPathValue("path", nested)
	acc, _ := w.st.Access("pat")
	r = r.WithContext(auth.WithPrincipal(r.Context(), auth.Principal{UserID: "pat", Access: acc, Via: "session"}))
	rec := httptest.NewRecorder()
	w.s.apiComponent(rec, r)
	if rec.Code != 404 || !strings.Contains(rec.Body.String(), "is not registered as a tile") {
		t.Errorf("GET /components/%s: %d %s", nested, rec.Code, rec.Body.String())
	}
}
