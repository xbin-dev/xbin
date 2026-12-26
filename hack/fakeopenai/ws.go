package main

// ws.go — a script the message itself carries, for the workspace agent's
// end-to-end tests (test/isolated/wsagent_test.go): no keyword of main.go
// knows that agent's tools, and the tests need them in orders of their own.
//
// A person's message whose own line starts with "ws:" is a list of steps,
// separated by " ;; ":
//
//	ws: workspace_map {} ;; tile_call {"tile":"apps/x","method":"GET","path":"/note"}
//
// Each step is a tool's name and its arguments as a JSON object ({} when
// left out). The model makes them one request at a time, in order, and then
// answers "Done: " with the first line of every tool result, " | " between
// them — so a test reads what each tool told the model from the answer. A
// result that says a request is pending ("Pending — request N … waits for
// your person's decision …", words for the model) is said as wsPendingWords
// instead; a test reads the tool's own answer from the transcript.
//
// The line is found anywhere in the message (the agent puts a context line
// before a person's words), in the message's own case (tool arguments are
// case-sensitive, and script() lower-cases what it matches on).
//
// A step "wait" (or "wait <words>") calls nothing: the model ends its turn
// with wsWaitWords and goes on with the next step when xbin's "[workspace
// updates — …]" message arrives (with <words> in it, case aside, when the
// step names some) — what a model does after filing a request its person
// has to approve. One prompt then plays a plan with approvals between its
// steps (the UI harness's journeyAgent pass).
//
// A step "sleep <ms>" calls nothing either: the model's next answer (the
// next call, or the summary) comes that much later — a turn that goes on
// for a while after a step, as a real model's does while it writes (the UI
// harness's approvalDock pass: a request filed mid-turn, the turn still
// running).
//
// Calls joined by " ++ " are one step: the model makes them in ONE request,
// as a model calls several tools at once (the real-model scenarios'
// rehearsal of several approvals waiting together, D372):
//
//	ws: bash {"command":"./flaky.sh"} ++ bash {"command":"./flaky.sh"} ++ write {"path":"notes.txt","content":"x"}
//
// A step's name "~part" is the offered tool whose name holds part (the
// first, in the request's order): the door's tools reach xbin Agent as
// mcp_xbin_<tool>_<hash>, a name a test can't know ahead ("~agent_spawn").
// A step "leak" answers with the NEXT step's call written out as text, in
// DeepSeek's DSML markup, and calls nothing — the real run's 38a/38b
// (2026-12-18). It is passed once xbin tells the model so ("[xbin: your last
// reply was not delivered …", the agent's retry: leaked_call.go); a step
// "leak twice" leaks again after that message.
//
// An argument "$say" of a call is what the model writes beside it, "$think"
// what it reasons before it (neither reaches the tool), and a last step
// "answer" gives the words the script ends with in place of "Done: …" —
// a turn shaped as a real model's, for the app's view of one (D425):
//
//	ws: note {"text":"a","$think":"Where to start?","$say":"I'll note it."} ;; answer {"text":"Noted."}
//
// A JSON argument that must hold ";;" or "++" itself (a brief that carries
// a script of its own) writes those characters escaped (\u003b, \u002b).
//
// A string argument "$filed" is what this script filed last — the request's
// number a tool answered "Pending — request N …" with, or the change set's
// id of "Change set <id> — …" — and "$filed1", "$filed2"… the first, the
// second it filed: a turn that files something and then, still running,
// withdraws or replaces it (request_withdraw {"request":"$filed"}, a
// plan_propose with "replaces":"$filed1"; the UI harness's earlyApproval
// pass, D381). One that names nothing filed yet stays as it is.

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// wsStep is one call of a script; join: made in the same request as the
// step before it (" ++ ").
type wsStep struct {
	call
	join bool
}

// wsSteps parses a "ws:" message; ok false when text carries none.
func wsSteps(text string) (steps []wsStep, ok bool) {
	body := ""
	for _, line := range strings.Split(text, "\n") {
		if rest, found := strings.CutPrefix(strings.TrimSpace(line), "ws:"); found {
			body = rest
			break
		}
	}
	if strings.TrimSpace(body) == "" {
		return nil, false
	}
	invalid := func(part, why string) []wsStep {
		return []wsStep{{call: call{Name: "invalid_ws_script", Args: map[string]any{"step": part, "error": why}}}}
	}
	for _, group := range strings.Split(body, ";;") {
		parts := strings.Split(group, "++")
		n := 0 // calls of this step so far
		for _, part := range parts {
			c, err := wsCall(part)
			switch {
			case err != "":
				return invalid(part, err), true
			case c.Name == "":
				continue
			case len(parts) > 1 && (c.Name == wsSleepStep || c.Name == wsWaitStep || c.Name == wsLeakStep):
				return invalid(part, "a step of several calls holds calls only"), true
			}
			steps = append(steps, wsStep{call: c, join: n > 0})
			n++
		}
	}
	return steps, len(steps) > 0
}

