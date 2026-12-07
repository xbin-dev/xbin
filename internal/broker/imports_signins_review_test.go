package broker

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/gitauth"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/users"
)

// importWithDraft makes mallory's token draft for srcStatic and imports it
// at tile with it: the draft becomes the tile's sign-in. → its id.
func (x *signInFx) importWithDraft(t *testing.T, tile string) string {
	t.Helper()
	mallory := principalFor(t, x.st, "mallory")
	code, out, _ := x.do(t, x.b.apiSignInsMake, mallory, "POST", "/imports/signins",
		`{"kind":"token","scope":"draft","source":"`+srcStatic+`","username":"ana","secret":"`+routeSecret+`"}`, nil)
	if code != 201 {
		t.Fatalf("draft: %d %v", code, out)
	}
	id := out["signin"].(map[string]any)["id"].(string)
	if code, out, _ := x.do(t, x.b.apiImportsCreate, mallory, "POST", "/imports", `{"source":"`+srcStatic+`","path":"`+tile+`","signin":"`+id+`"}`, nil); code != 200 {
		t.Fatalf("import %s: %d %v", tile, code, out)
	}
	if sg, ok := x.store.Get(id); !ok || sg.Scope != gitauth.ScopeTile || sg.Tile != tile {
		t.Fatalf("%s's sign-in: %+v %v", tile, sg, ok)
	}
	return id
}

// covers the review of 2026-12-07, finding 7 — a deleted tile's sign-in
// goes: when xbind sees the tile gone (the rescan's SweepTiles), and
// whenever the store reads its file (a list, a run) — no secret outlives
// its tile until someone makes a tile at the path. An admin lists every
// sign-in of every scope (?all=1, metadata) and removes any; nobody else
// lists them all.
func TestDeletedTilesSignInGoes(t *testing.T) {
	x := newSignInFx(t)
	admin := auth.Principal{Owner: true}
	mallory := principalFor(t, x.st, "mallory")
	one := x.importWithDraft(t, "apps/one")
	two := x.importWithDraft(t, "apps/two")
	mallory = principalFor(t, x.st, "mallory")

	all := func(p auth.Principal) (int, []string) {
		code, out, _ := x.do(t, x.b.apiSignInsList, p, "GET", "/imports/signins?all=1", "", nil)
		var ids []string
		for _, s := range asList(out["signins"]) {
			ids = append(ids, s.(map[string]any)["id"].(string))
		}
		return code, ids
	}
	if code, ids := all(admin); code != 200 || len(ids) != 2 {
		t.Fatalf("an admin's list of every sign-in: %d %v", code, ids)
	}
	if code, _ := all(mallory); code != 403 {
		t.Errorf("a member listed every sign-in: %d", code)
	}

	// the tile deleted: its directory removed, the registry rescanned
	if err := os.RemoveAll(filepath.Join(x.b.Reg.Root, "apps", "one")); err != nil {
		t.Fatal(err)
	}
	if err := x.b.Reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	if gone := x.store.SweepTiles(); len(gone) != 1 || gone[0].ID != one {
		t.Errorf("the rescan's sweep: %+v", gone)
	}
	// and lazily: the next list after another deletion
	if err := os.RemoveAll(filepath.Join(x.b.Reg.Root, "apps", "two")); err != nil {
		t.Fatal(err)
	}
	if err := x.b.Reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	if code, ids := all(admin); code != 200 || len(ids) != 0 {
		t.Errorf("after both tiles were deleted: %d %v (%s)", code, ids, two)
	}

	// an admin removes any tile's sign-in, also one they don't manage
	three := x.importWithDraft(t, "apps/three")
	if code, out, _ := x.do(t, x.b.apiSignInsRemove, admin, "DELETE", "/imports/signins/"+three, "", map[string]string{"id": three}); code != 200 {
		t.Errorf("an admin removing a tile's sign-in: %d %v", code, out)
	}
	// even one whose tile has no import settings anybody may change: a
	// tile an attach gave a sign-in while its backend's deploy hasn't
	// committed the import (the store keeps it; nobody manages it yet)
	x.b.importAttaching.Store("apps/four", true)
	four, err := x.store.MakeToken(gitauth.NewSignIn{Scope: gitauth.ScopeTile, Tile: "apps/four", Maker: "user:mallory", Host: "example.com"}, []byte(routeSecret))
	if err != nil {
		t.Fatal(err)
	}
	if code, out, _ := x.do(t, x.b.apiSignInsRemove, admin, "DELETE", "/imports/signins/"+four.ID, "", map[string]string{"id": four.ID}); code != 200 {
		t.Errorf("an admin removing a sign-in of a tile nobody manages yet: %d %v", code, out)
	}
	x.b.importAttaching.Delete("apps/four")
}

