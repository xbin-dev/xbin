package proxy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/util"
)

// fakeGen is a generation for rerouting: a socket, and whether it is
// retired. It dials as a generation without a sandbox does: the socket in
// its own directory, never through a link (fsutil.DialUnixIn).
type fakeGen struct {
	sock    string
	retired bool
}

func (g fakeGen) Sock() string      { return g.sock }
func (g fakeGen) Retired() bool     { return g.retired }
func (g fakeGen) Answering() func() { return func() {} }
func (g fakeGen) Dial(ctx context.Context) (net.Conn, error) {
	return fsutil.DialUnixIn(ctx, filepath.Dir(g.sock), filepath.Base(g.sock))
}

// answering is a generation's socket that answers every request with name.
func answering(t *testing.T, name string) string {
	t.Helper()
	sock := filepath.Join(t.TempDir(), name+".sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		fmt.Fprint(w, name)
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return sock
}

// cutting is a generation's socket that takes each connection and closes it
// unanswered: what a request meets when the generation's process ends with
// the request in its listen backlog, or before it answered.
func cutting(t *testing.T) string {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "cut.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	t.Cleanup(func() { ln.Close() })
	return sock
}

// gone is a generation's socket nobody listens on any more: a dial after
// its process closed it fails, and nothing of the request was sent.
func gone(t *testing.T) string { return filepath.Join(t.TempDir(), "gone.sock") }

// covers D173 — a request the proxy routed to a generation that xbind then
// retired (a swap replaced it, and its SIGTERM cut the request off before
// any answer) goes to the deployment's generation now, when resending it is
// safe: no body, and an idempotent method or nothing sent (a failed dial).
// Anything else, and any failure of a generation that wasn't retired (a
// crash), answers 502 as before, without asking for another generation.
// When the deployment has no generation to follow to, the request answers
// as a first ensure's same failure does (D177: a removed deployment's 404).
func TestRerouteRetiredGeneration(t *testing.T) {
	next := answering(t, "g2")
	for _, tc := range []struct {
		name     string
		method   string
		body     string
		gen      fakeGen
		again    []generation // what each call of again answers, in order
		againErr error
		want     string // the answer's body, or its status plus a substring of the error
		asked    int    // calls of again
	}{
		{name: "GET cut off by the retirement goes to the new generation",
			method: "GET", gen: fakeGen{cutting(t), true}, again: []generation{fakeGen{next, false}}, want: "g2", asked: 1},
		{name: "OPTIONS is idempotent too",
			method: "OPTIONS", gen: fakeGen{cutting(t), true}, again: []generation{fakeGen{next, false}}, want: "g2", asked: 1},
		{name: "a failed dial of a retired generation sent nothing: any method",
			method: "POST", gen: fakeGen{gone(t), true}, again: []generation{fakeGen{next, false}}, want: "g2", asked: 1},
		{name: "a crash is no retirement",
			method: "GET", gen: fakeGen{cutting(t), false}, again: []generation{fakeGen{next, false}}, want: "502 backend error", asked: 0},
		{name: "a POST may have reached the retired generation",
			method: "POST", gen: fakeGen{cutting(t), true}, again: []generation{fakeGen{next, false}}, want: "502 backend error", asked: 0},
		{name: "a body went to the retired generation",
			method: "PUT", body: "x", gen: fakeGen{gone(t), true}, again: []generation{fakeGen{next, false}}, want: "502 gone.sock", asked: 0},
		{name: "a generation retired in turn: the request follows again",
			method: "GET", gen: fakeGen{cutting(t), true},
			again: []generation{fakeGen{cutting(t), true}, fakeGen{next, false}}, want: "g2", asked: 2},
		{name: "the deployment can't answer now: its reason",
			method: "GET", gen: fakeGen{cutting(t), true}, againErr: errors.New("component apps/x is not enabled"),
			want: "502 component apps/x is not enabled", asked: 1},
		{name: "the deployment went meanwhile: as a first ensure's, 404",
			method: "GET", gen: fakeGen{cutting(t), true}, againErr: fmt.Errorf("apps/x: %w", util.ErrNoDeployment),
			want: "404 " + util.ErrNoDeployment.Error(), asked: 1},
		{name: "a deployment that never stops swapping: bounded",
			method: "GET", gen: fakeGen{cutting(t), true},
			again: []generation{fakeGen{cutting(t), true}, fakeGen{cutting(t), true}, fakeGen{cutting(t), true}, fakeGen{next, false}},
			want:  "502 backend error", asked: maxReroutes},
	} {
		t.Run(tc.name, func(t *testing.T) {
			px := &Proxy{}
			var asked atomic.Int64
			tr := &rerouting{px: px, gen: tc.gen, again: func() (generation, error) {
				n := asked.Add(1)
				if tc.againErr != nil {
					return nil, tc.againErr
				}
				return tc.again[n-1], nil
			}}
			var body io.Reader
			if tc.body != "" {
				body = strings.NewReader(tc.body)
			}
			w := httptest.NewRecorder()
			px.forward(w, httptest.NewRequest(tc.method, "/api/apps/x/v", body), tr, "v", "", nil)
			got := w.Body.String()
			if w.Code != http.StatusOK {
				got = fmt.Sprint(w.Code) + " " + got
			}
			if code, want, ok := strings.Cut(tc.want, " "); ok && len(code) == 3 {
				if fmt.Sprint(w.Code) != code || !strings.Contains(got, want) {
					t.Errorf("answer %q, want a %s naming %q", got, code, want)
				}
			} else if got != tc.want {
				t.Errorf("answer %q, want %q", got, tc.want)
			}
			if n := int(asked.Load()); n != tc.asked {
				t.Errorf("asked for the deployment's generation %d times, want %d", n, tc.asked)
			}
		})
	}
}

// countGen counts what it is said to be answering.
type countGen struct {
	fakeGen
	n *atomic.Int64
}

func (g countGen) Answering() func() {
	g.n.Add(1)
	return sync.OnceFunc(func() { g.n.Add(-1) })
}

// A request that would be lost with its generation is said to be answered
// from before it is sent until its answer has been read. One that could be
// sent again isn't counted, nor is a stream of events once it has begun.
func TestWhatAGenerationIsAnswering(t *testing.T) {
	var n atomic.Int64
	var begun int64 // while the backend had it
	more, begin := make(chan struct{}), make(chan struct{})
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		begun = n.Load()
		if t := r.Header.Get("X-Type"); t != "" {
			w.Header().Set("Content-Type", t)
		}
		fmt.Fprint(w, "one ")
		_ = http.NewResponseController(w).Flush()
		if r.Header.Get("X-Slow") != "" {
			begin <- struct{}{}
			<-more
		}
		fmt.Fprint(w, "two")
	})}
	sock := filepath.Join(t.TempDir(), "s.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve(ln)
	defer srv.Close()
	gen := countGen{fakeGen{sock: sock}, &n}
	px := &Proxy{}
	for _, tc := range []struct {
		name, method, body string
		header             map[string]string
		counted            int64 // while it is being answered
		streamed           int64 // once the answer has begun
	}{
		{name: "a GET", method: "GET"},
		{name: "a DELETE, which could have been done", method: "DELETE", counted: 1, streamed: 1},
		{name: "a POST without a body", method: "POST", counted: 1, streamed: 1},
		{name: "one that says it may be sent again", method: "POST", header: map[string]string{"Idempotency-Key": "x"}},
		{name: "a POST", method: "POST", body: "x", counted: 1, streamed: 1},
		{name: "a GET with a body, which was read", method: "GET", body: "x", counted: 1, streamed: 1},
		{name: "a POST answered by a stream of events", method: "POST", body: "x", header: map[string]string{"X-Type": "text/event-stream; charset=utf-8"}, counted: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var body io.Reader
			if tc.body != "" {
				body = strings.NewReader(tc.body)
			}
			req, _ := http.NewRequest(tc.method, "http://xbin/", body)
			req.Header.Set("X-Slow", "1")
			for k, v := range tc.header {
				req.Header.Set(k, v)
			}
			tr := &rerouting{px: px, gen: gen}
			res, err := tr.RoundTrip(req)
			if err != nil {
				t.Fatal(err)
			}
			<-begin
			if begun != tc.counted || n.Load() != tc.streamed {
				t.Errorf("counted %d as it was sent and %d once its answer began, want %d and %d", begun, n.Load(), tc.counted, tc.streamed)
			}
			more <- struct{}{}
			if b, err := io.ReadAll(res.Body); string(b) != "one two" || err != nil || n.Load() != 0 {
				t.Errorf("answered %q, %v; %d are counted after it", b, err, n.Load())
			}
			res.Body.Close()
			if n.Load() != 0 {
				t.Errorf("%d after its end", n.Load())
			}
		})
	}
	// one whose reader leaves in the middle, and one that is never answered
	req, _ := http.NewRequest("POST", "http://xbin/", strings.NewReader("x"))
	req.Header.Set("X-Slow", "1")
	res, err := (&rerouting{px: px, gen: gen}).RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	<-begin
	go func() { more <- struct{}{} }()
	if res.Body.Close(); n.Load() != 0 {
		t.Errorf("%d are counted after its reader left", n.Load())
	}
	req, _ = http.NewRequest("POST", "http://xbin/", strings.NewReader("x"))
	if _, err := (&rerouting{px: px, gen: countGen{fakeGen{sock: cutting(t)}, &n}}).RoundTrip(req); err == nil || n.Load() != 0 {
		t.Errorf("cut off: %v; %d are counted after it", err, n.Load())
	}
}
