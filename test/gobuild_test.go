//go:build integration

package test

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/test/prebuilt"
)

// goRuns is how many builds a daemon has run: each is a shell that runs go and,
// beside it, the list of what it reads.
func (d *isoDaemon) goRuns(t *testing.T) (n int) {
	t.Helper()
	b, err := os.ReadFile(d.trace())
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasSuffix(line, " sh") {
			n++
		}
	}
	return n
}

// A stopped Go tile starts without a build when nothing that its last one
// read has changed: after it was stopped, and after xbind was restarted; a
// change is built, and so is one that was made while xbind was down.
func TestStartWithoutABuild(t *testing.T) {
	d := startIsolatedDaemon(t, isoOpts{})
	const tile = "apps/counter"
	dir := filepath.Join(d.WS, filepath.FromSlash(tile))
	if err := os.CopyFS(dir, os.DirFS(filepath.Join(repo, "examples", "counter-go"))); err != nil {
		t.Fatal(err)
	}
	listed := func() bool {
		_, body := d.do(t, "GET", "/api/xbin/components", "")
		return strings.Contains(body, `"`+tile+`"`)
	}
	if !waitFor(listed, daemonGuard) {
		t.Fatal("the tile was never listed")
	}
	start := func(what string, builds bool) {
		t.Helper()
		was := d.goRuns(t)
		if code, body := d.do(t, "GET", "/api/"+tile+"/count", ""); code != http.StatusOK {
			t.Fatalf("%s: %d %s", what, code, body)
		}
		if n := d.goRuns(t) - was; builds && n == 0 || !builds && n != 0 {
			t.Errorf("%s: %d builds, want one: %v", what, n, builds)
		}
	}
	stop := func() {
		t.Helper()
		for _, state := range []string{"disabled", "enabled"} {
			if code, body := d.do(t, "POST", "/api/xbin/lifecycle", `{"component":"`+tile+`","state":"`+state+`"}`); code != http.StatusOK {
				t.Fatalf("%s: %d %s", state, code, body)
			}
		}
	}
	start("the first start", true)
	for range 2 {
		stop()
		start("stopped, and asked again", false)
	}
	d.restart(t)
	start("after a restart of xbind", false)

	d.stop(t)
	main := filepath.Join(dir, "backend", "main.go")
	b, err := os.ReadFile(main)
	if err == nil {
		err = os.WriteFile(main, append(b, "\n// changed while xbind was down\n"...), 0o644)
	}
	if err != nil {
		t.Fatal(err)
	}
	d.start(t)
	start("changed while xbind was down", true)
	stop()
	start("and nothing since", false)
}

// A real xbind makes the shared Go caches by itself, a moment after its start,
// and ends that when it is stopped: what is half made has no cache's name.
func TestSharedGoCachesInTheBackground(t *testing.T) {
	bin := t.TempDir()
	if err := prebuilt.Build(repo, filepath.Join(bin, "bx"), "./cmd/bx", true); err != nil {
		t.Fatal(err)
	}
	d := startIsolatedDaemon(t, isoOpts{Env: []string{"XBIN_GO_CACHE=", "XBIN_BIN=" + bin}})
	in := func(names string) []string {
		dirs, _ := filepath.Glob(filepath.Join(d.WS, ".xbin", "cache", "go-shared", names))
		return dirs
	}
	if !waitFor(func() bool { return len(in(".new-*"))+len(in("library-*")) > 0 }, daemonGuard) {
		t.Fatalf("no shared cache was begun:\n%s", d.logTails())
	}
	d.stop(t)
	log, err := os.ReadFile(d.logPath)
	if err != nil {
		t.Fatal(err)
	}
	whole := slices.Concat(in("library-*"), in("sqlite-*"), in("sqlite-*/go-build-*"))
	if n := strings.Count(string(log), "made once for all tiles"); n != len(whole) {
		t.Errorf("%d were finished, %v have a cache's name", n, whole)
	}
}
