package main

import (
	"slices"
	"strings"
)

// coder.go — the keyword a coding CLI's turn is driven with, for the LLM
// connector's live runs (D226: real OpenCode and Codex, pointed at xbind's
// connector with this fake as its upstream). The agent template's keywords
// call the template's own tools; a coding CLI offers its own, so this one
// picks from what the request offers:
//
//	shell echo   the request's shell tool, running `echo connector-tool-ok`
//	             — OpenCode's bash {command, description}, Codex's shell
//	             {command: ["bash", "-lc", …]} or exec_command {cmd} — then
//	             "Shell said: <its output's first line>"; "No shell tool
//	             offered." when the request has none of them
//	xbin docs    xbind's xbin_docs tool from the door's MCP server (D343),
//	             as the request names it (mcp__xbin__xbin_docs, xbin_xbin_docs,
//	             mcp_xbin_xbin_docs_<hash>, …: any name holding xbin_docs), with {query "deployment
//	             rollback"} — or, where the request offers OpenCode's Code
//	             Mode tool execute instead (OpenCode 2.x keeps MCP tools behind
//	             it), execute with a program calling tools["xbin"].xbin_docs —
//	             then "Docs said: <its output's first line>" (past Codex's
//	             "Wall time: …" header on an MCP tool's output); "No xbin_docs
//	             tool offered: <the request's tools>" without either

// shellMarker is what the scripted command prints.
const shellMarker = "connector-tool-ok"

// coderScript answers the coding-CLI keyword; false for any other turn.
func coderScript(conv []turn, tools []string) (plan, bool) {
	last, lastUser := conv[len(conv)-1], ""
	for i := len(conv) - 1; i >= 0; i-- {
		if conv[i].Role == "user" {
			lastUser = strings.ToLower(conv[i].Text)
			break
		}
	}
	if strings.Contains(lastUser, "xbin docs") {
		return docsScript(last, tools), true
	}
	if !strings.Contains(lastUser, "shell echo") {
		return plan{}, false
	}
	if last.Role == "tool" {
		line := strings.TrimSpace(last.Text)
		if i := strings.Index(line, shellMarker); i >= 0 { // a CLI may wrap the output (JSON, a header)
			line = shellMarker
		} else if first, _, ok := strings.Cut(line, "\n"); ok {
			line = first
		}
		return plan{Text: "Shell said: " + line}, true
	}
	cmd := "echo " + shellMarker
	switch {
	case slices.Contains(tools, "bash"):
		return plan{Calls: []call{{"bash", map[string]any{"command": cmd, "description": "Print a marker"}}}}, true
	case slices.Contains(tools, "exec_command"):
		return plan{Calls: []call{{"exec_command", map[string]any{"cmd": cmd}}}}, true
	case slices.Contains(tools, "shell"):
		return plan{Calls: []call{{"shell", map[string]any{"command": []string{"bash", "-lc", cmd}}}}}, true
	case slices.Contains(tools, "local_shell"):
		return plan{Calls: []call{{"local_shell", map[string]any{"command": []string{"bash", "-lc", cmd}}}}}, true
	}
	return plan{Text: "No shell tool offered."}, true
}

// docsScript is the "xbin docs" turn: the door's xbin_docs, then its first
// line read back.
func docsScript(last turn, tools []string) plan {
	if last.Role == "tool" {
		return plan{Text: "Docs said: " + toolFirstLine(last.Text)}
	}
	for _, t := range tools {
		if strings.Contains(t, "xbin_docs") { // the agent template's wire name carries a hash after it (mcp_xbin_xbin_docs_1a2b3c4d)
			return plan{Calls: []call{{t, map[string]any{"query": "deployment rollback"}}}}
		}
	}
	for _, t := range tools {
		if strings.HasSuffix(t, "xbin_docs") {
			return plan{Calls: []call{{t, map[string]any{"query": "deployment rollback"}}}}
		}
	}
	if slices.Contains(tools, "execute") {
		return plan{Calls: []call{{"execute", map[string]any{"code": `return await tools["xbin"]["xbin_docs"]({query: "deployment rollback"})`}}}}
	}
	return plan{Text: "No xbin_docs tool offered: " + strings.Join(tools, ",")}
}

// toolFirstLine is the first line of what a tool returned, past the header
// Codex puts on an MCP tool's output ("Wall time: 0.02 seconds\nOutput:…").
func toolFirstLine(text string) string {
	text = strings.TrimSpace(text)
	if first, rest, ok := strings.Cut(text, "\n"); ok && strings.HasPrefix(first, "Wall time:") {
		if out, ok := strings.CutPrefix(strings.TrimLeft(rest, "\n"), "Output:"); ok {
			text = strings.TrimSpace(out)
		}
	}
	line, _, _ := strings.Cut(text, "\n")
	return line
}
