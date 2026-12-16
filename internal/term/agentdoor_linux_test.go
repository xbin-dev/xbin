//go:build linux && integration

// Run with: go test -tags=integration -run '^TestAgentDoor' ./internal/term/
// Needs user namespaces and an unpacked rootfs (XBIN_TEST_ROOTFS, or the
// repo's .rootfs); skips otherwise, as home_linux_test.go, whose rig it uses.
package term

import (
	"os"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

// The door in a real sandbox, with no network at all: the agent's MCP
// server (the daemon's bx, bound in as the host is) reaches the host over
// the socket under the sandbox's own /tmp — nothing of it on the host's —
// and the daemon answers as the session it knows: alice's, on her tile,
// offline, with her session's terminal token as its principal.
func TestAgentDoorIsolated(t *testing.T) {
	h := newHomeLive(t)
	fake, bx, bins := homeBins(t)
	t.Setenv(agent.FakeEnv, fake)
	h.m.BxPath = bx
	h.m.ExtraBinds = []sandbox.Bind{{Src: bins, Dst: bins, RO: true}}
	h.m.AgentTools = doorTools(t)
	row := h.openAgent(t, h.who["alice"], AgentOpen{Cwd: "apps/alice"}) // net none
	if _, err := os.Stat("/tmp/xbin-door-" + row.ID); !os.IsNotExist(err) {
		t.Fatalf("the sandbox's door directory shows on the host: %v", err)
	}
	said := agentSay(t, h.m, row.ID, `mcp xbin_docs {"page":"index.md"}`)
	if !strings.Contains(said, "mcp xbin: server=xbin protocol=2025-06-18 tools=xbin_docs,whoami") || !strings.Contains(said, "| xbin_docs: index.md (lines 1–") {
		t.Fatalf("the agent's MCP client said: %q", said)
	}
	said = agentSay(t, h.m, row.ID, "mcp whoami")
	if want := "| whoami: id=" + row.ID + " tile=apps/alice person=alice provider=fake net=none"; !strings.Contains(said, want) {
		t.Fatalf("the session a tool sees: %q, want %q", said, want)
	}
	h.endAgent(t, row.ID)
}
