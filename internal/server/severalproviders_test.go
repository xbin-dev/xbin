package server

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
)

// covers D441 — GET /agent/providers for a session on several tiles
// (&tiles=): a coding agent is offered where each of them allows it, and
// the one that doesn't is named; a tile the caller can't read says nothing.
func TestAgentProvidersFollowEachTile(t *testing.T) {
	h, s := termServer(t)
	alice, bob := s.Auth.NewSession("alice", ""), s.Auth.NewSession("bob", "")
	s.Term.AgentGate = func(p auth.Principal, tile, harness string) error {
		if tile == "apps/x" && harness == "gemini" {
			return errors.New("Finance allows these coding agents only: claude (not gemini)")
		}
		return nil
	}
	type row struct {
		ID, Unavailable string
		Default         bool
	}
	get := func(sid, q string) map[string]row {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, withCookie("GET", "/api/xbin/agent/providers"+q, "", sid))
		var rows []row
		if err := json.Unmarshal(w.Body.Bytes(), &rows); w.Code != 200 || err != nil {
			t.Fatalf("providers%s: %d %s", q, w.Code, w.Body.String())
		}
		out := map[string]row{}
		for _, r := range rows {
			out[r.ID] = r
		}
		return out
	}
	if got := get(alice, "?cwd=apps/y&all=1"); got["gemini"].Unavailable != "" {
		t.Fatalf("apps/y alone: %+v", got["gemini"])
	}
	const why = "apps/x: Finance allows these coding agents only: claude (not gemini)"
	for _, q := range []string{"?cwd=apps/y&all=1&tiles=apps/y&tiles=apps/x", "?cwd=apps/y&all=1&tiles=/apps/x/&tiles=apps/x&tiles=no/tile"} {
		if got := get(alice, q); got["gemini"].Unavailable != why || got["claude"].Unavailable != "" {
			t.Errorf("%s: %+v", q, got)
		}
	}
	if got := get(alice, "?cwd=apps/y&tiles=apps/x"); got["gemini"].ID != "" || got["claude"].ID == "" {
		t.Errorf("without all=1 it is left out: %+v", got)
	}
	// the first tile's own reason is said as ever
	if got := get(alice, "?cwd=apps/x&all=1&tiles=apps/y"); got["gemini"].Unavailable != "Finance allows these coding agents only: claude (not gemini)" {
		t.Errorf("the first tile's: %+v", got["gemini"])
	}
	// bob can't read apps/x: he learns nothing of its rules
	if got := get(bob, "?cwd=apps/y&all=1&tiles=apps/x"); got["gemini"].Unavailable != "" {
		t.Errorf("a tile the caller can't read: %+v", got["gemini"])
	}
}
