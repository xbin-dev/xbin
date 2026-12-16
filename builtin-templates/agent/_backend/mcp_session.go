// mcp_session.go — the MCP servers an ACP client gives a session (D342): in
// tile mode xbind passes them in session/new and session/load (always one
// stdio server named `xbin`, its own tools: D343). They are registered for
// that session's conversation, on top of the stored servers (mcp.go: the
// `mcp` slot, config.mcp, those connected by URL), which they never replace:
// one named like a stored server is left out. Their tools are named as any
// MCP server's (mcp:<server>:<tool>) and offered as the class allows.
//
// Outside tile mode nothing registers: a stdio server would be the backend
// running a program named by data. Stored configuration can't name one
// either — MCPServer has no field for a command — and no route or tool adds
// a server here.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// acpMCPServer is one entry of ACP's mcpServers: a stdio server {name,
// command, args, env:[{name, value}]} or an HTTP one {type:"http", name,
// url, headers:[{name, value}]}.
type acpMCPServer struct {
	Type    string         `json:"type,omitempty"`
	Name    string         `json:"name"`
	Command string         `json:"command,omitempty"`
	Args    []string       `json:"args,omitempty"`
	Env     []acpNameValue `json:"env,omitempty"`
	URL     string         `json:"url,omitempty"`
	Headers []acpNameValue `json:"headers,omitempty"`
}

type acpNameValue struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// mcpInit is what an initialize result says that this client keeps.
type mcpInit struct {
	ProtocolVersion string `json:"protocolVersion"`
	Instructions    string `json:"instructions"`
	ServerInfo      struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	} `json:"serverInfo"`
}

// mcpInstructionsMax bounds the instructions kept of one server.
const mcpInstructionsMax = 8 << 10

// mcpInfo is what a session server's initialize said (its instructions), for
// the prompt.
type mcpInfo struct {
	mu           sync.Mutex
	instructions string
}

func (i *mcpInfo) set(init mcpInit) {
	t := strings.ToValidUTF8(strings.TrimSpace(init.Instructions), "")
	if len(t) > mcpInstructionsMax {
		t = strings.ToValidUTF8(t[:mcpInstructionsMax], "") + "…"
	}
	i.mu.Lock()
	i.instructions = t
	i.mu.Unlock()
}

func (i *mcpInfo) get() string {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.instructions
}

type mcpSessionKey struct {
	ag   *Agent
	root int64
}

type mcpSession struct {
	servers []MCPServer
	clash   map[string]bool // its names a stored server has too (logged once)
}

var mcpSessions = struct {
	sync.Mutex
	m map[mcpSessionKey]*mcpSession
}{m: map[mcpSessionKey]*mcpSession{}}

