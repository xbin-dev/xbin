// mcp.go — a deliberately small MCP client for the streamable-HTTP transport:
// JSON-RPC initialize → tools/list → tools/call. Servers come from the agent's
// `mcp` interface binding (multi:true, like the chat tile) — read from env by
// boundMCPServers — plus any legacy static config.mcp entries; their tools are
// merged into the tool set as `mcp:<server>:<tool>` — with the servers people
// connect by URL (mcp_direct.go, OAuth sign-ins). In tile mode a session's
// ACP client adds servers of its own, stdio ones too (mcp_session.go,
// mcp_stdio.go; D342). This is a working seam, not a full MCP stack — extend
// it (resources, prompts) per instance. Disable by binding nothing to the mcp
// slot.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

type MCPServer struct {
	Name    string            `json:"name"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
	gateway bool              // reach via the xbin gateway (a bound component) vs. directly
	// personal: a person's own server, bound into their partition only
	// (iface_personal.go: offered in their own conversations only).
	personal bool
	// direct: a server connected by URL (mcp_direct.go) — its calls go
	// through directRPC (its token; the global instance's for viaGlobal).
	direct    *directServer
	viaGlobal bool
	external  bool // reached with directHTTP (a direct server's own address)
	// delegate: a workspace agent's server — an MCP tile reached through
	// xbind's delegate gate as the person (ws_xbin_net.go; D239), in the
	// context of the conversation's agent session
	delegate bool
	// stdio: a server that is a program, given to a tile-mode session by its
	// ACP client (mcp_session.go) — never from stored configuration: no
	// field of this struct that JSON fills names a command (mcp_stdio.go)
	stdio *stdioServer
	// info: what a session server's initialize said (its instructions)
	info *mcpInfo
}

// httpClient reaches a bound provider through the xbin gateway (so the binding
// is the call grant + attribution flows), and an external server directly.
func (s MCPServer) httpClient() *http.Client {
	if s.delegate {
		return xbin.AsPerson()
	}
	if s.gateway {
		return xbin.Client()
	}
	if s.external {
		return directHTTP
	}
	return http.DefaultClient
}

// boundMCPServers reads the MCP servers bound to this agent's `mcp` interface
// slot (multi:true) from the runner-injected env (docs/overview/11-interfaces.md). Each
// bound provider exposes the Streamable-HTTP endpoint at /mcp under itself.
func boundMCPServers() []MCPServer {
	raw := os.Getenv("XBIN_IFACE_MCP")
	if raw == "" {
		return nil
	}
	var eps []struct {
		Provider string `json:"provider"`
		Instance string `json:"instance"`
		URL      string `json:"url"`
		Personal bool   `json:"personal"`
	}
	if json.Unmarshal([]byte(raw), &eps) != nil {
		return nil
	}
	out := make([]MCPServer, 0, len(eps))
	for _, e := range eps {
		name := e.Provider
		if e.Instance != "" {
			name += "#" + e.Instance
		}
		out = append(out, MCPServer{Name: name, URL: strings.TrimRight(e.URL, "/") + "/mcp", gateway: true, personal: e.Personal})
	}
	return out
}

// allMCPServers merges bound (interface) servers with any legacy static ones in
// config. Binding is the primary path (matches the chat tile); cfg.MCP remains
// for external servers configured directly.
func allMCPServers(cfg Config) []MCPServer {
	return append(boundMCPServers(), cfg.MCP...)
}

type rpcReq struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int64  `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type rpcResp struct {
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

var rpcID int64

// rpc sends one JSON-RPC call and returns the result. sessionID (if non-empty)
// is sent and any server-issued session id is returned for reuse.
func (s MCPServer) rpc(ctx context.Context, method string, params any, sessionID string) (json.RawMessage, string, error) {
	if s.stdio != nil {
		res, err := s.stdio.call(ctx, method, params)
		return res, sessionID, err
	}
	if s.direct != nil {
		return directRPC(ctx, s, method, params, sessionID)
	}
	body, _ := json.Marshal(rpcReq{JSONRPC: "2.0", ID: atomic.AddInt64(&rpcID, 1), Method: method, Params: params})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.URL, bytes.NewReader(body))
	if err != nil {
		return nil, sessionID, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if sessionID != "" {
		req.Header.Set("Mcp-Session-Id", sessionID)
	}
	for k, v := range s.Headers {
		req.Header.Set(k, v)
	}
	resp, err := s.httpClient().Do(req)
	if err != nil {
		return nil, sessionID, err
	}
	defer resp.Body.Close()
	if sid := resp.Header.Get("Mcp-Session-Id"); sid != "" {
		sessionID = sid
	}
	limit := 8 << 20
	if method == "tools/call" { // a tool's answer may carry files (mcp_content.go)
		limit = mcpCallReadMax
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, int64(limit)+1))
	if len(raw) > limit && resp.StatusCode < 300 {
		return nil, sessionID, fmt.Errorf("mcp %s: the server's answer is over %s, more than this agent reads — ask the tool for less at a time (a page, a range, a smaller file)", method, mcpSize(limit))
	}
	if resp.StatusCode >= 300 {
		return nil, sessionID, &mcpHTTPError{Method: method, Status: resp.StatusCode, Body: strings.TrimSpace(string(raw))}
	}
	// A streamable-HTTP server may answer with SSE; pull the first data: frame.
	payload := raw
	if strings.Contains(resp.Header.Get("Content-Type"), "text/event-stream") {
		payload = sseFirstData(raw)
	}
	var rr rpcResp
	if err := json.Unmarshal(payload, &rr); err != nil {
		return nil, sessionID, fmt.Errorf("mcp %s: bad response: %w", method, err)
	}
	if rr.Error != nil {
		return nil, sessionID, fmt.Errorf("mcp %s: %s", method, rr.Error.Message)
	}
	return rr.Result, sessionID, nil
}

// mcpHTTPError is a server's non-2xx answer (a direct server's 401 refreshes
// its sign-in: mcp_direct.go).
type mcpHTTPError struct {
	Method string
	Status int
	Body   string
}

func (e *mcpHTTPError) Error() string {
	return fmt.Sprintf("mcp %s: HTTP %d: %s", e.Method, e.Status, clip(e.Body, 2000))
}

func sseFirstData(raw []byte) []byte {
	for _, line := range strings.Split(string(raw), "\n") {
		if d, ok := strings.CutPrefix(strings.TrimSpace(line), "data:"); ok {
			return []byte(strings.TrimSpace(d))
		}
	}
	return raw
}

// session runs initialize (required before tools/*) and returns the session id.
// A stdio server's handshake ran when its process started (mcp_stdio.go).
func (s MCPServer) session(ctx context.Context) (string, error) {
	if s.stdio != nil {
		return "", nil
	}
	res, sid, err := s.rpc(ctx, "initialize", mcpInitParams(), "")
	if err == nil && s.info != nil { // a session's server: its instructions, for the prompt
		var init mcpInit
		if json.Unmarshal(res, &init) == nil {
			s.info.set(init)
		}
	}
	return sid, err
}

// mcpInitParams are initialize's params: this client asks for no
// capabilities of the server's beyond tools, and offers none.
func mcpInitParams() map[string]any {
	return map[string]any{
		"protocolVersion": "2025-06-18",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "xbin-agent", "version": "0"},
	}
}

