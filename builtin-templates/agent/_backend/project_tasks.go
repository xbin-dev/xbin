// project_tasks.go — a project's tasks (API-projects.md §Projects and tasks): making
// one (its conversation — a run with origin project, Config.Project set,
// the project's sharing copied — its number, branch, ports, its start in
// the queue and its workspace's first job), what a task looks like
// (TaskView: the derived board column, state and whom it waits for), and
// the actions on it (cancel, close, retry, refresh, cleanup).
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// projErr is a refusal a project route answers: {error, refusal?, …extra}.
type projErr struct {
	code    int
	msg     string
	refusal string
	extra   map[string]any
}

func (e *projErr) Error() string { return e.msg }

func perr(code int, format string, args ...any) *projErr {
	return &projErr{code: code, msg: fmt.Sprintf(format, args...)}
}

// refusalBarred, refusalLimit, refusalBusy, refusalDirty,
// refusalSandboxShared: the agent's own refusals on project routes (API-projects.md §Projects and tasks).
const (
	refusalBarred = "barred"
	refusalLimit  = "limit"
	refusalBusy   = "busy"
	refusalDirty  = "dirty"
	// a done task's workspace was cleaned up: it can't work again — the
	// answer's followUp is a new task's form (D272, project_settle_act.go)
	refusalCleaned = "cleaned"

	refusalSandboxShared = "sandbox-shared"
)

// --- making a task ------------------------------------------------------------------------

// taskClassFor checks the class a task of p would run in, for w: it exists,
// w may use it, it never has internal reach (409 class-internal: every task
// reads scm text, and the coordinator that steers it is in the web lane),
// and it may work in p's sandbox.
func taskClassFor(w who, p *Project, name string) (agentClass, error) {
	st := currentClasses()
	cls, ok := st.find(strings.TrimSpace(name))
	switch {
	case !ok:
		return cls, perr(400, "class: no class %q (GET /classes lists them)", name)
	case cls.has(tsInternal):
		return cls, &projErr{code: 409, refusal: refusalClassInternal, msg: fmt.Sprintf(
			"the %s class has internal reach: a project's tasks read text from the scm provider (issues, reviews, CI logs) and never run with internal reach", orStr(cls.Name, cls.ID))}
	case !cls.usableBy(w):
		return cls, perr(403, "the %s class is for the agent's managers", orStr(cls.Name, cls.ID))
	case !cls.has(tsSandbox):
		return cls, perr(403, "the %s class has no sandbox toolset: a task works in the project's sandbox", orStr(cls.Name, cls.ID))
	}
	if p != nil && p.SandboxRef != "" {
		if provider, _, ok := splitSandboxRef(p.SandboxRef); ok && !cls.allowsManager(provider) {
			return cls, perr(403, "the %s class doesn't allow sandboxes from %s, where this project works", orStr(cls.Name, cls.ID), provider)
		}
	}
	return cls, nil
}

// lastHarness is the coding agent w last started a conversation with ("":
// none) — policy.engine auto's pick.
func (d *DB) lastHarness(w who) string {
	if w.kind != whoUser {
		return ""
	}
	var raw string
	if d.q.QueryRow(`SELECT config FROM runs WHERE owner=? AND engine='harness' AND parent_id=0 ORDER BY id DESC LIMIT 1`, w.user).Scan(&raw) != nil {
		return ""
	}
	if c := parseConfig(raw); c.Harness != nil {
		return c.Harness.Provider
	}
	return ""
}

