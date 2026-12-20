package agentjobs

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/term"
)

// covers D346 — a job that is on runs at its due time with nobody there:
// the session it opens is the owner's as a scheduled act (Via cron), xbin
// Agent in its hands-off mode, no saved sign-in, nothing a default session
// wouldn't have; the agent's last answer is the summary; the session is
// ended (into history); the owner gets one push; the next due time is the
// cadence's.
func TestRunAtItsTime(t *testing.T) {
	r := newRig(t)
	v := r.create("alice", "apps/cal", "Nightly deps", "0 9 * * *", "check the deps", StateOn)
	if v.Next != "2026-12-14T09:00:00Z" || v.Every != "every day at 09:00" || v.State != StateOn {
		t.Fatalf("created: %+v", v)
	}
	r.advance(59 * time.Minute)
	if got := r.ses.opened(); len(got) != 0 {
		t.Fatalf("ran early: %v", got)
	}
	r.advance(time.Minute)
	ids := r.ses.opened()
	if len(ids) != 1 {
		t.Fatalf("opened %v", ids)
	}
	<-r.ses.get(ids[0]).prompted
	s := r.ses.get(ids[0])
	want := term.AgentOpen{Cwd: "apps/cal", Provider: "xbin", Mode: "auto", Signin: term.SigninNone, Name: "Nightly deps", Job: v.ID}
	if s.open.Cwd != want.Cwd || s.open.Provider != want.Provider || s.open.Mode != want.Mode || s.open.Signin != want.Signin ||
		s.open.Job != want.Job || s.open.Net != "" || s.open.GPU != "" || s.open.NoAPI || s.open.VM || s.open.LLM != "" || s.open.Deployment != "" ||
		s.open.Resume != "" || s.open.Delegate != nil || s.open.Options != nil || s.open.Name != want.Name {
		t.Fatalf("the open asked for %+v", s.open)
	}
	if s.p.UserID != "alice" || s.p.Via != "cron" || s.p.Component != "" || s.p.Agent != "" || s.p.ReadOnly() || s.p.Owner {
		t.Fatalf("opened as %+v", s.p)
	}
	if s.prompt.Text != "check the deps\n\n[Scheduled job “Nightly deps”: nobody watches this run. When it ends, alice is told, with the first line of your final answer: "+
		"make that line the news. You don't need xbin's notify_user tool for it.]" || s.prompt.From != FromSchedule {
		t.Fatalf("prompt %+v", s.prompt)
	}
	running := r.job("alice", v.ID)
	if running.Running == nil || running.Running.Session != s.id || running.Running.Outcome != OutcomeRunning || running.Running.Trigger != TriggerSchedule {
		t.Fatalf("running: %+v", running.Running)
	}
	if !r.s.IsRun(s.id) || r.s.IsRun("other") {
		t.Fatal("IsRun")
	}
	r.ses.say(s.id, "looking")
	r.ses.tool(s.id)
	r.ses.say(s.id, "All deps are current.\n")
	r.ses.say(s.id, "Nothing to do.")
	r.ses.end(s.id, "end_turn", "")
	run := r.finished("alice", v.ID, OutcomeFinished)
	if run.Summary != "All deps are current.\nNothing to do." || run.Session != s.id || !run.Due.Equal(t0.Add(time.Hour)) || run.End.IsZero() {
		t.Fatalf("the run: %+v", run)
	}
	if !r.ses.get(s.id).killed {
		t.Fatal("the session wasn't ended")
	}
	ps := r.w.pushList()
	if len(ps) != 1 || ps[0].user != "alice" || ps[0].title != "Scheduled job finished — cal" || ps[0].body != "Nightly deps: All deps are current." ||
		ps[0].link != "agent/"+s.id || ps[0].collapse != "agent-job:"+v.ID+":run:"+run.ID {
		t.Fatalf("pushes %+v", ps)
	}
	if after := r.job("alice", v.ID); after.Next != "2026-12-15T09:00:00Z" || after.Running != nil || r.s.IsRun(s.id) {
		t.Fatalf("after: next %s running %+v", after.Next, after.Running)
	}
	// on disk: a restart reads the same job, its run and what it covered
	r.stop()
	r.boot()
	again := r.job("alice", v.ID)
	if len(again.Runs) != 1 || again.Runs[0].Summary != run.Summary || again.Next != "2026-12-15T09:00:00Z" || len(r.ses.opened()) != 1 {
		t.Fatalf("after a restart: %+v (opened %v)", again, r.ses.opened())
	}
}

