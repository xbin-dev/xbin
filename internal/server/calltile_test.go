package server

import (
	"context"
	"io"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/users"
)

// covers D423 — CallTile: the request a press of a notification's
// button makes is the tile's own frame's, of the primary deployment
// whichever it is, bound to the person's login — and is made for nobody but
// a person in their own session who may open the tile, to nothing but a
// tile's API. A call that is cut off, a handler that panics and one that
// streams answer as they should.
func TestCallTile(t *testing.T) {
	w := newDepWS(t, TileAssetsLegacy)
	var mu sync.Mutex
	var got []auth.Principal
	var bodies []string
	w.s.ComponentAPI = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		got, bodies = append(got, auth.PrincipalOf(r)), append(bodies, r.Method+" "+r.URL.RequestURI()+" "+string(b))
		mu.Unlock()
		switch r.URL.Path {
		case "/api/apps/a/hang":
			<-r.Context().Done()
			rw.WriteHeader(http.StatusBadGateway)
		case "/api/apps/a/panic":
			panic("the tile proxy")
		case "/api/apps/a/stream":
			rw.WriteHeader(http.StatusAccepted)
			<-r.Context().Done()
		case "/api/apps/a/early":
			rw.WriteHeader(http.StatusEarlyHints)
			rw.WriteHeader(http.StatusConflict)
		}
	})
	sess := w.a.NewSession("wes", "127.0.0.1")
	r, _ := http.NewRequest("GET", "http://x/", nil)
	r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: sess})
	wes, ok := w.a.FromRequest(r)
	if !ok {
		t.Fatal("wes's session")
	}
	call := func(p auth.Principal, path string, limit time.Duration) int {
		return w.s.CallTile(context.Background(), p, TileCall{Tile: "apps/a", Method: "PUT", Path: path, Body: []byte(`{"a":1}`), Limit: limit})
	}
	if st := call(wes, "/api/apps/a/x%20y?q=1", time.Minute); st != 200 {
		t.Fatalf("status %d", st)
	}
	p := got[0]
	if p.Component != "apps/a" || p.Via != "frame" || p.UserID != "wes" || p.Gen != wes.Gen || p.Deployment != "" || p.Owner || p.IsAdmin() || p.Impersonator != "" ||
		bodies[0] != `PUT /api/apps/a/x%20y?q=1 {"a":1}` {
		t.Fatalf("as %+v: %s", p, bodies[0])
	}
	// the primary, when it isn't main
	w.pol.recs["apps/a"].primary = "dev"
	if st := call(wes, "/api/apps/a/x", time.Minute); st != 200 || got[1].Deployment != "dev" {
		t.Fatalf("a dev primary: %d %+v", st, got[1])
	}
	w.pol.recs["apps/a"].primary = "main"
	// an admin presses as the tile's frame too: nothing of their own reach
	ada := auth.Principal{UserID: "ada", Via: "session", User: &users.User{ID: "ada", Role: users.RoleAdmin}}
	if st := call(ada, "/api/apps/a/x", time.Minute); st != 200 || got[2].Component != "apps/a" || got[2].Owner || got[2].User != nil {
		t.Fatalf("an admin: %d %+v", st, got[2])
	}
	n := len(got)

	frame := wes
	frame.Component, frame.Via = "apps/a", "frame"
	view, preview, agent := wes, wes, wes
	view.Impersonator, preview.Impersonator, agent.Agent = "ada", auth.PreviewViewer, "xbin/wsagent"
	for name, p := range map[string]auth.Principal{"a tile's credential": frame, "view-as": view, "a preview": preview, "their workspace agent": agent, "nobody": {}} {
		if st := call(p, "/api/apps/a/x", time.Minute); st != 403 {
			t.Errorf("%s: %d", name, st)
		}
	}
	for _, path := range []string{"/api/xbin/whoami", "/api/xbin", "/c/apps/a/", "http://evil.example/x"} {
		if st := call(wes, path, time.Minute); st != 403 {
			t.Errorf("%s: %d", path, st)
		}
	}
	if st := w.s.CallTile(context.Background(), wes, TileCall{Tile: "apps/ghost", Method: "POST", Path: "/api/apps/ghost/x", Limit: time.Minute}); st != 403 && st != 404 {
		t.Errorf("no such tile: %d", st)
	}
	if len(got) != n {
		t.Fatalf("a refused call was made: %+v", got[n:])
	}

	for path, want := range map[string]int{"/api/apps/a/panic": 502, "/api/apps/a/stream": 202, "/api/apps/a/early": 409} {
		if st := call(wes, path, time.Minute); st != want {
			t.Errorf("%s: %d, want %d", path, st, want)
		}
	}
	if st := call(wes, "/api/apps/a/hang", 20*time.Millisecond); st != 0 {
		t.Errorf("cut off by its limit: %d", st)
	}
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if st := w.s.CallTile(ctx, wes, TileCall{Tile: "apps/a", Method: "POST", Path: "/api/apps/a/hang", Limit: time.Minute}); st != 0 {
		t.Errorf("cut off by xbind stopping: %d", st)
	}
}
