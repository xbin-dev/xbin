// tile_analyst.go — xbin Agent's analyst mode (D356, stage B;
// docs/protocol/agents.md §The analysis session): the program xbind starts
// as the hidden session of an analysis of a tile agent session — with
// XBIN_AGENT_MODE=analyst, which nothing but xbind's analysis start sets
// (internal/term analysissess.go): no route, flag, option or provider of a
// person's session names it, and a person who ran the program so in a
// sandbox of their own would get a program with less, not more: its tools
// are the door's analyst tools, which the door offers only to the session
// xbind opened for a running analysis.
//
// In this mode the process is the analyst and nothing else:
//
//   - one session, one turn: session/new names the analysis in its _meta
//     (sdk/acp TraceAnalystStart: the kind, the nonce of the quoted data,
//     the model, the most model calls); session/prompt is its task; nothing
//     else is served (no load, no modes, no options, no steering, no trace);
//   - its conversation lives in memory (an in-memory database): nothing it
//     read of the trajectory is written to a disk, in any home;
//   - its one class, `analyst`: its tools are the door's analyst tools by
//     their own names (traj_*, the emit) — no file, command, web, memory,
//     note, notify, sub-agent or xbin tool, no ask_user, no finish, no
//     other MCP server, no instruction file; a call of anything else is
//     refused;
//   - its prompts are the analyst's (trace_analyst.go, the same words stage
//     A's engine uses), nothing of the tile's: the environment block and the
//     MCP servers' instructions are not added;
//   - its ceiling is held at every model call (analysisAdmit): the calls
//     and the prompt tokens xbind said, besides xbind's own watch.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// analystModeValue is XBIN_AGENT_MODE's value of an analysis session.
const analystModeValue = acp.TraceAnalystMode

var analystModeOn atomic.Bool

// analystMode: this process is an analysis's hidden session.
func analystMode() bool { return analystModeOn.Load() }

// doorServer is the door's MCP server's name (internal/agenttools
// ServerName): the one server an analyst reaches.
const doorServer = "xbin"

// doorAnalystTools are the door's analyst tools, by name (sdk/acp's).
var doorAnalystTools = func() map[string]bool {
	m := map[string]bool{"overview_emit": true, "answer_emit": true}
	for _, t := range acp.TraceAnalystReads() {
		m[t.Name] = true
	}
	return m
}()

// analystMain runs the process as an analysis's session; its exit code.
func analystMain() int {
	log.SetOutput(os.Stderr) // stdout carries ACP frames and nothing else
	_ = os.Unsetenv(wsModeEnv)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	return analystServe(ctx, os.Stdin, os.Stdout, readTileEnv(os.Getenv))
}

// analystServe is the analyst mode over any pair of streams (tests run it
// over pipes).
func analystServe(ctx context.Context, in io.Reader, out io.Writer, env tileEnv) int {
	analystModeOn.Store(true)
	tileSetup(env) // the connector as the engine's model, with the session's key (tile_llm.go)
	tileClassStore.Store(&classState{list: []agentClass{analystTileClass()}, def: analystClass, stored: map[string]bool{}})
	s := newTileServer(ctx, in, out, env)
	s.analyst = true
	return s.serve()
}

// analystTileClass is the analyst mode's one class: MCP tools of the door
// alone (runToolSpecs narrows them to its analyst tools).
func analystTileClass() agentClass {
	return agentClass{ID: analystClass, Name: "Analyst", Icon: "◎",
		Description: "Reads one agent trajectory through xbind's door and writes about it, citing its words.",
		Toolsets:    []string{tsInternal}, MCP: classSet{Names: []string{doorServer}, set: true}}
}

// analystDeny: every core tool — an analyst has the door's tools alone.
var analystDeny = []string{"memory_set", "memory_get", "memory_delete", "message_get", "note", "finish", "yield", "ask_user",
	"notify_user", "xbin_call", "recall", "attach_to_reply", "state_changed"}

