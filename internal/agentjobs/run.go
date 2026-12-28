package agentjobs

// run.go — a run from its slot to its end. Its checks are made again when
// its turn comes (start.go); the run is written down (Covered, Running)
// before its session opens; then its session's log is followed:
//
//   - its agent asking the person something (a permission request, a
//     question) makes the run "needs you" — the owner is told once — until
//     the person answers in the session;
//   - its time limit (the job's, 30 minutes by default) cancels the turn,
//     and ends the session if the turn hasn't ended CancelWait later;
//   - the turn's end is the outcome: finished (the agent's last answer is
//     the summary), failed (with the reason), stopped (its time limit, or
//     a person);
//   - the session is then ended — its transcript stays in the tile's
//     history like any session's — and the owner gets one push.

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
)

// launch runs q in a goroutine of its own (Close waits a little for them;
// a run's session ends with xbind, and the next start says so).
func (s *Service) launch(q queued) {
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.runOne(q)
	}()
}

func (s *Service) runOne(q queued) {
	if h := s.beforeRun; h != nil {
		h(q.id)
	}
	s.mu.Lock()
	launched := func() { s.launches--; s.cond.Broadcast() } // under s.mu
	delete(s.starting, q.id)                                // written down below, or skipped: Running, or Covered, says so from here
	j := s.jobs[q.id]
	if j == nil {
		launched()
		s.mu.Unlock()
		s.Kick()
		return
	}
	now := s.clock.Now().UTC()
	p, key, why := s.admit(j) // again, now: what it waited for may have changed
	if why != "" {
		if q.trigger != TriggerNow {
			s.cover(j, q.due, now)
		}
		ev, tell := s.skipLocked(j, Run{Trigger: q.trigger, Due: q.due}, key, why, now)
		launched()
		s.mu.Unlock()
		s.emit(ev)
		tell()
		s.Kick()
		return
	}
	run := Run{ID: newID(), Trigger: q.trigger, Due: q.due, Start: now, Outcome: OutcomeRunning}
	if q.trigger != TriggerNow {
		s.cover(j, q.due, now)
	}
	j.Running, j.Skips, j.SkipKey, j.Updated = &run, 0, "", now
	s.save(j) // before its session opens: a due time is never run twice
	a := &active{run: run}
	s.active[j.ID] = a
	snap := j.clone()
	s.mu.Unlock()
	s.emit(changedOf(snap))
	s.log.Info("agent job run starts", "job", snap.ID, "tile", snap.Tile, "owner", snap.Owner, "run", run.ID, "trigger", q.trigger)

	sid, why := s.openRun(s.ctx, p, snap)
	limit := time.Duration(snap.Limit) * time.Minute
	limitT := s.clock.NewTimer(limit) // set before the run counts as launched: a test's clock moves only after (Settle)

	s.mu.Lock()
	a.session = sid // (a run's session since its open: openRun, IsRun)
	if j := s.jobs[q.id]; j != nil && j.Running != nil && j.Running.ID == run.ID && sid != "" {
		j.Running.Session = sid
		s.save(j)
	}
	run.Session = sid
	launched()
	s.mu.Unlock()
	if why != "" {
		limitT.Stop()
		s.releaseWhenGone(sid)
		s.finish(q.id, run.ID, OutcomeFailed, why, "")
		return
	}
	s.emit(Event{Op: "changed", ID: snap.ID, Tile: snap.Tile, Owner: snap.Owner, State: snap.State})
	s.watch(q.id, run.ID, sid, limitT, limit)
}

func changedOf(j *Job) Event {
	return Event{Op: "changed", ID: j.ID, Tile: j.Tile, Owner: j.Owner, State: j.State}
}

