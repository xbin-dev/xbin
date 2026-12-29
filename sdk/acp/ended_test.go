package acp

import (
	"context"
	"io"
	"testing"
)

// An agent that ends in the middle of a turn leaves no call running for its
// readers: what wasn't done is said to be cancelled, before the last status.
func TestEndedAgentLeavesNothingRunning(t *testing.T) {
	c, f, _, _ := rig(t, func(f *fakeAgent, _ string) {
		for _, u := range []map[string]any{
			{"sessionUpdate": UpToolCall, "toolCallId": "done", "title": "ls", "kind": "execute", "status": "completed"},
			{"sessionUpdate": UpToolCall, "toolCallId": "runs", "title": "make", "kind": "execute", "status": "in_progress"},
			{"sessionUpdate": UpToolCall, "toolCallId": "waits", "title": "make test", "kind": "execute"},
		} {
			f.update(u)
		}
	}, "")
	collect(t, c, func(e Event) bool { return e.Type == EvStatus && data(e)["status"] == StatusIdle })
	if err := c.Send(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	collect(t, c, func(e Event) bool { return e.Type == EvToolCall && data(e)["id"] == "waits" })
	_ = f.conn.w.(*io.PipeWriter).Close()
	es := collect(t, c, func(Event) bool { return false })
	last := map[any]any{}
	for i, e := range es {
		if e.Type == EvToolUpdate {
			last[data(e)["id"]] = data(e)["status"]
		}
		if e.Type == EvStatus && data(e)["status"] == StatusExited && i != len(es)-1 {
			t.Errorf("something is said after the end: %s", types(es))
		}
	}
	if len(last) != 2 || last["runs"] != "cancelled" || last["waits"] != "cancelled" {
		t.Errorf("the calls after the agent's end: %v (%s)", last, types(es))
	}
}
