// history.go — the last messages either way, for the app's view (native.js):
// who said what where, what became of it (sent, ignored by the agent and
// why, failed and why), and Try again for one that failed.
//
// Bounded: the last histMax messages of histDays days, in memory. Written to
// the tile's kv, so that a restart doesn't empty the list, only where someone
// switched that on (`keep: true`) — and a DM's words never are: the
// agent forgets a person's reply once it is posted (docs/agent-inbox.md), so
// this side writes down who, when and what became of it, and holds the words
// (clipped, as the page's activity always did) in memory alone. A channel's
// words are then kept, clipped at histText. Answers never carry a credential: none is ever here.
package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

const (
	histMax    = 200
	histDays   = 7
	histText   = 2000 // characters of a message kept
	histDMText = 160  // of a DM's, in memory (as the page's activity)
	histPrefix = "log/"
)

// histFile is a file of a message: its name, never its bytes.
type histFile struct {
	Name string `json:"name"`
	Mime string `json:"mime,omitempty"`
	Size int64  `json:"size,omitempty"`
}

// histMsg is one message of the history.
type histMsg struct {
	ID      string       `json:"id"`
	At      int64        `json:"at"`  // unix ms
	Dir     string       `json:"dir"` // in (to the agent) | out (its reply)
	Account string       `json:"account"`
	Conv    Conversation `json:"conversation"`
	Thread  string       `json:"thread,omitempty"`
	Who     string       `json:"who,omitempty"`  // in: the sender
	Kind    string       `json:"kind,omitempty"` // out: answer | question | approval | error | notice | announce
	Text    string       `json:"text,omitempty"`
	Files   []histFile   `json:"files,omitempty"`
	State   string       `json:"state"`         // ok | ignored | failed | sending (being tried again)
	Why     string       `json:"why,omitempty"` // ignored: the agent's reason; failed: the error

	Row   *outRow `json:"row,omitempty"`   // a failed reply, to post again
	Event *Event  `json:"event,omitempty"` // a message the agent never got, to hand over again
}

// msgView is a message as GET /messages answers it.
type msgView struct {
	histMsg
	Row    *outRow `json:"row,omitempty"`    // never answered
	Event  *Event  `json:"event,omitempty"`  // never answered
	Retry  bool    `json:"retry,omitempty"`  // Try again works
	Hidden bool    `json:"hidden,omitempty"` // its words aren't shown: a DM's, not kept or not this person's to read
}

func isDM(m histMsg) bool { return m.Conv.Type == "" || m.Conv.Type == "dm" }

// keeps says whether the history is written down (not unless asked for).
func (t *Tile) keeps() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.cfg.Keep != nil && *t.cfg.Keep
}

// loadHistory reads what an earlier process kept.
func (t *Tile) loadHistory() {
	keys, err := t.kv.List(histPrefix)
	if err != nil {
		return
	}
	sort.Strings(keys)
	var out []histMsg
	for _, k := range keys {
		var m histMsg
		b, err := t.kv.Get(k)
		if err != nil || json.Unmarshal(b, &m) != nil || m.ID == "" {
			_ = t.kv.Delete(k)
			continue
		}
		if m.State == "sending" { // cut short by the restart
			m.State = "failed"
		}
		out = append(out, m)
	}
	t.mu.Lock()
	t.hist = append(out, t.hist...)
	t.mu.Unlock()
	t.pruneHistory()
}

func histKey(id string) string { return histPrefix + id }

// putHistory writes m down as far as it may be: a DM without its words.
func (t *Tile) putHistory(m histMsg) {
	if !t.keeps() {
		return
	}
	if isDM(m) {
		m.Text, m.Row, m.Event = "", nil, nil
	}
	if b, err := json.Marshal(m); err == nil {
		_ = t.kv.Put(histKey(m.ID), b)
	}
}

// record adds a message (its id and time filled in) and says the view changed.
func (t *Tile) record(m histMsg) string {
	now := time.Now()
	limit := histText
	t.mu.Lock()
	if isDM(m) && t.st.Platform != "console" {
		limit = histDMText
	}
	t.histSeq++
	m.ID = fmt.Sprintf("%020d-%04d", now.UnixNano(), t.histSeq%10000)
	m.At, m.Text = now.UnixMilli(), clip(m.Text, limit)
	if m.Conv.Name == "" { // a reply names its conversation by id alone: by the name it was heard under
		for i := len(t.hist) - 1; i >= 0; i-- {
			if h := t.hist[i]; h.Account == m.Account && h.Conv.ID == m.Conv.ID && h.Conv.Name != "" {
				m.Conv.Name = h.Conv.Name
				break
			}
		}
	}
	t.hist = append(t.hist, m)
	t.mu.Unlock()
	t.putHistory(m)
	t.pruneHistory()
	t.changed.note("messages")
	return m.ID
}

