// gz.go — this backend's own JSON, compressed for a client that asks
// (D417). xbind compresses what it serves itself and passes a backend's
// answers on as they come (D303: it can't tell an answer from a stream), so
// a conversation's page crossed a phone's link at its full weight: most of
// it is the text of tool results, a quarter of it once compressed.
//
// The rules are D303's (xbind's internal/httpgz), and they are what makes
// this safe: WHOLE answers only. An answer is taken in full, compressed and
// sent, or it goes out as it is, byte for byte. It is compressed when all
// of these hold:
//
//   - the request names gzip in Accept-Encoding, and is no HEAD, no upgrade
//     (a terminal's socket) and no Range;
//   - the answer is application/json with a body, declares no length and no
//     encoding of its own (a sandbox's port, a file: passed on), and was
//     never flushed: a flush means its client is to have this now, so what
//     is held goes out plain and the rest after it (the event stream, a
//     followed log, a proxied page);
//   - the handler returned, 1 KiB to 8 MiB written, and it is smaller
//     compressed.
//
// A handler that panics has sent nothing. What all answers in hand take
// together is bounded (gzBudget): past it they go out as before. The gzip
// header carries a filler whose length follows from the answer under a key
// of this process, so a length seen on the wire tells no secret next to
// something its requester chose (httpgz.go padding).
//
// Who asks: a browser, the xbin app (its URL loading does), and a Go
// program by itself — net/http's Transport asks for gzip and hands its
// caller the plain bytes, so a partition reading the global instance
// (gwcall.go) or another tile's backend reads what it always read. A client
// that asks for nothing gets what it always got.
package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"hash/maphash"
	"io"
	"net"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

const (
	gzMin   = 1 << 10 // shorter: the frame costs about what is saved
	gzMax   = 8 << 20 // longer: as before, and never held whole
	gzLevel = 5
	gzPad   = 64
)

var (
	gzBudget int64        = 32 << 20 // what all answers in hand may take together…
	gzInHand atomic.Int64            // …and take now
	gzSlots  = make(chan struct{}, max(2, runtime.GOMAXPROCS(0)))
	gzPool   = sync.Pool{New: func() any { zw, _ := gzip.NewWriterLevel(io.Discard, gzLevel); return zw }}
	gzKey    = maphash.MakeSeed()
	gzFiller = strings.Repeat("x", gzPad)
)

// gzipped answers next's JSON compressed, under the rules above.
func gzipped(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead || r.Header.Get("Upgrade") != "" || r.Header.Get("Range") != "" || !takesGzip(r.Header) {
			next.ServeHTTP(w, r)
			return
		}
		g := &gzWriter{ResponseWriter: w}
		returned := false
		defer func() { g.end(returned) }() // (no recover: a panic is net/http's to report, and nothing was sent)
		next.ServeHTTP(g, r)
		returned = true
	})
}

// takesGzip: Accept-Encoding names gzip, not with q=0.
func takesGzip(h http.Header) bool {
	for _, v := range h.Values("Accept-Encoding") {
		for _, part := range strings.Split(v, ",") {
			name, params, _ := strings.Cut(part, ";")
			if !strings.EqualFold(strings.TrimSpace(name), "gzip") {
				continue
			}
			if k, q, ok := strings.Cut(strings.TrimSpace(params), "="); ok && strings.EqualFold(strings.TrimSpace(k), "q") {
				f, err := strconv.ParseFloat(strings.TrimSpace(q), 64)
				return err == nil && f > 0
			}
			return true
		}
	}
	return false
}

// gzWriter holds an answer until it is whole; plain: it goes out as it is.
type gzWriter struct {
	http.ResponseWriter
	code  int // the status, once the handler gave it
	plain bool
	buf   []byte
}

// Unwrap is for http.ResponseController (deadlines); Flush and Hijack are
// this writer's own.
func (g *gzWriter) Unwrap() http.ResponseWriter { return g.ResponseWriter }

