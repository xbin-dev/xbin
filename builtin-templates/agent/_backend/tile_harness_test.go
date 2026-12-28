package main

// tile_harness_test.go — the rig the tile-mode tests run on: a scripted
// OpenAI-compatible model over HTTP (the connector a tile agent reaches,
// as XBIN_LLM_URL with its key), the real tileServe over pipes, and
// xbind's own ACP client (sdk/acp) on the other end — what xbind's agent
// host runs. Tile mode is process-wide; tileTest puts back what it set.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// tileTest makes t a tile-mode test: tile mode, the connector and the
// test tools are put back as they were when it ends.
func tileTest(t *testing.T) {
	t.Helper()
	prevClient, prevBackoff := llmClient, wireBackoff
	wireBackoff = func(ctx context.Context, attempt int) bool { return ctx.Err() == nil }
	t.Cleanup(func() {
		tileModeOn.Store(false)
		llmClient, wireBackoff = prevClient, prevBackoff
		tileLLMConn.Store(nil)
		tileClassStore.Store(nil)
		tileExtraTools = nil
		tileMCPReadOnly = nil
		tileSetNow.Store(nil)
		localToolsShutdown(time.Second)
		localTools.mu.Lock()
		localTools.env = nil
		localTools.mu.Unlock()
		localSessionDirs, localOutputHook, localWrote = nil, nil, nil
		dropCatalog()
	})
}

// --- the scripted model --------------------------------------------------------------

// tileReq is one model call as the fake connector saw it.
type tileReq struct {
	Model    string
	Stream   bool
	Msgs     []map[string]any
	Tools    []string
	Effort   string
	Auth     string
	Purpose  string // turn | title | compact
	received time.Time
	raw      []byte // the body as it came
}

func (r *tileReq) system() string { return msgText(r.Msgs[0]) }

// lastUser is the last user message's text (the engine's reminder cut off).
func (r *tileReq) lastUser() string {
	for i := len(r.Msgs) - 1; i >= 0; i-- {
		if r.Msgs[i]["role"] == "user" {
			return strings.TrimPrefix(stripReminder(msgText(r.Msgs[i])), tileStoppedNote+"\n")
		}
	}
	return ""
}

// lastTool is the last tool result's text ("" when the last message is no
// tool result).
func (r *tileReq) lastTool() string {
	if m := r.Msgs[len(r.Msgs)-1]; m["role"] == "tool" {
		return stripReminder(msgText(m))
	}
	return ""
}

func (r *tileReq) has(s string) bool {
	for _, m := range r.Msgs {
		if strings.Contains(msgText(m), s) {
			return true
		}
	}
	return false
}

func msgText(m map[string]any) string {
	switch c := m["content"].(type) {
	case string:
		return c
	case []any:
		var b []string
		for _, p := range c {
			if pm, ok := p.(map[string]any); ok {
				if s, ok := pm["text"].(string); ok {
					b = append(b, s)
				}
			}
		}
		return strings.Join(b, "\n")
	}
	return ""
}

// tileReply is what the fake model answers.
type tileReply struct {
	Think, Text string
	Calls       []tileFakeCall
	Status      int    // an HTTP error instead
	Body        string // its body
	Gate        <-chan struct{}
	Finish      string
}

type tileFakeCall struct{ ID, Name, Args string }

func fcall(id, name string, args any) tileFakeCall {
	b, _ := json.Marshal(args)
	return tileFakeCall{ID: id, Name: name, Args: string(b)}
}

type tileFakeModel struct {
	t      *testing.T
	srv    *httptest.Server
	key    string
	models string // GET /v1/models body ("" → 503)
	mu     sync.Mutex
	script func(r *tileReq) tileReply
	reqs   []*tileReq
}

func newTileFakeModel(t *testing.T, script func(r *tileReq) tileReply) *tileFakeModel {
	f := &tileFakeModel{t: t, key: "sk-test-session", script: script,
		models: `{"object":"list","data":[{"id":"m1","contextWindow":128000},{"id":"m2","contextWindow":64000}]}`}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *tileFakeModel) url() string { return f.srv.URL + "/v1" }

