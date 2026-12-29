package broker

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/users"
)

// A tile nested in another that was set apart from it (here: carol's) isn't
// read through the outer tile's path by who may not read it: not its files,
// not by a link to one, not what the outer repository holds of them, and not
// in a copy. A page of the outer tile's own that nobody decided anything
// about is, and so is all of it by who may read it, and by the outer tile's
// own code.
func TestNestedTileSetApartIsNotRead(t *testing.T) {
	b := testBroker(t)
	root := b.Reg.Root
	const outer = "apps/calendar"
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(root, outer, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		cmd.Dir = filepath.Join(root, outer)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %q: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write("apart/index.html", "carol's")
	write("apart/deep/index.html", "carol's too")
	write("apart/secret.js", "SECRET one")
	write("apart-not/index.html", "own")
	write("page/index.html", "own")
	write("page/mine.js", "MINE one")
	for link, to := range map[string]string{"link.js": "apart/secret.js", "dir": "apart", "ok.js": "page/mine.js"} {
		if err := os.Symlink(to, filepath.Join(root, outer, link)); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q", "-b", "main") // all of it, as a tile's repository made before the nested tiles had one
	git("add", "-A")
	git("commit", "-q", "-m", "all of it")
	first := git("rev-parse", "HEAD")
	write("apart/secret.js", "SECRET two")
	git("commit", "-q", "-am", "the secret alone")
	write("apart/secret.js", "SECRET three")
	write("page/mine.js", "MINE two")
	if err := b.Reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	b.TileApart = func(p auth.Principal, tile string) bool { return tile == outer+"/apart" }
	hides := false
	b.delegateHides = func(p auth.Principal, tile string) bool { return hides && tile == outer+"/apart" }
	if err := b.Reg.MutateWorkspace(func(ws *registry.WorkspaceManifest) {
		ws.Grants = append(ws.Grants, registry.Grant{From: "apps/email", Target: "code:" + outer, Role: "reader"}, registry.Grant{From: "apps/linter", Target: "code", Role: "reader"})
	}); err != nil {
		t.Fatal(err)
	}

	person := func(id string, tiles map[string]string) auth.Principal {
		t.Helper()
		u, err := b.Users.Upsert(users.User{ID: id, Role: users.RoleUser, Tiles: tiles}, "password1")
		if err != nil {
			t.Fatal(err)
		}
		acc, _ := b.Users.Access(id)
		return auth.Principal{UserID: id, User: u, Access: acc, Via: "session"}
	}
	as := func(p auth.Principal, f func(*auth.Principal)) auth.Principal { f(&p); return p }
	bob := person("bob", map[string]string{outer: users.LevelTerminal})
	carol := person("carol", map[string]string{outer: users.LevelRead, outer + "/apart": users.LevelRead})
	terminal := func(p *auth.Principal) { p.Component, p.Via = outer, "terminal" }
	get := func(p auth.Principal, h http.HandlerFunc, query string) (int, string) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/?component="+outer+query, nil)
		h(w, r.WithContext(auth.WithPrincipal(r.Context(), p)))
		return w.Code, w.Body.String()
	}
	for _, c := range []struct {
		who   string
		p     auth.Principal
		reads bool
	}{
		{"bob", bob, false},
		{"bob's terminal", as(bob, terminal), false},
		{"a tile that may read the outer one's code", auth.Principal{Component: "apps/email"}, false},
		{"carol's workspace agent, which her org keeps out", as(carol, func(p *auth.Principal) { p.Agent = "a1" }), false},
		{"carol", carol, true},
		{"carol's terminal", as(carol, terminal), true},
		{"an admin", auth.Principal{Owner: true}, true},
		{"the outer tile itself", auth.Principal{Component: outer}, true},
		{"its page, as bob sees it", as(bob, func(p *auth.Principal) { p.Component, p.Via = outer, "frame" }), true},
		{"a tile that may read all code", auth.Principal{Component: "apps/linter"}, true},
	} {
		hides = !c.reads
		_, tree := get(c.p, b.apiCodeTree, "")
		for file, want := range map[string]bool{"apart/secret.js": c.reads, "apart/deep/index.html": c.reads, "apart-not/index.html": true, "page/mine.js": true, "xbin.json": true} {
			if strings.Contains(tree, `"`+file+`"`) != want {
				t.Errorf("%s: %s in the tree is %v, want %v", c.who, file, !want, want)
			}
		}
		for q, want := range map[string]string{
			"&file=apart/secret.js":            "SECRET three",
			"&file=./apart//secret.js":         "SECRET three",
			"&file=link.js":                    "SECRET three",
			"&file=dir/secret.js":              "SECRET three",
			"&file=apart/secret.js&at=head":    "SECRET two",
			"&file=./apart//secret.js&at=head": "SECRET two",
		} {
			if code, body := get(c.p, b.apiCodeFile, q); (code == 200 && strings.Contains(body, want)) != c.reads || !c.reads && (code != 404 || !strings.Contains(body, "no such file")) {
				t.Errorf("%s: %s: %d %s", c.who, q, code, body)
			}
		}
		for q, want := range map[string]string{"&file=page/mine.js": "MINE two", "&file=ok.js": "MINE two", "&file=page/mine.js&at=head": "MINE one"} {
			if code, body := get(c.p, b.apiCodeFile, q); code != 200 || !strings.Contains(body, want) {
				t.Errorf("%s: %s: %d %s", c.who, q, code, body)
			}
		}
		for _, q := range []string{"", "&rev=" + first} {
			if code, body := get(c.p, b.apiGitDiff, q); code != 200 || strings.Contains(body, "SECRET") != c.reads || !strings.Contains(body, "MINE") {
				t.Errorf("%s: the diff%s: %d %s", c.who, q, code, body)
			}
		}
		var log struct{ Commits []struct{ Subject string } }
		_, body := get(c.p, b.apiGitLog, "")
		if err := json.Unmarshal([]byte(body), &log); err != nil || len(log.Commits) != map[bool]int{true: 2, false: 1}[c.reads] {
			t.Errorf("%s: the log: %s", c.who, body)
		}
	}

	// asked for by its own path it is judged by itself, as before
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/?component="+outer+"/apart/deep", nil)
	b.apiCodeTree(w, r.WithContext(auth.WithPrincipal(r.Context(), bob)))
	if w.Code != 403 {
		t.Errorf("the nested tile itself: %d", w.Code)
	}

	// a copy
	copyAs := func(p auth.Principal, to string) string {
		t.Helper()
		r := httptest.NewRequest("POST", "/clone", strings.NewReader(fmt.Sprintf(`{"from":%q,"to":%q,"owner":"user:%s"}`, outer, to, p.UserID)))
		w := httptest.NewRecorder()
		b.apiClone(w, r.WithContext(auth.WithPrincipal(r.Context(), p)))
		if w.Code != 200 {
			t.Fatalf("clone as %s: %d %s", p.UserID, w.Code, w.Body)
		}
		return filepath.Join(root, to)
	}
	for _, p := range []auth.Principal{bob, carol} {
		dst := copyAs(p, "apps/of-"+p.UserID)
		_, err := os.Stat(filepath.Join(dst, "apart"))
		if _, mine := os.Stat(filepath.Join(dst, "page", "mine.js")); (err == nil) != (p.UserID == "carol") || mine != nil {
			t.Errorf("%s's copy: the nested tile %v, the page %v", p.UserID, err, mine)
		}
	}
}

// What is left out of a template's copy, and of a git answer.
func TestApart(t *testing.T) {
	root := t.TempDir()
	for _, f := range []string{"apps/t/a/x", "apps/t/ab/x", "apps/t/s/a/x", "apps/t/s/b/x"} {
		p := filepath.Join(root, f)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a := apart{"a", "s/b"}
	var got []string
	fsys := a.without(os.DirFS(root), "apps/t")
	_ = fs.WalkDir(fsys, "apps/t", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			got = append(got, p)
		}
		return err
	})
	if want := []string{"apps/t/ab/x", "apps/t/s/a/x"}; !slices.Equal(got, want) {
		t.Errorf("copied %q, want %q", got, want)
	}
	if got := strings.Join(a.spec("diff"), " "); got != "diff -- . :(exclude,literal)a :(exclude,literal)s/b" {
		t.Errorf("%q", got)
	}
	if got := apart(nil).spec("diff"); len(got) != 1 {
		t.Errorf("nothing is apart: %q", got)
	}
}
