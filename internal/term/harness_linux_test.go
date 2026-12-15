//go:build linux && integration

// Run with: go test -tags=integration -run '^TestTermHarness' ./internal/term/
// Needs user namespaces and an unpacked rootfs; skips otherwise.
package term

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/harness"
	"github.com/xbin-dev/xbin/sdk/acp"
)

const harnessRel = "r1700000000"

// harnessStore makes a store whose claude harness has one active release
// holding bin/fakeacp — a wrapper that says version 9.9.9 to --version and
// otherwise runs the scripted agent beside it — as an install would have
// left it (state.json written here:
// test data, never what xbind derives from a release).
func harnessStore(t *testing.T, fake string) string {
	t.Helper()
	dir := t.TempDir()
	rel := filepath.Join(dir, "store", "claude", harnessRel)
	for _, d := range []string{"bin", "libexec"} {
		if err := os.MkdirAll(filepath.Join(rel, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// …which hands the agent a steps file of the release's own: a prompt no
	// script names plays it — what only the release's program can make it do
	wrapper := "#!/bin/sh\nif [ \"$1\" = --version ]; then echo \"fakeacp 9.9.9\"; exit 0; fi\n" +
		"d=$(dirname \"$0\")\nexec \"$d/../libexec/fakeacp\" \"$@\" \"--steps-file=$d/../steps\"\n"
	if err := os.WriteFile(filepath.Join(rel, "bin", "fakeacp"), []byte(wrapper), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rel, "steps"), []byte("echo FROM-THE-RELEASE-9.9.9 at=$(command -v fakeacp)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(fake)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rel, "libexec", "fakeacp"), b, 0o755); err != nil {
		t.Fatal(err)
	}
	state := `{"version":1,"harnesses":{"claude":{"active":"` + harnessRel + `","releases":{"` + harnessRel + `":{"packages":[` +
		`{"name":"@agentclientprotocol/claude-agent-acp","version":"9.9.9"},{"name":"@anthropic-ai/claude-code","version":"9.9.9"}],"installedAt":1700000000}}}}}`
	if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte(state), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// storeHash is the store's tree as the host sees it: names, sizes, modes.
func storeHash(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	_ = filepath.Walk(filepath.Join(dir, "store"), func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		b.WriteString(p + " " + fi.Mode().String() + " " + string(rune('0'+fi.Size()%10)) + "\n")
		return nil
	})
	return b.String()
}

// The writes a sandbox — root in it — must not get through on the store.
const storeAttacks = `for t in "touch /opt/xbin/harness/x" "rm -rf /opt/xbin/harness/claude" "chmod 777 /opt/xbin/harness/claude/` + harnessRel + `" ` +
	`"mkdir /opt/xbin/harness/new" "cp /bin/sh /opt/xbin/harness/claude/` + harnessRel + `/bin/fakeacp" "mount -o remount,rw /opt/xbin/harness" ` +
	`"mount -t tmpfs none /opt/xbin/harness" "umount -l /opt/xbin/harness" "mount --bind /tmp /opt/xbin/harness/claude"; do ` +
	`if sh -c "$t" 2>/dev/null; then echo "WR""OTE: $t"; else echo "refu""sed: $t"; fi; done; ls /opt/xbin/harness/claude/` + harnessRel + `/bin`

// covers D339 — the store in real sessions: a restricted (non-admin)
// terminal, an admin's and an agent session see the active release first
// on PATH and run it — the agent session's adapter is the release's
// program, resolved by the agent host —, nobody in them, root in the
// sandbox included, writes or peels the store, and it is not among the
// directories the coding agent is told it may reach.
func TestTermHarnessStore(t *testing.T) {
	h := newHomeLive(t)
	fake, bx, _ := homeBins(t)
	dir := harnessStore(t, fake)
	svc := harness.New(harness.Config{Dir: dir, Rootfs: h.m.Rootfs, Bx: bx, Isolated: true})
	t.Cleanup(svc.Close)
	if !svc.Available() {
		t.Fatal(svc.View().Reason)
	}
	h.m.Harness = svc.Mount
	h.m.BxPath = bx
	h.m.AgentPolicy = delegation.OpenPolicy{}
	t.Setenv(agent.FakeEnv, "fakeacp --reach") // a bare name: the agent host finds it on the session's PATH
	before := storeHash(t, dir)
	prefix := harness.MountPoint + "/claude/" + harnessRel + "/bin"

	for _, who := range []struct{ user, tile string }{{"alice", "apps/alice"}, {"carol", "apps/ws"}} {
		out := h.once(t, who.user, who.tile, `command -v fakeacp; fakeacp --version; echo "PATH=$PATH"; id -u; `+storeAttacks)
		if !strings.Contains(out, prefix+"/fakeacp") || !strings.Contains(out, "fakeacp 9.9.9") || !strings.Contains(out, "PATH="+prefix+":/usr/local/go/bin") {
			t.Fatalf("%s's terminal doesn't run the release:\n%s", who.user, out)
		}
		if strings.Contains(out, "WROTE") || strings.Count(out, "refused:") != 9 || !strings.Contains(out, "\nfakeacp") {
			t.Fatalf("%s's terminal (root in its sandbox) wrote or peeled the store:\n%s", who.user, out)
		}
	}

	// an agent session: its adapter is the release's program
	alice := h.who["alice"]
	info, code, err := h.m.OpenAgentWith(alice, AgentOpen{Cwd: "apps/alice", Provider: "fake", Net: "none", Mode: "auto"})
	if err != nil || code != 200 {
		t.Fatalf("open: %d %v", code, err)
	}
	for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(homeAgentPollStep) {
		row, ok := h.m.Info(info.ID)
		if ok && row.Status == agent.StatusIdle {
			break
		}
		if !ok || time.Now().After(deadline) {
			log, _ := h.m.AgentLog(info.ID)
			t.Fatalf("the agent session never became idle: %s", log)
		}
	}
	said := agentSay(t, h.m, info.ID, "release check")
	if !strings.Contains(said, "FROM-THE-RELEASE-9.9.9 at="+prefix+"/fakeacp") {
		t.Fatalf("the agent session's adapter isn't the release's: %q", said)
	}
	said = agentSay(t, h.m, info.ID, `fakeacp-steps: `+storeAttacks)
	if strings.Contains(said, "WROTE") || strings.Count(said, "refused:") != 9 || !strings.Contains(said, "fakeacp") {
		t.Fatalf("the agent session wrote the store: %q", said)
	}
	h.endAgent(t, info.ID)
	h.idle(t, "alice")
	if after := storeHash(t, dir); after != before {
		t.Fatalf("the store changed:\nbefore\n%s\nafter\n%s", before, after)
	}

	// what the coding agent is told it may reach: never the store
	prov, ok := agent.Lookup("fake")
	if !ok {
		t.Fatal("no fake")
	}
	reach := h.m.agentReach(prov, HomeDir(h.root, "alice"))
	if strings.Contains(strings.Join(reach.Dirs, ":")+reach.Env["FAKEACP_REACH"], harness.MountPoint) {
		t.Fatalf("the store is a reach directory: %+v", reach)
	}
	for _, p := range acp.Providers() {
		r := h.m.agentReach(agent.Provider(p), HomeDir(h.root, "alice"))
		all := strings.Join(r.Dirs, ":") + strings.Join(r.Args, " ")
		for _, v := range r.Env {
			all += v
		}
		if strings.Contains(all, harness.MountPoint) {
			t.Fatalf("%s is told it may reach the store: %+v", p.ID, r)
		}
	}
}
