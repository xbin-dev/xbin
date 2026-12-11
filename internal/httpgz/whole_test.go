package httpgz

// The rules that make Handler compress whole answers only, each from a way
// a compressing wrapper goes wrong (the review of 2026-12-11 found the
// first five in an earlier form of it, which compressed as it went):
// a short body that reads as whole, a write past the declared length let
// through, a compressor kept by a client that stopped reading, one big
// write copied, parts of an answer measurable apart, and a proxied answer
// compressed or not by a race.

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// eioFile is a file of len(data) bytes whose read fails after good of them:
// a read error under a tile's file (FUSE, ceph), or a file cut short while
// it is served.
type eioFile struct {
	data []byte
	good int
	off  int64
}

func (f *eioFile) Read(p []byte) (int, error) {
	if f.off >= int64(f.good) {
		return 0, syscall.EIO
	}
	n := copy(p, f.data[f.off:f.good])
	f.off += int64(n)
	return n, nil
}

func (f *eioFile) Seek(off int64, whence int) (int64, error) {
	switch whence {
	case io.SeekStart:
		f.off = off
	case io.SeekCurrent:
		f.off += off
	case io.SeekEnd:
		f.off = int64(len(f.data)) + off
	}
	return f.off, nil
}

// fetch reads url's answer as a browser would: gzip decoded, and an answer
// that did not arrive whole is an error.
func fetch(t *testing.T, u string) (body []byte, zipped bool, err error) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, u, nil)
	req.Header.Set("Accept-Encoding", "gzip")
	resp, err := wire.Do(req)
	if err != nil {
		return nil, false, err
	}
	defer resp.Body.Close()
	var r io.Reader = resp.Body
	if resp.Header.Get("Content-Encoding") == "gzip" {
		zipped = true
		zr, err := gzip.NewReader(resp.Body)
		if err != nil {
			return nil, true, err
		}
		r = zr
	}
	body, err = io.ReadAll(r)
	return body, zipped, err
}

// A handler that declared its length and could not write all of it — a
// file whose read fails half-way — leaves a cut answer, as without Handler:
// the client sees an error, never the short body as the whole file.
func TestShortOfItsDeclaredLengthIsACutAnswer(t *testing.T) {
	data := text(8000)
	for name, h := range map[string]http.HandlerFunc{
		"a file whose read fails": func(w http.ResponseWriter, r *http.Request) {
			http.ServeContent(w, r, "big.js", time.Time{}, &eioFile{data: data, good: 3000})
		},
		"no type named": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", "5000")
			_, _ = w.Write(data[:700])
		},
		"one byte short": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			w.Header().Set("Content-Length", "8000")
			_, _ = w.Write(data[:7999])
		},
	} {
		z, b := serve(t, h)
		if bb, _, err := fetch(t, b); err == nil {
			t.Fatalf("%s: without Handler it read as whole (%d bytes): the test is wrong", name, len(bb))
		}
		if zb, zipped, err := fetch(t, z); err == nil {
			t.Errorf("%s: through Handler (zipped=%v) the short answer reads as whole, %d bytes", name, zipped, len(zb))
		}
	}
}

// A handler that writes past its declared length is refused by net/http,
// through Handler as without it: the same error to the handler, the same
// to the client.
func TestPastItsDeclaredLengthIsRefused(t *testing.T) {
	data := text(3000)
	for name, pieces := range map[string][]int{"one write": {3000}, "two writes": {1500, 1500}, "the length, then more": {2000, 1000}} {
		var mu sync.Mutex
		errs := map[bool][]error{}
		mk := func(through bool) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/plain")
				w.Header().Set("Content-Length", "2000")
				at := 0
				for _, n := range pieces {
					_, err := w.Write(data[at : at+n])
					at += n
					mu.Lock()
					errs[through] = append(errs[through], err)
					mu.Unlock()
				}
			}
		}
		z := httptest.NewServer(Handler(mk(true), nil))
		b := httptest.NewServer(mk(false))
		bb, _, berr := fetch(t, b.URL)
		zb, _, zerr := fetch(t, z.URL)
		z.Close()
		b.Close()
		mu.Lock()
		if fmt.Sprint(errs[true]) != fmt.Sprint(errs[false]) {
			t.Errorf("%s: the handler's writes got %v through Handler, %v without", name, errs[true], errs[false])
		}
		mu.Unlock()
		if !bytes.Equal(zb, bb) || (zerr == nil) != (berr == nil) {
			t.Errorf("%s: the client got %d bytes (%v) through Handler, %d (%v) without", name, len(zb), zerr, len(bb), berr)
		}
	}
}

