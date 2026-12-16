package main

// trace_recipe_golden_test.go — the recipe's body is the body the wires
// sent before D354, byte for byte: every request of the wire corpus
// (llm_wire_golden_test.go) and its variants — both wires, streaming and
// not, tools or none, images, the reminder-bearing last message in each
// of its shapes, sections cut anywhere, characters encoding/json escapes —
// built by appending (trace_recipe.go) against json.Marshal of the request
// types exactly as the encoders marshalled them before (legacyChat,
// legacyResponses: the code as it was, kept here as the reference).

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/sdk/llm"
)

// legacyChat is chatCodec.encode before D354.
func legacyChat(req LLMRequest) ([]byte, error) {
	b := chatBody{Model: req.Model, Tools: req.Tools, ReasoningEffort: req.ReasoningEffort}
	if req.Reasons == reasonsNo {
		b.ReasoningEffort = ""
	}
	if req.Stream {
		b.Stream, b.StreamOptions = true, &llm.StreamOptions{IncludeUsage: true}
	}
	for _, m := range req.Msgs {
		cm := chatMsg{wireMsg: m}
		if r := m.Replay; m.Role == "assistant" && sameSource(r, "chat", req) {
			switch {
			case len(r.ReasoningRaw) > 0:
				cm.ReasoningDetails = r.ReasoningRaw
			case r.Via == "" || r.Reasoning == "":
			case plainOff(req, r.ReplayField):
			case r.ReplayField == "reasoning_content":
				cm.ReasoningContent = r.Reasoning
			case r.ReplayField == "reasoning":
				cm.Reasoning = r.Reasoning
			case r.ReplayField == "think":
				edge := thinkEdge{}
				if r.ThinkEdge != nil {
					edge = *r.ThinkEdge
				}
				cm.Content = edge.Lead + thinkOpen + r.Reasoning + thinkClose + edge.Gap + asString(m.Content)
			}
		}
		b.Messages = append(b.Messages, cm)
	}
	return json.Marshal(b)
}

// legacyResponses is responsesCodec.encode before D354.
func legacyResponses(req LLMRequest) ([]byte, error) {
	b := llm.ResponsesRequest{Model: req.Model, Stream: req.Stream, Input: []any{}}
	if (isReasoningModel(req.Model) || req.ReasoningEffort != "") && req.Reasons != reasonsNo {
		b.Reasoning = &llm.Reasoning{Effort: req.ReasoningEffort, Summary: "auto"}
		b.Include = []string{"reasoning.encrypted_content"}
	}
	for _, t := range req.Tools {
		b.Tools = append(b.Tools, llm.ResponsesTool{Type: "function", Name: t.Function.Name,
			Description: t.Function.Description, Parameters: t.Function.Parameters})
	}
	sawSystem := false
	for _, m := range req.Msgs {
		switch m.Role {
		case "system":
			if !sawSystem {
				sawSystem = true
				b.Instructions = asString(m.Content)
				continue
			}
			b.Input = append(b.Input, llm.InputMessage{Role: "developer", Content: asString(m.Content)})
		case "user":
			b.Input = append(b.Input, llm.InputMessage{Role: "user", Content: respContent(m.Content)})
		case "assistant":
			if r := m.Replay; sameSource(r, "responses", req) && len(r.ReasoningRaw) > 0 {
				var items []json.RawMessage
				if json.Unmarshal(r.ReasoningRaw, &items) == nil {
					for _, it := range items {
						b.Input = append(b.Input, it)
					}
				}
			}
			if t := asString(m.Content); t != "" {
				b.Input = append(b.Input, llm.InputMessage{Role: "assistant", Content: t})
			}
			for _, tc := range m.ToolCalls {
				b.Input = append(b.Input, llm.FunctionCall{Type: "function_call", CallID: tc.ID,
					Name: tc.Function.Name, Arguments: tc.Function.Arguments})
			}
		case "tool":
			b.Input = append(b.Input, llm.FunctionCallOutput{Type: "function_call_output", CallID: m.ToolCallID, Output: asString(m.Content)})
		}
	}
	return json.Marshal(b)
}