// watch follows the run's session to its turn's end; limitT fires at its
// time limit.
func (s *Service) watch(id, runID, sid string, limitT Timer, limit time.Duration) {
	ses := s.env.Sessions
	var cursor uint64
	var answer strings.Builder
	var failWhy string
	needs, byLimit := false, false
	defer limitT.Stop()
	var killC <-chan time.Time // after the limit's cancel: when the session is ended regardless
	var killT Timer
	defer func() {
		if killT != nil {
			killT.Stop()
		}
	}()
	end := func(outcome, why string) {
		ses.Kill(sid) // the session ends; its transcript goes to history (term.Manager's teardown)
		s.releaseWhenGone(sid)
		s.finish(id, runID, outcome, why, summaryOf(answer.String()))
	}
	limitWords := func() string {
		w := "it reached its time limit of " + durWords(limit)
		if needs {
			w += " while it waited for you"
		}
		return w
	}
	ended := false
	for {
		next, done, err := ses.AgentWait(sid)
		if err != nil {
			ended = true
		}
		var evs []agent.Event
		if err == nil {
			evs, cursor, _, _ = ses.AgentEvents(sid, cursor)
		}
		for _, e := range evs {
			switch e.Type {
			case agent.EvMessageDelta:
				var d struct{ Role, Text, Parent string }
				if json.Unmarshal(e.Data, &d) == nil && d.Role != "user" && d.Parent == "" && answer.Len() < 2*MaxSummary {
					answer.WriteString(d.Text)
				}
			case agent.EvToolCall:
				var d struct{ Parent string }
				if json.Unmarshal(e.Data, &d) == nil && d.Parent == "" {
					answer.Reset() // its answer is what it says after its last step
				}
			case agent.EvStatus:
				var d struct{ Status, Detail string }
				if json.Unmarshal(e.Data, &d) == nil && d.Status == agent.StatusError && d.Detail != "" {
					failWhy = d.Detail
				}
			case agent.EvPermissionRequest, agent.EvElicitRequest:
				needs = true
				s.needsYou(id, runID, sid, true)
			case agent.EvPermissionResolved, agent.EvElicitResolved:
				if info, ok := ses.Info(sid); !ok || info.Pending+info.Questions == 0 {
					s.needsYou(id, runID, sid, false)
				}
			case agent.EvTurnEnd:
				var d struct {
					StopReason string `json:"stopReason"`
					Error      string `json:"error"`
				}
				_ = json.Unmarshal(e.Data, &d)
				switch d.StopReason {
				case "end_turn", "":
					end(OutcomeFinished, "")
				case "max_tokens", "max_turn_requests":
					end(OutcomeFinished, "its agent stopped early: "+d.StopReason)
				case "cancelled":
					if byLimit {
						end(OutcomeStopped, limitWords())
					} else {
						end(OutcomeStopped, stoppedByPerson)
					}
				default:
					why := d.Error
					if why == "" {
						why = failWhy
					}
					if why == "" {
						why = "its turn ended with an error (" + d.StopReason + ")"
					}
					end(OutcomeFailed, why)
				}
				return
			}
		}
		if ended && s.ctx.Err() != nil {
			return // xbind stops: its session ended with it, which the next start says (New)
		}
		if ended {
			s.releaseWhenGone(sid)
			why := "its session ended before its turn did"
			switch {
			case byLimit:
				s.finish(id, runID, OutcomeStopped, limitWords(), summaryOf(answer.String()))
				return
			case failWhy != "":
				why += ": " + failWhy
			}
			s.finish(id, runID, OutcomeFailed, why, summaryOf(answer.String()))
			return
		}
		select {
		case <-next:
		case <-done:
			ended = true // the last events are read once more above
		case <-limitT.C():
			byLimit = true
			// the kill's wait is set before the cancel is sent, and the
			// cancel goes on its own: the wait counts from when the limit
			// was reached, and an agent that takes no cancel (it reads
			// nothing: the send blocks) is ended all the same
			killT = s.clock.NewTimer(s.cfg.CancelWait)
			killC = killT.C()
			go func() { _ = ses.AgentCancel(sid) }()
		case <-killC:
			ses.Kill(sid)
			killC = nil
		case <-s.ctx.Done():
			return // xbind stops: the session ends with it, and the next start says so (New)
		}
	}
}

// stoppedByPerson is the reason of a run its person stopped: they know.
const stoppedByPerson = "a person stopped it"

// needsYou marks the run as waiting for its person (on) or working again.
// Each time it begins to wait its owner is told; answered — in its session,
// from a terminal, on a phone — what they were told is done.
func (s *Service) needsYou(id, runID, sid string, on bool) {
	s.mu.Lock()
	j := s.jobs[id]
	if j == nil || j.Running == nil || j.Running.ID != runID {
		s.mu.Unlock()
		return
	}
	want := OutcomeRunning
	if on {
		want = OutcomeNeedsYou
	}
	if j.Running.Outcome == want {
		s.mu.Unlock()
		return
	}
	j.Running.Outcome = want
	if on {
		j.Running.NeedsYou = true
	}
	j.Updated = s.clock.Now().UTC()
	s.save(j)
	snap := j.clone()
	s.mu.Unlock()
	s.emit(changedOf(snap))
	switch {
	case !on:
		s.told(snap, collapseOf(snap.ID, runID), false)
	case s.env.Notify != nil:
		s.env.Notify(Notice{User: snap.Owner, Tile: snap.Tile, Job: snap.ID, JobName: snap.Name, Title: "Scheduled job needs you — " + baseOf(snap.Tile),
			Body: snap.Name + ": its agent asks you something", Link: "agent/" + sid, Collapse: collapseOf(snap.ID, runID), Needs: true})
	}
}

