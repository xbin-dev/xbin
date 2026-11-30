// project_settle_act.go — settling a task (D272; project_settle.go has
// when): done with a line of what it delivered, handed to its person, or
// blocked — by its coordinator (task_settle, projects_coord_settle.go) or a
// person from the board, who may also open a done task again
// (POST /runs/{id}/task/settle {state: done | open, note?}).
package main

import (
	"fmt"
	"net/http"
	"strings"

	xbin "github.com/xbin-dev/xbin/sdk"
)

func settleRoutes() []routeDef {
	return []routeDef{
		{"POST /runs/{id}/task/settle", needParticipant, handleTaskSettle},
	}
}

// settleRefusal says why task k's rest can't be settled now ("" it can).
func settleRefusal(t *DB, k *ProjectTask) string {
	switch k.Phase {
	case phaseOpen:
	case phasePR:
		return fmt.Sprintf("#%d has a pull request open: its pull request settles it (merged or closed)", k.N)
	default:
		return fmt.Sprintf("#%d is %s already", k.N, k.Phase)
	}
	if k.RunID == 0 {
		return fmt.Sprintf("#%d's conversation was deleted", k.N)
	}
	if k.WS != wsReady {
		return fmt.Sprintf("#%d's workspace is %s: it rests on that, not on its answer", k.N, k.WS)
	}
	run, err := t.getRun(k.RunID)
	switch {
	case err != nil:
		return fmt.Sprintf("#%d's conversation is gone", k.N)
	case run.Status == statusWaiting:
		return fmt.Sprintf("#%d waits for a person's answer: only they settle that", k.N)
	case run.Status != statusIdle && run.Status != statusDone:
		return fmt.Sprintf("#%d is %s: settle it once its turn has ended", k.N, orStr(run.Status, "busy"))
	case workQueued(t.queuedInputs(k.ProjectID, k.N), k.N) || t.inputPending(run.ID):
		return fmt.Sprintf("#%d has a message waiting: it works again first", k.N)
	case k.Settle == settleWait || settlePending(t, k):
		return fmt.Sprintf("#%d's turn just ended and the platform still finishes its part (its pull request, its dream round): settle it once it is to settle", k.N)
	}
	return ""
}

// settleDoneTx settles k done: phase done, with by's line of what it
// delivered (the board's Done card says it). What was blocked on it is
// looked at again (settleTaskChanged).
func settleDoneTx(t *DB, p *Project, k *ProjectTask, by, note string) {
	note = clip(projRedact(strings.Join(strings.Fields(note), " ")), 300)
	k.Phase = phaseDone
	_ = t.setTask(k.ID, map[string]any{"phase": phaseDone})
	setBlocked(t, k, nil)
	setSettle(t, p, k, settleDone, note, by)
	addProjectEvent(t, p.ID, k.N, pevTaskSettle, map[string]any{"text": "settled done by " + by + orStr(": "+note, ""), "by": by, "state": settleDone}, false, "")
	onTaskChange(t, p, k, "phase")
}

// settleYouTx hands k to its person with what it needs from them.
func settleYouTx(t *DB, p *Project, k *ProjectTask, by, note string) {
	setBlocked(t, k, nil)
	setSettle(t, p, k, settleYou, strings.Join(strings.Fields(note), " "), by)
	addProjectEvent(t, p.ID, k.N, pevTaskSettle, map[string]any{"text": "handed to " + orStr(k.CreatedBy, "its person") + " by " + by + ": " + clip(k.SettleNote, 300),
		"by": by, "state": settleYou}, false, "")
}

// settleBlockTx blocks k on b. A block on a person is in Needs you; one on
// a task or a pull request waits under Working.
func settleBlockTx(t *DB, p *Project, k *ProjectTask, b TaskBlock) {
	b.Why = clip(projRedact(strings.Join(strings.Fields(b.Why), " ")), 400)
	b.Ms = nowMs()
	setBlocked(t, k, &b)
	setSettle(t, p, k, "", "", "")
	addProjectEvent(t, p.ID, k.N, pevTaskSettle, map[string]any{"text": "blocked on " + blockWords(b) + " (by " + b.By + "): " + b.Why,
		"by": b.By, "state": "blocked"}, false, "")
}

