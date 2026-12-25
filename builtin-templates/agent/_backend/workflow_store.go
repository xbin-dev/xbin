// workflow_store.go — what a workflow keeps (D411): its row (script, args,
// what people see of it) and its journal, one row for each agent() call.
//
// The journal is what lets the script run again from its top after a
// restart: a call it makes is known by its number and its hash, so it is
// answered from its row, or waited for in the child its row names. A row
// gets its child in the transaction that makes the child, and its answer in
// the one that reads the child's link; `fed` is the place its answer had
// among the answers the script was given, so a second run is given them in
// the same order and asks the same things.
//
// The tables are migrate()'s, so team has them too (a hosted conversation's
// workflow, hosted_engine.go). An older binary ignores them, and leaves the
// run at rest: see workflowPark.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
)

const workflowSchemaSQL = `
CREATE TABLE IF NOT EXISTS workflows (
  run_id INTEGER PRIMARY KEY,
  name TEXT NOT NULL DEFAULT '',
  description TEXT NOT NULL DEFAULT '',
  phases TEXT NOT NULL DEFAULT '[]',
  script TEXT NOT NULL DEFAULT '',
  args TEXT NOT NULL DEFAULT '',
  call TEXT NOT NULL DEFAULT '',
  resumes INTEGER NOT NULL DEFAULT 0,
  budget INTEGER NOT NULL DEFAULT 0,
  warn INTEGER NOT NULL DEFAULT 0,
  large INTEGER NOT NULL DEFAULT 0,
  log TEXT NOT NULL DEFAULT '[]',
  logs INTEGER NOT NULL DEFAULT 0,
  busy INTEGER NOT NULL DEFAULT 0,
  error TEXT NOT NULL DEFAULT '',
  started INTEGER NOT NULL DEFAULT 0,
  ended INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS workflow_calls (
  workflow INTEGER NOT NULL,
  n INTEGER NOT NULL,
  hash TEXT NOT NULL DEFAULT '',
  label TEXT NOT NULL DEFAULT '',
  phase TEXT NOT NULL DEFAULT '',
  fork INTEGER NOT NULL DEFAULT 0,
  child INTEGER NOT NULL DEFAULT 0,
  state TEXT NOT NULL DEFAULT 'queued',
  answer TEXT NOT NULL DEFAULT '',
  why TEXT NOT NULL DEFAULT '',
  fed INTEGER NOT NULL DEFAULT 0,
  steps INTEGER NOT NULL DEFAULT 0,
  tokens INTEGER NOT NULL DEFAULT 0,
  last TEXT NOT NULL DEFAULT '',
  started INTEGER NOT NULL DEFAULT 0,
  ended INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (workflow, n)
);
CREATE INDEX IF NOT EXISTS idx_workflow_calls_child ON workflow_calls(child) WHERE child<>0;
`

// workflowCapSQL keeps an older binary's model loop off a workflow's run,
// as harnessTurnCapSQL does for a coding agent's: whatever wakes it there (a
// message, a Resume), its turn is at the step cap before its first model
// call. This binary never reads turn_steps of one.
var workflowCapSQL = strings.ReplaceAll(`
CREATE TRIGGER IF NOT EXISTS workflow_turn_cap_ins AFTER INSERT ON runs
  WHEN NEW.engine = 'workflow' AND NEW.turn_steps < CAP
  BEGIN UPDATE runs SET turn_steps = CAP WHERE id = NEW.id; END;
CREATE TRIGGER IF NOT EXISTS workflow_turn_cap_upd AFTER UPDATE OF status, engine, turn_steps ON runs
  WHEN NEW.engine = 'workflow' AND NEW.turn_steps < CAP
  BEGIN UPDATE runs SET turn_steps = CAP WHERE id = NEW.id; END;
`, "CAP", strconv.Itoa(harnessTurnCap))

func (d *DB) addWorkflowSchema() error {
	if _, err := d.q.Exec(workflowSchemaSQL); err != nil {
		return err
	}
	_, err := d.q.Exec(workflowCapSQL)
	return err
}

// addRunCached counts prompt tokens of a run's calls that came from the
// provider's cache (beside addRunCost).
func (d *DB) addRunCached(id int64, n int) {
	if n > 0 {
		_, _ = d.q.Exec(`UPDATE runs SET cached_tokens=cached_tokens+? WHERE id=?`, n, id)
	}
}

