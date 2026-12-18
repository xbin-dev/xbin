package term

// analysistools.go — the analyst's tools on the door (D356, stage B): the
// read tools of sdk/acp (traj_*, defined once over the read interface) and
// the two emits, registered in the daemon's registry like every door tool,
// and each:
//
//   - marked Analysis: offered to a hidden analysis session and to no other
//     (agenttools' gate), and an analysis session is offered nothing else;
//   - offered only to the one session xbind opened for a RUNNING analysis —
//     matched by the analysis id and the session id xbind put on that
//     session's door (analysisDoorSession), never by anything it says;
//   - reading only the source the analysis was bound to at its start
//     (analysisRun.src): no argument names a target, the reads are the
//     trajectory's (analystReads), and once the analysis ended the binding
//     is gone and so is the tool.
//
// The emit — answer_emit or overview_emit — is the host's check here, in
// xbind (sdk/acp traceverify.go: normalise, verify every citation through
// the bound source, one repair round): what the analysis keeps is checked
// before it is kept, never by the analysis session's own storage.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/xbin-dev/xbin/internal/agenttools"
	"github.com/xbin-dev/xbin/internal/tracewire"
	sdkacp "github.com/xbin-dev/xbin/sdk/acp"
)

// analystReads are the reads the analyst's tools make of the source: the
// trajectory, never its analyses nor a body's bytes.
var analystReads = map[string]bool{tracewire.ReadHead: true, tracewire.ReadCalls: true, tracewire.ReadCall: true,
	tracewire.ReadParts: true, tracewire.ReadSteps: true, tracewire.ReadSearch: true, tracewire.ReadFindings: true}

// RegisterAnalystTools adds the analyst's tools to the door's registry r
// (boot, before the first session).
func (m *Manager) RegisterAnalystTools(r *agenttools.Registry) {
	for _, t := range sdkacp.TraceAnalystReads() {
		t := t
		r.MustRegister(agenttools.Tool{Name: t.Name, Description: t.Description, Schema: mustSchema(t.Parameters), Analysis: true,
			Offered: func(s agenttools.Session) bool { return m.analysisOf(s) != nil },
			Handle: func(ctx context.Context, s agenttools.Session, args json.RawMessage) (agenttools.Result, error) {
				return m.analystRead(ctx, s, t, args)
			}})
	}
	emits := sdkacp.TraceAnalystEmits()
	for _, name := range []string{"overview_emit", "answer_emit"} {
		t := emits[name]
		r.MustRegister(agenttools.Tool{Name: t.Name, Description: t.Description, Schema: mustSchema(t.Parameters), Analysis: true,
			Offered: func(s agenttools.Session) bool { a := m.analysisOf(s); return a != nil && a.emitName() == t.Name },
			Handle: func(ctx context.Context, s agenttools.Session, args json.RawMessage) (agenttools.Result, error) {
				return m.analystEmit(ctx, s, t.Name, args)
			}})
	}
	m.analystTools = true
}

