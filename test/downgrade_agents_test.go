//go:build integration

package test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The agents policy across a downgrade (D342, D345; docs/compat.md), beside
// downgrade_test.go's: this xbind switches the workspace's sub-agents off
// and stores a harness list that leaves xbin Agent out; the previous
// release (XBIN_DOWNGRADE_BIN) adds a user — it rewrites users.json whole
// from the keys it knows, which is asserted: it is the premise — and leaves
// data/agents-policy.json, which it never opens, byte for byte as it was;
// this xbind again reads sub-agents off and, where the previous release
// kept the list (v0.3.98 does; one before D229, as v0.3.61, drops every
// agent rule with the rest of the agents key — compat.md §D229), a list
// that still leaves xbin Agent out.

const dgAgentsList = `["claude","codex","gemini","opencode"]`

// covers D342 D345 12-compat — the two facts an older xbind's rewrite of
// users.json used to lose, across a real downgrade and back.
func TestDowngradeAgentsPolicy(t *testing.T) {
	old := downgradeBinOrSkip(t)
	h := startDowngradePlain(t)
	usersFile := filepath.Join(h.ws, "data", "users.json")
	keptFile := filepath.Join(h.ws, "data", "agents-policy.json")

	type policy struct {
		Harnesses json.RawMessage `json:"harnesses"`
		Subagents string          `json:"subagents"`
	}
	get := func(who string) policy {
		t.Helper()
		code, body := h.a.do("GET", "/api/xbin/agents/policy", "")
		var p policy
		if code != 200 || json.Unmarshal([]byte(body), &p) != nil {
			t.Fatalf("%s: GET /agents/policy: %d %s", who, code, body)
		}
		return p
	}
	addUser := func(who, id string) {
		t.Helper()
		if code, body := h.a.do("POST", "/api/xbin/users", `{"id":"`+id+`","role":"user","tiles":{},"password":"pw-`+id+`-7c2"}`); code != 200 {
			t.Fatalf("%s adds %s: %d %s", who, id, code, body)
		}
	}
	read := func(path string) string {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	// this xbind: both facts set
	if code, body := h.a.do("PUT", "/api/xbin/agents/policy", `{"subagents":"off","harnesses":`+dgAgentsList+`}`); code != 200 {
		t.Fatalf("PUT /agents/policy: %d %s", code, body)
	}
	addUser("this xbind", "dga-alice")
	if p := get("this xbind"); p.Subagents != "off" || string(p.Harnesses) != dgAgentsList {
		t.Fatalf("this xbind: %+v", p)
	}
	kept := read(keptFile)
	if !strings.Contains(kept, `"subagents": "off"`) || !strings.Contains(kept, `"xbin"`) {
		t.Fatalf("data/agents-policy.json: %s", kept)
	}

	// the previous release: a user's change rewrites users.json
	h.stop(t)
	h.start(t, old)
	if code, body := h.a.do("GET", "/api/xbin/agents/policy", ""); code == 200 {
		t.Logf("the previous release's policy: %s", body)
	} else {
		t.Logf("the previous release answers GET /agents/policy with %d: it predates D229", code)
	}
	addUser("the previous release", "dga-bob")
	rewritten := read(usersFile)
	var doc struct {
		Users  []struct{ ID string }
		Agents *struct {
			Harnesses json.RawMessage `json:"harnesses"`
		} `json:"agents"`
	}
	if err := json.Unmarshal([]byte(rewritten), &doc); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(doc.Users, func(u struct{ ID string }) bool { return u.ID == "dga-bob" }) ||
		strings.Contains(rewritten, "subagents") || strings.Contains(rewritten, "agentCatalog") {
		t.Fatalf("the premise: the previous release didn't rewrite users.json from the keys it knows:\n%s", rewritten)
	}
	listKept := doc.Agents != nil && len(doc.Agents.Harnesses) > 0 && string(doc.Agents.Harnesses) != `"any"`
	if !listKept {
		t.Logf("the previous release dropped the agent rules whole (an xbind before D229): the list is gone, its catalog record checked below")
	}
	h.stop(t)
	if now := read(keptFile); now != kept {
		t.Fatalf("the previous release changed data/agents-policy.json:\n--- before\n%s\n--- after\n%s", kept, now)
	}

	// this xbind again
	h.start(t, xbindBin)
	p := get("after the upgrade")
	if p.Subagents != "off" {
		t.Errorf("after the upgrade sub-agents read %q: the admin's off was lost", p.Subagents)
	}
	if listKept && string(p.Harnesses) != dgAgentsList {
		t.Errorf("after the upgrade the list reads %s, want %s (xbin Agent left out)", p.Harnesses, dgAgentsList)
	}
	if now := read(keptFile); !strings.Contains(now, `"subagents": "off"`) || !strings.Contains(now, `"xbin"`) {
		t.Errorf("after the upgrade data/agents-policy.json: %s", now)
	}
	// and a write of this xbind's keeps them
	addUser("this xbind again", "dga-carol")
	if p := get("after a write"); p.Subagents != "off" || listKept && string(p.Harnesses) != dgAgentsList {
		t.Errorf("after this xbind's next write: %+v", p)
	}
}
