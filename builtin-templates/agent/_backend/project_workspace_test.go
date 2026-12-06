package main

import (
	"testing"
	"time"
)

// The project's workspace is derived from its sandbox and repo jobs and
// workspaceReady: waiting while a job queues, creating (with the time it
// has been going) while one runs, ready once laid out, failed when the
// last job failed — and the starter task's title is carried while task #1
// is yet to be made, so the page can show a placeholder card.
func TestWorkspaceDerived(t *testing.T) {
	d := newTestDB(t)
	p := &Project{Name: "Web", Slug: "web", Kind: projPersonal, Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, SCM: "apps/scm-github"}
	if err := d.insertProject(p); err != nil {
		t.Fatal(err)
	}
	if err := d.insertRepo(&ProjectRepo{ProjectID: p.ID, Slug: "web", Repo: "acme/web", State: "pending"}); err != nil {
		t.Fatal(err)
	}
	if err := d.putStarter(p.ID, starterRec{Build: stWait, By: "alice"}); err != nil {
		t.Fatal(err)
	}
	view := func() *ProjectWorkspace {
		t.Helper()
		got, err := d.getProject(p.ID)
		if err != nil {
			t.Fatal(err)
		}
		v := d.projectView(got, lvOwner)
		if v.Workspace == nil {
			t.Fatal("no workspace in the view")
		}
		return v.Workspace
	}

	if w := view(); w.State != wpPending || w.Waiting != starterTitle || w.Since == 0 {
		t.Fatalf("before any job: %+v", w)
	}

	j, err := d.queueJob(p.ID, 0, "", pjSandbox, "alice", 0)
	if err != nil {
		t.Fatal(err)
	}
	ago := nowMs() - 190_000 // it has waited 3m 10s
	_, _ = d.q.Exec(`UPDATE project_jobs SET created_ms=? WHERE id=?`, ago, j.ID)
	if w := view(); w.State != wpQueued || w.Since != ago || w.Step != "sandbox" || w.Waiting != starterTitle {
		t.Fatalf("queued: %+v", w)
	}
	if age := time.Since(time.UnixMilli(view().Since)); age < 3*time.Minute {
		t.Fatalf("age %v", age)
	}

	_, _ = d.q.Exec(`UPDATE project_jobs SET state='running' WHERE id=?`, j.ID)
	if w := view(); w.State != wpCreating || w.Since != ago {
		t.Fatalf("running: %+v", w)
	}

	_, _ = d.q.Exec(`UPDATE project_jobs SET state='failed', updated_ms=? WHERE id=?`, nowMs(), j.ID)
	if w := view(); w.State != wpFailed || w.Since == 0 {
		t.Fatalf("failed: %+v", w)
	}

	// laid out, the repo not cloned yet: its clone job is what runs
	_, _ = d.q.Exec(`UPDATE projects SET sandbox_ref='apps/cs/sbx1', dir='/work' WHERE id=?`, p.ID)
	rj, _ := d.queueJob(p.ID, 0, "web", pjRepo, "alice", 0)
	_, _ = d.q.Exec(`UPDATE project_jobs SET state='running' WHERE id=?`, rj.ID)
	if w := view(); w.State != wpCreating || w.Step != "repos" {
		t.Fatalf("cloning: %+v", w)
	}

	_, _ = d.q.Exec(`UPDATE project_jobs SET state='done' WHERE id=?`, rj.ID)
	_, _ = d.q.Exec(`UPDATE project_repos SET state='ready' WHERE project_id=?`, p.ID)
	if w := view(); w.State != wpReady || w.Since != 0 {
		t.Fatalf("ready: %+v", w)
	}

	// task #1 made: no placeholder to show any more
	_ = d.putStarter(p.ID, starterRec{Build: stDone, By: "alice"})
	if w := view(); w.Waiting != "" {
		t.Fatalf("after the starter: %+v", w)
	}
}