// stalled is the connection of a client that stopped reading: a write to it
// reports in and then waits until the test lets go.
type stalled struct {
	h, sent http.Header // sent: the header as it was at WriteHeader
	in, let chan struct{}
}

func (s *stalled) Header() http.Header { return s.h }
func (s *stalled) WriteHeader(int)     { s.sent = s.h.Clone() }
func (s *stalled) Write(b []byte) (int, error) {
	s.in <- struct{}{}
	<-s.let
	return len(b), nil
}

// A client that stops reading holds no compressor: an answer is compressed
// before its first byte goes out, so with twice as many answers stuck on
// their clients as there are slots, every slot is free.
func TestNoCompressorIsHeldWhileAClientReads(t *testing.T) {
	body := text(50000)
	h := Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write(body)
	}), nil)
	n := 2 * cap(slots)
	in, let := make(chan struct{}, n), make(chan struct{})
	var wg sync.WaitGroup
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.Header.Set("Accept-Encoding", "gzip")
			w := &stalled{h: http.Header{}, in: in, let: let}
			h.ServeHTTP(w, r)
			if w.sent.Get("Content-Encoding") != "gzip" {
				t.Error("not compressed")
			}
		}()
	}
	for range n {
		<-in // one more answer is in its client's hands
	}
	if held := len(slots); held != 0 {
		t.Errorf("%d of %d compressors held by answers stuck on their clients", held, cap(slots))
	}
	close(let)
	wg.Wait()
}

// discard is a ResponseWriter that keeps nothing.
type discard struct{ h http.Header }

func (d *discard) Header() http.Header         { return d.h }
func (d *discard) WriteHeader(int)             {}
func (d *discard) Write(b []byte) (int, error) { return len(b), nil }

// An answer longer than is ever held is passed on, not copied: one write
// of 32 MiB costs no 32 MiB.
func TestALongWriteIsNotCopied(t *testing.T) {
	body := bytes.Repeat([]byte("a line of a very long answer\n"), (32<<20)/29)
	h := Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write(body)
	}), nil)
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Accept-Encoding", "gzip")
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	h.ServeHTTP(&discard{h: http.Header{}}, r)
	runtime.ReadMemStats(&after)
	if grew := after.TotalAlloc - before.TotalAlloc; grew > 1<<20 {
		t.Errorf("%d bytes allocated to pass on one write of %d", grew, len(body))
	}
	// and held answers stop at MaxSize: one byte more goes out as it is
	for _, n := range []int{MaxSize, MaxSize + 1} {
		long := bytes.Repeat([]byte("x"), n)
		z, _ := serve(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			for i := 0; i < len(long); i += 1 << 20 {
				_, _ = w.Write(long[i:min(i+1<<20, len(long))])
			}
		})
		if a := get(t, z, nil); a.zipped != (n <= MaxSize) || !bytes.Equal(a.body, long) {
			t.Errorf("%d bytes: zipped=%v, body equal=%v", n, a.zipped, bytes.Equal(a.body, long))
		}
	}
}

// No part of a compressed answer is ever on the wire before the rest: it
// is one write of one gzip stream, so there is no piece of it whose length
// could be read without the filler's. (An answer that flushes is never
// compressed: TestAFlushIsNeverHeldBack.)
func TestACompressedAnswerIsOneWrite(t *testing.T) {
	body := text(200000)
	var writes []int
	under := httptest.NewRecorder()
	rec := &countWrites{ResponseWriter: under, n: &writes}
	h := Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Header().Set("Content-Length", fmt.Sprint(len(body)))
		for i := 0; i < len(body); i += 10000 {
			_, _ = w.Write(body[i : i+10000])
		}
	}), nil)
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Accept-Encoding", "gzip")
	h.ServeHTTP(rec, r)
	sent := under.Result().Header // as it was at WriteHeader
	if sent.Get("Content-Encoding") != "gzip" || len(writes) != 1 || rec.early != 0 {
		t.Errorf("encoding %q, writes %v, %d flushes before the answer was whole", sent.Get("Content-Encoding"), writes, rec.early)
	}
}