// setSessionMCPServers registers the MCP servers an ACP client gave a session
// — session/new's or session/load's mcpServers array, as it came — for the
// conversation root (the session's top-level run), cwd being the session's
// directory (a stdio server starts there). It is what the ACP side calls
// after creating or loading the session's conversation, before its first
// prompt; calling it again (session/load) replaces the session's set: a
// stdio server given again unchanged keeps its process (and has its failure
// count cleared), one no longer given is stopped. An empty array ends them
// all, as endSessionMCPServers does.
//
// Servers start lazily, at the conversation's first tool discovery. Entries
// it can't use (no name, a name given twice or holding ':', no command, an
// HTTP server without an http(s) url, the old SSE transport) are left out and
// named in the error; the rest are registered. Outside tile mode it
// registers nothing and fails.
func (ag *Agent) setSessionMCPServers(root int64, cwd string, mcpServers json.RawMessage) error {
	if !tileMode() {
		return errors.New("MCP servers are given to a session only in a tile's coding agent (tile mode): " + errStdioOutsideTile.Error())
	}
	if ag == nil || root <= 0 {
		return fmt.Errorf("mcpServers: no conversation (root %d)", root)
	}
	var given []acpMCPServer
	if raw := bytes.TrimSpace(mcpServers); len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &given); err != nil {
			return fmt.Errorf("mcpServers: %w", err)
		}
	}
	var servers []MCPServer
	var specs []*stdioSpec // servers[i]'s, when stdio
	var refused []string
	for _, g := range given {
		srv, spec, err := g.parse(cwd)
		if err == nil && slices.ContainsFunc(servers, func(s MCPServer) bool { return s.Name == srv.Name }) {
			err = fmt.Errorf("%q: a second server of that name", srv.Name)
		}
		if err != nil {
			refused = append(refused, err.Error())
			continue
		}
		servers, specs = append(servers, srv), append(specs, spec)
	}

	key := mcpSessionKey{ag, root}
	var retire []*stdioServer
	mcpSessions.Lock()
	old := mcpSessions.m[key]
	for i := range servers {
		if specs[i] == nil {
			continue
		}
		if o := old.stdioNamed(servers[i].Name); o != nil && o.spec.same(*specs[i]) {
			o.revive()
			servers[i].stdio, servers[i].info = o, o.info
			continue
		}
		servers[i].info = &mcpInfo{}
		servers[i].stdio = newStdioServer(servers[i].Name, *specs[i], servers[i].info)
	}
	if old != nil {
		for _, o := range old.servers {
			if o.stdio != nil && !slices.ContainsFunc(servers, func(s MCPServer) bool { return s.stdio == o.stdio }) {
				retire = append(retire, o.stdio)
			}
		}
	}
	if len(servers) == 0 {
		delete(mcpSessions.m, key)
	} else {
		mcpSessions.m[key] = &mcpSession{servers: servers, clash: map[string]bool{}}
	}
	mcpSessions.Unlock()
	for _, s := range retire {
		mcpStdioGo(s.close) // a session/load doesn't wait for the old ones to stop
	}
	if len(refused) > 0 {
		return fmt.Errorf("mcpServers: left out: %s", strings.Join(refused, "; "))
	}
	return nil
}

// endSessionMCPServers ends a session's servers (its conversation root): its
// stdio servers are stopped with their process groups, and waited for. The
// ACP side calls it when the session ends; stopAllMCPStdio, when the process
// does.
func (ag *Agent) endSessionMCPServers(root int64) {
	mcpSessions.Lock()
	sess := mcpSessions.m[mcpSessionKey{ag, root}]
	delete(mcpSessions.m, mcpSessionKey{ag, root})
	mcpSessions.Unlock()
	if sess != nil {
		closeStdio(sess.servers)
	}
}

// stopAllMCPStdio stops every session's stdio servers, at once, and waits
// (at most about 2×mcpStdioGrace): the process is ending. Tile mode's main
// calls it on its way out; a server outliving a crash gets SIGKILL from the
// kernel instead (Linux: mcp_stdio_linux.go).
func stopAllMCPStdio() {
	mcpSessions.Lock()
	var all []MCPServer
	for k, sess := range mcpSessions.m {
		all = append(all, sess.servers...)
		delete(mcpSessions.m, k)
	}
	mcpSessions.Unlock()
	closeStdio(all)
}

func closeStdio(servers []MCPServer) {
	var wg sync.WaitGroup
	for _, s := range servers {
		if s.stdio != nil {
			wg.Add(1)
			go func() { defer wg.Done(); s.stdio.close() }()
		}
	}
	wg.Wait()
}

// mcpInstructions is one server's instructions (its initialize result's).
type mcpInstructions struct {
	Server string `json:"server"`
	Text   string `json:"text"`
}

