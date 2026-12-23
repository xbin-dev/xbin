package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// A fork is made for the provider's prompt cache (fork.go, D410): what
// decides it is that a fork's first request repeats its parent's next one,
// up to and including the assistant message that made it. Held here byte by
// byte, on both wires, for any two requests of any mode: the template's,
// a tile agent's, the workspace agent's.

// forkSources are the models and connectors a request's stored reasoning
// goes back to on codec's wire, and the request's own: the prefix has to
// hold for each, since each is sent other bytes.
func forkSources(req LLMRequest, wire string) [][2]string {
	out := [][2]string{{req.Model, req.Via}}
	seen := map[[2]string]bool{out[0]: true}
	for _, m := range req.Msgs {
		if r := m.Replay; r != nil && r.Wire == wire {
			k := [2]string{r.Model, r.Via}
			if !seen[k] {
				seen[k] = true
				out = append(out, k)
			}
		}
	}
	return out
}

// callAt is the index of the assistant message that made call (-1 none).
func callAt(req LLMRequest, call string) int {
	for i, m := range req.Msgs {
		for _, c := range m.ToolCalls {
			if m.Role == "assistant" && c.ID == call {
				return i
			}
		}
	}
	return -1
}

// assertForkPrefix holds b — a fork's first request — to a, the next one of
// the run it was forked from (or another fork of the same step): the same
// tools, the same system message, the same messages up to and including the
// assistant message that made call. It returns that prefix as the chat wire
// sends it, for what a test wants to find in it.
func assertForkPrefix(t *testing.T, what string, a, b LLMRequest, call string) string {
	t.Helper()
	i, j := callAt(a, call), callAt(b, call)
	if i < 0 || i != j {
		t.Fatalf("%s: the message that made %s is message %d of one request and %d of the other", what, call, i, j)
	}
	said := ""
	for _, w := range []struct {
		wire  string
		codec wireCodec
	}{{"chat", chatCodec{}}, {"responses", responsesCodec{}}} {
		for _, src := range forkSources(a, w.wire) {
			name := fmt.Sprintf("%s, %s wire to %s", what, w.wire, src[0])
			at := func(r LLMRequest, upto int) LLMRequest {
				r.Model, r.Via, r.Msgs = src[0], src[1], r.Msgs[:upto]
				return r
			}
			// the bodies cut after that message: equal to the byte, the JSON
			// around the parts and the request's own members included
			ba, err := w.codec.build(at(a, i+1))
			if err != nil {
				t.Fatal(err)
			}
			bb, err := w.codec.build(at(b, i+1))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(ba.b, bb.b) {
				n := 0
				for n < len(ba.b) && n < len(bb.b) && ba.b[n] == bb.b[n] {
					n++
				}
				t.Errorf("%s: the requests differ at byte %d of %d:\n one: …%s\nfork: …%s", name, n, len(ba.b), around(ba.b, n), around(bb.b, n))
				continue
			}
			if w.wire == "chat" && len(ba.b) > len(said) {
				said = string(ba.b)
			}
			// … and nothing after it changes what comes before: the whole
			// requests share every part of the cut one, in both orders
			// providers read a request in
			for _, sysFirst := range []bool{false, true} {
				cut := providerParts(t, w.codec, at(a, i+1), sysFirst)
				for who, r := range map[string]LLMRequest{"one": a, "fork": b} {
					whole := providerParts(t, w.codec, at(r, len(r.Msgs)), sysFirst)
					for k, p := range cut {
						if k >= len(whole) || whole[k].kind != p.kind || !bytes.Equal(whole[k].b, p.b) {
							t.Errorf("%s (system first %v): part %d of the %s's request, a %s, is not the shared prefix's", name, sysFirst, k, who, p.kind)
							break
						}
					}
				}
			}
			t.Logf("%s: %d bytes shared of the parent's %d", name, len(ba.b), len(mustBuild(t, w.codec, at(a, len(a.Msgs)))))
		}
	}
	return said
}

func mustBuild(t *testing.T, c wireCodec, r LLMRequest) []byte {
	t.Helper()
	tb, err := c.build(r)
	if err != nil {
		t.Fatal(err)
	}
	return tb.b
}