// covers D346 — a run's session is a run's (IsRun: its events push nothing
// of their own) until the session is gone, not only until its run is over.
// The run ends when this service reads the turn's end from the session's
// log, and term's pump hands that end to the push hook only after the log's
// readers can see it (logOne: the log, then the hook): read and finished
// first, the run's turn end met IsRun false and pushed "Agent finished"
// beside the run's own "Scheduled job finished" (isolated
// TestAgentJobsEndToEnd, once under load). Here the session's kill only
// asks it to end, as term's does: its turn end is read and its run finished
// while the session still runs.
func TestRunSessionIsARunUntilGone(t *testing.T) {
	r := newRig(t)
	r.ses.asyncKill = true
	v := r.create("alice", "apps/cal", "Nightly deps", "0 9 * * *", "check the deps", StateOn)
	r.advance(time.Hour)
	ids := r.ses.opened()
	if len(ids) != 1 {
		t.Fatalf("opened %v", ids)
	}
	<-r.ses.get(ids[0]).prompted
	sid := ids[0]
	r.ses.say(sid, "All deps are current.")
	r.ses.end(sid, "end_turn", "")
	r.finished("alice", v.ID, OutcomeFinished)
	if !r.ses.get(sid).killed {
		t.Fatal("the session wasn't asked to end")
	}
	if !r.s.IsRun(sid) {
		t.Fatal("the run is over and its session still publishes (its turn's end among it): IsRun false, so that end pushes \"Agent finished\" too")
	}
	if ps := r.w.pushList(); len(ps) != 1 || ps[0].title != "Scheduled job finished — cal" {
		t.Fatalf("pushes %+v", ps)
	}
	r.ses.gone(sid)
	r.eventually("the gone session no longer a run's", func() bool { return !r.s.IsRun(sid) })
}

// covers D346 — …and a run's from its open: the run's prompt is taken
// before openRun returns, so an agent that answers at once ends its turn —
// and term hands that end to the push hook — before the run's goroutine
// writes its session down. Its session is a run's before its prompt goes.
func TestRunSessionIsARunFromItsOpen(t *testing.T) {
	r := newRig(t)
	var atEnd []bool // IsRun as the push hook asks it, when the turn's end is published
	r.ses.onPrompt = func(id string) {
		r.ses.say(id, "Done at once.")
		r.ses.end(id, "end_turn", "")
		atEnd = append(atEnd, r.s.IsRun(id))
	}
	v := r.create("alice", "apps/cal", "Quick", "0 9 * * *", "answer at once", StateOn)
	r.advance(time.Hour)
	r.finished("alice", v.ID, OutcomeFinished)
	if len(atEnd) != 1 || !atEnd[0] {
		t.Fatalf("IsRun as the run's turn end was published, before openRun returned: %v; want true (else \"Agent finished\" too)", atEnd)
	}
	if ps := r.w.pushList(); len(ps) != 1 || ps[0].title != "Scheduled job finished — cal" {
		t.Fatalf("pushes %+v", ps)
	}
}

// covers D346 — due times missed while xbind was down are ONE run at start
// (not one per missed tick), within the spread of xbind's start; the next
// due time stays on the cadence.
func TestMissedRunsRunOnce(t *testing.T) {
	r := newRig(t)
	v := r.create("alice", "apps/cal", "Every hour", "@every 1h", "tick", StateOn)
	r.stop()
	r.clk.Advance(5*time.Hour + 10*time.Minute) // five due times pass while it is down
	r.boot()
	at := r.clk.Now()
	spread := r.s.spread(v.ID)
	if spread >= missedSpread {
		t.Fatalf("spread %s", spread)
	}
	if spread > 0 {
		if got := r.ses.opened(); len(got) != 0 {
			t.Fatalf("started before its spread: %v", got)
		}
		r.advance(spread)
	}
	ids := r.ses.opened()
	if len(ids) != 1 {
		t.Fatalf("opened %v", ids)
	}
	r.ses.end(ids[0], "end_turn", "")
	run := r.finished("alice", v.ID, OutcomeFinished)
	if run.Trigger != TriggerMissed || !run.Due.Equal(t0.Add(time.Hour)) {
		t.Fatalf("the run: %+v", run)
	}
	// the next due time is the cadence's next after now: 6 h after it was made
	if j := r.job("alice", v.ID); j.Next != t0.Add(6*time.Hour).Format(time.RFC3339) {
		t.Fatalf("next %s (started %s)", j.Next, at)
	}
	r.advance(30 * time.Minute)
	if n := len(r.ses.opened()); n != 1 {
		t.Fatalf("%d sessions: missed ticks ran again", n)
	}
}

// covers D346 — the spread: missed jobs start at offsets of their own,
// within missedSpread of xbind's start.
func TestMissedSpread(t *testing.T) {
	r := newRig(t)
	seen := map[time.Duration]bool{}
	for i := 0; i < 12; i++ {
		d := r.s.spread(newID())
		if d < 0 || d >= missedSpread {
			t.Fatalf("spread %s outside [0, %s)", d, missedSpread)
		}
		seen[d] = true
	}
	if len(seen) < 6 {
		t.Fatalf("spreads hardly differ: %v", seen)
	}
}

