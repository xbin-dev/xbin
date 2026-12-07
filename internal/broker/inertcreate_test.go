package broker

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/builtins"
	"github.com/xbin-dev/xbin/internal/users"
	"github.com/xbin-dev/xbin/internal/util"
)

// The fourth review of d533e52d (proofs/sec-keys-review4/probes): each
// failed there (red-keys.log).

const (
	inVictimDir = "apps/customer-support-desk/src"           // a sub-directory of the victim's tile
	inAttackDir = "apps/customer-support-desk-notes/2e0h12j" // in mallory's tile, its CompKey
	inLater     = "apps/comes-later"                         // inert: state under its name no claim explains
)

// inertFx is keysFixture with a template, a builtin, mallory reading the
// template, and two inert entries: the victim's sub-page (its name squatted
// by mallory's ground directory) and a top-level directory under a name
// with an old log no claim explains.
func inertFx(t *testing.T) (*Broker, *users.Store) {
	t.Helper()
	b, st := keysFixture(t)
	root := b.Reg.Root
	nsWrite(t, root, map[string]string{
		"templates/tpl/xbin.json":                     `{"template":{"title":"Tpl"}}`,
		"templates/tpl/index.html":                    "<html>tpl</html>",
		inAttackDir + "/index.html":                   "<html>m</html>", // mallory squats the name of the victim's future sub-page
		".xbin/log/" + util.CompKey(inLater) + ".log": "old",
	})
	_ = b.Reg.Rescan()
	nsWrite(t, root, map[string]string{inVictimDir + "/index.html": "<html>v</html>", inLater + "/index.html": "<html>x</html>"})
	_ = b.Reg.Rescan()
	for _, p := range []string{inVictimDir, inLater} {
		if _, ok := b.Reg.NameRefusalOf(p); !ok {
			t.Fatalf("premise: %s is not inert", p)
		}
	}
	set, err := builtins.Load(fstest.MapFS{"hello/tile.json": {Data: []byte(`{"name":"hello"}`)}, "hello/xbin.json": {Data: []byte(`{}`)}})
	if err != nil {
		t.Fatal(err)
	}
	b.SetBuiltins(set)
	if err := st.GrantTile("mallory", "templates/tpl", users.LevelRead); err != nil {
		t.Fatal(err)
	}
	return b, st
}

type createRoute struct {
	name string
	call func(b *Broker, who auth.Principal, path string) (int, string)
}

func createRoutes(t *testing.T) []createRoute {
	return []createRoute{
		{"create", func(b *Broker, who auth.Principal, p string) (int, string) {
			w := call(t, b.apiCreate, who, "POST", "/create", fmt.Sprintf(`{"path":%q}`, p), nil)
			return w.Code, w.Body.String()
		}},
		{"builtin", func(b *Broker, who auth.Principal, p string) (int, string) {
			w := call(t, b.apiBuiltinsImport, who, "POST", "/builtins/import", fmt.Sprintf(`{"name":"hello","path":%q}`, p), nil)
			return w.Code, w.Body.String()
		}},
		{"template", func(b *Broker, who auth.Principal, p string) (int, string) {
			w := call(t, b.apiTemplatesNew, who, "POST", "/templates/new", fmt.Sprintf(`{"source":"templates/tpl","path":%q}`, p), nil)
			return w.Code, w.Body.String()
		}},
		{"clone", func(b *Broker, who auth.Principal, p string) (int, string) {
			w := call(t, b.apiClone, who, "POST", "/clone", fmt.Sprintf(`{"from":"templates/tpl","to":%q}`, p), nil)
			return w.Code, w.Body.String()
		}},
		{"git import", func(b *Broker, who auth.Principal, p string) (int, string) {
			w := call(t, b.apiGitImport, who, "POST", "/git/import", fmt.Sprintf(`{"url":"https://example.invalid/x.git","path":%q}`, p), nil)
			return w.Code, w.Body.String()
		}},
		// an imported tile (D288): a creation like the others, from a source
		// of local repositories and through a real deployments plane
		{"import", func(b *Broker, who auth.Principal, p string) (int, string) {
			ensureImports(t, b)
			w := call(t, b.apiImportsCreate, who, "POST", "/imports", fmt.Sprintf(`{"source":%q,"path":%q}`, srcStatic, p), nil)
			return w.Code, w.Body.String()
		}},
	}
}

