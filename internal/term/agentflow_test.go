package term

import (
	"context"
	"fmt"
	"testing"

	"github.com/xbin-dev/xbin/internal/agent"
)

// flowsIn are the workflow views among evs, by the call's: "<state> <done>
// <the call's status>".
func flowsIn(evs []agent.Event) (out []string) {
	for _, e := range evs {
		d := edata(e)
		if v, ok := d["workflow"].(map[string]any); ok {
			out = append(out, fmt.Sprintf("%v %v %v", v["state"], v["done"], d["status"]))
		}
	}
	return out
}

// covers D411 — an agent's workflow: who follows the session gets every
// view whole, in the call's `workflow`; the log keeps the newest alone, and
// so does the transcript. A session closed while one runs ends it in its
// transcript, with the last view it had.
func TestAgentWorkflowViews(t *testing.T) {
	r := newAgentRig(t)
	m := r.m
	info, code, err := m.OpenAgent(keptCarol, "apps/x", "", "fake", "", "", "", nil)
	if err != nil || code != 200 {
		t.Fatalf("open: %d %v", code, err)
	}
	id := info.ID
	var live []agent.Event
	if _, err := m.AgentPrompt(context.Background(), id, "workflow 40"); err != nil {
		t.Fatal(err)
	}
	r.logged(t, id, &live, ofType(agent.EvTurnEnd))
	if got := flowsIn(live); len(got) != 41 || got[0] != "running 0 <nil>" || got[40] != "done 40 completed" {
		t.Fatalf("live: %d views: %v", len(got), got)
	}
	evs, _, _, err := m.AgentEvents(id, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := flowsIn(evs); fmt.Sprint(got) != "[done 40 completed]" {
		t.Fatalf("the log has %v", got)
	}
	if _, err := m.AgentPrompt(context.Background(), id, "workflow stall 7"); err != nil {
		t.Fatal(err)
	}
	r.logged(t, id, &live, func(e SessionEvent) bool {
		v, _ := edata(e.Event)["workflow"].(map[string]any)
		return v != nil && v["done"] == 6.0
	})
	m.Kill(id)
	for op := ""; op != "close:"+id; op = <-r.change {
	}
	_, p, err := m.HistoryPage(OwnHistory("carol"), id, agent.PageAsk{Limit: 400})
	if err != nil {
		t.Fatal(err)
	}
	if got := flowsIn(p.Events); fmt.Sprint(got) != "[done 40 completed canceled 6 cancelled]" {
		t.Fatalf("the transcript has %v", got)
	}
}