// recipeOK checks a built body's recipe: its entries cover the body in
// order with no gap, literals never adjoin, a str part is the inside of a
// JSON string, a json part a JSON value, a b64 part a data URL.
func recipeOK(t *testing.T, name string, tb *traceBody) {
	t.Helper()
	at := 0
	for i, e := range tb.ents {
		if e.off != at || e.n <= 0 {
			t.Fatalf("%s: entry %d at %d+%d, want at %d", name, i, e.off, e.n, at)
		}
		at += e.n
		p := tb.b[e.off : e.off+e.n]
		if !e.isPart {
			if i > 0 && !tb.ents[i-1].isPart {
				t.Fatalf("%s: entries %d and %d are both literals", name, i-1, i)
			}
			continue
		}
		switch e.info.enc {
		case "str":
			var s string
			if err := json.Unmarshal(append(append([]byte{'"'}, p...), '"'), &s); err != nil {
				t.Fatalf("%s: str part %d (%s) is no string's inside: %v: %q", name, i, e.info.kind, err, p)
			}
		case "json":
			if !json.Valid(p) {
				t.Fatalf("%s: json part %d (%s) is not JSON: %q", name, i, e.info.kind, p)
			}
		case "b64":
			if !bytes.HasPrefix(p, []byte("data:")) {
				t.Fatalf("%s: b64 part %d is not a data URL: %.40q", name, i, p)
			}
		default:
			t.Fatalf("%s: part %d has enc %q", name, i, e.info.enc)
		}
		if e.info.kind == "" || e.info.src == nil {
			t.Fatalf("%s: part %d has no kind or source", name, i)
		}
	}
	if at != len(tb.b) {
		t.Fatalf("%s: entries end at %d of %d bytes", name, at, len(tb.b))
	}
}

// sameAsBefore builds req on both wires and holds each to the encoder as
// it was; it answers the number of parts each recipe has.
func sameAsBefore(t *testing.T, name string, req LLMRequest) (chatParts, respParts int) {
	t.Helper()
	count := func(tb *traceBody) (n int) {
		for _, e := range tb.ents {
			if e.isPart {
				n++
			}
		}
		return n
	}
	for _, c := range []struct {
		w      wireCodec
		legacy func(LLMRequest) ([]byte, error)
		parts  *int
	}{{chatCodec{}, legacyChat, &chatParts}, {responsesCodec{}, legacyResponses, &respParts}} {
		want, werr := c.legacy(req)
		tb, err := c.w.build(req)
		if (err != nil) != (werr != nil) {
			t.Fatalf("%s/%s: error %v, before %v", name, c.w.name(), err, werr)
		}
		if err != nil {
			continue
		}
		if !bytes.Equal(tb.b, want) {
			t.Fatalf("%s/%s: the body differs from before D354\n got %s\nwant %s", name, c.w.name(), tb.b, want)
		}
		enc, err := c.w.encode(req)
		if err != nil || !bytes.Equal(enc, want) {
			t.Fatalf("%s/%s: encode differs from build: %v", name, c.w.name(), err)
		}
		recipeOK(t, name+"/"+c.w.name(), tb)
		*c.parts = count(tb)
	}
	return
}

// traced is msgs with assembly's traces on them: the system message cut
// into sections at cuts (byte offsets), each other message its role's kind.
func traced(msgs []wireMsg, cuts ...int) []wireMsg {
	out := make([]wireMsg, len(msgs))
	copy(out, msgs)
	for i := range out {
		m := &out[i]
		if m.Role == "system" && i == 0 {
			s := asString(m.Content)
			var secs []traceSec
			at := 0
			for k, c := range append(append([]int{}, cuts...), len(s)) {
				if c < at || c > len(s) {
					continue
				}
				secs = append(secs, traceSec{kind: []string{"sys.base", "sys.task", "sys.rule", "sys.date"}[k%4], src: goProv("reminderRule"), start: at, end: c})
				at = c
			}
			m.trace = &msgTrace{kind: "sys.base", src: &traceProv{Kind: "config", Name: "system"}, secs: secs}
			continue
		}
		k, s := kindOf(m.Role, nil)
		m.trace = &msgTrace{kind: k, src: s}
	}
	return out
}

