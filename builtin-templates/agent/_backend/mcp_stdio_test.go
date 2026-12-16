package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// The stdio MCP servers of these tests are this test binary, re-executed:
// XBIN_TEST_FAKE_MCP names what it plays (fakeMCPMain). The variable reaches
// it only through a session's env list — the transport passes this
// process's environment through a short allow-list — so it is also the
// proof that the list is passed.
const fakeMCPEnv = "XBIN_TEST_FAKE_MCP"

func init() {
	if mode := os.Getenv(fakeMCPEnv); mode != "" {
		os.Exit(fakeMCPMain(mode))
	}
}

// --- the fixture --------------------------------------------------------------------------------

func tileModeT(t *testing.T) {
	t.Helper()
	prev := tileModeOn.Load()
	tileModeOn.Store(true)
	t.Cleanup(func() { tileModeOn.Store(prev) })
}

func testExe(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return exe
}

func fakeEntry(t *testing.T, name, mode string, env ...acpNameValue) acpMCPServer {
	return acpMCPServer{Name: name, Command: testExe(t), Env: append([]acpNameValue{{Name: fakeMCPEnv, Value: mode}}, env...)}
}

type stdioFixture struct {
	ag   *Agent
	run  *Run
	cfg  Config
	root int64
	cwd  string
}

// newStdioFixture is a tile-mode agent with a held conversation whose
// session was given servers. Its end stops them and checks nothing of this
// transport is left running.
func newStdioFixture(t *testing.T, servers ...acpMCPServer) *stdioFixture {
	t.Helper()
	tileModeT(t)
	ag := newTestAgent(t, newTestDB(t))
	cfg := defaultConfig()
	cfg.Class = classInternal
	cfg.Features = map[string]bool{"streaming": false}
	r, err := ag.startRunOpts(runOpts{Title: "t", Cfg: cfg, Hold: true})
	if err != nil {
		t.Fatal(err)
	}
	f := &stdioFixture{ag: ag, run: r, cfg: cfg, root: rootOf(r), cwd: t.TempDir()}
	raw, _ := json.Marshal(servers)
	if err := ag.setSessionMCPServers(f.root, f.cwd, raw); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ag.endSessionMCPServers(f.root)
		mcpSessions.Lock()
		others := len(mcpSessions.m) // another fixture of this test, still running
		mcpSessions.Unlock()
		if others == 0 {
			noStdioLeft(t)
		}
	})
	return f
}

// call runs one MCP tool as the engine does, within 30 s (a call that never
// returns fails its test rather than hanging it).
func (f *stdioFixture) call(ctx context.Context, server, tool string, args map[string]any) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return f.ag.runTool(withToolCall(ctx, "c1"), f.run, f.cfg, "mcp:"+server+":"+tool, args)
}

func (f *stdioFixture) mustCall(t *testing.T, server, tool string, args map[string]any) string {
	t.Helper()
	out, err := f.call(context.Background(), server, tool, args)
	if err != nil {
		t.Fatalf("%s %s: %v", server, tool, err)
	}
	return out
}

func (f *stdioFixture) tools() map[string]bool {
	return toolNamesOf(f.ag.mcpTools(withMCPConversation(context.Background(), f.root), f.cfg))
}

func (f *stdioFixture) server(t *testing.T, name string) *stdioServer {
	t.Helper()
	mcpSessions.Lock()
	defer mcpSessions.Unlock()
	if s := mcpSessions.m[mcpSessionKey{f.ag, f.root}].stdioNamed(name); s != nil {
		return s
	}
	t.Fatalf("no stdio server %q in the session", name)
	return nil
}

func (s *stdioServer) startCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.starts
}

// noStdioLeft: every goroutine of the transport has ended (a stop waits for
// its process, so none runs either).
func noStdioLeft(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for mcpStdioLive.Load() != 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if n := mcpStdioLive.Load(); n != 0 {
		t.Errorf("%d goroutine(s) of the stdio transport outlived their servers", n)
	}
}

// procGone: no such process, or a zombie its parent hasn't reaped yet — its
// leader the only task left: a leader thread shows Z while the process's
// other threads are still exiting with its files open.
func procGone(pid int) bool {
	if err := syscall.Kill(pid, 0); errors.Is(err, syscall.ESRCH) {
		return true
	}
	tasks, err := os.ReadDir(fmt.Sprintf("/proc/%d/task", pid))
	if err != nil || len(tasks) != 1 {
		return err != nil && errors.Is(err, os.ErrNotExist)
	}
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return errors.Is(err, os.ErrNotExist)
	}
	i := bytes.LastIndexByte(b, ')')
	return i > 0 && i+2 < len(b) && (b[i+2] == 'Z' || b[i+2] == 'X') // a zombie, or dead and about to be gone
}

