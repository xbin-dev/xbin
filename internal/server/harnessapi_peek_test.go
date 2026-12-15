package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/xbin-dev/xbin/internal/harness"
)

// covers D340 — GET /agent/harnesses?peek=1 (the settings window's
// navigation badge) is no visit to the section: it starts no check, while
// a plain GET over a store never checked starts one in the background.
// Close waits for a check that was started, which records when it ran
// even when it was cut short.
func TestHarnessesPeekStartsNoCheck(t *testing.T) {
	h, s := harnessServer(t)
	alice := s.Auth.NewSession("alice", "")
	rootfs := t.TempDir()
	if err := os.MkdirAll(filepath.Join(rootfs, "etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		query string
		check bool
	}{{"?peek=1", false}, {"", true}} {
		s.Harnesses = harness.New(harness.Config{Dir: filepath.Join(t.TempDir(), "h"), Rootfs: rootfs, Bx: "/x/bx", Isolated: true,
			Index: harness.Index{NPM: "http://127.0.0.1:1", GitHub: "http://127.0.0.1:1"}})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, withCookie("GET", "/api/xbin/agent/harnesses"+c.query, "", alice))
		if w.Code != http.StatusOK {
			t.Fatalf("GET%s: %d %s", c.query, w.Code, w.Body.String())
		}
		s.Harnesses.Close()
		if checked := s.Harnesses.View().CheckedAt != ""; checked != c.check {
			t.Errorf("GET%s: a check ran: %v, want %v", c.query, checked, c.check)
		}
	}
}
