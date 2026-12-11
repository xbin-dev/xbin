// Package httpgz answers with gzip where the client asked for it (D303).
//
// Handler wraps a whole handler. An answer is compressed when ALL of these
// hold; every other answer passes through as it is, byte for byte:
//
//   - the request names gzip in Accept-Encoding (with a q above 0), is not
//     a HEAD, and carries neither Upgrade (a WebSocket) nor Range;
//   - the answer has a body (not 1xx, 204 or 304), is not a 206, and has no
//     Content-Range, no Content-Encoding of its own (a backend that
//     compresses is left alone) and no Cache-Control: no-transform;
//   - its Content-Type is one that compresses (text, JSON, JavaScript, XML,
//     SVG, wasm…; never text/event-stream) — the type net/http would have
//     sniffed, when the handler set none;
//   - it is at least MinSize bytes long: by its Content-Length, or by what
//     the handler wrote before its first Flush. A handler that flushes
//     earlier is a live stream — an event feed, a followed log, a model's
//     relayed answer — and stays as it is.
//
// What the client decodes is what it got before: the same status, header
// and bytes. Three header fields differ on a compressed answer —
// Content-Encoding: gzip, the handler's Content-Length is gone (the answer
// is chunked, or carries the compressed length), and so is Accept-Ranges
// (a Range request is answered uncompressed) — and Vary gains
// Accept-Encoding. The ETag is the handler's own, unchanged: xbind's
// ETags name content, and clients hand them back (an If-None-Match, a
// file API's ifMatch), so the compressed and the plain answer share one.
//
// The header a handler fixed stays fixed: net/http takes an answer's header
// as it is at WriteHeader (or at the first Write), and so does this, though
// it may send it later — what a handler sets afterwards is a trailer at
// most, as before.
//
// Every compressed answer carries a filler of random length in its gzip
// header (see padding), so its length on the wire says less about its
// content.
package httpgz

import (
	"bufio"
	"compress/gzip"
	"crypto/rand"
	"errors"
	"io"
	"maps"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

// MinSize is the shortest answer compressed: under it the gzip frame and a
// chunked answer's framing cost about what the compression saves, and the
// answer fits a packet either way.
const MinSize = 1024

// Level is the compression level: on the modules xbind serves,
// compress/flate's 5 makes them 3.0 times smaller at 120 MB/s a core, its 9
// 3.1 times at 36.
const Level = 5

// sniffLen is how many bytes net/http looks at to tell an answer's type.
const sniffLen = 512

// padMax bounds the filler's length (see padding).
const padMax = 64

var writers = sync.Pool{New: func() any {
	zw, _ := gzip.NewWriterLevel(io.Discard, Level) // Level is valid: no error
	return zw
}}

// Handler answers next's answers compressed, under the package's rules.
// skip, when set, names requests to leave alone whatever they ask for.
func Handler(next http.Handler, skip func(*http.Request) bool) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if !asks(r) || (skip != nil && skip(r)) {
			next.ServeHTTP(rw, r)
			return
		}
		w := &writer{ResponseWriter: rw, length: -1}
		returned := false
		// no recover: a panic keeps its own stack for net/http's log
		defer func() { w.end(returned) }()
		next.ServeHTTP(w, r)
		returned = true
	})
}

// asks reports whether r is a request whose answer may be compressed.
func asks(r *http.Request) bool {
	if r.Method == http.MethodHead || r.Method == http.MethodConnect {
		return false
	}
	if r.Header.Get("Upgrade") != "" || r.Header.Get("Range") != "" {
		return false
	}
	return AcceptsGzip(r.Header)
}

// AcceptsGzip reports whether h's Accept-Encoding names gzip with a q
// above 0. A wildcard alone is not taken as a request for it.
func AcceptsGzip(h http.Header) bool {
	for _, v := range h.Values("Accept-Encoding") {
		for _, part := range strings.Split(v, ",") {
			name, params, _ := strings.Cut(part, ";")
			if !strings.EqualFold(strings.TrimSpace(name), "gzip") {
				continue
			}
			for _, p := range strings.Split(params, ";") {
				k, q, ok := strings.Cut(strings.TrimSpace(p), "=")
				if !ok || !strings.EqualFold(strings.TrimSpace(k), "q") {
					continue
				}
				if f, err := strconv.ParseFloat(strings.TrimSpace(q), 64); err != nil || f <= 0 {
					return false
				}
			}
			return true
		}
	}
	return false
}

