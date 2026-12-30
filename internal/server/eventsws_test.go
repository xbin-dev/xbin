package server

import (
	"bufio"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/xbin-dev/xbin/internal/events"
)

// A page that comes back to /ws/events with the mark of the last reload it
// had gets those it missed as it gets any other, then where it stands; a
// client that doesn't ask gets every frame as it always was.
func TestEventsMissedReloads(t *testing.T) {
	hub := events.NewHub()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		serveEventsWS(w, r, hub, func(e events.Event) bool { return e.Component != "apps/secret" })
	}))
	defer srv.Close()
	open := func(q string) *websocket.Conn {
		t.Helper()
		c, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/ws/events"+q, nil)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	next := func(c *websocket.Conn) string {
		t.Helper()
		_, b, err := c.ReadMessage()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(b))
	}
	reload := func(tile string) { hub.Publish(events.Event{Type: "reload", Component: tile}) }
	markOf := func(frame string) string {
		t.Helper()
		_, m, ok := strings.Cut(frame, `"mark":"`)
		if !ok {
			t.Fatalf("no mark in %s", frame)
		}
		return strings.TrimSuffix(m, `"}`)
	}

	reload("apps/old")
	page := open("?images=ref&reloads=")
	first := next(page)
	if !strings.HasPrefix(first, `{"type":"mark","mark":"`) {
		t.Fatalf("its first frame is %s", first)
	}
	old := open("")
	defer old.Close()
	reload("apps/a")
	if got := next(page); got != `{"type":"reload","component":"apps/a","mark":"`+markOf(got)+`"}` {
		t.Errorf("a reload is %s", got)
	}
	hub.Publish(events.Event{Type: "build-ok", Component: "apps/a"})
	if got := next(page); got != `{"type":"build-ok","component":"apps/a"}` {
		t.Errorf("any other event is %s", got)
	}
	if got := next(old); got != `{"type":"reload","component":"apps/a"}` {
		t.Errorf("a client that doesn't ask gets %s", got)
	}
	page.Close()
	reload("apps/b")
	reload("apps/secret")
	reload("apps/b")
	page = open("?reloads=" + markOf(first))
	defer page.Close()
	for _, tile := range []string{"apps/a", "apps/b"} {
		if got := next(page); !strings.HasPrefix(got, `{"type":"reload","component":"`+tile+`","mark":"`) {
			t.Errorf("back again it gets %s, want %s's reload", got, tile)
		}
	}
	now := next(page)
	if !strings.HasPrefix(now, `{"type":"mark"`) || markOf(now) == markOf(first) {
		t.Errorf("then %s", now)
	}
	reload("apps/c")
	if got := next(page); !strings.Contains(got, "apps/c") {
		t.Errorf("then %s", got)
	}
}

// atHandshake does something as the handshake is about to be answered.
type atHandshake struct {
	http.ResponseWriter
	do func()
}

func (a atHandshake) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	a.do()
	return a.ResponseWriter.(http.Hijacker).Hijack()
}

// A client that is connected gets everything published from then on: it is
// subscribed before it is told that it is connected. A page that asked for
// what it shows once its socket was open could miss a change otherwise.
func TestEventsNoneMissedAtTheHandshake(t *testing.T) {
	hub := events.NewHub()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		serveEventsWS(atHandshake{w, func() { hub.Publish(events.Event{Type: "reload", Component: "apps/a"}) }}, r, hub, nil)
	}))
	defer srv.Close()
	c, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/ws/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second)) // only so that a miss fails, and doesn't hang
	if _, b, err := c.ReadMessage(); err != nil || !strings.Contains(string(b), "apps/a") {
		t.Errorf("what was published at its handshake: %q %v", b, err)
	}
}
