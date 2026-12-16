package main

import (
	"encoding/json"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"
)

// The card's read (GET /card): the phase and the platform's title, the
// accounts and their claims, the last message either way by when and who —
// under an ETag, a 304 when nothing changed — and the changed signal for a
// message, a channel and the connection's phase, a burst in one call.
func TestCard(t *testing.T) {
	a := newFakeAgent(t)
	tile, mux := newTestTile(t, a, nil, "console", nil)
	var mu sync.Mutex
	var sent [][]string
	tile.changed = &changeNote{every: 20 * time.Millisecond, send: func(k []string) { mu.Lock(); sent = append(sent, k); mu.Unlock() }}
	said := func(key string) bool {
		mu.Lock()
		defer mu.Unlock()
		for _, k := range sent {
			if slices.Contains(k, key) {
				return true
			}
		}
		return false
	}
	go tile.run()
	waitUntil(t, "the console account", connectedOn(tile, "console"))
	waitUntil(t, "the connected phase and its channel said", func() bool { return said("status") && said("channels") })

	var v cardView
	w := call(mux, "GET", "/card", nil)
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || w.Code != 200 {
		t.Fatalf("GET /card: %d %s", w.Code, w.Body)
	}
	if v.Phase != "connected" || v.Title != "Console" || v.Accounts != 1 || !v.Agent || v.Since == 0 || v.LastIn != nil {
		t.Fatalf("card: %+v", v)
	}
	etag := w.Header().Get("ETag")
	r := httptest.NewRequest("GET", "/card", nil)
	r.Header.Set("X-XBin-From", "apps/messaging-bridge")
	r.Header.Set("X-XBin-Role", "admin")
	r.Header.Set("If-None-Match", etag)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, r)
	if etag == "" || rec.Code != 304 {
		t.Fatalf("unchanged: %d (etag %q)", rec.Code, etag)
	}

	mu.Lock()
	sent = nil
	mu.Unlock()
	if w := call(mux, "POST", "/console/send", map[string]any{"as": map[string]string{"id": "u1", "name": "Uma"},
		"conversation": map[string]string{"id": "D1", "type": "dm"}, "text": "hello"}); w.Code != 200 {
		t.Fatalf("send: %d %s", w.Code, w.Body)
	}
	waitUntil(t, "the message said", func() bool { return said("messages") })
	_ = json.Unmarshal(call(mux, "GET", "/card", nil).Body.Bytes(), &v)
	if v.In != 1 || v.LastIn == nil || v.LastIn.Who != "Uma" || v.LastIn.Where != "DM" || v.LastIn.Text != "" || v.LastIn.At == 0 {
		t.Fatalf("after a message: %+v (last in %+v)", v, v.LastIn)
	}
	if w := call(mux, "GET", "/card", nil); w.Header().Get("ETag") == etag {
		t.Fatal("the ETag did not change with the card")
	}
	// another role than the tile's own (a bound tile, a reader's call) reads nothing
	r = httptest.NewRequest("GET", "/card", nil)
	r.Header.Set("X-XBin-From", "apps/other")
	r.Header.Set("X-XBin-Role", "reader")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, r)
	if rec.Code != 403 {
		t.Fatalf("a reader's GET /card: %d", rec.Code)
	}
}
