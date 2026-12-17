package acp

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// The catalog's JSON is what xbind's GET /agent/providers serves (its own
// golden: internal/server/agentproviders_golden_test.go); LoginCmd, Bins
// and AutoMode are the runner's and never appear in it.
func TestProvidersJSON(t *testing.T) {
	b, _ := json.Marshal(Providers())
	want := `[{"id":"claude","name":"Claude Code","login":"claude auth login","modes":[{"id":"default","name":"Ask before acting"},{"id":"acceptEdits","name":"Accept edits"},{"id":"plan","name":"Plan"},{"id":"auto","name":"Auto"},{"id":"bypassPermissions","name":"Bypass permissions","explicit":true}],"defaultMode":"default","signin":{"command":"claude auth login --claudeai","argv":["claude","auth","login","--claudeai"],"tty":false,"fallback":"claude /exit","url":"https://(?:claude\\.com/cai|claude\\.ai)/oauth/authorize\\?\\S+","hosts":["claude.com","claude.ai"],"code":"Paste code here if prompted","invalid":"Invalid code","done":"Login successful","fail":"Login failed","invalidMore":["doesn't look like the full code","That's a web address, not the code","That address only works in a browser on this machine","That looks like a verification code"],"failMore":["Couldn't log in"]}},{"id":"codex","name":"Codex","login":"codex login --device-auth","modes":[{"id":"read-only","name":"Ask for approval"},{"id":"workspace-write","name":"Workspace access"},{"id":"agent","name":"Approve for me"},{"id":"agent-full-access","name":"Full access","explicit":true}],"defaultMode":"read-only","device":{"method":"chat-gpt-device-code","label":"Sign in with ChatGPT","page":"https://auth.openai.com/codex/device","ttl":900,"warn":"Continue only if you started this login in Codex. If a website or another person gave you this code, cancel.","enable":"Device-code sign-in is switched off for this ChatGPT account: switch it on in ChatGPT's security settings (a workspace's admin switches it on for a ChatGPT workspace), then try again.","refused":"device code login is not enabled"}},{"id":"gemini","name":"Gemini CLI","login":"gemini (then choose Login with Google)","modes":[{"id":"default","name":"Ask before acting"},{"id":"autoEdit","name":"Auto edit"},{"id":"plan","name":"Plan"},{"id":"yolo","name":"Auto-approve everything","explicit":true}],"defaultMode":""},{"id":"opencode","name":"OpenCode","login":"opencode auth login","modes":null,"defaultMode":""}]`
	if string(b) != want {
		t.Fatalf("providers JSON\n got %s\nwant %s", b, want)
	}
}

func TestProvidersCatalog(t *testing.T) {
	ps := Providers()
	ps[0].ID = "changed"
	if p, ok := Lookup("claude"); !ok || p.Name != "Claude Code" {
		t.Fatal("Providers hands out the catalog itself")
	}
	if _, ok := Lookup("nope"); ok {
		t.Fatal("an unknown id was found")
	}
	for _, p := range Providers() {
		if p.Driver != "acp" || len(p.Argv) == 0 || len(p.Bins) == 0 || p.Bins[0] != p.Argv[0] || p.LoginCmd == "" {
			t.Errorf("%s: argv %v bins %v login %q", p.ID, p.Argv, p.Bins, p.LoginCmd)
		}
		if p.AutoMode == "" {
			continue
		}
		ok := false
		for _, m := range p.Modes {
			if m.ID == p.AutoMode && !m.Explicit {
				ok = true
			}
			if m.Explicit && m.ID == p.DefaultMode {
				t.Errorf("%s: an explicit mode must never be the default", p.ID)
			}
		}
		if !ok {
			t.Errorf("%s: AutoMode %q is not one of its non-explicit modes", p.ID, p.AutoMode)
		}
	}
	c, _ := Lookup("claude")
	if m, err := c.ResolveMode(""); err != nil || m != "default" {
		t.Fatalf("default mode: %q %v", m, err)
	}
	if m, err := c.ResolveMode("bypassPermissions"); err != nil || m != "bypassPermissions" {
		t.Fatalf("explicit mode by name: %q %v", m, err)
	}
	if _, err := c.ResolveMode("yolo"); err == nil || !strings.Contains(err.Error(), "one of default, acceptEdits") {
		t.Fatalf("unknown mode: %v", err)
	}
	o, _ := Lookup("opencode")
	if m, err := o.ResolveMode("whatever"); err != nil || m != "whatever" {
		t.Fatal("a provider without a mode table lets the agent judge")
	}
}

