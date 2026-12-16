package llm

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// Tool namespaces on a chat-only upstream (translate_ns.go): Codex offers
// each MCP server's tools — xbind's door among them (D343) — as one
// Responses tool of type namespace; the translation (D244) dropped it as
// hosted, and a Codex session on a chat-only upstream could call none of
// xbind's tools.

func fnTool(name, desc string) map[string]any {
	t := map[string]any{"type": "function", "name": name, "strict": false,
		"parameters": map[string]any{"type": "object", "properties": map[string]any{"query": map[string]any{"type": "string"}}}}
	if desc != "" {
		t["description"] = desc
	}
	return t
}

func nsDecl(name, desc string, tools ...any) map[string]any {
	return map[string]any{"type": "namespace", "name": name, "description": desc, "tools": tools}
}

// codexTools is the shape of what Codex 0.177 sends (the door probe's
// dump): plain functions, the door's namespace, one of Codex's own, a
// hosted tool — and what Codex never sends but a caller could: a hosted
// tool and a namespace inside a namespace, an empty namespace.
func codexTools() []any {
	return []any{
		fnTool("exec_command", "Runs a command."),
		nsDecl("mcp__xbin", "This server is xbind's own.",
			fnTool("xbin_docs", "Read xbin's docs."),
			map[string]any{"type": "custom", "name": "xbin_patch", "description": "Patch a file."},
			map[string]any{"type": "web_search"},
			nsDecl("inner", "nested", fnTool("deep", ""))),
		nsDecl("goals", "Tools in the goals namespace.", fnTool("get_goal", "")),
		nsDecl("empty", "Nothing here.", []any{}...),
		map[string]any{"type": "web_search", "external_web_access": false},
	}
}

func rawJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

var hashed = regexp.MustCompile(`_[0-9a-f]{8}$`)