func around(b []byte, n int) string {
	return string(b[max(n-80, 0):min(n+160, len(b))])
}

// forkScene is a conversation with everything in its past that a careless
// copy would lose or word anew.
type forkScene struct {
	ag  *Agent
	f   *fakeLLM
	run int64
}

// thinks is rep with reasoning that goes back to its source on wire.
func thinks(rep LLMReply, wire, text string) LLMReply {
	rep.Wire, rep.Reasoning = wire, text
	switch wire {
	case "chat":
		rep.Model, rep.Via, rep.ReplayField = "m-chat", "p|m-chat", "reasoning_content"
	case "responses":
		rep.Model, rep.Via = "gpt-5", "p|gpt-5"
		rep.ReasoningRaw = json.RawMessage(`[{"type":"reasoning","id":"rs_` + text[:3] + `","encrypted_content":"` + strings.ReplaceAll(text, " ", "") + `","summary":[]}]`)
	}
	return rep
}

func thinking(wire, text string, calls ...toolCall) func(LLMRequest) (LLMReply, error) {
	return func(LLMRequest) (LLMReply, error) {
		return thinks(LLMReply{Msg: wireMsg{Role: "assistant", ToolCalls: calls}, Usage: usageBlock{PromptTokens: 900, CompletionTokens: 10}}, wire, text), nil
	}
}

