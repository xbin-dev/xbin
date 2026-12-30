//go:build linux

package resenc

import (
	"bytes"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func forget(ds []*daemon) {
	for _, d := range ds {
		d.Forget()
	}
}

// covers L4 (sweep 2026-11-27) — a process whose command line reads as a
// gocryptfs serving a view's ciphertext (any process can write its own
// argv; in single-uid mode a sandbox's is xbind's uid) is taken for that
// view's daemon — waited on, signalled — only when it runs in xbind's own
// pid namespace, where xbind starts gocryptfs: one in a sandbox (a new pid
// namespace, as every sandbox has) is never, so it can't stall a mount.
func TestDaemonsOnIgnoresADecoyInASandbox(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3 for the decoy")
	}
	cipher := filepath.Join(t.TempDir(), "cipher")
	serves := func(pid int) bool { c, _, ok := serving(pid); return ok && c == cipher }
	start := func(sandboxed bool) *exec.Cmd {
		t.Helper()
		c := exec.Command("python3", "-c", "import time; time.sleep(120)", "-fg", cipher, cipher+".mnt")
		c.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
		if sandboxed {
			c.SysProcAttr.Cloneflags = syscall.CLONE_NEWUSER | syscall.CLONE_NEWPID
			c.SysProcAttr.UidMappings = []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getuid(), Size: 1}}
			c.SysProcAttr.GidMappings = []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getgid(), Size: 1}}
		}
		if err := c.Start(); err != nil {
			t.Skipf("can't start the decoy (sandboxed %v): %v", sandboxed, err)
		}
		t.Cleanup(func() { c.Process.Kill(); c.Wait() })
		for deadline := time.Now().Add(10 * time.Second); !serves(c.Process.Pid); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal("the decoy's command line never showed")
			}
		}
		return c
	}
	decoy := start(true)
	var logged bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	ds := daemonsOn(cipher)
	slog.SetDefault(prev)
	for _, d := range ds {
		if d.pid == decoy.Process.Pid {
			t.Fatalf("a sandboxed process with a gocryptfs command line was taken for the view's daemon (pid %d)", d.pid)
		}
	}
	forget(ds)
	// F8 (review): said once, for an operator running two xbinds on one
	// workspace — a daemon there can't be told from a decoy, nor ended
	if line := logged.String(); strings.Count(line, "another pid namespace") != 1 || !strings.Contains(line, "pid="+strconv.Itoa(decoy.Process.Pid)) {
		t.Errorf("the log: %q, want one line naming the ignored process", line)
	}
	// one in xbind's own pid namespace is found, as a real one is
	own := start(false)
	ds = daemonsOn(cipher)
	defer forget(ds)
	if len(ds) != 1 || ds[0].pid != own.Process.Pid {
		t.Fatalf("daemons %+v, want the one in xbind's pid namespace (pid %d)", ds, own.Process.Pid)
	}
}
