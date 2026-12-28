// project_gate.go — the workspace gate and the other places the engine
// asks Projects something (API-projects.md §The workspace): projectGate in
// Engine.pass parks a task's turn until its workspace is ready (and while
// its credential is being renewed), and startFirst has a coding agent told
// its start, briefed, before anything else; a task's built-in run takes a
// subagent's place at the model-call gate; a project run's class never has
// internal reach (projectClamp, in classOf); and the environment a task's
// commands get (projectEnv). (A coordinator's project events are delivered
// at its step boundaries and wake it through the coordinator kit:
// coord_wake.go.)
//
// The gate reads the database only — never a provider or a sandbox. A
// coordinator is never gated.
package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// passInboxRead is a test's seam: Engine.pass has read run's inbox (rows),
// and the workspace gate is next.
var passInboxRead = func(run *Run, rows []*InboxRow) {}

// projectGate (Engine.pass, after the inbox is read, before a coding
// agent's pass): false parks the task's run — status sleeping while its
// workspace is prepared (or its credential renewed), waiting_input when a
// person must act (a sign-in, a failed workspace, cleanup refused) — with
// pendingState {kind: "project", project}, its inbox left unconsumed. A
// park ends here once the workspace is ready (run is updated in place).
// A cancel always passes — a cancel of a parked turn with the input it was
// parked with, a task's of a resting run with its input already dropped
// (cancelParked); so does a turn already in flight, with the
// interrupt or the adapter's stop that ends it. Where the gate holds the
// input back, no turn runs for those to end: they are taken here
// (takeStops) and the input still waits.
func (e *Engine) projectGate(run *Run, rows []*InboxRow) bool {
	if hostedID(run.ID) || !e.db.features {
		return true
	}
	input := false
	var stops []*InboxRow // interrupts, an adapter's stops
	for _, r := range rows {
		switch r.Kind {
		case inboxCancel:
			e.cancelParked(run, r)
			return true
		case inboxInterrupt, inboxHStop:
			stops = append(stops, r)
		case inboxUser, inboxHPrompt, inboxWake, inboxWatch, inboxApprove, inboxHAnswer:
			input = true
		}
	}
	ref := e.db.projectRefOf(run) // an older build's rewrite loses Config.Project: given back here
	if !ref.isTask() {
		return true
	}
	k := e.db.taskByRun(run.ID)
	if k == nil {
		return true
	}
	p, err := e.db.getProject(k.ProjectID)
	if err != nil {
		return true
	}
	ps := parsePending(run.Pending)
	ours := ps.Kind == pendKindProject
	want, creds, wiki := "", false, false
	switch k.WS {
	case wsPending, wsQueued, wsPreparing:
		want = statusSleep
	case wsSignin, wsFailed, wsBlocked:
		want = statusWaiting
	case wsReady:
		if p.State == projActive && p.Kind != projTeam && scmCredsDue(e.db, p, k) {
			want, creds = statusSleep, true
		} else if p.State == projActive && wikiSyncDue(e.db, p, k, run) { // a coding agent reads the wiki from files (project_wiki_sync.go)
			want, wiki = statusSleep, true
		}
	}
	if want == "" {
		if ours {
			e.unparkTask(run)
		}
		return true
	}
	if !ours && (active(run.Status) || !input) {
		return true // a turn in flight goes on (a stop reaches it); nothing here would start one
	}
	if len(stops) > 0 {
		e.takeStops(run, stops, input)
		if !input { // nothing waits for the workspace any more (a person's own start went back to them): the run rests
			e.unparkTask(run)
			return false
		}
		if cur, err := e.db.getRun(run.ID); err == nil { // (an adapter's stop may have ended a park)
			run, ps = cur, parsePending(cur.Pending)
			ours = ps.Kind == pendKindProject
		}
	}
	if p.State != projActive {
		e.shelveTask(run, p, k) // archived: no workspace work goes on, so no park waits for it
		return false
	}
	park := ProjectPark{Project: p.ID, N: k.N, WS: k.WS, Detail: k.Error}
	if js := e.db.jobsWhere(`WHERE task_id=? AND state IN ('queued','running','waiting') ORDER BY id LIMIT 1`, k.ID); len(js) > 0 {
		park.Step = orStr(js[0].Step, js[0].Kind)
	}
	if creds {
		park.Step = "renewing the credentials"
	}
	if wiki {
		park.Step = "writing the project wiki into its sandbox"
	}
	if ours && run.Status == want && ps.Project != nil && ps.Project.WS == park.WS && ps.Project.Detail == park.Detail {
		if wiki && e.db.liveJob(p.ID, k.ID, "", pjWikiSync) == nil {
			_ = e.fenced(func(t *DB) error { _, err := t.queueJob(p.ID, k.ID, "", pjWikiSync, "", 0); return err })
		}
		if creds && projectJobKinds[pjCreds] != nil && e.db.liveJob(p.ID, k.ID, "", pjCreds) == nil {
			// parked already, but nothing renews it (the last renewal ended and
			// it is still due): one more, or the turn would sleep for good — a
			// minute after the last at the soonest, never back to back
			after := time.Duration(0)
			if js := e.db.jobsWhere(`WHERE task_id=? AND kind=? AND state IN ('done','failed') ORDER BY id DESC LIMIT 1`, k.ID, pjCreds); len(js) > 0 {
				after = max(time.Minute-time.Duration(nowMs()-js[0].Updated)*time.Millisecond, 0)
			}
			_ = e.fenced(func(t *DB) error { _, err := t.queueJob(p.ID, k.ID, "", pjCreds, "", after); return err })
		}
		return false // parked already, as it stands
	}
	pend, _ := json.Marshal(pendingState{Kind: pendKindProject, Project: &park})
	result := ""
	if want == statusWaiting {
		result = parkWords(p, k)
	}
	_ = e.fenced(func(t *DB) error {
		if err := t.setStatus(run.ID, want, 0, result, string(pend)); err != nil {
			return err
		}
		if want == statusWaiting {
			t.AfterCommit(func() { e.ag.needsMoment(run.ID) }) // a sign-in, a refused cleanup: its people are told (needs_push.go)
		}
		if !ours {
			e.emitStep(t, rootOf(run), t.journal(run.ID, "note", map[string]string{"text": "waiting for the project's workspace: " + parkWords(p, k)}))
		}
		if creds && projectJobKinds[pjCreds] != nil {
			if _, err := t.queueJob(p.ID, k.ID, "", pjCreds, "", 0); err != nil {
				return err
			}
		}
		if wiki {
			if _, err := t.queueJob(p.ID, k.ID, "", pjWikiSync, "", 0); err != nil {
				return err
			}
		}
		e.emitRun(t, run.ID)
		return nil
	})
	return false
}

