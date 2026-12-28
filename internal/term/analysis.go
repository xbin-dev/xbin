package term

// analysis.go — the analyses of a tile agent session (D356, stage B;
// docs/protocol/trace.md §analyses, docs/protocol/agents.md §The analysis
// session): "Summarise this trajectory" and "Ask why the agent did this"
// for a session of the Agent tab — xbin Agent's, or a coding agent's whose
// model requests the workspace's LLM connector kept.
//
// Who may: an analysis is read through the trace's own gate and no wider —
// SessionTrace for a live session, HistoryTrace for an ended one (the
// server's route gate before it): what the gate refuses, the analyses'
// reads refuse in its words. Starting one also needs the person as
// themselves (asThemselves: never view-as, never a session's or a tile's
// credential, never their workspace agent). The admission is made ONCE,
// at the start, with the asking person's own principal.
//
// The binding: the start holds the source the gate gave the person
// (tracewire.Source) for the analysis's lifetime — the only thing the
// analyst's tools read (analysistools.go). The tools are the door's,
// offered to the analysis's one hidden session alone, by the analysis id
// and the session id xbind put on it when it opened it (agenttools'
// Session.Analysis); no argument names a target, and no route the
// session's credentials could call reaches it (it holds none: no tile API,
// no xbind URL). When the analysis ends — written, stopped, failed, past
// its time limit or its ceiling, its person signed out, disabled or
// deleted, the vault sealed under it — the binding is dropped (the tools
// answer nothing from then on) and its hidden session is ended.
//
// The hidden session (analysissess.go) is xbin Agent's program in its
// analyst mode, in a sandbox of its own: no workspace, no home, network
// none but the LLM connector's door, metered to the asker. It is never a
// Session: no list, history, hold, notice or session limit sees it.
//
// Where results live (analysiskeep.go): an xbin Agent session's in its own
// database, written by its own program; a connector-captured session's
// sealed beside its capture (internal/agenttrace). xbind keeps a running or
// just-ended analysis in memory only.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/tracewire"
	sdkacp "github.com/xbin-dev/xbin/sdk/acp"
)

// The limits: stage A's (the agent template's trace_analyses.go) where
// they apply; analysisAll because each analysis here is a sandbox.
const (
	analysisPerPerson = 3  // running at once, one person's
	analysisPerTraj   = 2  // running at once on one session
	analysisAll       = 8  // running at once on this xbind
	analysisKept      = 20 // kept per session (agenttrace.AnalysesKept, the template's analysisKept)
	analysisHints     = 64 // findings handed to one (LIMITS.hints)
	analysisHintBytes = 64 << 10
	analysisQuestion  = 4000 // UTF-16 units (LIMITS.question)
	analysisModelsMax = 64
)

// analysisHardLimit ends an analysis that runs this long (tests shorten
// it); analysisEndedFor keeps an ended one in memory, for the reads,
// while it is kept.
var (
	analysisHardLimit = 15 * time.Minute
	analysisEndedFor  = 10 * time.Minute
)

// analysisBudget is what an analysis may spend, or has spent
// (AnalysisBudget). Windows are not offered here: the hidden session is one
// run (D356 stage B).
type analysisBudget struct {
	Calls   int   `json:"calls"`
	Tokens  int64 `json:"tokens"`
	Windows int   `json:"windows"`
}

