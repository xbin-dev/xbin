// notify_turn.go — a conversation's turn that ended while nobody looked at it
// (D438): what a person asked for in a chat is ready, or stopped in an error.
//
// Its page and the app read a conversation as soon as its answer is there and
// on screen (POST /runs/{id}/read), so one still unread a moment after its
// turn ended is one its person isn't looking at: they are told, quietly,
// where it finished — in their list and, without a sound, on their phone —
// and as something they must know where it ended in an error or was cut.
//
// Told of: the person whose message began the turn, else the conversation's.
// Not a turn they stopped themselves, one that asks them something (that is
// told as what it asks), one that told them itself (notify_user), nor an
// automation's (its goal says when to tell, and its failures are told by
// needs_push.go), a project's (projects_coord_push.go) or the workspace
// agent's (ws_done.go). Not to an xbind from before the two kinds
// ("inbox/2"): there a quiet one has no way to a phone and a turn's end was
// never told.
package main

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// pushFinished: a turn finished (quiet) — here a chat's, the workspace
// agent's in ws_done.go.
const pushFinished = "done"

func init() { turnEndHooks = append(turnEndHooks, notifyTurnRested) }

// notifyTurnRested (turnEndHooks): look again after the grace.
func notifyTurnRested(t *DB, run *Run, why, _, _ string) {
	if run.ParentID != 0 || wsMode() || tileMode() || run.Origin != "chat" {
		return
	}
	switch why {
	case turnAnswered, turnFinished, turnError, turnIncomplete:
	default:
		return // stopped: by a person, who knows
	}
	id := run.ID
	t.AfterCommit(func() {
		ag := projAg()
		if ag == nil || ag.needs == nil {
			return
		}
		if ag.needs.grace <= 0 {
			go ag.turnCheck(id, why)
			return
		}
		time.AfterFunc(ag.needs.grace, func() { ag.turnCheck(id, why) })
	})
}

// turnCheck tells the person of run's ended turn, if it is still the last and
// they haven't seen it.
func (ag *Agent) turnCheck(runID int64, why string) {
	p := ag.needs
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if p == nil || p.inbox(ctx) < inboxTwo {
		return
	}
	run, err := ag.db.getRun(runID)
	if err != nil || !turnEnded(run) {
		return
	}
	n := needsPush{user: ag.db.turnPerson(run), state: pushFinished, ref: fmt.Sprintf("done:%d", run.ID), run: run.ID, root: run.ID,
		link: fmt.Sprintf("#c=%d", run.ID), group: fmt.Sprintf("c=%d", run.ID), groupTitle: groupTitleOf(ag.db, run),
		fingerprint: fmt.Sprint(run.ActivityMs)}
	acl, err := ag.db.loadACL(run.ID)
	if err != nil || !person(n.user) || acl.level(who{kind: whoUser, user: n.user}) < lvViewer || ag.seenBy(run, n.user) {
		return
	}
	head := "Finished"
	switch why {
	case turnError:
		head, n.state, n.ref, n.body = "Failed", needFailed, needsRef(run.ID), "It stopped with an error"
		if e := strings.TrimSpace(plainText(run.Result)); e != "" {
			n.body += ": " + clip(e, 200)
		}
	case turnIncomplete:
		head, n.state, n.ref, n.body = "Stopped early", needFailed, needsRef(run.ID), "It stopped before it was done."
	default:
		if ag.db.toldThisTurn(run) || len(ag.needsPushes(run.ID)) > 0 {
			return
		}
		if n.body = "It has an answer for you."; run.LastRole == "assistant" && run.LastText != "" {
			n.body = clip(run.LastText, lastTextMax)
		}
	}
	n.title = headed(head, groupTitleOf(ag.db, run))
	if !p.admit(&n) || !p.deliver(ag, n) {
		return
	}
	if run, err = ag.db.getRun(runID); err != nil || !turnEnded(run) || fmt.Sprint(run.ActivityMs) != n.fingerprint {
		ag.db.endNotes("", `run=? AND kind=?`, runID, n.state) // a new turn began as it went out
	} else if ag.seenBy(run, n.user) {
		ag.notifyRead(run.ID, n.user)
	}
}

// turnEnded: run rests, its turn ended (not stopped).
func turnEnded(run *Run) bool {
	return run.Status == statusIdle || run.Status == statusDone || run.Status == statusError
}

// seenBy: user has read all of run.
func (ag *Agent) seenBy(run *Run, user string) bool {
	return ag.db.userStates(user, []int64{run.ID})[run.ID].ReadMs >= run.ActivityMs
}

// turnPerson is who asked for run's last turn: the sender of its newest
// request, else (an automation wrote it here) the conversation's owner.
func (d *DB) turnPerson(run *Run) string {
	var who string
	_ = d.q.QueryRow(`SELECT COALESCE(`+metaStr("meta", "sender")+`,'') FROM messages WHERE run_id=? AND role='user' ORDER BY seq DESC LIMIT 1`, run.ID).Scan(&who)
	if person(who) {
		return who
	}
	return run.Owner
}

// toldThisTurn: the turn itself told its person something (notify_user).
func (d *DB) toldThisTurn(run *Run) bool {
	var n int
	_ = d.q.QueryRow(`SELECT count(*) FROM notify_log WHERE root=? AND kind='notify' AND state NOT IN ('unsent','refused','pending')
		AND at_ms>=(SELECT turn_started FROM runs WHERE id=?)*1000`, run.ID, run.ID).Scan(&n)
	return n > 0
}

// headed is a notification's title: what it is, then what it is about, as
// xbind titles its own ("Permission needed — Price watch").
func headed(what, about string) string { return what + " — " + about }
