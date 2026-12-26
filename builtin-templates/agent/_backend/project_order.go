// project_order.go — which of a project's waiting tasks starts next, and the
// newest thing of its feed for a list of projects (API-projects.md §Projects
// and tasks). A task waits as its start in project_queue, which the pump
// takes oldest row first (project_queue.go): another order is the same rows'
// contents in other places — the row ids of the starts stay, each start moves
// to the place it was given — so a build from before this keeps the order too.
package main

import (
	"net/http"
	"slices"

	xbin "github.com/xbin-dev/xbin/sdk"
)

func init() {
	routeTables = append(routeTables, func() []routeDef {
		return []routeDef{{"POST /projects/{pid}/tasks/order", needAny, projectNeed(lvParticipant, handleOrderTask)}}
	})
}

// waitingLine is the tasks of project pid whose start waits, the next one first.
func (d *DB) waitingLine(pid int64) []int64 {
	out := []int64{}
	for _, in := range d.queuedInputs(pid, 0) {
		if in.Kind == "start" && !slices.Contains(out, in.N) {
			out = append(out, in.N)
		}
	}
	return out
}

// orderStart puts task n's start before task `before`'s (0: last), in the
// caller's transaction; the line as it is then. A task that waits no longer
// is a refusal: it has started meanwhile.
func (d *DB) orderStart(pid, n, before int64) ([]int64, error) {
	var starts []taskInput
	for _, in := range d.queuedInputs(pid, 0) {
		if in.Kind == "start" {
			starts = append(starts, in)
		}
	}
	at := slices.IndexFunc(starts, func(in taskInput) bool { return in.N == n })
	if at < 0 {
		return nil, perr(http.StatusConflict, "task #%d doesn't wait to start any more", n)
	}
	moved := slices.Delete(slices.Clone(starts), at, at+1)
	to := len(moved)
	if before != 0 {
		if to = slices.IndexFunc(moved, func(in taskInput) bool { return in.N == before }); to < 0 {
			return nil, perr(http.StatusConflict, "task #%d doesn't wait to start any more", before)
		}
	}
	moved = slices.Insert(moved, to, starts[at])
	// (dedupe is unique per project: every row that changes goes first, then each comes back in its place)
	for i := range starts {
		if starts[i].ID != moved[i].ID {
			if _, err := d.q.Exec(`DELETE FROM project_queue WHERE id=?`, starts[i].ID); err != nil {
				return nil, err
			}
		}
	}
	for i, in := range moved {
		if id := starts[i].ID; id != in.ID {
			if _, err := d.q.Exec(`INSERT INTO project_queue (id, project_id, n, kind, text, source, sender, hold_park, dedupe, created)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, pid, in.N, in.Kind, in.Text, in.Source, in.Sender, b2i(in.HoldPark), in.Dedupe, in.Created); err != nil {
				return nil, err
			}
		}
	}
	return d.waitingLine(pid), nil
}

// handleOrderTask: POST /projects/{pid}/tasks/order {n, before?}.
func handleOrderTask(w http.ResponseWriter, r *http.Request) {
	p, _ := projectOf(r)
	var body struct {
		N      int64 `json:"n"`
		Before int64 `json:"before"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	if body.N <= 0 || body.Before < 0 || body.N == body.Before {
		xbin.WriteError(w, 400, "need {n, before?}: a waiting task, and the one it goes before (none: last)")
		return
	}
	var line []int64
	err := projAg().db.Tx(func(t *DB) error {
		var err error
		if line, err = t.orderStart(p.ID, body.N, body.Before); err != nil {
			return err
		}
		emitProject(t, p.ID, "task", body.N)
		return nil
	})
	if err != nil {
		writeProjErr(w, err)
		return
	}
	xbin.WriteJSON(w, 200, map[string]any{"items": line})
}

// ProjectLast is a project's newest event as a list says it: the event, and
// the title of the task it is about.
type ProjectLast struct {
	ProjectEvent
	Title string `json:"title,omitempty"`
}

// projectLast is pid's newest event (nil: none).
func (d *DB) projectLast(pid int64) *ProjectLast {
	var last int64
	if d.q.QueryRow(`SELECT COALESCE(MAX(id), 0) FROM project_events WHERE project_id=?`, pid).Scan(&last) != nil || last == 0 {
		return nil
	}
	evs := d.projectEvents(pid, last-1, 1)
	if len(evs) == 0 {
		return nil
	}
	l := &ProjectLast{ProjectEvent: evs[0]}
	if l.N != 0 {
		_ = d.q.QueryRow(`SELECT title FROM project_tasks WHERE project_id=? AND n=?`, pid, l.N).Scan(&l.Title)
	}
	return l
}