// --- tool discovery --------------------------------------------------------

// Tool lists are cached per server. Discovery used to run initialize +
// tools/list against every server, one after another, on every drive — before
// the run was even marked running, and bounded only by the 10-minute drive
// deadline. Each round-trip can wake an idle-reaped provider in its sandbox,
// so a prompt waited seconds to tens of seconds, before the model was even
// asked, for work whose answer almost never changes.
//
// Now a list younger than mcpToolsFresh is used as is, and an older one is
// used at once and refreshed in the background. Only a server never listed
// before is waited for — concurrently with the others, and for at most
// mcpDiscoverTimeout each. Lists persist in settings, so a backend woken from
// an idle reap does not pay again either. A stale list costs little: a tool
// that has since gone comes back as an error the model can read.
const mcpToolsFresh = 5 * time.Minute

// mcpDiscoverTimeout bounds one server's initialize + tools/list. A var so
// tests can shorten it.
var mcpDiscoverTimeout = 5 * time.Second

type mcpToolList struct {
	At    int64      `json:"at"`
	Tools []toolSpec `json:"tools"`
}

var (
	mcpRefreshMu  sync.Mutex
	mcpRefreshing = map[string]bool{}
)

func mcpCacheKey(s MCPServer) string { return "mcp_tools:" + s.Name + "|" + s.URL }

