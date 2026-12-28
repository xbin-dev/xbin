package acp

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// What each CLI is started with in a sandbox (reach.go): the directories
// in its own setting, and nothing else of it.
func TestReachSetupGolden(t *testing.T) {
	d := SandboxDirs{Workspace: "/opt/xbin/workspace", Binds: []string{"/opt/xbin/sdk"}, Tmp: "/tmp", Home: "/opt/xbin/workspace/homes/alice"}
	want := map[string]ReachSetup{
		"claude": {Dirs: []string{"/opt/xbin/workspace", "/opt/xbin/sdk", "/tmp", "/opt/xbin/workspace/homes/alice"}},
		"codex":  {Dirs: []string{"/opt/xbin/workspace/homes/alice"}},
		"gemini": {Args: []string{"--include-directories", "/opt/xbin/sdk,/tmp"}},
		"opencode": {Env: map[string]string{"OPENCODE_PERMISSION": `{"external_directory":{"/opt/xbin/sdk/*":"allow","/opt/xbin/workspace/*":"allow",` +
			`"/opt/xbin/workspace/homes/alice/*":"allow","/tmp/*":"allow"}}`},
			Dirs: []string{"/opt/xbin/workspace", "/opt/xbin/sdk", "/tmp", "/opt/xbin/workspace/homes/alice"}},
	}
	for _, p := range Providers() {
		if got := p.ReachSetup(d); !reflect.DeepEqual(got, want[p.ID]) {
			t.Errorf("%s:\n got %#v\nwant %#v", p.ID, got, want[p.ID])
		}
		// nothing to tell, nothing rendered
		if got := p.ReachSetup(SandboxDirs{}); got.Env != nil || got.Args != nil || got.Dirs != nil || got.SessionMeta != nil {
			t.Errorf("%s with no directories: %#v", p.ID, got)
		}
	}
	if got := (Provider{ID: "x"}).ReachSetup(d); !reflect.DeepEqual(got, ReachSetup{}) {
		t.Fatalf("a provider without a Reach: %#v", got)
	}
	f := Fake([]string{"/bin/fakeacp", "--reach"}).ReachSetup(d)
	if !slices.Equal(f.Dirs, want["claude"].Dirs) || f.Env["FAKEACP_REACH"] != strings.Join(want["claude"].Dirs, ":") {
		t.Fatalf("the fake with --reach: %#v", f)
	}
	if f := Fake([]string{"/bin/fakeacp"}).ReachSetup(d); !reflect.DeepEqual(f, ReachSetup{}) {
		t.Fatalf("the fake without --reach: %#v", f)
	}
}

// A session on several tiles: the other tiles before everything else, in the
// place each CLI takes a directory it may write (Codex: a writable root;
// Gemini: an include directory; the others: additionalDirectories). A
// session on one tile is told what it was told (TestReachSetupGolden).
func TestReachSetupTiles(t *testing.T) {
	shop, stock := "/opt/xbin/workspace/apps/shop", "/opt/xbin/workspace/apps/stock"
	d := SandboxDirs{Tiles: []string{shop, stock + "/", "", "apps/rel", shop}, Workspace: "/opt/xbin/workspace", Binds: []string{"/opt/xbin/sdk"}, Tmp: "/tmp",
		Home: "/opt/xbin/workspace/homes/alice", Confined: true}
	all := []string{shop, stock, "/opt/xbin/workspace", "/opt/xbin/sdk", "/tmp", "/opt/xbin/workspace/homes/alice"}
	for id, want := range map[string]struct{ dirs, args []string }{
		"xbin": {dirs: []string{shop, stock}}, "claude": {dirs: all}, "opencode": {dirs: all},
		"codex":  {dirs: []string{shop, stock, "/opt/xbin/workspace/homes/alice"}},
		"gemini": {args: []string{"--include-directories", shop + "," + stock + ",/opt/xbin/sdk,/tmp"}},
	} {
		p, ok := Lookup(id)
		if got := p.ReachSetup(d); !ok || !slices.Equal(got.Dirs, want.dirs) || !slices.Equal(got.Args, want.args) {
			t.Errorf("%s: %#v", id, got)
		}
	}
	xbin, _ := Lookup("xbin")
	d.Tiles = nil
	if got := xbin.ReachSetup(d); !reflect.DeepEqual(got, ReachSetup{}) {
		t.Errorf("xbin Agent on one tile: %#v", got)
	}
}

