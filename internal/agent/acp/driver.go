package acp

import (
	"encoding/json"

	"github.com/xbin-dev/xbin/internal/agent"
	sdkacp "github.com/xbin-dev/xbin/sdk/acp"
)

// Client is the ACP client side for one session (sdk/acp): it owns the
// agent process, runs the handshake, turns prompts into turns and the
// agent's updates into agent.Events, and holds permission requests open
// until answered. It is the package's agent.Driver.
type Client = sdkacp.Client

// Command is one slash command as the events carry it.
type Command = sdkacp.Command

// New returns an unstarted client, configured for xbind.
func New() *Client { return sdkacp.NewWith(xbindOptions) }

// NewFor is New for a session that wants the host's hello (_xbin/hello: who
// serves the agent's model calls, which providers are signed in — the LLM
// connector's hook-up, term/llmhook.go). hello runs on the read loop.
func NewFor(hello func(HelloParams)) *Client { return NewSession(hello, nil, nil) }

// NewSession is NewFor for a session whose agent reaches xbind's tools
// through the door (D343, door.go): door answers the MCP calls its host
// relays (_xbin/mcp) — nil answers each that the session has none. account
// hears what the agent says of its account and plan usage (sdk/acp
// ClientOptions.Account; nil: nothing is asked).
func NewSession(hello func(HelloParams), door Door, account func(agent.Config, sdkacp.AccountReport)) *Client {
	d := newDoorCalls(door)
	o := xbindOptions
	o.Account = account
	o.OnExt = func(cfg agent.Config, m *Message) bool {
		if d.cancel(m) {
			return true
		}
		if m.Method != MXbinHello {
			return hostLog(cfg, m)
		}
		var p HelloParams
		if json.Unmarshal(m.Params, &p) == nil && hello != nil {
			hello(p)
		}
		return true
	}
	o.OnExtRequest = d.request
	c := sdkacp.NewWith(o)
	d.client = c
	return c
}

// Driver is the agent.Driver constructor for provider.Driver == "acp".
func Driver() agent.Driver { return New() }

var (
	_ agent.Driver  = (*Client)(nil)
	_ agent.Steerer = (*Client)(nil) // messages mid-turn (D197)
)

// xbindOptions are sdk/acp's seams as xbind fills them: the default
// capabilities (the host serves fs/* and terminal/*), a prompt's files
// dropped by the host (prompt.go), the host's log lines, and the sign-in
// hint that names the terminal login on the tile.
var xbindOptions = sdkacp.ClientOptions{Drop: dropFile, OnExt: hostLog, AuthHint: authHint}

// hostLog puts the host's _xbin/log lines (a spawn failure, a line the
// agent printed that was not a frame) in the session's text log.
func hostLog(cfg agent.Config, m *Message) bool {
	if m.Method != MXbinLog {
		return false
	}
	var p LogParams
	if json.Unmarshal(m.Params, &p) == nil && cfg.Log != nil {
		cfg.Log(p.Text)
	}
	return true
}

// authHint turns the agent's -32000 into the operator's next step: sign the
// CLI in from a terminal, whose $HOME the agent shares.
func authHint(cfg agent.Config, msg string) string {
	return msg + ": " + agent.LoginHint(cfg.Provider, tileOf(cfg))
}

func tileOf(cfg agent.Config) string {
	if t := cfg.Meta["tile"]; t != "" {
		return t
	}
	return "<tile>"
}
