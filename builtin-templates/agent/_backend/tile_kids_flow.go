// tile_kids_flow.go — a workflow as a tile agent's client sees it (D411,
// plans/agent-fanout.md §4 "What people see"): one card, its call's, that
// carries the workflow's view in _meta.xbin.workflow and the same in words
// as its content, for a client that doesn't know the view. Its agents have
// no cards of their own; what one of them asks the person is asked
// (tile_perm.go).
//
// The engine publishes a view at each change; the card takes one a second
// at most — the newest, never a queue — and at once what changes the
// workflow's state.
package main

import (
	"encoding/json"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// tileEvWorkflow is the engine's event of a workflow's view: Run is the
// workflow, Data {run, view} (workflow_view.go).
const tileEvWorkflow = "workflow"

// tileFlowEvery is the least time between two views on a card. A var for
// the tests.
var tileFlowEvery = time.Second

// The view's producer and its words: the workflow engine's. nil until it
// sets them: a card then says what the events said, and no words.
var (
	tileFlowView  func(d *DB, run int64) (workflowView, bool)
	tileFlowWords func(v workflowView) string
)

// tileFlow is a workflow's card (the translator's lock guards it).
type tileFlow struct {
	view  *workflowView // the newest
	state string        // as last sent
	sent  time.Time
	timer *time.Timer // a view waits for its second
}

// workflowMoved: a workflow published its view.
func (t *tileTranslator) workflowMoved(ev *Event) {
	view, ok := flowViewOf(ev.Data)
	if !ok {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	k := t.kidOf(ev.Run)
	if k == nil || k.flow == nil || k.ended {
		return
	}
	f := k.flow
	f.view = &view
	wait := tileFlowEvery - time.Since(f.sent)
	switch {
	case view.State != f.state || wait <= 0:
		t.sendFlow(k)
	case f.timer == nil:
		f.timer = time.AfterFunc(wait, func() {
			t.mu.Lock()
			defer t.mu.Unlock()
			if f.timer != nil && !k.ended {
				t.sendFlow(k)
			}
		})
	}
}

// flowViewOf reads the event's view, whatever Go type carries it.
func flowViewOf(data any) (v workflowView, ok bool) {
	d, _ := data.(map[string]any)
	switch x := d["view"].(type) {
	case workflowView:
		return x, true
	case *workflowView:
		if x != nil {
			return *x, true
		}
	default:
		raw, err := json.Marshal(x)
		return v, err == nil && x != nil && json.Unmarshal(raw, &v) == nil
	}
	return v, false
}

func (t *tileTranslator) sendFlow(k *tileKid) {
	u := map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": k.card}
	if s := t.flowInto(k, u); s != "" {
		u["content"] = []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": s}}}
	}
	t.send(u)
}

// flowInto puts k's newest view into u; its words.
func (t *tileTranslator) flowInto(k *tileKid, u map[string]any) string {
	f := k.flow
	if f.timer != nil {
		f.timer.Stop()
		f.timer = nil
	}
	if f.view == nil {
		return ""
	}
	v := *f.view
	v.Script, v.Args = "", "" // the detail's alone
	f.state, f.sent = v.State, time.Now()
	xbinMeta(u)["workflow"] = v
	if tileFlowWords == nil {
		return ""
	}
	return tileFlowWords(v)
}

// endFlow is a workflow's last view on its card's end; the end's words: the
// view's, else the result as the model gets it.
func (t *tileTranslator) endFlow(k *tileKid, u map[string]any, result string) string {
	if tileFlowView != nil {
		if v, ok := tileFlowView(t.s.db, k.run); ok {
			k.flow.view = &v
		}
	}
	if v := k.flow.view; v != nil && v.State == "running" { // the last event came before the end
		c := *v
		switch u["status"] {
		case acp.ToolCompleted:
			c.State = "done"
		case acp.ToolCancelled:
			c.State = "canceled"
		default:
			c.State = "failed"
		}
		k.flow.view = &c
	}
	if words := t.flowInto(k, u); words != "" {
		return words
	}
	return result
}
