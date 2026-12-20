package main

// trace_analyses_test.go — a conversation's analyses as its routes serve
// them (D356): who may read, start and stop one; the limits; an analysis
// absent from every list and from every read of the trajectory it
// analyses; kept and deleted with its conversation.

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestAnalysesAccess: a viewer reads analyses but starts none; view-as and a
// person's workspace agent are refused; another person gets 404; a
// participant starts one; only its asker or the owner stops it.
func TestAnalysesAccess(t *testing.T) {
	ag, mux, u, root := analystFixture(t)
	u.setScript(quickWhy)
	u.mu.Lock()
	u.block = make(chan struct{}) // the analyst's calls wait: it runs until it is stopped
	u.mu.Unlock()
	base := fmt.Sprintf("/runs/%d/trace/analyses", root)
	why := map[string]any{"kind": "why", "target": map[string]any{"call": 1}, "question": "why?"}

	// view-as reads only what is shared with the team: alice's private conversation is not there
	traceGet(t, mux, asViewAs, fmt.Sprintf("/runs/%d/trace/head", root), 404)
	for name, c := range map[string]caller{"viewer": asDave} {
		head := mustShape(t, "head", traceGet(t, mux, c, fmt.Sprintf("/runs/%d/trace/head", root), 200))
		if head["caps"].(map[string]any)["analyse"] != false {
			t.Fatalf("%s: caps.analyse true", name)
		}
		page := mustShape(t, "analyses", traceGet(t, mux, c, base, 200))
		if _, has := page["offer"]; has {
			t.Fatalf("%s: offered models", name)
		}
		if w := callAs(t, mux, c, "POST", base, why); w.Code != 403 {
			t.Fatalf("%s may start one: %d %s", name, w.Code, w.Body)
		}
	}
	if w := callAs(t, mux, asBob, "GET", base, nil); w.Code != 404 {
		t.Fatalf("another person lists them: %d", w.Code)
	}
	if w := callAs(t, mux, asBob, "POST", base, why); w.Code != 404 {
		t.Fatalf("another person starts one: %d", w.Code)
	}
	// a person's workspace agent, acting for alice (xbind's delegation), starts nothing
	r := httptest.NewRequest("POST", base, strings.NewReader(`{"kind":"why","target":{"call":1},"question":"why?"}`))
	for k, v := range map[string]string{"X-XBin-From": "user:alice", "X-XBin-Role": "writer", "X-XBin-User": "alice", "X-XBin-User-Level": "write", "X-XBin-Agent": "xbin/wsagent"} {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("a workspace agent starts one: %d %s", w.Code, w.Body)
	}

	// shared with the team, view-as reads it — and its analyses — but starts none
	if _, err := ag.db.q.Exec(`UPDATE runs SET visibility='team' WHERE id=?`, root); err != nil {
		t.Fatal(err)
	}
	ag.acl.flush(root)
	head := mustShape(t, "head", traceGet(t, mux, asViewAs, fmt.Sprintf("/runs/%d/trace/head", root), 200))
	if head["caps"].(map[string]any)["analyse"] != false {
		t.Fatal("view-as: caps.analyse true")
	}
	mustShape(t, "analyses", traceGet(t, mux, asViewAs, base, 200))
	if w := callAs(t, mux, asViewAs, "POST", base, why); w.Code != 403 {
		t.Fatalf("view-as may start one: %d %s", w.Code, w.Body)
	}
	if _, err := ag.db.q.Exec(`UPDATE runs SET visibility='private' WHERE id=?`, root); err != nil {
		t.Fatal(err)
	}
	ag.acl.flush(root)
	st := startAnalysis(t, mux, asCarol, root, why, 200)
	id := st["id"].(string)
	waitFor(t, "the analyst's first call", func() bool { return len(u.analystReqs()) > 0 })
	for _, c := range []caller{asDave, asAlice, asCarol} {
		page := mustShape(t, "analyses", traceGet(t, mux, c, base, 200))
		if items := page["items"].([]any); len(items) != 1 || items[0].(map[string]any)["by"] != "carol" {
			t.Fatalf("%s lists %v", c.user, items)
		}
		mustShape(t, "analysis", traceGet(t, mux, c, base+"/"+id, 200))
	}
	if w := callAs(t, mux, asDave, "POST", base+"/"+id+"/stop", nil); w.Code != 403 {
		t.Fatalf("a viewer stops it: %d", w.Code)
	}
	w = callAs(t, mux, asCarol, "POST", base+"/"+id+"/stop", nil)
	if w.Code != 200 {
		t.Fatalf("its asker stops it: %d %s", w.Code, w.Body)
	}
	waitQuiet(t, ag)
	a := mustShape(t, "analysis", traceGet(t, mux, asAlice, base+"/"+id, 200))
	if a["status"] != "stopped" || !strings.Contains(a["error"].(string), "carol") {
		t.Fatalf("stopped: %v %v", a["status"], a["error"])
	}
	if run, _ := ag.db.getRun(analysisRunOf(t, a)); run.Status != statusCanceled {
		t.Fatalf("its run is %s", run.Status)
	}
	// its own trajectory is its asker's: carol reads it, dave (a viewer of the conversation) does not
	traceGet(t, mux, asCarol, fmt.Sprintf("/runs/%s/trace/head", a["run"]), 200)
	traceGet(t, mux, asDave, fmt.Sprintf("/runs/%s/trace/head", a["run"]), 404)
}