// wsCall parses one step: its name and its arguments (err "": parsed; an
// empty name: no step there).
func wsCall(part string) (c call, err string) {
	name, args, _ := strings.Cut(strings.TrimSpace(part), " ")
	if name == "" {
		return call{}, ""
	}
	c = call{Name: name, Args: map[string]any{}}
	switch name {
	case wsSleepStep: // the next answer comes later by this many milliseconds (at most a minute)
		ms, e := strconv.Atoi(strings.TrimSpace(args))
		if e != nil || ms < 0 || ms > 60000 {
			return c, "sleep takes milliseconds, 0 to 60000"
		}
		c.Args["ms"] = ms
	case wsWaitStep: // a pause until xbin reports (the words it must carry, if any)
		c.Args["for"] = strings.ToLower(strings.TrimSpace(args))
	case wsLeakStep: // the next call written as text; "leak twice": again after xbin's word
		c.Args["times"] = map[bool]int{true: 2, false: 1}[strings.TrimSpace(args) == "twice"]
	default:
		if a := strings.TrimSpace(args); a != "" {
			if e := json.Unmarshal([]byte(a), &c.Args); e != nil {
				return c, e.Error()
			}
		}
	}
	return c, ""
}

// wsNamed is calls with each "~part" name resolved to the first offered
// tool whose name holds part (left as it is when none does: the agent then
// refuses an unknown tool, which the test reads).
func wsNamed(calls []call, tools []string) []call {
	out := make([]call, len(calls))
	for i, c := range calls {
		if part, ok := strings.CutPrefix(c.Name, "~"); ok && part != "" {
			for _, t := range tools {
				if strings.Contains(t, part) {
					c.Name = t
					break
				}
			}
		}
		out[i] = c
	}
	return out
}

// wsDone starts the summary a finished script is answered with.
const wsDone = "Done: "

// wsWaitStep is the step that waits for a workspace update; wsWaitWords is
// what the model says while it does; wsSleepStep delays the next answer.
const (
	wsWaitStep  = "wait"
	wsWaitWords = "That waits for you. I'll go on as soon as it is decided."
	wsSleepStep = "sleep"
	wsLeakStep  = "leak"
	// wsAnswerStep ends a script in words of its own
	wsAnswerStep = "answer"
	wsLeakTold   = "[xbin: your last reply was not delivered"
)

// wsLeakText is call c written out as text, as DeepSeek's DSML markup is.
func wsLeakText(c call) string {
	args, _ := json.Marshal(c.Args)
	return "I'll do that now.\n\n<｜DSML｜ calls>\n<｜DSML｜ invoke name=\"" + c.Name + "\">\n<｜DSML｜ parameter name=\"arguments\" string=\"false\">" +
		string(args) + "</｜DSML｜ parameter>\n</｜DSML｜ invoke>\n</｜DSML｜ calls>"
}

