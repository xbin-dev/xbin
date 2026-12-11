package httpgz

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"fmt"
	"hash/maphash"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// wire is a client that asks for what the test says and shows the answer as
// it came: no compression of its own, no decoding.
var wire = &http.Client{Transport: &http.Transport{DisableCompression: true}}

type answer struct {
	status  int
	header  http.Header
	trailer http.Header
	raw     []byte // as sent
	body    []byte // decoded
	zipped  bool
}

func get(t *testing.T, url string, edit func(*http.Request)) answer {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept-Encoding", "gzip")
	if edit != nil {
		edit(req)
	}
	resp, err := wire.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	a := answer{status: resp.StatusCode, header: resp.Header, trailer: resp.Trailer, raw: raw, body: raw}
	if resp.Header.Get("Content-Encoding") == "gzip" {
		zr, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("gzip header: %v", err)
		}
		if a.body, err = io.ReadAll(zr); err != nil {
			t.Fatalf("gzip body: %v", err)
		}
		a.zipped = true
	}
	return a
}

func serve(t *testing.T, h http.HandlerFunc) (zipping, bare string) {
	t.Helper()
	z := httptest.NewServer(Handler(h, nil))
	b := httptest.NewServer(h)
	t.Cleanup(z.Close)
	t.Cleanup(b.Close)
	return z.URL, b.URL
}

// text is n bytes that compress.
func text(n int) []byte {
	var b bytes.Buffer
	for i := 0; b.Len() < n; i++ {
		fmt.Fprintf(&b, "export const value%d = { name: 'item %d', list: [1, 2, 3] };\n", i, i)
	}
	return b.Bytes()[:n]
}

func TestCompressesByTypeAndSize(t *testing.T) {
	for _, c := range []struct {
		ct   string
		n    int
		want bool
	}{
		{"text/javascript; charset=utf-8", 40000, true},
		{"application/json", MinSize, true},
		{"application/json", MinSize - 1, false},
		{"text/html; charset=utf-8", 5000, true},
		{"text/css", 5000, true},
		{"image/svg+xml", 5000, true},
		{"application/wasm", 5000, true},
		{"application/manifest+json", 5000, true},
		{"APPLICATION/JSON", 5000, true},
		{"text/event-stream", 5000, false},
		{"image/png", 5000, false},
		{"font/woff2", 5000, false},
		{"application/octet-stream", 5000, false},
		{"application/zip", 5000, false},
		{"video/mp4", 5000, false},
	} {
		body := text(c.n)
		// once with a Content-Length (a file), once without (an encoder)
		for _, sized := range []bool{true, false} {
			z, _ := serve(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", c.ct)
				if sized {
					w.Header().Set("Content-Length", strconv.Itoa(len(body)))
				}
				_, _ = w.Write(body)
			})
			a := get(t, z, nil)
			if a.zipped != c.want {
				t.Errorf("%s, %d bytes, sized=%v: zipped=%v, want %v", c.ct, c.n, sized, a.zipped, c.want)
			}
			if !bytes.Equal(a.body, body) {
				t.Errorf("%s, %d bytes, sized=%v: the body changed", c.ct, c.n, sized)
			}
			if a.zipped && len(a.raw) >= len(body) {
				t.Errorf("%s: %d bytes sent for %d", c.ct, len(a.raw), len(body))
			}
		}
	}
}

