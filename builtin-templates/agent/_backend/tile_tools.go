// tile_tools.go — a tile agent's tools as ACP shows them, and the tools
// and seams that are tile mode's own (D342):
//
//   - tileToolKind / tileToolTitle / tileLocations: a call's ACP kind
//     (read, edit, execute, search, fetch, think, other), a title a person
//     reads, the files it touches;
//   - todo: the session's task list, one tool that replaces it whole,
//     kept with the session and sent as ACP plan updates;
//   - tileCallArgs: a malformed call (arguments that aren't JSON, a number
//     written as a string, an unknown tool, a missing argument) answered
//     with an error the model corrects, after the cheap repairs;
//   - tileToolOutput: a running command's output, live, for the tool
//     environment (ta/toolenv) to call;
//   - tileMCPServers: the client's MCP servers for the engine's MCP client
//     (ta/mcp-stdio);
//   - tileBlobs: the bytes of a prompt's images, beside the session's
//     database.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// --- what a call is, in ACP --------------------------------------------------------

// tileToolKind is a tool's ACP kind.
func tileToolKind(name string) string {
	switch name {
	case "read", "ls", "message_get":
		return "read"
	case "write", "edit":
		return "edit"
	case "bash", "bash_output", "bash_kill", "jobs":
		return "execute"
	case "glob", "grep", "recall":
		return "search"
	case "web_fetch", "web_search":
		return "fetch"
	case "todo":
		return "think"
	}
	return "other"
}

// argStr is a string argument ("" when absent or not a string).
func argStr(args map[string]any, k string) string {
	s, _ := args[k].(string)
	return s
}

// tileToolTitle is a call's title: what it does, in a few words, from its
// arguments.
func tileToolTitle(name string, args map[string]any) string {
	path := argStr(args, "path")
	switch name {
	case "read":
		t := "Read " + orStr(path, "a file")
		if off := toInt(args["offset"]); off > 0 {
			t += fmt.Sprintf(":%d", off)
		}
		return t
	case "write":
		return "Write " + orStr(path, "a file")
	case "edit":
		return "Edit " + orStr(path, "a file")
	case "ls":
		return "List " + orStr(path, ".")
	case "glob":
		return "Find " + argStr(args, "pattern") + inPath(path)
	case "grep":
		return "Search /" + oneLineClip(argStr(args, "pattern"), 60) + "/" + inPath(path)
	case "bash":
		return oneLineClip(argStr(args, "command"), 120)
	case "bash_output":
		return fmt.Sprintf("Output of job %d", toInt(args["job"]))
	case "bash_kill":
		return fmt.Sprintf("Stop job %d", toInt(args["job"]))
	case "jobs":
		return "List the jobs"
	case "web_fetch":
		return "Fetch " + argStr(args, "url")
	case "web_search":
		return "Search the web: " + argStr(args, "query")
	case "todo":
		return "Update the plan"
	case "ask_user":
		return tileAskText(args)
	case "memory_set":
		return "Note " + argStr(args, "key")
	case "memory_get":
		return "Read the note " + argStr(args, "key")
	case "memory_delete":
		return "Drop the note " + argStr(args, "key")
	case "recall":
		return "Recall: " + argStr(args, "query")
	case "message_get":
		return fmt.Sprintf("Read message #%d", toInt(args["seq"]))
	case "finish":
		return "Done"
	}
	if strings.HasPrefix(name, "mcp:") {
		server, tool, _ := strings.Cut(strings.TrimPrefix(name, "mcp:"), ":")
		return server + ": " + tool
	}
	return name
}

func inPath(p string) string {
	if p == "" {
		return ""
	}
	return " in " + p
}

func oneLineClip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len([]rune(s)) > n {
		return string([]rune(s)[:n-1]) + "…"
	}
	return s
}

// tileAbs is a tool's path as the session's absolute path (ACP locations
// and diffs name absolute paths).
func tileAbs(cwd, home, p string) string {
	switch {
	case p == "":
		return cwd
	case p == "~" || strings.HasPrefix(p, "~/"):
		if home != "" {
			return filepath.Join(home, p[1:])
		}
	case !filepath.IsAbs(p):
		return filepath.Join(cwd, p)
	}
	return filepath.Clean(p)
}

