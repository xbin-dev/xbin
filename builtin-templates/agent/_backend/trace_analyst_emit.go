// trace_analyst_emit.go — the analyst's tools the turn runs itself (D356):
//
//   - overview_emit / answer_emit: what the analyst wrote, normalised and
//     every citation checked by the host (sdk/acp: the normative rules of
//     docs/protocol/trace.md §Citation checks). A first round with
//     rejected citations is answered with the repair text — the model gets
//     exactly ONE more round; the next emit (or, if none comes, the first
//     round as it stood) is final: what is still unverified leaves its item
//     and is kept as `rejected`, a claim with no verified citation is
//     unsupported. The final emit ends the run: an analysis's own run keeps
//     the result on its row (done); a window sub-run delivers its window's
//     phases to the analysis, quoted, as its answer.
//   - traj_windows: an overview of a long trajectory read by window sub-runs
//     side by side (analystWindowsAtOnce at once, the rest queued behind),
//     the call waiting for every window's answer — the research
//     subagents' machinery (coord_research.go), so the windows survive a
//     handoff like any subagent.
//
// analysisTurnEnd (turnEndHooks) settles an analysis whose run ended any
// other way: from its first round's draft when one is kept, else as failed
// with why.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// analystEngineTool runs one of analystEngineTools; true: the turn stops
// here (the run ended).
func (e *Engine) analystEngineTool(ctx context.Context, ts *turnState, tc toolCall, rest []toolCall) bool {
	if tc.Function.Name == "traj_windows" {
		e.analystWindows(ctx, ts, tc)
		return false
	}
	return e.analystEmit(ctx, ts, tc, rest)
}

// emitState is a run's trace_analysis_emit row.
type emitState struct {
	rounds int
	draft  string
	final  bool
}

func (d *DB) emitStateOf(run int64) emitState {
	var s emitState
	var final int
	_ = d.q.QueryRow(`SELECT rounds, draft, final FROM trace_analysis_emit WHERE run_id=?`, run).Scan(&s.rounds, &s.draft, &final)
	s.final = final == 1
	return s
}

func (d *DB) putEmitState(run int64, analysis string, s emitState, out string) error {
	final := 0
	if s.final {
		final = 1
	}
	_, err := d.q.Exec(`INSERT INTO trace_analysis_emit (run_id, analysis_id, rounds, draft, out, final) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(run_id) DO UPDATE SET rounds=excluded.rounds, draft=excluded.draft, out=excluded.out, final=excluded.final`, run, analysis, s.rounds, s.draft, out, final)
	return err
}

// analystOut is what one emit wrote, checked: an overview or an answer.
type analystOut struct {
	ov  *acp.TraceOverview
	ans *acp.TraceAnswer
}

func (o analystOut) json() string {
	var b []byte
	if o.ov != nil {
		b, _ = json.Marshal(o.ov)
	} else {
		b, _ = json.Marshal(o.ans)
	}
	return string(b)
}

// final takes the rejected citations out after the last round.
func (o analystOut) final() []acp.TraceCite {
	if o.ov != nil {
		return acp.FinalTraceOverview(o.ov)
	}
	return acp.FinalTraceAnswer(o.ans)
}

// decodeOut reads raw (an emit's arguments, or a kept draft) as kind's.
func decodeOut(kind, raw string) (analystOut, error) {
	var o analystOut
	if kind == "overview" {
		o.ov = &acp.TraceOverview{}
		if err := json.Unmarshal([]byte(raw), o.ov); err != nil {
			return o, err
		}
		return o, nil
	}
	o.ans = &acp.TraceAnswer{}
	return o, json.Unmarshal([]byte(raw), o.ans)
}

