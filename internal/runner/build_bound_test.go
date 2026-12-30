package runner

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/registry"
)

// longCompileError is a tile's backend whose compile error is as long as
// the tile's writer likes: an undefined name n bytes long.
func longCompileError(t *testing.T, root string, n int) (*registry.Component, string) {
	t.Helper()
	tile := filepath.Join(root, "apps", "x")
	name := "x" + strings.Repeat("y", n)
	for p, body := range map[string]string{
		"go.mod":          "module example.com/x\n\ngo 1.22\n",
		"backend/main.go": "package main\n\nfunc main() { " + name + "() }\n",
	} {
		p = filepath.Join(tile, p)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return &registry.Component{Path: "apps/x", Dir: tile, Manifest: registry.Manifest{Runtime: "go"}}, name
}

// A build's output is only shown — its exit status is the verdict — and a
// tile's code decides how long it is: past buildOutputMax it is cut, and the
// build is neither failed nor ended for it (isolation off here: the direct
// go build; the confined one is TestConfinedGoBuild's). Up to v0.3.85 the
// whole of it was held in xbind's memory.
func TestBuildOutputBounded(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go")
	}
	c, name := longCompileError(t, t.TempDir(), 20000)
	r := &Runner{Root: filepath.Dir(filepath.Dir(c.Dir))}
	defer func(n int) { buildOutputMax = n }(buildOutputMax)
	buildOutputMax = 4096
	_, err := r.build(c)
	var be *BuildError
	if !errors.As(err, &be) || !strings.Contains(be.Output, "undefined: "+name[:200]) {
		t.Fatalf("a broken build: %v, want its compile error", err)
	}
	if len(be.Output) > 4096 {
		t.Errorf("the build's output kept %d bytes, its bound is 4096", len(be.Output))
	}
}

// Where a machine has little memory its builds hold themselves to a part of
// it, never to less than the largest package needs; elsewhere they don't.
func TestBuildMemLimit(t *testing.T) {
	const gib = 1 << 30
	for host, want := range map[int64]int64{0: 0, 1 * gib: 1100 << 20, 2 * gib: 1100 << 20, 4 * gib: 3 * gib / 2, 8*gib - 1: (8*gib - 1) * 3 / 8, 8 * gib: 0, 64 * gib: 0} {
		if got := buildMemLimit(host); got != want {
			t.Errorf("%d MiB: %d MiB, want %d", host>>20, got>>20, want>>20)
		}
	}
}
