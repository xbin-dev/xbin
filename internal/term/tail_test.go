package term

import (
	"bytes"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/sbx"
	"github.com/xbin-dev/xbin/internal/termwire"
)

// syncBuf is a log sink a test reads while the logger writes.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

// captureLog sends the default logger to a buffer for the test's span.
func captureLog(t *testing.T) *syncBuf {
	t.Helper()
	buf := &syncBuf{}
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return buf
}

// A session that ends within ten seconds of its start is said in xbind's
// log — when, how, how fast — and NOTHING it printed is (the review's F1: a
// `cat ~/secret; exit` put a home's plaintext in the host's journal, as
// "terminal died at start; last output").
func TestASessionsOutputIsNeverLogged(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "apps", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	log := captureLog(t)
	m := NewManager(root, nil)
	o := m.openOptsFor(owner, "apps/x", "apps/x", "", "", false)
	s, err := m.create(o)
	if err != nil {
		t.Fatal(err)
	}
	const secret = "HOME-SECRET-7f3c1a"
	if _, err := s.pty.Write([]byte("echo " + secret + "; echo sandbox-init: " + secret + "; exit 3\n")); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); !strings.Contains(log.String(), "within 10 s of its start"); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the early end was not said:\n%s", log.String())
		}
	}
	if strings.Contains(log.String(), secret) {
		t.Fatalf("xbind's log holds what the session printed:\n%s", log.String())
	}
	if !strings.Contains(log.String(), "exit status 3") {
		t.Fatalf("the early end's line does not say how it ended:\n%s", log.String())
	}
}

// The sandbox failure record an admin reads (exit 127 before ten seconds:
// the init could not start the session) says what happened and never what
// the session printed — which a program in it can make look like the
// init's error.
func TestTheSandboxFailureRecordHoldsNoOutput(t *testing.T) {
	m := NewManager(t.TempDir(), nil)
	m.Isolate = true
	reg := sbx.New()
	m.Sandboxes = reg
	cmd := exec.Command("/bin/sh", "-c", "exit 127") // exec-ok: a test's own process, for its exit status
	_ = cmd.Run()
	const secret = "HOME-SECRET-2b9e44"
	s := &Session{ID: "s1", kind: KindShell, cmd: cmd, born: time.Now(), hub: termwire.NewHub(1 << 16), homeKey: "alice", tile: "apps/x"}
	s.hub.Output([]byte("cat ~/notes\r\n" + secret + "\r\nsandbox-init: " + secret + "\r\n"))
	m.sbxExited(s, false)
	f := reg.Failures(sbx.Filter{})
	if len(f) != 1 || !strings.Contains(f[0].Error, "couldn't start the session (127)") {
		t.Fatalf("the record: %+v", f)
	}
	if strings.Contains(f[0].Error, secret) {
		t.Fatalf("the failure record holds the session's output: %q", f[0].Error)
	}
}
