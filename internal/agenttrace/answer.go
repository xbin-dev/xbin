package agenttrace

// answer.go — what came back, read from the upstream's answer as the
// connector relayed it (its first 8 MiB and its last MiB, llm.capAnswer*):
// the text, the reasoning (its text, or that it was opaque), the tool calls
// with their arguments, the usage with cached and reasoning tokens, the
// provider's id, the finish reason, the model that answered. Both wires,
// streamed or whole. An answer the connector cut keeps what its head and
// tail hold, and says so.

import (
	"bytes"
	"encoding/json"
	"strings"
)

// answer is a send's answer, read.
type answer struct {
	ID        string
	Model     string
	Finish    string
	Text      strings.Builder
	Reasoning strings.Builder
	Opaque    []byte // reasoning sent back opaque (Responses' encrypted_content)
	Tools     []*toolCall
	Usage     usage
	Cut       bool
	Error     string
}

type toolCall struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Args string `json:"-"`
	// what a C frame keeps of it
	ArgsHash    string `json:"argsHash"`
	ArgsPreview string `json:"argsPreview"`
	index       int
}

// usage is a call's tokens as the provider counted them (sdk/llm's:
// in includes cached, out includes reasoning).
type usage struct {
	In        int64  `json:"in"`
	Out       int64  `json:"out"`
	Cached    *int64 `json:"cached"`
	Reasoning int64  `json:"reasoning"`
	Has       bool   `json:"has"`
}

// readAnswer reads an upstream's answer to a call on wire ("chat" or
// "responses"): head and tail are what was kept of it.
func readAnswer(wire string, head, tail []byte, cut bool) *answer {
	a := &answer{Cut: cut}
	stream := looksStream(head)
	switch {
	case stream:
		lines := func(b []byte, skipFirst bool) {
			if skipFirst { // the tail starts mid-line
				if i := bytes.IndexByte(b, '\n'); i >= 0 {
					b = b[i+1:]
				} else {
					return
				}
			}
			for _, ln := range bytes.Split(b, []byte("\n")) {
				ln = bytes.TrimRight(ln, "\r")
				data, ok := bytes.CutPrefix(ln, []byte("data:"))
				if !ok {
					continue
				}
				data = bytes.TrimSpace(data)
				if len(data) == 0 || string(data) == "[DONE]" {
					continue
				}
				if wire == "chat" {
					a.chatChunk(data)
				} else {
					a.respEvent(data)
				}
			}
		}
		lines(head, false)
		if cut {
			lines(tail, true)
		}
	case wire == "chat":
		a.chatChunk(head)
	default:
		a.respObject(head)
	}
	return a
}

func looksStream(b []byte) bool {
	b = bytes.TrimLeft(b, " \t\r\n")
	return bytes.HasPrefix(b, []byte("data:")) || bytes.HasPrefix(b, []byte("event:")) || bytes.HasPrefix(b, []byte(":"))
}

// ---- Chat Completions ----

