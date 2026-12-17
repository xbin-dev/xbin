package main

// analyst.go — the scripted trace analyst (D356): the agent template's
// `analyst` class asks this model to read one trajectory and write about it
// (its system prompt starts "You are the analyst", a window sub-run's "You
// read one window"). The script reads through the traj_* tools as a model
// would and emits with citations built from what the tools answered — so
// the host's check runs on real offsets:
//
//	why (the task says "Ask why … call N")
//	             traj_call {n: N} → traj_part on the call's last msg.user part
//	             → answer_emit: claim 1 cites the part's first sentence at a
//	             range two units off (the host moves it: verified, fixed);
//	             claim 2 cites its second sentence with one word changed (the
//	             host rejects it) → the repair round: answer_emit again with
//	             the second quote exact (verified) — or, when the question
//	             says "cite wrong twice", wrong again (kept as rejected, its
//	             claim unsupported). A part with one sentence: claim 2 quotes
//	             words it does not hold.
//	             "slowly" in the question: every answer comes 1.5 s later (a
//	             run long enough to watch, and to stop).
//	overview, a short trajectory
//	             traj_calls over it → traj_call {n: 1} → traj_part on its
//	             last msg.user part → overview_emit: two phases (explore,
//	             implement; one when it has a single call), an edge, a
//	             decision at call 1 citing the part's first sentence.
//	overview, a long one (the task says "start with traj_windows")
//	             traj_windows → overview_emit: a phase per window that wrote
//	             one, its kind and range as the window said, edges between.
//	a window     traj_calls over its range → overview_emit: one phase over
//	             it.
//
// A question carrying a "ws:" line is played as that script instead
// (ws.go): any tools, in the test's own order.

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf16"
)

var (
	anCallRE   = regexp.MustCompile(`about call (\d+)|cite call (\d+)'s request`)
	anRangeRE  = regexp.MustCompile(`calls (\d+) to (\d+)`)
	anPartRE   = regexp.MustCompile(`#\d+ part ([0-9a-f]{64}) kind msg\.user`)
	anTextRE   = regexp.MustCompile(`(?s)first character below is unit (\d+):\n<<data [0-9a-f]+>>\n(.*)\n<<end data [0-9a-f]+>>`)
	anWindowRE = regexp.MustCompile(`phase \[(\w+)\] calls (\d+)–(\d+) "([^"]*)"`)
)

// isAnalyst: the call is the trace analyst's (or a window sub-run's).
func isAnalyst(system string) bool {
	return strings.HasPrefix(system, "You are the analyst") || strings.HasPrefix(system, "You read one window")
}

// analystScript answers the analyst's calls; ok false for anyone else's.
func analystScript(conv []turn, system string) (plan, bool) {
	if !isAnalyst(system) || len(conv) == 0 {
		return plan{}, false
	}
	task := ""
	for _, t := range conv {
		if t.Role == "user" {
			task = t.Text
			break
		}
	}
	var results []turn
	for _, t := range conv {
		if t.Role == "tool" {
			results = append(results, t)
		}
	}
	p := plan{Fast: true, Prompt: 1200, Output: 60}
	if strings.Contains(strings.ToLower(task), "slowly") {
		p.Delay = 1500 * time.Millisecond
	}
	step := func(name string, args map[string]any) (plan, bool) {
		p.Calls = []call{{Name: name, Args: args}}
		return p, true
	}
	say := func(text string) (plan, bool) { p.Text = text; return p, true }
	n := len(results)
	last := ""
	if n > 0 {
		last = results[n-1].Text
	}
	switch {
	case strings.HasPrefix(system, "You read one window"):
		from, to := rangeOf(task)
		switch n {
		case 0:
			return step("traj_calls", map[string]any{"from": from, "to": to})
		case 1:
			return step("overview_emit", map[string]any{"phases": []any{phase("w1", "Work in calls "+fmt.Sprint(from)+"–"+fmt.Sprint(to), from, to, "implement")},
				"edges": []any{}, "decisions": []any{}, "problems": []any{}})
		}
		return say("Window written.")
	case strings.HasPrefix(task, "Ask why"):
		call := 1
		if m := anCallRE.FindStringSubmatch(task); m != nil {
			fmt.Sscan(m[1]+m[2], &call)
		}
		twice := strings.Contains(strings.ToLower(task), "cite wrong twice")
		switch {
		case n == 0:
			return step("traj_call", map[string]any{"n": call})
		case n == 1:
			h := lastUserPart(last)
			if h == "" {
				return say("The request holds no message of the person's to cite.")
			}
			return step("traj_part", map[string]any{"hash": h})
		case n == 2:
			h := lastUserPart(results[0].Text)
			c1, c2 := citesOf(h, last, false)
			return step("answer_emit", map[string]any{"claims": []any{
				map[string]any{"text": "The person's message asked for it in these words.", "cites": []any{c1}},
				map[string]any{"text": "It was given a second instruction as well.", "cites": []any{c2}}}})
		case strings.Contains(last, "could not be verified"):
			h := lastUserPart(results[0].Text)
			c1, c2 := citesOf(h, results[1].Text, !twice)
			return step("answer_emit", map[string]any{"claims": []any{
				map[string]any{"text": "The person's message asked for it in these words.", "cites": []any{c1}},
				map[string]any{"text": "It was given a second instruction as well.", "cites": []any{c2}}}})
		}
		return say("Answered.")
	case strings.Contains(task, "start with traj_windows"):
		if n == 0 {
			return step("traj_windows", map[string]any{})
		}
		if n == 1 {
			var phases, edges []any
			for i, m := range anWindowRE.FindAllStringSubmatch(last, -1) {
				var a, b int
				fmt.Sscan(m[2], &a)
				fmt.Sscan(m[3], &b)
				id := fmt.Sprintf("p%d", i+1)
				phases = append(phases, phase(id, m[4], a, b, m[1]))
				if i > 0 {
					edges = append(edges, map[string]any{"from": fmt.Sprintf("p%d", i), "to": id, "kind": "then"})
				}
			}
			return step("overview_emit", map[string]any{"phases": phases, "edges": orEmpty(edges), "decisions": []any{}, "problems": []any{}})
		}
		return say("Overview written.")
	default: // an overview of a short trajectory
		from, to := rangeOf(task)
		switch n {
		case 0:
			return step("traj_calls", map[string]any{"from": from, "to": to})
		case 1:
			return step("traj_call", map[string]any{"n": from})
		case 2:
			h := lastUserPart(last)
			if h == "" {
				return step("overview_emit", map[string]any{"phases": []any{phase("p1", "The whole run", from, to, "explore")}, "edges": []any{}, "decisions": []any{}, "problems": []any{}})
			}
			return step("traj_part", map[string]any{"hash": h})
		case 3:
			h := lastUserPart(results[1].Text)
			c1, _ := citesOf(h, last, true)
			phases := []any{phase("p1", "Reads the request", from, from, "explore")}
			edges := []any{}
			if to > from {
				phases = append(phases, phase("p2", "Answers it", from+1, to, "implement"))
				edges = append(edges, map[string]any{"from": "p1", "to": "p2", "kind": "then"})
			}
			return step("overview_emit", map[string]any{"phases": phases, "edges": edges,
				"decisions": []any{map[string]any{"call": from, "text": "It took the person's words as its task.", "cites": []any{c1}}}, "problems": []any{}})
		}
		return say("Overview written.")
	}
}