// taskEngine picks who answers a new task: a coding agent where one may
// run (not at the global instance, the class allows it, the sandbox's image
// has it), else the built-in agent. A coding agent asked for by name that
// can't run is refused (409 barred); policy.engine's pick falls back.
func taskEngine(ctx context.Context, w who, p *Project, pol ProjectPolicy, cls agentClass, s TaskSpec) (*harnessReq, error) {
	req, named := (*harnessReq)(nil), s.Agent != nil
	switch {
	case named:
		req = &harnessReq{Provider: s.Agent.Provider, Mode: s.Agent.Mode}
	case pol.Engine == "builtin":
		return nil, nil
	case pol.Engine == "harness" && pol.Harness != "":
		req = &harnessReq{Provider: pol.Harness}
	case pol.Engine == "auto" || pol.Engine == "harness":
		prov := orStr(pol.Harness, projAg().db.lastHarness(w))
		if prov == "" {
			return nil, nil
		}
		req = &harnessReq{Provider: prov}
	default:
		return nil, nil
	}
	fail := func(code int, msg string) (*harnessReq, error) {
		if named {
			return nil, &projErr{code: code, refusal: refusalBarred, msg: msg}
		}
		return nil, nil
	}
	if why := harnessBarred(nil); why != "" {
		return fail(409, why)
	}
	if !cls.allowsHarness(req.Provider) {
		return fail(409, fmt.Sprintf("the %s class doesn't allow the coding agent %s", orStr(cls.Name, cls.ID), req.Provider))
	}
	if _, err := harnessClass(ctx, w, req, cls.ID, "", ""); err != nil {
		if e, ok := err.(*errClass); ok {
			return fail(e.code, e.msg)
		}
		return fail(409, err.Error())
	}
	if p.SandboxRef != "" {
		if provider, id, ok := splitSandboxRef(p.SandboxRef); ok {
			if m, ok := boundManager(provider); ok {
				cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
				defer cancel()
				if h, err := managerHello(cctx, m); err == nil && h.advertises() {
					if box, err := (&sbxConn{M: m, User: sbxUserOf(binderWho(p.Owner))}).Get(cctx, id); err == nil &&
						!hasStr(h.imageHarnesses(box.Image.ID), req.Provider) {
						return fail(409, fmt.Sprintf("the project's sandbox (%s) has no %s", box.Name, req.Provider))
					}
				}
			}
		}
	}
	return req, nil
}

