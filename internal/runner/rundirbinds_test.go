package runner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/util"
)

// rbFixture is a main backend's binds in the layout where xbind found no
// tmpfs runtime directory and keeps its run directory under the workspace
// (runDirFor's fallback: Docker, an on-disk /tmp, a hand-written unit):
// <ws>/.xbin/run, with the gateway socket, the LLM door and another
// backend's instance directory in it. views are the resource views that
// are mounted (mountPoint's stand-in: the unit tests have no FUSE).
type rbFixture struct {
	lsFixture
	r     *Runner
	c     *registry.Component
	run   string
	views map[string]bool
}

func newRBFixture(t *testing.T) *rbFixture {
	t.Helper()
	f := &rbFixture{lsFixture: newLaunchFixture(t), views: map[string]bool{}}
	f.run = filepath.Join(f.root, ".xbin", "run")
	f.r = &Runner{Root: f.root, RunDir: f.run, Isolate: true, Rootfs: f.rootfs, states: map[string]*state{}}
	f.c = f.comp(t, `{"runtime":"go"}`)
	f.c.Scope = "apps/counter"
	for _, p := range []string{"gateway.sock", "llm.sock", util.CompKey("apps/other") + "/g1.sock"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(f.run, p)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(f.run, p), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	was := mountPoint
	mountPoint = func(dir string) bool { return f.views[filepath.Clean(dir)] }
	t.Cleanup(func() { mountPoint = was })
	return f
}

// view is the canonical path of main's resource name of scope, made a
// directory (mkdir) and marked a mounted view (up).
func (f *rbFixture) view(t *testing.T, scope, name string, mkdir, up bool) string {
	t.Helper()
	d := filepath.Join(f.root, ".xbin", "resenc", util.ScopeKey(scope), name)
	if mkdir {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	} else if err := os.MkdirAll(filepath.Dir(d), 0o755); err != nil {
		t.Fatal(err)
	}
	f.views[d] = up
	return d
}

// covers D257 (fix round F1) — with the run directory under the workspace,
// a backend's sandbox has its own instance directory and the gateway socket
// of it and nothing else: no bind of the run directory or of anything
// above it, whatever its env names. (resourceBinds bound the directory of
// every path under the workspace that any env variable held: XBIN_GATEWAY
// made that the run directory itself, read-write — every other backend's
// socket, the LLM door's, xbind's own.)
func TestRunDirUnderTheWorkspaceIsInNoBackend(t *testing.T) {
	f := newRBFixture(t)
	files := f.view(t, "apps/counter", "files", true, true)
	f.r.EnvForComponent = func(*registry.Component) []string {
		return []string{"XBIN_RES_FILES=" + files, "XBIN_RES_KV=res:apps/counter/kv"}
	}
	sp, err := f.r.spawnSetup(f.c, util.MainDeployment, 1)
	if err != nil {
		t.Fatal(err)
	}
	if want := "XBIN_GATEWAY=" + filepath.Join(f.run, "gateway.sock"); !contains(sp.env, want) {
		t.Fatalf("the env has no %s: %q", want, sp.env)
	}
	data, err := f.r.dataBinds(f.c, sp.env)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != 1 || data[0].Source() != files || data[0].Dst != files || data[0].RO {
		t.Errorf("data binds %+v, want the files view alone, read-write", data)
	}
	spec := f.r.launchSpecWith(f.c, f.bin(f.c), sp.dir, sp.env, sandbox.EgressPolicy{}, "", data, nil)
	own, gw := sp.dir, filepath.Join(f.run, "gateway.sock")
	seen := map[string]bool{}
	for _, b := range spec.Binds {
		src := b.Source()
		switch {
		case b.Mask:
		case within(f.run, src):
			t.Errorf("a bind of %s holds the run directory: %+v", src, b)
		case within(src, f.run) && src != own && src != gw:
			t.Errorf("a bind of %s, in the run directory: %+v", src, b)
		case within(src, f.run):
			seen[src] = true
		}
	}
	if !seen[own] || !seen[gw] {
		t.Errorf("the instance directory and the gateway socket are not both bound: %v", seen)
	}
}

// covers D257 (fix round F1, F2) — what a main backend's env binds: the
// views of its own scope's file resources that are mounted, each from
// .xbin/resenc without a link followed, and nothing else; anything it
// cannot bind as that fails the start with the reason.
func TestMainResourceBinds(t *testing.T) {
	f := newRBFixture(t)
	binds := func(env ...string) ([]sandbox.Bind, error) { return f.r.dataBinds(f.c, lsEnv(env...)) }
	resenc := filepath.Join(f.root, ".xbin", "resenc")
	scopeDir := filepath.Join(resenc, "apps~counter")

	t.Run("a filesystem view and a sqlite file in its own", func(t *testing.T) {
		files, db := f.view(t, "apps/counter", "files", true, true), f.view(t, "apps/counter", "db", true, true)
		got, err := binds("XBIN_RES_FILES="+files, "XBIN_RES_DB="+filepath.Join(db, "db.sqlite"), "XBIN_RES_AGAIN="+files, "XBIN_RES_OUT=/var/lib/elsewhere/x.sqlite")
		if err != nil || len(got) != 2 {
			t.Fatalf("%+v %v, want the two views", got, err)
		}
		for i, want := range []string{files, db} {
			b := got[i]
			if b.Src != resenc || b.Sub == "" || b.Source() != want || b.Dst != want || b.RO {
				t.Errorf("bind %d is %+v, want %s from %s by its relative path, read-write", i, b, want, resenc)
			}
		}
	})
	// F2: a filesystem resource whose view was taken down between the hold's
	// look and the spawn (resenc's takeDown, UnmountAll). It was "not a
	// directory", so it was read as a sqlite file and its parent — the
	// scope's directory, every view of the scope — was bound read-write.
	for name, mkdir := range map[string]bool{"a filesystem view that is gone": false, "a filesystem view that is a bare mountpoint": true} {
		t.Run(name, func(t *testing.T) {
			gone := f.view(t, "apps/counter", "gone", mkdir, false)
			got, err := binds("XBIN_RES_GONE=" + gone)
			for _, b := range got {
				if within(scopeDir, b.Source()) {
					t.Errorf("the scope's directory (every view of the scope) is bound: %+v", b)
				}
				if b.Source() == gone {
					t.Errorf("a bare mountpoint is bound (plaintext a later mount hides): %+v", b)
				}
			}
			if err == nil || !strings.Contains(err.Error(), "XBIN_RES_GONE") || !strings.Contains(err.Error(), "isn't mounted") {
				t.Errorf("the start is not refused with its reason: %+v %v", got, err)
			}
		})
	}
	t.Run("a sqlite file whose view is not mounted", func(t *testing.T) {
		db := f.view(t, "apps/counter", "cold", true, false)
		if got, err := binds("XBIN_RES_COLD=" + filepath.Join(db, "cold.sqlite")); err == nil || !strings.Contains(err.Error(), "isn't mounted") {
			t.Errorf("%+v %v, want the start refused", got, err)
		}
	})
	t.Run("only resource variables", func(t *testing.T) {
		// (each of these had its directory bound read-write: data/ itself)
		got, err := binds("STATE="+filepath.Join(f.root, "data", "users.json"), "XBIN_IFACE_X_URL="+filepath.Join(f.root, "data", "vault", "x"))
		if err != nil || len(got) != 0 {
			t.Errorf("%+v %v, want no bind", got, err)
		}
	})
	for name, v := range map[string]string{
		"another scope's view":              f.view(t, "apps/other", "secret", true, true),
		"the scope's own directory":         scopeDir,
		"a path deeper in a view":           filepath.Join(f.view(t, "apps/counter", "deep", true, true), "a", "b"),
		"a file that is not the database":   filepath.Join(f.view(t, "apps/counter", "db2", true, true), "other.sqlite"),
		"a deployment's volume":             filepath.Join(resenc, ".deployments", "apps~counter", "dev", "fs", "files"),
		"a path elsewhere in the workspace": filepath.Join(f.root, "data", "resources", "apps~counter", "files"),
		"the run directory":                 filepath.Join(f.run, "gateway.sock"),
	} {
		t.Run("refused: "+name, func(t *testing.T) {
			if err := os.MkdirAll(filepath.Dir(v), 0o755); err != nil {
				t.Fatal(err)
			}
			got, err := binds("XBIN_RES_X=" + v)
			if err == nil || len(got) != 0 || !strings.Contains(err.Error(), "XBIN_RES_X") {
				t.Errorf("%+v %v, want the start refused naming the variable", got, err)
			}
		})
	}
}

func contains(list []string, s string) bool {
	for _, e := range list {
		if e == s {
			return true
		}
	}
	return false
}
