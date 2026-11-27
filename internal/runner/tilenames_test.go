package runner

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/util"
)

// K1 at the runner: a component whose CompKey is another tile's would build
// into that tile's .xbin/build/<CompKey>/bin — the binary the other tile's
// backend is started from — and share its Go caches and env layer. The
// colliding pair (util.CompKey's first 24 characters and 32 hash bits) was
// found with a throwaway 16-thread search; TestCollidingPairsCollide
// (internal/registry) keeps it honest.
func TestCollidingTileBuildsNothingForTheHolder(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh for the fake go")
	}
	_, _ = hostToolchain() // the real GOROOT, before the fake go is on PATH
	const victim, nested = "apps/customer-support-desk", "apps/customer-support-desk-notes/nbab02it0"
	root := t.TempDir()
	fake := t.TempDir()
	// the fake go writes the directory it built in into the binary (-o $3)
	writeExec(t, filepath.Join(fake, "go"), "#!/bin/sh\npwd > \"$3\"\n")
	t.Setenv("PATH", fake+string(os.PathListSeparator)+os.Getenv("PATH"))
	write := func(rel, s string) {
		t.Helper()
		p := filepath.Join(root, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(victim+"/xbin.json", `{"runtime":"go"}`)
	write(victim+"/backend/main.go", "package main\n\nfunc main() {}\n")
	write("apps/customer-support-desk-notes/xbin.json", `{"runtime":"go"}`)
	reg, err := registry.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	r := &Runner{Root: root, Reg: reg}
	v, ok := reg.Component(victim)
	if !ok {
		t.Fatal("the victim isn't registered")
	}
	bin, err := r.build(v)
	if err != nil {
		t.Fatal(err)
	}

	// a session in the member's own tile makes a nested tile
	write(nested+"/xbin.json", `{"runtime":"go"}`)
	write(nested+"/backend/main.go", "package main\n\nfunc main() {}\n")
	if err := reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	if c, ok := reg.Component(nested); ok {
		if _, err := r.build(c); err != nil {
			t.Fatal(err)
		}
		got, _ := os.ReadFile(bin)
		t.Fatalf("%s is registered and its build wrote %s (%s's backend binary, .xbin/build/%s/bin): it now holds the build of %q",
			nested, bin, victim, util.CompKey(victim), strings.TrimSpace(string(got)))
	}
	if got, _ := os.ReadFile(bin); !strings.HasSuffix(strings.TrimSpace(string(got)), victim) {
		t.Fatalf("the victim's binary holds %q", got)
	}
}
