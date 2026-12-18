package agenttools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
)

// logCapture records xbind's log lines for a test.
type logCapture struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logCapture) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logCapture) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func captureLog(t *testing.T) *logCapture {
	t.Helper()
	lc := &logCapture{}
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(lc, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	return lc
}

var objSchema = json.RawMessage(`{"type":"object","properties":{"n":{"type":"integer"}}}`)

// testRegistry: echo (every session), apionly (sessions with the tile
// API, with rules), boom (panics), big (a huge answer), huge (a huge
// structured answer).
func testRegistry(t *testing.T) *Registry {
	t.Helper()
	r := New("v-test")
	r.MustRegister(Tool{Name: "echo", Description: "echo n", Schema: objSchema, Handle: func(ctx context.Context, s Session, args json.RawMessage) (Result, error) {
		var a struct{ N int }
		if err := DecodeArgs(args, &a); err != nil {
			return Result{}, err
		}
		if a.N < 0 {
			return Result{}, errors.New("n must not be negative")
		}
		who, ok := s.Who()
		return Result{Text: strings.Repeat("e", a.N) + " for " + s.ID + " " + who.Component + " " + map[bool]string{true: "with", false: "without"}[ok]}, nil
	}})
	r.MustRegister(Tool{Name: "apionly", Description: "needs the API", Schema: objSchema, Rules: "apionly rules: only with the API.",
		Offered: func(s Session) bool { return s.API },
		Handle: func(ctx context.Context, s Session, args json.RawMessage) (Result, error) {
			return Result{Text: "api ok"}, nil
		}})
	r.MustRegister(Tool{Name: "boom", Description: "panics", Schema: objSchema, Handle: func(ctx context.Context, s Session, args json.RawMessage) (Result, error) {
		panic("boom")
	}})
	r.MustRegister(Tool{Name: "big", Description: "a big text", Schema: objSchema, Handle: func(ctx context.Context, s Session, args json.RawMessage) (Result, error) {
		return Result{Text: strings.Repeat("é", MaxText)}, nil
	}})
	r.MustRegister(Tool{Name: "huge", Description: "a huge structure", Schema: objSchema, Handle: func(ctx context.Context, s Session, args json.RawMessage) (Result, error) {
		return Result{Text: "x", Structured: map[string]string{"blob": strings.Repeat("b", MaxResult)}}, nil
	}})
	return r
}

type callResult struct {
	Content []struct {
		Type, Text string
	}
	IsError           bool `json:"isError"`
	StructuredContent any  `json:"structuredContent"`
}

func call(t *testing.T, r *Registry, s Session, name, args string) callResult {
	t.Helper()
	params := `{"name":"` + name + `"`
	if args != "" {
		params += `,"arguments":` + args
	}
	out, rerr := r.Serve(context.Background(), s, "tools/call", json.RawMessage(params+"}"))
	if rerr != nil {
		t.Fatalf("tools/call %s: a protocol error: %v", name, rerr)
	}
	var cr callResult
	if err := json.Unmarshal(out, &cr); err != nil || len(cr.Content) != 1 || cr.Content[0].Type != "text" {
		t.Fatalf("tools/call %s: %s", name, out)
	}
	return cr
}

func TestRegisterRefusals(t *testing.T) {
	r := New("v")
	h := func(ctx context.Context, s Session, args json.RawMessage) (Result, error) { return Result{}, nil }
	for _, tool := range []Tool{
		{Name: "Bad-Name", Description: "d", Schema: objSchema, Handle: h},
		{Name: "", Description: "d", Schema: objSchema, Handle: h},
		{Name: "nohandler", Description: "d", Schema: objSchema},
		{Name: "nodesc", Schema: objSchema, Handle: h},
		{Name: "noschema", Description: "d", Handle: h},
		{Name: "arrayschema", Description: "d", Schema: json.RawMessage(`{"type":"array"}`), Handle: h},
	} {
		if err := r.Register(tool); err == nil {
			t.Errorf("%q was registered", tool.Name)
		}
	}
	if err := r.Register(Tool{Name: "ok", Description: "d", Schema: objSchema, Handle: h}); err != nil {
		t.Fatal(err)
	}
	if err := r.Register(Tool{Name: "ok", Description: "d", Schema: objSchema, Handle: h}); err == nil {
		t.Fatal("a name registered twice")
	}
}

// The list and the instructions follow the session: a tool not offered
// is neither listed nor callable, and its rules are not said.
func TestOfferedPerSession(t *testing.T) {
	r := testRegistry(t)
	lc := captureLog(t)
	names := func(s Session) string {
		out, rerr := r.Serve(context.Background(), s, "tools/list", nil)
		if rerr != nil {
			t.Fatal(rerr)
		}
		var l struct{ Tools []struct{ Name string } }
		_ = json.Unmarshal(out, &l)
		var n []string
		for _, x := range l.Tools {
			n = append(n, x.Name)
		}
		return strings.Join(n, ",")
	}
	code := Session{ID: "s1", Tile: "apps/x"}
	api := Session{ID: "s2", Tile: "apps/x", API: true}
	if got := names(code); got != "echo,boom,big,huge" {
		t.Fatalf("a code-only session lists %s", got)
	}
	if got := names(api); got != "echo,apionly,boom,big,huge" {
		t.Fatalf("an API session lists %s", got)
	}
	if strings.Contains(r.Instructions(code), "apionly rules") || !strings.Contains(r.Instructions(api), "apionly rules") {
		t.Fatalf("the rules follow the offer:\n%s\n--\n%s", r.Instructions(code), r.Instructions(api))
	}
	if cr := call(t, r, code, "apionly", "{}"); !cr.IsError || !strings.Contains(cr.Content[0].Text, "not offered to this session") {
		t.Fatalf("not offered: %+v", cr)
	}
	if cr := call(t, r, api, "apionly", ""); cr.IsError || cr.Content[0].Text != "api ok" {
		t.Fatalf("offered, no arguments: %+v", cr)
	}
	if !strings.Contains(lc.String(), "tools=4") || !strings.Contains(lc.String(), "tools=5") {
		t.Fatalf("the lists are not in the log: %s", lc.String())
	}
}

// Every failure of a call is the tool's answer, not a protocol error, and
// the next call is answered; the log says the session and the tool, never
// the arguments.
func TestCallFailuresAreToolErrors(t *testing.T) {
	r := testRegistry(t)
	lc := captureLog(t)
	who := func() (auth.Principal, bool) { return auth.Principal{Component: "apps/x", Via: "terminal"}, true }
	s := Session{ID: "sid-9", Tile: "apps/x", Principal: who}
	for _, c := range []struct{ name, args, want string }{
		{"nope", "{}", `there is no tool "nope"`},
		{"echo", `[1]`, "must be a JSON object"},
		{"echo", `"x"`, "must be a JSON object"},
		{"echo", `{"n":"three"}`, "bad arguments for echo"},
		{"echo", `{"secret":"hunter2"}`, `unknown field "secret"`},
		{"echo", `{"n":-1}`, "n must not be negative"},
		{"boom", `{}`, "failed inside xbind"},
	} {
		cr := call(t, r, s, c.name, c.args)
		if !cr.IsError || !strings.Contains(cr.Content[0].Text, c.want) {
			t.Errorf("%s %s: %+v, want %q", c.name, c.args, cr, c.want)
		}
	}
	if cr := call(t, r, s, "echo", `{"n":3}`); cr.IsError || cr.Content[0].Text != "eee for sid-9 apps/x with" {
		t.Fatalf("after the failures: %+v", cr)
	}
	if cr := call(t, r, Session{ID: "s0"}, "echo", `{"n":1}`); cr.Content[0].Text != "e for s0  without" {
		t.Fatalf("no principal: %+v", cr)
	}
	log := lc.String()
	if !strings.Contains(log, "agent tool call") || !strings.Contains(log, "session=sid-9") || !strings.Contains(log, "tool=echo") || !strings.Contains(log, "tool=boom") {
		t.Fatalf("the calls are not in the log:\n%s", log)
	}
	if strings.Contains(log, "hunter2") {
		t.Fatalf("an argument reached the log:\n%s", log)
	}
	// params that are no call, and a method this server doesn't have: protocol errors
	if _, rerr := r.Serve(context.Background(), s, "tools/call", json.RawMessage(`{"arguments":{}}`)); rerr == nil || rerr.Code != CodeInvalidParams {
		t.Fatalf("no name: %v", rerr)
	}
	if _, rerr := r.Serve(context.Background(), s, "resources/list", nil); rerr == nil || rerr.Code != CodeMethodNotFound {
		t.Fatalf("an unknown method: %v", rerr)
	}
}

// A long text is cut, and says so; an answer past MaxResult is an error.
func TestResultCaps(t *testing.T) {
	r := testRegistry(t)
	s := Session{ID: "s"}
	cr := call(t, r, s, "big", "{}")
	if cr.IsError || len(cr.Content[0].Text) > MaxText+100 || !strings.Contains(cr.Content[0].Text, "[cut by xbind at 512 KiB") {
		t.Fatalf("big: error %v, %d bytes", cr.IsError, len(cr.Content[0].Text))
	}
	if !strings.HasSuffix(strings.Split(cr.Content[0].Text, "\n\n[cut")[0], "é") {
		t.Fatal("the cut split a character")
	}
	cr = call(t, r, s, "huge", "{}")
	if !cr.IsError || !strings.Contains(cr.Content[0].Text, "over the 1048576 this server sends") || cr.StructuredContent != nil {
		t.Fatalf("huge: %+v", cr.Content)
	}
}

// initialize answers the revision the client asks for when it is one of
// ours, else the newest; the server's name, version and instructions.
func TestInitialize(t *testing.T) {
	r := testRegistry(t)
	lc := captureLog(t)
	s := Session{ID: "s7", Tile: "apps/x", Provider: "codex"}
	for asked, want := range map[string]string{"2025-06-18": "2025-06-18", "2024-11-05": "2024-11-05", "2026-07-28": "2025-11-25", "": "2025-11-25"} {
		out, rerr := r.Serve(context.Background(), s, "initialize", json.RawMessage(`{"protocolVersion":"`+asked+`","capabilities":{},"clientInfo":{"name":"codex-mcp-client","version":"0.177.4"}}`))
		if rerr != nil {
			t.Fatal(rerr)
		}
		var res struct {
			ProtocolVersion string
			Capabilities    map[string]any
			ServerInfo      struct{ Name, Version string }
			Instructions    string
		}
		if err := json.Unmarshal(out, &res); err != nil {
			t.Fatal(err)
		}
		if res.ProtocolVersion != want || res.ServerInfo.Name != "xbin" || res.ServerInfo.Version != "v-test" || res.Capabilities["tools"] == nil || !strings.Contains(res.Instructions, "apps/x") {
			t.Fatalf("asked %q: %s", asked, out)
		}
	}
	if !strings.Contains(lc.String(), `client="codex-mcp-client 0.177.4"`) || !strings.Contains(lc.String(), "session=s7") {
		t.Fatalf("initialize is not in the log: %s", lc.String())
	}
	if _, rerr := r.Serve(context.Background(), s, "initialize", json.RawMessage(`[1]`)); rerr == nil {
		t.Fatal("bad initialize params accepted")
	}
}

// With only xbin_docs registered the instructions stay short.
func TestInstructionsLength(t *testing.T) {
	r := New("v")
	r.MustRegister(Docs(nil))
	got := r.Instructions(Session{Tile: "apps/some-long-tile-name"})
	if len(got) > 1200 {
		t.Fatalf("%d characters:\n%s", len(got), got)
	}
	if !strings.Contains(got, "xbin_docs") || !strings.Contains(got, "`bx`") {
		t.Fatalf("instructions:\n%s", got)
	}
}

// A predicate's panic offers nothing; the session goes on.
func TestOfferedPanic(t *testing.T) {
	r := New("v")
	r.MustRegister(Tool{Name: "odd", Description: "d", Schema: objSchema, Offered: func(Session) bool { panic("x") },
		Handle: func(ctx context.Context, s Session, args json.RawMessage) (Result, error) {
			return Result{Text: "ran"}, nil
		}})
	captureLog(t)
	if cr := call(t, r, Session{ID: "s"}, "odd", "{}"); !cr.IsError {
		t.Fatalf("a panicking predicate offered its tool: %+v", cr)
	}
}

// covers D369 — a note is a line the instructions carry for a session it
// answers for (a tile without an icon), right after what the server is and
// before the tools' rules; an empty answer or a panic says nothing, and a
// hidden analysis session gets none.
func TestInstructionsNotes(t *testing.T) {
	r := New("v")
	r.MustRegister(Docs(nil))
	r.AddNote(func(s Session) string {
		if s.Tile == "apps/plain" {
			return "This tile has no icon of its own yet.\n"
		}
		return ""
	})
	r.AddNote(func(s Session) string {
		if s.Tile == "apps/odd" {
			panic("x")
		}
		return ""
	})
	captureLog(t)
	got := r.Instructions(Session{Tile: "apps/plain"})
	server, rest, ok := strings.Cut(got, "\n\nThis tile has no icon of its own yet.")
	if !ok || !strings.HasPrefix(server, "This server is xbind's own") || !strings.Contains(rest, "xbin_docs") {
		t.Fatalf("instructions:\n%s", got)
	}
	for _, s := range []Session{{Tile: "apps/drawn"}, {Tile: "apps/odd"}, {Tile: "apps/plain", Analysis: "a1"}} {
		if got := r.Instructions(s); strings.Contains(got, "icon") {
			t.Fatalf("%+v: %s", s, got)
		}
	}
}
