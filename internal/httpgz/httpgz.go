// Package httpgz answers with gzip where the client asked for it (D303).
//
// Handler wraps a whole handler and compresses WHOLE answers only: an
// answer is taken in full, compressed and sent, or it passes through as it
// is, byte for byte. It is compressed when ALL of these hold:
//
//   - the request names gzip in Accept-Encoding (with a q above 0), is not
//     a HEAD, and carries neither Upgrade (a WebSocket) nor Range;
//   - the answer has a body (not 1xx, 204 or 304), is not a 206, and has no
//     Content-Range, no Content-Encoding or Transfer-Encoding of its own (a
//     backend that compresses is left alone) and no Cache-Control:
//     no-transform;
//   - its Content-Type is one that compresses (text, JSON, JavaScript, XML,
//     SVG, wasm…; never text/event-stream) — the type net/http would have
//     sniffed, when the handler set none;
//   - it is complete, MinSize to MaxSize long, and was never flushed.
//     Complete is one of two things: the handler declared a Content-Length
//     and wrote exactly that many bytes, or it declared none and returned;
//   - compressed, it is smaller.
//
// Everything else is sent as before, by net/http's own rules. That is the
// point of taking whole answers only. A flush means flush: the handler
// wants what it wrote with its client now, so the answer goes out as it is
// from there — an event feed, a followed log, a model's relayed answer, a
// long-poll, a handler that waits on its client; nothing a handler flushed
// is ever held back. A handler that writes less than it declared, or more,
// gets net/http's refusal and a cut connection, not a short answer that
// reads as whole; one that panics has sent nothing. xbind's reverse proxies
// flush by a rule of their own (package revproxy), whatever the backend meant:
// they say so up front (Pass), and a backend's answer is passed on as it is.
//
// What the client decodes is what it got before: the same status, header
// and bytes. On a compressed answer Content-Encoding is gzip, the
// Content-Length is the compressed length (absent when the answer has
// trailers), Accept-Ranges is gone (a Range request is answered
// uncompressed) and Vary gains Accept-Encoding. The ETag is the handler's
// own, unchanged: xbind's ETags name content, and clients hand them back
// (an If-None-Match, a file API's ifMatch), so the compressed and the
// plain answer share one.
//
// The header a handler fixed stays fixed: net/http takes an answer's header
// as it is at WriteHeader (or at the first Write), and so does this, though
// it sends it later — what a handler sets afterwards is a trailer at most,
// as before.
//
// A compressed answer is one gzip stream, made at once: no part of it is
// ever sent before the rest exists, so nothing of it can be measured apart
// on the wire, and its gzip header carries a filler whose length follows
// from its content under a key of this process (see padding). What all
// answers in hand take together is bounded (budget): past it, answers go
// out as before. A compressor is held only while it compresses, never
// while a client reads: at most cap(slots) of them work at once.
package httpgz

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"hash/maphash"
	"io"
	"maps"
	"net"
	"net/http"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

// MinSize is the shortest answer compressed: under it the gzip frame costs
// about what the compression saves, and the answer fits a packet either way.
const MinSize = 1024

// MaxSize is the longest answer compressed, and so the most that is held
// of one answer before it is sent. A longer one streams as before.
const MaxSize = 8 << 20

// Level is the compression level: on the modules xbind serves,
// compress/flate's 5 makes them 3.0 times smaller at 120 MB/s a core, its 9
// 3.1 times at 36.
const Level = 5

// padMax bounds the filler's length (see padding).
const padMax = 64

var writers = sync.Pool{New: func() any {
	zw, _ := gzip.NewWriterLevel(io.Discard, Level) // Level is valid: no error
	return zw
}}

// slots bounds how many answers are compressed at once, and with it the
// memory compressors take (about 1 MiB each): compressing is CPU work of
// milliseconds, so more at once than cores would only add memory.
var slots = make(chan struct{}, max(4, runtime.GOMAXPROCS(0)))

// budget bounds what all answers in hand take together — held while their
// handlers write, and compressed while their clients read — and inHand is
// that sum now. An answer that would pass the budget goes out as it is, as
// before: clients that stop reading can pin this much through here and no
// more, however many they are.
var (
	budget int64 = 64 << 20
	inHand atomic.Int64
)

