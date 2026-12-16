package term

// trace.go — the agent trace of a tile agent session (D354,
// docs/protocol/trace.md): who may read it, and which tracewire.Source
// serves a live session's reads — xbin Agent's own, over the session's
// ACP connection (_xbin/trace/<read>, advertised as _meta.trace at
// initialize); a coding agent's the workspace's LLM connector captured
// (Manager.ConnectorTrace); else none — unsupported, and the debugger
// draws what the event log holds. An ended session's: tracehist.go.
//
// Who reads: the session's own person, at terminal level on its tile —
// MayDrive's rule without its admin pass, and never an admin viewing as
// the person. A request is everything the model was shown (the prompts,
// every tool result, the instruction files in the person's home), so the
// pass an admin has into a member's sandbox on a shared tile does not
// extend to it, and neither does who may see the session's live events.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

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

// MayTrace is the gate on a live session's trace for p: nil when p may
// read it; not_found for an unknown session and for another person's
// (whose existence is not theirs to learn), forbidden for an admin in
// another person's session (no pass into a trace), for an admin viewing
// as someone, and for its own person once their terminal level on the
// tile was revoked.
func (m *Manager) MayTrace(id string, p auth.Principal) *tracewire.Error {
	m.mu.Lock()
	s := m.sessions[id]
	m.mu.Unlock()
	if s == nil {
		return tracewire.Errorf(tracewire.NotFound, "no such session")
	}
	if p.ViewAs() {
		return tracewire.Errorf(tracewire.Forbidden, "viewing as someone reads none of their sessions' model requests")
	}
	if s.homeKey != HomeKey(p) {
		if p.IsAdmin() {
			return tracewire.Errorf(tracewire.Forbidden, "session belongs to another user: what its model was sent is theirs to inspect — an admin's pass into sessions does not extend to it")
		}
		return tracewire.Errorf(tracewire.NotFound, "no such session")
	}
	if !p.CanTerminalTileVia(m.tileOf(s)) {
		return tracewire.Errorf(tracewire.Forbidden, "terminal access to this tile was revoked")
	}
	return nil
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
		return acpTrace{c: c}, nil
	}
	if m.ConnectorTrace != nil {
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
