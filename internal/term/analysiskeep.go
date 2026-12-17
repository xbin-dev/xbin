package term

// analysiskeep.go — where an analysis of a tile agent session is kept once
// it ended (D356, stage B), and read back from. An analysis quotes what
// the session's model was sent, so it is kept where that is kept, under the
// same rule, and goes with it:
//
//   - xbin Agent's session: in the session's own database in its person's
//     home (~/.local/state/xbin-agent/<id>.db, table trace_analysis), written
//     by the session's own program in the session's own sandbox — its live
//     process over its ACP connection, or its program started again in
//     trace mode for an ended one (tracehist.go) — never by xbind
//     (_xbin/trace/keep, sdk/acp traceanalysis.go). It goes with the
//     database (the program's own pruning, as the trace does).
//   - a coding agent's session the connector captured: sealed beside its
//     capture under its person's key (internal/agenttrace analyses.go),
//     deleted on every path the capture is.
//
// Nothing of an analysis is kept by xbind itself but in memory, while it
// runs and for analysisEndedFor after.

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/xbin-dev/xbin/internal/tracewire"
	sdkacp "github.com/xbin-dev/xbin/sdk/acp"
)

// CaptureAnalyses is an LLMCapture that keeps the analyses of the sessions
// it captured (boot's adapter of internal/agenttrace): sealed beside the
// capture of session id — at path once it ended, "" while it runs.
// ErrTraceNotKept when there is no capture (or no such analysis),
// ErrTraceSealed while the vault is sealed.
type CaptureAnalyses interface {
	PutAnalysis(id, path, aid string, created int64, plain []byte) error
	Analyses(id, path string) ([][]byte, error)
	Analysis(id, path, aid string) ([]byte, error)
}

// ErrTraceSealed: the workspace's vault is sealed now: nothing kept sealed
// is written or read.
var ErrTraceSealed = errors.New("the workspace's vault is sealed")

// traceProgram is xbin Agent's program that keeps a session's trace: the
// live session's (over its ACP connection) or a trace reader of an ended
// one's (tracehist.go). It serves the analyses' methods the routes do not
// relay (TraceOverACP): analyses, analysis, keep.
type traceProgram interface {
	progCall(ctx context.Context, method string, req json.RawMessage) (json.RawMessage, *tracewire.Error)
}

func (a acpTrace) progCall(ctx context.Context, method string, req json.RawMessage) (json.RawMessage, *tracewire.Error) {
	raw, err := a.c.Trace(ctx, method, req)
	return traceAnswer(raw, err)
}

func (h histTrace) progCall(ctx context.Context, method string, req json.RawMessage) (json.RawMessage, *tracewire.Error) {
	r, terr := h.m.traceReaderFor(ctx, h.p, h.meta, h.fromPart)
	if terr != nil {
		return nil, terr
	}
	defer h.m.traceRelease(r)
	raw, err := sdkacp.CallTrace(ctx, r.conn, h.meta.ACPSessionID, method, req)
	return traceAnswer(raw, err)
}

// keepAnalysis keeps a, ended, with its session; when it can't be kept the
// analysis says why (while it is in memory).
func (m *Manager) keepAnalysis(a *analysisRun) {
	plain, err := json.Marshal(a.doc())
	why := ""
	switch {
	case err != nil:
		why = err.Error()
	case a.of.xbin:
		why = m.keepXbin(a, plain)
	default:
		why = m.keepCaptured(a, plain)
	}
	if why == "" {
		return
	}
	slog.Warn("an analysis of a tile agent session was not kept", "analysis", a.id, "session", a.of.id, "why", why)
	a.mu.Lock()
	a.errText = clipUnits("not kept with the session: "+why, 600)
	a.mu.Unlock()
}

// keepXbin hands a to the session's own program, which keeps it in the
// session's database: the live session's, or — when it ended meanwhile —
// its history's, read again in trace mode.
func (m *Manager) keepXbin(a *analysisRun, plain []byte) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	req, _ := json.Marshal(map[string]json.RawMessage{"analysis": plain})
	if a.of.prog == nil {
		return "no program keeps this session's trace"
	}
	_, terr := a.of.prog.progCall(ctx, sdkacp.TraceKeep, req)
	if terr == nil {
		return ""
	}
	if a.of.past || terr.Code != tracewire.Gone {
		return terr.Message
	}
	// the live session ended while it was analysed: its history entry is
	// saved at its teardown, a moment after
	for try := 0; try < 5; try++ {
		if src, herr := m.HistoryTrace(a.p, HistoryOf(a.p), a.of.id); herr == nil {
			if h, ok := src.(histTrace); ok {
				if _, kerr := h.progCall(ctx, sdkacp.TraceKeep, req); kerr != nil {
					return kerr.Message
				}
				return ""
			}
		}
		select {
		case <-ctx.Done():
			return terr.Message
		case <-time.After(time.Second):
		}
	}
	return "the session ended while it was analysed, and its history can't be read to keep it there"
}

