package main

import (
	"strings"
	"testing"
)

// turnOf matches a turn's own calls (not its title's) that m matches; anyUser
// a call any of whose person's messages holds s.
func turnOf(m func(LLMRequest) bool) func(LLMRequest) bool {
	return func(r LLMRequest) bool { return r.Purpose == "turn" && m(r) }
}

func anyUser(s string) func(LLMRequest) bool {
	return func(r LLMRequest) bool {
		for _, m := range r.Msgs {
			if m.Role == "user" && strings.Contains(asText(m.Content), s) {
				return true
			}
		}
		return false
	}
}

// turnCalls are the calls of run id's turns the model got.
func turnCalls(f *fakeLLM, id int64) []LLMRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []LLMRequest
	for _, c := range f.calls {
		if c.Purpose == "turn" && c.Run == id {
			out = append(out, c)
		}
	}
	return out
}

// The DSML reply of the 2026-12-18 real run (38b), cut short: a plan_propose
// call written as text, malformed (its title and summary inside "changes").
const leakDSML = "\n\n<｜DSML｜ calls>\n<｜DSML｜ invoke name=\"plan_propose\">\n<｜DSML｜ parameter name=\"changes\" string=\"false\">[{\"kind\": \"tile.create\"}], \"title\": \"Small habit tracker tile\"}</｜DSML｜ parameter>\n</｜DSML｜ invoke>\n</｜DSML｜ calls>"

// Each family, a call naming an offered tool, is a leak; prose ABOUT tool
// calls — in code, naming no offered tool, a JSON block that is not the
// whole reply — is not.
func TestLeakedCallFamilies(t *testing.T) {
	offered := []string{"plan_propose", "note", "mcp_xbin_agent_spawn_1a2b"}
	for _, c := range []struct{ text, want string }{
		{leakDSML, "DeepSeek DSML"},
		{"Proposing it now." + leakDSML, "DeepSeek DSML"},
		{"<｜tool▁calls▁begin｜><｜tool▁call▁begin｜>function<｜tool▁sep｜>note\n```json\n{\"text\":\"x\"}\n```<｜tool▁call▁end｜><｜tool▁calls▁end｜>", "DeepSeek tool-call tokens"},
		{"<tool_call>\n{\"name\": \"note\", \"arguments\": {\"text\": \"x\"}}\n</tool_call>", "<tool_call> tags"},
		{"I'll write it down.\n<function=note>{\"text\": \"x\"}</function>", "<function=…> tags"},
		{"<function=plan_propose>\n<parameter=title>x</parameter>\n</function>", "<function=…> tags"},
		{"[TOOL_CALLS] [{\"name\": \"note\", \"arguments\": {\"text\": \"x\"}}]", "[TOOL_CALLS]"},
		{"<|tool_calls_section_begin|><|tool_call_begin|>functions.note:0<|tool_call_argument_begin|>{\"text\":\"x\"}<|tool_call_end|><|tool_calls_section_end|>", "Kimi tool-call tokens"},
		{"```json\n{\"name\": \"note\", \"arguments\": {\"text\": \"x\"}}\n```", "a JSON tool call in a code block"},
		{"```\n[{\"name\": \"plan_propose\", \"parameters\": {\"title\": \"x\"}}]\n```", "a JSON tool call in a code block"},
		{"<tool_call>{\"name\": \"mcp_xbin_agent_spawn_1a2b\", \"arguments\": {}}</tool_call>", "<tool_call> tags"},
		// not a leak: prose about tool calls
		{"Hermes models wrap a call as `<tool_call>{\"name\": \"note\"}</tool_call>`, which the server parses.", ""},
		{"Here is the template you asked for:\n\n```\n<tool_call>\n{\"name\": \"note\", \"arguments\": {}}\n</tool_call>\n```\n\nPut it in your system prompt.", ""},
		{"```python\nclient.call(\"<｜DSML｜ invoke name=\\\"plan_propose\\\">\")\n```", ""},
		{"<tool_call>{\"name\": \"get_weather\", \"arguments\": {\"city\": \"Paris\"}}</tool_call> is how your model should answer.", ""},
		{"Use <function=onClick> handlers sparingly.", ""},
		{"The answer:\n```json\n{\"name\": \"note\", \"arguments\": {}}\n```\nand that is all.", ""},
		{"```json\n{\"name\": \"Ada\", \"arguments\": {\"age\": 3}}\n```", ""},
		{"```json\n{\"name\": \"note\"}\n```", ""},
		{"Six tiles.", ""},
		{"", ""},
	} {
		if got := leakedCall(c.text, offered); got != c.want {
			t.Errorf("leakedCall(%q) = %q, want %q", c.text, got, c.want)
		}
	}
}