// tileLocations are the files a call touches.
func tileLocations(name string, args map[string]any, cwd, home string) []map[string]any {
	switch name {
	case "read", "write", "edit", "ls", "glob", "grep":
	default:
		return nil
	}
	p := argStr(args, "path")
	if p == "" && (name == "read" || name == "write" || name == "edit") {
		return nil
	}
	loc := map[string]any{"path": tileAbs(cwd, home, p)}
	if name == "read" {
		if off := toInt(args["offset"]); off > 0 {
			loc["line"] = off
		}
	}
	return []map[string]any{loc}
}

// tileFailed: a tool result that says the call didn't do its work.
func tileFailed(content string) bool {
	for _, p := range []string{"error:", "(denied", "(not executed", "(interrupted", "(cancelled", "(no result", "(stopped", "BLOCKED:"} {
		if strings.HasPrefix(content, p) {
			return true
		}
	}
	return false
}

// tileExitCode is the exit code a command's result ends with ([exit 1 ·
// 14s · job 3]); false when it doesn't say one.
func tileExitCode(content string) (int, bool) {
	i := strings.LastIndex(content, "[exit ")
	if i < 0 {
		return 0, false
	}
	rest := content[i+len("[exit "):]
	j := 0
	for j < len(rest) && (rest[j] == '-' || rest[j] >= '0' && rest[j] <= '9') {
		j++
	}
	n, err := strconv.Atoi(rest[:j])
	return n, err == nil
}

// tileDiffMax bounds a diff's two texts (the clients cap their patches
// too).
const tileDiffMax = 256 << 10

// tileOldText is a file's content before a write or an edit ("", false:
// none — it doesn't exist, is too large, or isn't text).
func tileOldText(path string) (string, bool) {
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > tileDiffMax {
		return "", false
	}
	b, err := os.ReadFile(path)
	if err != nil || !isTextBytes(b) {
		return "", false
	}
	return string(b), true
}

func isTextBytes(b []byte) bool {
	for _, c := range b[:min(len(b), 8000)] {
		if c == 0 {
			return false
		}
	}
	return true
}

// --- the todo tool -----------------------------------------------------------------

// tilePlanItem is one item of the task list.
type tilePlanItem struct {
	Content    string `json:"content"`
	Status     string `json:"status"` // pending | in_progress | completed
	ActiveForm string `json:"activeForm,omitempty"`
}

func todoSpec() toolSpec {
	return toolSpec{Type: "function", Function: funcDef{
		Name: "todo",
		Description: "Your task list for this session, shown to the person as your plan. Use it for work with three or more steps. " +
			"Send the whole list each time: it replaces the one before. Keep exactly one item in_progress while you work, mark each completed as soon as it is done, " +
			"and add the steps you discover. Not for a quick question or a one-step change.",
		Parameters: obj([]string{"items"}, map[string]any{
			"items": map[string]any{"type": "array", "description": "the whole list, in order", "items": obj([]string{"content", "status"}, map[string]any{
				"content":    strProp("the step, imperative (\"Run the tests\")"),
				"status":     map[string]any{"type": "string", "enum": []string{"pending", "in_progress", "completed"}},
				"activeForm": strProp("the step as it is being done (\"Running the tests\"), shown while it is in progress"),
			})},
		}),
	}}
}

// parsePlan reads a todo call's items, in the shapes models write them.
func parsePlan(args map[string]any) ([]tilePlanItem, error) {
	raw, ok := args["items"]
	if !ok {
		raw = args["todos"] // what other agents call it
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, fmt.Errorf("items must be a list of {content, status}")
	}
	out := make([]tilePlanItem, 0, len(list))
	for i, x := range list {
		m, ok := x.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("item %d is not an object {content, status}", i+1)
		}
		it := tilePlanItem{Content: strings.TrimSpace(argStr(m, "content")), Status: strings.TrimSpace(argStr(m, "status")),
			ActiveForm: strings.TrimSpace(argStr(m, "activeForm"))}
		switch it.Status {
		case "pending", "in_progress", "completed":
		case "done", "complete":
			it.Status = "completed"
		case "in progress", "active", "doing":
			it.Status = "in_progress"
		case "", "todo":
			it.Status = "pending"
		default:
			return nil, fmt.Errorf("item %d: status %q is pending, in_progress or completed", i+1, it.Status)
		}
		if it.Content == "" {
			return nil, fmt.Errorf("item %d has no content", i+1)
		}
		out = append(out, it)
	}
	return out, nil
}