// mcpTools returns every configured server's tools, prefixed for the LLM.
func (ag *Agent) mcpTools(ctx context.Context, cfg Config) []toolSpec {
	cls := classOf(cfg)
	if !cls.has(tsInternal) {
		return nil // a class without internal reach gets no MCP tools, so don't wake the servers
	}
	var servers []MCPServer
	for _, srv := range ag.mcpServersIn(ctx, cfg) {
		if cls.allowsMCP(srv.Name) { // only the class's servers (D116)
			servers = append(servers, srv)
		}
	}
	lists := make([][]toolSpec, len(servers))
	var wg sync.WaitGroup
	for i, srv := range servers {
		if srv.stdio != nil { // its list lives with its process (mcp_stdio.go)
			wg.Add(1)
			go func(i int, srv MCPServer) {
				defer wg.Done()
				lists[i] = srv.stdio.toolList(ctx)
			}(i, srv)
			continue
		}
		if c, ok := ag.cachedMCPTools(srv); ok {
			lists[i] = c.Tools
			if time.Since(time.Unix(c.At, 0)) > mcpToolsFresh {
				ag.refreshMCPTools(srv)
			}
			continue
		}
		wg.Add(1)
		go func(i int, srv MCPServer) {
			defer wg.Done()
			lists[i], _ = ag.discoverMCPTools(ctx, srv)
		}(i, srv)
	}
	wg.Wait()
	var out []toolSpec
	for _, l := range lists {
		out = append(out, l...)
	}
	return out
}

func (ag *Agent) cachedMCPTools(srv MCPServer) (mcpToolList, bool) {
	var c mcpToolList
	raw := ag.db.getSetting(mcpCacheKey(srv))
	if raw == "" || json.Unmarshal([]byte(raw), &c) != nil {
		return c, false
	}
	return c, true
}

// refreshMCPTools re-lists one server in the background, at most one refresh
// per server at a time.
func (ag *Agent) refreshMCPTools(srv MCPServer) {
	key := mcpCacheKey(srv)
	mcpRefreshMu.Lock()
	if mcpRefreshing[key] {
		mcpRefreshMu.Unlock()
		return
	}
	mcpRefreshing[key] = true
	mcpRefreshMu.Unlock()
	go func() {
		defer func() {
			mcpRefreshMu.Lock()
			delete(mcpRefreshing, key)
			mcpRefreshMu.Unlock()
		}()
		_, _ = ag.discoverMCPTools(context.Background(), srv)
	}()
}

// discoverMCPTools lists one server's tools, bounded by mcpDiscoverTimeout,
// and stores the list. A failure leaves any previous list in place.
func (ag *Agent) discoverMCPTools(ctx context.Context, srv MCPServer) ([]toolSpec, error) {
	ctx, cancel := context.WithTimeout(ctx, mcpDiscoverTimeout)
	defer cancel()
	start := time.Now()
	tools, err := listMCPTools(ctx, srv)
	if took := time.Since(start); err != nil || took > time.Second {
		log.Printf("agent: mcp %s: tools/list took %v (err=%v)", srv.Name, took.Round(time.Millisecond), err)
	}
	if err != nil {
		return nil, err
	}
	b, _ := json.Marshal(mcpToolList{At: time.Now().Unix(), Tools: tools})
	_ = ag.db.putSetting(mcpCacheKey(srv), string(b))
	return tools, nil
}