func TestCompressedAnswersHeader(t *testing.T) {
	body := text(8000)
	z, _ := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"abc123"`)
		w.Header().Set("Vary", "Origin")
		w.Header().Set("Cache-Control", "private, no-cache")
		http.ServeContent(w, r, "x.js", time.Time{}, bytes.NewReader(body))
	})
	a := get(t, z, nil)
	if !a.zipped || !bytes.Equal(a.body, body) {
		t.Fatalf("zipped=%v, body equal=%v", a.zipped, bytes.Equal(a.body, body))
	}
	h := a.header
	if got := h.Get("ETag"); got != `"abc123"` {
		t.Errorf("ETag = %s: it is the handler's, a client hands it back", got)
	}
	if got := strings.Join(h.Values("Vary"), ", "); got != "Origin, Accept-Encoding" {
		t.Errorf("Vary = %q", got)
	}
	// the length is the compressed answer's, never the handler's
	if cl := h.Get("Content-Length"); cl != strconv.Itoa(len(a.raw)) || h.Get("Accept-Ranges") != "" {
		t.Errorf("Content-Length %q for %d bytes sent, Accept-Ranges %q on a compressed answer", cl, len(a.raw), h.Get("Accept-Ranges"))
	}
	if got := h.Get("Content-Type"); !strings.HasPrefix(got, "text/javascript") {
		t.Errorf("Content-Type = %q", got)
	}
	if got := h.Get("Cache-Control"); got != "private, no-cache" {
		t.Errorf("Cache-Control = %q", got)
	}

	// the same ETag answers 304, with no body and no encoding
	n := get(t, z, func(r *http.Request) { r.Header.Set("If-None-Match", `"abc123"`) })
	if n.status != http.StatusNotModified || len(n.raw) != 0 || n.header.Get("Content-Encoding") != "" || n.header.Get("ETag") != `"abc123"` {
		t.Errorf("revalidation: %d, %d bytes, encoding %q, ETag %q", n.status, len(n.raw), n.header.Get("Content-Encoding"), n.header.Get("ETag"))
	}

	// a Range is answered from the plain bytes
	p := get(t, z, func(r *http.Request) { r.Header.Set("Range", "bytes=10-19") })
	if p.status != http.StatusPartialContent || p.zipped || !bytes.Equal(p.raw, body[10:20]) || p.header.Get("Content-Range") == "" {
		t.Errorf("range: %d, zipped=%v, %q", p.status, p.zipped, p.raw)
	}
}

// Every answer the rules leave alone arrives exactly as without the handler.
func TestLeftAlone(t *testing.T) {
	body := text(6000)
	js := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		_, _ = w.Write(body)
	}
	for name, c := range map[string]struct {
		h    http.HandlerFunc
		edit func(*http.Request)
	}{
		"no Accept-Encoding":  {js, func(r *http.Request) { r.Header.Del("Accept-Encoding") }},
		"gzip refused":        {js, func(r *http.Request) { r.Header.Set("Accept-Encoding", "br, gzip;q=0") }},
		"another coding only": {js, func(r *http.Request) { r.Header.Set("Accept-Encoding", "br, zstd, *") }},
		"an upgrade":          {js, func(r *http.Request) { r.Header.Set("Upgrade", "websocket") }},
		"the backend's own coding": {func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/javascript")
			w.Header().Set("Content-Encoding", "br")
			_, _ = w.Write(body)
		}, nil},
		"no-transform": {func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			w.Header().Set("Cache-Control", "no-store, no-transform")
			_, _ = w.Write(body)
		}, nil},
		"a short answer": {func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true}`))
		}, nil},
		"a short answer in pieces": {func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			for range 10 {
				_, _ = w.Write([]byte(`{"ok":true}`))
			}
		}, nil},
		"an error": {func(w http.ResponseWriter, r *http.Request) { http.Error(w, "no such thing", http.StatusNotFound) }, nil},
		"a redirect": {func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/elsewhere", http.StatusFound)
		}, func(r *http.Request) { r.URL.Path = "/from" }},
		"no content": {func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }, nil},
		"nothing at all": {func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Seen", "1")
		}, nil},
		"binary": {func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(bytes.Repeat([]byte{0, 1, 2, 3, 0xff}, 2000))
		}, nil},
	} {
		wire.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		z, b := serve(t, c.h)
		got, want := get(t, z, c.edit), get(t, b, c.edit)
		if got.zipped {
			t.Errorf("%s: compressed", name)
		}
		if got.status != want.status || !bytes.Equal(got.raw, want.raw) {
			t.Errorf("%s: %d with %d bytes, want %d with %d", name, got.status, len(got.raw), want.status, len(want.raw))
		}
		if d := headerDiff(got.header, want.header); d != "" {
			t.Errorf("%s: header differs: %s", name, d)
		}
	}
}

func TestHeadIsLeftAlone(t *testing.T) {
	body := text(6000)
	z, b := serve(t, func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "x.js", time.Time{}, bytes.NewReader(body))
	})
	for _, u := range []string{z, b} {
		req, _ := http.NewRequest(http.MethodHead, u, nil)
		req.Header.Set("Accept-Encoding", "gzip")
		resp, err := wire.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.Header.Get("Content-Encoding") != "" || resp.Header.Get("Content-Length") != "6000" {
			t.Errorf("HEAD: encoding %q, length %q", resp.Header.Get("Content-Encoding"), resp.Header.Get("Content-Length"))
		}
	}
}

