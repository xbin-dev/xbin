package main

// tile_local_test.go — xbin Agent on the real local tools and a real stdio
// MCP server (D342): read, an edit with its diff, a command's live output,
// a background job read later, a kill, "Ask before changes" on bash, write
// and edit, a cancel during a command, a resume after a restart with a job
// that was running, an image read; a session's MCP server started, its
// instructions in the prompt, its tool asked about and called, stopped at
// the session's end.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
)

var jobRe = regexp.MustCompile(`job (\d+)`)

// jobOf is the job number a bash result names (0: none).
func jobOf(s string) int {
	m := jobRe.FindStringSubmatch(s)
	if m == nil {
		return 0
	}
	return toInt(m[1])
}

// result is the last tool.update of call id with a final status.
func (h *tileHarness) result(from, to int, id string) map[string]any {
	var out map[string]any
	for _, u := range h.ofType(from, to, acp.EvToolUpdate) {
		if u["id"] == id && (u["status"] == "completed" || u["status"] == "failed") {
			out = u
		}
	}
	return out
}

func TestTileLocalTools(t *testing.T) {
	tileTest(t)
	cwd := t.TempDir()
	writeFile(t, filepath.Join(cwd, "main.go"), "package main\n\nfunc main() {\n\tprintln(\"hi\")\n}\n")
	steps := map[string][]tileFakeCall{
		"read it":  {fcall("c_read", "read", map[string]any{"path": "main.go", "summary": "Read main"})},
		"edit it":  {fcall("c_edit", "edit", map[string]any{"path": "main.go", "old_string": `println("hi")`, "new_string": `println("hello")`, "summary": "Say hello"})},
		"count":    {fcall("c_count", "bash", map[string]any{"command": "for i in 1 2 3; do echo line$i; sleep 0.3; done", "summary": "Count"})},
		"bg":       {fcall("c_bg", "bash", map[string]any{"command": "sleep 0.5; echo bg-done", "background": true, "summary": "Start a job"})},
		"long job": {fcall("c_long", "bash", map[string]any{"command": "echo started; sleep 300", "background": true, "summary": "Start a long job"})},
	}
	f := newTileFakeModel(t, func(r *tileReq) tileReply {
		res := r.lastTool()
		switch {
		case strings.HasPrefix(res, "started job") && r.lastUser() == "bg":
			return tileReply{Calls: []tileFakeCall{fcall("c_out", "bash_output", map[string]any{"job": jobOf(res), "wait_s": 20, "summary": "Wait for it"})}}
		case strings.HasPrefix(res, "started job") && r.lastUser() == "kill it":
			return tileReply{Calls: []tileFakeCall{fcall("c_kill", "bash_kill", map[string]any{"job": jobOf(res), "summary": "Stop it"})}}
		case res != "":
			return tileReply{Text: "done"}
		case r.lastUser() == "kill it":
			return tileReply{Calls: []tileFakeCall{fcall("c_k0", "bash", map[string]any{"command": "sleep 300", "background": true, "summary": "Start"})}}
		}
		return tileReply{Calls: steps[r.lastUser()]}
	})
	h, err := startTile(t, tileTestEnv(t, f), cwd, tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	// read
	_, from, end := h.prompt("read it")
	call := h.ofType(from, end, acp.EvToolCall)[0]
	if call["kind"] != "read" || call["locations"].([]any)[0].(map[string]any)["path"] != filepath.Join(cwd, "main.go") {
		t.Fatalf("read call %v", call)
	}
	if r := h.result(from, end, "c_read"); r == nil || !strings.Contains(firstTextOf(r), `println("hi")`) {
		t.Fatalf("read result %v", r)
	}
	// edit, with the whole file's diff
	_, from, end = h.prompt("edit it")
	r := h.result(from, end, "c_edit")
	if r == nil || r["status"] != "completed" {
		t.Fatalf("edit %v", r)
	}
	d := r["content"].([]any)[0].(map[string]any)
	if d["type"] != "diff" || !strings.Contains(d["oldText"].(string), `println("hi")`) || !strings.Contains(d["newText"].(string), `println("hello")`) ||
		!strings.HasPrefix(d["newText"].(string), "package main") {
		t.Fatalf("diff %v", d)
	}
	if b, _ := os.ReadFile(filepath.Join(cwd, "main.go")); !strings.Contains(string(b), "hello") {
		t.Fatal("the file wasn't edited")
	}
	// a command, its output live
	_, from, end = h.prompt("count")
	live := ""
	for _, u := range h.ofType(from, end, acp.EvToolUpdate) {
		if s, ok := u["outputDelta"].(string); ok && u["id"] == "c_count" {
			live += s
		}
	}
	r = h.result(from, end, "c_count")
	if !strings.Contains(live, "line1") || !strings.Contains(live, "line3") || r["exitCode"] != 0.0 || !strings.Contains(r["output"].(string), "line2") {
		t.Fatalf("live %q result %v", live, r)
	}
	// a background job, read later
	_, from, end = h.prompt("bg")
	if r := h.result(from, end, "c_out"); r == nil || !strings.Contains(firstTextOf(r), "bg-done") {
		t.Fatalf("the job's output %v\n%s", r, dumpEvents(h.events()[from:end]))
	}
	// a kill
	_, from, end = h.prompt("kill it")
	if r := h.result(from, end, "c_kill"); r == nil || r["status"] != "completed" {
		t.Fatalf("kill %v\n%s", r, dumpEvents(h.events()[from:end]))
	}
}

// TestTileLocalAsk: "Ask before changes" on the real bash, write and edit.
func TestTileLocalAsk(t *testing.T) {
	tileTest(t)
	cwd := t.TempDir()
	f := newTileFakeModel(t, func(r *tileReq) tileReply {
		if res := r.lastTool(); res != "" {
			return tileReply{Text: "result: " + res}
		}
		switch r.lastUser() {
		case "run":
			return tileReply{Calls: []tileFakeCall{fcall("c_run", "bash", map[string]any{"command": "echo ran > ran.txt", "summary": "Run"})}}
		case "write":
			return tileReply{Calls: []tileFakeCall{fcall("c_w", "write", map[string]any{"path": "a.txt", "content": "one\n", "summary": "Write a"})}}
		case "edit":
			return tileReply{Calls: []tileFakeCall{fcall("c_e", "edit", map[string]any{"path": "a.txt", "old_string": "one", "new_string": "two", "summary": "Edit a"})}}
		case "run again":
			return tileReply{Calls: []tileFakeCall{fcall("c_run2", "bash", map[string]any{"command": "echo again > again.txt", "summary": "Run again"})}}
		}
		return tileReply{Text: "ok"}
	})
	h, err := startTile(t, tileTestEnv(t, f), cwd, tileStart{mode: tileModeAsk})
	if err != nil {
		t.Fatal(err)
	}
	ask := func(text, decision string) (int, int) {
		t.Helper()
		from := len(h.events())
		if err := h.c.Send(context.Background(), text); err != nil {
			t.Fatal(err)
		}
		if decision != "" {
			ev, _ := h.waitEvent(from, 20*time.Second, "a permission request", func(e acp.Event, _ map[string]any) bool { return e.Type == acp.EvPermissionRequest })
			var p struct {
				PID      string          `json:"pid"`
				ToolCall acp.ToolCallRef `json:"toolCall"`
			}
			_ = json.Unmarshal(ev.Data, &p)
			if text == "write" && !strings.Contains(string(p.ToolCall.Content), `"type":"diff"`) {
				t.Fatalf("a write's request shows no diff: %s", ev.Data)
			}
			res, err := h.perms.Resolve(p.PID, "", decision, "user:t")
			if err != nil {
				t.Fatal(err)
			}
			_ = h.c.RespondPermission(res)
		}
		_, end := h.turnEnd(from)
		return from, end
	}
	ask("run", acp.AllowOnce)
	if _, err := os.Stat(filepath.Join(cwd, "ran.txt")); err != nil {
		t.Fatal("an allowed command didn't run")
	}
	ask("write", acp.AllowAlways) // every edit, for the session
	from, end := ask("edit", "")
	if n := len(h.ofType(from, end, acp.EvPermissionRequest)); n != 0 {
		t.Fatalf("%d requests for an edit after allowing edits for the session", n)
	}
	if b, _ := os.ReadFile(filepath.Join(cwd, "a.txt")); string(b) != "two\n" {
		t.Fatalf("a.txt %q", b)
	}
	from, end = ask("run again", acp.RejectOnce) // commands still ask
	if _, err := os.Stat(filepath.Join(cwd, "again.txt")); err == nil {
		t.Fatal("a rejected command ran")
	}
	if !strings.Contains(h.text(from, end, false), "the person rejected this call") {
		t.Fatalf("rejection: %q", h.text(from, end, false))
	}
}

// TestTileLocalCancelAndResume: a cancel during a command; a restart with
// a job running — the reopened session finds it ended.
func TestTileLocalCancelAndResume(t *testing.T) {
	tileTest(t)
	cwd := t.TempDir()
	f := newTileFakeModel(t, func(r *tileReq) tileReply {
		res := r.lastTool()
		switch {
		case r.lastUser() == "hang" && res == "":
			return tileReply{Calls: []tileFakeCall{fcall("c_hang", "bash", map[string]any{"command": "echo waiting; sleep 60", "summary": "Hang"})}}
		case r.lastUser() == "start a server" && res == "":
			return tileReply{Calls: []tileFakeCall{fcall("c_srv", "bash", map[string]any{"command": "echo serving; sleep 300", "background": true, "summary": "Serve"})}}
		case r.lastUser() == "check jobs" && res == "":
			return tileReply{Calls: []tileFakeCall{fcall("c_jobs", "jobs", map[string]any{"summary": "List"})}}
		}
		return tileReply{Text: "ok"}
	})
	env := tileTestEnv(t, f)
	h, err := startTile(t, env, cwd, tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	from := len(h.events())
	if err := h.c.Send(context.Background(), "hang"); err != nil {
		t.Fatal(err)
	}
	h.waitEvent(from, 20*time.Second, "the command's output", func(e acp.Event, d map[string]any) bool {
		s, _ := d["outputDelta"].(string)
		return e.Type == acp.EvToolUpdate && strings.Contains(s, "waiting")
	})
	t0 := time.Now()
	if err := h.c.Cancel(); err != nil {
		t.Fatal(err)
	}
	if stop, _ := h.turnEnd(from); stop != "cancelled" || time.Since(t0) > 10*time.Second {
		t.Fatalf("cancel during a command: %q after %v", stop, time.Since(t0))
	}
	h.prompt("start a server")
	sid, _ := h.c.Session()
	h.close() // the process ends: its job with it
	h2, err := startTile(t, env, cwd, tileStart{resume: sid})
	if err != nil {
		t.Fatal(err)
	}
	_, from, end := h2.prompt("check jobs")
	r := h2.result(from, end, "c_jobs")
	if r == nil || strings.Contains(firstTextOf(r), "running") {
		t.Fatalf("the earlier process's job after a resume: %v", r)
	}
}

// TestTileLocalImageRead: an image read reaches a model that sees images;
// one that doesn't gets a sentence.
func TestTileLocalImageRead(t *testing.T) {
	tileTest(t)
	cwd := t.TempDir()
	png, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAIAAAADCAYAAAC56t6BAAAAEUlEQVR4nGP4z8DAwMDAwMAAAB8AAf8ZjqgAAAAASUVORK5CYII=")
	if err := os.WriteFile(filepath.Join(cwd, "shot.png"), png, 0o644); err != nil {
		t.Fatal(err)
	}
	f := newTileFakeModel(t, func(r *tileReq) tileReply {
		if r.lastTool() == "" && strings.HasPrefix(r.lastUser(), "look") {
			return tileReply{Calls: []tileFakeCall{fcall("c_img"+itoa(int64(len(r.lastUser()))), "read", map[string]any{"path": "shot.png", "summary": "Look"})}}
		}
		return tileReply{Text: "seen"}
	})
	env := tileTestEnv(t, f)
	env.LLMModels = []acp.ConnectorModel{{ID: "gpt-4o"}, {ID: "plain-model"}}
	h, err := startTile(t, env, cwd, tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	_, from, end := h.prompt("look at shot.png")
	if r := h.result(from, end, "c_img16"); r == nil || !strings.Contains(firstTextOf(r), "PNG image, 2×3 px") {
		t.Fatalf("read of an image: %v", r)
	}
	calls := f.calls("turn")
	img := false
	for _, m := range calls[len(calls)-1].Msgs {
		if parts, ok := m["content"].([]any); ok {
			for _, p := range parts {
				img = img || p.(map[string]any)["type"] == "image_url"
			}
		}
	}
	if !img {
		t.Fatal("the image didn't reach a model that sees images")
	}
	if err := h.c.SetOption(context.Background(), "model", "plain-model"); err != nil {
		t.Fatal(err)
	}
	_, from, end = h.prompt("look again")
	if r := h.result(from, end, "c_img10"); r == nil || !strings.Contains(firstTextOf(r), "doesn't take images") {
		t.Fatalf("read of an image for a model without images: %v", r)
	}
}

// TestTileMCPSession: the session's MCP server (from session/new) started,
// its instructions in the prompt, its tool asked about and called, the
// result as ACP tool updates, the server stopped when the session ends.
func TestTileMCPSession(t *testing.T) {
	tileTest(t)
	f := newTileFakeModel(t, func(r *tileReq) tileReply {
		if res := r.lastTool(); res != "" {
			return tileReply{Text: "echo said: " + res}
		}
		for _, n := range r.Tools {
			if strings.HasPrefix(n, "mcp_fake_echo") {
				return tileReply{Calls: []tileFakeCall{fcall("c_echo", n, map[string]any{"text": "over the door", "summary": "Echo"})}}
			}
		}
		return tileReply{Text: "no MCP tool offered"}
	})
	srv := acp.MCPServer{Name: "fake", Command: testExe(t), Env: []acp.EnvVar{{Name: fakeMCPEnv, Value: "ok"}}}
	h, err := startTile(t, tileTestEnv(t, f), t.TempDir(), tileStart{mode: tileModeAsk, mcp: []acp.MCPServer{srv}})
	if err != nil {
		t.Fatal(err)
	}
	from := len(h.events())
	if err := h.c.Send(context.Background(), "use the tool"); err != nil {
		t.Fatal(err)
	}
	ev, _ := h.waitEvent(from, 20*time.Second, "the MCP tool's permission request", func(e acp.Event, _ map[string]any) bool { return e.Type == acp.EvPermissionRequest })
	var p struct {
		PID      string          `json:"pid"`
		ToolCall acp.ToolCallRef `json:"toolCall"`
	}
	_ = json.Unmarshal(ev.Data, &p)
	if p.ToolCall.Title != "fake: echo" {
		t.Fatalf("request %s", ev.Data)
	}
	res, _ := h.perms.Resolve(p.PID, "", acp.AllowOnce, "user:t")
	_ = h.c.RespondPermission(res)
	stop, end := h.turnEnd(from)
	if stop != "end_turn" || h.text(from, end, false) != "echo said: over the door" {
		t.Fatalf("stop %q text %q", stop, h.text(from, end, false))
	}
	if r := h.result(from, end, "c_echo"); r == nil || r["status"] != "completed" || firstTextOf(r) != "over the door" {
		t.Fatalf("the MCP call's result %v", r)
	}
	if sys := f.calls("turn")[0].system(); !strings.Contains(sys, "## fake\n"+fakeInstructions) {
		t.Fatalf("the server's instructions aren't in the prompt:\n%s", sys[len(sys)-min(600, len(sys)):])
	}
	h.close()
	noStdioLeft(t)
	mcpSessions.Lock()
	n := len(mcpSessions.m)
	mcpSessions.Unlock()
	if n != 0 {
		t.Fatalf("%d sessions' MCP servers outlived the agent", n)
	}
}
