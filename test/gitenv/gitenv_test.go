package gitenv

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func init() { Isolate() }

// covers the no-maintenance settings in each form a test's git takes them —
// the isolated process's environment, -c options on one command, and the
// configuration of a repository pushed into: a fetch, and a push into a
// repository, whose automatic maintenance would act run none. Running, it
// would take objects/maintenance.lock and go on in the background once the
// command returned. Its pre-auto-gc hook is what it asks first, before it
// forks, so a mark the hook leaves is there when the command returns: the
// gc task enabled, a threshold of one loose object that two names in
// objects/17 pass. The premise is that the hook does run without them.
func TestGitRunsNoAutomaticMaintenance(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git on PATH")
	}
	isolated, bare := os.Environ(), settingsFree()
	for _, c := range []struct {
		name string
		env  []string // the command's
		args []string // before the command
		push bool     // a push into the repository, rather than a fetch in it
		cfg  bool     // the repository's own configuration has them
		ran  bool
	}{
		{name: "premise: a fetch without them", env: bare, ran: true},
		{name: "premise: a push without them", env: bare, push: true, ran: true},
		{name: "the isolated environment", env: isolated},
		{name: "options on the command", env: bare, args: NoMaintenanceArgs()},
		{name: "the configuration of the repository pushed into", env: bare, push: true, cfg: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			src, dst := filepath.Join(dir, "src"), filepath.Join(dir, "dst.git")
			git(t, isolated, dir, "init", "-q", "-b", "main", src)
			if err := os.WriteFile(filepath.Join(src, "a"), []byte("a\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			git(t, isolated, src, "add", "-A")
			git(t, isolated, src, "-c", "user.email=a@example.com", "-c", "user.name=Ana", "commit", "-q", "-m", "a")
			git(t, isolated, dir, "init", "-q", "--bare", dst)
			ran := maintenanceAsks(t, dst, dir)
			if c.cfg {
				for _, kv := range NoMaintenance() {
					git(t, isolated, dst, "config", kv[0], kv[1])
				}
			}
			in, args := dst, append(append([]string(nil), c.args...), "fetch", "-q", src, "HEAD")
			if c.push {
				in, args = src, append(append([]string(nil), c.args...), "push", "-q", dst, "main")
			}
			git(t, c.env, in, args...)
			if _, err := os.Lstat(ran); (err == nil) != c.ran {
				t.Errorf("automatic maintenance ran: %v, want %v", err == nil, c.ran)
			}
			if !c.ran {
				if _, err := os.Lstat(filepath.Join(dst, "objects", "maintenance.lock")); err == nil {
					t.Error("a maintenance outlived the command: objects/maintenance.lock is held")
				}
			}
		})
	}
}

// maintenanceAsks makes the automatic maintenance of the repository at
// gitDir ask its pre-auto-gc hook, which answers no and leaves a mark in
// dir: the mark's path.
func maintenanceAsks(t *testing.T, gitDir, dir string) string {
	t.Helper()
	git(t, os.Environ(), gitDir, "config", "maintenance.gc.enabled", "true")
	git(t, os.Environ(), gitDir, "config", "gc.auto", "1")
	for _, d := range []string{"objects/17", "hooks"} {
		if err := os.MkdirAll(filepath.Join(gitDir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []string{"1", "2"} {
		if err := os.WriteFile(filepath.Join(gitDir, "objects", "17", strings.Repeat("0", 37)+n), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ran := filepath.Join(dir, "maintenance-ran")
	hook := "#!/bin/sh\n: > '" + ran + "'\nexit 1\n" // exit 1: no gc after all
	if err := os.WriteFile(filepath.Join(gitDir, "hooks", "pre-auto-gc"), []byte(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	return ran
}

// settingsFree is the process's environment without its GIT_CONFIG_COUNT,
// _KEY_n and _VALUE_n pairs.
func settingsFree() []string {
	var out []string
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "GIT_CONFIG_COUNT=") && !strings.HasPrefix(e, "GIT_CONFIG_KEY_") && !strings.HasPrefix(e, "GIT_CONFIG_VALUE_") {
			out = append(out, e)
		}
	}
	return out
}

func git(t *testing.T, env []string, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Env = dir, env
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}
