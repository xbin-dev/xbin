// Package agenttools is xbind's tools for tile agent sessions (D343): the
// registry behind the one MCP server every coding agent session is given
// (`bx __agent-mcp`, relayed by the session's agent host to the daemon as
// _xbin/mcp — internal/agent/host door.go). The daemon answers initialize,
// tools/list and tools/call here, per session: what a session is offered,
// and the server's instructions, follow from the Session the call came
// from, which the daemon describes from the host pipe the frame arrived on
// — never from anything the agent sent.
//
// Another part of xbind adds a tool with Register (at boot, before the
// first session): a name, a description and an input schema for the
// model, an Offered predicate, a Handle func, and an optional Rules
// paragraph that joins the server's instructions while the tool is
// offered. A handler acts as the session — Session.Principal is what the
// same `bx` command from that session would authenticate as, so a tool is
// judged exactly as that command would be, nothing wider.
package agenttools

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/xbin-dev/xbin/internal/auth"
)

// Session is the agent session a call comes from, as the daemon knows it.
type Session struct {
	ID       string   // the agent session's id (/api/xbin/term/sessions/<id>)
	Tile     string   // the registered tile it runs on; on several, the one it starts in
	Tiles    []string // all tiles of a session on several, Tile first (nil: on one)
	Cwd      string   // the directory it opened in: the tile, or a directory inside it
	AtHome   bool     // …but its process starts in its $HOME (a partitioned tile's session)
	Person   string   // whose session it is: a user id, or "owner" (the owner token's)
	Provider string   // the coding agent's provider id: claude, codex, gemini, opencode, fake, …
	Net      string   // its network scope: none, internet, host, org, set:<name>
	API      bool     // it holds the tile API (XBIN_TOKEN); false: a code-only session
	// Deployment is the deployment its token is bound to ("" the primary).
	Deployment string
	// Parent is the session that started this one as its sub-agent ("":
	// none; D345). Origin is "" or the sealed component that opened it for
	// its person (a workspace agent, D229).
	Parent string
	Origin string
	// Job is the scheduled job this session is a run of ("": none; D346) —
	// a session xbind started with nobody connected.
	Job string
	// Analysis is the analysis a hidden analysis session runs ("": none,
	// every other session; D356): set by the code that opened that session
	// for its person, never from anything a session or a request says. Such
	// a session is offered the tools marked Tool.Analysis and nothing else,
	// and no other session is offered those (Registry.offered).
	Analysis string
	// Principal is what the same `bx` command run in this session would
	// authenticate as — its terminal token's principal (the tile acting as
	// itself, attributed to the person), resolved at each call. ok false:
	// the session holds no token (API false), or the token no longer
	// resolves (the session ended; its person was deleted or disabled). nil
	// is the same as ok false.
	Principal func() (auth.Principal, bool)
	// PrincipalOn is Principal on one of Tiles: what the session's own token
	// of that tile authenticates as. nil in a session on one tile.
	PrincipalOn func(tile string) (auth.Principal, bool)
}

// Several says whether the session has more than one tile.
func (s Session) Several() bool { return len(s.Tiles) > 1 }

// On is the session as if it ran on tile alone, one of its tiles: what a
// tool that is about one tile is handed. ok false: it isn't one of them.
func (s Session) On(tile string) (on Session, ok bool) {
	if tile == s.Tile {
		return s, true
	}
	if !slices.Contains(s.Tiles, tile) {
		return s, false
	}
	of := s.PrincipalOn
	s.Tile, s.Cwd, s.Deployment = tile, tile, ""
	s.Principal = func() (auth.Principal, bool) {
		if of == nil {
			return auth.Principal{}, false
		}
		return of(tile)
	}
	if p, ok := s.Principal(); ok {
		s.Deployment = p.Deployment
	}
	return s, true
}

// Who is the session's principal, resolved now (Session.Principal).
func (s Session) Who() (auth.Principal, bool) {
	if s.Principal == nil {
		return auth.Principal{}, false
	}
	return s.Principal()
}

// Tool is one tool of the door.
type Tool struct {
	// Name is unique, [a-z][a-z0-9_]{0,63}; Title an optional display
	// name; Description what the model reads to decide on a call.
	Name        string
	Title       string
	Description string
	// Schema is the JSON Schema of the call's arguments (type object).
	// OutputSchema, when set, describes Result.Structured.
	Schema       json.RawMessage
	OutputSchema json.RawMessage
	// Rules is a paragraph for the server's instructions while the tool is
	// offered ("" none): what an agent must know before it relies on it.
	Rules string
	// Several is what a session on several tiles reads in place of
	// Description, Schema and Rules (each: where it isn't empty); nil: the
	// same as every session.
	Several *Words
	// Offered says whether a session is given the tool (nil: every one).
	// A tool not offered is neither listed nor callable.
	Offered func(Session) bool
	// Analysis marks a tool of the hidden analysis sessions (D356): offered
	// to a session with Session.Analysis set — then Offered decides —, and
	// never to any other. Every tool without it is never offered to an
	// analysis session, whatever its Offered says.
	Analysis bool
	// Handle runs a call. args is the arguments object (never null; {} when
	// none came); decode it with DecodeArgs. An error is the call's error,
	// shown to the model as the tool's answer (the session goes on).
	Handle func(ctx context.Context, s Session, args json.RawMessage) (Result, error)
}