// covers D346 — never twice for one due time: xbind stopping DURING a run
// leaves the run written down with what it covered; the next start ends
// that run (failed, said so, the owner told) and doesn't run the due time
// again.
func TestNoDoubleRunAcrossRestart(t *testing.T) {
	r := newRig(t)
	v := r.create("alice", "apps/cal", "Nightly", "0 9 * * *", "go", StateOn)
	r.advance(time.Hour)
	if len(r.ses.opened()) != 1 {
		t.Fatal("no run")
	}
	r.stop() // the run's session ends with xbind; nothing said yet
	r.clk.Advance(2 * time.Minute)
	r.boot()
	j := r.job("alice", v.ID)
	if j.Running != nil || len(j.Runs) != 1 || j.Runs[0].Outcome != OutcomeFailed || !strings.Contains(j.Runs[0].Reason, "xbind stopped while it ran") {
		t.Fatalf("after the restart: %+v", j)
	}
	if len(r.ses.opened()) != 1 {
		t.Fatalf("the due time ran again: %v", r.ses.opened())
	}
	if ps := r.w.pushList(); len(ps) != 1 || !strings.HasPrefix(ps[0].title, "Scheduled job failed") {
		t.Fatalf("pushes %+v", ps)
	}
	if j.Next != "2026-12-15T09:00:00Z" {
		t.Fatalf("next %s", j.Next)
	}
	r.advance(24 * time.Hour)
	if len(r.ses.opened()) != 2 {
		t.Fatalf("the next day's run: %v", r.ses.opened())
	}
}

// covers D346 — a person's job is on or off; on counts its due times from
// now (nothing missed while off runs); off runs nothing.
func TestOnOff(t *testing.T) {
	r := newRig(t)
	v := r.create("alice", "apps/cal", "Hourly", "@every 1h", "go", StateOff)
	if v.Next != "" {
		t.Fatalf("an off job has a next run: %s", v.Next)
	}
	r.advance(3 * time.Hour)
	if len(r.ses.opened()) != 0 {
		t.Fatal("an off job ran")
	}
	on, err := r.s.SetState("alice", v.ID, StateOn)
	if err != nil || on.Next != r.clk.Now().Add(time.Hour).Format(time.RFC3339) {
		t.Fatalf("on: %+v %v", on, err)
	}
	r.settle()
	if len(r.ses.opened()) != 0 {
		t.Fatal("switching on ran what it missed")
	}
	if _, err := r.s.SetState("bob", v.ID, StateOff); err != ErrNotFound {
		t.Fatalf("another person switched it: %v", err)
	}
}

