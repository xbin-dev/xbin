package llm

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

// The request half of translate.go: a Responses request rewritten as a
// chat completion. The rule (D244): nothing vanishes silently. What would
// change the request's meaning — state OpenAI keeps, a hosted tool the
// caller requires, content chat completions can't carry — is refused with
// a 400 naming the field; what is advisory, and a hosted tool merely
// offered, is not sent and is named in the answer's DroppedHeader.

// xlate is what the answer's translation needs of the request.
type xlate struct {
	stream   bool
	model    string          // as the caller named it: echoed in the answer
	custom   map[string]bool // tools that were "custom" (free-form): their calls go back as custom_tool_call
	ns       *nsNames        // the namespaces' tools, named for chat (translate_ns.go)
	tools    any             // the request's tools, echoed in the response object
	parallel bool            // its parallel_tool_calls
	truncate bool            // it asked for truncation: "auto"
	dropped  []string        // what of it was not sent
	// mint tags the reasoning items the answer is translated into, so a later
	// request's can be told from any other's: this upstream's, this model's
	// (mintTag). effort is X-XBin-LLM-Effort's value ("" none).
	mint   string
	effort string
	// replayed: how many assistant messages carry reasoning sent back
	// (reasoning_content); withoutReplay is the request without it — what
	// is sent once more when the upstream refuses the field (400).
	replayed      int
	withoutReplay func() []byte
}

// XlateOptions is what a translation knows of the model beyond its name:
// its reasoning record (nil: undescribed); NoReplay, that its upstream was
// found to refuse the reasoning sent back (replay.go); Refused, told the
// field when an upstream refused it and the request without it worked.
type XlateOptions struct {
	Effort   *EffortRecord
	NoReplay bool
	Refused  func(field string)
	// Hold holds the chat completion's rate-limit refusals (Call.Hold, D333).
	Hold *Hold
}

// drop notes that what — a field, or tools.<type> — was not sent. The
// names are the caller's own JSON: one that is no plain name, and any past
// the first maxDropped, is "other" (the list goes into a header and a log
// line).
func (x *xlate) drop(what string) {
	plain := what != "" && len(what) <= 48
	for _, c := range what {
		plain = plain && (c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '.' || c == '-')
	}
	if !plain || len(x.dropped) >= maxDropped && !slices.Contains(x.dropped, what) {
		what = "other"
	}
	if !slices.Contains(x.dropped, what) {
		x.dropped = append(x.dropped, what)
	}
}

const maxDropped = 24

type chatMsg struct {
	Role       string         `json:"role"`
	Content    any            `json:"content"`
	ToolCalls  []chatToolCall `json:"tool_calls,omitempty"`
	ToolCallID string         `json:"tool_call_id,omitempty"`
	// ReasoningContent is what the model reasoned before this answer, sent
	// back (D249): from a reasoning item this translation made of its own
	// answer, for the same upstream and model (mintTag).
	ReasoningContent string `json:"reasoning_content,omitempty"`
}

// mintTag names an upstream's model in the ids of the reasoning items the
// translation makes ("rs_<tag>_…"): a later request's item with this tag
// was this model's reasoning, and goes back to it; one without (another
// model's, another upstream's — the same model id elsewhere is not the
// same model — or a provider's own) is not this upstream's to read.
func mintTag(t Target, model string) string {
	h := sha256.Sum256([]byte(t.Name + "\x00" + t.BaseURL + "\x00" + model))
	return "x" + hex.EncodeToString(h[:5])
}

