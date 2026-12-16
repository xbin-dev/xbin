package boot

import (
	"context"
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
// each list, so a change holds at once — to xbin Agent's sessions only.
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
}
