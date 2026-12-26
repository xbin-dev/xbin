package main

// deliveries.go — what came in: the last deliveries, each with its headers
// and body, so that a person can see what a sender sent and send it to the
// agents again. Kept in the tile's own kv, because deliveries come while
// nobody looks and the backend stops between them: the list under
// "deliveries", each one's content in a slot of its own ("delivery-<n>",
// used in turn, so nothing has to be deleted). At most maxLog of them, for
// keepFor; a body over maxKept is not kept. A sender's credentials never
// are: the token, the signature, cookies (keepHeaders).
//
// What a delivery holds is the sender's data, so its content is read, and
// sent again, only by who may change this tile (mayWrite) — who could read
// it in the agents and in this code as well. Everyone else who opens the
// page gets the list as it always was: when, where, what came of it.

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	xbin "github.com/xbin-dev/xbin/sdk"
)

const (
	maxLog  = 50
	keepFor = 7 * 24 * time.Hour
	maxKept = 64 << 10 // a body kept whole, to look at and to send again
)

// delivery is one line of the recent activity.
type delivery struct {
	ID      string `json:"id,omitempty"`
	At      int64  `json:"at"`
	Hook    string `json:"hook"`
	Topic   string `json:"topic,omitempty"`
	EventID string `json:"eventId,omitempty"`
	Status  int    `json:"status"`
	Result  string `json:"result"`

	From    string `json:"from,omitempty"`    // who sent it: its User-Agent
	Size    int    `json:"size,omitempty"`    // of the body, in bytes
	Summary string `json:"summary,omitempty"` // a line out of the body (summary); only for who may read it
	Kept    bool   `json:"kept,omitempty"`    // its content is here: GET /deliveries/{id}, POST …/again
	Test    bool   `json:"test,omitempty"`    // made here, by Send a test
	Again   string `json:"again,omitempty"`   // the delivery this one repeats
	Count   int    `json:"count,omitempty"`   // refused this often in a row (401s of one hook are one line)
	Slot    int    `json:"slot,omitempty"`    // where its content is, from 1
}

// header is one header of a delivery, in the order of their names.
type header struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// content is what is kept of a delivery beside its line.
type content struct {
	ID      string          `json:"id"`
	Query   string          `json:"query,omitempty"`
	Headers []header        `json:"headers,omitempty"`
	Data    json.RawMessage `json:"data,omitempty"` // a JSON body, as it came
	Text    string          `json:"text,omitempty"` // any other
}

func slotKey(n int) string { return fmt.Sprintf("delivery-%d", n) }

func newID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// loadLog reads the list kept before this backend started.
func (t *Tile) loadLog() {
	if b, err := t.kv.Get("deliveries"); err == nil {
		_ = json.Unmarshal(b, &t.log)
	}
	t.drop(t.trim())
}

// trim takes what is past its time or its number off the list, and answers
// the slots their content is in (t.mu held, or nobody else yet).
func (t *Tile) trim() (slots []int) {
	from, over := t.now().Add(-keepFor).Unix(), len(t.log)-maxLog
	kept := t.log[:0]
	for i, d := range t.log {
		if d.At >= from && i >= over {
			kept = append(kept, d)
		} else if d.Slot > 0 {
			slots = append(slots, d.Slot)
		}
	}
	t.log = kept
	return slots
}

// drop empties the slots of deliveries no longer kept.
func (t *Tile) drop(slots []int) {
	for _, n := range slots {
		_ = t.kv.Put(slotKey(n), []byte("{}"))
	}
}

