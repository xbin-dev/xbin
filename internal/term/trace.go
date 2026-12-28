package term

// trace.go — the agent trace of a tile agent session (D354,
// docs/protocol/trace.md): who may read it, and which tracewire.Source
// serves a live session's reads — xbin Agent's own, over the session's
// ACP connection (_xbin/trace/<read>, advertised as _meta.trace at
// initialize); a coding agent's the workspace's LLM connector captured
// (Manager.ConnectorTrace); else none — unsupported, and the debugger
// draws what the event log holds. An ended session's: tracehist.go.
//
// Who reaches the routes: who may drive the session (MayDrive, its /events
// rule). Who reads a capture: the session's own person — xbin Agent's at
// terminal level on its tile, as themselves (never through an admin's pass,
// never viewing as them); the connector's as its own gate says
// (ConnectorTraceAdmit: its person, signed in as themselves). A request is
// everything the model was shown (the prompts, every tool result, the
// instruction files in the person's home), so the pass an admin has into a
// member's sandbox on a shared tile does not extend to it: a reader the
// route admits who may not read the capture is answered unsupported, and
// the debugger draws the session's event log, which follows the session's
// own rule.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/tracewire"
	sdkacp "github.com/xbin-dev/xbin/sdk/acp"
)

// TraceOverACP reports the reads xbin Agent serves over ACP: every read
// but the analyses, which are xbind's own (D356; none yet).
func TraceOverACP(read string) bool {
	switch read {
	case tracewire.ReadAnalyses, tracewire.ReadAnalyse, tracewire.ReadAnalysis:
		return false
	}
	return tracewire.Known(read)
}

// noAnalyses is the refusal of an analysis read until the analyst (D356).
func noAnalyses() *tracewire.Error {
	return tracewire.Errorf(tracewire.Unsupported, "analyses of a tile agent session are not kept yet (D356)")
}

// MayTrace is the gate on a live session's trace routes for p: who may
// drive it (MayDrive, the rule of its /events) — not_found for an unknown
// session and for another person's (whose existence is not theirs to
// learn, unless an admin), forbidden as MayDrive refuses otherwise. Being
// admitted is not reading the capture (ownsTrace, ConnectorTraceAdmit).
func (m *Manager) MayTrace(id string, p auth.Principal) *tracewire.Error {
	err := m.MayDrive(id, p)
	if err == nil {
		return nil
	}
	m.mu.Lock()
	s := m.sessions[id]
	m.mu.Unlock()
	if s == nil || errors.Is(err, ErrNoSession) || s.homeKey != HomeKey(p) && !p.IsAdmin() && !p.ViewAs() {
		return tracewire.Errorf(tracewire.NotFound, "no such session")
	}
	return tracewire.Errorf(tracewire.Forbidden, strings.TrimPrefix(err.Error(), ErrForbidden.Error()+": "))
}

// ownsTrace: p reads xbin Agent's own trace of session s — its person, at
// terminal level on its tile, as themselves: never through an admin's
// pass, never viewing as them.
func (m *Manager) ownsTrace(s *Session, p auth.Principal) bool {
	if s.several() {
		return asThemselves(p) && m.severalBar(s, p) == ""
	}
	return asThemselves(p) && s.homeKey == HomeKey(p) && p.CanTerminalTileVia(m.tileOf(s))
}

// asThemselves reports a person reading as themselves: signed in — a
// browser's session, a device's, the app's — or the root token (the
// owner's cookie or bearer, the dev mode's). Never a credential a sandbox
// holds (a terminal's or an agent session's token, a tile's frame or
// backend, an LLM key), never a person's workspace agent, never view-as.
// It is the rule of who reads what a session's model was sent, whichever
// kept it: the connector's capture has it too (agenttrace.MayRead) — an
// agent does not read what was sent to it, nor does the code that runs
// beside it. A channel this does not know is refused.
func asThemselves(p auth.Principal) bool {
	if p.Component != "" || p.Agent != "" || p.ViewAs() || p.ReadOnly() {
		return false
	}
	switch p.Via {
	case "session", "device", "app":
		return p.UserID != "" && !p.Owner
	case "cookie", "bearer", "dev":
		return p.Owner
	}
	return false
}

