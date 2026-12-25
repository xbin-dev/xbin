package main

// tile_flow_test.go — a workflow of a tile's conversation (D411), the real
// engine's: its card, what its agents ask, Stop, a process that dies.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
)

const tileFlowScript = `export const meta = { name: 'review', description: 'Review two files', phases: [{ title: 'Find' }] }
phase('Find')
const r = await parallel(['one', 'two'].map((n) => () => agent('look at ' + n, { label: n })))
return r.join(' and ')`

func flowCall(id string) tileFakeCall {
	return fcall(id, "workflow", map[string]any{"script": tileFlowScript, "summary": "Review it"})
}

// flowsOf are the views call id carried, as "<state> <done>/<agents>".
func (h *tileHarness) flowsOf(from int, id string) (out []string) {
	for _, d := range h.ofType(from, len(h.events()), acp.EvToolUpdate) {
		if v, ok := d["workflow"].(map[string]any); ok && d["id"] == id {
			out = append(out, fmt.Sprintf("%v %v/%v", v["state"], v["done"], v["agents"]))
		}
	}
	return out
}

// TestTileFlow: a workflow in "Ask before changes": one card with its view;
// its agents have none, and what one of them asks says whose it is and is
// answered to it; the prompt is held for it, and its result starts the
// conversation again.
func TestTileFlow(t *testing.T) {
	tileTest(t)
	open := tileOpen(t)
	cwd := t.TempDir()
	f := newTileFakeModel(t, nil)
	writeFile(t, filepath.Join(cwd, "review.js"), tileFlowScript)
	f.script = func(r *tileReq) tileReply {
		switch {
		case r.kid() && strings.Contains(r.task(), "look at one") && r.results() == 0:
			return tileReply{Calls: []tileFakeCall{fcall("c", "bash", map[string]any{"command": "echo hi > one.txt", "summary": "Write"})}}
		case r.kid() && strings.Contains(r.task(), "look at one"):
			return tileReply{Text: "ONE"}
		case r.kid() && r.results() == 0: // what it leaves running is stopped, and not said in the answer the script reads
			return tileReply{Calls: []tileFakeCall{fcall("c", "bash", map[string]any{"command": "exec sleep 300", "background": true, "summary": "Serve"})}}
		case r.kid():
			return tileReply{Text: "TWO"}
		case r.has("ONE and TWO"):
			return tileReply{Text: "The review is in."}
		case r.results() == 0: // the script a file of the tile's
			return tileReply{Calls: []tileFakeCall{fcall("w", "workflow", map[string]any{"path": "review.js", "summary": "Review it"})}}
		}
		return tileReply{Text: "It runs."}
	}
	h, err := startTile(t, tileTestEnv(t, f), cwd, tileStart{mode: tileModeAsk})
	if err != nil {
		t.Fatal(err)
	}
	from := h.send("review it")
	asks := h.asks(from, 2)
	ask := askOf(t, asks, "review, one")
	h.answer(askOf(t, asks, "review, two").PID, acp.AllowOnce)
	if ask.Meta["title"] != "review, one: echo hi > one.txt" || ask.ToolCall.Parent != "w" {
		t.Fatalf("asked %+v", ask)
	}
	h.said(from, "It runs.")
	h.answer(ask.PID, acp.AllowOnce)
	stop, end := h.turnEnd(from)
	if stop != "end_turn" || h.topText(from, end) != "It runs.The review is in." {
		t.Fatalf("stop %q said %q", stop, h.text(from, end, false))
	}
	if _, err := os.Stat(filepath.Join(cwd, "one.txt")); err != nil {
		t.Fatal("the allowed command didn't run")
	}
	c := h.tool(from, end, "w")
	flows := h.flowsOf(from, "w")
	if c.statuses[len(c.statuses)-1] != "completed" || len(flows) == 0 || flows[len(flows)-1] != "done 2/2" || !strings.HasSuffix(firstTextOf(c.merged), "\n\nONE and TWO") {
		t.Fatalf("card %v %v %q", c.statuses, flows, firstTextOf(c.merged))
	}
	if under, _ := h.under(from, end, "w"); len(under) != 0 {
		t.Fatalf("its agents have cards: %v", under)
	}
	h.quiet(f, open())
}