// Handler answers next's answers compressed, under the package's rules.
// skip, when set, names requests to leave alone whatever they ask for.
func Handler(next http.Handler, skip func(*http.Request) bool) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if !asks(r) || (skip != nil && skip(r)) {
			next.ServeHTTP(rw, r)
			return
		}
		w := &writer{ResponseWriter: rw, ctx: r.Context(), length: -1}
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
				if f, err := strconv.ParseFloat(strings.TrimSpace(q), 64); err != nil || !(f > 0) {
					return false // 0, junk, NaN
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
// answer may still be compressed; passed once it goes out as it is, every
// further write straight through; done once it went out compressed.
const (
	held = iota
	passed
	done
)

type writer struct {
	http.ResponseWriter
	ctx    context.Context
	state  int
	plain  bool        // Pass was called: never held
	code   int         // the status, once the handler fixed it; 0 before
	length int64       // the handler's Content-Length, -1 without one
	fixed  http.Header // the header as it was when the status was fixed, while held
	buf    []byte      // what the handler wrote while held: at most MaxSize
	taken  int64       // this answer's part of inHand
}

// Pass says the answer about to be written through w goes out as it is: it
// is not held, whatever its headers say. xbind's reverse proxies call it —
// they flush what they copy by a rule of their own (package revproxy), so what a
// backend answers would be held or not by when it came. It reaches
// through wrappers that have Unwrap, and does nothing where no Handler is.
func Pass(w http.ResponseWriter) {
	for {
		switch t := w.(type) {
		case *writer:
			t.plain = true
			if t.state == held && t.code != 0 {
				_ = t.pass()
			}
			return
		case interface{ Unwrap() http.ResponseWriter }:
			w = t.Unwrap()
		default:
			return
		}
	}
}

// take adds n bytes to what this answer has in hand, if the budget allows.
func (w *writer) take(n int64) bool {
	if n > 0 && inHand.Add(n) > budget {
		inHand.Add(-n)
		return false
	}
	w.taken += n
	return true
}

// give returns all this answer took.
func (w *writer) give() {
	inHand.Add(-w.taken)
	w.taken = 0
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
// moment net/http would take them. An answer they rule out goes out as it
// is, from here on. Any other is held, with a copy of that header, until it
// is complete, flushed, or too long.
func (w *writer) fix(code int) {
	w.code = code
	h := w.Header()
	if w.plain || code == http.StatusNoContent || code == http.StatusNotModified || code == http.StatusPartialContent ||
		h.Get("Content-Encoding") != "" || h.Get("Content-Range") != "" || noTransform(h) ||
		h.Get("Transfer-Encoding") != "" { // net/http sniffs no type for it, and frames it its own way
		w.send(nil)
		return
	}
	if ct, typed := h["Content-Type"]; typed && (len(ct) == 0 || !Compressible(ct[0])) {
		w.send(nil)
		return
	}
	if cl := h.Get("Content-Length"); cl != "" {
		n, err := strconv.ParseInt(cl, 10, 64)
		if err != nil || n < MinSize || n > MaxSize {
			w.send(nil)
			return
		}
		w.length = n // no room is made for it yet: a declaration costs nothing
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
	case passed:
		return w.ResponseWriter.Write(b)
	case done:
		if len(b) == 0 {
			return 0, nil
		}
		return 0, http.ErrContentLength // it wrote all it declared, and that went out
	}
	n := int64(len(w.buf)) + int64(len(b))
	if n > MaxSize || (w.length >= 0 && n > w.length) {
		// longer than is held, or than it declared: as it is — what is
		// held, then this, and net/http's word on a length overrun
		if err := w.pass(); err != nil {
			return 0, err
		}
		return w.ResponseWriter.Write(b)
	}
	if room := int64(cap(w.buf)); n > room {
		// more room: for all of a declared answer at once, else doubling —
		// if the budget has it; if not, the answer goes out as it is
		grown := min(max(n, 2*room, 4096), MaxSize)
		if w.length >= 0 {
			grown = w.length
		}
		if !w.take(grown - room) {
			if err := w.pass(); err != nil {
				return 0, err
			}
			return w.ResponseWriter.Write(b)
		}
		buf := make([]byte, len(w.buf), grown)
		copy(buf, w.buf)
		w.buf = buf
	}
	w.buf = append(w.buf, b...)
	if n == w.length {
		w.finish() // all of a declared answer: it goes out now, whatever the handler does next
	}
	return len(b), nil
}

// pass ends the hold with the answer as it is: its header, what was held,
// and from here on every write straight through.
func (w *writer) pass() error {
	buf := w.buf
	w.buf = nil
	defer w.give()
	w.send(nil)
	if len(buf) == 0 {
		return nil
	}
	_, err := w.ResponseWriter.Write(buf)
	return err
}

// finish ends the hold with all of the answer in hand: compressed when the
// rules allow and it comes out smaller, else as it is (a body shorter than
// it declared goes out under that declaration: net/http cuts it).
func (w *writer) finish() {
	buf := w.buf
	w.buf = nil
	defer w.give()
	ct, typed := "", false
	if v, ok := w.fixed["Content-Type"]; ok {
		ct, typed = v[0], true // not empty: fix passed that one
	} else if len(buf) > 0 {
		ct = http.DetectContentType(buf)
	}
	var z []byte
	if len(buf) >= MinSize && Compressible(ct) && (w.length < 0 || int64(len(buf)) == w.length) {
		z = compress(w.ctx, buf)
	}
	if z == nil {
		w.send(nil)
		if len(buf) > 0 {
			_, _ = w.ResponseWriter.Write(buf)
		}
		return
	}
	if !typed {
		// what net/http would have sniffed from these bytes; with a
		// Content-Encoding it sniffs nothing
		w.fixed.Set("Content-Type", ct)
	}
	// from here the compressed answer is what is in hand, for as long as
	// the client takes to read it
	buf = nil
	inHand.Add(int64(cap(z)) - w.taken)
	w.taken = int64(cap(z))
	w.send(z)
	_, _ = w.ResponseWriter.Write(z)
}

// compress is b as one gzip stream, or nil when that is no smaller than b
// (or the client went away while it waited its turn).
func compress(ctx context.Context, b []byte) []byte {
	if ctx.Err() != nil {
		return nil // nobody is there to read it
	}
	select {
	case slots <- struct{}{}:
	case <-ctx.Done():
		return nil
	}
	defer func() { <-slots }()
	var out bytes.Buffer
	out.Grow(len(b)/3 + 2*padMax)
	zw := writers.Get().(*gzip.Writer)
	zw.Reset(&out)
	zw.Comment = padding(b)
	_, err := zw.Write(b)
	if cerr := zw.Close(); err == nil {
		err = cerr
	}
	zw.Reset(io.Discard)
	writers.Put(zw)
	if err != nil || out.Len() >= len(b) {
		return nil
	}
	if z := out.Bytes(); cap(z)-len(z) <= len(z)/8 {
		return z
	}
	return bytes.Clone(out.Bytes()) // not the buffer's spare room with it, while a client reads
}

// send writes the status and the header: the answer's own, or, given z,
// those of z as its compressed form. A held answer's header is the copy
// taken when the status was fixed: whatever the handler did to its header
// since is done again after, on top of what was sent — where net/http
// reads its trailers.
func (w *writer) send(z []byte) {
	h := w.Header()
	fixed := w.fixed
	var since http.Header
	if fixed != nil {
		since = h.Clone()
		clear(h)
		maps.Copy(h, fixed.Clone())
		w.fixed = nil
	}
	w.state = passed
	if z != nil {
		h.Del("Accept-Ranges")
		h.Set("Content-Encoding", "gzip")
		varyOnEncoding(h)
		if trailers(h, since) {
			h.Del("Content-Length") // net/http sends trailers on a chunked answer only
		} else {
			h.Set("Content-Length", strconv.Itoa(len(z)))
		}
		w.state = done
	}
	w.ResponseWriter.WriteHeader(w.code)
	for k, v := range since {
		if !slices.Equal(v, fixed[k]) {
			h[k] = v
		}
	}
	for k := range fixed {
		if _, kept := since[k]; !kept {
			delete(h, k)
		}
	}
}

// trailers reports whether the answer has any: declared in its header, or
// set by now under net/http's trailer prefix.
func trailers(h, since http.Header) bool {
	if _, ok := h["Trailer"]; ok {
		return true
	}
	for k := range since {
		if strings.HasPrefix(k, http.TrailerPrefix) {
			return true
		}
	}
	return false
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

// filler is what padding cuts from; fillerKey is this process's key to it.
var (
	filler    = strings.Repeat("x", padMax)
	fillerKey = maphash.MakeSeed()
)

// padding is the gzip header's comment for the answer b: 1 to padMax bytes,
// the count told by b's content under a key drawn when the process started.
// A compressed answer's length depends on its content, so where one answer
// holds both a secret and something its requester chose, lengths observed
// on the wire can be made to tell the secret (BREACH): a guess that matches
// compresses a byte or two shorter. The filler moves every answer's length
// by an amount an observer can't compute, and that differs from one guess
// to the next, so a shorter answer is no sign of a better guess. It is the
// same for the same answer, so asking again takes nothing off it (a filler
// drawn anew each time falls to the shortest of a few hundred tries). It
// is a hurdle, not the defence: an attacker who can vary another part of
// the answer, one that leaves the lengths alone, sees new fillers and can
// take the shortest again. What keeps another site from asking at all is
// the browser plane's own rules — the session cookie is SameSite, a tile
// frame's request carries none, a document's frame token is minted for
// each load — and no stream is ever compressed.
func padding(b []byte) string {
	return filler[:1+maphash.Bytes(fillerKey, b)%padMax]
}

// FlushError sends what the handler wrote so far. A flush means flush: an
// answer still held goes out as it is, now, header first, and stays plain —
// the handler wants its client to have this before the rest exists.
func (w *writer) FlushError() error {
	if w.state == held {
		if w.code == 0 {
			w.fix(http.StatusOK) // a flush sends the header
		}
		if w.state == held {
			if err := w.pass(); err != nil {
				return err
			}
		}
	}
	return http.NewResponseController(w.ResponseWriter).Flush()
}

func (w *writer) Flush() { _ = w.FlushError() }

// Hijack hands the connection over. What the handler wrote before goes out
// as it is first.
func (w *writer) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if w.state == held && w.code != 0 {
		if err := w.pass(); err != nil {
			return nil, nil, err
		}
	}
	if w.state == held {
		w.state = passed
	}
	return http.NewResponseController(w.ResponseWriter).Hijack()
}

// end finishes the answer when the handler is done: an answer still held is
// complete now, if the handler returned. One that panicked has sent
// nothing, and sends nothing.
func (w *writer) end(returned bool) {
	defer w.give()
	if w.state == held && returned && w.code != 0 {
		w.finish()
	}
}
