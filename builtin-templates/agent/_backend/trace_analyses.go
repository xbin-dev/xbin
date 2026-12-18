// trace_analyses.go — a conversation's analyses (D356, API.md §The trace,
// docs/protocol/trace.md §analyses): where they are kept, the reads that
// list, start, read and stop them, and their limits.
//
//   - trace_analysis: one row per analysis, beside the conversation it is
//     about (root_id) — its own run (run_id, origin "analysis", origin_id
//     the root), who asked, the model, the budget and what it spent, its
//     status and progress, and what it wrote once its last round is over.
//     Kept and deleted with the conversation; at most analysisKept finished
//     ones per conversation (the oldest goes).
//   - trace_analysis_emit: one row per analyst run (the analysis's own and
//     each window sub-run): its emit rounds, its first round's draft while
//     the repair round is open, and what it kept.
//
// Who may: whoever reads the conversation reads its analyses (needViewer);
// starting one is a participant's — never a viewer's, never view-as, never
// a person's workspace agent acting for them, and not in a hosted
// conversation (not served there yet). In the sealed workspace agent the
// routes are its person's alone (wsMay). The model is the asker's pick
// from what this instance's llm slot offers (default: the conversation's
// own), and its calls are this backend's — metered to the person it acts
// for (a partition's, the workspace agent's), like every conversation's.
// In the workspace agent they are the conversation's own: under its
// session, on its model alone (ws_analyses.go, D365).
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"unicode/utf16"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// The limits (mine; the owner's to confirm).
const (
	analysisPerPerson = 3  // running at once, one person's, on this instance
	analysisPerTraj   = 2  // running at once on one conversation
	analysisKept      = 20 // finished ones kept per conversation
	analysisHints     = 64 // findings an analysis is handed (LIMITS.hints)
	analysisHintBytes = 64 << 10
	analysisQuestion  = 4000 // UTF-16 units (LIMITS.question)
	analysisModelMax  = 64   // models offered
)

// analysisBudget is what an analysis may spend (AnalysisBudget).
type analysisBudget struct {
	Calls   int   `json:"calls"`
	Tokens  int64 `json:"tokens"`
	Windows int   `json:"windows"`
}

// analysisBudgetFor is the ceiling of an analysis of kind over n calls: a
// "why" reads one request; an overview of more than analystWindowsFrom
// calls is read by windows (about analystWindowCalls calls each, at most
// analystWindowsMax), each taking analystWindowSteps calls at most.
func analysisBudgetFor(kind string, n int) analysisBudget {
	if kind == "why" {
		return analysisBudget{Calls: 16, Tokens: 600_000}
	}
	w := 0
	if n > analystWindowsFrom {
		w = min((n+analystWindowCalls-1)/analystWindowCalls, analystWindowsMax)
	}
	return analysisBudget{Calls: analystRootSteps + w*analystWindowSteps, Tokens: 800_000 + int64(w)*100_000, Windows: w}
}

const analysisSchema = `
CREATE TABLE IF NOT EXISTS trace_analysis (
	id TEXT PRIMARY KEY,
	root_id INTEGER NOT NULL,
	run_id INTEGER NOT NULL,
	kind TEXT NOT NULL,
	status TEXT NOT NULL,
	target TEXT NOT NULL DEFAULT '{}',
	question TEXT NOT NULL DEFAULT '',
	model TEXT NOT NULL DEFAULT '',
	by_user TEXT NOT NULL DEFAULT '',
	created_ms INTEGER NOT NULL,
	ended_ms INTEGER NOT NULL DEFAULT 0,
	req_call INTEGER NOT NULL DEFAULT 0,
	hints TEXT NOT NULL DEFAULT '[]',
	nonce TEXT NOT NULL DEFAULT '',
	budget TEXT NOT NULL DEFAULT '{}',
	used_calls INTEGER NOT NULL DEFAULT 0,
	used_tokens INTEGER NOT NULL DEFAULT 0,
	progress TEXT NOT NULL DEFAULT '',
	rounds INTEGER NOT NULL DEFAULT 0,
	out TEXT NOT NULL DEFAULT '',
	rejected TEXT NOT NULL DEFAULT '[]',
	error TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_trace_analysis_root ON trace_analysis(root_id, created_ms);
CREATE INDEX IF NOT EXISTS idx_trace_analysis_run ON trace_analysis(run_id);
CREATE TABLE IF NOT EXISTS trace_analysis_emit (
	run_id INTEGER PRIMARY KEY,
	analysis_id TEXT NOT NULL,
	rounds INTEGER NOT NULL DEFAULT 0,
	draft TEXT NOT NULL DEFAULT '',
	out TEXT NOT NULL DEFAULT '',
	final INTEGER NOT NULL DEFAULT 0
);
`