// headerDiff names the fields two answers differ in, the date aside.
func headerDiff(got, want http.Header) string {
	var d []string
	for k := range want {
		if k != "Date" && !slices.Equal(got[k], want[k]) {
			d = append(d, fmt.Sprintf("%s: %q, want %q", k, got[k], want[k]))
		}
	}
	for k := range got {
		if _, ok := want[k]; !ok {
			d = append(d, fmt.Sprintf("%s: %q, want none", k, got[k]))
		}
	}
	slices.Sort(d)
	return strings.Join(d, "; ")
}

// A handler that sets no Content-Type gets the one net/http sniffs, with or
// without compression.
func TestSniffedTypeIsNetHTTPs(t *testing.T) {
	for _, head := range []string{
		"<!doctype html><html><body>", "{\"a\": [1, 2, 3], \"b\": ", "plain words, nothing else ", "<?xml version=\"1.0\"?><a>",
		"\x89PNG\r\n\x1a\n", "%PDF-1.7 ", "GIF89a", "\x00\x01\x02\x03",
	} {
		for _, n := range []int{10, 300, 700, 1500, 9000} {
			body := append([]byte(head), text(n)...)
			for _, pieces := range []int{1, 7} {
				z, b := serve(t, func(w http.ResponseWriter, r *http.Request) {
					step := (len(body) + pieces - 1) / pieces
					for i := 0; i < len(body); i += step {
						_, _ = w.Write(body[i:min(i+step, len(body))])
					}
				})
				got, want := get(t, z, nil), get(t, b, nil)
				if got.header.Get("Content-Type") != want.header.Get("Content-Type") || !bytes.Equal(got.body, want.body) {
					t.Errorf("%q, %d bytes in %d: type %q (zipped=%v), want %q", head, len(body), pieces, got.header.Get("Content-Type"), got.zipped, want.header.Get("Content-Type"))
				}
				if !got.zipped && got.header.Get("Content-Length") != want.header.Get("Content-Length") {
					t.Errorf("%q, %d bytes: length %q, want %q", head, len(body), got.header.Get("Content-Length"), want.header.Get("Content-Length"))
				}
			}
		}
	}
}

// The header is the one the handler had at WriteHeader (or its first Write),
// also when it is sent later; a trailer still arrives.
func TestHeaderIsFixedWhenNetHTTPFixesIt(t *testing.T) {
	for _, n := range []int{50, 5000} {
		for _, explicit := range []bool{true, false} {
			body := text(n)
			z, b := serve(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/plain")
				w.Header().Set("Trailer", "X-Sum")
				w.Header().Set("X-Before", "yes")
				if explicit {
					w.WriteHeader(http.StatusAccepted)
				} else {
					_, _ = w.Write(body[:10])
				}
				w.Header().Set("X-After", "leak")
				w.Header().Set("Content-Type", "application/zip")
				w.Header().Set("Set-Cookie", "late=1")
				w.Header().Del("X-Before")
				if explicit {
					_, _ = w.Write(body[:10])
				}
				_, _ = w.Write(body[10:])
				w.Header().Set("X-Sum", "42")
				w.Header().Set(http.TrailerPrefix+"X-Late", "7")
			})
			got, want := get(t, z, nil), get(t, b, nil)
			if got.zipped != (n >= MinSize) {
				t.Errorf("%d bytes: zipped=%v", n, got.zipped)
			}
			if got.status != want.status || !bytes.Equal(got.body, want.body) {
				t.Errorf("%d bytes, explicit=%v: %d, body equal=%v", n, explicit, got.status, bytes.Equal(got.body, want.body))
			}
			for _, k := range []string{"X-Before", "X-After", "Content-Type", "Set-Cookie", "Trailer"} {
				if !slices.Equal(got.header[k], want.header[k]) {
					t.Errorf("%d bytes, explicit=%v: %s = %q, want %q", n, explicit, k, got.header[k], want.header[k])
				}
			}
			if got.header.Get("X-After") != "" || got.header.Get("X-Before") != "yes" {
				t.Errorf("%d bytes: X-After %q, X-Before %q", n, got.header.Get("X-After"), got.header.Get("X-Before"))
			}
			if got.trailer.Get("X-Sum") != "42" || got.trailer.Get("X-Late") != "7" || want.trailer.Get("X-Sum") != "42" {
				t.Errorf("%d bytes, explicit=%v: trailers %v, want %v", n, explicit, got.trailer, want.trailer)
			}
		}
	}
}

