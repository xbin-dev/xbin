package term

import (
	"bytes"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/agenttools"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/signins"
	"github.com/xbin-dev/xbin/internal/xbinagent"
	sdkacp "github.com/xbin-dev/xbin/sdk/acp"
)

// subSigninRig is a sign-in rig (a development workspace that keeps
// sign-ins, alice's own tile) with the connector, tokens and the
// sub-agent tools; alice switched sub-agents on and chose "my sign-in"
// for the scripted agent.
func subSigninRig(t *testing.T) (*subRig, *fakeSignins) {
	t.Helper()
	r, f, _ := signinRig(t, "--require-login")
	f.put("alice", "fake", "Personal", "CLAUDE_CODE_OAUTH_TOKEN", signins.KindSetupToken, fakeSavedToken)
	r.m.LLM = newFakeLLM()
	r.m.Env = func() []string { return []string{"XBIN_URL=http://127.0.0.1:1"} } // (as llmRig: where the connector is)
	r.m.Tokens = &subTokens{}
	s := &subRig{agentRig: r, llm: r.m.LLM.(*fakeLLM), allowed: true,
		prefs: SubPrefs{On: true, Harness: "fake", Use: map[string]string{"fake": SubUseSignin}}}
	reg := agenttools.New("test")
	for _, tool := range SubagentTools(func() *Manager { return r.m }, s.switches()) {
		reg.MustRegister(tool)
	}
	r.m.AgentTools = reg
	r.m.XbinProgram = xbinagent.New(xbinagent.Options{StandIn: []string{fakeBin}}) // xbin Agent's program: the scripted agent (signed in or not)
	return s, f
}

// openXbin opens a session of xbin Agent's for p and waits for it.
func (s *subRig) openXbin(t *testing.T, p auth.Principal, a AgentOpen) string {
	t.Helper()
	a.Cwd, a.Provider = "apps/x", sdkacp.XbinAgentID
	info, code, err := s.m.OpenAgentWith(p, a)
	if err != nil || code != 200 {
		t.Fatalf("open: %d %v", code, err)
	}
	s.idle(t, info.ID)
	return info.ID
}

// alicesParent opens alice's own session of xbin Agent (her browser's).
func (s *subRig) alicesParent(t *testing.T) string {
	return s.openXbin(t, termAdmin("alice"), AgentOpen{})
}

// A parent alice opened herself, on her own tile, with "my sign-in" chosen:
// the child carries her saved sign-in — into its agent's process, as her
// own session's does — and what it prints reaches the parent masked.
func TestSubagentCarriesSignin(t *testing.T) {
	s, f := subSigninRig(t)
	p := s.alicesParent(t)
	before := len(f.used())
	text := s.tool(t, p, "agent_spawn", map[string]any{"task": "whoami", "label": "Who", "wait_seconds": 20})
	id := childID(t, text)
	if !strings.Contains(text, "account: token …9f3e") || !strings.Contains(text, "Runs on: the person's own sign-in") {
		t.Fatalf("the child's answer: %q", text)
	}
	uses := f.used()
	if len(uses) != before+1 || uses[len(uses)-1].Session != id || uses[len(uses)-1].Origin != FromSubagent {
		t.Fatalf("the use: %+v", uses)
	}
	if row, _ := s.m.Info(id); row.Signin == nil || row.Signin.Source != SigninSaved || row.Parent != p {
		t.Fatalf("the child's row: %+v", row)
	}
	// it prints its own environment: the parent gets it masked (the transcript's mask, then the scrub)
	text = s.tool(t, p, "agent_message", map[string]any{"id": id, "text": "printenv CLAUDE_CODE_OAUTH_TOKEN", "wait_seconds": 20})
	if !strings.Contains(text, "printenv: "+signinMask) {
		t.Fatalf("the follow-up's answer: %q", text)
	}
	for _, sid := range []string{p, id} {
		if all := seen(t, s.m, sid); bytes.Contains(all, []byte("FAKEFAKE")) {
			t.Fatalf("session %s's log holds the secret:\n%s", sid, all)
		}
	}
	v := s.view(t, p, id)
	if strings.Contains(v.Answer, "FAKEFAKE") {
		t.Fatalf("the view: %+v", v)
	}
	// she switches sub-agents off: the child on her sign-in ends
	if n := s.m.SubagentsChanged("alice", SubPrefs{On: false}); n != 1 {
		t.Fatalf("ended %d", n)
	}
	waitFor(t, "the child ended", func() bool { return s.view(t, p, id).State == SubEnded })
}

// The same parent, but one her workspace agent started, or opened by an
// admin viewing as her: the child runs on the workspace's models, never on
// her sign-in, and says why without naming it.
func TestSubagentNoSigninFromAgentOrViewAs(t *testing.T) {
	alice := termAdmin("alice")
	for _, c := range []struct {
		name string
		p    auth.Principal
		a    AgentOpen
	}{
		{"her workspace agent started it", alice, AgentOpen{origin: "xbin/wsagent"}}, // (as its restart by her carries it over)
		{"an admin viewing as her opened it", auth.Principal{UserID: "alice", Via: "session", User: alice.User, Impersonator: "root"}, AgentOpen{}},
		{"it was started with nobody's own act", auth.Principal{UserID: "alice", Via: "schedule", User: alice.User}, AgentOpen{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, f := subSigninRig(t)
			if c.p.ViewAs() { // view-as opens no session at all: no parent of hers comes of it (subParentWhy refuses one anyway)
				c.a.Cwd, c.a.Provider = "apps/x", sdkacp.XbinAgentID
				if _, code, err := s.m.OpenAgentWith(c.p, c.a); code != 403 || err == nil {
					t.Fatalf("view-as opened a session: %d %v", code, err)
				}
				return
			}
			p := s.openXbin(t, c.p, c.a)
			before := len(f.used())
			text := s.tool(t, p, "agent_spawn", map[string]any{"task": "whoami", "wait_seconds": 20})
			id := childID(t, text)
			if !strings.Contains(text, "Runs on: the workspace's models (the person's sign-in isn't used: ") {
				t.Fatalf("the answer: %q", text)
			}
			if strings.Contains(text, "account: token") || len(f.used()) != before {
				t.Fatalf("the child signed in with her saved sign-in: %q, uses %+v", text, f.used())
			}
			row, _ := s.m.Info(id)
			if row.Signin != nil && (row.Signin.Source == SigninSaved || row.Signin.Name != "") {
				t.Fatalf("the child's row: %+v", row.Signin)
			}
			_, cst, _ := s.m.agentOf(id)
			subMu.Lock()
			holds := cst.sub == nil || cst.sub.scrub != nil
			subMu.Unlock()
			if holds {
				t.Fatal("the child holds a credential to scrub")
			}
		})
	}
}
