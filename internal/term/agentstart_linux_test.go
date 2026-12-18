package term

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/xbinagent"
)

// covers the end of an agent session whose process was gone before the
// driver's first frame reached it — the spawn frame's write fails (EPIPE),
// so the driver never starts and never reads the process's stderr: the
// rig's end of a session a test opened last, a person's end of xbin Agent's
// session while its program is made. It goes as soon as its process was
// waited for: its stderr is xbind's from the process's start, so the start's
// judgement waits for no reader that doesn't exist (it once waited out
// exitWait, 5 s, for one). exitWait is an hour here: a wait on it fails by
// this test's own bound.
func TestAgentEndedBeforeItsFirstFrameGoesAtOnce(t *testing.T) {
	defer func(w time.Duration) { exitWait = w }(exitWait)
	exitWait = time.Hour
	r := newAgentRig(t)
	got := make(chan *Session, 1)
	onAgentStart = func(id string) {
		r.m.mu.Lock()
		s := r.m.sessions[id]
		r.m.mu.Unlock()
		r.m.Kill(id)
		waitExited(t, s.cmd.Process.Pid) // gone, not yet waited for: the frame finds no reader
		got <- s
	}
	t.Cleanup(func() { onAgentStart = nil })
	if _, code, err := r.m.OpenAgent(auth.Principal{Owner: true, Via: "token"}, "apps/x", "", "fake", "", "", "", nil); err != nil || code != 200 {
		t.Fatalf("open: %d %v", code, err)
	}
	s := <-got
	t0 := time.Now()
	select {
	case <-s.agent.gone:
	case <-time.After(30 * time.Second):
		t.Fatal("the session did not go: its end waits on a timer")
	}
	t.Logf("gone %v after its process was gone", time.Since(t0).Round(time.Millisecond))
	s.agent.mu.Lock()
	startErr := s.agent.startErr
	s.agent.mu.Unlock()
	if !errors.Is(startErr, syscall.EPIPE) || !strings.Contains(startErr.Error(), "was killed by SIGKILL before it answered xbin") {
		t.Fatalf("the start's error: %v — not the spawn frame's broken pipe this covers, said as a process that went away", startErr)
	}
	select { // its stderr's reader ended with it
	case <-s.agent.exit.drained:
	default:
		t.Error("the stderr reader outlived the session")
	}
}