// planEntries is a task list as ACP plan entries (an item in progress is
// shown as it is being done).
func planEntries(items []tilePlanItem) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		c := it.Content
		if it.Status == "in_progress" && it.ActiveForm != "" {
			c = it.ActiveForm
		}
		out = append(out, map[string]any{"content": c, "priority": "medium", "status": it.Status})
	}
	return out
}

// runTodo stores the list (one per session) and says where it stands.
func (ag *Agent) runTodo(args map[string]any) (string, error) {
	items, err := parsePlan(args)
	if err != nil {
		return "", err
	}
	raw, _ := json.Marshal(items)
	if err := ag.db.putSetting(setTilePlan, string(raw)); err != nil {
		return "", err
	}
	done, now := 0, ""
	for _, it := range items {
		switch it.Status {
		case "completed":
			done++
		case "in_progress":
			if now == "" {
				now = it.Content
			}
		}
	}
	s := fmt.Sprintf("Plan saved: %d of %d done", done, len(items))
	if now != "" {
		s += "; now: " + now
	}
	return s + ".", nil
}

// tileExtraTools are more tools of a tile session's: a test's (none in a
// build) — how the loop is exercised without the tool environment.
var tileExtraTools []tileExtraTool

type tileExtraTool struct {
	spec   toolSpec
	writes bool // asks in "Ask before changes"
	run    func(ctx context.Context, args map[string]any) (string, error)
}

func tileExtra(name string) *tileExtraTool {
	for i := range tileExtraTools {
		if tileExtraTools[i].spec.Function.Name == name {
			return &tileExtraTools[i]
		}
	}
	return nil
}

// isTileTool: a tool tile mode adds (runTool dispatches it).
func isTileTool(name string) bool { return tileMode() && (name == "todo" || tileExtra(name) != nil) }

// tileToolSpecs is toolSpecs' last word in tile mode: ask_user with
// options, and the todo tool, at the top level. Outside tile mode specs
// are as they came.
func tileToolSpecs(depth int, specs []toolSpec) []toolSpec {
	if !tileMode() || depth > 0 {
		return specs
	}
	for i := range specs {
		if specs[i].Function.Name == "ask_user" {
			specs[i] = askUserSpec()
		}
	}
	specs = append(specs, todoSpec())
	for _, x := range tileExtraTools {
		specs = append(specs, x.spec)
	}
	return specs
}

// runTileTool runs a tool of tile mode's own.
func (ag *Agent) runTileTool(ctx context.Context, name string, args map[string]any) (string, error) {
	if name == "todo" {
		return ag.runTodo(args)
	}
	if x := tileExtra(name); x != nil {
		return x.run(ctx, args)
	}
	return "", fmt.Errorf("unknown tool %q", name)
}

// --- malformed calls ---------------------------------------------------------------

// tileAliases are argument names models use for another's.
var tileAliases = map[string][]string{"path": {"file_path", "filePath", "file", "filename"}, "command": {"cmd", "script"},
	"old_string": {"oldString", "old"}, "new_string": {"newString", "new"}, "content": {"contents", "text"}}

