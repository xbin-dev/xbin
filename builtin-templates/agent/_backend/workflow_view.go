// workflow_view.go — a workflow as people see it (D411; API.md "Workflows"):
// one JSON for the template's page, the workspace agent's dock, the Agent tab
// (over ACP) and the app; the same in words, for who can't draw it; the route
// that reads it; and the stream event that carries it.
//
// It is built from what is written, never from a script's memory, in a few
// queries however many agents there are: the journal keeps what an agent
// that is through had done, so only those at work are looked up.
package main

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// workflowView is a workflow's state. The lists are never null.
type workflowView struct {
	ID          int64           `json:"id"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	State       string          `json:"state"` // running | done | failed | canceled
	Phases      []workflowPhase `json:"phases"`
	Log         []workflowLog   `json:"log"` // the last 50 lines
	Agents      int             `json:"agents"`
	Queued      int             `json:"queued"`
	Running     int             `json:"running"`
	Done        int             `json:"done"`
	Failed      int             `json:"failed"`
	Tokens      int64           `json:"tokens"`
	Budget      int64           `json:"budget"` // past it no agent starts; 0: no limit
	Warn        int64           `json:"warn"`   // past it the workflow is large, and goes on; 0: never said
	Started     int64           `json:"started"`
	Ended       int64           `json:"ended"`
	Result      string          `json:"result"` // at most 4 KiB
	Error       string          `json:"error"`

	Script string `json:"script,omitempty"` // the detail's alone (GET /runs/{id}/workflow)
	Args   string `json:"args,omitempty"`
}

type workflowPhase struct {
	Title  string          `json:"title"` // "" = before any phase()
	Detail string          `json:"detail"`
	Agents []workflowAgent `json:"agents"`
}

type workflowAgent struct {
	Run     int64  `json:"run"` // 0 while queued, and for a reused answer
	Label   string `json:"label"`
	State   string `json:"state"` // queued | running | waiting | done | failed | canceled | reused
	Fork    bool   `json:"fork"`
	Steps   int    `json:"steps"`
	Tokens  int64  `json:"tokens"`
	Last    string `json:"last"` // its last step, at most 120 characters
	Started int64  `json:"started"`
	Ended   int64  `json:"ended"`
	Answer  string `json:"answer,omitempty"` // the detail's alone, at most 2 KiB: a text, or a schema's answer as JSON
}

type workflowLog struct {
	At   int64  `json:"at"`
	Text string `json:"text"`
}

const (
	workflowAnswerShown = 2 << 10
	workflowResultShown = 4 << 10
)

// workflowViewOf is a workflow's view; detail adds its script, its args and
// its agents' answers.
func (d *DB) workflowViewOf(id int64, detail bool) (*workflowView, error) {
	w, err := d.workflow(id)
	if err != nil {
		return nil, err
	}
	run, err := d.getRun(id)
	if err != nil {
		return nil, err
	}
	answer := "''"
	if detail {
		// the journal has every answer as JSON; people read a text as the text
		answer = fmt.Sprintf(`substr(CASE WHEN substr(answer, 1, 1)='"' THEN json_extract(answer, '$') ELSE answer END, 1, %d)`, workflowAnswerShown+1)
	}
	calls, err := d.workflowCalls(id, answer)
	if err != nil {
		return nil, err
	}
	live := map[int64]*workflowStats{}
	if w.Ended == 0 {
		live = d.workflowLive(id, true)
	}
	v := &workflowView{ID: id, Name: w.Name, Description: w.Description, State: workflowState(run), Phases: []workflowPhase{},
		Log: orEmpty(w.Log), Agents: len(calls), Budget: w.Budget, Warn: w.Warn, Started: w.Started, Ended: w.Ended,
		Result: clip(run.Result, workflowResultShown), Error: w.Error}
	at := map[string]int{}
	phase := func(title, detail string) int {
		i, ok := at[title]
		if !ok {
			i = len(v.Phases)
			at[title] = i
			v.Phases = append(v.Phases, workflowPhase{Title: title, Detail: detail, Agents: []workflowAgent{}})
		}
		return i
	}
	if len(calls) > 0 && calls[0].Phase == "" {
		phase("", "") // what came before any phase()
	}
	for _, p := range w.Phases {
		phase(p.Title, p.Detail)
	}
	for _, c := range calls {
		a := workflowAgent{Run: c.Child, Label: c.Label, State: c.State, Fork: c.Fork, Steps: c.Steps, Tokens: c.Tokens,
			Last: c.Last, Started: c.Started, Ended: c.Ended, Answer: clip(c.Answer, workflowAnswerShown)}
		if s := live[c.Child]; s != nil && c.Child != 0 {
			a.Steps, a.Tokens, a.Last = s.Steps, s.Tokens, s.Last
			if s.Status == statusWaiting {
				a.State = "waiting"
			}
		}
		if detail && a.Answer == "" && c.Why != "" {
			a.Answer = clip(c.Why, workflowAnswerShown)
		}
		switch a.State {
		case callQueued:
			v.Queued++
		case callRunning, "waiting":
			v.Running++
		case callDone, callReused:
			v.Done++
		case callRefused: // never started
			a.State = callCanceled
			v.Failed++
		default:
			v.Failed++
		}
		v.Tokens += a.Tokens
		i := phase(c.Phase, "")
		v.Phases[i].Agents = append(v.Phases[i].Agents, a)
	}
	if detail {
		v.Script, v.Args = w.Script, w.Args
	}
	return v, nil
}

// workflowState is a workflow's run as a view says it.
func workflowState(run *Run) string {
	switch run.Status {
	case statusDone:
		return "done"
	case statusError:
		return "failed"
	case statusCanceled:
		return "canceled"
	}
	return "running"
}

// workflowWords is a view as a short plain text: how it stands, each phase
// with what is going on in it, and the log's last line.
func workflowWords(v *workflowView) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %s, %s", v.Name, v.State, workflowCounts(v))
	switch {
	case v.Tokens > 0 && v.Budget > 0:
		fmt.Fprintf(&b, ", %s of %s tokens", shortCount(v.Tokens), shortCount(v.Budget))
	case v.Tokens > 0:
		fmt.Fprintf(&b, ", %s tokens", shortCount(v.Tokens))
	}
	if v.Warn > 0 && v.Tokens >= v.Warn {
		fmt.Fprintf(&b, ", a large workflow (past %s)", shortCount(v.Warn))
	}
	for _, p := range v.Phases {
		if len(p.Agents) == 0 {
			continue
		}
		through, names := 0, []string{}
		for _, a := range p.Agents {
			switch a.State {
			case callQueued:
			case callRunning, "waiting":
				names = append(names, a.Label)
			default:
				through++
			}
		}
		fmt.Fprintf(&b, "\n%s: %d of %d through", orStr(p.Title, "Agents"), through, len(p.Agents))
		if len(names) > 6 {
			names = append(names[:6], fmt.Sprintf("and %d more", len(names)-6))
		}
		if len(names) > 0 {
			b.WriteString("; at work: " + strings.Join(names, ", "))
		}
	}
	if n := len(v.Log); n > 0 {
		b.WriteString("\n" + v.Log[n-1].Text)
	}
	if v.Error != "" {
		b.WriteString("\n" + v.Error)
	}
	return b.String()
}

func workflowCounts(v *workflowView) string {
	parts := []string{}
	for _, c := range []struct {
		n    int
		what string
	}{{v.Done, "done"}, {v.Running, "running"}, {v.Queued, "queued"}, {v.Failed, "failed"}} {
		if c.n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", c.n, c.what))
		}
	}
	agents := fmt.Sprintf("%d agents", v.Agents)
	if v.Agents == 1 {
		agents = "1 agent"
	}
	if len(parts) == 0 {
		return agents
	}
	return agents + " (" + strings.Join(parts, ", ") + ")"
}

// workflowNode is what the tree says of a workflow's run: its name and how
// many of its agents stand where.
func (d *DB) workflowNode(id int64) map[string]any {
	v, err := d.workflowViewOf(id, false)
	if err != nil {
		return nil
	}
	return map[string]any{"name": v.Name, "state": v.State, "agents": v.Agents, "queued": v.Queued, "running": v.Running, "done": v.Done, "failed": v.Failed}
}

// workflowDigest is subagent_status of a workflow.
func (d *DB) workflowDigest(run *Run) string {
	v, err := d.workflowViewOf(run.ID, false)
	if err != nil {
		return fmt.Sprintf("#%d %s: %s", run.ID, run.Title, workflowState(run))
	}
	return fmt.Sprintf("#%d workflow %s", run.ID, strings.ReplaceAll(workflowWords(v), "\n", "\n  "))
}

func shortCount(n int64) string {
	switch {
	case n >= 1_000_000:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/1e6), ".0") + "M"
	case n >= 1000:
		return fmt.Sprintf("%dk", n/1000)
	}
	return fmt.Sprint(n)
}

// --- the route ---------------------------------------------------------------------

const workflowRoute = "GET /runs/{id}/workflow"

func init() {
	routeTables = append(routeTables, func() []routeDef { return []routeDef{{workflowRoute, needViewer, handleWorkflow}} })
	wsMay[workflowRoute] = true // the workspace agent's dock
	hostedHandlers[workflowRoute] = func(w http.ResponseWriter, r *http.Request) { workflowWith(w, r, teamView().db) }
}

func handleWorkflow(w http.ResponseWriter, r *http.Request) { workflowWith(w, r, agent.db) }

func workflowWith(w http.ResponseWriter, r *http.Request, d *DB) {
	v, err := d.workflowViewOf(pathID(r), true)
	if err != nil {
		xbin.WriteError(w, http.StatusNotFound, "no such workflow")
		return
	}
	xbin.WriteJSON(w, 200, v)
}

// --- the event ---------------------------------------------------------------------

// evWorkflow is a workflow's view on the stream: {run, view}.
const evWorkflow = "workflow"

// workflowEventGap is the shortest time between two views of one workflow
// (a var: tests).
var workflowEventGap = 500 * time.Millisecond

// workflowSet is what an engine holds of its workflows: the ones open here,
// and what the stream was last told of each that works.
type workflowSet struct {
	mu    sync.Mutex
	open  map[int64]*workflowLoop
	uses  int64
	feeds map[int64]*workflowFeed
}

type workflowFeed struct {
	root int64
	sent time.Time
	wait *time.Timer // one view is owed, and sent when it fires
	// out is held while a view is read and sent: what is sent later was read
	// later, so none is ever followed by an older one.
	out sync.Mutex
}

// maxWorkflowVMs is how many VMs an engine keeps: one more puts the one
// longest unused away, which costs its script another run from its top.
const maxWorkflowVMs = 32

func (s *workflowSet) take(id int64) *workflowLoop {
	s.mu.Lock()
	defer s.mu.Unlock()
	w := s.open[id]
	if w != nil {
		s.uses++
		w.used, w.busy = s.uses, true
	}
	return w
}

func (s *workflowSet) add(id int64, w *workflowLoop) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.open == nil {
		s.open = map[int64]*workflowLoop{}
	}
	s.uses++
	w.used, w.busy = s.uses, true
	s.open[id] = w
	for len(s.open) > maxWorkflowVMs {
		var oldest int64
		for i, o := range s.open {
			if !o.busy && (oldest == 0 || o.used < s.open[oldest].used) {
				oldest = i
			}
		}
		if oldest == 0 {
			return
		}
		delete(s.open, oldest)
	}
}

func (s *workflowSet) release(id int64) {
	s.mu.Lock()
	if w := s.open[id]; w != nil {
		w.busy = false
	}
	s.mu.Unlock()
}

func (s *workflowSet) close(id int64) {
	s.mu.Lock()
	delete(s.open, id)
	s.mu.Unlock()
}

// forget is close for a run that is gone: no view of it is owed either.
func (s *workflowSet) forget(id int64) {
	s.mu.Lock()
	delete(s.open, id)
	delete(s.feeds, id)
	s.mu.Unlock()
}

// emitWorkflow says a workflow changed, once the change is committed.
func (e *Engine) emitWorkflow(t *DB, root, id int64) {
	t.AfterCommit(func() { e.workflowMoved(root, id, true) })
}

// followWorkflow is run r's event passed on to the workflow it is an agent
// of: its steps, tokens and last call are in the view.
func (e *Engine) followWorkflow(r *Run) { e.workflowMoved(rootOf(r), r.ParentID, false) }

// workflowMoved sends a workflow's view now, or when workflowEventGap has
// passed since the last; its end at once, always. told: it is known to be a
// workflow; else only one that was sent before is.
func (e *Engine) workflowMoved(root, id int64, told bool) {
	over := told && resting(e.db.runStatus(id))
	e.wf.mu.Lock()
	f := e.wf.feeds[id]
	switch {
	case f == nil && !told:
		e.wf.mu.Unlock()
		return
	case f == nil:
		if e.wf.feeds == nil {
			e.wf.feeds = map[int64]*workflowFeed{}
		}
		f = &workflowFeed{root: root}
		e.wf.feeds[id] = f
	}
	wait := workflowEventGap - time.Since(f.sent)
	switch {
	case over:
		if f.wait != nil {
			f.wait.Stop()
		}
		delete(e.wf.feeds, id)
	case f.wait != nil:
		e.wf.mu.Unlock()
		return // one is owed: it will say this too
	case wait > 0:
		f.wait = time.AfterFunc(wait, func() {
			f.out.Lock()
			defer f.out.Unlock()
			e.wf.mu.Lock()
			mine := e.wf.feeds[id] == f
			f.wait, f.sent = nil, time.Now()
			e.wf.mu.Unlock()
			if mine && !e.isClosing() {
				e.publishWorkflow(root, id)
			}
		})
		e.wf.mu.Unlock()
		return
	default:
		f.sent = time.Now()
	}
	e.wf.mu.Unlock()
	f.out.Lock()
	defer f.out.Unlock()
	e.publishWorkflow(root, id)
}

func (e *Engine) publishWorkflow(root, id int64) {
	if ev := e.workflowEvent(root, id); ev != nil {
		e.hub.publish(ev)
	}
}

// workflowEvent is a workflow's view as an event. While it works, a newer
// one takes the place of one not read yet and none is kept for a client that
// was away (streamWith sends it the present one); its last is an event as
// any other.
func (e *Engine) workflowEvent(root, id int64) *Event {
	v, err := e.db.workflowViewOf(id, false)
	if err != nil {
		return nil
	}
	ev := &Event{Type: evWorkflow, Run: id, Root: root, Data: map[string]any{"run": id, "view": v}}
	if v.State == "running" {
		ev.key = fmt.Sprintf("workflow:%d", id)
	}
	return ev
}

// workflowsNow are root's working workflows as they stand: what a client
// that just connected is told first.
func (e *Engine) workflowsNow(root int64) []*Event {
	var out []*Event
	for _, id := range scanIDs(e.db.q.Query(`SELECT id FROM runs WHERE root_id=? AND engine='workflow' AND status='awaiting'`, root)) {
		if ev := e.workflowEvent(root, id); ev != nil {
			ev.Seq = e.hub.now()
			out = append(out, ev)
		}
	}
	return out
}

// runStatus is a run's status ("" = no such run).
func (d *DB) runStatus(id int64) string {
	var s string
	_ = d.q.QueryRow(`SELECT status FROM runs WHERE id=?`, id).Scan(&s)
	return s
}

// answersWithin is v with its agents' answers cut so that they are at most
// about max bytes together.
func (v *workflowView) answersWithin(max int) *workflowView {
	n := 0
	for _, p := range v.Phases {
		for _, a := range p.Agents {
			if a.Answer != "" {
				n++
			}
		}
	}
	if n == 0 {
		return v
	}
	each := max / n
	for i := range v.Phases {
		for j := range v.Phases[i].Agents {
			a := &v.Phases[i].Agents[j]
			a.Answer = clip(a.Answer, each)
		}
	}
	return v
}
