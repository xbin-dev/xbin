package main

import (
	"encoding/json"
	"testing"
)

// A node of the tree of runs says what it is at in the words a conversation's
// row does — the line the model wrote for its call —, and nothing once it rests;
// a project's task says it of its conversation.
func TestTreeNodesSayWhatTheyAreAt(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	useGlobalAgent(t, ag)
	f := fakeOf(ag)
	f.on(func(r LLMRequest) bool { return isSubagent(r) && lastIs("user", "")(r) }, callTools(tc("k", "memory_get", `{"key":"x","summary":"Look for the price"}`)))
	f.on(func(r LLMRequest) bool { return isSubagent(r) }, say("12 euro")).block("child")
	f.on(lastUser("compare"), callTools(tc("a", "subagent_spawn", `{"task":"Globex prices","label":"Globex","summary":"Ask for the prices"}`))).once()
	f.on(lastIs("tool", ""), say("Globex is cheaper"))
	id := newRun(t, ag, Config{Subagents: true}, "compare them")
	now := func() map[string]string {
		var tree struct {
			Nodes []struct {
				ID, ParentID int64
				Now          *string
			}
		}
		_ = json.Unmarshal(serve(handleRunTree, "GET", "/runs/x/tree", id, nil, "").Body.Bytes(), &tree)
		out := map[string]string{}
		for _, n := range tree.Nodes {
			if n.Now != nil {
				out[map[bool]string{true: "root", false: "child"}[n.ParentID == 0]] = *n.Now
			}
		}
		return out
	}
	waitFor(t, "the subagent's call", func() bool { return now()["child"] == "Look for the price" })
	f.release("child")
	waitStatus(t, db, id, statusIdle)
	if got := now(); len(got) != 0 {
		t.Errorf("at rest: %v", got)
	}
}

func TestTaskSaysWhatItIsAt(t *testing.T) {
	ag, _ := accessFixture(t)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: "private"}, false) // held: no engine moves it
	for status, want := range map[string]string{statusAwait: "Run the tests", statusRunning: "Run the tests", statusIdle: "", statusSleep: ""} {
		if _, err := ag.db.q.Exec(`UPDATE runs SET now_text='Run the tests', status=? WHERE id=?`, status, id); err != nil {
			t.Fatal(err)
		}
		if got := ag.db.projTaskView(nil, &ProjectTask{N: 1, RunID: id, WS: wsReady, Phase: phaseOpen}).Now; got != want {
			t.Errorf("%s: %q, want %q", status, got, want)
		}
	}
}