// stream answers in steps, each sent only when the client has read the one
// before: an answer that reaches the client late would never finish.
func stream(t *testing.T, ct string, first []byte, headFirst bool) (url string, next chan struct{}) {
	next = make(chan struct{})
	srv := httptest.NewServer(Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", ct)
		fl := w.(http.Flusher)
		if headFirst {
			w.WriteHeader(http.StatusOK)
			fl.Flush()
			<-next
		}
		_, _ = w.Write(first)
		fl.Flush()
		for i := range 3 {
			select {
			case <-next:
			case <-r.Context().Done():
				return
			}
			fmt.Fprintf(w, "event %d\n", i)
			fl.Flush()
		}
	}), nil))
	t.Cleanup(srv.Close)
	return srv.URL, next
}

func readN(t *testing.T, r io.Reader, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	done := make(chan error, 1)
	go func() { _, err := io.ReadFull(r, b); done <- err }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("read: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("%d bytes the handler flushed did not arrive", n)
	}
	return b
}

// A handler that flushes before its first kilobyte is a live stream: it is
// sent as it is, each flush at once — the header alone, when that is first.
func TestLiveStreamIsLeftAlone(t *testing.T) {
	for _, ct := range []string{"application/x-ndjson", "text/plain; charset=utf-8", "text/event-stream"} {
		for _, headFirst := range []bool{true, false} {
			url, next := stream(t, ct, []byte("event first\n"), headFirst)
			req, _ := http.NewRequest(http.MethodGet, url, nil)
			req.Header.Set("Accept-Encoding", "gzip")
			resp, err := wire.Do(req) // returns when the header has arrived
			if err != nil {
				t.Fatal(err)
			}
			if resp.Header.Get("Content-Encoding") != "" {
				t.Errorf("%s: a live stream was compressed", ct)
			}
			if headFirst {
				next <- struct{}{}
			}
			got := string(readN(t, resp.Body, len("event first\n")))
			for i := range 3 {
				next <- struct{}{}
				got += string(readN(t, resp.Body, len("event 0\n")))
				_ = i
			}
			if want := "event first\nevent 0\nevent 1\nevent 2\n"; got != want {
				t.Errorf("%s: %q", ct, got)
			}
			resp.Body.Close()
		}
	}
}

// An answer of no declared length that flushes is a stream however long its
// first part is: it is never compressed, and each flush reaches the client
// at once.
func TestFlushedAnswerOfNoDeclaredLengthIsLeftAlone(t *testing.T) {
	first := text(3000)
	url, next := stream(t, "application/x-ndjson", first, false)
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	req.Header.Set("Accept-Encoding", "gzip")
	resp, err := wire.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.Header.Get("Content-Encoding") != "" {
		t.Fatalf("a flushed answer was compressed: %v", resp.Header)
	}
	if got := readN(t, resp.Body, len(first)); !bytes.Equal(got, first) {
		t.Fatal("the first part changed")
	}
	for i := range 3 {
		next <- struct{}{}
		if got, want := string(readN(t, resp.Body, len("event 0\n"))), fmt.Sprintf("event %d\n", i); got != want {
			t.Errorf("event %d: %q", i, got)
		}
	}
	if rest, err := io.ReadAll(resp.Body); err != nil || len(rest) != 0 {
		t.Errorf("the end: %q, %v", rest, err)
	}
}

// An answer that declared its length is whole at its last byte: it is
// compressed and sent there, whatever the handler does next — and what it
// writes next is refused as net/http refuses it (nothing, for nothing).
func TestDeclaredAnswerGoesOutAtItsLastByte(t *testing.T) {
	body := text(90000)
	after := make(chan struct{})
	z, _ := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		w.WriteHeader(http.StatusOK)
		for i := 0; i < len(body); i += 7000 {
			_, _ = w.Write(body[i:min(i+7000, len(body))])
		}
		if _, err := w.Write(nil); err != nil {
			t.Errorf("an empty write after the last byte: %v", err)
		}
		if _, err := w.Write([]byte("more")); err != http.ErrContentLength {
			t.Errorf("a write past the declared length: %v, want net/http's refusal", err)
		}
		w.(http.Flusher).Flush()
		<-after // the answer is the client's before the handler returns
	})
	a := get(t, z, nil)
	close(after)
	if !a.zipped || !bytes.Equal(a.body, body) || a.header.Get("Content-Length") != strconv.Itoa(len(a.raw)) {
		t.Errorf("zipped=%v, body equal=%v, Content-Length %q for %d bytes", a.zipped, bytes.Equal(a.body, body), a.header.Get("Content-Length"), len(a.raw))
	}
}

