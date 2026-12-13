// project_settle.go — what follows a task's turn (D272; API-projects.md §Projects
// and tasks, "Settling a task"): a task delivers a pull request or an
// answer (project_tasks.deliver), and when its turn ends what comes next
// is decided by what it did where that is clear — a question waits for a
// person, a pull request's states, CI, a queued input — and otherwise by
// its coordinator, never by default: the task is "to settle" (column
// working, not Needs you: no person is asked yet) and the coordinator is
// told in its updates, woken for it, that the decision is its own
// (task_settle: done, back to work, blocked, or to its person). A
// coordinator that doesn't decide — its turn that saw the update ended
// without it, or settleBound passed — hands the task to its person with
// words that say so; a task whose creator has no coordinator is its
// person's at once. A person settles any task from the board whatever the
// coordinator did (POST /runs/{id}/task/settle: done, or open again).
//
// Blocked (project_tasks.blocked): on another task or a pull request the
// task waits under Working and is looked at again when that one settles or
// merges or closes (the coordinator decides again); on a person it is in
// Needs you with what it needs. A cycle surfaces to the person.
//
// What the platform still does after a turn — its refs check, its pull
// request, its dream round and that round's pages — comes first (settle
// wait); settleCheck runs again when each is over (the worker's finish, the
// dream's end), and the owner's settle loop (settleLoop) looks again at a
// wait that lasts and bounds the coordinator — no job of the project's sits
// waiting for it.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// settleBound is how long a coordinator has to settle a task; settleTick
// how often the settle loop looks; settleStale how long the platform's part
// after a turn may seem to last before the loop looks at it again;
// doneCleanHold how long a done task's cleanup waits — Back to work within
// it keeps the workspace (a merged task's waits as long for its end dream:
// dreamCleanHold) (vars: tests).
var (
	settleBound   = 30 * time.Minute
	settleTick    = 30 * time.Second
	settleStale   = 2 * time.Minute
	doneCleanHold = 30 * time.Minute
)

func init() {
	taskChangedHooks = append(taskChangedHooks, settleTaskChanged)
	turnEndHooks = append(turnEndHooks, settleCoordTurnEnd)
	ownerLoops = append(ownerLoops, settleLoop)
	routeTables = append(routeTables, settleRoutes)
}

// addSettleColumns: project_tasks' D272 columns (each fails harmlessly
// once it is there).
func (d *DB) addSettleColumns() error {
	for _, c := range []string{
		`ALTER TABLE project_tasks ADD COLUMN deliver TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE project_tasks ADD COLUMN settle TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE project_tasks ADD COLUMN settle_ms INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE project_tasks ADD COLUMN settle_note TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE project_tasks ADD COLUMN settle_by TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE project_tasks ADD COLUMN blocked TEXT NOT NULL DEFAULT ''`,
	} {
		if _, err := d.q.Exec(c); err != nil && !strings.Contains(err.Error(), "duplicate column") {
			return fmt.Errorf("projects schema (settle): %w", err)
		}
	}
	return nil
}

// --- the row's parts ---------------------------------------------------------------------

// answerTask: k delivers its answer, not a pull request.
func (k *ProjectTask) answerTask() bool { return k.Deliver == deliverAnswer }

// block is what k waits on (nil: nothing).
func (k *ProjectTask) block() *TaskBlock {
	if k.Blocked == "" {
		return nil
	}
	var b TaskBlock
	if json.Unmarshal([]byte(k.Blocked), &b) != nil || b.On == "" {
		return nil
	}
	return &b
}

// settleView is TaskView.settle (nil: nothing to show — none, or the
// platform finishing first).
func (k *ProjectTask) settleView() *TaskSettle {
	switch k.Settle {
	case settleCoord, settleYou, settlePerson, settleDone:
		return &TaskSettle{State: k.Settle, Note: k.SettleNote, By: k.SettleBy, Ms: k.SettleMs}
	}
	return nil
}

// setSettle writes k's settle columns (and tells).
func setSettle(t *DB, p *Project, k *ProjectTask, state, note, by string) {
	k.Settle, k.SettleNote, k.SettleBy, k.SettleMs = state, clip(projRedact(note), 600), by, nowMs()
	if state == "" {
		k.SettleNote, k.SettleBy, k.SettleMs = "", "", 0
	}
	_ = t.setTask(k.ID, map[string]any{"settle": k.Settle, "settle_note": k.SettleNote, "settle_by": k.SettleBy, "settle_ms": k.SettleMs})
	onTaskChange(t, p, k, "state")
	if state == settleYou {
		settleAskMoment(t, k) // it asks its person now: their push (project_settle_needs.go)
	}
}

