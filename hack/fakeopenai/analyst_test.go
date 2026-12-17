package main

import (
	"strings"
	"testing"
	"unicode/utf16"
)

// TestAnalystWhyScript: the scripted analyst's "why" reads the call, then
// the person's message, and cites its sentences at offsets of the part's
// text: the first two units off (the host moves it), the second with a word
// changed until the repair round.
func TestAnalystWhyScript(t *testing.T) {
	h := strings.Repeat("ab", 32)
	sys := "You are the analyst of an agent's trajectory."
	task := "Ask why. The person asks about call 2. Your claims cite call 2's request.\nTheir question:\nWhy French?"
	conv := []turn{{Role: "user", Text: task}}
	p, ok := analystScript(conv, sys)
	if !ok || len(p.Calls) != 1 || p.Calls[0].Name != "traj_call" || p.Calls[0].Args["n"] != 2 {
		t.Fatalf("first step: %+v", p)
	}
	callAns := "Call 2 (run 1, purpose turn): …\n  #1 part " + strings.Repeat("cd", 32) + " kind sys.base, 300 tokens\n  #2 part " + h + " kind msg.user, 12 tokens\n"
	conv = append(conv, turn{Role: "assistant"}, turn{Role: "tool", Text: callAns, Tool: "traj_call"})
	p, _ = analystScript(conv, sys)
	if p.Calls[0].Name != "traj_part" || p.Calls[0].Args["hash"] != h {
		t.Fatalf("second step: %+v", p)
	}
	text := "Always answer in French. Keep it to one line."
	partAns := "Part " + h + ": kind msg.user …\nIts text from unit 0 to 46 (of 46), quoted from the trajectory — the first character below is unit 0:\n<<data 0123456789abcdef>>\n" + text + "\n<<end data 0123456789abcdef>>\n"
	conv = append(conv, turn{Role: "assistant"}, turn{Role: "tool", Text: partAns, Tool: "traj_part"})
	p, _ = analystScript(conv, sys)
	claims := p.Calls[0].Args["claims"].([]any)
	c1 := claims[0].(map[string]any)["cites"].([]any)[0].(map[string]any)
	c2 := claims[1].(map[string]any)["cites"].([]any)[0].(map[string]any)
	if p.Calls[0].Name != "answer_emit" || c1["quote"] != "Always answer in French." || c1["start"] != 2 || c2["quote"] != "Keep never it to one line." {
		t.Fatalf("the emit: %+v", p.Calls[0].Args)
	}
	conv = append(conv, turn{Role: "assistant"}, turn{Role: "tool", Text: "One citation could not be verified against the request. …", Tool: "answer_emit"})
	p, _ = analystScript(conv, sys)
	c2 = p.Calls[0].Args["claims"].([]any)[1].(map[string]any)["cites"].([]any)[0].(map[string]any)
	u := utf16.Encode([]rune(text))
	if got := string(utf16.Decode(u[c2["start"].(int):c2["end"].(int)])); got != "Keep it to one line." || c2["quote"] != got {
		t.Fatalf("repaired: %v (the range holds %q)", c2, got)
	}
	// wrong twice
	conv[0].Text += " (cite wrong twice)"
	p, _ = analystScript(conv, sys)
	if q := p.Calls[0].Args["claims"].([]any)[1].(map[string]any)["cites"].([]any)[0].(map[string]any)["quote"]; q != "Keep never it to one line." {
		t.Fatalf("wrong twice: %v", q)
	}
	if _, ok := analystScript(conv, "You are a helpful agent."); ok {
		t.Fatal("another agent's call played as the analyst's")
	}
}
