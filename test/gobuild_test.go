//go:build integration

package test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/test/prebuilt"
)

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
	whole := append(in("library-*"), in("sqlite-*")...)
	if n := strings.Count(string(log), "compiled once for all tiles"); n != len(whole) {
		t.Errorf("%d were finished, %v have a cache's name", n, whole)
	}
}
