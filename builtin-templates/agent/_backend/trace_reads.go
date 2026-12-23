// trace_reads.go — the trace's reads (docs/protocol/trace.md, D354) over
// our engine's store: one trajectory — a root run and its sub-runs — served
// as head, calls, call, parts, body, steps and search, each answering the
// protocol's shape (sdk/acp/testdata/trace/shapes.json holds them in the
// tests). Who may read is decided before a source is made (the run's
// routes, trace_routes.go; tile mode's ACP methods, tile_trace.go), never
// inside one. Calls from before capture are served best-effort as
// reconstructed (trace_recon.go), with how they may differ.
package main

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
)

// The protocol's version, and this source's bounds (the protocol's LIMITS,
// none larger).
const traceProtocol = 1

var traceLimits = struct {
	Answer    int `json:"answer"`
	Calls     int `json:"calls"`
	Recipe    int `json:"recipe"`
	Hashes    int `json:"hashes"`
	PartRange int `json:"partRange"`
	BodyRange int `json:"bodyRange"`
	Steps     int `json:"steps"`
	Hits      int `json:"hits"`
	Runs      int `json:"runs"`
}{Answer: 1 << 20, Calls: 5000, Recipe: 4096, Hashes: 64, PartRange: 262144, BodyRange: 524288, Steps: 2000, Hits: 200, Runs: 1000}

const (
	tracePartText = 65536  // a part's text served by default, UTF-16 units
	traceBodyText = 262144 // a body range by default, bytes
	traceSnippet  = 240
	traceSpans    = 64
	traceQuery    = 256
)

// traceErr is a refused read (the protocol's TraceError; HTTP status by
// code as internal/tracewire's).
type traceErr struct {
	Message string `json:"error"`
	Code    string `json:"code"`
	Docs    string `json:"docs,omitempty"`
}

func (e *traceErr) Error() string { return e.Message }

func traceRefuse(code, format string, args ...any) *traceErr {
	return &traceErr{Message: fmt.Sprintf(format, args...), Code: code, Docs: "/docs/protocol/trace.md"}
}

// httpStatus is the status a refusal travels with over HTTP.
func (e *traceErr) httpStatus() int {
	switch e.Code {
	case "bad_request":
		return 400
	case "forbidden":
		return 403
	case "not_found":
		return 404
	case "gone":
		return 410
	case "too_large":
		return 413
	case "unsupported":
		return 501
	}
	return 500
}

// traceReads is every read's name (the protocol's order).
var traceReads = []string{"head", "calls", "call", "parts", "body", "steps", "search", "findings", "analyses", "analyse", "analysis"}

// traceSource serves one trajectory of a database.
type traceSource struct {
	db     *DB
	root   int64
	engine string // agtt | ws | xbin
	live   bool   // its process may still add to it (Caps.watch)
	// mayAnalyse: its reader may start an analysis here (Caps.analyse;
	// the route decides it, trace_analyses.go)
	mayAnalyse bool
}

// newTraceSource is the source of run's trajectory (its root's).
func newTraceSource(db *DB, run int64, engine string, live bool) (*traceSource, *traceErr) {
	r, err := db.getRun(run)
	if err != nil {
		return nil, traceRefuse("not_found", "no such run")
	}
	return &traceSource{db: db, root: rootOf(r), engine: engine, live: live}, nil
}

// engineName is this process's kind of engine, for Head.agent.
func engineName() string {
	switch {
	case tileMode() || traceModeOn.Load():
		return "xbin"
	case wsMode():
		return "ws"
	}
	return "agtt"
}

// Read answers one read: its answer as JSON, or a refusal. A panic in a
// read is a refusal, never a crash of the process serving the agent.
func (s *traceSource) Read(ctx context.Context, read string, req json.RawMessage) (out json.RawMessage, terr *traceErr) {
	defer func() {
		if p := recover(); p != nil {
			out, terr = nil, traceRefuse("bad_request", "the read failed: %v", p)
		}
	}()
	if len(req) == 0 || string(req) == "null" {
		req = json.RawMessage("{}")
	}
	if st := traceStoreIf(s.db); s.live && st != nil {
		st.writtenUpTo(ctx) // every call sent so far, written
	}
	var v any
	switch read {
	case "head":
		v, terr = s.head()
	case "calls":
		v, terr = s.calls(req)
	case "call":
		v, terr = s.call(req)
	case "parts":
		v, terr = s.parts(req)
	case "body":
		v, terr = s.body(req)
	case "steps":
		v, terr = s.steps(req)
	case "search":
		v, terr = s.search(ctx, req)
	case "findings":
		return nil, traceRefuse("unsupported", "this source runs no detectors: the debugger runs them itself")
	case "analyses", "analyse", "analysis":
		return nil, traceRefuse("unsupported", "analyses are served by the conversation's own routes (/runs/{id}/trace/analyses), not here")
	default:
		return nil, traceRefuse("not_found", "no read %q", read)
	}
	if terr != nil {
		return nil, terr
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, traceRefuse("bad_request", "encoding the answer: %v", err)
	}
	if len(b) > traceLimits.Answer {
		return nil, traceRefuse("too_large", "the answer is %d bytes, past the bound of %d: ask for less", len(b), traceLimits.Answer)
	}
	return b, nil
}

