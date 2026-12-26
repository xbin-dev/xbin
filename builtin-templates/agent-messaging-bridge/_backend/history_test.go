package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func conversationsOf(t *testing.T, mux *http.ServeMux) []convView {
	t.Helper()
	var v struct{ Conversations []convView }
	w := call(mux, "GET", "/conversations", nil)
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || w.Code != 200 {
		t.Fatalf("GET /conversations: %d %s", w.Code, w.Body)
	}
	return v.Conversations
}

func messagesOf(t *testing.T, mux *http.ServeMux, account, conv string) []msgView {
	t.Helper()
	var v struct{ Messages []msgView }
	w := call(mux, "GET", "/messages?account="+account+"&conversation="+conv, nil)
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || w.Code != 200 {
		t.Fatalf("GET /messages: %d %s", w.Code, w.Body)
	}
	return v.Messages
}

// flaky is a platform one conversation of which refuses until it is let in.
type flaky struct {
	testPlat
	open bool
}

func (p *flaky) Info() Info    { return Info{Name: "flaky", Title: "Flaky"} }
func (p *flaky) Limit() int    { return 4000 }
func (p *flaky) let(open bool) { p.mu.Lock(); p.open = open; p.mu.Unlock() }
func (p *flaky) Start(ctx context.Context, b Bridge) error {
	if err := b.Account(ctx, Account{ID: "acct", Name: "Acme"}); err != nil {
		return err
	}
	<-ctx.Done()
	return ctx.Err()
}
func (p *flaky) Send(ctx context.Context, account string, to Address, msg Outgoing) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if to.Conversation == "C9" && !p.open {
		return "", Permanent(fmt.Errorf("not_in_channel"))
	}
	p.sent = append(p.sent, msg)
	return fmt.Sprintf("r%d", len(p.sent)), nil
}

var theFlaky = &flaky{}

func init() { registerPlatform("flaky", func(Bridge) Platform { return theFlaky }) }

// The history: a channel's messages either way, grouped, named by what was
// heard; a refused reply says why, is tried again, and is never posted
// twice should the agent's owner put it back in the queue as well.
func TestHistoryRetry(t *testing.T) {
	a := newFakeAgent(t)
	kv := newMem()
	theFlaky.let(false)
	tile, mux := newTestTile(t, a, kv, "flaky", nil)
	go tile.run()
	waitUntil(t, "the account", connectedOn(tile, "acct"))
	_ = tile.spool(Event{Account: "acct", ID: "x1", Conversation: Conversation{ID: "C9", Type: "channel", Name: "support"},
		Sender: Person{ID: "u2", Name: "Bo"}, Text: "is the site down?", Files: []FileRef{{Name: "shot.png", Mime: "image/png", Data: []byte("abc")}}})
	waitUntil(t, "the message kept", func() bool { return len(messagesOf(t, mux, "acct", "C9")) == 1 })
	a.rows <- `{"id":71,"channelId":7,"kind":"answer","address":{"conversation":"C9","type":"channel"},"body":{"text":"It is up."}}`
	waitUntil(t, "the refused reply", func() bool { return len(messagesOf(t, mux, "acct", "C9")) == 2 })
	m := messagesOf(t, mux, "acct", "C9")
	if m[0].Who != "Bo" || m[0].State != "ok" || len(m[0].Files) != 1 || m[0].Files[0].Size != 3 {
		t.Fatalf("in: %+v", m[0])
	}
	if m[1].Dir != "out" || m[1].State != "failed" || !strings.Contains(m[1].Why, "not_in_channel") || !m[1].Retry || m[1].Conv.Name != "support" {
		t.Fatalf("out: %+v", m[1])
	}
	if w := call(mux, "GET", "/messages?account=acct&conversation=C9", nil); strings.Contains(w.Body.String(), `"row"`) {
		t.Fatalf("the row to post again is not the view's: %s", w.Body)
	}
	cs := conversationsOf(t, mux)
	if len(cs) != 1 || cs[0].Failed != 1 || cs[0].Count != 2 || cs[0].Conv.Name != "support" || cs[0].Last.Dir != "out" {
		t.Fatalf("conversations: %+v", cs)
	}

	var card cardView
	_ = json.Unmarshal(call(mux, "GET", "/card", nil).Body.Bytes(), &card)
	if card.Failed != 1 {
		t.Fatalf("the card's count: %+v", card)
	}

	theFlaky.let(true)
	if w := call(mux, "POST", "/messages/"+m[1].ID+"/retry", nil); w.Code != 202 {
		t.Fatalf("retry: %d %s", w.Code, w.Body)
	}
	waitUntil(t, "posted", func() bool { return messagesOf(t, mux, "acct", "C9")[1].State == "ok" })
	if w := call(mux, "POST", "/messages/"+m[1].ID+"/retry", nil); w.Code != 409 {
		t.Fatalf("a posted one tried again: %d", w.Code)
	}
	if w := call(mux, "POST", "/messages/nope/retry", nil); w.Code != 404 {
		t.Fatalf("an unknown one: %d", w.Code)
	}

	// the agent had settled it as failed: its record stays, so the row put
	// back in the queue there is acked and not posted again
	a.mu.Lock()
	a.settled = 0
	a.mu.Unlock()
	theFlaky.let(false)
	a.rows <- `{"id":72,"channelId":7,"kind":"answer","address":{"conversation":"C9","type":"channel"},"body":{"text":"Still up."}}`
	waitUntil(t, "refused", func() bool { ms := messagesOf(t, mux, "acct", "C9"); return len(ms) == 3 && ms[2].State == "failed" })
	theFlaky.let(true)
	call(mux, "POST", "/messages/"+messagesOf(t, mux, "acct", "C9")[2].ID+"/retry", nil)
	waitUntil(t, "posted", func() bool { return messagesOf(t, mux, "acct", "C9")[2].State == "ok" })
	theFlaky.mu.Lock()
	n := len(theFlaky.sent)
	theFlaky.mu.Unlock()
	a.rows <- `{"id":72,"channelId":7,"kind":"answer","address":{"conversation":"C9","type":"channel"},"body":{"text":"Still up."}}`
	waitUntil(t, "acked again", func() bool {
		_, acks := a.snapshot()
		return acks[len(acks)-1].ID == 72 && acks[len(acks)-1].OK && len(acks) >= 5
	})
	theFlaky.mu.Lock()
	defer theFlaky.mu.Unlock()
	if len(theFlaky.sent) != n {
		t.Fatal("posted twice")
	}
}

