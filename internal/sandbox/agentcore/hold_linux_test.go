//go:build linux

package agentcore

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

// This test binary is the holding step of heldCore's sessions — before
// any test runs, in every build of the package's tests.
func init() {
	if len(os.Args) > 1 && os.Args[1] == HoldArg {
		os.Exit(RunHold(os.Args[2:]))
	}
}

// heldCore is a core whose sessions start held (SessionProcs: procs, a
// stand-in for sessions/cgroup.procs), their holding step this test binary
// (init above).
func heldCore(t *testing.T, procs *os.File) *Core {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return New(Options{Spawn: ProcSpawner(), SessionProcs: int(procs.Fd()), HoldExe: exe})
}

// runHeld starts argv as session 2 with env and its output on a pipe, and
// returns its output and pid.
func runHeld(t *testing.T, c *Core, env []string, argv ...string) (string, int, error) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	null, _ := os.Open(os.DevNull)
	defer null.Close()
	attr := &os.ProcAttr{Env: env, Files: []*os.File{null, w, w}, Sys: &syscall.SysProcAttr{Setsid: true}}
	proc, done, err := c.spawnSession(2, argv[0], argv, attr)
	w.Close()
	if err != nil {
		return "", 0, err
	}
	out, _ := io.ReadAll(r)
	<-done
	if attr.Files[len(attr.Files)-1] != w || len(attr.Files) != 3 {
		t.Errorf("the session's own attributes changed: %d files", len(attr.Files))
	}
	return string(out), proc.Pid, nil
}

// TestHeldStart: a held session is moved before its command runs — its pid
// written to the sessions' cgroup.procs — and its command runs as a plain
// start would have run it: the same pid, exactly its environment, and no
// descriptor past its stdio (the holding step's end of the pair is gone).
func TestHeldStart(t *testing.T) {
	procs, err := os.OpenFile(filepath.Join(t.TempDir(), "cgroup.procs"), os.O_WRONLY|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer procs.Close()
	c := heldCore(t, procs)
	out, pid, err := runHeld(t, c, []string{"A=1"}, "/bin/sh", "-c", `[ -e /proc/$$/fd/3 ] && echo "fd 3 open"; tr '\0' '\n' </proc/$$/environ; echo "pid $$"`)
	if err != nil {
		t.Fatal(err)
	}
	if want := "A=1\npid " + strconv.Itoa(pid) + "\n"; out != want {
		t.Errorf("the command said %q, want %q", out, want)
	}
	if b, _ := os.ReadFile(procs.Name()); string(b) != strconv.Itoa(pid) {
		t.Errorf("cgroup.procs got %q, want its pid %d", b, pid)
	}
}

// TestHeldStartRefused: a move refused is the start's error, and the
// command never runs; an exec that fails once released fails as a plain
// start's does, with its errno.
func TestHeldStartRefused(t *testing.T) {
	dir := t.TempDir()
	ro, err := os.OpenFile(filepath.Join(dir, "cgroup.procs"), os.O_RDONLY|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	marker := filepath.Join(dir, "ran")
	_, _, err = runHeld(t, heldCore(t, ro), nil, "/bin/sh", "-c", "touch "+marker)
	if err == nil || !strings.Contains(err.Error(), "its move into the sessions' cgroup") {
		t.Fatalf("a refused move: %v", err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Error("the command ran although its move was refused")
	}

	procs, err := os.OpenFile(filepath.Join(dir, "procs"), os.O_WRONLY|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer procs.Close()
	notExec := filepath.Join(dir, "not-exec")
	if err := os.WriteFile(notExec, []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _, held := runHeld(t, heldCore(t, procs), nil, notExec)
	_, _, plain := runHeld(t, New(Options{Spawn: ProcSpawner()}), nil, notExec)
	var he, pe *os.PathError
	if !errors.As(held, &he) || !errors.As(plain, &pe) || he.Err != pe.Err || he.Err != syscall.EACCES {
		t.Errorf("a failed exec, held: %v; plain: %v", held, plain)
	}
}

// envSpawner records the environment each start was given.
type envSpawner struct {
	Spawner
	envs [][]string
}

func (s *envSpawner) Start(argv0 string, argv []string, attr *os.ProcAttr) (*os.Process, <-chan unix.WaitStatus, error) {
	s.envs = append(s.envs, attr.Env)
	return s.Spawner.Start(argv0, argv, attr)
}

// TestHeldStepEnv: the holding step itself starts with no environment —
// nothing the session chose is read by our runtime — and the command gets
// the session's, sent over the pair.
func TestHeldStepEnv(t *testing.T) {
	procs, err := os.OpenFile(filepath.Join(t.TempDir(), "cgroup.procs"), os.O_WRONLY|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer procs.Close()
	sp := &envSpawner{Spawner: ProcSpawner()}
	c := heldCore(t, procs)
	c.o.Spawn = sp
	out, _, err := runHeld(t, c, []string{"GODEBUG=inittrace=1", "B=2"}, "/bin/sh", "-c", `tr '\0' '\n' </proc/$$/environ`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "GODEBUG=inittrace=1\nB=2\n" {
		t.Errorf("the command's environment: %q", out)
	}
	if len(sp.envs) != 1 || sp.envs[0] == nil || len(sp.envs[0]) != 0 {
		t.Errorf("the holding step started with %q, want an empty environment", sp.envs)
	}
}

// TestHoldRuns: the agent's check at its start — the step run once as the
// highest ids the sandbox maps — passes for a step that runs, and fails for
// one that can't be exec'd or ends badly (the agent then starts sessions
// beside it, unheld).
func TestHoldRuns(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	maps := t.TempDir() // the highest mapped ids are this test's own: no switch needed here
	uid, gid := strconv.Itoa(os.Getuid()), strconv.Itoa(os.Getgid())
	for f, v := range map[string]string{"uid_map": uid + " " + uid + " 1\n", "gid_map": gid + " " + gid + " 1\n", "setgroups": "deny\n"} {
		if err := os.WriteFile(filepath.Join(maps, f), []byte(v), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := holdRuns(ProcSpawner(), exe, maps); err != nil {
		t.Errorf("a step that runs: %v", err)
	}
	notExec := filepath.Join(t.TempDir(), "bx")
	if err := os.WriteFile(notExec, []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := holdRuns(ProcSpawner(), notExec, maps); err == nil {
		t.Error("a step that can't be exec'd passed")
	}
	if err := holdRuns(ProcSpawner(), "/bin/false", maps); err == nil || !strings.Contains(err.Error(), "code 1") {
		t.Errorf("a step that fails: %v", err)
	}
	if got := highestMapped(filepath.Join(maps, "uid_map")); strconv.Itoa(int(got)) != uid {
		t.Errorf("highestMapped: %d", got)
	}
	ranged := filepath.Join(t.TempDir(), "uid_map")
	_ = os.WriteFile(ranged, []byte("         0       1000          1\n         1     100000      65536\n"), 0o644)
	if got := highestMapped(ranged); got != 65536 {
		t.Errorf("highestMapped of a range map: %d, want 65536", got)
	}
}