// mintedReasoning is the text of a reasoning input item the translation
// made of an answer of the model tagged tag: id rs_<tag>_…, summary text
// only, no encrypted content, no other content. ok is false for any other.
func mintedReasoning(it map[string]json.RawMessage, tag string) (string, bool) {
	var id string
	if json.Unmarshal(it["id"], &id) != nil || !strings.HasPrefix(id, "rs_"+tag+"_") {
		return "", false
	}
	if rawSet(it["encrypted_content"]) && string(it["encrypted_content"]) != `""` {
		return "", false
	}
	if c := strings.TrimSpace(string(it["content"])); c != "" && c != "null" && c != "[]" {
		return "", false
	}
	var parts []map[string]json.RawMessage
	if rawSet(it["summary"]) && json.Unmarshal(it["summary"], &parts) != nil {
		return "", false
	}
	var b strings.Builder
	for _, p := range parts {
		var typ, text string
		if json.Unmarshal(p["type"], &typ) != nil || typ != "summary_text" || json.Unmarshal(p["text"], &text) != nil {
			return "", false
		}
		b.WriteString(text)
	}
	return b.String(), true
}

type chatToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

func xlateRefuse(format string, a ...any) *refusal {
	return refuse(http.StatusBadRequest, "xbin_llm_translate",
		fmt.Sprintf(format, a...)+" — this upstream has chat completions only, and the connector translates Responses calls for it (docs: /docs/llm.md, \"Responses on a chat-only upstream\")")
}

func rawSet(v json.RawMessage) bool {
	s := strings.TrimSpace(string(v))
	return s != "" && s != "null"
}

// xlateSent are the request's fields the translation reads; any other is
// advisory to it: not sent, and named as dropped.
var xlateSent = map[string]bool{"model": true, "input": true, "instructions": true, "stream": true, "tools": true, "tool_choice": true,
	"parallel_tool_calls": true, "max_output_tokens": true, "temperature": true, "top_p": true, "user": true, "seed": true,
	"top_logprobs": true, "reasoning": true, "text": true, "truncation": true, "store": true, "background": true}

