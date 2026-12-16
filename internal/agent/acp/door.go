package acp

// door.go — the daemon's end of the door (D343): the _xbin/mcp requests a
// session's agent host sends, one per MCP call the agent made on xbind's
// server (`bx __agent-mcp`), answered by the session's Door. Each runs off
// the read loop, bounded in number and time, and is cancelled when the
// host says its caller went away (_xbin/mcp-cancel) or the session ends.
// Which session a call is for is the connection it came on — the Client
// this door belongs to — never anything in the frame.

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
)

// Door answers one MCP call — initialize, tools/list or tools/call, with
// the params the agent sent — for the session it was made for. ctx ends
// when the call's caller is gone, the session ends, or MaxDoorCall passed.
type Door func(ctx context.Context, method string, params json.RawMessage) (any, *Error)

const (
	// MaxDoorCalls is how many of a session's calls run at once; the host
	// allows fewer (host/door.go), so this is the backstop for a frame
	// that did not come through it.
	MaxDoorCalls = 16
	// MaxDoorCall bounds one call, above the host's own bound (a build can
	// take minutes): a call the host forgot still ends.
	MaxDoorCall = 20 * time.Minute
)

// doorCalls is one session's calls in flight.
type doorCalls struct {
	door   Door
	client *Client // whose end cancels every call (set once it exists)

	once sync.Once
	base context.Context
	stop context.CancelFunc

	mu   sync.Mutex
	live map[string]context.CancelFunc // a call's request id → its cancel
}

func newDoorCalls(door Door) *doorCalls {
	d := &doorCalls{door: door, live: map[string]context.CancelFunc{}}
	d.base, d.stop = context.WithCancel(context.Background())
	return d
}

// request takes an _xbin/mcp request off the read loop (sdk/acp
// ClientOptions.OnExtRequest); every other request is not its own.
func (d *doorCalls) request(cfg agent.Config, m *Message, reply func(any, *Error)) bool {
	if m.Method != MXbinMCP {
		return false
	}
	var p MCPParams
	if err := json.Unmarshal(m.Params, &p); err != nil || p.Method == "" {
		reply(nil, &Error{Code: ErrInvalidParam, Message: "bad _xbin/mcp params"})
		return true
	}
	if d.door == nil {
		reply(nil, &Error{Code: ErrNotFound, Message: "this session has no xbin tools"})
		return true
	}
	d.once.Do(func() { // the read loop runs: its end (the session's) ends every call
		if d.client != nil {
			go func() { <-d.client.Done(); d.stop() }()
		}
	})
	key := callKey(m.ID)
	d.mu.Lock()
	if _, dup := d.live[key]; dup {
		d.mu.Unlock()
		reply(nil, &Error{Code: ErrInvalidReq, Message: "a call with this id is already running"})
		return true
	}
	if len(d.live) >= MaxDoorCalls {
		d.mu.Unlock()
		reply(nil, &Error{Code: ErrInternal, Message: fmt.Sprintf("too many xbin tool calls at once (%d): wait for one to finish", MaxDoorCalls)})
		return true
	}
	ctx, cancel := context.WithTimeout(d.base, MaxDoorCall)
	d.live[key] = cancel
	d.mu.Unlock()
	go func() {
		defer func() {
			d.mu.Lock()
			delete(d.live, key)
			d.mu.Unlock()
			cancel()
		}()
		defer func() { // a door's panic is that call's error, never xbind's end
			if r := recover(); r != nil {
				slog.Error("agent door: a call panicked", "tile", cfg.Meta["tile"], "method", p.Method, "panic", fmt.Sprint(r), "stack", string(debug.Stack()))
				reply(nil, &Error{Code: ErrInternal, Message: "xbind failed this call"})
			}
		}()
		res, rerr := d.door(ctx, p.Method, p.Params)
		reply(res, rerr)
	}()
	return true
}

// cancel is an _xbin/mcp-cancel notification: the named call's caller is
// gone. Reports whether m was one.
func (d *doorCalls) cancel(m *Message) bool {
	if m.Method != MXbinMCPCancel {
		return false
	}
	var p MCPCancelParams
	if json.Unmarshal(m.Params, &p) == nil {
		d.mu.Lock()
		c := d.live[callKey(p.ID)]
		d.mu.Unlock()
		if c != nil {
			c()
		}
	}
	return true
}

// running is how many calls are in flight (tests).
func (d *doorCalls) running() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.live)
}

// callKey is a request id as the live map knows it: a string id by its
// value (however the peer escaped it), anything else as written.
func callKey(id json.RawMessage) string {
	var s string
	if json.Unmarshal(id, &s) == nil {
		return "s:" + s
	}
	return "r:" + string(id)
}
