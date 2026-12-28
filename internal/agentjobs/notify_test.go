package agentjobs

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// covers D347 — a new job's notify is "failures": a run that finishes
// quietly tells nobody (its agent tells its person itself, with the door's
// notify_user, when the job's condition is met); one that fails, is
// stopped, or asks its person still does — and its prompt says which
// applies.
func TestNotifyFailures(t *testing.T) {
	r := newRig(t)
	v, err := r.s.Create("alice", "apps/cal", Spec{Name: "Price", Cadence: "0 9 * * *", Prompt: "tell me if ACME < 100"}, StateOn, ByPerson, "")
	if err != nil {
		t.Fatal(err)
	}
	if v.Notify != NotifyFailures {
		t.Fatalf("a new job's notify: %q", v.Notify)
	}
	run := func() string {
		t.Helper()
		before := len(r.ses.opened())
		r.advance(24 * time.Hour)
		ids := r.ses.opened()
		if len(ids) != before+1 {
			t.Fatalf("opened %v", ids)
		}
		return ids[len(ids)-1]
	}
	// the first run: finished, quietly
	id := run()
	<-r.ses.get(id).prompted
	if p := r.ses.get(id).prompt.Text; p != "tell me if ACME < 100\n\n[Scheduled job “Price”: nobody watches this run. alice hears of it only if it goes wrong or you ask them something. "+
		"When what this job looks for is there, tell them with xbin's notify_user tool — and only then. Your final answer is kept with the run either way.]" {
		t.Fatalf("prompt: %q", p)
	}
	r.ses.say(id, "ACME is at 120: nothing to tell.")
	r.ses.end(id, "end_turn", "")
	if run := r.finished("alice", v.ID, OutcomeFinished); run.Summary != "ACME is at 120: nothing to tell." {
		t.Fatalf("the run: %+v", run)
	}
	if ps := r.w.pushList(); len(ps) != 0 {
		t.Fatalf("a quiet run told its person: %+v", ps)
	}
	// a failed one does
	id = run()
	r.ses.end(id, "refusal", "the model refused")
	r.finished("alice", v.ID, OutcomeFailed)
	if ps := r.w.pushList(); len(ps) != 1 || !strings.HasPrefix(ps[0].title, "Scheduled job failed — ") {
		t.Fatalf("a failed run: %+v", ps)
	}
	// one that asks: told when it waits, and its end replaces that
	id = run()
	r.ses.ask(id)
	r.eventually("needs you", func() bool {
		j := r.job("alice", v.ID)
		return j.Running != nil && j.Running.Outcome == OutcomeNeedsYou
	})
	r.ses.answer(id)
	r.eventually("working again", func() bool { j := r.job("alice", v.ID); return j.Running != nil && j.Running.Outcome == OutcomeRunning })
	r.ses.end(id, "end_turn", "")
	r.finished("alice", v.ID, OutcomeFinished)
	ps := r.w.pushList()
	if len(ps) != 3 || !ps[1].n.Needs || ps[2].collapse != ps[1].collapse || !strings.HasPrefix(ps[2].title, "Scheduled job finished — ") {
		t.Fatalf("a run that asked: %+v", ps)
	}
	// stopped at its limit
	id = run()
	r.clk.Advance(30 * time.Minute)
	r.finished("alice", v.ID, OutcomeStopped)
	if ps := r.w.pushList(); len(ps) != 4 || !strings.HasPrefix(ps[3].title, "Scheduled job stopped — ") {
		t.Fatalf("a stopped run: %+v", ps)
	}
	_ = id
}

