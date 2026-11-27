package server

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/users"
)

// S1: the tile asset report scans a tile's directory as reached from the
// workspace without a link. A parent tile's writer who swaps a directory
// on a nested tile's path for a link to another tile can't have that
// tile's file names and references shown to the nested tile's readers.
func TestTileAssetsNestedPathSwappedForLink(t *testing.T) {
	w := newAssetWS(t, TileAssetsLegacy)
	for rel, c := range map[string]string{
		"apps/a/sub2/n/xbin.json":    `{}`,
		"apps/a/sub2/n/page.html":    `<img src="/c/apps/a/sub2/n/own.png">`,
		"apps/secret/n/hidden.html":  `<img src="/c/apps/secret/private-ref.png">`,
		"apps/secret/n/x/other.html": `<a href="/c/apps/secret/more.html">`,
	} {
		p := filepath.Join(w.root, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.s.Reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	if _, err := w.st.Upsert(users.User{ID: "nia", Role: users.RoleUser, Tiles: map[string]string{"apps/a/sub2/n": users.LevelRead}}, "password1"); err != nil {
		t.Fatal(err)
	}
	// the parent's writer swaps apps/a/sub2 for a link to the other tile
	// (the registry still lists the nested tile until its next scan)
	if err := os.Rename(filepath.Join(w.root, "apps/a/sub2"), filepath.Join(w.root, "apps/a/sub2.real")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../secret", filepath.Join(w.root, "apps/a/sub2")); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/api/xbin/tile-assets?component=apps/a/sub2/n", nil)
	acc, _ := w.st.Access("nia")
	r = r.WithContext(auth.WithPrincipal(r.Context(), auth.Principal{UserID: "nia", Access: acc, Via: "session"}))
	rec := httptest.NewRecorder()
	w.s.apiTileAssets(rec, r)
	var out struct {
		Tiles []struct {
			Findings []struct{ File, Ref string }
		}
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if body := rec.Body.String(); strings.Contains(body, "hidden.html") || strings.Contains(body, "private-ref") {
		t.Fatalf("the nested tile's report shows another tile's files: %s", body)
	}
}
