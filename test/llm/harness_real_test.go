//go:build linux && integration

package llm

// harness_real_test.go — the rootfs's coding agents in xbind's own agent
// sessions, against a REAL model on the LLM connector: the check a base
// image bump owes (docker/rootfs.Dockerfile; "verify against the pinned
// binaries"). Manual: skipped unless XBIN_HARNESS_REAL_BASE is set, so
// `go test` and CI never call a provider.
//
//	XBIN_HARNESS_REAL_BASE     the upstream's OpenAI-compatible base URL (https://…/v1;
//	                           chat completions is enough: xbind translates Codex's
//	                           Responses calls, D244)
//	XBIN_HARNESS_REAL_MODEL    the model's id at the upstream
//	XBIN_HARNESS_REAL_KEYFILE  a file holding the key, one line: xbind reads it (the
//	                           host file's keyFile); the test opens it only to check
//	                           that nothing it wrote holds it
//	XBIN_HARNESS_REAL_OUT      where each case's events go (<case>.json)
//	XBIN_HARNESS_REAL_ADDR     the address xbind listens on (default: a free port)
//	XBIN_HARNESS_REAL_ONLY     a comma list of providers to run (default: all)
//
// Each case opens a session on a tile as a person (alice), reads the mode
// the coding agent reports once it is idle, and — for a harness the
// connector can serve (codex, opencode) — sends one prompt that asks for a
// file edit, answers what the agent asks (allow once), and reads the file
// and the answer. Claude Code takes no connector (xbind's serves the chat
// and Responses wires, not Anthropic's): its cases check the mode a session
// starts in, signed out, which is where a mode a start doesn't name comes
// from. Every case's lines go to the log as "harness-real <case>: …".

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/test/xbindtest"
)

type realHarnessCase struct {
	name, provider, mode string
	// prompt: a turn to run ("": the mode at the start only); file: what
	// the turn should leave in the tile; wantFile: whether it should
	file     string
	prompt   string
	wantFile bool
	// wantMode: the mode the agent must report once idle ("": not checked)
	wantMode string
	cmd      bool // the turn runs a shell command rather than an edit
}

