// notify_ends.go — what ends each notification this agent sends by itself
// (D438). A quiet one goes when its person looks at its conversation, or in a
// week; everything else stays in front of them until it is done, so each has
// its end here, wherever the thing gets done — in the chat, in the app, from
// its button, a channel, by another person, by itself:
//
//	question, approval, login   its run waits for that no more: answered, denied, withdrawn, signed in, stopped,
//	                            or it asks something else now
//	unfinished                  the next turn starts; someone marked it finished
//	handed, blocked             the task works again, is settled, or waits for something else
//	failed                      a run of it that ends well (any run of the schedule); someone starts it again: Retry,
//	                            Run now, a message; the automation is deleted, or switched off by its owner; stopped
//	task-failed                 the same for a task; its workspace's: once that is no longer failed
//	pr-ready                    merged, closed, new commits
//	ci-stuck                    its checks pass; the pull request has new commits, is merged or closed
//	hosted                      confirmed, declined, dropped, or the audience is back within what was confirmed
//	notify                      the model says so (notify_user done), or the person on its card (notify.go)
//	quiet: done                 the next turn starts (it was seen: notify_log.go)
//	quiet: all-done             it isn't so any more: a new task
//
// And any of them: its conversation is deleted; put away (archived) by its
// person, for them alone.
//
// Each end is a thing that came about, never the absence of a sign: one
// ended wrongly is one nobody sees. And one told after its end would stand for
// good: so it is looked at again once it went (needsPusher.check), or, where
// what it is about doesn't say whether it is over — a failure, a project's —
// its row is written in the transaction that raised it, and it goes only if
// that still stands. Whatever happened while this agent was
// down is looked at when it starts (notifyBoot).
package main

import (
	"context"
	"fmt"
	"strings"
	"time"
)

func init() {
	runStatusHooks = append(runStatusHooks, notifyStatusChanged)
	runDeletedHooks = append(runDeletedHooks, notifyRunDeleted)
	turnEndHooks = append(turnEndHooks, notifyTurnEnded)
	taskChangedHooks = append(taskChangedHooks, notifyTaskChanged)
}

// needHosted is a hosted conversation's wider audience, waiting for its host.
const needHosted = "hosted"

// notifyKinds as SQL lists: what waits on a run's own park, what a new turn
// answers, what a turn that ends well makes good.
const (
	parkKinds = `kind IN ('` + needQuestion + `','` + needApproval + `','` + needLogin + `')`
	restKinds = `kind IN ('` + needUnfinished + `','` + needHanded + `','` + needBlocked + `','` + pushFinished + `')`
	failKinds = `kind IN ('` + needFailed + `','` + pushTaskFailed + `')`
	// a workspace's failure isn't a turn's: no turn makes it good
	turnFails = failKinds + ` AND fp NOT LIKE 'ws:%'`
)

// liveNote: it stands, seen or not, or is raised or on its way.
const liveNote = `state IN ('', 'read', '` + notePending + `', '` + noteSending + `')`

// endNotes ends the notifications where (and args) lets through that still
// stand: they read as done here from now on, and xbind is told once this
// commits. by: who did it ("": nobody in particular). It answers how many.
func (d *DB) endNotes(by, where string, args ...any) int {
	return d.endNotesOf(by, false, where, args...)
}

// endNotesOf: only — over for the row's person alone.
func (d *DB) endNotesOf(by string, only bool, where string, args ...any) int {
	if d == nil || !d.features {
		return 0
	}
	type card struct {
		root int64
		call string
	}
	var ids []string
	var refs []notifyRef
	var cards []card
	rows, err := d.q.Query(`SELECT id, ref, user, root, call FROM notify_log WHERE `+liveNote+` AND (`+where+`)`, args...)
	if err != nil {
		return 0
	}
	for rows.Next() {
		var id int64
		var c card
		r := notifyRef{only: only}
		if rows.Scan(&id, &r.ref, &r.user, &c.root, &c.call) == nil {
			ids, refs = append(ids, fmt.Sprint(id)), append(refs, r)
			if c.call != "" {
				cards = append(cards, c)
			}
		}
	}
	rows.Close()
	if len(ids) == 0 {
		return 0
	}
	if _, err := d.q.Exec(`UPDATE notify_log SET state='resolved', ended_by=?, ended_ms=?, owed=1 WHERE id IN (`+strings.Join(ids, ",")+`)`, by, nowMs()); err != nil {
		return 0
	}
	d.AfterCommit(func() {
		resolveLater(refs)
		for _, c := range cards {
			cardMoved(c.root, c.call)
		}
	})
	return len(ids)
}

