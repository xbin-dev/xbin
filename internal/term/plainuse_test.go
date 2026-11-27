package term

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/homestore"
)

// releaseWatch is a HomeVolumes whose plain uses say, when released, what
// was true at that moment: whether the session's process was reaped and
// the session gone from the manager.
type releaseWatch struct {
	*fakeHomes
	m      *Manager
	pid    func() int
	id     func() string
	report chan string
}

func (r *releaseWatch) UsePlain(id string, pin homestore.Pin) (func(), error) {
	rel, err := r.fakeHomes.UsePlain(id, pin)
	if err != nil {
		return nil, err
	}
	return func() {
		why := "released after the session's process was reaped and the session removed"
		if pid := r.pid(); pid == 0 || !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			why = "released while the session's process was still there"
		}
		r.m.mu.Lock()
		if r.m.sessions[r.id()] != nil {
			why = "released while the manager still had the session"
		}
		r.m.mu.Unlock()
		rel()
		select {
		case r.report <- why:
		default:
		}
	}, nil
}

// A session's plain use of its home is released on the REAL release path —
// a terminal's pump and an agent's, after the process is reaped and its
// sandbox's cleanup ran — never before (the review's test gap: the plain
// use is what the flip waits for).
func TestPlainUseIsReleasedAfterTheSession(t *testing.T) {
	t.Run("terminal", func(t *testing.T) {
		t.Setenv("SHELL", "/bin/sh")
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, "apps", "x"), 0o755); err != nil {
			t.Fatal(err)
		}
		m := NewManager(root, nil)
		var s *Session
		rw := &releaseWatch{fakeHomes: &fakeHomes{look: map[string]homestore.Home{"erin": {Why: homestore.WhyExisting, Says: "made before"}}},
			m: m, report: make(chan string, 1)}
		ready := make(chan struct{})
		rw.pid = func() int { <-ready; return s.cmd.Process.Pid }
		rw.id = func() string { <-ready; return s.ID }
		m.Homes = rw
		o := m.openOptsFor(adminPerson("erin"), "apps/x", "apps/x", "", "", false)
		var err error
		if s, err = m.create(o); err != nil {
			t.Fatal(err)
		}
		close(ready)
		if n := rw.uses("erin"); n != 1 {
			t.Fatalf("the session holds %d uses", n)
		}
		if _, err := s.pty.Write([]byte("exit\n")); err != nil {
			t.Fatal(err)
		}
		select {
		case why := <-rw.report:
			if why != "released after the session's process was reaped and the session removed" {
				t.Fatal(why)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("the plain use was never released")
		}
		if n := rw.uses("erin"); n != 0 {
			t.Fatalf("after the session: %d uses", n)
		}
	})
	t.Run("agent", func(t *testing.T) {
		r := newAgentRig(t)
		m := r.m
		var id string
		ready := make(chan struct{})
		rw := &releaseWatch{fakeHomes: &fakeHomes{look: map[string]homestore.Home{"erin": {Why: homestore.WhyExisting, Says: "made before"}}},
			m: m, report: make(chan string, 1)}
		rw.id = func() string { <-ready; return id }
		rw.pid = func() int {
			<-ready
			m.mu.Lock()
			defer m.mu.Unlock()
			return agentPid[id]
		}
		m.Homes = rw
		info, code, err := m.OpenAgent(adminPerson("erin"), "apps/x", "", "fake", "", "", "", nil)
		if err != nil || code != 200 {
			t.Fatalf("open: %d %v", code, err)
		}
		m.mu.Lock()
		id = info.ID
		if s := m.sessions[id]; s != nil {
			agentPid[id] = s.cmd.Process.Pid
		}
		m.mu.Unlock()
		close(ready)
		if n := rw.uses("erin"); n != 1 {
			t.Fatalf("the agent session holds %d uses", n)
		}
		m.Kill(id)
		select {
		case why := <-rw.report:
			if why != "released after the session's process was reaped and the session removed" {
				t.Fatal(why)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("the agent session's plain use was never released")
		}
	})
}

// agentPid is the agent sessions' host processes, by session (the test's).
var agentPid = map[string]int{}