func analysisRunOf(t *testing.T, a map[string]any) int64 {
	t.Helper()
	var id int64
	if _, err := fmt.Sscan(a["run"].(string), &id); err != nil {
		t.Fatal(err)
	}
	return id
}

// TestAnalysesLimits: at most analysisPerTraj running on one conversation;
// a bad request is refused with the contract's codes; at most analysisKept
// finished ones are kept.
func TestAnalysesLimits(t *testing.T) {
	ag, mux, u, root := analystFixture(t)
	gate := make(chan struct{})
	u.setScript(func(r aReq) aReply { <-gate; return quickWhy(r) })
	base := fmt.Sprintf("/runs/%d/trace/analyses", root)
	why := map[string]any{"kind": "why", "target": map[string]any{"call": 1}, "question": "why?"}
	for i := 0; i < analysisPerTraj; i++ {
		startAnalysis(t, mux, asAlice, root, why, 200)
	}
	w := callAs(t, mux, asCarol, "POST", base, why)
	if w.Code != 413 || !strings.Contains(w.Body.String(), "too_large") {
		t.Fatalf("a third at once: %d %s", w.Code, w.Body)
	}
	close(gate)
	waitFor(t, "both to end", func() bool { return ag.db.analysesRunning(`a.root_id=?`, root) == 0 })
	waitQuiet(t, ag)
	for _, bad := range []struct {
		body map[string]any
		code int
	}{
		{map[string]any{"kind": "why", "target": map[string]any{"call": 1}}, 400},                                          // no question
		{map[string]any{"kind": "why", "target": map[string]any{}, "question": "q"}, 400},                                  // no target
		{map[string]any{"kind": "why", "target": map[string]any{"call": 99}, "question": "q"}, 404},                        // no such call
		{map[string]any{"kind": "overview", "target": map[string]any{"calls": []int{3, 1}}}, 400},                          // a bad range
		{map[string]any{"kind": "guess", "target": map[string]any{}}, 400},                                                 // no such kind
		{map[string]any{"kind": "why", "target": map[string]any{"call": 1}, "question": strings.Repeat("q", 4001)}, 413},   // too long
		{map[string]any{"kind": "why", "target": map[string]any{"call": 1}, "question": "q", "model": "nobody/none"}, 400}, // not offered
		{map[string]any{"kind": "why", "target": map[string]any{"call": 1}, "question": "q", "findings": make([]map[string]any, 65)}, 413},
	} {
		if w := callAs(t, mux, asAlice, "POST", base, bad.body); w.Code != bad.code {
			t.Fatalf("%v: %d, want %d: %s", bad.body, w.Code, bad.code, w.Body)
		}
	}
	// kept: the oldest finished ones go past analysisKept
	u.setScript(quickWhy)
	for i := 0; i < analysisKept+1; i++ {
		st := startAnalysis(t, mux, asAlice, root, why, 200)
		waitAnalysis(t, ag, mux, root, st["id"].(string))
	}
	page := mustShape(t, "analyses", traceGet(t, mux, asAlice, base, 200))
	if n := len(page["items"].([]any)); n != analysisKept {
		t.Fatalf("%d kept", n)
	}
	var rows, runs int
	_ = ag.db.q.QueryRow(`SELECT count(*) FROM trace_analysis WHERE root_id=?`, root).Scan(&rows)
	_ = ag.db.q.QueryRow(`SELECT count(*) FROM runs WHERE origin='analysis' AND origin_id=?`, root).Scan(&runs)
	if rows != analysisKept || runs != analysisKept {
		t.Fatalf("%d rows, %d runs kept", rows, runs)
	}
}

