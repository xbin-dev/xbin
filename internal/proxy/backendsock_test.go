package proxy

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/runner"
)

// sockBackend is a backend that answers every GET with its tile and the
// identity xbind gave the call — or, with a file "plant" beside it, never
// listens and makes its socket's name a link to the path the file holds.
const sockBackend = `import http.server, os, socketserver, time
sock = os.environ["XBIN_SOCKET"]
name = os.environ["XBIN_COMPONENT"]
plant = os.path.join(os.path.dirname(os.path.abspath(__file__)), "plant")
if os.path.exists(plant):
    os.symlink(open(plant).read().strip(), sock)
    while True:
        time.sleep(60)
class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        b = ("%s role=%s" % (name, self.headers.get("X-XBin-Role"))).encode()
        self.send_response(200)
        self.send_header("Content-Length", str(len(b)))
        self.end_headers()
        self.wfile.write(b)
    def log_message(self, *a):
        pass
class S(socketserver.ThreadingMixIn, socketserver.UnixStreamServer):
    daemon_threads = True
S(sock, H).serve_forever()
`

// covers H1 (sweep 2026-11-27) — a backend's listen socket lives in the
// directory its own sandbox writes; whatever that backend puts under the
// socket's name, a request xbind routes to its tile — carrying the identity
// xbind set for the caller — never reaches another tile's backend, and a
// non-socket there fails the request at once. Through the real registry,
// runner (start, health check) and proxy, with two real backends; the
// planting is done here, with the rights the backend has on its own run
// dir. A backend that never listens but names another's socket is never
// taken for healthy (the health check's dial is the same).
//
// The runner here runs without --isolate (no sandbox, no pid namespace to
// pin), so this covers check 1 — the name — only; check 2, the listener's
// pid namespace, is the runner's tests' (backendsock_linux_test.go, and
// TestSandboxedListenerIsTheGenerations / TestVMListenerIsTheGenerations
// in real sandboxes).
func TestProxyNeverDialsThroughALinkAtABackendSocket(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3 on PATH")
	}
	root := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("xbin.json", `{}`)
	for _, tile := range []string{"apps/a", "apps/b", "apps/c"} {
		write(tile+"/xbin.json", `{"runtime":"python"}`)
		write(tile+"/backend/server.py", sockBackend)
	}
	reg, err := registry.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	a, err := auth.Load(root, false)
	if err != nil {
		t.Fatal(err)
	}
	run := runner.New(root, a, events.NewHub(), reg)
	t.Cleanup(run.StopAll)
	px := &Proxy{Reg: reg, Runner: run}
	get := func(tile string) (int, string, time.Duration) {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/"+tile+"/who", nil)
		r = r.WithContext(auth.WithPrincipal(r.Context(), auth.Principal{Owner: true, Via: "cookie"}))
		w := httptest.NewRecorder()
		start := time.Now()
		px.ServeHTTP(w, r)
		b, _ := io.ReadAll(w.Result().Body)
		return w.Code, string(b), time.Since(start)
	}
	sockOf := func(tile string) string {
		t.Helper()
		c, ok := reg.Component(tile)
		if !ok {
			t.Fatalf("%s not registered", tile)
		}
		s, err := run.Ensure(context.Background(), c)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	for _, tile := range []string{"apps/a", "apps/b"} {
		if code, body, _ := get(tile); code != http.StatusOK || body != tile+" role=admin" {
			t.Fatalf("%s: %d %q", tile, code, body)
		}
	}
	sockA, sockB := sockOf("apps/a"), sockOf("apps/b")

	for _, tc := range []struct {
		name  string
		plant func(p string) error
	}{
		{"a link to the other backend's socket", func(p string) error { return os.Symlink(sockB, p) }},
		{"a relative link to it", func(p string) error {
			return os.Symlink(filepath.Join("..", filepath.Base(filepath.Dir(sockB)), filepath.Base(sockB)), p)
		}},
		{"a FIFO", func(p string) error { return syscall.Mkfifo(p, 0o644) }},
		{"a regular file", func(p string) error { return os.WriteFile(p, []byte("x"), 0o644) }},
		{"a dangling link", func(p string) error { return os.Symlink(p+".gone", p) }},
		{"a directory", func(p string) error { return os.Mkdir(p, 0o755) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.Remove(sockA); err != nil {
				t.Fatal(err)
			}
			if err := tc.plant(sockA); err != nil {
				t.Fatal(err)
			}
			code, body, took := get("apps/a")
			if strings.Contains(body, "apps/b") {
				t.Fatalf("a request for apps/a was delivered to apps/b's backend, with the caller's identity: %d %q", code, body)
			}
			if code != http.StatusBadGateway {
				t.Errorf("answer %d %q, want a 502", code, body)
			}
			if took > 3*time.Second {
				t.Errorf("the request took %s: a non-socket at the socket's name must fail at once", took)
			}
		})
	}

	// A backend that never listens: its socket's name is a link to B's.
	write("apps/c/backend/plant", sockB)
	code, body, _ := get("apps/c")
	if strings.Contains(body, "apps/b") {
		t.Fatalf("apps/c's health check took apps/b's backend for apps/c's, and its request went there: %d %q", code, body)
	}
	if code != http.StatusBadGateway {
		t.Errorf("apps/c: %d %q, want a 502 (never healthy)", code, body)
	}
}