// countWrites notes each write's length, and the flushes that came before
// the first one.
type countWrites struct {
	http.ResponseWriter
	n     *[]int
	early int
}

func (c *countWrites) Write(b []byte) (int, error) {
	*c.n = append(*c.n, len(b))
	return c.ResponseWriter.Write(b)
}

func (c *countWrites) Flush() {
	if len(*c.n) == 0 {
		c.early++
	}
}

// Behind a reverse proxy that flushes every piece it copies (xbind's proxy
// to a tile's backend): what the backend sends arrives as it sent it,
// whether an answer is compressed is settled by the answer alone — one
// that declares its length is, every time; one that doesn't never is — and
// streams, long-polls, trailers, early hints, a backend that dies mid-body
// and an upgrade all pass. Run under -race: the proxy flushes from a timer.
func TestBehindAFlushingProxy(t *testing.T) {
	big := text(200000)
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fl := w.(http.Flusher)
		switch r.URL.Path {
		case "/stream":
			w.Header().Set("Content-Type", "application/x-ndjson")
			_, _ = w.Write(text(2000))
			fl.Flush()
			for i := range 5 {
				time.Sleep(2 * time.Millisecond)
				fmt.Fprintf(w, "event %d\n", i)
				fl.Flush()
			}
		case "/longpoll":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			fl.Flush()
			time.Sleep(20 * time.Millisecond)
			_, _ = w.Write(text(3000))
		case "/trailers":
			w.Header().Set("Content-Type", "text/plain")
			w.Header().Set("Trailer", "X-Sum")
			_, _ = w.Write(text(5000))
			w.Header().Set("X-Sum", "42")
		case "/early":
			w.Header().Set("Link", "</a.css>; rel=preload")
			w.WriteHeader(http.StatusEarlyHints)
			w.Header().Set("Content-Type", "text/css")
			_, _ = w.Write(text(5000))
		case "/sized":
			w.Header().Set("Content-Type", "text/javascript")
			w.Header().Set("Content-Length", fmt.Sprint(len(big)))
			_, _ = w.Write(big)
		case "/unsized":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(big)
		case "/abort":
			w.Header().Set("Content-Type", "text/javascript")
			w.Header().Set("Content-Length", "100000")
			_, _ = w.Write(text(40000))
			fl.Flush()
			c, _, _ := http.NewResponseController(w).Hijack()
			c.Close()
		case "/ws":
			c, brw, err := http.NewResponseController(w).Hijack()
			if err != nil {
				return
			}
			defer c.Close()
			_, _ = brw.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
			_ = brw.Flush()
			line, _ := brw.ReadString('\n')
			_, _ = brw.WriteString("echo " + line)
			_ = brw.Flush()
		}
	}))
	defer backend.Close()
	bu, _ := url.Parse(backend.URL)
	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(bu)
			if u := pr.In.Header.Get("Upgrade"); u != "" {
				pr.Out.Header.Set("Connection", "Upgrade")
				pr.Out.Header.Set("Upgrade", u)
			}
		},
		FlushInterval: -1,
		ErrorLog:      log.New(io.Discard, "", 0), // /abort's read error, 16 times
	}
	// as xbind's proxies do: they say up front that the answer goes on as it comes
	front := httptest.NewServer(Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		Pass(&wrapped{w}) // found through a wrapper's Unwrap
		rp.ServeHTTP(w, r)
	}), nil))
	defer front.Close()
	// a proxy that does not say so: the same bytes, compressed or not by
	// which of its goroutines ran first
	bare := httptest.NewServer(Handler(rp, nil))
	defer bare.Close()

	want := map[string]struct {
		body   []byte
		zipped bool
	}{
		"/stream":   {append(text(2000), "event 0\nevent 1\nevent 2\nevent 3\nevent 4\n"...), false},
		"/longpoll": {text(3000), false},
		"/trailers": {text(5000), false},
		"/early":    {text(5000), false},
		"/sized":    {big, false},
		"/unsized":  {big, false},
	}
	var wg sync.WaitGroup
	errs := make(chan string, 1000)
	for range 16 {
		for p, w := range want {
			wg.Add(1)
			go func() {
				defer wg.Done()
				b, zipped, err := fetch(t, front.URL+p)
				if err != nil || !bytes.Equal(b, w.body) || zipped != w.zipped {
					errs <- fmt.Sprintf("%s: %v, %d bytes want %d, zipped=%v want %v", p, err, len(b), len(w.body), zipped, w.zipped)
				}
				if b, _, err := fetch(t, bare.URL+p); err != nil || !bytes.Equal(b, w.body) {
					errs <- fmt.Sprintf("%s without Pass: %v, %d bytes want %d", p, err, len(b), len(w.body))
				}
			}()
		}
		wg.Add(2)
		go func() {
			defer wg.Done()
			if b, _, err := fetch(t, front.URL+"/abort"); err == nil {
				errs <- fmt.Sprintf("/abort read whole: %d bytes", len(b))
			}
		}()
		go func() {
			defer wg.Done()
			c, err := net.Dial("tcp", strings.TrimPrefix(front.URL, "http://"))
			if err != nil {
				errs <- err.Error()
				return
			}
			defer c.Close()
			fmt.Fprint(c, "GET /ws HTTP/1.1\r\nHost: x\r\nAccept-Encoding: gzip\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
			br := bufio.NewReader(c)
			resp, err := http.ReadResponse(br, nil)
			if err != nil || resp.StatusCode != 101 {
				errs <- fmt.Sprintf("ws: %v %v", err, resp)
				return
			}
			fmt.Fprint(c, "hi\n")
			if l, _ := br.ReadString('\n'); l != "echo hi\n" {
				errs <- "ws echo: " + l
			}
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
	// the trailer of a proxied answer still arrives
	if a := get(t, front.URL+"/trailers", nil); a.trailer.Get("X-Sum") != "42" {
		t.Errorf("the proxied trailer: %v", a.trailer)
	}
}

// wrapped is a ResponseWriter wrapper of the usual kind.
type wrapped struct{ http.ResponseWriter }

func (w *wrapped) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// What all answers in hand take together is bounded: with more answers
// stuck on their clients than the budget has room for, the rest go out as
// they are, and when the clients are done nothing is left taken.
func TestBudgetBoundsWhatIsInHand(t *testing.T) {
	was := budget
	budget = 1 << 20
	defer func() { budget = was }()
	body := make([]byte, 0, 300<<10)
	for i := 0; len(body) < 300<<10; i++ { // text that compresses by a third: 200 KiB in hand each
		body = fmt.Appendf(body, "%x %d\n", sha256.Sum256(fmt.Append(nil, i)), i)
	}
	h := Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write(body)
	}), nil)
	const n = 24
	in, let := make(chan struct{}, n), make(chan struct{})
	var wg sync.WaitGroup
	var zipped atomic.Int32
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.Header.Set("Accept-Encoding", "gzip")
			w := &stalled{h: http.Header{}, in: in, let: let}
			h.ServeHTTP(w, r)
			if w.sent.Get("Content-Encoding") == "gzip" {
				zipped.Add(1)
			}
		}()
	}
	for range n {
		<-in
	}
	if got := inHand.Load(); got > budget {
		t.Errorf("%d bytes in hand with a budget of %d", got, budget)
	}
	close(let)
	wg.Wait()
	if z := zipped.Load(); z == 0 || z == n {
		t.Errorf("%d of %d answers compressed: the budget let none through, or held none back", z, n)
	}
	if got := inHand.Load(); got != 0 {
		t.Errorf("%d bytes still taken when every answer is done", got)
	}
}