func init() {
	schemaAdds = append(schemaAdds, func(d *DB) error { _, err := d.q.Exec(analysisSchema); return err })
	runDeletedHooks = append(runDeletedHooks, analysisRunDeleted)
	turnEndHooks = append(turnEndHooks, analysisTurnEnd)
}

// analysisTarget is an analysis's Target.
type analysisTarget struct {
	Calls *[2]int `json:"calls,omitempty"`
	Call  int     `json:"call,omitempty"`
	Tool  string  `json:"tool,omitempty"`
	Msg   string  `json:"msg,omitempty"`
	Part  string  `json:"part,omitempty"`
	Start *int    `json:"start,omitempty"`
	End   *int    `json:"end,omitempty"`
}

// analysisRow is one analysis as kept.
type analysisRow struct {
	ID, Kind, Status        string
	Root, Run               int64
	Target                  analysisTarget
	Question, Model, By     string
	Created, Ended          int64
	ReqCall                 int
	Hints, Nonce            string
	Budget                  analysisBudget
	UsedCalls, UsedTokens   int64
	Progress, Out, Rejected string
	Rounds                  int
	Error                   string
	targetStart, targetEnd  int
	hasRange                bool
}

const analysisCols = `id, root_id, run_id, kind, status, target, question, model, by_user, created_ms, ended_ms, req_call, hints, nonce, budget,
	used_calls, used_tokens, progress, rounds, out, rejected, error`

func scanAnalysis(sc interface{ Scan(...any) error }) (*analysisRow, error) {
	a := &analysisRow{}
	var target, budget string
	if err := sc.Scan(&a.ID, &a.Root, &a.Run, &a.Kind, &a.Status, &target, &a.Question, &a.Model, &a.By, &a.Created, &a.Ended, &a.ReqCall,
		&a.Hints, &a.Nonce, &budget, &a.UsedCalls, &a.UsedTokens, &a.Progress, &a.Rounds, &a.Out, &a.Rejected, &a.Error); err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(target), &a.Target)
	_ = json.Unmarshal([]byte(budget), &a.Budget)
	a.fillRange()
	return a, nil
}

// fillRange reads the target's range of a part, when it has one.
func (a *analysisRow) fillRange() {
	if a.Target.Start != nil && a.Target.End != nil {
		a.targetStart, a.targetEnd, a.hasRange = *a.Target.Start, *a.Target.End, true
	}
}

