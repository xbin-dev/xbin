package main

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
)

// covers D438 — what is over before it was told is not told, or is taken back:
// a notification that comes after its end would stand for good, for nothing
// would end it again. Each kind here is raised, ends at the moment in between
// that is worst for it, and only then goes on its way.

// hold keeps what is told under ref from going out: queued says it is on its
// way (it waits in the line), let lets it go and returns once it has gone.
func hold(p *needsPusher, ref string) (queued func() bool, let func()) {
	wait, leave := p.inLine(ref)
	wait()
	last := func() chan struct{} { p.mu.Lock(); defer p.mu.Unlock(); return p.lines[ref] }
	mine := last()
	return func() bool { return last() != mine }, func() {
		leave()
		wait, leave := p.inLine(ref)
		wait()
		leave()
	}
}

func TestEndedBeforeItIsTold(t *testing.T) {
	type world struct {
		*notesFix
		cx      *coordFix
		schedID int64
		run     int64
	}
	tx := func(w *world, fn func(t *DB, p *Project, k *ProjectTask)) {
		w.Helper()
		if err := w.ag.db.Tx(func(t *DB) error {
			p, err := t.getProject(w.cx.p.ID)
			if err != nil {
				return err
			}
			k, err := t.taskByN(p.ID, 1)
			if err == nil {
				fn(t, p, k)
			}
			return err
		}); err != nil {
			w.Fatal(err)
		}
	}
	good := func(w *world, run int64) {
		_ = w.ag.db.Tx(func(t *DB) error { r, _ := t.getRun(run); runTurnEnd(t, r, turnAnswered, "", ""); return nil })
	}
	pr := func(w *world, sha string) {
		raw, _ := json.Marshal([]TaskPR{{Repo: "acme/web", Number: 4, State: "open", HeadSHA: sha}})
		tx(w, func(t *DB, p *Project, k *ProjectTask) {
			_ = t.setTask(k.ID, map[string]any{"phase": phasePR, "prs": string(raw)})
			k, _ = t.taskByN(p.ID, 1)
			onTaskChange(t, p, k, "prs")
		})
	}
	event := func(kind string, body map[string]any) func(w *world) {
		return func(w *world) {
			tx(w, func(t *DB, p *Project, k *ProjectTask) { addProjectEvent(t, p.ID, k.N, kind, body, true, "") })
		}
	}
	merged := func(w *world) {
		tx(w, func(t *DB, p *Project, k *ProjectTask) {
			k.Phase = phaseMerged
			_ = t.setTask(k.ID, map[string]any{"phase": k.Phase})
			onTaskChange(t, p, k, "phase")
		})
	}
	needsRefOf := func(w *world) string { return fmt.Sprintf("needs:%d", w.run) }
	digest := func(kind string) func(w *world) string {
		return func(w *world) string { return projectRef(w.cx.p.ID, 1, kind) }
	}
	schedule := func(w *world) string { return fmt.Sprintf("failed:schedule:%d", w.schedID) }
	check := func(w *world) { w.ag.needs.check(w.ag, w.run) }
	idle := func(w *world) { w.status(w.run, statusIdle, "", "") }
	failRun := func(w *world) { w.status(w.run, statusError, "upstream 500", "") }

	cases := []struct {
		name    string
		project bool
		raise   func(w *world)
		tell    func(w *world) // nil: raise does, by itself
		ref     func(w *world) string
		end     func(w *world)
	}{
		{"question answered", false, func(w *world) { w.status(w.run, statusWaiting, "Which day?", "") }, check, needsRefOf, idle},
		{"approval given", false, func(w *world) { w.status(w.run, statusWaiting, "", parkOn("approval", "p1")) }, check, needsRefOf, func(w *world) { w.status(w.run, statusRunning, "", "") }},
		{"another run of the schedule went well", false, failRun, check, schedule, func(w *world) { good(w, w.notesFix.run("schedule", w.schedID, false)) }},
		{"the schedule deleted", false, failRun, check, schedule, func(w *world) { w.do(asAlice, "DELETE", fmt.Sprintf("/schedules/%d", w.schedID), nil, 200) }},
		{"the schedule switched off", false, failRun, check, schedule, func(w *world) {
			w.do(asAlice, "PUT", fmt.Sprintf("/schedules/%d", w.schedID), map[string]any{"enabled": false}, 200)
		}},
		{"the conversation deleted", false, failRun, check, schedule, func(w *world) { w.do(asAlice, "DELETE", fmt.Sprintf("/runs/%d", w.run), nil, 200) }},
		{"a chat's turn, and the next one", false, func(w *world) {
			_, _ = w.ag.db.q.Exec(`UPDATE runs SET origin='chat', activity_ms=? WHERE id=?`, nowMs(), w.run)
		}, func(w *world) { w.ag.turnCheck(w.run, turnAnswered) }, func(w *world) string { return fmt.Sprintf("done:%d", w.run) }, func(w *world) { w.status(w.run, statusRunning, "", "") }},

		{"handed, and settled", true, func(w *world) {
			tx(w, func(t *DB, p *Project, k *ProjectTask) { settleYouTx(t, p, k, srcCoordinator, "look at it") })
		}, nil, needsRefOf, func(w *world) {
			tx(w, func(t *DB, p *Project, k *ProjectTask) { settleDoneTx(t, p, k, "bob", "done") })
		}},
		{"ready for review, and merged", true, event(pevPRReady, map[string]any{"sha": "aaa1"}), nil, digest(pushPRReady), merged},
		{"stuck, and new commits", true, event(pevCIStuck, map[string]any{"sha": "aaa1"}), nil, digest(pushCIStuck), func(w *world) { pr(w, "bbb2") }},
		{"stuck, and the checks pass", true, event(pevCIStuck, map[string]any{"sha": "aaa1"}), nil, digest(pushCIStuck), event(pevPRReady, map[string]any{"sha": "aaa1"})},
		{"a workspace failed, and made", true, func(w *world) {
			tx(w, func(t *DB, p *Project, k *ProjectTask) {
				setWS(t, p, k, wsFailed, "no sandbox")
				addProjectEvent(t, p.ID, k.N, pevWorkspace, map[string]any{"text": "it failed"}, true, "")
			})
		}, nil, digest(pushTaskFailed), func(w *world) {
			tx(w, func(t *DB, p *Project, k *ProjectTask) { setWS(t, p, k, wsReady, "") })
		}},
		{"a coding agent failed, and went well", true, func(w *world) {
			_, _ = w.ag.db.q.Exec(`UPDATE runs SET engine=? WHERE id=?`, engineHarness, w.run)
			event(pevTaskState, map[string]any{"why": turnError})(w)
		}, nil, digest(pushTaskFailed), func(w *world) { good(w, w.run) }},
		{"all done, and a new task", true, func(w *world) {
			_, _ = w.ag.db.q.Exec(`UPDATE project_tasks SET phase='merged'`)
			event(pevMerged, map[string]any{})(w)
		}, nil, func(w *world) string { return projectRef(w.cx.p.ID, 0, pushAllDone) }, func(w *world) {
			k, _ := w.cx.addTask(w.T, w.cx.p, 2, "alice")
			_ = w.ag.db.Tx(func(t *DB) error { p, _ := t.getProject(w.cx.p.ID); onTaskChange(t, p, k, "created"); return nil })
		}},
	}
	for _, c := range cases {
		// on its way: it is about to be sent as it ends. before: nobody has looked yet (the grace), as it ends.
		for _, when := range []string{"on its way", "before"} {
			if when == "before" && c.tell == nil {
				continue // (raised, it is on its way)
			}
			t.Run(c.name+", "+when, func(t *testing.T) {
				w := &world{}
				if c.project {
					w.cx = newCoordFix(t)
					w.notesFix = &notesFix{T: t, ag: w.cx.ag, l: withWire(w.cx.ag, 0)}
					k, r := w.cx.addTask(t, w.cx.p, 1, "alice")
					_ = w.ag.db.setTask(k.ID, map[string]any{"ws": wsReady, "phase": phaseOpen})
					w.run = r.ID
				} else {
					w.notesFix = newNotesFix(t)
					var err error
					if w.schedID, err = w.ag.db.createSchedule(&Schedule{Name: "digest", Cron: "@every 1h", Goal: "go", Owner: "alice", Visibility: visPrivate, Class: classInternal}); err != nil {
						t.Fatal(err)
					}
					w.run = w.notesFix.run("schedule", w.schedID, false)
				}
				ref := c.ref(w)
				queued, let := hold(w.ag.needs, ref)
				if when == "before" {
					c.raise(w)
					c.end(w)
					let()
					c.tell(w)
				} else {
					c.raise(w)
					told := make(chan struct{})
					if c.tell != nil {
						go func() { c.tell(w); close(told) }()
					} else {
						close(told)
					}
					waitFor(t, "it is on its way", queued)
					c.end(w)
					let()
					<-told
				}
				waitFor(t, "nothing of it to stand", func() bool { // (one that went is looked at again, and taken back)
					var live int
					_ = w.ag.db.q.QueryRow(`SELECT count(*) FROM notify_log WHERE ref=? AND `+liveNote, ref).Scan(&live)
					r := w.l.row("alice", ref)
					return live == 0 && (r == nil || r.over)
				})
			})
		}
	}
}