// Confined — the whole filesystem the CLI sees is the sandbox's own, as in
// xbind's sandboxes — opencode asks about no directory and Claude Code
// reads anywhere unasked, by an allow rule merged into the catalog's own
// session _meta (its thinking option byte for byte, the catalog untouched).
// Codex and gemini take it as they take the directories alone.
func TestReachSetupConfined(t *testing.T) {
	d := SandboxDirs{Workspace: "/opt/xbin/workspace", Binds: []string{"/opt/xbin/sdk"}, Tmp: "/tmp", Home: "/opt/xbin/workspace/homes/alice"}
	claude, _ := Lookup("claude")
	catalogMeta, _ := json.Marshal(claude.SessionMeta)
	const thinking = `{"claudeCode":{"options":{"settings":{"pluginConfigs":{"cc-plugin-agents-md@builtin":{"options":{"instructionFiles":"claude-md-and-agents-md"}}}},"thinking":{"display":"summarized","type":"adaptive"}}}}`
	if string(catalogMeta) != thinking {
		t.Fatalf("the catalog's claude _meta: %s", catalogMeta)
	}
	open := map[string]ReachSetup{}
	for _, p := range Providers() {
		open[p.ID] = p.ReachSetup(d)
	}
	d.Confined = true
	for _, p := range Providers() {
		got := p.ReachSetup(d)
		switch p.ID {
		case "claude":
			meta, _ := json.Marshal(got.SessionMeta)
			if !slices.Equal(got.Dirs, open["claude"].Dirs) || got.Env != nil || got.Args != nil ||
				string(meta) != `{"claudeCode":{"options":{"allowedTools":["Read(//**)"],"settings":{"pluginConfigs":{"cc-plugin-agents-md@builtin":{"options":{"instructionFiles":"claude-md-and-agents-md"}}}},"thinking":{"display":"summarized","type":"adaptive"}}}}` {
				t.Errorf("claude: %#v %s", got, meta)
			}
		case "opencode": // the directories, not "/"; 1.x's permission anywhere
			if !reflect.DeepEqual(got, ReachSetup{Env: map[string]string{"OPENCODE_PERMISSION": `{"external_directory":{"*":"allow"}}`}, Dirs: open["opencode"].Dirs}) {
				t.Errorf("opencode: %#v", got)
			}
		default:
			if !reflect.DeepEqual(got, open[p.ID]) {
				t.Errorf("%s: %#v, not as without Confined %#v", p.ID, got, open[p.ID])
			}
		}
		if p.ID != "claude" && got.SessionMeta != nil {
			t.Errorf("%s: a session _meta: %v", p.ID, got.SessionMeta)
		}
		if p.ID != "opencode" && got.Env != nil {
			t.Errorf("%s: env %v", p.ID, got.Env)
		}
		// confined with no directory to name: opencode and claude still say what is confined
		if empty := p.ReachSetup(SandboxDirs{Confined: true}); (p.ID == "opencode") != (empty.Env != nil) || (p.ID == "claude") != (empty.SessionMeta != nil) {
			t.Errorf("%s confined, no directories: %#v", p.ID, empty)
		}
	}
	if catalogMeta2, _ := json.Marshal(claude.SessionMeta); string(catalogMeta2) != thinking {
		t.Fatalf("rendering changed the catalog's _meta: %s", catalogMeta2)
	}
	if c, _ := Lookup("claude"); !reflect.DeepEqual(c.SessionMeta, claude.SessionMeta) {
		t.Fatal("the catalog's claude entry changed")
	}
	if f := Fake([]string{"/bin/fakeacp", "--reach"}).ReachSetup(d); !reflect.DeepEqual(f.SessionMeta, map[string]any{"fakeacp": map[string]any{"confined": true}}) {
		t.Fatalf("the fake with --reach, confined: %#v", f)
	}
}

