//go:build linux && integration

package isolated

// wsagent_real_undo_test.go — a summary of earlier turns and its undo
// (D432) against a real model: scenario u1 of testdata/
// ws-real-model-scenarios.md. What no fake can show: the provider takes the
// restored conversation as it was — its tool calls, their results, the
// model's own reasoning —, the model answers from it, and the figures on the
// line ("41.2k tokens → 14.1k tokens") are what the provider then counts.

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strings"
	"testing"
)

// compactView is what the page reads of a conversation's context.
type compactView struct {
	Undo *struct {
		Step   int64
		OK     bool
		Tokens int
	}
	Steps []struct {
		ID     int64
		Kind   string
		Detail string // JSON
	}
	Messages []struct {
		Seq               int
		Role, Name        string
		Content           string
		ToolCalls         json.RawMessage
		Compacted, Masked bool
	}
}

func (c *wsConv) compactView() compactView {
	c.e.t.Helper()
	var v compactView
	c.e.d.Must(c.e.t, "GET", wsAPI+"/runs/"+c.run+"/view", nil, 200, c.fr).Decode(c.e.t, &v)
	return v
}

// counted is what the provider counted for the prompt of the last call.
func (v compactView) counted() int {
	n := 0
	for _, s := range v.Steps {
		var d struct{ PromptTokens int }
		if s.Kind == "llm_call" && json.Unmarshal([]byte(s.Detail), &d) == nil && d.PromptTokens > 0 {
			n = d.PromptTokens
		}
	}
	return n
}

// calls is what the provider counted call by call, and how long each message
// is: what a figure that is off is explained with.
func (v compactView) calls() string {
	var b strings.Builder
	for _, s := range v.Steps {
		var d struct{ PromptTokens, CompletionTokens, ReasoningTokens, AfterTokens, Messages, SummaryTokens int }
		if json.Unmarshal([]byte(s.Detail), &d) == nil && (s.Kind == "llm_call" || strings.HasPrefix(s.Kind, "compaction")) {
			fmt.Fprintf(&b, "%s %+v\n", s.Kind, d)
		}
	}
	for _, m := range v.Messages {
		fmt.Fprintf(&b, "message %d %s %s: %d + %d characters, folded %v\n", m.Seq, m.Role, m.Name, len(m.Content), len(m.ToolCalls), m.Compacted)
	}
	return b.String()
}

func (v compactView) folded() int {
	n := 0
	for _, m := range v.Messages {
		if m.Compacted {
			n++
		}
	}
	return n
}

func TestWsRealModelUndo(t *testing.T) {
	if only := os.Getenv("XBIN_REAL_SCENARIOS"); only != "" && !strings.Contains(","+only+",", ",u1,") {
		t.Skip("none of the scenarios u1 is asked for")
	}
	e := startRealWith(t, realInvoices, realOpts{concurrency: 4})
	e.seedReal(t)
	e.person(wsAdmin, "admin", nil)
	e.person("alice", "user", map[string]string{realInvoices: "terminal", realOrders: "terminal", realCalendar: "terminal"})
	e.d.Must(t, "PUT", "/api/xbin/delegate/workspace", map[string]any{"enabled": true, "who": "everyone"}, 200, e.as(wsAdmin)...)

	e.scenario(t, "u1", "A summary of earlier turns, and its undo", func(t *testing.T) (string, string, []*wsConv) {
		c := e.session("alice", "u1", nil)
		var list []string
		for i := range 60 { // a list nobody would keep in a summary whole
			list = append(list, fmt.Sprintf("shelf %d: %d boxes of label tape, code KX-%d", i+1, 2+i%7, 4000+i*37))
		}
		c.tell("Keep this list of our store in mind, I will ask about it later. Don't write it down anywhere: I want to see whether you still have it. Just say that you do.\n" + strings.Join(list, "\n"))
		c.tell("Is the Calendar running, and what does its log say?")
		c.tell("Which invoices are overdue?")
		before := c.compactView().counted()
		t.Logf("before the summary:\n%s", c.compactView().calls())
		c.e.d.Must(t, "POST", wsAPI+"/runs/"+c.run+"/compact", map[string]any{}, 200, c.fr)
		v := c.compactView()
		var said struct{ PromptTokens, AfterTokens int }
		for _, s := range v.Steps {
			if s.Kind == "compaction" {
				_ = json.Unmarshal([]byte(s.Detail), &said)
			}
		}
		foldedThen := v.folded()
		short := c.tell("Thanks. In one word: are you ready?")
		counted := c.compactView()
		t.Logf("after it:\n%s", counted.calls())
		off := func(said, counted int) float64 {
			return math.Abs(float64(said-counted)) / math.Max(float64(counted), 1)
		}

		must := map[string]bool{"it folded turns": foldedThen > 0, "the line has its figures": said.PromptTokens > said.AfterTokens && said.AfterTokens > 0,
			"it answers after the summary": short.Answer != "", "it can be undone": counted.Undo != nil && counted.Undo.OK}
		if counted.Undo == nil {
			g, why := grade3(must, nil)
			return g, why, []*wsConv{c}
		}
		c.e.d.Must(t, "POST", wsAPI+"/runs/"+c.run+"/compact", map[string]any{"undo": counted.Undo.Step}, 200, c.fr)
		whole := c.compactView()
		tn := c.tell("What is the code of shelf 43, and how many boxes are there? From the list, exactly.")
		end := c.compactView()
		must["nothing is folded after the undo"] = whole.folded() == 0 && end.folded() == 0
		must["it answers from the whole list"] = has(tn.said(), fmt.Sprintf("KX-%d", 4000+42*37)) && has(tn.said(), "2 boxes", "two boxes", "2 box", "boxes: 2", "**2**")
		must["it ended well"] = tn.Status != "error"
		should := map[string]bool{"the figure after the summary is near the provider's": off(said.AfterTokens, counted.counted()) < 0.2,
			"the figure after the undo is near the provider's": off(counted.Undo.Tokens, end.counted()) < 0.2}
		g, why := grade3(must, should)
		return g, fmt.Sprintf("the prompt was %d; the line said %d → %d, the next call was %d; undone, it said %d, the next call was %d. %s",
			before, said.PromptTokens, said.AfterTokens, counted.counted(), counted.Undo.Tokens, end.counted(), why), []*wsConv{c}
	})
}
