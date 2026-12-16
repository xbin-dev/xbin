//go:build !linux

package main

import "syscall"

// mcpStdioSysProcAttr: a stdio MCP server leads a process group of its own
// (it is stopped with its group; mcp_stdio.go). Only Linux can also tie it
// to this process's death.
func mcpStdioSysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setpgid: true}
}