func asList(v any) []any { l, _ := v.([]any); return l }

// covers the review of 2026-12-07, finding 8 (b) — GET /imports' item
// names its sign-in in full only to someone who may change the tile's
// import settings; a writer who may check it gets its kind and scope, and
// nothing else (no id, user name, fingerprint or host keys); a reader, as
// before, nothing of how its updates stand.
func TestItemSignInIsAManagersToRead(t *testing.T) {
	x := newSignInFx(t)
	id := x.importWithDraft(t, "apps/cal")
	if err := x.st.SetUserTile("wendy", "apps/cal", users.LevelWrite); err != nil {
		t.Fatal(err)
	}
	if _, err := x.st.Upsert(users.User{ID: "rita", Role: users.RoleUser}, "password"); err != nil {
		t.Fatal(err)
	}
	if err := x.st.SetUserTile("rita", "apps/cal", users.LevelRead); err != nil {
		t.Fatal(err)
	}
	itemOf := func(p auth.Principal) map[string]any {
		code, out, body := x.do(t, x.b.apiImportsList, p, "GET", "/imports?tile=apps/cal", "", nil)
		items := asList(out["items"])
		if code != 200 || len(items) != 1 {
			t.Fatalf("GET /imports?tile=apps/cal: %d %s", code, body)
		}
		sg, _ := items[0].(map[string]any)["signin"].(map[string]any)
		return sg
	}
	if sg := itemOf(principalFor(t, x.st, "mallory")); sg["id"] != id || sg["username"] != "ana" {
		t.Errorf("the manager's item: %v", sg)
	}
	sg := itemOf(principalFor(t, x.st, "wendy"))
	if len(sg) != 2 || sg["kind"] != "token" || sg["scope"] != "tile" {
		t.Errorf("a writer's item: %v", sg)
	}
	if sg := itemOf(principalFor(t, x.st, "rita")); sg != nil {
		t.Errorf("a reader's item: %v", sg)
	}
}

// covers the review of 2026-12-07, finding 8 (e) — a draft is claimed by
// the request that makes a tile with it, at its start: a second request
// naming it while the first runs is refused (409, refusal "signin")
// before anything is made — no tile, no second tile without its sign-in.
func TestTwoImportsNamingOneDraft(t *testing.T) {
	x := newSignInFx(t)
	mallory := principalFor(t, x.st, "mallory")
	code, out, _ := x.do(t, x.b.apiSignInsMake, mallory, "POST", "/imports/signins",
		`{"kind":"token","scope":"draft","source":"`+srcStatic+`","username":"ana","secret":"`+routeSecret+`"}`, nil)
	if code != 201 {
		t.Fatalf("draft: %d %v", code, out)
	}
	id := out["signin"].(map[string]any)["id"].(string)
	release, err := x.store.Claim(id, "user:mallory") // the first request, still running
	if err != nil {
		t.Fatal(err)
	}
	code, out, _ = x.do(t, x.b.apiImportsCreate, mallory, "POST", "/imports", `{"source":"`+srcStatic+`","path":"apps/b","signin":"`+id+`"}`, nil)
	if code != 409 || out["refusal"] != "signin" {
		t.Errorf("a second import naming the draft: %d %v", code, out)
	}
	if _, err := os.Lstat(filepath.Join(x.b.Reg.Root, "apps", "b")); !os.IsNotExist(err) {
		t.Errorf("the refused import made its tile: %v", err)
	}
	// a dry run makes nothing, and claims nothing
	if code, out, _ := x.do(t, x.b.apiImportsCreate, mallory, "POST", "/imports", `{"source":"`+srcStatic+`","path":"apps/b","dryRun":true,"signin":"`+id+`"}`, nil); code != 200 {
		t.Errorf("a dry run while the draft is claimed: %d %v", code, out)
	}
	release()
	if code, out, _ := x.do(t, x.b.apiImportsCreate, mallory, "POST", "/imports", `{"source":"`+srcStatic+`","path":"apps/b","signin":"`+id+`"}`, nil); code != 200 {
		t.Fatalf("the import once the first request ended: %d %v", code, out)
	}
	if sg, ok := x.store.Get(id); !ok || sg.Tile != "apps/b" {
		t.Errorf("the draft after the import: %+v", sg)
	}
}