// takeStops (projectGate): interrupts and an adapter's stops that reached
// a run whose input the gate holds back — no turn runs for them to end.
// An interrupt is taken, with a note; an adapter's stop stops it
// (harnessStop). Neither lets the input through: what waits (input) still
// waits for the workspace, as others' messages stay queued for the next
// turn after an interrupt (D83) — a cancel drops it.
func (e *Engine) takeStops(run *Run, stops []*InboxRow, input bool) {
	var ints, ends []*InboxRow
	for _, r := range stops {
		if r.Kind == inboxHStop {
			ends = append(ends, r)
		} else {
			ints = append(ints, r)
		}
	}
	if len(ints) > 0 {
		e.consumeRows(ints)
		text := "stopped before its turn began: nothing ran, and nothing waits for it any more"
		if input {
			text = "stopped before its turn began: nothing ran — what was sent to it waits for its workspace (cancel the task to drop it)"
		}
		_ = e.fenced(func(t *DB) error {
			e.emitStep(t, rootOf(run), t.journal(run.ID, "note", map[string]string{"text": text}))
			return nil
		})
	}
	if len(ends) > 0 {
		e.harnessStop(e.base, run, ends)
	}
}

// startFirst (Engine.pass, once the gate let a task's pass through) is rows
// as a coding agent takes them until its task's start has reached it: the
// first thing it is told is its brief, then its task. The start is the
// pass's only prompt — whatever was sent to the task before it (a person's
// own message, one sent with interrupt to jump the queue) waits behind it
// — and it is given its brief here (harnessBrief, from the database as it
// is now: the workspace the gate just found ready). While the start still
// waits in the project's queue for a slot, no prompt goes: the pump runs,
// and a message waiting in the inbox holds the task a slot, so the start
// comes. The row keeps the task's words alone (BriefDue): composed past
// the gate, no copy of the start read before the workspace was ready
// reaches the agent, whatever made it ready (a bind, a sign-in that gave a
// bound workspace back) and however the start came. A start an older
// backend wrote has no mark: it is briefed unless it holds this task's
// brief already (briefedAlready).
func (e *Engine) startFirst(run *Run, rows []*InboxRow) []*InboxRow {
	if run.Engine != engineHarness || hostedID(run.ID) || !e.db.features || !slices.ContainsFunc(rows, harnessPromptRow) {
		return rows
	}
	k := e.db.taskByRun(run.ID)
	if k == nil {
		return rows
	}
	p, err := e.db.getProject(k.ProjectID)
	if err != nil {
		return rows
	}
	cid := startClientID(p.ID, k.N)
	i := slices.IndexFunc(rows, func(r *InboxRow) bool { return r.ClientID == cid })
	if i < 0 {
		if !slices.ContainsFunc(e.db.queuedInputs(p.ID, k.N), func(in taskInput) bool { return in.Kind == "start" }) {
			return rows // its start has reached it (or was dropped): nothing waits behind it
		}
		projectPump(p.ID)
		return slices.DeleteFunc(slices.Clone(rows), harnessPromptRow)
	}
	start := rows[i]
	if start.Body.BriefDue || !briefedAlready(p, k, start.Body.Text) {
		start.Body.Text, start.Body.BriefDue = harnessBrief(e.db, p, k, start.Body.Text), false
	}
	return slices.DeleteFunc(slices.Clone(rows), func(r *InboxRow) bool { return r != start && harnessPromptRow(r) })
}

