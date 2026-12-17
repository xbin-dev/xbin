// tile_analyses.go — the analyses xbind ran of a tile session, kept by the
// session's own program (D356, stage B; docs/protocol/trace.md §analyses):
// xbind runs an analysis of an xbin Agent session in a hidden session of
// its own (tile_analyst.go), checks what it wrote, and hands the result to
// THIS program — the session's live process, or its trace mode for an
// ended one — which keeps it where the session's trace is kept: the
// session's database in its person's home, stage A's tables
// (trace_analysis, run_id 0: no run of this engine wrote it). Nothing of
// the person's is read or written as xbind.
//
// The trace extension's methods (client → agent, params plus sessionId):
//
//	_xbin/trace/keep      {analysis}        → {}   keep one (replacing it; past analysisKept the oldest go)
//	_xbin/trace/analyses  {from?, limit?}   → AnalysesPage (no offer: starting one is xbind's)
//	_xbin/trace/analysis  {id}              → Analysis
//
// Said in initialize's _meta.trace.analyses (1).
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// tileAnalysesV is _meta.trace.analyses: this program keeps xbind's
// analyses.
const tileAnalysesV = 1

// tileAnalysisMax bounds one analysis as kept (bytes of JSON): agenttrace's
// MaxAnalysis, the same for both kinds of session.
const tileAnalysisMax = 4 << 20

// tileAnalysesMethod reports the analyses' methods of the trace extension.
func tileAnalysesMethod(read string) bool {
	return read == "keep" || read == "analyses" || read == "analysis"
}

// tileAnalysisDoc is an Analysis as xbind hands it (and the budget it had).
type tileAnalysisDoc struct {
	ID       string          `json:"id"`
	Kind     string          `json:"kind"`
	Status   string          `json:"status"`
	Target   json.RawMessage `json:"target"`
	Question string          `json:"question"`
	Model    string          `json:"model"`
	By       string          `json:"by"`
	At       int64           `json:"at"`
	Ms       int64           `json:"ms"`
	Error    string          `json:"error"`
	Used     *analysisBudget `json:"used"`
	Overview json.RawMessage `json:"overview"`
	Answer   json.RawMessage `json:"answer"`
	Rounds   int             `json:"rounds"`
	Rejected json.RawMessage `json:"rejected"`
	Budget   *analysisBudget `json:"budget"`
}

// tileAnalyses answers one of the analyses' methods for session id: from
// its open database when this process holds it (writable), else from its
// file — read-only for a read, opened for this write alone for a keep.
func (s *tileServer) tileAnalyses(ctx context.Context, read string, params json.RawMessage) (json.RawMessage, *traceErr) {
	var p traceParams
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, traceRefuse("bad_request", "bad params: %v", err)
	}
	if ss := s.session(p.SessionID); ss != nil {
		return tileAnalysesOn(ss.db, ss.root, read, params)
	}
	return tileAnalysesFile(s.env.StateDir, p.SessionID, read, params)
}

// tileAnalysesFile is tileAnalyses on a session's file in the state folder
// (an ended session's: trace mode).
func tileAnalysesFile(dir, id, read string, params json.RawMessage) (json.RawMessage, *traceErr) {
	if !validTileSessionID(id) {
		return nil, traceRefuse("bad_request", "no session %q", id)
	}
	if dir == "" {
		return nil, traceRefuse("gone", "this agent has no home to read sessions from")
	}
	path := filepath.Join(dir, id+".db")
	if _, err := os.Stat(path); err != nil {
		return nil, traceRefuse("gone", "the session %s is no longer kept", id)
	}
	if read != "keep" {
		d, err := openTraceDB(path)
		if err != nil {
			return nil, traceRefuse("gone", "the session %s can't be read: %v", id, err)
		}
		root, _ := strconv.ParseInt(d.getSetting(setTileRoot), 10, 64)
		return tileAnalysesOn(d, root, read, params)
	}
	d, err := openKeepDB(path)
	if err != nil {
		return nil, traceRefuse("gone", "the session %s can't be written: %v", id, err)
	}
	defer d.sql.Close()
	root, _ := strconv.ParseInt(d.getSetting(setTileRoot), 10, 64)
	return tileAnalysesOn(d, root, read, params)
}

// openKeepDB opens a session's database to keep an analysis in it: no
// migration but the analyses' own tables (CREATE … IF NOT EXISTS), no
// engine lock — sqlite's own locking orders it against a process that has
// the session open.
func openKeepDB(path string) (*DB, error) {
	u := url.URL{Scheme: "file", Path: path, RawQuery: "_pragma=busy_timeout(5000)"}
	sq, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	sq.SetMaxOpenConns(1)
	if err := sq.Ping(); err != nil {
		sq.Close()
		return nil, err
	}
	return &DB{sql: sq, q: sq}, nil
}

// tileAnalysesOn is one of the methods on a session's database d, its
// conversation root.
func tileAnalysesOn(d *DB, root int64, read string, params json.RawMessage) (json.RawMessage, *traceErr) {
	if root == 0 {
		return nil, traceRefuse("not_found", "this session holds no conversation")
	}
	var out any
	switch read {
	case "keep":
		var p struct{ Analysis json.RawMessage }
		if terr := decodeReq(params, &p); terr != nil {
			return nil, terr
		}
		if terr := keepTileAnalysis(d, root, p.Analysis); terr != nil {
			return nil, terr
		}
		out = map[string]any{}
	case "analyses":
		var q struct{ From, Limit int }
		if terr := decodeReq(params, &q); terr != nil {
			return nil, terr
		}
		out = tileAnalysesPage(d, root, max(q.From, 0), q.Limit)
	case "analysis":
		var q struct{ ID string }
		if terr := decodeReq(params, &q); terr != nil {
			return nil, terr
		}
		a := tileAnalysisRow(d, root, q.ID)
		if a == nil {
			return nil, traceRefuse("not_found", "no such analysis of this session")
		}
		out = tileAnalysisWhole(a)
	default:
		return nil, traceRefuse("not_found", "no such method")
	}
	b, err := json.Marshal(out)
	if err != nil {
		return nil, traceRefuse("bad_request", "%v", err)
	}
	return b, nil
}