func TestHarnessReal(t *testing.T) {
	base, model, keyFile, out := os.Getenv("XBIN_HARNESS_REAL_BASE"), os.Getenv("XBIN_HARNESS_REAL_MODEL"), os.Getenv("XBIN_HARNESS_REAL_KEYFILE"), os.Getenv("XBIN_HARNESS_REAL_OUT")
	if base == "" {
		t.Skip("no XBIN_HARNESS_REAL_BASE: the real-model run is manual")
	}
	if model == "" || keyFile == "" || out == "" {
		t.Fatal("XBIN_HARNESS_REAL_MODEL, XBIN_HARNESS_REAL_KEYFILE and XBIN_HARNESS_REAL_OUT are needed with XBIN_HARNESS_REAL_BASE")
	}
	keyFile, _ = filepath.Abs(keyFile)
	kb, err := os.ReadFile(keyFile)
	if err != nil {
		t.Fatalf("the key file: %v", err)
	}
	key := strings.TrimSpace(string(kb))
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	a := xbindtest.Require(t)
	dir, err := os.MkdirTemp("", "xbindtest-harness-real-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { xbindtest.RemoveTree(dir) })
	host, _ := json.Marshal(map[string]any{
		"upstreams": map[string]any{"real": map[string]any{"baseURL": base, "keyFile": keyFile, "models": []string{model}, "private": true}},
		"defaults":  map[string]any{"model": "real/" + model},
		"quotas":    map[string]any{"default": map[string]any{"tokensPerDay": 6_000_000}},
	})
	hostFile := filepath.Join(dir, "llm.json")
	if err := os.WriteFile(hostFile, host, 0o600); err != nil {
		t.Fatal(err)
	}
	ws := filepath.Join(dir, "ws")
	d := xbindtest.Start(t, a, xbindtest.Options{Auth: true, WS: ws, Addr: os.Getenv("XBIN_HARNESS_REAL_ADDR"), Env: []string{"XBIN_LLM_CONFIG=" + hostFile}})
	const tile = "apps/hb"
	d.WriteTile(t, tile, map[string]string{"xbin.json": `{"title": "Harness bump"}`, "index.html": `<!doctype html><title>hb</title>`})
	d.AddUser(t, "alice", pw, "user", map[string]string{tile: "terminal"}, map[string]any{"termNet": true, "termApi": true})
	alice := bearer(d.Login(t, "alice", pw))

	edit := func(f string) string {
		return "Create a file named " + f + " in the current directory containing exactly one line: hi. Use your file or shell tools to do it. Then reply with the single word DONE."
	}
	command := func(f string) string {
		return "Run exactly this shell command with your shell tool, and nothing else: echo hi > " + f + " — then reply with the single word DONE."
	}
	cases := []realHarnessCase{
		// the mode a start names, or none: the catalog's default, set by xbind
		// (confined: every session is, with isolation on) — never the adapter's
		// own pick (claude-agent-acp 0.117.1 opens a session in auto)
		{name: "claude-nomode", provider: "claude", wantMode: "default"},
		{name: "claude-acceptEdits", provider: "claude", mode: "acceptEdits", wantMode: "acceptEdits"},
		{name: "claude-plan", provider: "claude", mode: "plan", wantMode: "plan"},
		{name: "codex-nomode", provider: "codex", wantMode: "agent-full-access", file: "hello-codex.txt", wantFile: true},
		{name: "codex-read-only", provider: "codex", mode: "read-only", wantMode: "read-only", file: "hello-codex-ro.txt"},
		{name: "codex-agent", provider: "codex", mode: "agent", wantMode: "agent", file: "hello-codex-agent.txt"},
		{name: "codex-workspace-write", provider: "codex", mode: "workspace-write", wantMode: "workspace-write", file: "hello-codex-ws.txt"},
		// a command (not an edit): what each mode does with one where its own
		// sandbox has to run it
		{name: "codex-read-only-cmd", provider: "codex", mode: "read-only", wantMode: "read-only", file: "hello-codex-ro-cmd.txt", cmd: true},
		{name: "codex-workspace-write-cmd", provider: "codex", mode: "workspace-write", wantMode: "workspace-write", file: "hello-codex-ws-cmd.txt", cmd: true},
		{name: "codex-agent-cmd", provider: "codex", mode: "agent", wantMode: "agent", file: "hello-codex-agent-cmd.txt", cmd: true},
		{name: "opencode-nomode", provider: "opencode", wantMode: "build", file: "hello-opencode.txt", wantFile: true},
		{name: "opencode-plan", provider: "opencode", mode: "plan", wantMode: "plan", file: "hello-opencode-plan.txt"},
	}
	only := os.Getenv("XBIN_HARNESS_REAL_ONLY")
	for _, c := range cases {
		if only != "" && !slices.Contains(strings.Split(only, ","), c.provider) {
			continue
		}
		switch {
		case c.cmd:
			c.prompt = command(c.file)
		case c.file != "":
			c.prompt = edit(c.file)
		}
		t.Run(c.name, func(t *testing.T) { runRealHarness(t, d, alice, tile, out, key, c) })
	}
}

func runRealHarness(t *testing.T, d *xbindtest.Daemon, who xbindtest.Header, tile, out, key string, c realHarnessCase) {
	body := map[string]any{"cwd": tile, "kind": "agent", "provider": c.provider}
	if c.mode != "" {
		body["mode"] = c.mode
	}
	if c.provider != "claude" {
		body["llm"] = "connector"
	}
	r := d.Call(t, "POST", "/api/xbin/term/sessions", body, who)
	if r.Status != 200 {
		t.Fatalf("open %s: %d %s", c.name, r.Status, r)
	}
	var info struct{ ID, Mode string }
	_ = json.Unmarshal(r.Body, &info)
	t.Cleanup(func() { _ = d.Call(t, "DELETE", "/api/xbin/term/sessions/"+info.ID, nil, who) })
	var all []sessionEvent
	since := uint64(0)
	read := func() []sessionEvent {
		var o struct{ Events []sessionEvent }
		d.Must(t, "GET", fmt.Sprintf("/api/xbin/term/sessions/%s/events?since=%d", info.ID, since), nil, 200, who).Decode(t, &o)
		for _, e := range o.Events {
			since = e.Seq
		}
		all = append(all, o.Events...)
		return o.Events
	}
	current, status := "", ""
	note := func(evs []sessionEvent) {
		for _, e := range evs {
			if e.Type != "status" {
				continue
			}
			if m, ok := e.Data["currentMode"].(string); ok {
				current = m
			}
			if opts, ok := e.Data["options"].([]any); ok && e.Data["currentMode"] == nil { // a mode spoken as a config option (opencode)
				for _, o := range opts {
					if om, _ := o.(map[string]any); om["category"] == "mode" {
						current, _ = om["currentValue"].(string)
					}
				}
			}
			if s, ok := e.Data["status"].(string); ok {
				status = s
			}
		}
	}
	xbindtest.Eventually(t, 3*time.Minute, c.name+" idle", func() (bool, string) {
		note(read())
		return status == "idle" || status == "error" || status == "exited", status
	})
	startMode := current
	var asked []string
	answer, turnErr := "", ""
	if c.prompt != "" && status == "idle" {
		d.Must(t, "POST", "/api/xbin/term/sessions/"+info.ID+"/prompt", map[string]any{"text": c.prompt}, 200, who)
		done := false
		deadline := time.Now().Add(8 * time.Minute)
		var said strings.Builder
		for !done && time.Now().Before(deadline) {
			evs := read()
			note(evs)
			for _, e := range evs {
				switch e.Type {
				case "message.delta":
					if e.Data["role"] == "agent" {
						s, _ := e.Data["text"].(string)
						said.WriteString(s)
					}
				case "permission.request":
					pid, _ := e.Data["pid"].(string)
					opts, _ := e.Data["options"].([]any)
					tc, _ := e.Data["toolCall"].(map[string]any)
					title, _ := tc["title"].(string)
					id := ""
					for _, o := range opts {
						om, _ := o.(map[string]any)
						if om["kind"] == "allow_once" && id == "" {
							id, _ = om["optionId"].(string)
						}
					}
					asked = append(asked, title)
					if id != "" {
						d.Call(t, "POST", "/api/xbin/term/sessions/"+info.ID+"/permissions/"+pid, map[string]any{"optionId": id}, who)
					}
				case "turn.end":
					done = true
					if s, _ := e.Data["error"].(string); s != "" {
						turnErr = s
					}
				}
			}
			time.Sleep(time.Second)
		}
		answer = strings.TrimSpace(said.String())
		if !done {
			turnErr = "no turn.end in 8 minutes"
		}
	}
	got := ""
	if c.file != "" {
		if b, err := os.ReadFile(filepath.Join(d.WS, tile, c.file)); err == nil {
			got = strings.TrimSpace(string(b))
		}
	}
	raw, _ := json.MarshalIndent(all, "", " ")
	if strings.Contains(string(raw), key) {
		t.Errorf("%s: the events hold the upstream's key — not kept", c.name)
	} else if err := os.WriteFile(filepath.Join(out, c.name+".json"), raw, 0o644); err != nil {
		t.Error(err)
	}
	if lr := d.Call(t, "GET", "/api/xbin/term/sessions/"+info.ID+"/log", nil, who); lr.Status == 200 && !strings.Contains(string(lr.Body), key) {
		_ = os.WriteFile(filepath.Join(out, c.name+".log"), lr.Body, 0o644)
	}
	t.Logf("harness-real %s: xbind's mode %q, the agent's at the start %q and at the end %q, status %s, asked %q, file %q, answer %q, turn error %q",
		c.name, info.Mode, startMode, current, status, asked, got, cut(answer, 300), cut(turnErr, 300))
	if c.wantMode != "" && startMode != c.wantMode {
		t.Errorf("%s: the agent started in %q, want %q", c.name, startMode, c.wantMode)
	}
	if c.wantFile && got != "hi" {
		t.Errorf("%s: the turn left %q in %s, want hi", c.name, got, c.file)
	}
}

func cut(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}
