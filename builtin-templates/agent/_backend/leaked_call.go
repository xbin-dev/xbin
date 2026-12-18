package main

// leaked_call.go — a tool call the model wrote as text is not an answer.
//
// The 2026-12-18 real run (scenarios 38a, 38b) and the 2026-12-15 one: the
// model (DeepSeek V4.1 Flash, through an OpenAI-compatible upstream) wrote
// its plan_propose call as its own tool-call markup inside its text,
// malformed; the upstream's parser passed it on as plain text, and the turn
// ended with the raw markup as the reply — a person saw markup and no plan.
//
// A reply with NO tool call whose text holds a call written out (one of
// leakFamilies, naming a tool this request offered, outside code) is not
// taken as the answer. It is never parsed and run: both leaks seen were
// malformed, and running half-understood arguments is how a wrong plan gets
// proposed. Instead (the engine's turn, actor.go): the reply is kept out of
// what the person sees — not stored as a message, its draft held back from
// the markup's first character (leakShown) — a note says in the transcript
// that it happened and why, the call is metered and counted against the
// turn's step cap like any other, and the model is told, in one short
// message on the next call only, to make the call itself. One retry a step:
// a second leak ends the turn with words a person can act on. The leaked
// text stays in Diagnose context, as the call's response.
//
// The rule, strict so that prose ABOUT a tool call is not taken for one:
// the markup's opener must stand outside fenced and inline code, and the
// call it starts must name a tool this request offered (a code sample the
// person asked for sits in a fence; an answer explaining an API names that
// API, not this agent's tools). The JSON-fenced form counts only as the
// whole reply: one fenced block whose JSON is {"name": <an offered tool>,
// "arguments"|"parameters": {…}}.

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// leakFamily is one way models are known to write a tool call out as text.
type leakFamily struct {
	name  string         // what the transcript calls it
	open  string         // what starts it (held back from the live draft)
	call  *regexp.Regexp // its first call's tool name (group 1), from the opener on
	where string         // where it was seen
}

// leakFamilies: the one place they are listed.
var leakFamilies = []leakFamily{
	{"DeepSeek DSML", "<｜DSML｜", regexp.MustCompile(`<｜DSML｜\s*invoke\s+name="([^"]+)"`),
		"DeepSeek V4.1 Flash on an OpenAI-compatible upstream: the real runs of 2026-12-15 (bothwait) and 2026-12-18 (38a, 38b)"},
	{"DeepSeek tool-call tokens", "<｜tool▁call", regexp.MustCompile(`<｜tool▁call▁begin｜>\s*(?:function\s*<｜tool▁sep｜>\s*)?([A-Za-z0-9_.:-]+)`),
		"DeepSeek V3/R1's chat template, when a provider's parser misses its special tokens"},
	{"<tool_call> tags", "<tool_call>", regexp.MustCompile(`<tool_call>\s*\{\s*"name"\s*:\s*"([^"]+)"`),
		"the Hermes and Qwen 2.5 chat templates: <tool_call>{\"name\": …, \"arguments\": …}</tool_call>"},
	{"<function=…> tags", "<function=", regexp.MustCompile(`<function=([A-Za-z0-9_.:-]+)>`),
		"Llama 3.1's custom-tool format and Qwen3-Coder's XML calls"},
	{"[TOOL_CALLS]", "[TOOL_CALLS]", regexp.MustCompile(`\[TOOL_CALLS\]\s*\[?\s*\{\s*"name"\s*:\s*"([^"]+)"`),
		"Mistral's chat template"},
	{"Kimi tool-call tokens", "<|tool_calls_section_begin|>", regexp.MustCompile(`<\|tool_call_begin\|>\s*([A-Za-z0-9_.:-]+)`),
		"Kimi K2's chat template (functions.<name>:<index>)"},
}

var (
	leakFenceRE  = regexp.MustCompile("(?s)```.*?(?:```|$)")
	leakInlineRE = regexp.MustCompile("`[^`\n]*`")
	leakWholeRE  = regexp.MustCompile("(?s)^```[a-zA-Z]*\\s*\n(.*?)\n?```$")
)

// leakedCall names the family of a tool call written out in text, or "".
// offered are the names the request offered the model (its wire names and
// the engine's own).
func leakedCall(text string, offered []string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	isOffered := func(n string) bool {
		n = strings.TrimPrefix(n, "functions.")
		if i := strings.LastIndex(n, ":"); i > 0 && strings.Trim(n[i+1:], "0123456789") == "" { // Kimi's name:index
			n = n[:i]
		}
		for _, o := range offered {
			if n == o {
				return true
			}
		}
		return false
	}
	prose := leakInlineRE.ReplaceAllString(leakFenceRE.ReplaceAllString(text, ""), "")
	for _, f := range leakFamilies {
		at := strings.Index(prose, f.open)
		if at < 0 {
			continue
		}
		if m := f.call.FindStringSubmatch(prose[at:]); m != nil && isOffered(m[1]) {
			return f.name
		}
	}
	if m := leakWholeRE.FindStringSubmatch(text); m != nil && strings.Count(text, "```") == 2 {
		var one map[string]any
		var many []map[string]any
		calls := []map[string]any{}
		if json.Unmarshal([]byte(m[1]), &one) == nil {
			calls = append(calls, one)
		} else if json.Unmarshal([]byte(m[1]), &many) == nil {
			calls = many
		}
		for _, c := range calls {
			name, _ := c["name"].(string)
			_, args := c["arguments"].(map[string]any)
			_, params := c["parameters"].(map[string]any)
			if s, ok := c["arguments"].(string); ok && json.Valid([]byte(s)) {
				args = true
			}
			if isOffered(name) && (args || params) {
				return "a JSON tool call in a code block"
			}
		}
	}
	return ""
}