// A flush means flush, declared length or not: what the handler wrote is
// the client's at once, as it is, and the answer is never compressed. A
// handler that waits on its client after a flush is not kept waiting.
func TestAFlushIsNeverHeldBack(t *testing.T) {
	half := text(2000)
	for _, headFirst := range []bool{true, false} {
		next := make(chan struct{})
		srv := httptest.NewServer(Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			w.Header().Set("Content-Length", strconv.Itoa(2*len(half)))
			if headFirst {
				w.WriteHeader(http.StatusOK)
				w.(http.Flusher).Flush()
				<-next
			}
			_, _ = w.Write(half)
			w.(http.Flusher).Flush()
			<-next // until the client has the first half
			_, _ = w.Write(half)
		}), nil))
		req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
		req.Header.Set("Accept-Encoding", "gzip")
		got := make(chan *http.Response, 1)
		go func() {
			resp, err := wire.Do(req) // returns with the head
			if err != nil {
				t.Error(err)
			}
			got <- resp
		}()
		if headFirst {
			select {
			case resp := <-got:
				got <- resp
				next <- struct{}{}
			case <-time.After(10 * time.Second):
				t.Fatal("the head the handler flushed did not arrive")
			}
		}
		resp := <-got
		if resp == nil {
			t.FailNow()
		}
		if resp.Header.Get("Content-Encoding") != "" || resp.Header.Get("Content-Length") != strconv.Itoa(2*len(half)) {
			t.Errorf("headFirst=%v: a flushed answer was changed: %v", headFirst, resp.Header)
		}
		if b := readN(t, resp.Body, len(half)); !bytes.Equal(b, half) {
			t.Errorf("headFirst=%v: the first half changed", headFirst)
		}
		next <- struct{}{}
		if b := readN(t, resp.Body, len(half)); !bytes.Equal(b, half) {
			t.Errorf("headFirst=%v: the second half changed", headFirst)
		}
		resp.Body.Close()
		srv.Close()
	}
}

// A handler that dies mid-answer leaves a cut answer, not a whole one.
func TestPanicLeavesTheAnswerCut(t *testing.T) {
	body := text(200000)
	srv := httptest.NewUnstartedServer(Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write(body)
		panic(http.ErrAbortHandler)
	}), nil))
	srv.Start()
	defer srv.Close()
	req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
	req.Header.Set("Accept-Encoding", "gzip")
	resp, err := wire.Do(req)
	if err != nil {
		return // cut before the header: as good
	}
	defer resp.Body.Close()
	raw, rerr := io.ReadAll(resp.Body)
	if rerr == nil {
		zr, err := gzip.NewReader(bytes.NewReader(raw))
		if err == nil {
			_, err = io.ReadAll(zr)
		}
		if err == nil {
			t.Error("the answer of a handler that panicked reads as whole")
		}
	}
	// and the writer it used is fit for the next answer
	z, _ := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write(body[:5000])
	})
	for range 20 {
		if a := get(t, z, nil); !a.zipped || !bytes.Equal(a.body, body[:5000]) {
			t.Fatal("an answer after the panic is wrong")
		}
	}
}

// A handler may take the connection over, upgrade header or not.
func TestHijack(t *testing.T) {
	srv := httptest.NewServer(Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, brw, err := http.NewResponseController(w).Hijack()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		defer conn.Close()
		_, _ = brw.WriteString("HTTP/1.1 200 OK\r\nContent-Length: 5\r\nConnection: close\r\n\r\nhello")
		_ = brw.Flush()
	}), nil))
	defer srv.Close()
	for _, upgrade := range []bool{true, false} {
		conn, err := net.Dial("tcp", strings.TrimPrefix(srv.URL, "http://"))
		if err != nil {
			t.Fatal(err)
		}
		req := "GET / HTTP/1.1\r\nHost: x\r\nAccept-Encoding: gzip\r\n"
		if upgrade {
			req += "Connection: Upgrade\r\nUpgrade: websocket\r\n"
		}
		fmt.Fprint(conn, req+"\r\n")
		resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		conn.Close()
		if string(b) != "hello" {
			t.Errorf("upgrade=%v: %q", upgrade, b)
		}
	}
}

