package server

// calltile.go — xbind makes, for a signed-in person, the request a tile's
// own frame open in front of them would have made to that tile's API: a
// button on the tile's notification (D423, internal/push act.go). Nothing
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
