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

// A sandboxed session's harness is told what its sandbox bounds — this
// workspace's root, its read-only binds, the sandbox's /tmp, the session's
// $HOME, and that the whole filesystem it sees is the sandbox's own — in
// its own setting (agentreach.go); a session with isolation off is told
// nothing.
func TestAgentReach(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "homes", "alice")
	m := NewManager(root, nil)
	// a mask names no directory, and an optional bind may not be there
	m.ExtraBinds = []sandbox.Bind{{Src: "/host/sdk", Dst: "/opt/xbin/sdk", RO: true}, {Dst: "/opt/hidden", Mask: true},
		{Src: "/host", Sub: "maybe", Dst: "/opt/maybe", RO: true, Optional: true}}
	for _, p := range agent.Providers() {
		if got := m.agentReach(p, home); got.Env != nil || got.Args != nil || got.Dirs != nil || got.SessionMeta != nil {
			t.Errorf("%s, isolation off: %#v", p.ID, got)
		}
	}
	m.Isolate = true
	all := []string{root, "/opt/xbin/sdk", "/tmp", home}
	for _, p := range agent.Providers() {
		got := m.agentReach(p, home)
		meta, _ := json.Marshal(got.SessionMeta)
		switch p.ID {
		case "claude": // its working directories, and every read by the rule, the catalog's own options kept
			if !slices.Equal(got.Dirs, all) || got.Env != nil || got.Args != nil ||
				string(meta) != `{"claudeCode":{"options":{"allowedTools":["Read(//**)"],"settings":{"pluginConfigs":{"cc-plugin-agents-md@builtin":{"options":{"instructionFiles":"claude-md-and-agents-md"}}}},"thinking":{"display":"summarized","type":"adaptive"}}}}` {
				t.Errorf("claude: %#v %s", got, meta)
			}
		case "codex":
			if !slices.Equal(got.Dirs, []string{home}) || got.Env != nil || got.Args != nil || got.SessionMeta != nil {
				t.Errorf("codex: %#v", got)
			}
		case "gemini":
			if !slices.Equal(got.Args, []string{"--include-directories", "/opt/xbin/sdk,/tmp"}) || got.Env != nil || got.Dirs != nil || got.SessionMeta != nil {
				t.Errorf("gemini: %#v", got)
			}
		case "opencode": // no directory asked about at all: 1.x's permission, 2.x's additional directories
			if len(got.Env) != 1 || got.Env["OPENCODE_PERMISSION"] != `{"external_directory":{"*":"allow"}}` || got.Args != nil || !slices.Equal(got.Dirs, all) || got.SessionMeta != nil {
				t.Errorf("opencode: %#v", got)
			}
		case "xbin": // xbin Agent (D342): its tools ask by its own mode, never about a directory — nothing to tell for one tile
			if got.Env != nil || got.Args != nil || got.Dirs != nil || got.SessionMeta != nil {
				t.Errorf("xbin: %#v", got)
			}
		case "fake": // without --reach it has none
			if got.Env != nil || got.Args != nil || got.Dirs != nil || got.SessionMeta != nil {
				t.Errorf("fake: %#v", got)
			}
		default:
			t.Errorf("a provider this test doesn't know: %s", p.ID)
		}
	}
}

// A session on several tiles: each coding agent is told the others first, in
// its own setting, then what a session on one tile tells it. The directory it
// starts in isn't named; from $HOME every tile is.
func TestAgentReachSeveral(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "homes", "alice")
	m := NewManager(root, nil)
	m.ExtraBinds = []sandbox.Bind{{Src: "/host/sdk", Dst: "/opt/xbin/sdk", RO: true}}
	orders, shop, stock := filepath.Join(root, "apps", "orders"), filepath.Join(root, "apps", "shop"), filepath.Join(root, "apps", "shop-stock")
	set := []string{"apps/orders", "apps/shop", "apps/shop-stock"}
	for _, c := range []struct {
		start string
		tiles []string
		want  []string
	}{
		{orders, set[:1], nil},
		{home, set[:1], nil},
		{orders, set, []string{shop, stock}},
		{filepath.Join(orders, "web"), set, []string{shop, stock}},
		{stock, []string{"apps/shop-stock", "apps/orders", "apps/shop"}, []string{orders, shop}}, // apps/shop holds no apps/shop-stock
		{home, set, []string{orders, shop, stock}},
	} {
		if got := m.otherTileDirs(c.start, c.tiles); !slices.Equal(got, c.want) {
			t.Errorf("from %s, %q: %q, want %q", c.start, c.tiles, got, c.want)
		}
	}
	others := []string{shop, stock}
	perm := func(dirs ...string) string {
		m := map[string]string{}
		for _, d := range dirs {
			m[d+"/*"] = "allow"
		}
		b, _ := json.Marshal(map[string]any{"external_directory": m})
		return string(b)
	}
	for _, isolate := range []bool{true, false} {
		m.Isolate = isolate
		for _, p := range agent.Providers() {
			one, got := m.agentReach(p, home), m.agentReach(p, home, others...)
			var args []string
			env := one.Env
			switch {
			case p.ID == "gemini" && isolate:
				args = []string{"--include-directories", strings.Join(append(slices.Clone(others), "/opt/xbin/sdk", "/tmp"), ",")}
			case p.ID == "gemini":
				args = []string{"--include-directories", strings.Join(others, ",")}
			case p.ID == "opencode" && !isolate:
				env = map[string]string{"OPENCODE_PERMISSION": perm(others...)}
			}
			dirs := append(slices.Clone(others), one.Dirs...)
			if p.ID == "gemini" || p.ID == "fake" {
				dirs = nil
			}
			if !slices.Equal(got.Dirs, dirs) || !slices.Equal(got.Args, args) || !reflect.DeepEqual(got.Env, env) || !reflect.DeepEqual(got.SessionMeta, one.SessionMeta) {
				t.Errorf("%s, isolation %v: %#v\nwant dirs %q args %q env %q", p.ID, isolate, got, dirs, args, env)
			}
		}
	}
}

// End to end with isolation off, through the real agent host: a harness
// with a Reach starts exactly as it would without one — its argv, its
// environment (the agent's own printenv), its session/new and its _meta as
// they were.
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
	if c.Dirs != nil || !slices.Equal(c.Argv, []string{fakeBin, "--reach"}) || c.Provider.SessionMeta != nil ||
		slices.ContainsFunc(c.Env, func(kv string) bool { return strings.HasPrefix(kv, "FAKEACP_REACH=") }) {
		t.Fatalf("isolation off, the session was told its reach: dirs %q argv %q meta %v", c.Dirs, c.Argv, c.Provider.SessionMeta)
	}
	if v := r.agentEnv(t, id, "FAKEACP_REACH"); strings.TrimSpace(v) != "" {
		t.Fatalf("the agent's FAKEACP_REACH: %q", v)
	}
}