// sessionMCPInstructions is the instructions the servers given to a session
// (setSessionMCPServers) sent, in the order given — for the prompt: what the
// server says about using its tools (xbind's `xbin` carries the rules of a
// tile held while the agent works, D344). A server's are known once it has
// been initialized: at the conversation's first tool discovery, which a turn
// runs before the model is first asked; a server not yet started, or that
// sent none, is absent. The stored servers' instructions aren't read (as
// before tile mode, nothing reads an HTTP server's instructions).
func (ag *Agent) sessionMCPInstructions(root int64) []mcpInstructions {
	mcpSessions.Lock()
	sess := mcpSessions.m[mcpSessionKey{ag, root}]
	var servers []MCPServer
	if sess != nil {
		servers = slices.Clone(sess.servers)
	}
	mcpSessions.Unlock()
	var out []mcpInstructions
	for _, s := range servers {
		if s.info == nil {
			continue
		}
		if t := s.info.get(); t != "" {
			out = append(out, mcpInstructions{Server: s.Name, Text: t})
		}
	}
	return out
}

func (sess *mcpSession) stdioNamed(name string) *stdioServer {
	if sess == nil {
		return nil
	}
	for _, s := range sess.servers {
		if s.Name == name && s.stdio != nil {
			return s.stdio
		}
	}
	return nil
}

// revive clears a server's failures: its session was given it again.
func (s *stdioServer) revive() {
	s.mu.Lock()
	s.failures, s.broken = 0, nil
	s.mu.Unlock()
}

// parse checks one entry: an MCPServer, and its stdio spec when it is one.
func (g acpMCPServer) parse(cwd string) (MCPServer, *stdioSpec, error) {
	name := strings.TrimSpace(g.Name)
	if err := mcpSessionName(name); err != nil {
		return MCPServer{}, nil, err
	}
	switch {
	case g.Type == "sse":
		return MCPServer{}, nil, fmt.Errorf("%q: the old HTTP+SSE transport isn't spoken — give the server's streamable-HTTP address (type http)", name)
	case g.Type == "http" || g.Type == "" && g.Command == "" && g.URL != "":
		u, err := url.Parse(strings.TrimSpace(g.URL))
		if err != nil || u.Host == "" || u.Scheme != "http" && u.Scheme != "https" {
			return MCPServer{}, nil, fmt.Errorf("%q: url: an http(s) address of a streamable-HTTP MCP server", name)
		}
		srv := MCPServer{Name: name, URL: u.String(), info: &mcpInfo{}}
		for _, h := range g.Headers {
			if h.Name == "" || strings.ContainsAny(h.Name, ":\r\n\x00") || strings.ContainsAny(h.Value, "\r\n\x00") {
				return MCPServer{}, nil, fmt.Errorf("%q: header %q: not a header", name, clip(h.Name, 60))
			}
			if srv.Headers == nil {
				srv.Headers = map[string]string{}
			}
			srv.Headers[h.Name] = h.Value
		}
		return srv, nil, nil
	case g.Type != "" && g.Type != "stdio":
		return MCPServer{}, nil, fmt.Errorf("%q: transport %q isn't spoken (stdio, http)", name, clip(g.Type, 30))
	}
	if strings.TrimSpace(g.Command) == "" || strings.ContainsRune(g.Command, 0) {
		return MCPServer{}, nil, fmt.Errorf("%q: no command", name)
	}
	spec := &stdioSpec{Command: g.Command, Args: g.Args}
	for _, a := range g.Args {
		if strings.ContainsRune(a, 0) {
			return MCPServer{}, nil, fmt.Errorf("%q: an argument holds a NUL", name)
		}
	}
	for _, e := range g.Env {
		if e.Name == "" || strings.ContainsAny(e.Name, "=\x00") || strings.ContainsRune(e.Value, 0) {
			return MCPServer{}, nil, fmt.Errorf("%q: env %q: not a variable", name, clip(e.Name, 60))
		}
		spec.Env = append(spec.Env, e.Name+"="+e.Value)
	}
	if filepath.IsAbs(cwd) {
		spec.Dir = cwd
	}
	return MCPServer{Name: name}, spec, nil
}