// setBlocked writes k's block (nil: none).
func setBlocked(t *DB, k *ProjectTask, b *TaskBlock) {
	k.Blocked = ""
	if b != nil {
		raw, _ := json.Marshal(b)
		k.Blocked = string(raw)
	}
	_ = t.setTask(k.ID, map[string]any{"blocked": k.Blocked})
	if b != nil && b.On == blockPerson {
		settleAskMoment(t, k) // blocked on its person: their push (project_settle_needs.go)
	}
}

// settleNewWork (queueTaskInput, projectHumanMessage, in their transaction):
// task n is given new work — its last rest's settling and its block are
// over. A person's own message makes its next rest theirs (settlePerson).
// A dream round is no new work: it leaves the rest as it was.
func settleNewWork(t *DB, pid, n int64, src string) {
	if src == srcDream {
		return
	}
	next := ""
	if src == srcPerson {
		next = settlePerson
	}
	_, _ = t.q.Exec(`UPDATE project_tasks SET settle=?, settle_note='', settle_by='', settle_ms=?, blocked=''
		WHERE project_id=? AND n=? AND phase='open' AND (settle<>? OR blocked<>'')`, next, nowMs(), pid, n, next)
}

// srcPerson is settleNewWork's word for a person writing to a task directly
// (POST /runs/{id}/message), beside the queue's sources.
const srcPerson = "person"

// --- deciding a rest ------------------------------------------------------------------------

// settlePending: the platform still does something after k's turn — its
// dream round (queued or running), its refs check, its pull request, its
// dream round's pages, or (the starter's task #1) the starter's message to
// the coordinator that is to settle it — so its rest isn't to settle yet.
func settlePending(t *DB, k *ProjectTask) bool {
	if t.dreamOf(k.ID).Active {
		return true
	}
	if r, ok := t.starterOf(k.ProjectID); ok && r.Task == k.N && (r.Wiki == stWait || r.Wiki == stDream || r.Wiki == stDue) {
		return true // its coordinator is made with that message (starterWiki looks again once it went, or failed)
	}
	for _, in := range t.queuedInputs(k.ProjectID, k.N) {
		if in.Source == srcDream {
			return true
		}
	}
	for _, kind := range []string{pjRefs, pjPR, pjWikiIngest} {
		if t.liveJob(k.ProjectID, k.ID, "", kind) != nil {
			return true
		}
	}
	return false
}

// settleCoordOf is the person whose coordinator settles k ("" none: an
// element made it, or its creator has no coordinator of the project).
func settleCoordOf(t *DB, p *Project, k *ProjectTask) string {
	if k.CreatedBy == "" || strings.HasPrefix(k.CreatedBy, "el:") || t.coordRunOf(p.ID, k.CreatedBy) == 0 {
		return ""
	}
	return k.CreatedBy
}

// settleCheck (in the caller's transaction): task k rests after a turn, or
// a step the platform took after it is over. A rest something decides is
// left to it; one nothing decides goes to its coordinator (an update that
// wakes it, the settle loop bounding it) or, with none, to its person.
func settleCheck(t *DB, p *Project, k *ProjectTask) {
	cur, err := t.taskByID(k.ID)
	if err != nil {
		return
	}
	*k = *cur
	if p.State != projActive || p.Kind == projTeam || k.Phase != phaseOpen || k.WS != wsReady || k.RunID == 0 || k.Blocked != "" {
		return
	}
	switch k.Settle {
	case settleCoord, settleYou, settlePerson, settleDone:
		return // decided, or someone decides
	}
	run, err := t.getRun(k.RunID)
	if err != nil || (run.Status != statusIdle && run.Status != statusDone) {
		return // working, waiting for a person, failed or cancelled: its state says so
	}
	if workQueued(t.queuedInputs(p.ID, k.N), k.N) || t.inputPending(run.ID) {
		return // it works again
	}
	if settlePending(t, k) {
		if k.Settle != settleWait {
			setSettle(t, p, k, settleWait, "", "platform")
		}
		return
	}
	if note, ok := settleAuto(t, k); ok {
		settleDoneTx(t, p, k, "platform", note)
		return
	}
	user := settleCoordOf(t, p, k)
	why := settleWhy(t, p, k)
	if user == "" {
		setSettle(t, p, k, settlePerson, why+" — no coordinator settles it: yours", "platform")
		return
	}
	setSettle(t, p, k, settleCoord, why, "platform")
	due := time.UnixMilli(k.SettleMs + settleBound.Milliseconds()).UTC().Format("15:04")
	addProjectEvent(t, p.ID, k.N, pevTaskSettle, map[string]any{"text": fmt.Sprintf("to settle — %s; nothing decides what follows: "+
		"yours, with task_settle (done, work, blocked or you; task_result reads its answer). Unsettled by %s UTC it goes to %s's Needs you",
		why, due, user), "state": settleCoord}, true, "")
}