// responsesToChat rewrites a Responses request as a chat completion for
// upstreamModel. asked is the model as the caller named it; mint is the
// model's tag (mintTag): reasoning items made of its earlier answers go back
// to it as reasoning_content.
func responsesToChat(body []byte, asked, upstreamModel, mint string, opt XlateOptions) ([]byte, *xlate, *refusal) {
	var in map[string]json.RawMessage
	if err := json.Unmarshal(body, &in); err != nil {
		return nil, nil, refuse(http.StatusBadRequest, "xbin_llm_body", "the request body is not a JSON object")
	}
	isSet := func(k string) bool { return rawSet(in[k]) }
	if isSet("previous_response_id") || isSet("conversation") {
		return nil, nil, xlateRefuse("previous_response_id and stored conversations are OpenAI's own service: send the conversation in input")
	}
	if isSet("prompt") {
		return nil, nil, xlateRefuse("prompt (a stored prompt template) is OpenAI's own service: send its text in instructions and input")
	}
	x := &xlate{model: asked, custom: map[string]bool{}, tools: []any{}, parallel: true, mint: mint}
	out := map[string]any{"model": upstreamModel}
	for k := range in {
		if !xlateSent[k] && isSet(k) {
			x.drop(k)
		}
	}
	if isSet("stream") {
		_ = json.Unmarshal(in["stream"], &x.stream)
	}
	if x.stream {
		out["stream"] = true
		out["stream_options"] = map[string]any{"include_usage": true}
	}
	if string(in["store"]) == "true" {
		x.drop("store") // nothing is stored: a later previous_response_id is refused
	}
	if s := ""; json.Unmarshal(in["truncation"], &s) == nil && s == "auto" {
		x.truncate = true // not applied; an overflow is refused in those words (ResponsesViaChat)
		x.drop("truncation")
	}

	x.namespaceTools(in["tools"]) // first: an earlier call into a namespace is named as its tool is now
	var msgs []chatMsg
	if isSet("instructions") {
		var s string
		if json.Unmarshal(in["instructions"], &s) != nil {
			return nil, nil, xlateRefuse("instructions must be a string")
		}
		if s != "" {
			msgs = append(msgs, chatMsg{Role: "system", Content: s})
		}
	}
	more, ref := xlateInput(in["input"], x, opt.Effort.replays() && !opt.NoReplay)
	if ref != nil {
		return nil, nil, ref
	}
	msgs = append(msgs, more...)
	if len(msgs) == 0 {
		return nil, nil, xlateRefuse("the request has no input")
	}

	tools, ref := xlateTools(in, x)
	if ref != nil {
		return nil, nil, ref
	}
	if len(tools.chat) > 0 {
		out["tools"] = tools.chat
		if tools.groups != "" { // what the tool groups are for: after the system messages the conversation begins with (Codex's prompt is one)
			lead := 0
			for lead < len(msgs) && msgs[lead].Role == "system" {
				lead++
			}
			msgs = slices.Insert(msgs, lead, chatMsg{Role: "system", Content: tools.groups})
		}
		if tools.choice != nil {
			out["tool_choice"] = tools.choice
		}
		if isSet("parallel_tool_calls") {
			out["parallel_tool_calls"] = in["parallel_tool_calls"]
		}
	}
	out["messages"] = msgs
	if isSet("parallel_tool_calls") {
		_ = json.Unmarshal(in["parallel_tool_calls"], &x.parallel)
	}
	for from, to := range map[string]string{"max_output_tokens": "max_tokens", "temperature": "temperature", "top_p": "top_p",
		"user": "user", "seed": "seed", "top_logprobs": "top_logprobs"} {
		if isSet(from) {
			out[to] = in[from]
		}
	}
	if isSet("top_logprobs") {
		out["logprobs"] = true // chat completions answers top_logprobs only with it
	}
	if isSet("reasoning") {
		var r map[string]json.RawMessage
		if json.Unmarshal(in["reasoning"], &r) != nil {
			return nil, nil, xlateRefuse("reasoning must be an object")
		}
		for k, v := range r {
			var effort string
			switch {
			case !rawSet(v):
			case k == "effort" && json.Unmarshal(v, &effort) == nil && effort != "":
				// mapped onto the model's own levels (effort.go); a model nothing describes gets it as it came
				m := mapEffort(opt.Effort, effort)
				x.effort = m.header
				if m.drop {
					x.drop("reasoning.effort") // the model has no reasoning
				} else {
					out["reasoning_effort"] = m.sent
				}
			default:
				x.drop("reasoning." + k)
			}
		}
	}
	if isSet("text") {
		var t map[string]json.RawMessage
		if json.Unmarshal(in["text"], &t) != nil {
			return nil, nil, xlateRefuse("text must be an object")
		}
		for k, v := range t {
			if !rawSet(v) {
				continue
			}
			if k != "format" {
				x.drop("text." + k)
				continue
			}
			var f map[string]json.RawMessage
			_ = json.Unmarshal(v, &f)
			var typ string
			_ = json.Unmarshal(f["type"], &typ)
			switch typ {
			case "text", "":
			case "json_object":
				out["response_format"] = map[string]any{"type": "json_object"}
			case "json_schema":
				js := map[string]any{}
				for _, k := range []string{"name", "schema", "strict", "description"} {
					if rawSet(f[k]) {
						js[k] = f[k]
					}
				}
				out["response_format"] = map[string]any{"type": "json_schema", "json_schema": js}
			default:
				return nil, nil, xlateRefuse("text.format of type %q can't be asked of a chat completion", typ)
			}
		}
	}
	b, err := json.Marshal(out)
	if err != nil {
		return nil, nil, refuse(http.StatusBadRequest, "xbin_llm_body", "the request body could not be rewritten for the upstream")
	}
	if x.replayed > 0 {
		x.withoutReplay = func() []byte {
			bare := make([]chatMsg, len(msgs))
			for i, m := range msgs {
				m.ReasoningContent = ""
				bare[i] = m
			}
			out["messages"] = bare
			b, _ := json.Marshal(out)
			return b
		}
	}
	return b, x, nil
}

// chatTools is a request's tools as chat completions takes them.
type chatTools struct {
	chat   []any
	choice any    // tool_choice, nil for the upstream's default
	groups string // what the namespaces of the tools offered are for: a system message ("" none)
}