// mcpSessionName: a server's name names its tools (mcp:<name>:<tool>).
func mcpSessionName(name string) error {
	switch {
	case name == "":
		return errors.New("a server with no name")
	case len(name) > 64:
		return fmt.Errorf("%q: a name of at most 64 bytes", clip(name, 64))
	case strings.ContainsFunc(name, func(r rune) bool { return r == ':' || r <= ' ' || r == 0x7f }):
		return fmt.Errorf("%q: a name without ':', spaces or control characters", mcpPlain(name, 64))
	}
	return nil
}

// --- reaching them ------------------------------------------------------------------------

// mcpStdioWaitMax bounds a session stdio server's call that asks to wait:
// xbind's `xbin` tools wait up to 10 minutes (their wait_seconds) for a
// build, a deploy, a log line — and a minute's margin.
var mcpStdioWaitMax = 11 * time.Minute

const mcpStdioWaitMargin = time.Minute

// toolTimeoutFor is one tool call's timeout (0: none): the configured tool
// timeout, or — for a tool of a session's stdio server (tile mode) whose
// arguments ask it to wait (wait_seconds) — that wait and a minute, up to
// mcpStdioWaitMax, when that is longer. The engine applies it (runOneTool);
// a call stopped by it, or by its turn, tells the server
// (notifications/cancelled).
func (ag *Agent) toolTimeoutFor(ctx context.Context, run *Run, cfg Config, name string, args map[string]any) time.Duration {
	base := time.Duration(max(cfg.ToolTimeout, 0)) * time.Second
	wait := mcpWaitSeconds(args["wait_seconds"])
	if base == 0 || wait <= 0 || run == nil || !tileMode() || !strings.HasPrefix(name, "mcp:") {
		return base
	}
	server := mcpServerOf(name)
	for _, s := range ag.mcpServersIn(withMCPConversation(ctx, rootOf(run)), cfg) {
		if s.Name == server {
			if s.stdio == nil {
				return base
			}
			return max(base, min(time.Duration(wait*float64(time.Second))+mcpStdioWaitMargin, mcpStdioWaitMax))
		}
	}
	return base
}

// mcpWaitSeconds reads a wait_seconds argument: a number, or a numeral.
func mcpWaitSeconds(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case json.Number:
		f, _ := n.Float64()
		return f
	case string:
		f, _ := strconv.ParseFloat(strings.TrimSpace(n), 64)
		return f
	}
	return 0
}

type mcpConvKey struct{}

// withMCPConversation marks ctx as the conversation root's: its session's
// servers (setSessionMCPServers) join the stored ones.
func withMCPConversation(ctx context.Context, root int64) context.Context {
	return context.WithValue(ctx, mcpConvKey{}, root)
}

func mcpConversationOf(ctx context.Context) int64 {
	root, _ := ctx.Value(mcpConvKey{}).(int64)
	return root
}

// mcpServersIn is allMCPServersIn and, in tile mode, the servers ctx's
// conversation's session was given — after the stored ones; one named like a
// stored server is left out (logged once).
func (ag *Agent) mcpServersIn(ctx context.Context, cfg Config) []MCPServer {
	all := allMCPServersIn(ctx, cfg)
	root := mcpConversationOf(ctx)
	if root == 0 || !tileMode() {
		return all
	}
	mcpSessions.Lock()
	defer mcpSessions.Unlock()
	sess := mcpSessions.m[mcpSessionKey{ag, root}]
	if sess == nil {
		return all
	}
	all = slices.Clip(all)
	for _, s := range sess.servers {
		if slices.ContainsFunc(all, func(a MCPServer) bool { return a.Name == s.Name }) {
			if !sess.clash[s.Name] {
				sess.clash[s.Name] = true
				logf("mcp: the session's server %q is left out: a stored server has that name", s.Name)
			}
			continue
		}
		all = append(all, s)
	}
	return all
}
