package server

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/util"
)

// stands.go — what a request was let in on, asked again while it runs. A
// credential is checked when a request arrives, and most are over before
// anything can change. A socket isn't: one opened by a page, a shell or a
// terminal window went on after its person signed out everywhere, lost the
// tile or was disabled. So each request runs under a context that ends when
// the credential it came with doesn't stand any more, asked every
// standsEvery; the proxy, the event socket and a terminal's socket end with
// it. (A workspace agent's calls have their own: delegateStill.)

// standsEvery is how often a request that runs on is asked again (a test's
// is shorter).
var standsEvery = time.Minute

// whileItStands is r as p's, under that context; done releases it when the
// request is over.
func (s *Server) whileItStands(r *http.Request, p auth.Principal) (_ *http.Request, done func()) {
	ctx, cancel := context.WithCancel(auth.WithPrincipal(r.Context(), p))
	var ask func()
	ask = func() {
		if ctx.Err() != nil {
			return
		}
		if !s.stands(r, p) {
			slog.Info("ended: the access it was let in on is over", "path", r.URL.Path, "who", p.From())
			cancel()
			return
		}
		time.AfterFunc(standsEvery, ask)
	}
	first := time.AfterFunc(standsEvery, ask)
	return r.WithContext(ctx), func() { first.Stop(); cancel() }
}

// serveWhileItStands is next, serving r as p's under that context.
func (s *Server) serveWhileItStands(next http.Handler, w http.ResponseWriter, r *http.Request, p auth.Principal) {
	r, done := s.whileItStands(r, p)
	defer done()
	next.ServeHTTP(w, r)
}

// stands: p's credential lives, and its person may still do what r is about:
// open the tile whose page asks (stillOpens), use the tile whose API they
// ask themselves, sit at the terminal of the tile the socket is on.
func (s *Server) stands(r *http.Request, p auth.Principal) bool {
	now, ok := s.Auth.Still(p)
	switch {
	case !ok:
		return false
	case s.Auth.NoAuth() || now.UserID == "" || now.Agent != "":
		return true
	case now.Component != "":
		return now.Via != "frame" || s.stillOpens(now, now.Component)
	case strings.HasPrefix(r.URL.Path, "/ws/term"):
		return s.Term == nil || s.Term.StillAt(r.URL.Query(), now)
	}
	if rest, ok := strings.CutPrefix(r.URL.Path, "/api/"); ok && !isXbinAPI(r.URL.Path) {
		if c, _, ok := s.Reg.Resolve(rest); ok {
			return isChrome(c.Path) || now.CanReadTile(c.Path)
		}
	}
	return true
}

// levelPath is the path whose level decides on comp: the registered tile it
// is or lies in (an xbin.window sub-path is its tile's), comp itself while
// nothing is registered there (a tile just written).
func (s *Server) levelPath(comp string) string {
	if c, _, ok := s.Reg.Resolve(comp); ok {
		return c.Path
	}
	return util.CanonPath(comp)
}

// stillOpens reports whether the person behind one of comp's own principals
// may open comp now — what their own login is asked when it does. The shell
// (isChrome) is every signed-in person's, whatever their levels. Without a
// person (the root token's) nothing is asked.
func (s *Server) stillOpens(p auth.Principal, comp string) bool {
	tile := s.levelPath(comp)
	return p.UserID == "" || isChrome(tile) || p.Access != nil && p.Access.CanReadTile(tile)
}
