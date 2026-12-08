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

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// wsSteps parses a "ws:" message; ok false when text carries none.
func wsSteps(text string) (steps []call, ok bool) {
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
	for _, part := range strings.Split(body, ";;") {
		name, args, _ := strings.Cut(strings.TrimSpace(part), " ")
		if name == "" {
			continue
		}
		c := call{Name: name, Args: map[string]any{}}
		if name == wsSleepStep { // the next answer comes later by this many milliseconds (at most a minute)
			ms, err := strconv.Atoi(strings.TrimSpace(args))
			if err != nil || ms < 0 || ms > 60000 {
				return []call{{Name: "invalid_ws_script", Args: map[string]any{"step": part, "error": "sleep takes milliseconds, 0 to 60000"}}}, true
			}
			c.Args["ms"] = ms
			steps = append(steps, c)
			continue
		}
		if name == wsWaitStep { // a pause until xbin reports (the words it must carry, if any)
			c.Args["for"] = strings.ToLower(strings.TrimSpace(args))
			steps = append(steps, c)
			continue
		}
		if a := strings.TrimSpace(args); a != "" {
			if err := json.Unmarshal([]byte(a), &c.Args); err != nil {
				return []call{{Name: "invalid_ws_script", Args: map[string]any{"step": part, "error": err.Error()}}}, true
			}
		}
		steps = append(steps, c)
	}
	return steps, len(steps) > 0
}

// wsDone starts the summary a finished script is answered with.
const wsDone = "Done: "

// wsWaitStep is the step that waits for a workspace update; wsWaitWords is
// what the model says while it does; wsSleepStep delays the next answer.
const (
	wsWaitStep  = "wait"
	wsWaitWords = "That waits for you. I'll go on as soon as it is decided."
	wsSleepStep = "sleep"
)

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
	var steps []call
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
	for _, t := range conv[at+1:] {
		pass()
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
			line := answerLine(t.Text)
			if wsPending(line) { // the request's words are the model's instructions: say it to the person (wsphrases.go)
				line = wsPendingWords
			}
			results = append(results, line)
			done++
		case t.Role == "assistant" && strings.HasPrefix(t.Text, wsDone):
			return plan{}, false // summarized already: the script is over
		}
	}
	delay := pass()
	switch {
	case done >= len(steps):
		return plan{Fast: true, Delay: delay, Text: wsDone + strings.Join(results, " | ")}, true
	case steps[done].Name == wsWaitStep:
		return plan{Fast: true, Delay: delay, Text: wsWaitWords}, true
	}
	return plan{Fast: true, Delay: delay, Calls: []call{steps[done]}}, true
}
