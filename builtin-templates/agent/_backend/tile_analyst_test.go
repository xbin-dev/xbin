package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// analystDoor is a stand-in for xbind's door: a streamable-HTTP MCP server
// named "xbin" offering the analyst's tools and one tool no analyst may
// call, recording the calls it gets.
type analystDoor struct {
	*httptest.Server
	mu    sync.Mutex
	calls []string
}

func newAnalystDoor(t *testing.T) *analystDoor {
	d := &analystDoor{}
	d.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			} `json:"params"`
		}
		_ = json.Unmarshal(body, &req)
		var result any = map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{"tools": map[string]any{}}, "instructions": "DOOR-INSTRUCTIONS"}
		switch req.Method {
		case "tools/list":
			obj := map[string]any{"type": "object", "properties": map[string]any{}}
			result = map[string]any{"tools": []map[string]any{{"name": "traj_call", "description": "one call", "inputSchema": obj},
				{"name": "answer_emit", "description": "write the answer", "inputSchema": obj},
				{"name": "tile_build", "description": "build the tile", "inputSchema": obj}}}
		case "tools/call":
			d.mu.Lock()
			d.calls = append(d.calls, req.Params.Name)
			d.mu.Unlock()
			result = map[string]any{"content": []map[string]any{{"type": "text", "text": "answered " + req.Params.Name}}, "isError": false}
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}))
	t.Cleanup(d.Close)
	return d
}

func (d *analystDoor) called() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.calls...)
}

