package proxy

import (
	"bufio"
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/tilehist"
)

// meterRig is a proxy over one partitioned tile, apps/pg, whose backend is
// a plain unix-socket server (fakeParts answers its partition), counting
// into a tile history.
func meterRig(t *testing.T, backend http.Handler) (*Proxy, *tilehist.Store) {
	t.Helper()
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
	sock := filepath.Join(t.TempDir(), "p.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: backend}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	h := tilehist.New("", nil)
	px := &Proxy{Reg: reg, Partitions: &fakeParts{sock: sock, holds: map[string]int{}}, Hub: events.NewHub(), Hist: h}
	px.Route = func(p auth.Principal, c *registry.Component, q string) Decision {
		return Decision{Deployment: "main", Role: "writer", Partition: "user:alice", CallerPartition: "user:alice", CallerPartitionID: alicePKey,
			Attribute: &auth.Attribution{UserID: "alice", Level: "write", Role: "writer"}}
	}
	return px, h
}

func peerReqs(h *tilehist.Store, tile string) map[string]int64 {
	in, _ := h.Peers(tile, 0)
	out := map[string]int64{}
	for _, p := range in {
		out[p.Peer] = p.Req
		if p.Err > 0 {
			out[p.Peer+" err"] = p.Err
		}
	}
	return out
}

// covers D385 — each forwarded call counts once in the callee's history,
// on the edge from its caller's peer key, by the verified principal: a
// client's own X-XBin-From changes nothing.
func TestMeterCountsByCallerKind(t *testing.T) {
	px, h := meterRig(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/fail") {
			w.WriteHeader(http.StatusInternalServerError)
		}
		_, _ = w.Write([]byte("ok"))
	}))
	for _, c := range []struct {
		p    auth.Principal
		path string
		want string
	}{
		{auth.Principal{UserID: "bob", Via: "session"}, "/api/apps/pg/x", tilehist.PeerPeople},
		{auth.Principal{Owner: true, Via: "bearer"}, "/api/apps/pg/x", tilehist.PeerPeople},
		{auth.Principal{Component: "apps/pg", UserID: "alice", Via: "frame"}, "/api/apps/pg/x", tilehist.PeerPeople}, // its own page: a person in it
		{auth.Principal{Component: "apps/pg", UserID: "alice", Via: "terminal"}, "/api/apps/pg/x", tilehist.PeerPeople},
		{auth.Principal{Component: "apps/caller", UserID: "alice", Via: "frame"}, "/api/apps/pg/x", "apps/caller"},
		{auth.Principal{Component: "apps/svc", Via: "instance"}, "/api/apps/pg/x", "apps/svc"},
		{auth.Principal{Component: "apps/svc", Via: "instance"}, "/api/apps/pg/fail", "apps/svc"},
		{auth.Principal{UserID: "alice", Via: "delegate", Agent: "xbin/agent"}, "/api/apps/pg/x", tilehist.PeerAgents},
		{auth.Principal{Component: "xbin/cron", Via: "cron", Role: "writer"}, "/api/apps/pg/x", tilehist.PeerCron},
		{auth.Principal{Component: "xbin/bus", Via: "bus", Role: "writer"}, "/api/apps/pg/x", tilehist.PeerBus},
	} {
		req := httptest.NewRequest("GET", c.path, nil)
		req.Header.Set(HeaderFrom, "apps/forged") // a client's own: stripped, never counted
		rec := httptest.NewRecorder()
		px.ServeHTTP(rec, req.WithContext(auth.WithPrincipal(req.Context(), c.p)))
		if rec.Code != 200 && !strings.HasSuffix(c.path, "/fail") {
			t.Fatalf("%+v: %d %s", c.p, rec.Code, rec.Body)
		}
		if got := PeerKey(c.p, "apps/pg"); got != c.want {
			t.Fatalf("PeerKey(%+v) = %q, want %q", c.p, got, c.want)
		}
	}
	got := peerReqs(h, "apps/pg")
	want := map[string]int64{tilehist.PeerPeople: 4, "apps/caller": 1, "apps/svc": 2, "apps/svc err": 1,
		tilehist.PeerAgents: 1, tilehist.PeerCron: 1, tilehist.PeerBus: 1}
	if len(got) != len(want) {
		t.Fatalf("peers: %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("peers: %v, want %v", got, want)
		}
	}
	v := h.View("apps/pg", 0)
	if r, e := v.Series.Req[v.N-1], v.Series.Err[v.N-1]; r != 10 || e != 1 {
		t.Fatalf("the tile's bucket: %v requests, %v errors", r, e)
	}
	if _, out := h.Peers("apps/caller", 0); len(out) != 1 || out[0].Peer != "apps/pg" || out[0].Req != 1 {
		t.Fatalf("the caller's out list: %+v", out)
	}
}

