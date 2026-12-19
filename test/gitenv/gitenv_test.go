package gitenv

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func init() { Isolate() }

// A fetch in a repository whose automatic maintenance would act runs none:
// the maintenance would take objects/maintenance.lock and go on in the
// background once the fetch returned (Isolate). Its pre-auto-gc hook is
// what the maintenance asks first, before it forks: the gc task enabled, a
// threshold of one loose object that two names in objects/17 pass.
func TestGitRunsNoAutomaticMaintenance(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git on PATH")
	}
	dir := t.TempDir()
	up, st := filepath.Join(dir, "up"), filepath.Join(dir, "st.git")
	git(t, dir, "init", "-q", "-b", "main", up)
	if err := os.WriteFile(filepath.Join(up, "a"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.email=a@example.com", "-c", "user.name=Ana", "commit", "-q", "-m", "a")
	git(t, dir, "init", "-q", "--bare", st)
	git(t, st, "config", "maintenance.gc.enabled", "true")
	git(t, st, "config", "gc.auto", "1")
	for _, d := range []string{"objects/17", "hooks"} {
		if err := os.MkdirAll(filepath.Join(st, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []string{"1", "2"} {
		if err := os.WriteFile(filepath.Join(st, "objects", "17", strings.Repeat("0", 37)+n), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ran := filepath.Join(dir, "maintenance-ran")
	hook := "#!/bin/sh\n: > '" + ran + "'\nexit 1\n" // exit 1: no gc after all
	if err := os.WriteFile(filepath.Join(st, "hooks", "pre-auto-gc"), []byte(hook), 0o755); err != nil {
		t.Fatal(err)
	}

	git(t, st, "fetch", "-q", up, "HEAD")
	if _, err := os.Lstat(ran); err == nil {
		t.Error("the fetch ran automatic maintenance: its pre-auto-gc hook ran")
	}
	if _, err := os.Lstat(filepath.Join(st, "objects", "maintenance.lock")); err == nil {
		t.Error("a maintenance outlived the fetch: objects/maintenance.lock is held")
	}
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}