// briefedAlready: text is a start an older backend briefed in its row (its
// bind's rewrite, its pump's at a ready workspace) — it opens with this
// task's own brief line, task number and project name in it, and holds the
// task's words under "# Your task". Such a backend's rows carry no mark,
// so their text is all there is: task text it left bare is taken for
// briefed only if a person wrote that line word for word. Every start
// written since carries BriefDue; the rule lapses with the starts written
// before the upgrade.
func briefedAlready(p *Project, k *ProjectTask, text string) bool {
	return strings.HasPrefix(text, briefOpening(p, k)) && strings.Contains(text, "\n\n# Your task\n")
}

// cancelParked: cancel reaches a run the gate holds parked. The turn it
// stops never began — what would have started it still waits in the inbox,
// where the gate left it — so that input goes with it, as a task's own
// cancel drops it (cancelTask). Left there, the run was canceled only until
// its next pass: the gate saw input on a resting task and parked it again,
// and the turn ran once the workspace was ready. Only what came before the
// cancel goes: a message sent after it is the run's next turn. A run that
// isn't parked here keeps its queued messages, as every cancel leaves them.
//
// A task's cancel that found its run resting, the input it hadn't taken
// dropped (inboxBody.Rest), rests it cancelled here when it still rests: no
// pass moved it since, its turn never began. (One a pass parked or began a
// turn on meanwhile is active, and is stopped as any cancel stops it.) The
// pass goes on with run as it is now: the engine's stop finds it resting,
// and takes the cancel.
func (e *Engine) cancelParked(run *Run, cancel *InboxRow) {
	if cancel.Body.Rest && resting(run.Status) {
		why := orStr(cancel.Body.Reason, "cancelled")
		err := e.fenced(func(t *DB) error {
			if err := t.setStatus(run.ID, statusCanceled, 0, why, ""); err != nil {
				return err
			}
			e.emitRun(t, run.ID)
			return nil
		})
		if err == nil {
			run.Status, run.Result, run.Pending, run.WakeAt = statusCanceled, why, "", 0
		}
		return
	}
	if parsePending(run.Pending).Kind != pendKindProject {
		return
	}
	_ = e.fenced(func(t *DB) error {
		t.dropUntaken(run.ID, cancel.ID)
		return nil
	})
}

