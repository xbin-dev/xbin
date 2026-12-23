package acptest

import (
	"fmt"
	"strings"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// flow is xbin Agent running a workflow ("workflow", "workflow 40",
// "workflow stall 40"): one call whose updates each carry the whole view of
// the workflow in _meta.xbin.workflow and the same in words, then — unless
// it stalls — its end. It reports whether the turn goes on: a stalled one
// waits for session/cancel, the workflow still running.
func (f *fake) flow(text string, cancel <-chan struct{}) bool {
	n, stall := 3, false
	rest := strings.TrimSpace(strings.TrimPrefix(text, "workflow"))
	if r, ok := strings.CutPrefix(rest, "stall"); ok {
		rest, stall = strings.TrimSpace(r), true
	}
	fmt.Sscanf(rest, "%d", &n)
	view := func(done int, state string) map[string]any {
		agents := make([]map[string]any, n)
		for i := range agents {
			st := "queued"
			switch {
			case i < done:
				st = "done"
			case i == done && state == "running":
				st = "running"
			}
			agents[i] = map[string]any{"run": i + 3, "label": fmt.Sprintf("file-%d.go", i+1), "state": st, "fork": false, "steps": 2, "tokens": 5200,
				"last": "Read the file", "started": 1798060000 + i, "ended": 0}
		}
		return map[string]any{"id": 2, "name": "review", "description": "Review the change", "state": state,
			"phases": []map[string]any{{"title": "Find", "detail": "", "agents": agents}}, "log": []map[string]any{{"at": 1798060001, "text": fmt.Sprintf("%d files", n)}},
			"agents": n, "queued": max(n-done-1, 0), "running": min(n-done, 1), "done": done, "failed": 0, "tokens": 5200 * done, "budget": 3000000,
			"started": 1798060000, "ended": 0, "result": "", "error": ""}
	}
	say := func(done int, state, status string) {
		u := map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": "flow1", "_meta": map[string]any{"xbin": map[string]any{"workflow": view(done, state)}},
			"content": []map[string]any{{"type": "content", "content": acp.ContentBlock{Type: "text", Text: fmt.Sprintf("review: %s, %d of %d", state, done, n)}}}}
		if status != "" {
			u["status"] = status
		}
		f.update(u)
	}
	f.update(map[string]any{"sessionUpdate": acp.UpToolCall, "toolCallId": "flow1", "title": "Workflow", "kind": "other", "status": "in_progress", "name": "workflow",
		"rawInput": map[string]string{"description": "Review the change", "script": "export const meta = { name: 'review' }"}})
	for i := range n {
		say(i, "running", "")
	}
	if stall {
		select {
		case <-cancel:
		case <-f.done:
		}
		return false
	}
	say(n, "done", "completed")
	f.say("the workflow is done")
	return true
}