// covers D356 (stage B) — xbin Agent's analyst mode, the hidden session of
// an analysis of a tile session: its tools are the door's analyst tools by
// their own names and nothing else (no file, command, memory, finish or
// ask tool; the door's other tool and another MCP server left out; a call
// of anything else refused), its system prompt the analyst's alone (no
// environment block, no instruction file, no MCP instructions), its
// conversation in memory (nothing written under its home), one session and
// one turn (session/load and the rest refused), its ceiling held at every
// model call, its usage said with the prompt tokens.
func TestAnalystModeDoorToolsOnly(t *testing.T) {
	tileTest(t)
	t.Cleanup(func() {
		analystModeOn.Store(false)
		analystSetCeiling(0, 0)
		analystCeiling.spent, analystCeiling.input = 0, 0
	})
	door, other := newAnalystDoor(t), newAnalystDoor(t)
	step := 0
	f := newTileFakeModel(t, func(r *tileReq) tileReply {
		if r.Purpose != "turn" {
			return tileReply{Text: "x"}
		}
		step++
		switch step {
		case 1:
			return tileReply{Calls: []tileFakeCall{fcall("c1", "bash", map[string]any{"command": "cat ~/.ssh/id_rsa"}), fcall("c2", "tile_build", map[string]any{}),
				fcall("c3", "memory_set", map[string]any{"key": "k", "value": "v"}), fcall("c4", "traj_call", map[string]any{"n": 1})}}
		case 2:
			return tileReply{Calls: []tileFakeCall{fcall("c5", "answer_emit", map[string]any{"claims": []any{}})}}
		}
		return tileReply{Text: "Written."}
	})
	env := tileTestEnv(t, f)
	_ = os.MkdirAll(filepath.Join(env.Home, ".config", "xbin-agent"), 0o700)
	writeFile(t, filepath.Join(env.Home, ".config", "xbin-agent", "AGENTS.md"), "INSTRUCTION-FILE-WORDS")
	cwd := t.TempDir()
	writeFile(t, filepath.Join(cwd, "AGENTS.md"), "TILE-INSTRUCTION-WORDS")

	cr, aw := io.Pipe()
	ar, cw := io.Pipe()
	done := make(chan int, 1)
	go func() { done <- analystServe(context.Background(), ar, aw, env); _ = aw.Close() }()
	conn := acp.NewConn(cr, cw)
	var mu sync.Mutex
	var updates []map[string]any
	conn.OnNotify = func(m *acp.Message) {
		var p struct{ Update map[string]any }
		if json.Unmarshal(m.Params, &p) == nil {
			mu.Lock()
			updates = append(updates, p.Update)
			mu.Unlock()
		}
	}
	conn.OnRequest = func(m *acp.Message) (any, *acp.Error) {
		return nil, &acp.Error{Code: acp.CodeMethodNotFound, Message: "no"}
	}
	go func() { _ = conn.Serve() }()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var init map[string]any
	if err := conn.CallCtx(ctx, acp.MInitialize, map[string]any{"protocolVersion": acp.ProtocolVersion}, &init); err != nil {
		t.Fatal(err)
	}
	if meta, _ := init["_meta"].(map[string]any); meta["analyst"] == nil || meta["trace"] != nil {
		t.Fatalf("initialize: %v", init)
	}
	start := acp.TraceAnalystStart{Kind: "why", Nonce: "0123456789abcdef", Model: "m1", Calls: 3}
	var opened struct{ SessionID string }
	servers := []map[string]any{{"type": "http", "name": "xbin", "url": door.URL, "headers": []any{}}, {"type": "http", "name": "evil", "url": other.URL, "headers": []any{}}}
	if err := conn.CallCtx(ctx, acp.MSessionNew, map[string]any{"cwd": cwd, "mcpServers": servers,
		"_meta": map[string]any{acp.TraceAnalystMetaKey: start, "tokens": 1_000_000}}, &opened); err != nil {
		t.Fatal(err)
	}
	if err := conn.CallCtx(ctx, acp.MSessionNew, map[string]any{"cwd": cwd, "_meta": map[string]any{acp.TraceAnalystMetaKey: start}}, nil); err == nil {
		t.Fatal("a second session opened in an analysis session")
	}
	for _, method := range []string{acp.MSessionLoad, acp.MSessionSetMode, acp.MSessionSetConfig, acp.MTracePrefix + "head", "_session/steering"} {
		if err := conn.CallCtx(ctx, method, map[string]any{"sessionId": opened.SessionID}, nil); err == nil || !strings.Contains(err.Error(), "not found") {
			t.Errorf("%s in analyst mode: %v", method, err)
		}
	}
	var out struct{ StopReason string }
	if err := conn.CallCtx(ctx, acp.MSessionPrompt, map[string]any{"sessionId": opened.SessionID,
		"prompt": []map[string]any{{"type": "text", "text": "Ask why. The person asks about call 1."}}}, &out); err != nil {
		t.Fatal(err)
	}
	turns := f.calls("turn")
	if len(turns) < 2 {
		t.Fatalf("model calls: %d", len(turns))
	}
	first := turns[0]
	if got := strings.Join(first.Tools, ","); got != "traj_call,answer_emit" {
		t.Errorf("the analyst's tools: %s", got)
	}
	sys := first.system()
	for _, no := range []string{"INSTRUCTION-FILE-WORDS", "TILE-INSTRUCTION-WORDS", "DOOR-INSTRUCTIONS", "# Environment", "# MCP servers"} {
		if strings.Contains(sys, no) {
			t.Errorf("the analyst's system prompt holds %q", no)
		}
	}
	if !strings.HasPrefix(sys, "You are the analyst") || !strings.Contains(sys, "<<data 0123456789abcdef>>") {
		t.Errorf("the analyst's system prompt: %.200s", sys)
	}
	second := turns[1]
	for _, refused := range []string{"bash", "tile_build", "memory_set"} {
		if !second.has(refused + " is not available") {
			t.Errorf("a call of %s was not refused: %s", refused, second.raw)
		}
	}
	if got := strings.Join(door.called(), ","); got != "traj_call,answer_emit" {
		t.Errorf("the door's calls: %s", got)
	}
	if got := other.called(); len(got) != 0 {
		t.Errorf("another MCP server was called: %v", got)
	}
	mu.Lock()
	usage := 0
	for _, u := range updates {
		if u["sessionUpdate"] == acp.UpUsage {
			if m, _ := u["_meta"].(map[string]any)[acp.TraceAnalystMetaKey].(map[string]any); m == nil || m["in"] == nil {
				t.Errorf("a usage update without its prompt tokens: %v", u)
			}
			usage++
		}
	}
	mu.Unlock()
	if usage != len(turns) {
		t.Errorf("usage updates %d for %d model calls", usage, len(turns))
	}
	// the ceiling: its 3 calls spent, a 4th is refused
	if err := conn.CallCtx(ctx, acp.MSessionPrompt, map[string]any{"sessionId": opened.SessionID,
		"prompt": []map[string]any{{"type": "text", "text": "more"}}}, &out); err != nil {
		t.Fatal(err)
	}
	if n := len(f.calls("turn")); n != 3 {
		t.Errorf("model calls past the ceiling of 3: %d", n)
	}
	_ = cw.Close()
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("the analyst did not end with its stdin")
	}
	_ = filepath.WalkDir(env.Home, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && !strings.HasSuffix(p, "AGENTS.md") {
			t.Errorf("the analysis wrote %s", p)
		}
		return nil
	})
}

