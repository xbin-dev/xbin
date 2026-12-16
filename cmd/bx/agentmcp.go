package main

import (
	"os"

	"github.com/xbin-dev/xbin/internal/agent/host"
)

// cmdAgentMCP is `bx __agent-mcp --sock <path>`: xbind's MCP server for a
// coding agent session (internal/agent/host relay.go, D343), started by the
// agent from session/new. Not for humans: it relays the agent's MCP calls
// to the session's agent host over that socket.
func cmdAgentMCP(args []string) error {
	os.Exit(host.Relay(args, os.Stdin, os.Stdout, os.Stderr))
	return nil
}
