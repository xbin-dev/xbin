package llm

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
)

// translate_ns.go — Responses tool namespaces on a chat-only upstream
// (D244; found missing by the door's probe, D343). A Responses request may
// group tools: {"type": "namespace", "name": "mcp__xbin", "description": …,
// "tools": [function and custom tools]} — Codex offers each MCP server's
// tools so (the server's instructions as the description), and its own
// sub-agent, goal and ask-the-person tools. A call into one comes back as
// a function_call (or custom_tool_call) whose name is the inner tool's own
// and whose "namespace" is the group's; it is replayed so in later input,
// and its output is paired by call_id alone.
//
// Chat completions has flat functions only, so each tool in a namespace is
// sent as a function of its own, named <namespace>__<tool> (Claude Code's
// convention for MCP tools, which models know) — or, when that name is no
// chat function name (over 64 characters, a character outside
// [A-Za-z0-9_-]) or is already taken (a plain tool of the request, another
// namespace's tool), the same shortened and cleaned, with 8 hex digits of a
// hash of the pair. The mapping is the request's own: plain tools keep
// their names and are reserved first, the namespaces' tools are named in
// the order the request lists them, so the same tools give the same names
// in every request of a conversation. A chat call to such a name is
// translated back into the namespace's call; nothing else is renamed.
//
// The group's description is sent once, in a system message after the
// system messages the conversation begins with (the instructions; Codex
// sends its prompt as developer messages) — where coding agents put an MCP
// server's instructions — and each of its tools' descriptions begins with
// "[tool group <name>]", so the model knows which belong together.

// maxChatName is the longest function name chat completions takes
// (OpenAI's, DeepSeek's: ^[a-zA-Z0-9_-]{1,64}$).
const maxChatName = 64

// nsTool is a tool inside a namespace, as its call goes back.
type nsTool struct {
	space, name string
	custom      bool // a free-form tool: its call goes back as custom_tool_call
}

// nsNames maps a request's namespaced tools to the chat functions that
// stand for them, both ways.
type nsNames struct {
	byChat map[string]nsTool
	byTool map[string]string // space + "\x00" + name → chat name
	taken  map[string]bool   // every chat name in use: the plain tools', and the ones given
}

// toolName is the chat name of the tool name in space ("": a plain tool,
// its own name). A namespaced tool the request doesn't offer — an earlier
// call to a tool since removed — is named as it would be.
func (x *xlate) toolName(space, name string, custom bool) string {
	if space == "" {
		return name
	}
	if x.ns == nil {
		x.ns = newNSNames(nil)
	}
	return x.ns.assign(space, name, custom)
}

func newNSNames(taken map[string]bool) *nsNames {
	if taken == nil {
		taken = map[string]bool{}
	}
	return &nsNames{byChat: map[string]nsTool{}, byTool: map[string]string{}, taken: taken}
}

// callee is what a chat call to the function named chat is: the tool in a
// namespace it stands for (ok false: a plain tool, named as it is).
func (m *nsNames) callee(chat string) (nsTool, bool) {
	if m == nil {
		return nsTool{}, false
	}
	t, ok := m.byChat[chat]
	return t, ok
}

func (m *nsNames) assign(space, name string, custom bool) string {
	key := space + "\x00" + name
	if c, ok := m.byTool[key]; ok {
		return c
	}
	c := space + "__" + name
	if !chatName(c) || m.taken[c] {
		c = hashedName(space, name, m.taken)
	}
	m.byTool[key], m.byChat[c], m.taken[c] = c, nsTool{space: space, name: name, custom: custom}, true
	return c
}

// chatName reports whether s is a function name chat completions takes.
func chatName(s string) bool {
	if s == "" || len(s) > maxChatName {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

// cleanName is s with every character a chat function name can't hold as _.
func cleanName(s string) string {
	return strings.Map(func(c rune) rune {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-' {
			return c
		}
		return '_'
	}, s)
}

// hashedName is a chat name for the tool name in space that is free in
// taken: <space>__<name>_<8 hex digits of their hash>, cleaned, the space
// shortened first (the tool's own name is what the model reads), at most
// maxChatName long. Should even that be taken, the hash is of the pair and
// a counter.
func hashedName(space, name string, taken map[string]bool) string {
	for i := 0; ; i++ {
		h := sha256.Sum256([]byte(space + "\x00" + name + "\x00" + strconv.Itoa(i)))
		suffix := "_" + hex.EncodeToString(h[:4])
		room := maxChatName - len(suffix)
		s, n := cleanName(space), cleanName(name)
		if len(n) > room-3 { // at least a character of the space, and "__"
			n = n[:room-3]
		}
		if len(s)+2+len(n) > room {
			s = s[:room-2-len(n)]
		}
		if c := s + "__" + n + suffix; !taken[c] {
			return c
		}
	}
}

// namespaceTools names the request's namespaces' tools for chat (x.ns):
// the request's plain tools (function, custom) are reserved first, then
// each function or custom tool inside a namespace is given its name, in
// order. It runs before the input is translated: an earlier call into a
// namespace is named as the tool is offered now. A namespace with no name,
// or a tool in one with none, is left for xlateTools to refuse.
func (x *xlate) namespaceTools(raw json.RawMessage) {
	var tools []map[string]json.RawMessage
	if !rawSet(raw) || json.Unmarshal(raw, &tools) != nil {
		return
	}
	type entry struct {
		name  string
		inner []map[string]json.RawMessage
	}
	var spaces []entry
	taken := map[string]bool{}
	for _, t := range tools {
		var typ string
		var e entry
		_ = json.Unmarshal(t["type"], &typ)
		_ = json.Unmarshal(t["name"], &e.name)
		switch typ {
		case "function", "custom":
			taken[e.name] = true
		case "namespace":
			_ = json.Unmarshal(t["tools"], &e.inner)
			spaces = append(spaces, e)
		}
	}
	x.ns = newNSNames(taken)
	for _, sp := range spaces {
		if sp.name == "" {
			continue
		}
		for _, t := range sp.inner {
			var typ, name string
			_ = json.Unmarshal(t["type"], &typ)
			_ = json.Unmarshal(t["name"], &name)
			if (typ == "function" || typ == "custom") && name != "" {
				x.ns.assign(sp.name, name, typ == "custom")
			}
		}
	}
}

// groupMark begins the description of each tool of a group; groupsNote
// says what the marks mean, and what each group is for.
func groupMark(space string) string { return "[tool group " + space + "]" }

func groupsNote(order []string, desc map[string]string) string {
	var b strings.Builder
	for _, sp := range order {
		if d := strings.TrimSpace(desc[sp]); d != "" {
			b.WriteString("\n\n" + groupMark(sp) + "\n" + d)
		}
	}
	if b.Len() == 0 {
		return ""
	}
	return "Tool groups. Some of your tools belong to a group: the description of each begins with \"[tool group <name>]\". What each group is for:" + b.String()
}