// record adds a delivery to the list, with its content when there is one to
// keep. A hook's refused calls in a row are one line that counts them: anyone
// on the internet can make those, and they must not push out the others, nor
// write to the kv as fast as they come.
func (t *Tile) record(d delivery, c *content) delivery {
	d.ID, d.At = newID(), t.now().Unix()
	t.mu.Lock()
	refused := d.Status == http.StatusUnauthorized
	if refused {
		for i := len(t.log) - 1; i >= 0; i-- {
			l := &t.log[i]
			if l.Hook != d.Hook {
				continue
			}
			if l.Status != d.Status {
				break
			}
			l.Count = max(l.Count, 1) + 1
			l.At, l.From = d.At, d.From
			d = *l
			t.log = append(slices.Delete(t.log, i, i+1), d)
			t.mu.Unlock()
			t.changed()
			return d
		}
	}
	if c != nil && len(c.Data)+len(c.Text) <= maxKept {
		c.ID = d.ID
		t.slot = t.slot%maxLog + 1
		for i := range t.log { // the one that was there loses its content
			if t.log[i].Slot == t.slot {
				t.log[i].Slot, t.log[i].Kept = 0, false
			}
		}
		if b, err := json.Marshal(c); err == nil && t.kv.Put(slotKey(t.slot), b) == nil {
			d.Slot, d.Kept = t.slot, true
		}
	}
	t.log = append(t.log, d)
	old := t.trim()
	b, _ := json.Marshal(t.log)
	t.mu.Unlock()
	t.drop(old)
	_ = t.kv.Put("deliveries", b)
	t.changed()
	return d
}

func (t *Tile) delivery(id string) (delivery, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, d := range t.log {
		if d.ID == id && id != "" {
			return d, true
		}
	}
	return delivery{}, false
}

func (t *Tile) contentOf(d delivery) (content, bool) {
	var c content
	if d.Slot == 0 {
		return c, false
	}
	b, err := t.kv.Get(slotKey(d.Slot))
	if err != nil || json.Unmarshal(b, &c) != nil || c.ID != d.ID {
		return content{}, false
	}
	return c, true
}

// credential says whether a header (or a query's key) may hold a secret:
// those are never kept, whatever they are called.
func credential(name string) bool {
	n := strings.ToLower(name)
	if strings.HasPrefix(n, "x-xbin-") {
		return true // xbind's own: who called, not what was sent
	}
	for _, w := range []string{"auth", "cookie", "token", "secret", "signature", "password", "credential", "api-key", "apikey", "sig"} {
		if strings.Contains(n, w) {
			return true
		}
	}
	return n == "key"
}

// keepHeaders are the headers worth showing: no credentials, not the plumbing.
func keepHeaders(h hook, r *http.Request) (out []header) {
	for k, vs := range r.Header {
		switch k {
		case "Accept", "Accept-Encoding", "Connection", "Content-Length", "Te", "Forwarded", "X-Forwarded-For", "X-Forwarded-Host",
			"X-Forwarded-Proto", "X-Forwarded-Port", "X-Forwarded-Server", "X-Real-Ip":
			continue
		}
		if credential(k) || strings.EqualFold(k, h.SigHeader) {
			continue
		}
		out = append(out, header{k, line(clip(strings.Join(vs, ", "), 300))})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	if len(out) > 40 {
		out = out[:40]
	}
	return out
}

func keepQuery(r *http.Request) string {
	q := r.URL.Query()
	for k := range q {
		if credential(k) {
			q.Del(k)
		}
	}
	return clip(q.Encode(), 500)
}

// summary is a line that says what a JSON body is about: what was done and
// to what, where the body says it in the words most senders use. "" when it
// doesn't.
func summary(body []byte) string {
	var m map[string]any
	if json.Unmarshal(body, &m) != nil {
		return ""
	}
	at := func(path string) string {
		var v any = m
		for _, k := range strings.Split(path, ".") {
			o, ok := v.(map[string]any)
			if !ok {
				return ""
			}
			v = o[k]
		}
		s, _ := v.(string)
		return line(s)
	}
	what := ""
	for _, p := range []string{"pull_request.title", "issue.title", "object_attributes.title", "head_commit.message", "release.name", "alert.title",
		"workflow_run.name", "check_run.name", "title", "subject", "message", "text", "description", "name", "summary"} {
		if what = at(p); what != "" {
			break
		}
	}
	did := ""
	for _, p := range []string{"action", "object_attributes.action", "status", "state", "event"} {
		if did = at(p); did != "" {
			break
		}
	}
	switch {
	case did == "" || what == "":
		return line(clip(did+what, 200))
	default:
		return line(clip(did+": "+what, 200))
	}
}

// line is s's first line, without control characters.
func line(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, ""))) // a clip may have cut a letter in two
}

// may reports whether r's person may read what was sent, and send it again.
func may(r *http.Request) bool {
	c := xbin.Caller(r)
	return c.User == "" || c.UserCanWrite()
}