// A declared length alone takes nothing: room is made when the body
// comes, and given back when it is gone — also when the handler panics.
func TestADeclarationAloneTakesNothing(t *testing.T) {
	h := Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Header().Set("Content-Length", strconv.Itoa(MaxSize))
		w.WriteHeader(http.StatusOK)
		if got := inHand.Load(); got != 0 {
			t.Errorf("%d bytes taken for a declaration", got)
		}
		if r.URL.Query().Get("panic") != "" {
			_, _ = w.Write(text(5000))
			panic(http.ErrAbortHandler)
		}
	}), nil)
	for _, q := range []string{"", "?panic=1"} {
		r := httptest.NewRequest(http.MethodGet, "/"+q, nil)
		r.Header.Set("Accept-Encoding", "gzip")
		func() {
			defer func() { _ = recover() }()
			h.ServeHTTP(httptest.NewRecorder(), r)
		}()
		if got := inHand.Load(); got != 0 {
			t.Errorf("%q: %d bytes still taken", q, got)
		}
	}
}

// A client that has gone is not compressed for.
func TestAGoneClientCostsNoCompression(t *testing.T) {
	body := text(1 << 20)
	h := Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write(body)
	}), nil)
	for range 40 {
		ctx, cancel := context.WithCancel(context.Background())
		cancel() // the client hung up before the handler finished
		r := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)
		r.Header.Set("Accept-Encoding", "gzip")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Result().Header.Get("Content-Encoding") == "gzip" {
			t.Fatal("an answer to a client that had gone was compressed")
		}
	}
}

