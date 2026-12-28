package acp

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// xbin Agent (D342) is the catalog's first entry and the only one whose
// program is the host's: Catalog has it first, Providers — what a tile
// that runs coding agents from an image's PATH offers — never.
func TestXbinAgentInTheCatalog(t *testing.T) {
	ids := func(ps []Provider) (out []string) {
		for _, p := range ps {
			out = append(out, p.ID)
		}
		return out
	}
	if got := ids(Catalog()); !slices.Equal(got, []string{"xbin", "claude", "codex", "gemini", "opencode"}) {
		t.Fatalf("Catalog: %v", got)
	}
	if got := ids(Providers()); !slices.Equal(got, []string{"claude", "codex", "gemini", "opencode"}) {
		t.Fatalf("Providers: %v (unchanged since before D342: a tile built against this SDK offers nothing it can't run)", got)
	}
	for _, p := range Catalog() {
		if p.HostProgram != (p.ID == "xbin") || p.ConnectorOnly != (p.ID == "xbin") {
			t.Errorf("%s: HostProgram %v, ConnectorOnly %v", p.ID, p.HostProgram, p.ConnectorOnly)
		}
	}
	if p, ok := Lookup(XbinAgentID); !ok || p.Name != "xbin Agent" || XbinAgentID != "xbin" {
		t.Fatalf("Lookup(XbinAgentID): %+v %v", p, ok)
	}
	c := Catalog()
	c[0].Name = "changed"
	if p, _ := Lookup("xbin"); p.Name != "xbin Agent" {
		t.Fatal("Catalog hands out the catalog itself")
	}
}

// Its entry, field by field: the modes the engine reports, no sign-in of
// any kind, the program and the mode in its environment.
func TestXbinAgentEntry(t *testing.T) {
	p, _ := Lookup("xbin")
	if p.Driver != "acp" || !slices.Equal(p.Argv, []string{"xbin-agent"}) || p.Bins != nil {
		t.Errorf("program: driver %q argv %v bins %v (the host's own: nothing on PATH)", p.Driver, p.Argv, p.Bins)
	}
	if want := []Mode{{ID: "auto", Name: "Work without asking"}, {ID: "ask", Name: "Ask before changes"}}; !slices.Equal(p.Modes, want) {
		t.Errorf("modes %+v", p.Modes)
	}
	if p.DefaultMode != "ask" || p.AutoMode != "auto" || p.ApproveMode != "ask" || p.PlanMode != "" || p.AskModes != nil || p.SafeModes != nil {
		t.Errorf("default %q auto %q approve %q plan %q ask %v safe %v", p.DefaultMode, p.AutoMode, p.ApproveMode, p.PlanMode, p.AskModes, p.SafeModes)
	}
	// D312: in a confined sandbox it opens working without asking; outside one it asks
	if c := p.Confined(); c.DefaultMode != "auto" || c.AutoMode != "auto" || !slices.Equal(c.Modes, p.Modes) {
		t.Errorf("confined: default %q auto %q modes %+v", c.DefaultMode, c.AutoMode, c.Modes)
	}
	if m, err := p.ResolveMode(""); err != nil || m != "ask" {
		t.Errorf("outside a sandbox a start that names no mode opens in %q (%v)", m, err)
	}
	if m, err := p.Confined().ResolveMode(""); err != nil || m != "auto" {
		t.Errorf("in a sandbox a start that names no mode opens in %q (%v)", m, err)
	}
	if !p.Safe("auto") || !p.Safe("ask") || p.Safe("yolo") {
		t.Error("both its modes are ordinary ones, and nothing else is")
	}
	// no sign-in of any kind: nothing for a client to offer, save, mint or remove
	if p.Login != "" || p.LoginCmd != "" || p.Signin != nil || p.Mint != nil || p.Keys != nil || p.AuthFile != "" || p.KeyHome != nil || p.LoginFiles != nil {
		t.Errorf("a sign-in: %+v", p)
	}
	// a session on one tile is told nothing of directories (on several: TestReachSetupTiles)
	reach := p.ReachSetup(SandboxDirs{Workspace: "/ws", Binds: []string{"/sdk"}, Tmp: "/tmp", Home: "/ws/homes/a", Confined: true})
	if !reflect.DeepEqual(reach, ReachSetup{}) || p.OptionModes != nil || p.SessionMeta != nil {
		t.Errorf("reach %+v option modes %v session meta %v", reach, p.OptionModes, p.SessionMeta)
	}
	if p.HasOwnLogin([]string{"ANTHROPIC_API_KEY=x", "OPENAI_API_KEY=y"}, func(string) bool { return true }) {
		t.Error("an own login was found for a coding agent that has none")
	}
	if len(p.Env) != 1 || p.Env["XBIN_AGENT_MODE"] != "tile" {
		t.Errorf("env %v", p.Env)
	}
	if k := p.Connector; k == nil || k.Wire != WireChat || k.Additive || k.ModelOption != "model" || k.ModelPrefix != "" || k.Never != nil {
		t.Errorf("connector %+v", k)
	}
	b, _ := json.Marshal(p)
	want := `{"id":"xbin","name":"xbin Agent","login":"","modes":[{"id":"auto","name":"Work without asking"},{"id":"ask","name":"Ask before changes"}],"defaultMode":"ask","hostProgram":true,"connectorOnly":true}`
	if string(b) != want {
		t.Errorf("JSON\n got %s\nwant %s", b, want)
	}
}

