package revproxy

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// countWrites is a listener whose connections count what is written to them.
type countWrites struct {
	net.Listener
	n *atomic.Int64
}

func (l countWrites) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	return countedConn{c, l.n}, err
}

type countedConn struct {
	net.Conn
	n *atomic.Int64
}

func (c countedConn) Write(b []byte) (int, error) {
	c.n.Add(1)
	return c.Conn.Write(b)
}

// rig is a backend and in front of it a server that answers with Serve, as
// xbind's three proxies do, in HTTP/1.1 or HTTP/2.
type rig struct {
	front  *httptest.Server
	client *http.Client
	writes atomic.Int64 // to the front's connections (HTTP/1.1 without TLS)
}

func newRig(t *testing.T, h2 bool, backend http.HandlerFunc) *rig {
	t.Helper()
	back := httptest.NewServer(backend)
	t.Cleanup(back.Close)
	to, _ := url.Parse(back.URL)
	g := &rig{}
	g.front = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		Serve(&httputil.ReverseProxy{
			Rewrite: func(pr *httputil.ProxyRequest) {
				pr.SetURL(to)
				if u := pr.In.Header.Get("Upgrade"); u != "" {
					pr.Out.Header.Set("Connection", "Upgrade")
					pr.Out.Header.Set("Upgrade", u)
				}
			},
			ModifyResponse: func(res *http.Response) error { res.Header.Set("X-Changed", "yes"); return nil },
			ErrorLog:       log.New(io.Discard, "", 0),
		}, w, r)
	}))
	if h2 {
		g.front.EnableHTTP2 = true
		g.front.StartTLS()
	} else {
		g.front.Listener = countWrites{g.front.Listener, &g.writes}
		g.front.Start()
	}
	t.Cleanup(g.front.Close)
	g.client = g.front.Client()
	return g
}

// get asks for path. Its time limit is reached only by a test that fails.
func (g *rig) get(t *testing.T, path string) *http.Response {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, g.front.URL+path, nil)
	res, err := g.client.Do(req)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	t.Cleanup(func() { res.Body.Close() })
	return res
}

func within(t *testing.T, d time.Duration) {
	t.Helper()
	was := soon
	soon = d
	t.Cleanup(func() { soon = was })
}

// The beginning of an answer is with whoever asked while the backend still
// waits to send the rest: an event stream, an answer of no declared length, a
// large one, and a short one that declares its length too (after the 10 ms).
// The backend sends the rest only once the beginning was read: held back, it
// would never come.
func TestTheBeginningGoesOnBeforeTheRestIsThere(t *testing.T) {
	begin, rest := "the beginning", strings.Repeat("x", 100_000)
	for _, h2 := range []bool{false, true} {
		for _, c := range []struct {
			what     string
			ctype    string
			declared bool
			rest     string
		}{
			{"an event stream", "text/event-stream", false, "data: more\n\n"},
			{"an event stream that declares its length", "text/event-stream; charset=utf-8", true, "data: more\n\n"},
			{"no declared length", "application/json", false, "the end"},
			{"a large answer", "application/octet-stream", true, rest},
			{"a short answer the backend takes its time over", "text/plain", true, "the end"},
			{"a short answer whose body comes later", "text/plain", true, ""},
		} {
			t.Run(fmt.Sprintf("%s, HTTP/2 %v", c.what, h2), func(t *testing.T) {
				first := begin
				if c.rest == "" { // only the header goes ahead
					first, c.rest = "", "the end"
				}
				read := make(chan struct{})
				g := newRig(t, h2, func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", c.ctype)
					if c.declared {
						w.Header().Set("Content-Length", strconv.Itoa(len(first)+len(c.rest)))
					}
					_, _ = io.WriteString(w, first)
					_ = http.NewResponseController(w).Flush()
					select {
					case <-read:
						_, _ = io.WriteString(w, c.rest)
					case <-r.Context().Done():
					}
				})
				res := g.get(t, "/")
				if h2 != (res.ProtoMajor == 2) {
					t.Fatalf("answered in %s", res.Proto)
				}
				got := make([]byte, len(first))
				if _, err := io.ReadFull(res.Body, got); err != nil || string(got) != first {
					t.Fatalf("the beginning: %q, %v", got, err)
				}
				close(read)
				all, err := io.ReadAll(res.Body)
				if err != nil || string(all) != c.rest {
					t.Errorf("the rest: %d bytes (%v), want %d", len(all), err, len(c.rest))
				}
				if n := res.ContentLength; c.declared != (n == int64(len(first)+len(c.rest))) {
					t.Errorf("declared length %d", n)
				}
			})
		}
	}
}