// settleNeeds are GET /projects/{pid}/needs' rows for p's tasks at rest
// that wait for their person (D272): handed to them (reason handed, the
// note what it needs) or blocked on them (reason blocked, why) — for those
// who may act in the project (a participant), as the other rows.
func (d *DB) settleNeeds(c who, p *Project) []map[string]any {
	out := []map[string]any{}
	if d.projectLevel(c, p.ID) < lvParticipant {
		return out
	}
	ks, err := d.tasksWhere(`WHERE project_id=? AND phase='open' AND run_id<>0 AND (settle=? OR blocked<>'')`, p.ID, settleYou)
	if err != nil {
		return out
	}
	for _, k := range ks {
		run, err := d.getRun(k.RunID)
		if err != nil || (run.Status != statusIdle && run.Status != statusDone) {
			continue // working, or a park the other rows list
		}
		reason, text, since := "handed", k.SettleNote, k.SettleMs
		if b := k.block(); b != nil {
			if b.On != blockPerson {
				continue
			}
			reason, text, since = "blocked", b.Why, b.Ms
		}
		out = append(out, map[string]any{"run": map[string]any{"id": run.ID, "title": run.Title}, "reason": reason, "subRun": 0,
			"text": clip(text, needTextMax), "since": since, "project": map[string]any{"id": p.ID, "name": p.Name, "n": k.N}})
	}
	return out
}

// blockWords is what a block waits on, in words: "#5", "the pull request
// https://…", "a person".
func blockWords(b TaskBlock) string {
	switch b.On {
	case blockTask:
		return fmt.Sprintf("#%d", b.Task)
	case blockPR:
		return "the pull request " + b.PR
	}
	return "a person"
}

// handleTaskSettle: POST /runs/{id}/task/settle {state: done | open,
// note?} — a person settles the task: done (from its rest, whatever its
// coordinator did or does), or open again (a done one: its next turn is
// theirs, their message starts it). 200 the task.
func handleTaskSettle(w http.ResponseWriter, r *http.Request) {
	p, k, ok := actTask(w, r)
	if !ok {
		return
	}
	var body struct {
		State string `json:"state"`
		Note  string `json:"note"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	c := callerOf(r)
	by := orStr(c.user, c.tag())
	switch {
	case p.State != projActive:
		xbin.WriteError(w, 409, "this project is "+p.State)
		return
	case body.State != settleDone && body.State != "open":
		xbin.WriteError(w, 400, "state: done or open")
		return
	case len(body.Note) > 2000:
		xbin.WriteError(w, 400, "note: at most 2000 bytes")
		return
	}
	err := projAg().db.Tx(func(t *DB) error {
		cur, err := t.taskByID(k.ID)
		if err != nil {
			return err
		}
		if body.State == settleDone {
			if why := settleRefusal(t, cur); why != "" {
				return &projErr{code: 409, refusal: refusalBusy, msg: why}
			}
			settleDoneTx(t, p, cur, by, orStr(strings.TrimSpace(body.Note), "settled by "+by))
			return nil
		}
		if cur.Phase != phaseDone {
			return &projErr{code: 409, msg: fmt.Sprintf("#%d is %s: only a done task opens again", cur.N, cur.Phase)}
		}
		cur.Phase = phaseOpen
		_ = t.setTask(cur.ID, map[string]any{"phase": phaseOpen})
		setSettle(t, p, cur, settlePerson, "opened again by "+by+": a message to it starts its next turn", by)
		addProjectEvent(t, p.ID, cur.N, pevTaskSettle, map[string]any{"text": "opened again by " + by, "by": by, "state": "open"}, false, "")
		onTaskChange(t, p, cur, "phase")
		*k = *cur
		return nil
	})
	if err != nil {
		writeProjErr(w, err)
		return
	}
	k, _ = projAg().db.taskByID(k.ID)
	xbin.WriteJSON(w, 200, map[string]any{"task": projAg().db.projTaskView(p, k)})
}
