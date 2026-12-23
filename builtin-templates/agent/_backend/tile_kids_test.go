package main

// tile_kids_test.go — a tile agent's sub-agents (D409), end to end: the
// real tileServe, xbind's own ACP client, the scripted model over HTTP.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// kid: the call is a sub-agent's.
func (r *tileReq) kid() bool { return strings.Contains(r.system(), tileKidContract) }

// task is a sub-agent's: its first message.
func (r *tileReq) task() string {
	for _, m := range r.Msgs {
		if m["role"] == "user" {
			return stripReminder(msgText(m))
		}
	}
	return ""
}

// results is how many tool results the request holds.
func (r *tileReq) results() (n int) {
	for _, m := range r.Msgs {
		if m["role"] == "tool" {
			n++
		}
	}
	return n
}

// spawn is a subagent_spawn call; bg: in the background.
func spawn(id, label, task string, bg bool) tileFakeCall {
	return fcall(id, "subagent_spawn", map[string]any{"task": task, "label": label, "wait": !bg, "summary": "Start " + label})
}

// toolLog is what the events [from, to) say of call id: its statuses in
// order, and where its first and last event are.
type toolLog struct {
	statuses    []string
	first, last int
	merged      map[string]any
}

func (h *tileHarness) tool(from, to int, id string) toolLog {
	l := toolLog{first: -1, last: -1, merged: map[string]any{}}
	evs := h.events()
	for i, e := range evs[from:min(to, len(evs))] {
		if e.Type != acp.EvToolCall && e.Type != acp.EvToolUpdate {
			continue
		}
		var d map[string]any
		_ = json.Unmarshal(e.Data, &d)
		if d["id"] != id {
			continue
		}
		if l.first < 0 {
			l.first = i
		}
		l.last = i
		if s, _ := d["status"].(string); s != "" && (len(l.statuses) == 0 || l.statuses[len(l.statuses)-1] != s) {
			l.statuses = append(l.statuses, s)
		}
		for k, v := range d {
			l.merged[k] = v
		}
	}
	return l
}

// under are the events [from, to) nested under card, with where each is.
func (h *tileHarness) under(from, to int, card string) (evs []map[string]any, at []int) {
	all := h.events()
	for i, e := range all[from:min(to, len(all))] {
		var d map[string]any
		_ = json.Unmarshal(e.Data, &d)
		if d["parent"] == card {
			d["type"] = e.Type
			evs, at = append(evs, d), append(at, i)
		}
	}
	return evs, at
}

func kidText(evs []map[string]any) string {
	var b strings.Builder
	for _, e := range evs {
		if e["type"] == acp.EvMessageDelta {
			b.WriteString(e["text"].(string))
		}
	}
	return b.String()
}

// topText is what the conversation itself said.
func (h *tileHarness) topText(from, to int) string {
	var b strings.Builder
	for _, d := range h.ofType(from, to, acp.EvMessageDelta) {
		if d["parent"] == nil && d["role"] == "agent" {
			b.WriteString(d["text"].(string))
		}
	}
	return b.String()
}

