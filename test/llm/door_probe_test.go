//go:build linux && integration

package llm

// door_probe_test.go — the door (D343) on the base image's real coding
// agents: claude, codex, gemini and opencode, each in a real xbind agent
// session (isolated, auth on, no network by default), and what reached
// xbind through the one MCP server session/new names for them — read from
// xbind's own log, where the daemon writes each initialize, tools/list and
// tool call with the session's id. Manual: skipped unless
// XBIN_DOOR_PROBE_OUT names a directory for what each case saw. The agents
// are XBIN_TEST_ROOTFS's (or the repo's .rootfs).
//
// Without a model key (the default), codex and opencode run on the LLM
// connector with hack/fakeopenai as its upstream: its "xbin docs" keyword
// calls the door's xbin_docs tool under whatever name the agent's request
// gives it (or through OpenCode's Code Mode tool, execute), so the turn is
// a real tool call — the agent, its MCP client, `bx __agent-mcp`, the agent
// host, the daemon, the registry and back. Codex 0.177 offers its MCP tools
// as a Responses tool namespace (mcp__xbin): with XBIN_DOOR_PROBE_CHAT_ONLY
// the connector's translation offers each of its tools as a chat function
// (mcp__xbin__xbin_docs) and turns the call back into the namespace's, so
// the fake model's call reaches xbind; on the fake's own Responses API
// (which reads no namespace) it doesn't — the probe shows Codex connected,
// and the upstream dump shows how.
// claude and gemini get a saved sign-in with a dummy key: their session
// opens, a model call fails; the probe shows whether their MCP client
// connected at the session's start, or at the first prompt.
//
// With TestHarnessReal's XBIN_HARNESS_REAL_BASE, _MODEL and _KEYFILE, the
// connector's upstream is that model, and codex and opencode are asked in
// words to call xbin_docs: the coordinator's real-model run.
//
//	XBIN_DOOR_PROBE_OUT   where each case's files go (<provider>.events.json,
//	                      .log — the session's text log — .door.txt — xbind's
//	                      log lines for the session) and summary.txt
//	XBIN_DOOR_PROBE_ONLY  a comma list of providers (default: all four)
//	XBIN_DOOR_PROBE_NET   the sessions' network scope (default none)
//	XBIN_DOOR_PROBE_ADDR  xbind's address (default 127.0.0.1:33100); the fake
//	                      upstream takes the next port
//	XBIN_DOOR_PROBE_CHAT_ONLY=1  the fake upstream serves chat completions
//	                      only, so the connector translates a Responses call
//	                      (D244) — as for an upstream like DeepSeek
//
// The fake upstream writes every model request it gets into
// <out>/upstream/ (<n>-chat.json, <n>-responses.json): how each agent
// presents the door's tools to its model.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/test/prebuilt"
	"github.com/xbin-dev/xbin/test/xbindtest"
)

type doorProbeCase struct {
	provider  string
	connector bool   // runs on the LLM connector (else: a saved sign-in with a dummy key)
	dummy     string // that dummy key
}

