package term

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

// A sandboxed session's harness is told the directories its sandbox
// bounds — this workspace's root, its read-only binds, the sandbox's /tmp,
// the session's $HOME — in its own setting (agentreach.go); a session with
// isolation off is told nothing.
func TestAgentReach(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "homes", "alice")
	m := NewManager(root, nil)
	// a mask names no directory, and an optional bind may not be there
	m.ExtraBinds = []sandbox.Bind{{Src: "/host/sdk", Dst: "/opt/xbin/sdk", RO: true}, {Dst: "/opt/hidden", Mask: true},
		{Src: "/host", Sub: "maybe", Dst: "/opt/maybe", RO: true, Optional: true}}
	for _, p := range agent.Providers() {
		if got := m.agentReach(p, home); got.Env != nil || got.Args != nil || got.Dirs != nil {
			t.Errorf("%s, isolation off: %#v", p.ID, got)
		}
	}
	m.Isolate = true
	all := []string{root, "/opt/xbin/sdk", "/tmp", home}
	for _, p := range agent.Providers() {
		got := m.agentReach(p, home)
		switch p.ID {
		case "claude":
			if !slices.Equal(got.Dirs, all) || got.Env != nil || got.Args != nil {
				t.Errorf("claude: %#v", got)
			}
		case "codex":
			if !slices.Equal(got.Dirs, []string{home}) || got.Env != nil || got.Args != nil {
				t.Errorf("codex: %#v", got)
			}
		case "gemini":
			if !slices.Equal(got.Args, []string{"--include-directories", "/opt/xbin/sdk,/tmp"}) || got.Env != nil || got.Dirs != nil {
				t.Errorf("gemini: %#v", got)
			}
		case "opencode":
			var perm map[string]map[string]string
			if err := json.Unmarshal([]byte(got.Env["OPENCODE_PERMISSION"]), &perm); err != nil || len(got.Env) != 1 || got.Args != nil || got.Dirs != nil {
				t.Fatalf("opencode: %#v %v", got, err)
			}
			want := map[string]string{}
			for _, d := range all {
				want[d+"/*"] = "allow"
			}
			if !reflect.DeepEqual(perm, map[string]map[string]string{"external_directory": want}) {
				t.Errorf("opencode's permission: %v", perm)
			}
		case "fake": // without --reach it has none
			if got.Env != nil || got.Args != nil || got.Dirs != nil {
				t.Errorf("fake: %#v", got)
			}
		default:
			t.Errorf("a provider this test doesn't know: %s", p.ID)
		}
	}
}

// End to end with isolation off, through the real agent host: a harness
// with a Reach starts exactly as it would without one — its argv, its
// environment (the agent's own printenv) and session/new as they were.
func TestAgentReachNotOnTheHost(t *testing.T) {
	r := newAgentRig(t)
	var cfgs []agent.Config
	onAgentConfig = func(c agent.Config) { cfgs = append(cfgs, c) }
	t.Cleanup(func() { onAgentConfig = nil })
	id := openFake(t, r, "--reach")
	if len(cfgs) != 1 {
		t.Fatalf("configs: %d", len(cfgs))
	}
	c := cfgs[0]
	if c.Dirs != nil || !slices.Equal(c.Argv, []string{fakeBin, "--reach"}) || slices.ContainsFunc(c.Env, func(kv string) bool { return strings.HasPrefix(kv, "FAKEACP_REACH=") }) {
		t.Fatalf("isolation off, the session was told its reach: dirs %q argv %q", c.Dirs, c.Argv)
	}
	if v := r.agentEnv(t, id, "FAKEACP_REACH"); strings.TrimSpace(v) != "" {
		t.Fatalf("the agent's FAKEACP_REACH: %q", v)
	}
}