func TestSkip(t *testing.T) {
	body := text(5000)
	srv := httptest.NewServer(Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write(body)
	}), func(r *http.Request) bool { return r.URL.Path == "/local" }))
	defer srv.Close()
	if a := get(t, srv.URL+"/local", nil); a.zipped || a.header.Get("Vary") != "" {
		t.Error("a skipped request was compressed")
	}
	if a := get(t, srv.URL+"/far", nil); !a.zipped {
		t.Error("not compressed")
	}
}

// commentLen is the length of the filler in a compressed answer.
func commentLen(t *testing.T, raw []byte) int {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	return len(zr.Comment)
}

// The filler's length follows from the answer's content under the process's
// key: the same answer has the same filler however often it is asked for
// (asking again takes nothing off it), answers that differ have fillers all
// over the range, and under another key the same answer has another.
func TestFillerFollowsContentUnderAKey(t *testing.T) {
	z, _ := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write(append([]byte("<p>"+r.URL.Query().Get("guess")+"</p>"), text(5000)...))
	})
	same := map[int]bool{}
	for range 50 {
		a := get(t, z+"?guess=a", nil)
		same[len(a.raw)] = true
	}
	if len(same) != 1 {
		t.Errorf("one answer, %d lengths: asking again changes its filler", len(same))
	}
	seen := map[int]bool{}
	for i := range 400 {
		n := commentLen(t, get(t, fmt.Sprintf("%s?guess=%d", z, i), nil).raw)
		if n < 1 || n > padMax {
			t.Fatalf("a filler of %d bytes", n)
		}
		seen[n] = true
	}
	if len(seen) < padMax*3/4 {
		t.Errorf("400 answers that differ have %d filler lengths of %d", len(seen), padMax)
	}
	// another process: another key
	body, was, moved := text(5000), fillerKey, 0
	defer func() { fillerKey = was }()
	at := len(padding(body))
	for range 20 {
		fillerKey = maphash.MakeSeed()
		if len(padding(body)) != at {
			moved++
		}
	}
	if moved < 10 {
		t.Errorf("the same answer's filler under 20 other keys differed %d times", moved)
	}
}

func TestInformationalPassesAtOnce(t *testing.T) {
	body := text(5000)
	z, _ := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Link", "</a.css>; rel=preload")
		w.WriteHeader(http.StatusEarlyHints)
		w.Header().Set("Content-Type", "text/css")
		w.WriteHeader(http.StatusOK)
		w.WriteHeader(http.StatusTeapot) // dropped
		_, _ = w.Write(body)
	})
	if a := get(t, z, nil); a.status != http.StatusOK || !a.zipped || !bytes.Equal(a.body, body) {
		t.Errorf("%d, zipped=%v", a.status, a.zipped)
	}
}

func TestAcceptsGzip(t *testing.T) {
	for v, want := range map[string]bool{
		"gzip": true, "gzip, deflate, br, zstd": true, "br;q=1.0, gzip;q=0.8, *;q=0.1": true, "GZIP": true,
		"deflate, gzip ; q=0.5": true, "gzip;q=0": false, "gzip; q=0.000": false, "gzip;q=junk": false,
		"": false, "identity": false, "*": false, "br": false, "x-gzip": false, "gzipped": false,
	} {
		h := http.Header{}
		if v != "" {
			h.Set("Accept-Encoding", v)
		}
		if got := AcceptsGzip(h); got != want {
			t.Errorf("%q: %v, want %v", v, got, want)
		}
	}
	h := http.Header{"Accept-Encoding": {"br", "gzip"}}
	if !AcceptsGzip(h) {
		t.Error("gzip in a second field line")
	}
}

