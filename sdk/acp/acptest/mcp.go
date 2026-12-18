package acptest

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// mcpServersOf is session/new's (or session/load's) mcpServers as the
// stdio servers they are; an entry of another shape is skipped.
func mcpServersOf(list []any) []acp.MCPServer {
	var out []acp.MCPServer
	for _, e := range list {
		raw, err := json.Marshal(e)
		if err != nil {
			continue
		}
		var s acp.MCPServer
		if json.Unmarshal(raw, &s) == nil && s.Command != "" {
			out = append(out, s)
		}
	}
	return out
}

// mcpTurn is the mcp… script: the agent as the MCP client of each server
// the session was given — started as the agent starts a stdio server
// (its command and args, exactly its env), then initialize,
// notifications/initialized, tools/list and, when the prompt names a tool
// ("mcp <tool> <json arguments>"), tools/call — said as one chunk a
// server. "mcp-cancel <ms> <tool> <json>" cancels the call that many
// milliseconds after sending it (MCP's notifications/cancelled) and says
// whether an answer came anyway.
func (f *fake) mcpTurn(text string) {
	var cancelAfter time.Duration
	line, _, _ := strings.Cut(text, "\n") // the script is the prompt's first line (a scheduled job's run adds its own after it)
	rest := strings.TrimSpace(strings.TrimPrefix(line, "mcp"))
	if r, ok := strings.CutPrefix(rest, "-cancel "); ok {
		ms, more, _ := strings.Cut(strings.TrimSpace(r), " ")
		n, err := strconv.Atoi(ms)
		if err != nil || n < 0 {
			f.say("mcp-cancel: want mcp-cancel <ms> <tool> <json>")
			return
		}
		cancelAfter, rest = time.Duration(n)*time.Millisecond, strings.TrimSpace(more)
		if cancelAfter == 0 {
			cancelAfter = time.Millisecond
		}
	}
	tool, args, _ := strings.Cut(rest, " ")
	if strings.TrimSpace(args) == "" {
		args = "{}"
	}
	f.mu.Lock()
	servers := f.mcpServers
	f.mu.Unlock()
	if len(servers) == 0 {
		f.say("mcp: no servers")
		return
	}
	if tool == mcpInstructions { // mcp-instructions: what each server's instructions say
		for _, s := range servers {
			f.say(mcpClient(s, tool, nil, 0))
		}
		return
	}
	for i, s := range servers {
		if tool == "" {
			f.say(mcpClient(s, tool, json.RawMessage(args), cancelAfter))
			continue
		}
		// a named tool's call is a tool call of the agent's, as Claude Code
		// shows one (title mcp__<server>__<tool>, its arguments, the
		// server's answer as the call's content) — then the line said
		id := fmt.Sprintf("mcp-%d", i)
		var raw any
		_ = json.Unmarshal([]byte(args), &raw)
		f.update(map[string]any{"sessionUpdate": acp.UpToolCall, "toolCallId": id, "title": "mcp__" + s.Name + "__" + tool, "kind": "other", "status": "in_progress", "rawInput": raw})
		said := mcpClient(s, tool, json.RawMessage(args), cancelAfter)
		answer, status := said, "completed"
		if _, a, ok := strings.Cut(said, " | "+tool+": "); ok {
			answer = a
		}
		if strings.HasPrefix(answer, "error ") || strings.HasPrefix(answer, "rpc error") {
			status = "failed"
		}
		f.update(map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": id, "status": status,
			"content": []map[string]any{{"type": "content", "content": acp.ContentBlock{Type: "text", Text: answer}}}})
		f.say(said)
	}
}

// mcpTextMax is how much of a tool's text the script says.
const mcpTextMax = 4000

// mcpInstructions is the mcp-instructions script's "tool": no call, the
// server's instructions said instead.
const mcpInstructions = "-instructions"