// covers D346 — the limits: 8 jobs a person per tile (another person's
// and another tile's don't count); a proposal counts too.
func TestPerTileLimit(t *testing.T) {
	r := newRig(t)
	for i := 0; i < MaxPerTile; i++ {
		state := StateOff
		if i%2 == 0 {
			state = StateProposed
		}
		if _, err := r.s.Create("alice", "apps/cal", Spec{Name: "j", Cadence: "@daily", Prompt: "p"}, state, ByPerson, ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.s.Create("alice", "apps/cal", Spec{Name: "ninth", Cadence: "@daily", Prompt: "p"}, StateOff, ByPerson, ""); err == nil || !IsConflict(err) || !strings.Contains(err.Error(), "8 scheduled jobs") {
		t.Fatalf("a ninth: %v", err)
	}
	if _, err := r.s.Create("alice", "apps/b", Spec{Name: "other tile", Cadence: "@daily", Prompt: "p"}, StateOff, ByPerson, ""); err != nil {
		t.Fatal(err)
	}
	r.w.set(func(w *world) { w.people["bob"].Tiles["apps/cal"] = "terminal" })
	if _, err := r.s.Create("bob", "apps/cal", Spec{Name: "bob's", Cadence: "@daily", Prompt: "p"}, StateOff, ByPerson, ""); err != nil {
		t.Fatal(err)
	}
}

// covers D346 — the 15-minute rule is a refusal with a sentence, on create
// and edit alike; the time limit is 1–120 minutes, 30 by default.
func TestSpecRules(t *testing.T) {
	r := newRig(t)
	for _, c := range []struct {
		spec Spec
		says string
	}{
		{Spec{Name: "x", Cadence: "@every 5m", Prompt: "p"}, "at least 15 minutes apart"},
		{Spec{Name: "x", Cadence: "*/10 * * * *", Prompt: "p"}, "at least 15 minutes apart"},
		{Spec{Name: "", Cadence: "@daily", Prompt: "p"}, "needs a name"},
		{Spec{Name: "x", Cadence: "@daily", Prompt: " "}, "needs a prompt"},
		{Spec{Name: "x", Cadence: "@daily", Prompt: "p", Limit: 121}, "1 to 120 minutes"},
		{Spec{Name: "x", Cadence: "@daily", Prompt: "p", Deployment: "Dev!"}, "no deployment name"},
		{Spec{Name: "a\nb", Cadence: "@daily", Prompt: "p"}, "one line"},
		{Spec{Name: "x", Cadence: "@daily", Prompt: strings.Repeat("p", MaxPrompt+1)}, "at most 16 KiB"},
	} {
		if _, err := r.s.Create("alice", "apps/cal", c.spec, StateOn, ByPerson, ""); err == nil || !IsBad(err) || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%+v: %v, want %q", c.spec.Name, err, c.says)
		}
	}
	v := r.create("alice", "apps/cal", "ok", "*/15 * * * *", "p", StateOn)
	if v.Limit != DefaultLimit {
		t.Fatalf("limit %d", v.Limit)
	}
	tooOften := "@every 14m"
	if _, err := r.s.Update("alice", v.ID, Edit{Cadence: &tooOften}); err == nil || !strings.Contains(err.Error(), "15 minutes") {
		t.Fatalf("edit: %v", err)
	}
}

// covers D346 — the workspace-wide cap on runs at once (4 by default): the
// rest wait their turn, oldest due first, judged again when it comes.
func TestRunningCap(t *testing.T) {
	r := newRig(t)
	var ids []string
	for _, tile := range []string{"apps/cal", "apps/b", "apps/c", "apps/d", "apps/e", "apps/f"} {
		ids = append(ids, r.create("alice", tile, tile, "0 9 * * *", "go", StateOn).ID)
	}
	r.advance(time.Hour)
	if n := len(r.ses.opened()); n != MaxRunning {
		t.Fatalf("%d runs at once, want %d", n, MaxRunning)
	}
	queued := 0
	for _, id := range ids {
		if r.job("alice", id).Queued {
			queued++
		}
	}
	if queued != 2 {
		t.Fatalf("%d queued", queued)
	}
	first := r.ses.opened()[0]
	r.ses.end(first, "end_turn", "")
	r.eventually("a fifth run", func() bool { return len(r.ses.opened()) == 5 })
	r.settle()
	for _, id := range r.ses.opened()[1:] {
		r.ses.end(id, "end_turn", "")
	}
	r.eventually("all six", func() bool { return len(r.ses.opened()) == 6 })
	r.ses.end(r.ses.opened()[5], "end_turn", "")
	for _, id := range ids {
		r.finished("alice", id, OutcomeFinished)
	}
}

// covers D346 — three skips in a row for the same reason switch a job off
// and tell its owner once; a different reason starts the count again; the
// workspace's switch never counts (its jobs wait for it).
func TestThreeSkips(t *testing.T) {
	r := newRig(t)
	v := r.create("alice", "apps/cal", "Hourly", "@every 1h", "go", StateOn)
	r.w.set(func(w *world) { w.on = false })
	for i := 0; i < 4; i++ {
		r.advance(time.Hour)
	}
	j := r.job("alice", v.ID)
	if j.State != StateOn || len(j.Runs) != 4 || j.Runs[0].Outcome != OutcomeSkipped || !strings.Contains(j.Runs[0].Reason, "switched off for this workspace") {
		t.Fatalf("with the switch off: %+v", j)
	}
	r.w.set(func(w *world) { w.on = true; w.people["alice"].Tiles["apps/cal"] = "read" })
	r.advance(time.Hour)
	r.advance(time.Hour)
	if j := r.job("alice", v.ID); j.State != StateOn || j.Skips != 2 {
		t.Fatalf("two skips: %+v", j)
	}
	r.advance(time.Hour)
	j = r.job("alice", v.ID)
	if j.State != StateOff || !strings.Contains(j.OffWhy, "may no longer open a terminal on apps/cal") {
		t.Fatalf("three skips: %+v", j)
	}
	ps := r.w.pushList()
	if len(ps) != 1 || ps[0].title != "Scheduled job switched off — cal" || !strings.Contains(ps[0].body, "skipped three times in a row") {
		t.Fatalf("pushes %+v", ps)
	}
	if len(r.ses.opened()) != 0 {
		t.Fatal("a session was started")
	}
	r.advance(5 * time.Hour)
	if j := r.job("alice", v.ID); len(j.Runs) != 7 || len(r.w.pushList()) != 1 {
		t.Fatalf("after it was switched off: %d runs, %d pushes", len(j.Runs), len(r.w.pushList()))
	}
	// switched on again: the count starts over
	r.w.set(func(w *world) { w.people["alice"].Tiles["apps/cal"] = "terminal" })
	if _, err := r.s.SetState("alice", v.ID, StateOn); err != nil {
		t.Fatal(err)
	}
	if j := r.job("alice", v.ID); j.OffWhy != "" || j.Skips != 0 {
		t.Fatalf("on again: %+v", j)
	}
}

// covers D346 — the run-time checks, each failing one a skip with its
// reason, in order; an owner who lost access to the tile since enabling
// never gets a session started.
func TestRunChecks(t *testing.T) {
	cases := []struct {
		name string
		set  func(r *rig, id string)
		key  string
		says string
	}{
		{"the job is off", func(r *rig, id string) { r.s.jobs[id].State = StateOff }, keyOff, "the job is off"},
		{"the job is a proposal", func(r *rig, id string) { r.s.jobs[id].State = StateProposed }, keyOff, "the job is proposed"},
		{"its previous run goes on", func(r *rig, id string) { r.s.jobs[id].Running = &Run{ID: "r0", Start: t0} }, keyRunning, "its previous run (started 2026-12-14 08:00 UTC) was still going"},
		{"the switch is off", func(r *rig, id string) { r.w.on = false }, keySwitch, "switched off for this workspace"},
		{"the owner is gone", func(r *rig, id string) { delete(r.w.people, "alice") }, keyOwner, "no longer exists or is disabled"},
		{"the owner is disabled", func(r *rig, id string) { r.w.people["alice"].Disabled = true }, keyOwner, "no longer exists or is disabled"},
		{"the tile is gone", func(r *rig, id string) { delete(r.w.tiles, "apps/cal") }, keyTile, "the tile apps/cal no longer exists"},
		{"the tile is disabled", func(r *rig, id string) { r.w.tiles["apps/cal"] = "the tile apps/cal is disabled" }, keyTile, "is disabled"},
		{"the owner lost terminal access", func(r *rig, id string) { r.w.people["alice"].Tiles["apps/cal"] = "write" }, keyAccess, "may no longer open a terminal on apps/cal"},
		{"xbin Agent can't serve", func(r *rig, id string) {
			r.w.xbinWhy = "xbin Agent runs on the workspace's language models, and none is connected."
		}, keyXbin, "none is connected"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t)
			v := r.create("alice", "apps/cal", "Nightly", "0 9 * * *", "go", StateOn)
			r.s.mu.Lock()
			r.w.mu.Lock()
			c.set(r, v.ID)
			r.w.mu.Unlock()
			p, key, why := r.s.admit(r.s.jobs[v.ID])
			r.s.mu.Unlock()
			if key != c.key || !strings.Contains(why, c.says) || p.UserID != "" {
				t.Fatalf("admit: %q %q %+v", key, why, p)
			}
			if c.key == keyOff || c.key == keyRunning {
				return // (not left so: the scheduler never meets it at a due time)
			}
			r.advance(time.Hour)
			j := r.job("alice", v.ID)
			if len(j.Runs) != 1 || j.Runs[0].Outcome != OutcomeSkipped || !strings.Contains(j.Runs[0].Reason, c.says) || j.Runs[0].Session != "" {
				t.Fatalf("the due time: %+v", j.Runs)
			}
			if len(r.ses.opened()) != 0 {
				t.Fatal("a session was started")
			}
			if len(r.w.pushList()) != 0 {
				t.Fatal("a skip pushed")
			}
		})
	}
	// all pass: the principal is the owner as a scheduled act
	r := newRig(t)
	v := r.create("alice", "apps/cal", "Nightly", "0 9 * * *", "go", StateOn)
	r.s.mu.Lock()
	p, key, why := r.s.admit(r.s.jobs[v.ID])
	r.s.mu.Unlock()
	if key != "" || why != "" || p.UserID != "alice" || p.Via != auth.ViaScheduled {
		t.Fatalf("admit: %q %q %+v", key, why, p)
	}
}

