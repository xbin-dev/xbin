package term

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/xbinagent"
	sdkacp "github.com/xbin-dev/xbin/sdk/acp"
)

// xbin Agent end to end with isolation off (D342), through the real agent
// host, with the scripted ACP agent (hack/fakeacp) standing in for its
// program: the session runs xbind's program alone in argv, in the mode it
// opens in outside a sandbox (ask), with the workspace's connector as the
// only thing it runs on — the four variables in its environment, the
// session's own key — takes a prompt, lists in history and resumes.
func TestXbinAgentSessionEndToEnd(t *testing.T) {
	r := newAgentRig(t)
	m := r.m
	llm := newFakeLLM()
	llm.offer.Models = []sdkacp.ConnectorModel{{ID: "up/m1", Context: 131072, Output: 8192}, {ID: "up/m2"}}
	m.LLM = llm
	m.Env = func() []string { return []string{"XBIN_URL=http://127.0.0.1:1"} } // where a session reaches xbind, and so the connector
	m.XbinProgram = xbinagent.New(xbinagent.Options{StandIn: []string{fakeBin}})
	workflows := true // the person's switch (D411): a session is told as it starts
	m.XbinWorkflows = func(string) bool { return workflows }
	m.XbinWorkflowTokens = func(string) (int, int) { return 5_000_000, 0 } // (D418: one of the two set)
	var cfgs []agent.Config
	onAgentConfig = func(c agent.Config) { cfgs = append(cfgs, c) }
	t.Cleanup(func() { onAgentConfig = nil })
	owner := auth.Principal{Owner: true}
	ctx := context.Background()

	info, code, err := m.OpenAgent(owner, "apps/x", "", "xbin", "", "", "", nil)
	if err != nil || code != 200 {
		t.Fatalf("open: %d %v", code, err)
	}
	if info.Provider != "xbin" || info.Mode != "ask" {
		t.Fatalf("row: %+v", info)
	}
	id := info.ID
	r.until(t, func(e SessionEvent) bool {
		return e.ID == id && e.Type == agent.EvStatus && edata(e.Event)["status"] == agent.StatusIdle
	})
	if len(cfgs) != 1 || !slices.Equal(cfgs[0].Argv, []string{fakeBin}) {
		t.Fatalf("argv: %+v", cfgs)
	}
	say := func(prompt string) string {
		t.Helper()
		if _, err := m.AgentPrompt(ctx, id, prompt); err != nil {
			t.Fatalf("%s: %v", prompt, err)
		}
		e := r.until(t, func(e SessionEvent) bool { return e.ID == id && agentSays("printenv: ")(e) })
		txt, _ := edata(e.Event)["text"].(string)
		r.until(t, func(e SessionEvent) bool { return e.ID == id && e.Type == agent.EvTurnEnd })
		return strings.TrimSpace(strings.TrimPrefix(txt, "printenv: "))
	}
	if v := say("printenv XBIN_AGENT_MODE"); v != "tile" {
		t.Errorf("XBIN_AGENT_MODE=%q", v)
	}
	if v := say("printenv XBIN_LLM_KEY"); !strings.HasPrefix(v, "xbl_test") || !slices.Contains(llm.liveKeys(), v) {
		t.Errorf("XBIN_LLM_KEY=%q: not the session's own live key (%v)", v, llm.liveKeys())
	}
	if v := say("printenv XBIN_LLM_URL"); v != "http://127.0.0.1:1/api/xbin/llm/v1" {
		t.Errorf("XBIN_LLM_URL=%q", v)
	}
	if v := say("printenv XBIN_LLM_MODEL"); v != "up/m1" {
		t.Errorf("XBIN_LLM_MODEL=%q", v)
	}
	var models []sdkacp.ConnectorModel
	if v := say("printenv XBIN_LLM_MODELS"); json.Unmarshal([]byte(v), &models) != nil || !slices.Equal(models, llm.offer.Models) {
		t.Errorf("XBIN_LLM_MODELS=%q", v)
	}
	if rows := m.ListFor("owner", "apps/x", nil); len(rows) != 1 || rows[0].LLM != sdkacp.ServeConnector {
		t.Errorf("its row says what serves it: %+v", rows)
	}

	if slices.Contains(cfgs[0].Env, noWorkflowsEnv) {
		t.Error("told that workflows are off")
	}
	if env := strings.Join(cfgs[0].Env, " "); !strings.Contains(env, "XBIN_AGENT_WORKFLOW_WARN_TOKENS=5000000") || strings.Contains(env, "XBIN_AGENT_WORKFLOW_MAX_TOKENS") {
		t.Error("not told of its person's figures for a workflow's tokens")
	}
	workflows = false

	// history, and resuming it: provider and the conversation carry over
	m.Kill(id)
	for op := ""; op != "close:"+id; op = <-r.change {
	}
	hist := m.ListHistory(OwnHistory("owner"), "apps/x", nil)
	if len(hist) != 1 || hist[0].Provider != "xbin" || !hist[0].Loadable {
		t.Fatalf("history: %+v", hist)
	}
	info2, code, err := m.OpenAgent(owner, "apps/x", "", "", "", "", id, nil)
	if err != nil || code != 200 || info2.Provider != "xbin" {
		t.Fatalf("resume: %d %v %+v", code, err, info2)
	}
	if len(cfgs) != 2 || !slices.Contains(cfgs[1].Env, noWorkflowsEnv) {
		t.Error("not told that its person switched workflows off")
	}
	r.until(t, func(e SessionEvent) bool { return e.ID == info2.ID && e.Type == agent.EvReplayed })
	r.until(t, func(e SessionEvent) bool {
		return e.ID == info2.ID && e.Type == agent.EvStatus && edata(e.Event)["status"] == agent.StatusIdle
	})
}

