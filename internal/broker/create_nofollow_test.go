package broker

import (
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/builtins"
	"github.com/xbin-dev/xbin/internal/users"
)

// Creating a tile where a session writes (the sweep of 2026-11-27, H2). A
// new tile's path is decided on the registry, but its directory may sit in a
// tree a sandbox writes — a nested path inside a former tile's directory,
// whose sessions keep it bound. xbind made the directory and wrote the
// scaffold by path, on the host with its own rights: a link on the way, or
// at a file's name, made it create and truncate files anywhere.

// createFx is deployBroker (users ana the admin, wes a member) with a
// secret where a link reaches (data/outside/victim) and calls of /create
// and /git/import.
type createFx struct {
	b       *Broker
	root    string
	outside string
}

func newCreateFx(t *testing.T) *createFx {
	t.Helper()
	b := deployBroker(t)
	fx := &createFx{b: b, root: b.Reg.Root, outside: filepath.Join(b.Reg.Root, "data", "outside")}
	nsWrite(t, fx.root, map[string]string{"data/outside/victim": "VICTIM"})
	return fx
}

var ownerP = auth.Principal{Owner: true}

// member is wes's session: a member, no admin.
func (fx *createFx) member(t *testing.T) auth.Principal {
	t.Helper()
	return deployPerson(t, fx.b, fxWriter)
}

func (fx *createFx) post(t *testing.T, h func(http.ResponseWriter, *http.Request), p auth.Principal, body string) (int, string) {
	t.Helper()
	r := httptest.NewRequest("POST", "/x", strings.NewReader(body))
	r = r.WithContext(auth.WithPrincipal(r.Context(), p))
	w := httptest.NewRecorder()
	h(w, r)
	return w.Code, w.Body.String()
}

func (fx *createFx) create(t *testing.T, p auth.Principal, path string) (int, string) {
	t.Helper()
	return fx.post(t, fx.b.apiCreate, p, fmt.Sprintf(`{"path":%q,"runtime":"go","expose":true}`, path))
}

func (fx *createFx) untouched(t *testing.T) {
	t.Helper()
	if b, err := os.ReadFile(filepath.Join(fx.outside, "victim")); err != nil || string(b) != "VICTIM" {
		t.Errorf("data/outside/victim changed: %q %v", b, err)
	}
	if ents, _ := os.ReadDir(fx.outside); len(ents) != 1 {
		t.Errorf("data/outside holds %v: something was made outside the workspace's tiles", ents)
	}
	if _, err := os.Lstat(filepath.Join(fx.root, "data", "created")); err == nil {
		t.Error("a dangling link's target was created")
	}
}

// covers H2 (sweep 2026-11-27) — /create beneath a link: a directory on the
// way to the new tile swapped for a link to data/ (as a former tile's own
// writers can) is refused, for the owner too, and nothing is made where the
// link points; a link at the tile's own path likewise.
func TestCreateBeneathALink(t *testing.T) {
	fx := newCreateFx(t)
	if err := os.Symlink(fx.outside, filepath.Join(fx.root, "apps", "gone")); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"apps/gone/sub", "apps/gone"} {
		if code, body := fx.create(t, ownerP, path); code == 200 {
			t.Errorf("create %s through a link: 200 %s", path, body)
		}
	}
	fx.untouched(t)
}

// covers H2 (sweep 2026-11-27) — the scaffold's files are made by exclusive
// creates that follow no link: in an existing directory (an admin may
// scaffold into one), a link at a file's name — to a file outside, to
// nothing — is left as it is, its target neither truncated nor created; a
// file of the person's there is never overwritten; the rest is written.
func TestCreateScaffoldFollowsNoLink(t *testing.T) {
	fx := newCreateFx(t)
	dir := filepath.Join(fx.root, "apps", "adm")
	nsWrite(t, fx.root, map[string]string{"apps/adm/API.md": "mine\n"})
	if err := os.Symlink(filepath.Join(fx.outside, "victim"), filepath.Join(dir, "index.html")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(fx.root, "data", "created"), filepath.Join(dir, "go.mod")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(fx.outside, filepath.Join(dir, "backend")); err != nil {
		t.Fatal(err)
	}
	code, body := fx.create(t, ownerP, "apps/adm")
	if code != 200 {
		t.Fatalf("create into an existing directory as the owner: %d %s", code, body)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "API.md")); string(b) != "mine\n" {
		t.Errorf("API.md was overwritten: %q", b)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "xbin.json")); err != nil || !strings.Contains(string(b), `"runtime": "go"`) {
		t.Errorf("xbin.json: %q %v", b, err)
	}
	for _, name := range []string{"index.html", "go.mod", "backend"} {
		if fi, err := os.Lstat(filepath.Join(dir, name)); err != nil || fi.Mode()&fs.ModeSymlink == 0 {
			t.Errorf("%s is no longer the link that was there: %v %v", name, fi, err)
		}
	}
	fx.untouched(t)
}