// A test goes only where the bridge has heard from, in fixed words; and says
// what the platform answered.
func TestHistoryTest(t *testing.T) {
	a := newFakeAgent(t)
	tile, mux := newTestTile(t, a, nil, "flaky", nil)
	go tile.run()
	waitUntil(t, "the account", connectedOn(tile, "acct"))
	if w := call(mux, "POST", "/test", map[string]string{"account": "acct", "conversation": "C9"}); w.Code != 404 {
		t.Fatalf("a conversation never heard from: %d", w.Code)
	}
	_ = tile.spool(Event{Account: "acct", ID: "y1", Conversation: Conversation{ID: "C9", Type: "channel", Name: "support"}, Sender: Person{ID: "u2", Name: "Bo"}, Text: "hi"})
	waitUntil(t, "heard", func() bool { return len(messagesOf(t, mux, "acct", "C9")) == 1 })
	theFlaky.let(false)
	if w := call(mux, "POST", "/test", map[string]string{"account": "acct", "conversation": "C9"}); w.Code != 502 || !strings.Contains(w.Body.String(), "not_in_channel") {
		t.Fatalf("a refused test: %d %s", w.Code, w.Body)
	}
	if m := messagesOf(t, mux, "acct", "C9"); len(m) != 2 || m[1].State != "failed" || m[1].Retry {
		t.Fatalf("its record: %+v", m)
	}
	theFlaky.let(true)
	if w := call(mux, "POST", "/test", map[string]string{"account": "acct", "conversation": "C9"}); w.Code != 200 {
		t.Fatalf("a test: %d %s", w.Code, w.Body)
	}
	if m := messagesOf(t, mux, "acct", "C9"); m[2].Text != testText || m[2].State != "ok" {
		t.Fatalf("its record: %+v", m[2])
	}
}