// A WebSocket is counted once, when it ends, with its whole duration.
func TestMeterCountsAWebSocketOnceAtItsEnd(t *testing.T) {
	release := make(chan struct{})
	px, h := meterRig(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, brw, err := http.NewResponseController(w).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = brw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
		_ = brw.Flush()
		<-release // the socket stays open until the test lets it end
	}))
	served := make(chan struct{}) // closed once ServeHTTP returned: its count is taken
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(served)
		px.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), auth.Principal{UserID: "bob", Via: "session"})))
	}))
	defer front.Close()
	conn, err := net.Dial("tcp", strings.TrimPrefix(front.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_, _ = conn.Write([]byte("GET /api/apps/pg/ws HTTP/1.1\r\nHost: x\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n"))
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil || resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("upgrade: %v %v", resp, err)
	}
	if got := peerReqs(h, "apps/pg"); len(got) != 0 {
		t.Fatalf("counted while open: %v", got)
	}
	close(release) // the backend ends the socket, then the client: the proxy's copies return
	conn.Close()
	<-served
	if got := peerReqs(h, "apps/pg"); len(got) != 1 || got[tilehist.PeerPeople] != 1 {
		t.Fatalf("counted: %v", got)
	}
	v := h.View("apps/pg", 0)
	if v.Series.Req[v.N-1] != 1 && v.Series.Req[v.N-2] != 1 { // the bucket it ended in
		t.Fatalf("the tile's buckets: %v", v.Series.Req[v.N-2:])
	}
}

// A socket through the proxy ends with its request's context, both its ends:
// what the server ends it by when the access it was opened with is over
// (server stands.go).
func TestASocketEndsWithItsRequestsContext(t *testing.T) {
	backendGone := make(chan struct{})
	px, _ := meterRig(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(backendGone)
		conn, brw, err := http.NewResponseController(w).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = brw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
		_ = brw.Flush()
		_, _ = brw.ReadByte() // until the proxy closes its side
	}))
	over := make(chan struct{})
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithCancel(auth.WithPrincipal(r.Context(), auth.Principal{UserID: "bob", Via: "session"}))
		defer cancel()
		go func() { <-over; cancel() }()
		px.ServeHTTP(w, r.WithContext(ctx))
	}))
	defer front.Close()
	conn, err := net.Dial("tcp", strings.TrimPrefix(front.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_, _ = conn.Write([]byte("GET /api/apps/pg/ws HTTP/1.1\r\nHost: x\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n"))
	br := bufio.NewReader(conn)
	if resp, err := http.ReadResponse(br, nil); err != nil || resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("upgrade: %v %v", resp, err)
	}
	close(over)
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	if _, err := br.ReadByte(); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("the client's end: %v", err)
	}
	select {
	case <-backendGone:
	case <-time.After(10 * time.Second):
		t.Fatal("the backend's end is still open")
	}
}

// BenchmarkMeter is what metering adds to a forwarded call: the peer key
// and the count (Store.Request), once the tile and the edge exist.
func BenchmarkMeter(b *testing.B) {
	px := &Proxy{Hist: tilehist.New("", nil)}
	p := auth.Principal{Component: "apps/caller", Via: "instance"}
	start := time.Now()
	px.meter("apps/pg", p, start, 120, forwarded{status: 200, respLen: 2048})
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		px.meter("apps/pg", p, start, 120, forwarded{status: 200, respLen: 2048})
	}
}
