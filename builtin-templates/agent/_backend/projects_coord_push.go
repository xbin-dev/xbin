// projects_coord_push.go — a project's runs among what needs a person
// (API-projects.md §The coordinator, "Needs and pushes"): GET /needs items of a
// project's run carry project {id, name, n} (n 0: a coordinator); GET
// /projects/{pid}/needs is the same list for one project; a push about a
// task (a question, an approval, a failure) is titled "<project> — <task>";
// and the project's digest pushes — pr-ready (a task's pull request went
// green), task-failed (a task's turn or workspace failed), ci-stuck (CI
// kept failing past the day's fixes), all-done (every task of the project
// finished) — go to the person whose task it is, through the same pusher
// (its per-person budget and dedupe), one for each task and kind (projectRef;
// all-done: the project's). That every task is done is quiet; what is theirs
// to review, failed or is stuck stands until it no longer is (notify_ends.go).
package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	xbin "github.com/xbin-dev/xbin/sdk"
)

func init() { projectEventHooks = append(projectEventHooks, coordDigest) }

// handleProjectNeeds is GET /projects/{pid}/needs: /needs, for the
// project's runs (its tasks — those handed to or blocked on a person too —
// and the caller's coordinator).
func handleProjectNeeds(w http.ResponseWriter, r *http.Request) {
	p, _ := projectOf(r)
	items, err := needsItems(callerOf(r), "r.origin=? AND r.origin_id=?", originProject, p.ID)
	if err != nil {
		xbin.WriteError(w, 500, err.Error())
		return
	}
	xbin.WriteJSON(w, 200, map[string]any{"items": items})
}

// withNeedsProject adds project {id, name, n} to a /needs item of a
// project's run x (a task's number; 0 for a coordinator).
func withNeedsProject(d *DB, item map[string]any, x *Run) map[string]any {
	if x == nil || x.Origin != originProject || !d.features {
		return item
	}
	ref := d.projectRefOf(x)
	if ref == nil {
		return item
	}
	p, err := d.getProject(ref.ID)
	if err != nil {
		return item
	}
	item["project"] = map[string]any{"id": p.ID, "name": p.Name, "n": ref.N}
	return item
}

// projectPushTitle is a push's title for root's conversation: a project's
// task's starts with the project's name. A coordinator's doesn't — its
// title ("Coordinator — <project>") names the project already.
func projectPushTitle(d *DB, root *Run, title string) string {
	if root == nil || root.Origin != originProject || !d.features || d.projectRefOf(root).isCoordinator() {
		return title
	}
	p, err := d.getProject(root.OriginID)
	if err != nil {
		return title
	}
	return clip(p.Name, 60) + " — " + title
}

// groupTitleOf is the inbox group's title of root's conversation (D347):
// its title, a project task's after its project's name — with a dash, as
// xbind's own notices and this tile's pushes are titled.
func groupTitleOf(d *DB, root *Run) string {
	title := orStr(strings.TrimSpace(root.Title), fmt.Sprintf("Conversation %d", root.ID))
	if root.Origin != originProject || !d.features || d.projectRefOf(root).isCoordinator() {
		return title
	}
	if p, err := d.getProject(root.OriginID); err == nil {
		return clip(p.Name, 60) + " — " + title
	}
	return title
}

// Digest pushes' kinds (the notification's kind; its CollapseID:
// projectRef).
const (
	pushPRReady    = "pr-ready"
	pushTaskFailed = "task-failed"
	pushCIStuck    = "ci-stuck"
	pushAllDone    = "all-done"
)