// wsSnapshot is what a refused creation must leave as it was: every file of
// the workspace (its content's hash) — the tree, .xbin/term, .xbin/aside,
// data/tile-names.json, data/prefs, users.json among them.
func wsSnapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			out[rel+"/"] = "dir"
			return nil
		}
		b, _ := os.ReadFile(p)
		h := sha256.Sum256(b)
		out[rel] = hex.EncodeToString(h[:8])
		return nil
	})
	return out
}

func snapshotDiff(a, b map[string]string) []string {
	var out []string
	for k, v := range a {
		if w, ok := b[k]; !ok {
			out = append(out, "- "+k)
		} else if w != v {
			out = append(out, "~ "+k)
		}
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			out = append(out, "+ "+k)
		}
	}
	slices.Sort(out)
	return out
}

// B2 (High): nothing is created at or beneath an inert entry — by any
// route, for a member or an admin — and a path beside one is created as
// any other. TestZZR4MemberCreatesInsideAnotherTileThroughAnInertEntry and
// TestZZR4CreationMatrix, ported.
func TestNoTileIsMadeThroughAnInertEntry(t *testing.T) {
	for _, admin := range []bool{false, true} {
		for _, rt := range createRoutes(t) {
			for _, c := range []struct {
				name, path string
				made       bool // a creation beside an inert entry goes through (git import: but for its network)
			}{
				{"at an inert entry in a tile", inVictimDir, false},
				{"beneath an inert entry in a tile", inVictimDir + "/evil", false},
				{"at an inert entry", inLater, false},
				{"beneath an inert entry", inLater + "/x", false},
				{"beside an inert entry", inLater + "-too", rt.name != "git import"},
			} {
				t.Run(fmt.Sprintf("admin=%v/%s/%s", admin, rt.name, c.name), func(t *testing.T) {
					b, st := inertFx(t)
					who := principalFor(t, st, "mallory")
					if admin {
						who = auth.Principal{Owner: true}
					}
					code, body := rt.call(b, who, c.path)
					_, err := os.Lstat(filepath.Join(b.Reg.Root, filepath.FromSlash(c.path), "xbin.json"))
					wrote := err == nil
					if _, registered := b.Reg.Component(c.path); rt.name == "import" && registered {
						wrote = true // an imported tile has no file of its own: made means registered
					}
					h, _ := b.Reg.NameHolder(c.path)
					if c.made {
						if code != 200 || !wrote {
							t.Fatalf("beside: %d %s", code, body)
						}
						return
					}
					if code == 200 || wrote || h == c.path || st.Owner(c.path) != "" {
						t.Fatalf("%d %.200s; written %v, holds its name %v, owner %q", code, body, wrote, h == c.path, st.Owner(c.path))
					}
				})
			}
		}
	}
}

// B2: with no admin acting — the victim's writers drop the refused page,
// as the alert tells them — no member's tile goes live inside their tile
// (TestZZR4InertGapLiveWithoutAdmin, ported).
func TestZZR4InertGapLiveWithoutAdmin(t *testing.T) {
	b, st := inertFx(t)
	evil := inVictimDir + "/evil"
	if w := call(t, b.apiCreate, principalFor(t, st, "mallory"), "POST", "/create", `{"path":"`+evil+`","runtime":"go"}`, nil); w.Code == 200 {
		t.Fatalf("create: 200 %s", w.Body)
	}
	_ = os.Remove(filepath.Join(b.Reg.Root, filepath.FromSlash(inVictimDir), "index.html"))
	_ = b.Reg.Rescan()
	if _, ok := b.Reg.Component(evil); ok {
		t.Fatalf("%s is live inside %s, owner %q", evil, keyVictim, st.Owner(evil))
	}
}