// decodeReq reads a request object, refusing one that is not.
func decodeReq(req json.RawMessage, v any) *traceErr {
	if err := json.Unmarshal(req, v); err != nil {
		return traceRefuse("bad_request", "the request: %v", err)
	}
	return nil
}

// --- the trajectory as loaded ------------------------------------------------

// traceTraj is a trajectory's runs and calls, loaded for one read.
type traceTraj struct {
	runs  []*Run
	byID  map[int64]*Run
	calls []*traceCallRec       // by n
	hasTb bool                  // the database has the trace's tables
	forks map[int64]*forkOrigin // its runs that are forks (D410)
}

// traceCallRec is one call: a captured row, or one reconstructed from the
// journal (row nil).
type traceCallRec struct {
	n    int64
	row  *traceRow
	step *Step          // its llm_call step
	det  map[string]any // that step's detail
}

func (s *traceSource) load(withCalls bool) (*traceTraj, *traceErr) {
	t := &traceTraj{byID: map[int64]*Run{}, forks: map[int64]*forkOrigin{}}
	runs, err := s.db.queryRuns(`WHERE id=? OR root_id=? ORDER BY id`, s.root, s.root)
	if err != nil || len(runs) == 0 {
		return nil, traceRefuse("not_found", "no such run")
	}
	for _, r := range runs {
		if r.Origin == "analysis" && r.ID != s.root { // an analysis is never part of what it analyses
			continue
		}
		t.runs = append(t.runs, r)
		t.byID[r.ID] = r
		if r.ParentID != 0 {
			if f := s.db.forkOf(r.ID); f != nil {
				t.forks[r.ID] = f
			}
		}
	}
	t.hasTb = s.db.hasTraceTables()
	if !withCalls {
		return t, nil
	}
	if terr := s.loadCalls(t); terr != nil {
		return nil, terr
	}
	return t, nil
}

// loadCalls: the captured rows, and the llm_call steps no row has — the
// calls from before capture, numbered first (the store began numbering
// after them, nextCall).
func (s *traceSource) loadCalls(t *traceTraj) *traceErr {
	byKey := map[string]*traceCallRec{}
	if t.hasTb {
		rows, err := s.db.q.Query(`SELECT `+traceRowListCols+` FROM trace_req WHERE root_id=? ORDER BY n`, s.root)
		if err != nil {
			return traceRefuse("bad_request", "reading the trace: %v", err)
		}
		for rows.Next() {
			r, err := scanTraceRow(rows)
			if err != nil {
				rows.Close()
				return traceRefuse("bad_request", "reading the trace: %v", err)
			}
			if _, ok := t.byID[r.run]; !ok {
				continue
			}
			c := &traceCallRec{n: r.n, row: r}
			t.calls = append(t.calls, c)
			byKey[r.key] = c
		}
		rows.Close()
	}
	var old []*traceCallRec
	for _, st := range s.llmSteps(t) {
		var det map[string]any
		_ = json.Unmarshal([]byte(st.Detail), &det)
		if k, _ := det["trace"].(string); k != "" {
			if c := byKey[k]; c != nil {
				c.step, c.det = st, det
			}
			continue
		}
		old = append(old, &traceCallRec{step: st, det: det})
	}
	for i, c := range old {
		c.n = int64(i + 1)
	}
	// the store numbered its first call after the calls before it
	t.calls = append(old, t.calls...)
	return nil
}