func TestTraceRecipeGolden(t *testing.T) {
	both := map[string]LLMRequest{}
	for name, req := range goldenRequests {
		req.Msgs = goldenMsgs()
		if name != "chat-no-tools" {
			req.Tools = goldenTools()
		}
		both[name] = req
	}
	for name, req := range goldenReplayRequests {
		req.Msgs = goldenReplayMsgs()
		if name != "chat-replay-no-tools" {
			req.Tools = goldenTools()
		}
		both[name] = req
	}
	for name, req := range both {
		for _, stream := range []bool{false, true} {
			r := req
			r.Stream = stream
			n := fmt.Sprintf("%s/stream=%v", name, stream)
			sameAsBefore(t, n, r)
			// the same with assembly's traces on its messages: the same bytes
			r.Msgs = traced(r.Msgs, 3, 8)
			sameAsBefore(t, n+"/traced", r)
			// and with the tools' sources
			r.ToolSrc = []*traceProv{{Kind: "tool", Name: "note", Origin: "builtin"}, {Kind: "tool", Name: "bare", Origin: "mcp", ID: "s"}}
			sameAsBefore(t, n+"/toolsrc", r)
		}
	}
	// no messages at all, and none but the system
	sameAsBefore(t, "empty", LLMRequest{Model: "m"})
	sameAsBefore(t, "system-only", LLMRequest{Model: "m", Msgs: []wireMsg{{Role: "system", Content: ""}}})
}

// The system message's sections: cut at every byte of a text with
// characters of 1 to 4 bytes and what JSON escapes (HTML, control
// characters, U+2028, invalid UTF-8) — the bytes never change; a cut that
// falls inside a character or by invalid bytes makes the text one part.
func TestTraceRecipeSections(t *testing.T) {
	sys := "Base <prompt> & \"quotes\"\n\ttabs é€𝄞  line\x01ctl end"
	for cut := 0; cut <= len(sys); cut++ {
		for cut2 := cut; cut2 <= len(sys); cut2 += 7 {
			req := LLMRequest{Model: "m", Msgs: traced([]wireMsg{{Role: "system", Content: sys}, {Role: "user", Content: "hi"}}, cut, cut2)}
			cp, rp := sameAsBefore(t, fmt.Sprintf("cut %d,%d", cut, cut2), req)
			if cp < 2 || rp < 2 {
				t.Fatalf("cut %d,%d: %d/%d parts", cut, cut2, cp, rp)
			}
		}
	}
	bad := "valid then \xff\xfe invalid"
	req := LLMRequest{Model: "m", Msgs: traced([]wireMsg{{Role: "system", Content: bad}}, 5)}
	if cp, _ := sameAsBefore(t, "invalid utf-8", req); cp != 1 {
		t.Fatalf("a text with invalid UTF-8 in a section: %d parts, want it whole", cp)
	}
	// sections that leave gaps, or run past the text: gaps are the text's
	// own kind; a section out of bounds makes it whole
	m := wireMsg{Role: "system", Content: "abcdefghij", trace: &msgTrace{kind: "sys.base", src: &traceProv{Kind: "unknown"},
		secs: []traceSec{{kind: "sys.task", start: 2, end: 4, src: goProv("taskBlock")}, {kind: "sys.date", start: 6, end: 7, src: goProv("traceDateLine")}}}}
	if cp, _ := sameAsBefore(t, "gaps", LLMRequest{Model: "m", Msgs: []wireMsg{m}}); cp != 5 {
		t.Fatalf("gaps: %d parts, want 5", cp)
	}
	m.trace = &msgTrace{kind: "sys.base", src: &traceProv{Kind: "unknown"}, secs: []traceSec{{kind: "sys.task", start: 2, end: 40}}}
	if cp, _ := sameAsBefore(t, "past the end", LLMRequest{Model: "m", Msgs: []wireMsg{m}}); cp != 1 {
		t.Fatalf("a section past the end: %d parts, want 1", cp)
	}
}

