package broker

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/backup"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/users"
)

// tildeFx is a v0.3.79-shaped workspace whose first boot knows the given
// tiles (one may be spelled with '~').
func tildeFx(t *testing.T, files map[string]string) *Broker {
	t.Helper()
	root := t.TempDir()
	files["xbin.json"] = `{"schema":1}`
	for rel, body := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	reg, err := registry.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	b, err := New(reg, events.NewHub(), false)
	if err != nil {
		t.Fatal(err)
	}
	st, err := users.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b.Users = st
	return b
}

// Sixth review 1 (the reviewer's probe): an admin's restore of a '~' tile
// the workspace held before the upgrade — registered, holding its own name
// — and of the same tile removed (offloaded-full) with its claim standing,
// both go through, as at v0.3.79; the restore takes the scope data key its
// archive roots, so its scope is its own at the next scan.
func TestRestoreOfAKnownTildeTile(t *testing.T) {
	const comp = "apps/old~tile"
	b := tildeFx(t, map[string]string{comp + "/xbin.json": `{}`, comp + "/index.html": `<html>before</html>`, "apps/other/xbin.json": `{}`})
	if h, _ := b.Reg.NameHolder(comp); h != comp {
		t.Fatalf("premise: %s's name held by %q", comp, h)
	}
	man := backup.Manifest{Component: comp, Scope: comp, ScopeRoot: true, Includes: []string{"source"}}
	if _, err := b.restore(comp, safetyArchive(t, man, archiveEntry{"source/index.html", "<html>back</html>"}), nil); err != nil {
		t.Errorf("restore of a registered '~' tile that holds its own name: %v", err)
	}
	if err := os.RemoveAll(filepath.Join(b.Reg.Root, comp)); err != nil {
		t.Fatal(err)
	}
	_ = b.Reg.Rescan()
	if _, err := b.restore(comp, safetyArchive(t, man, archiveEntry{"source/xbin.json", "{}"},
		archiveEntry{"source/index.html", "<html>back</html>"}, archiveEntry{"source/scope.json", `{"resources":{"q":{"type":"kv"}}}`}), nil); err != nil {
		t.Fatalf("restore of a removed '~' tile whose claim stands: %v", err)
	}
	_ = b.Reg.Rescan()
	if _, ok := b.Reg.Component(comp); !ok {
		t.Fatal("not registered after the restore")
	}
	if sm := b.Reg.Scopes()[comp]; sm == nil || sm.Err != "" || len(sm.Resources) != 1 {
		t.Errorf("its scope after the restore: %+v", sm)
	}
}

// A '~' tile restored into a workspace that never knew it (disaster
// recovery into a fresh one) is claimed and registered; one whose other
// spelling is a live tile is refused — 409, its backend not stopped,
// nothing written — whether the '~' tile is live or not; a non-'~' one
// beside a live '~' spelling likewise.
func TestRestoreTildeRefusalsChangeNothing(t *testing.T) {
	for _, tc := range []struct {
		name, comp string
		files      map[string]string
		ok         bool
	}{
		{"fresh workspace", "apps/a~b", map[string]string{"apps/other/xbin.json": `{}`}, true},
		{"other spelling live", "apps/a~b", map[string]string{"apps/a/b/xbin.json": `{}`}, false},
		{"both live", "apps/a~b", map[string]string{"apps/a/b/xbin.json": `{}`, "apps/a~b/xbin.json": `{}`, "apps/a~b/index.html": "<html>live</html>"}, false},
		{"'~' spelling live", "apps/a/b", map[string]string{"apps/a~b/xbin.json": `{}`, "apps/a/b/xbin.json": `{}`}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := plaintextVault(tildeFx(t, tc.files))
			var stopped []string
			b.StopBackend = func(tile string) { stopped = append(stopped, tile) }
			man := backup.Manifest{Component: tc.comp, Scope: tc.comp, ScopeRoot: true, Includes: []string{"source"}}
			arch := safetyArchive(t, man, archiveEntry{"source/xbin.json", "{}"}, archiveEntry{"source/index.html", "<html>restored</html>"})
			b.ProxyHandler = &fakeArchiver{latest: arch.Bytes()}
			if err := b.Reg.MutateWorkspace(func(ws *registry.WorkspaceManifest) {
				ws.Bindings = map[string]map[string]registry.Binding{"*": {archiveSlot: {{Ref: "apps/archiver"}}}}
			}); err != nil {
				t.Fatal(err)
			}
			_ = b.Reg.Rescan()
			before := wsSnapshot(t, b.Reg.Root)
			w := call(t, b.apiRestore, auth.Principal{Owner: true}, "POST", "/restore", `{"component":"`+tc.comp+`"}`, nil)
			if tc.ok {
				if w.Code != 200 {
					t.Fatalf("restore: %d %s", w.Code, w.Body)
				}
				if _, ok := b.Reg.Component(tc.comp); !ok {
					t.Errorf("not registered after the restore")
				}
				return
			}
			if w.Code != 409 || !strings.Contains(w.Body.String(), "resource data key") {
				t.Errorf("restore: %d %s", w.Code, w.Body)
			}
			if slices.Contains(stopped, tc.comp) {
				t.Errorf("a refused restore stopped the backend: %v", stopped)
			}
			after := wsSnapshot(t, b.Reg.Root)
			delete(before, "xbin.json") // (the binding written above, before the snapshot: unchanged)
			delete(after, "xbin.json")
			if d := snapshotDiff(before, after); len(d) > 0 {
				t.Errorf("a refused restore changed:\n  %s", strings.Join(d, "\n  "))
			}
		})
	}
}