func mustSchema(v map[string]any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

// analysisOf is the running analysis whose hidden session s is: by the
// analysis id and the session id xbind put on its door, nil for any other
// session and once the analysis ended.
func (m *Manager) analysisOf(s agenttools.Session) *analysisRun {
	if s.Analysis == "" || s.ID == "" {
		return nil
	}
	a := m.analyses.get(s.Analysis)
	if a == nil || a.sid != s.ID {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.src == nil || a.status != "running" {
		return nil
	}
	return a
}

// analysisDoorSession is a's hidden session as the door sees it: its own
// id and the analysis it runs, on its target's tile, of its person — and no
// credential (Principal nil: a tool that acts as a session has nothing to
// act as).
func (a *analysisRun) doorSession() agenttools.Session {
	return agenttools.Session{ID: a.sid, Tile: a.of.tile, Person: a.of.home, Provider: sdkacp.XbinAgentID, Net: NetNone, Analysis: a.id}
}

// reader is the read interface over a's binding, for the SDK's tools and
// its check of citations: the trajectory's reads only; a vault sealed under
// it ends the analysis.
func (m *Manager) analysisReader(a *analysisRun) sdkacp.TraceReader {
	return func(ctx context.Context, read string, req any) (json.RawMessage, error) {
		if !analystReads[read] {
			return nil, &sdkacp.TraceReadError{Code: tracewire.Unsupported, Message: "the analyst reads the trajectory, nothing else"}
		}
		src := a.source()
		if src == nil {
			return nil, &sdkacp.TraceReadError{Code: tracewire.Gone, Message: "this analysis has ended"}
		}
		body, err := json.Marshal(req)
		if err != nil {
			return nil, err
		}
		out, terr := src.Read(ctx, read, body)
		if terr != nil {
			switch terr.Code {
			case tracewire.Unavailable:
				m.endAnalysis(a, "error", "the workspace's vault was sealed while the analysis read the session: it was ended, and nothing of it was kept")
			case tracewire.Gone:
				m.endAnalysis(a, "error", "the session's trace went while the analysis read it ("+terr.Message+")")
			}
			return nil, &sdkacp.TraceReadError{Message: terr.Message, Code: terr.Code}
		}
		return out, nil
	}
}

// analystRead runs one read tool for s's analysis.
func (m *Manager) analystRead(ctx context.Context, s agenttools.Session, t sdkacp.TraceAnalystTool, raw json.RawMessage) (agenttools.Result, error) {
	a := m.analysisOf(s)
	if a == nil {
		return agenttools.Result{}, errors.New("this analysis has ended")
	}
	var args map[string]any
	if err := json.Unmarshal(raw, &args); err != nil {
		return agenttools.Result{}, fmt.Errorf("bad arguments: %v", err)
	}
	a.setProgress(analystDoing(t.Name, args))
	out, err := t.Run(ctx, m.analysisReader(a), &sdkacp.TraceAnalystEnv{Nonce: a.nonce, Hints: a.hints}, args)
	if err != nil {
		return agenttools.Result{}, fmt.Errorf("%s: %v", t.Name, err)
	}
	return agenttools.Result{Text: out + a.left()}, nil
}

// left is what a read tool's answer adds near the ceiling.
func (a *analysisRun) left() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if n := a.budget.Calls - a.used.Calls; n <= 3 {
		return fmt.Sprintf("\n\n(The analysis has %d model call(s) left: write it with %s now.)", max(n, 0), a.emitName())
	}
	return ""
}

// analystDoing is the progress line of a read tool's call.
func analystDoing(name string, args map[string]any) string {
	switch name {
	case "traj_call":
		return fmt.Sprintf("reading call %v", args["n"])
	case "traj_calls":
		return fmt.Sprintf("reading calls %v to %v", args["from"], args["to"])
	case "traj_part":
		return "reading a part's text"
	case "traj_search":
		return "searching the session"
	case "traj_steps":
		return "reading the timeline"
	case "traj_diff":
		return fmt.Sprintf("comparing calls %v and %v", args["a"], args["b"])
	}
	return "reading the session"
}

// analystOut is what one emit wrote: an overview or an answer.
type analystOut struct {
	ov  *sdkacp.TraceOverview
	ans *sdkacp.TraceAnswer
}

func decodeAnalystOut(kind string, raw []byte) (analystOut, error) {
	var o analystOut
	if kind == "overview" {
		o.ov = &sdkacp.TraceOverview{}
		return o, json.Unmarshal(raw, o.ov)
	}
	o.ans = &sdkacp.TraceAnswer{}
	return o, json.Unmarshal(raw, o.ans)
}

func (o analystOut) json() json.RawMessage {
	var b []byte
	if o.ov != nil {
		b, _ = json.Marshal(o.ov)
	} else {
		b, _ = json.Marshal(o.ans)
	}
	return b
}

// final takes the rejected citations out after the last round.
func (o analystOut) final() []sdkacp.TraceCite {
	if o.ov != nil {
		return sdkacp.FinalTraceOverview(o.ov)
	}
	return sdkacp.FinalTraceAnswer(o.ans)
}

// written says what an emit kept, in a line.
func (o analystOut) written(rejected []sdkacp.TraceCite) string {
	ok := 0
	count := func(cs []sdkacp.TraceCite) {
		for _, c := range cs {
			if c.OK {
				ok++
			}
		}
	}
	if o.ov != nil {
		for _, d := range o.ov.Decisions {
			count(d.Cites)
		}
		for _, p := range o.ov.Problems {
			count(p.Cites)
		}
		return fmt.Sprintf("an overview of %d phases, %d decisions and %d problems; %d citation(s) verified, %d rejected",
			len(o.ov.Phases), len(o.ov.Decisions), len(o.ov.Problems), ok, len(rejected))
	}
	sup := 0
	for _, c := range o.ans.Claims {
		count(c.Cites)
		if c.Supported {
			sup++
		}
	}
	return fmt.Sprintf("an answer of %d claims, %d supported; %d citation(s) verified, %d rejected", len(o.ans.Claims), sup, ok, len(rejected))
}

// analystEmit is the emit: normalised, every citation checked against the
// bound source, the rejected ones handed back for the ONE repair round;
// the next emit (or the first round's, when none comes: analysisLeft) is
// final, kept, and the analysis ends.
func (m *Manager) analystEmit(ctx context.Context, s agenttools.Session, name string, raw json.RawMessage) (agenttools.Result, error) {
	a := m.analysisOf(s)
	if a == nil {
		return agenttools.Result{}, errors.New("this analysis has ended")
	}
	a.emitMu.Lock()
	defer a.emitMu.Unlock()
	if !a.running() {
		return agenttools.Result{}, errors.New("this analysis has ended")
	}
	out, err := decodeAnalystOut(a.kind, raw)
	if err != nil {
		return agenttools.Result{}, fmt.Errorf("the arguments don't fit %s's parameters: %s — emit again", name, clipUnits(err.Error(), 300))
	}
	read := m.analysisReader(a)
	a.setProgress("checking the citations")
	var bad []sdkacp.TraceRepairItem
	if out.ov != nil {
		n := sdkacp.NormTraceOverview(*out.ov, a.of.calls)
		out.ov = &n
		bad, err = sdkacp.VerifyTraceOverview(ctx, read, out.ov)
	} else {
		n := sdkacp.NormTraceAnswer(*out.ans)
		out.ans = &n
		bad, err = sdkacp.VerifyTraceAnswer(ctx, read, out.ans, a.reqCall)
	}
	if err != nil {
		return agenttools.Result{}, fmt.Errorf("the host could not read the session to check the citations (%s): emit again", clipUnits(err.Error(), 200))
	}
	a.mu.Lock()
	round := a.rounds + 1
	if len(bad) > 0 && round == 1 {
		a.rounds, a.draft = 1, out.json()
		a.progress = fmt.Sprintf("repair round: %d citation(s) rejected", len(bad))
		a.mu.Unlock()
		return agenttools.Result{Text: sdkacp.TraceRepairText(bad)}, nil
	}
	a.mu.Unlock()
	rejected := out.final()
	m.finishAnalysis(a, out, rejected, round)
	return agenttools.Result{Text: "kept: " + out.written(rejected) + ". The analysis is written: nothing more to do."}, nil
}

// finishAnalysis keeps what the last round wrote and ends the analysis.
func (m *Manager) finishAnalysis(a *analysisRun, out analystOut, rejected []sdkacp.TraceCite, rounds int) {
	a.mu.Lock()
	if a.status == "running" {
		a.out, a.rejected, a.rounds, a.draft = out.json(), rejected, rounds, nil
	}
	a.mu.Unlock()
	m.endAnalysis(a, "done", "")
}

// analysisLeft settles an analysis whose session's turn ended without a
// final emit: from its first round's draft when one is kept (its repair
// round unused), else as failed — why, or the plain words of it.
func (m *Manager) analysisLeft(a *analysisRun, why string) {
	a.mu.Lock()
	draft, running := a.draft, a.status == "running"
	a.mu.Unlock()
	if !running {
		return
	}
	if len(draft) > 0 {
		if out, err := decodeAnalystOut(a.kind, draft); err == nil {
			rejected := out.final()
			m.finishAnalysis(a, out, rejected, 2)
			return
		}
	}
	if why == "" {
		why = "the analyst ended without writing its result with " + a.emitName()
	}
	m.endAnalysis(a, "error", why)
}

// countCall counts one model call of a's session (its usage_update): past
// the ceiling the analysis ends. Only while it runs: what an analysis used
// is final at its end (endAnalysis, under the same lock) — a call its
// session reports after it (one it makes as it ends, after the emit's
// answer, while xbind ends it) is not the analysis's, and would otherwise
// change it after its kept copy was taken, or not, as the two raced.
func (m *Manager) countCall(a *analysisRun, prompt int64) {
	a.mu.Lock()
	if a.status != "running" {
		a.mu.Unlock()
		return
	}
	a.used.Calls++
	a.used.Tokens += prompt
	over := a.used.Calls > a.budget.Calls || a.used.Tokens > a.budget.Tokens
	used, budget := a.used, a.budget
	a.mu.Unlock()
	if over {
		m.analysisLeft(a, fmt.Sprintf("the analysis reached its ceiling of %d model calls and %d prompt tokens (it spent %d calls, %d tokens)",
			budget.Calls, budget.Tokens, used.Calls, used.Tokens))
	}
}