// analysisBudgetFor is the ceiling of an analysis of kind over n calls: a
// why reads one request; an overview of a long session pages its index.
func analysisBudgetFor(kind string, n int) analysisBudget {
	switch {
	case kind == "why":
		return analysisBudget{Calls: 16, Tokens: 600_000}
	case n > 60:
		return analysisBudget{Calls: 30, Tokens: 1_200_000}
	}
	return analysisBudget{Calls: 20, Tokens: 800_000}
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

// analysisSum is an AnalysisSummary; analysisDoc an Analysis (and the
// budget it had, which the keepers keep beside it).
type analysisSum struct {
	ID       string          `json:"id"`
	Kind     string          `json:"kind"`
	Status   string          `json:"status"`
	Target   analysisTarget  `json:"target"`
	Question string          `json:"question"`
	Model    string          `json:"model"`
	By       string          `json:"by"`
	At       int64           `json:"at"`
	Ms       int64           `json:"ms"`
	Cost     *float64        `json:"cost"`
	Run      string          `json:"run"`
	Error    string          `json:"error"`
	Progress string          `json:"progress,omitempty"`
	Used     *analysisBudget `json:"used,omitempty"`
}

type analysisDoc struct {
	analysisSum
	Overview json.RawMessage    `json:"overview"`
	Answer   json.RawMessage    `json:"answer"`
	Rounds   int                `json:"rounds"`
	Rejected []sdkacp.TraceCite `json:"rejected"`
	Budget   *analysisBudget    `json:"budget,omitempty"`
}

// traceTarget is the trajectory an analysis is of, as its start's gate
// found it.
type traceTarget struct {
	past    bool   // a history entry (else a live session)
	id      string // the session's id: a live one's, its history entry's (the same id)
	home    string // whose: its person's home key
	tile    string
	others  []otherTile  // the session's tiles beside it: each one's orgs are asked which models may read it (several.go)
	xbin    bool         // xbin Agent's own trace (else the connector's capture)
	prog    traceProgram // xbin: the program that keeps it (the live session's, a trace reader's)
	capture string       // connector, ended: the capture's file
	model   string       // the session's own model (its head)
	calls   int          // its calls when the analysis began
	src     tracewire.Source
}

func (t traceTarget) key() string { return t.home + "\x00" + t.id }

// analysisRun is one analysis, running or just ended.
type analysisRun struct {
	id, kind string
	target   analysisTarget
	question string
	model    string
	by       string // the asker as the connector names them (a user id; "owner")
	at       int64
	reqCall  int
	nonce    string
	hints    json.RawMessage
	budget   analysisBudget
	of       traceTarget
	p        auth.Principal // the asker, as the start admitted them
	sid      string         // its hidden session's id

	emitMu sync.Mutex // one emit at a time

	mu       sync.Mutex
	src      tracewire.Source // the binding: nil once it ended
	status   string           // running | done | error | stopped
	progress string
	errText  string
	used     analysisBudget
	out      json.RawMessage
	rejected []sdkacp.TraceCite
	rounds   int
	draft    json.RawMessage // the first round's emit while its repair round is open
	ended    int64
	stopSess func() // ends its hidden session (nil until it started)
	done     chan struct{}
}

// analysisSet is the analyses running or just ended on this xbind.
type analysisSet struct {
	mu   sync.Mutex
	runs map[string]*analysisRun
}

func (s *analysisSet) get(id string) *analysisRun {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.runs[id]
}

// list is the analyses matching keep, ended ones past analysisEndedFor
// forgotten first.
func (s *analysisSet) list(keep func(*analysisRun) bool) []*analysisRun {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UnixMilli()
	var out []*analysisRun
	for id, a := range s.runs {
		a.mu.Lock()
		gone := a.status != "running" && now-a.ended > analysisEndedFor.Milliseconds()
		a.mu.Unlock()
		if gone {
			delete(s.runs, id)
			continue
		}
		if keep(a) {
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].at > out[j].at || out[i].at == out[j].at && out[i].id > out[j].id })
	return out
}

func (a *analysisRun) running() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.status == "running"
}

// source is the binding, nil once the analysis ended.
func (a *analysisRun) source() tracewire.Source {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.src
}

func (a *analysisRun) setProgress(line string) {
	a.mu.Lock()
	if a.status == "running" {
		a.progress = clipUnits(line, 200)
	}
	a.mu.Unlock()
}

func (a *analysisRun) emitName() string {
	if a.kind == "overview" {
		return "overview_emit"
	}
	return "answer_emit"
}

// doc is the analysis as it stands (whole: with what it wrote).
func (a *analysisRun) doc() analysisDoc {
	a.mu.Lock()
	defer a.mu.Unlock()
	ms := a.ended - a.at
	if a.status == "running" {
		ms = time.Now().UnixMilli() - a.at
	}
	used, budget := a.used, a.budget
	d := analysisDoc{analysisSum: analysisSum{ID: a.id, Kind: a.kind, Status: a.status, Target: a.target, Question: a.question, Model: a.model,
		By: a.by, At: a.at, Ms: max(ms, 0), Run: "", Error: a.errText, Used: &used}, Rounds: a.rounds, Rejected: a.rejected, Budget: &budget}
	if a.status == "running" {
		d.Progress = a.progress
	}
	if d.Rejected == nil {
		d.Rejected = []sdkacp.TraceCite{}
	}
	if len(a.out) > 0 {
		if a.kind == "overview" {
			d.Overview = a.out
		} else {
			d.Answer = a.out
		}
	}
	return d
}