// The live draft never shows a family's markup, nor a tail that may become
// one; anything else streams as it comes.
func TestLeakShown(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{"Proposing it now." + leakDSML, "Proposing it now.\n\n"},
		{"Proposing <｜DS", "Proposing "},
		{"a < b", "a < b"},
		{"see [TOOL_", "see "},
		{"x <", "x "},
		{"plain words", "plain words"},
		{"<tool_call>{", ""},
	} {
		if got := leakShown(c.text); got != c.want {
			t.Errorf("leakShown(%q) = %q, want %q", c.text, got, c.want)
		}
	}
}

// A reply whose call is written as text is not the answer: kept out of the
// transcript, a note says so, the model is told once and the step is made
// again — its proper call runs and the turn goes on.
func TestEngineLeakedCallRetriedOnce(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	f := fakeOf(ag)
	leak := "I'll note it.\n\n<｜DSML｜ calls>\n<｜DSML｜ invoke name=\"note\">\n<｜DSML｜ parameter name=\"text\" string=\"true\">x</｜DSML｜ parameter>\n</｜DSML｜ invoke>\n</｜DSML｜ calls>"
	f.on(turnOf(lastUser("remember x")), say(leak)).once()
	f.on(turnOf(lastIs("user", "[xbin: your last reply was not delivered")), callTools(tc("n1", "note", `{"text":"x"}`))).once()
	f.on(turnOf(lastIs("tool", "noted")), say("Noted x.")).once()
	id := newRun(t, ag, Config{}, "remember x")
	waitStatus(t, db, id, statusIdle)
	answers := dbStrings(t, db, `SELECT content FROM messages WHERE run_id=? AND role='assistant' ORDER BY id`, id)
	if len(answers) != 2 || answers[1] != "Noted x." || strings.Contains(strings.Join(answers, ""), "DSML") {
		t.Fatalf("the transcript's answers: %q", answers)
	}
	notes := dbStrings(t, db, `SELECT detail FROM steps WHERE run_id=? AND kind='note' ORDER BY seq`, id)
	if len(notes) != 1 || !strings.Contains(notes[0], "wrote its action as text (DeepSeek DSML)") || !strings.Contains(notes[0], "1 retry of 1") {
		t.Fatalf("the transcript's note: %q", notes)
	}
	calls := dbStrings(t, db, `SELECT detail FROM steps WHERE run_id=? AND kind='llm_call' ORDER BY seq`, id)
	if len(calls) != 3 || !strings.Contains(calls[0], `"leaked":"DeepSeek DSML"`) || strings.Contains(calls[1], "leaked") {
		t.Fatalf("the calls, the leaked one metered as its own step: %q", calls)
	}
	retried := 0
	for _, r := range turnCalls(f, id) {
		if anyUser("[xbin: your last reply was not delivered")(r) && lastIs("user", "[xbin:")(r) {
			retried++
		}
	}
	if retried != 1 {
		t.Fatalf("the model was told %d times, want once", retried)
	}
}

// Two leaks in one step end the turn with words a person can act on, never
// the markup; prose about a tool call is an answer like any other.
func TestEngineLeakedCallTwiceEndsTheTurn(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	f := fakeOf(ag)
	f.on(turnOf(anyUser("propose it")), say("<tool_call>{\"name\": \"note\", \"arguments\": {\"text\": \"x\"}}</tool_call>"))
	id := newRun(t, ag, Config{}, "propose it")
	waitStatus(t, db, id, statusError)
	r, _ := db.getRun(id)
	if !strings.Contains(r.Result, "wrote its action as text twice (<tool_call> tags)") || !strings.Contains(r.Result, "Ask again, or pick another model.") || strings.Contains(r.Result, "<tool_call>{") {
		t.Fatalf("the turn's end: %q", r.Result)
	}
	if a := dbStrings(t, db, `SELECT content FROM messages WHERE run_id=? AND role='assistant'`, id); len(a) != 0 {
		t.Fatalf("a leaked reply became an answer: %q", a)
	}
	if n := len(turnCalls(f, id)); n != 2 {
		t.Fatalf("%d calls, want the call and its one retry", n)
	}

	about := "To make the model call a tool, it answers `<tool_call>{\"name\": \"note\"}</tool_call>`; the server turns that into a call."
	f.on(turnOf(lastUser("how do calls work")), say(about)).once()
	id2 := newRun(t, ag, Config{}, "how do calls work")
	waitStatus(t, db, id2, statusIdle)
	if a := dbStrings(t, db, `SELECT content FROM messages WHERE run_id=? AND role='assistant'`, id2); len(a) != 1 || a[0] != about {
		t.Fatalf("prose about a tool call: %q", a)
	}
}
