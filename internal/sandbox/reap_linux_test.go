package sandbox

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

// covers the confirm review's S1 — a hold's init is not waited for until
// its user namespace is mapped: an init that ended first is still this
// process's unreaped child when its maps are written, so its pid — the
// number newuidmap is given — names it and nothing else. (StartHold began
// waiting before SetupUserns: an init that ended was reaped at once.) A
// setup that fails ends the init and reaps it; AwaitExit sees an init end
// and leaves it unreaped.
func TestHoldIsNotReapedBeforeItsMapsAreWritten(t *testing.T) {
	cmd := exec.Command("true")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	seen := byte('?')
	done, err := mapThenWait(cmd, func() error {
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
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the init was never reaped")
	}
	if s := procState(pid); s != 0 {
		t.Errorf("the init is still there after its wait (state %q)", s)
	}

	cmd = exec.Command("sleep", "60")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	boom := errors.New("no maps")
	done, err = mapThenWait(cmd, func() error { return boom })
	if !errors.Is(err, boom) {
		t.Fatalf("%v, want the setup's error", err)
	}
	select {
	case <-done:
	default:
		t.Error("a setup that failed left the init unreaped")
	}

	cmd = exec.Command("true")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if err := AwaitExit(cmd.Process); err != nil {
		t.Fatalf("AwaitExit: %v", err)
	}
	if s := procState(cmd.Process.Pid); s != 'Z' {
		t.Errorf("after AwaitExit the process is in state %q, want 'Z' (ended, unreaped)", s)
	}
	_ = cmd.Wait()
}