// workflowPark is what a working workflow's run is parked on: "deps", with a
// dependency on its own link (parkWorkflow), which runs as long as it does.
// This binary never reads it (workflowPass drives the run); an older one
// takes it for a sub-agent started after others and leaves it alone, whatever
// comes for it — its status is awaiting at every instant, so no crash and no
// downgrade finds it otherwise.
const workflowPark = `{"kind":"deps"}`

// parkWorkflow is a new workflow's run made to wait on its own link.
func (d *DB) parkWorkflow(run, link int64) error {
	_, err := d.q.Exec(`INSERT INTO link_deps (child_id, dep_link, dep_run) VALUES (?, ?, ?)`, run, link, run)
	return err
}

// Journal states. A call is over once ended is set.
const (
	callQueued   = "queued"
	callRunning  = "running"
	callDone     = "done"
	callFailed   = "failed"
	callCanceled = "canceled"
	callReused   = "reused"  // answered from the workflow it resumes
	callRefused  = "refused" // past the budget: never started
)

// workflowRow is a workflows row.
type workflowRow struct {
	Run                int64
	Name, Description  string
	Phases             []workflowPhaseRow
	Script, Args, Call string
	Resumes            int64
	Budget, Warn       int64 // tokens (D418): past Budget no agent starts, past Warn it is large; 0: neither
	Large              bool  // it was said that it is
	Log                []workflowLog
	Logs, Busy         int
	Error              string
	Started, Ended     int64
}

type workflowPhaseRow struct {
	Title  string `json:"title"`
	Detail string `json:"detail,omitempty"`
}

const workflowCols = `run_id, name, description, phases, script, args, call, resumes, budget, warn, large, log, logs, busy, error, started, ended`

func (d *DB) workflow(run int64) (*workflowRow, error) {
	w := &workflowRow{}
	var phases, log string
	err := d.q.QueryRow(`SELECT `+workflowCols+` FROM workflows WHERE run_id=?`, run).Scan(&w.Run, &w.Name, &w.Description, &phases,
		&w.Script, &w.Args, &w.Call, &w.Resumes, &w.Budget, &w.Warn, &w.Large, &log, &w.Logs, &w.Busy, &w.Error, &w.Started, &w.Ended)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(phases), &w.Phases)
	_ = json.Unmarshal([]byte(log), &w.Log)
	return w, nil
}

func (d *DB) addWorkflow(w *workflowRow) error {
	_, err := d.q.Exec(`INSERT INTO workflows (`+workflowCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, '[]', 0, 0, '', ?, 0)`,
		w.Run, w.Name, w.Description, mustJSON(orEmpty(w.Phases)), w.Script, w.Args, w.Call, w.Resumes, w.Budget, w.Warn, w.Started)
	return err
}

// workflowCallRow is a journal row.
type workflowCallRow struct {
	N              int
	Hash           string
	Label, Phase   string
	Fork           bool
	Child          int64
	State          string
	Answer, Why    string
	Fed, Steps     int
	Tokens         int64
	Last           string
	Started, Ended int64
}

// workflowCalls is a workflow's journal in order; answer is how the answer
// is read ("answer", or a clip of it).
func (d *DB) workflowCalls(run int64, answer string) ([]*workflowCallRow, error) {
	rows, err := d.q.Query(`SELECT n, hash, label, phase, fork, child, state, `+answer+`, why, fed, steps, tokens, last, started, ended
		FROM workflow_calls WHERE workflow=? ORDER BY n`, run)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*workflowCallRow
	for rows.Next() {
		c := &workflowCallRow{}
		if err := rows.Scan(&c.N, &c.Hash, &c.Label, &c.Phase, &c.Fork, &c.Child, &c.State, &c.Answer, &c.Why, &c.Fed,
			&c.Steps, &c.Tokens, &c.Last, &c.Started, &c.Ended); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// putWorkflowCall writes a journal row as it stands.
func (d *DB) putWorkflowCall(run int64, c *workflowCallRow) error {
	_, err := d.q.Exec(`INSERT OR REPLACE INTO workflow_calls
		(workflow, n, hash, label, phase, fork, child, state, answer, why, fed, steps, tokens, last, started, ended)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		run, c.N, c.Hash, c.Label, c.Phase, c.Fork, c.Child, c.State, c.Answer, c.Why, c.Fed, c.Steps, c.Tokens, c.Last, c.Started, c.Ended)
	return err
}