// shownLog is the list for r's person: a line out of a body only for who may
// read the body.
func (t *Tile) shownLog(r *http.Request) []delivery {
	t.mu.Lock()
	old := t.trim()
	log := append([]delivery{}, t.log...)
	t.mu.Unlock()
	t.drop(old)
	all := may(r)
	for i := range log {
		log[i].Slot = 0
		if !all {
			log[i].Summary, log[i].Kept = "", false
		}
	}
	return log
}

// handleDelivery: GET /deliveries/{id} — one delivery with what was sent.
func (t *Tile) handleDelivery(w http.ResponseWriter, r *http.Request) {
	if !may(r) {
		xbin.WriteError(w, http.StatusForbidden, "what was sent is for people with write access to this tile")
		return
	}
	d, ok := t.delivery(r.PathValue("id"))
	if !ok {
		xbin.WriteError(w, http.StatusNotFound, "no such delivery: the last 50 are kept, for 7 days")
		return
	}
	c, ok := t.contentOf(d)
	d.Slot, d.Kept = 0, ok
	xbin.WriteJSON(w, http.StatusOK, map[string]any{"delivery": d, "headers": c.Headers, "query": c.Query, "data": c.Data, "text": c.Text})
}

// handleAgain: POST /deliveries/{id}/again — the same event to the hook's
// agents once more. One that an agent took before gets an event id of its
// own, so it runs again; one that failed keeps its id, so an agent that did
// take it doesn't run it twice.
func (t *Tile) handleAgain(w http.ResponseWriter, r *http.Request) {
	if !mayWrite(w, r) {
		return
	}
	d, ok := t.delivery(r.PathValue("id"))
	if !ok {
		xbin.WriteError(w, http.StatusNotFound, "no such delivery: the last 50 are kept, for 7 days")
		return
	}
	h, ok := t.find(d.Hook)
	if !ok {
		xbin.WriteError(w, http.StatusConflict, "its endpoint was removed")
		return
	}
	c, ok := t.contentOf(d)
	if !ok {
		xbin.WriteError(w, http.StatusConflict, "what was sent isn't kept")
		return
	}
	id := d.EventID
	if d.Status == http.StatusAccepted {
		id += ":again-" + newID()
	}
	ev := event(id, d.Topic, c.Data, c.Text)
	status, result := t.forward(h, ev)
	nd := t.record(delivery{Hook: h.ID, Topic: d.Topic, EventID: id, Status: status, Result: result,
		From: d.From, Size: d.Size, Summary: d.Summary, Test: d.Test, Again: d.ID}, &c)
	nd.Slot = 0
	xbin.WriteJSON(w, http.StatusOK, map[string]any{"delivery": nd})
}

// handleTest: POST /hooks/{id}/test {event?} — a delivery made here: the
// hook's topic (with /event, when named) and a small body that says it is a
// test. It goes where a real one goes, so a trigger that takes it runs.
func (t *Tile) handleTest(w http.ResponseWriter, r *http.Request) {
	if !mayWrite(w, r) {
		return
	}
	h, ok := t.find(r.PathValue("id"))
	if !ok {
		xbin.WriteError(w, http.StatusNotFound, "no such hook")
		return
	}
	var p struct{ Event string }
	_ = json.NewDecoder(r.Body).Decode(&p)
	topic := h.Name
	if e := line(clip(p.Event, 200)); e != "" {
		topic += "/" + e
	}
	data, _ := json.Marshal(map[string]any{"test": true, "message": "A test of " + h.Name, "sentAt": t.now().UTC().Format(time.RFC3339)})
	id := h.ID + ":test-" + newID()
	status, result := t.forward(h, event(id, topic, data, ""))
	d := t.record(delivery{Hook: h.ID, Topic: topic, EventID: id, Status: status, Result: result,
		Size: len(data), Summary: summary(data), Test: true}, &content{Data: data})
	d.Slot = 0
	xbin.WriteJSON(w, http.StatusOK, map[string]any{"delivery": d})
}

// event is what an agent is sent (docs/agent-inbox.md): outside data, always.
func event(id, topic string, data json.RawMessage, text string) map[string]any {
	ev := map[string]any{"eventId": id, "topic": topic, "dataClass": "public"}
	if len(data) > 0 {
		ev["data"] = data
	} else if text != "" {
		ev["text"] = text
	}
	return ev
}