// mergeMeta: objects merge, lists concatenate (base's first), anything else
// is add's; base is never changed.
func TestMergeMeta(t *testing.T) {
	base := map[string]any{"a": map[string]any{"x": 1, "l": []string{"p"}}, "b": "base", "c": 1}
	add := map[string]any{"a": map[string]any{"y": 2, "l": []string{"q"}}, "b": map[string]any{"z": 3}, "d": true}
	got, _ := json.Marshal(mergeMeta(base, add))
	if string(got) != `{"a":{"l":["p","q"],"x":1,"y":2},"b":{"z":3},"c":1,"d":true}` {
		t.Fatalf("merged: %s", got)
	}
	if after, _ := json.Marshal(base); string(after) != `{"a":{"l":["p"],"x":1},"b":"base","c":1}` {
		t.Fatalf("base changed: %s", after)
	}
	if got, _ := json.Marshal(mergeMeta(nil, add)); string(got) != `{"a":{"l":["q"],"y":2},"b":{"z":3},"d":true}` {
		t.Fatalf("over nil: %s", got)
	}
}

// Only a directory a CLI's setting can carry is rendered: absolute, not the
// filesystem root, cleaned, once; and none its setting would misread.
func TestReachSetupCleans(t *testing.T) {
	d := SandboxDirs{Workspace: "/ws/", Binds: []string{"", "relative/sdk", "/", "/opt/a,b", "/opt/sdk/../sdk", "/opt/sdk", "/opt/g*b"}, Tmp: "/tmp", Home: "home"}
	claude, _ := Lookup("claude")
	if got := claude.ReachSetup(d).Dirs; !slices.Equal(got, []string{"/ws", "/opt/a,b", "/opt/sdk", "/opt/g*b", "/tmp"}) {
		t.Fatalf("claude: %q", got)
	}
	codex, _ := Lookup("codex")
	if got := codex.ReachSetup(d); got.Dirs != nil {
		t.Fatalf("codex with a relative $HOME: %#v", got)
	}
	gemini, _ := Lookup("gemini")
	if got := gemini.ReachSetup(d).Args; !slices.Equal(got, []string{"--include-directories", "/opt/sdk,/opt/g*b,/tmp"}) {
		t.Fatalf("gemini (a comma would split its list): %q", got)
	}
	opencode, _ := Lookup("opencode")
	var perm map[string]map[string]string
	if err := json.Unmarshal([]byte(opencode.ReachSetup(d).Env["OPENCODE_PERMISSION"]), &perm); err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"/ws/*": "allow", "/opt/a,b/*": "allow", "/opt/sdk/*": "allow", "/tmp/*": "allow"}; !reflect.DeepEqual(perm["external_directory"], want) || len(perm) != 1 {
		t.Fatalf("opencode (a wildcard would widen its pattern): %v", perm)
	}
	if got := opencode.ReachSetup(d).Dirs; slices.ContainsFunc(got, func(p string) bool { return strings.ContainsAny(p, "*?") }) {
		t.Fatalf("opencode's additional directories (2.5.1 makes each a pattern): %q", got)
	}
}

// opencode's two variables are its own: the connector's inline config
// (OPENCODE_CONFIG_CONTENT) and the sandbox's permission
// (OPENCODE_PERMISSION) never name the other, and applying the connector
// over an environment that has the permission keeps it — the connector's
// config byte for byte what it is without one.
func TestReachBesideTheConnector(t *testing.T) {
	opencode, _ := Lookup("opencode")
	for _, confined := range []bool{false, true} {
		reach := opencode.ReachSetup(SandboxDirs{Workspace: "/ws", Tmp: "/tmp", Home: "/ws/homes/a", Confined: confined})
		perm := reach.Env["OPENCODE_PERMISSION"]
		if len(reach.Env) != 1 || perm == "" {
			t.Fatalf("reach env: %v", reach.Env)
		}
		besideTheConnector(t, opencode, perm)
	}
}

func besideTheConnector(t *testing.T, opencode Provider, perm string) {
	t.Helper()
	for _, serves := range []string{ServeConnector, ServeOwn} {
		c, _ := opencode.ConnectorEnv(ConnectorParams{URL: "http://xbin/api/xbin/llm/v1", Key: "k", Models: []ConnectorModel{{ID: "m1"}}, Serves: serves, Only: true})
		if _, ok := c.Set["OPENCODE_PERMISSION"]; ok || slices.Contains(c.Unset, "OPENCODE_PERMISSION") {
			t.Fatalf("%s: the connector names the permission: %#v", serves, c)
		}
		if strings.Contains(c.Set["OPENCODE_CONFIG_CONTENT"], "permission") {
			t.Fatalf("%s: the connector's config carries a permission: %s", serves, c.Set["OPENCODE_CONFIG_CONTENT"])
		}
		alone := c.Apply([]string{"HOME=/ws/homes/a"})
		with := c.Apply([]string{"HOME=/ws/homes/a", "OPENCODE_PERMISSION=" + perm})
		if !slices.Contains(with, "OPENCODE_PERMISSION="+perm) {
			t.Fatalf("%s: the permission was dropped: %q", serves, with)
		}
		if got, want := lineOf(with, "OPENCODE_CONFIG_CONTENT"), lineOf(alone, "OPENCODE_CONFIG_CONTENT"); got == "" || got != want {
			t.Fatalf("%s: the connector's config changed beside the permission:\n%s\n%s", serves, got, want)
		}
	}
}