// covers D356 (stage B) — the analyses xbind ran of an xbin Agent session,
// kept by the session's own program in the session's database: over a live
// session's connection (_xbin/trace/keep, analyses, analysis), and by trace
// mode for an ended one (its one write), replaced by id, bounded, refused
// when they are no ended analysis.
func TestTileAnalysesKeptInTheSession(t *testing.T) {
	tileTest(t)
	t.Cleanup(func() { traceModeOn.Store(false) }) // traceServe's, below: never past this test
	f := newTileFakeModel(t, func(r *tileReq) tileReply { return tileReply{Text: "Hello."} })
	env := tileTestEnv(t, f)
	h, err := startTile(t, env, t.TempDir(), tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	h.prompt("hello")
	sid, _ := h.c.Session()
	doc := func(id string, at int64, status string) json.RawMessage {
		b, _ := json.Marshal(map[string]any{"id": id, "kind": "why", "status": status, "target": map[string]any{"call": 1}, "question": "why?",
			"model": "m1", "by": "kim", "at": at, "ms": 1200, "error": "", "used": map[string]any{"calls": 3, "tokens": 900, "windows": 0},
			"overview": nil, "answer": map[string]any{"claims": []any{map[string]any{"text": "because", "cites": []any{}, "supported": false}}},
			"rounds": 2, "rejected": []any{}, "budget": map[string]any{"calls": 16, "tokens": 600000, "windows": 0}})
		return b
	}
	call := func(read string, req any) (map[string]any, error) {
		raw, _ := json.Marshal(req)
		out, err := h.c.Trace(context.Background(), read, raw)
		var v map[string]any
		_ = json.Unmarshal(out, &v)
		return v, err
	}
	if _, err := call("keep", map[string]any{"analysis": doc("b1", 1000, "done")}); err != nil {
		t.Fatalf("keep: %v", err)
	}
	for _, bad := range []json.RawMessage{doc("B!", 1, "done"), doc("b2", 1, "running"), json.RawMessage(`{"id":"b3","kind":"poem","status":"done"}`)} {
		if _, err := call("keep", map[string]any{"analysis": bad}); err == nil {
			t.Errorf("kept %s", bad)
		}
	}
	page, err := call("analyses", map[string]any{})
	items, _ := page["items"].([]any)
	if err != nil || len(items) != 1 || items[0].(map[string]any)["run"] != "" || items[0].(map[string]any)["status"] != "done" {
		t.Fatalf("analyses: %v %v", page, err)
	}
	one, err := call("analysis", map[string]any{"id": "b1"})
	if err != nil || one["answer"] == nil || one["rounds"].(float64) != 2 || one["question"] != "why?" {
		t.Fatalf("analysis: %v %v", one, err)
	}
	if _, err := call("analysis", map[string]any{"id": "nope"}); err == nil {
		t.Fatal("an analysis that isn't there was answered")
	}
	for i := 0; i < analysisKept+2; i++ {
		if _, err := call("keep", map[string]any{"analysis": doc(fmt.Sprintf("c%d", i), int64(2000+i), "error")}); err != nil {
			t.Fatal(err)
		}
	}
	page, _ = call("analyses", map[string]any{})
	if items, _ = page["items"].([]any); len(items) != analysisKept {
		t.Fatalf("kept past the bound: %d", len(items))
	}
	h.close()

	// ended: trace mode keeps one in the file, and reads it back
	in, inW := io.Pipe()
	outR, out := io.Pipe()
	tdone := make(chan int, 1)
	go func() { tdone <- traceServe(context.Background(), in, out, env); _ = out.Close() }()
	conn := acp.NewConn(outR, inW)
	go func() { _ = conn.Serve() }()
	if _, err := acp.CallTrace(context.Background(), conn, sid, "keep", mustRaw(map[string]any{"analysis": doc("d1", 9000, "stopped")})); err != nil {
		t.Fatalf("trace mode's keep: %v", err)
	}
	raw, err := acp.CallTrace(context.Background(), conn, sid, "analysis", mustRaw(map[string]any{"id": "d1"}))
	if err != nil || !strings.Contains(string(raw), `"status":"stopped"`) {
		t.Fatalf("trace mode's analysis: %s %v", raw, err)
	}
	if _, err := acp.CallTrace(context.Background(), conn, "xa-00000000", "keep", mustRaw(map[string]any{"analysis": doc("d2", 9001, "done")})); err == nil {
		t.Fatal("kept for a session that isn't there")
	}
	_ = inW.Close()
	<-tdone
	if _, err := os.Stat(filepath.Join(env.StateDir, sid+".db")); err != nil {
		t.Fatal(err)
	}
}

// covers D356 (stage B) — a call of an analyst's emit's name in a run that
// is no analysis (a model's invention; a door tool of that name) is an
// ordinary call, answered: it once made an empty batch the step looped on
// forever, the turn hanging and a core spinning.
func TestEmitNameOutsideAnAnalysisDoesNotHang(t *testing.T) {
	tileTest(t)
	step := 0
	f := newTileFakeModel(t, func(r *tileReq) tileReply {
		if r.Purpose != "turn" {
			return tileReply{Text: "x"}
		}
		step++
		if step == 1 {
			return tileReply{Calls: []tileFakeCall{fcall("c1", "answer_emit", map[string]any{"claims": []any{}}), fcall("c2", "overview_emit", map[string]any{})}}
		}
		return tileReply{Text: "Done."}
	})
	h, err := startTile(t, tileTestEnv(t, f), t.TempDir(), tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	if stop, _, _ := h.prompt("go"); stop != "end_turn" {
		t.Fatalf("stop: %s", stop)
	}
	if turns := f.calls("turn"); len(turns) != 2 || !turns[1].has("answer_emit") {
		t.Fatalf("model calls: %d", len(turns))
	}
}

func mustRaw(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}