// amend changes one message (what became of it).
func (t *Tile) amend(id string, f func(*histMsg)) (histMsg, bool) {
	t.mu.Lock()
	var out histMsg
	ok := false
	for i := range t.hist {
		if t.hist[i].ID == id {
			f(&t.hist[i])
			out, ok = t.hist[i], true
		}
	}
	t.mu.Unlock()
	if ok {
		t.putHistory(out)
		t.changed.note("messages")
	}
	return out, ok
}

// pruneHistory drops what is over the count or the age.
func (t *Tile) pruneHistory() {
	oldest := time.Now().Add(-histDays * 24 * time.Hour).UnixMilli()
	t.mu.Lock()
	n := max(0, len(t.hist)-histMax)
	for n < len(t.hist) && t.hist[n].At < oldest {
		n++
	}
	gone := append([]histMsg(nil), t.hist[:n]...)
	t.hist = append([]histMsg(nil), t.hist[n:]...)
	t.mu.Unlock()
	for _, m := range gone {
		_ = t.kv.Delete(histKey(m.ID))
	}
}

// forgetHistory deletes what is written down (keep: false).
func (t *Tile) forgetHistory() {
	keys, _ := t.kv.List(histPrefix)
	for _, k := range keys {
		_ = t.kv.Delete(k)
	}
}

func (t *Tile) historyIn(e Event, state, why string, lost *Event) {
	m := histMsg{Dir: "in", Account: e.Account, Conv: e.Conversation, Thread: e.Thread, Who: orStr(e.Sender.Name, e.Sender.ID),
		Text: e.Text, State: state, Why: why, Event: lost}
	if m.Text == "" && e.Command != "" {
		m.Text = "/" + e.Command
	}
	for _, f := range e.Files {
		m.Files = append(m.Files, histFile{Name: f.Name, Mime: f.Mime, Size: max(0, max(f.Size, int64(len(f.Data))))})
	}
	t.record(m)
}

func (t *Tile) historyOut(row outRow, account, state, why string) string {
	m := histMsg{Dir: "out", Account: account, Conv: Conversation{ID: row.Address.Conversation, Type: orStr(row.Address.Type, "dm")},
		Thread: row.Address.Thread, Kind: row.Kind, Text: row.Body.Text, State: state, Why: clip(why, 300)}
	for _, f := range row.Body.Files {
		m.Files = append(m.Files, histFile{Name: f.Name, Mime: f.Mime, Size: int64(f.Bytes)})
	}
	if state == "failed" {
		m.Row = &row
	}
	return t.record(m)
}

// --- the view's routes -----------------------------------------------------------

// convView is one conversation of GET /conversations.
type convView struct {
	Account string       `json:"account"`
	Conv    Conversation `json:"conversation"`
	Peer    string       `json:"peer,omitempty"` // a DM's person
	Last    *msgView     `json:"last"`
	Count   int          `json:"count"`
	Failed  int          `json:"failed"`  // messages that failed
	Ignored int          `json:"ignored"` // messages the agent didn't take
}

// view is m as this person sees it: a DM's words only for someone who runs
// the bridge (write access: they could read them on the platform's side too).
func (m histMsg) view(words bool) msgView {
	v := msgView{histMsg: m, Retry: m.State == "failed" && (m.Row != nil || m.Event != nil)}
	if isDM(m) && (!words || m.Text == "" && len(m.Files) == 0) {
		v.Text, v.Hidden = "", true
	}
	if !words { // a file's name says as much
		if isDM(m) {
			v.Files = nil
		}
		v.Retry = false
	}
	return v
}

func maySeeWords(r *http.Request) bool {
	c := xbin.Caller(r)
	return c.User == "" || c.UserCanWrite()
}

func (t *Tile) historyRoutes(mux *http.ServeMux) {
	mux.Handle("GET /conversations", xbin.RoleFunc("admin", func(w http.ResponseWriter, r *http.Request) {
		words := maySeeWords(r)
		_, _ = xbin.JSONETag(w, r, map[string]any{"conversations": t.conversations(words)})
	}))
	mux.Handle("GET /messages", xbin.RoleFunc("admin", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		words := maySeeWords(r)
		out := []msgView{}
		t.mu.Lock()
		for _, m := range t.hist {
			if m.Account == q.Get("account") && m.Conv.ID == q.Get("conversation") {
				out = append(out, m.view(words))
			}
		}
		t.mu.Unlock()
		_, _ = xbin.JSONETag(w, r, map[string]any{"messages": out})
	}))
	mux.Handle("POST /messages/{id}/retry", xbin.RoleFunc("admin", t.handleRetry))
	mux.Handle("POST /test", xbin.RoleFunc("admin", t.handleTest))
}

