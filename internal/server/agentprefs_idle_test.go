package server

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

// covers D327 — when a person's workspace agent summarises a conversation
// that has rested is their own preference: their session sets it through
// /agent/prefs (a choice, or another duration the engine takes; anything
// else refused with the choices named); nobody else's credentials do.
func TestIdleCompactPreferenceRoutes(t *testing.T) {
	h, s := prefsServer(t)
	alice, bob := s.Auth.NewSession("alice", ""), s.Auth.NewSession("bob", "")
	do := func(sid, method, body string) (int, string) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, withCookie(method, "/api/xbin/agent/prefs", body, sid))
		return w.Code, strings.TrimSpace(w.Body.String())
	}
	if c, b := do(alice, "GET", ""); c != 200 || strings.Contains(b, "idleCompact") {
		t.Fatalf("unset by default (six hours, said by whoever reads it): %d %s", c, b)
	}
	if c, b := do(alice, "PUT", `{"idleCompact":"1d"}`); c != 200 || !strings.Contains(b, `"idleCompact":"1d"`) {
		t.Fatalf("set: %d %s", c, b)
	}
	if c, b := do(alice, "PUT", `{"idleCompact":"90m"}`); c != 200 || !strings.Contains(b, `"idleCompact":"90m"`) {
		t.Fatalf("a duration of the API's: %d %s", c, b)
	}
	if c, b := do(alice, "PUT", `{"idleCompact":"1w"}`); c != 400 || !strings.Contains(b, `\"1h\", \"6h\" (the default), \"1d\", \"7d\" or \"off\"`) {
		t.Fatalf("a duration the engine wouldn't take: %d %s", c, b)
	}
	if c, b := do(alice, "GET", ""); c != 200 || !strings.Contains(b, `"idleCompact":"90m"`) {
		t.Fatalf("reads back: %d %s", c, b)
	}
	if c, b := do(bob, "GET", ""); c != 200 || strings.Contains(b, "idleCompact") {
		t.Fatalf("another person's: %d %s", c, b)
	}
	for name, tok := range map[string]string{
		"a tile terminal's token": s.Auth.MintTerminal("apps/x", "alice"),
		"the root token":          s.Auth.OwnerTokenValue(),
	} {
		r := httptest.NewRequest("PUT", "/api/xbin/agent/prefs", strings.NewReader(`{"idleCompact":"off"}`))
		r.Header.Set("Authorization", "Bearer "+tok)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Errorf("%s set it: %d %s", name, w.Code, w.Body.String())
		}
	}
	if got := s.AgentPrefs.IdleCompact("alice"); got != "90m" {
		t.Fatalf("a refused write changed it: %q", got)
	}
	if c, b := do(alice, "PUT", `{"idleCompact":null}`); c != 200 || strings.Contains(b, "idleCompact") {
		t.Fatalf("null: unset again: %d %s", c, b)
	}
}

// covers D327 — the workspace agent learns its person's preference from
// the state it already reads (GET /delegate/state, where their pause and
// their web and MCP switches are), and its delegated calls can't change it
// or read the rest of the preferences: /agent/prefs is its person's own.
func TestIdleCompactAgentReadsNeverSets(t *testing.T) {
	w := delegateWorld(t)
	state := func(c cred) map[string]any {
		t.Helper()
		rec := w.do(w.full, "GET", "/api/xbin/delegate/state", "", c)
		if rec.Code != 200 {
			t.Fatalf("the agent's state read: %d %s", rec.Code, rec.Body.String())
		}
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}
	if st := state(delegateCred("d-alice")); st["idleCompact"] != nil {
		t.Fatalf("unset: absent from the state (%v)", st["idleCompact"])
	}
	if rec := w.do(w.full, "PUT", "/api/xbin/agent/prefs", `{"idleCompact":"1d"}`, w.cookie("alice")); rec.Code != 200 {
		t.Fatalf("alice sets it: %d %s", rec.Code, rec.Body.String())
	}
	if st := state(delegateCred("d-alice")); st["idleCompact"] != "1d" {
		t.Fatalf("alice's agent reads it in its state: %v", st["idleCompact"])
	}
	if st := state(w.cookie("alice")); st["idleCompact"] != "1d" {
		t.Fatalf("…as her own chrome does: %v", st["idleCompact"])
	}
	if st := state(delegateCred("d-bob")); st["idleCompact"] != nil {
		t.Fatalf("bob's agent reads alice's: %v", st["idleCompact"])
	}
	for _, c := range []struct{ method, body string }{{"PUT", `{"idleCompact":"off"}`}, {"PUT", `{"idleCompact":null}`}, {"GET", ""}} {
		for name, cr := range map[string]cred{"under a conversation's handle": delegateCred("d-alice"), "bare": delegateCredBare("d-alice")} {
			if rec := w.do(w.full, c.method, "/api/xbin/agent/prefs", c.body, cr); rec.Code != 403 {
				t.Errorf("the agent (%s), %s /agent/prefs %s: %d %s", name, c.method, c.body, rec.Code, rec.Body.String())
			}
		}
	}
	if got := w.s.AgentPrefs.IdleCompact("alice"); got != "1d" {
		t.Fatalf("the agent's write landed: %q", got)
	}
	// the class tables say so for every way in, not only this one
	if cl, ok := DelegateClasses()["PUT /agent/prefs"]; !ok || cl.Allowed() {
		t.Fatalf("PUT /agent/prefs in the delegation table: %+v %v", cl, ok)
	}
	if cl := DelegateClasses()["GET /agent/prefs"]; cl.Allowed() {
		t.Fatalf("GET /agent/prefs in the delegation table: %+v", cl)
	}
	if PartitionClasses()["PUT /agent/prefs"] != PersonOnly {
		t.Fatalf("PUT /agent/prefs in the partition table: %v", PartitionClasses()["PUT /agent/prefs"])
	}
}