// finish ends the run runID of job id: its outcome on the job, its slot
// free, the owner told.
func (s *Service) finish(id, runID, outcome, why, summary string) {
	if s.ctx.Err() != nil {
		return // xbind stops: the run stays written down, and the next start ends it (New)
	}
	s.mu.Lock()
	if a := s.active[id]; a != nil && a.run.ID == runID {
		delete(s.active, id)
	}
	j := s.jobs[id]
	var snap *Job
	var r Run
	if j != nil && j.Running != nil && j.Running.ID == runID {
		r = *j.Running
		r.End, r.Outcome, r.Reason, r.Summary = s.clock.Now().UTC(), outcome, clip(why, MaxReason), summary
		j.Running = nil
		j.addRun(r)
		j.Updated = r.End
		s.save(j)
		snap = j.clone()
		s.telling++ // recorded, its owner not told yet: the service is not settled (Settle)
	}
	s.cond.Broadcast()
	s.mu.Unlock()
	if snap != nil {
		s.log.Info("agent job run ended", "job", id, "run", runID, "outcome", outcome, "why", why)
		s.emit(changedOf(snap))
		s.tellEnd(snap, r)
	}
	s.Kick()         // a queued run takes the slot
	if snap != nil { // after the kick: Settle never sees "told" before the kick it must also wait for
		s.mu.Lock()
		s.telling--
		s.cond.Broadcast()
		s.mu.Unlock()
	}
}

// told says that what j's owner was told is done: ref, one notice (a
// Collapse); "" every one that says something is stuck; with all, every one.
func (s *Service) told(j *Job, ref string, all bool) {
	if s.env.Done != nil {
		s.env.Done(j.Owner, j.Tile, j.ID, ref, all)
	}
}

// tellEnd is the run's one push: how it ended. (A run that waited for its
// person was told under the same collapse id: this replaces it.) A job on
// NotifyFailures says nothing of a run that finished without needing its
// person: its agent told them itself (notify_user), or there was nothing
// to tell. A run that finished ends what was said of the ones that hadn't.
// A failure is the job's, not the run's: one notice, the latest, so a job
// that fails every hour stands before its owner once.
func (s *Service) tellEnd(j *Job, r Run) {
	if r.Outcome == OutcomeFinished {
		s.told(j, "", false)
	}
	if s.env.Notify == nil {
		return
	}
	title, body := "Scheduled job finished — ", j.Name
	collapse, quiet := collapseOf(j.ID, r.ID), true
	switch r.Outcome {
	case OutcomeFinished:
		if j.notifyMode() == NotifyFailures && !r.NeedsYou {
			return
		}
		if line := firstLine(r.Summary); line != "" {
			body += ": " + line
		}
	case OutcomeFailed:
		title, body = "Scheduled job failed — ", j.Name+": "+r.Reason
	case OutcomeStopped:
		title, body = "Scheduled job stopped — ", j.Name+": "+r.Reason
	default:
		return
	}
	if r.Outcome != OutcomeFinished && r.Reason != stoppedByPerson {
		s.told(j, collapse, false) // (a run that waited, then failed: the job's notice says it now)
		collapse, quiet = "agent-job:"+j.ID+":failed", false
	}
	link := "agent-jobs/" + j.ID
	if r.Session != "" {
		link = "agent/" + r.Session
	}
	s.env.Notify(Notice{User: j.Owner, Tile: j.Tile, Job: j.ID, JobName: j.Name, Title: title + baseOf(j.Tile), Body: clip(body, 300),
		Link: link, Collapse: collapse, Quiet: quiet})
}

func collapseOf(job, run string) string { return "agent-job:" + job + ":run:" + run }

// Notice is what a job tells its owner: a run's end, a run that waits for
// them (Needs), the job switched off. Link is workspace-relative:
// agent/<session> for a run with a session, agent-jobs/<job> otherwise;
// a later notice with the same Collapse replaces it (a run's end replaces
// its "needs you"). Quiet: nothing is asked of them — a run went well, or
// they stopped it; any other stands until Env.Done says it is done.
type Notice struct {
	User, Tile, Job, JobName string
	Title, Body, Link        string
	Collapse                 string
	Needs                    bool
	Quiet                    bool
}

// summaryOf is the agent's last answer, trimmed and capped.
func summaryOf(s string) string { return clip(strings.TrimSpace(s), MaxSummary) }

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	return clip(s, 200)
}