// toolRef is a tool offered: its name, its namespace ("" none), the name
// chat knows it by, and whether it was marked defer_loading.
type toolRef struct {
	space, name, chat string
	deferred          bool
}

// xlateTools maps the request's tools and tool_choice. Function tools pass;
// a custom (free-form) tool becomes a function of one string argument; each
// function and custom tool in a namespace becomes one under the name x.ns
// gave it (translate_ns.go); a hosted tool (web_search, local_shell, mcp,
// image_generation… — OpenAI's own service) is dropped, and said, when it
// is merely offered — and the request is refused when the caller requires
// it.
func xlateTools(in map[string]json.RawMessage, x *xlate) (chatTools, *refusal) {
	var out chatTools
	var refs []toolRef           // of out.chat, in step
	about := map[string]string{} // a namespace's description
	if rawSet(in["tools"]) {
		var tools []map[string]json.RawMessage
		if json.Unmarshal(in["tools"], &tools) != nil {
			return out, xlateRefuse("tools must be a list")
		}
		x.tools = in["tools"]
		add := func(t map[string]json.RawMessage, space string) *refusal {
			fn, ref, ref2 := chatFunction(t, space, x)
			if ref2 != nil || fn == nil {
				return ref2
			}
			out.chat = append(out.chat, fn)
			refs = append(refs, ref)
			return nil
		}
		for _, t := range tools {
			var typ string
			_ = json.Unmarshal(t["type"], &typ)
			if typ != "namespace" {
				if r := add(t, ""); r != nil {
					return out, r
				}
				continue
			}
			var name, desc string
			var inner []map[string]json.RawMessage
			_ = json.Unmarshal(t["name"], &name)
			_ = json.Unmarshal(t["description"], &desc)
			if name == "" {
				return out, xlateRefuse("a namespace tool has no name")
			}
			if rawSet(t["tools"]) && json.Unmarshal(t["tools"], &inner) != nil {
				return out, xlateRefuse("the namespace %q: its tools must be a list", name)
			}
			if about[name] == "" { // a namespace listed twice: its tools are one group
				about[name] = desc
			}
			for _, it := range inner {
				if r := add(it, name); r != nil {
					return out, r
				}
			}
		}
	}
	offered := func() (chatTools, *refusal) { // within chat's limit; what the groups of the tools offered are for
		out.chat, refs = fitTools(out.chat, refs, out.choice, x)
		var order []string
		for _, r := range refs {
			if r.space != "" && !slices.Contains(order, r.space) {
				order = append(order, r.space)
			}
		}
		out.groups = groupsNote(order, about)
		return out, nil
	}
	if !rawSet(in["tool_choice"]) {
		return offered()
	}
	var mode string
	if json.Unmarshal(in["tool_choice"], &mode) == nil {
		switch {
		case mode == "required" && len(out.chat) == 0:
			return out, xlateRefuse("tool_choice: \"required\" with no tool that can be called here (hosted tools are OpenAI's own service)")
		case len(out.chat) > 0:
			out.choice = mode
		}
		return offered()
	}
	type named struct{ Type, Name, Namespace string }
	var tc struct {
		Type, Name, Mode, Namespace string
		Tools                       []named
	}
	if json.Unmarshal(in["tool_choice"], &tc) != nil || tc.Type == "" {
		return out, xlateRefuse("tool_choice must be a string or an object with a type")
	}
	switch tc.Type {
	case "function", "custom":
		i := slices.IndexFunc(refs, func(r toolRef) bool { return r.name == tc.Name && r.space == tc.Namespace })
		switch {
		case i < 0 && tc.Namespace != "":
			return out, xlateRefuse("tool_choice names the tool %q of the namespace %q, which is not among the request's tools", tc.Name, tc.Namespace)
		case i < 0:
			return out, xlateRefuse("tool_choice names the tool %q, which is not among the request's tools", tc.Name)
		}
		out.choice = map[string]any{"type": "function", "function": map[string]any{"name": refs[i].chat}}
	case "allowed_tools": // a subset of the tools: only those are offered
		var keep []any
		var kept []toolRef
		for i, r := range refs {
			if slices.ContainsFunc(tc.Tools, func(a named) bool {
				return (a.Type == "function" || a.Type == "custom") && a.Name == r.name && a.Namespace == r.space
			}) {
				keep = append(keep, out.chat[i])
				kept = append(kept, r)
			}
		}
		if len(keep) == 0 && tc.Mode == "required" {
			return out, xlateRefuse("tool_choice requires one of its allowed_tools, and none of them can be called here (hosted tools are OpenAI's own service)")
		}
		out.chat, refs = keep, kept
		if tc.Mode != "" && len(keep) > 0 {
			out.choice = tc.Mode
		}
	default:
		return out, xlateRefuse("tool_choice requires the hosted tool %q, which is OpenAI's own service", tc.Type)
	}
	return offered()
}

