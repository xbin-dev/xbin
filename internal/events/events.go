// Package events is the fan-out hub behind /ws/events: live-reload
// notifications, build status, component logs, and (phase 4) bus messages.
// Wire format is documented in docs/protocol.md.
package events

import (
	"bytes"
	"encoding/json"
	"sync"
)

// Event is one message on the hub. JSON-encoded on the wire.
type Event struct {
	Type      string `json:"type"`                // reload|build-start|build-error|build-ok|backend|log|bus|grants|status|pr|users|term|session|branding|native|deployments|prefs|policies|limits
	Component string `json:"component,omitempty"` // workspace-relative path; always the bare tile path, never "<tile>+<name>"
	Text      string `json:"text,omitempty"`      // human text (compiler output, log line)
	Topic     string `json:"topic,omitempty"`     // bus: resource-qualified topic "res:scope/name/topic"
	// Deployment names the deployment whose data namespace a bus event
	// belongs to, set only when it isn't main (the name rule). Every other
	// type leaves it empty: the primary's events keep today's bytes, and a
	// non-primary deployment's activity rides the "deployments" type, which
	// names it in Data.
	Deployment string `json:"deployment,omitempty"`
	// Partition names the user partition ("user:<id>") of a partitioned
	// tile an event belongs to: a bus event in that partition's namespace,
	// or that partition's status, runner or partitions event. Such an event
	// reaches only that partition's principals and its person's own
	// sockets — admins get no blanket pass (plans/partitions/02 §9). A bus
	// event on a partitioned scope's own (not shared) bus is stamped
	// "global" when the global instance published it, and reaches only
	// subscribers acting in global there (04 §2). Empty for everything
	// else — every event of a tile that isn't partitioned, and the global
	// instance's other events: today's bytes.
	Partition string `json:"partition,omitempty"`
	Data      any    `json:"data,omitempty"` // bus payload / structured extras

	// Light is the event as a subscriber that asked for less gets it
	// (/ws/events?images=ref: a session's event, its pictures by
	// reference); nil: there is nothing less to send.
	Light *Light `json:"-"`

	// Mark names a reload's place among all of them, for a subscriber that
	// asked to be told what it missed (reloads.go); "" for every other event.
	Mark string `json:"-"`
}

// Light is an event's lighter form: made and encoded once, when the first
// subscriber wants it, for all of them.
type Light struct {
	Make func() Event

	once  sync.Once
	frame []byte
}

// Frame is the event as its text frame carries it.
func (l *Light) Frame() []byte {
	l.once.Do(func() {
		var b bytes.Buffer
		if json.NewEncoder(&b).Encode(l.Make()) == nil {
			l.frame = b.Bytes()
		}
		l.Make = nil // and with it the event
	})
	return l.frame
}

// Filter decides whether a subscriber receives an event. Most events are
// visible to every authenticated subscriber; bus events are grant-checked by
// the broker-installed filter, and pr events by tile read-visibility
// (server.handleEventsWS).
type Filter func(Event) bool

type sub struct {
	ch     chan Event
	filter Filter
}

type Hub struct {
	mu      sync.Mutex
	subs    map[*sub]struct{}
	reloads reloads // reloads.go
}

func NewHub() *Hub {
	return &Hub{subs: map[*sub]struct{}{}, reloads: newReloads()}
}

// buffer is how many events a subscriber may be behind. When 50 tiles go live
// at once a page that reads as fast as it can is up to 134 behind. A place is
// 136 bytes, the event's data is shared: 200 subscribers take 15 MB.
const buffer = 512

// Subscribe registers a subscriber. The returned channel is buffered; a
// subscriber that falls more than the buffer behind is dropped (its channel
// is closed) — slow clients must reconnect rather than stall the hub.
func (h *Hub) Subscribe(filter Filter) (<-chan Event, func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.subscribeLocked(filter)
}

func (h *Hub) subscribeLocked(filter Filter) (<-chan Event, func()) {
	s := &sub{ch: make(chan Event, buffer), filter: filter}
	h.subs[s] = struct{}{}
	cancel := func() {
		h.mu.Lock()
		if _, ok := h.subs[s]; ok {
			delete(h.subs, s)
			close(s.ch)
		}
		h.mu.Unlock()
	}
	return s.ch, cancel
}

func (h *Hub) Publish(e Event) {
	key := reloadKey(e)
	h.mu.Lock()
	defer h.mu.Unlock()
	if key != "" {
		h.reloads.n++
		e.Mark = h.reloads.mark(h.reloads.n)
		h.reloads.last[key] = reload{h.reloads.n, e}
	}
	for s := range h.subs {
		if s.filter != nil && !s.filter(e) {
			continue
		}
		select {
		case s.ch <- e:
		default: // evict slow client
			delete(h.subs, s)
			close(s.ch)
		}
	}
}
