package server

// calltile.go — xbind makes, for a signed-in person, the request a tile's
// own frame open in front of them would have made to that tile's API: a
// button on the tile's notification (D423, internal/push act.go). And, for a
// tile, a GET of its own API it asked for (FetchOwn: its notification's
// picture, internal/push picture.go). Nothing
// here decides who that request is from: the person's own login mints the
// frame token the tile's page would hold (frameTokenOf, as GET
// /api/xbin/frame-token), the token is read back as every frame's is, and
// the request takes the road every /api/<tile>/… request takes — the same
// admission, role, partition, deployment and identity headers. It never
// carries the person's own credential, or xbind's.

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
)

// TileCall is a request to tile's own API, as its frame makes it.
type TileCall struct {
	Tile   string
	Method string
	Path   string // /api/<tile>/…, canonical (util.TileAPIPath)
	Body   []byte // JSON; empty: none
	Limit  time.Duration
}

// CallTile makes c for p, a person in their own session who may open the
// tile, and answers its status — 0 when ctx or c.Limit ended first. The
// answer's body is read and dropped: until the tile ends it, or c.Limit.
func (s *Server) CallTile(ctx context.Context, p auth.Principal, c TileCall) (status int) {
	if p.Component != "" || p.Agent != "" || p.ReadOnly() || !p.CanReadTile(c.Tile) {
		return http.StatusForbidden
	}
	if _, ok := s.Reg.Component(c.Tile); !ok {
		return http.StatusNotFound
	}
	if isXbinAPI(c.Path) || !strings.HasPrefix(c.Path, "/api/") {
		return http.StatusForbidden
	}
	tok, code, _ := s.frameTokenOf(p, c.Tile, "")
	if code != 0 {
		return code
	}
	frame, ok := s.Auth.FramePrincipal(tok)
	if !ok || frame.Component != c.Tile {
		return http.StatusForbidden
	}
	lctx, cancel := context.WithTimeout(ctx, c.Limit)
	r, err := http.NewRequestWithContext(auth.WithPrincipal(lctx, frame), c.Method, "http://xbin"+c.Path, bytes.NewReader(c.Body))
	if err != nil {
		cancel()
		return http.StatusBadRequest
	}
	r.RequestURI = c.Path
	r.Header.Set("Accept", "application/json")
	if len(c.Body) > 0 {
		r.Header.Set("Content-Type", "application/json")
	}
	w := &statusOnly{h: http.Header{}, got: make(chan int, 1)}
	go func() {
		defer cancel()
		defer w.WriteHeader(http.StatusOK) // a handler that wrote nothing answered 200
		defer func() {                     // as a connection's own goroutine does
			if v := recover(); v != nil && v != http.ErrAbortHandler {
				slog.Error("a call xbind makes for a person panicked", "path", c.Path, "panic", v)
				w.WriteHeader(http.StatusBadGateway)
			}
		}()
		if s.admit(w, r, frame) {
			s.handleAPI(w, r)
		}
	}()
	select {
	case status = <-w.got:
	case <-lctx.Done(): // cut off — or over, its status waiting
		select {
		case status = <-w.got:
		default:
		}
	}
	if cut := ctx.Err() != nil || errors.Is(lctx.Err(), context.DeadlineExceeded); cut && status >= 500 {
		return 0 // xbind's own 502 for a call that was cut off
	}
	return status
}

// FetchOwn is GET path, one of p's own tile's API, as p — a tile's
// credential, for what it named itself (a notification's picture, D438): the
// answer's status, 0 when ctx ended first, and at most max bytes of its body.
// The request takes the road the tile's own call to it would.
func (s *Server) FetchOwn(ctx context.Context, p auth.Principal, path string, max int) (status int, body []byte) {
	if p.Component == "" || p.ReadOnly() {
		return http.StatusForbidden, nil
	}
	if _, ok := s.Reg.Component(p.Component); !ok {
		return http.StatusNotFound, nil
	}
	if isXbinAPI(path) || !strings.HasPrefix(path, "/api/") {
		return http.StatusForbidden, nil
	}
	rctx, cancel := context.WithCancel(ctx)
	r, err := http.NewRequestWithContext(auth.WithPrincipal(rctx, p), http.MethodGet, "http://xbin"+path, nil)
	if err != nil {
		cancel()
		return http.StatusBadRequest, nil
	}
	r.RequestURI = path
	w := &keepBody{h: http.Header{}, max: max, full: cancel}
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer cancel()
		defer func() { // as a connection's own goroutine does
			if v := recover(); v != nil && v != http.ErrAbortHandler {
				slog.Error("a call xbind makes for a tile panicked", "path", path, "panic", v)
				w.WriteHeader(http.StatusBadGateway)
			}
		}()
		if s.admit(w, r, p) {
			s.handleAPI(w, r)
		}
	}()
	select {
	case <-done:
		return w.take()
	case <-ctx.Done():
		if status, body = w.take(); len(body) < max {
			return 0, nil // it was still being said
		}
		return status, body
	}
}

// keepBody keeps an answer's status and the first max bytes of its body;
// with those it needs no more (full).
type keepBody struct {
	h    http.Header
	max  int
	full func()

	mu     sync.Mutex
	status int
	body   []byte
	taken  bool
}

func (w *keepBody) Header() http.Header { return w.h }
func (w *keepBody) WriteHeader(code int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.status == 0 && (code >= 200 || code == http.StatusSwitchingProtocols) {
		w.status = code
	}
}
func (w *keepBody) Write(b []byte) (int, error) {
	w.WriteHeader(http.StatusOK)
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.taken || len(w.body) >= w.max {
		return 0, http.ErrAbortHandler
	}
	n := min(len(b), w.max-len(w.body))
	if w.body = append(w.body, b[:n]...); len(w.body) >= w.max {
		w.full()
	}
	return len(b), nil
}
func (w *keepBody) Flush() {}

// take is what was kept; nothing is after it.
func (w *keepBody) take() (int, []byte) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.taken = true
	if w.status == 0 {
		w.status = http.StatusOK // a handler that wrote nothing answered 200
	}
	return w.status, w.body
}

// isXbinAPI: a path of xbind's own API, never a tile's.
func isXbinAPI(path string) bool { return path == "/api/xbin" || strings.HasPrefix(path, "/api/xbin/") }

// statusOnly keeps an answer's status and drops the rest.
type statusOnly struct {
	h    http.Header
	once sync.Once
	got  chan int
}

func (w *statusOnly) Header() http.Header { return w.h }
func (w *statusOnly) WriteHeader(code int) {
	if code < 200 && code != http.StatusSwitchingProtocols {
		return // informational: the answer follows
	}
	w.once.Do(func() { w.got <- code })
}
func (w *statusOnly) Write(b []byte) (int, error) { w.WriteHeader(http.StatusOK); return len(b), nil }
func (w *statusOnly) Flush()                      {}