// covers D342 — a start of xbin Agent the connector can't serve is refused
// with the one sentence the launcher shows, before anything is made: no
// program, no connector, off for coding agents, no model; a sign-in of its
// own is no choice; the connector alone serves it (llm: connector ok).
func TestXbinAgentStartRefused(t *testing.T) {
	r := newAgentRig(t)
	m := r.m
	m.Env = func() []string { return []string{"XBIN_URL=http://127.0.0.1:1"} }
	owner := auth.Principal{Owner: true}
	open := func(llmChoice string) (int, error) {
		_, code, err := m.OpenAgentWith(owner, AgentOpen{Cwd: "apps/x", Provider: "xbin", LLM: llmChoice})
		return code, err
	}
	m.XbinProgram = xbinagent.New(xbinagent.Options{StandIn: []string{fakeBin}})
	for _, c := range []struct {
		name string
		set  func()
		want string
	}{
		{"no connector", func() { m.LLM = nil }, "none is connected"},
		{"connector off", func() { l := newFakeLLM(); l.off = true; m.LLM = l }, "none is connected"},
		{"off for coding agents", func() { l := newFakeLLM(); l.offer.Agents = false; m.LLM = l }, "switched off for coding agents"},
		{"no model", func() { l := newFakeLLM(); l.offer.Model = ""; m.LLM = l }, "has no model to run on"},
		{"no program", func() { m.LLM = newFakeLLM(); m.XbinProgram = nil }, "isn't available"},
	} {
		c.set()
		if code, err := open(""); code != 409 || err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %d %v", c.name, code, err)
		}
		m.XbinProgram = xbinagent.New(xbinagent.Options{StandIn: []string{fakeBin}})
	}
	m.LLM = newFakeLLM()
	if code, err := open("own"); code != 409 || err == nil || !strings.Contains(err.Error(), "no sign-in of its own") {
		t.Errorf("own: %d %v", code, err)
	}
	if code, err := open("connector"); code != 200 || err != nil {
		t.Errorf("connector: %d %v", code, err)
	}
	// the credential rule gives it the connector alone, whatever was chosen or saved
	m.Credentials = func(_, _, _, _ string) CredentialRule { return CredentialRule{Use: sdkacp.UseOwn} }
	if cr := m.credentialRule(openOpts{}, "apps/x", "xbin", "own"); cr.Use != sdkacp.UseConnector || !cr.Forced {
		t.Errorf("the rule: %+v", cr)
	}
	if cr := m.credentialRule(openOpts{}, "apps/x", "codex", ""); cr.Use != sdkacp.UseOwn || cr.Forced {
		t.Errorf("another coding agent's rule changed: %+v", cr)
	}
}