// covers a start whose process ended on its own before the driver's first
// frame (a sandbox that would not come up, while xbin Agent's program was
// made): the session's last status says how it ended and every line it
// wrote, its last one unended included — with its stderr read only once
// the process was waited for (atStderrRead holds the reader until then),
// so what the pipe holds then is read, not cut off by the wait as the
// driver's reader once was; and with no timer under it (exitWait an hour).
func TestAgentGoneBeforeItsFirstFrameSaysWhatItWrote(t *testing.T) {
	defer func(w time.Duration) { exitWait = w }(exitWait)
	exitWait = time.Hour
	atStderrRead = func(x *agentExit) { <-x.done }
	t.Cleanup(func() { atStderrRead = nil })
	r := newAgentRig(t)
	host := filepath.Join(t.TempDir(), "host")
	script := "#!/bin/sh\nfor i in 01 02 03 04 05 06 07 08 09 10; do echo \"line $i\" >&2; done\nprintf 'the last line, unended' >&2\nexit 3\n"
	if err := os.WriteFile(host, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	r.m.BxPath = host // the session's process: what a sandbox that fails is to xbind
	onAgentStart = func(id string) {
		r.m.mu.Lock()
		s := r.m.sessions[id]
		r.m.mu.Unlock()
		waitExited(t, s.cmd.Process.Pid)
	}
	t.Cleanup(func() { onAgentStart = nil })
	info, code, err := r.m.OpenAgent(auth.Principal{Owner: true, Via: "token"}, "apps/x", "", "fake", "", "", "", nil)
	if err != nil || code != 200 {
		t.Fatalf("open: %d %v", code, err)
	}
	var why string
	r.until(t, func(e SessionEvent) bool {
		if e.ID != info.ID || e.Type != agent.EvStatus {
			return false
		}
		d := edata(e.Event)
		why, _ = d["why"].(string)
		return d["status"] == agent.StatusExited
	})
	const want = "the coding agent's process exited with status 3 before it answered xbin; what it wrote: " +
		"line 01 | line 02 | line 03 | line 04 | line 05 | line 06 | line 07 | line 08 | line 09 | line 10 | the last line, unended"
	if why != want {
		t.Errorf("why:\n%q\nwant\n%q", why, want)
	}
}

// covers an xbin Agent session ended while its start waits for a
// development build of the program (D342): it goes at once — the start's
// wait ends with it (kill: stopStart), says why, and no timer stands under
// it (exitWait an hour) — while the build goes on, one for every session:
// the next session starts on it. It once stayed "starting" until the build
// was done (a real development xbind, 2026-12-18: 14.5 s), then 5 s more.
func TestXbinAgentEndedWhileItsBuildRuns(t *testing.T) {
	defer func(w time.Duration) { exitWait = w }(exitWait)
	exitWait = time.Hour
	r := newAgentRig(t)
	m := r.m
	m.LLM = newFakeLLM()
	m.Env = func() []string { return []string{"XBIN_URL=http://127.0.0.1:1"} }
	release := make(chan struct{})
	var builds atomic.Int32
	m.XbinProgram = xbinagent.New(xbinagent.Options{Dev: true, DevDir: filepath.Join(xbinagent.DevRoot(r.root), "d1"), Compile: func(ctx context.Context, out string) error {
		builds.Add(1)
		<-release
		b, err := os.ReadFile(fakeBin)
		if err != nil {
			return err
		}
		return os.WriteFile(out, b, 0o755)
	}})
	defer func() {
		select {
		case <-release:
		default:
			close(release) // (a failed test's build ends with it)
		}
	}()
	owner := auth.Principal{Owner: true}
	info, code, err := m.OpenAgent(owner, "apps/x", "", "xbin", "", "", "", nil)
	if err != nil || code != 200 {
		t.Fatalf("open: %d %v", code, err)
	}
	r.until(t, func(e SessionEvent) bool { // it waits for the build
		return e.ID == info.ID && e.Type == EvNotice && strings.Contains(edata(e.Event)["text"].(string), "Building xbin Agent")
	})
	m.mu.Lock()
	s := m.sessions[info.ID]
	m.mu.Unlock()
	m.Kill(info.ID)
	select {
	case <-s.agent.gone:
	case <-time.After(30 * time.Second):
		t.Fatal("a session ended during the build did not go: it waits for the build")
	}
	s.agent.mu.Lock()
	startErr := s.agent.startErr
	s.agent.mu.Unlock()
	if !errors.Is(startErr, errEndedAtStart) {
		t.Errorf("the start's error: %v", startErr)
	}
	close(release)
	info2, code, err := m.OpenAgent(owner, "apps/x", "", "xbin", "", "", "", nil)
	if err != nil || code != 200 {
		t.Fatalf("open after the build: %d %v", code, err)
	}
	r.until(t, func(e SessionEvent) bool {
		return e.ID == info2.ID && e.Type == agent.EvStatus && edata(e.Event)["status"] == agent.StatusIdle
	})
	if n := builds.Load(); n != 1 {
		t.Errorf("%d builds", n)
	}
}

// waitExited returns once process pid, a child of this test's, has exited,
// leaving it to be waited for (WNOWAIT): its wait is the session's.
func waitExited(t *testing.T, pid int) {
	var info unix.Siginfo
	for {
		err := unix.Waitid(unix.P_PID, pid, &info, unix.WEXITED|unix.WNOWAIT, nil)
		if err == unix.EINTR {
			continue
		}
		if err != nil {
			t.Errorf("waitid %d: %v", pid, err)
		}
		return
	}
}