// covers H2 (sweep 2026-11-27) — the race of b4b2da8d's shape: a session
// flips index.html between nothing and a link to a file outside while tiles
// are created; xbind never writes the scaffold through the link.
func TestCreateScaffoldRace(t *testing.T) {
	fx := newCreateFx(t)
	victim := filepath.Join(fx.outside, "victim")
	for i := 0; i < 40; i++ {
		path := fmt.Sprintf("apps/race%d", i)
		dir := filepath.Join(fx.root, filepath.FromSlash(path))
		var stop atomic.Bool
		done := make(chan struct{})
		go func() {
			defer close(done)
			for !stop.Load() {
				for _, n := range []string{"index.html", "xbin.json", "go.mod"} {
					_ = os.Symlink(victim, filepath.Join(dir, n))
					_ = os.Remove(filepath.Join(dir, n))
				}
			}
		}()
		fx.create(t, ownerP, path)
		stop.Store(true)
		<-done
		if b, _ := os.ReadFile(victim); string(b) != "VICTIM" {
			t.Fatalf("attempt %d: the scaffold was written through a link: data/outside/victim is %q", i, b)
		}
	}
	fx.untouched(t)
}

// covers H2 (sweep 2026-11-27) — who may make a tile of a directory that is
// there: a member creating at a directory with files in it that isn't a
// tile (an admin's, a removed tile's) is refused — its files would become
// theirs to read; an empty directory, or a new one, is fine; the owner
// still scaffolds into a directory with files, never overwriting them.
func TestCreateAdoptsNoDirectoryForAMember(t *testing.T) {
	fx := newCreateFx(t)
	nsWrite(t, fx.root, map[string]string{"apps/notes/secret.md": "the admin's notes\n"})
	if err := os.MkdirAll(filepath.Join(fx.root, "apps", "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	code, body := fx.create(t, fx.member(t), "apps/notes")
	if code != 409 || !strings.Contains(body, "only a workspace admin can make a tile of a directory's files") {
		t.Errorf("a member creating at a directory with files: %d %s", code, body)
	}
	if _, err := os.Lstat(filepath.Join(fx.root, "apps", "notes", "xbin.json")); err == nil {
		t.Error("the refused create wrote xbin.json")
	}
	for _, path := range []string{"apps/empty", "apps/fresh"} {
		if code, body := fx.create(t, fx.member(t), path); code != 200 {
			t.Errorf("a member creating at %s: %d %s", path, code, body)
		}
	}
	if code, body := fx.create(t, ownerP, "apps/notes"); code != 200 {
		t.Errorf("the owner creating at a directory with files: %d %s", code, body)
	}
	if b, _ := os.ReadFile(filepath.Join(fx.root, "apps", "notes", "secret.md")); string(b) != "the admin's notes\n" {
		t.Errorf("secret.md: %q", b)
	}
}

// covers H2 (sweep 2026-11-27) — /git/import's target is made beneath the
// workspace following no link: with a link on the way it is refused (409)
// before any git runs, and nothing is made where the link points.
func TestGitImportTargetBeneathALink(t *testing.T) {
	fx := newCreateFx(t)
	if err := os.Symlink(fx.outside, filepath.Join(fx.root, "apps", "gone")); err != nil {
		t.Fatal(err)
	}
	var made atomic.Bool
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() { // what git would see: the target made through the link
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
			}
			if _, err := os.Lstat(filepath.Join(fx.outside, "sub")); err == nil {
				made.Store(true)
			}
		}
	}()
	code, body := fx.post(t, fx.b.apiGitImport, ownerP, `{"url":"https://127.0.0.1:1/x.git","path":"apps/gone/sub"}`)
	close(stop)
	<-done
	if code != 409 {
		t.Errorf("import beneath a link: %d %s, want 409 before git runs", code, body)
	}
	if made.Load() {
		t.Error("the import's target was made through the link")
	}
	fx.untouched(t)
}

// covers H2 (sweep 2026-11-27) — template instantiate and builtin import
// take the same authority as /create, and refuse a member a directory with
// files in it as /create does; into a new path they work as before.
func TestTemplateAndBuiltinAdoptNoDirectory(t *testing.T) {
	fx := newCreateFx(t)
	nsWrite(t, fx.root, map[string]string{
		"templates/tpl/xbin.json":  `{"template":{"title":"Tpl"}}`,
		"templates/tpl/index.html": "<html>tpl</html>",
		"apps/notes/secret.md":     "the admin's notes\n",
	})
	if err := fx.b.Reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	set, err := builtins.Load(fstest.MapFS{
		"hello/tile.json": {Data: []byte(`{"name":"hello"}`)},
		"hello/xbin.json": {Data: []byte(`{}`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	fx.b.SetBuiltins(set)
	if err := fx.b.Users.GrantTile(fxWriter, "templates/tpl", users.LevelRead); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		h    func(http.ResponseWriter, *http.Request)
		body func(string) string
	}{
		{"template", fx.b.apiTemplatesNew, func(p string) string { return `{"source":"templates/tpl","path":"` + p + `"}` }},
		{"builtin", fx.b.apiBuiltinsImport, func(p string) string { return `{"name":"hello","path":"` + p + `"}` }},
	} {
		if code, body := fx.post(t, c.h, fx.member(t), c.body("apps/notes")); code != 409 || !strings.Contains(body, "only a workspace admin can make a tile") {
			t.Errorf("%s into a directory with files, as a member: %d %s", c.name, code, body)
		}
		if code, body := fx.post(t, c.h, fx.member(t), c.body("apps/new-"+c.name)); code != 200 {
			t.Errorf("%s into a new path, as a member: %d %s", c.name, code, body)
		}
	}
	if _, err := os.Lstat(filepath.Join(fx.root, "apps", "notes", "xbin.json")); err == nil {
		t.Error("a refused instantiate wrote into apps/notes")
	}
}
