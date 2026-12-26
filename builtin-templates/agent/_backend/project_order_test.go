package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
)

// The line of waiting tasks is a person's to order: the rows of the queue
// change places, and the pump takes them as they stand.
func TestOrderWaitingTasks(t *testing.T) {
	fx := newProjFix(t)
	p := heldProject(t, fx, 1)
	for i := 1; i <= 4; i++ {
		fx.newTask(t, asAlice, p.ID, map[string]any{"text": fmt.Sprintf("task %d", i)})
	}
	waitFor(t, "one task holding the slot", func() bool { return fx.ag.db.slotsUsed(p.ID) == 1 && startDelivered(fx, p.ID, 1) })
	order := func(c caller, n, before int64) ([]int64, int) {
		t.Helper()
		w := callAs(t, fx.mux, c, "POST", fmt.Sprintf("/projects/%d/tasks/order", p.ID), map[string]any{"n": n, "before": before})
		var out struct{ Items []int64 }
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return out.Items, w.Code
	}
	if got := fx.ag.db.waitingLine(p.ID); !slices.Equal(got, []int64{2, 3, 4}) {
		t.Fatalf("the line: %v", got)
	}
	if got, code := order(asAlice, 4, 2); code != 200 || !slices.Equal(got, []int64{4, 2, 3}) {
		t.Fatalf("4 first: %d %v", code, got)
	}
	if got, code := order(asAlice, 4, 0); code != 200 || !slices.Equal(got, []int64{2, 3, 4}) {
		t.Fatalf("4 last: %d %v", code, got)
	}
	if got, _ := order(asAlice, 3, 2); !slices.Equal(got, []int64{3, 2, 4}) {
		t.Fatalf("3 before 2: %v", got)
	}
	for _, in := range fx.ag.db.queuedInputs(p.ID, 0) { // each with its own words
		if in.Kind == "start" && in.Text != fmt.Sprintf("task %d", in.N) {
			t.Errorf("start of #%d says %q", in.N, in.Text)
		}
	}
	// the list says each one's place
	w := callAs(t, fx.mux, asAlice, "GET", fmt.Sprintf("/projects/%d/tasks", p.ID), nil)
	var page struct{ Items []TaskView }
	_ = json.Unmarshal(w.Body.Bytes(), &page)
	at := map[int64]int{}
	for _, v := range page.Items {
		at[v.N] = v.Place
	}
	if at[1] != 0 || at[3] != 1 || at[2] != 2 || at[4] != 3 {
		t.Errorf("places: %v", at)
	}
	if _, code := order(asAlice, 1, 2); code != 409 {
		t.Errorf("a task at work: %d", code)
	}
	if _, code := order(asAlice, 2, 2); code != 400 {
		t.Errorf("before itself: %d", code)
	}
	if _, code := order(asBob, 2, 0); code != 404 {
		t.Errorf("a stranger: %d", code)
	}
	// the slot freed: the one put first starts
	if w := callAs(t, fx.mux, asAlice, "POST", fmt.Sprintf("/projects/%d/tasks/1/cancel", p.ID), map[string]any{}); w.Code != 200 {
		t.Fatalf("cancel: %d %s", w.Code, w.Body)
	}
	waitFor(t, "task 3's start", func() bool { return startDelivered(fx, p.ID, 3) })
	if startDelivered(fx, p.ID, 2) {
		t.Error("task 2 went before 3")
	}
}

// A project in the list says the last thing that happened in it.
func TestProjectLast(t *testing.T) {
	fx := newProjFix(t)
	p := heldProject(t, fx, 1)
	fx.newTask(t, asAlice, p.ID, map[string]any{"text": "count the pallets"})
	_ = fx.ag.db.Tx(func(d *DB) error {
		addProjectEvent(d, p.ID, 1, pevMerged, map[string]any{"text": "merged PR #3"}, false, "")
		return nil
	})
	w := callAs(t, fx.mux, asAlice, "GET", "/projects", nil)
	var page struct{ Items []ProjectView }
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	l := page.Items[0].Last
	if l == nil || l.Kind != pevMerged || l.N != 1 || l.Title != "count the pallets" || l.ID == 0 || l.Created == 0 {
		t.Fatalf("last: %+v", l)
	}
}
