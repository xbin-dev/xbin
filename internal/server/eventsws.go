package server

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gorilla/websocket"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
)

var eventsUpgrader = websocket.Upgrader{
	ReadBufferSize: 1024, WriteBufferSize: 4096,
	CheckOrigin: func(*http.Request) bool { return true }, // auth middleware ran
}

// eventsAsk is what a subscriber asked to be spared (docs/protocol/events.md
// §Lighter and fewer events): whole types of events, a session's pictures;
// and whether it is to be told of the reloads it missed (§Missed reloads).
type eventsAsk struct {
	skip  map[string]bool
	refs  bool
	marks bool
	since string // the mark it comes back with
}

func parseEventsAsk(q url.Values) eventsAsk {
	a := eventsAsk{refs: agent.AsksRefs(q), marks: q.Has("reloads"), since: q.Get("reloads")}
	for _, list := range q["skip"] {
		for t := range strings.SplitSeq(list, ",") {
			if t = strings.TrimSpace(t); t != "" {
				if a.skip == nil {
					a.skip = map[string]bool{}
				}
				a.skip[t] = true
			}
		}
	}
	return a
}

// filter is f less what the subscriber skips.
func (a eventsAsk) filter(f events.Filter) events.Filter {
	if a.skip == nil {
		return f
	}
	return func(e events.Event) bool { return !a.skip[e.Type] && (f == nil || f(e)) }
}

// marked is an event with the mark of its place among the reloads.
type marked struct {
	events.Event
	Mark string `json:"mark"`
}

// send writes e to the subscriber.
func (a eventsAsk) send(conn *websocket.Conn, e events.Event) error {
	if a.marks && e.Mark != "" {
		return conn.WriteJSON(marked{e, e.Mark})
	}
	if a.refs && e.Light != nil {
		if b := e.Light.Frame(); b != nil {
			return conn.WriteMessage(websocket.TextMessage, b)
		}
	}
	return conn.WriteJSON(e)
}

// dataFor is an event's data as p's socket gets it: its own, for the few
// that say something else to each (the notifications event's counts, as the
// surface p signed in on has them).
func dataFor(e events.Event, p auth.Principal) events.Event {
	if d, ok := e.Data.(interface{ DataFor(auth.Principal) any }); ok {
		e.Data = d.DataFor(p)
	}
	return e
}

// serveEventsWS streams hub events (JSON text frames) to one subscriber.
// Client → server frames are ignored except pings keeping the socket alive.
func serveEventsWS(w http.ResponseWriter, r *http.Request, hub *events.Hub, filter events.Filter) {
	p := auth.PrincipalOf(r)
	ask := parseEventsAsk(r.URL.Query())
	// before the handshake is answered: a client that is connected misses
	// nothing that is published from then on
	missed, now, ch, cancel := hub.SubscribeSince(ask.filter(filter), ask.since)
	defer cancel()
	conn, err := eventsUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}

	done := make(chan struct{})
	go func() { // drain reads to detect close
		defer close(done)
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()

	ping := time.NewTicker(30 * time.Second)
	defer ping.Stop()
	defer conn.Close()
	if ask.marks { // what it missed, then where it stands
		for _, e := range append(missed, events.Event{Type: "mark", Mark: now}) {
			conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := ask.send(conn, dataFor(e, p)); err != nil {
				return
			}
		}
	}
	for {
		select {
		case e, ok := <-ch:
			if !ok {
				return // evicted as slow client
			}
			conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := ask.send(conn, dataFor(e, p)); err != nil {
				return
			}
		case <-ping.C:
			conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		case <-done:
			return
		case <-r.Context().Done(): // the access it was opened with is over (stands.go)
			return
		}
	}
}
