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
			`"/opt/xbin/workspace/homes/alice/*":"allow","/tmp/*":"allow"}}`}},
	}
	for _, p := range Providers() {
		if got := p.ReachSetup(d); !reflect.DeepEqual(got, want[p.ID]) {
			t.Errorf("%s:\n got %#v\nwant %#v", p.ID, got, want[p.ID])
		}
		// nothing to tell, nothing rendered
		if got := p.ReachSetup(SandboxDirs{}); got.Env != nil || got.Args != nil || got.Dirs != nil {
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
}

// opencode's two variables are its own: the connector's inline config
// (OPENCODE_CONFIG_CONTENT) and the sandbox's permission
// (OPENCODE_PERMISSION) never name the other, and applying the connector
// over an environment that has the permission keeps it — the connector's
// config byte for byte what it is without one.
func TestReachBesideTheConnector(t *testing.T) {
	opencode, _ := Lookup("opencode")
	reach := opencode.ReachSetup(SandboxDirs{Workspace: "/ws", Tmp: "/tmp", Home: "/ws/homes/a"})
	perm := reach.Env["OPENCODE_PERMISSION"]
	if len(reach.Env) != 1 || perm == "" {
		t.Fatalf("reach env: %v", reach.Env)
	}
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
