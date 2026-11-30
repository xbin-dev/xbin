package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// The starter, end to end (D272): task #1 is an answer task — its brief
// says no pull request is opened — whose first turn answers; its dream
// round writes a page and answers in one line, which is no news of its work
// (no second "answered"); the coordinator gets one update of what the round
// wrote and one that the task is its to settle, settles it done with a line,
// and nothing is left in Needs you.
func TestSettleStarterFlow(t *testing.T) {
	fx := newProjFix(t)
	coordWakerReset()
	t.Cleanup(coordWakerReset)
	d := fx.ag.db
	f := fakeOf(fx.ag)
	f.on(lastUser("what you had to install or work around."), say("web: `make test` passed (2 tests, 3s); go 1.24")).once()
	f.on(lastUser("[dream round"), callTools(tc("w1", "wiki_write",
		`{"slug": "build-and-test", "title": "Build and test", "body": "Run `+"`make test`"+` (ran `+"`make test`"+`).", "note": "what task #1 verified"}`))).once()
	f.on(lastUser("#1 task.settle: to settle"), callTools(tc("s1", "task_settle",
		`{"task": 1, "state": "done", "note": "builds and tests verified; the recipe is in the wiki"}`))).once()
	p, _ := newStarterProject(t, fx, map[string]any{"build": true, "wiki": true})
	var k *ProjectTask
	hwait(t, "task #1", func() bool { k, _ = d.taskByN(p.ID, 1); return k != nil })
	if k.Deliver != deliverAnswer {
		t.Fatalf("task #1 delivers %q", k.Deliver)
	}
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("jobs: %s", jobsDump(d, p.ID))
			for _, ev := range d.projectEvents(p.ID, 0, 200) {
				t.Logf("event %s #%d %s (wake %v, delivered %d)", ev.Kind, ev.N, ev.Body, ev.Wake, ev.Delivered)
			}
			if k, _ := d.taskByN(p.ID, 1); k != nil {
				t.Logf("task #1: phase %s settle %q %q blocked %q", k.Phase, k.Settle, k.SettleNote, k.Blocked)
			}
		}
	})
	hwait(t, "task #1 settled done", func() bool { k, _ = d.taskByN(p.ID, 1); return k.Phase == phaseDone })
	pv, _ := d.getProject(p.ID)
	v := d.projTaskView(pv, k)
	if v.Column != colDone || v.State != taskDone || v.Settle == nil || v.Settle.Note != "builds and tests verified; the recipe is in the wiki" || v.Settle.By != srcCoordinator {
		t.Fatalf("task #1 at the end: %s %s %+v", v.Column, v.State, v.Settle)
	}
	if c := d.projectView(pv, lvOwner).Counts; c[colNeedsYou] != 0 || c[countAsks] != 0 || c[colDone] != 1 {
		t.Fatalf("Needs you at the end: %v", c)
	}
	// its brief: no pull request
	sys := asString(f.callsFor(k.RunID)[0].Msgs[0].Content)
	if !strings.Contains(sys, "This task delivers its answer, not a pull request") || strings.Contains(sys, "opens its pull request") {
		t.Fatalf("task #1's brief:\n%s", sys)
	}
	// what the coordinator was told about #1: one answer, the round's note, to settle, settled
	states := eventTexts(d, p.ID, 1, pevTaskState)
	if len(states) != 1 || !strings.Contains(states[0], "make test") {
		t.Fatalf("#1's task.state updates (the dream round's answer is none): %q", states)
	}
	notes := strings.Join(eventTexts(d, p.ID, 1, pevNote), "|")
	if !strings.Contains(notes, "the dream round wrote the wiki: build-and-test (v1)") {
		t.Fatalf("the dream round's note: %s", notes)
	}
	ups := eventTexts(d, p.ID, 1, pevTaskSettle)
	if len(ups) != 2 || !strings.HasPrefix(ups[0], "to settle — its turn ended with its answer ready (it delivers an answer") ||
		!strings.HasPrefix(ups[1], "settled done by coordinator: builds and tests verified") {
		t.Fatalf("#1's settle updates: %q", ups)
	}
	if pg, err := d.wikiPage(p.ID, "build-and-test"); err != nil || pg.UpdatedBy != "task #1 (dream)" {
		t.Fatalf("the dream's page: %+v %v", pg, err)
	}
}

// A pull-request task whose turn pushed nothing (policy autoPR on): its
// pull request job finds nothing to push, and the rest is its
// coordinator's to settle, said why — not Needs you. Its brief keeps the
// pull request's sentence.
func TestSettlePRTaskPushedNothing(t *testing.T) {
	fx := newProjFix(t)
	coordWakerReset()
	t.Cleanup(coordWakerReset)
	d := fx.ag.db
	p := fx.newProject(t, asAlice, map[string]any{"policy": map[string]any{"autoPR": "draft"}})
	w := callAs(t, fx.mux, asAlice, "POST", fmt.Sprintf("/projects/%d/coordinator", p.ID), map[string]any{})
	var co struct {
		Run Run `json:"run"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &co) != nil {
		t.Fatalf("the coordinator: %d %s", w.Code, w.Body)
	}
	cr, _ := d.getRun(co.Run.ID)
	holdCoordinator(t, d, cr)
	_, runID := fx.newTask(t, asAlice, p.ID, map[string]any{"text": "look at the header"})
	hwait(t, "its rest to settle", func() bool { k, _ := d.taskByN(p.ID, 1); return k != nil && k.Settle == settleCoord })
	pv, _ := d.getProject(p.ID)
	k, _ := d.taskByN(p.ID, 1)
	v := d.projTaskView(pv, k)
	if v.Column != colWorking || v.State != taskToSettle || v.Deliver != deliverPR || !strings.Contains(v.Settle.Note, "it pushed nothing: no pull request") {
		t.Fatalf("pushed nothing: %s %s %s %+v (jobs %s)", v.Column, v.State, v.Deliver, v.Settle, jobsDump(d, p.ID))
	}
	sys := asString(fakeOf(fx.ag).callsFor(runID)[0].Msgs[0].Content)
	if !strings.Contains(sys, "When your turn ends the platform opens its pull request from it.") {
		t.Fatalf("a PR task's brief:\n%s", sys)
	}
}
