// sandbox_jobs_left.go — the jobs a conversation leaves running when it
// lets go of a sandbox (detached, or deleted everywhere) or is deleted
// itself: recorded killed, and a KILL sent to each one's process group, best
// effort and in the background (split from sandbox_jobs.go).
package main

import (
	"context"
	"time"
)

// --- a detached sandbox's jobs ----------------------------------------------------------

// stopDetachedJobs, inside the transaction that stores root's bindings
// (storeBinding): the conversation's jobs still running in a sandbox it no
// longer has — detached, or deleted everywhere — are recorded killed, and
// once the change commits each gets a KILL to its process group, best effort
// and in the background (killJobs): the change never waits for a manager.
func (d *DB) stopDetachedJobs(root int64, before, after Config) {
	var left []leftJob
	for _, b := range bindingsOf(before) {
		if _, still := after.sandboxBinding(b.Ref); still {
			continue
		}
		for _, j := range d.jobsIn(root, b.Ref) {
			d.jobEnded(j, "killed", nil, "")
			left = append(left, leftJob{j, sbxUserOf(binderWho(b.By))})
		}
	}
	if len(left) > 0 {
		d.AfterCommit(func() { go killJobs(left) })
	}
}

// bindingsOf is every sandbox cfg has: the attached ones, and the active one.
func bindingsOf(c Config) []SandboxBinding {
	out := append([]SandboxBinding(nil), c.Attached...)
	if c.Sandbox != nil {
		if _, ok := attachedRef(c, c.Sandbox.Ref); !ok {
			out = append(out, *c.Sandbox)
		}
	}
	return out
}

// jobsIn is a conversation's jobs still running in one sandbox.
func (d *DB) jobsIn(root int64, ref string) []*sbxJob {
	rows, err := d.q.Query(`SELECT `+jobCols+` FROM sandbox_jobs WHERE root_id=? AND ref=? AND state IN ('starting','running') ORDER BY job`, root, ref)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []*sbxJob
	for rows.Next() {
		if j, err := scanJob(rows); err == nil {
			out = append(out, j)
		}
	}
	return out
}

// --- a deleted conversation's jobs ----------------------------------------------------

// killJobsTimeout bounds stopping what a deleted conversation left running.
var killJobsTimeout = 30 * time.Second

// leftJob is a job a delete leaves running, and the person its kill is sent
// for (who bound its sandbox; "" = the tile itself).
type leftJob struct {
	job  *sbxJob
	user string
}

// jobsLeftBy is what deleting runs would leave running in sandboxes: the
// running jobs of those that are conversations (jobs are numbered per root).
func (ag *Agent) jobsLeftBy(ids []int64) []leftJob {
	var out []leftJob
	for _, id := range ids {
		jobs := ag.db.jobList(id, true, 1000)
		if len(jobs) == 0 {
			continue
		}
		cfg, _ := ag.db.runConfig(id)
		for _, j := range jobs {
			user := ""
			if b, ok := cfg.sandboxBinding(j.Ref); ok {
				user = sbxUserOf(binderWho(b.By))
			}
			out = append(out, leftJob{j, user})
		}
	}
	return out
}

// killJobs ends the commands a deleted conversation (or a detached sandbox)
// left running: KILL to each one's process group, best effort and bounded —
// it runs after the change has answered, and how they ended is already
// recorded (or nothing is left to record it in). Archiving a conversation
// leaves them running.
func killJobs(jobs []leftJob) {
	ctx, cancel := context.WithTimeout(context.Background(), killJobsTimeout)
	defer cancel()
	for _, l := range jobs {
		j := l.job
		var conn toolEnv
		conn, id, err := sbxDialRef(j.Ref, l.user)
		if j.Ref == localRef && tileMode() { // this machine's (toolenv.go)
			conn, id, err = jobEnv(Config{}, j)
		}
		if err != nil {
			continue
		}
		eid := j.Exec
		if eid == "" { // its start was cut short: find it by its clientId
			execs, err := conn.ExecList(ctx, id)
			if err != nil {
				if !gone(err) {
					logf("job %d of #%d: %v", j.Job, j.Root, err)
				}
				continue
			}
			for _, ex := range execs {
				if ex.ClientID == j.clientID() && ex.State == "running" {
					eid = ex.ID
				}
			}
			if eid == "" {
				continue
			}
		}
		if err := conn.ExecSignal(ctx, id, eid, "KILL", true); err != nil && !gone(err) {
			logf("job %d of #%d: KILL: %v", j.Job, j.Root, err)
		}
	}
}
