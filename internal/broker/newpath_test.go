package broker

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/util"
)

// A creation checks the path it writes. Up to v0.3.85 /create,
// /builtins/import and /templates/new checked a path trimmed of slashes
// only, and the writers then trimmed white space too: {"path": " root"}
// passed every check as " root" — not reserved, nobody's, nothing left
// there — and was written, and owned, as "root", the workspace's chrome.
// Every route now takes the path in one form (util.NewTilePath), refuses
// one that a further trim would change, and the check they all share
// (canCreateAt) refuses a path that is not in that form.

// newPathRoutes are the five creation routes, each with a body for a path.
func newPathRoutes(b *Broker) []struct {
	name string
	h    http.HandlerFunc
	body func(path string) string
} {
	return []struct {
		name string
		h    http.HandlerFunc
		body func(path string) string
	}{
		{"create", b.apiCreate, func(p string) string { return fmt.Sprintf(`{"path":%q}`, p) }},
		{"builtin", b.apiBuiltinsImport, func(p string) string { return fmt.Sprintf(`{"name":"hello","path":%q}`, p) }},
		{"template", b.apiTemplatesNew, func(p string) string {
			return fmt.Sprintf(`{"source":"templates/tpl","path":%q}`, p)
		}},
		{"clone", b.apiClone, func(p string) string { return fmt.Sprintf(`{"from":"templates/tpl","to":%q}`, p) }},
		{"git import", b.apiGitImport, func(p string) string {
			return fmt.Sprintf(`{"url":"https://example.invalid/x.git","path":%q}`, p)
		}},
		{"import", b.apiImportsCreate, func(p string) string { return fmt.Sprintf(`{"source":%q,"path":%q}`, srcStatic, p) }},
	}
}

func TestACreationWritesThePathItChecked(t *testing.T) {
	b, st := adoptFx(t)
	root := b.Reg.Root
	ensureImports(t, b) // POST /imports is one of the routes (imports_test.go)
	// the chrome is there, as in every workspace: a directory a member may
	// not make a tile of
	nsWrite(t, root, map[string]string{"root/index.html": "<html>the workspace's page</html>"})
	if err := b.Reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(root, "root", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	member := principalFor(t, st, "dave")

	// each spelling is one the old checks saw as a path of its own and the
	// old writers wrote as the reserved one
	for _, reserved := range []string{"root", "tiles/fresh", "data/x", "homes/dave2"} {
		for _, spell := range []func(string) string{
			func(p string) string { return " " + p },
			func(p string) string { return p + " " },
			func(p string) string { return "\t" + p },
			func(p string) string { return p + "\n" },
			func(p string) string { return " /" + p },
			func(p string) string { return "/ " + p },
			func(p string) string { return " / " + p },
			func(p string) string { return p + "/ " },
			func(p string) string { return " " + p }, // a no-break space: white space to TrimSpace
		} {
			path := spell(reserved)
			for _, rt := range newPathRoutes(b) {
				w := call(t, rt.h, member, "POST", "/x", rt.body(path), nil)
				if w.Code == 200 {
					t.Errorf("%s with path %q: 200 %s", rt.name, path, w.Body)
				}
				if got := st.Owner(reserved); got != "" {
					t.Fatalf("%s with path %q: %s is now owned by %q", rt.name, path, reserved, got)
				}
				if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(reserved), "xbin.json")); err == nil {
					t.Fatalf("%s with path %q: a tile was written at %s", rt.name, path, reserved)
				}
			}
		}
	}
	if after, _ := os.ReadFile(filepath.Join(root, "root", "index.html")); string(after) != string(before) {
		t.Errorf("the workspace's page was rewritten: %q", after)
	}

	// what a spelling may still do: name the path itself. Outer slashes and
	// outer white space come off once, and the result is what is checked,
	// written and owned
	for i, rt := range newPathRoutes(b)[:3] {
		want := fmt.Sprintf("apps/plain-%d", i)
		w := call(t, rt.h, principalFor(t, st, "root2"), "POST", "/x", rt.body(" /"+want+"/ "), nil)
		if w.Code != 200 {
			t.Errorf("%s with outer white space and slashes around a free path: %d %s", rt.name, w.Code, w.Body)
			continue
		}
		if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(want), "xbin.json")); err != nil {
			t.Errorf("%s: the tile is not at %s: %v", rt.name, want, err)
		}
	}
}

// The check every creation route shares refuses a path that is not in the
// one form, whoever asks: a route that forgot to take it in that form is
// stopped there, not at the writer.
func TestCanCreateAtRefusesAPathNotInItsWrittenForm(t *testing.T) {
	b, st := adoptFx(t)
	for _, p := range []auth.Principal{{Owner: true}, principalFor(t, st, "root2"), principalFor(t, st, "dave")} {
		for _, path := range []string{" apps/x", "apps/x ", "/apps/x", "apps/x/", " / apps/x", "\tapps/x"} {
			if ok, msg := b.canCreateAt(p, path, ""); ok || !strings.Contains(msg, "white space or a slash") {
				t.Errorf("canCreateAt(%q) as %+v: ok=%v %q", path, p.UserID, ok, msg)
			}
		}
	}
	for raw, want := range map[string]string{"apps/x": "apps/x", " apps/x/ ": "apps/x", "/apps/x/": "apps/x", "apps/ x": "apps/ x", "root/ ": "root"} {
		if got, ok := util.NewTilePath(raw); !ok || got != want {
			t.Errorf("NewTilePath(%q) = %q, %v; want %q", raw, got, ok, want)
		}
	}
	for _, raw := range []string{" / root", "/ root", "root /", " /\troot"} {
		if got, ok := util.NewTilePath(raw); ok {
			t.Errorf("NewTilePath(%q) = %q, final; a further trim would change it", raw, got)
		}
	}
}