// --- the gate ---------------------------------------------------------------------

// TraceAnalyses answers one of the analyses' reads — analyses, analysis,
// analyse, or stop — of live session id (past false) or of past session
// id in p's history scope h (past true; the route's own gate ran first),
// for p: the trace's gate first (SessionTrace, HistoryTrace), its refusal
// as it is.
func (m *Manager) TraceAnalyses(ctx context.Context, p auth.Principal, past bool, h HistoryScope, id, read string, req json.RawMessage) (json.RawMessage, *tracewire.Error) {
	tg, terr := m.analysisTarget(ctx, p, past, h, id)
	if terr != nil {
		return nil, terr
	}
	var out any
	switch read {
	case tracewire.ReadAnalyses:
		out, terr = m.analysesList(ctx, p, tg, req)
	case tracewire.ReadAnalysis:
		out, terr = m.analysisRead(ctx, tg, req)
	case tracewire.ReadAnalyse:
		out, terr = m.analysisStart(ctx, p, tg, req)
	case ReadStop:
		out, terr = m.analysisStop(ctx, p, tg, req)
	default:
		return nil, tracewire.Errorf(tracewire.NotFound, "no such read: "+read)
	}
	if terr != nil {
		return nil, terr
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return nil, &tracewire.Error{Message: err.Error()}
	}
	return raw, nil
}

// ReadStop is the analyses' stop (POST …/trace/analyses/<aid>/stop): not a
// read of the interface, but served beside them.
const ReadStop = "stop"

// analysisTarget is what the trace's gate gives p of a session: its source
// and what kind of trajectory it is — or the gate's refusal.
func (m *Manager) analysisTarget(ctx context.Context, p auth.Principal, past bool, h HistoryScope, id string) (traceTarget, *tracewire.Error) {
	var src tracewire.Source
	var terr *tracewire.Error
	if past {
		src, terr = m.HistoryTrace(p, h, id)
	} else {
		src, terr = m.SessionTrace(ctx, id, p)
	}
	if terr != nil {
		return traceTarget{}, terr
	}
	tg := traceTarget{past: past, id: id, home: HomeKey(p), src: src}
	switch s := src.(type) {
	case acpTrace:
		tg.xbin, tg.prog = true, s
		m.mu.Lock()
		if ss := m.sessions[id]; ss != nil {
			tg.tile, tg.others = m.tileOf(ss), m.setOf(ss).fresh()
		}
		m.mu.Unlock()
	case histTrace:
		tg.xbin, tg.prog = true, s
		tg.tile, tg.others = m.pastTiles(s.meta)
	default: // the connector's capture
		if past {
			hp, _, err := m.historyPath(h, id)
			if err != nil {
				return traceTarget{}, tracewire.Errorf(tracewire.NotFound, "no such past session")
			}
			tg.capture = m.tracePathOf(hp)
			if meta, _, err := m.historyMetaFrom(h, id); err == nil {
				tg.tile, tg.others = m.pastTiles(meta)
			}
		} else {
			m.mu.Lock()
			if ss := m.sessions[id]; ss != nil {
				tg.tile, tg.others = m.tileOf(ss), m.setOf(ss).fresh()
			}
			m.mu.Unlock()
		}
	}
	return tg, nil
}

// MayAnalyse says whether p — whom the trace's gate gave src — may start
// an analysis of it here: the person as themselves, a source of xbin
// Agent's or of the connector's that can keep one, and this xbind able to
// run one (Caps.analyse, which the routes set on head).
func (m *Manager) MayAnalyse(p auth.Principal, src tracewire.Source) bool {
	return asThemselves(p) && m.analystWhyNot() == "" && m.keeps(src) == ""
}

// keeps is why the analyses of src's trajectory can't be kept ("" they can).
func (m *Manager) keeps(src tracewire.Source) string {
	switch src.(type) {
	case acpTrace, histTrace:
		return "" // its program keeps them (its initialize said so; an older one refuses the keep, said then)
	case nil:
		return "nothing serves this session's model requests"
	}
	if _, ok := m.LLMCapture.(CaptureAnalyses); !ok {
		return "this xbind keeps no analyses of the connector's captures"
	}
	return ""
}