type chatUsage struct {
	PromptTokens        int64 `json:"prompt_tokens"`
	CompletionTokens    int64 `json:"completion_tokens"`
	PromptTokensDetails *struct {
		CachedTokens *int64 `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
	CompletionTokensDetails *struct {
		ReasoningTokens int64 `json:"reasoning_tokens"`
	} `json:"completion_tokens_details"`
}

type chatPiece struct {
	Content          *string `json:"content"`
	Reasoning        *string `json:"reasoning"`
	ReasoningContent *string `json:"reasoning_content"`
	ToolCalls        []struct {
		Index    *int   `json:"index"`
		ID       string `json:"id"`
		Function struct {
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
		} `json:"function"`
	} `json:"tool_calls"`
}

func (a *answer) chatChunk(data []byte) {
	var c struct {
		ID      string `json:"id"`
		Model   string `json:"model"`
		Choices []struct {
			Delta        *chatPiece `json:"delta"`
			Message      *chatPiece `json:"message"`
			FinishReason *string    `json:"finish_reason"`
		} `json:"choices"`
		Usage *chatUsage `json:"usage"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(data, &c) != nil {
		return
	}
	if c.ID != "" && a.ID == "" {
		a.ID = c.ID
	}
	if c.Model != "" {
		a.Model = c.Model
	}
	if c.Error != nil && c.Error.Message != "" {
		a.Error = c.Error.Message
	}
	if u := c.Usage; u != nil {
		a.Usage = usage{In: u.PromptTokens, Out: u.CompletionTokens, Has: true}
		if d := u.PromptTokensDetails; d != nil && d.CachedTokens != nil {
			v := *d.CachedTokens
			a.Usage.Cached = &v
		}
		if d := u.CompletionTokensDetails; d != nil {
			a.Usage.Reasoning = d.ReasoningTokens
		}
	}
	for _, ch := range c.Choices {
		p := ch.Delta
		if p == nil {
			p = ch.Message
		}
		if ch.FinishReason != nil && *ch.FinishReason != "" {
			a.Finish = *ch.FinishReason
		}
		if p == nil {
			continue
		}
		if p.Content != nil {
			a.Text.WriteString(*p.Content)
		}
		switch {
		case p.ReasoningContent != nil:
			a.Reasoning.WriteString(*p.ReasoningContent)
		case p.Reasoning != nil:
			a.Reasoning.WriteString(*p.Reasoning)
		}
		for n, tc := range p.ToolCalls {
			idx := n
			if tc.Index != nil {
				idx = *tc.Index
			}
			t := a.callAt(idx, tc.ID)
			if tc.Function.Name != "" {
				t.Name = tc.Function.Name
			}
			t.Args += tc.Function.Arguments
		}
	}
}

// callAt is the tool call being built at idx (a new one when id names
// another: some providers number every call 0).
func (a *answer) callAt(idx int, id string) *toolCall {
	for i := len(a.Tools) - 1; i >= 0; i-- {
		t := a.Tools[i]
		if t.index == idx && (id == "" || t.ID == "" || t.ID == id) {
			if t.ID == "" {
				t.ID = id
			}
			return t
		}
	}
	t := &toolCall{ID: id, index: idx}
	a.Tools = append(a.Tools, t)
	return t
}

// ---- Responses ----

type respUsage struct {
	InputTokens        int64 `json:"input_tokens"`
	OutputTokens       int64 `json:"output_tokens"`
	InputTokensDetails *struct {
		CachedTokens *int64 `json:"cached_tokens"`
	} `json:"input_tokens_details"`
	OutputTokensDetails *struct {
		ReasoningTokens int64 `json:"reasoning_tokens"`
	} `json:"output_tokens_details"`
}

type respItem struct {
	Type      string `json:"type"`
	ID        string `json:"id"`
	CallID    string `json:"call_id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
	Input     string `json:"input"`
	Content   []struct {
		Type    string `json:"type"`
		Text    string `json:"text"`
		Refusal string `json:"refusal"`
	} `json:"content"`
	Summary []struct {
		Text string `json:"text"`
	} `json:"summary"`
	Encrypted string `json:"encrypted_content"`
}

type respObj struct {
	ID                string     `json:"id"`
	Model             string     `json:"model"`
	Status            string     `json:"status"`
	Output            []respItem `json:"output"`
	Usage             *respUsage `json:"usage"`
	IncompleteDetails *struct {
		Reason string `json:"reason"`
	} `json:"incomplete_details"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// respObject reads a whole response (a plain answer, or a stream's final
// event's): it replaces what deltas built.
func (a *answer) respObject(data []byte) {
	var r respObj
	if json.Unmarshal(data, &r) != nil {
		return
	}
	a.final(&r)
}

func (a *answer) final(r *respObj) {
	if r.ID != "" {
		a.ID = r.ID
	}
	if r.Model != "" {
		a.Model = r.Model
	}
	switch {
	case r.IncompleteDetails != nil && r.IncompleteDetails.Reason != "":
		a.Finish = r.IncompleteDetails.Reason
	case r.Status != "":
		a.Finish = r.Status
	}
	if r.Error != nil && r.Error.Message != "" {
		a.Error = r.Error.Message
	}
	if u := r.Usage; u != nil {
		a.Usage = usage{In: u.InputTokens, Out: u.OutputTokens, Has: true}
		if d := u.InputTokensDetails; d != nil && d.CachedTokens != nil {
			v := *d.CachedTokens
			a.Usage.Cached = &v
		}
		if d := u.OutputTokensDetails; d != nil {
			a.Usage.Reasoning = d.ReasoningTokens
		}
	}
	if len(r.Output) == 0 {
		return
	}
	a.Text.Reset()
	a.Reasoning.Reset()
	a.Opaque, a.Tools = nil, nil
	for i, it := range r.Output {
		a.item(i, &it)
	}
}

func (a *answer) item(i int, it *respItem) {
	switch it.Type {
	case "message":
		for _, c := range it.Content {
			switch {
			case c.Type == "output_text":
				a.Text.WriteString(c.Text)
			case c.Refusal != "":
				a.Text.WriteString(c.Refusal)
			}
		}
	case "reasoning":
		for _, s := range it.Summary {
			a.Reasoning.WriteString(s.Text)
		}
		if it.Encrypted != "" {
			a.Opaque = append(a.Opaque, it.Encrypted...)
		}
	case "function_call", "custom_tool_call", "local_shell_call":
		t := a.callAt(i, it.CallID)
		t.Name = it.Name
		if it.Type == "custom_tool_call" {
			t.Args = it.Input
		} else {
			t.Args = it.Arguments
		}
	}
}

func (a *answer) respEvent(data []byte) {
	var e struct {
		Type        string          `json:"type"`
		Delta       string          `json:"delta"`
		OutputIndex *int            `json:"output_index"`
		Item        *respItem       `json:"item"`
		Response    json.RawMessage `json:"response"`
	}
	if json.Unmarshal(data, &e) != nil {
		return
	}
	switch e.Type {
	case "response.created", "response.in_progress":
		var r respObj
		if json.Unmarshal(e.Response, &r) == nil {
			if r.ID != "" {
				a.ID = r.ID
			}
			if r.Model != "" {
				a.Model = r.Model
			}
		}
	case "response.output_text.delta", "response.refusal.delta":
		a.Text.WriteString(e.Delta)
	case "response.reasoning_summary_text.delta", "response.reasoning_text.delta":
		a.Reasoning.WriteString(e.Delta)
	case "response.output_item.added", "response.output_item.done":
		if e.Item != nil && e.OutputIndex != nil && e.Item.Type != "message" && e.Item.Type != "reasoning" {
			t := a.callAt(*e.OutputIndex, e.Item.CallID)
			t.Name = e.Item.Name
			if e.Type == "response.output_item.done" {
				if e.Item.Type == "custom_tool_call" {
					t.Args = e.Item.Input
				} else {
					t.Args = e.Item.Arguments
				}
			}
		}
		if e.Item != nil && e.Item.Type == "reasoning" && e.Type == "response.output_item.done" && e.Item.Encrypted != "" {
			a.Opaque = append(a.Opaque, e.Item.Encrypted...)
		}
	case "response.function_call_arguments.delta":
		if e.OutputIndex != nil {
			t := a.callAt(*e.OutputIndex, "")
			t.Args += e.Delta
		}
	case "response.completed", "response.incomplete", "response.failed", "response.done":
		var r respObj
		if json.Unmarshal(e.Response, &r) == nil {
			a.final(&r)
		}
	case "error":
		var x struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(data, &x) == nil && x.Message != "" {
			a.Error = x.Message
		}
	}
}
