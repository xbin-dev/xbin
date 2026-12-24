// tile_kids_flow.go — a workflow as a tile agent's client sees it (D411,
// API.md §Tile mode, "Updates"): one card, its call's, that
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
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// tileFlowEvery is the least time between two views on a card. A var for
// the tests.
var tileFlowEvery = time.Second

// The view's producer and its words (workflow_view.go). Vars for the tests.
var (
	tileFlowView  = (*DB).workflowViewOf
	tileFlowWords = workflowWords
)

// A script named by path is a file here, resolved as read resolves one; the
// other modes keep their session files.
func init() {
	session := workflowFile
	workflowFile = func(ctx context.Context, ag *Agent, run *Run, cfg Config, path string) (string, error) {
		if !tileMode() {
			return session(ctx, ag, run, cfg, path)
		}
		return ag.tileScript(ctx, run, cfg, path)
	}
}

func (ag *Agent) tileScript(ctx context.Context, run *Run, cfg Config, path string) (string, error) {
	use, err := ag.sandboxUse(withSbxCall(ctx, sbxCall{run: run.ID, name: "read"}), rootOf(run), cfg, "")
	if err != nil {
		return "", err
	}
	p, err := use.path(path)
	if err != nil {
		return "", err
	}
	at, st, err := statFollow(ctx, use, p)
	switch {
	case err != nil:
		return "", err
	case st.Type != "file" || st.Size > maxWorkflowScript:
		return "", fmt.Errorf("%s is no script: at most %d KiB of text", p, maxWorkflowScript>>10)
	}
	data, _, err := use.env().ReadFile(ctx, use.ID, at, 0, 0, maxWorkflowScript)
	if err != nil {
		return "", err
	}
	if looksBinary(data) {
		return "", fmt.Errorf("%s is no script: it isn't text", p)
	}
	return string(data), nil
}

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
		u["content"] = textContent(s)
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
	return tileFlowWords(&v)
}

// endFlow is a workflow's last view on its card's end; the end's words: the
// view's, and the result as the model gets it.
func (t *tileTranslator) endFlow(k *tileKid, u map[string]any, result string) string {
	if tileFlowView != nil {
		if v, err := tileFlowView(t.s.db, k.run, false); err == nil && v != nil {
			k.flow.view = v
		}
	}
	if v := k.flow.view; v != nil && tileFlowView != nil && u["status"] != acp.ToolCompleted && v.Done > 0 {
		// it ended without a result: what its agents had answered is all there is of it, and nobody else has it to show
		if d, err := tileFlowView(t.s.db, k.run, true); err == nil && d != nil {
			k.flow.view = d.answersWithin(tileKidAnswer)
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
	return strings.TrimSpace(t.flowInto(k, u) + "\n\n" + result)
}