// B2 (Medium, a regression of 6db6e0c8): a member's /clone or /git/import
// onto a directory that is there — an inert one — is refused before it
// claims anything: the next scan doesn't register that directory under the
// name (TestZZR4MemberCloneOntoInertDirClaimsIt, ported).
func TestZZR4MemberCloneOntoInertDirClaimsIt(t *testing.T) {
	for _, rt := range createRoutes(t)[3:] {
		b, st := inertFx(t)
		code, body := rt.call(b, principalFor(t, st, "mallory"), inLater)
		_ = b.Reg.Rescan()
		h, _ := b.Reg.NameHolder(inLater)
		if _, reg := b.Reg.Component(inLater); reg || h == inLater || code == 200 {
			t.Errorf("%s: %d %.160s; registered %v, holder %q", rt.name, code, body, reg, h)
		}
	}
}

// The rule of every creation route (broker tilenames.go): after any
// refusal — before the claim or after it — the tile-names table,
// .xbin/aside and the tree are exactly as before the request. Each route,
// member and admin, refused for: '~' in the path, a name another path
// holds, an inert path, inside an existing tile, leftovers (a member), and
// what each finds out only once it wrote (clone: uses that don't resolve;
// git import: a clone that fails) — a removed tile's terminal layer under
// the target's name, so a move aside would show.
func TestARefusedCreationChangesNothing(t *testing.T) {
	type refusal struct {
		name, path string
		member     bool // a member's only
		routes     []string
		prep       func(t *testing.T, b *Broker)
	}
	all := []string{"create", "builtin", "template", "clone", "git import", "import"}
	refusals := []refusal{
		{"'~' in the path", "apps/a~b", false, all, nil},
		{"a name another path holds", keySibling, false, all, nil},
		{"an inert path", inLater, false, all, nil},
		{"inside a tile", keyVictim + "/lib", false, all, nil},
		{"a removed tile's vault left (a member)", "apps/vault-left", true, all, func(t *testing.T, b *Broker) {
			nsWrite(t, b.Reg.Root, map[string]string{"data/vault/" + util.CompKey("apps/vault-left") + ".json": `{"K":"v"}`})
		}},
		{"an unknown runtime", "apps/left", false, []string{"create"}, nil},
		{"an unknown builtin", "apps/left", false, []string{"builtin"}, nil},
		{"uses that don't resolve, after the copy", "apps/left", false, []string{"clone"}, nil},
		{"a clone that fails, after the claim", "apps/left", false, []string{"git import"}, nil},
		{"a fetch that fails, after the claim", "apps/left", false, []string{"import"}, func(t *testing.T, b *Broker) {
			ensureImports(t, b).unreachable = true
		}},
	}
	for _, admin := range []bool{false, true} {
		for _, rf := range refusals {
			if rf.member && admin {
				continue
			}
			for _, rt := range createRoutes(t) {
				if !slices.Contains(rf.routes, rt.name) {
					continue
				}
				t.Run(fmt.Sprintf("admin=%v/%s/%s", admin, rt.name, rf.name), func(t *testing.T) {
					b, st := inertFx(t)
					root := b.Reg.Root
					nsWrite(t, root, map[string]string{
						".xbin/term/" + util.CompKey(rf.path) + "/upper/etc/left": "a removed tile's layer",
						"templates/broken/xbin.json":                              `{"template":{"title":"Broken"},"uses":[{"target":"res:nowhere/db","role":"reader"}]}`,
						"templates/broken/index.html":                             "<html>b</html>",
					})
					_ = st.GrantTile("mallory", "templates/broken", users.LevelRead)
					_ = b.Reg.Rescan()
					if rf.prep != nil {
						rf.prep(t, b)
					}
					who := principalFor(t, st, "mallory")
					if admin {
						who = auth.Principal{Owner: true}
					}
					before := wsSnapshot(t, root)
					var code int
					var body string
					switch {
					case rf.name == "an unknown runtime":
						w := call(t, b.apiCreate, who, "POST", "/create", `{"path":"apps/left","runtime":"cobol"}`, nil)
						code, body = w.Code, w.Body.String()
					case rf.name == "an unknown builtin":
						w := call(t, b.apiBuiltinsImport, who, "POST", "/builtins/import", `{"name":"nope","path":"apps/left"}`, nil)
						code, body = w.Code, w.Body.String()
					case strings.HasPrefix(rf.name, "uses"):
						w := call(t, b.apiClone, who, "POST", "/clone", `{"from":"templates/broken","to":"apps/left"}`, nil)
						code, body = w.Code, w.Body.String()
					default:
						code, body = rt.call(b, who, rf.path)
					}
					if code < 400 {
						t.Fatalf("premise: not refused: %d %.200s", code, body)
					}
					if d := snapshotDiff(before, wsSnapshot(t, root)); len(d) > 0 {
						t.Errorf("%d %.120s — changed:\n  %s", code, body, strings.Join(d, "\n  "))
					}
				})
			}
		}
	}
}