// covers D346 — access lost between a due time and its turn in the queue:
// judged again at its start, a skip, no session.
func TestJudgedAgainAtItsTurn(t *testing.T) {
	r := newRig(t)
	r.max = 1
	r.stop()
	r.boot()
	a := r.create("alice", "apps/cal", "A", "0 9 * * *", "go", StateOn)
	b := r.create("alice", "apps/b", "B", "0 9 * * *", "go", StateOn)
	r.advance(time.Hour)
	ids := r.ses.opened()
	if len(ids) != 1 {
		t.Fatalf("opened %v", ids)
	}
	first, second := a, b // the one that started, and the one that waits its turn
	if r.ses.get(ids[0]).open.Job == b.ID {
		first, second = b, a
	}
	if !r.job("alice", second.ID).Queued {
		t.Fatal("the second doesn't wait its turn")
	}
	r.w.set(func(w *world) { delete(w.people["alice"].Tiles, second.Tile) })
	r.ses.end(ids[0], "end_turn", "")
	r.finished("alice", first.ID, OutcomeFinished)
	r.eventually("the second skipped", func() bool { j := r.job("alice", second.ID); return len(j.Runs) == 1 })
	if j := r.job("alice", second.ID); j.Runs[0].Outcome != OutcomeSkipped || !strings.Contains(j.Runs[0].Reason, "may no longer open a terminal") || len(r.ses.opened()) != 1 {
		t.Fatalf("the second: %+v, opened %v", j.Runs, r.ses.opened())
	}
}

