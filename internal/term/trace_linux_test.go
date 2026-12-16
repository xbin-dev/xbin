//go:build linux && integration

// Run with: go test -tags=integration -run '^TestXbinAgentTraceIsolated' ./internal/term/
// Needs user namespaces and an unpacked rootfs (XBIN_TEST_ROOTFS, or the
// repo's .rootfs); skips otherwise, as home_linux_test.go, whose rig it uses.
package term

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/tracewire"
	"github.com/xbin-dev/xbin/internal/xbinagent"
)

// covers D354, D78 — an ended xbin Agent session's trace in a real
// sandbox: its program started again in the session's sandbox, with the
// person's home as the session had it (the conversation found under its
// $HOME), no model, network none; a reader that holds no layer of the
// tile's (a session opened meanwhile gets the tile's own), and is gone
// once idle.
func TestXbinAgentTraceIsolated(t *testing.T) {
	h := newHomeLive(t)
	fake, bx, bins := homeBins(t)
	h.m.BxPath = bx
	h.m.ExtraBinds = []sandbox.Bind{{Src: bins, Dst: bins, RO: true}}
	golden := filepath.Join(bins, "trace-golden.json") // readable in the sandbox, beside the program
	b, err := os.ReadFile(traceGolden(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(golden, b, 0o644); err != nil {
		t.Fatal(err)
	}
	h.m.LLM = newFakeLLM()
	h.m.LLMDoor = func() string { return filepath.Join(t.TempDir(), "llm.sock") } // network none: the connector through its door (nothing listens: the fake makes no call)
	h.m.Env = func() []string { return []string{"XBIN_URL=http://127.0.0.1:1"} }
	h.m.XbinProgram = xbinagent.New(xbinagent.Options{StandIn: []string{fake, "--trace=" + golden}})
	defer func(d time.Duration) { traceIdle = d }(traceIdle)
	traceIdle = 500 * time.Millisecond
	alice := h.who["alice"]
	info, code, err := h.m.OpenAgentWith(alice, AgentOpen{Cwd: "apps/alice", Provider: "xbin", Net: "none"})
	if err != nil || code != 200 {
		t.Fatalf("open: %d %v", code, err)
	}
	for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(homeAgentPollStep) {
		if row, ok := h.m.Info(info.ID); ok && row.Status == "idle" {
			break
		}
		if time.Now().After(deadline) {
			log, _ := h.m.AgentLog(info.ID)
			t.Fatalf("never idle: %s", log)
		}
	}
	agentSay(t, h.m, info.ID, "hello")
	h.endAgent(t, info.ID)
	hist := h.m.ListHistory(HistoryOf(alice), "apps/alice", nil)
	if len(hist) != 1 || hist[0].ACPSessionID == "" {
		t.Fatalf("history: %+v", hist)
	}
	state := filepath.Join(HomeDir(h.root, "alice"), ".local", "state", "xbin-agent")
	if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, hist[0].ACPSessionID+".db"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	src, terr := h.m.HistoryTrace(alice, HistoryOf(alice), hist[0].ID)
	if terr != nil {
		t.Fatalf("source: %v", terr)
	}
	head, terr := readTrace(t, src, "head", "")
	if terr != nil || head["title"] != "trace mode: trace, llm: false" {
		t.Fatalf("head: %v %v", terr, head)
	}
	if c, terr := readTrace(t, src, "call", `{"n":12}`); terr != nil || c["n"] != float64(12) {
		t.Fatalf("call: %v %v", terr, c)
	}
	h.m.mu.Lock()
	held := len(h.m.envHeld)
	h.m.mu.Unlock()
	if liveReaders(h.m) != 1 || held != 0 {
		t.Fatalf("%d readers, %d layers held: a reader holds none", liveReaders(h.m), held)
	}
	waitFor(t, "the idle reader to end", func() bool { return liveReaders(h.m) == 0 })
	if _, terr := h.m.HistoryTrace(h.who["root"], HistoryOf(h.who["root"]), hist[0].ID); terr == nil || terr.Code != tracewire.NotFound {
		t.Fatalf("an admin: %v", terr)
	}
}
