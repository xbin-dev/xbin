package main

import (
	"slices"
	"strings"
)

// assist.go — the editor assistant's turn (D287: web/assist/, the tile
// window's Assistant tab), for the UI harness's assistPanel pass and its
// screenshots: a conversation a person would see, not a test script. It
// answers a request that offers the assistant's own tools (read_file and
// edit_file) when the person's last message holds:
//
//	say hi instead   read_file {path: main.go}, then edit_file main.go
//	                 println("Hello") → println("Hi"), then a sentence that
//	                 says what was proposed — or, when the edit came back an
//	                 error, "The edit didn't apply: <its first line>"
//
// Anything else such a request carries goes to the other scripts (a "ws:"
// line first: ws.go).

// assistScript answers the editor assistant's keyword; false for any other turn.
func assistScript(conv []turn, tools []string) (plan, bool) {
	if !slices.Contains(tools, "edit_file") || !slices.Contains(tools, "read_file") {
		return plan{}, false
	}
	at := -1
	for i := len(conv) - 1; i >= 0; i-- {
		if conv[i].Role == "user" {
			at = i
			break
		}
	}
	if at < 0 || !strings.Contains(strings.ToLower(conv[at].Text), "say hi instead") {
		return plan{}, false
	}
	var last turn
	for _, t := range conv[at+1:] {
		if t.Role == "tool" {
			last = t
		}
	}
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
