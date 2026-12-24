package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"testing"
	"time"
)

// wsBooted is POST /ws/boot's answer.
type wsBooted struct {
	Session                                    int64
	State, Sessions, Prefs, View, Cards, Empty json.RawMessage
}

// slowModels is an xbind whose connector is still asking a provider which
// models it has: Models answers when released.
type slowModels struct {
	*fakeXbin
	released chan struct{}
}

func (x slowModels) Models(ctx context.Context) (wsModels, error) {
	select {
	case <-x.released:
		return x.fakeXbin.Models(ctx)
	case <-ctx.Done():
		return wsModels{}, ctx.Err()
	}
}

func (x slowModels) DefaultModel(context.Context) string { return wsFakeModel }

// TestWsBootIsThePagesFirstReads: one answer holds what the page would read
// one route after another, each part the route's own, and a person's first
// one makes Main.
func TestWsBootIsThePagesFirstReads(t *testing.T) {
	fx := newWsFix(t)
	boot := func() (b wsBooted) {
		t.Helper()
		fx.json(t, fx.call(t, wsAlice, "POST", "/ws/boot", map[string]any{}), http.StatusOK, &b)
		return b
	}
	same := func(name string, got json.RawMessage, path string) {
		t.Helper()
		var a, b any
		w := fx.call(t, wsAlice, "GET", path, nil)
		if json.Unmarshal(got, &a) != nil || json.Unmarshal(w.Body.Bytes(), &b) != nil || !reflect.DeepEqual(a, b) {
			t.Errorf("%s:\n  %.400s\nand GET %s:\n  %.400s", name, got, path, w.Body)
		}
	}
	b := boot()
	main := fx.main(t)
	if b.Session != main.Run {
		t.Fatalf("the conversation to show: %d, want Main, %d", b.Session, main.Run)
	}
	check := func(b wsBooted) {
		t.Helper()
		same("sessions", b.Sessions, "/ws/sessions")
		same("prefs", b.Prefs, "/ws/prefs")
		same("view", b.View, fmt.Sprintf("/runs/%d/view?limit=60&bytes=131072&compacted=1", b.Session))
		same("cards", b.Cards, fmt.Sprintf("/ws/sessions/%d/cards", b.Session))
		same("state", b.State, "/ws/state?models=known")
	}
	check(b)
	same("empty", b.Empty, fmt.Sprintf("/ws/empty?session=%d", b.Session))

	// the conversation last shown, with something said in it
	var made struct {
		Session struct {
			ID int64 `json:"id"`
		} `json:"session"`
	}
	fx.json(t, fx.call(t, wsAlice, "POST", "/ws/sessions", map[string]any{"name": "Trips"}), http.StatusOK, &made)
	if w := fx.call(t, wsAlice, "PUT", "/ws/prefs", map[string]any{"lastSession": made.Session.ID}); w.Code != http.StatusOK {
		t.Fatalf("PUT /ws/prefs: %d %s", w.Code, w.Body)
	}
	if _, err := fx.ag.db.addMessage(&Message{RunID: made.Session.ID, Role: "user", Content: "hello"}); err != nil {
		t.Fatal(err)
	}
	b = boot()
	if b.Session != made.Session.ID {
		t.Fatalf("the conversation to show: %d, want the last one shown, %d", b.Session, made.Session.ID)
	}
	if b.Empty != nil {
		t.Error("what an empty conversation shows was computed for one that isn't")
	}
	check(b)

	// a last one that is gone: Main
	if err := fx.ag.db.putSetting(wsPrefsKey, `{"lastSession": 999}`); err != nil {
		t.Fatal(err)
	}
	if b = boot(); b.Session != main.Run {
		t.Errorf("with the last one gone: %d, want Main", b.Session)
	}
}

// TestWsBootIsTheirsAlone: it answers its person, and makes nothing for
// anyone else; what xbind refuses it leaves to the page.
func TestWsBootIsTheirsAlone(t *testing.T) {
	setMode(t, modeUser, "alice")
	fx := newWsFix(t)
	if w := fx.call(t, caller{from: "user:bob", user: "bob", level: "read"}, "POST", "/ws/boot", map[string]any{}); w.Code != http.StatusForbidden {
		t.Fatalf("somebody else: %d %s", w.Code, w.Body)
	}
	if w := fx.call(t, caller{from: "apps/x"}, "POST", "/ws/boot", map[string]any{}); w.Code < 400 {
		t.Fatalf("a tile: %d %s", w.Code, w.Body)
	}
	fx.x.mu.Lock()
	fx.x.paused = true
	fx.x.mu.Unlock()
	var b wsBooted
	fx.json(t, fx.call(t, wsAlice, "POST", "/ws/boot", map[string]any{}), http.StatusOK, &b)
	if b.Session != 0 || b.View != nil || b.State == nil || b.Sessions == nil {
		t.Errorf("paused before Main was made: %+v", b)
	}
}

// TestWsBootWaitsForNoModel: a provider that takes its time to say which
// models it has keeps nobody from their conversation.
func TestWsBootWaitsForNoModel(t *testing.T) {
	fx := newWsFix(t)
	x := slowModels{fx.x, make(chan struct{})}
	fx.useX(t, x)
	defer close(x.released)
	done := make(chan wsBooted, 1)
	go func() {
		var b wsBooted
		_ = json.Unmarshal(fx.call(t, wsAlice, "POST", "/ws/boot", map[string]any{}).Body.Bytes(), &b)
		done <- b
	}()
	select {
	case b := <-done:
		if b.Session == 0 || b.View == nil {
			t.Errorf("no conversation: %+v", b)
		}
		var st map[string]any
		_ = json.Unmarshal(b.State, &st)
		if st["mode"] != wsModeValue || st["models"] != nil {
			t.Errorf("the state: %s", b.State)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("it waits for the provider's models")
	}
}