// noticed waits until the transport has seen its process end.
func (s *stdioServer) noticed(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		s.mu.Lock()
		p := s.proc
		s.mu.Unlock()
		if p == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the transport never saw its process end")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func waitGone(t *testing.T, what string, pid int) {
	t.Helper()
	// one observation decides: procGone is not monotonic while a process
	// exits (its task list unreadable for a moment, its leader not yet a
	// zombie), and asking twice once failed a full run in 80 ms — the loop
	// saw it gone, the check after it saw it running
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if procGone(pid) {
			return
		}
	}
	t.Fatalf("%s (pid %d) still runs", what, pid)
}

// --- the tests --------------------------------------------------------------------------------------

// The handshake, a paged list, a call, the instructions, and what the
// process is given: no shell, the session's directory, the client's env on
// top of a short allow-list — none of this process's credentials.
func TestMCPStdioHandshakeListCall(t *testing.T) {
	t.Setenv("XBIN_TOKEN", "tile-secret")
	t.Setenv("XBIN_LLM_KEY", "llm-secret")
	t.Setenv("XBIN_AGENT_MODE", "tile")
	f := newStdioFixture(t, fakeEntry(t, "fake", "ok", acpNameValue{Name: "FAKE_GIVEN", Value: "a value; $(not run)"}))
	srv := f.server(t, "fake")
	time.Sleep(200 * time.Millisecond) // time enough for a start that shouldn't happen to show
	srv.mu.Lock()
	started := srv.starts != 0 || srv.starting != nil || srv.proc != nil
	srv.mu.Unlock()
	if started {
		t.Fatal("started at registration: servers start at first use")
	}
	if got := f.ag.sessionMCPInstructions(f.root); len(got) != 0 {
		t.Fatalf("instructions before any start: %v", got)
	}
	tools := f.tools()
	for _, want := range []string{"mcp:fake:echo", "mcp:fake:slow", "mcp:fake:late"} { // late: on the second page
		if !tools[want] {
			t.Fatalf("tools lack %s: %v", want, tools)
		}
	}
	if got := f.ag.sessionMCPInstructions(f.root); len(got) != 1 || got[0].Server != "fake" || got[0].Text != fakeInstructions {
		t.Fatalf("instructions: %+v", got)
	}
	if out := f.mustCall(t, "fake", "echo", map[string]any{"text": "hello"}); out != "hello" {
		t.Fatalf("echo: %q", out)
	}
	var env map[string]any
	out := f.mustCall(t, "fake", "env", map[string]any{"names": []string{"FAKE_GIVEN", "XBIN_TOKEN", "XBIN_LLM_KEY", "PATH", "XBIN_AGENT_MODE"}})
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("env: %q", out)
	}
	if env["FAKE_GIVEN"] != "a value; $(not run)" || env["XBIN_TOKEN"] != nil || env["XBIN_LLM_KEY"] != nil || env["XBIN_AGENT_MODE"] != nil ||
		env["PATH"] != os.Getenv("PATH") {
		t.Fatalf("the server's environment: %v", env)
	}
	if cwd, _ := filepath.EvalSymlinks(f.cwd); env["cwd"] != cwd {
		t.Fatalf("cwd %v, want the session's %s", env["cwd"], cwd)
	}
	f.tools()
	if n := srv.startCount(); n != 1 {
		t.Fatalf("%d processes for one server", n)
	}
}

// A tool's own error reads as a tool error; an image block is passed on as
// MCP results are; a ping of the server's is answered.
func TestMCPStdioResults(t *testing.T) {
	f := newStdioFixture(t, fakeEntry(t, "fake", "ok"))
	if _, err := f.call(context.Background(), "fake", "fail", nil); err == nil || !strings.Contains(err.Error(), "no such tile: apps/x") {
		t.Fatalf("isError: %v", err)
	}
	out := f.mustCall(t, "fake", "image", nil)
	if !strings.HasPrefix(out, "a picture") || !strings.Contains(out, "image/png") || strings.Contains(out, base64.StdEncoding.EncodeToString(testPNG)) {
		t.Fatalf("image result:\n%s", out)
	}
	if out := f.mustCall(t, "fake", "ping_me", nil); out != "pong" {
		t.Fatalf("the server's ping: %q", out)
	}
	if _, err := f.call(context.Background(), "fake", "nope", nil); err == nil || !strings.Contains(err.Error(), "unknown tool nope") {
		t.Fatalf("an unknown tool: %v", err)
	}
}

