package acptest

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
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
// server.
func (f *fake) mcpTurn(text string) {
	rest := strings.TrimSpace(strings.TrimPrefix(text, "mcp"))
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
	for i, s := range servers {
		if tool == "" {
			f.say(mcpClient(s, tool, json.RawMessage(args)))
			continue
		}
		// a named tool's call is a tool call of the agent's, as Claude Code
		// shows one (title mcp__<server>__<tool>, its arguments, the
		// server's answer as the call's content) — then the line said
		id := fmt.Sprintf("mcp-%d", i)
		var raw any
		_ = json.Unmarshal([]byte(args), &raw)
		f.update(map[string]any{"sessionUpdate": acp.UpToolCall, "toolCallId": id, "title": "mcp__" + s.Name + "__" + tool, "kind": "other", "status": "in_progress", "rawInput": raw})
		said := mcpClient(s, tool, json.RawMessage(args))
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

// mcpClient runs one server through a client's first calls and says what
// they answered: "mcp <name>: server=<its name> protocol=<rev>
// tools=<a,b> instructions=<n> | <tool>: [error ]<text>".
func mcpClient(s acp.MCPServer, tool string, args json.RawMessage) string {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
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
	var res struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := c.CallCtx(ctx, "tools/call", map[string]any{"name": tool, "arguments": args}, &res); err != nil {
		return said + " | " + tool + ": rpc error: " + err.Error()
	}
	text := ""
	if len(res.Content) > 0 {
		text = res.Content[0].Text
	}
	if len(text) > 1200 {
		text = text[:1200]
	}
	if res.IsError {
		text = "error " + text
	}
	return said + " | " + tool + ": " + text
}
