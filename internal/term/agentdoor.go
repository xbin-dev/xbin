package term

// agentdoor.go — the door (D343): every agent session's coding agent gets
// one MCP server from xbind, `bx __agent-mcp --sock <path>` (the daemon's
// own bx, bound into the sandbox as the host is), named in session/new and
// session/load for every provider. It talks to the session's agent host
// over a unix socket only that session's processes can reach — under the
// sandbox's private /tmp, or (isolation off) in a 0700 directory of
// xbind's own that is removed with the session — and the host relays each
// call to the daemon as _xbin/mcp. The daemon answers here, as the session
// whose host pipe the frame came on: the registry (Manager.AgentTools)
// sees the session as the daemon describes it, never as the agent does.
// No token is involved, so the door works in every network scope.

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/agent/acp"
	"github.com/xbin-dev/xbin/internal/agenttools"
	"github.com/xbin-dev/xbin/internal/auth"
)

// doorSockName is the socket's name in its directory.
const doorSockName = "mcp.sock"

// agentDoor is one session's door: where its host listens, the server
// session/new names, what the agent needs in its environment to start it
// (the provider's MCPEnv), and the Door that answers the host's calls.
type agentDoor struct {
	sock    string          // the socket as the host sees it ("" = no door)
	servers []acp.MCPServer // Config.MCPServers: the one server, or none
	env     []string        // added to the agent's environment with the server
	call    acp.Door        // answers _xbin/mcp for this session
}

// openDoor sets up s's door: the socket path (with isolation off, a
// directory made here and removed with the session — the host shares
// xbind's /tmp and may be killed before it cleans up) and the server entry.
// A session whose door can't be set up runs without xbind's tools, said in
// xbind's log.
func (m *Manager) openDoor(s *Session, prov agent.Provider) agentDoor {
	d := agentDoor{call: s.doorCall(m, prov)}
	bx := agentHostPath // bound into every agent sandbox, as the host is
	if !m.Isolate {
		bx = m.BxPath
	}
	if bx == "" {
		return d
	}
	if m.Isolate {
		// the sandbox's own /tmp, a tmpfs that dies with it: the host makes
		// the directory, 0700, and removes it
		d.sock = filepath.Join("/tmp", "xbin-door-"+s.ID, doorSockName)
	} else {
		dir, err := doorDir()
		if err != nil {
			slog.Warn("agent session: no directory for xbin's tools; the session runs without them", "id", s.ID, "err", err)
			return d
		}
		d.sock = filepath.Join(dir, doorSockName)
		s.agent.doorDir = dir // xbind stopping removes it too (FlushAgents)
		sandboxCleanup := s.cleanup
		s.cleanup = func() {
			if sandboxCleanup != nil {
				sandboxCleanup()
			}
			_ = os.RemoveAll(dir)
		}
	}
	d.servers = []acp.MCPServer{{Name: agenttools.ServerName, Command: bx, Args: []string{"__agent-mcp", "--sock", d.sock}, Env: []acp.EnvVar{}}}
	for _, k := range sortedKeys(prov.MCPEnv) {
		d.env = append(d.env, k+"="+prov.MCPEnv[k])
	}
	return d
}

// doorDir is a fresh 0700 directory for a session's socket (isolation
// off), under the temporary directory — or /tmp, when that path would put
// the socket past the 107 bytes a unix socket's path may have.
func doorDir() (string, error) {
	base := os.TempDir()
	if len(filepath.Join(base, "xbin-door-0123456789", doorSockName)) > 100 {
		base = "/tmp"
	}
	return os.MkdirTemp(base, "xbin-door-") // 0700
}

// doorCall is the Door of s: its calls answered by the registry, as s.
func (s *Session) doorCall(m *Manager, prov agent.Provider) acp.Door {
	return func(ctx context.Context, method string, params json.RawMessage) (any, *acp.Error) {
		if m.AgentTools == nil {
			return nil, &acp.Error{Code: acp.ErrNotFound, Message: "this xbind offers no tools to agent sessions"}
		}
		res, rerr := m.AgentTools.Serve(ctx, s.toolSession(m, prov), method, params)
		if rerr != nil {
			return nil, &acp.Error{Code: rerr.Code, Message: rerr.Message}
		}
		return res, nil
	}
}

// toolSession is s as a tool sees it: every field fixed at its start, and
// its principal — its terminal token's, what its `bx` authenticates as —
// resolved at each call.
func (s *Session) toolSession(m *Manager, prov agent.Provider) agenttools.Session {
	ses := agenttools.Session{
		ID: s.ID, Tile: s.tile, Cwd: s.Cwd, AtHome: s.part.on, Person: s.homeKey, Provider: prov.ID, Net: s.Net,
		API: s.api && s.token != "", Deployment: s.target.Deployment, Origin: s.origin, Parent: s.parentID(), Job: s.agent.job,
		Principal: func() (auth.Principal, bool) { return m.sessionPrincipal(s) },
	}
	if s.several() { // each of its tiles with the token of its own (several.go)
		ses.Tiles, ses.API = s.set().named(), len(s.tokens()) > 0
		ses.PrincipalOn = func(tile string) (auth.Principal, bool) { return m.principalOn(s, tile) }
	}
	return ses
}

// terminalResolver is auth's TerminalPrincipal (main wires *auth.Auth as
// Tokens).
type terminalResolver interface {
	TerminalPrincipal(token string) (auth.Principal, bool)
}

// sessionPrincipal is what s's terminal token authenticates as now; false
// for a session without one, or a token that no longer resolves.
func (m *Manager) sessionPrincipal(s *Session) (auth.Principal, bool) {
	r, ok := m.Tokens.(terminalResolver)
	if !ok || s.token == "" {
		return auth.Principal{}, false
	}
	return r.TerminalPrincipal(s.token)
}