// A failure is told all the same when nothing ended it: whatever else its
// schedule's runs did, and once, however many of them failed meanwhile.
func TestFailureToldWhenNothingEndedIt(t *testing.T) {
	fx := newNotesFix(t)
	one, two, other := fx.run("schedule", 7, false), fx.run("schedule", 7, false), fx.run("schedule", 8, false)
	fx.status(one, statusError, "upstream 500", "")
	fx.status(two, statusError, "upstream 500", "")
	_ = fx.ag.db.Tx(func(t *DB) error { r, _ := t.getRun(other); runTurnEnd(t, r, turnAnswered, "", ""); return nil })
	for i := 0; i < 2; i++ {
		for _, id := range []int64{one, two} {
			fx.told(id, "failed failed:schedule:7", "alice")
		}
	}
	if r := fx.l.row("alice", "failed:schedule:7"); r.sends != 1 {
		t.Fatalf("told %d times", r.sends)
	}
	// one the last process hadn't told yet is told by the next (notifyBoot)
	three := fx.run("schedule", 9, false)
	fx.status(three, statusError, "upstream 500", "")
	fx.ag.notifyBoot(context.Background())
	waitFor(t, "told after a restart", func() bool {
		return fx.l.stands("alice") == "failed failed:schedule:7, failed failed:schedule:9"
	})
}