// What a client decodes is what it got before, whatever the handler does:
// scripted handlers — header, status, writes and flushes in a drawn order —
// answer the same through Handler and without it.
func TestSameAnswerWhateverTheHandlerDoes(t *testing.T) {
	types := []string{"", "", "text/plain", "application/json", "text/html; charset=utf-8", "image/png", "application/octet-stream", "text/event-stream"}
	codes := []int{0, 0, 0, 200, 201, 202, 400, 404, 500, 204, 304, 206}
	sizes := []int{0, 1, 11, 400, 511, 512, 513, 1023, 1024, 1025, 3000, 70000}
	for seed := range uint64(400) {
		rng := rand.New(rand.NewPCG(seed, 7))
		ct, code := types[rng.IntN(len(types))], codes[rng.IntN(len(codes))]
		sized, noTr, ownCoding := rng.IntN(4) == 0, rng.IntN(12) == 0, rng.IntN(12) == 0
		var parts [][]byte
		var flushAfter []bool
		total := 0
		for range rng.IntN(5) {
			p := text(sizes[rng.IntN(len(sizes))])
			if rng.IntN(5) == 0 && len(p) > 4 {
				copy(p, "\x89PNG") // not text, by its first bytes
			}
			parts = append(parts, p)
			flushAfter = append(flushAfter, rng.IntN(4) == 0)
			total += len(p)
		}
		flushFirst := rng.IntN(8) == 0
		h := func(w http.ResponseWriter, r *http.Request) {
			if ct != "" {
				w.Header().Set("Content-Type", ct)
			}
			if sized && total > 0 {
				w.Header().Set("Content-Length", strconv.Itoa(total))
			}
			if noTr {
				w.Header().Set("Cache-Control", "no-transform")
			}
			if ownCoding {
				w.Header().Set("Content-Encoding", "identity")
			}
			w.Header().Set("X-Kept", "1")
			if code != 0 {
				w.WriteHeader(code)
				w.Header().Set("X-Late", "1")
			}
			if flushFirst {
				w.(http.Flusher).Flush()
			}
			for i, p := range parts {
				_, _ = w.Write(p)
				if flushAfter[i] {
					w.(http.Flusher).Flush()
				}
			}
		}
		z, b := serve(t, h)
		got, want := get(t, z, nil), get(t, b, nil)
		what := fmt.Sprintf("seed %d (type %q, code %d, sized %v, %d bytes in %d, flushFirst %v, flushes %v)", seed, ct, code, sized, total, len(parts), flushFirst, flushAfter)
		if got.status != want.status || !bytes.Equal(got.body, want.body) {
			t.Fatalf("%s: %d with %d bytes, want %d with %d", what, got.status, len(got.body), want.status, len(want.body))
		}
		gh, wh := got.header.Clone(), want.header.Clone()
		// compressed exactly when it is whole and of a kind that compresses:
		// it did not flush before it was complete — for a declared length
		// that is its last byte, else the handler's return
		early, written := flushFirst && total > 0, 0
		for i, p := range parts {
			written += len(p)
			if flushAfter[i] && (written < total || !sized) {
				early = true
			}
		}
		if !sized && flushFirst {
			early = true
		}
		whole := !early
		bodied := want.status != http.StatusNoContent && want.status != http.StatusNotModified && want.status != http.StatusPartialContent
		should := bodied && whole && Compressible(want.header.Get("Content-Type")) && total >= MinSize && !noTr && !ownCoding
		if got.zipped != should {
			t.Fatalf("%s: zipped=%v, want %v", what, got.zipped, should)
		}
		if got.zipped {
			if gh.Get("Vary") != "Accept-Encoding" {
				t.Fatalf("%s: Vary %q", what, gh["Vary"])
			}
			if cl := gh.Get("Content-Length"); cl != "" && cl != strconv.Itoa(len(got.raw)) {
				t.Fatalf("%s: Content-Length %s for %d bytes sent", what, cl, len(got.raw))
			}
			for _, k := range []string{"Content-Encoding", "Vary", "Content-Length"} {
				gh.Del(k)
			}
			wh.Del("Content-Length")
		}
		if d := headerDiff(gh, wh); d != "" {
			t.Fatalf("%s: header: %s", what, d)
		}
	}
}

func BenchmarkLevels(b *testing.B) {
	body := text(60000)
	for _, level := range []int{1, 3, 5, 6, 9} {
		b.Run(strconv.Itoa(level), func(b *testing.B) {
			zw, _ := gzip.NewWriterLevel(io.Discard, level)
			var n int
			b.SetBytes(int64(len(body)))
			for b.Loop() {
				var out bytes.Buffer
				zw.Reset(&out)
				_, _ = zw.Write(body)
				_ = zw.Close()
				n = out.Len()
			}
			b.ReportMetric(float64(len(body))/float64(n), "ratio")
		})
	}
}