// Words is what the model reads of a tool.
type Words struct {
	Description string
	Schema      json.RawMessage
	Rules       string
}

// as is t as s reads it.
func (t Tool) as(s Session) Tool {
	if w := t.Several; w != nil && s.Several() {
		t.Description, t.Rules = cmp.Or(w.Description, t.Description), cmp.Or(w.Rules, t.Rules)
		if len(w.Schema) > 0 {
			t.Schema = w.Schema
		}
	}
	return t
}

// Result is a tool's answer.
type Result struct {
	Text       string // what the model reads
	IsError    bool   // the call failed in a way the model should see
	Structured any    // structuredContent (with Tool.OutputSchema), or nil
}

// Error is a JSON-RPC error answer (a protocol error: an unknown method,
// params that are no call). A tool's own failure is a Result instead.
type Error struct {
	Code    int
	Message string
}

func (e *Error) Error() string { return fmt.Sprintf("rpc %d: %s", e.Code, e.Message) }

// JSON-RPC codes the door answers.
const (
	CodeMethodNotFound = -32601
	CodeInvalidParams  = -32602
)

const (
	// ServerName is the MCP server's name: agents show its tools as
	// mcp__xbin__<tool> (Claude Code), xbin.<tool>, … .
	ServerName = "xbin"
	// MaxText caps one result's text: past it the text is cut, and says so.
	MaxText = 512 << 10
	// MaxResult caps one answer as sent: past it the call is an error.
	MaxResult = 1 << 20
)

// protocolVersions are the MCP revisions this server speaks, newest first:
// an initialize asking for one of them gets it, any other the newest. Its
// protocol is the 2024–2025 one (initialize, tools); a 2026 client probes
// server/discover first, which the relay answers "method not found", and
// falls back to initialize (the four pinned agents of D338 do).
var protocolVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

var nameRE = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// Registry is the door's tools.
type Registry struct {
	version string

	mu    sync.RWMutex
	tools []Tool
	notes []func(Session) string
	last  []func(Session) string // … that come after the tools' rules
}

// AddNote adds a line the server's instructions carry for a session when
// note answers one for it — what xbind tells an agent about its tile at
// the start of a session (an icon it lacks, D369), right after what the
// server is. A note's panic or empty answer says nothing.
func (r *Registry) AddNote(note func(Session) string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.notes = append(r.notes, note)
}

// AddLastNote is AddNote for a line that comes after the tools' rules: what
// a client that keeps only the beginning of the instructions may lose first.
func (r *Registry) AddLastNote(note func(Session) string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.last = append(r.last, note)
}

// notesFor are those of notes that say something for s, in their order.
func (r *Registry) notesFor(s Session, last bool) []string {
	r.mu.RLock()
	notes := r.notes
	if last {
		notes = r.last
	}
	r.mu.RUnlock()
	var out []string
	for _, n := range notes {
		if line := safeNote(n, s); line != "" {
			out = append(out, line)
		}
	}
	return out
}

func safeNote(n func(Session) string, s Session) (line string) {
	defer func() {
		if p := recover(); p != nil {
			slog.Error("agent tools: a note panicked", "session", s.ID, "panic", fmt.Sprint(p))
			line = ""
		}
	}()
	return strings.TrimSpace(n(s))
}

// New is an empty registry; version is xbind's (the server's version).
func New(version string) *Registry { return &Registry{version: version} }