// coordDigest (projectEventHooks): an event worth a push sends one, after
// the commit, to the person whose task it is — while they still take part
// in the project.
func coordDigest(t *DB, p *Project, ev *ProjectEvent) {
	user := ev.CoordUser
	if !person(user) || projAg() == nil || projAg().needs == nil {
		return
	}
	var k *ProjectTask
	if ev.N > 0 {
		k, _ = t.taskByN(p.ID, ev.N)
	}
	var body struct {
		Text string `json:"text"`
		Why  string `json:"why"`
		SHA  string `json:"sha"`
	}
	_ = json.Unmarshal(ev.Body, &body)
	text := clip(plainText(body.Text), 200)
	// its place in the person's inbox is the project's (D347), wherever it opens
	n := needsPush{user: user, title: clip(p.Name, 60), link: fmt.Sprintf("#proj=%d", p.ID),
		group: fmt.Sprintf("proj=%d", p.ID), groupTitle: p.Name}
	if k != nil {
		n.title += " — " + clip(plainText(k.Title), 80)
		if k.RunID != 0 {
			n.run, n.root, n.link = k.RunID, k.RunID, fmt.Sprintf("#c=%d", k.RunID)
		}
	}
	head := ""
	switch {
	case ev.Kind == pevPRReady && k != nil:
		t.endNotes("", `run=? AND kind='`+pushCIStuck+`'`, k.RunID) // its checks pass
		head, n.state, n.body, n.fingerprint = "Ready for review", pushPRReady, "Its pull request's checks passed: ready for review.", fmt.Sprintf("%d:%s", k.N, body.SHA)
	case ev.Kind == pevCIStuck && k != nil:
		head, n.state, n.body, n.fingerprint = "CI needs you", pushCIStuck, orStr(text, "Its CI keeps failing."), fmt.Sprintf("%d:%s", k.N, body.SHA)
	case k != nil && (ev.Kind == pevTaskState && body.Why == turnError && coordHarnessRun(t, k) || ev.Kind == pevWorkspace && ev.Wake && k.WS == wsFailed):
		// a built-in task's failed turn has its push already (the run's
		// "failed", needs_push.go); a coding agent's and a workspace's don't
		of := "turn" // what makes it good: a turn that ends well, or the workspace made (notify_ends.go)
		if ev.Kind == pevWorkspace {
			of = "ws"
		}
		head, n.state, n.body, n.fingerprint = "Failed", pushTaskFailed, "It failed.", fmt.Sprintf("%s:%d:%d", of, k.N, ev.ID)
		if text != "" {
			n.body = "It failed: " + text
		}
	case k != nil && (ev.Kind == pevMerged || ev.Kind == pevClosed || ev.Kind == pevTaskCancel || ev.Kind == pevTaskState):
		done, total, last := projectAllDone(t, p)
		if !done {
			return
		}
		head, n.state, n.title, n.link, n.run, n.root = "All done", pushAllDone, clip(p.Name, 60), fmt.Sprintf("#proj=%d", p.ID), 0, 0
		n.body, n.fingerprint = fmt.Sprintf("All %d of its tasks are finished.", total), fmt.Sprintf("%d:%d", total, last)
	default:
		return
	}
	if t.projectLevel(coordWho(user), p.ID) < lvParticipant {
		return
	}
	n.title = headed(head, n.title)
	n.ref = projectRef(p.ID, ev.N, n.state)
	if n.state == pushAllDone {
		n.ref = projectRef(p.ID, 0, n.state)
	}
	n.id = t.logNotify(n.row(n.note(projAg().needs.inboxNow()), notePending)) // with the event: what ends it from here on finds it (notify_ends.go)
	t.AfterCommit(func() { go sendDigest(n) })
}

// coordHarnessRun: task k's conversation is answered by a coding agent.
func coordHarnessRun(t *DB, k *ProjectTask) bool {
	if k.RunID == 0 {
		return false
	}
	run, err := t.getRun(k.RunID)
	return err == nil && run.Engine == engineHarness
}

// projectAllDone: every task of p (one at least, a deleted one aside) is
// finished — its board column done: merged, closed, done, or its run
// cancelled with its workspace not waiting for a person (taskDerived) —
// with how many and the newest's number (the push's fingerprint: a new
// task makes it news again). One query: it runs at every task's turn end.
func projectAllDone(t *DB, p *Project) (bool, int, int64) {
	var total, open int
	var last int64
	if t.q.QueryRow(`SELECT count(*), COALESCE(MAX(k.n), 0), COALESCE(SUM(CASE WHEN k.phase IN ('merged','closed','done')
		OR (k.ws NOT IN ('pending','queued','preparing','signin','failed','blocked') AND r.status='canceled') THEN 0 ELSE 1 END), 0)
		FROM project_tasks k LEFT JOIN runs r ON r.id=k.run_id WHERE k.project_id=? AND k.phase<>'deleted'`, p.ID).
		Scan(&total, &last, &open) != nil || total == 0 || open > 0 {
		return false, 0, 0
	}
	return true, total, last
}

// sendDigest sends one digest push through the pusher's budget and dedupe.
func sendDigest(n needsPush) {
	ag := projAg()
	if ag == nil || ag.needs == nil {
		return
	}
	if !ag.needs.admit(&n) {
		ag.db.dropNote(n.id)
	} else if !ag.needs.deliver(ag, n) { // its level by its kind (autoLevel)
		ag.needs.forget(n.ref) // it was not said
	}
}