// mcpClient runs one server through a client's first calls and says what
// they answered: "mcp <name>: server=<its name> protocol=<rev>
// tools=<a,b> instructions=<n> | <tool>: [error ]<text>" (the text's first
// mcpTextMax bytes). With cancelAfter, the call is cancelled then: "|
// <tool>: cancelled (no answer)", or "answered after cancel: …".
func mcpClient(s acp.MCPServer, tool string, args json.RawMessage, cancelAfter time.Duration) string {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	cmd := exec.Command(s.Command, s.Args...)
	cmd.Env = []string{} // exactly its env, as Codex starts one (nil would be ours)
	for _, e := range s.Env {
		cmd.Env = append(cmd.Env, e.Name+"="+e.Value)
	}
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return "mcp " + s.Name + ": " + err.Error()
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return "mcp " + s.Name + ": " + err.Error()
	}
	if err := cmd.Start(); err != nil {
		return "mcp " + s.Name + ": start: " + err.Error()
	}
	defer func() {
		_ = in.Close()
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			_ = cmd.Process.Kill()
			<-done
		}
	}()
	c := acp.NewConn(out, in)
	go func() { _ = c.Serve() }()
	var init struct {
		ProtocolVersion string `json:"protocolVersion"`
		ServerInfo      struct {
			Name string `json:"name"`
		} `json:"serverInfo"`
		Instructions string `json:"instructions"`
	}
	if err := c.CallCtx(ctx, "initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{},
		"clientInfo": map[string]string{"name": "fakeacp", "version": "1"}}, &init); err != nil {
		return "mcp " + s.Name + ": initialize: " + err.Error()
	}
	_ = c.Notify("notifications/initialized", map[string]any{})
	var list struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	if err := c.CallCtx(ctx, "tools/list", map[string]any{}, &list); err != nil {
		return "mcp " + s.Name + ": tools/list: " + err.Error()
	}
	var names []string
	for _, t := range list.Tools {
		names = append(names, t.Name)
	}
	said := fmt.Sprintf("mcp %s: server=%s protocol=%s tools=%s instructions=%d", s.Name, init.ServerInfo.Name, init.ProtocolVersion,
		strings.Join(names, ","), len(init.Instructions))
	if tool == "" {
		return said
	}
	if tool == mcpInstructions {
		in := init.Instructions
		if len(in) > mcpTextMax {
			in = in[:mcpTextMax]
		}
		return "mcp " + s.Name + ": instructions: " + in
	}
	var res struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	prefix := ""
	if cancelAfter > 0 {
		id := json.RawMessage(`"cancel-me"`)
		answered := c.Expect(id)
		p, _ := json.Marshal(map[string]any{"name": tool, "arguments": args})
		if err := c.Send(&acp.Message{ID: id, Method: "tools/call", Params: p}); err != nil {
			return said + " | " + tool + ": send: " + err.Error()
		}
		time.Sleep(cancelAfter)
		_ = c.Notify("notifications/cancelled", map[string]any{"requestId": "cancel-me", "reason": "the script cancels it"})
		select {
		case m, ok := <-answered:
			if !ok || m == nil {
				return said + " | " + tool + ": cancelled (the server went away)"
			}
			if m.Error != nil {
				return said + " | " + tool + ": answered after cancel: rpc error: " + m.Error.Message
			}
			_ = json.Unmarshal(m.Result, &res)
			prefix = "answered after cancel: "
		case <-time.After(2 * time.Second):
			return said + " | " + tool + ": cancelled (no answer)"
		}
	} else if err := c.CallCtx(ctx, "tools/call", map[string]any{"name": tool, "arguments": args}, &res); err != nil {
		return said + " | " + tool + ": rpc error: " + err.Error()
	}
	text := ""
	if len(res.Content) > 0 {
		text = res.Content[0].Text
	}
	if len(text) > mcpTextMax {
		text = text[:mcpTextMax]
	}
	text = prefix + text
	if res.IsError {
		text = "error " + text
	}
	return said + " | " + tool + ": " + text
}