// AutoMode, ApproveMode and PlanMode are each one of the provider's own
// non-explicit modes (or "": it has none), and Fake is the test agent with
// all three.
func TestProviderSettingModes(t *testing.T) {
	want := map[string][3]string{"claude": {"acceptEdits", "default", "plan"}, "codex": {"agent", "", ""},
		"gemini": {"autoEdit", "default", "plan"}, "opencode": {"", "", ""}}
	for _, p := range append(Providers(), Fake([]string{"/bin/fakeacp", "--steer"})) {
		got := [3]string{p.AutoMode, p.ApproveMode, p.PlanMode}
		if w, ok := want[p.ID]; ok && got != w {
			t.Errorf("%s: auto/approve/plan %v, want %v", p.ID, got, w)
		}
		for _, m := range got {
			if m == "" {
				continue
			}
			ok := false
			for _, pm := range p.Modes {
				ok = ok || (pm.ID == m && !pm.Explicit)
			}
			if !ok {
				t.Errorf("%s: %q is not one of its non-explicit modes", p.ID, m)
			}
		}
	}
	f := Fake([]string{"/bin/fakeacp", "--steer"})
	if f.ID != "fake" || f.DefaultMode != "ask" || f.AutoMode != "auto" || f.LoginCmd != "/bin/fakeacp login" ||
		len(f.Bins) != 1 || f.Bins[0] != "/bin/fakeacp" || len(f.Argv) != 2 {
		t.Fatalf("fake: %+v", f)
	}
	if _, ok := Lookup("fake"); ok {
		t.Fatal("the fake is never in the catalog")
	}
	if b, _ := json.Marshal(f); strings.Contains(string(b), "approve") || strings.Contains(string(b), "plan\"") {
		t.Fatalf("the setting modes are the runner's, never in the JSON: %s", b)
	}
}

// Safe is default-deny: only a mode the catalog lists as not explicit (or
// among SafeModes) — never an explicit one, one the catalog doesn't know,
// or any mode of a provider it lacks.
func TestProviderSafe(t *testing.T) {
	c, _ := Lookup("claude")
	o, _ := Lookup("opencode")
	f := Fake([]string{"/bin/fakeacp"})
	for _, x := range []struct {
		p    Provider
		mode string
		want bool
	}{
		{c, "default", true}, {c, "acceptEdits", true}, {c, "plan", true}, {c, "auto", true},
		{c, "bypassPermissions", false}, {c, "dontAsk", false}, {c, "", false},
		{o, "build", true}, {o, "plan", true}, {o, "yolo", false},
		{f, "ask", true}, {f, "auto", true}, {f, "yolo", false},
		{Provider{ID: "house-agent"}, "ask", false},
	} {
		if got := x.p.Safe(x.mode); got != x.want {
			t.Errorf("%s %q: safe %v, want %v", x.p.ID, x.mode, got, x.want)
		}
	}
	for _, p := range append(Providers(), f) {
		for _, m := range []string{p.AutoMode, p.ApproveMode, p.PlanMode, p.DefaultMode} {
			if m != "" && !p.Safe(m) {
				t.Errorf("%s: %q is a setting's mode but not safe", p.ID, m)
			}
		}
		// an option switches to one of the provider's own modes
		for id, m := range p.OptionModes {
			if !slices.ContainsFunc(p.Modes, func(x Mode) bool { return x.ID == m }) {
				t.Errorf("%s: option %s switches to %q, not one of its modes", p.ID, id, m)
			}
		}
	}
	// claude's plan approval: "Yes, and bypass permissions" names no mode
	for _, id := range []string{"exit-plan-bypass", "exit-plan-clear-bypass"} {
		if m := c.OptionModes[id]; m == "" || c.Safe(m) {
			t.Errorf("claude's %s: %q", id, m)
		}
	}
	if b, _ := json.Marshal(c); strings.Contains(string(b), "exit-plan") {
		t.Errorf("OptionModes is the runner's, never in the JSON: %s", b)
	}
}

