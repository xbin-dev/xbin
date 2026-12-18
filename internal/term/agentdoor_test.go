package term

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	xbin "github.com/xbin-dev/xbin"
	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/agenttools"
	"github.com/xbin-dev/xbin/internal/auth"
)

// doorTools is boot's registry (xbin_docs over the embedded docs) plus
// whoami: the session as the daemon describes it to a tool.
func doorTools(t *testing.T) *agenttools.Registry {
	t.Helper()
	r := agenttools.New("test")
	r.MustRegister(agenttools.Docs(func() fs.FS { return xbin.DocsFS() }))
	r.MustRegister(agenttools.Tool{Name: "whoami", Description: "the calling session", Schema: json.RawMessage(`{"type":"object"}`),
		Handle: func(ctx context.Context, s agenttools.Session, args json.RawMessage) (agenttools.Result, error) {
			p, ok := s.Who()
			return agenttools.Result{Text: fmt.Sprintf("id=%s tile=%s person=%s provider=%s net=%s api=%v principal=%v:%s:%s",
				s.ID, s.Tile, s.Person, s.Provider, s.Net, s.API, ok, p.Component, p.Via)}, nil
		}})
	return r
}

// say prompts and returns the agent's first message of the turn.
func (r *agentRig) say(t *testing.T, id, prompt string) string {
	t.Helper()
	if _, err := r.m.AgentPrompt(context.Background(), id, prompt); err != nil {
		t.Fatalf("prompt %q: %v", prompt, err)
	}
	var said strings.Builder
	deadline := time.After(30 * time.Second)
	for {
		select {
		case e := <-r.events:
			if e.ID != id {
				continue
			}
			if e.Type == agent.EvMessageDelta && edata(e.Event)["role"] == "agent" {
				said.WriteString(edata(e.Event)["text"].(string))
			}
			if e.Type == agent.EvTurnEnd {
				return said.String()
			}
		case <-deadline:
			t.Fatalf("the turn did not end: %q", said.String())
		}
	}
}

// The door end to end, isolation off: the session/new of a real agent
// session names xbind's one MCP server (the real bx, __agent-mcp, the
// socket in a 0700 directory of its own); the scripted agent starts it
// with an empty environment, as Codex does; initialize, tools/list and
// tools/call travel bx → the real agent host → the daemon → the registry
// and back; the tool sees the session the daemon knows; the log has each
// call; the directory goes with the session.
func TestAgentDoorEndToEnd(t *testing.T) {
	r := newAgentRig(t)
	r.m.AgentTools = doorTools(t)
	logs := captureLog(t) // tail_test.go
	var mu sync.Mutex
	var cfgs []agent.Config
	onAgentConfig = func(c agent.Config) { mu.Lock(); cfgs = append(cfgs, c); mu.Unlock() }
	t.Cleanup(func() { onAgentConfig = nil })

	info, code, err := r.m.OpenAgent(auth.Principal{Owner: true}, "apps/x", "none", "fake", "", "", "", nil)
	if err != nil || code != 200 {
		t.Fatalf("open: %d %v", code, err)
	}
	r.until(t, func(e SessionEvent) bool {
		return e.Type == agent.EvStatus && edata(e.Event)["status"] == agent.StatusIdle
	})
	mu.Lock()
	servers := cfgs[0].MCPServers
	mu.Unlock()
	if len(servers) != 1 || servers[0].Name != "xbin" || servers[0].Command != bxBin || len(servers[0].Args) != 3 ||
		servers[0].Args[0] != "__agent-mcp" || servers[0].Args[1] != "--sock" || servers[0].Env == nil || len(servers[0].Env) != 0 {
		t.Fatalf("the server session/new names: %+v", servers)
	}
	sock := servers[0].Args[2]
	dir := filepath.Dir(sock)
	if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o700 || !strings.HasPrefix(filepath.Base(dir), "xbin-door-") {
		t.Fatalf("the socket's directory %s: %v %v", dir, fi, err)
	}
	if fi, err := os.Lstat(sock); err != nil || fi.Mode()&fs.ModeSocket == 0 || fi.Mode().Perm() != 0o600 {
		t.Fatalf("the socket %s: %v %v", sock, fi, err)
	}

	said := r.say(t, info.ID, `mcp xbin_docs {"query":"deployment rollback"}`)
	if !strings.Contains(said, "mcp xbin: server=xbin protocol=2025-06-18 tools=xbin_docs,whoami instructions=") ||
		!strings.Contains(said, "| xbin_docs: ") || !strings.Contains(said, `page(s) hold all of "deployment rollback"`) {
		t.Fatalf("the agent's MCP client said: %q", said)
	}
	said = r.say(t, info.ID, "mcp whoami")
	if want := "| whoami: id=" + info.ID + " tile=apps/x person=owner provider=fake net=none api=false principal=false::"; !strings.Contains(said, want) {
		t.Fatalf("the session a tool sees: %q, want %q", said, want)
	}
	said = r.say(t, info.ID, `mcp nope {}`)
	if !strings.Contains(said, `| nope: error there is no tool "nope"`) {
		t.Fatalf("an unknown tool: %q", said)
	}
	log := logs.String()
	for _, want := range []string{"agent tools: initialize", "agent tools: list", "agent tool call", "session=" + info.ID, "tool=xbin_docs", "tool=whoami", `client="fakeacp 1"`} {
		if !strings.Contains(log, want) {
			t.Fatalf("xbind's log lacks %q:\n%s", want, log)
		}
	}
	if strings.Contains(log, "deployment rollback") {
		t.Fatalf("a call's arguments reached xbind's log:\n%s", log)
	}

	_, st, err := r.m.agentOf(info.ID)
	if err != nil {
		t.Fatal(err)
	}
	gone := st.gone
	r.m.Kill(info.ID)
	select {
	case <-gone:
	case <-time.After(10 * time.Second):
		t.Fatal("the session did not end")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("the door's directory outlived the session: %v", err)
	}
}