// TestTileFlowStopAndCrash: Stop ends a workflow and its agents, and the
// next message says so; a process that dies with one leaves nothing that
// goes on by itself, and the reopened session tells the card as it ended.
func TestTileFlowStopAndCrash(t *testing.T) {
	tileTest(t)
	open := tileOpen(t)
	f := newTileFakeModel(t, nil)
	f.script = func(r *tileReq) tileReply {
		switch {
		case r.kid():
			return tileReply{Gate: make(chan struct{})}
		case r.has("third, please"):
			return tileReply{Text: "Fine."}
		case strings.HasPrefix(r.lastTool(), "started workflow"):
			return tileReply{Text: "It runs."}
		case r.has("second, please"):
			return tileReply{Calls: []tileFakeCall{flowCall("w2")}}
		}
		return tileReply{Calls: []tileFakeCall{flowCall("w1")}}
	}
	env, cwd := tileTestEnv(t, f), t.TempDir()
	h, err := startTile(t, env, cwd, tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	working := func(calls int) func() bool { // its two agents work, and their calls (counted from the first) have reached the model: one that comes later isn't one made later
		return func() bool {
			s, _ := open().db.treeState(open().root)
			n := 0
			for _, r := range f.calls("turn") {
				if r.kid() {
					n++
				}
			}
			return resting(s.status) && s.live == 3 && n == calls
		}
	}
	from := h.send("first, please")
	h.said(from, "It runs.")
	waitFor(t, "its agents' calls", working(2))
	if err := h.c.Cancel(); err != nil {
		t.Fatal(err)
	}
	stop, _ := h.turnEnd(from)
	if flows := h.flowsOf(from, "w1"); stop != "cancelled" || flows[len(flows)-1] != "canceled 0/2" {
		t.Fatalf("stop %q %v", stop, flows)
	}
	h.quiet(f, open())
	from = h.send("second, please")
	h.said(from, "It runs.")
	told := false
	for _, r := range f.calls("turn") {
		told = told || r.has("Your sub-agents were stopped too: #2 (review, a workflow: started again with resume 2")
	}
	if !told {
		t.Fatal("the next message doesn't say the workflow was stopped")
	}
	waitFor(t, "its agents' calls", working(4))
	sid, _ := h.c.Session()
	h.close()
	calls := len(f.calls("turn"))
	h2, err := startTile(t, env, cwd, tileStart{resume: sid})
	if err != nil {
		t.Fatal(err)
	}
	h2.quiet(f, open())
	if n := len(f.calls("turn")); n != calls {
		t.Fatalf("%d model calls with no prompt", n-calls)
	}
	for _, id := range []string{"w1", "w2"} {
		flows := h2.flowsOf(0, id)
		if c := h2.tool(0, len(h2.events()), id); len(flows) == 0 || flows[len(flows)-1] != "canceled 0/2" || c.statuses[len(c.statuses)-1] != "cancelled" {
			t.Fatalf("card %s replayed: %v %v", id, c.statuses, flows)
		}
	}
	if stop, _, _ := h2.prompt("third, please"); stop != "end_turn" {
		t.Fatalf("stop %q", stop)
	}
}

// TestTileFlowOff: the person switched workflows off: the tool isn't
// offered; sub-agents and forks are.
func TestTileFlowOff(t *testing.T) {
	tileTest(t)
	f := newTileFakeModel(t, func(*tileReq) tileReply { return tileReply{Text: "ok"} })
	for _, off := range []bool{false, true} {
		env := tileTestEnv(t, f)
		env.NoWorkflows = off
		h, err := startTile(t, env, t.TempDir(), tileStart{})
		if err != nil {
			t.Fatal(err)
		}
		h.prompt("hi")
		turns := f.calls("turn")
		tools := "," + strings.Join(turns[len(turns)-1].Tools, ",") + ","
		if strings.Contains(tools, ",workflow,") == off || !strings.Contains(tools, ",subagent_spawn,") {
			t.Errorf("switched off %v: %s", off, tools)
		}
		h.close()
	}
}

// covers D418 — a tile session's workflows have their person's figures, from
// its environment; what isn't a number is nothing set.
func TestTileFlowTokens(t *testing.T) {
	for _, c := range []struct {
		warn, most string
		w, m       int64
	}{{"", "", 3_000_000, 0}, {"5000000", "20000000", 5_000_000, 20_000_000}, {"x", "", 3_000_000, 0}} {
		env := readTileEnv(func(k string) string {
			return map[string]string{"XBIN_AGENT_WORKFLOW_WARN_TOKENS": c.warn, "XBIN_AGENT_WORKFLOW_MAX_TOKENS": c.most}[k]
		})
		if w, m := workflowTokens(tileConfig(env, "", "m")); w != c.w || m != c.m {
			t.Errorf("%q, %q: %d, %d", c.warn, c.most, w, m)
		}
	}
}

// TestTileFlowCutHasItsAnswers: a workflow that is stopped has no result;
// its card's last view has what its agents had answered, which no other view
// carries (each would be sent again every second).
func TestTileFlowCutHasItsAnswers(t *testing.T) {
	tileTest(t)
	prev := tileFlowEvery
	tileFlowEvery = 0
	t.Cleanup(func() { tileFlowEvery = prev })
	never := make(chan struct{})
	defer close(never)
	f := newTileFakeModel(t, nil)
	f.script = func(r *tileReq) tileReply {
		switch {
		case r.kid() && strings.Contains(r.task(), "look at one"):
			return tileReply{Text: "ONE has a bug"}
		case r.kid():
			return tileReply{Gate: never}
		case r.results() == 0:
			return tileReply{Calls: []tileFakeCall{flowCall("w")}}
		}
		return tileReply{Text: "It runs."}
	}
	h, err := startTile(t, tileTestEnv(t, f), t.TempDir(), tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	from := h.send("review it")
	h.waitEvent(from, 20*time.Second, "one agent's answer", func(_ acp.Event, d map[string]any) bool {
		v, _ := d["workflow"].(map[string]any)
		return v != nil && v["done"] == float64(1)
	})
	if err := h.c.Cancel(); err != nil {
		t.Fatal(err)
	}
	_, end := h.turnEnd(from)
	answers := func(d map[string]any) (out []string) {
		v, _ := d["workflow"].(map[string]any)
		phases, _ := v["phases"].([]any)
		for _, p := range phases {
			for _, a := range p.(map[string]any)["agents"].([]any) {
				if s := str(a.(map[string]any)["answer"]); s != "" {
					out = append(out, s)
				}
			}
		}
		return out
	}
	var last map[string]any
	for _, d := range h.ofType(from, end, acp.EvToolUpdate) {
		if d["id"] != "w" || d["workflow"] == nil {
			continue
		}
		if last != nil && len(answers(last)) != 0 {
			t.Errorf("a view before the end carries answers: %v", last)
		}
		last = d
	}
	if got := answers(last); len(got) == 0 || got[0] != "ONE has a bug" || last["workflow"].(map[string]any)["script"] != nil {
		t.Fatalf("the last view's answers %q: %v", got, last)
	}
}