// analystConfig is the analysis session's config.
func analystTileConfig(st acp.TraceAnalystStart) Config {
	c := defaultConfig()
	c.setClass(analystTileClass(), true)
	if st.Kind == "overview" {
		c.System = analystSystemOverview(st.Nonce)
	} else {
		c.System = analystSystemWhy(st.Nonce)
	}
	c.Pick, c.Model = st.Model, st.Model
	c.Features = map[string]bool{"streaming": true, "parallelTools": true, "recall": false, "vision": false, "titles": false, "watcher": false,
		"files": false, "repl": false, "workflow": false, "threads": false, "judge": false, "docs": false, "skills": false}
	c.Deny = append([]string(nil), analystDeny...)
	c.Subagents, c.Approve = false, false
	c.MaxTurnSteps = st.Calls
	return c
}

// doorAnalystSpecs is an analyst's whole tool list: the door's analyst
// tools, by their own names (as its prompt names them).
func doorAnalystSpecs(mcp []toolSpec) []toolSpec {
	var out []toolSpec
	for _, s := range mcp {
		server, tool, ok := strings.Cut(strings.TrimPrefix(s.Function.Name, "mcp:"), ":")
		if !ok || !strings.HasPrefix(s.Function.Name, "mcp:") || server != doorServer || !doorAnalystTools[tool] {
			continue
		}
		s.Function.Name = tool
		out = append(out, s)
	}
	return out
}

// runDoorAnalystTool is runTool for an analyst: a door analyst tool, called
// on the door, or nothing.
func (ag *Agent) runDoorAnalystTool(ctx context.Context, run *Run, cfg Config, name string, args map[string]any) (string, error) {
	if !doorAnalystTools[name] {
		return "", fmt.Errorf("%s is not available to the analyst: it reads one trajectory through its traj_* tools and writes with its emit tool — nothing else", name)
	}
	return ag.mcpCall(ctx, run, cfg, "mcp:"+doorServer+":"+name, args)
}

// --- the ceiling --------------------------------------------------------------------

// analystCeiling is the analysis's ceiling and what it spent, held at every
// model call.
var analystCeiling struct {
	mu            sync.Mutex
	calls, spent  int
	tokens, input int64
}

func analystSetCeiling(calls int, tokens int64) {
	analystCeiling.mu.Lock()
	analystCeiling.calls, analystCeiling.tokens = calls, tokens
	analystCeiling.mu.Unlock()
}

// analystAdmit refuses a model call past the ceiling.
func analystAdmit() error {
	c := &analystCeiling
	c.mu.Lock()
	defer c.mu.Unlock()
	if (c.calls > 0 && c.spent >= c.calls) || (c.tokens > 0 && c.input >= c.tokens) {
		return fmt.Errorf("%w of %d model calls and %d prompt tokens (it spent %d calls, %d tokens)", errAnalysisCeiling, c.calls, c.tokens, c.spent, c.input)
	}
	return nil
}

// analystSpent counts a model call.
func analystSpent(prompt int) {
	c := &analystCeiling
	c.mu.Lock()
	c.spent++
	c.input += int64(prompt)
	c.mu.Unlock()
}

// --- the ACP side -------------------------------------------------------------------

// analystHandler is the handler of a method in analyst mode (nil: refused,
// with the error).
func (s *tileServer) analystHandler(m *acp.Message) (tileHandler, any, *acp.Error) {
	switch m.Method {
	case acp.MInitialize:
		return nil, s.analystInitialize(), nil
	case acp.MSessionNew:
		return s.analystNew, nil, nil
	case acp.MSessionPrompt:
		return s.withSession(func(ctx context.Context, ss *tileSession, p json.RawMessage) (any, *acp.Error) {
			return ss.prompt(ctx, p)
		}), nil, nil
	}
	return nil, nil, &acp.Error{Code: acp.CodeMethodNotFound, Message: "method not found: " + m.Method + " (an analysis session runs its one analysis)"}
}

func (s *tileServer) analystInitialize() any {
	return map[string]any{
		"protocolVersion": acp.ProtocolVersion,
		"agentCapabilities": map[string]any{"loadSession": false,
			"promptCapabilities": map[string]any{"image": false, "audio": false, "embeddedContext": false},
			"mcpCapabilities":    map[string]any{"http": false, "sse": false}},
		"authMethods": []any{},
		"agentInfo":   map[string]any{"name": "xbin-agent", "title": "xbin Agent (analyst)", "version": tileVersion()},
		"_meta":       map[string]any{"analyst": map[string]any{"v": 1}},
	}
}

