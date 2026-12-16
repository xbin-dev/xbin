package agenttrace

// scan.go — a request body split into its recipe on its RAW bytes (D354):
// the top-level elements a model reads as units — each message of
// `messages`, each item of `input`, `instructions`, each tool — become
// parts, and every byte between them (the envelope, keys, commas, brackets,
// whitespace) a literal. Nothing is decoded and encoded again: the entries'
// bytes, concatenated in order, ARE the body, so the recipe's SHA-256 is the
// body's by construction (TestScanIsTheBody holds it on every body).

import (
	"bytes"
	"encoding/json"
	"unicode/utf8"
)

// seg is one entry of a scanned body: bytes [a, b) of it, a part (part
// true: its kind and encoding) or a literal.
type seg struct {
	a, b int
	part bool
	kind string // a part's PartKind
	enc  string // a part's PartEnc: "json" (a JSON value as sent) or "str" (the inside of a JSON string)
	meta partMeta
}

// partMeta is what a part says of itself, read once when it is first
// captured: what the timeline needs (whose role, the tool calls it makes or
// answers), never its content.
type partMeta struct {
	Role    string   `json:"r,omitempty"`
	Calls   []string `json:"c,omitempty"` // tool call ids it makes (an assistant's) or answers (a tool result's)
	Name    string   `json:"n,omitempty"` // a tool's name (a tool definition, a call item)
	Out     bool     `json:"o,omitempty"` // it answers Calls (a tool's result)
	Args    string   `json:"-"`           // a call item's arguments (Responses), for the timeline's argsHash
	ArgsSet bool     `json:"-"`
}

// splitKeys are the top-level members whose array elements are parts.
var splitKeys = map[string]bool{"messages": true, "input": true, "tools": true}

// scan splits body, a JSON object, into its recipe. A body it can't read
// (it never happens to one the connector accepted: those are valid JSON)
// is one literal: still exact, just not split.
func scan(body []byte) []seg {
	segs, ok := scanObject(body)
	if !ok {
		return []seg{{a: 0, b: len(body)}}
	}
	return segs
}

func scanObject(body []byte) ([]seg, bool) {
	var out []seg
	lit := 0 // where the pending literal starts
	part := func(a, b int, kind, enc string, meta partMeta) {
		if a > lit {
			out = append(out, seg{a: lit, b: a})
		}
		out = append(out, seg{a: a, b: b, part: true, kind: kind, enc: enc, meta: meta})
		lit = b
	}
	i := skipWS(body, 0)
	if i >= len(body) || body[i] != '{' {
		return nil, false
	}
	i++
	for {
		i = skipWS(body, i)
		if i >= len(body) {
			return nil, false
		}
		if body[i] == '}' {
			i++
			break
		}
		if body[i] == ',' {
			i++
			continue
		}
		if body[i] != '"' {
			return nil, false
		}
		ke := skipString(body, i)
		if ke < 0 {
			return nil, false
		}
		key := rawKey(body[i:ke])
		i = skipWS(body, ke)
		if i >= len(body) || body[i] != ':' {
			return nil, false
		}
		i = skipWS(body, i+1)
		ve := skipValue(body, i)
		if ve < 0 {
			return nil, false
		}
		switch {
		case splitKeys[key] && body[i] == '[':
			j := i + 1
			for {
				j = skipWS(body, j)
				if j >= ve {
					return nil, false
				}
				if body[j] == ']' {
					break
				}
				if body[j] == ',' {
					j++
					continue
				}
				ee := skipValue(body, j)
				if ee < 0 || ee > ve {
					return nil, false
				}
				kind, meta := classify(key, body[j:ee])
				part(j, ee, kind, "json", meta)
				j = ee
			}
		case (key == "instructions" || key == "input") && body[i] == '"' && ve-i >= 2:
			// a string: its inside is the part (the text the model reads), the quotes literal
			kind := "harness.system"
			if key == "input" {
				kind = "msg.user"
			}
			if ve-i > 2 {
				part(i+1, ve-1, kind, "str", partMeta{Role: map[bool]string{true: "user", false: "system"}[key == "input"]})
			}
		}
		i = ve
	}
	if skipWS(body, i) != len(body) {
		return nil, false
	}
	if lit < len(body) {
		out = append(out, seg{a: lit, b: len(body)})
	}
	return out, true
}

func skipWS(b []byte, i int) int {
	for i < len(b) && (b[i] == ' ' || b[i] == '\t' || b[i] == '\n' || b[i] == '\r') {
		i++
	}
	return i
}

// skipString is the index after the JSON string starting at b[i] ('"'), -1
// when it doesn't end.
func skipString(b []byte, i int) int {
	for j := i + 1; j < len(b); j++ {
		switch b[j] {
		case '\\':
			j++
		case '"':
			return j + 1
		}
	}
	return -1
}

