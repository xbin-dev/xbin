package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/term"
	"github.com/xbin-dev/xbin/internal/users"
)

// DELETE /ws/term?session= over HTTP, on a live shell: carol's credential of
// another tile (a session there, that tile's page) doesn't end it; a session
// of hers on its own tile does, and she herself, also once she has no
// terminal level left at all. The rule itself, whole: term's
// TestWhoMayEndASession.
func TestTermKillThroughATilesCredential(t *testing.T) {
	h, s := impServer(t)
	root := t.TempDir()
	for _, d := range []string{"x", "y"} {
		if err := os.MkdirAll(filepath.Join(root, "apps", d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	m := term.NewManager(root, nil)
	rec := &recTokens{a: s.Auth}
	m.Tokens = rec
	closed := make(chan string, 4)
	m.OnChange = func(op, _, id, _ string) {
		if op == "close" {
			closed <- id
		}
	}
	s.Term, s.Hub = m, events.NewHub()
	if _, err := s.Auth.Users.Upsert(users.User{ID: "carol", Role: users.RoleUser, TermAPI: true,
		Tiles: map[string]string{"apps/x": users.LevelTerminal, "apps/y": users.LevelTerminal}}, "pw-carol-1"); err != nil {
		t.Fatal(err)
	}
	carol := s.Auth.NewSession("carol", "")
	open := func(tile string) (id, token string) {
		t.Helper()
		had := map[string]bool{}
		for _, row := range m.List() {
			had[row["id"].(string)] = true
		}
		ws := withCookie("GET", "/ws/term?cwd="+tile, "", carol)
		p, ok := s.Auth.FromRequest(ws)
		if !ok {
			t.Fatal("carol's session didn't authenticate")
		}
		m.ServeWS(httptest.NewRecorder(), ws.WithContext(auth.WithPrincipal(ws.Context(), p))) // (no socket here: the session stays, with no client)
		for _, row := range m.List() {
			if sid := row["id"].(string); !had[sid] {
				return sid, rec.last()
			}
		}
		t.Fatalf("no session on %s", tile)
		return "", ""
	}
	waitClosed := func(id string) {
		t.Helper()
		select {
		case got := <-closed:
			if got != id {
				t.Fatalf("%s ended, not %s", got, id)
			}
		case <-time.After(8 * time.Second):
			t.Fatalf("%s did not end", id)
		}
	}
	onX, _ := open("apps/x")
	_, besideX := open("apps/x")
	onY, tokenY := open("apps/y")
	end := func(id, hdrName, value string) int {
		r := httptest.NewRequest("DELETE", "/ws/term?session="+id, nil)
		r.Header.Set(hdrName, value)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	page := func(tile string) string { return s.Auth.MintFrameToken(tile, "carol", time.Minute) }
	for name, got := range map[string]int{
		"her session on apps/y": end(onX, "Authorization", "Bearer "+tokenY),
		"apps/y's page":         end(onX, auth.FrameTokenHeader, page("apps/y")),
		"apps/x's own page":     end(onX, auth.FrameTokenHeader, page("apps/x")),
	} {
		if got != http.StatusForbidden {
			t.Errorf("%s ends her session on apps/x: %d", name, got)
		}
	}
	if len(m.List()) != 3 {
		t.Fatalf("sessions left: %v", m.List())
	}
	if got := end(onX, "Authorization", "Bearer "+besideX); got != http.StatusNoContent {
		t.Fatalf("a session of hers on apps/x: %d", got)
	}
	waitClosed(onX)
	// she lost every terminal level she had: her process is still hers to end
	u, _ := s.Auth.Users.Get("carol")
	u.Tiles = map[string]string{}
	if _, err := s.Auth.Users.Upsert(*u, ""); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, withCookie("DELETE", "/ws/term?session="+onY, "", carol))
	if w.Code != http.StatusNoContent {
		t.Fatalf("carol herself: %d %s", w.Code, strings.TrimSpace(w.Body.String()))
	}
	waitClosed(onY)
	for _, row := range m.List() { // the one beside: its teardown writes under root
		m.Kill(row["id"].(string))
		waitClosed(row["id"].(string))
	}
}