// conversations groups the history, the one spoken in last first.
func (t *Tile) conversations(words bool) []convView {
	t.mu.Lock()
	defer t.mu.Unlock()
	at := map[string]int{}
	out := []convView{}
	for _, m := range t.hist {
		k := m.Account + "\x00" + m.Conv.ID
		i, ok := at[k]
		if !ok {
			i = len(out)
			at[k] = i
			out = append(out, convView{Account: m.Account, Conv: m.Conv})
		}
		c := &out[i]
		if m.Conv.Name != "" {
			c.Conv.Name = m.Conv.Name
		}
		if m.Dir == "in" && isDM(m) {
			c.Peer = m.Who
		}
		v := m.view(words)
		c.Last, c.Count = &v, c.Count+1
		switch m.State {
		case "failed":
			c.Failed++
		case "ignored":
			c.Ignored++
		}
	}
	sort.Slice(out, func(i, j int) bool { // the same millisecond: the one recorded later
		a, b := out[i].Last, out[j].Last
		return a.At > b.At || a.At == b.At && a.ID > b.ID
	})
	return out
}

// handleRetry tries a failed message again: a reply is posted, a message the
// agent never got is handed over. 202: what becomes of it shows in the history.
func (t *Tile) handleRetry(w http.ResponseWriter, r *http.Request) {
	if !mayWrite(w, r) {
		return
	}
	id := r.PathValue("id")
	var did histMsg
	m, ok := t.amend(id, func(m *histMsg) {
		if m.State == "failed" && (m.Row != nil || m.Event != nil) {
			m.State = "sending"
			did = *m
		}
	})
	switch {
	case !ok:
		xbin.WriteError(w, http.StatusNotFound, "no such message (the last "+strconv.Itoa(histMax)+" are kept)")
		return
	case did.ID == "":
		xbin.WriteError(w, http.StatusConflict, "this message can't be tried again: it is "+m.State)
		return
	}
	go t.again(did)
	xbin.WriteJSON(w, http.StatusAccepted, map[string]string{"state": "sending"})
}

func (t *Tile) again(m histMsg) {
	if m.Event != nil { // a new entry says what became of it
		if err := t.spool(*m.Event); err != nil {
			t.amend(m.ID, func(h *histMsg) { h.State, h.Why = "failed", clip(err.Error(), 300) })
			return
		}
		t.dropHistory(m.ID)
		return
	}
	err := t.post(*m.Row, m.Account)
	t.amend(m.ID, func(h *histMsg) {
		if err != nil {
			h.State, h.Why = "failed", clip(err.Error(), 300)
			return
		}
		h.State, h.Why, h.Row, h.At = "ok", "", nil, time.Now().UnixMilli()
	})
}

func (t *Tile) dropHistory(id string) {
	t.mu.Lock()
	for i := range t.hist {
		if t.hist[i].ID == id {
			t.hist = append(t.hist[:i:i], t.hist[i+1:]...)
			break
		}
	}
	t.mu.Unlock()
	_ = t.kv.Delete(histKey(id))
	t.changed.note("messages")
}

// testText is what a test posts: fixed, so the route is no way to speak as
// the bot.
const testText = "This is a test from xbin: the bridge can post here."

// handleTest posts testText in a conversation the bridge has heard from
// (never elsewhere) and answers whether the platform took it.
func (t *Tile) handleTest(w http.ResponseWriter, r *http.Request) {
	if !mayWrite(w, r) {
		return
	}
	var b struct {
		Account      string `json:"account"`
		Conversation string `json:"conversation"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&b); err != nil {
		xbin.WriteError(w, 400, "need {account, conversation}")
		return
	}
	var to *Conversation
	t.mu.Lock()
	for i := range t.hist {
		if h := t.hist[i]; h.Account == b.Account && h.Conv.ID == b.Conversation {
			to = &h.Conv
		}
	}
	t.mu.Unlock()
	p := t.platform()
	switch {
	case to == nil:
		xbin.WriteError(w, http.StatusNotFound, "the bridge hasn't heard from that conversation")
		return
	case p == nil:
		xbin.WriteError(w, http.StatusConflict, "no platform is running")
		return
	}
	row := outRow{Kind: "notice", Address: Address{Conversation: to.ID, Type: to.Type}}
	row.Body.Text = testText
	_, err := p.Send(r.Context(), b.Account, row.Address, Outgoing{Kind: "notice", Text: p.Format(testText)})
	state, why := "ok", ""
	if err != nil {
		state, why = "failed", err.Error()
	}
	id := t.historyOut(row, b.Account, state, why)
	if err != nil {
		t.amend(id, func(h *histMsg) { h.Row = nil }) // a test is sent again by testing again
		xbin.WriteError(w, http.StatusBadGateway, strings.TrimSpace(clip(err.Error(), 300)))
		return
	}
	xbin.WriteJSON(w, 200, map[string]string{"ok": "true"})
}