// covers the mapping — plain tools keep their names and are reserved
// first; a namespace's tool is <namespace>__<tool> unless that is taken
// (a plain tool, another namespace's tool) or no chat function name (too
// long, a character outside [A-Za-z0-9_-]): then it is shortened, cleaned
// and told apart by a hash. Every name maps back to its one tool, and the
// same tools give the same names in every request.
func TestNamespaceToolNames(t *testing.T) {
	long := strings.Repeat("s", 100)
	tools := []any{
		nsDecl("mcp__xbin", "", fnTool("xbin_docs", ""), fnTool("xbin_tiles", "")),
		fnTool("exec_command", ""),
		fnTool("mcp__xbin__xbin_docs", ""), // a plain function under the name the mapping would give: listed AFTER the namespace, still reserved
		nsDecl("a__b", "", fnTool("c", "")),
		nsDecl("a", "", fnTool("b__c", "")), // the same <namespace>__<tool> as a__b's c
		nsDecl(long, "", fnTool(strings.Repeat("t", 100), ""), fnTool(strings.Repeat("t", 99)+"u", "")),
		nsDecl("test_namespace::", "", map[string]any{"type": "custom", "name": "unsupported_tool"}),
		nsDecl("mcp__xbin", "", fnTool("xbin_more", "")), // a namespace listed twice: one group
	}
	names := func() *xlate {
		x := &xlate{custom: map[string]bool{}}
		x.namespaceTools(rawJSON(t, tools))
		return x
	}
	x := names()
	got := func(space, name string) string { return x.toolName(space, name, false) }

	if n := got("mcp__xbin", "xbin_tiles"); n != "mcp__xbin__xbin_tiles" {
		t.Errorf("a namespace's tool: %q", n)
	}
	if n := got("mcp__xbin", "xbin_more"); n != "mcp__xbin__xbin_more" {
		t.Errorf("a tool of a namespace listed twice: %q", n)
	}
	if n := got("", "exec_command"); n != "exec_command" {
		t.Errorf("a plain tool keeps its name: %q", n)
	}
	docs := got("mcp__xbin", "xbin_docs")
	if docs == "mcp__xbin__xbin_docs" || !strings.HasPrefix(docs, "mcp__xbin__xbin_docs_") || !hashed.MatchString(docs) {
		t.Errorf("a tool whose name a plain tool has: %q", docs)
	}
	if n := got("a__b", "c"); n != "a__b__c" {
		t.Errorf("the first of two namespaces' tools that meet: %q", n)
	}
	if n := got("a", "b__c"); n == "a__b__c" || !hashed.MatchString(n) {
		t.Errorf("the second of two namespaces' tools that meet: %q", n)
	}
	l1, l2 := got(long, strings.Repeat("t", 100)), got(long, strings.Repeat("t", 99)+"u")
	for _, n := range []string{l1, l2} {
		if len(n) != maxChatName || !chatName(n) || !strings.HasPrefix(n, "s__ttt") {
			t.Errorf("a long name: %q (%d) — want %d characters, the tool's name kept over the namespace's", n, len(n), maxChatName)
		}
	}
	if l1 == l2 {
		t.Errorf("two long names that differ past the limit are one: %q", l1)
	}
	odd := got("test_namespace::", "unsupported_tool")
	if !chatName(odd) || !strings.HasPrefix(odd, "test_namespace____unsupported_tool_") {
		t.Errorf("a namespace with characters no chat name holds: %q", odd)
	}
	if c, ok := x.ns.callee(odd); !ok || !c.custom || c.space != "test_namespace::" || c.name != "unsupported_tool" {
		t.Errorf("a custom tool's name maps back to it: %+v %v", c, ok)
	}

	// every name given is a chat name, its own, and maps back to its one tool
	seen := map[string]bool{"exec_command": true, "mcp__xbin__xbin_docs": true}
	for key, chat := range x.ns.byTool {
		space, name, _ := strings.Cut(key, "\x00")
		if !chatName(chat) || seen[chat] {
			t.Errorf("%s/%s: %q is no chat name or not its own", space, name, chat)
		}
		seen[chat] = true
		if c, ok := x.ns.callee(chat); !ok || c.space != space || c.name != name {
			t.Errorf("%q maps back to %+v, want %s/%s", chat, c, space, name)
		}
	}
	if _, ok := x.ns.callee("exec_command"); ok {
		t.Errorf("a plain tool reads as a namespace's")
	}
	if _, ok := x.ns.callee("mcp__xbin__xbin_docs"); ok {
		t.Errorf("the plain tool that has the mapped name reads as the namespace's")
	}
	// the same tools, the same names: a conversation's next request names them so
	if again := names(); !reflect.DeepEqual(again.ns.byTool, x.ns.byTool) {
		t.Errorf("the names differ between two requests with the same tools:\n%v\n%v", again.ns.byTool, x.ns.byTool)
	}
	// a tool no longer offered (an earlier call's) is named as it would be
	if n := got("gone", "tool"); n != "gone__tool" {
		t.Errorf("an earlier call's tool, no longer offered: %q", n)
	}
	// should even the hashed name be taken, another is found
	first := hashedName("a", "b__c", map[string]bool{})
	if other := hashedName("a", "b__c", map[string]bool{first: true}); other == first || !chatName(other) {
		t.Errorf("a hashed name that is taken: %q after %q", other, first)
	}
}