// workflowHash is a call's identity beside its number: all of it that
// changes what is answered. A label and a phase are for people.
func workflowHash(prompt string, o workflowOpts) string {
	h := sha256.New()
	_ = json.NewEncoder(h).Encode([]any{prompt, string(o.Schema), o.Fork, o.Model, o.Effort})
	return hex.EncodeToString(h.Sum(nil))
}

// workflowsRunning is how many workflows work in root's tree.
func (d *DB) workflowsRunning(root int64) int {
	var n int
	_ = d.q.QueryRow(`SELECT count(*) FROM runs WHERE root_id=? AND engine='workflow' AND status='awaiting'`, root).Scan(&n)
	return n
}

// workflowsReady: a workflow has a step to take with nobody's help — it was
// never begun, or every agent it waited for is through (resume_mode.go: a
// person's partition asks to be started only for such work). and narrows it
// (r is the workflow's run).
func (d *DB) workflowsReady(and string, args ...any) bool {
	var n int
	_ = d.q.QueryRow(`SELECT count(*) FROM runs r WHERE r.engine='workflow' AND r.status='awaiting'
		AND NOT EXISTS (SELECT 1 FROM links l WHERE l.parent_id=r.id AND l.state='running')`+and, args...).Scan(&n)
	return n > 0
}

// workflowStats is what one agent of a workflow has done.
type workflowStats struct {
	Status string
	Steps  int
	Tokens int64
	Last   string
}

// workflowLive is the stats of a workflow's agents that aren't over, by
// child: one query however many there are, and one more for their last step
// (last). Tokens are output and uncached input, of everything below the
// agent too.
func (d *DB) workflowLive(run int64, last bool) map[int64]*workflowStats {
	out := map[int64]*workflowStats{}
	rows, err := d.q.Query(`WITH RECURSIVE sub(top, id) AS (
		  SELECT child, child FROM workflow_calls WHERE workflow=?1 AND child<>0 AND ended=0
		  UNION ALL SELECT sub.top, r.id FROM runs r JOIN sub ON r.parent_id=sub.id
		) SELECT sub.top, MAX(CASE WHEN r.id=sub.top THEN r.status ELSE '' END), SUM(CASE WHEN r.id=sub.top THEN r.llm_calls ELSE 0 END),
		  SUM(r.completion_tokens + MAX(r.prompt_tokens - r.cached_tokens, 0))
		FROM sub JOIN runs r ON r.id=sub.id GROUP BY sub.top`, run)
	if err != nil {
		return out
	}
	for rows.Next() {
		var id int64
		s := &workflowStats{}
		if rows.Scan(&id, &s.Status, &s.Steps, &s.Tokens) == nil {
			out[id] = s
		}
	}
	rows.Close()
	if !last || len(out) == 0 {
		return out
	}
	rows, err = d.q.Query(`SELECT run_id, tool_calls, substr(content, 1, 400) FROM messages WHERE id IN (
		SELECT MAX(id) FROM messages WHERE role='assistant' AND run_id IN (
		  SELECT child FROM workflow_calls WHERE workflow=? AND child<>0 AND ended=0) GROUP BY run_id)`, run)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var calls, text string
		if rows.Scan(&id, &calls, &text) != nil || out[id] == nil {
			continue
		}
		var cs []toolCall
		if decodeCalls(calls, &cs) && len(cs) > 0 {
			text = callHeadline(cs[len(cs)-1])
		}
		out[id].Last = flatClip(text, 117) // 120 with the ellipsis
	}
	return out
}

// workflowSpent is what a workflow's agents have spent.
func (d *DB) workflowSpent(run int64) int64 {
	var n int64
	_ = d.q.QueryRow(`SELECT COALESCE(SUM(tokens), 0) FROM workflow_calls WHERE workflow=? AND ended<>0`, run).Scan(&n)
	for _, s := range d.workflowLive(run, false) {
		n += s.Tokens
	}
	return n
}
