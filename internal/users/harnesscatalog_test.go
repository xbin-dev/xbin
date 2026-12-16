package users

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/agentpolicy"
)

// covers D342 — the coding agents' shown/allowed lists of a workspace that
// exists today: a list stored before xbin Agent existed made no choice
// about it, so xbin Agent is shown by every such list (the workspace's
// bounds, an org's own rules, a pin) — and nothing changes for the four
// others; a list that allows nothing still allows nothing. Once a write
// records the catalog (agentCatalog, in data/agents-policy.json), leaving
// xbin Agent out is an admin's choice and stays.
func TestStoredHarnessListsShowANewCodingAgent(t *testing.T) {
	dir := t.TempDir()
	// a users.json as v0.3.98 writes it: no agentCatalog
	old := `{"users":[{"id":"carol","role":"user"}],
		"agents":{"workspaceAgent":"on","harnesses":["claude","codex","opencode"],"models":"any","credentials":"connector-first"},
		"orgs":[
		  {"id":"acme","name":"Acme","created":1,"agents":{"harnesses":["opencode"],"models":"private"},"agentsPin":{"harnesses":["claude","opencode"]}},
		  {"id":"lab","name":"Lab","created":1,"agents":{"harnesses":[]}},
		  {"id":"ops","name":"Ops","created":1,"agents":{"harnesses":"any","workspaceAgent":"off"}}]}`
	path := filepath.Join(dir, "users.json")
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	list := func(r agentpolicy.Rules) string { return r.Harnesses.String() }
	check := func(s *Store, when string, ws, acme, acmePin string) {
		t.Helper()
		if got := list(s.WorkspaceAgents().Rules); got != ws {
			t.Errorf("%s: the workspace's bounds %q, want %q", when, got, ws)
		}
		own, pin := s.OrgAgents("acme")
		if list(own) != acme || list(pin) != acmePin {
			t.Errorf("%s: acme's own %q pin %q, want %q %q", when, list(own), list(pin), acme, acmePin)
		}
		if own, _ := s.OrgAgents("lab"); list(own) != "none" {
			t.Errorf("%s: a list that allows nothing: %q", when, list(own))
		}
		if own, _ := s.OrgAgents("ops"); list(own) != "any" || !own.WorkspaceAgent.IsOff() {
			t.Errorf("%s: any: %+v", when, own)
		}
		if !own.Models.IsPrivate() || s.WorkspaceAgents().Credentials != "connector-first" {
			t.Errorf("%s: another rule changed: %+v %+v", when, own, s.WorkspaceAgents())
		}
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	check(s, "read", "claude, codex, opencode, xbin", "opencode, xbin", "claude, opencode, xbin")
	// what xbind decides with it: xbin Agent allowed on acme's tiles, gemini still not
	tileIn := func(s *Store, h string) bool {
		return agentpolicy.Check(s.OrgAgentLayers("acme"), agentpolicy.Ask{Harness: h}).Allowed
	}
	if !tileIn(s, "xbin") || tileIn(s, "gemini") || tileIn(s, "claude") {
		t.Errorf("acme's tiles: xbin %v gemini %v claude %v", tileIn(s, "xbin"), tileIn(s, "gemini"), tileIn(s, "claude"))
	}
	// read again before any write: the same lists, the file untouched
	if b, _ := os.ReadFile(path); string(b) != old {
		t.Fatal("reading wrote the file")
	}
	s, _ = Open(dir)
	check(s, "read again", "claude, codex, opencode, xbin", "opencode, xbin", "claude, opencode, xbin")

	// a write records the catalog; an admin's list without xbin Agent is their choice and stays
	known := func(id string) bool { return slices.Contains(agentpolicy.CatalogHarnesses(), id) }
	if _, err := s.SetWorkspaceAgents(agentPatch(t, `{"harnesses":["claude","codex","opencode"]}`), "", known); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, KeptAgentsFile)) // (not users.json, which an older xbind rewrites: keptagents.go)
	var doc struct {
		AgentCatalog []string `json:"agentCatalog"`
	}
	if err := json.Unmarshal(b, &doc); err != nil || !slices.Equal(doc.AgentCatalog, []string{"claude", "codex", "gemini", "opencode", "xbin"}) {
		t.Fatalf("the write didn't record the catalog: %v %v", doc.AgentCatalog, err)
	}
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "agentCatalog") {
		t.Errorf("users.json holds the catalog: %s", b)
	}
	s, _ = Open(dir)
	check(s, "after an admin left it out", "claude, codex, opencode", "opencode, xbin", "claude, opencode, xbin")
	if _, err := s.SetOrgAgents("acme", agentPatch(t, `{"harnesses":["opencode"]}`), known); err != nil {
		t.Fatal(err)
	}
	s, _ = Open(dir)
	check(s, "after acme's admin left it out", "claude, codex, opencode", "opencode", "claude, opencode, xbin")
}

// A store with no list at all records nothing of the catalog.
func TestNoHarnessListNoCatalog(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetWorkspaceAgents(agentPatch(t, `{"models":"private"}`), "", nil); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "users.json")); strings.Contains(string(b), "agentCatalog") {
		t.Errorf("a store with no harness list recorded the catalog: %s", b)
	}
	if _, err := os.Stat(filepath.Join(dir, KeptAgentsFile)); err == nil {
		t.Errorf("a store with no harness list and sub-agents on wrote %s", KeptAgentsFile)
	}
}