// hasAnalyses: the database has the analyses' tables (one opened read-only
// from before them has not).
func (d *DB) hasAnalyses() bool {
	var n int
	_ = d.q.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name='trace_analysis'`).Scan(&n)
	return n > 0
}

func (d *DB) analysisRow(id string) (*analysisRow, error) {
	return scanAnalysis(d.q.QueryRow(`SELECT `+analysisCols+` FROM trace_analysis WHERE id=?`, id))
}

// analysisOfRun is the analysis a run belongs to (its root's), nil none.
func (d *DB) analysisOfRun(run int64) *analysisRow {
	a, err := scanAnalysis(d.q.QueryRow(`SELECT `+analysisCols+` FROM trace_analysis WHERE run_id=(SELECT CASE WHEN root_id=0 THEN id ELSE root_id END FROM runs WHERE id=?)`, run))
	if err != nil {
		return nil
	}
	return a
}

// analysisProgress records what an analysis is doing now (a line).
func (d *DB) analysisProgress(id, line string) {
	_, _ = d.q.Exec(`UPDATE trace_analysis SET progress=? WHERE id=? AND status='running'`, clip(line, 200), id)
}

// analysisLeft is what a read tool's answer adds when the analysis is near
// its ceiling: how many model calls it has left.
func (d *DB) analysisLeft(id string) string {
	a, err := d.analysisRow(id)
	if err != nil {
		return ""
	}
	if left := int64(a.Budget.Calls) - a.UsedCalls; left <= 3 {
		return fmt.Sprintf("\n\n(The analysis has %d model call(s) left: write it with the emit tool now.)", max(left, 0))
	}
	return ""
}

// --- what a run of an analysis spends (Engine.chat) ----------------------------

// analysisRuns caches which analysis a run's calls are spent on ("": none).
var analysisRuns sync.Map // run id → analysis id

// analysisOfCall is the analysis a model call is made for ("": none).
func (e *Engine) analysisOfCall(run int64) string {
	if run == 0 || e.db == nil {
		return ""
	}
	if v, ok := analysisRuns.Load(analysisRunKey{e.db, run}); ok {
		return v.(string)
	}
	id := ""
	if a := e.db.analysisOfRun(run); a != nil {
		id = a.ID
	}
	analysisRuns.Store(analysisRunKey{e.db, run}, id)
	return id
}

type analysisRunKey struct {
	db  *DB
	run int64
}

var errAnalysisCeiling = errors.New("the analysis reached its ceiling")

// analysisAdmit refuses a model call of an analysis past its budget.
func (e *Engine) analysisAdmit(req LLMRequest) error {
	if analystMode() { // an analysis's hidden session: the ceiling xbind gave it (tile_analyst.go)
		return analystAdmit()
	}
	id := e.analysisOfCall(req.Run)
	if id == "" {
		return nil
	}
	a, err := e.db.analysisRow(id)
	if err != nil {
		return nil
	}
	if a.UsedCalls >= int64(a.Budget.Calls) || a.UsedTokens >= a.Budget.Tokens {
		return fmt.Errorf("%w of %d model calls and %d prompt tokens (it spent %d calls, %d tokens)", errAnalysisCeiling, a.Budget.Calls, a.Budget.Tokens, a.UsedCalls, a.UsedTokens)
	}
	return nil
}

// analysisSpent counts a model call of an analysis.
func (e *Engine) analysisSpent(req LLMRequest, rep LLMReply, err error) {
	if analystMode() {
		analystSpent(rep.Usage.PromptTokens)
		return
	}
	id := e.analysisOfCall(req.Run)
	if id == "" {
		return
	}
	_, _ = e.db.q.Exec(`UPDATE trace_analysis SET used_calls=used_calls+1, used_tokens=used_tokens+? WHERE id=?`, rep.Usage.PromptTokens, id)
}

// --- the reads -------------------------------------------------------------------

// analysisSummary is an analysis as the list shows it (AnalysisSummary),
// its status read with its run's.
func (d *DB) analysisSummary(a *analysisRow) map[string]any {
	a, ended := d.settled(a)
	return analysisSummaryOf(a, ended)
}

func analysisSummaryOf(a *analysisRow, ended bool) map[string]any {
	status, errText := a.Status, a.Error
	ms := a.Ended - a.Created
	if status == "running" {
		ms = nowMs() - a.Created
		if ended {
			status, errText = "error", orStr(errText, "the analyst stopped without writing its result")
		}
	}
	v := map[string]any{"id": a.ID, "kind": a.Kind, "status": status, "target": a.Target, "question": a.Question, "model": a.Model,
		"by": a.By, "at": a.Created, "ms": max(ms, 0), "cost": nil, "run": strconv.FormatInt(a.Run, 10), "error": errText,
		"used": analysisBudget{Calls: int(a.UsedCalls), Tokens: a.UsedTokens, Windows: a.Budget.Windows}}
	if status == "running" && a.Progress != "" {
		v["progress"] = a.Progress
	}
	return v
}

// settled is a as it stands, and whether its run has ended — the run read
// FIRST, the row again after it when the run has ended: the transaction
// that ends an analysis's run writes its row too, so a row read before that
// commit beside a run read after it would make a finished analysis look
// failed. A row still running after its run's end is a run that ended
// without keeping anything.
func (d *DB) settled(a *analysisRow) (*analysisRow, bool) {
	r, err := d.getRun(a.Run)
	ended := err != nil || runEnded(r.Status)
	if a.Status == "running" && ended {
		if fresh, err := d.analysisRow(a.ID); err == nil {
			a = fresh
		}
	}
	return a, ended
}

func runEnded(st string) bool {
	switch st {
	case statusDone, statusError, statusCanceled, statusIdle:
		return true
	}
	return false
}

// analysisWhole is one analysis with what it wrote (Analysis).
func (d *DB) analysisWhole(a *analysisRow) map[string]any {
	a, ended := d.settled(a)
	v := analysisSummaryOf(a, ended)
	v["overview"], v["answer"], v["rounds"] = nil, nil, a.Rounds
	var rejected []any
	_ = json.Unmarshal([]byte(orStr(a.Rejected, "[]")), &rejected)
	if rejected == nil {
		rejected = []any{}
	}
	v["rejected"] = rejected
	if a.Out != "" {
		key := "answer"
		if a.Kind == "overview" {
			key = "overview"
		}
		v[key] = json.RawMessage(a.Out)
	}
	return v
}

// analysisMay is what the caller may do with the analyses of a conversation:
// read (the route admitted them) and start.
type analysisMay struct {
	start bool
	why   string // why not
}

// analysisMayStart: a participant, as themselves, on this instance's own
// store.
func analysisMayStart(r *http.Request, hosted bool) analysisMay {
	c := callerOf(r)
	switch {
	case hosted:
		return analysisMay{why: "analyses of a shared space's conversation are not served yet"}
	case c.viewedBy != "":
		return analysisMay{why: "viewing as someone, you may read their analyses but not start one"}
	case workspaceAgent(r) != "":
		return analysisMay{why: "starting an analysis is the person's own act, never their workspace agent's"}
	case levelOf(r) < lvParticipant:
		return analysisMay{why: "you may read this trajectory, but starting an analysis is a participant's"}
	}
	return analysisMay{start: true}
}

// analysisWho is who an analysis is asked by: the person, an element's tag,
// "" the tile itself.
func analysisWho(c who) string {
	switch c.kind {
	case whoUser:
		return c.user
	case whoElement:
		return c.tag()
	}
	return ""
}

// serveAnalyses answers the analyses' reads of conversation root on db.
func serveAnalyses(w http.ResponseWriter, r *http.Request, db *DB, root int64, read string, req json.RawMessage, hosted bool) {
	if !db.hasAnalyses() {
		xbin.WriteJSON(w, 501, traceRefuse("unsupported", "this conversation's store keeps no analyses"))
		return
	}
	var out any
	var terr *traceErr
	switch read {
	case "analyses":
		out, terr = analysesList(r, db, root, req, hosted)
	case "analysis":
		out, terr = analysisRead(db, root, req)
	case "analyse":
		out, terr = analysisStart(r, db, root, req, hosted)
	case "stop":
		out, terr = analysisStop(r, db, root, req)
	}
	if terr != nil {
		xbin.WriteJSON(w, terr.httpStatus(), terr)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	xbin.WriteJSON(w, 200, out)
}

func analysesList(r *http.Request, db *DB, root int64, raw json.RawMessage, hosted bool) (any, *traceErr) {
	var q struct{ From, Limit int }
	if terr := decodeReq(raw, &q); terr != nil {
		return nil, terr
	}
	if q.Limit <= 0 || q.Limit > 100 {
		q.Limit = 100
	}
	rows, err := db.q.Query(`SELECT `+analysisCols+` FROM trace_analysis WHERE root_id=? ORDER BY created_ms DESC, id DESC LIMIT ? OFFSET ?`, root, q.Limit+1, max(q.From, 0))
	if err != nil {
		return nil, traceRefuse("bad_request", "reading the analyses: %v", err)
	}
	var got []*analysisRow
	for rows.Next() {
		if a, err := scanAnalysis(rows); err == nil {
			got = append(got, a)
		}
	}
	rows.Close() // read whole before each is settled: a cursor holds the store's one connection
	items := []map[string]any{}
	var next any
	for _, a := range got {
		if len(items) == q.Limit {
			next = max(q.From, 0) + q.Limit
			break
		}
		items = append(items, db.analysisSummary(a))
	}
	page := map[string]any{"from": max(q.From, 0), "next": next, "items": items}
	if may := analysisMayStart(r, hosted); may.start {
		page["offer"] = analysisOffer(r.Context(), db, root, callerOf(r))
	}
	return page, nil
}

// analysisOffer is what the caller may start here (AnalysisOffer).
func analysisOffer(ctx context.Context, db *DB, root int64, c who) map[string]any {
	def, models := analysisModels(ctx, db, root)
	n := 0
	if src, terr := newTraceSource(db, root, engineName(), true); terr == nil {
		n = src.callCount(ctx)
	}
	return map[string]any{"models": models, "model": def, "overview": analysisBudgetFor("overview", n), "why": analysisBudgetFor("why", n),
		"running": db.analysesRunning(`by_user=?`, analysisWho(c)), "perPerson": analysisPerPerson, "perTrajectory": analysisPerTraj, "kept": analysisKept}
}

// callCount is how many calls the trajectory holds (0 when it can't say).
func (s *traceSource) callCount(ctx context.Context) int {
	out, terr := s.Read(ctx, "calls", json.RawMessage(`{"limit":1,"fields":["status"]}`))
	if terr != nil {
		return 0
	}
	var p struct{ Total int }
	_ = json.Unmarshal(out, &p)
	return p.Total
}

// analysisModels is the conversation's own model and the models an analysis
// may use: what this instance's llm slot lists, the conversation's first.
// In workspace mode its own alone (D365): its text goes where its
// connection says, and its session's calls only to its model.
func analysisModels(ctx context.Context, db *DB, root int64) (string, []string) {
	cfg, _ := db.runConfig(root)
	def := modelFor(ctx, cfg, "general") // what the conversation's next call would ask for
	models := []string{}
	if def != "" {
		models = append(models, def)
	}
	if agent != nil && !agent.noGateway && !wsMode() {
		for _, m := range modelCatalog(ctx).Models {
			ref := orStr(m.Ref, m.ID)
			if ref != "" && !hasStr(models, ref) && len(models) < analysisModelMax {
				models = append(models, ref)
			}
		}
	}
	return def, models
}

// analysesRunning counts running analyses matching where.
func (d *DB) analysesRunning(where string, args ...any) int {
	var n int
	_ = d.q.QueryRow(`SELECT count(*) FROM trace_analysis a JOIN runs r ON r.id=a.run_id
		WHERE a.status='running' AND r.status NOT IN ('done','error','canceled','idle') AND `+where, args...).Scan(&n)
	return n
}

func analysisRead(db *DB, root int64, raw json.RawMessage) (any, *traceErr) {
	var q struct{ ID string }
	if terr := decodeReq(raw, &q); terr != nil {
		return nil, terr
	}
	a, err := db.analysisRow(q.ID)
	if err != nil || a.Root != root {
		return nil, traceRefuse("not_found", "no such analysis of this trajectory")
	}
	return db.analysisWhole(a), nil
}

// analyseReq is the AnalyseReq a start reads.
type analyseReq struct {
	Kind     string            `json:"kind"`
	Target   analysisTarget    `json:"target"`
	Question string            `json:"question"`
	Model    string            `json:"model"`
	Findings []json.RawMessage `json:"findings"`
}

func analysisStart(r *http.Request, db *DB, root int64, raw json.RawMessage, hosted bool) (any, *traceErr) {
	may := analysisMayStart(r, hosted)
	if !may.start {
		code := "forbidden"
		if hosted {
			code = "unsupported"
		}
		return nil, traceRefuse(code, "%s", may.why)
	}
	if agent == nil || agent.eng == nil {
		return nil, traceRefuse("unsupported", "this process runs no engine: it starts no analysis")
	}
	if agent.db.getSetting("halt") == "1" {
		return nil, traceRefuse("unavailable", "the agent is paused: a manager resumes it")
	}
	var q analyseReq
	if terr := decodeReq(raw, &q); terr != nil {
		return nil, terr
	}
	ctx := r.Context()
	src, terr := newTraceSource(db, root, engineName(), true)
	if terr != nil {
		return nil, terr
	}
	n := src.callCount(ctx)
	a := &analysisRow{ID: "a" + analystNonce()[:12], Root: root, Kind: q.Kind, Status: "running", Target: q.Target, Question: strings.TrimSpace(q.Question),
		By: analysisWho(callerOf(r)), Created: nowMs(), Nonce: analystNonce(), Hints: "[]"}
	if terr := checkAnalyseReq(ctx, src, a, &q, n); terr != nil {
		return nil, terr
	}
	a.fillRange()
	if len(q.Findings) > 0 {
		b, _ := json.Marshal(q.Findings)
		a.Hints = string(b)
	}
	def, models := analysisModels(ctx, db, root)
	a.Model = orStr(strings.TrimSpace(q.Model), def)
	if wsMode() && def != "" && a.Model != def {
		return nil, traceRefuse("bad_request", "an analysis of this conversation runs on its own model, %s: where its text may go is decided by that conversation's connection", def)
	}
	if a.Model == "" || (!hasStr(models, a.Model) && a.Model != def) {
		return nil, traceRefuse("bad_request", "model %q is not one this instance offers an analysis (%s)", clip(a.Model, 80), strings.Join(models, ", "))
	}
	a.Budget = analysisBudgetFor(a.Kind, rangeLen(a.Target, n))
	if k := db.analysesRunning(`by_user=?`, a.By); k >= analysisPerPerson {
		return nil, traceRefuse("too_large", "%d of your analyses are running (at most %d at once): wait for one, or stop it", k, analysisPerPerson)
	}
	if k := db.analysesRunning(`a.root_id=?`, root); k >= analysisPerTraj {
		return nil, traceRefuse("too_large", "%d analyses of this conversation are running (at most %d at once): wait for one, or stop it", k, analysisPerTraj)
	}
	if wsMode() { // its calls run under the conversation's session: a live one, before anything starts (ws_analyses.go, D365)
		if terr := wsAnalysisReady(ctx, root); terr != nil {
			return nil, terr
		}
	}
	cfg := analystConfig(a, n)
	sys := analystSystemWhy(a.Nonce)
	if a.Kind == "overview" {
		sys = analystSystemOverview(a.Nonce)
	}
	cfg.System = sys
	title := "Why: " + clip(oneLineTitle(a.Question), 60)
	if a.Kind == "overview" {
		title = "Overview"
	}
	st := runStamp{Owner: a.By, Visibility: visPrivate, TeamRole: roleViewer, Origin: analysisOrigin, OriginID: root, TitleSrc: "origin"}
	err := agent.db.Tx(func(t *DB) error {
		id, err := agent.startRunTx(t, runOpts{Title: title, Cfg: cfg, Text: analystTask(a, n), Stamp: st, Sender: a.By})
		if err != nil {
			return err
		}
		a.Run = id
		tg, _ := json.Marshal(a.Target)
		bg, _ := json.Marshal(a.Budget)
		_, err = t.q.Exec(`INSERT INTO trace_analysis (id, root_id, run_id, kind, status, target, question, model, by_user, created_ms, req_call, hints, nonce, budget, progress)
			VALUES (?, ?, ?, ?, 'running', ?, ?, ?, ?, ?, ?, ?, ?, ?, 'starting')`, a.ID, root, id, a.Kind, string(tg), a.Question, a.Model, a.By, a.Created, a.ReqCall, a.Hints, a.Nonce, string(bg))
		return err
	})
	if err != nil {
		return nil, traceRefuse("bad_request", "starting the analysis: %v", err)
	}
	agent.eng.Poke(a.Run)
	db.pruneAnalyses(root)
	return map[string]any{"id": a.ID, "status": "running", "budget": a.Budget}, nil
}

// analystConfig is an analysis run's config: the instance's settings for
// models and limits, the analyst's binding, nothing else of a conversation's
// (no sandbox, coding agent, MCP, subagents, approvals, optional features).
// In workspace mode every tier is the analysis's model, as a workspace
// conversation's are (wsConfig: one model for everything): the session it
// runs under serves that model alone (D365), so a call on the instance's
// summarising or coding tier — the analyst compacting its own context —
// would be refused and end a long analysis.
func analystConfig(a *analysisRow, n int) Config {
	cfg := parseConfig(agent.db.getSetting("config"))
	cfg.Class, cfg.Toolset, cfg.Pick = analystClass, "private", a.Model
	if wsMode() {
		cfg.Model = a.Model
		cfg.Models = ModelTiers{General: a.Model, Code: a.Model, Memory: a.Model, VLM: a.Model}
	}
	cfg.Analysis = &AnalysisBinding{ID: a.ID, Of: a.Root, Kind: a.Kind, Call: a.ReqCall, Windows: a.Budget.Windows}
	cfg.MaxTurnSteps = analystRootSteps
	cfg.Subagents, cfg.Approve, cfg.Channel = false, false, false
	cfg.Sandbox, cfg.Attached, cfg.Engine, cfg.Harness, cfg.Project, cfg.CodeRead = nil, nil, "", nil, nil, nil
	cfg.Deny, cfg.MCP = nil, nil
	cfg.Features = map[string]bool{}
	for _, f := range []string{"recall", "skills", "vision", "watcher", "files", "repl", "workflow", "titles", "threads", "judge", "docs"} {
		cfg.Features[f] = false
	}
	return cfg
}

// rangeLen is how many calls an analysis of target reads.
func rangeLen(t analysisTarget, n int) int {
	if t.Calls != nil {
		return t.Calls[1] - t.Calls[0] + 1
	}
	return n
}

// checkAnalyseReq holds a start to the contract: its kind, target, question
// and hints; and finds the call a why's claims cite (its request).
func checkAnalyseReq(ctx context.Context, src *traceSource, a *analysisRow, q *analyseReq, n int) *traceErr {
	t := &a.Target
	switch q.Kind {
	case "overview":
		if t.Call != 0 || t.Tool != "" || t.Msg != "" || t.Part != "" {
			return traceRefuse("bad_request", "an overview is about the whole trajectory ({}) or a range of calls")
		}
		if n == 0 {
			return traceRefuse("bad_request", "this trajectory has no calls to summarise")
		}
		if t.Calls != nil && (t.Calls[0] < 1 || t.Calls[1] < t.Calls[0] || t.Calls[1] > n) {
			return traceRefuse("bad_request", "calls: a range within 1..%d", n)
		}
	case "why":
		if a.Question == "" {
			return traceRefuse("bad_request", "question: what the person wants to know")
		}
		if len(utf16.Encode([]rune(a.Question))) > analysisQuestion {
			return traceRefuse("too_large", "question: at most %d characters", analysisQuestion)
		}
		if t.Call == 0 && t.Tool == "" && t.Msg == "" && t.Part == "" {
			return traceRefuse("bad_request", "target: a call, a tool call, a message or a part's range")
		}
		if t.Call < 0 || t.Call > n {
			return traceRefuse("not_found", "no call %d in this trajectory", t.Call)
		}
		if t.Part != "" && (len(t.Part) != 64 || strings.Trim(strings.ToLower(t.Part), "0123456789abcdef") != "") {
			return traceRefuse("bad_request", "target.part: a SHA-256")
		}
		if (t.Start == nil) != (t.End == nil) || (t.Start != nil && (*t.Start < 0 || *t.End < *t.Start)) {
			return traceRefuse("bad_request", "target: start and end together, 0 ≤ start ≤ end")
		}
		a.ReqCall = t.Call
		if a.ReqCall == 0 && t.Tool != "" {
			a.ReqCall = src.toolCall(ctx, t.Tool)
		}
		if a.ReqCall == 0 && t.Part != "" {
			out, terr := src.Read(ctx, "parts", json.RawMessage(`{"hashes":["`+strings.ToLower(t.Part)+`"],"limit":1}`))
			if terr == nil {
				var p struct{ Parts []struct{ First int } }
				_ = json.Unmarshal(out, &p)
				if len(p.Parts) > 0 {
					a.ReqCall = p.Parts[0].First
				}
			}
		}
	default:
		return traceRefuse("bad_request", "kind: overview or why")
	}
	if len(q.Findings) > analysisHints {
		return traceRefuse("too_large", "findings: at most %d", analysisHints)
	}
	if b, _ := json.Marshal(q.Findings); len(b) > analysisHintBytes {
		return traceRefuse("too_large", "findings: at most %d bytes of JSON in all", analysisHintBytes)
	}
	return nil
}

// toolCall is the call whose answer asked for tool call id (0: not known).
func (s *traceSource) toolCall(ctx context.Context, id string) int {
	for from, pages := 1, 0; pages < 50; pages++ {
		out, terr := s.Read(ctx, "steps", json.RawMessage(fmt.Sprintf(`{"from":%d,"limit":2000,"kinds":["tool"]}`, from)))
		if terr != nil {
			return 0
		}
		var p struct {
			Next  *int
			Items []struct {
				ID   string
				Call int
			}
		}
		_ = json.Unmarshal(out, &p)
		for _, it := range p.Items {
			if it.ID == id {
				return it.Call
			}
		}
		if p.Next == nil {
			return 0
		}
		from = *p.Next
	}
	return 0
}

// pruneAnalyses keeps root's analyses to analysisKept: past it, the oldest
// finished ones go (a running one stays until it ends).
func (d *DB) pruneAnalyses(root int64) {
	for _, run := range scanIDs(d.q.Query(`SELECT run_id FROM (SELECT run_id, status FROM trace_analysis WHERE root_id=? ORDER BY created_ms DESC, id DESC LIMIT -1 OFFSET ?)
		WHERE status<>'running'`, root, analysisKept)) {
		_ = d.deleteRun(run) // its row goes with it (analysisRunDeleted)
	}
}

func analysisStop(r *http.Request, db *DB, root int64, raw json.RawMessage) (any, *traceErr) {
	var q struct{ ID string }
	if terr := decodeReq(raw, &q); terr != nil {
		return nil, terr
	}
	a, err := db.analysisRow(q.ID)
	if err != nil || a.Root != root {
		return nil, traceRefuse("not_found", "no such analysis of this trajectory")
	}
	c := callerOf(r)
	if c.kind != whoSystem && analysisWho(c) != a.By && levelOf(r) < lvOwner {
		return nil, traceRefuse("forbidden", "an analysis is stopped by the person who asked for it, or the conversation's owner")
	}
	if a.Status == "running" {
		_ = db.Tx(func(t *DB) error {
			_, _ = t.q.Exec(`UPDATE trace_analysis SET status='stopped', ended_ms=?, progress='', error=? WHERE id=? AND status='running'`,
				nowMs(), "stopped by "+orStr(analysisWho(c), "the tile"), a.ID)
			if agent != nil {
				agent.cancelRuns(t, a.Run, true, "the analysis was stopped")
			}
			return nil
		})
		a, _ = db.analysisRow(q.ID)
	}
	return db.analysisSummary(a), nil
}

// --- kept and deleted with the conversation ---------------------------------------

// analysisRunDeleted (runDeletedHooks): a conversation's analyses go with it
// (their runs, their rows); an analysis's run takes its row.
func analysisRunDeleted(t *DB, runID int64) error {
	if !t.hasAnalyses() {
		return nil
	}
	for _, run := range scanIDs(t.q.Query(`SELECT run_id FROM trace_analysis WHERE root_id=?`, runID)) {
		if run != runID {
			if err := t.deleteRun(run); err != nil {
				return err
			}
		}
	}
	if _, err := t.q.Exec(`DELETE FROM trace_analysis WHERE run_id=? OR root_id=?`, runID, runID); err != nil {
		return err
	}
	_, err := t.q.Exec(`DELETE FROM trace_analysis_emit WHERE run_id=?`, runID)
	return err
}
