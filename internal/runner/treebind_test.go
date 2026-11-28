package runner

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/util"
)

// covers D257 (H3) — wherever the runner shows a sandbox a tree of code, the
// tree is named from a root whose path is xbind's own and the rest is never
// followed through a link (sandbox.Bind's Sub): a tile's work tree from the
// workspace root — a nested tile's path is its parent's writers' to replace
// — and a checkpoint's or a sealed component's tree from the directory
// xbind keeps it in. The backend's code bind, the binds of what nests in a
// checkpoint, the setup run's, the built binary's, and a Go build's working
// directory and plan. A bind of such a path by the path alone is what the
// audit of 2026-11-27 found followed a link swapped in after every check.
func TestBindsNameTreesFromTheirRoot(t *testing.T) {
	const a = "apps/a"
	w := newCkWorkspace(t, map[string]string{
		a:              `{"runtime":"go"}`,
		a + "/x/data":  `{"runtime":"go"}`, // nested: every entry on its path is a's writers'
		a + "/pin":     `{}`,               // nested and pinned
		"apps/other":   `{"runtime":"go"}`,
		"apps/other/n": `{}`,
	}, map[string]string{a: ckTree('a'), a + "/pin": ckTree('b')})
	r := w.runner()
	bin := filepath.Join(w.root, ".xbin/build", util.CompKey(a), "bin")
	named := func(what string, b sandbox.Bind, root, sub, dst string) {
		t.Helper()
		if b.Src != root || b.Sub != sub || b.Dst != dst || !b.RO || b.Mask {
			t.Errorf("%s is bound as %+v, want %s from the root %s, read-only at %s", what, b, sub, root, dst)
		}
	}
	deploy := func(p string) string { return filepath.Dir(w.mat(p, "x")) }

	// a tile on its work tree, at the top and nested in another tile
	for _, p := range []string{a, a + "/x/data", "apps/other/n"} {
		c := &registry.Component{Path: p, Dir: w.dir(p), Manifest: registry.Manifest{Runtime: "go", Setup: "true"}}
		spec := r.launchSpec(c, bin, lsDir, nil, sandbox.EgressPolicy{}, "")
		named(p+"'s code", spec.Binds[0], w.root, p, w.dir(p))
		named(p+"'s setup run", r.envSetupSpec(c, "/u", "/w").Binds[0], w.root, p, w.dir(p))
		cmd, _, err := r.goBuildCmd(c, "./backend", goBuild{out: bin, outDir: filepath.Dir(bin)})
		if err != nil {
			t.Skipf("no Go toolchain here: %v", err)
		}
		if cmd.Root != w.root || cmd.Dir != w.dir(p) || cmd.DirFrom != "" {
			t.Errorf("%s's build runs in %+v, want its directory named from the workspace root", p, cmd)
		}
		named(p+"'s build, as the sandbox binds it", dirBind(t, cmd), w.root, p, w.dir(p))
	}

	// pinned: the checkpoint from the directory xbind keeps it in, a nested
	// work tree from the workspace root, a nested checkpoint from its own
	v := w.view(a, "go")
	spec := r.launchSpec(v, bin, lsDir, nil, sandbox.EgressPolicy{}, "")
	named("a pinned tile's code", spec.Binds[0], deploy(a), ckTree('a'), w.dir(a))
	named("a pinned tile's setup run", r.envSetupSpec(v, "/u", "/w").Binds[0], deploy(a), ckTree('a'), w.dir(a))
	nested, err := r.nestedBinds(v)
	if err != nil || len(nested) != 2 {
		t.Fatalf("nested binds %+v %v", nested, err)
	}
	named("a pinned nested tile", nested[0], deploy(a+"/pin"), ckTree('b'), w.dir(a+"/pin"))
	named("a nested tile on its work tree", nested[1], w.root, a+"/x/data", w.dir(a+"/x/data"))
	cmd, _, err := r.goBuildCmd(v, "./backend", goBuild{dirFrom: v.CodeRoot, out: bin, outDir: filepath.Dir(bin)})
	if err == nil {
		if cmd.Root != deploy(a) || cmd.DirFrom != v.CodeRoot || cmd.Dir != w.dir(a) {
			t.Errorf("a checkpoint's build runs in %+v, want its tree named from %s", cmd, deploy(a))
		}
		named("a checkpoint's build, as the sandbox binds it", dirBind(t, cmd), deploy(a), ckTree('a'), w.dir(a))
	}
	plan, err := r.checkpointPlan(v, ckTree('a'), v.CodeRoot)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range plan.binds {
		if b.Sub == "" || strings.HasPrefix(b.Sub, "..") {
			t.Errorf("a checkpoint build shows %s by its path: %+v", b.Dst, b)
		}
	}

	// the built binary: its directory is xbind's, its name is what a build wrote
	var got *sandbox.Bind
	for i, b := range spec.Binds {
		if b.Dst == "/run/backend" {
			got = &spec.Binds[i]
		}
	}
	if got == nil {
		t.Fatal("no binary bind")
	}
	named("the built binary", *got, filepath.Dir(bin), "bin", "/run/backend")

	// treeRoot: the workspace root for the tile tree only
	for dir, want := range map[string]string{
		w.dir(a):               w.root,
		w.dir("apps/a/x/data"): w.root,
		w.mat(a, ckTree('a')):  deploy(a),
		filepath.Join(w.root, ".xbin/sealed/agent/0123"): filepath.Join(w.root, ".xbin/sealed/agent"),
		"/elsewhere/tree": "/elsewhere",
		w.root:            filepath.Dir(w.root),
	} {
		if got := r.treeRoot(dir); got != want {
			t.Errorf("treeRoot(%s) = %s, want %s", dir, got, want)
		}
	}
	if got := (&Runner{}).treeRoot("/ws/apps/a"); got != "/ws/apps" {
		t.Errorf("a runner without a root names a tree from %s", got)
	}
}

// dirBind is the bind a confined run makes for its working directory.
func dirBind(t *testing.T, cmd confine.Cmd) sandbox.Bind {
	t.Helper()
	b, ok := cmd.DirBind()
	if !ok {
		t.Fatalf("the run has no working directory: %+v", cmd)
	}
	return b
}
