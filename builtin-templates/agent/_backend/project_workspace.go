package main

import "time"

// The project's workspace as the page shows it (ProjectView.Workspace):
// derived on every read from the project's own sandbox and repo jobs and
// workspaceReady — like a task's state, nothing is stored.
const (
	wpPending  = "pending"  // nothing under way yet
	wpQueued   = "queued"   // its job waits for the worker
	wpCreating = "creating" // a job runs: the sandbox, the clones
	wpReady    = "ready"
	wpFailed   = "failed" // the last of its jobs failed and none runs
)

// ProjectWorkspace: the state of the project's own workspace (its sandbox
// and its repos' clones). Since is when the wait began (ms; 0 once ready),
// Step a short word for what is under way, Waiting the title of the
// starter task that is made once it is ready ("" none, or already made).
type ProjectWorkspace struct {
	State   string `json:"state"`
	Since   int64  `json:"since,omitempty"`
	Step    string `json:"step,omitempty"`
	Waiting string `json:"waiting,omitempty"`
}

// workspaceDerived derives p's workspace state; nil for a project that has
// no workspace of its own (a team's definition).
func (d *DB) workspaceDerived(p *Project) *ProjectWorkspace {
	if p.Kind == projTeam {
		return nil
	}
	w := &ProjectWorkspace{State: wpPending, Since: p.CreatedMs}
	if r, ok := d.starterOf(p.ID); ok && r.Build == stWait {
		w.Waiting = starterTitle
	}
	if workspaceReady(d, p) {
		w.State, w.Since, w.Step = wpReady, 0, ""
		return w
	}
	var failed *ProjectJob
	var first int64 // the earliest live job's start: the wait since
	for _, j := range d.jobsWhere(`WHERE project_id=? AND task_id=0 AND kind IN (?, ?) ORDER BY id`, p.ID, pjSandbox, pjRepo) {
		step := "sandbox"
		if j.Kind == pjRepo {
			step = "repos"
		}
		switch j.State {
		case pjRunning:
			w.State, w.Step = wpCreating, step
		case pjQueued, pjWaiting:
			if w.State != wpCreating {
				w.State, w.Step = wpQueued, step
			}
		case pjFailed:
			failed = j
			continue
		default:
			continue
		}
		if first == 0 || j.Created < first {
			first = j.Created
		}
		failed = nil // a job after the failed one is under way
	}
	if w.State == wpPending && failed != nil {
		w.State, w.Since = wpFailed, failed.Updated
	}
	if first > 0 && (w.State == wpQueued || w.State == wpCreating) {
		w.Since = first
	}
	if w.Since <= 0 {
		w.Since = time.Now().UnixMilli()
	}
	return w
}