// settleAuto: k's rest settles itself done (D282) — it delivers an answer, no
// pull request, its turn ended with that answer and nothing waits on it
// (settleCheck got here). Whoever its creator is: nothing is left for anyone
// to decide, its coordinator (which does have task_settle) may be absent or
// busy, and left unsettled it fell to taskDerived's catch-all and looked just
// like a task waiting on a person. The coordinator is told by the settle
// update; a person reopens it with POST /runs/{id}/task/settle. note is the
// line of what it delivered.
func settleAuto(t *DB, k *ProjectTask) (note string, ok bool) {
	if !k.answerTask() || strings.TrimSpace(k.Last) == "" || k.Phase != phaseOpen {
		return "", false
	}
	if r, isStarter := t.starterOf(k.ProjectID); isStarter && r.Task == k.N && r.Build == stDone {
		note = "ran the builds and tests"
		if r.Partial {
			note += " but stopped part-way (its turn hit its limit)"
		}
		if r.DreamMs > 0 {
			note += " and kept what it verified in the wiki"
		}
		return note + ": its answer is its result", true
	}
	return "delivered its answer: its turn ended with it, no pull request", true
}

// settleLater is settleCheck for task kid of project pid in a transaction
// of its own: after a turn's, once every turn-end hook has run (a dream
// round the starter queues is seen).
func settleLater(pid, kid int64) {
	ag := projAg()
	if ag == nil {
		return
	}
	_ = ag.db.Tx(func(t *DB) error {
		p, err := t.getProject(pid)
		if err != nil {
			return nil
		}
		if k, err := t.taskByID(kid); err == nil {
			settleCheck(t, p, k)
		}
		return nil
	})
}

// settleWhy is why k's rest is undetermined, in the platform's words.
func settleWhy(t *DB, p *Project, k *ProjectTask) string {
	switch {
	case k.answerTask():
		return "its turn ended with its answer ready (it delivers an answer, no pull request)"
	case policyOf(p.Policy).AutoPR != "draft" && policyOf(p.Policy).AutoPR != "ready":
		return "its turn ended with no pull request open (policy autoPR is off: a person opens it with Open PR)"
	}
	if js := t.jobsWhere(`WHERE task_id=? AND kind=? AND state='done' ORDER BY id DESC LIMIT 1`, k.ID, pjPR); len(js) > 0 && js[0].Step != "nothing to push" {
		return "its turn ended and no pull request was opened (" + clip(js[0].Step, 120) + ")"
	}
	return "its turn ended and it pushed nothing: no pull request"
}

// workQueued: new work (not a dream round) waits in the queue for task n.
func workQueued(items []taskInput, n int64) bool {
	for _, in := range items {
		if in.N == n && in.Source != srcDream {
			return true
		}
	}
	return false
}

// settleFall: k's coordinator didn't settle it — it goes to its person,
// said so (the coordinator learns it in its next updates).
func settleFall(t *DB, p *Project, k *ProjectTask, why string) {
	if cur, err := t.taskByID(k.ID); err == nil {
		*k = *cur
	}
	if k.Settle != settleCoord {
		return
	}
	if k.Phase != phaseOpen || k.Blocked != "" {
		setSettle(t, p, k, "", "", "")
		return
	}
	setSettle(t, p, k, settleYou, why+": its turn ended with its answer ready — read it and settle it (Done, or write to it)", "platform")
	addProjectEvent(t, p.ID, k.N, pevTaskSettle, map[string]any{"text": why + ": it waits in " + orStr(k.CreatedBy, "its person") + "'s Needs you now",
		"state": settleYou}, false, "")
}