// tileCallArgs decodes a call's arguments against its tool's schema: the
// injected summary taken out, the cheap repairs made (a JSON object sent
// as a string, a number or a flag written as a string, a list sent as one
// value, an alias of an argument's name); bad is the error the model is
// answered with when a call can't be made sense of.
func tileCallArgs(ts *turnState, tc toolCall) (args map[string]any, bad string) {
	name := tc.Function.Name
	var spec *funcDef
	for _, s := range runToolSpecs(ts.cfg, ts.run, ts.mcp) {
		if s.Function.Name == name {
			f := s.Function
			spec = &f
			break
		}
	}
	if spec == nil {
		var names []string
		for _, s := range runToolSpecs(ts.cfg, ts.run, ts.mcp) {
			names = append(names, s.Function.Name)
		}
		sort.Strings(names)
		return nil, fmt.Sprintf("there is no tool %q — the tools you have: %s", name, strings.Join(names, ", "))
	}
	args, err := lenientArgs(tc.Function.Arguments)
	if err != "" {
		return nil, fmt.Sprintf("the arguments of this %s call aren't a JSON object (%s): call it again with a JSON object of its parameters", name, err)
	}
	if !ts.own[name] {
		delete(args, summaryParam)
	}
	props, _ := spec.Parameters["properties"].(map[string]any)
	for want, alts := range tileAliases {
		if _, ok := props[want]; !ok {
			continue
		}
		for _, a := range alts {
			if _, has := args[want]; has {
				break
			}
			if _, known := props[a]; known {
				continue
			}
			if v, ok := args[a]; ok {
				args[want] = v
				delete(args, a)
			}
		}
	}
	for k, v := range args {
		p, _ := props[k].(map[string]any)
		if p == nil {
			continue
		}
		nv, ok := coerceArg(v, p)
		if !ok {
			return nil, fmt.Sprintf("%s: argument %q should be %s, not %s", name, k, schemaType(p), jsonKind(v))
		}
		args[k] = nv
	}
	var missing []string
	if req, ok := spec.Parameters["required"].([]string); ok {
		for _, r := range req {
			if _, has := args[r]; !has && r != summaryParam {
				missing = append(missing, r)
			}
		}
	} else if req, ok := spec.Parameters["required"].([]any); ok {
		for _, x := range req {
			if r, _ := x.(string); r != "" && r != summaryParam {
				if _, has := args[r]; !has {
					missing = append(missing, r)
				}
			}
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Sprintf("%s needs %s — call it again with %s", name, strings.Join(missing, ", "), pickWord(len(missing) == 1, "it", "them"))
	}
	return args, ""
}

func pickWord(one bool, a, b string) string {
	if one {
		return a
	}
	return b
}

// lenientArgs parses a call's argument text: an object, an object written
// as a JSON string, an object in a ``` fence; "" is {}.
func lenientArgs(raw string) (map[string]any, string) {
	t := strings.TrimSpace(raw)
	if t == "" || t == "null" {
		return map[string]any{}, ""
	}
	if strings.HasPrefix(t, "```") {
		t = strings.TrimPrefix(strings.TrimPrefix(t, "```json"), "```")
		t = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(t), "```"))
	}
	var v any
	if err := json.Unmarshal([]byte(t), &v); err != nil {
		return nil, err.Error()
	}
	if s, ok := v.(string); ok { // sent as a string holding the object
		if err := json.Unmarshal([]byte(s), &v); err != nil {
			return nil, "a string, not an object"
		}
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, "a " + jsonKind(v) + ", not an object"
	}
	return m, ""
}

// coerceArg makes v the type its schema says, where that is obvious.
func coerceArg(v any, p map[string]any) (any, bool) {
	typ, _ := p["type"].(string)
	switch typ {
	case "integer", "number":
		switch x := v.(type) {
		case float64:
			return x, true
		case string:
			if f, err := strconv.ParseFloat(strings.TrimSpace(x), 64); err == nil {
				return f, true
			}
		case bool:
		case nil:
			return nil, true
		}
		return v, false
	case "boolean":
		switch x := v.(type) {
		case bool:
			return x, true
		case string:
			switch strings.ToLower(strings.TrimSpace(x)) {
			case "true", "yes", "1":
				return true, true
			case "false", "no", "0", "":
				return false, true
			}
		case float64:
			return x != 0, true
		case nil:
			return false, true
		}
		return v, false
	case "string":
		switch x := v.(type) {
		case string:
			return x, true
		case float64:
			return strconv.FormatFloat(x, 'f', -1, 64), true
		case bool:
			return strconv.FormatBool(x), true
		case nil:
			return "", true
		}
		return v, false
	case "array":
		switch x := v.(type) {
		case []any:
			return x, true
		case string:
			var list []any
			if json.Unmarshal([]byte(x), &list) == nil {
				return list, true
			}
			return []any{x}, true
		case nil:
			return []any{}, true
		}
		return []any{v}, true
	case "object":
		switch x := v.(type) {
		case map[string]any:
			return x, true
		case string:
			var m map[string]any
			if json.Unmarshal([]byte(x), &m) == nil {
				return m, true
			}
		}
		return v, false
	}
	return v, true
}

func schemaType(p map[string]any) string {
	if t, _ := p["type"].(string); t != "" {
		return "a " + t
	}
	return "something else"
}

func jsonKind(v any) string {
	switch v.(type) {
	case string:
		return "string"
	case float64:
		return "number"
	case bool:
		return "boolean"
	case []any:
		return "list"
	case map[string]any:
		return "object"
	case nil:
		return "null"
	}
	return "value"
}