// covers D346 — a run whose agent asks: "needs you" (told once), back to
// running once answered, then finished — the end's push replaces the
// first (one collapse id).
func TestNeedsYouAnswered(t *testing.T) {
	r := newRig(t)
	v := r.create("alice", "apps/cal", "Ask", "0 9 * * *", "go", StateOn)
	r.advance(time.Hour)
	id := r.ses.opened()[0]
	r.ses.ask(id)
	r.eventually("needs you", func() bool {
		j := r.job("alice", v.ID)
		return j.Running != nil && j.Running.Outcome == OutcomeNeedsYou && j.NeedsYou
	})
	ps := r.w.pushList()
	if len(ps) != 1 || ps[0].title != "Scheduled job needs you — cal" || ps[0].link != "agent/"+id {
		t.Fatalf("pushes %+v", ps)
	}
	r.ses.answer(id)
	r.eventually("working again", func() bool { j := r.job("alice", v.ID); return j.Running != nil && j.Running.Outcome == OutcomeRunning })
	r.ses.say(id, "done")
	r.ses.end(id, "end_turn", "")
	run := r.finished("alice", v.ID, OutcomeFinished)
	ps = r.w.pushList()
	if !run.NeedsYou || len(ps) != 2 || ps[1].collapse != ps[0].collapse {
		t.Fatalf("the run %+v, pushes %+v", run, ps)
	}
}

// covers D346 — a run that waits for its person past its time limit is
// stopped: the turn cancelled, the session ended, said with the limit.
func TestNeedsYouTimesOut(t *testing.T) {
	r := newRig(t)
	v := r.create("alice", "apps/cal", "Ask", "0 9 * * *", "go", StateOn)
	r.advance(time.Hour)
	id := r.ses.opened()[0]
	r.ses.ask(id)
	r.eventually("needs you", func() bool {
		j := r.job("alice", v.ID)
		return j.Running != nil && j.Running.Outcome == OutcomeNeedsYou
	})
	r.clk.Advance(29 * time.Minute)
	if r.ses.get(id).cancels != 0 {
		t.Fatal("cancelled early")
	}
	r.clk.Advance(time.Minute)
	run := r.finished("alice", v.ID, OutcomeStopped)
	if run.Reason != "it reached its time limit of 30 minutes while it waited for you" || r.ses.get(id).cancels != 1 || !r.ses.get(id).killed {
		t.Fatalf("the run %+v", run)
	}
	if ps := r.w.pushList(); len(ps) != 2 || ps[1].title != "Scheduled job stopped — cal" {
		t.Fatalf("pushes %+v", ps)
	}
}

// covers D346 — a turn that doesn't end after its cancel: the session is
// ended CancelWait later, the run stopped.
func TestTimeLimitKills(t *testing.T) {
	r := newRig(t)
	r.ses.onCancel = func(string) {} // an agent that ignores the cancel
	two := 120
	v := r.create("alice", "apps/cal", "Long", "0 9 * * *", "go", StateOn)
	if _, err := r.s.Update("alice", v.ID, Edit{Limit: &two}); err != nil {
		t.Fatal(err)
	}
	r.advance(time.Hour)
	id := r.ses.opened()[0]
	r.clk.Advance(2 * time.Hour)
	r.eventually("the cancel", func() bool { return r.ses.get(id).cancels == 1 })
	r.clk.Advance(30 * time.Second)
	run := r.finished("alice", v.ID, OutcomeStopped)
	if run.Reason != "it reached its time limit of 2 hours" || !r.ses.get(id).killed {
		t.Fatalf("the run %+v", run)
	}
}