// Without a registry the server still starts, and says there are none.
func TestAgentDoorWithoutTools(t *testing.T) {
	r := newAgentRig(t)
	info, code, err := r.m.OpenAgent(auth.Principal{Owner: true}, "apps/x", "", "fake", "", "", "", nil)
	if err != nil || code != 200 {
		t.Fatalf("open: %d %v", code, err)
	}
	r.until(t, func(e SessionEvent) bool {
		return e.Type == agent.EvStatus && edata(e.Event)["status"] == agent.StatusIdle
	})
	if said := r.say(t, info.ID, "mcp"); !strings.Contains(said, "initialize: rpc -32601: this xbind offers no tools to agent sessions") {
		t.Fatalf("no registry: %q", said)
	}
}

// The door's setup per kind of session: isolated, the socket under the
// sandbox's own /tmp and the bound bx (nothing made on the host); not,
// xbind's bx and a 0700 directory the session's cleanup removes. Either
// way the provider's MCPEnv joins the agent's environment, sorted.
func TestOpenDoorSetup(t *testing.T) {
	m := NewManager(t.TempDir(), nil)
	m.BxPath = "/host/bin/bx"
	prov := agent.Provider{ID: "gemini", MCPEnv: map[string]string{"B_VAR": "2", "A_VAR": "1"}}

	m.Isolate = true
	s := &Session{ID: "0123abcd", agent: &agentState{}}
	d := m.openDoor(s, prov)
	if d.sock != "/tmp/xbin-door-0123abcd/mcp.sock" || len(d.servers) != 1 || d.servers[0].Command != agentHostPath ||
		strings.Join(d.servers[0].Args, " ") != "__agent-mcp --sock /tmp/xbin-door-0123abcd/mcp.sock" || s.agent.doorDir != "" || s.cleanup != nil {
		t.Fatalf("isolated: %+v, dir %q", d, s.agent.doorDir)
	}
	if strings.Join(d.env, " ") != "A_VAR=1 B_VAR=2" {
		t.Fatalf("env: %q", d.env)
	}

	m.Isolate = false
	t.Setenv("TMPDIR", t.TempDir())
	s = &Session{ID: "0123abcd", agent: &agentState{}}
	d = m.openDoor(s, prov)
	dir := filepath.Dir(d.sock)
	if d.servers[0].Command != "/host/bin/bx" || s.agent.doorDir != dir || len(d.sock) > 107 {
		t.Fatalf("not isolated: %+v, dir %q", d, s.agent.doorDir)
	}
	if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("its directory: %v %v", fi, err)
	}
	s.cleanup()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("the cleanup left %s: %v", dir, err)
	}
	// no bx to name: no server, the session runs without
	m.BxPath = ""
	s = &Session{ID: "x", agent: &agentState{}}
	if d := m.openDoor(s, prov); len(d.servers) != 0 || d.sock != "" || d.call == nil || s.agent.doorDir != "" {
		t.Fatalf("no bx: %+v", d)
	}
}

// covers D369 — what xbind tells a coding agent about its tile at the
// start of a session reaches the agent through its MCP server's
// instructions: on a tile without an icon, the line that has one drawn;
// on a tile with one, nothing. (The scripted agent says what the server's
// instructions say; the note is the server's, stubbed here.)
func TestAgentDoorTellsAMissingIcon(t *testing.T) {
	r := newAgentRig(t)
	tools := doorTools(t)
	var drawn atomic.Bool
	tools.AddNote(func(s agenttools.Session) string {
		if s.Tile != "apps/x" || drawn.Load() {
			return ""
		}
		return "This tile has no icon of its own yet: give the job to a sub-agent of your own."
	})
	r.m.AgentTools = tools
	open := func() string {
		info, code, err := r.m.OpenAgent(auth.Principal{Owner: true}, "apps/x", "none", "fake", "", "", "", nil)
		if err != nil || code != 200 {
			t.Fatalf("open: %d %v", code, err)
		}
		r.until(t, func(e SessionEvent) bool {
			return e.Type == agent.EvStatus && edata(e.Event)["status"] == agent.StatusIdle
		})
		return info.ID
	}
	id := open()
	said := r.say(t, id, "mcp-instructions")
	if !strings.Contains(said, "mcp xbin: instructions: This server is xbind's own") ||
		!strings.Contains(said, "\n\nThis tile has no icon of its own yet: give the job to a sub-agent of your own.") {
		t.Fatalf("without an icon the agent was told: %q", said)
	}
	r.m.Kill(id)
	drawn.Store(true)
	id = open()
	if said := r.say(t, id, "mcp-instructions"); !strings.Contains(said, "This server is xbind's own") || strings.Contains(said, "icon") {
		t.Fatalf("with an icon the agent was told: %q", said)
	}
}