// skipValue is the index after the JSON value starting at b[i], -1 when
// there is none there.
func skipValue(b []byte, i int) int {
	if i >= len(b) {
		return -1
	}
	switch b[i] {
	case '"':
		return skipString(b, i)
	case '{', '[':
		depth := 0
		for j := i; j < len(b); j++ {
			switch b[j] {
			case '"':
				e := skipString(b, j)
				if e < 0 {
					return -1
				}
				j = e - 1
			case '{', '[':
				depth++
			case '}', ']':
				depth--
				if depth == 0 {
					return j + 1
				}
			}
		}
		return -1
	}
	j := i
	for j < len(b) {
		c := b[j]
		if c == ',' || c == '}' || c == ']' || c == ' ' || c == '\t' || c == '\n' || c == '\r' {
			break
		}
		j++
	}
	if j == i {
		return -1
	}
	return j
}

// rawKey is a member's name: its raw bytes when they hold no escape.
func rawKey(raw []byte) string {
	if bytes.IndexByte(raw, '\\') < 0 {
		return string(raw[1 : len(raw)-1])
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return s
}

// classify names the kind of a part of member key (an element of messages,
// input or tools) and what it says of itself. The kind is inferred: a
// harness's prompt is a "system"/"developer" message, its tools'
// definitions are tools, everything else is the transcript.
func classify(key string, raw []byte) (string, partMeta) {
	if key == "tools" {
		var t struct {
			Name     string `json:"name"`
			Function struct {
				Name string `json:"name"`
			} `json:"function"`
		}
		_ = json.Unmarshal(raw, &t)
		if t.Name == "" {
			t.Name = t.Function.Name
		}
		return "harness.tools", partMeta{Name: t.Name}
	}
	var m struct {
		Type      string `json:"type"`
		Role      string `json:"role"`
		Content   json.RawMessage
		ToolCalls []struct {
			ID string `json:"id"`
		} `json:"tool_calls"`
		ToolCallID string          `json:"tool_call_id"`
		CallID     string          `json:"call_id"`
		Name       string          `json:"name"`
		Arguments  *string         `json:"arguments"`
		Input      *string         `json:"input"`
		Encrypted  json.RawMessage `json:"encrypted_content"`
	}
	if json.Unmarshal(raw, &m) != nil {
		return "unknown", partMeta{}
	}
	meta := partMeta{Role: m.Role}
	switch {
	case m.Type == "reasoning":
		if len(m.Encrypted) > 0 && string(m.Encrypted) != "null" {
			return "reasoning.opaque", meta
		}
		return "reasoning.text", meta
	case m.Type == "function_call" || m.Type == "custom_tool_call" || m.Type == "local_shell_call" || m.Type == "tool_search_call":
		meta.Name = m.Name
		if m.CallID != "" {
			meta.Calls = []string{m.CallID}
		}
		switch {
		case m.Arguments != nil:
			meta.Args, meta.ArgsSet = *m.Arguments, true
		case m.Input != nil:
			meta.Args, meta.ArgsSet = *m.Input, true
		}
		return "msg.calls", meta
	case len(m.Type) > 7 && m.Type[len(m.Type)-7:] == "_output":
		if m.CallID != "" {
			meta.Calls, meta.Out = []string{m.CallID}, true
		}
		return "msg.tool", meta
	case m.Type != "" && m.Type != "message":
		return "harness.item", meta
	}
	switch m.Role {
	case "system", "developer":
		return "harness.system", meta
	case "user":
		return "msg.user", meta
	case "tool", "function":
		if m.ToolCallID != "" {
			meta.Calls, meta.Out = []string{m.ToolCallID}, true
		}
		return "msg.tool", meta
	case "assistant":
		for _, tc := range m.ToolCalls {
			if tc.ID != "" {
				meta.Calls = append(meta.Calls, tc.ID)
			}
		}
		if len(meta.Calls) > 0 && emptyContent(m.Content) {
			return "msg.calls", meta
		}
		return "msg.assistant", meta
	}
	return "unknown", meta
}

func emptyContent(c json.RawMessage) bool {
	s := string(bytes.TrimSpace(c))
	return s == "" || s == "null" || s == `""` || s == "[]"
}

// textOf is a part's text — what the model read — from its bytes: a "str"
// part's are the inside of a JSON string, unescaped; a "json" or "text"
// part's are its text as they are. A string that does not unescape (never
// one the connector relayed) is shown as its bytes.
func textOf(enc string, b []byte) string {
	if enc != "str" {
		if utf8.Valid(b) {
			return string(b)
		}
		return string(bytes.ToValidUTF8(b, []byte("�")))
	}
	if bytes.IndexByte(b, '\\') < 0 && utf8.Valid(b) {
		return string(b)
	}
	q := make([]byte, 0, len(b)+2)
	q = append(append(append(q, '"'), b...), '"')
	var s string
	if json.Unmarshal(q, &s) != nil {
		return string(bytes.ToValidUTF8(b, []byte("�")))
	}
	return s
}

// paramsOf is a body's parameters but its messages, items, instructions,
// tools and model (Call.params): temperature, limits, stream.
func paramsOf(body []byte) map[string]json.RawMessage {
	var m map[string]json.RawMessage
	if json.Unmarshal(body, &m) != nil {
		return map[string]json.RawMessage{}
	}
	for _, k := range []string{"messages", "input", "instructions", "tools", "model"} {
		delete(m, k)
	}
	return m
}
