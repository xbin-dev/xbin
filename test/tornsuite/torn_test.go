//go:build integration

// Package tornsuite runs test/torn in `make integration`: the judge that
// says whether encrypted SQLite databases survive a power cut
// (test/torn/README.md). It is a module of its own, for it needs go-fuse and
// SQLite, which xbin's own module doesn't; so it is built and run from here.
//
// Needs gocryptfs (XBIN_GOCRYPTFS, else bin/gocryptfs), FUSE, user namespaces
// and seccomp, and skips without, saying what is missing. The full run, some
// 400,000 states, is `make torn TORN=-full`.
package tornsuite

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const module = "../torn"

// tool builds the judge.
func tool(t *testing.T) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "torn")
	cmd := exec.Command("go", "build", "-o", out, ".")
	cmd.Dir, cmd.Env = module, environ()
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build %s: %v\n%s", module, err, b)
	}
	return out
}

// environ: the module must not resolve through the repo's go.work.
func environ() []string { return append(os.Environ(), "GOWORK=off", "CGO_ENABLED=0") }

func gocryptfs(t *testing.T) string {
	t.Helper()
	bin := os.Getenv("XBIN_GOCRYPTFS")
	if bin == "" {
		bin = "../../bin/gocryptfs"
	}
	abs, err := filepath.Abs(bin)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(abs); err != nil {
		t.Skipf("no gocryptfs at %s: run `make gocryptfs` or set XBIN_GOCRYPTFS", abs)
	}
	return abs
}

// torn runs the judge and fails the test unless it ends well. It takes few
// processors: other suites run beside it.
func torn(t *testing.T, tool string, args ...string) {
	t.Helper()
	args = append([]string{"-jobs", fmt.Sprint(min(8, 2*runtime.NumCPU()))}, args...)
	cmd := exec.Command(tool, args...)
	cmd.Env = environ()
	var b bytes.Buffer
	cmd.Stdout, cmd.Stderr = &b, &b
	err := cmd.Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) && ee.ExitCode() == 77 {
		t.Skip(strings.TrimSpace(b.String()))
	}
	t.Logf("torn %s\n%s", strings.Join(args, " "), b.String())
	if err != nil {
		t.Fatalf("torn: %v", err)
	}
}

// TestDatabasesAfterAPowerCut judges the gocryptfs that is here, with an undo log
// if it can keep one and without, as xbind mounts volumes unless it is asked for
// one. With it every database with pages of 4,096 bytes and more has to come back;
// without some are refused, and none may ever open with something else in it.
func TestDatabasesAfterAPowerCut(t *testing.T) {
	bin, judge := gocryptfs(t), tool(t)
	for _, how := range [][]string{nil, {"-no-undo"}} {
		torn(t, judge, append(how, "-gocryptfs", bin, "-old", os.Getenv("XBIN_GOCRYPTFS_STOCK"))...)
	}
}

// TestTheJudgeItself: without encryption no state may be bad, or it asks for
// more than SQLite promises; and two cures that are known to be wrong must be
// found so, or it doesn't see what it is for.
func TestTheJudgeItself(t *testing.T) {
	bin, judge := gocryptfs(t), tool(t)
	torn(t, judge, "-plain", "-states", "200")
	for rule, only := range map[string]string{
		"any":   "^(small|large), (DELETE|WAL) FULL 4096",
		"first": "^small, (DELETE|WAL) FULL 1024",
	} {
		cure := filepath.Join(t.TempDir(), rule)
		script := fmt.Sprintf("#!/bin/sh\nexec '%s' wrong-cure %s '%s' \"$@\"\n", judge, rule, bin)
		if err := os.WriteFile(cure, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		torn(t, judge, "-gocryptfs", cure, "-old", "", "-expect", "wrong", "-only", only, "-states", "80")
	}
}

// TestTheModelOfTheDisk runs the module's own tests: what the judge believes
// a disk may hold, against small file systems that work as ext4 and xfs do.
func TestTheModelOfTheDisk(t *testing.T) {
	cmd := exec.Command("go", "test", "-count=1", "./...")
	cmd.Dir, cmd.Env = module, environ()
	b, err := cmd.CombinedOutput()
	t.Logf("%s", b)
	if err != nil {
		t.Fatal(err)
	}
}
