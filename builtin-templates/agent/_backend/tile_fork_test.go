package main

// tile_fork_test.go — forks of a tile's conversation (D410) as its client
// and its provider see them.

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
)

// callLog keeps the model requests a session's engine makes, whole.
type callLog struct {
	LLM
	mu   sync.Mutex
	reqs []LLMRequest
}

func (l *callLog) Chat(ctx context.Context, req LLMRequest, on func(LLMEvent)) (LLMReply, error) {
	l.mu.Lock()
	r := req
	r.Msgs = append([]wireMsg(nil), req.Msgs...)
	l.reqs = append(l.reqs, r)
	l.mu.Unlock()
	return l.LLM.Chat(ctx, req, on)
}

// turns are run's requests, in order.
func (l *callLog) turns(run int64) (out []LLMRequest) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, r := range l.reqs {
		if r.Run == run && r.Purpose == "turn" {
			out = append(out, r)
		}
	}
	return out
}

// TestTileFork: a fork's first request is the conversation's next one up to
// the message that made it, so the provider has it cached; its card says
// what it is and holds what the fork did alone, live and replayed, never
// the conversation it started with; what is the conversation's business is
// refused; its answer comes back as any sub-agent's.
func TestTileFork(t *testing.T) {
	tileTest(t)
	var log *callLog
	var ss *tileSession
	tileOpened = func(s *tileSession) {
		if log == nil {
			ss, log = s, &callLog{LLM: s.eng.llm}
			s.eng.llm = log
		}
	}
	t.Cleanup(func() { tileOpened = nil })
	f := newTileFakeModel(t, nil)
	f.script = func(r *tileReq) tileReply {
		fork := r.has(forkHead)
		switch {
		case fork && r.results() == 3:
			return tileReply{Text: "Trying to plan.", Calls: []tileFakeCall{fcall("c1", "todo", map[string]any{"items": []any{map[string]any{"content": "x", "status": "pending"}}, "summary": "Plan"})}}
		case fork && r.results() == 4:
			return tileReply{Calls: []tileFakeCall{spawn("s2", "deeper", "go deeper", false)}}
		case fork:
			return tileReply{Text: "The side job is done."}
		case r.has("The side job is done."):
			return tileReply{Text: "All in."}
		case r.results() == 0:
			return tileReply{Think: "First a note.", Text: "Noting.", Calls: []tileFakeCall{fcall("c1", "memory_set", map[string]any{"key": "k", "value": "v", "summary": "Note"})}}
		case r.results() == 1:
			return tileReply{Text: "Now both.", Calls: []tileFakeCall{fcall("f1", "subagent_spawn", map[string]any{"task": "Do the side job", "label": "side", "fork": true, "wait": false, "summary": "Fork"}),
				fcall("c2", "memory_get", map[string]any{"key": "k", "summary": "Read"})}}
		}
		return tileReply{Text: "Meanwhile."}
	}
	env, cwd := tileTestEnv(t, f), t.TempDir()
	h, err := startTile(t, env, cwd, tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	stop, from, end := h.prompt("go")
	if text := h.topText(from, end); stop != "end_turn" || !strings.HasPrefix(text, "Noting.Now both.") || !strings.HasSuffix(text, "All in.") {
		t.Fatalf("stop %q said %q", stop, text)
	}
	kid, err := ss.db.queryRuns(`WHERE parent_id=?`, ss.root)
	if err != nil || len(kid) != 1 {
		t.Fatalf("forks %v %v", kid, err)
	}
	own, forked := log.turns(ss.root), log.turns(kid[0].ID)
	assertForkPrefix(t, "a tile's fork", own[2], forked[0], "f1")
	check := func(what string, h *tileHarness, from, end int) {
		t.Helper()
		c := h.tool(from, end, "f1")
		evs, _ := h.under(from, end, "f1")
		var calls []string
		ids := map[string]string{}
		for _, e := range evs {
			if e["type"] == "tool.call" {
				calls = append(calls, fmt.Sprint(e["name"]))
				ids[fmt.Sprint(e["name"])] = fmt.Sprint(e["id"])
			}
		}
		if c.merged["fork"] != true || c.merged["subagent"] != true || firstTextOf(c.merged) != "The side job is done." || c.statuses[len(c.statuses)-1] != "completed" {
			t.Fatalf("%s: card %v %v", what, c.statuses, c.merged)
		}
		if got := kidText(evs); got != "Trying to plan.The side job is done." || fmt.Sprint(calls) != "[todo subagent_spawn]" {
			t.Fatalf("%s: under it %q, calls %v", what, got, calls)
		}
		for name, why := range map[string]string{"todo": "the plan is the conversation's", "subagent_spawn": "depth limit"} {
			if r := h.tool(from, end, ids[name]); r.statuses[len(r.statuses)-1] != "failed" || !strings.Contains(firstTextOf(r.merged), why) {
				t.Errorf("%s: call %s: %v %v", what, name, r.statuses, r.merged)
			}
		}
	}
	check("live", h, from, end)
	if !strings.Contains(asString(forked[0].Msgs[len(forked[0].Msgs)-1].Content), "The files are the same ones") {
		t.Error("the directive isn't a tile's")
	}
	sid, _ := h.c.Session()
	h.close()
	h2, err := startTile(t, env, cwd, tileStart{resume: sid})
	if err != nil {
		t.Fatal(err)
	}
	check("replayed", h2, 0, len(h2.events()))
}

// TestTileKidsKeepOffTheDoor: a fork's list is the conversation's, so what
// the door offers the conversation alone is refused when it calls it; a
// blank sub-agent isn't offered it.
func TestTileKidsKeepOffTheDoor(t *testing.T) {
	tileTest(t)
	tileModeOn.Store(true)
	cfg := tileConfig(tileEnv{}, "prompt", "m1")
	fork := cfg
	fork.Fork = &forkOrigin{Run: 1}
	kid := childConfig(cfg, "")
	for tool := range tileNotAKids {
		name := "mcp:" + tileDoor + ":" + tool
		if forkRefused(fork, tc("c", name, "{}")) == "" || !kid.denied(name) || cfg.denied(name) {
			t.Errorf("%s: a fork, a sub-agent or the conversation", name)
		}
	}
	if name := "mcp:" + tileDoor + ":tile_build"; forkRefused(fork, tc("c", name, "{}")) != "" || kid.denied(name) {
		t.Errorf("%s is for all", name)
	}
}