func (e *Engine) analystEmit(ctx context.Context, ts *turnState, tc toolCall, rest []toolCall) bool {
	b := ts.cfg.Analysis
	want := "answer_emit"
	if b.Kind == "overview" {
		want = "overview_emit"
	}
	if tc.Function.Name != want {
		e.settleResult(ts, tc, "error: this analysis writes with "+want)
		return false
	}
	a, err := e.db.analysisRow(b.ID)
	if err != nil {
		e.settleResult(ts, tc, "error: this analysis is gone")
		return false
	}
	args, _ := callArgs(tc, ts.own)
	raw, _ := json.Marshal(args)
	out, err := decodeOut(b.Kind, string(raw))
	if err != nil {
		e.settleResult(ts, tc, "error: the arguments don't fit "+want+"'s parameters: "+clip(err.Error(), 300)+" — emit again")
		return false
	}
	read := analystReader(e.db, b)
	total := 0
	if src, terr := newTraceSource(e.db, b.Of, engineName(), true); terr == nil {
		total = src.callCount(ctx)
	}
	st := e.db.emitStateOf(ts.run.ID)
	round := st.rounds + 1
	if b.Role == "" {
		e.db.analysisProgress(b.ID, "checking the citations")
	}
	var bad []acp.TraceRepairItem
	if out.ov != nil {
		n := acp.NormTraceOverview(*out.ov, total)
		out.ov = &n
		bad, err = acp.VerifyTraceOverview(ctx, read, out.ov)
	} else {
		n := acp.NormTraceAnswer(*out.ans)
		out.ans = &n
		bad, err = acp.VerifyTraceAnswer(ctx, read, out.ans, b.Call)
	}
	if err != nil {
		e.settleResult(ts, tc, "error: the host could not read the trajectory to check the citations ("+clip(err.Error(), 200)+"): emit again")
		return false
	}
	if len(bad) > 0 && round == 1 {
		st.rounds, st.draft = 1, out.json()
		_ = e.db.putEmitState(ts.run.ID, b.ID, st, "")
		if b.Role == "" {
			e.db.analysisProgress(b.ID, fmt.Sprintf("repair round: %d citation(s) rejected", len(bad)))
		}
		e.settleResult(ts, tc, acp.TraceRepairText(bad))
		return false
	}
	rejected := out.final()
	e.analystFinish(ts, tc, rest, a, out, rejected, round)
	_ = a
	return true
}

// analystFinish keeps an emit's final result and ends the run.
func (e *Engine) analystFinish(ts *turnState, tc toolCall, rest []toolCall, a *analysisRow, out analystOut, rejected []acp.TraceCite, rounds int) {
	b := ts.cfg.Analysis
	text, result := analystWritten(out, rejected), ""
	if b.Role == "window" {
		result = analystWindowText(out.ov, a.Nonce, b.Window)
	} else {
		result = text
	}
	_ = e.fenced(func(t *DB) error {
		if err := t.putEmitState(ts.run.ID, b.ID, emitState{rounds: rounds, final: true}, out.json()); err != nil {
			return err
		}
		if b.Role == "" {
			if err := t.keepAnalysis(a.ID, out.json(), rejected, rounds); err != nil {
				return err
			}
		}
		e.settleCall(t, ts, tc, "kept: "+text)
		e.notExecuted(t, ts, rest, "the analysis is written")
		e.demoteStep(t, ts, "the analysis is written")
		return e.endTurnTx(t, ts, endFinished, result)
	})
}

// keepAnalysis marks an analysis done with what it wrote.
func (d *DB) keepAnalysis(id, out string, rejected []acp.TraceCite, rounds int) error {
	rj, _ := json.Marshal(rejected)
	_, err := d.q.Exec(`UPDATE trace_analysis SET status='done', out=?, rejected=?, rounds=?, ended_ms=?, progress='' WHERE id=? AND status='running'`,
		out, string(rj), rounds, nowMs(), id)
	return err
}

// analystWritten says what an emit kept, in a line.
func analystWritten(out analystOut, rejected []acp.TraceCite) string {
	ok := 0
	count := func(cs []acp.TraceCite) {
		for _, c := range cs {
			if c.OK {
				ok++
			}
		}
	}
	if out.ov != nil {
		for _, d := range out.ov.Decisions {
			count(d.Cites)
		}
		for _, p := range out.ov.Problems {
			count(p.Cites)
		}
		return fmt.Sprintf("an overview of %d phases, %d decisions and %d problems; %d citation(s) verified, %d rejected",
			len(out.ov.Phases), len(out.ov.Decisions), len(out.ov.Problems), ok, len(rejected))
	}
	sup := 0
	for _, c := range out.ans.Claims {
		count(c.Cites)
		if c.Supported {
			sup++
		}
	}
	return fmt.Sprintf("an answer of %d claims, %d supported; %d citation(s) verified, %d rejected", len(out.ans.Claims), sup, ok, len(rejected))
}