// TestAnalysesHidden: an analysis is in no list of conversations, needs,
// search or the card, and its calls are in no read of the trajectory it
// analyses; deleting the conversation deletes its analyses.
func TestAnalysesHidden(t *testing.T) {
	ag, mux, u, root := analystFixture(t)
	before := mustShape(t, "head", traceGet(t, mux, asAlice, fmt.Sprintf("/runs/%d/trace/head", root), 200))
	calls := mustShape(t, "calls", traceGet(t, mux, asAlice, fmt.Sprintf("/runs/%d/trace/calls", root), 200))
	u.setScript(func(r aReq) aReply {
		if len(r.toolResults()) == 0 {
			return aReply{tool: "traj_search", args: `{"q":"French"}`}
		}
		return aReply{tool: "answer_emit", args: `{"claims":[{"text":"x","cites":[]}]}`}
	})
	st := startAnalysis(t, mux, asAlice, root, map[string]any{"kind": "why", "target": map[string]any{"call": 1}, "question": "French?"}, 200)
	a := waitAnalysis(t, ag, mux, root, st["id"].(string))
	if a["status"] != "done" {
		t.Fatalf("%v %v", a["status"], a["error"])
	}
	aRun := analysisRunOf(t, a)
	// a failed analysis too: it is nobody's need
	u.setScript(func(r aReq) aReply { return aReply{text: "no emit"} })
	st2 := startAnalysis(t, mux, asAlice, root, map[string]any{"kind": "why", "target": map[string]any{"call": 1}, "question": "again?"}, 200)
	a2 := waitAnalysis(t, ag, mux, root, st2["id"].(string))
	if a2["status"] != "error" || !strings.Contains(a2["error"].(string), "answer_emit") {
		t.Fatalf("an analysis that never emits: %v %v", a2["status"], a2["error"])
	}
	for _, path := range []string{"/runs", "/runs?roots=1", "/conversations", "/conversations?q=French", "/conversations?q=Why", "/needs", "/card"} {
		w := callAs(t, mux, asAlice, "GET", path, nil)
		if w.Code != 200 {
			t.Fatalf("GET %s: %d %s", path, w.Code, w.Body)
		}
		for _, id := range []int64{aRun, analysisRunOf(t, a2)} {
			for _, pat := range []string{fmt.Sprintf(`"id":%d,`, id), fmt.Sprintf(`"id":%d}`, id), fmt.Sprintf(`"run":%d,`, id), fmt.Sprintf(`"root":%d`, id)} {
				if strings.Contains(w.Body.String(), pat) {
					t.Fatalf("GET %s lists the analysis run %d: %.600s", path, id, w.Body)
				}
			}
		}
	}
	after := mustShape(t, "head", traceGet(t, mux, asAlice, fmt.Sprintf("/runs/%d/trace/head", root), 200))
	if fmt.Sprint(before["totals"]) != fmt.Sprint(after["totals"]) || len(after["runs"].([]any)) != 1 {
		t.Fatalf("the analysis changed the trajectory it analyses: %v → %v, runs %v", before["totals"], after["totals"], after["runs"])
	}
	if c2 := mustShape(t, "calls", traceGet(t, mux, asAlice, fmt.Sprintf("/runs/%d/trace/calls", root), 200)); c2["total"] != calls["total"] {
		t.Fatalf("calls %v → %v", calls["total"], c2["total"])
	}
	search := traceGet(t, mux, asAlice, fmt.Sprintf("/runs/%d/trace/search?q=traj_search", root), 200)
	if strings.Contains(string(search), `"h"`) {
		t.Fatalf("the analyst's own words are found in the trajectory it analyses: %s", search)
	}
	// deleted with the conversation
	if w := callAs(t, mux, asAlice, "DELETE", fmt.Sprintf("/runs/%d", root), nil); w.Code != 200 {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	waitQuiet(t, ag)
	var rows, runs int
	_ = ag.db.q.QueryRow(`SELECT count(*) FROM trace_analysis`).Scan(&rows)
	_ = ag.db.q.QueryRow(`SELECT count(*) FROM runs WHERE origin='analysis'`).Scan(&runs)
	if rows != 0 || runs != 0 {
		t.Fatalf("after the conversation's delete: %d analyses, %d analysis runs", rows, runs)
	}
}

// The order a loaded machine gave TestAnalysesHidden, forced: the
// conversation's title call — the engine's own, after its first answer,
// which holds up no actor — still out when its turns are done (held at the
// upstream here). The head's totals read then lack its attempt and gain
// it once it answers: TestAnalysesHidden took that for the analysis
// changing the trajectory it analyses ("attempts:4 … in:660 … → attempts:5
// … in:680", the title's 20 tokens in and 2 out). traceStill waits for it.
func TestTraceStillWaitsForTheTitle(t *testing.T) {
	hold := make(chan struct{})
	var once sync.Once
	free := func() { once.Do(func() { close(hold) }) }
	ag, mux, u, root := analystConversation(t, func(u *analystUp) { u.title = hold })
	t.Cleanup(free) // before the fixture's end: a held call never outlives the test
	waitFor(t, "the title call at the upstream", func() bool { return u.titles.Load() > 0 })
	totals := func() string {
		return fmt.Sprint(mustShape(t, "head", traceGet(t, mux, asAlice, fmt.Sprintf("/runs/%d/trace/head", root), 200))["totals"])
	}
	traceStoreOf(ag.db).flush(5 * time.Second)
	held := totals() // what the fixture's flush left, with the title out
	free()
	traceStill(t, ag)
	still := totals()
	t.Logf("with the title out: %s; after it: %s", held, still)
	if held == still {
		t.Fatalf("the totals with the title out and after it are the same (%s): the order wasn't forced", held)
	}
	waitQuiet(t, ag)
	traceStill(t, ag)
	if again := totals(); again != still {
		t.Fatalf("the trace moved after traceStill: %s → %s", still, again)
	}
}

var _ = http.StatusOK
var _ = time.Second

// TestAnalysesWsMode: in the sealed workspace agent the person analyses
// their own session's trajectory (the engine makes the analysis's run there,
// and nothing else), and another person reaches none of it.
func TestAnalysesWsMode(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	if err := fx.ag.db.Tx(func(tx *DB) error {
		for i := 0; i < 3; i++ {
			if _, err := tx.q.Exec(`INSERT INTO steps (run_id, seq, kind, detail, created) VALUES (?, ?, 'llm_call', '{"model":"m","promptTokens":100}', ?)`, s.Run, 100+i, 1700000000+i); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	fakeOf(fx.ag).on(func(r LLMRequest) bool {
		return len(r.Msgs) > 0 && strings.HasPrefix(asString(r.Msgs[0].Content), "You are the analyst")
	}, callTools(tc("c1", "answer_emit", `{"claims":[{"text":"it was asked","cites":[]}]}`)))
	base := fmt.Sprintf("/runs/%d/trace/analyses", s.Run)
	head := mustShape(t, "head", fx.call(t, wsAlice, "GET", fmt.Sprintf("/runs/%d/trace/head", s.Run), nil).Body.Bytes())
	if head["caps"].(map[string]any)["analyse"] != true {
		t.Fatalf("the person's head: caps %v", head["caps"])
	}
	w := fx.call(t, wsAlice, "POST", base, map[string]any{"kind": "why", "target": map[string]any{"call": 2}, "question": "why?"})
	if w.Code != 200 {
		t.Fatalf("the person starts one: %d %s", w.Code, w.Body)
	}
	st := mustShape(t, "analyse", w.Body.Bytes())
	var a map[string]any
	waitFor(t, "the analysis", func() bool {
		a = mustShape(t, "analysis", fx.call(t, wsAlice, "GET", base+"/"+st["id"].(string), nil).Body.Bytes())
		return a["status"] != "running"
	})
	if a["status"] != "done" || len(a["answer"].(map[string]any)["claims"].([]any)) != 1 {
		t.Fatalf("the analysis: %v %v", a["status"], a["error"])
	}
	bob := caller{from: "user:bob", user: "bob", level: "read"}
	for _, m := range []string{"GET", "POST"} {
		if w := fx.call(t, bob, m, base, map[string]any{"kind": "why", "target": map[string]any{"call": 1}, "question": "q"}); w.Code < 400 {
			t.Fatalf("another person %s: %d %s", m, w.Code, w.Body)
		}
	}
	var others int
	_ = fx.ag.db.q.QueryRow(`SELECT count(*) FROM runs WHERE origin NOT IN (?, 'analysis')`, originWorkspace).Scan(&others)
	if others != 0 {
		t.Fatalf("%d runs that are neither the person's sessions nor their analyses", others)
	}
}