// settleWords is a bound in words ("30 minutes").
func settleWords(d time.Duration) string {
	if d >= time.Minute && d%time.Minute == 0 {
		return fmt.Sprintf("%d minutes", int(d/time.Minute))
	}
	return d.String()
}

// settleCoordTurnEnd (turnEndHooks): a coordinator's turn ended — a task
// whose to-settle update it was given and didn't settle goes to its person
// now, said so (it saw the update and decided nothing).
func settleCoordTurnEnd(t *DB, run *Run, _, _, _ string) {
	if run.ParentID != 0 || run.Origin != originProject {
		return
	}
	pid, user, ok := coordOf(t, run)
	if !ok {
		return
	}
	p, err := t.getProject(pid)
	if err != nil {
		return
	}
	ks, _ := t.tasksWhere(`WHERE project_id=? AND created_by=? AND settle=? AND phase='open'`, pid, user, settleCoord)
	for _, k := range ks {
		var delivered int64
		_ = t.q.QueryRow(`SELECT delivered FROM project_events WHERE project_id=? AND n=? AND kind=? ORDER BY id DESC LIMIT 1`,
			pid, k.N, pevTaskSettle).Scan(&delivered)
		if delivered != 0 {
			settleFall(t, p, k, "the coordinator's turn ended without settling it")
		}
	}
}

// --- blocked ------------------------------------------------------------------------------

// settleTaskChanged (taskChangedHooks): a task settled — done, merged,
// closed, cancelled or deleted — or a pull request of it merged or closed:
// what was blocked on it is looked at again.
func settleTaskChanged(t *DB, p *Project, k *ProjectTask, what string) {
	if !t.features || p.Kind == projTeam {
		return
	}
	var blocked []*ProjectTask
	if ks, err := t.tasksWhere(`WHERE project_id=? AND blocked<>'' AND id<>?`, p.ID, k.ID); err == nil {
		blocked = ks
	}
	if len(blocked) == 0 {
		return
	}
	ended := ""
	switch k.Phase {
	case phaseDone:
		ended = "is done"
		if k.SettleNote != "" {
			ended += " (" + clip(k.SettleNote, 160) + ")"
		}
	case phaseMerged:
		ended = "merged"
	case phaseClosed:
		ended = "was closed"
	case phaseDeleted:
		ended = "was deleted"
	default:
		if k.RunID != 0 {
			var st string
			if t.q.QueryRow(`SELECT status FROM runs WHERE id=?`, k.RunID).Scan(&st) == nil && st == statusCanceled {
				ended = "was cancelled"
			}
		}
	}
	prs := map[string]string{} // owner/name#n → what became of it
	if what == "prs" || what == "phase" {
		for _, pr := range k.taskPRs() {
			if pr.State == "merged" || pr.State == "closed" {
				prs[prKeyOf(pr.Repo, pr.Number)] = pr.State
			}
		}
	}
	for _, b := range blocked {
		bl := b.block()
		switch {
		case bl == nil:
		case bl.On == blockTask && bl.Task == k.N && ended != "":
			settleUnblock(t, p, b, fmt.Sprintf("what it was blocked on happened: #%d %s", k.N, ended))
		case bl.On == blockPR && prs[prKeyOfURL(bl.PR)] != "":
			settleUnblock(t, p, b, fmt.Sprintf("what it was blocked on happened: %s %s", bl.PR, prs[prKeyOfURL(bl.PR)]))
		}
	}
}

// settleUnblock: what k was blocked on happened — its coordinator decides
// again (or, with none, its person).
func settleUnblock(t *DB, p *Project, k *ProjectTask, why string) {
	setBlocked(t, k, nil)
	k.Settle = ""
	_ = t.setTask(k.ID, map[string]any{"settle": ""})
	if user := settleCoordOf(t, p, k); user != "" {
		setSettle(t, p, k, settleCoord, why, "platform")
		addProjectEvent(t, p.ID, k.N, pevTaskSettle, map[string]any{"text": "to settle again — " + why + ": yours to decide again, with task_settle", "state": settleCoord}, true, "")
		return
	}
	setSettle(t, p, k, settlePerson, why, "platform")
}