func orEmpty(l []any) []any {
	if l == nil {
		return []any{}
	}
	return l
}

func phase(id, title string, from, to int, kind string) map[string]any {
	return map[string]any{"id": id, "title": title, "summary": "What the agent did in calls " + fmt.Sprint(from) + " to " + fmt.Sprint(to) + ".",
		"calls": []int{from, to}, "kind": kind, "outcome": "done", "confidence": 0.6}
}

// rangeOf is the calls a task names ("calls A to B"), 1–1 when none.
func rangeOf(task string) (int, int) {
	if m := anRangeRE.FindStringSubmatch(task); m != nil {
		var a, b int
		fmt.Sscan(m[1], &a)
		fmt.Sscan(m[2], &b)
		return a, b
	}
	return 1, 1
}

// lastUserPart is the last msg.user part a traj_call answer lists.
func lastUserPart(text string) string {
	m := anPartRE.FindAllStringSubmatch(text, -1)
	if len(m) == 0 {
		return ""
	}
	return m[len(m)-1][1]
}

// citesOf is two citations of part h from a traj_part answer: its first
// sentence at a range two units off (the host moves it), and its second —
// exact when right, else with a word changed (the host rejects it).
func citesOf(h, partAnswer string, right bool) (map[string]any, map[string]any) {
	at, text := 0, ""
	if m := anTextRE.FindStringSubmatch(partAnswer); m != nil {
		fmt.Sscan(m[1], &at)
		text = m[2]
	}
	sents := sentences(text)
	first := [3]int{}
	if len(sents) > 0 {
		first = sents[0]
	}
	u := utf16.Encode([]rune(text))
	q := func(s [3]int) string { return string(utf16.Decode(u[s[0]:s[1]])) }
	c1 := map[string]any{"part": h, "start": at + first[0] + 2, "end": at + first[1] + 2, "quote": q(first)}
	c2 := map[string]any{"part": h, "start": at, "end": at + 4, "quote": "words this request never held"}
	if len(sents) > 1 {
		s := sents[1]
		quote := q(s)
		if !right {
			quote = strings.Replace(quote, " ", " never ", 1)
		}
		c2 = map[string]any{"part": h, "start": at + s[0], "end": at + s[1], "quote": quote}
	}
	return c1, c2
}

// sentences are text's sentences as UTF-16 ranges [start, end) — each up to
// and including its full stop, question or exclamation mark.
func sentences(text string) [][3]int {
	u := utf16.Encode([]rune(text))
	var out [][3]int
	start := -1
	for i, c := range u {
		if start < 0 && c != ' ' && c != '\n' && c != '\t' {
			start = i
		}
		if start >= 0 && (c == '.' || c == '?' || c == '!') && (i+1 == len(u) || u[i+1] == ' ' || u[i+1] == '\n') {
			out = append(out, [3]int{start, i + 1})
			start = -1
		}
	}
	if start >= 0 {
		out = append(out, [3]int{start, len(u)})
	}
	return out
}
