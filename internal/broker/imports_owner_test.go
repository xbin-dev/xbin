package broker

// imports_owner_test.go — an imported tile whose owner's account goes away
// (the authorisation review's finding 1): the lock on what main runs is the
// tile's deployment record, and a record made for another owner is ignored
// (D119i) — so the account's deletion must carry the record with the tile,
// as a transfer does, and an imported tile's record that is left behind
// anyway holds the tile rather than hand main to whatever is in its folder.

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/users"
)

// plant leaves files in tile's folder, as someone with a terminal on the
// tile (or on its parent) can.
func (x *e2e) plant(tile string, files map[string]string) {
	x.t.Helper()
	dir := filepath.Join(x.b.Reg.Root, filepath.FromSlash(tile))
	for rel, body := range files {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(body), 0o644); err != nil {
			x.t.Fatal(err)
		}
	}
}

// mainServes is file as tile's main serves it — the checkpoint it is pinned
// to, or the tile's folder while it follows the work tree — and whether main
// is pinned. A record that holds the tile serves nothing: the error.
func (x *e2e) mainServes(tile, file string) (content string, pinned bool, err error) {
	x.t.Helper()
	c, ok := x.b.Reg.Component(tile)
	if !ok {
		x.t.Fatalf("%s isn't registered", tile)
	}
	root, pinned, err := x.dp.CodeRoot(c, "")
	if err != nil {
		return "", false, err
	}
	b, err := os.ReadFile(filepath.Join(root, file))
	if err != nil {
		x.t.Fatalf("%s's main has no %s: %v", tile, file, err)
	}
	return string(b), pinned, nil
}

// deleteUser is DELETE /users/<id> as the workspace's admin.
func (x *e2e) deleteUser(id string) {
	x.t.Helper()
	del := func(w http.ResponseWriter, r *http.Request) { x.b.apiUsersDelete(nil, w, r) }
	if w := call(x.t, del, auth.Principal{Owner: true}, "DELETE", "/users/"+id, "", map[string]string{"id": id}); w.Code != 200 {
		x.t.Fatalf("DELETE /users/%s: %d %s", id, w.Code, w.Body)
	}
	if err := x.b.Reg.Rescan(); err != nil {
		x.t.Fatal(err)
	}
}

var planted = map[string]string{"index.html": "<h1>planted</h1>\n", "xbin.json": `{"title":"planted","uses":[]}`}

// stillImported fails unless tile is what it was before its owner went: an
// imported tile, workspace-owned, whose main runs the import's version.
func (x *e2e) stillImported(tile, wantIndex string) {
	x.t.Helper()
	if o := x.st.Owner(tile); o != "" {
		x.t.Errorf("%s's owner is %q after its owner's account was deleted", tile, o)
	}
	f := x.dp.Lookup(tile)
	if f.State != deployments.RecordActive || f.Record.Owner != "" || f.Record.Import == nil {
		x.t.Fatalf("%s's record after its owner was deleted: state %v, %+v (%v)", tile, f.State, f.Record, f.Err)
	}
	if got, pinned, err := x.mainServes(tile, "index.html"); err != nil || !pinned || got != wantIndex {
		x.t.Errorf("%s's main serves %q (pinned %v, %v), want the import's %q", tile, got, pinned, err, wantIndex)
	}
	c, _ := x.b.Reg.Component(tile)
	if !c.Imported || c.Manifest.Title != "Calendar" || c.ManifestErr != "" {
		x.t.Errorf("%s as the registry has it: imported %v, title %q, error %q", tile, c.Imported, c.Manifest.Title, c.ManifestErr)
	}
	if _, out := x.do(x.b.apiImportsList, "admin", "GET", "/imports", ""); len(out["items"].([]any)) != 1 {
		x.t.Errorf("GET /imports after the owner was deleted: %v", out["items"])
	}
	// the lock stands
	code, out := x.do(x.b.apiImportsSettings, "admin", "POST", "/imports/settings", `{"tile":"`+tile+`","hold":true}`)
	if code != 200 {
		x.t.Errorf("an admin's hold after the owner was deleted: %d %v", code, out)
	}
}

