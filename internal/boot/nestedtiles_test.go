package boot

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/users"
)

// Any directory with an index.html is a tile, so a page of a tile's own is
// one nested in it. Only one that somebody decided something about is set
// apart from the tile it lies in: an owner of its own, or "none" on it for
// the very person who asks. Another person's level on it changes nothing.
func TestTileApart(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a workspace")
	}
	ws := zsWorkspace(t)
	const page = "apps/zs/settings"
	if err := os.MkdirAll(filepath.Join(ws, page), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, page, "index.html"), []byte("<!doctype html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	d := zsBoot(t, ws)
	level := func(id string, tiles map[string]string) auth.Principal {
		t.Helper()
		u, err := d.st.Users.Upsert(users.User{ID: id, Role: users.RoleUser, Tiles: tiles}, "password1")
		if err != nil {
			t.Fatal(err)
		}
		acc, _ := d.st.Users.Access(id)
		return auth.Principal{UserID: id, User: u, Access: acc, Via: "session"}
	}
	own := func(ref string) {
		t.Helper()
		if err := d.st.Users.SetOwner(page, ref); err != nil {
			t.Fatal(err)
		}
	}
	bob := level("bob", map[string]string{"apps/zs": users.LevelTerminal})
	level("carol", map[string]string{page: users.LevelTerminal})
	if !slices.Contains(d.st.Term.HiddenTiles(bob), page) {
		t.Fatalf("the page isn't a tile he may not read: %v", d.st.Term.HiddenTiles(bob))
	}
	apart := d.st.Term.TileApart
	if apart(bob, page) {
		t.Error("a page of the tile's own that nobody decided anything about is set apart")
	}
	reads := func() bool { // through the outer tile's path
		w := httptest.NewRecorder()
		d.st.Server.ServeAPIAs(w, httptest.NewRequest("GET", "/api/xbin/code/file?component=apps/zs&file=settings/index.html", nil), bob)
		return w.Code == 200
	}
	if !reads() {
		t.Error("he can't read it with the tile it is part of")
	}
	own("user:carol")
	if !apart(bob, page) {
		t.Error("one with an owner of its own isn't")
	}
	if reads() {
		t.Error("he still reads it with the tile it lies in")
	}
	own("")
	if apart(bob, page) {
		t.Error("its owner gone, it still is")
	}
	if !apart(level("bob", map[string]string{"apps/zs": users.LevelTerminal, page: users.LevelNone}), page) {
		t.Error("one his account is kept from by name isn't")
	}
}
