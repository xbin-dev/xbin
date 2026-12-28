package main

// tile_unit_test.go — tile mode's pieces on their own (D342): the window
// a model's budget comes from, the environment, the state folder, the
// prompt's instruction files, tool calls as ACP shows them.

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// TestTileUnknownWindow: the connector's list can't be read — a tile
// agent's budget is assumed, never 0 ("no compaction", what an AgTT
// instance keeps until the window is learned).
func TestTileUnknownWindow(t *testing.T) {
	tileTest(t)
	f := newTileFakeModel(t, func(*tileReq) tileReply { return tileReply{Text: "ok"} })
	f.models = "" // GET /v1/models: 503
	env := tileTestEnv(t, f)
	env.LLMModel = "m1"
	tileSetup(env)
	db := newTestDB(t)
	e := newEngine(db, &Agent{db: db, noGateway: true}, newTileLLM(), "")
	b := e.budget(context.Background(), Config{Pick: "m1", Model: "m1"}, 5000)
	if b.Budget != assumedBudget(5000) || !b.Assumed || !strings.Contains(b.From, "isn't known yet") || b.Window.From != windowUnknown {
		t.Fatalf("budget %+v", b)
	}
	// and a session runs on the default model meanwhile
	h, err := startTile(t, env, t.TempDir(), tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	if stop, _, _ := h.prompt("hi"); stop != "end_turn" || f.calls("turn")[0].Model != "m1" {
		t.Fatalf("stop %q", stop)
	}
}

// TestTileEnvModels: XBIN_LLM_MODELS is the list, with no request for it.
func TestTileEnvModels(t *testing.T) {
	tileTest(t)
	f := newTileFakeModel(t, func(*tileReq) tileReply { return tileReply{Text: "ok"} })
	f.models = ""
	env := readTileEnv(func(k string) string {
		return map[string]string{"HOME": t.TempDir(), "XBIN_LLM_URL": f.url(), "XBIN_LLM_KEY": f.key, "XBIN_LLM_MODEL": "b",
			"XBIN_LLM_MODELS": `[{"id":"a","name":"Model A","context":200000},{"id":"b","context":0}]`}[k]
	})
	tileSetup(env)
	ms, def, err := tileModels(context.Background())
	if err != nil || def != "b" || len(ms) != 2 || ms[0].Name != "Model A" || ms[0].Window != 200000 {
		t.Fatalf("models %+v def %q err %v", ms, def, err)
	}
	if w := modelWindow(context.Background(), "a"); w.Tokens != 200000 {
		t.Fatalf("window %+v", w)
	}
	// listed without a window, and the connector's own list can't be read:
	// not known yet (xbind can't tell "doesn't say" from "wasn't read")
	if w := modelWindow(context.Background(), "b"); w.From != windowUnknown {
		t.Fatalf("a model listed without a window: %+v", w)
	}
	// once the connector's list answers, it fills the window in
	f.mu.Lock()
	f.models = `{"object":"list","data":[{"id":"a","contextWindow":1000},{"id":"b","contextWindow":64000,"contextWindowFrom":"upstream"}]}`
	f.mu.Unlock()
	dropCatalog()
	if w := modelWindow(context.Background(), "b"); w.Tokens != 64000 {
		t.Fatalf("b's window from the connector: %+v", w)
	}
	if w := modelWindow(context.Background(), "a"); w.Tokens != 200000 {
		t.Fatalf("a's window is xbind's, not the connector's: %+v", w)
	}
}

func TestTileReadEnv(t *testing.T) {
	env := readTileEnv(func(k string) string {
		return map[string]string{"HOME": "/home/p", "XBIN_LLM_URL": "http://10.0.2.2:4180/v1", "XBIN_TOKEN": "t", "XBIN_COMPONENT": "apps/x",
			"XBIN_LLM_MODELS": "not json"}[k]
	})
	if !env.NetNone || !env.API || env.StateDir != "/home/p/.local/state/xbin-agent" || env.LLMModels != nil || env.Tile != "apps/x" {
		t.Fatalf("%+v", env)
	}
	env = readTileEnv(func(k string) string {
		return map[string]string{"HOME": "/home/p", "XDG_STATE_HOME": "/s", "XBIN_LLM_URL": "http://127.0.0.1:8642/api/xbin/llm/v1"}[k]
	})
	if env.NetNone || env.API || env.StateDir != "/s/xbin-agent" {
		t.Fatalf("%+v", env)
	}
	if tileClass(false).has(tsWeb) || !tileClass(true).has(tsWeb) {
		t.Fatal("web tools follow the network")
	}
}

func TestTilePrune(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	mk := func(id string, age time.Duration) {
		p := filepath.Join(dir, id+".db")
		writeFile(t, p, "x")
		_ = os.Chtimes(p, now.Add(-age), now.Add(-age))
		_ = os.MkdirAll(tileSessionDir(dir, id), 0o700)
	}
	mk("xa-01", time.Hour)
	mk("xa-02", tileKeepFor+time.Hour)
	mk("xa-03", tileKeepFor+2*time.Hour) // old, but open in a process
	writeFile(t, filepath.Join(dir, "other.db"), "not a session")
	lock, err := lockTileSession(filepath.Join(dir, "xa-03.db.engine"))
	if err != nil {
		t.Fatal(err)
	}
	defer unlockTileSession(lock)
	pruneTileState(dir, now)
	exists := func(n string) bool { _, err := os.Stat(filepath.Join(dir, n)); return err == nil }
	if !exists("xa-01.db") || exists("xa-02.db") || exists("xa-02.files") || !exists("xa-03.db") || !exists("other.db") {
		t.Fatal("pruned the wrong sessions")
	}
	if _, err := lockTileSession(filepath.Join(dir, "xa-03.db.engine")); err != errTileSessionBusy {
		t.Fatalf("a held session's lock: %v", err)
	}
	for _, id := range []string{"xa-", "../x", "xa-AB", "xa-0g", "xa-01/../../x"} {
		if validTileSessionID(id) {
			t.Errorf("%q taken for a session id", id)
		}
	}
}

func TestTileInstructions(t *testing.T) {
	ws := t.TempDir()
	home := t.TempDir()
	tile := filepath.Join(ws, "apps", "demo")
	_ = os.MkdirAll(tile, 0o755)
	_ = os.MkdirAll(filepath.Join(home, ".config", "xbin-agent"), 0o755)
	writeFile(t, filepath.Join(ws, "AGENTS.md"), "workspace rules")
	writeFile(t, filepath.Join(ws, "apps", "CLAUDE.md"), "apps rules")
	writeFile(t, filepath.Join(tile, "AGENTS.md"), "tile rules")
	writeFile(t, filepath.Join(tile, "CLAUDE.md"), "tile rules") // the same text twice: once
	writeFile(t, filepath.Join(home, ".config", "xbin-agent", "AGENTS.md"), "my rules")
	writeFile(t, filepath.Join(filepath.Dir(ws), "AGENTS.md"), "above the workspace")
	env := tileEnv{Home: home, Workspace: ws, Tile: "apps/demo"}
	got := tileInstructions(env, tile)
	order := []string{"my rules", "workspace rules", "apps rules", "tile rules"}
	at := -1
	for _, s := range order {
		i := strings.Index(got, s)
		if i <= at {
			t.Fatalf("%q out of order in:\n%s", s, got)
		}
		at = i
	}
	if strings.Count(got, "tile rules") != 1 || strings.Contains(got, "above the workspace") || !strings.Contains(got, "## "+filepath.Join(ws, "AGENTS.md")) {
		t.Fatalf("instructions:\n%s", got)
	}
	// a large one is cut, saying where the rest is
	writeFile(t, filepath.Join(ws, "AGENTS.md"), strings.Repeat("x", tileInstrMax+100))
	if got := tileInstructions(env, tile); !strings.Contains(got, "read the rest of "+filepath.Join(ws, "AGENTS.md")) {
		t.Fatal("a cut file doesn't say so")
	}
	sys := tileSystemPrompt(tileEnv{Tile: "apps/demo", NetNone: true}, "/w/apps/demo", nil)
	if !strings.Contains(sys, "Network: none") || !strings.Contains(sys, "Tile API: none") || len(strings.Fields(tileBasePrompt)) > 1500 {
		t.Fatalf("prompt (%d words):\n%s", len(strings.Fields(tileBasePrompt)), sys[len(tileBasePrompt):])
	}
}

// TestTileToolShapes: tool calls as ACP shows them — kinds, titles,
// locations, a write's and an edit's diff, a command's exit code.
func TestTileToolShapes(t *testing.T) {
	cwd := t.TempDir()
	writeFile(t, filepath.Join(cwd, "a.go"), "package a\n\nfunc A() int { return 1 }\n")
	ss := &tileSession{cwd: cwd, srv: &tileServer{env: tileEnv{Home: "/home/p"}}}
	ss.tr.s = ss
	ss.db = newTestDB(t)
	args := map[string]any{"path": "a.go", "old_string": "return 1", "new_string": "return 2", "summary": "Return two"}
	f := ss.tr.toolCallFields(0, "c1", "edit", args, true)
	if f["kind"] != "edit" || f["title"] != "Edit a.go" || f["rawInput"].(map[string]any)["description"] != "Return two" {
		t.Fatalf("fields %v", f)
	}
	if locs := f["locations"].([]map[string]any); locs[0]["path"] != filepath.Join(cwd, "a.go") {
		t.Fatalf("locations %v", locs)
	}
	d := f["content"].([]any)[0].(map[string]any)
	if d["type"] != "diff" || d["oldText"] != "package a\n\nfunc A() int { return 1 }\n" || d["newText"] != "package a\n\nfunc A() int { return 2 }\n" {
		t.Fatalf("an edit's diff %v", d)
	}
	f = ss.tr.toolCallFields(0, "c2", "write", map[string]any{"path": "new.txt", "content": "hi"}, true)
	if d := f["content"].([]any)[0].(map[string]any); d["oldText"] != nil || d["newText"] != "hi" {
		t.Fatalf("a new file's diff %v", d)
	}
	for name, kind := range map[string]string{"read": "read", "ls": "read", "grep": "search", "glob": "search", "bash": "execute",
		"bash_output": "execute", "web_fetch": "fetch", "todo": "think", "mcp:xbin:tile_build": "other", "memory_set": "other"} {
		if k := tileToolKind(name); k != kind {
			t.Errorf("%s: kind %s, want %s", name, k, kind)
		}
	}
	if got := tileToolTitle("mcp:xbin:tile_build", nil); got != "xbin: tile_build" {
		t.Fatal(got)
	}
	if code, ok := tileExitCode("out\n[exit 2 · 3s · job 4]"); !ok || code != 2 {
		t.Fatal("exit code")
	}
	if _, ok := tileExitCode("[running · job 4]"); ok {
		t.Fatal("no exit code there")
	}
	for _, s := range []string{"error: x", "(interrupted by the owner)", tileRejected} {
		if !tileFailed(s) {
			t.Errorf("%q isn't a failure", s)
		}
	}
}

func TestTilePlanAndAsk(t *testing.T) {
	items, err := parsePlan(map[string]any{"todos": []any{map[string]any{"content": "A", "status": "done"}, map[string]any{"content": "B", "status": "doing", "activeForm": "Doing B"}}})
	if err != nil || items[0].Status != "completed" || items[1].Status != "in_progress" {
		t.Fatalf("%v %v", items, err)
	}
	if e := planEntries(items); e[1]["content"] != "Doing B" || e[0]["priority"] != "medium" {
		t.Fatalf("%v", e)
	}
	if _, err := parsePlan(map[string]any{"items": []any{map[string]any{"content": "A", "status": "blocked"}}}); err == nil {
		t.Fatal("a status that isn't one was taken")
	}
	s := tileAskSchema(tileAsk{Question: "Q?", Options: []string{"x", "y"}, Multiple: true})
	raw, _ := json.Marshal(s)
	if !strings.Contains(string(raw), `"type":"array"`) || !strings.Contains(string(raw), `"anyOf"`) {
		t.Fatalf("schema %s", raw)
	}
	if a := tileAskAnswer(json.RawMessage(`{"answer":["x","y"]}`)); a != "x, y" {
		t.Fatal(a)
	}
	if a := tileAskAnswer(json.RawMessage(`{}`)); a != "(no answer)" {
		t.Fatal(a)
	}
}

// TestTileBearer: the session's key goes to the connector and nowhere else.
func TestTileBearer(t *testing.T) {
	var seen []string
	rt := &tileBearer{key: "k", prefix: "http://conn/api/", base: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		seen = append(seen, r.Header.Get("Authorization"))
		return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
	})}
	for _, u := range []string{"http://conn/api/v1/models", "http://elsewhere/api/v1/models"} {
		req, _ := http.NewRequest("GET", u, nil)
		_, _ = rt.RoundTrip(req)
	}
	if seen[0] != "Bearer k" || seen[1] != "" {
		t.Fatalf("%q", seen)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

var _ = acp.ProtocolVersion

// TestTileMCPInstructions: MCP servers' instructions reach the prompt
// under each server's name.
func TestTileMCPInstructions(t *testing.T) {
	got := tileMCPBlock([]mcpInstructions{{Server: "xbin", Text: "Build with tile_build; ship only when asked."}, {Server: "quiet", Text: " "}})
	if !strings.Contains(got, "# MCP servers") || !strings.Contains(got, "## xbin\nBuild with tile_build; ship only when asked.") || strings.Contains(got, "## quiet") {
		t.Fatalf("block:\n%s", got)
	}
	if tileMCPBlock(nil) != "" {
		t.Fatal("a block with no instructions")
	}
}

// TestTileMCPResultCaps: in tile mode an MCP result is cut once, by the
// tile cap — an embedded text the AgTT caps (4 KiB, 8 KiB in all) would
// cut is shown whole.
func TestTileMCPResultCaps(t *testing.T) {
	tileTest(t)
	tileModeOn.Store(true)
	big := strings.Repeat("a line of a build log\n", 1000) // 22 KB
	res, _ := json.Marshal(map[string]any{"content": []any{
		map[string]any{"type": "text", "text": "the build's log follows"},
		map[string]any{"type": "resource", "resource": map[string]any{"uri": "file:///build.log", "mimeType": "text/plain", "text": big}},
	}})
	ag := &Agent{db: newTestDB(t)}
	if out := ag.mcpResultText(context.Background(), nil, Config{}, "xbin", "tile_logs", res); !strings.Contains(out, big) {
		t.Fatalf("the embedded log was cut before the tile cap: %d bytes", len(out))
	}
	tileModeOn.Store(false)
	if out := ag.mcpResultText(context.Background(), nil, Config{}, "xbin", "tile_logs", res); strings.Contains(out, big) {
		t.Fatal("outside tile mode the inline caps stay")
	}
}
