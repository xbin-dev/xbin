package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/term"
	"github.com/xbin-dev/xbin/internal/users"
)

// askOften makes xbind ask a running request again every few milliseconds.
func askOften(t *testing.T) {
	was := standsEvery
	standsEvery = 10 * time.Millisecond
	t.Cleanup(func() { standsEvery = was })
}

// closes waits until the server closes c.
func closes(c *websocket.Conn) bool {
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	for {
		if _, _, err := c.ReadMessage(); err != nil {
			ne, timeout := err.(interface{ Timeout() bool })
			return !timeout || !ne.Timeout()
		}
	}
}

// An open socket ends when what it was opened with is over: its person signed
// out everywhere, lost the tile, was disabled; the session whose page it is
// ended; the owner token was rotated. Until then it stays, however old the
// token it was opened with. Tried on the event socket and on a socket to a
// tile's own backend.
func TestAnOpenSocketEndsWithItsAccess(t *testing.T) {
	askOften(t)
	for _, tc := range []struct {
		name string
		who  func(w *depWS) (q string, h http.Header) // the credential: a query, a header
		over func(t *testing.T, w *depWS)
	}{
		{"wes' page, he lost the tile", page("wes"), levels("wes", map[string]string{})},
		{"wes' page, signed out everywhere", page("wes"), func(t *testing.T, w *depWS) { w.a.DropUserSessions("wes") }},
		{"wes himself, signed out everywhere", login("wes"), func(t *testing.T, w *depWS) { w.a.DropUserSessions("wes") }},
		{"wes himself, disabled", login("wes"), func(t *testing.T, w *depWS) {
			u, _ := w.st.Get("wes")
			u.Disabled = true
			if _, err := w.st.Upsert(*u, ""); err != nil {
				t.Fatal(err)
			}
		}},
		{"the root token's page, the token rotated", page(""), func(t *testing.T, w *depWS) {
			if _, err := w.a.RotateOwnerToken(); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		for _, path := range []string{"/ws/events", "/api/apps/a/ws"} {
			t.Run(tc.name+" on "+path, func(t *testing.T) {
				w, base := socketWS(t)
				q, h := tc.who(w)
				c := dialWS(t, base+path+q, h)
				time.Sleep(15 * standsEvery) // asked again and again, and it stays
				if err := c.WriteMessage(websocket.TextMessage, []byte("hi")); err != nil {
					t.Fatalf("ended while its access stands: %v", err)
				}
				if path != "/ws/events" {
					if _, b, err := c.ReadMessage(); err != nil || string(b) != "hi" {
						t.Fatalf("ended while its access stands: %q %v", b, err)
					}
				}
				tc.over(t, w)
				if !closes(c) {
					t.Fatal("still open")
				}
			})
		}
	}
}

// A session's page and its token: both sockets end with the session.
func TestAnOpenSocketEndsWithItsSession(t *testing.T) {
	askOften(t)
	w, base := socketWS(t)
	tok := w.a.MintTerminal("apps/a", "tia")
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Authorization", "Bearer "+tok)
	p, _ := w.a.FromRequest(r)
	mine := dialWS(t, base+"/ws/events", http.Header{"Authorization": {"Bearer " + tok}})
	its := dialWS(t, base+"/api/apps/a/ws?frame="+url.QueryEscape(w.a.MintFrameTokenFor(p, "apps/a", time.Minute)), nil)
	time.Sleep(15 * standsEvery)
	if err := its.WriteMessage(websocket.TextMessage, []byte("hi")); err != nil {
		t.Fatal(err)
	}
	w.a.RevokeTerminal(tok)
	if !closes(mine) || !closes(its) {
		t.Fatal("a socket outlived its session")
	}
}

// A person at a tile's API with their own sign-in (the app does that) stays
// while they may use the tile; the shell's own socket whatever they lose.
func TestAnOpenSocketOfAPersonAsksTheTile(t *testing.T) {
	askOften(t)
	w, base := socketWS(t)
	_, h := login("wes")(w)
	tile, shell := dialWS(t, base+"/api/apps/a/ws", h), dialWS(t, base+"/ws/events", h)
	levels("wes", map[string]string{"apps/b": users.LevelRead})(t, w)
	if !closes(tile) {
		t.Fatal("still open on a tile they lost")
	}
	w.s.Hub.Publish(events.Event{Type: "reload", Component: "apps/b"})
	_ = shell.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, b, err := shell.ReadMessage(); err != nil || !strings.Contains(string(b), "apps/b") {
		t.Fatalf("the shell's socket: %s %v", b, err)
	}
}

// Somebody at a terminal: the socket closes when they sign out everywhere or
// lose the level attaching again would ask for. The session runs on: it is
// theirs to end, and to come back to if the level comes back.
func TestAnOpenTerminalSocketEndsWithItsAccess(t *testing.T) {
	askOften(t)
	_, s := impServer(t)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "apps", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := term.NewManager(root, nil)
	m.Tokens = &recTokens{a: s.Auth}
	closed := make(chan string, 4)
	m.OnChange = func(op, _, id, _ string) {
		if op == "close" {
			closed <- id
		}
	}
	s.Term, s.Hub = m, events.NewHub()
	carolHas := func(level string) {
		t.Helper()
		u := users.User{ID: "carol", Role: users.RoleUser, TermAPI: true, Tiles: map[string]string{"apps/x": level}}
		if _, err := s.Auth.Users.Upsert(u, "pw-carol-1"); err != nil {
			t.Fatal(err)
		}
	}
	carolHas(users.LevelTerminal)
	srv := httptest.NewServer(s.authedTerminal(http.HandlerFunc(m.ServeWS))) // the route's own chain (the fixture's was made before the manager)
	defer srv.Close()
	base := "ws" + strings.TrimPrefix(srv.URL, "http")
	signIn := func() http.Header {
		return http.Header{"Cookie": {auth.CookieName + "=" + s.Auth.NewSession("carol", "127.0.0.1")}}
	}
	first := dialWS(t, base+"/ws/term?cwd=apps/x", signIn())
	if len(m.List()) != 1 {
		t.Fatalf("sessions: %v", m.List())
	}
	id := m.List()[0]["id"].(string)
	time.Sleep(15 * standsEvery)
	second := dialWS(t, base+"/ws/term?session="+id, signIn())
	if first.WriteMessage(websocket.BinaryMessage, []byte("\n")) != nil {
		t.Fatal("ended while her access stands")
	}
	carolHas(users.LevelRead)
	if !closes(first) || !closes(second) {
		t.Fatal("she still sits at a terminal she couldn't attach to")
	}
	if len(m.List()) != 1 {
		t.Fatal("the session ended with its sockets")
	}
	carolHas(users.LevelTerminal)
	again := dialWS(t, base+"/ws/term?session="+id, signIn())
	s.Auth.DropUserSessions("carol")
	if !closes(again) {
		t.Fatal("she still sits there, signed out everywhere")
	}
	m.Kill(id)
	select {
	case <-closed:
	case <-time.After(8 * time.Second):
		t.Fatal("the session did not end")
	}
}

// ---- fixtures ----

// socketWS is a deployment workspace over HTTP whose tiles' backends echo.
func socketWS(t *testing.T) (w *depWS, base string) {
	t.Helper()
	w = newDepWS(t, TileAssetsLegacy)
	w.s.Hub = events.NewHub()
	up := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	w.s.ComponentAPI = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		c, err := up.Upgrade(rw, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		// (what the proxy's ReverseProxy does with a request's context: it closes the backend's side)
		go func() { <-r.Context().Done(); c.Close() }()
		for {
			k, b, err := c.ReadMessage()
			if err != nil || c.WriteMessage(k, b) != nil {
				return
			}
		}
	})
	w.h = w.s.Handler()
	srv := httptest.NewServer(w.h)
	t.Cleanup(srv.Close)
	return w, "ws" + strings.TrimPrefix(srv.URL, "http")
}

func dialWS(t *testing.T, u string, h http.Header) *websocket.Conn {
	t.Helper()
	c, res, err := websocket.DefaultDialer.Dial(u, h)
	if err != nil {
		t.Fatalf("%s: %v (%v)", u, err, res)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// page is apps/a's page that uid opened, by a token that is over in a moment:
// a socket lasts longer than the token it was opened with.
func page(uid string) func(w *depWS) (string, http.Header) {
	return func(w *depWS) (string, http.Header) {
		return "?frame=" + url.QueryEscape(w.a.MintFrameTokenFor(w.signedIn(uid), "apps/a", 2*time.Second)), nil
	}
}

func login(uid string) func(w *depWS) (string, http.Header) {
	return func(w *depWS) (string, http.Header) {
		return "", http.Header{"Cookie": {auth.CookieName + "=" + w.a.NewSession(uid, "127.0.0.1")}}
	}
}

func levels(uid string, tiles map[string]string) func(t *testing.T, w *depWS) {
	return func(t *testing.T, w *depWS) {
		t.Helper()
		u, _ := w.st.Get(uid)
		u.Tiles = tiles
		if _, err := w.st.Upsert(*u, ""); err != nil {
			t.Fatal(err)
		}
	}
}