// Only codex keeps a key handed through authenticate in a file (D179):
// a client removes it once the adapter took it. Never in the JSON.
func TestProviderAuthFile(t *testing.T) {
	for _, p := range Providers() {
		if (p.AuthFile != "") != (p.ID == "codex") {
			t.Errorf("%s: AuthFile %q", p.ID, p.AuthFile)
		}
	}
	c, _ := Lookup("codex")
	if c.AuthFile != `${CODEX_HOME:-$HOME/.codex}/auth.json` {
		t.Fatalf("codex auth file: %q", c.AuthFile)
	}
	if b, _ := json.Marshal(c); strings.Contains(string(b), "auth.json") {
		t.Errorf("AuthFile in the JSON: %s", b)
	}
}

// Every provider says where its CLI keeps its login (a copy of a $HOME
// has them removed): codex's is its AuthFile; the fake's is
// --require-login's. Never in the JSON.
func TestProviderLoginFiles(t *testing.T) {
	for _, p := range append(Providers(), Fake(nil)) {
		if len(p.LoginFiles) == 0 {
			t.Errorf("%s: no LoginFiles", p.ID)
		}
		for _, f := range p.LoginFiles {
			if !strings.Contains(f, "HOME") || strings.ContainsAny(f, "\"`;\n") {
				t.Errorf("%s: login file %q is no shell word under a home", p.ID, f)
			}
		}
		if b, _ := json.Marshal(p); strings.Contains(string(b), "LoginFiles") || strings.Contains(string(b), "loginFiles") {
			t.Errorf("%s: LoginFiles in the JSON: %s", p.ID, b)
		}
	}
	if c, _ := Lookup("codex"); !slices.Contains(c.LoginFiles, c.AuthFile) {
		t.Errorf("codex's login files lack its AuthFile: %v", c.LoginFiles)
	}
	if f := Fake(nil); !slices.Equal(f.LoginFiles, []string{"$HOME/.fakeacp/credentials"}) {
		t.Errorf("the fake's login files: %v", f.LoginFiles)
	}
}

// A client runs a provider's Login in a terminal on the tile — the status's
// login.command (status.go) is what the Agent tab's "Use a terminal instead"
// types. Codex's must be the device-code line: a bare `codex login` waits
// for a browser to come back to the sandbox's own localhost, which the
// person's browser can't reach.
func TestCodexLoginRunsDeviceAuth(t *testing.T) {
	p, ok := Lookup("codex")
	if !ok {
		t.Fatal("no codex in the catalog")
	}
	if p.Login != "codex login --device-auth" || p.Login != p.LoginCmd {
		t.Errorf("codex's login: %q (LoginCmd %q)", p.Login, p.LoginCmd)
	}
	c := NewWith(ClientOptions{})
	c.cfg.Provider = p
	if got := c.login()["command"]; got != "codex login --device-auth" {
		t.Errorf("the status's login command: %v", got)
	}
}

// A pasted value goes to the key its shape names: Codex's at-… access token
// to its access-token key (taken by the CLI's own login on stdin), anything
// else to its API key.
func TestCodexKeyForAccessToken(t *testing.T) {
	p, _ := Lookup("codex")
	if k, ok := p.KeyFor("at-FAKEfakeFAKEfake0000"); !ok || k.Kind != "access-token" || k.Env != "CODEX_ACCESS_TOKEN" || !slices.Equal(k.Login, []string{"codex", "login", "--with-access-token"}) {
		t.Errorf("an access token: %+v", k)
	}
	if k, ok := p.KeyFor("sk-proj-FAKE"); !ok || k.Kind != "api-key" || len(k.Login) != 0 {
		t.Errorf("an API key: %+v", k)
	}
}