// analystWhyNot is why this xbind runs no analysis ("" it can).
func (m *Manager) analystWhyNot() string {
	switch {
	case !m.analystTools:
		return "this xbind's door has no analyst's tools"
	case m.BxPath == "":
		return "xbind found no bx binary at startup: no sandbox can be started"
	case m.Isolate && m.Rootfs == "":
		return "this xbind has no sandbox to run an analysis in"
	case m.LLM == nil:
		return "this workspace has no LLM connector: an analysis is a model's reading"
	}
	if w := m.XbinProgram.Where(); w.Why != "" {
		return "xbin Agent, which runs an analysis, isn't available: " + w.Why
	}
	return ""
}

// PatchCapsAnalyse is a head's answer with caps.analyse set to on — the one
// field of a relayed head that is xbind's own (whether this reader may
// start an analysis here).
func PatchCapsAnalyse(raw json.RawMessage, on bool) json.RawMessage {
	var h map[string]json.RawMessage
	if json.Unmarshal(raw, &h) != nil || h == nil {
		return raw
	}
	var caps map[string]json.RawMessage
	if json.Unmarshal(h["caps"], &caps) != nil || caps == nil {
		return raw
	}
	caps["analyse"] = json.RawMessage(fmt.Sprint(on))
	h["caps"], _ = json.Marshal(caps)
	out, err := json.Marshal(h)
	if err != nil {
		return raw
	}
	return out
}

// --- the reads --------------------------------------------------------------------

// analysesList is AnalysesPage: the running and just-ended ones of this
// session in memory, and those kept with it, newest first; the offer when p
// may start one.
func (m *Manager) analysesList(ctx context.Context, p auth.Principal, tg traceTarget, raw json.RawMessage) (any, *tracewire.Error) {
	var q struct{ From, Limit int }
	if len(raw) > 0 && json.Unmarshal(raw, &q) != nil {
		return nil, tracewire.Errorf(tracewire.BadRequest, "analyses: {from, limit}")
	}
	if q.Limit <= 0 || q.Limit > 100 {
		q.Limit = 100
	}
	q.From = max(q.From, 0)
	items := []analysisSum{}
	seen := map[string]bool{}
	for _, a := range m.analyses.list(func(a *analysisRun) bool { return a.of.key() == tg.key() }) {
		items = append(items, a.doc().analysisSum)
		seen[a.id] = true
	}
	kept, terr := m.keptAnalyses(ctx, tg)
	if terr != nil {
		return nil, terr
	}
	for _, s := range kept {
		if !seen[s.ID] {
			items = append(items, s)
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].At > items[j].At })
	page := map[string]any{"from": q.From, "next": nil}
	if q.From < len(items) {
		items = items[q.From:]
	} else {
		items = items[:0]
	}
	if len(items) > q.Limit {
		items, page["next"] = items[:q.Limit], q.From+q.Limit
	}
	page["items"] = items
	if asThemselves(p) && m.analystWhyNot() == "" && m.keeps(tg.src) == "" {
		if offer := m.analysisOffer(ctx, p, tg); offer != nil {
			page["offer"] = offer
		}
	}
	return page, nil
}

// analysisOffer is what p may start here (AnalysisOffer): the models the
// connector offers them on the session's tile, the session's own first.
func (m *Manager) analysisOffer(ctx context.Context, p auth.Principal, tg traceTarget) map[string]any {
	def, models := m.analysisModels(ctx, p, tg)
	if len(models) == 0 {
		return nil
	}
	n := m.targetCalls(ctx, &tg)
	return map[string]any{"models": models, "model": def, "overview": analysisBudgetFor("overview", n), "why": analysisBudgetFor("why", n),
		"running":   len(m.analyses.list(func(a *analysisRun) bool { return a.p.UserID == p.UserID && a.of.home == HomeKey(p) && a.running() })),
		"perPerson": analysisPerPerson, "perTrajectory": analysisPerTraj, "kept": analysisKept}
}

// analysisModels is the default model and the models an analysis may use:
// the connector's offer to p on the session's tile, the session's own model
// first when it is among them, else the connector's default.
func (m *Manager) analysisModels(ctx context.Context, p auth.Principal, tg traceTarget) (string, []string) {
	if m.LLM == nil {
		return "", nil
	}
	offer, ok := m.llmOffer(ctx, openOpts{userID: p.UserID, tile: tg.tile, others: tg.others}, tg.tile, KindAgent)
	if !ok || !offer.Agents {
		return "", nil
	}
	var models []string
	for _, mo := range offer.Models {
		if id := strings.TrimSpace(mo.ID); id != "" && !contains(models, id) && len(models) < analysisModelsMax {
			models = append(models, id)
		}
	}
	m.targetCalls(ctx, &tg)
	def := offer.Model
	if tg.model != "" && contains(models, tg.model) {
		def = tg.model
	}
	if def != "" && !contains(models, def) {
		models = append([]string{def}, models...)
	} else if def != "" {
		models = append([]string{def}, without(models, def)...)
	}
	return def, models
}