// covers D288 D119i — the reviewer's scenario: someone leaves an index.html
// and an xbin.json in the folder of an import that was never filled, and an
// admin later deletes the owner's account. The tile becomes the workspace's
// and stays what it was: imported, main pinned to the import's version, the
// planted files never served.
func TestImportOwnerDeletedNeverFilled(t *testing.T) {
	x := newE2E(t)
	const tile = "apps/cal"
	x.importAs("mallory", "calendar", tile, "")
	x.plant(tile, planted)
	x.deleteUser("mallory")
	x.stillImported(tile, "<h1>week 1</h1>\n")
}

// covers D288 D119i D292 — the same with a filled work tree: the editable
// deployment follows the folder, main the import, and an edit of the folder
// never reaches main when the owner's account goes.
func TestImportOwnerDeletedFilledWorkTree(t *testing.T) {
	x := newE2E(t)
	const tile = "apps/cal"
	x.importAs("mallory", "calendar", tile, "")
	if _, err := x.dp.Do(context.Background(), x.who("mallory"), deployments.OpAdd,
		&deployments.AddRequest{Tile: tile, Deployment: "dev", Attach: true}); err != nil {
		t.Fatalf("adding the editable deployment: %v", err)
	}
	if im, _ := x.dp.ImportOf(tile); im.Import.Seeded == nil {
		t.Fatal("premise: the add filled the work tree")
	}
	x.plant(tile, planted)
	x.deleteUser("mallory")
	x.stillImported(tile, "<h1>week 1</h1>\n")
	if rec := x.dp.Lookup(tile).Record; rec.LiveReload != "dev" || rec.Deployments["dev"] == nil {
		t.Errorf("the editable deployment after the owner was deleted: live reload %q, %v", rec.LiveReload, rec.Deployments)
	}
}