// newForkScene builds the history: a first request long ago, turns folded
// into a summary, a second person, notes, an image a person attached and
// one the agent looked at, a tool result hidden as a stub with its job, a
// background sub-agent that finished, reasoning of both wires.
func newForkScene(t *testing.T, cfg Config) *forkScene {
	t.Helper()
	ag := newTestAgent(t, newTestDB(t))
	f := fakeOf(ag)
	s := &forkScene{ag: ag, f: f}
	cfg.System = orStr(cfg.System, "test agent")
	cfg.Features = mergeFeatures(cfg.Features, map[string]bool{"streaming": false, "titles": false})
	f.on(func(r LLMRequest) bool { return r.Purpose == "compact" }, say("SUMMARY: they compared two plans.")).once()
	f.on(isSubagent, say("There are 7 files."))
	f.on(lastUser("compare the two plans"), thinking("chat", "first thoughts",
		tc("a1", "memory_set", `{"key":"budget","value":"at most 400","summary":"note"}`), tc("a2", "message_get", `{"seq":1}`))).once()
	f.on(lastTool("message_get"), thinking("responses", "second thoughts", tc("a3", "memory_set", `{"key":"alpha","value":"plan A is cheaper"}`))).once()
	f.on(lastTool("memory_set"), say("Plan A is cheaper.")).once()
	r, err := ag.startRunOpts(runOpts{Title: "Two plans", Cfg: cfg, Text: "compare the two plans: " + strings.Repeat("plan A costs 300, plan B costs 500. ", 80),
		Stamp: runStamp{Owner: "alice", Visibility: visTeam, Origin: "chat", TitleSrc: "user"}, Sender: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	s.run = r.ID
	waitQuiet(t, ag)
	f.on(lastUser("and plan C?"), say("Plan C is the dearest.")).once()
	send(t, ag, s.run, "and plan C?")
	waitQuiet(t, ag)
	f.on(lastUser("what about delivery?"), say("Plan A delivers in May.")).once()
	send(t, ag, s.run, "what about delivery?")
	waitQuiet(t, ag)
	if _, _, err := ag.queue(s.run, inboxCompact, inboxBody{}, ""); err != nil {
		t.Fatal(err)
	}
	waitQuiet(t, ag)
	if run, _ := ag.db.getRun(s.run); run.Summary == "" {
		t.Fatal("the history was not compacted")
	}

	// a second person, with a picture
	upload(t, ag, s.run, "chart.png", "image/png", tinyPNG(t, 8, 6))
	f.on(lastUser("look at my chart"), thinking("chat", "third thoughts",
		tc("b1", "file_view", `{"path":"chart.png"}`), tc("b2", "subagent_spawn", `{"task":"count the files","label":"count","wait":false}`))).once()
	f.on(toolSaid("b2", "started subagent"), func(LLMRequest) (LLMReply, error) {
		return thinks(LLMReply{Msg: wireMsg{Role: "assistant", Content: "I see it."}}, "responses", "sealed thoughts"), nil
	}).once()
	if _, _, err := ag.queue(s.run, inboxUser, inboxBody{Text: "look at my chart", Source: "human", Sender: "bob", Files: []string{"chart.png"}}, ""); err != nil {
		t.Fatal(err)
	}
	waitQuiet(t, ag)

	// a command's long output, hidden as a stub since, and its job
	calls, _ := json.Marshal([]toolCall{tc("j1", "bash", `{"command":"make"}`)})
	for _, m := range []*Message{
		{RunID: s.run, Role: "user", Content: "build it", Meta: json.RawMessage(`{"sender":"bob"}`)},
		{RunID: s.run, Role: "assistant", ToolCalls: string(calls)},
		{RunID: s.run, Role: "tool", Name: "bash", ToolCallID: "j1", Content: "compiling " + strings.Repeat("x", 3000) + " done"},
		{RunID: s.run, Role: "assistant", Content: "It builds."},
	} {
		if _, err := ag.db.addMessage(m); err != nil {
			t.Fatal(err)
		}
		if m.Role == "tool" {
			if err := ag.db.markMasked([]*Message{m}); err != nil {
				t.Fatal(err)
			}
		}
		if m.Role == "user" {
			if err := ag.db.recordAsk(m, "human", "bob"); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, q := range []string{
		fmt.Sprintf(`INSERT INTO sandbox_jobs (root_id, job, run_id, tool_call_id, ref, command, state, created_ms) VALUES (%d, 41, %d, 'j1', 'x', 'make', 'exited', 1)`, s.run, s.run),
		`UPDATE asks SET at=at-90000`, // yesterday: a copy dated now would read differently
		`UPDATE messages SET created=created-90000`,
	} {
		if _, err := ag.db.q.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

// forkStep is the turn that forks: two forks in one step, one waited for,
// with other calls before, between and after them.
func (s *forkScene) forkStep(t *testing.T) (parent LLMRequest, one, two LLMRequest) {
	t.Helper()
	s.f.on(lastUser("JOB-ONE"), say("ONE is done")).once()
	s.f.on(lastUser("JOB-TWO"), say("TWO is done")).once()
	s.f.on(forRun(s.run, lastUser("try two ways")), thinking("chat", "fourth thoughts",
		tc("c1", "recall", `{"query":"plan"}`),
		tc("f1", "subagent_spawn", `{"task":"JOB-ONE: argue for plan A","label":"for A","fork":true,"wait":false}`),
		tc("c2", "memory_get", `{"key":"alpha"}`),
		tc("f2", "subagent_spawn", `{"task":"JOB-TWO: argue for plan B","label":"for B","fork":true}`),
		tc("c3", "message_get", `{"seq":1}`))).once()
	if _, _, err := s.ag.queue(s.run, inboxUser, inboxBody{Text: "try two ways", Source: "human", Sender: "alice"}, ""); err != nil {
		t.Fatal(err)
	}
	waitQuiet(t, s.ag)
	kids := forksOf(t, s.ag.db, s.run)
	if len(kids) != 2 {
		t.Fatalf("%d forks, want 2:\n%s", len(kids), transcript(s.ag.db, s.run))
	}
	for i, id := range kids {
		calls := s.f.callsFor(id)
		if len(calls) != 1 {
			t.Fatalf("fork #%d made %d model calls, want 1", id, len(calls))
		}
		if i == 0 {
			one = calls[0]
		} else {
			two = calls[0]
		}
	}
	mine := s.f.callsFor(s.run)
	for _, c := range mine { // the first one after the step: what it sent next
		if callAt(c, "f1") >= 0 {
			return c, one, two
		}
	}
	t.Fatalf("the parent made no call after the forks:\n%s", transcript(s.ag.db, s.run))
	return
}

// forksOf are the forks run made, in order.
func forksOf(t *testing.T, db *DB, run int64) []int64 {
	t.Helper()
	kids, err := db.queryRuns(`WHERE parent_id=? ORDER BY id`, run)
	if err != nil {
		t.Fatal(err)
	}
	var out []int64
	for _, k := range kids {
		if db.forkOf(k.ID) != nil {
			out = append(out, k.ID)
		}
	}
	return out
}

func resultIn(req LLMRequest, call string) string {
	for _, m := range req.Msgs {
		if m.Role == "tool" && m.ToolCallID == call {
			return stripReminder(asText(m.Content))
		}
	}
	return "(none)"
}

// The test that decides it, for the template's classes.
func TestForkRepeatsItsParentsRequest(t *testing.T) {
	box := SandboxBinding{Ref: "apps/cs|sb-1", Name: "box", Manager: "Sandboxes", Egress: "none", Cwd: "/work"}
	for name, cfg := range map[string]Config{
		"internal":     {Class: classInternal, Toolset: "private", Subagents: true},
		"web":          {Class: classWeb, Toolset: "web", Subagents: true},
		"coding":       {Class: classCoding, Toolset: "web", Subagents: true, Sandbox: &box, Attached: []SandboxBinding{box}},
		"shallow":      {Class: classInternal, Toolset: "private", Subagents: true, MaxDepth: 1}, // the forks themselves can't delegate
		"in a channel": {Class: classInternal, Toolset: "private", Subagents: true, Channel: true},
	} {
		t.Run(name, func(t *testing.T) {
			s := newForkScene(t, cfg)
			parent, one, two := s.forkStep(t)
			said := assertForkPrefix(t, name+", the first fork", parent, one, "f1")
			assertForkPrefix(t, name+", the second fork", parent, two, "f2")
			assertForkPrefix(t, name+", one fork and the other", one, two, "f1")
			for what, w := range map[string]string{
				"a chat model's reasoning":         "third thoughts",
				"the fork step's reasoning":        "fourth thoughts",
				"the notes":                        "- budget: at most 400",
				"the summary":                      "SUMMARY: they compared two plans.",
				"the first request":                "compare the two plans",
				"a compacted later request":        "and plan C?",
				"who said it":                      "[bob] look at my chart",
				"the line about them":              "This conversation is shared",
				"a picture":                        "data:image/png;base64,",
				"the stub's number":                "hidden to save context",
				"the stub's job":                   `bash_output {\"job\": 41`,
				"the background subagent's answer": "There are 7 files.",
			} {
				if !strings.Contains(said, w) {
					t.Errorf("the scene lacks %s (%q): it proves nothing about it", what, w)
				}
			}
			if as := (LLMRequest{Msgs: one.Msgs, Model: "gpt-5", Via: "p|gpt-5"}); !strings.Contains(string(mustBuild(t, responsesCodec{}, as)), "sealedthoughts") {
				t.Error("the scene lacks a responses model's reasoning")
			}

			// what the forks read of the step that made them
			for _, r := range []struct{ got, want string }{
				{resultIn(one, "c1"), resultIn(parent, "c1")}, {resultIn(two, "c1"), resultIn(parent, "c1")},
				{resultIn(two, "c2"), resultIn(parent, "c2")},
				{resultIn(two, "f1"), resultIn(parent, "f1")},
				{resultIn(one, "f1"), forkHere}, {resultIn(two, "f2"), forkHere},
				{resultIn(one, "c2"), forkElsewhere}, {resultIn(one, "f2"), forkElsewhere}, {resultIn(one, "c3"), forkElsewhere},
				{resultIn(two, "c3"), forkElsewhere},
			} {
				if r.got != r.want {
					t.Errorf("a fork reads %q, want %q", clip(r.got, 200), clip(r.want, 200))
				}
			}
			if last := asText(one.Msgs[len(one.Msgs)-1].Content); !strings.HasPrefix(last, forkHead) || !strings.Contains(last, "Your job: JOB-ONE") {
				t.Errorf("the first fork's request ends with %q", clip(last, 200))
			}
			for _, id := range forksOf(t, s.ag.db, s.run) {
				if n := len(stepsOf(t, s.ag.db, id, "compaction")); n != 0 {
					t.Errorf("fork #%d compacted before its first call", id)
				}
				if n := len(stepsOf(t, s.ag.db, id, "note")); n != 0 {
					t.Errorf("fork #%d has %d notes (a repair?)", id, n)
				}
			}
		})
	}
}
