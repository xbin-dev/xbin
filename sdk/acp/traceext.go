package acp

// traceext.go — the agent trace extension (D354, docs/protocol/trace.md
// §Transports): an agent that keeps its own model requests (xbin Agent)
// serves the debugger's reads as methods _xbin/trace/<read>, client →
// agent, params the read's request object plus sessionId, result its
// answer; a refusal is a JSON-RPC error whose data is the TraceError
// ({error, code, docs?}). It says so in initialize's _meta.trace ({v: 1}).
// An agent that doesn't answers "method not found".

import (
	"context"
	"encoding/json"
	"errors"
)

// MTracePrefix names the trace extension's methods: MTracePrefix + a read
// (head, calls, call, parts, body, steps, search, findings).
const MTracePrefix = "_xbin/trace/"

// TraceVersion reads initialize's _meta.trace.v: the trace extension's
// version the agent serves, 0 when it doesn't say.
func TraceVersion(meta map[string]any) int {
	tr, _ := meta["trace"].(map[string]any)
	v, _ := tr["v"].(float64)
	if v < 1 || v != float64(int(v)) {
		return 0
	}
	return int(v)
}

// TraceParams is a read's request object with the session's id beside its
// fields (the ACP params of _xbin/trace/<read>): req nil, empty or "null"
// is {}. An error when req is no JSON object.
func TraceParams(sessionID string, req json.RawMessage) (json.RawMessage, error) {
	fields := map[string]json.RawMessage{}
	if len(req) > 0 && string(req) != "null" {
		if err := json.Unmarshal(req, &fields); err != nil || fields == nil {
			return nil, errors.New("a trace read's request is a JSON object")
		}
	}
	sid, _ := json.Marshal(sessionID)
	fields["sessionId"] = sid
	return json.Marshal(fields)
}

// TraceV is the trace extension's version the agent advertised at
// initialize (0: none, or not initialized yet).
func (c *Client) TraceV() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.traceV
}

// Trace sends one read of the trace extension for this client's session
// and returns the agent's answer as it came. A refusal is the agent's
// *Error (its Data the TraceError); ErrEnded before the session is open.
func (c *Client) Trace(ctx context.Context, read string, req json.RawMessage) (json.RawMessage, error) {
	c.mu.Lock()
	sid := c.sessionID
	var conn *Conn
	if sid != "" { // the session is open: its connection was made before (Start), and published with the id
		conn = c.conn
	}
	c.mu.Unlock()
	if conn == nil {
		return nil, ErrEnded
	}
	return CallTrace(ctx, conn, sid, read, req)
}

// CallTrace is Trace over any connection to an agent: one read for
// sessionID, its answer as it came.
func CallTrace(ctx context.Context, conn *Conn, sessionID, read string, req json.RawMessage) (json.RawMessage, error) {
	params, err := TraceParams(sessionID, req)
	if err != nil {
		return nil, err
	}
	var out json.RawMessage
	if err := conn.CallCtx(ctx, MTracePrefix+read, params, &out); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		out = json.RawMessage("null")
	}
	return out, nil
}