// An answer that is short, declares its length and is there at once is one
// write; header and body were two. (Longer than net/http's own buffer of 4 KiB
// it takes two all the same.)
func TestAShortAnswerIsOneWrite(t *testing.T) {
	within(t, time.Hour) // however slow the machine is
	const asks = 40
	for _, c := range []struct {
		what  string
		reply http.HandlerFunc
		body  int
	}{
		{"a JSON answer", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, strings.Repeat("7", 300))
		}, 300},
		{"one of 3,000 bytes", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", "3000")
			_, _ = w.Write(bytes.Repeat([]byte("y"), 3000))
		}, 3000},
		{"an empty one", func(w http.ResponseWriter, r *http.Request) {}, 0},
		{"no content", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }, 0},
		{"not modified", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNotModified) }, 0},
	} {
		g := newRig(t, false, c.reply)
		for range asks {
			res := g.get(t, "/")
			b, err := io.ReadAll(res.Body)
			if err != nil || len(b) != c.body || res.Header.Get("X-Changed") != "yes" {
				t.Fatalf("%s: %d bytes, %v, %v", c.what, len(b), err, res.Header)
			}
		}
		if n := g.writes.Load(); n != asks {
			t.Errorf("%s: %d answers in %d writes, want one each", c.what, asks, n)
		}
	}
}

// What every answer consists of is what the backend sent, whatever its length
// and kind, up to and past the length that is sent in one go; its trailers
// follow it. A small one that declares its length and whose backend named no type
// has none, whatever it looks like.
func TestAnswersAreTheBackendsOwn(t *testing.T) {
	sizes := []int{0, 1, 2047, 2048, 4096, short - 1, short, short + 1, 3*short + 5}
	body := func(n int) []byte {
		b := bytes.Repeat([]byte("<html><b>what somebody wrote</b>"), n/32+1)[:n]
		for i := 64; i < n; i++ {
			b[i] = byte(i * 7)
		}
		return b
	}
	for _, h2 := range []bool{false, true} {
		g := newRig(t, h2, func(w http.ResponseWriter, r *http.Request) {
			n, _ := strconv.Atoi(r.URL.Query().Get("n"))
			switch r.URL.Path {
			case "/declared":
				w.Header().Set("Content-Length", strconv.Itoa(n))
			case "/trailer":
				w.Header().Set("Trailer", "X-Sum")
				defer w.Header().Set("X-Sum", strconv.Itoa(n))
			}
			w.Header()["Content-Type"] = r.URL.Query()["type"]
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write(body(n))
		})
		for _, path := range []string{"/declared", "/undeclared", "/trailer"} {
			for i, n := range append(sizes, sizes...) {
				q, types := "", []string(nil) // twice each: without a type, then with one
				if i >= len(sizes) {
					q, types = "&type=application/x-own", []string{"application/x-own"}
				}
				res := g.get(t, fmt.Sprintf("%s?n=%d%s", path, n, q))
				if got := res.Header["Content-Type"]; !slices.Equal(got, types) && (types != nil || path == "/declared" && n < small) {
					t.Errorf("%s of %d bytes, HTTP/2 %v: Content-Type %q, the backend's was %q", path, n, h2, got, types)
				}
				b, err := io.ReadAll(res.Body)
				if err != nil || !bytes.Equal(b, body(n)) || res.StatusCode != http.StatusAccepted {
					t.Errorf("%s of %d bytes, HTTP/2 %v: %d, %d bytes, %v", path, n, h2, res.StatusCode, len(b), err)
				}
				if path == "/declared" && res.ContentLength != int64(n) {
					t.Errorf("%s of %d bytes, HTTP/2 %v: declared as %d", path, n, h2, res.ContentLength)
				}
				if want := map[bool]string{true: strconv.Itoa(n)}[path == "/trailer"]; res.Trailer.Get("X-Sum") != want {
					t.Errorf("%s of %d bytes, HTTP/2 %v: trailer %q, want %q", path, n, h2, res.Trailer.Get("X-Sum"), want)
				}
			}
		}
	}
}

// An answer the backend breaks off reaches whoever asked as far as it came,
// and then the end of the connection: never a connection that closes without a
// word, after which Chromium sends its request once more, a POST too.
func TestAnAnswerThatBreaksOffIsSeenAsFarAsItCame(t *testing.T) {
	within(t, time.Hour) // nothing but its breaking off sends the beginning
	for _, h2 := range []bool{false, true} {
		g := newRig(t, h2, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", "20")
			_, _ = io.WriteString(w, "half")
			_ = http.NewResponseController(w).Flush()
			panic(http.ErrAbortHandler)
		})
		res := g.get(t, "/")
		b, err := io.ReadAll(res.Body)
		if res.StatusCode != http.StatusOK || string(b) != "half" || err == nil {
			t.Errorf("HTTP/2 %v: %d, %q, %v; want 200, what came, and an error", h2, res.StatusCode, b, err)
		}
	}
}