// A handler that frames its answer itself (Transfer-Encoding) gets no
// sniffed Content-Type from net/http, and none here: it is left alone.
func TestOwnTransferEncodingIsLeftAlone(t *testing.T) {
	body := text(5000)
	z, b := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Transfer-Encoding", "chunked")
		_, _ = w.Write(body)
	})
	got, want := get(t, z, nil), get(t, b, nil)
	if got.zipped || !bytes.Equal(got.body, want.body) {
		t.Errorf("zipped=%v, body equal=%v", got.zipped, bytes.Equal(got.body, want.body))
	}
	if d := headerDiff(got.header, want.header); d != "" {
		t.Errorf("header: %s", d)
	}
}

// What compresses to nothing smaller is sent as it is.
func TestNeverLarger(t *testing.T) {
	raw := make([]byte, 4000)
	_, _ = rand.Read(raw)
	z, _ := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain") // it says text; it is noise
		_, _ = w.Write(raw)
	})
	if a := get(t, z, nil); a.zipped || !bytes.Equal(a.raw, raw) || a.header.Get("Vary") != "" {
		t.Errorf("noise: zipped=%v, %d bytes sent for %d", a.zipped, len(a.raw), len(raw))
	}
}

// After answers cut by a panic and by clients that left mid-answer, what
// the pool hands out compresses the next answers right.
func TestPoolCarriesNothingOver(t *testing.T) {
	bodies := [][]byte{text(5000), bytes.Repeat([]byte(`{"id": 7, "name": "a row", "tags": ["x", "y"]}, `), 200), text(70000)}
	srv := httptest.NewServer(Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		var i int
		fmt.Sscan(r.URL.Query().Get("i"), &i)
		_, _ = w.Write(bodies[i%len(bodies)])
		if r.URL.Query().Get("panic") != "" {
			panic(http.ErrAbortHandler)
		}
	}), nil))
	defer srv.Close()
	var wg sync.WaitGroup
	for i := range 120 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			switch i % 4 {
			case 0: // a handler that panics after its writes
				_, _, _ = fetch(t, fmt.Sprintf("%s/?i=%d&panic=1", srv.URL, i))
			case 1: // a client that leaves at once
				c, err := net.Dial("tcp", strings.TrimPrefix(srv.URL, "http://"))
				if err == nil {
					fmt.Fprintf(c, "GET /?i=%d HTTP/1.1\r\nHost: x\r\nAccept-Encoding: gzip\r\n\r\n", i)
					c.Close()
				}
			default:
				b, zipped, err := fetch(t, fmt.Sprintf("%s/?i=%d", srv.URL, i))
				if err != nil || !zipped || !bytes.Equal(b, bodies[i%len(bodies)]) {
					t.Errorf("answer %d: %v, zipped=%v, %d bytes", i, err, zipped, len(b))
				}
			}
		}()
	}
	wg.Wait()
}