func (f *tileFakeModel) calls(purpose string) []*tileReq {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*tileReq
	for _, r := range f.reqs {
		if purpose == "" || r.Purpose == purpose {
			out = append(out, r)
		}
	}
	return out
}

func (f *tileFakeModel) serve(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+f.key {
		http.Error(w, `{"error":{"message":"no key"}}`, http.StatusUnauthorized)
		return
	}
	switch r.URL.Path {
	case "/v1/models":
		f.mu.Lock()
		body := f.models
		f.mu.Unlock()
		if body == "" {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, body)
		return
	case "/v1/chat/completions":
	default:
		http.NotFound(w, r)
		return
	}
	var body struct {
		Model           string           `json:"model"`
		Stream          bool             `json:"stream"`
		Messages        []map[string]any `json:"messages"`
		Tools           []toolSpec       `json:"tools"`
		ReasoningEffort string           `json:"reasoning_effort"`
	}
	raw, _ := io.ReadAll(r.Body)
	if err := json.Unmarshal(raw, &body); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	req := &tileReq{Model: body.Model, Stream: body.Stream, Msgs: body.Messages, Effort: body.ReasoningEffort, received: time.Now(), Purpose: "turn", raw: raw}
	for _, t := range body.Tools {
		req.Tools = append(req.Tools, t.Function.Name)
	}
	switch sys := req.system(); {
	case strings.HasPrefix(sys, titlePrompt):
		req.Purpose = "title"
	case strings.HasPrefix(sys, "You compact an AI agent's working context."):
		req.Purpose = "compact"
	}
	f.mu.Lock()
	f.reqs = append(f.reqs, req)
	f.mu.Unlock()
	var rep tileReply
	switch req.Purpose {
	case "title":
		rep = tileReply{Text: "A test conversation"}
	case "compact":
		rep = tileReply{Text: "Summary: the person asked for things and they were done."}
	default:
		rep = f.script(req)
	}
	if rep.Gate != nil {
		select {
		case <-rep.Gate:
		case <-r.Context().Done():
			return
		}
	}
	if rep.Status != 0 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(rep.Status)
		_, _ = io.WriteString(w, rep.Body)
		return
	}
	finish := orStr(rep.Finish, "stop")
	if len(rep.Calls) > 0 && rep.Finish == "" {
		finish = "tool_calls"
	}
	msgsJSON, _ := json.Marshal(body.Messages)
	tools, _ := json.Marshal(body.Tools)
	usage := map[string]any{"prompt_tokens": (len(msgsJSON) + len(tools)) / 4, "completion_tokens": 20} // about what a provider counts
	if !body.Stream {
		msg := map[string]any{"role": "assistant", "content": rep.Text}
		if rep.Think != "" {
			msg["reasoning_content"] = rep.Think
		}
		if len(rep.Calls) > 0 {
			msg["tool_calls"] = wireCalls(rep.Calls)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"index": 0, "message": msg, "finish_reason": finish}}, "usage": usage})
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	fl, _ := w.(http.Flusher)
	chunk := func(delta map[string]any, extra map[string]any) {
		c := map[string]any{"object": "chat.completion.chunk", "choices": []any{map[string]any{"index": 0, "delta": delta}}}
		for k, v := range extra {
			c[k] = v
		}
		b, _ := json.Marshal(c)
		fmt.Fprintf(w, "data: %s\n\n", b)
		if fl != nil {
			fl.Flush()
		}
	}
	for _, part := range halves(rep.Think) {
		chunk(map[string]any{"role": "assistant", "reasoning_content": part}, nil)
	}
	for _, part := range halves(rep.Text) {
		chunk(map[string]any{"content": part}, nil)
	}
	for i, c := range wireCalls(rep.Calls) {
		c["index"] = i
		chunk(map[string]any{"tool_calls": []any{c}}, nil)
	}
	b, _ := json.Marshal(map[string]any{"object": "chat.completion.chunk", "choices": []any{map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": finish}}, "usage": usage})
	fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", b)
}

func halves(s string) []string {
	if s == "" {
		return nil
	}
	n := len(s) / 2
	for n > 0 && n < len(s) && (s[n]&0xC0) == 0x80 {
		n--
	}
	if n == 0 {
		return []string{s}
	}
	return []string{s[:n], s[n:]}
}

func wireCalls(cs []tileFakeCall) []map[string]any {
	var out []map[string]any
	for _, c := range cs {
		out = append(out, map[string]any{"id": c.ID, "type": "function", "function": map[string]any{"name": c.Name, "arguments": c.Args}})
	}
	return out
}

// --- the agent and its client ---------------------------------------------------------

func tileTestEnv(t *testing.T, f *tileFakeModel) tileEnv {
	home := t.TempDir()
	e := tileEnv{Home: home, StateDir: home + "/.local/state/xbin-agent", Tile: "apps/demo", Shell: "/bin/bash"}
	if f != nil {
		e.LLMURL, e.LLMKey = f.url(), f.key
	}
	return e
}

type tileHarness struct {
	t     *testing.T
	env   tileEnv
	cwd   string
	c     *acp.Client
	perms *acp.Permissions
	mu    sync.Mutex
	evs   []acp.Event
	logs  []string
	more  chan struct{}
	done  chan int
	read  chan struct{}
	flush chan chan struct{} // a read of the log: closed once the pump has what the client emitted before it
	stop  context.CancelFunc
	hold  chan struct{} // tileStart.holdPump: closed by the first read of the log
	held  sync.Once
}

type tileStart struct {
	resume  string
	mode    string
	options map[string]string
	mcp     []acp.MCPServer
	dirs    []string // the session's other tiles (additionalDirectories)
	// holdPump: the pump that copies the client's events into the log takes
	// none until the log is first read — the latest it can run.
	holdPump bool
}

// startTile runs a fresh agent process (tileServe over pipes) and opens a
// session on it with sdk/acp's client.
func startTile(t *testing.T, env tileEnv, cwd string, st tileStart) (*tileHarness, error) {
	t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	h := &tileHarness{t: t, env: env, cwd: cwd, perms: acp.NewPermissions(), more: make(chan struct{}, 1),
		done: make(chan int, 1), read: make(chan struct{}), flush: make(chan chan struct{}), stop: stop}
	spawn := func(_ context.Context, cfg acp.Config) (*acp.Process, error) {
		cr, aw := io.Pipe() // the agent's stdout
		ar, cw := io.Pipe() // its stdin
		go func() {
			code := tileServe(ctx, ar, aw, env)
			_ = aw.Close()
			_ = ar.Close()
			h.done <- code
		}()
		return &acp.Process{Stdin: cw, Stdout: cr, Kill: func() { _ = cw.Close() }}, nil
	}
	if st.holdPump {
		h.hold = make(chan struct{})
	}
	h.c = acp.New()
	go func() {
		defer close(h.read)
		if h.hold != nil {
			<-h.hold
		}
		evs := h.c.Events()
		for {
			select {
			case e, ok := <-evs:
				if !ok {
					return
				}
				h.add(e)
			case done := <-h.flush:
				// what the client emitted before the read asked is in the
				// channel's buffer (or already taken): take that much
				for n := len(evs); n > 0; n-- {
					if e, ok := <-evs; ok {
						h.add(e)
					}
				}
				close(done)
			}
		}
	}()
	prov := acp.Provider{ID: "xbin", Name: "xbin Agent", Driver: "acp"} // no default mode: the session's own (a resume keeps it)
	err := h.c.Start(context.Background(), acp.Config{Provider: prov, Mode: st.mode, Options: st.options, ResumeID: st.resume, Cwd: cwd, Dirs: st.dirs, MCPServers: st.mcp,
		Spawn: spawn, Perms: h.perms, Version: "test", Log: func(s string) { h.mu.Lock(); h.logs = append(h.logs, s); h.mu.Unlock() }})
	t.Cleanup(func() { h.close() })
	return h, err
}

// close ends the client, so the agent's stdin ends and tileServe returns.
func (h *tileHarness) close() {
	if h.c == nil {
		return
	}
	_ = h.c.Close()
	select {
	case <-h.done:
	case <-time.After(15 * time.Second):
		h.t.Errorf("the agent did not end within 15s of its stdin closing")
		h.stop()
	}
	h.stop()
	h.release()
	<-h.read
	h.c = nil
}

// release lets a held pump go (tileStart.holdPump).
func (h *tileHarness) release() {
	if h.hold != nil {
		h.held.Do(func() { close(h.hold) })
	}
}

func (h *tileHarness) add(e acp.Event) {
	h.mu.Lock()
	h.evs = append(h.evs, e)
	h.mu.Unlock()
	select {
	case h.more <- struct{}{}:
	default:
	}
}

// events is the log as it stands, with every event the client had emitted
// by the call: the client emits on its read loop, in the order the frames
// came, into a buffered channel the pump copies from — so what came before
// an answer (session/load's replay) is in the channel once the call that
// waited on the answer returns, but maybe not yet in the log.
func (h *tileHarness) events() []acp.Event {
	h.release()
	done := make(chan struct{})
	select {
	case h.flush <- done:
		<-done
	case <-h.read: // the pump has ended: the log has every event
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]acp.Event(nil), h.evs...)
}

// waitEvent waits for an event from index from on that pred accepts.
func (h *tileHarness) waitEvent(from int, d time.Duration, what string, pred func(e acp.Event, data map[string]any) bool) (acp.Event, int) {
	h.t.Helper()
	deadline := time.After(d)
	for {
		evs := h.events()
		for i := from; i < len(evs); i++ {
			var data map[string]any
			_ = json.Unmarshal(evs[i].Data, &data)
			if pred(evs[i], data) {
				return evs[i], i
			}
		}
		select {
		case <-h.more:
		case <-deadline:
			h.t.Fatalf("no %s within %v; events:\n%s", what, d, dumpEvents(evs[min(from, len(evs)):]))
		}
	}
}

// turnEnd waits for the next turn.end from index from; its stop reason
// and where it was.
func (h *tileHarness) turnEnd(from int) (string, int) {
	h.t.Helper()
	e, i := h.waitEvent(from, 20*time.Second, "turn.end", func(e acp.Event, _ map[string]any) bool { return e.Type == acp.EvTurnEnd })
	var d struct{ StopReason, Error string }
	_ = json.Unmarshal(e.Data, &d)
	if d.Error != "" {
		h.t.Logf("turn.end error: %s", d.Error)
	}
	return d.StopReason, i
}

// prompt sends text and waits for its turn's end.
func (h *tileHarness) prompt(text string) (string, int, int) {
	h.t.Helper()
	from := len(h.events())
	if err := h.c.Send(context.Background(), text); err != nil {
		h.t.Fatalf("prompt: %v", err)
	}
	stop, end := h.turnEnd(from)
	return stop, from, end
}

// text is what the agent said (or thought) in events [from, to).
func (h *tileHarness) text(from, to int, thought bool) string {
	var b strings.Builder
	evs := h.events()
	for _, e := range evs[from:min(to, len(evs))] {
		var d struct{ Role, Text string }
		_ = json.Unmarshal(e.Data, &d)
		if (thought && e.Type == acp.EvThoughtDelta) || (!thought && e.Type == acp.EvMessageDelta && d.Role == "agent") {
			b.WriteString(d.Text)
		}
	}
	return b.String()
}

func (h *tileHarness) ofType(from, to int, typ string) []map[string]any {
	var out []map[string]any
	evs := h.events()
	for _, e := range evs[from:min(to, len(evs))] {
		if e.Type == typ {
			var d map[string]any
			_ = json.Unmarshal(e.Data, &d)
			out = append(out, d)
		}
	}
	return out
}

func dumpEvents(evs []acp.Event) string {
	var b strings.Builder
	for _, e := range evs {
		fmt.Fprintf(&b, "  %s %s\n", e.Type, clip(string(e.Data), 300))
	}
	return b.String()
}

// goroutinesSettle waits until no more than n goroutines run (the agent's
// own have ended); a dump of them when they don't.
func goroutinesSettle(t *testing.T, n int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for runtime.NumGoroutine() > n {
		if time.Now().After(deadline) {
			buf := make([]byte, 1<<20)
			t.Fatalf("%d goroutines left (at most %d expected):\n%s", runtime.NumGoroutine(), n, buf[:runtime.Stack(buf, true)])
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func writeFile(t *testing.T, path, s string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}