// leakShown is what of a streaming answer the person is shown live: the
// text before the first family's opener, less a trailing fragment that may
// become one — a draft is never retracted (tile mode streams it as it
// comes), so what might be markup waits for the answer's end, where the
// stored message (or the retry) settles it.
func leakShown(text string) string {
	cut := len(text)
	for _, f := range leakFamilies {
		if i := strings.Index(text, f.open); i >= 0 && i < cut {
			cut = i
		}
	}
	if cut < len(text) {
		return text[:cut]
	}
	for _, f := range leakFamilies {
		for n := min(len(f.open)-1, len(text)); n > 0; n-- {
			if strings.HasSuffix(text, f.open[:n]) && len(text)-n < cut {
				cut = len(text) - n
				break
			}
		}
	}
	return text[:cut]
}

// leakNudge is what the model is told on the retry (one message, the next
// call only).
func leakNudge(family string) string {
	return fmt.Sprintf("[xbin: your last reply was not delivered. It held a tool call written out as text (%s), "+
		"so no tool ran and your person saw nothing of it. Make the call itself through the tool-calling interface — "+
		"do not write it out as text — or answer in plain words.]", family)
}

// leakNote is the transcript's line for a retry; leakStopWords end a turn
// whose step leaked twice.
func leakNote(family, model string) string {
	return fmt.Sprintf("The model (%s) wrote its action as text (%s) instead of calling the tool, so nothing ran. "+
		"It was asked once more to make the call itself (1 retry of 1 for this step).", model, family)
}

func leakStopWords(family, model string) string {
	return fmt.Sprintf("The model (%s) wrote its action as text twice (%s), so nothing ran. "+
		"Ask again, or pick another model.", model, family)
}

// turnLeak is a turn's state of it: leaks in this step, the names the last
// request offered, and the message the next call carries once.
type turnLeak struct {
	leaks   int
	offered []string
	nudge   string
}

// offer keeps the names a request offers: its wire names and the engine's own.
func (l *turnLeak) offer(specs []toolSpec, back map[string]string) {
	l.offered = l.offered[:0]
	for _, sp := range specs {
		l.offered = append(l.offered, sp.Function.Name)
	}
	for wire, own := range back {
		l.offered = append(l.offered, wire, own)
	}
}

// of is the family of a reply's call written as text ("" none — and a step
// that answered in earnest starts the count again).
func (l *turnLeak) of(reply LLMReply) string {
	if len(reply.Msg.ToolCalls) == 0 {
		if fam := leakedCall(asString(reply.Msg.Content), l.offered); fam != "" {
			return fam
		}
	}
	l.leaks = 0
	return ""
}

// told is msgs with the retry's message, once.
func (l *turnLeak) told(msgs []wireMsg) []wireMsg {
	if l.nudge == "" {
		return msgs
	}
	msgs = append(msgs, wireMsg{Role: "user", Content: l.nudge})
	l.nudge = ""
	return msgs
}

// leakRetry takes a reply that wrote its call as text (family): the call is
// metered and counted as a step, the transcript says what happened, and the
// step is made again with the model told once — or, the step's second
// leak, the turn ends with words. false: the turn ended.
func (e *Engine) leakRetry(ctx context.Context, ts *turnState, reply LLMReply, family string) bool {
	ts.leak.leaks++
	run := ts.run
	note := leakNote(family, reply.Model)
	if ts.leak.leaks > 1 {
		note = ""
	}
	err := e.fenced(func(t *DB) error {
		t.setPromptTokens(run.ID, reply.Usage.PromptTokens)
		t.addRunCost(run.ID, reply.Usage.PromptTokens, reply.Usage.CompletionTokens)
		if _, err := t.q.Exec(`UPDATE runs SET turn_steps=turn_steps+1 WHERE id=?`, run.ID); err != nil {
			return err
		}
		call := map[string]any{
			"model": reply.Model, "wire": reply.Wire, "latencyMs": ts.lastLatency.Milliseconds(),
			"promptTokens": reply.Usage.PromptTokens, "completionTokens": reply.Usage.CompletionTokens,
			"reasoningTokens": reply.Usage.ReasoningTokens, "toolCalls": 0, "finishReason": reply.Finish,
			"leaked": family, // its answer wrote a call as text: kept out of the transcript, in Diagnose context as the call's response
		}
		traceJournal(call, reply, 0)
		t.journal(run.ID, "llm_call", call)
		if note != "" {
			e.emitStep(t, ts.root, t.journal(run.ID, "note", map[string]string{"text": note}))
		}
		e.emitRun(t, run.ID)
		return nil
	})
	if err != nil {
		e.failTurn(ctx, ts, err.Error())
		return false
	}
	if ts.leak.leaks > 1 {
		e.failTurn(ctx, ts, leakStopWords(family, reply.Model))
		return false
	}
	ts.leak.nudge = leakNudge(family)
	return true
}