// keepCaptured seals a beside its session's capture.
func (m *Manager) keepCaptured(a *analysisRun, plain []byte) string {
	ca, ok := m.LLMCapture.(CaptureAnalyses)
	if !ok {
		return "this xbind keeps no analyses of the connector's captures"
	}
	path := a.of.capture
	if path == "" { // a live session's: its capture, or — ended meanwhile — the one kept with its history
		if hp, _, err := m.historyPath(HistoryOf(a.p), a.of.id); err == nil {
			path = m.tracePathOf(hp)
		}
	}
	switch err := ca.PutAnalysis(a.of.id, path, a.id, a.at, plain); {
	case err == nil:
		return ""
	case errors.Is(err, ErrTraceSealed):
		return "the workspace's vault is sealed, and an analysis is kept sealed or not at all"
	case errors.Is(err, ErrTraceNotKept):
		return "the session's kept model requests were deleted, and its analyses go with them"
	default:
		return err.Error()
	}
}

// keptAnalyses are the analyses kept with tg's session, as the list shows
// them, newest first.
func (m *Manager) keptAnalyses(ctx context.Context, tg traceTarget) ([]analysisSum, *tracewire.Error) {
	if tg.xbin {
		if tg.prog == nil {
			return nil, nil
		}
		raw, terr := tg.prog.progCall(ctx, tracewire.ReadAnalyses, json.RawMessage(`{"limit":100}`))
		if terr != nil {
			if terr.Code == tracewire.Unsupported { // a program from before stage B keeps none
				return nil, nil
			}
			return nil, terr
		}
		var page struct{ Items []analysisSum }
		if err := json.Unmarshal(raw, &page); err != nil {
			return nil, &tracewire.Error{Message: "the session's program answered no analyses: " + err.Error()}
		}
		return page.Items, nil
	}
	ca, ok := m.LLMCapture.(CaptureAnalyses)
	if !ok {
		return nil, nil
	}
	docs, err := ca.Analyses(tg.id, tg.capture)
	switch {
	case errors.Is(err, ErrTraceSealed):
		return nil, tracewire.Errorf(tracewire.Unavailable, "the workspace's vault is sealed: this session's analyses are kept sealed — ask again once it is unsealed")
	case err != nil:
		return nil, nil // nothing kept
	}
	out := make([]analysisSum, 0, len(docs))
	for _, b := range docs {
		var d analysisDoc
		if json.Unmarshal(b, &d) == nil && d.ID != "" {
			out = append(out, d.analysisSum)
		}
	}
	return out, nil
}

// keptAnalysis is one analysis kept with tg's session, whole.
func (m *Manager) keptAnalysis(ctx context.Context, tg traceTarget, aid string) (analysisDoc, *tracewire.Error) {
	notFound := tracewire.Errorf(tracewire.NotFound, "no such analysis of this session")
	var raw []byte
	if tg.xbin {
		if tg.prog == nil {
			return analysisDoc{}, notFound
		}
		req, _ := json.Marshal(map[string]string{"id": aid})
		r, terr := tg.prog.progCall(ctx, tracewire.ReadAnalysis, req)
		if terr != nil {
			if terr.Code == tracewire.Unsupported {
				return analysisDoc{}, notFound
			}
			return analysisDoc{}, terr
		}
		raw = r
	} else {
		ca, ok := m.LLMCapture.(CaptureAnalyses)
		if !ok {
			return analysisDoc{}, notFound
		}
		b, err := ca.Analysis(tg.id, tg.capture, aid)
		switch {
		case errors.Is(err, ErrTraceSealed):
			return analysisDoc{}, tracewire.Errorf(tracewire.Unavailable, "the workspace's vault is sealed: this session's analyses are kept sealed — ask again once it is unsealed")
		case err != nil:
			return analysisDoc{}, notFound
		}
		raw = b
	}
	var d analysisDoc
	if err := json.Unmarshal(raw, &d); err != nil || d.ID != aid {
		return analysisDoc{}, notFound
	}
	if d.Rejected == nil {
		d.Rejected = []sdkacp.TraceCite{}
	}
	d.Budget = nil // (kept beside it; not the contract's)
	return d, nil
}