// covers D119i — a tile that isn't imported keeps its deployments too when
// its owner's account is deleted: a pinned main stays pinned (it used to
// fall back to the work tree, the record ignored). A tile without a record
// gains none.
func TestOwnerDeletedKeepsDeployments(t *testing.T) {
	x := newE2E(t)
	for rel, body := range map[string]string{"apps/plain/index.html": "<h1>v1</h1>\n", "apps/plain/xbin.json": `{"title":"Plain"}`,
		"apps/zero/index.html": "<h1>zero</h1>\n"} {
		p := filepath.Join(x.b.Reg.Root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := x.b.Reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	for _, tile := range []string{"apps/plain", "apps/zero"} {
		if err := x.st.SetOwner(tile, "user:mallory"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := x.dp.Do(context.Background(), x.who("mallory"), deployments.OpPause, &deployments.PauseRequest{Tile: "apps/plain"}); err != nil {
		t.Fatalf("pausing live reload: %v", err)
	}
	x.plant("apps/plain", map[string]string{"index.html": "<h1>unreviewed</h1>\n"})

	x.deleteUser("mallory")

	f := x.dp.Lookup("apps/plain")
	if f.State != deployments.RecordActive || f.Record.Owner != "" || f.Record.LiveReload != "" {
		t.Fatalf("apps/plain's record after its owner was deleted: state %v, %+v (%v)", f.State, f.Record, f.Err)
	}
	if got, pinned, err := x.mainServes("apps/plain", "index.html"); err != nil || !pinned || got != "<h1>v1</h1>\n" {
		t.Errorf("apps/plain's main serves %q (pinned %v, %v), want its checkpoint's", got, pinned, err)
	}
	if f := x.dp.Lookup("apps/zero"); f.State != deployments.RecordNone {
		t.Errorf("apps/zero's record state %v, want none", f.State)
	}
	if _, err := os.Stat(filepath.Join(x.b.Reg.Root, "data", "deployments", "apps")); err == nil {
		t.Error("a record directory by path appeared")
	}
	if got, pinned, _ := x.mainServes("apps/zero", "index.html"); pinned || got != "<h1>zero</h1>\n" {
		t.Errorf("apps/zero serves %q (pinned %v)", got, pinned)
	}
}

// covers D288 D119i — the defence behind it: when the owner store moves and
// the record didn't follow (an older xbind deleted the account, or the store
// was edited while xbind was down), an imported tile is HELD — it serves
// nothing and takes no change — never run from its folder; and a workspace
// admin who says whose the tile is (a transfer, to the owner it has too)
// gets the import back as it was. Anyone else's transfer leaves it held.
func TestImportRecordLeftBehindHoldsTheTile(t *testing.T) {
	x := newE2E(t)
	const tile = "apps/cal"
	x.importAs("mallory", "calendar", tile, "")
	was, _ := x.dp.ImportOf(tile)
	x.plant(tile, planted)
	if _, err := x.st.Delete("mallory"); err != nil { // the store alone: the plane isn't told
		t.Fatal(err)
	}
	if err := x.b.Reg.Rescan(); err != nil {
		t.Fatal(err)
	}

	f := x.dp.Lookup(tile)
	if f.State != deployments.RecordHeld || !errors.Is(f.Err, deployments.ErrRecordHeld) {
		t.Fatalf("the record left behind: state %v (%v), want held", f.State, f.Err)
	}
	for _, want := range []string{was.Import.Spec, `"user:mallory"`, "bx owner " + tile} {
		if !strings.Contains(f.Err.Error(), want) {
			t.Errorf("the hold's sentence %q doesn't say %q", f.Err, want)
		}
	}
	if got, _, err := x.mainServes(tile, "index.html"); err == nil {
		t.Errorf("a held tile serves %q", got)
	}
	c, _ := x.b.Reg.Component(tile)
	if c.Manifest.Title == "planted" || c.HasBackend() || c.HasIndex || c.Imported {
		t.Errorf("the held tile as the registry has it: title %q, index %v, backend %v", c.Manifest.Title, c.HasIndex, c.HasBackend())
	}
	if _, _, err := x.dp.CodeRoot(c, ""); err == nil || !strings.Contains(err.Error(), "can't be used") {
		t.Errorf("the server's question of where the held tile serves from: %v", err)
	}
	if code, _ := x.dp.CodeFor(tile, "main"); code.WorkTree {
		t.Error("a held tile's main runs its work tree")
	}
	if _, err := x.dp.Do(context.Background(), auth.Principal{Owner: true}, deployments.OpResume, &deployments.ResumeRequest{Tile: tile}); err == nil {
		t.Error("live reload resumed on a held tile")
	}

	// someone who isn't a workspace admin can't make the record theirs
	if err := x.st.SetOwner(tile, "user:wendy"); err != nil {
		t.Fatal(err)
	}
	if code, out := x.do(x.b.apiOwnerTransfer, "wendy", "POST", "/owner", `{"tile":"`+tile+`","to":"user:wendy"}`); code != 200 {
		t.Fatalf("wendy's transfer to herself: %d %v", code, out)
	}
	if f := x.dp.Lookup(tile); f.State != deployments.RecordHeld {
		t.Fatalf("after a non-admin's transfer the record is %v (%v), want held still", f.State, f.Err)
	}

	// a workspace admin says whose it is: the import is back
	if code, out := x.do(x.b.apiOwnerTransfer, "admin", "POST", "/owner", `{"tile":"`+tile+`","to":""}`); code != 200 {
		t.Fatalf("the admin's transfer: %d %v", code, out)
	}
	x.stillImported(tile, "<h1>week 1</h1>\n")

	// a transfer the store refuses adopts nothing
	if _, err := x.st.Upsert(users.User{ID: "mallory2", Role: users.RoleUser}, "password"); err != nil {
		t.Fatal(err)
	}
	if err := x.st.SetOwner(tile, "user:mallory2"); err != nil { // behind the plane's back again
		t.Fatal(err)
	}
	if code, _ := x.do(x.b.apiOwnerTransfer, "admin", "POST", "/owner", `{"tile":"`+tile+`","to":"user:nobody"}`); code == 200 {
		t.Fatal("a transfer to an account that doesn't exist went through")
	}
	if f := x.dp.Lookup(tile); f.State != deployments.RecordHeld {
		t.Errorf("after a refused transfer the record is %v (%v), want held still", f.State, f.Err)
	}
}