// A WebSocket's 101 goes through, and both ways after it.
func TestAnUpgradeGoesThrough(t *testing.T) {
	g := newRig(t, false, func(w http.ResponseWriter, r *http.Request) {
		c, brw, err := http.NewResponseController(w).Hijack()
		if err != nil {
			return
		}
		defer c.Close()
		_, _ = brw.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: " + r.Header.Get("Upgrade") + "\r\n\r\n")
		_ = brw.Flush()
		for {
			line, err := brw.ReadString('\n')
			if err != nil {
				return
			}
			_, _ = brw.WriteString("echo " + line)
			_ = brw.Flush()
		}
	})
	c, err := net.Dial("tcp", g.front.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(20 * time.Second))
	fmt.Fprint(c, "GET / HTTP/1.1\r\nHost: x\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
	br := bufio.NewReader(c)
	res, err := http.ReadResponse(br, nil)
	if err != nil || res.StatusCode != http.StatusSwitchingProtocols || res.Header.Get("X-Changed") != "yes" {
		t.Fatalf("%v %v", res, err)
	}
	var got []string
	for _, w := range []string{"one\n", "two\n"} { // each answered before the next is sent
		fmt.Fprint(c, w)
		line, _ := br.ReadString('\n')
		got = append(got, line)
	}
	if !slices.Equal(got, []string{"echo one\n", "echo two\n"}) {
		t.Errorf("%q", got)
	}
}

// Answers are copied through buffers that are used again, and none is seen in
// another's: many at once, of every length and each of its own letter, some of
// them broken off by the backend and some given up by the reader.
func TestAnswersShareBuffersAndNothingElse(t *testing.T) {
	for _, h2 := range []bool{false, true} {
		g := newRig(t, h2, func(w http.ResponseWriter, r *http.Request) {
			n, _ := strconv.Atoi(r.URL.Query().Get("n"))
			w.Header().Set("Content-Length", strconv.Itoa(n))
			_, _ = w.Write(bytes.Repeat([]byte(r.URL.Query().Get("c")), n/2))
			if r.URL.Path == "/broken" {
				_ = http.NewResponseController(w).Flush()
				panic(http.ErrAbortHandler)
			}
			_, _ = w.Write(bytes.Repeat([]byte(r.URL.Query().Get("c")), n-n/2))
		})
		wrong := make(chan string, 26)
		var wg sync.WaitGroup
		for k := range 26 {
			wg.Go(func() {
				letter := string(rune('a' + k))
				for i := range 30 {
					path, n := []string{"/", "/", "/broken", "/left"}[i%4], 1+(i*7919+k*104729)%(3*short)
					ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
					req, _ := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s%s?c=%s&n=%d", g.front.URL, path, letter, n), nil)
					res, err := g.client.Do(req)
					if err != nil {
						cancel()
						continue // broken off before its header was there
					}
					from := io.Reader(res.Body)
					if path == "/left" {
						from = io.LimitReader(res.Body, 100)
					}
					b, err := io.ReadAll(from)
					res.Body.Close()
					cancel()
					if strings.Trim(string(b), letter) != "" || path == "/" && (err != nil || len(b) != n) {
						wrong <- fmt.Sprintf("HTTP/2 %v, %s of %d %q: %d bytes, %v, others than its own: %.40q", h2, path, n, letter, len(b), err, strings.Trim(string(b), letter))
						return
					}
				}
			})
		}
		wg.Wait()
		close(wrong)
		for w := range wrong {
			t.Error(w)
		}
	}
	// one after another: the buffer of one is the next one's
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1)) // a pool keeps one for each processor
	g := newRig(t, false, func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "short") })
	const asks = 200
	var made atomic.Int64
	one := buffers.New
	defer func() { buffers.New = one }()
	buffers.New = func() any { made.Add(1); return one() }
	for range asks {
		if b, err := io.ReadAll(g.get(t, "/").Body); string(b) != "short" {
			t.Fatalf("%q, %v", b, err)
		}
	}
	if n := made.Load(); n > asks*3/5 { // (with -race a pool drops one in four)
		t.Errorf("%d answers, one after another, made %d buffers", asks, n)
	}
}

// Every reverse proxy of xbind answers through Serve: one of its own would
// have to know all this again.
func TestEveryProxyAnswersThroughServe(t *testing.T) {
	made, files := map[string]bool{}, 0
	err := filepath.WalkDir("..", func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return err
		}
		files++
		src, err := os.ReadFile(p)
		if err != nil || !bytes.Contains(src, []byte("httputil.")) || filepath.Dir(p) == filepath.Join("..", "revproxy") {
			return err
		}
		makes := bytes.Count(src, []byte("httputil.ReverseProxy{")) + bytes.Count(src, []byte("httputil.NewSingleHostReverseProxy("))
		if makes == 0 {
			return nil
		}
		made[filepath.ToSlash(p)] = true
		if n := bytes.Count(src, []byte("revproxy.Serve(")); n != makes || bytes.Contains(src, []byte("FlushInterval")) {
			t.Errorf("%s makes %d reverse proxies and answers through revproxy.Serve %d times (which decides about FlushInterval)", p, makes, n)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files < 300 || !made["../proxy/proxy.go"] || !made["../proxy/ingress.go"] || !made["../tilesbx/ports.go"] {
		t.Errorf("looked at %d files and found the proxies %v: in the wrong place?", files, made)
	}
}