// chatFunction is one function or custom tool of the request — of the
// namespace space, or of none ("") — as a chat function tool; nil, and
// said (dropped), for a tool of any other type.
func chatFunction(t map[string]json.RawMessage, space string, x *xlate) (any, toolRef, *refusal) {
	var typ, name, desc string
	_ = json.Unmarshal(t["type"], &typ)
	_ = json.Unmarshal(t["name"], &name)
	_ = json.Unmarshal(t["description"], &desc)
	ref := toolRef{space: space, name: name, chat: name, deferred: string(t["defer_loading"]) == "true"}
	switch typ {
	case "function", "custom":
	default: // a hosted tool; in a namespace, any other (a namespace in a namespace: no call could name its tools)
		if space != "" {
			x.drop("tools.namespace." + typ)
		} else {
			x.drop("tools." + typ)
		}
		return nil, ref, nil
	}
	if name == "" {
		if space != "" {
			return nil, ref, xlateRefuse("a %s tool in the namespace %q has no name", typ, space)
		}
		return nil, ref, xlateRefuse("a %s tool has no name", typ)
	}
	if space != "" {
		ref.chat = x.toolName(space, name, typ == "custom")
		desc = strings.TrimSpace(groupMark(space) + " " + desc)
	}
	fn := map[string]any{"name": ref.chat}
	if desc != "" {
		fn["description"] = desc
	}
	if typ == "function" {
		if rawSet(t["parameters"]) {
			fn["parameters"] = t["parameters"]
		}
		if rawSet(t["strict"]) {
			fn["strict"] = t["strict"]
		}
	} else { // free-form text in: one string argument
		if space == "" {
			x.custom[name] = true
		}
		fn["parameters"] = map[string]any{"type": "object", "required": []string{"input"},
			"properties": map[string]any{"input": map[string]any{"type": "string", "description": "the tool's input, as plain text"}}}
	}
	return map[string]any{"type": "function", "function": fn}, ref, nil
}

// maxChatTools is the most functions a chat completion takes (OpenAI's
// and DeepSeek's limit).
const maxChatTools = 128

// fitTools keeps the tools offered (chat, refs in step) within
// maxChatTools by leaving out tools of namespaces — which were all left
// out before namespaces were translated, so a request that was within the
// limit then is within it now: those marked defer_loading first, then the
// last listed; never the one tool_choice (choice) names. What is left out
// is said: tools.namespace.overflow. Plain tools are never left out.
func fitTools(chat []any, refs []toolRef, choice any, x *xlate) ([]any, []toolRef) {
	over := len(chat) - maxChatTools
	if over <= 0 {
		return chat, refs
	}
	chosen := ""
	if c, ok := choice.(map[string]any); ok {
		if fn, ok := c["function"].(map[string]any); ok {
			chosen, _ = fn["name"].(string)
		}
	}
	out := map[int]bool{}
	for pass := 0; pass < 2 && over > 0; pass++ { // the deferred, then any
		for i := len(refs) - 1; i >= 0 && over > 0; i-- {
			if r := refs[i]; r.space != "" && !out[i] && r.chat != chosen && (pass == 1 || r.deferred) {
				out[i] = true
				over--
			}
		}
	}
	if len(out) == 0 {
		return chat, refs
	}
	x.drop("tools.namespace.overflow")
	var keep []any
	var kept []toolRef
	for i := range chat {
		if !out[i] {
			keep, kept = append(keep, chat[i]), append(kept, refs[i])
		}
	}
	return keep, kept
}