// privateSource answers a look-up only for a run that has a sign-in for
// the address it dials (the store's word, where gitsrc asks it): a private
// repository, as far as the routes can tell.
type privateSource struct {
	ImportSource
	store *gitauth.Store
}

func (p privateSource) Resolve(ctx context.Context, text, ref string) (gitsrc.Resolved, error) {
	res, err := p.ImportSource.Resolve(ctx, text, ref)
	if err != nil {
		return res, err
	}
	if a, _, _ := p.store.Use(gitsrc.ScopeOf(ctx), res.Source.URL); a == nil {
		return gitsrc.Resolved{}, &gitsrc.Error{Kind: gitsrc.ErrUnreachable, Msg: res.Source.URL + " can't be read: it is private.",
			NeedsSignIn: &gitsrc.NeedsSignIn{Host: "example.com", Prefix: "acme/cal", Kinds: []string{"token"}}}
	}
	return res, nil
}

// covers the coordinator's item 10 of 2026-12-07 — GET /imports/resolve
// takes tile=: the look-up of a tile's Change… form runs with the tile's
// scope, so its own sign-in opens a private source as in its checks; only
// someone who may change the tile's import settings asks it (never a
// tile's credential), and no other tile's sign-in is reachable through it.
func TestResolveForATile(t *testing.T) {
	x := newSignInFx(t)
	cal := x.importWithDraft(t, "apps/cal")
	other := x.importWithDraft(t, "apps/other")
	if _, err := x.store.Remove(other, "user:mallory"); err != nil { // apps/other has no sign-in
		t.Fatal(err)
	}
	x.b.ImportSource = privateSource{ImportSource: x.b.ImportSource, store: x.store}
	mallory := principalFor(t, x.st, "mallory")
	if err := x.st.SetUserTile("wendy", "apps/cal", users.LevelWrite); err != nil {
		t.Fatal(err)
	}
	look := func(p auth.Principal, q string) (int, map[string]any) {
		code, out, _ := x.do(t, x.b.apiImportsResolve, p, "GET", "/imports/resolve?source="+srcStatic+q, "", nil)
		return code, out
	}
	if code, out := look(mallory, "&tile=apps/cal"); code != 200 {
		t.Errorf("the tile's own look-up with its token: %d %v", code, out)
	}
	if code, out := look(mallory, ""); code != 502 || out["needsSignIn"] == nil {
		t.Errorf("without tile=, as before (no sign-in of the tile's): %d %v", code, out)
	}
	if code, out := look(mallory, "&tile=apps/other"); code != 502 {
		t.Errorf("another tile's look-up reached apps/cal's sign-in: %d %v", code, out)
	}
	if code, out := look(mallory, "&tile=apps/other&signin="+cal); code != 404 || out["refusal"] != "signin" {
		t.Errorf("apps/cal's sign-in named for apps/other: %d %v", code, out)
	}
	for who, p := range map[string]auth.Principal{
		"a writer who doesn't manage it": principalFor(t, x.st, "wendy"),
		"the tile's terminal":            {Component: "apps/cal", UserID: "mallory", User: mallory.User, Access: mallory.Access, Via: "terminal"},
		"a workspace agent":              func() auth.Principal { a := mallory; a.Agent, a.Via = "agent-1", "delegate"; return a }(),
	} {
		if code, out := look(p, "&tile=apps/cal"); code != 403 && code != 404 {
			t.Errorf("%s looked up as apps/cal: %d %v", who, code, out)
		} else if strings.Contains(fmt2(out), "defaultBranch") {
			t.Errorf("%s got an answer: %v", who, out)
		}
	}
}

func fmt2(m map[string]any) string {
	var b strings.Builder
	for k := range m {
		b.WriteString(k + " ")
	}
	return b.String()
}
