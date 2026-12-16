//go:build linux && integration

// Run with: go test -tags=integration -run '^TestXbinAgentIn' ./internal/term/
// Needs user namespaces and an unpacked rootfs (XBIN_TEST_ROOTFS, or the
// repo's .rootfs from `make rootfs`); skips otherwise.
package term

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/xbinagent"
)

// covers D342 — xbin Agent's program in a confined sandbox: xbind's own
// static file, bound read-only beside bx and started alone in argv, runs
// whatever base image the sandbox's root is. The test rootfs (the repo's
// .rootfs, XBIN_TEST_ROOTFS) is an image of its own — on this box an older
// base than the current one (its /etc/xbin-base-version is logged) — and
// carries no xbin Agent at all: what runs is the file xbind binds. A
// session in the confined sandbox opens working without asking (auto,
// D312), runs on the workspace's connector (its environment's four
// variables) and takes prompts.
// The program here is the scripted ACP agent built static, standing in for
// the workspace agent's release build (TestXbinAgentRealBinary, test/isolated,
// runs that one).
func TestXbinAgentInASandboxOnItsOwnBase(t *testing.T) { xbinInSandbox(t, false) }

// The same in a VM sandbox: the guest mounts the binds its jail is given,
// the program's among them, at the same path.
func TestXbinAgentInAVMSandbox(t *testing.T) { xbinInSandbox(t, true) }

func xbinInSandbox(t *testing.T, inVM bool) {
	r := newSwapRig(t)
	if inVM {
		r.m.VM = swapVM(t, r.root, r.m.Rootfs)
	}
	fake, bx, _ := homeBins(t)
	if v, err := os.ReadFile(filepath.Join(r.m.Rootfs, "etc", "xbin-base-version")); err == nil {
		t.Logf("the sandbox's base image: %s (%s)", strings.TrimSpace(string(v)), r.m.Rootfs)
	}
	for _, p := range []string{"opt/xbin/bin/xbin-agent", "usr/local/bin/xbin-agent", "opt/xbin/agent"} {
		if _, err := os.Lstat(filepath.Join(r.m.Rootfs, p)); err == nil {
			t.Fatalf("the image carries %s: the test proves nothing about a bound program", p)
		}
	}
	r.m.BxPath = bx
	llm := newFakeLLM()
	r.m.LLM = llm
	r.m.Env = func() []string { return []string{"XBIN_URL=http://127.0.0.1:1"} }
	r.m.XbinProgram = xbinagent.New(xbinagent.Options{StandIn: []string{fake}})
	agent.SetConfined(true) // isolation on: the catalog as it is in a confined sandbox (boot does it)
	t.Cleanup(func() { agent.SetConfined(false) })
	var cfgs []agent.Config
	onAgentConfig = func(c agent.Config) { cfgs = append(cfgs, c) }
	t.Cleanup(func() { onAgentConfig = nil })

	info, code, err := r.m.OpenAgentWith(r.who["admin"], AgentOpen{Cwd: "apps/mine", Provider: "xbin", VM: inVM})
	if err != nil || code != 200 {
		t.Fatalf("open: %d %v", code, err)
	}
	if info.Mode != "auto" {
		t.Errorf("a confined session's mode: %q, want auto (D312)", info.Mode)
	}
	for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		row, ok := r.m.Info(info.ID)
		if ok && row.Status == agent.StatusIdle {
			break
		}
		if !ok || time.Now().After(deadline) {
			log, _ := r.m.AgentLog(info.ID)
			t.Fatalf("the session never became idle (listed %v): %s", ok, log)
		}
	}
	if len(cfgs) != 1 || !slices.Equal(cfgs[0].Argv, []string{agentProgramPath}) {
		t.Fatalf("argv: %+v", cfgs)
	}
	for prompt, want := range map[string]string{
		"printenv XBIN_AGENT_MODE": "printenv: tile",
		"printenv XBIN_LLM_MODEL":  "printenv: up/m1",
		"printenv XBIN_LLM_URL":    "printenv: http://127.0.0.1:1/api/xbin/llm/v1",
	} {
		if said := agentSay(t, r.m, info.ID, prompt); !strings.Contains(said, want) {
			t.Errorf("%s: %q, want %q", prompt, said, want)
		}
	}
	if said := agentSay(t, r.m, info.ID, "printenv XBIN_LLM_KEY"); !strings.Contains(said, "printenv: xbl_test") {
		t.Errorf("its key: %q", said)
	}
	r.m.Kill(info.ID)
	waitNoSessions(t, r.m)
}
