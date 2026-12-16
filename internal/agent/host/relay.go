package host

// relay.go — `bx __agent-mcp --sock <path>` (D343): the MCP server xbind
// names in every agent session's session/new, as the agent starts it — an
// MCP server on stdio (JSON-RPC 2.0, one message per line) that knows
// nothing itself. It relays initialize, tools/list and tools/call over the
// session's door socket (door.go) to the agent host, which asks the daemon;
// it answers ping itself, and answers anything else "method not found" —
// the 2026 clients' server/discover probe among them, on which they fall
// back to initialize. Of the notifications one passes, rebuilt from its
// request id alone: notifications/cancelled, so a call the client gave up
// on stops at the daemon (the host cancels it, door.go); every other is
// dropped. The socket's path is an argument because an agent may start its
// MCP servers with a stripped environment (Codex does).

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"

	"github.com/xbin-dev/xbin/internal/agent/acp"
)

// Relay serves one MCP client on in/out until it closes its end or the
// socket goes; it returns the process's exit code. args are the command's
// own (--sock <path>).
func Relay(args []string, in io.Reader, out, errw io.Writer) int {
	sock := ""
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--sock" && i+1 < len(args):
			sock = args[i+1]
			i++
		case len(a) > 7 && a[:7] == "--sock=":
			sock = a[7:]
		}
	}
	if sock == "" {
		fmt.Fprintln(errw, "usage: bx __agent-mcp --sock <path> (xbind starts it for a coding agent; not for people)")
		return 2
	}
	c, err := net.Dial("unix", sock)
	if err != nil {
		fmt.Fprintf(errw, "xbin MCP server: the session's agent host is not reachable: %v\n", err)
		return 1
	}
	defer c.Close()
	var wmu sync.Mutex
	reply := func(m *acp.Message) {
		wmu.Lock()
		defer wmu.Unlock()
		_ = acp.Encode(out, m)
	}
	gone := make(chan struct{})
	go func() { // the host's answers, to the client
		defer close(gone)
		r := bufio.NewReaderSize(c, 64<<10)
		for {
			line, err := readLine(r, maxDoorLine)
			if err != nil {
				return
			}
			var m acp.Message
			if json.Unmarshal(line, &m) == nil && m.IsResponse() {
				reply(&m)
			}
		}
	}()
	done := make(chan struct{})
	go func() { // the client's requests, to the host
		defer close(done)
		r := bufio.NewReaderSize(in, 64<<10)
		var smu sync.Mutex
		for {
			line, err := readLine(r, maxDoorLine)
			if errors.Is(err, errLineTooLong) {
				fmt.Fprintf(errw, "xbin MCP server: a frame over %d bytes; ending\n", maxDoorLine)
				return
			}
			if err != nil {
				return
			}
			var m acp.Message
			if json.Unmarshal(line, &m) != nil {
				reply(&acp.Message{ID: json.RawMessage("null"), Error: &acp.Error{Code: acp.ErrParse, Message: "parse error"}})
				continue
			}
			switch {
			case m.Method == mcpCancelled && !m.IsRequest():
				// the one notification that passes: rebuilt from its
				// request id, nothing else of what the client sent
				if id, ok := cancelledID(m.Params); ok {
					smu.Lock()
					err := encodeCancelled(c, id)
					smu.Unlock()
					if err != nil {
						return
					}
				}
			case !m.IsRequest(): // any other notification (initialized, progress, …) or an answer: nothing to do
			case m.Method == "ping":
				reply(&acp.Message{ID: m.ID, Result: json.RawMessage("{}")})
			case doorMethods[m.Method]:
				smu.Lock()
				err := acp.Encode(c, &acp.Message{ID: m.ID, Method: m.Method, Params: m.Params})
				smu.Unlock()
				if err != nil {
					return
				}
			default:
				reply(&acp.Message{ID: m.ID, Error: &acp.Error{Code: acp.ErrNotFound, Message: "method not found: " + m.Method}})
			}
		}
	}()
	select {
	case <-done:
	case <-gone:
		fmt.Fprintln(errw, "xbin MCP server: the session's agent host closed the connection")
	}
	return 0
}

// mcpCancelled is MCP's notification that a client no longer wants the
// answer to one of its requests: params {requestId, reason?}.
const mcpCancelled = "notifications/cancelled"

// cancelledID is a notifications/cancelled's request id: a JSON string or
// number, as MCP's ids are; anything else names no request.
func cancelledID(params json.RawMessage) (json.RawMessage, bool) {
	var p struct {
		RequestID json.RawMessage `json:"requestId"`
	}
	if json.Unmarshal(params, &p) != nil || len(p.RequestID) == 0 || len(p.RequestID) > 256 {
		return nil, false
	}
	var v any
	if json.Unmarshal(p.RequestID, &v) != nil {
		return nil, false
	}
	switch v.(type) {
	case string, float64:
		return p.RequestID, true
	}
	return nil, false
}

// encodeCancelled writes a notifications/cancelled naming id, and nothing
// else.
func encodeCancelled(w io.Writer, id json.RawMessage) error {
	p, _ := json.Marshal(struct {
		RequestID json.RawMessage `json:"requestId"`
	}{id})
	return acp.Encode(w, &acp.Message{Method: mcpCancelled, Params: p})
}