// A ConnectorOnly entry has no sign-in to fall back on and a connector
// that replaces nothing: every field a sign-in lives in is empty.
func TestConnectorOnlyHasNoSignin(t *testing.T) {
	for _, p := range Catalog() {
		if !p.ConnectorOnly {
			continue
		}
		if p.Connector == nil || p.Connector.Additive || p.Signin != nil || p.Mint != nil || len(p.Keys) > 0 || len(p.LoginFiles) > 0 || p.KeyHome != nil || p.Login != "" || p.LoginCmd != "" {
			t.Errorf("%s: connector-only with a sign-in or no connector: %+v", p.ID, p)
		}
	}
}

// What its environment carries (the engine reads exactly these): the
// endpoint, the session's key, the default model and the models with their
// context windows — and nothing at all where the connector doesn't serve
// (a host never starts it so: ConnectorOnly).
func TestXbinAgentConnectorEnv(t *testing.T) {
	p, _ := Lookup("xbin")
	models := []ConnectorModel{{ID: "local/qwen3", Name: "Qwen 3", Context: 131072, Output: 8192}, {ID: "deepseek/v4.1-flash", Context: 1 << 20}, {ID: "bad{env:X}"}}
	env, ok := p.ConnectorEnv(ConnectorParams{URL: "http://xbin/api/xbin/llm/v1", Key: "xbl_k", Models: models, Model: "deepseek/v4.1-flash", Serves: ServeConnector, Only: true})
	if !ok || !env.UsesKey || env.Unset != nil {
		t.Fatalf("env %+v ok %v", env, ok)
	}
	if len(env.Set) != 4 || env.Set[ConnectorURLEnv] != "http://xbin/api/xbin/llm/v1" || env.Set[ConnectorKeyEnv] != "xbl_k" || env.Set[ConnectorModelEnv] != "deepseek/v4.1-flash" {
		t.Fatalf("set %v", env.Set)
	}
	var got []ConnectorModel
	if err := json.Unmarshal([]byte(env.Set[ConnectorModelsEnv]), &got); err != nil {
		t.Fatal(err)
	}
	if want := models[:2]; !slices.Equal(got, want) { // an id no configuration may carry is left out
		t.Fatalf("models %+v, want %+v", got, want)
	}
	// no default named: the first model; no models at all: an empty list and no default
	env, _ = p.ConnectorEnv(ConnectorParams{URL: "u", Key: "k", Models: models[:2], Serves: ServeConnector})
	if env.Set[ConnectorModelEnv] != "local/qwen3" {
		t.Errorf("default %q", env.Set[ConnectorModelEnv])
	}
	env, _ = p.ConnectorEnv(ConnectorParams{URL: "u", Key: "k", Serves: ServeConnector})
	if v, set := env.Set[ConnectorModelEnv]; !set || v != "" || env.Set[ConnectorModelsEnv] != "[]" {
		t.Errorf("no models: %v", env.Set)
	}
	if lines := strings.Join(env.Lines(), "\n"); !strings.Contains(lines, "XBIN_LLM_MODELS=[]") || !strings.Contains(lines, "XBIN_LLM_MODEL=\n") {
		t.Errorf("lines %q", lines)
	}
	if env, ok := p.ConnectorEnv(ConnectorParams{URL: "u", Key: "k", Models: models, Serves: ServeOwn}); !ok || env.Set != nil || env.UsesKey {
		t.Errorf("served by an own sign-in it has none of: %+v", env)
	}
	// its model option takes the connector's ids as they are
	if !p.Connector.AllowsOption("model", "model", "local/qwen3", models) || p.Connector.AllowsOption("model", "model", "xbin/local/qwen3", models) {
		t.Error("model option")
	}
}
