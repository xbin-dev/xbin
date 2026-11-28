package term

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/sandbox"
)

// A session's directory is a tile: never one of xbind's own trees, whose
// masks its read-write bind would otherwise cover (sessiondir.go).
func TestSessionDirIsATile(t *testing.T) {
	m := &Manager{TileAt: func(rel string) (string, bool) {
		for _, tile := range []string{"apps/a", "notes+ideas"} {
			if rel == tile || len(rel) > len(tile) && rel[:len(tile)+1] == tile+"/" {
				return tile, true
			}
		}
		return "", false
	}}
	for rel, ok := range map[string]bool{
		"apps/a": true, "apps/a/sub/dir": true, "notes+ideas": true,
		".xbin": false, ".xbin/run": false, "data": false, "data/vault": false, "homes": false, "homes/ann": false,
		"vendor": false, "xbin/agent": false, "apps/a/.git": false, "apps/../.xbin": false, "apps": false, "apps/nosuch": false, "": false,
	} {
		if why := m.sessionDir(rel); (why == "") != ok {
			t.Errorf("sessionDir(%q) = %q, want allowed=%v", rel, why, ok)
		}
	}
	// without a registry the shape alone decides: xbind's trees stay out
	bare := &Manager{}
	if bare.sessionDir("apps/whatever") != "" || bare.sessionDir(".xbin") == "" || bare.sessionDir("data") == "" {
		t.Error("a manager without a registry: a component-shaped path passes, xbind's own trees never")
	}
	// and whatever asked for it, no read-write bind is laid over the masks
	root := "/ws"
	for _, rel := range []string{".xbin", "data", "homes", "apps/../.xbin"} {
		for _, b := range scopedBinds(root, rel, rel, "/ws/homes/ann", nil, nil) {
			if !b.RO && !b.Mask && b.Src != "" && b.Source() != "/ws/homes/ann" {
				t.Errorf("scopedBinds(%q) binds %s read-write", rel, b.Source())
			}
		}
	}
	rw := false
	for _, b := range scopedBinds(root, "apps/a", "apps/a", "/ws/homes/ann", nil, nil) {
		rw = rw || (!b.RO && b.Source() == filepath.Join(root, "apps/a"))
	}
	if !rw {
		t.Error("a tile's own directory is no longer bound read-write")
	}
}

// covers D257 — whatever of the tile tree a session's sandbox binds is
// named from the workspace root, the rest of its path walked without a link
// (sandbox.Bind's Sub): the session's own directory read-write, and each
// tile a member's view shows read-only. A bind of such a path by the path
// alone is what let a directory swapped for a link, after every check,
// mount xbind's data/ in the session. The person's home is named from
// homes/ and the staged view from .xbin/term, each by its own entry, never
// followed; only the root itself and the extras are bound as they are
// named; and a readable tile that is a link, or lies behind one, when the
// view is built is left out of it.
func TestSessionBindsNameTilesFromTheRoot(t *testing.T) {
	root := t.TempDir()
	view := filepath.Join(root, ".xbin", "term", "view-x") // where stageView makes one
	home := HomeDir(root, "pat")
	for _, d := range []string{"apps/crm/src", "apps/open", "apps/nested/in", "apps/behind/real", "homes/pat", "data"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for link, target := range map[string]string{"apps/linked": "open", "apps/behind/l": filepath.Join(root, "data")} {
		if err := os.Symlink(target, filepath.Join(root, link)); err != nil {
			t.Fatal(err)
		}
	}
	extra := []sandbox.Bind{{Src: "/opt/xbin/sdk", Dst: "/opt/xbin/sdk", RO: true}}
	readable := []string{"apps/crm", "apps/open", "apps/nested/in", "apps/linked", "apps/behind/l", "apps/gone"}
	at := func(rel string) string { return filepath.Join(root, filepath.FromSlash(rel)) }
	for name, c := range map[string]struct {
		binds []sandbox.Bind
		rw    []string
		ro    []string
	}{
		"an admin's":                     {scopedBinds(root, "apps/crm", "apps/crm/src", home, extra, []string{"apps/secret"}), []string{"apps/crm/src"}, nil},
		"a member's":                     {scopedBindsView(root, "apps/crm", "apps/crm/src", home, view, readable, extra), []string{"apps/crm/src"}, []string{"apps/crm", "apps/open", "apps/nested/in"}},
		"a member's, on the tile itself": {scopedBindsView(root, "apps/crm", "apps/crm", home, view, readable, extra), []string{"apps/crm"}, []string{"apps/open", "apps/nested/in"}},
	} {
		got := map[string]sandbox.Bind{}
		for _, b := range c.binds {
			if b.Mask || b.Src == "" {
				continue
			}
			src := b.Source()
			tree := strings.HasPrefix(src, root+"/") && !strings.HasPrefix(src, at("homes")+"/") && !strings.HasPrefix(src, at(".xbin")+"/")
			switch {
			case src == home:
				if b.Src != at("homes") || b.Sub != "pat" {
					t.Errorf("%s: the home is bound as %+v, want it from homes/ by its key", name, b)
				}
				continue
			case src == view:
				if b.Src != at(".xbin/term") || b.Sub != "view-x" || b.Dst != root || !b.RO {
					t.Errorf("%s: the view is bound as %+v, want it from .xbin/term, read-only at the root", name, b)
				}
				continue
			case !tree:
				if b.Sub != "" {
					t.Errorf("%s: %+v names a path of xbind's own with a Sub", name, b)
				}
				continue
			case b.Src != root || b.Sub == "":
				t.Errorf("%s: %s is bound by its path (%+v): a link swapped onto it would be followed", name, src, b)
			case b.Dst != src:
				t.Errorf("%s: %s is bound at %s, not at its own path", name, src, b.Dst)
			}
			got[src] = b
		}
		want := map[string]bool{} // path → read-only
		for _, rel := range c.rw {
			want[at(rel)] = false
		}
		for _, rel := range c.ro {
			want[at(rel)] = true
		}
		for src, ro := range want {
			if b, ok := got[src]; !ok || b.RO != ro {
				t.Errorf("%s: %s is bound as %+v (bound %v), want read-only=%v", name, src, b, ok, ro)
			}
		}
		for src := range got {
			if _, ok := want[src]; !ok {
				t.Errorf("%s: %s is bound and should not be (a link, or behind one, or gone)", name, src)
			}
		}
	}
}

// A terminal asked at an inert directory is told what is true of it — its
// name, and the tile it lies in, where a terminal opens — not "no tile"
// (fifth review, small).
func TestSessionAtAnInertDirectorySaysWhy(t *testing.T) {
	m := &Manager{
		TileAt: func(rel string) (string, bool) { return "", false },
		NotTileWhy: func(rel string) string {
			if rel == "apps/a/sub" {
				return "apps/a/sub is not registered as a tile: … — open the terminal at apps/a: the directory is in its tree"
			}
			return ""
		},
	}
	if why := m.sessionDir("apps/a/sub"); !strings.Contains(why, "open the terminal at apps/a") || strings.Contains(why, "nor inside one") {
		t.Errorf("at the inert directory: %q", why)
	}
	if why := m.sessionDir("apps/none"); !strings.Contains(why, "nor inside one") {
		t.Errorf("in no tile: %q", why)
	}
}