// keepTileAnalysis keeps doc (an ended analysis xbind checked) on root:
// its row replaced, the oldest past analysisKept removed.
func keepTileAnalysis(d *DB, root int64, raw json.RawMessage) *traceErr {
	if len(raw) == 0 || len(raw) > tileAnalysisMax {
		return traceRefuse("too_large", "an analysis is a JSON object of at most %d bytes", tileAnalysisMax)
	}
	var a tileAnalysisDoc
	if err := json.Unmarshal(raw, &a); err != nil {
		return traceRefuse("bad_request", "the analysis: %v", err)
	}
	switch {
	case !validAnalysisID(a.ID):
		return traceRefuse("bad_request", "the analysis's id")
	case a.Kind != "overview" && a.Kind != "why":
		return traceRefuse("bad_request", "kind: overview or why")
	case a.Status != "done" && a.Status != "error" && a.Status != "stopped":
		return traceRefuse("bad_request", "status: an ended analysis is kept (done, error, stopped)")
	}
	out := a.Answer
	if a.Kind == "overview" {
		out = a.Overview
	}
	if string(out) == "null" {
		out = nil
	}
	target, rejected := rawOr(a.Target, "{}"), rawOr(a.Rejected, "[]")
	used, budget := analysisBudget{}, analysisBudget{}
	if a.Used != nil {
		used = *a.Used
	}
	if a.Budget != nil {
		budget = *a.Budget
	}
	bg, _ := json.Marshal(budget)
	err := d.Tx(func(t *DB) error {
		if _, err := t.q.Exec(analysisSchema); err != nil {
			return err
		}
		if _, err := t.q.Exec(`INSERT OR REPLACE INTO trace_analysis (id, root_id, run_id, kind, status, target, question, model, by_user, created_ms, ended_ms,
			req_call, hints, nonce, budget, used_calls, used_tokens, progress, rounds, out, rejected, error)
			VALUES (?, ?, 0, ?, ?, ?, ?, ?, ?, ?, ?, 0, '[]', '', ?, ?, ?, '', ?, ?, ?, ?)`,
			a.ID, root, a.Kind, a.Status, string(target), clip(a.Question, 16000), clip(a.Model, 200), clip(a.By, 200), a.At, a.At+max(a.Ms, 0),
			string(bg), used.Calls, used.Tokens, a.Rounds, string(out), string(rejected), clip(a.Error, 2000)); err != nil {
			return err
		}
		_, err := t.q.Exec(`DELETE FROM trace_analysis WHERE root_id=? AND run_id=0 AND id NOT IN
			(SELECT id FROM trace_analysis WHERE root_id=? AND run_id=0 ORDER BY created_ms DESC, id DESC LIMIT ?)`, root, root, analysisKept)
		return err
	})
	if err != nil {
		return traceRefuse("bad_request", "keeping the analysis: %v", err)
	}
	return nil
}

func rawOr(r json.RawMessage, def string) json.RawMessage {
	if len(r) == 0 || string(r) == "null" {
		return json.RawMessage(def)
	}
	return r
}

// validAnalysisID: an analysis id as xbind makes them ([a-z0-9], 1 to 40).
func validAnalysisID(id string) bool {
	if id == "" || len(id) > 40 {
		return false
	}
	return strings.Trim(id, "abcdefghijklmnopqrstuvwxyz0123456789") == ""
}

// tileAnalysisRow is root's analysis id, nil none (or no analyses' table:
// a database from before them).
func tileAnalysisRow(d *DB, root int64, id string) *analysisRow {
	if !d.hasAnalyses() {
		return nil
	}
	a, err := scanAnalysis(d.q.QueryRow(`SELECT `+analysisCols+` FROM trace_analysis WHERE id=? AND root_id=?`, id, root))
	if err != nil {
		return nil
	}
	return a
}

// tileAnalysesPage is AnalysesPage: root's analyses, newest first.
func tileAnalysesPage(d *DB, root int64, from, limit int) map[string]any {
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	page := map[string]any{"from": from, "next": nil, "items": []map[string]any{}}
	if !d.hasAnalyses() {
		return page
	}
	rows, err := d.q.Query(`SELECT `+analysisCols+` FROM trace_analysis WHERE root_id=? ORDER BY created_ms DESC, id DESC LIMIT ? OFFSET ?`, root, limit+1, from)
	if err != nil {
		return page
	}
	var got []*analysisRow
	for rows.Next() {
		if a, err := scanAnalysis(rows); err == nil {
			got = append(got, a)
		}
	}
	rows.Close()
	items := []map[string]any{}
	for _, a := range got {
		if len(items) == limit {
			page["next"] = from + limit
			break
		}
		items = append(items, tileAnalysisSummary(a))
	}
	page["items"] = items
	return page
}

// tileAnalysisSummary is a kept analysis as the list shows it: ended (it
// was kept once it ended); its run ” when no run of this engine wrote it.
func tileAnalysisSummary(a *analysisRow) map[string]any {
	v := analysisSummaryOf(a, true)
	if a.Run == 0 {
		v["run"] = ""
	}
	return v
}

// tileAnalysisWhole is a kept analysis, whole.
func tileAnalysisWhole(a *analysisRow) map[string]any {
	v := tileAnalysisSummary(a)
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