// covers D347 — a job from before the setting (its file names none) keeps
// "always": every run's end is told, as before; switching it is the
// person's edit.
func TestNotifyExistingJobsKeepAlways(t *testing.T) {
	r := newRig(t)
	v := r.create("alice", "apps/cal", "Old", "0 9 * * *", "go", StateOn)
	// as a D346 xbind wrote it: no notify
	path := filepath.Join(r.root, "data", "agent-jobs", v.ID+".json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	delete(m, "notify")
	raw, _ = json.Marshal(m)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	r.stop()
	r.boot()
	if j := r.job("alice", v.ID); j.Notify != NotifyAlways {
		t.Fatalf("an existing job reads %q", j.Notify)
	}
	r.advance(time.Hour)
	id := r.ses.opened()[0]
	<-r.ses.get(id).prompted
	if p := r.ses.get(id).prompt.Text; !strings.Contains(p, "When it ends, alice is told") {
		t.Fatalf("prompt: %q", p)
	}
	r.ses.say(id, "done")
	r.ses.end(id, "end_turn", "")
	r.finished("alice", v.ID, OutcomeFinished)
	if ps := r.w.pushList(); len(ps) != 1 || ps[0].body != "Old: done" {
		t.Fatalf("an existing job's run: %+v", ps)
	}
	// an edit that leaves notify alone keeps it as it was (on disk too: none)
	name := "Older"
	if j, err := r.s.Update("alice", v.ID, Edit{Name: &name}); err != nil || j.Notify != NotifyAlways {
		t.Fatalf("an edit: %+v %v", j, err)
	}
	if raw, _ := os.ReadFile(path); strings.Contains(string(raw), `"notify"`) {
		t.Fatalf("an edit wrote notify: %s", raw)
	}
	f := NotifyFailures
	if j, err := r.s.Update("alice", v.ID, Edit{Notify: &f}); err != nil || j.Notify != NotifyFailures {
		t.Fatalf("switching it: %+v %v", j, err)
	}
	bad := "never"
	if _, err := r.s.Update("alice", v.ID, Edit{Notify: &bad}); err == nil || !IsBad(err) {
		t.Fatalf("notify never: %v", err)
	}
}

// covers D347 — the routes carry the setting: a person's new job without
// one is "failures", with one as chosen; a terminal's proposal too; PATCH
// changes it (the person's own act); anything else is refused.
func TestNotifyRoutes(t *testing.T) {
	r := newRig(t)
	code, out := r.call(aliceSession, "POST", "/agent/jobs", map[string]any{"tile": "apps/cal", "name": "a", "cadence": "@daily", "prompt": "p"})
	if code != 200 || out["notify"] != NotifyFailures {
		t.Fatalf("a new job: %d %v", code, out)
	}
	id := out["id"].(string)
	code, out = r.call(aliceSession, "POST", "/agent/jobs", map[string]any{"tile": "apps/cal", "name": "b", "cadence": "@daily", "prompt": "p", "notify": "always"})
	if code != 200 || out["notify"] != NotifyAlways {
		t.Fatalf("a job that tells every run: %d %v", code, out)
	}
	if code, out = r.call(aliceTerminal, "POST", "/agent/jobs", map[string]any{"name": "c", "cadence": "@daily", "prompt": "p"}); code != 200 ||
		out["notify"] != NotifyFailures || out["state"] != StateProposed {
		t.Fatalf("a proposal: %d %v", code, out)
	}
	if code, out = r.call(aliceSession, "POST", "/agent/jobs", map[string]any{"tile": "apps/cal", "name": "d", "cadence": "@daily", "prompt": "p", "notify": "sometimes"}); code != 400 {
		t.Fatalf("notify sometimes: %d %v", code, out)
	}
	if code, out = r.call(aliceSession, "PATCH", "/agent/jobs/"+id, map[string]any{"notify": "always"}); code != 200 || out["notify"] != NotifyAlways {
		t.Fatalf("PATCH notify: %d %v", code, out)
	}
	if code, _ = r.call(aliceTerminal, "PATCH", "/agent/jobs/"+id, map[string]any{"notify": "failures"}); code != 403 {
		t.Fatalf("a terminal's PATCH: %d", code)
	}
}

// covers D438 — what ends what a job's owner was told: an answer, wherever it
// was given; a run that goes well; Run now, the job switched on, its removal,
// its tile's delete. A failure is one notice a job, the latest; a run the
// person stopped is no failure.
func TestNotifiedUntilDone(t *testing.T) {
	r := newRig(t)
	v := r.create("alice", "apps/cal", "N", "@every 1h", "go", StateOn)
	stands := func(when, want string) {
		t.Helper()
		if got := r.w.standing(); got != want {
			t.Fatalf("%s: %q stands, want %q", when, got, want)
		}
	}
	run := func() string {
		t.Helper()
		r.advance(time.Hour)
		ids := r.ses.opened()
		return ids[len(ids)-1]
	}
	waits := func(on bool) {
		t.Helper()
		r.eventually("waiting", func() bool {
			j := r.job("alice", v.ID)
			return j.Running != nil && (j.Running.Outcome == OutcomeNeedsYou) == on
		})
	}
	const needs, failed, stopped, done = "Scheduled job needs you — cal", "Scheduled job failed — cal", "Scheduled job stopped — cal", "(Scheduled job finished — cal)"

	// it asks, is answered (the session's own event: whoever answered), asks
	// again: told each time, and each answer ends it
	id := run()
	for range 2 {
		r.ses.ask(id)
		waits(true)
		stands("it asks", needs)
		r.ses.answer(id)
		waits(false)
		r.eventually("answered", func() bool { return r.w.standing() == "" })
	}
	r.ses.end(id, "end_turn", "")
	r.finished("alice", v.ID, OutcomeFinished)
	stands("it finished", done)
	r.w.set(func(w *world) { w.stands = nil })

	// it fails three times, once while it waits: one notice, then a good run ends it
	for i := range 3 {
		id = run()
		if i == 1 {
			r.ses.ask(id)
			waits(true)
		}
		r.ses.end(id, "refusal", "no")
		r.finished("alice", v.ID, OutcomeFailed)
		stands("failed", failed)
	}
	r.ses.end(run(), "end_turn", "")
	r.finished("alice", v.ID, OutcomeFinished)
	stands("a good run", done)
	r.w.set(func(w *world) { w.stands = nil })

	// Run now is the retry: it ends the failure as it starts
	r.ses.end(run(), "refusal", "no")
	r.finished("alice", v.ID, OutcomeFailed)
	if _, err := r.s.RunNow("alice", v.ID); err != nil {
		t.Fatal(err)
	}
	r.settle()
	stands("run now", "")
	ids := r.ses.opened()
	r.ses.end(ids[len(ids)-1], "cancelled", "") // …which its person stops: they know
	r.finished("alice", v.ID, OutcomeStopped)
	stands("stopped by its person", "("+stopped+")")
	r.w.set(func(w *world) { w.stands = nil })

	// stopped at its limit is a failure; the job's removal ends it
	run()
	r.clk.Advance(30 * time.Minute)
	r.finished("alice", v.ID, OutcomeStopped)
	stands("stopped at its limit", stopped)

	// switched off by three skips, and on again
	r.w.set(func(w *world) { w.people["alice"].Tiles["apps/cal"] = "read" })
	for range 3 {
		r.advance(time.Hour)
	}
	stands("switched off", stopped+"; Scheduled job switched off — cal")
	r.w.set(func(w *world) { w.people["alice"].Tiles["apps/cal"] = "terminal" })
	if _, err := r.s.SetState("alice", v.ID, StateOn); err != nil {
		t.Fatal(err)
	}
	stands("on again", "")

	r.ses.end(run(), "refusal", "no")
	r.finished("alice", v.ID, OutcomeFailed)
	if err := r.s.Remove("alice", v.ID); err != nil {
		t.Fatal(err)
	}
	stands("removed", "")

	w := r.create("alice", "apps/cal", "M", "@every 1h", "go", StateOn)
	r.ses.end(run(), "refusal", "no")
	r.finished("alice", w.ID, OutcomeFailed)
	stands("another job's", failed)
	r.s.Forget([]string{w.ID})
	stands("its tile deleted", "")
}

// A run's prompt says what the job's earlier ones told its owner: what isn't
// said done, with the key that ends it, and what was told quietly; asked for
// this job and its owner alone, as the run starts.
func TestRunKnowsWhatWasTold(t *testing.T) {
	now := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	ago := func(h int) time.Time { return now.Add(-time.Duration(h) * time.Hour) }
	open := []Told{{"acme-below-100", "Sell ACME?\nIt fell", ago(26)}, {"n-0a1b2c3d", `Say "yes"`, ago(0)}}
	quiet := []Told{{"report-51", "The report of week 51 is ready", ago(50)}}
	want := "\nEarlier runs told alice, and haven't said that it is done: acme-below-100 (\"Sell ACME? It fell\", 26 h ago); n-0a1b2c3d (\"Say \\\"yes\\\"\", in the last hour)." +
		" notify_user {\"key\": …, \"done\": true} ends one that is settled; one that isn't stays as it is, with no need to send it again unless something changed." +
		"\nEarlier runs told alice quietly: report-51 (\"The report of week 51 is ready\", 2 days ago). The same thing isn't told twice; a new one, such as the next report, is."
	if got := toldLines("alice", open, quiet, now); got != want {
		t.Fatalf("said:\n%s\nwant:\n%s", got, want)
	}
	if got := toldLines("alice", nil, nil, now); got != "" {
		t.Fatalf("nothing told: %q", got)
	}
	many := make([]Told, 9)
	for i := range many {
		many[i] = Told{Key: "k", Title: "t", At: now}
	}
	if got := toldLines("alice", many, many, now); !strings.Contains(got, "; and 3 more. notify_user") || strings.Count(got, `k ("t"`) != toldOpen+toldQuiet {
		t.Fatalf("nine of each: %s", got)
	}
	var asked []string
	s := &Service{clock: fixedClock{now}, env: Env{Told: func(user, tile, job string) ([]Told, []Told) {
		asked = append(asked, user+" "+tile+" "+job)
		return open[:1], nil
	}}}
	j := &Job{ID: "j1", Owner: "alice", Tile: "apps/cal", Name: "ACME", Prompt: "Is ACME below 100?", Notify: NotifyFailures}
	got := s.promptFor(j)
	if !strings.HasPrefix(got, "Is ACME below 100?\n\n[Scheduled job “ACME”") || !strings.HasSuffix(got, "either way.\nEarlier runs told alice, and haven't said that it is done: "+
		"acme-below-100 (\"Sell ACME? It fell\", 26 h ago). notify_user {\"key\": …, \"done\": true} ends one that is settled; one that isn't stays as it is, with no need to send it again unless something changed.]") {
		t.Fatalf("its prompt:\n%s", got)
	}
	if len(asked) != 1 || asked[0] != "alice apps/cal j1" {
		t.Fatalf("asked for: %v", asked)
	}
}

type fixedClock struct{ at time.Time }

func (c fixedClock) Now() time.Time                 { return c.at }
func (c fixedClock) NewTimer(d time.Duration) Timer { panic("no timer") }