// xlateInput turns Responses input — a string, or a list of items — into
// chat messages. Function calls that follow one another (and the assistant
// text before them) become one assistant message, as chat wants them; the
// images of a tool's output, which a chat tool message can't carry, follow
// the tool messages in a user message that says whose they are. A
// reasoning item this translation made of the same model's answer (x.mint)
// goes back on the assistant message that follows it, as reasoning_content
// (replay: unless the model's record says never); any other reasoning item
// is not sent, and named (input.reasoning).
func xlateInput(raw json.RawMessage, x *xlate, replay bool) ([]chatMsg, *refusal) {
	if !rawSet(raw) {
		return nil, nil
	}
	var str string
	if json.Unmarshal(raw, &str) == nil {
		return []chatMsg{{Role: "user", Content: str}}, nil
	}
	var items []map[string]json.RawMessage
	if json.Unmarshal(raw, &items) != nil {
		return nil, xlateRefuse("input must be a string or a list of items")
	}
	var out []chatMsg
	var open *chatMsg // an assistant message still taking tool calls
	var shown []any   // the images of the tool outputs just written, waiting for the run of tool messages to end
	var thought strings.Builder
	thinking := false              // a reasoning item waits for the assistant message it came before
	reasoned := func(m *chatMsg) { // the waiting reasoning rides on m, the answer it belongs to
		if thinking && thought.Len() > 0 {
			m.ReasoningContent = thought.String()
			x.replayed++
		}
		thinking = false
		thought.Reset()
	}
	orphan := func() { // reasoning followed by no answer of the model's: it goes nowhere
		if thinking && thought.Len() > 0 {
			x.drop("input.reasoning")
		}
		thinking = false
		thought.Reset()
	}
	flush := func() {
		if open != nil {
			out = append(out, *open)
			open = nil
		}
	}
	show := func() {
		if len(shown) > 0 {
			out = append(out, chatMsg{Role: "user", Content: shown})
			shown = nil
		}
	}
	str1 := func(m map[string]json.RawMessage, k string) string {
		var s string
		_ = json.Unmarshal(m[k], &s)
		return s
	}
	call := func(id, name, args string) {
		if open == nil {
			open = &chatMsg{Role: "assistant", Content: nil}
			reasoned(open)
		}
		tc := chatToolCall{ID: id, Type: "function"}
		tc.Function.Name, tc.Function.Arguments = name, args
		open.ToolCalls = append(open.ToolCalls, tc)
	}
	for _, it := range items {
		typ := str1(it, "type")
		if typ == "" && len(it["role"]) > 0 {
			typ = "message"
		}
		if typ != "function_call_output" && typ != "custom_tool_call_output" {
			show()
		}
		switch typ {
		case "message":
			role := str1(it, "role")
			if role == "developer" {
				role = "system"
			}
			content, ref := xlateContent(it["content"], role)
			if ref != nil {
				return nil, ref
			}
			flush()
			if role == "assistant" {
				open = &chatMsg{Role: role, Content: content}
				reasoned(open)
			} else {
				orphan()
				out = append(out, chatMsg{Role: role, Content: content})
			}
		case "function_call": // a call into a namespace by the name its tool has here (translate_ns.go)
			call(str1(it, "call_id"), x.toolName(str1(it, "namespace"), str1(it, "name"), false), str1(it, "arguments"))
		case "custom_tool_call":
			args, _ := json.Marshal(map[string]string{"input": str1(it, "input")})
			call(str1(it, "call_id"), x.toolName(str1(it, "namespace"), str1(it, "name"), true), string(args))
		case "function_call_output", "custom_tool_call_output":
			flush()
			orphan()
			id := str1(it, "call_id")
			text, images, ref := xlateOutput(it["output"])
			if ref != nil {
				return nil, ref
			}
			if len(images) > 0 {
				note := fmt.Sprintf("(what the tool call %s returned as an image)", id)
				if text == "" {
					text = "(an image: it follows)"
				}
				shown = append(append(shown, map[string]any{"type": "text", "text": note}), images...)
			}
			out = append(out, chatMsg{Role: "tool", ToolCallID: id, Content: text})
		case "reasoning":
			// what this translation made of the same model's answer goes back to it (D249); a provider's own
			// (opaque, encrypted), another model's, or another upstream's is not this upstream's to read
			text, mine := mintedReasoning(it, x.mint)
			switch {
			case mine && replay:
				// it begins the next answer (one still open takes calls only: splitting it would orphan them)
				thinking = true
				thought.WriteString(text)
			case mine && text == "":
			default:
				x.drop("input.reasoning")
			}
		default:
			return nil, xlateRefuse("an input item of type %q can't be sent as a chat completion", typ)
		}
	}
	flush()
	orphan()
	show()
	return out, nil
}

