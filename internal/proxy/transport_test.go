package proxy

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// countingListener counts distinct accepted connections.
type countingListener struct {
	net.Listener
	accepts atomic.Int64
}

func (l *countingListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err == nil {
		l.accepts.Add(1)
	}
	return c, err
}

// A proxied request must reuse pooled connections — one fresh Transport per
// request stranded a keep-alive conn (goroutine + buffers) on the backend per
// RPC, forever. This pins the fix: N sequential requests, 1 connection.
func TestBackendTransportReuse(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "g1.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	cl := &countingListener{Listener: ln}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "ok")
	})}
	go srv.Serve(cl)
	defer srv.Close()

	px := &Proxy{}
	gen := fakeGen{sock: sock}
	tr := px.transportFor(gen)
	if px.transportFor(gen) != tr {
		t.Fatal("transportFor must cache per generation")
	}
	client := &http.Client{Transport: tr}
	for i := 0; i < 5; i++ {
		resp, err := client.Get("http://xbin/x")
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
	if n := cl.accepts.Load(); n != 1 {
		t.Fatalf("5 sequential requests used %d connections, want 1 (pooling broken)", n)
	}

	// A dead generation (socket file gone) is swept: entry evicted, idles closed.
	srv.Close()
	os.Remove(sock)
	px.sweepTransports()
	px.trMu.Lock()
	_, still := px.transports[gen]
	px.trMu.Unlock()
	if still {
		t.Fatal("sweep must evict transports for dead sockets")
	}
}

// closingGen is a backend whose server closes a connection that had no
// request for keep, as Node's does, and at the worst moment: a request that
// comes then finds it being closed.
type closingGen struct {
	fakeGen
	keep  time.Duration
	dials int
}

func (g *closingGen) Dial(context.Context) (net.Conn, error) {
	g.dials++
	ours, theirs := net.Pipe()
	go func() {
		defer theirs.Close()
		in := bufio.NewReader(theirs)
		for {
			since := time.Now()
			if _, err := in.Peek(1); err != nil || time.Since(since) >= g.keep {
				return
			}
			req, err := http.ReadRequest(in)
			if err != nil {
				return
			}
			body, _ := io.ReadAll(req.Body)
			fmt.Fprintf(theirs, "HTTP/1.1 200 OK\r\nContent-Length: %d\r\n\r\n%s", len(body), body)
		}
	}()
	return ours, nil
}

// A backend's server closes idle connections, each after its own time. No
// request may be on its way over one then: a POST can't be sent again and was
// the caller's 502 ("backend error: EOF").
func TestNoRequestOnAConnectionTheBackendCloses(t *testing.T) {
	for server, keep := range map[string]time.Duration{"gunicorn": 2 * time.Second, "Node, uvicorn, Apache": 5 * time.Second} {
		t.Run(server, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) { // (the clock is the test's: nothing below takes any time)
				px := &Proxy{}
				px.trJanitor.Do(func() {}) // it never ends
				gen := &closingGen{keep: keep}
				post := func(body string) {
					t.Helper()
					req, _ := http.NewRequest("POST", "http://xbin/save", io.MultiReader(strings.NewReader(body))) // a body read once, as a caller's
					res, err := (&rerouting{px: px, gen: gen}).RoundTrip(req)
					if err != nil {
						t.Fatalf("%q is lost: %v", body, err)
					}
					got, _ := io.ReadAll(res.Body)
					res.Body.Close()
					if string(got) != body {
						t.Fatalf("%q answered %q", body, got)
					}
				}
				post("one")
				time.Sleep(500 * time.Millisecond)
				post("soon after")
				if gen.dials != 1 {
					t.Errorf("%d connections for two requests in quick succession", gen.dials)
				}
				time.Sleep(keep)
				post("as the server closes")
				if gen.dials != 2 {
					t.Errorf("%d connections in all, want a new one after the pause", gen.dials)
				}
				px.transportFor(gen).CloseIdleConnections()
			})
		})
	}
}