// llmSteps are the trajectory's llm_call steps in the order written.
func (s *traceSource) llmSteps(t *traceTraj) []*Step {
	ids := make([]any, 0, len(t.runs))
	for _, r := range t.runs {
		ids = append(ids, r.ID)
	}
	rows, err := s.db.q.Query(`SELECT id, run_id, seq, kind, detail, created FROM steps WHERE kind='llm_call' AND run_id IN (?`+
		strings.Repeat(",?", len(ids)-1)+`) ORDER BY id`, ids...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []*Step
	for rows.Next() {
		st := &Step{}
		if rows.Scan(&st.ID, &st.RunID, &st.Seq, &st.Kind, &st.Detail, &st.Created) == nil {
			out = append(out, st)
		}
	}
	return out
}

// callByN is call n (nil: none).
func (t *traceTraj) callByN(n int64) *traceCallRec {
	for _, c := range t.calls {
		if c.n == n {
			return c
		}
	}
	return nil
}

// --- head --------------------------------------------------------------------

type traceHead struct {
	V        int              `json:"v"`
	ID       string           `json:"id"`
	Kind     string           `json:"kind"`
	Title    string           `json:"title"`
	Agent    map[string]any   `json:"agent"`
	Source   string           `json:"source"`
	Truth    string           `json:"truth"`
	Status   string           `json:"status"`
	T0       int64            `json:"t0"`
	T1       *int64           `json:"t1"`
	Rev      int64            `json:"rev"`
	Caps     map[string]bool  `json:"caps"`
	Totals   map[string]any   `json:"totals"`
	Runs     []map[string]any `json:"runs"`
	Sessions []any            `json:"sessions"`
	Cut      bool             `json:"cut"`
	Models   []string         `json:"models"`
	Window   map[string]any   `json:"window"`
	Notes    []traceDrift     `json:"notes"`
	Limits   any              `json:"limits"`
}

type traceDrift struct {
	Code string `json:"code"`
	Text string `json:"text"`
	Part string `json:"part,omitempty"`
}

// trajStatus is a run's status as the protocol's TrajStatus.
func trajStatus(st string) string {
	switch st {
	case statusIdle:
		return "idle"
	case statusDone:
		return "done"
	case statusError:
		return "error"
	case statusCanceled:
		return "stopped"
	}
	return "running"
}

// runStatus is a run's status as the protocol's RunStatus.
func traceRunStatus(st string) string {
	switch st {
	case statusWaiting:
		return "waiting"
	case statusIdle:
		return "idle"
	case statusDone:
		return "done"
	case statusError:
		return "error"
	case statusCanceled:
		return "stopped"
	}
	return "running"
}

func (s *traceSource) head() (any, *traceErr) {
	t, terr := s.load(true)
	if terr != nil {
		return nil, terr
	}
	root := t.byID[s.root]
	cfg, _ := s.db.runConfig(s.root)
	h := &traceHead{V: traceProtocol, ID: strconv.FormatInt(s.root, 10), Kind: "run", Title: root.Title, Source: "engine",
		Status: trajStatus(root.Status), T0: root.Created * 1000, Rev: s.rev(t), Sessions: []any{}, Models: []string{},
		Notes: []traceDrift{}, Limits: traceLimits, Caps: map[string]bool{"exact": false, "body": false, "search": true,
			"findings": false, "analyse": s.mayAnalyse, "watch": s.live}}
	if len(t.calls) > 0 && t.calls[0].row != nil && t.calls[0].row.started < h.T0 {
		h.T0 = t.calls[0].row.started
	}
	if h.Status != "running" {
		end := root.Updated * 1000
		if root.ActivityMs > end {
			end = root.ActivityMs
		}
		for _, c := range t.calls {
			if c.row != nil && c.row.ended > end {
				end = c.row.ended
			}
		}
		h.T1 = &end
	}
	cls := classOf(cfg)
	h.Agent = map[string]any{"name": traceAgentName(s.engine, cls), "provider": traceProvider(s.engine), "engine": s.engine,
		"class": cfg.Class, "model": firstNonEmpty(cfg.Pick, cfg.Models.General, cfg.Model)}
	tot := map[string]any{"calls": len(t.calls), "attempts": 0, "in": 0, "out": 0, "cached": nil, "reasoning": 0, "cost": nil,
		"ms": 0, "tools": 0, "compactions": 0, "steps": 0, "parts": 0, "partBytes": 0}
	var attempts, in, out, reasoning, ms int64
	var cached *int64
	seenModel := map[string]bool{}
	exact, recon := 0, 0
	for _, c := range t.calls {
		v := s.callView(t, c)
		attempts += int64(v.attempts)
		in += int64(v.usage.In)
		out += int64(v.usage.Out)
		reasoning += int64(v.usage.Reasoning)
		ms += v.ms
		if v.usage.Cached != nil {
			if cached == nil {
				cached = new(int64)
			}
			*cached += int64(*v.usage.Cached)
		}
		if v.model != "" && !seenModel[v.model] {
			seenModel[v.model] = true
			h.Models = append(h.Models, v.model)
		}
		if c.row != nil && !c.row.evicted {
			exact++
		} else {
			recon++
		}
	}
	tot["attempts"], tot["in"], tot["out"], tot["reasoning"], tot["ms"] = attempts, in, out, reasoning, ms
	if cached != nil {
		tot["cached"] = *cached
	}
	sum := s.stepCounts(t) // counted, not built: head reads no message's text and no recipe
	tot["tools"], tot["compactions"], tot["steps"] = sum.tools, sum.compactions, sum.steps
	if t.hasTb {
		var n, b int64
		_ = s.db.q.QueryRow(`SELECT count(*), COALESCE(SUM(len),0) FROM trace_chunk WHERE root_id=?`, s.root).Scan(&n, &b)
		tot["parts"], tot["partBytes"] = n, b
	}
	h.Totals = tot
	switch {
	case exact > 0:
		h.Truth = "exact"
	case recon > 0:
		h.Truth = "reconstructed"
	default:
		h.Truth = "unknown"
	}
	h.Caps["exact"] = exact > 0
	h.Caps["body"] = len(t.calls) > 0
	if recon > 0 {
		h.Notes = append(h.Notes, traceDrift{Code: "calls.missing", Text: fmt.Sprintf("%d of its calls were made before their requests were kept: they are reconstructed, and the summariser's, titler's and judge's calls of that time left no record", recon)})
	}
	if sum.window != nil {
		h.Window = sum.window
	}
	for _, r := range t.runs {
		if len(h.Runs) >= traceLimits.Runs {
			h.Cut = true
			break
		}
		h.Runs = append(h.Runs, s.runView(t, r))
	}
	return h, nil
}

func traceAgentName(engine string, cls agentClass) string {
	switch engine {
	case "xbin":
		return "xbin Agent"
	case "ws":
		return "Workspace agent"
	}
	if cls.Name != "" {
		return cls.Name
	}
	return "Agent"
}

func traceProvider(engine string) string {
	if engine == "xbin" {
		return "xbin"
	}
	return "agtt"
}

// rev grows whenever anything in the trajectory changed: the calls' change
// order, the journal's and the transcript's ids, the runs' last touch.
func (s *traceSource) rev(t *traceTraj) int64 {
	ids := make([]any, 0, len(t.runs))
	var upd int64
	for _, r := range t.runs {
		ids = append(ids, r.ID)
		upd += r.Updated
	}
	in := `(?` + strings.Repeat(",?", len(ids)-1) + `)`
	var st, msg, trc sql.NullInt64
	_ = s.db.q.QueryRow(`SELECT MAX(id) FROM steps WHERE run_id IN `+in, ids...).Scan(&st)
	_ = s.db.q.QueryRow(`SELECT MAX(id), COUNT(*) FROM messages WHERE run_id IN `+in, ids...).Scan(&msg, new(int64))
	if t.hasTb {
		_ = s.db.q.QueryRow(`SELECT MAX(upd) FROM trace_req WHERE root_id=?`, s.root).Scan(&trc)
	}
	return 1 + st.Int64 + msg.Int64 + trc.Int64 + upd
}

func (s *traceSource) runView(t *traceTraj, r *Run) map[string]any {
	cfg, _ := s.db.runConfig(r.ID)
	v := map[string]any{"id": strconv.FormatInt(r.ID, 10), "parent": "", "depth": r.Depth, "class": cfg.Class, "title": r.Title,
		"origin": r.Origin, "status": traceRunStatus(r.Status), "outcome": r.Outcome, "link": nil, "spawnedBy": "",
		"calls": 0, "first": 0, "last": 0}
	if f := t.forks[r.ID]; f != nil {
		v["fork"] = strconv.FormatInt(f.Run, 10)
	}
	if r.ParentID != 0 {
		v["parent"] = strconv.FormatInt(r.ParentID, 10)
		var mode, state, label, call string
		var delivered bool
		if s.db.q.QueryRow(`SELECT mode, state, label, tool_call_id, delivered FROM links WHERE child_id=? LIMIT 1`, r.ID).Scan(&mode, &state, &label, &call, &delivered) == nil {
			if delivered && (state == linkDone || state == linkError) { // its answer reached its parent (else a finding says it never did: detect/sub-run.js)
				state = "delivered"
			}
			v["link"] = map[string]any{"mode": mode, "state": state, "label": label}
			if v["spawnedBy"] = call; call == "" {
				v["spawnedBy"] = s.spawnCall(r) // a background start: the link answers no call
			}
		}
	}
	var n, first, last int64
	for _, c := range t.calls {
		if traceCallRun(c) != r.ID {
			continue
		}
		n++
		if first == 0 {
			first = c.n
		}
		last = c.n
	}
	v["calls"], v["first"], v["last"] = n, first, last
	return v
}

// traceCallRun is the run a call was made for.
func traceCallRun(c *traceCallRec) int64 {
	if c.row != nil {
		return c.row.run
	}
	return c.step.RunID
}

// traceModeOn: this process serves traces only (tile_trace.go).
var traceModeOn atomic.Bool

// hexB is b in lower-case hex (a hash as the protocol writes it).
func hexB(b []byte) string { return hex.EncodeToString(b) }