// chatOf translates a Responses request (a map) as the connector does,
// failing the test on a refusal; it answers the chat request and x.
func chatOf(t *testing.T, req map[string]any) (map[string]any, *xlate) {
	t.Helper()
	b, x, ref := responsesToChat(rawJSON(t, req), "m", "m", "xtag", XlateOptions{})
	if ref != nil {
		t.Fatalf("refused: %s", ref.err.Message)
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out, x
}

func chatToolNames(out map[string]any) []string {
	var names []string
	for _, tl := range asList(out["tools"]) {
		names = append(names, fmt.Sprint(tl.(map[string]any)["function"].(map[string]any)["name"]))
	}
	return names
}

func asList(v any) []any { l, _ := v.([]any); return l }

// covers tool_choice and allowed_tools naming a tool in a namespace (its
// "namespace" beside its name), what the groups' note says (only the
// groups whose tools are offered), and what is refused.
func TestNamespaceToolChoice(t *testing.T) {
	base := func(choice any) map[string]any {
		return map[string]any{"model": "m", "input": "hi", "tools": codexTools(), "tool_choice": choice}
	}
	out, _ := chatOf(t, base(map[string]any{"type": "function", "name": "xbin_docs", "namespace": "mcp__xbin"}))
	if fn := out["tool_choice"].(map[string]any)["function"].(map[string]any); fn["name"] != "mcp__xbin__xbin_docs" {
		t.Errorf("tool_choice of a namespace's tool: %v", out["tool_choice"])
	}
	out, _ = chatOf(t, base(map[string]any{"type": "allowed_tools", "mode": "auto", "tools": []any{
		map[string]any{"type": "function", "name": "get_goal", "namespace": "goals"},
		map[string]any{"type": "function", "name": "exec_command"},
		map[string]any{"type": "function", "name": "xbin_docs"}, // no namespace: not the door's
	}}))
	if got := strings.Join(chatToolNames(out), ","); got != "exec_command,goals__get_goal" || out["tool_choice"] != "auto" {
		t.Errorf("allowed_tools with a namespace's tool: %s, choice %v", got, out["tool_choice"])
	}
	note := fmt.Sprint(asList(out["messages"])[0].(map[string]any)["content"])
	if !strings.Contains(note, "[tool group goals]\nTools in the goals namespace.") || strings.Contains(note, "mcp__xbin") {
		t.Errorf("the groups' note names the groups offered, and only those: %q", note)
	}

	for name, req := range map[string]map[string]any{
		"tool_choice names a namespace's tool without it":     base(map[string]any{"type": "function", "name": "xbin_docs"}),
		"tool_choice names a namespace that has no such tool": base(map[string]any{"type": "function", "name": "nope", "namespace": "mcp__xbin"}),
		"a namespace with no name":                            {"model": "m", "input": "hi", "tools": []any{nsDecl("", "x", fnTool("a", ""))}},
		"a tool in a namespace with no name":                  {"model": "m", "input": "hi", "tools": []any{nsDecl("ns", "x", fnTool("", ""))}},
		"a namespace whose tools are no list":                 {"model": "m", "input": "hi", "tools": []any{map[string]any{"type": "namespace", "name": "ns", "tools": "x"}}},
	} {
		if _, _, ref := responsesToChat(rawJSON(t, req), "m", "m", "", XlateOptions{}); ref == nil || ref.status != http.StatusBadRequest {
			t.Errorf("%s: not refused", name)
		}
	}
}

// covers where what the groups are for goes: after the system messages the
// conversation begins with — Codex sends no instructions, its prompt and
// skills are developer messages — and before the person's first message.
func TestNamespaceGroupsNoteFollowsTheSystemMessages(t *testing.T) {
	out, _ := chatOf(t, map[string]any{"model": "m", "tools": codexTools(), "input": []any{
		map[string]any{"type": "message", "role": "developer", "content": "You are a coding agent."},
		map[string]any{"type": "message", "role": "developer", "content": "Skills."},
		map[string]any{"role": "user", "content": "xbin docs"},
		map[string]any{"type": "message", "role": "developer", "content": "later"},
	}})
	var got []string
	for _, m := range asList(out["messages"]) {
		mm := m.(map[string]any)
		c := fmt.Sprint(mm["content"])
		if strings.HasPrefix(c, "Tool groups.") {
			c = "<groups>"
		}
		got = append(got, fmt.Sprint(mm["role"])+":"+c)
	}
	if want := []string{"system:You are a coding agent.", "system:Skills.", "system:<groups>", "user:xbin docs", "system:later"}; !reflect.DeepEqual(got, want) {
		t.Errorf("the messages:\n got %q\nwant %q", got, want)
	}
}

// covers D244 on Codex's request: each tool of a namespace is a chat
// function (the groups' descriptions in one system message after the
// instructions, each tool's description marked with its group), earlier
// calls into a namespace go back under the same names, a hosted tool and a
// namespace inside a namespace are dropped and named, an empty namespace
// is nothing; parallel calls the model makes — into a namespace, plain, a
// namespace's free-form tool — come back as the calls Codex routes: the
// tool's own name and its "namespace".
func TestResponsesNamespacesTranslated(t *testing.T) {
	r := newRig(t, "")
	up := newUpstream(t)
	call := func(idx int, id, name, args string) map[string]any {
		c := map[string]any{"index": idx, "function": map[string]any{"arguments": args}}
		if id != "" {
			c["id"], c["type"] = id, "function"
			c["function"].(map[string]any)["name"] = name
		}
		return delta(map[string]any{"tool_calls": []any{c}}, "")
	}
	chatOnly(up, func(w http.ResponseWriter, body map[string]any) {
		sse(w,
			delta(map[string]any{"role": "assistant"}, ""),
			call(0, "call_a", "mcp__xbin__xbin_docs", ""),
			call(1, "call_b", "exec_command", `{"cmd":"ls"}`),
			call(0, "", "", `{"query":"dep`),
			call(2, "call_c", "mcp__xbin__xbin_patch", `{"input":"*** Be`),
			call(0, "", "", `loy \u00e9"}`),
			call(2, "", "", `gin Patch"}`),
			delta(map[string]any{}, "tool_calls"),
			"data: [DONE]\n\n")
	})
	r.addUpstream("main", up, map[string]any{"responsesVia": "chat"})

	req := map[string]any{"model": "main/m", "stream": true, "instructions": "Be brief.", "tools": codexTools(), "tool_choice": "auto", "parallel_tool_calls": true,
		"input": []any{
			map[string]any{"role": "user", "content": "xbin docs"},
			map[string]any{"type": "function_call", "call_id": "call_1", "namespace": "mcp__xbin", "name": "xbin_docs", "arguments": `{"query":"a"}`},
			map[string]any{"type": "function_call", "call_id": "call_2", "name": "exec_command", "arguments": `{"cmd":"pwd"}`},
			map[string]any{"type": "function_call_output", "call_id": "call_1", "output": "docs"},
			map[string]any{"type": "function_call_output", "call_id": "call_2", "output": "/"},
			map[string]any{"type": "custom_tool_call", "call_id": "call_3", "namespace": "mcp__xbin", "name": "xbin_patch", "input": "*** patch"},
			map[string]any{"type": "custom_tool_call_output", "call_id": "call_3", "output": "patched"},
			map[string]any{"role": "user", "content": "again"},
		}}
	a := r.must(200, pOwner, "POST", "/llm/v1/responses", req)
	if d := a.h.Get(DroppedHeader); d != "tools.namespace.namespace,tools.namespace.web_search,tools.web_search" {
		t.Errorf("dropped: %q", d)
	}

	sent := up.lastBody()
	if got := strings.Join(chatToolNames(sent), ","); got != "exec_command,mcp__xbin__xbin_docs,mcp__xbin__xbin_patch,goals__get_goal" {
		t.Errorf("the chat tools: %s", got)
	}
	descs := map[string]any{}
	for _, tl := range asList(sent["tools"]) {
		fn := tl.(map[string]any)["function"].(map[string]any)
		descs[fmt.Sprint(fn["name"])] = fn["description"]
		if fn["name"] == "mcp__xbin__xbin_patch" {
			if p := fn["parameters"].(map[string]any); fmt.Sprint(p["required"]) != "[input]" {
				t.Errorf("a namespace's custom tool: one string argument, input: %v", p)
			}
		}
		if fn["name"] == "mcp__xbin__xbin_docs" && fn["strict"] != false {
			t.Errorf("a namespace's function keeps its strict: %v", fn)
		}
	}
	if descs["exec_command"] != "Runs a command." || descs["mcp__xbin__xbin_docs"] != "[tool group mcp__xbin] Read xbin's docs." || descs["goals__get_goal"] != "[tool group goals]" {
		t.Errorf("the descriptions: %v", descs)
	}
	msgs := asList(sent["messages"])
	var shape []string
	for _, m := range msgs {
		mm := m.(map[string]any)
		s := fmt.Sprint(mm["role"])
		for _, c := range asList(mm["tool_calls"]) {
			f := c.(map[string]any)["function"].(map[string]any)
			s += fmt.Sprintf("+%s:%s%s", c.(map[string]any)["id"], f["name"], f["arguments"])
		}
		if id, ok := mm["tool_call_id"]; ok {
			s += "(" + fmt.Sprint(id) + ")"
		}
		shape = append(shape, s)
	}
	want := []string{"system", "system", "user",
		`assistant+call_1:mcp__xbin__xbin_docs{"query":"a"}+call_2:exec_command{"cmd":"pwd"}`, "tool(call_1)", "tool(call_2)",
		`assistant+call_3:mcp__xbin__xbin_patch{"input":"*** patch"}`, "tool(call_3)", "user"}
	if !reflect.DeepEqual(shape, want) {
		t.Errorf("the chat messages:\n got %q\nwant %q", shape, want)
	}
	if msgs[0].(map[string]any)["content"] != "Be brief." {
		t.Errorf("the instructions come first: %v", msgs[0])
	}
	note := fmt.Sprint(msgs[1].(map[string]any)["content"])
	if !strings.Contains(note, "[tool group mcp__xbin]\nThis server is xbind's own.") || !strings.Contains(note, "[tool group goals]\nTools in the goals namespace.") ||
		strings.Contains(note, "Nothing here") || strings.Contains(note, "nested") {
		t.Errorf("what the groups are for: %q", note)
	}

	evs := events(t, a.body)
	var added []map[string]any
	for _, e := range evs {
		if e.Type == "response.output_item.added" {
			added = append(added, e.Data["item"].(map[string]any))
		}
	}
	if len(added) != 3 || added[0]["namespace"] != "mcp__xbin" || added[0]["name"] != "xbin_docs" || added[1]["namespace"] != nil || added[2]["type"] != "custom_tool_call" {
		t.Errorf("the calls as they start: %v", added)
	}
	final := evs[len(evs)-1]
	if final.Type != "response.completed" {
		t.Fatalf("the answer ends %s", final.Type)
	}
	out := asList(final.Data["response"].(map[string]any)["output"])
	if len(out) != 3 {
		t.Fatalf("output: %v", out)
	}
	docs, plain, patch := out[0].(map[string]any), out[1].(map[string]any), out[2].(map[string]any)
	if docs["type"] != "function_call" || docs["name"] != "xbin_docs" || docs["namespace"] != "mcp__xbin" || docs["call_id"] != "call_a" || docs["arguments"] != `{"query":"deploy \u00e9"}` {
		t.Errorf("the call into the door's namespace: %v", docs)
	}
	if _, has := plain["namespace"]; plain["name"] != "exec_command" || has || plain["arguments"] != `{"cmd":"ls"}` {
		t.Errorf("the plain call: %v", plain)
	}
	if patch["type"] != "custom_tool_call" || patch["name"] != "xbin_patch" || patch["namespace"] != "mcp__xbin" || patch["input"] != "*** Begin Patch" || patch["call_id"] != "call_c" {
		t.Errorf("the namespace's free-form call: %v", patch)
	}
}

// covers the answer split anywhere: the upstream's stream cut into pieces
// of any size — in the middle of a line, of a mapped name, of an escape in
// the arguments — and calls under one index told apart by id, give the
// same answer as the stream whole.
func TestNamespaceCallsStreamSplitAnywhere(t *testing.T) {
	_, x := chatOf(t, map[string]any{"model": "m", "stream": true, "input": "hi", "tools": codexTools()})
	var stream strings.Builder
	for _, c := range []any{
		delta(map[string]any{"role": "assistant", "content": "Looking."}, ""),
		// a provider that numbers every call 0 and tells them apart by id
		delta(map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": "call_x", "type": "function", "function": map[string]any{"name": "mcp__xbin__xbin_docs", "arguments": `{"query":"\u00`}}}}, ""),
		delta(map[string]any{"tool_calls": []any{map[string]any{"index": 0, "function": map[string]any{"arguments": `e9"}`}}}}, ""),
		delta(map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": "call_y", "type": "function", "function": map[string]any{"name": "goals__get_goal", "arguments": `{}`}}}}, ""),
		delta(map[string]any{}, "tool_calls"),
	} {
		b, _ := json.Marshal(c)
		fmt.Fprintf(&stream, "data: %s\r\n\r\n", b)
	}
	stream.WriteString("data: [DONE]\n\n")
	run := func(piece int) []any {
		rec := httptest.NewRecorder()
		rec.Header().Set("Content-Type", "text/event-stream")
		tw := newRespWriter(rec, x)
		tw.WriteHeader(200)
		s := stream.String()
		for len(s) > 0 {
			n := min(piece, len(s))
			if _, err := tw.Write([]byte(s[:n])); err != nil {
				t.Fatal(err)
			}
			s = s[n:]
		}
		tw.done(Outcome{Status: 200})
		evs := events(t, rec.Body.Bytes())
		last := evs[len(evs)-1]
		if last.Type != "response.completed" {
			t.Fatalf("pieces of %d: the answer ends %s", piece, last.Type)
		}
		out := asList(last.Data["response"].(map[string]any)["output"])
		for _, o := range out { // the ids are made of the answer's: compare what a client routes by
			delete(o.(map[string]any), "id")
		}
		return out
	}
	whole := run(1 << 20)
	if len(whole) != 3 {
		t.Fatalf("output: %v", whole)
	}
	if c := whole[1].(map[string]any); c["name"] != "xbin_docs" || c["namespace"] != "mcp__xbin" || c["call_id"] != "call_x" || c["arguments"] != `{"query":"\u00e9"}` {
		t.Errorf("the first call: %v", c)
	}
	if c := whole[2].(map[string]any); c["name"] != "get_goal" || c["namespace"] != "goals" || c["call_id"] != "call_y" {
		t.Errorf("the second call under the same index: %v", c)
	}
	for _, piece := range []int{1, 2, 3, 5, 7, 11, 64} {
		if got := run(piece); !reflect.DeepEqual(got, whole) {
			t.Errorf("pieces of %d:\n got %v\nwant %v", piece, got, whole)
		}
	}
}

// covers a conversation: the call an answer carries, sent back in the next
// request's input with its output, goes to the upstream under the name the
// tool is offered by — also when a plain tool has the name the mapping
// would give (the namespace's is then a hashed one, in every request), and
// the model's call to that plain tool stays a plain call.
func TestNamespaceConversationRoundTrip(t *testing.T) {
	r := newRig(t, "")
	up := newUpstream(t)
	var docsName string // what the request offered the door's xbin_docs as
	chatOnly(up, func(w http.ResponseWriter, body map[string]any) {
		for _, tl := range asList(body["tools"]) {
			fn := tl.(map[string]any)["function"].(map[string]any)
			if strings.HasPrefix(fmt.Sprint(fn["description"]), "[tool group mcp__xbin] Read") {
				docsName = fmt.Sprint(fn["name"])
			}
		}
		writeJSON(w, 200, map[string]any{"id": "chatcmpl-r1", "created": 1700000002,
			"choices": []any{map[string]any{"index": 0, "finish_reason": "tool_calls", "message": map[string]any{"role": "assistant", "content": nil,
				"reasoning_content": "Both.",
				"tool_calls": []any{
					map[string]any{"id": "call_d", "type": "function", "function": map[string]any{"name": docsName, "arguments": `{"query":"x"}`}},
					map[string]any{"id": "call_p", "type": "function", "function": map[string]any{"name": "mcp__xbin__xbin_docs", "arguments": `{}`}},
				}}}},
			"usage": map[string]any{"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15}})
	})
	r.addUpstream("main", up, map[string]any{"responsesVia": "chat"})
	tools := append(codexTools(), fnTool("mcp__xbin__xbin_docs", "A plain tool that happens to have the name."))
	input := []any{map[string]any{"role": "user", "content": "xbin docs"}}
	first := r.must(200, pOwner, "POST", "/llm/v1/responses", map[string]any{"model": "main/m", "input": input, "tools": tools}).json(t)
	if docsName == "mcp__xbin__xbin_docs" || !hashed.MatchString(docsName) {
		t.Fatalf("the door's xbin_docs beside a plain tool of its mapped name is offered as %q", docsName)
	}
	out := asList(first["output"])
	if len(out) != 3 {
		t.Fatalf("output: %v", out)
	}
	ns, plain := out[1].(map[string]any), out[2].(map[string]any)
	if ns["name"] != "xbin_docs" || ns["namespace"] != "mcp__xbin" || ns["call_id"] != "call_d" {
		t.Errorf("the call into the namespace: %v", ns)
	}
	if _, has := plain["namespace"]; plain["name"] != "mcp__xbin__xbin_docs" || has {
		t.Errorf("the plain tool's call: %v", plain)
	}

	// the next request: the answer's items as they came, and the outputs
	input = append(input, out...)
	input = append(input,
		map[string]any{"type": "function_call_output", "call_id": "call_d", "output": "17 page(s)"},
		map[string]any{"type": "function_call_output", "call_id": "call_p", "output": "plain"})
	r.must(200, pOwner, "POST", "/llm/v1/responses", map[string]any{"model": "main/m", "input": input, "tools": tools})
	msgs := asList(up.lastBody()["messages"])
	if len(msgs) != 5 {
		t.Fatalf("the second request's messages: %v", msgs)
	}
	asst := msgs[2].(map[string]any)
	calls := asList(asst["tool_calls"])
	if len(calls) != 2 {
		t.Fatalf("the replayed calls: %v", asst)
	}
	c0, c1 := calls[0].(map[string]any), calls[1].(map[string]any)
	if c0["id"] != "call_d" || c0["function"].(map[string]any)["name"] != docsName || c1["id"] != "call_p" || c1["function"].(map[string]any)["name"] != "mcp__xbin__xbin_docs" {
		t.Errorf("the replayed calls go back under the names offered: %v", calls)
	}
	if asst["reasoning_content"] != "Both." {
		t.Errorf("the reasoning goes back with them (D249): %v", asst)
	}
	if m := msgs[3].(map[string]any); m["tool_call_id"] != "call_d" || m["content"] != "17 page(s)" {
		t.Errorf("the namespace call's output: %v", m)
	}
}

// covers the pass-through: an upstream with its own Responses API gets
// Codex's request with its namespaces as they came — nothing is renamed.
func TestNamespacesPassToANativeUpstream(t *testing.T) {
	r := newRig(t, "")
	up := newUpstream(t)
	r.addUpstream("main", up, nil)
	req := map[string]any{"model": "main/gpt-5", "input": "x", "tools": codexTools(),
		"tool_choice": map[string]any{"type": "function", "name": "xbin_docs", "namespace": "mcp__xbin"}}
	a := r.must(200, pOwner, "POST", "/llm/v1/responses", req)
	if a.h.Get(DroppedHeader) != "" {
		t.Errorf("a native call names something dropped: %q", a.h.Get(DroppedHeader))
	}
	sent := up.lastBody()
	if sent["messages"] != nil {
		t.Fatalf("the call was translated: %v", sent)
	}
	var want map[string]any
	_ = json.Unmarshal(rawJSON(t, req), &want)
	for _, k := range []string{"tools", "tool_choice"} {
		if !reflect.DeepEqual(sent[k], want[k]) {
			t.Errorf("%s reached the upstream changed:\n got %v\nwant %v", k, sent[k], want[k])
		}
	}
}

// covers chat's limit of 128 functions: namespaces' tools, all left out
// before they were translated, never take a request over it — the
// deferred ones go first, then the last listed, never the one tool_choice
// names, and it is said; the plain tools all go.
func TestNamespaceToolsFitChatsLimit(t *testing.T) {
	var tools []any
	for i := range 120 {
		tools = append(tools, fnTool(fmt.Sprintf("plain_%d", i), ""))
	}
	var inner []any
	for i := range 20 {
		ft := fnTool(fmt.Sprintf("t%d", i), "")
		if i%4 == 1 {
			ft["defer_loading"] = true
		}
		inner = append(inner, ft)
	}
	tools = append(tools, nsDecl("mcp__big", "Many tools.", inner...))
	req := map[string]any{"model": "m", "input": "hi", "tools": tools, "tool_choice": map[string]any{"type": "function", "name": "t19", "namespace": "mcp__big"}}
	out, x := chatOf(t, req)
	names := chatToolNames(out)
	if len(names) != maxChatTools || names[0] != "plain_0" || names[119] != "plain_119" {
		t.Fatalf("%d tools: %v", len(names), names)
	}
	if got := strings.Join(names[120:], ","); got != "mcp__big__t0,mcp__big__t2,mcp__big__t3,mcp__big__t4,mcp__big__t6,mcp__big__t7,mcp__big__t8,mcp__big__t19" {
		t.Errorf("the namespace's tools kept: %s", got)
	}
	if !strings.Contains(strings.Join(x.dropped, ","), "tools.namespace.overflow") {
		t.Errorf("not said: %v", x.dropped)
	}
	// within the limit, nothing is left out
	out, x = chatOf(t, map[string]any{"model": "m", "input": "hi", "tools": tools[100:]})
	if n := len(chatToolNames(out)); n != 40 || len(x.dropped) != 0 {
		t.Errorf("within the limit: %d tools, dropped %v", n, x.dropped)
	}
}