// What is written down: nothing unless keep is on; then a channel's words,
// never a DM's; the last histMax; nothing once keep is off again. A person who may only look reads no DM.
func TestHistoryKept(t *testing.T) {
	a := newFakeAgent(t)
	kv := newMem()
	tile, mux := newTestTile(t, a, kv, "flaky", nil)
	tile.st.Platform = "flaky"
	secret := strings.Repeat("my salary is 100 ", 20)
	tile.record(histMsg{Dir: "in", Account: "acct", Conv: Conversation{ID: "C0", Type: "channel"}, Who: "Bo", Text: "before anyone asked", State: "ok"})
	if keys, _ := kv.List(histPrefix); len(keys) != 0 {
		t.Fatalf("written down though nobody switched it on: %d", len(keys))
	}
	if w := call(mux, "PUT", "/config", map[string]any{"keep": true}); w.Code != 200 {
		t.Fatalf("keep on: %d %s", w.Code, w.Body)
	}
	tile.record(histMsg{Dir: "in", Account: "acct", Conv: Conversation{ID: "D1", Type: "dm"}, Who: "Uma", Text: secret, State: "ok"})
	tile.record(histMsg{Dir: "in", Account: "acct", Conv: Conversation{ID: "C1", Type: "channel", Name: "general"}, Who: "Bo", Text: "hello all", State: "ignored", Why: "mention-required"})
	for k, v := range kv.m {
		if strings.Contains(string(v), "salary") {
			t.Fatalf("a DM's words written down: %s", k)
		}
	}
	if m := messagesOf(t, mux, "acct", "D1"); len([]rune(m[0].Text)) != histDMText+1 || m[0].Hidden {
		t.Fatalf("a DM in memory, clipped: %+v", m[0])
	}

	// a reader: who and when, no words of a DM; a channel's are theirs to read; no Try again
	r := httptest.NewRequest("GET", "/messages?account=acct&conversation=D1", nil)
	for k, v := range map[string]string{"X-XBin-From": "apps/messaging-bridge", "X-XBin-Role": "admin", "X-XBin-User": "dora", "X-XBin-User-Level": "read"} {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 200 || strings.Contains(w.Body.String(), "salary") || !strings.Contains(w.Body.String(), `"hidden":true`) || !strings.Contains(w.Body.String(), "Uma") {
		t.Fatalf("a reader's view of a DM: %d %s", w.Code, w.Body)
	}
	r.URL.Path = "/status"
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if !strings.Contains(w.Body.String(), `"write":false`) {
		t.Fatalf("a reader's status: %s", w.Body)
	}
	r.Method, r.URL.Path = "POST", "/messages/x/retry"
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("a reader's retry: %d", w.Code)
	}

	// the next process
	next, nmux := newTestTile(t, a, kv, "flaky", nil)
	next.loadHistory()
	call(nmux, "PUT", "/config", map[string]any{"keep": true}) // (newTestTile writes the settings anew)
	cs := conversationsOf(t, nmux)
	if len(cs) != 2 || cs[0].Conv.Name != "general" || cs[0].Last.Text != "hello all" || cs[0].Ignored != 1 || !cs[1].Last.Hidden || cs[1].Peer != "Uma" {
		t.Fatalf("after a restart: %+v", cs)
	}
	for i := 0; i < histMax+20; i++ {
		next.record(histMsg{Dir: "in", Account: "acct", Conv: Conversation{ID: "C1", Type: "channel"}, Text: fmt.Sprint(i), State: "ok"})
	}
	if keys, _ := kv.List(histPrefix); len(keys) != histMax || len(messagesOf(t, nmux, "acct", "C1")) != histMax {
		t.Fatalf("bounded: %d kept", len(keys))
	}
	next.mu.Lock()
	for i := range next.hist[:50] {
		next.hist[i].At = time.Now().Add(-8 * 24 * time.Hour).UnixMilli()
	}
	next.mu.Unlock()
	next.pruneHistory()
	if keys, _ := kv.List(histPrefix); len(keys) != histMax-50 {
		t.Fatalf("by age: %d kept", len(keys))
	}

	if w := call(nmux, "PUT", "/config", map[string]any{"keep": false}); w.Code != 200 {
		t.Fatalf("keep off: %d %s", w.Code, w.Body)
	}
	next.record(histMsg{Dir: "in", Account: "acct", Conv: Conversation{ID: "C1", Type: "channel"}, Text: "later", State: "ok"})
	if keys, _ := kv.List(histPrefix); len(keys) != 0 {
		t.Fatalf("keep off: %d kept", len(keys))
	}
	if next.cfg.Platform != "flaky" {
		t.Fatalf("the platform went with it: %+v", next.cfg)
	}
	call(nmux, "PUT", "/config", map[string]any{"platform": "console"}) // the page's own call
	if next.keeps() {
		t.Fatal("a change of platform turned keep back on")
	}
}

// A message the agent never got stays, and is handed over again.
func TestHistoryLostIn(t *testing.T) {
	a := newFakeAgent(t)
	tile, mux := newTestTile(t, a, nil, "flaky", nil)
	e := Event{Account: "acct", ID: "z1", Conversation: Conversation{ID: "C2", Type: "channel", Name: "ops"}, Sender: Person{ID: "u3", Name: "Cy"}, Text: "deploy?"}
	tile.historyIn(e, "failed", "the agent couldn't be reached", &e)
	m := messagesOf(t, mux, "acct", "C2")
	if len(m) != 1 || !m[0].Retry {
		t.Fatalf("kept: %+v", m)
	}
	go tile.run()
	waitUntil(t, "the account", connectedOn(tile, "acct"))
	if w := call(mux, "POST", "/messages/"+m[0].ID+"/retry", nil); w.Code != 202 {
		t.Fatalf("retry: %d %s", w.Code, w.Body)
	}
	waitUntil(t, "handed over", func() bool { ms, _ := a.snapshot(); return len(ms) == 1 && ms[0].Text == "deploy?" })
	waitUntil(t, "one entry, taken", func() bool { m := messagesOf(t, mux, "acct", "C2"); return len(m) == 1 && m[0].State == "ok" })
}
