package tilesbx

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func procStateOf(pid int) byte {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return 0
	}
	if i := bytes.LastIndexByte(b, ')'); i >= 0 && i+2 < len(b) {
		return b[i+2]
	}
	return 0
}

// covers the confirm review's S1 — a tile sandbox's init is not reaped
// while its user namespace is being mapped, and its maps are not written
// once it has been. The watcher waits for the init from the moment it
// starts; a stop while the sandbox starts kills it, and the start goes on
// to SetupUserns. With the init ended and the watcher waiting, the maps are
// written on an init that is still this process's unreaped child ('Z'): the
// pid newuidmap is given names it and nothing else. (The watcher reaped it
// at once: the maps — this user's whole sub-uid range, in range mode — went
// to whatever had the pid next.) After the reap, SetupUserns is refused.
func TestSandboxInitIsNotReapedWhileItsMapsAreWritten(t *testing.T) {
	// the init ends (exit 0) when its stdin closes: inside the setup, as a
	// stop during the start ends it — an init that ended on its own before
	// SetupUserns was called (`true` did, on a loaded machine) is the
	// refused case below, not this one
	cmd := exec.Command("cat")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	p := &nsProc{cmd: cmd}
	waited := make(chan ExitStatus, 1)
	go func() { waited <- p.Wait() }() // the watcher (lifecycle.go watch), there from the start
	seen := byte('?')
	p.setup = func() error {
		stdin.Close()
		for end := time.Now().Add(10 * time.Second); procStateOf(pid) != 'Z' && procStateOf(pid) != 0 && time.Now().Before(end); {
			time.Sleep(time.Millisecond)
		}
		time.Sleep(200 * time.Millisecond) // the watcher has seen it end by now
		seen = procStateOf(pid)
		return nil
	}
	if err := p.SetupUserns(); err != nil {
		t.Fatalf("SetupUserns on an init that ended: %v", err)
	}
	if seen != 'Z' {
		t.Errorf("while its maps were written the init was in state %q, want 'Z' (ended, unreaped): its pid no longer named it", seen)
	}
	select {
	case st := <-waited:
		if st.Code != 0 || st.Err != nil {
			t.Errorf("the init's exit: %+v", st)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the watcher never got the init's exit")
	}
	called := false
	p.setup = func() error { called = true; return nil }
	if err := p.SetupUserns(); err == nil || called || !strings.Contains(err.Error(), "has ended") {
		t.Errorf("SetupUserns after the reap: %v (maps written: %v), want it refused", err, called)
	}
}
