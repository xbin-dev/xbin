package main

import (
	"slices"
	"strings"
)

// assist.go — the editor assistant's turns (D287: web/assist/, the tile
// window's Assistant tab and its Ctrl/Cmd+K), for the UI harness's
// assistPanel and codeAssist passes and their screenshots: a conversation a
// person would see, not a test script. It answers a request that offers the
// assistant's own tools when the person's last message holds:
//
//	say hi instead     read_file {path: main.go}, then edit_file main.go
//	                   println("Hello") → println("Hi"), then a sentence that
//	                   says what was proposed — or, when the edit came back
//	                   an error, "The edit didn't apply: <its first line>"
//	say hi and see you read_file main.go, then two edit_file calls in one
//	                   answer — "Hello" → "Hi" and "Bye" → "See you", two
//	                   changes far apart — then a sentence
//	explain main.go    read_file main.go (the reading tools are enough: a
//	                   person who may only read is offered no others), then
//	                   a sentence about it
//
// and the inline edit (no tools; assist/inline.js's prompt) when its
// instruction holds "upper case": the selection in upper case, inside a
// code fence with a sentence before it, streamed word by word — what the
// editor's fence stripping takes off.
//
// Anything else such a request carries goes to the other scripts (a "ws:"
// line first: ws.go).

// inlinePrompt starts the inline edit's system prompt (web/assist/inline.js INLINE_PROMPT).
const inlinePrompt = "You change a part of a file in a code editor."

// assistScript answers the editor assistant's keywords; false for any other turn.
func assistScript(conv []turn, system string, tools []string) (plan, bool) {
	at := -1
	for i := len(conv) - 1; i >= 0; i-- {
		if conv[i].Role == "user" {
			at = i
			break
		}
	}
	if at < 0 {
		return plan{}, false
	}
	if strings.HasPrefix(system, inlinePrompt) {
		return inlineScript(conv[at].Text)
	}
	if !slices.Contains(tools, "read_file") {
		return plan{}, false
	}
	// the person's own words: what follows the editor's context
	said := conv[at].Text
	if i := strings.LastIndex(said, "</editor>"); i >= 0 {
		said = said[i+len("</editor>"):]
	}
	said = strings.ToLower(said)
	var last turn
	for _, t := range conv[at+1:] {
		if t.Role == "tool" {
			last = t
		}
	}
	switch {
	case strings.Contains(said, "explain main.go"):
		if last.Tool == "" {
			return plan{Calls: []call{{"read_file", map[string]any{"path": "main.go"}}}}, true
		}
		return plan{Text: "`main.go` prints a greeting from `main`, and `bye` prints a farewell."}, true
	case strings.Contains(said, "say hi and see you") && slices.Contains(tools, "edit_file"):
		switch last.Tool {
		case "":
			return plan{Calls: []call{{"read_file", map[string]any{"path": "main.go"}}}}, true
		case "read_file":
			return plan{Calls: []call{
				{"edit_file", map[string]any{"path": "main.go", "old_text": `println("Hello")`, "new_text": `println("Hi")`}},
				{"edit_file", map[string]any{"path": "main.go", "old_text": `println("Bye")`, "new_text": `println("See you")`}},
			}}, true
		}
		return plan{Text: "I proposed two changes in `main.go`: \"Hi\" in `main` and \"See you\" in `bye`. Accept or reject each in the editor."}, true
	case strings.Contains(said, "say hi instead") && slices.Contains(tools, "edit_file"):
		switch last.Tool {
		case "":
			return plan{Calls: []call{{"read_file", map[string]any{"path": "main.go"}}}}, true
		case "read_file":
			return plan{Calls: []call{{"edit_file", map[string]any{"path": "main.go", "old_text": `println("Hello")`, "new_text": `println("Hi")`}}}}, true
		}
		if first, _, _ := strings.Cut(strings.TrimSpace(last.Text), "\n"); strings.HasPrefix(first, "Error") {
			return plan{Text: "The edit didn't apply: " + first}, true
		}
		return plan{Text: "I proposed the change in `main.go`: it now prints \"Hi\". Accept it in the editor to keep it."}, true
	}
	return plan{}, false
}

// inlineScript answers an inline edit whose instruction asks for upper case.
func inlineScript(msg string) (plan, bool) {
	i := strings.LastIndex(msg, "Instruction: ")
	if i < 0 || !strings.Contains(strings.ToLower(msg[i:]), "upper case") {
		return plan{}, false
	}
	_, rest, ok := strings.Cut(msg, "<selection>\n")
	if !ok {
		return plan{}, false
	}
	sel, _, ok := strings.Cut(rest, "</selection>")
	if !ok {
		return plan{}, false
	}
	body := strings.ToUpper(sel)
	if !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	return plan{Text: "Here it is:\n```go\n" + body + "```\n"}, true
}
