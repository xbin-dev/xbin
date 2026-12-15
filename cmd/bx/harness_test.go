package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// bx harness against a fake xbind: the table, each failure and kept
// release in words, the routes each subcommand calls, auto through the
// workspace settings, an update followed to its end.
func TestBxHarness(t *testing.T) {
	view := `{"available":true,"reason":"","autoUpdate":false,"checkedAt":"2026-12-15T14:00:00Z","busy":"","harnesses":[
	 {"id":"claude","name":"Claude Code","shown":true,"builtin":{"packages":[{"name":"@agentclientprotocol/claude-agent-acp","version":"0.81.1"},{"name":"@anthropic-ai/claude-code","version":"2.1.280"}]},
	  "active":{"source":"managed","release":"r2","installedAt":"2026-12-15T14:05:00Z","packages":[{"name":"@agentclientprotocol/claude-agent-acp","version":"0.117.1"},{"name":"@anthropic-ai/claude-code","version":"2.1.347"}]},
	  "latest":{"packages":[{"name":"@agentclientprotocol/claude-agent-acp","version":"0.117.1"},{"name":"@anthropic-ai/claude-code","version":"2.1.347"}],"checkedAt":"2026-12-15T14:00:00Z","error":""},
	  "update":false,"state":"idle","error":"","releases":[{"id":"r2","packages":[],"installedAt":"2026-12-15T14:05:00Z","retiredAt":"","active":true},{"id":"r1","packages":[],"installedAt":"2026-12-14T10:00:00Z","retiredAt":"2026-12-15T14:05:00Z","previous":true}]},
	 {"id":"gemini","name":"Gemini CLI","shown":false,"builtin":{"packages":[{"name":"@google/gemini-cli","version":""}]},
	  "active":{"source":"builtin","release":"","installedAt":"","packages":[{"name":"@google/gemini-cli","version":""}]},
	  "latest":{"packages":[{"name":"@google/gemini-cli","version":"0.73.0"}],"checkedAt":"2026-12-15T14:00:00Z","error":""},
	  "update":true,"state":"failed","error":"@google/gemini-cli 0.73.0: gemini --version said \"0.72.0\", not 0.73.0","releases":[]}]}`
	var calls []string
	polls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		calls = append(calls, strings.TrimSpace(r.Method+" "+r.URL.Path+" "+string(b)))
		switch {
		case r.URL.Path == "/api/xbin/workspace-settings":
			_ = json.NewEncoder(w).Encode(map[string]any{"baseAutoUpdate": true, "harnessAutoUpdate": true})
		case r.Method == "GET" && polls == 0 && strings.Contains(strings.Join(calls, "|"), "/update"):
			polls++
			_, _ = w.Write([]byte(strings.Replace(strings.Replace(view, `"busy":""`, `"busy":"claude"`, 1), `"state":"idle"`, `"state":"installing"`, 1)))
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/update"):
			w.WriteHeader(202)
			_, _ = w.Write([]byte(view))
		default:
			_, _ = w.Write([]byte(view))
		}
	}))
	defer srv.Close()
	t.Setenv("XBIN_URL", srv.URL)
	t.Setenv("XBIN_TOKEN", "t")
	t.Setenv("XBIN_COMPONENT", "")
	out := captureStdoutF10(t, func() {
		if err := cmdHarness(nil); err != nil {
			t.Fatal(err)
		}
	})
	for _, want := range []string{
		"auto-update off   last checked 2026-12-15T14:00:00Z",
		"claude  Claude Code  yes    2.1.347  r2        2.1.347  up to date",
		"gemini  Gemini CLI   no     -        built in  0.73.0   failed",
		`Gemini CLI failed: @google/gemini-cli 0.73.0: gemini --version said "0.72.0", not 0.73.0`,
		"claude release r1: , installed 2026-12-14T10:00:00Z  (previous: bx harness use claude r1)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("list lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "·") {
		t.Errorf("a middot:\n%s", out)
	}
	for _, args := range [][]string{{"check"}, {"use", "claude", "builtin"}, {"auto", "on"}, {"update", "claude"}} {
		calls = nil
		out := captureStdoutF10(t, func() {
			if err := cmdHarness(args); err != nil {
				t.Errorf("%v: %v", args, err)
			}
		})
		switch args[0] {
		case "check":
			if calls[0] != "POST /api/xbin/agent/harnesses/check" {
				t.Errorf("check: %v", calls)
			}
		case "use":
			if calls[0] != `POST /api/xbin/agent/harnesses/claude/use {"release":"builtin"}` {
				t.Errorf("use: %v", calls)
			}
		case "auto":
			if !strings.Contains(strings.Join(calls, "|"), `PUT /api/xbin/workspace-settings {"harnessAutoUpdate":true}`) {
				t.Errorf("auto: %v", calls)
			}
		case "update":
			if calls[0] != "POST /api/xbin/agent/harnesses/claude/update" || !strings.Contains(out, "Claude Code: installing") ||
				!strings.Contains(out, "Claude Code runs @agentclientprotocol/claude-agent-acp 0.117.1, @anthropic-ai/claude-code 2.1.347 now (release r2)") {
				t.Errorf("update: %v\n%s", calls, out)
			}
		}
	}
	for _, bad := range [][]string{{"use", "claude"}, {"auto", "maybe"}, {"update"}, {"nope"}} {
		if err := cmdHarness(bad); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}