// notifyStatusChanged (runStatusHooks): what a run's new status ends.
func notifyStatusChanged(t *DB, runID int64, status string) {
	switch status {
	case statusWaiting: // for what it was told of, or for something else by now?
		t.AfterCommit(func() { notesLookAgain(runID) })
		return
	case statusRunning, statusQueued:
		if dreamRunning(t, runID) { // a task's dream round: its rest is as it was (project_dream.go)
			t.endNotes("", parkKinds+` AND run=?`, runID)
			return
		}
		t.endNotes("", `(`+parkKinds+` OR `+restKinds+`) AND run=?`, runID)
	case statusCanceled:
		t.endNotes("", `(`+parkKinds+` OR `+restKinds+` OR `+turnFails+`) AND run=?`, runID)
	default:
		t.endNotes("", parkKinds+` AND run=?`, runID)
		if status == statusError {
			noteFailure(t, runID)
		}
	}
}

// noteFailure: an automation's run failed — the row of what its owner is told
// after the grace (needsPusher.check).
func noteFailure(t *DB, runID int64) {
	ag := projAg()
	run, err := t.getRun(runID)
	if err != nil || ag == nil || ag.needs == nil || run.ParentID != 0 || run.Engine != "" || !automationOrigin(run.Origin) || !person(run.Owner) {
		return
	}
	_, _ = t.q.Exec(`DELETE FROM notify_log WHERE run=? AND kind='`+needFailed+`' AND state='pending'`, run.ID) // one that waits to be told is enough
	ref, place := failureRef(run)
	level, needs := autoLevel(needFailed, ag.needs.inboxNow())
	t.logNotify(notifyRow{Ref: ref, User: run.Owner, Root: run.ID, Run: run.ID, Place: place, Kind: needFailed, Level: level, Needs: needs, State: notePending})
}

// pendingFailure is the row of run's newest failure that user wasn't told of
// and that nothing ended (0 none).
func (d *DB) pendingFailure(runID int64, user string) (id int64) {
	_ = d.q.QueryRow(`SELECT COALESCE(MAX(id), 0) FROM notify_log WHERE run=? AND user=? AND kind='`+needFailed+`' AND state='pending'`, runID, user).Scan(&id)
	return id
}

// failureRef is the collapse id of a run's failure, and its automation: hourly
// failures are one, not one an hour.
func failureRef(run *Run) (ref, place string) {
	if place = autoPlace(run); place != "" {
		return "failed:" + place, place
	}
	return needsRef(run.ID), ""
}

// turnBegan: a resting run starts a new turn — written past setStatus
// (startTurn, a coding agent's prompt), so past its hooks. The last turn's
// "not finished" goes before the row says it runs, and what asked its people
// is answered.
func turnBegan(t *DB, runID int64) {
	if hooksOn(t, runID) {
		judgeStatusChanged(t, runID, statusRunning)
		notifyStatusChanged(t, runID, statusRunning)
	}
}

// notesLookAgain ends what run was said to ask and asks no more, or not in
// those words: a coding agent's next request takes the place of the last one
// without its run ever working in between.
func notesLookAgain(runID int64) {
	ag := projAg()
	if ag == nil || ag.needs == nil {
		return
	}
	type row struct {
		id             int64
		user, kind, fp string
	}
	var live []row
	rows, err := ag.db.q.Query(`SELECT id, user, kind, fp FROM notify_log WHERE `+liveNote+` AND run=? AND (`+parkKinds+` OR `+restKinds+`)`, runID)
	if err != nil {
		return
	}
	for rows.Next() {
		var r row
		if rows.Scan(&r.id, &r.user, &r.kind, &r.fp) == nil {
			live = append(live, r)
		}
	}
	rows.Close()
	if len(live) == 0 {
		return
	}
	now := ag.needsPushes(runID)
	for _, r := range live {
		if r.kind == pushFinished { // (needsPushes has no word on it)
			continue
		}
		stands := false
		for _, n := range now {
			stands = stands || n.user == r.user && n.state == r.kind && (r.fp == "" || n.fingerprint == r.fp)
		}
		if !stands {
			ag.db.endNotes("", `id=?`, r.id)
		}
	}
}