func lineOf(env []string, name string) string {
	for _, kv := range env {
		if strings.HasPrefix(kv, name+"=") {
			return kv
		}
	}
	return ""
}

// Config.Dirs go with session/new and session/load as additionalDirectories
// to an agent that advertises them — and to no other, which may refuse a
// field it doesn't know.
func TestSessionAdditionalDirectories(t *testing.T) {
	dirsOf := func(p *peer, method string) (sent []string, present bool) {
		t.Helper()
		m := p.lastFrame(method)
		if m == nil {
			t.Fatalf("no %s", method)
		}
		var params map[string]json.RawMessage
		_ = json.Unmarshal(m.Params, &params)
		raw, present := params["additionalDirectories"]
		_ = json.Unmarshal(raw, &sent)
		return sent, present
	}
	want := []string{"/ws", "/opt/xbin/sdk", "/tmp"}
	for _, tc := range []struct {
		name     string
		moreDirs bool
		resume   string
		method   string
	}{{"new", true, "", MSessionNew}, {"load", true, "s-old", MSessionLoad}, {"new, not advertised", false, "", MSessionNew}, {"load, not advertised", false, "s-old", MSessionLoad}} {
		t.Run(tc.name, func(t *testing.T) {
			p := newPeer(t)
			p.moreDirs = tc.moreDirs
			c, _, err := p.start(ClientOptions{}, NewPermissions(), 0, Config{Dirs: want, ResumeID: tc.resume, Log: func(string) {}})
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			sent, present := dirsOf(p, tc.method)
			if tc.moreDirs && !slices.Equal(sent, want) {
				t.Fatalf("advertised: sent %q", sent)
			}
			if !tc.moreDirs && present {
				t.Fatalf("not advertised: sent %q", sent)
			}
		})
	}
	// no Dirs: the field is left out even for an agent that takes it
	p := newPeer(t)
	p.moreDirs = true
	c, _, err := p.start(ClientOptions{}, NewPermissions(), 0, Config{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if sent, present := dirsOf(p, MSessionNew); present {
		t.Fatalf("no Dirs: sent %q", sent)
	}
}

// In a confined sandbox Codex starts and works with no sandbox of its own
// (its full access, there an ordinary mode); everywhere else, and every
// other provider, as the catalog says — and the catalog itself unchanged.
func TestConfinedModes(t *testing.T) {
	for _, p := range Providers() {
		c := p.Confined()
		if p.ID != "codex" {
			if !reflect.DeepEqual(c, p) {
				t.Errorf("%s: a confined view differs: %+v", p.ID, c)
			}
			continue
		}
		if c.DefaultMode != "agent-full-access" || c.AutoMode != "agent-full-access" || c.WorkMode() != "agent-full-access" ||
			!c.Safe("agent-full-access") || c.Asks("agent-full-access") || c.AskingMode() != "" {
			t.Errorf("codex confined: %+v", c)
		}
		for _, m := range c.Modes {
			if m.Explicit {
				t.Errorf("codex confined: %s is still a bypass mode", m.ID)
			}
		}
		if p.DefaultMode != "read-only" || p.WorkMode() != "agent" || p.Safe("agent-full-access") {
			t.Errorf("codex's own entry changed: %+v", p)
		}
	}
	if c, _ := Lookup("codex"); c.Safe("agent-full-access") || c.DefaultMode != "read-only" {
		t.Fatal("Confined changed the catalog's codex entry")
	}
	// a confined view keeps the catalog's rules: its auto and default modes are its own, never a bypass one
	for _, p := range Providers() {
		c := p.Confined()
		for _, m := range []string{c.AutoMode, c.DefaultMode, c.WorkMode()} {
			if m != "" && !c.Safe(m) {
				t.Errorf("%s confined: %q is a bypass mode", c.ID, m)
			}
		}
	}
}