// targetCalls reads the session's head once: its calls and its model.
func (m *Manager) targetCalls(ctx context.Context, tg *traceTarget) int {
	if tg.calls > 0 || tg.src == nil {
		return tg.calls
	}
	raw, terr := tg.src.Read(ctx, tracewire.ReadHead, nil)
	if terr != nil {
		return 0
	}
	var h struct {
		Agent  struct{ Model string }
		Totals struct{ Calls int }
	}
	_ = json.Unmarshal(raw, &h)
	tg.calls, tg.model = h.Totals.Calls, h.Agent.Model
	return tg.calls
}

// analysisRead is one analysis, whole: a running or just-ended one from
// memory, else the kept one.
func (m *Manager) analysisRead(ctx context.Context, tg traceTarget, raw json.RawMessage) (any, *tracewire.Error) {
	var q struct{ ID string }
	if json.Unmarshal(raw, &q) != nil || q.ID == "" {
		return nil, tracewire.Errorf(tracewire.BadRequest, "analysis: {id}")
	}
	if a := m.analyses.get(q.ID); a != nil && a.of.key() == tg.key() {
		d := a.doc()
		d.Budget = nil // (kept beside it; not the contract's)
		return d, nil
	}
	return m.keptAnalysis(ctx, tg, q.ID)
}

// analysisStop stops a running analysis (its asker: the only reader of
// the session's analyses) → its AnalysisSummary as it stands.
func (m *Manager) analysisStop(ctx context.Context, p auth.Principal, tg traceTarget, raw json.RawMessage) (any, *tracewire.Error) {
	var q struct{ ID string }
	if json.Unmarshal(raw, &q) != nil || q.ID == "" {
		return nil, tracewire.Errorf(tracewire.BadRequest, "stop: the analysis's id")
	}
	a := m.analyses.get(q.ID)
	if a == nil || a.of.key() != tg.key() {
		d, terr := m.keptAnalysis(ctx, tg, q.ID) // an ended one: as it was kept
		if terr != nil {
			return nil, terr
		}
		return d.analysisSum, nil
	}
	if !asThemselves(p) {
		return nil, tracewire.Errorf(tracewire.Forbidden, "an analysis is stopped by the person who asked for it, as themselves")
	}
	m.endAnalysis(a, "stopped", "stopped by "+a.by)
	return a.doc().analysisSum, nil
}

// --- the start ----------------------------------------------------------------------

// analyseReq is the AnalyseReq a start reads.
type analyseReq struct {
	Kind     string            `json:"kind"`
	Target   analysisTarget    `json:"target"`
	Question string            `json:"question"`
	Model    string            `json:"model"`
	Findings []json.RawMessage `json:"findings"`
}

