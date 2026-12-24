package main

// tile_kids_flow_test.go — a workflow's card (D411) against a double of the
// workflow engine: its run, its events and its end, as workflow_*.go make
// them.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// flowDouble offers a tool that makes a workflow's run below the
// conversation, as the engine's `workflow` does, and answers at once: the
// test then publishes that run's views and ends it.
func flowDouble(t *testing.T, open func() *tileSession) (made chan int64) {
	made = make(chan int64, 1)
	tileExtraTools = append(tileExtraTools, tileExtraTool{
		spec: toolSpec{Type: "function", Function: funcDef{Name: "flow_double", Description: "test", Parameters: obj([]string{"script"}, map[string]any{"script": strProp("the script")})}},
		run: func(ctx context.Context, args map[string]any) (string, error) {
			ss := open()
			var run int64
			err := ss.eng.fenced(func(tx *DB) error {
				var err error
				if run, err = tx.createRunStamped("review", "{}", ss.root, statusRunning, runStamp{Engine: engineWorkflow}); err != nil {
					return err
				}
				var link int64
				if err := tx.q.QueryRow(`INSERT INTO links (parent_id, child_id, tool_call_id, mode, deadline, label, created) VALUES (?, ?, '', 'bg', 0, 'review', ?) RETURNING id`,
					ss.root, run, ss.eng.unix()).Scan(&link); err != nil {
					return err
				}
				ss.eng.emitStep(tx, ss.root, tx.journal(ss.root, "spawn", map[string]any{"runId": run, "linkId": link, "toolCallId": toolCallOf(ctx)}))
				ss.eng.emitLink(tx, ss.root, link)
				return nil
			})
			made <- run
			return fmt.Sprintf("started workflow #%d", run), err
		}})
	return made
}

func flowOf(done int, state string) *workflowView {
	return &workflowView{ID: 2, Name: "review", State: state, Agents: 3, Done: done, Running: 3 - done, Log: []workflowLog{},
		Phases: []workflowPhase{{Title: "Find", Agents: []workflowAgent{{Run: 3, Label: "main.go", State: "running"}}}}, Script: "the detail's alone"}
}

// TestTileFlowCard: a workflow is one card: the newest view once a second at
// most, at once when its state changes, the same in words; its agents have
// no cards; the card ends with the result; a reopened session has it again.
func TestTileFlowCard(t *testing.T) {
	tileTest(t)
	open := tileOpen(t)
	made := flowDouble(t, open)
	prevEvery, prevWords, prevView := tileFlowEvery, tileFlowWords, tileFlowView
	tileFlowView = nil
	tileFlowEvery = time.Hour // what isn't sent at once is held until the end
	tileFlowWords = func(v *workflowView) string {
		return fmt.Sprintf("%s: %s, %d of %d", v.Name, v.State, v.Done, v.Agents)
	}
	t.Cleanup(func() { tileFlowEvery, tileFlowWords, tileFlowView = prevEvery, prevWords, prevView })
	f := newTileFakeModel(t, nil)
	f.script = func(r *tileReq) tileReply {
		switch {
		case r.has("[subagent results"):
			return tileReply{Text: "The review is in."}
		case r.lastTool() == "":
			return tileReply{Calls: []tileFakeCall{fcall("w", "flow_double", map[string]any{"script": "return 1", "summary": "Review it"})}}
		}
		return tileReply{Text: "It runs."}
	}
	env, cwd := tileTestEnv(t, f), t.TempDir()
	h, err := startTile(t, env, cwd, tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	from := h.send("review it")
	var run int64
	select {
	case run = <-made:
	case <-time.After(20 * time.Second):
		t.Fatal("the call never came")
	}
	h.said(from, "It runs.")
	ss := open()
	publish := func(v *workflowView) {
		ss.eng.hub.publish(&Event{Type: evWorkflow, Run: run, Root: ss.root, Data: map[string]any{"run": run, "view": v}})
	}
	publish(flowOf(0, "running")) // the state is new: at once
	publish(flowOf(1, "running")) // held
	publish(flowOf(2, "running")) // held, in the other's place
	// the workflow's run writes its result, an agent of its speaks: no card, no text
	ss.eng.hub.publish(&Event{Type: evText, Run: run, Root: ss.root, Data: map[string]any{"text": "I am an agent"}})
	agentRun, err := ss.db.createRunStamped("main.go", "{}", run, statusIdle, runStamp{})
	if err != nil {
		t.Fatal(err)
	}
	ss.eng.hub.publish(&Event{Type: evText, Run: agentRun, Root: ss.root, Data: map[string]any{"text": "I am an agent"}})
	views := func(h *tileHarness, from int) (out []string) {
		for _, d := range h.ofType(from, len(h.events()), acp.EvToolUpdate) {
			if v, ok := d["workflow"].(map[string]any); ok {
				if v["script"] != nil || d["id"] != "w" || d["parent"] != nil {
					t.Fatalf("a view's event %v", d)
				}
				out = append(out, fmt.Sprintf("%v %v %s", v["state"], v["done"], firstTextOf(d)))
			}
		}
		return out
	}
	h.waitEvent(from, 20*time.Second, "the first view", func(_ acp.Event, d map[string]any) bool { return d["workflow"] != nil }) // (it was sent; it crosses the wire)
	if got := views(h, from); fmt.Sprint(got) != "[running 0 review: running, 0 of 3]" {
		t.Fatalf("views while it runs: %q", got)
	}
	tileFlowEvery = 0
	publish(flowOf(2, "running"))
	if h.c.Status() != acp.StatusRunning {
		t.Fatal("the prompt ended over the workflow")
	}
	wf, _ := ss.db.getRun(run)
	if err := ss.eng.fenced(func(tx *DB) error {
		_ = tx.setStatus(run, statusDone, 0, "", "")
		ss.eng.settleOwnLink(tx, wf, linkDone, outcomeDone, `{"findings": 0}`)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	stop, end := h.turnEnd(from)
	if stop != "end_turn" || !strings.HasSuffix(h.topText(from, end), "The review is in.") || strings.Contains(h.text(from, end, false), "I am an agent") {
		t.Fatalf("stop %q said %q", stop, h.text(from, end, false))
	}
	if got := views(h, from); fmt.Sprint(got) != "[running 0 review: running, 0 of 3 running 2 review: running, 2 of 3 done 2 review: done, 2 of 3\n\n{\"findings\": 0}]" {
		t.Fatalf("views: %q", got)
	}
	if c := h.tool(from, end, "w"); fmt.Sprint(c.statuses) != "[pending in_progress completed]" || c.merged["subagent"] != nil {
		t.Fatalf("card %v %v", c.statuses, c.merged)
	}
	sid, _ := h.c.Session()
	h.close()
	tileFlowView = func(d *DB, id int64, detail bool) (*workflowView, error) { return flowOf(3, "done"), nil }
	h2, err := startTile(t, env, cwd, tileStart{resume: sid})
	if err != nil {
		t.Fatal(err)
	}
	if got := views(h2, 0); len(got) == 0 || got[len(got)-1] != "done 3 review: done, 3 of 3\n\n{\"findings\": 0}" {
		t.Fatalf("replayed views: %q", got)
	}
	if c := h2.tool(0, len(h2.events()), "w"); c.statuses[len(c.statuses)-1] != "completed" {
		b, _ := json.Marshal(c.merged)
		t.Fatalf("replayed card %v %s", c.statuses, b)
	}
}