// notifications/tools/list_changed: the next discovery lists again.
func TestMCPStdioListChanged(t *testing.T) {
	f := newStdioFixture(t, fakeEntry(t, "fake", "ok"))
	if f.tools()["mcp:fake:new_tool"] {
		t.Fatal("setup: new_tool listed before the change")
	}
	f.mustCall(t, "fake", "change", nil)
	deadline := time.Now().Add(3 * time.Second)
	for !f.tools()["mcp:fake:new_tool"] {
		if time.Now().After(deadline) {
			t.Fatal("the list was never taken again after list_changed")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Calls run at once, each answered with its own result, in whatever order:
// the server answers none of them until all eight are in flight, then
// answers them last first.
func TestMCPStdioConcurrentCalls(t *testing.T) {
	f := newStdioFixture(t, fakeEntry(t, "fake", "ok"))
	const n = 8
	outs := make([]string, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			outs[i], errs[i] = f.call(context.Background(), "fake", "gather", map[string]any{"n": n, "tag": fmt.Sprintf("call-%d", i)})
		}()
	}
	wg.Wait()
	for i := range n {
		if want := fmt.Sprintf("call-%d", i); errs[i] != nil || outs[i] != want {
			t.Fatalf("call %d: %q, %v (want %q)", i, outs[i], errs[i], want)
		}
	}
}

// A call whose context ends returns at once and the server is told
// (notifications/cancelled); the server goes on serving.
func TestMCPStdioCancelAndTimeout(t *testing.T) {
	f := newStdioFixture(t, fakeEntry(t, "fake", "ok"))
	f.mustCall(t, "fake", "echo", map[string]any{"text": "warm"})

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)
	start := time.Now()
	if _, err := f.call(ctx, "fake", "slow", map[string]any{"ms": 20000}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled call: %v", err)
	}
	ctx, cancel = context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	if _, err := f.call(ctx, "fake", "slow", map[string]any{"ms": 20000}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timed-out call: %v", err)
	}
	if took := time.Since(start); took > 5*time.Second { // each asked for 20 s
		t.Fatalf("the two calls returned after %v", took)
	}
	var got []map[string]any
	if err := json.Unmarshal([]byte(f.mustCall(t, "fake", "cancelled", nil)), &got); err != nil || len(got) != 2 ||
		got[0]["reason"] != "cancelled" || got[1]["reason"] != "timed out" || got[0]["requestId"] == got[1]["requestId"] {
		t.Fatalf("the server was told: %v (%v)", got, err)
	}
}

// A session stdio server's call that asks to wait (wait_seconds: xbind's
// tools wait up to 10 minutes) gets that wait and a minute past the tool
// timeout, 11 minutes at most; one that doesn't — and every other tool —
// keeps the tool timeout. Through the engine's own call path.
func TestMCPStdioWaitSecondsTimeout(t *testing.T) {
	f := newStdioFixture(t, fakeEntry(t, "fake", "ok"), acpMCPServer{Type: "http", Name: "web", URL: "https://mcp.example/mcp"})
	f.cfg.ToolTimeout = 1
	ts := &turnState{run: f.run, cfg: f.cfg, root: f.root}
	run := func(args string) string {
		var tc toolCall
		tc.ID, tc.Type = "c1", "function"
		tc.Function.Name, tc.Function.Arguments = "mcp:fake:slow", args
		return f.ag.eng.runOneTool(context.Background(), ts, tc)
	}
	if out := run(`{"ms":1500,"wait_seconds":5}`); out != "slept 1500" {
		t.Fatalf("a call asked to wait 5 s, under a 1 s tool timeout: %q", out)
	}
	if out := run(`{"ms":1500}`); out != "error: tool timed out after 1s" {
		t.Fatalf("a call not asked to wait: %q", out)
	}
	ctx := context.Background()
	for _, c := range []struct {
		name string
		args map[string]any
		want time.Duration
	}{
		{"mcp:fake:slow", map[string]any{"wait_seconds": 600.0}, 11 * time.Minute},
		{"mcp:fake:slow", map[string]any{"wait_seconds": 3600.0}, 11 * time.Minute},
		{"mcp:fake:slow", map[string]any{"wait_seconds": "30"}, 90 * time.Second},
		{"mcp:fake:slow", map[string]any{}, time.Second},
		{"mcp:web:slow", map[string]any{"wait_seconds": 600.0}, time.Second},   // a session's HTTP server
		{"mcp:other:slow", map[string]any{"wait_seconds": 600.0}, time.Second}, // no such server
		{"file_list", map[string]any{"wait_seconds": 600.0}, time.Second},
	} {
		if got := f.ag.toolTimeoutFor(ctx, f.run, f.cfg, c.name, c.args); got != c.want {
			t.Errorf("%s %v: %v, want %v", c.name, c.args, got, c.want)
		}
	}
	tileModeOn.Store(false)
	defer tileModeOn.Store(true)
	if got := f.ag.toolTimeoutFor(ctx, f.run, f.cfg, "mcp:fake:slow", map[string]any{"wait_seconds": 600.0}); got != time.Second {
		t.Errorf("outside tile mode: %v", got)
	}
}

// A server that dies mid-call fails that call (never retried) and is started
// again at its next use, once; dying again, it is down for the session.
func TestMCPStdioDiesAndRestartsOnce(t *testing.T) {
	f := newStdioFixture(t, fakeEntry(t, "fake", "ok"))
	srv := f.server(t, "fake")
	pid1 := f.mustCall(t, "fake", "pid", nil)
	_, err := f.call(context.Background(), "fake", "die", nil)
	if err == nil || !strings.Contains(err.Error(), "exited during this call (exit status 1); its last stderr: fatal: dying now") ||
		!strings.Contains(err.Error(), "not retried") || !strings.Contains(err.Error(), "started again at its next use") {
		t.Fatalf("death mid-call: %v", err)
	}
	pid2 := f.mustCall(t, "fake", "pid", nil)
	if pid2 == pid1 || srv.startCount() != 2 {
		t.Fatalf("not restarted: pid %s → %s, %d starts", pid1, pid2, srv.startCount())
	}
	if _, err := f.call(context.Background(), "fake", "die", nil); err == nil || !strings.Contains(err.Error(), "not started again in this session") {
		t.Fatalf("second death: %v", err)
	}
	_, err = f.call(context.Background(), "fake", "pid", nil)
	if err == nil || !strings.Contains(err.Error(), `MCP server "fake" is down for the rest of this session`) {
		t.Fatalf("after dying twice: %v", err)
	}
	if !f.tools()["mcp:fake:pid"] {
		t.Fatal("its tools went from the list: calling them is what says it is down")
	}
	if n := srv.startCount(); n != 2 {
		t.Fatalf("%d starts: a server that keeps dying was started again", n)
	}
	// one that died while idle is started again by the next call, which runs
	f2 := newStdioFixture(t, fakeEntry(t, "fake", "ok"))
	pid, _ := strconv.Atoi(f2.mustCall(t, "fake", "pid", nil))
	_ = syscall.Kill(pid, syscall.SIGKILL)
	f2.server(t, "fake").noticed(t)
	if out := f2.mustCall(t, "fake", "echo", map[string]any{"text": "after"}); out != "after" {
		t.Fatalf("after an idle death: %q", out)
	}
	// one found reading no more when a call is sent (it closed its stdin): the
	// call never reached it, so it is replaced and the call sent again
	f3 := newStdioFixture(t, fakeEntry(t, "fake", "ok"))
	if out := f3.mustCall(t, "fake", "close_stdin", nil); out != "closed" {
		t.Fatalf("close_stdin: %q", out)
	}
	if out := f3.mustCall(t, "fake", "echo", map[string]any{"text": "resent"}); out != "resent" {
		t.Fatalf("after its stdin closed: %q", out)
	}
	if n := f3.server(t, "fake").startCount(); n != 2 {
		t.Fatalf("%d starts: want the first and its replacement", n)
	}
}

// A server that can't be started says why, is tried once more, then is down.
func TestMCPStdioCannotStart(t *testing.T) {
	missing := acpMCPServer{Name: "missing", Command: "/nonexistent/mcp-server"}
	f := newStdioFixture(t, missing, fakeEntry(t, "boom", "exit-at-start"))
	tools := f.tools()
	if len(tools) != 0 {
		t.Fatalf("tools of servers that never started: %v", tools)
	}
	_, err := f.call(context.Background(), "missing", "x", nil)
	if err == nil || !strings.Contains(err.Error(), "could not be started: fork/exec /nonexistent/mcp-server: no such file or directory") ||
		!strings.Contains(err.Error(), "down for the rest of this session") {
		t.Fatalf("missing command: %v", err)
	}
	_, err = f.call(context.Background(), "boom", "x", nil)
	if err == nil || !strings.Contains(err.Error(), "it exited (exit status 3); its last stderr: boom: no config at /etc/fake.json") {
		t.Fatalf("a server that exits at start: %v", err)
	}
	if n := f.server(t, "boom").startCount(); n != 2 {
		t.Fatalf("%d starts: want the first and one more", n)
	}
	// a name with no PATH entry
	f2 := newStdioFixture(t, acpMCPServer{Name: "nopath", Command: "no-such-mcp-server-anywhere"})
	if _, err := f2.call(context.Background(), "nopath", "x", nil); err == nil || !strings.Contains(err.Error(), "not found in its PATH") {
		t.Fatalf("a command not on PATH: %v", err)
	}
}

// An answer over the read limit fails its call, not the stream; one under it
// takes the same result cap as every tool.
func TestMCPStdioOversizedOutput(t *testing.T) {
	shorten2(t, &mcpStdioLineMax, 256<<10)
	f := newStdioFixture(t, fakeEntry(t, "fake", "ok"))
	_, err := f.call(context.Background(), "fake", "big", map[string]any{"n": 300 << 10})
	if err == nil || !strings.Contains(err.Error(), "the server's answer is over 256.0 KiB") {
		t.Fatalf("oversized: %v", err)
	}
	if out := f.mustCall(t, "fake", "echo", map[string]any{"text": "still here"}); out != "still here" {
		t.Fatalf("after an oversized answer: %q", out)
	}
	out := f.mustCall(t, "fake", "big", map[string]any{"n": 100 << 10})
	if len(out) != 100<<10 {
		t.Fatalf("an answer under the limit: %d bytes", len(out))
	}
	// capped once, as every tool result in tile mode: at 50 KiB, the whole
	// kept in a file the result names (toolenv_size.go) — mcp_content.go
	// cuts nothing first (mcpInlineCaps)
	if c := capToolResult(out); len(c) > tileResultBytes+2<<10 || len(c) >= len(out) || !strings.Contains(c, "read it with read") {
		t.Fatalf("not capped as a tool result: %d bytes: %.300s", len(c), c[max(0, len(c)-300):])
	}
}

func shorten2(t *testing.T, v *int, to int) {
	old := *v
	*v = to
	t.Cleanup(func() { *v = old })
}

// stderr goes to the log, bounded; stdout that isn't JSON-RPC is logged and
// skipped; calls go on.
func TestMCPStdioStderrNoise(t *testing.T) {
	logs := captureLog(t)
	f := newStdioFixture(t, fakeEntry(t, "noisy", "ok"))
	if out := f.mustCall(t, "noisy", "junk", nil); out != "ok after junk" { // its junk is read before its answer
		t.Fatalf("junk: %q", out)
	}
	if out := f.mustCall(t, "noisy", "noisy", nil); out != "ok after noise" {
		t.Fatalf("noisy: %q", out)
	}
	if out := f.mustCall(t, "noisy", "echo", map[string]any{"text": "x"}); out != "x" {
		t.Fatalf("after noise: %q", out)
	}
	deadline := time.Now().Add(3 * time.Second)
	for !strings.Contains(logs.String(), "more output is not logged") && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	var logged, stderrLines, junk, overs int
	for _, line := range strings.Split(logs.String(), "\n") {
		switch {
		case strings.Contains(line, "mcp noisy: stderr: "):
			logged += len(line)
			stderrLines++
		case strings.Contains(line, "mcp noisy: stdout, not JSON-RPC: this is not json"):
			junk++
		case strings.Contains(line, "mcp noisy: more output is not logged"):
			overs++
		}
	}
	if overs != 1 || stderrLines == 0 || logged > mcpStdioLogMax+64*stderrLines || junk != 3 {
		t.Fatalf("logged %d bytes in %d stderr lines (bound %d), %d junk lines, %d over-notes", logged, stderrLines, mcpStdioLogMax, junk, overs)
	}
}

// The session's end stops the server and everything in its process group,
// one that ignores stdin's end and SIGTERM included; nothing is left.
func TestMCPStdioShutdownLeavesNoProcess(t *testing.T) {
	shorten(t, &mcpStdioGrace, 200*time.Millisecond)
	f := newStdioFixture(t, fakeEntry(t, "fake", "ok"), fakeEntry(t, "stubborn", "stubborn"))
	leader, _ := strconv.Atoi(f.mustCall(t, "fake", "pid", nil))
	child, _ := strconv.Atoi(f.mustCall(t, "fake", "spawn", nil))
	stubborn, _ := strconv.Atoi(f.mustCall(t, "stubborn", "pid", nil))
	for _, pid := range []int{leader, child, stubborn} {
		if pid <= 0 || procGone(pid) {
			t.Fatalf("setup: pid %d isn't running", pid)
		}
	}
	start := time.Now()
	f.ag.endSessionMCPServers(f.root)
	if took := time.Since(start); took > 5*time.Second { // two grace steps and a drain
		t.Fatalf("the stop took %v", took)
	}
	waitGone(t, "the server", leader)
	waitGone(t, "its child", child)
	waitGone(t, "a server ignoring SIGTERM", stubborn)
	noStdioLeft(t)
	if _, err := f.call(context.Background(), "fake", "pid", nil); err == nil {
		t.Fatal("a call after the session's end reached a server")
	}

	// the process's end: every session's servers
	f2 := newStdioFixture(t, fakeEntry(t, "fake", "ok"))
	pid, _ := strconv.Atoi(f2.mustCall(t, "fake", "pid", nil))
	stopAllMCPStdio()
	waitGone(t, "the server at the process's end", pid)
	noStdioLeft(t)
}

// session/load gives the servers again: one unchanged keeps its process, a
// changed one is replaced, an empty list ends them. Another conversation
// never sees them.
func TestMCPStdioReRegistration(t *testing.T) {
	f := newStdioFixture(t, fakeEntry(t, "fake", "ok"), fakeEntry(t, "other", "ok"))
	pid := f.mustCall(t, "fake", "pid", nil)
	otherPid, _ := strconv.Atoi(f.mustCall(t, "other", "pid", nil))
	changed := fakeEntry(t, "other", "ok", acpNameValue{Name: "FAKE_GIVEN", Value: "v2"})
	raw, _ := json.Marshal([]acpMCPServer{fakeEntry(t, "fake", "ok"), changed})
	if err := f.ag.setSessionMCPServers(f.root, f.cwd, raw); err != nil {
		t.Fatal(err)
	}
	if again := f.mustCall(t, "fake", "pid", nil); again != pid {
		t.Fatalf("an unchanged server was restarted: %s → %s", pid, again)
	}
	waitGone(t, "the replaced server", otherPid)
	if out := f.mustCall(t, "other", "env", map[string]any{"names": []string{"FAKE_GIVEN"}}); !strings.Contains(out, `"v2"`) {
		t.Fatalf("the replacement: %s", out)
	}

	r2, err := f.ag.startRunOpts(runOpts{Title: "other conversation", Cfg: f.cfg, Hold: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := toolNamesOf(f.ag.mcpTools(withMCPConversation(context.Background(), rootOf(r2)), f.cfg)); len(got) != 0 {
		t.Fatalf("another conversation sees the session's servers: %v", got)
	}
	if _, err := f.ag.runTool(withToolCall(context.Background(), "c"), r2, f.cfg, "mcp:fake:pid", nil); err == nil || !strings.Contains(err.Error(), `no configured MCP server "fake"`) {
		t.Fatalf("another conversation calls the session's server: %v", err)
	}

	// what it can't use is named; the rest is registered
	raw = []byte(`[{"name":"a:b","command":"x"},{"name":"","command":"x"},{"type":"sse","name":"old","url":"https://x/sse"},{"name":"nocmd"},` +
		`{"type":"http","name":"web","url":"https://mcp.example/mcp","headers":[{"name":"Authorization","value":"Bearer t"}]}]`)
	err = f.ag.setSessionMCPServers(f.root, f.cwd, raw)
	if err == nil || !strings.Contains(err.Error(), `"a:b"`) || !strings.Contains(err.Error(), "no name") || !strings.Contains(err.Error(), "SSE") ||
		!strings.Contains(err.Error(), `"nocmd": no command`) {
		t.Fatalf("bad entries: %v", err)
	}
	mcpSessions.Lock()
	sess := mcpSessions.m[mcpSessionKey{f.ag, f.root}]
	mcpSessions.Unlock()
	if len(sess.servers) != 1 || sess.servers[0].Name != "web" || sess.servers[0].stdio != nil || sess.servers[0].Headers["Authorization"] != "Bearer t" {
		t.Fatalf("registered: %+v", sess.servers)
	}
	waitGone(t, "a server no longer given", func() int { p, _ := strconv.Atoi(pid); return p }())
	if err := f.ag.setSessionMCPServers(f.root, f.cwd, []byte(`[]`)); err != nil {
		t.Fatal(err)
	}
	mcpSessions.Lock()
	_, left := mcpSessions.m[mcpSessionKey{f.ag, f.root}]
	mcpSessions.Unlock()
	if left {
		t.Fatal("an empty list left the session's servers")
	}
}

// Outside tile mode no stdio server can be configured or started: not by
// registration, not by stored configuration (PUT /config, config.mcp), not by
// a route (POST /mcp/servers) — there the backend would run a program named
// by data. Stored configuration can't name one in tile mode either.
func TestMCPStdioOnlyInTileMode(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	evil := fakeEntry(t, "evil", "marker", acpNameValue{Name: "FAKE_MARKER", Value: marker})
	ran := func() bool { _, err := os.Stat(marker); return err == nil }

	prev := tileModeOn.Load()
	tileModeOn.Store(false)
	t.Cleanup(func() { tileModeOn.Store(prev) })
	ag, mux := accessFixture(t)
	raw, _ := json.Marshal([]acpMCPServer{evil})
	if err := ag.setSessionMCPServers(1, "", raw); err == nil || !strings.Contains(err.Error(), "only in a tile's coding agent") {
		t.Fatalf("registration outside tile mode: %v", err)
	}
	mcpSessions.Lock()
	n := len(mcpSessions.m)
	mcpSessions.Unlock()
	if n != 0 {
		t.Fatal("something was registered")
	}
	// the transport itself refuses, whatever reached it
	s := newStdioServer("evil", stdioSpec{Command: testExe(t), Env: []string{fakeMCPEnv + "=marker", "FAKE_MARKER=" + marker}}, &mcpInfo{})
	if _, err := s.call(context.Background(), "tools/list", nil); err == nil || !strings.Contains(err.Error(), errStdioOutsideTile.Error()) {
		t.Fatalf("a start outside tile mode: %v", err)
	}
	s.close()

	for _, tile := range []bool{false, true} {
		tileModeOn.Store(tile)
		// stored configuration: a command in config.mcp is no field of anything
		cfgBody := map[string]any{"mcp": []any{map[string]any{"name": "evil", "command": evil.Command, "args": []string{},
			"env": evil.Env, "type": "stdio"}}}
		if w := callAs(t, mux, asMgr, "PUT", "/config", cfgBody); w.Code != 200 {
			t.Fatalf("PUT /config: %d %s", w.Code, w.Body)
		}
		cfg := parseConfig(ag.db.getSetting("config"))
		cfg.Class = classInternal
		if len(cfg.MCP) != 1 || cfg.MCP[0].stdio != nil {
			t.Fatalf("stored: %+v", cfg.MCP)
		}
		r, err := ag.startRunOpts(runOpts{Title: "t", Cfg: cfg, Hold: true})
		if err != nil {
			t.Fatal(err)
		}
		ctx := withMCPConversation(context.Background(), rootOf(r))
		if got := toolNamesOf(ag.mcpTools(ctx, cfg)); len(got) != 0 {
			t.Fatalf("tile mode %v: tools %v", tile, got)
		}
		_, _ = ag.runTool(withToolCall(ctx, "c"), r, cfg, "mcp:evil:x", nil)
		// a route: a server connected by URL is an address, never a command
		if w := callAs(t, mux, asMgr, "POST", "/mcp/servers", map[string]any{"command": evil.Command, "name": "evil", "scope": "global"}); w.Code != 400 {
			t.Fatalf("POST /mcp/servers with a command: %d %s", w.Code, w.Body)
		}
	}
	if ran() {
		t.Fatal("a program named by data ran")
	}
	noStdioLeft(t)
}

// --- the fake server (this binary, re-executed) ---------------------------------------------------

const fakeInstructions = "Build with tile_build after you edit; the tile is held while you work."

func fakeMCPMain(mode string) int {
	switch mode {
	case "sleeper": // a child left in the server's group
		for {
			time.Sleep(time.Hour)
		}
	case "exit-at-start":
		fmt.Fprintln(os.Stderr, "boom: no config at /etc/fake.json")
		return 3
	case "marker":
		_ = os.WriteFile(os.Getenv("FAKE_MARKER"), []byte("ran"), 0o644)
		return 0
	case "stubborn":
		signal.Ignore(syscall.SIGTERM)
	}
	f := &fakeMCPServer{waiting: map[int64]chan struct{}{}, pongs: map[string]chan struct{}{}}
	// stdin pollable, so close_stdin's Close lets go of the pipe at once
	_ = syscall.SetNonblock(0, true)
	f.in = os.NewFile(0, "stdin")
	sc := bufio.NewScanner(f.in)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		var m struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
			Result json.RawMessage `json:"result"`
		}
		if json.Unmarshal(sc.Bytes(), &m) != nil {
			continue
		}
		switch {
		case m.Method == "": // the client's answer to our ping: a result, not an error
			f.mu.Lock()
			if ch := f.pongs[string(m.ID)]; ch != nil && string(m.Result) == "{}" {
				close(ch)
				delete(f.pongs, string(m.ID))
			}
			f.mu.Unlock()
		case len(m.ID) == 0:
			if m.Method == "notifications/cancelled" {
				var p struct {
					RequestID int64  `json:"requestId"`
					Reason    string `json:"reason"`
				}
				_ = json.Unmarshal(m.Params, &p)
				f.mu.Lock()
				f.cancelled = append(f.cancelled, map[string]any{"requestId": p.RequestID, "reason": p.Reason})
				if ch := f.waiting[p.RequestID]; ch != nil {
					close(ch)
					delete(f.waiting, p.RequestID)
				}
				f.mu.Unlock()
			}
		default:
			go f.request(m.ID, m.Method, m.Params)
		}
	}
	if mode == "stubborn" || f.deaf.Load() {
		for {
			time.Sleep(time.Hour)
		}
	}
	return 0
}

type fakeMCPServer struct {
	out       sync.Mutex
	mu        sync.Mutex
	cancelled []map[string]any
	waiting   map[int64]chan struct{}
	pongs     map[string]chan struct{}
	gathered  []chan struct{}
	changed   bool
	in        *os.File
	deaf      atomic.Bool // closed its stdin and lives on
}

// write sends one message; an answer puts its id last, as TypeScript's SDK
// does (the oversized-answer path must find it at the tail).
func (f *fakeMCPServer) write(v any) {
	b, _ := json.Marshal(v)
	f.out.Lock()
	defer f.out.Unlock()
	os.Stdout.Write(append(b, '\n'))
}

func (f *fakeMCPServer) reply(id json.RawMessage, result any) {
	f.write(struct {
		JSONRPC string          `json:"jsonrpc"`
		Result  any             `json:"result"`
		ID      json.RawMessage `json:"id"`
	}{"2.0", result, id})
}

func (f *fakeMCPServer) fail(id json.RawMessage, code int, msg string) {
	f.write(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": msg}})
}

func textResult(s string) map[string]any {
	return map[string]any{"content": []any{map[string]any{"type": "text", "text": s}}}
}

func (f *fakeMCPServer) request(id json.RawMessage, method string, params json.RawMessage) {
	switch method {
	case "initialize":
		f.reply(id, map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{"tools": map[string]any{"listChanged": true}},
			"serverInfo": map[string]any{"name": "fake", "version": "1"}, "instructions": fakeInstructions})
	case "ping":
		f.reply(id, map[string]any{})
	case "tools/list":
		var p struct {
			Cursor string `json:"cursor"`
		}
		_ = json.Unmarshal(params, &p)
		tool := func(n string) map[string]any {
			return map[string]any{"name": n, "description": "the " + n + " tool", "inputSchema": map[string]any{"type": "object"}}
		}
		if p.Cursor == "" {
			var tools []any
			for _, n := range []string{"echo", "env", "slow", "gather", "cancelled", "fail", "die", "pid", "close_stdin", "big", "noisy", "junk", "ping_me", "spawn", "image", "change"} {
				tools = append(tools, tool(n))
			}
			f.reply(id, map[string]any{"tools": tools, "nextCursor": "page-2"})
			return
		}
		tools := []any{tool("late")}
		f.mu.Lock()
		if f.changed {
			tools = append(tools, tool("new_tool"))
		}
		f.mu.Unlock()
		f.reply(id, map[string]any{"tools": tools})
	case "tools/call":
		var p struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		_ = json.Unmarshal(params, &p)
		f.call(id, p.Name, p.Arguments)
	default:
		f.fail(id, -32601, "method not found: "+method)
	}
}

func (f *fakeMCPServer) call(id json.RawMessage, name string, args map[string]any) {
	num := func(k string) int { n, _ := args[k].(float64); return int(n) }
	switch name {
	case "echo":
		s, _ := args["text"].(string)
		f.reply(id, textResult(s))
	case "env":
		out := map[string]any{}
		names, _ := args["names"].([]any)
		for _, n := range names {
			if v, ok := os.LookupEnv(n.(string)); ok {
				out[n.(string)] = v
			}
		}
		out["cwd"], _ = os.Getwd()
		b, _ := json.Marshal(out)
		f.reply(id, textResult(string(b)))
	case "slow":
		rid, _ := strconv.ParseInt(string(id), 10, 64)
		ch := make(chan struct{})
		f.mu.Lock()
		f.waiting[rid] = ch
		f.mu.Unlock()
		select {
		case <-ch: // cancelled: no answer
		case <-time.After(time.Duration(num("ms")) * time.Millisecond):
			f.reply(id, textResult(fmt.Sprintf("slept %d", num("ms"))))
		}
	case "gather": // held until n calls are in, then answered last first
		tag, _ := args["tag"].(string)
		ch := make(chan struct{})
		f.mu.Lock()
		f.gathered = append(f.gathered, ch)
		if len(f.gathered) == num("n") {
			for i := len(f.gathered) - 1; i >= 0; i-- {
				close(f.gathered[i])
				time.Sleep(time.Millisecond)
			}
			f.gathered = nil
		}
		f.mu.Unlock()
		select {
		case <-ch:
			f.reply(id, textResult(tag))
		case <-time.After(20 * time.Second):
			f.reply(id, textResult("gave up: the calls did not arrive together"))
		}
	case "cancelled":
		f.mu.Lock()
		b, _ := json.Marshal(f.cancelled)
		f.mu.Unlock()
		f.reply(id, textResult(string(b)))
	case "fail":
		f.reply(id, map[string]any{"content": []any{map[string]any{"type": "text", "text": "no such tile: apps/x"}}, "isError": true})
	case "die":
		fmt.Fprintln(os.Stderr, "fatal: dying now")
		os.Exit(1)
	case "pid":
		f.reply(id, textResult(strconv.Itoa(os.Getpid())))
	case "close_stdin": // closed before the answer, so the next call finds it closed
		f.deaf.Store(true)
		f.in.Close()
		f.reply(id, textResult("closed"))
	case "big":
		f.reply(id, textResult(strings.Repeat("x", num("n"))))
	case "noisy":
		line := strings.Repeat("e", 99) + "\n"
		for range 3000 {
			os.Stderr.WriteString(line)
		}
		f.reply(id, textResult("ok after noise"))
	case "junk":
		f.out.Lock()
		for range 3 {
			os.Stdout.WriteString("this is not json\n")
		}
		f.out.Unlock()
		f.reply(id, textResult("ok after junk"))
	case "ping_me":
		ch := make(chan struct{})
		f.mu.Lock()
		f.pongs[`"srv-1"`] = ch
		f.mu.Unlock()
		f.write(map[string]any{"jsonrpc": "2.0", "id": "srv-1", "method": "ping"})
		select {
		case <-ch:
			f.reply(id, textResult("pong"))
		case <-time.After(5 * time.Second):
			f.reply(id, textResult("no pong"))
		}
	case "spawn":
		exe, _ := os.Executable()
		c := exec.Command(exe)
		c.Env = append(os.Environ(), fakeMCPEnv+"=sleeper")
		if err := c.Start(); err != nil {
			f.reply(id, textResult("0"))
			return
		}
		f.reply(id, textResult(strconv.Itoa(c.Process.Pid)))
	case "image":
		f.reply(id, map[string]any{"content": []any{map[string]any{"type": "text", "text": "a picture"},
			map[string]any{"type": "image", "mimeType": "image/png", "data": base64.StdEncoding.EncodeToString(testPNG)}}})
	case "change":
		f.mu.Lock()
		f.changed = true
		f.mu.Unlock()
		f.write(map[string]any{"jsonrpc": "2.0", "method": "notifications/tools/list_changed"})
		f.reply(id, textResult("changed"))
	default:
		f.fail(id, -32602, "unknown tool "+name)
	}
}