// createTask makes a task of p for w: its conversation (held: its start goes
// through the queue), its row, its start, its first workspace job. In one
// transaction; the pump and the worker run after it.
func (ag *Agent) createTask(ctx context.Context, w who, p *Project, s TaskSpec) (*ProjectTask, *Run, error) {
	switch {
	case p.Kind == projTeam:
		return nil, nil, perr(409, "a team project's definition has no tasks: work on it from your own space (its membership)")
	case p.State != projActive:
		return nil, nil, perr(409, "this project is %s: it takes no new tasks", p.State)
	case strings.TrimSpace(s.Text) == "" && s.Issue == nil:
		return nil, nil, perr(400, "need {text}, the task's brief (or an issue)")
	case s.Size != "" && s.Size != sizeSmall && s.Size != sizeBig:
		return nil, nil, perr(400, "size: small or big")
	case len(s.Text) > 64<<10:
		return nil, nil, perr(400, "text: at most 64 KiB")
	case !validPick(s.Model):
		return nil, nil, perr(400, "model: a model id from GET /models (up to 200 characters)")
	case s.Deliver != "" && s.Deliver != deliverPR && s.Deliver != deliverAnswer:
		return nil, nil, perr(400, "deliver: pr (a pull request) or answer (its answer, no pull request)")
	}
	pol := policyOf(p.Policy)
	repos, err := ag.db.projectRepos(p.ID)
	if err != nil {
		return nil, nil, err
	}
	var use []string
	if len(s.Repos) == 0 {
		for _, r := range repos {
			if r.State != "removing" {
				use = append(use, r.Slug)
			}
		}
	} else {
		for _, slug := range s.Repos {
			ok := false
			for _, r := range repos {
				ok = ok || (r.Slug == slug && r.State != "removing")
			}
			if !ok {
				return nil, nil, perr(400, "repos: %q isn't one of this project's repos", slug)
			}
			if !hasStr(use, slug) {
				use = append(use, slug)
			}
		}
	}
	var issue *scmIssue
	if s.Issue != nil {
		r, ok := ag.db.repoNamed(p.ID, s.Issue.Repo)
		if !ok || s.Issue.Number <= 0 {
			return nil, nil, perr(400, "issue.repo: %q isn't one of this project's repos", s.Issue.Repo)
		}
		s.Issue.Repo = r.Repo
		if issue, err = projectIssue(ctx, p, r.Repo, s.Issue.Number); err != nil {
			return nil, nil, err
		}
		s.Issue.Title, s.Issue.URL = clip(projRedact(issue.Title), 200), issue.URL
		if len(s.Repos) == 0 {
			use = []string{r.Slug}
		}
	}
	cls, err := taskClassFor(w, p, orStr(s.Class, pol.TaskClass))
	if err != nil {
		return nil, nil, err
	}
	hreq, err := taskEngine(ctx, w, p, pol, cls, s)
	if err != nil {
		return nil, nil, err
	}
	// a coordinator's limits: counted here, and again in the insert's
	// transaction (which serializes writers), so two creates at once can't
	// both pass
	if err := coordLimits(ag.db, p.ID, pol, s.From); err != nil {
		return nil, nil, err
	}
	title := strings.TrimSpace(s.Title)
	if title == "" && s.Issue != nil {
		title = s.Issue.Title
	}
	if title == "" {
		title = firstLine(s.Text)
	}
	title = taskTitleOf(orStr(title, "task"))
	cfg := parseConfig(ag.db.getSetting("config"))
	cfg.setClass(cls, false)
	if hreq == nil && s.Model != "" {
		cfg.Pick = s.Model
	}
	var k *ProjectTask
	var runID int64
	err = ag.db.Tx(func(t *DB) error {
		if err := coordLimits(t, p.ID, pol, s.From); err != nil {
			return err
		}
		var n int64
		if err := t.q.QueryRow(`SELECT COALESCE(MAX(n), 0) + 1 FROM project_tasks WHERE project_id=?`, p.ID).Scan(&n); err != nil {
			return err
		}
		slug := orStr(slugOf(title, 32), "task")
		k = &ProjectTask{ProjectID: p.ID, N: n, Title: title, Slug: slug, Size: orStr(s.Size, sizeSmall),
			Branch: p.branchPrefix(pol) + "/" + fmt.Sprintf("%d-%s", n, slug), Issue: s.Issue, Repos: use,
			SandboxRef: p.SandboxRef, PortsBase: portsOf(pol, n).Base, WS: wsPending, Phase: phaseOpen,
			TurnBy: srcHuman, FromRun: s.From, CreatedBy: w.tag(), CreatedMs: nowMs(), UpdatedMs: nowMs(), Deliver: orStr(s.Deliver, deliverPR)}
		if s.From != 0 {
			k.TurnBy = srcCoordinator
		}
		if p.Dir != "" {
			k.Dir = p.Dir + "/tasks/" + fmt.Sprintf("%d-%s", n, slug)
		}
		rc := cfg
		rc.Project = &ProjectRef{ID: p.ID, Role: projRoleTask, N: n}
		if hreq != nil {
			rc.Engine = engineHarness
			rc.Harness = &HarnessConfig{Provider: hreq.Provider, Mode: hreq.Mode, Options: hreq.Options,
				Ref: k.SandboxRef, Cwd: k.cwd(), By: w.tag()}
		}
		var err error
		runID, err = ag.startRunTx(t, runOpts{Title: title, Cfg: rc, Hold: true, Stamp: runStamp{Owner: w.tag(),
			Visibility: p.Visibility, TeamRole: p.TeamRole, Origin: originProject, OriginID: p.ID, TitleSrc: "origin"}})
		if err != nil {
			return err
		}
		k.RunID = runID
		if err := t.writeTaskMembers(runID, p, t.projectMembers(p.ID), w.tag()); err != nil {
			return err
		}
		issueJSON := ""
		if s.Issue != nil {
			b, _ := json.Marshal(s.Issue)
			issueJSON = string(b)
		}
		reposJSON, _ := json.Marshal(use)
		if err := t.q.QueryRow(`INSERT INTO project_tasks (project_id, n, run_id, title, slug, size, branch, issue, repos,
			sandbox_ref, dir, ports_base, ws, phase, turn_by, from_run, created_by, created_ms, updated_ms, deliver)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
			p.ID, n, runID, k.Title, k.Slug, k.Size, k.Branch, issueJSON, string(reposJSON), k.SandboxRef, k.Dir,
			k.PortsBase, k.WS, k.Phase, k.TurnBy, k.FromRun, k.CreatedBy, k.CreatedMs, k.UpdatedMs, k.Deliver).Scan(&k.ID); err != nil {
			return err
		}
		k.PRs, k.CIFixes = json.RawMessage("[]"), json.RawMessage("{}")
		text := strings.TrimSpace(s.Text)
		if issue != nil {
			text = strings.TrimSpace(frameIssue(p.Host, issue) + "\n\n" + text)
		}
		src, sender := srcHuman, w.user
		if s.From != 0 {
			src, sender = srcCoordinator, ""
		}
		if _, err := queueTaskInput(t, taskInput{Project: p.ID, N: n, Kind: "start", Text: text, Source: src, Sender: sender}); err != nil {
			return err
		}
		if _, err := t.queueJob(p.ID, k.ID, "", pjPrepare, w.tag(), 0); err != nil {
			return err
		}
		addProjectEvent(t, p.ID, n, pevTaskCreated, map[string]any{"text": "created: " + title, "by": w.tag()}, false, "")
		t.touchProject(p.ID)
		onTaskChange(t, p, k, "created")
		if s.InTx != nil {
			return s.InTx(t, k)
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	run, err := ag.db.getRun(runID)
	return k, run, err
}

// taskTitleMax is the most a task's title holds, in characters.
const taskTitleMax = 80

// taskTitleOf is s as a task's title: one line, at most taskTitleMax
// characters, shortened at a word. It is its pull request's title too
// (prTitle), where a title cut inside a word reads as a typo.
func taskTitleOf(s string) string { return shortenAt(oneLineTitle(s), taskTitleMax) }

// shortenAt is s in at most n characters: s when it fits, else cut at the
// last space that keeps more than half of it (inside a word only when one
// word is that long), without the punctuation it then ends on, and "…".
func shortenAt(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	keep := max(n-1, 1) // the "…" is the n-th
	cut := keep
	for i := keep; i > keep/2; i-- {
		if unicode.IsSpace(r[i]) {
			cut = i
			break
		}
	}
	out := strings.TrimRightFunc(string(r[:cut]), func(c rune) bool {
		return unicode.IsSpace(c) || strings.ContainsRune(",;:-–—(/", c)
	})
	return orStr(out, string(r[:keep])) + "…"
}

// cwd is where a task works: its checkout for a one-repo task, else its
// task directory (each repo's AGENTS.md / CLAUDE.md at the root).
func (k *ProjectTask) cwd() string {
	if k.Dir == "" {
		return ""
	}
	if len(k.Repos) == 1 {
		return k.Dir + "/" + k.Repos[0]
	}
	return k.Dir
}

// projectIssue reads an issue of p's through the project's identity.
func projectIssue(ctx context.Context, p *Project, repo string, n int) (*scmIssue, error) {
	api, err := scmFor(p.SCM)
	if err != nil {
		return nil, err
	}
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	return api.Issue(cctx, repo, n, false, projectAs(p))
}

// projectAs is the identity a project acts as at its provider: policy.as,
// else the person in a person's partition, else the bot (API-projects.md §Projects and tasks).
func projectAs(p *Project) string {
	if as := policyOf(p.Policy).As; as != "" {
		return as
	}
	if userMode() && (p.Kind == projPersonal || p.Kind == projMembership) {
		return scmAsPerson
	}
	return scmAsBot
}

// --- what a task looks like --------------------------------------------------------------

// statusAgentLogin is no run's status: taskRunStatus's word for a run
// parked on its coding agent's sign-in (waiting_input, pending kind login)
// — what tells taskDerived that apart from a question.
const statusAgentLogin = "waiting_login"

// taskRunStatus is a task run's status as taskDerived takes it, from the
// run's status and pending state.
func taskRunStatus(status, pending string) string {
	if status == statusWaiting && strings.Contains(pending, `"login"`) && parsePending(pending).Kind == "login" {
		return statusAgentLogin
	}
	return status
}

// taskDerived is the board column, the task state and whom it waits for,
// from its row, its run's status (taskRunStatus), its CI and whether input
// waits in the queue.
func taskDerived(k *ProjectTask, status string, ci *CISummary, queued bool) (col, state, waiting string) {
	switch k.Phase {
	case phaseDeleted:
		return colDone, taskDeleted, ""
	case phaseMerged:
		return colDone, taskMerged, ""
	case phaseClosed:
		return colDone, taskClosed, ""
	case phaseDone:
		return colDone, taskDone, ""
	}
	switch k.WS {
	case wsPending, wsQueued:
		if queued && (status == statusIdle || status == "") {
			return colQueued, taskQueued, "slot"
		}
		return colQueued, taskQueued, ""
	case wsPreparing:
		return colWorking, taskPreparing, "" // its workspace is being made: the task is under way, not waiting for a slot
	case wsSignin:
		return colNeedsYou, taskSignin, "signin"
	case wsFailed:
		return colNeedsYou, taskFailed, "you"
	case wsBlocked:
		return colNeedsYou, taskBlocked, "you"
	}
	switch status {
	case statusAgentLogin:
		return colNeedsYou, taskAgentSignin, "signin"
	case statusWaiting:
		return colNeedsYou, taskNeedsYou, "you"
	case statusRunning, statusQueued, statusBlocked, statusAwait, statusSleep:
		return colWorking, taskWorking, ""
	case statusCanceled:
		return colDone, taskCancelled, ""
	case statusError:
		return colNeedsYou, taskFailed, "you"
	}
	if k.Phase == phasePR {
		checks := "none"
		if ci != nil && ci.State != ciNone {
			checks = ci.State // the CI watch's summary, once it knows something
		} else { // no watch, or one with nothing read yet: the PR's checks as E last read them
			for _, pr := range k.taskPRs() {
				if pr.State == "open" && pr.Checks != "" {
					checks = pr.Checks
				}
			}
		}
		switch checks {
		case "failure":
			return colPR, taskCIFailed, "you"
		case "pending":
			return colPR, taskCI, "ci"
		case "success": // ready: a person reviews and merges it (Needs you lists it: ciPassedNeeds)
			return colPR, taskCIPassed, "review"
		}
		return colPR, taskAwaitingReview, "review"
	}
	if queued {
		return colQueued, taskQueued, "slot"
	}
	// at rest after its turn (D272, project_settle.go): blocked on something,
	// its coordinator settling it, the platform finishing its part first, or
	// a person's — handed to them, their own turn's answer, or a task from
	// before (its turn ended with its answer ready)
	if b := k.block(); b != nil {
		if b.On == blockPerson {
			return colNeedsYou, taskBlockedOn, "you"
		}
		return colWorking, taskBlockedOn, b.On
	}
	// its turn ended with its PR's checks running: it waits for them, not for
	// a person — but for one its coordinator handed to a person (settleYou)
	if k.Settle != settleYou && taskChecksPending(k, ci) {
		return colPR, taskCI, "ci"
	}
	switch k.Settle {
	case settleCoord:
		return colWorking, taskToSettle, "coordinator"
	case settleWait:
		return colWorking, taskWorking, ""
	}
	// ready, its run at rest, and no turn has ended yet (no settle, no answer):
	// its start is on its way to the run, not an answer waiting for a person
	if (status == statusIdle || status == "") && k.Settle == "" && strings.TrimSpace(k.Last) == "" {
		return colWorking, taskWorking, ""
	}
	return colNeedsYou, taskNeedsYou, "you"
}

// projTaskView is task k as the API shows it.
func (d *DB) projTaskView(p *Project, k *ProjectTask) TaskView {
	v := TaskView{Project: k.ProjectID, N: k.N, Run: k.RunID, Title: k.Title, Size: k.Size, Branch: k.Branch,
		Issue: k.Issue, Repos: k.Repos, WS: k.WS, Phase: k.Phase, SandboxRef: k.SandboxRef, Fork: k.ForkMade,
		Dir: k.Dir, Checkouts: d.checkouts(k.ID), PRs: k.taskPRs(), TurnBy: k.TurnBy, Error: k.Error, Last: k.Last,
		Deliver: orStr(k.Deliver, deliverPR), Settle: k.settleView(), Blocked: k.block(), Change: k.changeView(),
		CreatedBy: k.CreatedBy, CreatedMs: k.CreatedMs, UpdatedMs: k.UpdatedMs}
	if v.Repos == nil {
		v.Repos = []string{}
	}
	if p != nil && k.PortsBase > 0 {
		v.Ports = &TaskPorts{Base: k.PortsBase, Span: policyOf(p.Policy).Ports.Span}
	}
	status := ""
	if k.RunID != 0 {
		if run, err := d.getRun(k.RunID); err == nil {
			v.RunStatus, status = run.Status, taskRunStatus(run.Status, run.Pending)
			v.wait, v.Now = d.taskWaitOf(run), run.nowSaid()
			if run.Engine == engineHarness {
				v.Engine = engineHarness
				if cfg, err := d.runConfig(run.ID); err == nil && cfg.Harness != nil {
					v.Harness = cfg.Harness.Provider
				}
			}
		}
		v.CI = taskCISummary(k.RunID)
	}
	if js := d.jobsWhere(`WHERE task_id=? AND state IN ('queued','running','waiting') ORDER BY id LIMIT 1`, k.ID); len(js) > 0 {
		v.Step = orStr(js[0].Step, js[0].Kind)
	}
	v.Column, v.State, v.WaitingFor = taskDerived(k, status, v.CI, queueWaits(d.queuedInputs(k.ProjectID, k.N), k.N))
	return v
}

// taskParkFor is the park a task's run is in (nil: none), with the device
// code of a pending sign-in only for the person who must sign in — the
// project's owner, whose identity the project uses (never a stream event,
// never another viewer).
func taskParkFor(run *Run, p *Project, w who) *ProjectPark {
	ps := parsePending(run.Pending)
	if ps.Kind != pendKindProject || ps.Project == nil {
		return nil
	}
	pk := *ps.Project
	pk.Signin = nil
	if pk.WS == wsSignin && w.kind == whoUser && w.viewedBy == "" && w.user == p.Owner && run.Owner == w.user {
		pk.Signin = scmPendingSignin(w.user, p.SCM)
	}
	return &pk
}

// taskAnswer is GET /runs/{id}/task's answer: the TaskView, and the run's
// workspace park (park) when the gate holds it.
func (d *DB) taskAnswer(p *Project, k *ProjectTask, w who) map[string]any {
	b, _ := json.Marshal(d.projTaskView(p, k))
	var out map[string]any
	_ = json.Unmarshal(b, &out)
	if k.RunID != 0 {
		if run, err := d.getRun(k.RunID); err == nil {
			if pk := taskParkFor(run, p, w); pk != nil {
				out["park"] = pk
			}
		}
	}
	return out
}

// projectRunView (runViewHooks): a project run's answers carry project
// {id, name, n, role}; a task's also projectTask, and its park's sign-in for
// the person who must sign in.
func projectRunView(t *DB, w who, run *Run, v map[string]any) {
	ref := t.projectRefOf(run)
	if ref == nil {
		return
	}
	p, err := t.getProject(ref.ID)
	if err != nil {
		return
	}
	v["project"] = map[string]any{"id": p.ID, "name": p.Name, "n": ref.N, "role": ref.Role}
	if !ref.isTask() || run.ParentID != 0 {
		return
	}
	k := t.taskByRun(run.ID)
	if k == nil {
		return
	}
	v["projectTask"] = t.taskAnswer(p, k, w)
	if pk := taskParkFor(run, p, w); pk != nil && pk.Signin != nil {
		if sum, ok := v["run"].(map[string]any); ok {
			if ps, ok := sum["pendingState"].(pendingState); ok {
				ps.Project = pk
				sum["pendingState"] = ps
			}
		}
	}
}

// --- acting on a task -------------------------------------------------------------------------

// cancelTask stops a task's run and everything it started, and drops its
// queued inputs; its conversation, worktrees and branch stay.
func (ag *Agent) cancelTask(p *Project, k *ProjectTask, by who, reason string) error {
	return ag.db.Tx(func(t *DB) error {
		why := orStr(reason, "cancelled")
		if k.RunID != 0 {
			stopped := ag.cancelRuns(t, k.RunID, true, why)
			// its start (or a message) delivered but not yet taken — the
			// run's pass not come yet, as on a loaded machine — is dropped:
			// the run is cancelled with it, as the turn it would have
			// started is, never left idle as if nothing was asked. Its own
			// pass rests it cancelled (a cancel marked Rest), never this
			// transaction: a pass that read the start before this commit
			// goes on to park the run at the workspace gate, or to begin
			// the turn, and wrote over a status written here — the run
			// slept on, holding its slot (TestCancelWhileAPassParksTheStart)
			if !slices.Contains(stopped, k.RunID) && t.dropUntaken(k.RunID, 0) > 0 {
				if _, _, err := t.enqueue(k.RunID, inboxCancel, inboxBody{Reason: why, Rest: true}, ""); err != nil {
					return err
				}
				if ag.eng != nil {
					id := k.RunID
					t.AfterCommit(func() { ag.eng.Signal(id, errCancel) })
				}
			}
		}
		t.dropQueued(p.ID, k.N)
		t.dropUntaken(k.RunID, 0)
		addProjectEvent(t, p.ID, k.N, pevTaskCancel, map[string]any{"text": "cancelled" + orStr(": "+reason, ""), "by": by.tag()}, false, "")
		onTaskChange(t, p, k, "state")
		return nil
	})
}

// coordLimits refuses a coordinator's create (from != 0) over
// policy.maxOpenTasks or maxTaskCreatesPerDay.
func coordLimits(d *DB, pid int64, pol ProjectPolicy, from int64) error {
	if from == 0 {
		return nil
	}
	var open, today int
	_ = d.q.QueryRow(`SELECT count(*) FROM project_tasks WHERE project_id=? AND from_run<>0 AND phase IN ('open','pr')`, pid).Scan(&open)
	_ = d.q.QueryRow(`SELECT count(*) FROM project_tasks WHERE project_id=? AND from_run<>0 AND created_ms>?`,
		pid, nowMs()-24*3600*1000).Scan(&today)
	switch {
	case open >= pol.MaxOpenTasks:
		return &projErr{code: 429, refusal: refusalLimit, msg: fmt.Sprintf("this project has %d open tasks a coordinator made (policy.maxOpenTasks)", open)}
	case today >= pol.MaxCreatesDay:
		return &projErr{code: 429, refusal: refusalLimit, msg: fmt.Sprintf("coordinators made %d tasks in this project in the last 24 hours (policy.maxTaskCreatesPerDay)", today)}
	}
	return nil
}

// closeTask closes a task (phase closed): stops it, drops its queue, and
// with cleanup queues its workspace's cleanup; closePRs closes its open
// pull requests at the provider (best effort, as the project).
func (ag *Agent) closeTask(ctx context.Context, p *Project, k *ProjectTask, by who, o ActOpts) error {
	if o.ClosePRs {
		if api, err := scmFor(p.SCM); err == nil {
			for _, pr := range k.taskPRs() {
				if pr.State == "open" {
					cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
					closed := "closed"
					_, _ = api.PullPatch(cctx, pr.Number, scmPullPatch{Repo: pr.Repo, State: &closed, As: projectAs(p)})
					cancel()
				}
			}
		}
	}
	return ag.db.Tx(func(t *DB) error {
		if k.RunID != 0 {
			ag.cancelRuns(t, k.RunID, true, orStr(o.Reason, "the task was closed"))
		}
		t.dropQueued(p.ID, k.N)
		t.dropUntaken(k.RunID, 0)
		k.Phase = phaseClosed
		if err := t.setTask(k.ID, map[string]any{"phase": phaseClosed}); err != nil {
			return err
		}
		if o.Cleanup && k.WS != wsPending && k.WS != wsCleaned {
			if _, err := t.queueJob(p.ID, k.ID, "", pjCleanup, by.tag(), 0); err != nil {
				return err
			}
		}
		addProjectEvent(t, p.ID, k.N, pevClosed, map[string]any{"text": "closed", "by": by.tag()}, false, "")
		onTaskChange(t, p, k, "phase")
		return nil
	})
}

// retryTask queues a task's failed workspace jobs again (and the project's
// own failed ones it waits for).
func (ag *Agent) retryTask(p *Project, k *ProjectTask, by who) error {
	return ag.db.Tx(func(t *DB) error {
		n := 0
		for _, j := range t.jobsWhere(`WHERE project_id=? AND (task_id=? OR task_id=0) AND state='failed'
			AND id IN (SELECT MAX(id) FROM project_jobs WHERE project_id=? AND (task_id=? OR task_id=0) GROUP BY task_id, repo_slug, kind)`,
			p.ID, k.ID, p.ID, k.ID) {
			if t.liveJob(j.Project, j.Task, j.Repo, j.Kind) != nil {
				continue
			}
			if _, err := t.queueJob(j.Project, j.Task, j.Repo, j.Kind, by.tag(), 0); err != nil {
				return err
			}
			n++
		}
		if k.WS == wsFailed || k.WS == wsSignin {
			if _, err := t.queueJob(p.ID, k.ID, "", pjPrepare, by.tag(), 0); err != nil {
				return err
			}
			setWS(t, p, k, wsQueued, "")
		}
		if k.WS == wsBlocked {
			setWS(t, p, k, wsReady, "")
		}
		return nil
	})
}

// refreshTask: fresh credentials, a fetch of its repos, its pushed branch
// and PRs read again.
func (ag *Agent) refreshTask(p *Project, k *ProjectTask, by who) error {
	return ag.db.Tx(func(t *DB) error {
		if projectJobKinds[pjCreds] != nil {
			if _, err := t.queueJob(p.ID, k.ID, "", pjCreds, by.tag(), 0); err != nil {
				return err
			}
		}
		for _, slug := range k.Repos {
			if _, err := t.queueJob(p.ID, 0, slug, pjFetch, by.tag(), 0); err != nil {
				return err
			}
		}
		if k.WS == wsReady {
			_, err := t.queueJob(p.ID, k.ID, "", pjRefs, by.tag(), 0)
			return err
		}
		return nil
	})
}

// writeProjErr answers err: a projErr, a provider's refusal passed through
// (its status and payload), a sandbox manager's, or a 500.
func writeProjErr(w http.ResponseWriter, err error) {
	var pe *projErr
	var se *scmError
	var be *bindError
	var sbe *sbxError
	switch {
	case errors.As(err, &pe):
		body := map[string]any{"error": pe.msg}
		if pe.refusal != "" {
			body["refusal"] = pe.refusal
		}
		for k, v := range pe.extra {
			body[k] = v
		}
		xbin.WriteJSON(w, pe.code, body)
	case errors.As(err, &se):
		code := se.Status
		if code == 0 {
			code = 502
		}
		b, _ := json.Marshal(se)
		var body map[string]any
		_ = json.Unmarshal(b, &body)
		xbin.WriteJSON(w, code, body)
	case errors.As(err, &be), errors.As(err, &sbe):
		writeSbxErr(w, err)
	default:
		xbin.WriteError(w, 500, err.Error())
	}
}

// projectRunBarred answers 409 for a project's conversation (origin
// project) on a route that would share it apart from its project or take
// it to another home — publish, copy, hosting, a move, its own sharing,
// members or join links — and says whether it did. GET /runs/{id}/export stays.
func projectRunBarred(w http.ResponseWriter, root int64) bool {
	run, err := projAg().db.getRun(root)
	if err != nil || run.Origin != originProject {
		return false
	}
	name := "its project"
	if p, err := projAg().db.getProject(run.OriginID); err == nil {
		name = "project " + p.Name
	}
	xbin.WriteJSON(w, http.StatusConflict, map[string]any{"refusal": refusalBarred, "error": fmt.Sprintf(
		"this conversation is a task of %s: its sharing is the project's, and it stays in its project's space", name)})
	return true
}

// projectRunCap is l, a person's level on a run of project pid (rootACL.level),
// held to their level on the project: below a participant of it — removed,
// made a viewer, or the project no longer shared with them — they read its
// runs at most, a task they created (whose conversation they own) included.
// Talking to a task runs it in the project's workspace, bound with the
// project owner's authority, where whatever that sandbox holds is in reach.
func projectRunCap(pid int64, w who, l level) level {
	ag := projAg()
	if ag == nil || ag.db.projectLevel(w, pid) < lvParticipant {
		return min(l, lvViewer)
	}
	return l
}