// prKeyOf is a pull request's key: owner/name#n, lowercased.
func prKeyOf(repo string, n int) string { return strings.ToLower(repo) + "#" + fmt.Sprint(n) }

// prKeyOfURL is prKeyOf for a pull request's URL (https://host/owner/name/pull/n) — "" not one.
func prKeyOfURL(u string) string {
	s, ok := strings.CutPrefix(u, "https://")
	if !ok {
		return ""
	}
	parts := strings.Split(strings.TrimRight(s, "/"), "/")
	if len(parts) != 5 || (parts[3] != "pull" && parts[3] != "pulls") {
		return ""
	}
	var n int
	if _, err := fmt.Sscanf(parts[4], "%d", &n); err != nil || n <= 0 || fmt.Sprint(n) != parts[4] {
		return ""
	}
	return prKeyOf(parts[1]+"/"+parts[2], n)
}

// blockCycle is the chain from task n through what each is blocked on back
// to self ("" none): #3 → #5 → #3.
func blockCycle(t *DB, pid, self, n int64) string {
	chain := []string{fmt.Sprintf("#%d", self), fmt.Sprintf("#%d", n)}
	for range 50 {
		if n == self {
			return strings.Join(chain, " → ")
		}
		k, err := t.taskByN(pid, n)
		if err != nil {
			return ""
		}
		b := k.block()
		if b == nil || b.On != blockTask {
			return ""
		}
		n = b.Task
		chain = append(chain, fmt.Sprintf("#%d", n))
	}
	return ""
}

// --- the settle loop ---------------------------------------------------------------------------

// settleLoop (ownerLoops): at takeover, every task's rest that nothing
// settles is decided (settleRecover — a task from before D272, a wait a
// restart cut short); then, every settleTick, a coordinator's time to
// settle a task that is up hands it to its person, and a wait that lasts
// is looked at again. It never holds the engine up or wakes it: a person's
// partition asleep is looked at when it wakes.
func settleLoop(ctx context.Context, e *Engine) {
	if e == nil || e.db == nil {
		return
	}
	settleRecover(ctx, e)
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(settleTick):
		}
		settlePass(e)
	}
}

// settlePass is one look of the settle loop.
func settlePass(e *Engine) {
	if !e.db.features {
		return
	}
	now := nowMs()
	ks, err := e.db.tasksWhere(`WHERE phase='open' AND ((settle=? AND settle_ms<=?) OR (settle=? AND settle_ms<=?))`,
		settleCoord, now-settleBound.Milliseconds(), settleWait, now-settleStale.Milliseconds())
	if err != nil {
		return
	}
	for _, k := range ks {
		_ = e.fenced(func(t *DB) error {
			p, err := t.getProject(k.ProjectID)
			if err != nil || p.State != projActive {
				return nil
			}
			if k.Settle == settleCoord {
				settleFall(t, p, k, fmt.Sprintf("the coordinator didn't settle it within %s", settleWords(settleBound)))
				return nil
			}
			settleCheck(t, p, k)
			if k.Settle == settleWait { // still the platform's: looked at again after settleStale
				_ = t.setTask(k.ID, map[string]any{"settle_ms": nowMs()})
			}
			return nil
		})
	}
}

// --- after an upgrade ------------------------------------------------------------------------

// settleRecover (the settle loop's first look, at takeover): a task from
// before D272 that rests in Needs you only because its turn ended with its
// answer and no pull request — nothing settles it — is offered to its
// coordinator now (or is its person's, said so): the starter's task #1
// after its dream round, an investigation, a task that pushed nothing. A
// wait a restart cut short is decided too.
func settleRecover(ctx context.Context, e *Engine) {
	if ctx.Err() != nil || !e.db.features {
		return
	}
	ks, err := e.db.tasksWhere(`WHERE phase='open' AND settle IN ('', ?) AND blocked='' AND ws='ready' AND run_id<>0
		AND project_id IN (SELECT id FROM projects WHERE state='active' AND kind<>'team')`, settleWait)
	if err != nil {
		return
	}
	for _, k := range ks {
		_ = e.fenced(func(t *DB) error {
			if p, err := t.getProject(k.ProjectID); err == nil {
				settleCheck(t, p, k)
			}
			return nil
		})
	}
}