// shelveTask: task k's turn would wait for a workspace an archived project
// doesn't prepare. Its inputs go back to the project's queue (the pump
// delivers them once the project is active again), a wake row is dropped,
// and the run rests — nothing of it keeps the engine (hasWork) or a
// person's partition (userWake) up. A message with files stays in the
// inbox (the queue holds text only; gateHeld leaves it out of both, and
// making the project active again pokes the run).
func (e *Engine) shelveTask(run *Run, p *Project, k *ProjectTask) {
	err := e.fenced(func(t *DB) error {
		moved := false
		// newest first, each ahead of the whole queue: they were delivered
		// before anything still in it, and keep their own order
		for _, row := range t.inboxRows(`WHERE run_id=? AND delivered_at=0 AND kind IN (?, ?, ?) ORDER BY id DESC`, run.ID, inboxUser, inboxHPrompt, inboxWake) {
			if row.Kind == inboxWake {
				_, _ = t.q.Exec(`DELETE FROM inbox WHERE id=?`, row.ID)
				continue
			}
			if len(row.Body.Files) > 0 {
				continue // (gateHeld: no work while the project isn't active)
			}
			moved = true
			kind, src := "input", orStr(row.Body.Source, srcHuman)
			if row.ClientID == startClientID(p.ID, k.N) {
				kind = "start"
			}
			text := row.Body.Text
			if src == srcCoordinator {
				text = strings.TrimPrefix(text, coordFrame)
			}
			if _, err := t.q.Exec(`INSERT INTO project_queue (id, project_id, n, kind, text, source, sender, created)
				VALUES ((SELECT MIN(id) - 1 FROM project_queue), ?, ?, ?, ?, ?, ?, ?)`,
				p.ID, k.N, kind, text, src, row.Body.Sender, nowMs()); err != nil {
				return err
			}
			if _, err := t.q.Exec(`DELETE FROM inbox WHERE id=?`, row.ID); err != nil {
				return err
			}
		}
		if !moved && run.Status == statusIdle && run.Pending == "" {
			return nil // shelved already (a pass over a message with files it kept)
		}
		if err := t.setStatus(run.ID, statusIdle, 0, "", ""); err != nil {
			return err
		}
		e.emitStep(t, rootOf(run), t.journal(run.ID, "note", map[string]string{"text": "the project is " + p.State + ": this task's input waits in its queue"}))
		e.emitInbox(t, run.ID, run.ID)
		e.emitRun(t, run.ID)
		return nil
	})
	if err == nil {
		run.Status, run.Pending, run.Result, run.WakeAt = statusIdle, "", "", 0
	}
}

// gateHeld (hasWork, userWake; inbox alias i): not a row of a task run
// the gate parked waiting for a person — a sign-in, a failed workspace, a
// refused cleanup — nor of one it shelved for an archived project (a
// message with files stays in its inbox, shelveTask). Its input waits for
// that person's act, or for the project to be active again (which pokes
// its tasks), each of which brings the process up by itself and whose job
// the worker's terms count; it is no work that keeps the engine or wakes a
// person's partition. The second term reads the feature tables, which a
// database without them (the team's) lacks.
func (d *DB) gateHeld() string {
	if !d.features {
		return gateHeldSQL
	}
	return gateHeldSQL + ` AND ` + shelvedSQL
}

const gateHeldSQL = `i.run_id NOT IN (SELECT id FROM runs WHERE status='waiting_input' AND origin='project'
	AND json_extract(CASE WHEN json_valid(pending) THEN pending ELSE '{}' END, '$.kind')='project')`

const shelvedSQL = `i.run_id NOT IN (SELECT k.run_id FROM project_tasks k JOIN projects p ON p.id=k.project_id
	WHERE p.state<>'active' AND k.ws<>'ready' AND k.run_id<>0)`

// pokeTasks (archiving project pid, or making it active again): every
// task run is poked — archived, the gate of one parked for its workspace,
// or with input waiting for it, shelves it; active again, what a shelved
// run kept in its inbox (a message with files) is taken up.
func (ag *Agent) pokeTasks(pid int64) {
	e := projEng()
	if e == nil {
		return
	}
	for _, id := range scanIDs(ag.db.q.Query(`SELECT run_id FROM project_tasks WHERE project_id=? AND run_id<>0`, pid)) {
		e.Poke(id)
	}
}

// unparkTask ends the gate's park: the run rests, its inbox still holds
// what starts the turn (the pass goes on with run as it is now).
func (e *Engine) unparkTask(run *Run) {
	err := e.fenced(func(t *DB) error {
		if err := t.setStatus(run.ID, statusIdle, 0, "", ""); err != nil {
			return err
		}
		e.emitRun(t, run.ID)
		return nil
	})
	if err == nil {
		run.Status, run.Pending, run.Result, run.WakeAt = statusIdle, "", "", 0
	}
}

// parkWords says why a task waits for its workspace, for people (/needs
// shows it as the run's result).
func parkWords(p *Project, k *ProjectTask) string {
	name := "#" + strconv.FormatInt(k.N, 10) + " " + k.Title
	switch k.WS {
	case wsSignin:
		return name + " needs you: sign in to " + orStr(p.Host, "the scm provider")
	case wsFailed:
		return name + " needs you: its workspace failed — " + orStr(k.Error, "see the project's status")
	case wsBlocked:
		return name + " needs you: its cleanup was refused (work that isn't pushed)"
	case wsReady:
		return name + ": renewing its credentials"
	}
	return name + ": its workspace is being prepared"
}

