package server

import (
	"net/http/httptest"
	"testing"
)

// The workspace's root sends a signed-in person on to the shell — with the
// link's query. /?tile=…&session=… is how /xbin/agent opens a tile agent's
// session (a waiting session's Open, and Sign in… on one that waits for its
// person's sign-in, D267) and how the agent's page hands a tile to its own
// agent (/?tile=…): the redirect dropped the query, and the shell opened on
// its home screen without the tile (found driving D267 in a browser). Only
// the query travels: the path stays the shell's.
func TestRootKeepsTheLinksQuery(t *testing.T) {
	h, s := impServer(t)
	alice := s.Auth.NewSession("alice", "")
	for path, want := range map[string]string{
		"/":                                      "/c/root/",
		"/?tile=apps/eui&session=c4ef955a451af6": "/c/root/?tile=apps/eui&session=c4ef955a451af6",
		"/?tile=apps%2Feui":                      "/c/root/?tile=apps%2Feui",
		"/?next=//evil.example/x":                "/c/root/?next=//evil.example/x",
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, withCookie("GET", path, "", alice))
		if w.Code != 302 || w.Header().Get("Location") != want {
			t.Errorf("GET %s: %d → %q, want 302 → %q", path, w.Code, w.Header().Get("Location"), want)
		}
	}
}