// Register adds a tool; a bad or repeated name, a missing handler or a
// schema that is no JSON object is refused.
func (r *Registry) Register(t Tool) error {
	if !nameRE.MatchString(t.Name) {
		return fmt.Errorf("agenttools: tool name %q: want [a-z][a-z0-9_]{0,63}", t.Name)
	}
	if t.Handle == nil || strings.TrimSpace(t.Description) == "" {
		return fmt.Errorf("agenttools: tool %s needs a description and a handler", t.Name)
	}
	schemas := []json.RawMessage{t.Schema}
	if t.Several != nil && len(t.Several.Schema) > 0 {
		schemas = append(schemas, t.Several.Schema)
	}
	for _, raw := range schemas {
		var schema map[string]any
		if json.Unmarshal(raw, &schema) != nil || schema["type"] != "object" {
			return fmt.Errorf("agenttools: tool %s: its schema must be a JSON Schema object of type object", t.Name)
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, have := range r.tools {
		if have.Name == t.Name {
			return fmt.Errorf("agenttools: tool %s registered twice", t.Name)
		}
	}
	r.tools = append(r.tools, t)
	return nil
}

// MustRegister is Register for boot: a refusal is xbind's bug.
func (r *Registry) MustRegister(t Tool) {
	if err := r.Register(t); err != nil {
		panic(err)
	}
}

// offered is the tools s is given, in registration order.
func (r *Registry) offered(s Session) []Tool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []Tool
	for _, t := range r.tools {
		if offeredTo(t, s) {
			out = append(out, t.as(s))
		}
	}
	return out
}

func offeredTo(t Tool, s Session) (ok bool) {
	if t.Analysis != (s.Analysis != "") { // an analysis session's tools are its own, and only they are offered it (D356)
		return false
	}
	if t.Offered == nil {
		return true
	}
	defer func() { // a predicate's panic offers nothing
		if p := recover(); p != nil {
			slog.Error("agent tools: an Offered predicate panicked", "tool", t.Name, "session", s.ID, "panic", fmt.Sprint(p))
			ok = false
		}
	}()
	return t.Offered(s)
}

// Instructions is the server's instructions for s: what this server is,
// then each offered tool's rules.
func (r *Registry) Instructions(s Session) string {
	var b strings.Builder
	if s.Analysis != "" { // a hidden analysis session (D356): it reads one trajectory and acts as nobody
		b.WriteString("This server is xbind's own. Its tools read the one trajectory under analysis and take what the analysis writes; nothing else is reachable through it.")
		for _, t := range r.offered(s) {
			if t.Rules != "" {
				b.WriteString("\n\n" + strings.TrimSpace(t.Rules))
			}
		}
		return b.String()
	}
	b.WriteString("This server is xbind's own, the xbin workspace this coding session runs in")
	switch {
	case s.Several():
		fmt.Fprintf(&b, " (on %d tiles)", len(s.Tiles))
	case s.Tile != "":
		b.WriteString(" (on the tile " + s.Tile + ")")
	}
	b.WriteString(". Its tools act as this session, with exactly the rights the `bx` command has in its terminal, and work in every network scope, offline included.")
	for _, n := range r.notesFor(s, false) {
		b.WriteString("\n\n" + n)
	}
	for _, t := range r.offered(s) {
		if t.Rules != "" {
			b.WriteString("\n\n" + strings.TrimSpace(t.Rules))
		}
	}
	for _, n := range r.notesFor(s, true) {
		b.WriteString("\n\n" + n)
	}
	return b.String()
}

// Serve answers one MCP call of s: the result to send, or a protocol
// error. A tool's failure — unknown, not offered, bad arguments, its error
// or its panic — is a result with isError, never an error here.
func (r *Registry) Serve(ctx context.Context, s Session, method string, params json.RawMessage) (json.RawMessage, *Error) {
	switch method {
	case "initialize":
		return r.initialize(s, params)
	case "tools/list":
		return r.list(s)
	case "tools/call":
		return r.call(ctx, s, params)
	}
	return nil, &Error{Code: CodeMethodNotFound, Message: "method not found: " + method}
}

func (r *Registry) initialize(s Session, params json.RawMessage) (json.RawMessage, *Error) {
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
		ClientInfo      struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"clientInfo"`
	}
	if len(params) > 0 && string(params) != "null" && json.Unmarshal(params, &p) != nil {
		return nil, &Error{Code: CodeInvalidParams, Message: "bad initialize params"}
	}
	version := protocolVersions[0]
	for _, v := range protocolVersions {
		if v == p.ProtocolVersion {
			version = v
		}
	}
	slog.Info("agent tools: initialize", "session", s.ID, "tile", s.Tile, "provider", s.Provider,
		"client", clip(p.ClientInfo.Name+" "+p.ClientInfo.Version, 80), "asked", clip(p.ProtocolVersion, 40), "protocol", version)
	return marshal(map[string]any{
		"protocolVersion": version,
		"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
		"serverInfo":      map[string]any{"name": ServerName, "title": "xbin", "version": r.version},
		"instructions":    r.Instructions(s),
	})
}

func (r *Registry) list(s Session) (json.RawMessage, *Error) {
	tools := []map[string]any{}
	for _, t := range r.offered(s) {
		e := map[string]any{"name": t.Name, "description": t.Description, "inputSchema": t.Schema}
		if t.Title != "" {
			e["title"] = t.Title
		}
		if len(t.OutputSchema) > 0 {
			e["outputSchema"] = t.OutputSchema
		}
		tools = append(tools, e)
	}
	slog.Info("agent tools: list", "session", s.ID, "tile", s.Tile, "provider", s.Provider, "tools", len(tools))
	return marshal(map[string]any{"tools": tools})
}

func (r *Registry) call(ctx context.Context, s Session, params json.RawMessage) (json.RawMessage, *Error) {
	var p struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if json.Unmarshal(params, &p) != nil || p.Name == "" {
		return nil, &Error{Code: CodeInvalidParams, Message: "bad tools/call params: want {name, arguments}"}
	}
	start := time.Now()
	res := r.run(ctx, s, p.Name, p.Arguments)
	out, rerr := encodeResult(res)
	slog.Info("agent tool call", "session", s.ID, "tile", s.Tile, "provider", s.Provider, "tool", clip(p.Name, 64),
		"ok", !res.IsError && rerr == nil, "took", time.Since(start).Round(time.Millisecond)) // never the arguments: they may hold secrets
	return out, rerr
}

// run finds the tool, checks the arguments and runs the handler — every
// failure a tool error.
func (r *Registry) run(ctx context.Context, s Session, name string, args json.RawMessage) (res Result) {
	var tool *Tool
	r.mu.RLock()
	for i := range r.tools {
		if r.tools[i].Name == name {
			t := r.tools[i]
			tool = &t
		}
	}
	r.mu.RUnlock()
	switch {
	case tool == nil:
		return Errorf("there is no tool %q on this server (tools/list names the ones there are)", clip(name, 64))
	case !offeredTo(*tool, s):
		return Errorf("the tool %s is not offered to this session", tool.Name)
	}
	args = trimJSON(args)
	if len(args) == 0 || string(args) == "null" {
		args = json.RawMessage("{}")
	}
	if args[0] != '{' || !json.Valid(args) {
		return Errorf("bad arguments for %s: they must be a JSON object", tool.Name)
	}
	defer func() {
		if p := recover(); p != nil {
			slog.Error("agent tools: a tool panicked", "tool", tool.Name, "session", s.ID, "panic", fmt.Sprint(p), "stack", string(debug.Stack()))
			res = Errorf("the tool %s failed inside xbind (its log has the details)", tool.Name)
		}
	}()
	out, err := tool.Handle(ctx, s, args)
	if err != nil {
		var bad *argsError
		if errors.As(err, &bad) {
			return Errorf("bad arguments for %s: %s", tool.Name, bad.msg)
		}
		return Errorf("%s", err.Error())
	}
	return out
}

// Errorf is a tool error result.
func Errorf(format string, a ...any) Result {
	return Result{Text: fmt.Sprintf(format, a...), IsError: true}
}

// argsError is DecodeArgs' refusal: the call's arguments, not the tool.
type argsError struct{ msg string }

func (e *argsError) Error() string { return "bad arguments: " + e.msg }

// DecodeArgs decodes a call's arguments into v (a struct pointer): an
// unknown field or a wrong type is the caller's mistake, answered as such.
func DecodeArgs(args json.RawMessage, v any) error {
	dec := json.NewDecoder(strings.NewReader(string(args)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return &argsError{msg: strings.TrimPrefix(err.Error(), "json: ")}
	}
	return nil
}

// encodeResult is a Result as MCP's CallToolResult, its text cut at
// MaxText (saying so) and the whole at most MaxResult.
func encodeResult(res Result) (json.RawMessage, *Error) {
	text := res.Text
	if len(text) > MaxText {
		cut := MaxText
		for cut > 0 && !utf8.RuneStart(text[cut]) {
			cut--
		}
		text = text[:cut] + fmt.Sprintf("\n\n[cut by xbind at %d KiB of %d bytes]", MaxText>>10, len(res.Text))
	}
	m := map[string]any{"content": []map[string]any{{"type": "text", "text": text}}, "isError": res.IsError}
	if res.Structured != nil {
		m["structuredContent"] = res.Structured
	}
	out, rerr := marshal(m)
	if rerr == nil && len(out) > MaxResult {
		return marshal(map[string]any{"content": []map[string]any{{"type": "text",
			"text": fmt.Sprintf("the result was %d bytes, over the %d this server sends: ask for less", len(out), MaxResult)}}, "isError": true})
	}
	return out, rerr
}

func marshal(v any) (json.RawMessage, *Error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, &Error{Code: -32603, Message: "xbind could not encode the answer: " + err.Error()}
	}
	return b, nil
}

func trimJSON(b json.RawMessage) json.RawMessage {
	return json.RawMessage(strings.TrimSpace(string(b)))
}

// clip is s at most n bytes (a log field from the agent).
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}
