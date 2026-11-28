package confine

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"
)

// procState is the state letter of pid in /proc ('Z': ended and not yet
// waited for), 0 when there is no such process any more.
func procState(pid int) byte {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return 0
	}
	if i := bytes.LastIndexByte(b, ')'); i >= 0 && i+2 < len(b) {
		return b[i+2]
	}
	return 0
}

// covers D257 (fix round F3) — a sandbox's init is not waited for until
// its user namespace is mapped: newuidmap is given its pid as a number, and
// an init that ended first (the run's deadline, or by itself) must still
// be this process's unreaped child then, so the number names it and
// nothing else. (Run began waiting before SetupUserns for a while: an init
// that ended was reaped at once, and the maps were written for whatever
// had the number next.) A setup that fails ends the init and reaps it.
func TestInitIsNotReapedBeforeItsMapsAreWritten(t *testing.T) {
	cmd := exec.Command("true") // the init, ending before its maps are written
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	seen := byte('?')
	waited, err := reapAfter(cmd, func() error {
		for end := time.Now().Add(10 * time.Second); procState(pid) != 'Z' && procState(pid) != 0 && time.Now().Before(end); {
			time.Sleep(time.Millisecond)
		}
		time.Sleep(200 * time.Millisecond) // a waiter that is already there has reaped it by now
		seen = procState(pid)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if seen != 'Z' {
		t.Errorf("when its maps were written the init was in state %q, want 'Z' (ended, unreaped): its pid no longer named it", seen)
	}
	select {
	case err := <-waited:
		if err != nil {
			t.Errorf("the init's exit: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the init's exit never arrived")
	}
	if s := procState(pid); s != 0 {
		t.Errorf("the init was not reaped after its exit arrived (state %q)", s)
	}

	t.Run("a setup that fails", func(t *testing.T) {
		cmd := exec.Command("sleep", "60")
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		pid := cmd.Process.Pid
		boom := errors.New("no maps")
		if waited, err := reapAfter(cmd, func() error { return boom }); !errors.Is(err, boom) || waited != nil {
			t.Fatalf("%v %v, want the setup's error", waited, err)
		}
		if s := procState(pid); s != 0 {
			t.Errorf("the init is still there (state %q)", s)
		}
	})
}
