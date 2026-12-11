package proxy

import (
	"bytes"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/httpgz"
	"github.com/xbin-dev/xbin/internal/registry"
)

// D303: what a tile's backend answers is passed on as it comes — the proxy
// says so to the compressing handler around the console (httpgz.Pass), since
// it flushes every piece it copies and an answer could not be told from a
// stream. Whatever the backend declares, a client that asks for gzip gets
// the backend's own bytes and headers, every time; an answer of xbind's own
// under the same handler is compressed.
func TestBackendAnswersArePassedOnUncompressed(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "apps", "pg", "xbin.json")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(`{"runtime":"go","partition":["user","global"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	reg := &registry.Registry{Root: root, PartitionModes: func(a registry.PartitionAsk) registry.PartitionMode {
		if a.Requested == nil {
			return registry.PartitionMode{}
		}
		return registry.PartitionMode{State: registry.PartitionPartitioned, Recorded: *a.Requested}
	}}
	if err := reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	body := []byte(strings.Repeat(`{"id": 7, "name": "a row", "tags": ["x", "y"]}, `, 200))
	sock := filepath.Join(t.TempDir(), "p.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	backend := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/sized") {
			w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		}
		_, _ = w.Write(body)
	})}
	go backend.Serve(ln)
	t.Cleanup(func() { backend.Close() })
	px := &Proxy{Reg: reg, Partitions: &fakeParts{sock: sock, holds: map[string]int{}}, Hub: events.NewHub(), UserLevel: func(uid, tile string) string { return "write" }}
	px.Route = func(p auth.Principal, c *registry.Component, q string) Decision {
		return Decision{Deployment: "main", Role: "writer", Partition: "user:alice", CallerPartition: "user:alice", CallerPartitionID: alicePKey,
			Attribute: &auth.Attribution{UserID: "alice", Level: "write", Role: "writer"}}
	}
	alice := auth.Principal{Component: "apps/pg", UserID: "alice", Via: "frame"}
	front := httptest.NewServer(httpgz.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/own" { // an answer of xbind's own, for the contrast
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(body)
			return
		}
		px.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), alice)))
	}), nil))
	defer front.Close()
	client := &http.Client{Transport: &http.Transport{DisableCompression: true}}
	ask := func(path string) (*http.Response, []byte) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, front.URL+path, nil)
		req.Header.Set("Accept-Encoding", "gzip")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp, b
	}
	for i := range 40 { // every time: not by which of the proxy's goroutines ran first
		for _, path := range []string{"/api/apps/pg/sized", "/api/apps/pg/unsized"} {
			resp, b := ask(path)
			if resp.StatusCode != 200 || resp.Header.Get("Content-Encoding") != "" || !bytes.Equal(b, body) {
				t.Fatalf("%s, try %d: %d, Content-Encoding %q, %d bytes for the backend's %d", path, i, resp.StatusCode, resp.Header.Get("Content-Encoding"), len(b), len(body))
			}
			if path == "/api/apps/pg/sized" && resp.Header.Get("Content-Length") != strconv.Itoa(len(body)) {
				t.Fatalf("%s: Content-Length %q, the backend's %d", path, resp.Header.Get("Content-Length"), len(body))
			}
		}
	}
	if resp, b := ask("/own"); resp.Header.Get("Content-Encoding") != "gzip" || len(b) >= len(body) {
		t.Errorf("xbind's own answer under the same handler: Content-Encoding %q, %d bytes", resp.Header.Get("Content-Encoding"), len(b))
	}
}