func TestDoorProbe(t *testing.T) {
	out := os.Getenv("XBIN_DOOR_PROBE_OUT")
	if out == "" {
		t.Skip("no XBIN_DOOR_PROBE_OUT: the door's probe on the real coding agents is manual")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	a := xbindtest.Require(t)
	addr := os.Getenv("XBIN_DOOR_PROBE_ADDR")
	if addr == "" {
		addr = "127.0.0.1:33100"
	}
	netScope := os.Getenv("XBIN_DOOR_PROBE_NET")
	if netScope == "" {
		netScope = "none"
	}
	base, model, keyFile := os.Getenv("XBIN_HARNESS_REAL_BASE"), os.Getenv("XBIN_HARNESS_REAL_MODEL"), os.Getenv("XBIN_HARNESS_REAL_KEYFILE")
	real := base != ""
	key := ""
	if real {
		if model == "" || keyFile == "" {
			t.Fatal("XBIN_HARNESS_REAL_MODEL and XBIN_HARNESS_REAL_KEYFILE are needed with XBIN_HARNESS_REAL_BASE")
		}
		keyFile, _ = filepath.Abs(keyFile)
		kb, err := os.ReadFile(keyFile)
		if err != nil {
			t.Fatalf("the key file: %v", err)
		}
		key = strings.TrimSpace(string(kb))
	} else {
		base, model = doorProbeFake(t, a, addr, filepath.Join(out, "upstream"), os.Getenv("XBIN_DOOR_PROBE_CHAT_ONLY") == "1")+"/v1", "fake-chat"
	}
	dir, err := os.MkdirTemp("", "xbindtest-door-probe-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { xbindtest.RemoveTree(dir) })
	upstream := map[string]any{"baseURL": base, "models": []string{model}, "private": true}
	if real {
		upstream["keyFile"] = keyFile
	} else {
		fk := filepath.Join(dir, "fake.key")
		_ = os.WriteFile(fk, []byte("sk-fake-door-probe-0000\n"), 0o600)
		upstream["keyFile"] = fk
	}
	host, _ := json.Marshal(map[string]any{
		"upstreams": map[string]any{"probe": upstream},
		"defaults":  map[string]any{"model": "probe/" + model},
		"quotas":    map[string]any{"default": map[string]any{"tokensPerDay": 6_000_000}},
	})
	hostFile := filepath.Join(dir, "llm.json")
	if err := os.WriteFile(hostFile, host, 0o600); err != nil {
		t.Fatal(err)
	}
	d := xbindtest.Start(t, a, xbindtest.Options{Auth: true, WS: filepath.Join(dir, "ws"), Addr: addr, Env: []string{"XBIN_LLM_CONFIG=" + hostFile}})
	const tile = "apps/door"
	d.WriteTile(t, tile, map[string]string{"xbin.json": `{"title": "Door probe"}`, "index.html": `<!doctype html><title>door</title>`})
	d.AddUser(t, "alice", pw, "user", map[string]string{tile: "terminal"}, map[string]any{"termNet": true, "termApi": true})
	alice := bearer(d.Login(t, "alice", pw))
	d.Must(t, "POST", "/api/xbin/owner", map[string]any{"tile": tile, "to": "user:alice"}, 200) // hers alone: her saved sign-ins serve there

	cases := []doorProbeCase{
		{provider: "claude", dummy: "sk-ant-api03-DOOR-PROBE-not-a-key-0000000000000000"},
		{provider: "codex", connector: true},
		{provider: "gemini", dummy: "AIzaDOORPROBEnotakey00000000000000000000"},
		{provider: "opencode", connector: true},
	}
	only := os.Getenv("XBIN_DOOR_PROBE_ONLY")
	var summary []string
	for _, c := range cases {
		if only != "" && !slices.Contains(strings.Split(only, ","), c.provider) {
			continue
		}
		if !c.connector {
			r := d.Call(t, "POST", "/api/xbin/agent/signins", map[string]any{"harness": c.provider, "secret": c.dummy, "name": "door probe (not a key)", "default": true}, alice)
			if r.Status != 201 {
				t.Logf("door-probe %s: the dummy sign-in was refused (%d %s): the session runs signed out", c.provider, r.Status, r)
			}
		}
		t.Run(c.provider, func(t *testing.T) {
			summary = append(summary, runDoorProbe(t, d, alice, tile, netScope, out, key, real, c))
		})
	}
	_ = os.WriteFile(filepath.Join(out, "summary.txt"), []byte(strings.Join(summary, "\n")+"\n"), 0o644)
}

// doorProbeFake starts hack/fakeopenai on the port after addr's, dumping
// each request into dump.
func doorProbeFake(t *testing.T, a *xbindtest.Assets, addr, dump string, chatOnly bool) string {
	t.Helper()
	h, p, _ := net.SplitHostPort(addr)
	n, _ := strconv.Atoi(p)
	faddr := net.JoinHostPort(h, strconv.Itoa(n+1))
	bin := filepath.Join(t.TempDir(), "fakeopenai")
	if err := prebuilt.Build(a.Repo, bin, "./hack/fakeopenai", false); err != nil {
		t.Fatalf("building hack/fakeopenai: %v", err)
	}
	args := []string{"-addr", faddr, "-dump", dump}
	if chatOnly {
		args = append(args, "-chat-only")
	}
	cmd := exec.Command(bin, args...)
	var log bytes.Buffer
	cmd.Stdout, cmd.Stderr = &log, &log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _, _ = cmd.Process.Wait() })
	xbindtest.Eventually(t, 20*time.Second, "fakeopenai answering", func() (bool, string) {
		c, err := net.Dial("tcp", faddr)
		if err != nil {
			return false, err.Error()
		}
		c.Close()
		return true, ""
	})
	return "http://" + faddr
}