// needsReason is a parked run's /needs reason for the gate's park.
func needsReason(ps pendingState) string {
	if ps.Kind == pendKindProject {
		return "project"
	}
	return ""
}

// --- the engine's other questions ------------------------------------------------------------

// modelGateTop: a model call of run takes the top-level class at the
// model-call gate — never a built-in task's (it runs among many, as a
// subagent does), whose role comes from projectRefOf.
func (e *Engine) modelGateTop(run *Run) bool {
	return run.Depth == 0 && !e.db.projectRefOf(run).isTask()
}

// projectClamp is classOf's last word on a project run (Config.Project set:
// a task, a coordinator and their subagents): never internal reach nor MCP
// servers, whatever its lane — a class edited after the task started
// included.
func projectClamp(cfg Config, c agentClass) agentClass {
	if cfg.Project == nil {
		return c
	}
	c.Toolsets = without(c.Toolsets, tsInternal)
	c.MCP = classSet{}
	return c
}

// projectPromptFor is the # Project block of run's system prompt: a task's
// brief (projectPrompt), a coordinator's (its part's), "" otherwise.
func (ag *Agent) projectPromptFor(run *Run, cfg Config) string {
	if run == nil || run.Origin != originProject || hostedID(run.ID) {
		return ""
	}
	ref := ag.db.projectRefOf(run)
	if ref == nil {
		return ""
	}
	p, err := ag.db.getProject(ref.ID)
	if err != nil {
		return ""
	}
	if ref.isCoordinator() {
		return coordPrompt(p, run)
	}
	if ref.Role == projRoleResearch { // a coordinator's research subagent: the wiki's index (project_wiki_prompt.go)
		return researchWikiPrompt(ag.db, p, run)
	}
	root := run
	if run.ParentID != 0 {
		if root, err = ag.db.getRun(rootOf(run)); err != nil {
			return ""
		}
	}
	k := ag.db.taskByRun(root.ID)
	if k == nil {
		return ""
	}
	return "\n\n" + projectPrompt(ag.db, p, k, run.ParentID != 0)
}

// --- a task's environment ---------------------------------------------------------------------

// projectEnv is what every command in a task's workspace gets — a bash
// job's, the coding agent's — over its own env: the task's directory,
// branch and ports, and the credentials' (scmProjectEnv: GH_CONFIG_DIR).
// home is the sandbox's home. nil for a run that isn't a project's task.
func projectEnv(run *Run, home string) map[string]string {
	if projAg() == nil || run == nil || run.Origin != originProject || hostedID(run.ID) {
		return nil
	}
	root := run
	if run.ParentID != 0 {
		var err error
		if root, err = projAg().db.getRun(rootOf(run)); err != nil {
			return nil
		}
	}
	p, k := projAg().db.projectOfRun(root)
	if k == nil {
		return nil
	}
	return taskEnv(p, k, home)
}

// taskEnv is task k's environment (projectEnv; the setup and the jobs).
func taskEnv(p *Project, k *ProjectTask, home string) map[string]string {
	pol := policyOf(p.Policy)
	ports := portsOf(pol, k.N)
	env := map[string]string{"TASK_DIR": k.Dir, "BRANCH": k.Branch,
		"TASK_PORT_BASE": strconv.Itoa(ports.Base), "TASK_PORT_SPAN": strconv.Itoa(ports.Span), "PORT": strconv.Itoa(ports.Base)}
	for key, v := range scmProjectEnv(p, home) {
		env[key] = v
	}
	return env
}

// withProjectEnv is env with run's project environment over it (the call
// sites: a bash job's exec, a coding agent's spawn).
func withProjectEnv(env map[string]string, run *Run, home string) map[string]string {
	extra := projectEnv(run, home)
	if len(extra) == 0 {
		return env
	}
	out := make(map[string]string, len(env)+len(extra))
	for k, v := range env {
		out[k] = v
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}

// taskEnvFile is .task-env: the same, for a person's terminal (". .task-env").
func taskEnvFile(env map[string]string) string {
	s := ""
	for _, k := range []string{"BRANCH", "TASK_PORT_BASE", "TASK_PORT_SPAN", "PORT", "GH_CONFIG_DIR"} {
		if v, ok := env[k]; ok {
			s += fmt.Sprintf("%s=%s\n", k, shellQuote(v))
		}
	}
	return s
}

// shellQuote is s as one sh word.
func shellQuote(s string) string {
	out := "'"
	for _, r := range s {
		if r == '\'' {
			out += `'\''`
		} else {
			out += string(r)
		}
	}
	return out + "'"
}