// The reminder-bearing last message, in each shape withReminder gives it:
// a string (the plain message's part, then the reminder's — the message
// never stored twice), a parts array (the reminder its last text part),
// a message of no content, a user message added after an assistant's.
func TestTraceRecipeReminder(t *testing.T) {
	rem := reminderText("Fix it <now>", &Ask{Seq: 3, Text: "do the \"thing\" & more"}, true, true)
	parts := json.RawMessage(`[{"type":"text","text":"look <&>"},{"type":"image_url","image_url":{"url":"data:image/png;base64,iVBORw0KGgo="}}]`)
	plain := strings.Repeat("a long tool result é ", 200)
	cases := map[string][]wireMsg{
		"string": {{Role: "system", Content: "s"}, {Role: "user", Content: "do the thing"}, {Role: "assistant", Content: "", ToolCalls: []toolCall{{ID: "c1", Type: "function"}}},
			{Role: "tool", ToolCallID: "c1", Content: plain}},
		"parts":     {{Role: "system", Content: "s"}, {Role: "user", Content: parts}},
		"nil":       {{Role: "system", Content: "s"}, {Role: "user"}},
		"assistant": {{Role: "system", Content: "s"}, {Role: "user", Content: "q"}, {Role: "assistant", Content: "a"}},
	}
	for name, msgs := range cases {
		msgs = withReminder(traced(msgs), rem)
		req := LLMRequest{Model: "gpt-5", Msgs: msgs, Tools: goldenTools(), Stream: true}
		sameAsBefore(t, name, req)
		tb, _ := chatCodec{}.build(req)
		var plainPart, remPart []byte
		for _, e := range tb.ents {
			if !e.isPart {
				continue
			}
			switch e.info.kind {
			case "msg.reminder":
				remPart = tb.b[e.off : e.off+e.n]
			case "msg.tool":
				plainPart = tb.b[e.off : e.off+e.n]
			}
		}
		if remPart == nil {
			t.Fatalf("%s: no reminder part", name)
		}
		if name == "string" && !bytes.Equal(plainPart, jsonInner(plain)) {
			t.Fatalf("string: the tool result's part is not the message as stored: %.60q", plainPart)
		}
		var s string
		_ = json.Unmarshal(append(append([]byte{'"'}, remPart...), '"'), &s)
		if strings.TrimLeft(rem, "\n") != strings.TrimLeft(s, "\n") {
			t.Fatalf("%s: the reminder part reads %q", name, s)
		}
	}
}

// Images: an image's data URL is its own part (b64), on both wires, beside
// the text parts of the same message.
func TestTraceRecipeImages(t *testing.T) {
	img := imagePartFor("image/png", []byte("\x89PNG\r\n\x1a\nfake image bytes"))
	content := partsOf([]json.RawMessage{textPart("(images you asked to see)"), img}, "and my words <b>", []json.RawMessage{img})
	req := LLMRequest{Model: "gpt-4o", Msgs: traced([]wireMsg{{Role: "system", Content: "s"}, {Role: "user", Content: content}})}
	sameAsBefore(t, "images", req)
	for _, w := range []wireCodec{chatCodec{}, responsesCodec{}} {
		tb, _ := w.build(req)
		var imgs, texts int
		for _, e := range tb.ents {
			if e.isPart && e.info.kind == "attach.image" {
				imgs++
			}
			if e.isPart && e.info.kind == "msg.user" {
				texts++
			}
		}
		if imgs != 2 || texts != 2 {
			t.Fatalf("%s: %d image parts, %d text parts; want 2, 2", w.name(), imgs, texts)
		}
	}
}

// imagePartFor is attach.go's imagePart for bytes in hand.
func imagePartFor(mime string, data []byte) json.RawMessage {
	uri := "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
	b, _ := json.Marshal(map[string]any{"type": "image_url", "image_url": map[string]string{"url": uri}})
	return b
}