// notTheirsTrace: the route admits the reader, the capture is not theirs.
func notTheirsTrace() *tracewire.Error {
	return tracewire.Errorf(tracewire.Unsupported, "what this session's model was sent is its person's alone: what xbin saw over ACP (its event log) is what you may read")
}

// SessionTrace is the source of live session id's trace for p (MayTrace
// first), or why there is none. A session still starting is waited for
// (ctx bounds it): its agent says at initialize whether it keeps one.
func (m *Manager) SessionTrace(ctx context.Context, id string, p auth.Principal) (tracewire.Source, *tracewire.Error) {
	if e := m.MayTrace(id, p); e != nil {
		return nil, e
	}
	m.mu.Lock()
	s := m.sessions[id]
	m.mu.Unlock()
	if s == nil || s.kind != KindAgent || s.agent == nil {
		return nil, tracewire.Errorf(tracewire.Unsupported, "a terminal session has no model requests: only an agent session's are traced")
	}
	st := s.agent
	select {
	case <-st.ready:
	case <-st.never:
	case <-ctx.Done():
		return nil, tracewire.Errorf(tracewire.Unsupported, "the session is still starting: ask again once it is up")
	}
	st.mu.Lock()
	started := st.startErr == nil
	st.mu.Unlock()
	if c, ok := st.drv.(*sdkacp.Client); ok && started && c.TraceV() >= 1 {
		if !m.ownsTrace(s, p) {
			return nil, notTheirsTrace()
		}
		return acpTrace{c: c}, nil
	}
	// the connector's capture: its own gate first (the source is no gate) —
	// refused, nothing kept, or no session: no capture for this reader
	if m.ConnectorTrace != nil && m.ConnectorTraceAdmit(p, id) == nil {
		if src, ok := m.ConnectorTrace(id); ok && src != nil {
			return src, nil
		}
	}
	return nil, unsupportedTrace(st.provider.Name)
}

// unsupportedTrace: nothing kept this session's model requests.
func unsupportedTrace(name string) *tracewire.Error {
	if name == "" {
		name = "This coding agent"
	}
	return tracewire.Errorf(tracewire.Unsupported, name+"'s model requests were not kept for this session: only what xbin saw over ACP (its event log) is there")
}

// acpTrace is xbin Agent's trace over its live ACP connection.
type acpTrace struct{ c *sdkacp.Client }

func (a acpTrace) Read(ctx context.Context, read string, req json.RawMessage) (json.RawMessage, *tracewire.Error) {
	if !TraceOverACP(read) {
		if tracewire.Known(read) {
			return nil, noAnalyses()
		}
		return nil, tracewire.Errorf(tracewire.NotFound, "no such read: "+read)
	}
	raw, err := a.c.Trace(ctx, read, req)
	return traceAnswer(raw, err)
}

// traceAnswer is an agent's answer as a route relays it: unchanged, but
// never past tracewire.MaxAnswer; a refusal as the agent said it (its
// TraceError), "method not found" as unsupported (an xbin Agent from
// before D354), the agent gone as gone.
func traceAnswer(raw json.RawMessage, err error) (json.RawMessage, *tracewire.Error) {
	if err == nil {
		if len(raw) > tracewire.MaxAnswer {
			return nil, tracewire.Errorf(tracewire.TooLarge, fmt.Sprintf("the agent's answer is %d bytes, past the bound of %d", len(raw), tracewire.MaxAnswer))
		}
		return raw, nil
	}
	var rpc *sdkacp.Error
	switch {
	case errors.As(err, &rpc):
		if rpc.Code == sdkacp.CodeMethodNotFound {
			return nil, tracewire.Errorf(tracewire.Unsupported, "this agent keeps no trace of its model requests (it predates xbin's trace, D354)")
		}
		var te tracewire.Error
		if json.Unmarshal(rpc.Data, &te) == nil && te.Code != "" && te.Message != "" {
			return nil, &te
		}
		if rpc.Code == sdkacp.CodeInvalidParams {
			return nil, tracewire.Errorf(tracewire.BadRequest, rpc.Message)
		}
		return nil, &tracewire.Error{Message: "the agent could not answer: " + rpc.Message}
	case errors.Is(err, io.ErrClosedPipe), errors.Is(err, sdkacp.ErrEnded):
		return nil, tracewire.Errorf(tracewire.Gone, "the session's agent is gone")
	}
	return nil, &tracewire.Error{Message: "reading the agent's trace: " + err.Error()}
}
