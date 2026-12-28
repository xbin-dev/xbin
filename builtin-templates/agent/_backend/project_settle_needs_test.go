package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// needsByReason is GET target's items as c (needsOf), by reason — those
// whose project is pid (0: any).
func needsByReason(t *testing.T, fx *coordFix, c caller, target string, pid int64) map[string][]map[string]any {
	t.Helper()
	by := map[string][]map[string]any{}
	for _, it := range needsOf(t, fx, c, target) {
		pr, _ := it["project"].(map[string]any)
		if pid != 0 && (pr == nil || int64(pr["id"].(float64)) != pid) {
			continue
		}
		by[fmt.Sprint(it["reason"])] = append(by[fmt.Sprint(it["reason"])], it)
	}
	return by
}

// A task handed to its person, or blocked on them, is an ask everywhere a
// question is (D272): the template's Needs you (GET /needs) lists it — the
// coordinator's words, who said them, its project and number — for those
// who may act in it, once, and so does its project's (GET
// /projects/{pid}/needs); a push reaches its person, titled as a task's
// question is (never with the coordinator's words), its body quoting them
// as the coordinator's; once per thing that waits. The platform's hand
// (the coordinator didn't decide) says so in the platform's words. A task
// that is its person's without anyone asking (no coordinator: settle
// person) is no ask anywhere.
func TestSettleAsksEverywhere(t *testing.T) {
	fx := newCoordFix(t)
	d := fx.ag.db
	fx.p, _ = d.getProject(fx.p.ID)
	log := withPushes(fx.ag, 0)
	coord := fx.coordinator(t, asAlice, fx.p.ID)
	holdCoordinator(t, d, coord)
	for n := int64(1); n <= 3; n++ {
		fx.addTask(t, fx.p, n, "alice")
		restTask(t, d, fx.p, n)
	}
	tool := func(args map[string]any) {
		t.Helper()
		if _, err := fx.tool(t, coord, "task_settle", args); err != nil {
			t.Fatal(err)
		}
	}
	tool(map[string]any{"task": 1, "state": "you", "note": "pick the API's shape: **REST** or RPC"})
	tool(map[string]any{"task": 2, "state": "blocked", "on": "person", "note": "it needs the staging password"})
	// #3: the coordinator doesn't decide in time — the platform hands it over
	_ = d.Tx(func(tx *DB) error {
		k, _ := tx.taskByN(fx.p.ID, 3)
		settleFall(tx, fx.p, k, "the coordinator didn't settle it within 30 minutes")
		return nil
	})

	all := needsByReason(t, fx, asAlice, "/needs", fx.p.ID)
	if len(all["handed"]) != 2 || len(all["blocked"]) != 1 {
		t.Fatalf("GET /needs: %v", all)
	}
	byN := map[int64]map[string]any{}
	for _, it := range append(all["handed"], all["blocked"]...) {
		byN[int64(it["project"].(map[string]any)["n"].(float64))] = it
	}
	if it := byN[1]; it["text"] != "pick the API's shape: **REST** or RPC" || it["by"] != srcCoordinator || it["subRun"] != float64(0) ||
		it["since"].(float64) <= 0 || it["run"].(map[string]any)["title"] != "task 1" {
		t.Fatalf("#1 handed: %v", it)
	}
	if it := byN[2]; it["reason"] != "blocked" || it["text"] != "it needs the staging password" || it["by"] != srcCoordinator {
		t.Fatalf("#2 blocked on alice: %v", it)
	}
	if it := byN[3]; it["reason"] != "handed" || it["by"] != "platform" || !strings.HasPrefix(fmt.Sprint(it["text"]), "the coordinator didn't settle it within 30 minutes") {
		t.Fatalf("#3 handed by the platform: %v", it)
	}
	own := needsByReason(t, fx, asAlice, fmt.Sprintf("/projects/%d/needs", fx.p.ID), 0)
	if len(own["handed"]) != 2 || len(own["blocked"]) != 1 {
		t.Fatalf("the project's own list, once each: %v", own)
	}
	if got := needsByReason(t, fx, asCarol, "/needs", fx.p.ID); len(got["handed"])+len(got["blocked"]) != 0 {
		t.Fatalf("someone who can't act in it is asked: %v", got)
	}

	// the pushes: one per task that waits, to alice, titled as its question would be
	waitFor(t, "three pushes", func() bool { return len(log.all()) == 3 })
	if got := log.to(); got != "alice:blocked alice:handed alice:handed" {
		t.Fatalf("pushed: %s", got)
	}
	k1, _ := d.taskByN(fx.p.ID, 1)
	k3, _ := d.taskByN(fx.p.ID, 3)
	for _, n := range log.all() {
		what := map[string]string{needHanded: "Handed to you", needBlocked: "Blocked on you"}[n.Kind]
		if !strings.HasPrefix(n.Title, what+" — Web — task ") || strings.Contains(n.Title, "REST") || strings.Contains(n.Title, "staging") {
			t.Errorf("a push's title is the project's and the task's, never the coordinator's words: %q", n.Title)
		}
		switch n.Link {
		case fmt.Sprintf("#c=%d", k1.RunID):
			if n.Body != "Its coordinator handed it to you: “pick the API's shape: REST or RPC”" || n.CollapseID != fmt.Sprintf("needs:%d", k1.RunID) {
				t.Errorf("#1's push: %+v", n)
			}
		case fmt.Sprintf("#c=%d", k3.RunID):
			if !strings.HasPrefix(n.Body, "The coordinator didn't settle it within 30 minutes: ") || strings.Contains(n.Body, "“") {
				t.Errorf("#3's push is the platform's words: %+v", n)
			}
		default:
			if n.Body != "Its coordinator says it is blocked on you: “it needs the staging password”" {
				t.Errorf("#2's push: %+v", n)
			}
		}
	}
	// the same moment again is not news; a new note on the same task is (and replaces it: one collapse id per task)
	fx.ag.needs.check(fx.ag, k1.RunID)
	if len(log.all()) != 3 {
		t.Fatalf("pushed twice for one wait: %s", log.to())
	}

	// no coordinator: the task is its person's, unasked — in no Needs you list, no push
	p2, _ := d.getProject(insertTestProject(t, d, "alice").ID)
	fx.addTask(t, p2, 1, "alice")
	restTask(t, d, p2, 1)
	if k, _ := d.taskByN(p2.ID, 1); k.Settle != settlePerson {
		t.Fatalf("no coordinator: %q", k.Settle)
	}
	if got := needsByReason(t, fx, asAlice, "/needs", p2.ID); len(got) != 0 {
		t.Fatalf("a task that is merely its person's is listed: %v", got)
	}
	time.Sleep(50 * time.Millisecond)
	if len(log.all()) != 3 {
		t.Fatalf("a task that is merely its person's was pushed: %s", log.to())
	}

	// settled: it no longer waits — off both lists
	if w := callAs(t, fx.mux, asAlice, "POST", fmt.Sprintf("/runs/%d/task/settle", k1.RunID), map[string]any{"state": "done"}); w.Code != 200 {
		t.Fatalf("Done: %d %s", w.Code, w.Body)
	}
	if got := needsByReason(t, fx, asAlice, "/needs", fx.p.ID); len(got["handed"]) != 1 {
		t.Fatalf("a settled task still asks: %v", got)
	}
}

// Settled before the push's grace is over (someone was looking): nothing
// is sent — what the existing ask path does.
func TestSettleAskPushGrace(t *testing.T) {
	fx := newCoordFix(t)
	d := fx.ag.db
	fx.p, _ = d.getProject(fx.p.ID)
	log := withPushes(fx.ag, 150*time.Millisecond)
	coord := fx.coordinator(t, asAlice, fx.p.ID)
	holdCoordinator(t, d, coord)
	fx.addTask(t, fx.p, 1, "alice")
	restTask(t, d, fx.p, 1)
	if _, err := fx.tool(t, coord, "task_settle", map[string]any{"task": 1, "state": "you", "note": "read it"}); err != nil {
		t.Fatal(err)
	}
	k, _ := d.taskByN(fx.p.ID, 1)
	if w := callAs(t, fx.mux, asAlice, "POST", fmt.Sprintf("/runs/%d/task/settle", k.RunID), map[string]any{"state": "done"}); w.Code != 200 {
		t.Fatalf("Done: %d %s", w.Code, w.Body)
	}
	time.Sleep(300 * time.Millisecond)
	if len(log.all()) != 0 {
		t.Fatalf("pushed after it was settled: %s", log.to())
	}
}