// covers D342 — a session that starts while a development build of the
// program is still to come says so and waits for it; the build is one for
// every session that waits; every agent session binds the program once it
// is there (an xbin session also before, the directory it lands in).
func TestXbinAgentWaitsForTheDevBuild(t *testing.T) {
	r := newAgentRig(t)
	m := r.m
	m.LLM = newFakeLLM()
	m.Env = func() []string { return []string{"XBIN_URL=http://127.0.0.1:1"} }
	dir := filepath.Join(xbinagent.DevRoot(r.root), "d1")
	release := make(chan struct{})
	builds := 0
	m.XbinProgram = xbinagent.New(xbinagent.Options{Dev: true, DevDir: dir, Compile: func(ctx context.Context, out string) error {
		builds++
		<-release
		b, err := os.ReadFile(fakeBin)
		if err != nil {
			return err
		}
		return os.WriteFile(out, b, 0o755)
	}})
	// what each kind of session gets, isolated: the directory for an xbin session while the build is to come
	m.Isolate = true
	if sp := m.agentProgram(mustProv(t, "xbin")); sp.bind == nil || sp.bind.Src != dir || sp.bind.Dst != agentProgramDir || !sp.bind.RO ||
		!sp.pending || !slices.Equal(sp.argv, []string{agentProgramDir + "/" + xbinagent.ProgramName}) {
		t.Fatalf("an xbin session, the build to come: %+v", sp)
	}
	if sp := m.agentProgram(mustProv(t, "claude")); sp.bind != nil {
		t.Fatalf("another session binds a directory still empty: %+v", sp)
	}
	m.Isolate = false
	info, code, err := m.OpenAgent(auth.Principal{Owner: true}, "apps/x", "", "xbin", "", "", "", nil)
	if err != nil || code != 200 {
		t.Fatalf("open: %d %v", code, err)
	}
	r.until(t, func(e SessionEvent) bool {
		return e.ID == info.ID && e.Type == EvNotice && strings.Contains(edata(e.Event)["text"].(string), "Building xbin Agent for this development xbind")
	})
	if st, _ := m.Info(info.ID); st.Status != agent.StatusStarting {
		t.Fatalf("waiting for the build: %q", st.Status)
	}
	close(release)
	r.until(t, func(e SessionEvent) bool {
		return e.ID == info.ID && e.Type == agent.EvStatus && edata(e.Event)["status"] == agent.StatusIdle
	})
	if builds != 1 {
		t.Fatalf("%d builds", builds)
	}
	m.Isolate = true // once there: every agent session binds the file beside bx
	defer func() { m.Isolate = false }()
	for _, id := range []string{"xbin", "claude"} {
		sp := m.agentProgram(mustProv(t, id))
		if sp.bind == nil || sp.bind.Src != filepath.Join(dir, xbinagent.ProgramName) || sp.bind.Dst != agentProgramPath || !sp.bind.RO || sp.pending {
			t.Errorf("%s once built: %+v", id, sp)
		}
	}
	if !slices.Contains(m.agentProgram(mustProv(t, "codex")).allow(), agentProgramPath) {
		t.Error("the read guard blocks the program")
	}
	// a program that can't be had: nothing bound, an xbin start refused (TestXbinAgentStartRefused)
	m.XbinProgram = xbinagent.New(xbinagent.Options{Missing: "no build"})
	if sp := m.agentProgram(mustProv(t, "claude")); sp.bind != nil || sp.why != "no build" {
		t.Errorf("nothing to bind: %+v", sp)
	}
	err = (&Session{}).waitProgram(context.Background(), m, mustProv(t, "xbin"), m.agentProgram(mustProv(t, "xbin")))
	if err == nil || !strings.Contains(err.Error(), "xbin Agent isn't available: no build") {
		t.Errorf("the spawn of a program that can't be had: %v", err)
	}
	if err := (&Session{}).waitProgram(context.Background(), m, mustProv(t, "claude"), sessionProgram{why: "x"}); err != nil {
		t.Errorf("another coding agent waits for xbin Agent's program: %v", err)
	}
}

func mustProv(t *testing.T, id string) agent.Provider {
	t.Helper()
	p, ok := agent.Lookup(id)
	if !ok {
		t.Fatalf("no provider %s", id)
	}
	return p
}