func (m *Manager) analysisStart(ctx context.Context, p auth.Principal, tg traceTarget, raw json.RawMessage) (any, *tracewire.Error) {
	switch {
	case !asThemselves(p):
		return nil, tracewire.Errorf(tracewire.Forbidden, "starting an analysis is the person's own act, signed in as themselves")
	case m.analystWhyNot() != "":
		return nil, tracewire.Errorf(tracewire.Unsupported, m.analystWhyNot())
	case m.keeps(tg.src) != "":
		return nil, tracewire.Errorf(tracewire.Unsupported, m.keeps(tg.src))
	}
	var q analyseReq
	if err := json.Unmarshal(raw, &q); err != nil {
		return nil, tracewire.Errorf(tracewire.BadRequest, "the analysis's request: "+err.Error())
	}
	n := m.targetCalls(ctx, &tg)
	a := &analysisRun{id: "b" + randHex(6), kind: q.Kind, target: q.Target, question: strings.TrimSpace(q.Question), by: llmUser(openOpts{userID: p.UserID}),
		at: time.Now().UnixMilli(), nonce: randHex(8), hints: json.RawMessage("[]"), of: tg, p: p, sid: randHex(8), status: "running", progress: "starting",
		done: make(chan struct{})}
	if terr := m.checkAnalyseReq(ctx, tg, a, &q, n); terr != nil {
		return nil, terr
	}
	if len(q.Findings) > 0 {
		a.hints, _ = json.Marshal(q.Findings)
	}
	def, models := m.analysisModels(ctx, p, tg)
	a.model = strings.TrimSpace(q.Model)
	if a.model == "" {
		a.model = def
	}
	if a.model == "" || !contains(models, a.model) {
		return nil, tracewire.Errorf(tracewire.BadRequest, fmt.Sprintf("model %q is not one the workspace's LLM connector offers you here (%s)", clipUnits(a.model, 80), strings.Join(models, ", ")))
	}
	a.budget = analysisBudgetFor(a.kind, rangeLen(a.target, n))
	a.src = tg.src                                            // the binding: held from here until the analysis ends
	m.analyses.list(func(*analysisRun) bool { return false }) // (forgets the ended ones past analysisEndedFor)
	m.analyses.mu.Lock()
	if m.analyses.runs == nil {
		m.analyses.runs = map[string]*analysisRun{}
	}
	mine, here, all := 0, 0, 0
	for _, o := range m.analyses.runs {
		if !o.running() {
			continue
		}
		all++
		if o.of.home == tg.home {
			mine++
		}
		if o.of.key() == tg.key() {
			here++
		}
	}
	switch {
	case mine >= analysisPerPerson:
		m.analyses.mu.Unlock()
		return nil, tracewire.Errorf(tracewire.TooLarge, fmt.Sprintf("%d of your analyses are running (at most %d at once): wait for one, or stop it", mine, analysisPerPerson))
	case here >= analysisPerTraj:
		m.analyses.mu.Unlock()
		return nil, tracewire.Errorf(tracewire.TooLarge, fmt.Sprintf("%d analyses of this session are running (at most %d at once): wait for one, or stop it", here, analysisPerTraj))
	case all >= analysisAll:
		m.analyses.mu.Unlock()
		return nil, tracewire.Errorf(tracewire.Unavailable, "this workspace is running as many analyses as it runs at once: try again in a minute")
	}
	m.analyses.runs[a.id] = a
	m.analyses.mu.Unlock()
	go m.runAnalysis(a)
	return map[string]any{"id": a.id, "status": "running", "budget": a.budget}, nil
}

// checkAnalyseReq holds a start to the contract (stage A's checks): its
// kind, target, question and hints; and finds the call a why's claims cite.
func (m *Manager) checkAnalyseReq(ctx context.Context, tg traceTarget, a *analysisRun, q *analyseReq, n int) *tracewire.Error {
	bad := func(msg string) *tracewire.Error { return tracewire.Errorf(tracewire.BadRequest, msg) }
	t := &a.target
	switch q.Kind {
	case "overview":
		switch {
		case t.Call != 0 || t.Tool != "" || t.Msg != "" || t.Part != "":
			return bad("an overview is about the whole trajectory ({}) or a range of calls")
		case n == 0:
			return bad("this session has no model calls to summarise")
		case t.Calls != nil && (t.Calls[0] < 1 || t.Calls[1] < t.Calls[0] || t.Calls[1] > n):
			return bad(fmt.Sprintf("calls: a range within 1..%d", n))
		}
	case "why":
		switch {
		case a.question == "":
			return bad("question: what the person wants to know")
		case len(utf16.Encode([]rune(a.question))) > analysisQuestion:
			return tracewire.Errorf(tracewire.TooLarge, fmt.Sprintf("question: at most %d characters", analysisQuestion))
		case t.Call == 0 && t.Tool == "" && t.Msg == "" && t.Part == "":
			return bad("target: a call, a tool call, a message or a part's range")
		case t.Call < 0 || t.Call > n:
			return tracewire.Errorf(tracewire.NotFound, fmt.Sprintf("no call %d in this session", t.Call))
		case t.Part != "" && (len(t.Part) != 64 || strings.Trim(strings.ToLower(t.Part), "0123456789abcdef") != ""):
			return bad("target.part: a SHA-256")
		case (t.Start == nil) != (t.End == nil) || t.Start != nil && (*t.Start < 0 || *t.End < *t.Start):
			return bad("target: start and end together, 0 ≤ start ≤ end")
		case len(t.Tool) > 200 || len(t.Msg) > 200:
			return bad("target: a tool call's or a message's id")
		}
		a.reqCall = t.Call
		if a.reqCall == 0 && t.Tool != "" {
			a.reqCall = toolCallOf(ctx, tg.src, t.Tool)
		}
		if a.reqCall == 0 && t.Part != "" {
			if out, terr := tg.src.Read(ctx, tracewire.ReadParts, json.RawMessage(`{"hashes":["`+strings.ToLower(t.Part)+`"],"limit":1}`)); terr == nil {
				var pa struct{ Parts []struct{ First int } }
				_ = json.Unmarshal(out, &pa)
				if len(pa.Parts) > 0 {
					a.reqCall = pa.Parts[0].First
				}
			}
		}
	default:
		return bad("kind: overview or why")
	}
	if len(q.Findings) > analysisHints {
		return tracewire.Errorf(tracewire.TooLarge, fmt.Sprintf("findings: at most %d", analysisHints))
	}
	if b, _ := json.Marshal(q.Findings); len(b) > analysisHintBytes {
		return tracewire.Errorf(tracewire.TooLarge, fmt.Sprintf("findings: at most %d bytes of JSON in all", analysisHintBytes))
	}
	return nil
}