// --- seams for the other tile-mode work ------------------------------------------------

// tileToolOutput sends output a running tool just produced (a command's
// stdout and stderr, as it comes) to the person: a tool_call_update with
// _meta.terminal_output_delta, which xbind's client renders live
// (sdk/acp toolmeta.go). ctx is the tool's (runTool's): it names the call
// (toolCallOf) and its session. Nothing outside tile mode. The local
// commands call it as their output arrives (localOutputHook, tile_local.go).
func tileToolOutput(ctx context.Context, chunk string) {
	ss := tileSessOf(ctx)
	id := toolCallOf(ctx)
	if ss == nil || id == "" || chunk == "" {
		return
	}
	ss.tr.output(id, chunk)
}

// tileMCPWaitMax is the longest an MCP tool may ask to wait (its
// wait_seconds: xbind's door builds and deploys that way).
const tileMCPWaitMax = 600

// tileToolTimeout is a call's time limit: the config's — but in tile mode
// an MCP tool that asks to wait (wait_seconds) gets that long and 15 s
// more, at most tileMCPWaitMax and 15 s. Outside tile mode the config's.
func tileToolTimeout(cfg Config, name string, args map[string]any) int {
	if !tileMode() || !strings.HasPrefix(name, "mcp:") || cfg.ToolTimeout <= 0 {
		return cfg.ToolTimeout
	}
	w := min(toInt(args["wait_seconds"]), tileMCPWaitMax)
	return max(cfg.ToolTimeout, w+15)
}

// tileMCPInstructions is what each of a session's MCP servers answered
// initialize with as its instructions, by server name — the rules for its
// tools (xbind's "xbin" server: a few hundred to about 2,000 characters),
// which the system prompt carries under the server's name. nil: none known.
// TODO(merge): ta/mcp-stdio keeps a server's initialize answer; point this
// at it (expected: start or reuse each server's session, bounded by ctx,
// and return its instructions).
var tileMCPInstructions func(ctx context.Context, ag *Agent, servers []MCPServer) map[string]string

// tileMCPMax bounds one server's instructions in the prompt.
const tileMCPMax = 8 << 10

// tileMCPBlock is the system prompt's section of MCP servers'
// instructions ("" when none has any).
func tileMCPBlock(ctx context.Context, ag *Agent, servers []MCPServer) string {
	if tileMCPInstructions == nil || len(servers) == 0 {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	got := tileMCPInstructions(ctx, ag, servers)
	names := make([]string, 0, len(got))
	for n, text := range got {
		if strings.TrimSpace(text) != "" {
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		return ""
	}
	sort.Strings(names)
	var b strings.Builder
	b.WriteString("\n\n# MCP servers\nWhat each MCP server says of its tools (their names start with mcp_<server>_).")
	for _, n := range names {
		text := strings.TrimSpace(got[n])
		if len(text) > tileMCPMax {
			text = strings.ToValidUTF8(text[:tileMCPMax], "") + "…"
		}
		fmt.Fprintf(&b, "\n\n## %s\n%s", n, text)
	}
	return b.String()
}

// tileMCPServers turns the client's mcpServers (session/new and
// session/load: stdio {name, command, args, env} and http {type:"http",
// name, url, headers}) into the engine's MCP servers. Until the stdio
// transport is in, an http server works and a stdio one is logged as not
// available.
// TODO(merge): ta/mcp-stdio adds the stdio transport and a constructor
// from such a spec — expected `mcpServerFromSpec(raw json.RawMessage)
// (MCPServer, error)`; this body becomes a loop over it.
func tileMCPServers(raw []json.RawMessage) []MCPServer {
	var out []MCPServer
	for _, r := range raw {
		var s struct {
			Type, Name, URL, Command string
			Headers                  []struct{ Name, Value string }
		}
		if json.Unmarshal(r, &s) != nil || s.Name == "" {
			continue
		}
		if s.Type != "http" || s.URL == "" {
			logf("tile: MCP server %q (stdio: %s) is not available in this build", s.Name, s.Command)
			continue
		}
		h := map[string]string{}
		for _, kv := range s.Headers {
			h[kv.Name] = kv.Value
		}
		out = append(out, MCPServer{Name: s.Name, URL: s.URL, Headers: h})
	}
	return out
}
