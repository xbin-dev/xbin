//go:build linux && integration

package broker

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

// covers D288 D78 D119h — importing under real isolation: every git run on
// the stage and the store is a sandbox's (the stage read to look at the
// tile, the checkpoint recorded and materialized), the code API reads the
// version main runs, and a tile with a backend is no longer refused — the
// host runs tiles isolated — its main pinned to the import's checkpoint.
// (No runner here: its first deploy ends failed, which leaves main pinned
// and marked, never on the work tree.)
func TestImportUnderIsolation(t *testing.T) {
	fs := os.Getenv("XBIN_TEST_ROOTFS")
	if fs == "" {
		fs, _ = filepath.Abs("../../.rootfs")
	}
	if _, err := os.Stat(filepath.Join(fs, "usr", "bin", "git")); err != nil || !sandbox.Available() {
		t.Skip("no rootfs with git, or no user namespaces")
	}
	b, _, dp, _ := importFx(t)
	confine.Configure(fs)
	t.Cleanup(func() { confine.Configure("") })
	if !confine.Isolated() {
		t.Fatal("not isolated")
	}
	admin := auth.Principal{Owner: true}

	w := call(t, b.apiImportsCreate, admin, "POST", "/imports", `{"source":"`+srcStatic+`"}`, nil)
	if w.Code != 200 {
		t.Fatalf("a static tile: %d %s", w.Code, w.Body)
	}
	tree := answerOf(t, call(t, b.apiCodeTree, admin, "GET", "/code/tree?component=apps/cal", "", nil))
	if files := tree["files"].([]any); len(files) != 3 || tree["readonly"] != "imported" {
		t.Errorf("/code/tree: %v", tree)
	}
	file := answerOf(t, call(t, b.apiCodeFile, admin, "GET", "/code/file?component=apps/cal&file=index.html", "", nil))
	if file["content"] != "<h1>cal</h1>\n" {
		t.Errorf("/code/file: %v", file)
	}
	r := answerOf(t, call(t, b.apiImportsResolve, admin, "GET", "/imports/resolve?source="+srcGo, "", nil))
	if r["refused"] != nil || r["tile"].(map[string]any)["runtime"] != "go" {
		t.Errorf("resolve of a backend tile on an isolated host: %v", r)
	}

	w = call(t, b.apiImportsCreate, admin, "POST", "/imports", `{"source":"`+srcGo+`"}`, nil)
	if w.Code != 200 {
		t.Fatalf("a tile with a backend, under isolation: %d %s", w.Code, w.Body)
	}
	deploy := int64(answerOf(t, w)["deploy"].(float64))
	ok, text, err := dp.WaitImport(context.Background(), "apps/api", deploy)
	if ok || err != nil || !strings.Contains(text, "no runner") {
		t.Fatalf("premise: this fixture has no runner, so the first deploy fails: %v %q %v", ok, text, err)
	}
	rec := dp.Lookup("apps/api").Record
	if d := rec.Deployments["main"]; rec.Import == nil || d.Checkpoint == nil || d.State != "failed" || rec.LiveReload != "" {
		t.Errorf("the backend tile's record: %+v", rec)
	}
	if c, ok := b.Reg.Component("apps/api"); !ok || !c.HasBackend() || !c.Unfilled {
		t.Errorf("the backend tile's component: %+v %v", c, ok)
	}
}