// toolCallOf is the call whose answer asked for tool call id (0: not known).
func toolCallOf(ctx context.Context, src tracewire.Source, id string) int {
	for from, pages := 1, 0; pages < 50; pages++ {
		out, terr := src.Read(ctx, tracewire.ReadSteps, json.RawMessage(fmt.Sprintf(`{"from":%d,"limit":2000,"kinds":["tool"]}`, from)))
		if terr != nil {
			return 0
		}
		var pg struct {
			Next  *int
			Items []struct {
				ID   string
				Call int
			}
		}
		_ = json.Unmarshal(out, &pg)
		for _, it := range pg.Items {
			if it.ID == id {
				return it.Call
			}
		}
		if pg.Next == nil || *pg.Next <= from {
			return 0
		}
		from = *pg.Next
	}
	return 0
}

// rangeLen is how many calls an analysis of t reads.
func rangeLen(t analysisTarget, n int) int {
	if t.Calls != nil {
		return t.Calls[1] - t.Calls[0] + 1
	}
	return n
}

// --- the end ------------------------------------------------------------------------

// endAnalysis ends a running analysis — status done, error or stopped, why
// for the last two —, once: the binding goes at once (its tools answer
// nothing from now on), its hidden session is ended, and it is kept with
// its session.
func (m *Manager) endAnalysis(a *analysisRun, status, why string) {
	a.mu.Lock()
	if a.status != "running" {
		a.mu.Unlock()
		return
	}
	a.status, a.progress, a.ended, a.src = status, "", time.Now().UnixMilli(), nil
	if status != "done" {
		a.errText = clipUnits(why, 600)
	}
	stop := a.stopSess
	a.mu.Unlock()
	close(a.done)
	if stop != nil {
		go stop()
	}
	go m.keepAnalysis(a)
}

// EndPersonAnalyses ends every running analysis of userID's ("" the root
// token's) with why: they signed out everywhere, or their account was
// disabled or deleted (boot's OnUserSignedOut).
func (m *Manager) EndPersonAnalyses(userID, why string) int {
	n := 0
	for _, a := range m.analyses.list(func(a *analysisRun) bool { return a.p.UserID == userID && a.running() }) {
		m.endAnalysis(a, "error", why)
		n++
	}
	return n
}

// CloseAnalyses ends every running analysis and waits for their hidden
// sessions to be gone (xbind stopping; tests).
func (m *Manager) CloseAnalyses() {
	for _, a := range m.analyses.list(func(*analysisRun) bool { return true }) {
		m.endAnalysis(a, "error", "xbind stopped while the analysis ran")
		a.mu.Lock()
		stop := a.stopSess
		a.mu.Unlock()
		if stop != nil {
			stop() // (once: the end's own call is the same)
		}
	}
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// clipUnits is s cut to n UTF-16 units, never inside a character.
func clipUnits(s string, n int) string {
	u := utf16.Encode([]rune(s))
	if len(u) <= n {
		return s
	}
	if n > 0 && u[n-1] >= 0xd800 && u[n-1] < 0xdc00 {
		n--
	}
	return string(utf16.Decode(u[:n]))
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func without(l []string, s string) []string {
	out := make([]string, 0, len(l))
	for _, x := range l {
		if x != s {
			out = append(out, x)
		}
	}
	return out
}