// runDoorProbe is one provider's case; it answers the summary line.
func runDoorProbe(t *testing.T, d *xbindtest.Daemon, who xbindtest.Header, tile, netScope, out, key string, real bool, c doorProbeCase) string {
	body := map[string]any{"cwd": tile, "kind": "agent", "provider": c.provider, "net": netScope}
	if c.connector {
		body["llm"] = "connector"
	}
	r := d.Call(t, "POST", "/api/xbin/term/sessions", body, who)
	if r.Status != 200 {
		t.Errorf("open %s: %d %s", c.provider, r.Status, r)
		return fmt.Sprintf("%s: not opened (%d %s)", c.provider, r.Status, cut(string(r.Body), 300))
	}
	var info struct{ ID string }
	_ = json.Unmarshal(r.Body, &info)
	t.Cleanup(func() { _ = d.Call(t, "DELETE", "/api/xbin/term/sessions/"+info.ID, nil, who) })
	var all []sessionEvent
	since := uint64(0)
	status, statusDetail := "", ""
	read := func() []sessionEvent {
		var o struct{ Events []sessionEvent }
		d.Must(t, "GET", fmt.Sprintf("/api/xbin/term/sessions/%s/events?since=%d", info.ID, since), nil, 200, who).Decode(t, &o)
		for _, e := range o.Events {
			since = e.Seq
			if e.Type == "status" {
				if s, ok := e.Data["status"].(string); ok {
					status = s
					statusDetail, _ = e.Data["detail"].(string)
				}
			}
		}
		all = append(all, o.Events...)
		return o.Events
	}
	door := func() []string { // xbind's lines for this session
		b, _ := os.ReadFile(d.LogPath())
		var lines []string
		for _, l := range strings.Split(string(b), "\n") {
			if strings.Contains(l, "session="+info.ID) && (strings.Contains(l, "agent tools:") || strings.Contains(l, "agent tool call")) {
				lines = append(lines, l)
			}
		}
		return lines
	}
	has := func(lines []string, what string) bool {
		return slices.ContainsFunc(lines, func(l string) bool { return strings.Contains(l, what) })
	}
	xbindtest.Eventually(t, 3*time.Minute, c.provider+" started", func() (bool, string) {
		read()
		return status == "idle" || status == "error" || status == "exited", status
	})
	started := status
	// an MCP client that connects at the session's start does so now
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) && !(has(door(), "agent tools: initialize") && has(door(), "agent tools: list")) {
		time.Sleep(time.Second)
	}
	atStart := door()
	eager := has(atStart, "agent tools: initialize") && has(atStart, "agent tools: list")

	answer, turnErr, asked := "", "", []string(nil)
	if status == "idle" {
		prompt := "hello" // a model call that fails: whether the MCP client connects at a prompt
		if c.connector {
			prompt = "xbin docs" // hack/fakeopenai: call xbin_docs, say its first line
			if real {
				prompt = "Use the xbin_docs tool (from the xbin MCP server) with the query \"deployment rollback\", then answer with the first line it returned, word for word."
			}
		}
		d.Must(t, "POST", "/api/xbin/term/sessions/"+info.ID+"/prompt", map[string]any{"text": prompt}, 200, who)
		var said strings.Builder
		done := false
		for end := time.Now().Add(6 * time.Minute); !done && time.Now().Before(end); time.Sleep(time.Second) {
			for _, e := range read() {
				switch e.Type {
				case "message.delta":
					if e.Data["role"] == "agent" {
						s, _ := e.Data["text"].(string)
						said.WriteString(s)
					}
				case "permission.request": // allow it (the first allow option): the probe watches the door, not the asks
					pid, _ := e.Data["pid"].(string)
					tc, _ := e.Data["toolCall"].(map[string]any)
					title, _ := tc["title"].(string)
					asked = append(asked, title)
					opts, _ := e.Data["options"].([]any)
					for _, o := range opts {
						om, _ := o.(map[string]any)
						if k, _ := om["kind"].(string); strings.HasPrefix(k, "allow") {
							id, _ := om["optionId"].(string)
							d.Call(t, "POST", "/api/xbin/term/sessions/"+info.ID+"/permissions/"+pid, map[string]any{"optionId": id}, who)
							break
						}
					}
				case "turn.end":
					done = true
					if s, _ := e.Data["error"].(string); s != "" {
						turnErr = s
					}
				}
			}
		}
		answer = strings.TrimSpace(said.String())
		if !done {
			turnErr = "no turn.end in 6 minutes"
		}
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end) && !has(door(), "agent tools: list"); time.Sleep(time.Second) {
		}
	}
	lines := door()
	called := has(lines, "agent tool call") && has(lines, "tool=xbin_docs")

	raw, _ := json.MarshalIndent(all, "", " ")
	keep := func(name string, b []byte) {
		if key != "" && bytes.Contains(b, []byte(key)) {
			t.Errorf("%s: %s holds the upstream's key — not kept", c.provider, name)
			return
		}
		_ = os.WriteFile(filepath.Join(out, c.provider+name), b, 0o644)
	}
	keep(".events.json", raw)
	if lr := d.Call(t, "GET", "/api/xbin/term/sessions/"+info.ID+"/log", nil, who); lr.Status == 200 {
		keep(".log", lr.Body)
	}
	keep(".door.txt", []byte(strings.Join(lines, "\n")+"\n"))

	when := "never"
	switch {
	case eager:
		when = "at the session's start"
	case has(lines, "agent tools: initialize"):
		when = "at the first prompt"
	}
	line := fmt.Sprintf("%s: started %s (%s); MCP client connected %s; initialize %v, tools/list %v, xbin_docs called %v; asked %q; answer %q; turn error %q",
		c.provider, started, cut(statusDetail, 200), when, has(lines, "agent tools: initialize"), has(lines, "agent tools: list"), called, asked, cut(answer, 300), cut(turnErr, 300))
	t.Log("door-probe " + line)
	if !has(lines, "agent tools: initialize") || !has(lines, "agent tools: list") {
		t.Errorf("%s: the agent's MCP client never initialized and listed xbind's server (see %s)", c.provider, filepath.Join(out, c.provider+".log"))
	}
	if c.connector && !called {
		// the fake model calls a tool named *xbin_docs; an agent that offers
		// its MCP tools another way (a namespace, a code tool) is said in the
		// answer — a real model is asked in words (real)
		if real {
			t.Errorf("%s: no xbin_docs call reached xbind (answer %q)", c.provider, cut(answer, 300))
		} else {
			t.Logf("door-probe %s: the fake model found no tool it could call as xbin_docs: %s", c.provider, cut(answer, 600))
		}
	}
	return line
}