// notifyTurnEnded (turnEndHooks): a turn that ended well makes good the
// failures before it — its run's, and a schedule's in whichever run.
func notifyTurnEnded(t *DB, run *Run, why, _, _ string) {
	if run.ParentID != 0 || why != turnAnswered && why != turnFinished {
		return
	}
	t.failureOver(run, "", t.lastNote())
}

// failureOver ends what run's failure, or its schedule's, was told as.
func (d *DB) failureOver(run *Run, by string, upTo int64) {
	d.endNotes(by, turnFails+` AND (run=? OR `+autoRuns+`) AND id<=?`, run.ID, autoPlace(run), run.Origin, run.OriginID, upTo)
}

// autoPlace is the automation whose failures are one, whatever run they
// happened in ("" none): a schedule's or a watcher's next run does the same
// work again. A trigger's event and a channel's conversation are each their
// own: another's good end says nothing of them.
func autoPlace(run *Run) string {
	if run != nil && run.OriginID != 0 && (run.Origin == "schedule" || run.Origin == "watcher") {
		return fmt.Sprintf("%s:%d", run.Origin, run.OriginID)
	}
	return ""
}

// autoRuns takes (autoPlace, origin, origin id): rows of that automation —
// by their place, or (rows from before it was kept) by their run.
const autoRuns = `place=? AND place<>'' OR place='' AND kind='` + needFailed + `' AND run IN (SELECT id FROM runs WHERE parent_id=0 AND origin=? AND origin_id=? AND origin IN ('schedule','watcher'))`

// notifyRetried: a person starts it again — Retry, a message to it — so what
// failed is in hand; what is told after upTo (lastNote before it began) is
// another failure, and stands.
func (d *DB) notifyRetried(run *Run, by string, upTo int64) {
	switch {
	case run == nil || run.ParentID != 0:
	case run.Status == statusError:
		d.failureOver(run, by, upTo)
	default: // (cut before it was done: its run rests)
		d.endNotes(by, turnFails+` AND run=? AND id<=?`, run.ID, upTo)
	}
}

// lastNote is the newest row of notify_log.
func (d *DB) lastNote() (id int64) {
	if d.features {
		_ = d.q.QueryRow(`SELECT COALESCE(MAX(id),0) FROM notify_log`).Scan(&id)
	}
	return id
}

// automationOver ends an automation's failures: someone runs it again now, or
// it is deleted, or its owner switched it off.
func (d *DB) automationOver(origin string, id int64, by string) {
	d.endNotes(by, `kind='`+needFailed+`' AND (place=? OR run IN (SELECT id FROM runs WHERE parent_id=0 AND origin=? AND origin_id=?))`,
		fmt.Sprintf("%s:%d", origin, id), origin, id)
}

// scheduleOver is automationOver for a schedule or a watcher.
func (d *DB) scheduleOver(id int64, by string) {
	d.automationOver("schedule", id, by)
	d.automationOver("watcher", id, by)
}

// switchedOff: the owner lv switched an automation off — a manager's hand
// tells its owner nothing of what failed.
func switchedOff(was, is bool, lv level) bool { return was && !is && lv >= lvOwner }

