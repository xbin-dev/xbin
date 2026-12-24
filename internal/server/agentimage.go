package server

// agentimage.go — a picture an agent's call answered with, apart from its
// event (D416, docs/protocol/agents.md §Images a call answered with):
//
//	GET /term/sessions/{id}/image?ref=<seq>.<i>[&w=<px>]
//	GET /agent/history/{id}/image?ref=<seq>.<i>[&w=<px>]
//
// Who may read the event through the session's or the entry's `events` may
// read its picture, and nobody else: the event is found through the same
// gates and in the same places (drive and term.AgentEventFor, historyRead
// and term.HistoryEvent), at every request — also when a copy is at hand
// from the one before.

import (
	"bytes"
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/picture"
	"github.com/xbin-dev/xbin/internal/term"
)

// imageCSP is on a picture's answer: opened as a page of its own it loads
// and runs nothing, whatever its bytes are.
const imageCSP = "default-src 'none'; sandbox"

// The pictures are an agent's, so what they take of xbind is bounded: how
// many are in hand at once (looked up, decoded from base64), how many of
// those are being scaled (picture.Copy bounds each one's memory and time),
// and what the copies that are kept take.
var (
	imagesInHand = make(slots, 8)
	imagesScaled = make(slots, 2)
	imageCopies  = &copyCache{max: 24 << 20}
)

type slots chan struct{}