func listMCPTools(ctx context.Context, srv MCPServer) ([]toolSpec, error) {
	sid, err := srv.session(ctx)
	if err != nil {
		return nil, err
	}
	return mcpListTools(ctx, srv.Name, func(ctx context.Context, params map[string]any) (json.RawMessage, error) {
		res, _, err := srv.rpc(ctx, "tools/list", params, sid)
		return res, err
	})
}

// mcpListPages bounds the pages of one tools/list.
const mcpListPages = 32

// mcpListTools is a server's tools, named for the model, through list (one
// tools/list request): every page its nextCursor leads to, up to
// mcpListPages (a cursor seen before ends it), a name listed twice once.
func mcpListTools(ctx context.Context, server string, list func(ctx context.Context, params map[string]any) (json.RawMessage, error)) ([]toolSpec, error) {
	var out []toolSpec
	seen, cursors := map[string]bool{}, map[string]bool{}
	params := map[string]any{}
	for page := 0; page < mcpListPages; page++ {
		res, err := list(ctx, params)
		if err != nil {
			return nil, err
		}
		var l struct {
			Tools []struct {
				Name        string         `json:"name"`
				Description string         `json:"description"`
				InputSchema map[string]any `json:"inputSchema"`
			} `json:"tools"`
			NextCursor string `json:"nextCursor"`
		}
		if err := json.Unmarshal(res, &l); err != nil {
			return nil, fmt.Errorf("mcp tools/list: %w", err)
		}
		for _, t := range l.Tools {
			if seen[t.Name] {
				continue
			}
			seen[t.Name] = true
			schema := t.InputSchema
			if schema == nil {
				schema = obj(nil, map[string]any{})
			}
			out = append(out, toolSpec{Type: "function", Function: funcDef{
				Name:        "mcp:" + server + ":" + t.Name,
				Description: t.Description,
				Parameters:  schema,
			}})
		}
		if l.NextCursor == "" || cursors[l.NextCursor] {
			break
		}
		cursors[l.NextCursor] = true
		params = map[string]any{"cursor": l.NextCursor}
	}
	return out, nil
}

// mcpCall dispatches a `mcp:<server>:<tool>` call.
func (ag *Agent) mcpCall(ctx context.Context, run *Run, cfg Config, name string, args map[string]any) (string, error) {
	rest := strings.TrimPrefix(name, "mcp:")
	server, tool, ok := strings.Cut(rest, ":")
	if !ok {
		return "", fmt.Errorf("bad mcp tool name %q", name)
	}
	if run != nil { // its session's servers too (tile mode: mcp_session.go)
		ctx = withMCPConversation(ctx, rootOf(run))
	}
	var srv *MCPServer
	servers := ag.mcpServersIn(ctx, cfg)
	for i := range servers {
		if servers[i].Name == server {
			srv = &servers[i]
			break
		}
	}
	if srv == nil {
		return "", fmt.Errorf("no configured MCP server %q", server)
	}
	sid, err := srv.session(ctx)
	if err != nil {
		return "", err
	}
	res, _, err := srv.rpc(ctx, "tools/call", map[string]any{"name": tool, "arguments": args}, sid)
	if err != nil {
		return "", err
	}
	// The text blocks, and a line for each other block — a file is saved in
	// the session files (mcp_content.go).
	text := ag.mcpResultText(ctx, run, cfg, srv.Name, tool, res)
	var r struct {
		IsError bool `json:"isError"`
	}
	if json.Unmarshal(res, &r) == nil && r.IsError { // the tool's own failure: read as any tool's error
		return "", errors.New(orStr(text, "the tool failed and said nothing more"))
	}
	return text, nil
}
