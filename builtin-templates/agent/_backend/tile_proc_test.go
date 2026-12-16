package main

// tile_proc_test.go — xbin Agent as the process xbind runs (D342): this
// test binary re-executed with XBIN_AGENT_MODE=tile, its real stdio driven
// by sdk/acp's client. Stdout must carry nothing but frames; its idle
// resident size after a turn is logged; nothing of a session's outlives
// it in-process.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// tileMainIfAgent runs this test binary as a tile's coding agent when
// TestTileProcess re-executes it (TestMain calls it first).
func tileMainIfAgent() {
	if os.Getenv("XBIN_TILE_TEST_AGENT") != "1" {
		return
	}
	if err := detectWsMode(); err != nil || !tileMode() {
		os.Exit(3)
	}
	code := tileMain()
	if os.Getenv(wsModeEnv) != "" {
		code = 4 // a command the agent ran would have inherited the mode
	}
	os.Exit(code)
}

// lockedBuf is a buffer two goroutines write.
type lockedBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func TestTileProcess(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("reads /proc")
	}
	tileTest(t) // (the fake model's client side only: the agent is another process)
	f := newTileFakeModel(t, func(r *tileReq) tileReply {
		if r.lastTool() != "" {
			return tileReply{Text: "Planned it."}
		}
		return tileReply{Think: "A plan.", Text: "On it.", Calls: []tileFakeCall{fcall("c1", "todo", map[string]any{"summary": "Plan",
			"items": []map[string]any{{"content": "One", "status": "in_progress"}}})}}
	})
	home := t.TempDir()
	var stdout, stderr lockedBuf
	var cmd *exec.Cmd
	spawn := func(_ context.Context, cfg acp.Config) (*acp.Process, error) {
		cmd = exec.Command(os.Args[0], "-test.run=^$")
		cmd.Env = []string{"XBIN_TILE_TEST_AGENT=1", "XBIN_AGENT_MODE=tile", "HOME=" + home, "PATH=" + os.Getenv("PATH"),
			"XBIN_LLM_URL=" + f.url(), "XBIN_LLM_KEY=" + f.key, "XBIN_COMPONENT=apps/demo", "XBIN_TOKEN=tok"}
		cmd.Stderr = &stderr
		in, err := cmd.StdinPipe()
		if err != nil {
			return nil, err
		}
		out, err := cmd.StdoutPipe()
		if err != nil {
			return nil, err
		}
		if err := cmd.Start(); err != nil {
			return nil, err
		}
		return &acp.Process{Stdin: in, Stdout: io.TeeReader(out, &stdout), Kill: func() { _ = in.Close() }}, nil
	}
	var logs lockedBuf
	c := acp.New()
	evDone := make(chan struct{})
	ended := make(chan struct{}, 4)
	go func() {
		defer close(evDone)
		for e := range c.Events() {
			if e.Type == acp.EvTurnEnd {
				ended <- struct{}{}
			}
		}
	}()
	err := c.Start(context.Background(), acp.Config{Provider: acp.Provider{ID: "xbin"}, Cwd: t.TempDir(), Spawn: spawn,
		Perms: acp.NewPermissions(), Log: func(s string) { _, _ = logs.Write([]byte(s + "\n")) }})
	if err != nil {
		t.Fatalf("start: %v\nstderr:\n%s", err, stderr.String())
	}
	t0 := time.Now()
	if err := c.Send(context.Background(), "plan something"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ended:
	case <-time.After(20 * time.Second):
		t.Fatalf("no turn end\nstderr:\n%s", stderr.String())
	}
	t.Logf("first turn (a model call, a tool, a model call) in %v", time.Since(t0).Round(time.Millisecond))
	// idle: the title is made in the background, then nothing runs
	tileWait(t, "the title call", func() bool { return len(f.calls("title")) == 1 })
	time.Sleep(1500 * time.Millisecond)
	if rss := procRSS(cmd.Process.Pid); rss > 0 {
		t.Logf("idle resident size after one turn: %d KiB (%.1f MiB)", rss, float64(rss)/1024)
		if rss > 160*1024 {
			t.Errorf("idle at %d KiB: far above the workspace agent's 57–63 MiB", rss)
		}
	}
	_ = c.Close()
	<-evDone
	if err := cmd.Wait(); err != nil {
		t.Fatalf("the agent exited with %v\nstderr:\n%s", err, stderr.String())
	}
	// stdout: frames, one per line, and nothing else
	sc := bufio.NewScanner(strings.NewReader(stdout.String()))
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	lines := 0
	for sc.Scan() {
		lines++
		var m struct {
			JSONRPC string `json:"jsonrpc"`
		}
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil || m.JSONRPC != "2.0" {
			t.Fatalf("stdout line %d is not a JSON-RPC frame: %.200s", lines, sc.Text())
		}
	}
	if lines < 10 || strings.Contains(logs.String(), "not a JSON-RPC frame") {
		t.Fatalf("%d frames; client log:\n%s", lines, logs.String())
	}
	if strings.Contains(stderr.String(), f.key) {
		t.Fatal("the session's key was logged")
	}
}

// procRSS is a process's resident size in KiB (0 when unread).
func procRSS(pid int) int {
	raw, err := os.ReadFile("/proc/" + itoa(int64(pid)) + "/status")
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if v, ok := strings.CutPrefix(line, "VmRSS:"); ok {
			return toInt(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(v), "kB")))
		}
	}
	return 0
}

// TestTileNoLeftovers: once its client is gone, nothing of the agent's
// runs on in the process — no engine, no writer, no handler, no timer.
func TestTileNoLeftovers(t *testing.T) {
	tileTest(t)
	f := newTileFakeModel(t, func(r *tileReq) tileReply {
		if r.lastTool() != "" {
			return tileReply{Text: "done"}
		}
		return tileReply{Calls: []tileFakeCall{fcall("c1", "memory_set", map[string]any{"key": "k", "value": "v", "summary": "Keep"})}}
	})
	http.DefaultTransport.(*http.Transport).CloseIdleConnections()
	time.Sleep(50 * time.Millisecond)
	base := runtime.NumGoroutine()
	h, err := startTile(t, tileTestEnv(t, f), t.TempDir(), tileStart{})
	if err != nil {
		t.Fatal(err)
	}
	h.prompt("go")
	tileWait(t, "the title call", func() bool { return len(f.calls("title")) == 1 })
	h.close()
	http.DefaultTransport.(*http.Transport).CloseIdleConnections()
	goroutinesSettle(t, base+1)
}
