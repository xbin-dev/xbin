package broker

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/builtins"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/users"
)

// Who may make a tile of a directory that is already there with files in
// it, and take the state a removed tile left at its path (fix round of the
// 2026-11-27 sweep, F4): a workspace admin, unattributed automation, the
// path's recorded owner when that is the person themselves, and an admin
// of the org that owns it. An org member holding Create who is not its
// admin is refused like anyone: the files and grants of the org's removed
// tile are not theirs to read.

// adoptFx is orgFixture (sales: carol its admin, bob a member with Create,
// alice a reader; root2 a workspace admin) with a workspace template and a
// builtin to instantiate, readable by everyone, and apps/calendar holding
// the workspace-management grant (automation).
func adoptFx(t *testing.T) (*Broker, *users.Store) {
	t.Helper()
	b, st := orgFixture(t)
	nsWrite(t, b.Reg.Root, map[string]string{
		"templates/tpl/xbin.json":  `{"template":{"title":"Tpl"}}`,
		"templates/tpl/index.html": "<html>tpl</html>",
	})
	if err := b.Reg.MutateWorkspace(func(ws *registry.WorkspaceManifest) {
		ws.Grants = append(ws.Grants, registry.Grant{From: "apps/calendar", Target: "xbin", Role: "writer"})
	}); err != nil {
		t.Fatal(err)
	}
	if err := b.Reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	set, err := builtins.Load(fstest.MapFS{
		"hello/tile.json": {Data: []byte(`{"name":"hello"}`)},
		"hello/xbin.json": {Data: []byte(`{}`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	b.SetBuiltins(set)
	for _, id := range []string{"bob", "carol", "alice", "dave"} {
		if err := st.GrantTile(id, "templates/tpl", users.LevelRead); err != nil {
			t.Fatal(err)
		}
	}
	return b, st
}

// covers F4 (sweep 2026-11-27 fix round) — each credential, on each route
// that can make a tile of an existing directory (/create, /templates/new,
// /builtins/import): a removed tile's directory with its files, owned by
// org:sales, or by bob himself.
func TestAdoptionByCredential(t *testing.T) {
	b, st := adoptFx(t)
	routes := []struct {
		name string
		h    http.HandlerFunc
		body func(path, owner string) string
	}{
		{"create", b.apiCreate, func(p, o string) string { return fmt.Sprintf(`{"path":%q,"owner":%q}`, p, o) }},
		{"template", b.apiTemplatesNew, func(p, o string) string {
			return fmt.Sprintf(`{"source":"templates/tpl","path":%q,"owner":%q}`, p, o)
		}},
		{"builtin", b.apiBuiltinsImport, func(p, o string) string { return fmt.Sprintf(`{"name":"hello","path":%q,"owner":%q}`, p, o) }},
	}
	automation := auth.Principal{Component: "apps/calendar", Via: "instance"}
	cases := []struct {
		who     string
		p       auth.Principal
		owner   string // the path's recorded owner
		as      string // the creation's owner
		allowed bool
	}{
		{"an org member with Create, not its admin", principalFor(t, st, "bob"), "org:sales", "org:sales", false},
		{"the org's admin", principalFor(t, st, "carol"), "org:sales", "org:sales", true},
		{"the path's owner, the person", principalFor(t, st, "bob"), "user:bob", "user:bob", true},
		{"another member, at a person's path", principalFor(t, st, "carol"), "user:bob", "user:carol", false},
		{"a member, at a path no one owns", principalFor(t, st, "dave"), "", "", false},
		{"a workspace admin", principalFor(t, st, "root2"), "org:sales", "org:sales", true},
		{"unattributed automation", automation, "org:sales", "", true},
	}
	for _, rt := range routes {
		for i, c := range cases {
			path := fmt.Sprintf("apps/old-%s-%d", rt.name, i)
			nsWrite(t, b.Reg.Root, map[string]string{path + "/notes.md": "the removed tile's\n"})
			if c.owner != "" {
				if err := st.SetOwner(path, c.owner); err != nil {
					t.Fatal(err)
				}
			}
			w := call(t, rt.h, c.p, "POST", "/x", rt.body(path, c.as), nil)
			switch {
			case c.allowed && w.Code != 200:
				t.Errorf("%s: %s at a directory with files (owner %q): %d %s, want 200", rt.name, c.who, c.owner, w.Code, w.Body)
			case !c.allowed && w.Code == 200:
				t.Errorf("%s: %s at a directory with files (owner %q): 200, want a refusal", rt.name, c.who, c.owner)
			case !c.allowed && w.Code == 409 && !strings.Contains(w.Body.String(), "only a workspace admin can make a tile of a directory's files"):
				t.Errorf("%s: %s: 409 %s", rt.name, c.who, w.Body)
			}
			if !c.allowed {
				if _, err := os.Lstat(filepath.Join(b.Reg.Root, filepath.FromSlash(path), "xbin.json")); err == nil {
					t.Errorf("%s: %s: a refused creation wrote xbin.json", rt.name, c.who)
				}
			}
		}
	}
	// the dry run a person's agent is shown answers the same
	path := "apps/old-preview"
	nsWrite(t, b.Reg.Root, map[string]string{path + "/notes.md": "x\n"})
	if err := st.SetOwner(path, "org:sales"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.CreatePreview(principalFor(t, st, "bob"), []byte(`{"source":"templates/tpl","path":"`+path+`","owner":"org:sales"}`)); err == nil {
		t.Error("the dry run lets an org member who isn't its admin make a tile of the org's removed tile's files")
	}
	if _, err := b.CreatePreview(principalFor(t, st, "carol"), []byte(`{"source":"templates/tpl","path":"`+path+`","owner":"org:sales"}`)); err != nil {
		t.Errorf("the dry run refuses the org's admin: %v", err)
	}
}

// covers F4 (sweep 2026-11-27 fix round) — the leftovers a removed org
// tile left at its path (a grant row naming it): only the org's admin (or
// a workspace admin) takes them by creating there as the org; a member
// with Create is refused, as anyone else.
func TestLeftoversOfAnOrgsTile(t *testing.T) {
	b, st := adoptFx(t)
	if err := b.Reg.MutateWorkspace(func(ws *registry.WorkspaceManifest) {
		ws.Grants = append(ws.Grants, registry.Grant{From: "apps/oldsales", Target: "apps/calendar", Role: "reader"})
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetOwner("apps/oldsales", "org:sales"); err != nil {
		t.Fatal(err)
	}
	if ok, msg := b.canCreateAt(principalFor(t, st, "bob"), "apps/oldsales", "org:sales"); ok || !strings.Contains(msg, "still carries state from a removed tile") {
		t.Errorf("an org member who isn't its admin, at the org's removed tile: %v %q", ok, msg)
	}
	if ok, msg := b.canCreateAt(principalFor(t, st, "carol"), "apps/oldsales", "org:sales"); !ok {
		t.Errorf("the org's admin: refused %q", msg)
	}
	if err := st.SetOwner("apps/bobsold", "user:bob"); err != nil {
		t.Fatal(err)
	}
	if err := b.Reg.MutateWorkspace(func(ws *registry.WorkspaceManifest) {
		ws.Grants = append(ws.Grants, registry.Grant{From: "apps/bobsold", Target: "apps/calendar", Role: "reader"})
	}); err != nil {
		t.Fatal(err)
	}
	if ok, msg := b.canCreateAt(principalFor(t, st, "bob"), "apps/bobsold", "user:bob"); !ok {
		t.Errorf("the person at their own removed tile: refused %q", msg)
	}
}