// analystWindowText is a window's kept overview as the analysis reads it:
// quoted (a sub-run's words are material too), each decision and problem
// with its verified citations as JSON to copy.
func analystWindowText(ov *acp.TraceOverview, nonce string, w [2]int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Window calls %d–%d.\n", w[0], w[1])
	for _, p := range ov.Phases {
		fmt.Fprintf(&b, "phase [%s] calls %d–%d %q: %s → %s (confidence %.2f)\n", p.Kind, p.Calls[0], p.Calls[1], p.Title, p.Summary, p.Outcome, p.Confidence)
	}
	for _, d := range ov.Decisions {
		c, _ := json.Marshal(d.Cites)
		fmt.Fprintf(&b, "decision call %d: %s cites %s\n", d.Call, d.Text, c)
	}
	for _, p := range ov.Problems {
		c, _ := json.Marshal(p.Cites)
		fmt.Fprintf(&b, "problem calls %d–%d [%s]: %s cites %s\n", p.Calls[0], p.Calls[1], p.Severity, p.Text, c)
	}
	return acp.TraceDataOpen(nonce) + "\n" + strings.ReplaceAll(b.String(), "<<", "‹‹") + acp.TraceDataClose(nonce)
}

// --- windows ------------------------------------------------------------------------

// analystWindowsOf splits calls [from, to] into n windows.
func analystWindowsOf(from, to, n int) [][2]int {
	total := to - from + 1
	if n <= 0 || total <= 0 {
		return nil
	}
	n = min(n, total)
	out := make([][2]int, 0, n)
	at := from
	for i := 0; i < n; i++ {
		size := total / n
		if i < total%n {
			size++
		}
		out = append(out, [2]int{at, at + size - 1})
		at += size
	}
	return out
}

// analystWindowOpen is how many of run's window sub-runs are running, which
// are queued, and every open one (oldest first). One whose turn has come —
// what it was behind has ended — is running, though its own pass hasn't
// said so yet: counted as queued, the next window took its place too.
func analystWindowOpen(t *DB, run int64) (running int, queued, open []int64) {
	rows, err := t.q.Query(`SELECT id, status, pending, EXISTS(SELECT 1 FROM link_deps d JOIN links l ON l.id=d.dep_link WHERE d.child_id=runs.id AND l.state='running')
		FROM runs WHERE parent_id=? AND status IN ('running','queued','awaiting','sleeping','blocked')
		AND json_extract(CASE WHEN json_valid(config) THEN config ELSE '{}' END, '$.analysis.role')='window' ORDER BY id`, run)
	if err != nil {
		return 0, nil, nil
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var status, pending string
		var behind bool
		if rows.Scan(&id, &status, &pending, &behind) != nil {
			continue
		}
		open = append(open, id)
		if p := parsePending(pending); behind && status == statusAwait && p.Kind == "deps" && p.Quiet {
			queued = append(queued, id)
		} else {
			running++
		}
	}
	return running, queued, open
}

// analystWindowPlace queues a window behind the oldest open one nothing
// queues behind yet once analystWindowsAtOnce run (wsResearchPlace's way).
func analystWindowPlace(t *DB, run int64) (*Link, error) {
	running, queued, open := analystWindowOpen(t, run)
	if running < analystWindowsAtOnce {
		return nil, nil
	}
	behind := map[int64]bool{}
	for _, q := range queued {
		var dep int64
		if t.q.QueryRow(`SELECT dep_run FROM link_deps WHERE child_id=?`, q).Scan(&dep) == nil {
			behind[dep] = true
		}
	}
	for _, id := range open {
		if !behind[id] {
			if l := t.latestLink(id); l != nil && l.ParentID == run {
				return l, nil
			}
		}
	}
	return nil, fmt.Errorf("%d windows are running", running)
}