// TestTileKidsNest: a sub-agent in the background, started among other
// calls: its card comes first and ends last with the answer; its thoughts,
// words and calls are under it, under ids of their own though both runs
// used the same; the conversation answers meanwhile and once more with the
// result, all in one prompt.
func TestTileKidsNest(t *testing.T) {
	tileTest(t)
	let := make(chan struct{})
	f := newTileFakeModel(t, nil)
	f.script = func(r *tileReq) tileReply {
		switch {
		case r.kid() && r.lastTool() == "":
			return tileReply{Think: "Shapes first.", Text: "Drawing.", Calls: []tileFakeCall{fcall("c1", "memory_set", map[string]any{"key": "shape", "value": "circle", "summary": "Keep the shape"})}}
		case r.kid():
			return tileReply{Text: "The icon is a circle.", Gate: let}
		case r.has("The icon is a circle."):
			return tileReply{Text: "All done: the icon is in."}
		case r.lastTool() == "":
			return tileReply{Text: "Starting.", Calls: []tileFakeCall{spawn("s1", "icon", "Draw the icon", true), fcall("c1", "memory_set", map[string]any{"key": "plan", "value": "x", "summary": "Keep the plan"})}}
		}
		return tileReply{Text: "I build meanwhile."}
	}
	h, err := startTile(t, tileTestEnv(t, f), t.TempDir(), tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	from := len(h.events())
	if err := h.c.Send(context.Background(), "make a tile"); err != nil {
		t.Fatal(err)
	}
	h.waitEvent(from, 20*time.Second, "the conversation's own answer", func(e acp.Event, d map[string]any) bool {
		return e.Type == acp.EvMessageDelta && d["parent"] == nil && strings.Contains(fmt.Sprint(d["text"]), "eanwhile")
	})
	if h.c.Status() != acp.StatusRunning {
		t.Fatalf("the prompt ended with its sub-agent at work: %s", h.c.Status())
	}
	close(let)
	stop, end := h.turnEnd(from)
	if stop != "end_turn" {
		t.Fatalf("stop %q", stop)
	}
	if got := h.topText(from, end); got != "Starting.I build meanwhile.All done: the icon is in." {
		t.Fatalf("the conversation said %q", got)
	}
	card := h.tool(from, end, "s1")
	if fmt.Sprint(card.statuses) != "[pending in_progress completed]" || card.merged["subagent"] != true {
		t.Fatalf("card %v %v", card.statuses, card.merged)
	}
	raw := card.merged["rawInput"].(map[string]any)
	if raw["prompt"] != "Draw the icon" || raw["description"] != "icon" || card.merged["label"] != "icon" || firstTextOf(card.merged) != "The icon is a circle." {
		t.Fatalf("card %v", card.merged)
	}
	if st := card.merged["stats"].(map[string]any); st["steps"] != 2.0 || st["tokens"].(float64) < 100 {
		t.Fatalf("stats %v", st)
	}
	evs, at := h.under(from, end, "s1")
	if kidText(evs) != "Drawing.The icon is a circle." || at[0] < card.first || at[len(at)-1] > card.last {
		t.Fatalf("under the card: %q at %v, the card %d to %d", kidText(evs), at, card.first, card.last)
	}
	kidCall, thought := "", ""
	for _, e := range evs {
		if e["type"] == acp.EvToolCall {
			kidCall, _ = e["id"].(string)
		}
		if e["type"] == acp.EvThoughtDelta {
			thought += e["text"].(string)
		}
	}
	if thought != "Shapes first." || !strings.HasSuffix(kidCall, "-c1") {
		t.Fatalf("thought %q, call %q", thought, kidCall)
	}
	if own, his := h.tool(from, end, "c1"), h.tool(from, end, kidCall); own.merged["parent"] != nil || fmt.Sprint(own.statuses) != "[pending in_progress completed]" ||
		fmt.Sprint(his.statuses) != "[pending in_progress completed]" || his.merged["rawInput"].(map[string]any)["key"] != "shape" {
		t.Fatalf("own %v %v, its %v %v", own.statuses, own.merged, his.statuses, his.merged)
	}
	// the context figure is the conversation's alone
	for _, st := range h.ofType(from, end+1, acp.EvStatus) {
		if u, ok := st["usage"].(map[string]any); ok && u["used"].(float64) < 500 {
			t.Fatalf("usage %v", u)
		}
	}
	turns := 0
	for _, e := range h.events()[from:] {
		if e.Type == acp.EvTurnEnd {
			turns++
		}
	}
	if turns != 1 {
		t.Fatalf("%d turn ends for one prompt", turns)
	}
}

// TestTileKidsAgainAndReplay: a finished sub-agent set to work again in a
// later prompt works under that message's card, not under one of an earlier
// turn; the session reopened after its process died in the middle tells the
// same, each piece under its card, stops what was at work, and starts
// nothing before the next prompt — which is told.
func TestTileKidsAgainAndReplay(t *testing.T) {
	tileTest(t)
	open := tileOpen(t)
	never := make(chan struct{})
	defer close(never)
	f := newTileFakeModel(t, nil)
	f.script = func(r *tileReq) tileReply {
		switch {
		case r.kid() && r.task() == "hang":
			return tileReply{Gate: never}
		case r.kid() && r.has("and in blue"):
			return tileReply{Text: "Blue circle."}
		case r.kid() && r.lastTool() == "":
			return tileReply{Text: "Drawing.", Calls: []tileFakeCall{fcall("k", "memory_set", map[string]any{"key": "shape", "value": "circle", "summary": "Keep the shape"})}}
		case r.kid():
			return tileReply{Text: "Black circle."}
		case r.lastTool() != "":
			return tileReply{Text: "Answered: " + firstLineOf(r.lastTool())}
		case r.has("third, please"):
			return tileReply{Text: "I go on."}
		case r.has("second, please"):
			return tileReply{Calls: []tileFakeCall{fcall("m", "subagent_message", map[string]any{"id": 2, "text": "and in blue", "wait": true, "summary": "Ask for blue"}),
				spawn("h", "hanging", "hang", true)}}
		}
		return tileReply{Calls: []tileFakeCall{spawn("s", "icon", "Draw it", false)}}
	}
	env, cwd := tileTestEnv(t, f), t.TempDir()
	h, err := startTile(t, env, cwd, tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	stop, from, end := h.prompt("first, please")
	if c := h.tool(from, end, "s"); stop != "end_turn" || fmt.Sprint(c.statuses) != "[pending in_progress completed]" {
		t.Fatalf("stop %q card %v", stop, c.statuses)
	}
	from = h.send("second, please")
	h.said(from, "Answered: started subagent #3")
	check := func(h *tileHarness, from, end int, replayed bool) {
		t.Helper()
		m := h.tool(from, end, "m")
		evs, _ := h.under(from, end, "m")
		if m.merged["subagent"] != true || m.statuses[len(m.statuses)-1] != "completed" || firstTextOf(m.merged) != "Blue circle." || kidText(evs) != "Blue circle." ||
			m.merged["rawInput"].(map[string]any)["prompt"] != "and in blue" || fmt.Sprint(m.merged["stats"].(map[string]any)["steps"]) != "1" {
			t.Fatalf("the message's card (replayed %v): %v %v under it %q", replayed, m.statuses, m.merged, kidText(evs))
		}
		s, i := h.under(from, end, "s")
		if !replayed {
			if len(s) != 0 {
				t.Fatalf("an earlier turn's card moved: %v", s)
			}
			return
		}
		c := h.tool(from, end, "s")
		if kidText(s) != "Drawing.Black circle." || i[0] < c.first || i[len(i)-1] > c.last || firstTextOf(c.merged) != "Black circle." || fmt.Sprint(c.merged["stats"].(map[string]any)["steps"]) != "2" {
			t.Fatalf("the first card replayed: %q %v", kidText(s), c.merged)
		}
		if k := h.tool(from, end, "2-k"); k.merged["parent"] != "s" || k.statuses[len(k.statuses)-1] != "completed" {
			t.Fatalf("its call replayed: %v", k.merged)
		}
	}
	check(h, from, len(h.events()), false)
	waitFor(t, "the hanging one's call", func() bool {
		s, _ := open().db.treeState(open().root)
		return resting(s.status) && s.live == 1
	})
	sid, _ := h.c.Session()
	h.close()
	calls := len(f.calls("turn"))
	h2, err := startTile(t, env, cwd, tileStart{resume: sid})
	if err != nil {
		t.Fatal(err)
	}
	check(h2, 0, len(h2.events()), true)
	if c := h2.tool(0, len(h2.events()), "h"); c.statuses[len(c.statuses)-1] != "cancelled" || !strings.Contains(firstTextOf(c.merged), "the agent's process ended") {
		t.Fatalf("the one that was at work: %v %v", c.statuses, c.merged)
	}
	h2.quiet(f, open())
	if n := len(f.calls("turn")); n != calls {
		t.Fatalf("%d model calls with no prompt", n-calls)
	}
	stop, from, end = h2.prompt("third, please")
	if stop != "end_turn" || h2.topText(from, end) != "I go on." {
		t.Fatalf("stop %q %q", stop, h2.topText(from, end))
	}
	turns := f.calls("turn")
	if r := turns[len(turns)-1]; !r.has("this agent's process ended before your previous turn was over. Your sub-agents were stopped too: #3 (hanging).") {
		t.Fatalf("the next prompt isn't told: %q", msgText(r.Msgs[len(r.Msgs)-1]))
	}
}

// TestTileKidsFail: a sub-agent whose model call fails, one that says it is
// blocked and one that couldn't be started have failed cards that say why.
func TestTileKidsFail(t *testing.T) {
	tileTest(t)
	f := newTileFakeModel(t, nil)
	f.script = func(r *tileReq) tileReply {
		switch {
		case r.kid() && r.task() == "break":
			return tileReply{Status: 400, Body: `{"error":{"message":"the model says no"}}`}
		case r.kid():
			return tileReply{Calls: []tileFakeCall{fcall("q", "ask_user", map[string]any{"question": "Which colour?", "summary": "Ask"})}}
		case r.lastTool() == "":
			return tileReply{Calls: []tileFakeCall{spawn("a", "breaks", "break", false), spawn("b", "asks", "ask", false), spawn("c", "nothing", "", false)}}
		}
		return tileReply{Text: "I see."}
	}
	h, err := startTile(t, tileTestEnv(t, f), t.TempDir(), tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	_, from, end := h.prompt("go")
	for id, want := range map[string]string{"a": "the model says no", "b": "BLOCKED: Which colour?", "c": "task is required"} {
		if c := h.tool(from, end, id); c.statuses[len(c.statuses)-1] != "failed" || !strings.Contains(firstTextOf(c.merged), want) {
			t.Errorf("card %s: %v %v", id, c.statuses, c.merged)
		}
	}
	if text := h.topText(from, end); text != "I see." {
		t.Fatalf("said %q", text)
	}
}

// TestTileKidsPrompt: a sub-agent has the tile prompt, the instruction files
// and the contract, then its caller's words if any; two siblings' requests
// are the same up to their task, so the provider has the second's prompt
// cached; none is offered what it can't use.
func TestTileKidsPrompt(t *testing.T) {
	tileTest(t)
	f := newTileFakeModel(t, nil)
	f.script = func(r *tileReq) tileReply {
		switch {
		case r.kid():
			return tileReply{Text: "Ok."}
		case r.results() == 0:
			b := spawn("b", "second", "two", false)
			return tileReply{Calls: []tileFakeCall{spawn("a", "first", "one", false), b,
				fcall("c", "subagent_spawn", map[string]any{"task": "three", "system": "Answer in rhyme.", "summary": "Start"})}}
		}
		return tileReply{Text: "End."}
	}
	env, cwd := tileTestEnv(t, f), t.TempDir()
	writeFile(t, cwd+"/AGENTS.md", "Use tabs in this tile.")
	h, err := startTile(t, env, cwd, tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	h.prompt("go")
	turns := f.calls("turn")
	// what is the run's own — its task pinned, its notes — comes after what is the same for all
	parent, _, _ := strings.Cut(turns[0].system(), "\n\n"+taskHeading)
	shared := func(r *tileReq) string { s, _, _ := strings.Cut(r.system(), "\n\n"+taskHeading); return s }
	kids := map[string]*tileReq{}
	for _, r := range turns {
		if r.kid() {
			kids[strings.TrimSpace(r.task())] = r
		}
	}
	one, two, three := kids["one"], kids["two"], kids["three"]
	if one == nil || two == nil || three == nil {
		t.Fatalf("sub-agents %v", kids)
	}
	if shared(one) != shared(two) || !strings.HasPrefix(one.system(), parent) || !strings.Contains(one.system(), "Use tabs in this tile.") {
		t.Fatal("two siblings' prompts aren't one, or lack the conversation's")
	}
	if !strings.HasPrefix(three.system(), parent) || !strings.Contains(three.system(), "Answer in rhyme.") {
		t.Fatal("a sub-agent told how to answer lost the tile prompt")
	}
	if own := len(shared(one)) - len(parent); own > 2000 {
		t.Fatalf("the contract is %d bytes", own)
	}
	tools := func(r *tileReq) string {
		var b struct{ Tools json.RawMessage }
		_ = json.Unmarshal(r.raw, &b)
		return string(b.Tools)
	}
	if tools(one) != tools(two) || tools(one) != tools(three) {
		t.Fatal("two siblings' tools differ")
	}
	for _, no := range []string{"subagent_spawn", "ask_user", "todo", "workflow"} {
		if strings.Contains(","+strings.Join(one.Tools, ",")+",", ","+no+",") {
			t.Errorf("%s offered to a sub-agent", no)
		}
	}
}