// wsScript answers a conversation whose last "ws:" script isn't finished:
// the next step's call, or the summary once every step ran. The script is
// the last one a message carries, and a message without one after it does
// not end it: the agent writes its own "[workspace updates — …]" message
// into the transcript at a step boundary — right after the person's
// message, or between two steps — and a model goes on with what it was
// asked. Once the summary is said the script is over, and what comes after
// is answered as any other message ("ok: <text>").
func wsScript(conv []turn) (plan, bool) {
	at := -1
	var steps []wsStep
	for i := len(conv) - 1; i >= 0 && at < 0; i-- {
		if conv[i].Role != "user" {
			continue
		}
		text, _ := cutReminder(conv[i].Text)
		if s, ok := wsSteps(text); ok {
			at, steps = i, s
		}
	}
	if at < 0 {
		return plan{}, false
	}
	var results []string
	done := 0 // steps behind us: calls answered, waits that an update ended, sleeps passed
	// sleeps take no turn: passed over where they stand, the ones before the next answer delay it
	pass := func() (d time.Duration) {
		for done < len(steps) && steps[done].Name == wsSleepStep {
			ms, _ := steps[done].Args["ms"].(int)
			d += time.Duration(ms) * time.Millisecond
			done++
		}
		return d
	}
	told := 0          // xbin's words on a leak, under the current leak step
	var filed []string // what the script's calls filed, in order ($filed)
	for _, t := range conv[at+1:] {
		pass()
		if done < len(steps) && steps[done].Name == wsLeakStep {
			text, _ := cutReminder(t.Text)
			switch {
			case t.Role == "tool": // the call was made since: the leak is behind (xbin's word on it is not kept)
				done, told = done+1, 0
			case t.Role == "user" && strings.HasPrefix(strings.TrimSpace(text), wsLeakTold):
				if told++; told >= steps[done].Args["times"].(int) {
					done, told = done+1, 0
				}
				continue
			default:
				continue
			}
		}
		if done < len(steps) && steps[done].Name == wsWaitStep {
			text, _ := cutReminder(t.Text)
			want, _ := steps[done].Args["for"].(string)
			if t.Role == "user" && strings.HasPrefix(strings.TrimSpace(text), wsUpdatesLead) && strings.Contains(strings.ToLower(text), want) {
				done++
			}
			continue
		}
		switch {
		case t.Role == "tool":
			if id := wsFiledOf(t.Text); id != "" {
				filed = append(filed, id)
			}
			line := answerLine(t.Text)
			if wsPending(line) { // the request's words are the model's instructions: say it to the person (wsphrases.go)
				line = wsPendingWords
			}
			results = append(results, line)
			done++
		case t.Role == "assistant" && (strings.HasPrefix(t.Text, wsDone) || done < len(steps) && steps[done].Name == wsAnswerStep && t.Text == steps[done].Args["text"]):
			return plan{}, false // summarized already: the script is over
		}
	}
	delay := pass()
	switch {
	case done >= len(steps):
		return plan{Fast: true, Delay: delay, Text: wsDone + strings.Join(results, " | ")}, true
	case steps[done].Name == wsWaitStep:
		return plan{Fast: true, Delay: delay, Text: wsWaitWords}, true
	case steps[done].Name == wsLeakStep:
		next := call{Name: "nothing"}
		if done+1 < len(steps) {
			next = steps[done+1].call
		}
		return plan{Fast: true, Delay: delay, Text: wsLeakText(next)}, true
	}
	if steps[done].Name == wsAnswerStep {
		text, _ := steps[done].Args["text"].(string)
		think, _ := steps[done].Args["$think"].(string)
		return plan{Delay: delay, Thinking: wsWords(think), Text: text}, true
	}
	calls := []call{wsFill(steps[done].call, filed)}
	for i := done + 1; i < len(steps) && steps[i].join; i++ { // the step's other calls, in the same request
		calls = append(calls, wsFill(steps[i].call, filed))
	}
	p := plan{Fast: true, Delay: delay, Calls: calls}
	for i, c := range calls {
		say, _ := c.Args["$say"].(string)
		think, _ := c.Args["$think"].(string)
		if say == "" && think == "" {
			continue
		}
		p.Text, p.Thinking = p.Text+say, append(p.Thinking, wsWords(think)...)
		args := map[string]any{}
		for k, v := range c.Args {
			if k != "$say" && k != "$think" {
				args[k] = v
			}
		}
		calls[i].Args = args
	}
	return p, true
}

// wsWords is text in the pieces a model streams (none of an empty one).
func wsWords(text string) []string {
	if text == "" {
		return nil
	}
	return strings.SplitAfter(text, " ")
}

// wsFiledRe reads what a tool result says it filed for the person: a
// request's number, or a change set's id.
var wsFiledRe = regexp.MustCompile(`^(?:Pending — request (\d+)|Change set ([0-9a-f]{24}) —)`)

// wsFiledOf is the request's number or the change set's id a tool result
// says was filed ("" none).
func wsFiledOf(text string) string {
	m := wsFiledRe.FindStringSubmatch(strings.TrimSpace(text))
	switch {
	case m == nil:
		return ""
	case m[1] != "":
		return m[1]
	}
	return m[2]
}

// wsFill is c with each string argument "$filed" (the newest of filed) or
// "$filed<N>" (the Nth, from 1) put in; one that names nothing filed yet
// stays as it is.
func wsFill(c call, filed []string) call {
	var out map[string]any
	for k, v := range c.Args {
		s, ok := v.(string)
		if !ok || !strings.HasPrefix(s, "$filed") {
			continue
		}
		at := len(filed)
		if n := strings.TrimPrefix(s, "$filed"); n != "" {
			if at, _ = strconv.Atoi(n); at < 1 {
				continue
			}
		}
		if at < 1 || at > len(filed) {
			continue
		}
		if out == nil {
			out = make(map[string]any, len(c.Args))
			for k2, v2 := range c.Args {
				out[k2] = v2
			}
		}
		out[k] = filed[at-1]
	}
	if out != nil {
		c.Args = out
	}
	return c
}