// Compressible reports whether an answer of this Content-Type is worth
// compressing: text and the structured formats built on it. Images, audio,
// video, archives and fonts in a compressed container are not — and an
// event stream never is, whatever it is made of.
func Compressible(contentType string) bool {
	t, _, _ := strings.Cut(contentType, ";")
	t = strings.ToLower(strings.TrimSpace(t))
	switch {
	case t == "text/event-stream":
		return false
	case strings.HasPrefix(t, "text/"), strings.HasSuffix(t, "+json"), strings.HasSuffix(t, "+xml"):
		return true
	}
	switch t {
	case "application/json", "application/javascript", "application/x-javascript", "application/ecmascript",
		"application/xml", "application/wasm", "application/x-ndjson", "application/ndjson", "application/jsonl",
		"application/yaml", "application/x-yaml", "application/toml", "application/sql", "application/graphql",
		"font/ttf", "font/otf", "application/vnd.ms-fontobject", "image/x-icon", "image/vnd.microsoft.icon", "image/bmp":
		return true
	}
	return false
}

// A writer's states: held while nothing has gone to the client and the
// choice is open, then plain or zipped for the rest of the answer.
const (
	held = iota
	plain
	zipped
)

type writer struct {
	http.ResponseWriter
	state  int
	code   int         // the status, once the handler fixed it; 0 before
	length int64       // the handler's Content-Length, -1 without one
	fixed  http.Header // the header as it was when the status was fixed, while held
	buf    []byte      // what the handler wrote while held: under MinSize
	zw     *gzip.Writer
}

// Unwrap lets http.ResponseController reach the connection (deadlines,
// full duplex); Flush and Hijack are the writer's own.
func (w *writer) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *writer) WriteHeader(code int) {
	switch {
	case w.state != held || code < 100 || code > 999:
		w.ResponseWriter.WriteHeader(code) // sent already, or no status at all: net/http's own words for it
	case w.code != 0:
		// a second one while the first is held: dropped, as net/http drops it
	case code < 200:
		w.ResponseWriter.WriteHeader(code) // informational: out now, the answer's own is still to come
	default:
		w.fix(code)
	}
}

// fix takes the status and the header as the handler has them now — the
// moment net/http would take them — and sends them if they settle the
// choice. Otherwise the answer is held, with a copy of that header, until
// its first MinSize bytes, a Flush or its end.
func (w *writer) fix(code int) {
	w.code = code
	h := w.Header()
	if code == http.StatusNoContent || code == http.StatusNotModified || code == http.StatusPartialContent ||
		h.Get("Content-Encoding") != "" || h.Get("Content-Range") != "" || noTransform(h) {
		w.send(false)
		return
	}
	ct, typed := h["Content-Type"]
	if typed && (len(ct) == 0 || !Compressible(ct[0])) {
		w.send(false)
		return
	}
	if cl := h.Get("Content-Length"); cl != "" {
		n, err := strconv.ParseInt(cl, 10, 64)
		if err != nil || n < MinSize {
			w.send(false)
			return
		}
		if w.length = n; typed {
			w.send(true)
			return
		}
	}
	w.fixed = h.Clone()
}

func noTransform(h http.Header) bool {
	for _, v := range h.Values("Cache-Control") {
		for _, d := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(d), "no-transform") {
				return true
			}
		}
	}
	return false
}

func (w *writer) Write(b []byte) (int, error) {
	if w.state == held && w.code == 0 {
		w.fix(http.StatusOK)
	}
	switch w.state {
	case plain:
		return w.ResponseWriter.Write(b)
	case zipped:
		return w.zw.Write(b)
	}
	w.buf = append(w.buf, b...)
	if len(w.buf) >= MinSize || (w.length >= MinSize && len(w.buf) >= sniffLen) {
		if err := w.settle(false); err != nil {
			return 0, err
		}
	}
	return len(b), nil
}