// xlateImage is an input_image part as chat's image_url part.
func xlateImage(p map[string]json.RawMessage) (any, *refusal) {
	var u string
	if json.Unmarshal(p["image_url"], &u) != nil || u == "" {
		return nil, xlateRefuse("an input_image without an image_url (a file id is OpenAI's own service)")
	}
	img := map[string]any{"url": u}
	var detail string
	if json.Unmarshal(p["detail"], &detail) == nil && detail != "" {
		img["detail"] = detail
	}
	return map[string]any{"type": "image_url", "image_url": img}, nil
}

// xlateContent is a message's content for chat: a string where it is only
// text, parts where it has images.
func xlateContent(raw json.RawMessage, role string) (any, *refusal) {
	if !rawSet(raw) {
		return "", nil
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s, nil
	}
	var parts []map[string]json.RawMessage
	if json.Unmarshal(raw, &parts) != nil {
		return nil, xlateRefuse("a message's content must be a string or a list of parts: what else it holds would be lost")
	}
	var text []string
	var out []any
	images := false
	for _, p := range parts {
		var typ, t string
		_ = json.Unmarshal(p["type"], &typ)
		switch typ {
		case "input_text", "output_text", "text", "refusal", "summary_text":
			if json.Unmarshal(p["text"], &t) != nil {
				_ = json.Unmarshal(p["refusal"], &t)
			}
			text = append(text, t)
			out = append(out, map[string]any{"type": "text", "text": t})
		case "input_image":
			if role != "user" {
				return nil, xlateRefuse("an image in a message of role %q: chat completions takes images in user messages only", role)
			}
			img, ref := xlateImage(p)
			if ref != nil {
				return nil, ref
			}
			images = true
			out = append(out, img)
		default:
			return nil, xlateRefuse("a content part of type %q can't be sent as a chat completion", typ)
		}
	}
	if !images {
		return strings.Join(text, ""), nil
	}
	return out, nil
}

// xlateOutput is a tool's output as chat carries it: its text for the tool
// message, and its images apart (xlateInput shows them after it).
func xlateOutput(raw json.RawMessage) (text string, images []any, ref *refusal) {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s, nil, nil
	}
	var parts []map[string]json.RawMessage
	if json.Unmarshal(raw, &parts) != nil {
		return string(raw), nil, nil // some other JSON: carried as its text
	}
	var b strings.Builder
	for _, p := range parts {
		var typ, t string
		_ = json.Unmarshal(p["type"], &typ)
		switch typ {
		case "input_text", "output_text", "text":
			_ = json.Unmarshal(p["text"], &t)
			b.WriteString(t)
		case "input_image":
			img, ref := xlateImage(p)
			if ref != nil {
				return "", nil, ref
			}
			images = append(images, img)
		default:
			return "", nil, xlateRefuse("a tool output's part of type %q (input_file and the like) can't be sent as a chat completion", typ)
		}
	}
	return b.String(), images, nil
}
