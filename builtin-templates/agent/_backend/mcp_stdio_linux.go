package main

import "syscall"

// mcpStdioSysProcAttr: a stdio MCP server leads a process group of its own
// (it is stopped with its group) and gets SIGKILL if this process dies
// (mcp_stdio.go).
func mcpStdioSysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
}