// notifyTaskChanged (taskChangedHooks): what a project's task no longer asks
// or says.
func notifyTaskChanged(t *DB, p *Project, k *ProjectTask, _ string) {
	if done, _, _ := projectAllDone(t, p); !done {
		t.endNotes("", `ref=?`, projectRef(p.ID, 0, pushAllDone))
	}
	run := k.RunID
	if run == 0 {
		return // (its conversation is deleted: notifyRunDeleted)
	}
	switch k.Phase {
	case phaseMerged, phaseClosed, phaseDone, phaseDeleted:
		t.endNotes("", `run=? AND (`+restKinds+` OR `+failKinds+` OR kind IN ('`+pushPRReady+`','`+pushCIStuck+`'))`, run)
		return
	}
	if k.WS != wsFailed {
		t.endNotes("", `run=? AND kind='`+pushTaskFailed+`' AND fp LIKE 'ws:%'`, run)
	}
	if sha := k.openHead(); sha != "" { // new commits: what was said of the last ones is over
		t.endNotes("", `run=? AND kind IN ('`+pushPRReady+`','`+pushCIStuck+`') AND fp<>'' AND fp NOT LIKE ?`, run, "%:"+sha)
	}
	cur, err := t.getRun(run)
	if err != nil {
		return
	}
	if ask, ok := k.settleAskOf(cur.Status); !ok {
		if resting(cur.Status) {
			t.endNotes("", `run=? AND kind IN ('`+needHanded+`','`+needBlocked+`')`, run)
		}
	} else {
		t.endNotes("", `run=? AND kind IN ('`+needHanded+`','`+needBlocked+`') AND kind<>?`, run, ask.Reason)
	}
}

// openHead is the commit k's one open pull request is at ("" not known).
func (k *ProjectTask) openHead() string {
	sha := ""
	for _, pr := range k.taskPRs() {
		if pr.State != "open" || pr.HeadSHA == "" {
			continue
		}
		if sha != "" {
			return "" // several: which one it was isn't said
		}
		sha = pr.HeadSHA
	}
	return sha
}

// projectRef is the collapse id of a project's own notification: one for
// each task and kind (n 0: the project's).
func projectRef(pid, n int64, kind string) string {
	if n == 0 {
		return fmt.Sprintf("project:%d:%s", pid, kind)
	}
	return fmt.Sprintf("project:%d:%d:%s", pid, n, kind)
}

// notifyRunDeleted (runDeletedHooks): a deleted conversation's notifications
// no longer stand — seen or not.
func notifyRunDeleted(t *DB, runID int64) error {
	t.endNotes("", `root=? OR run=?`, runID, runID)
	return nil
}

// notifyArchived: user put the conversation root away — theirs about it go
// with it. What it waits for still waits, for everyone else it was told to.
func (ag *Agent) notifyArchived(root int64, user string) {
	if person(user) {
		_ = ag.db.Tx(func(t *DB) error { t.endNotesOf(user, true, `root=? AND user=?`, root, user); return nil })
	}
}

// notifyBoot catches up with what happened around a stop: ends xbind hasn't
// heard of; what was asked and is asked no more; what began to wait in the
// last seconds before it and was never told.
func (ag *Agent) notifyBoot(ctx context.Context) {
	p := ag.needs
	if p == nil || !ag.db.features {
		return
	}
	at := nowMs()
	p.inbox(ctx)
	// what the stop caught: on its way, xbind has it, for all this agent knows; raised and not sent, a failure is told
	// now (its run says what; claimNote: once), any other wasn't. (A minute: the process before this one may still send.)
	old := at - time.Minute.Milliseconds()
	_, _ = ag.db.q.Exec(`UPDATE notify_log SET state='' WHERE (state='sending' OR state='pending' AND kind='notify') AND at_ms<?`, old)
	_, _ = ag.db.q.Exec(`UPDATE notify_log SET state='unsent' WHERE state='pending' AND kind<>'`+needFailed+`' AND at_ms<?`, old)
	for _, id := range scanIDs(ag.db.q.Query(`SELECT DISTINCT run FROM notify_log WHERE state='pending' AND at_ms<=?`, at)) {
		ag.needsMoment(id)
	}
	resolveLater(ag.db.owed())
	for _, id := range scanIDs(ag.db.q.Query(`SELECT DISTINCT run FROM notify_log WHERE ` + liveNote + ` AND run<>0 AND (` + parkKinds + ` OR ` + restKinds + `)`)) {
		notesLookAgain(id)
	}
	for _, id := range scanIDs(ag.db.q.Query(`SELECT r.id FROM runs r WHERE r.status=? AND r.updated>?
		AND NOT EXISTS (SELECT 1 FROM notify_log n WHERE n.run=r.id AND n.at_ms>=r.updated*1000 AND n.state<>'unsent') LIMIT 50`,
		statusWaiting, time.Now().Add(-24*time.Hour).Unix())) {
		ag.needsMoment(id)
	}
}