func (g *gzWriter) WriteHeader(code int) {
	switch {
	case g.plain || code < 200:
		g.ResponseWriter.WriteHeader(code)
	case g.code == 0:
		g.code = code
		h := g.Header()
		ct, _, _ := strings.Cut(h.Get("Content-Type"), ";")
		if !strings.EqualFold(strings.TrimSpace(ct), "application/json") || code == http.StatusNoContent || code == http.StatusPartialContent || code == http.StatusNotModified ||
			h.Get("Content-Length") != "" || h.Get("Content-Encoding") != "" || h.Get("Transfer-Encoding") != "" {
			_ = g.pass()
		}
	}
}

func (g *gzWriter) Write(b []byte) (int, error) {
	if g.code == 0 && !g.plain {
		g.WriteHeader(http.StatusOK)
	}
	if !g.plain && (len(g.buf)+len(b) > gzMax || !g.grow(len(b))) {
		if err := g.pass(); err != nil {
			return 0, err
		}
	}
	if g.plain {
		return g.ResponseWriter.Write(b)
	}
	g.buf = append(g.buf, b...)
	return len(b), nil
}

// grow makes room for n more bytes, if the budget has it.
func (g *gzWriter) grow(n int) bool {
	need := len(g.buf) + n
	if need <= cap(g.buf) {
		return true
	}
	to := min(max(need, 2*cap(g.buf)), gzMax)
	if gzInHand.Add(int64(to-cap(g.buf))) > gzBudget {
		gzInHand.Add(int64(cap(g.buf) - to))
		return false
	}
	buf := make([]byte, len(g.buf), to)
	copy(buf, g.buf)
	g.buf = buf
	return true
}

// drop lets go of what is held.
func (g *gzWriter) drop() []byte {
	b := g.buf
	gzInHand.Add(-int64(cap(b)))
	g.buf = nil
	return b
}

// pass sends the answer as it is: its header, what was held, and every
// write from here on straight through.
func (g *gzWriter) pass() error {
	if g.plain {
		return nil
	}
	g.plain = true
	if g.code != 0 {
		g.ResponseWriter.WriteHeader(g.code)
	}
	if b := g.drop(); len(b) > 0 {
		_, err := g.ResponseWriter.Write(b)
		return err
	}
	return nil
}

func (g *gzWriter) FlushError() error {
	if g.code == 0 && !g.plain { // a flush sends the header
		g.WriteHeader(http.StatusOK)
	}
	if err := g.pass(); err != nil {
		return err
	}
	return http.NewResponseController(g.ResponseWriter).Flush()
}

func (g *gzWriter) Flush() { _ = g.FlushError() }

func (g *gzWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if err := g.pass(); err != nil {
		return nil, nil, err
	}
	return http.NewResponseController(g.ResponseWriter).Hijack()
}

// end sends an answer still held, the handler having returned: whole now.
func (g *gzWriter) end(returned bool) {
	if g.plain || !returned || g.code == 0 {
		g.drop()
		return
	}
	var z []byte
	if len(g.buf) >= gzMin {
		z = gzBytes(g.buf)
	}
	if z == nil {
		_ = g.pass()
		return
	}
	// what is in hand from here is the compressed answer, for as long as its client reads
	g.drop()
	gzInHand.Add(int64(cap(z)))
	defer gzInHand.Add(-int64(cap(z)))
	h := g.Header()
	h.Set("Content-Encoding", "gzip")
	h.Set("Content-Length", strconv.Itoa(len(z)))
	h.Add("Vary", "Accept-Encoding")
	g.plain = true
	g.ResponseWriter.WriteHeader(g.code)
	_, _ = g.ResponseWriter.Write(z)
}

// gzBytes is b as one gzip stream; nil when that is no smaller.
func gzBytes(b []byte) []byte {
	gzSlots <- struct{}{}
	defer func() { <-gzSlots }()
	var out bytes.Buffer
	out.Grow(len(b)/3 + 2*gzPad)
	zw := gzPool.Get().(*gzip.Writer)
	defer func() { zw.Reset(io.Discard); gzPool.Put(zw) }()
	zw.Reset(&out)
	zw.Comment = gzFiller[:1+maphash.Bytes(gzKey, b)%gzPad]
	if _, err := zw.Write(b); err != nil || zw.Close() != nil || out.Len() >= len(b) {
		return nil
	}
	return out.Bytes()
}