// The time limit holds against an agent that takes no cancel at all: one
// whose cancel never returns (it reads nothing, so the send blocks) is
// ended CancelWait after the limit all the same. The order is forced: the
// clock moves only once the cancel is inside the agent and stuck there.
func TestTimeLimitKillsThroughABlockedCancel(t *testing.T) {
	r := newRig(t)
	entered, stuck := make(chan struct{}), make(chan struct{})
	t.Cleanup(func() { close(stuck) })
	r.ses.onCancel = func(string) { close(entered); <-stuck }
	two := 120
	v := r.create("alice", "apps/cal", "Long", "0 9 * * *", "go", StateOn)
	if _, err := r.s.Update("alice", v.ID, Edit{Limit: &two}); err != nil {
		t.Fatal(err)
	}
	r.advance(time.Hour)
	id := r.ses.opened()[0]
	r.clk.Advance(2 * time.Hour)
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("the limit sent no cancel")
	}
	r.clk.Advance(30 * time.Second)
	run := r.finished("alice", v.ID, OutcomeStopped)
	if run.Reason != "it reached its time limit of 2 hours" || !r.ses.get(id).killed {
		t.Fatalf("the run %+v", run)
	}
}

// covers D346 — failures: a turn that errs (its reason), a session that
// ends mid-turn, a session that can't open, one that takes no prompt.
func TestRunFails(t *testing.T) {
	r := newRig(t)
	v := r.create("alice", "apps/cal", "F", "@every 1h", "go", StateOn)
	r.advance(time.Hour)
	r.ses.end(r.ses.opened()[0], "error", "Internal error: this demo's request budget (300) is used up")
	if run := r.finished("alice", v.ID, OutcomeFailed); run.Reason != "Internal error: this demo's request budget (300) is used up" {
		t.Fatalf("an erring turn: %+v", run)
	}
	r.advance(time.Hour)
	r.ses.crash(r.ses.opened()[1])
	if run := r.finished("alice", v.ID, OutcomeFailed); run.Reason != "its session ended before its turn did" {
		t.Fatalf("a crash: %+v", run)
	}
	r.ses.mu.Lock()
	r.ses.openErr = errNope
	r.ses.mu.Unlock()
	r.advance(time.Hour)
	if run := r.finished("alice", v.ID, OutcomeFailed); run.Reason != "its session couldn't start: nope" || run.Session != "" {
		t.Fatalf("an open refused: %+v", run)
	}
	r.ses.mu.Lock()
	r.ses.openErr, r.ses.promptErr = nil, errNope
	r.ses.mu.Unlock()
	r.advance(time.Hour)
	if run := r.finished("alice", v.ID, OutcomeFailed); !strings.Contains(run.Reason, "took no prompt") || !r.ses.get(r.ses.opened()[2]).killed {
		t.Fatalf("no prompt: %+v", run)
	}
	if n := len(r.w.pushList()); n != 4 {
		t.Fatalf("%d pushes for 4 runs", n)
	}
	if j := r.job("alice", v.ID); j.State != StateOn {
		t.Fatal("failed runs switched the job off") // (only skips do)
	}
}

// A run's end is recorded first and its owner told after, outside the
// service's lock: "settled" must mean told. Settle used to return between
// the two — TestRunFails then counted "3 pushes for 4 runs" on two cores.
// The telling is held here: Settle must wait for it.
func TestSettleWaitsForTheTelling(t *testing.T) {
	r := newRig(t)
	v := r.create("alice", "apps/cal", "S", "@every 1h", "go", StateOn)
	r.advance(time.Hour)
	held := make(chan struct{})
	release := sync.OnceFunc(func() { r.w.set(func(w *world) { w.holdPush = nil }); close(held) })
	t.Cleanup(release) // a failure below must not leave the telling held (the rig's stop waits for it)
	r.w.set(func(w *world) { w.holdPush = held })
	r.ses.end(r.ses.opened()[0], "error", "nope")
	r.eventually("the run recorded", func() bool {
		j, err := r.s.Get("alice", v.ID)
		return err == nil && j.Running == nil && len(j.Runs) == 1
	})
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	err := r.s.Settle(ctx)
	cancel()
	if err == nil {
		t.Fatalf("Settle said settled while the run's owner was still being told (%d pushes)", len(r.w.pushList()))
	}
	release()
	r.settle()
	if n := len(r.w.pushList()); n != 1 {
		t.Fatalf("%d pushes once settled", n)
	}
}

