package boot

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/agenttools"
	"github.com/xbin-dev/xbin/internal/users"
	sdkacp "github.com/xbin-dev/xbin/sdk/acp"
)

// The door boot builds offers the sub-agent tools (D345) by the person's
// own preferences (the store GET/PUT /agent/prefs writes) and the
// workspace's policy (the users store PUT /agents/policy writes) — read at
// each list, so a change holds at once — to xbin Agent's sessions only. A
// downgrade cycle (an older xbind rewrites users.json, dropping what it
// doesn't know) leaves an admin's "off" off: no tools, a spawn refused.
func TestSubagentToolsWiring(t *testing.T) {
	ws := t.TempDir()
	us, err := users.Open(filepath.Join(ws, "data"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := us.Upsert(users.User{ID: "alice", Role: users.RoleUser}, "password1"); err != nil {
		t.Fatal(err)
	}
	st := &State{WS: ws, Users: us, Cfg: &Config{}}
	reg := st.agentTools()
	offered := func(person, provider string) bool {
		out, rerr := reg.Serve(context.Background(), agenttools.Session{ID: "s1", Tile: "apps/x", Person: person, Provider: provider, API: true}, "tools/list", nil)
		if rerr != nil {
			t.Fatal(rerr)
		}
		return strings.Contains(string(out), `"agent_spawn"`)
	}
	if offered("alice", sdkacp.XbinAgentID) {
		t.Fatal("offered before she switched them on")
	}
	if _, err := st.agentPrefs().Update("alice", []byte(`{"subagents":{"on":true}}`)); err != nil { // (the server's store: whose they are, by her account's stamp)
		t.Fatal(err)
	}
	if !offered("alice", sdkacp.XbinAgentID) {
		t.Fatal("not offered once she switched them on")
	}
	for _, p := range []string{"claude", "codex", "opencode", "gemini"} {
		if offered("alice", p) {
			t.Fatalf("offered to %s", p)
		}
	}
	if offered("owner", sdkacp.XbinAgentID) || offered("bob", sdkacp.XbinAgentID) {
		t.Fatal("offered to someone who never switched them on")
	}
	if _, err := us.SetSubagents(false); err != nil {
		t.Fatal(err)
	}
	if offered("alice", sdkacp.XbinAgentID) {
		t.Fatal("offered with the workspace's policy off")
	}
	if _, err := us.SetSubagents(true); err != nil {
		t.Fatal(err)
	}
	if !offered("alice", sdkacp.XbinAgentID) {
		t.Fatal("not offered with the policy back on")
	}

	// the admin switches them off; an older xbind runs and rewrites
	// users.json; this xbind boots again
	if _, err := us.SetSubagents(false); err != nil {
		t.Fatal(err)
	}
	olderXbindRewrite(t, filepath.Join(ws, "data", "users.json"))
	if us, err = users.Open(filepath.Join(ws, "data")); err != nil {
		t.Fatal(err)
	}
	st = &State{WS: ws, Users: us, Cfg: &Config{}}
	reg = st.agentTools()
	if offered("alice", sdkacp.XbinAgentID) {
		t.Fatal("offered after a downgrade cycle, with the admin's policy off")
	}
	out, rerr := reg.Serve(context.Background(), agenttools.Session{ID: "s1", Tile: "apps/x", Person: "alice", Provider: sdkacp.XbinAgentID, API: true},
		"tools/call", json.RawMessage(`{"name":"agent_spawn","arguments":{"task":"look around"}}`))
	if rerr != nil || !strings.Contains(string(out), `"isError":true`) || !strings.Contains(string(out), "not offered") {
		t.Fatalf("a spawn after the downgrade cycle: %s %v", out, rerr)
	}
}

// olderXbindRewrite is an xbind of v0.3.98 or before changing users.json
// (adding a user): it decodes the keys it knows and writes back only those
// — no top-level agentCatalog (D342), no subagents in agents (D345).
func olderXbindRewrite(t *testing.T, path string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	delete(doc, "agentCatalog")
	if raw, ok := doc["agents"]; ok {
		var a struct {
			WorkspaceAgent json.RawMessage `json:"workspaceAgent"`
			Harnesses      json.RawMessage `json:"harnesses"`
			Models         json.RawMessage `json:"models"`
			Web            json.RawMessage `json:"web,omitempty"`
			MCP            json.RawMessage `json:"mcp,omitempty"`
			Credentials    string          `json:"credentials"`
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			t.Fatal(err)
		}
		doc["agents"], _ = json.Marshal(a)
	}
	var people []json.RawMessage
	if err := json.Unmarshal(doc["users"], &people); err != nil {
		t.Fatal(err)
	}
	doc["users"], _ = json.Marshal(append(people, json.RawMessage(`{"id":"dave","name":"dave","role":"user","tiles":{},"passHash":"x","created":1}`)))
	nb, _ := json.MarshalIndent(doc, "", "  ")
	if strings.Contains(string(nb), "subagents") || strings.Contains(string(nb), "agentCatalog") {
		t.Fatalf("the rewrite kept a key the older xbind doesn't know: %s", nb)
	}
	if err := os.WriteFile(path, nb, 0o600); err != nil {
		t.Fatal(err)
	}
}