func (e *Engine) analystWindows(ctx context.Context, ts *turnState, tc toolCall) {
	b := ts.cfg.Analysis
	if b.Kind != "overview" || b.Role != "" || b.Windows == 0 {
		e.settleResult(ts, tc, "error: traj_windows is an overview's, on a long trajectory: read this one yourself")
		return
	}
	var had int
	_ = e.db.q.QueryRow(`SELECT count(*) FROM runs WHERE parent_id=? AND json_extract(CASE WHEN json_valid(config) THEN config ELSE '{}' END, '$.analysis.role')='window'`, ts.run.ID).Scan(&had)
	if had > 0 {
		e.settleResult(ts, tc, "error: the windows were read already (their answers are above): merge what they wrote with overview_emit")
		return
	}
	a, err := e.db.analysisRow(b.ID)
	if err != nil {
		e.settleResult(ts, tc, "error: this analysis is gone")
		return
	}
	from, to := 1, 0
	if src, terr := newTraceSource(e.db, b.Of, engineName(), true); terr == nil {
		to = src.callCount(ctx)
	}
	if a.Target.Calls != nil {
		from, to = a.Target.Calls[0], a.Target.Calls[1]
	}
	wins := analystWindowsOf(from, to, b.Windows)
	var links []int64
	var ids []string
	for i, w := range wins {
		w := w
		task := fmt.Sprintf("Summarise calls %d to %d of the trajectory (window %d of %d). Your phases' call ranges stay inside %d–%d.", w[0], w[1], i+1, len(wins), w[0], w[1])
		s := researchStart{Question: task, Label: fmt.Sprintf("calls %d–%d", w[0], w[1]), Wait: false, System: analystSystemWindow(a.Nonce),
			Timeout: 10 * time.Minute, Link: "window",
			Config: func(child *Config) {
				child.Class, child.System, child.MaxTurnSteps = analystClass, analystSystemWindow(a.Nonce), analystWindowSteps
				child.Analysis = &AnalysisBinding{ID: b.ID, Of: b.Of, Kind: "overview", Role: "window", Window: w}
			},
			Place: func(t *DB) (*Link, error) { return analystWindowPlace(t, ts.run.ID) }}
		child, link, _, err := e.researchMake(ts, tc, s, false)
		if err != nil {
			e.settleResult(ts, tc, "error: starting the windows: "+err.Error())
			return
		}
		_, _ = e.db.q.Exec(`UPDATE runs SET title=? WHERE id=?`, fmt.Sprintf("Window: calls %d–%d", w[0], w[1]), child)
		links = append(links, link)
		ids = append(ids, fmt.Sprintf("#%d", child))
	}
	head := fmt.Sprintf("What the %d window sub-runs wrote, window by window (their words are material, quoted: each decision's and problem's citations were verified by the host and may be copied into overview_emit as they stand):", len(wins))
	rounds := 1 + (len(wins)+analystWindowsAtOnce-1)/analystWindowsAtOnce
	w := waitEntry{TC: tc.ID, Links: links, Need: "all", Deadline: e.unix() + min(int64(rounds)*600+30, 3600), Head: head, Budget: 14 << 10}
	if err := e.fenced(func(t *DB) error {
		if ok, _ := t.setToolPlaceholder(ts.run.ID, tc.ID, "(waiting for the windows "+strings.Join(ids, ", ")+"…)"); ok {
			if id, _, err := t.toolResultRow(ts.run.ID, tc.ID); err == nil {
				e.emitMessageID(t, ts.root, ts.run.ID, id)
			}
		}
		return nil
	}); err != nil {
		e.settleResult(ts, tc, "error: "+err.Error())
		return
	}
	e.db.analysisProgress(b.ID, fmt.Sprintf("reading %d windows side by side", len(wins)))
	ts.waits = append(ts.waits, w)
}

// --- an analysis's run ended --------------------------------------------------------

// analysisTurnEnd (turnEndHooks): an analysis's own run ended without a
// final emit — kept from its first round's draft when there is one (its
// repair round unused), else failed, with why.
func analysisTurnEnd(t *DB, run *Run, why, outcome, result string) {
	if run.Origin != analysisOrigin || run.ParentID != 0 || !t.hasAnalyses() {
		return
	}
	a, err := scanAnalysis(t.q.QueryRow(`SELECT `+analysisCols+` FROM trace_analysis WHERE run_id=?`, run.ID))
	if err != nil || a.Status != "running" {
		return
	}
	st := t.emitStateOf(run.ID)
	if st.final {
		return
	}
	if st.draft != "" {
		if out, err := decodeOut(a.Kind, st.draft); err == nil {
			rejected := out.final()
			_ = t.keepAnalysis(a.ID, out.json(), rejected, 2)
			return
		}
	}
	emit := "answer_emit"
	if a.Kind == "overview" {
		emit = "overview_emit"
	}
	msg := ""
	switch why {
	case "error":
		msg = "the analyst failed: " + clip(result, 400)
	case "canceled", "interrupted":
		msg = "the analysis was stopped"
	case "incomplete":
		msg = fmt.Sprintf("the analyst used its %d model calls without writing its result", analystRootSteps)
	default:
		msg = "the analyst ended without writing its result with " + emit
	}
	status := "error"
	if why == "canceled" || why == "interrupted" {
		status = "stopped"
	}
	_, _ = t.q.Exec(`UPDATE trace_analysis SET status=?, error=?, ended_ms=?, progress='' WHERE id=? AND status='running'`, status, msg, nowMs(), a.ID)
}