// analystNew is session/new in analyst mode: the one session, its
// conversation in memory, the analyst's config, the door alone.
func (s *tileServer) analystNew(ctx context.Context, params json.RawMessage) (any, *acp.Error) {
	var p struct {
		Cwd        string                     `json:"cwd"`
		MCPServers []json.RawMessage          `json:"mcpServers"`
		Meta       map[string]json.RawMessage `json:"_meta"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, &acp.Error{Code: acp.CodeInvalidParams, Message: "bad params: " + err.Error()}
	}
	var st acp.TraceAnalystStart
	var tokens int64
	_ = json.Unmarshal(p.Meta[acp.TraceAnalystMetaKey], &st)
	_ = json.Unmarshal(p.Meta["tokens"], &tokens)
	switch {
	case st.Kind != "why" && st.Kind != "overview":
		return nil, &acp.Error{Code: acp.CodeInvalidParams, Message: "_meta." + acp.TraceAnalystMetaKey + ".kind: why or overview"}
	case len(st.Nonce) != 16 || strings.Trim(st.Nonce, "0123456789abcdef") != "":
		return nil, &acp.Error{Code: acp.CodeInvalidParams, Message: "_meta." + acp.TraceAnalystMetaKey + ".nonce: 16 hex digits"}
	case st.Calls < 1 || st.Calls > 64 || strings.TrimSpace(st.Model) == "":
		return nil, &acp.Error{Code: acp.CodeInvalidParams, Message: "_meta." + acp.TraceAnalystMetaKey + ": a model and 1 to 64 calls"}
	}
	s.mu.Lock()
	n := len(s.sessions)
	s.mu.Unlock()
	if n > 0 {
		return nil, &acp.Error{Code: acp.CodeInvalidRequest, Message: "an analysis session runs one analysis"}
	}
	cwd, aerr := tileCwd(p.Cwd)
	if aerr != nil {
		return nil, aerr
	}
	ss, err := s.openInMemory(newTileSessionID(), cwd)
	if err != nil {
		return nil, &acp.Error{Code: acp.CodeInternal, Message: err.Error()}
	}
	run, err := ss.ag.startRunOpts(runOpts{Title: "Analysis", Hold: true, Cfg: analystTileConfig(st),
		Stamp: runStamp{Visibility: visPrivate, TeamRole: roleViewer, Origin: analysisOrigin, TitleSrc: "origin"}})
	if err == nil {
		ss.root = run.ID
		err = ss.db.putSetting(setTileRoot, itoa(run.ID))
	}
	if err != nil {
		ss.close()
		return nil, &acp.Error{Code: acp.CodeInternal, Message: "starting the analysis: " + err.Error()}
	}
	var door []json.RawMessage // the door alone, whatever else is named
	for _, raw := range p.MCPServers {
		var srv struct{ Name string }
		if json.Unmarshal(raw, &srv) == nil && srv.Name == doorServer {
			door = append(door, raw)
		}
	}
	ss.mcpServers(door)
	analystSetCeiling(st.Calls, tokens)
	if aerr := s.register(ss); aerr != nil {
		return nil, aerr
	}
	ss.eng.takeOver()
	return map[string]any{"sessionId": ss.id}, nil
}

// openInMemory is s.open for an analysis: its database in memory, no lock
// (nothing else can open it), nothing on a disk.
func (s *tileServer) openInMemory(id, cwd string) (*tileSession, error) {
	db, err := openDB(":memory:")
	if err != nil {
		return nil, fmt.Errorf("opening the analysis's database: %w", err)
	}
	db.features = false
	ag := &Agent{db: db, repl: newReplRegistry(), toolSem: make(chan struct{}, maxToolsGlobal),
		blobs: tileBlobs{dir: filepath.Join(os.TempDir(), "xbin-analyst-"+id)}, blobCache: newBlobCache(1 << 20), noGateway: true}
	eng := newEngine(db, ag, newTileLLM(), "")
	ss := &tileSession{srv: s, id: id, cwd: cwd, db: db, ag: ag, eng: eng,
		kick: make(chan struct{}, 1), waiting: map[*tileCall]int64{}, rules: map[string]bool{}}
	ss.tr.s = ss
	ss.mode.Store(tileModeAuto)
	eng.base = context.WithValue(eng.base, tileSessKey{}, ss)
	eng.hub.tap = ss.onEvent
	return ss, nil
}