// Low (fourth review): a person re-creating their own removed tile keeps
// their own stores — and only theirs: a nested tile under it that was
// someone else's has its runtime state moved aside like any other.
func TestPreviousOwnerKeepsOnlyTheirOwn(t *testing.T) {
	b, st := keysFixture(t)
	root := b.Reg.Root
	mallory := principalFor(t, st, "mallory")
	const p, sub = "apps/malltile", "apps/malltile/daves"
	if w := call(t, b.apiCreate, mallory, "POST", "/create", `{"path":"`+p+`"}`, nil); w.Code != 200 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	nsWrite(t, root, map[string]string{sub + "/xbin.json": `{}`})
	_ = b.Reg.Rescan()
	if _, err := st.Upsert(users.User{ID: "dave", Role: users.RoleUser}, "password"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetOwner(sub, "user:dave"); err != nil {
		t.Fatal(err)
	}
	mine, daves := ".xbin/term/"+util.CompKey(p)+"/upper/x", ".xbin/term/"+util.CompKey(sub)+"/upper/x"
	nsWrite(t, root, map[string]string{mine: "mallory's", daves: "dave's"})
	_ = os.RemoveAll(filepath.Join(root, filepath.FromSlash(p)))
	_ = b.Reg.Rescan()
	if w := call(t, b.apiCreate, mallory, "POST", "/create", `{"path":"`+p+`"}`, nil); w.Code != 200 {
		t.Fatalf("re-create: %d %s", w.Code, w.Body)
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(mine))); err != nil {
		t.Errorf("her own layer moved: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(daves))); !os.IsNotExist(err) {
		t.Errorf("dave's nested tile's layer is still where her tile's nested path mounts it: %v", err)
	}
}

// Low (fourth review): a create holds every terminal layer it moves aside
// (a nested tile's, a directory's), and a busy one is named in the 409 —
// with nothing changed.
func TestCreateHoldsEveryLayerItMoves(t *testing.T) {
	b, _ := keysFixture(t)
	root := b.Reg.Root
	const p = "apps/gone"
	sub := util.DirKey(p, p+"/src")
	nsWrite(t, root, map[string]string{".xbin/term/" + util.CompKey(p) + "/upper/x": "x", ".xbin/term/" + sub + "/upper/x": "x"})
	var held []string
	b.HoldTermLayer = func(key string) (func(), error) {
		if key == sub {
			return nil, fmt.Errorf("a terminal session on %s still holds its layer", key)
		}
		held = append(held, key)
		return func() {}, nil
	}
	before := wsSnapshot(t, root)
	w := call(t, b.apiCreate, auth.Principal{Owner: true}, "POST", "/create", `{"path":"`+p+`"}`, nil)
	if w.Code != 409 || !strings.Contains(w.Body.String(), ".xbin/term/"+sub) {
		t.Fatalf("the create: %d %s", w.Code, w.Body)
	}
	if !slices.Contains(held, util.CompKey(p)) {
		t.Errorf("the tile's own layer wasn't held: %v", held)
	}
	if d := snapshotDiff(before, wsSnapshot(t, root)); len(d) > 0 {
		t.Errorf("changed: %v", d)
	}
	if h, _ := b.Reg.NameHolder(p); h != "" {
		t.Errorf("claimed by %q", h)
	}
}
