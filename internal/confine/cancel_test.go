package confine

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// covers D78 D289 — a direct run that is cancelled ends at once with what
// it started: a tool whose child holds its pipes (git's remote helper,
// waiting on a host that doesn't answer) doesn't keep Run waiting.
func TestDirectRunCancelEndsItsChildren(t *testing.T) {
	if Isolated() {
		t.Skip("isolation is on: runs are sandboxed")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		// the child sleeps on, holding stdout, after its parent is gone
		_, err := Run(ctx, Cmd{Argv: []string{"sh", "-c", "sleep 60 & wait"}, Dir: t.TempDir(), Timeout: time.Minute})
		done <- err
	}()
	time.Sleep(200 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(directWaitDelay + 5*time.Second):
		t.Fatal("Run waited on the cancelled tool's child")
	}
}

// covers D78 D293 — a direct run that says more than its bound is ended
// with what it started, as a cancelled one is: the child a tool left
// running (git's remote helper, still receiving) goes with it, and Run
// answers at once instead of waiting for the child to let go of the pipe.
func TestDirectRunOutputCapEndsItsChildren(t *testing.T) {
	if Isolated() {
		t.Skip("isolation is on: runs are sandboxed")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	// the child holds stdout and lives on; the tool then says more than the bound
	script := `sleep 60 & echo $! >"$1"; while :; do echo 0123456789012345678901234567890123456789; done`
	began := time.Now()
	_, err := Run(context.Background(), Cmd{Argv: []string{"sh", "-c", script, "sh", pidFile}, Dir: t.TempDir(), Timeout: time.Minute, MaxOutput: 4 << 10})
	if !errors.Is(err, ErrOutputCap) {
		t.Fatalf("err = %v, want the output cap", err)
	}
	if took := time.Since(began); took > directWaitDelay-time.Second {
		t.Errorf("Run took %v: it waited for the tool's child", took)
	}
	b, rerr := os.ReadFile(pidFile)
	pid, perr := strconv.Atoi(strings.TrimSpace(string(b)))
	if rerr != nil || perr != nil {
		t.Fatalf("the child's pid: %v %v", rerr, perr)
	}
	deadline := time.Now().Add(3 * time.Second)
	for alive(pid) {
		if time.Now().After(deadline) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Fatalf("the tool's child (pid %d) outlived the run that was ended at its output bound", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// alive reports whether pid runs. A killed process keeps its id until its
// parent collects it, and an orphan's is whoever took it in (an init, a
// test runner's subreaper), in its own time: a zombie has ended.
func alive(pid int) bool {
	if syscall.Kill(pid, 0) != nil {
		return false
	}
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return !errors.Is(err, os.ErrNotExist) // (collected between the two; xbind runs on Linux, where /proc is)
	}
	_, rest, _ := strings.Cut(string(b), ") ") // the name before may hold anything but this
	return !strings.HasPrefix(rest, "Z") && !strings.HasPrefix(rest, "X")
}