// take waits for a slot; false: the request ended first.
func (s slots) take(ctx context.Context) bool {
	select {
	case s <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}
func (s slots) give() { <-s }

func (s *Server) apiAgentImage(w http.ResponseWriter, r *http.Request) {
	s.serveImage(w, r, func(seq uint64) (agent.Event, bool, error) {
		id, ok := s.drive(w, r)
		if !ok {
			return agent.Event{}, false, nil
		}
		e, err := s.Term.AgentEventFor(auth.PrincipalOf(r), id, seq)
		if err != nil && !noImage(err) { // the session ended meanwhile; a shell's
			apiErr(w, agentStatus(err), err.Error())
			return agent.Event{}, false, nil
		}
		return e, true, err
	})
}

func (s *Server) apiAgentHistoryImage(w http.ResponseWriter, r *http.Request) {
	s.serveImage(w, r, func(seq uint64) (e agent.Event, ok bool, missing error) {
		_, ok = s.historyRead(w, r, func(h term.HistoryScope) (meta term.HistoryMeta, err error) {
			if meta, e, err = s.Term.HistoryEvent(h, r.PathValue("id"), seq); noImage(err) {
				missing, err = err, nil // said once the caller is known to read this entry
			}
			return meta, err
		})
		return e, ok, missing
	})
}

// noImage reports an error that is about the event asked for: the log it is
// in is the caller's to read.
func noImage(err error) bool {
	return errors.Is(err, agent.ErrNoEvent) || errors.Is(err, agent.ErrEventGone)
}

// serveImage answers one of the two routes. find gates the read and finds
// the event; ok false: refused, and it wrote the refusal.
func (s *Server) serveImage(w http.ResponseWriter, r *http.Request, find func(seq uint64) (e agent.Event, ok bool, missing error)) {
	q := r.URL.Query()
	seq, i, ok := agent.ParseRef(q.Get("ref"))
	width := 0
	if q.Has("w") {
		n, err := strconv.Atoi(q.Get("w"))
		if ok = ok && err == nil && n > 0; ok {
			width = picture.Width(n)
		}
	}
	if !ok {
		apiErr(w, http.StatusBadRequest, "need ?ref=<seq>.<i> (from an image item of an event read with images=ref) and, for a copy, w=<pixels>")
		return
	}
	body, ok := imageBody(w, r, i, width, func() (agent.Event, bool, error) { return find(seq) })
	if !ok {
		return
	}
	t, _ := picture.Sniff(body)
	w.Header().Set("Content-Type", t.Mime)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
}

// imageBody finds the picture and makes what is sent of it; the answer's
// header is set. ok false: it answered itself, or the request ended.
func imageBody(w http.ResponseWriter, r *http.Request, i, width int, find func() (agent.Event, bool, error)) (body []byte, ok bool) {
	ctx := r.Context()
	if !imagesInHand.take(ctx) {
		return nil, false
	}
	defer imagesInHand.give()
	e, ok, err := find()
	if !ok {
		return nil, false
	}
	var p agent.Picture
	if err == nil {
		p, err = agent.PictureOf(e, i)
	}
	if err != nil {
		code := http.StatusNotFound
		if errors.Is(err, agent.ErrEventGone) {
			code = http.StatusGone
		}
		apiErr(w, code, err.Error())
		return nil, false
	}
	key := copyKey{sum: sha256.Sum256(p.Text), width: width}
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", imageCSP)
	h.Set("Cache-Control", "private, no-cache") // asked again, so access is judged again; the tag spares the bytes
	h.Set("ETag", key.tag())
	if strings.Contains(r.Header.Get("If-None-Match"), key.tag()) {
		w.WriteHeader(http.StatusNotModified)
		return nil, false
	}
	if width == 0 {
		body, err = picture.Decode(p.Text)
	} else {
		body, err = imageCopies.copyOf(ctx, key, p)
	}
	if err != nil {
		h.Del("ETag")
		if ctx.Err() == nil {
			apiErr(w, http.StatusUnprocessableEntity, err.Error())
		}
		return nil, false
	}
	return body, true
}

// copyKey names a copy by the picture's own bytes, so the same screenshot
// read twice, in two sessions or by two people, is scaled once.
type copyKey struct {
	sum   [sha256.Size]byte // of its base64
	width int
}

// tag is an answer's ETag. The number before the width is the copies' own
// version: it goes up when they are made another way.
func (k copyKey) tag() string {
	return `"img-` + hex.EncodeToString(k.sum[:12]) + "-1-" + strconv.Itoa(k.width) + `"`
}

// copyCache keeps the copies made last, up to max bytes of them, and which
// pictures none can be made of.
type copyCache struct {
	max int

	mu    sync.Mutex
	size  int
	order list.List // *copyEntry, the last used first
	byKey map[copyKey]*list.Element
}

type copyEntry struct {
	key  copyKey
	body []byte
	err  error
}

// weight is what an entry counts for: its copy, and itself.
func (e *copyEntry) weight() int { return len(e.body) + 256 }

func (c *copyCache) get(k copyKey) (*copyEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.byKey[k]
	if !ok {
		return nil, false
	}
	c.order.MoveToFront(el)
	return el.Value.(*copyEntry), true
}

func (c *copyCache) put(e *copyEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.byKey[e.key]; ok || e.weight() > c.max/4 {
		return
	}
	if c.byKey == nil {
		c.byKey = map[copyKey]*list.Element{}
	}
	c.byKey[e.key] = c.order.PushFront(e)
	for c.size += e.weight(); c.size > c.max; {
		old := c.order.Remove(c.order.Back()).(*copyEntry)
		delete(c.byKey, old.key)
		c.size -= old.weight()
	}
}

// copyOf is the copy of p that k names: the one kept, or made now, two at a
// time.
func (c *copyCache) copyOf(ctx context.Context, k copyKey, p agent.Picture) ([]byte, error) {
	if e, ok := c.get(k); ok {
		return e.body, e.err
	}
	if !imagesScaled.take(ctx) {
		return nil, ctx.Err()
	}
	defer imagesScaled.give()
	if e, ok := c.get(k); ok { // made while this one waited
		return e.body, e.err
	}
	src, err := picture.Decode(p.Text)
	if err != nil {
		return nil, err
	}
	b, err := picture.Copy(ctx, src, k.width)
	if err == nil || errors.Is(err, picture.ErrNoCopy) && !errors.Is(err, picture.ErrTooLong) {
		c.put(&copyEntry{key: k, body: b, err: err})
	}
	return b, err
}