// settle ends the hold: the answer is compressed when its type compresses
// and it is long enough, and it was not flushed first (a live stream).
// Then what was held goes out.
func (w *writer) settle(flushed bool) error {
	ct, typed := "", false
	if v, ok := w.fixed["Content-Type"]; ok {
		ct, typed = v[0], true // not empty: fix sent that one plain
	} else if len(w.buf) > 0 {
		ct = http.DetectContentType(w.buf)
	}
	zip := !flushed && Compressible(ct) && (len(w.buf) >= MinSize || w.length >= MinSize)
	if zip && !typed {
		// what net/http would have sniffed from these bytes; with a
		// Content-Encoding it sniffs nothing
		w.fixed.Set("Content-Type", ct)
	}
	w.send(zip)
	buf := w.buf
	w.buf = nil
	if len(buf) == 0 {
		return nil
	}
	var err error
	if zip {
		_, err = w.zw.Write(buf)
	} else {
		_, err = w.ResponseWriter.Write(buf)
	}
	return err
}

// send writes the status and the header, plain or compressed. A held
// answer's header is the copy taken when the status was fixed: whatever the
// handler set since is put back after, where net/http reads its trailers.
func (w *writer) send(zip bool) {
	h := w.Header()
	var since http.Header
	if w.fixed != nil {
		since = h.Clone()
		clear(h)
		maps.Copy(h, w.fixed)
		w.fixed = nil
	}
	w.state = plain
	if zip {
		h.Del("Content-Length")
		h.Del("Accept-Ranges")
		h.Set("Content-Encoding", "gzip")
		varyOnEncoding(h)
		w.zw = writers.Get().(*gzip.Writer)
		w.zw.Reset(w.ResponseWriter)
		w.zw.Comment = padding()
		w.state = zipped
	}
	w.ResponseWriter.WriteHeader(w.code)
	if since != nil {
		clear(h)
		maps.Copy(h, since)
	}
}

func varyOnEncoding(h http.Header) {
	for _, v := range h.Values("Vary") {
		for _, t := range strings.Split(v, ",") {
			if t = strings.TrimSpace(t); t == "*" || strings.EqualFold(t, "Accept-Encoding") {
				return
			}
		}
	}
	h.Add("Vary", "Accept-Encoding")
}

// filler is what padding cuts from.
var filler = strings.Repeat("x", padMax)

// padding is the gzip header's comment for one answer: 1 to padMax bytes,
// the count drawn at random. A compressed answer's length depends on its
// content, so where one answer holds both a secret and something its
// requester chose, lengths observed on the wire can be made to tell the
// secret (BREACH). The filler adds a random amount to every length, so one
// observation tells nothing and thousands are needed per guess; the browser
// plane's rules — the session cookie is SameSite, a tile frame's request
// carries none — already leave another site only top-level navigations to
// make them with.
func padding() string {
	var b [1]byte
	_, _ = rand.Read(b[:]) // never fails
	return filler[:1+int(b[0])%padMax]
}

// FlushError sends what the handler wrote so far. An answer flushed while
// still held is a live stream: it goes out plain, now, header first.
func (w *writer) FlushError() error {
	if w.state == held {
		if w.code == 0 {
			w.fix(http.StatusOK) // a flush sends the header
		}
		if w.state == held {
			if err := w.settle(true); err != nil {
				return err
			}
		}
	}
	if w.state == zipped {
		if err := w.zw.Flush(); err != nil {
			return err
		}
	}
	return http.NewResponseController(w.ResponseWriter).Flush()
}

func (w *writer) Flush() { _ = w.FlushError() }

// Hijack hands the connection over. What the handler wrote before goes out
// plain first; a compressed answer can't be handed over half-way.
func (w *writer) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	switch {
	case w.state == zipped:
		return nil, nil, errors.New("httpgz: the answer is being compressed, its connection can't be taken over")
	case w.state == held && w.code != 0:
		if err := w.settle(true); err != nil {
			return nil, nil, err
		}
	}
	w.state = plain
	return http.NewResponseController(w.ResponseWriter).Hijack()
}

// end finishes the answer when the handler is done. An answer still held is
// short: it goes out plain, and net/http gives it its Content-Length as
// before. A handler that panicked leaves a compressed answer cut, never
// one that reads as whole.
func (w *writer) end(returned bool) {
	switch w.state {
	case held:
		if returned && w.code != 0 {
			_ = w.settle(false)
		}
	case zipped:
		if returned {
			_ = w.zw.Close()
		}
		w.zw.Reset(io.Discard)
		writers.Put(w.zw)
		w.zw = nil
	}
}