// covers D346 — Run now: judged now (refused with the reason, nothing
// recorded), queued like a due run, its schedule unchanged; one run of a
// job at a time.
func TestRunNow(t *testing.T) {
	r := newRig(t)
	v := r.create("alice", "apps/cal", "N", "0 9 * * *", "go", StateOn)
	if _, err := r.s.RunNow("bob", v.ID); err != ErrNotFound {
		t.Fatalf("another person: %v", err)
	}
	if _, err := r.s.RunNow("alice", v.ID); err != nil {
		t.Fatal(err)
	}
	r.settle()
	ids := r.ses.opened()
	if len(ids) != 1 {
		t.Fatalf("opened %v", ids)
	}
	if _, err := r.s.RunNow("alice", v.ID); err == nil || !IsConflict(err) || !strings.Contains(err.Error(), "still going") {
		t.Fatalf("while it runs: %v", err)
	}
	r.ses.end(ids[0], "end_turn", "")
	run := r.finished("alice", v.ID, OutcomeFinished)
	if run.Trigger != TriggerNow || !run.Due.IsZero() {
		t.Fatalf("the run %+v", run)
	}
	if j := r.job("alice", v.ID); j.Next != "2026-12-14T09:00:00Z" {
		t.Fatalf("its schedule moved: %s", j.Next)
	}
	if _, err := r.s.SetState("alice", v.ID, StateOff); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.RunNow("alice", v.ID); err == nil || !strings.Contains(err.Error(), "the job is off") {
		t.Fatalf("an off job: %v", err)
	}
	if j := r.job("alice", v.ID); len(j.Runs) != 1 {
		t.Fatalf("a refused Run now was recorded: %+v", j.Runs)
	}
	r.w.set(func(w *world) { w.on = false })
	if _, err := r.s.SetState("alice", v.ID, StateOn); err != ErrOff {
		t.Fatalf("on with the switch off: %v", err)
	}
	if _, err := r.s.Create("alice", "apps/cal", Spec{Name: "x", Cadence: "@daily", Prompt: "p"}, StateOff, ByPerson, ""); err != ErrOff {
		t.Fatalf("create with the switch off: %v", err)
	}
}

// covers D346 — removing a job ends its run's session; its file goes.
func TestRemove(t *testing.T) {
	r := newRig(t)
	v := r.create("alice", "apps/cal", "R", "0 9 * * *", "go", StateOn)
	r.advance(time.Hour)
	id := r.ses.opened()[0]
	if err := r.s.Remove("bob", v.ID); err != ErrNotFound {
		t.Fatalf("another person: %v", err)
	}
	if err := r.s.Remove("alice", v.ID); err != nil {
		t.Fatal(err)
	}
	r.eventually("the session ended", func() bool { return r.ses.get(id).killed })
	r.stop()
	r.boot()
	if _, err := r.s.Get("alice", v.ID); err != ErrNotFound || len(r.s.List("alice", "")) != 0 {
		t.Fatalf("after a restart: %v", err)
	}
}

// covers D346 — events: every change is told to its owner alone.
func TestEventsAreTheOwners(t *testing.T) {
	r := newRig(t)
	r.create("alice", "apps/cal", "E", "0 9 * * *", "go", StateOn)
	r.w.mu.Lock()
	evs := append([]Event(nil), r.w.events...)
	r.w.mu.Unlock()
	if len(evs) == 0 || evs[0].Op != "changed" || evs[0].Owner != "alice" || evs[0].Tile != "apps/cal" {
		t.Fatalf("events %+v", evs)
	}
	if !evs[0].VisibleTo(auth.Principal{UserID: "alice", Via: "session"}) || evs[0].VisibleTo(auth.Principal{UserID: "bob", Via: "session"}) ||
		evs[0].VisibleTo(auth.Principal{Owner: true}) || !evs[0].VisibleTo(auth.Principal{UserID: "alice", Component: "apps/cal", Via: "terminal"}) {
		t.Fatal("VisibleTo")
	}
}

// covers D346 — a due time taken from the queue is its run's until the run
// is written down: a pass in between (a kick: another job's change, a run
// that ended) never takes it again. (Found by the race detector's runs at
// -count=20: two sessions for one due time.)
func TestNoDoubleRunWhileStarting(t *testing.T) {
	r := newRig(t)
	hold, held := make(chan struct{}), make(chan struct{}, 4)
	var release sync.Once
	free := func() { release.Do(func() { close(hold) }) }
	defer free() // (a failing run lets its runs go before the rig's Close waits for them)
	r.s.mu.Lock()
	r.s.beforeRun = func(string) { held <- struct{}{}; <-hold }
	r.s.mu.Unlock()
	v := r.create("alice", "apps/cal", "Once", "0 9 * * *", "go", StateOn)
	r.clk.Advance(time.Hour)
	<-held // its run is on its way, not yet written down
	r.s.Kick()
	r.s.Kick()
	select {
	case <-held:
		free()
		t.Fatal("a second run of the same due time was launched")
	case <-time.After(200 * time.Millisecond): // (the passes the kicks caused had their chance)
	}
	free()
	r.settle()
	if n := len(r.ses.opened()); n != 1 {
		t.Fatalf("%d sessions for one due time", n)
	}
	r.ses.end(r.ses.opened()[0], "end_turn", "")
	r.finished("alice", v.ID, OutcomeFinished)
	if j := r.job("alice", v.ID); len(j.Runs) != 1 {
		t.Fatalf("runs %+v", j.Runs)
	}
}
