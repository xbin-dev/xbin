//go:build linux && integration

package isolated

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/test/xbindtest"
)

// xbinTileModeBuilt says the agent template's backend is a tile's coding
// agent in tile mode (XBIN_AGENT_MODE=tile: an ACP agent on its stdio,
// builtin-templates/agent/_backend/tile_mode.go) and not the stub that
// exits 3. TestXbinAgentRealBinary skips while it is false: turn it on
// with the merge that makes tile mode real (D342).
const xbinTileModeBuilt = true

// covers D342 — xbin Agent end to end on the real program: an xbind as a
// release runs (this tree's binary with the release's sealed builds beside
// it, --isolate, auth, no --dev), the workspace agent's own build bound
// into the session's sandbox and started in tile mode, hack/fakeopenai as
// the LLM connector's one upstream. A start that names no coding agent
// opens xbin Agent, working without asking (auto: a confined sandbox,
// D312); a prompt gets the scripted model's answer; the session lists in
// history and resumes.
func TestXbinAgentRealBinary(t *testing.T) {
	if !xbinTileModeBuilt {
		t.Skip("xbin Agent's tile mode is still the stub (builtin-templates/agent/_backend/tile_mode.go): turn xbinTileModeBuilt on with the merge that builds it")
	}
	a := xbindtest.Require(t).WithSealedBuilds(t)
	d := xbindtest.Start(t, a, xbindtest.Options{Auth: true, Production: true, Env: []string{"XBIN_VAULT_PASSPHRASE=xbindtest-vault"}})
	fake := xbindtest.FakeOpenAI(t, a)
	d.Must(t, "PUT", "/api/xbin/llm/upstreams/fake", map[string]any{"baseURL": fake + "/v1", "key": "sk-fake-XBINAGENT-0000"}, 200)
	d.Must(t, "PUT", "/api/xbin/llm/config", map[string]any{"defaults": map[string]any{"model": "fake/fake-chat"}}, 200)
	const tile, pw = "apps/xa", "pw-alice-x1a9"
	d.WriteTile(t, tile, map[string]string{"xbin.json": `{"title": "xbin Agent"}`, "index.html": `<!doctype html><title>xa</title>`})
	d.AddUser(t, "alice", pw, "user", map[string]string{tile: "terminal"}, map[string]any{"termNet": true, "termApi": true})
	alice := xbindtest.Header{K: "Authorization", V: "Bearer " + d.Login(t, "alice", pw)}

	var rows []struct {
		ID, Unavailable string
		Default         bool
	}
	d.Must(t, "GET", "/api/xbin/agent/providers?cwd="+tile+"&all=1", nil, 200, alice).Decode(t, &rows)
	if len(rows) == 0 || rows[0].ID != "xbin" || rows[0].Unavailable != "" || !rows[0].Default {
		t.Fatalf("the providers: %+v", rows)
	}
	var info struct{ ID, Provider, Mode string }
	d.Must(t, "POST", "/api/xbin/term/sessions", map[string]any{"cwd": tile, "kind": "agent"}, 200, alice).Decode(t, &info)
	if info.Provider != "xbin" || info.Mode != "auto" {
		t.Fatalf("a start that names none: %+v", info)
	}
	type ev struct {
		Seq  uint64
		Type string
		Data map[string]any
	}
	since := uint64(0)
	read := func(id string) []ev {
		var o struct{ Events []ev }
		d.Must(t, "GET", fmt.Sprintf("/api/xbin/term/sessions/%s/events?since=%d", id, since), nil, 200, alice).Decode(t, &o)
		for _, e := range o.Events {
			since = e.Seq
		}
		return o.Events
	}
	status := func(id string) string {
		var o struct{ Session struct{ Status string } }
		d.Must(t, "GET", "/api/xbin/term/sessions/"+id, nil, 200, alice).Decode(t, &o)
		return o.Session.Status
	}
	xbindtest.Eventually(t, 2*time.Minute, "xbin Agent idle", func() (bool, string) {
		s := status(info.ID)
		return s == "idle", s
	})
	d.Must(t, "POST", "/api/xbin/term/sessions/"+info.ID+"/prompt", map[string]any{"text": "hello"}, 200, alice)
	var said strings.Builder
	xbindtest.Eventually(t, 2*time.Minute, "the turn's end", func() (bool, string) {
		for _, e := range read(info.ID) {
			if e.Type == "message.delta" && e.Data["role"] == "agent" {
				s, _ := e.Data["text"].(string)
				said.WriteString(s)
			}
			if e.Type == "turn.end" {
				return true, ""
			}
		}
		return false, said.String()
	})
	if !strings.Contains(said.String(), "Hello from the fake model") {
		t.Fatalf("the answer: %q", said.String())
	}
	d.Must(t, "DELETE", "/api/xbin/term/sessions/"+info.ID, nil, 204, alice)
	var hist []struct {
		ID, Provider string
		Loadable     bool
	}
	xbindtest.Eventually(t, 30*time.Second, "its history", func() (bool, string) {
		d.Must(t, "GET", "/api/xbin/agent/history?cwd="+tile, nil, 200, alice).Decode(t, &hist)
		return len(hist) == 1, fmt.Sprint(hist)
	})
	if hist[0].Provider != "xbin" || !hist[0].Loadable {
		t.Fatalf("history: %+v", hist)
	}
	var again struct{ ID, Provider string }
	d.Must(t, "POST", "/api/xbin/term/sessions", map[string]any{"cwd": tile, "kind": "agent", "resume": hist[0].ID}, 200, alice).Decode(t, &again)
	// session/load streamed the earlier turn back: its prompt and its answer
	// are in the resumed session's log (the hub says `replayed` once; the
	// log keeps the entries: internal/term/agentpage.go)
	since = 0
	var replayed strings.Builder
	xbindtest.Eventually(t, 2*time.Minute, "the resumed session's replay", func() (bool, string) {
		for _, e := range read(again.ID) {
			if e.Type == "message.delta" {
				s, _ := e.Data["text"].(string)
				replayed.WriteString(fmt.Sprintf("[%v] %s\n", e.Data["role"], s))
			}
		}
		r := replayed.String()
		return strings.Contains(r, "[user] hello") && strings.Contains(r, "Hello from the fake model") && status(again.ID) == "idle", r
	})
	b, _ := json.Marshal(again)
	if again.Provider != "xbin" {
		t.Fatalf("resumed: %s", b)
	}
}
