package term

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/signins"
	sdkacp "github.com/xbin-dev/xbin/sdk/acp"
)

// A second saved sign-in of the same coding agent (D361's tests).
const fakeWorkToken = "sk-ant-oat01-FAKEFAKEFAKEFAKEFAKEFAKE-work-41b7"

// idleRow waits for session id to be idle and answers its row.
func (r *agentRig) idleRow(t *testing.T, id string) SessionInfo {
	t.Helper()
	r.until(t, func(e SessionEvent) bool {
		return e.ID == id && e.Type == agent.EvStatus && edata(e.Event)["status"] == agent.StatusIdle
	})
	row, _ := r.m.Info(id)
	return row
}

// The owner's complaint (D361): "make it possible to switch Sign In on an
// open/started session (currently that requires setting new default
// signin, then stopping and starting sessions)". Alice runs a session on
// her default saved sign-in Personal and has a second one, Work, and her
// own Claude Code login in her home, and the workspace's models. She moves
// THIS session from one to the next — a restart in place that names what
// she chose — and nothing else changes: not her default, not her other
// session.
func TestSigninSwitchTheComplaint(t *testing.T) {
	r, f, _ := signinRig(t, "--require-login")
	f.put("alice", "fake", "Personal", "CLAUDE_CODE_OAUTH_TOKEN", signins.KindSetupToken, fakeSavedToken)
	f.add("alice", "fake", "Work", "CLAUDE_CODE_OAUTH_TOKEN", signins.KindSetupToken, fakeWorkToken)
	signIn(t, r.root, "alice")
	r.m.LLM = newFakeLLM()
	r.m.Env = func() []string { return []string{"XBIN_URL=http://127.0.0.1:1"} }
	alice := termAdmin("alice")
	sess := r.openLLM(t, alice, AgentOpen{})
	other := r.openLLM(t, alice, AgentOpen{})
	defer r.endSession(t, other.ID)
	if got := r.whoami(t, sess.ID); got != "account: token …9f3e" {
		t.Fatalf("the session started on %q, not her default", got)
	}

	steps := []struct{ use, source, who string }{
		{"si_Work", SigninSaved, "account: token …41b7"},
		{SwitchHome, SigninHome, "account: home"},
		{SwitchConnector, SigninConnector, ""},
		{"si_Personal", SigninSaved, "account: token …9f3e"},
	}
	id := sess.ID
	for _, st := range steps {
		info, _, code, err := r.m.RestartAgentSignin(alice, id, "", "", true, nil, "", st.use)
		if err != nil || code != 200 {
			t.Fatalf("switch to %s: %d %v", st.use, code, err)
		}
		row := r.idleRow(t, info.ID)
		if row.Signin == nil || row.Signin.Source != st.source {
			t.Fatalf("switched to %s, the session runs on %+v", st.use, row.Signin)
		}
		if st.source == SigninConnector && row.LLM != sdkacp.ServeConnector {
			t.Fatalf("switched to the connector, llm %q", row.LLM)
		}
		if st.who != "" {
			if got := r.whoami(t, info.ID); got != st.who {
				t.Fatalf("switched to %s, the agent signed in with %q", st.use, got)
			}
		}
		if def, _ := f.Peek("alice", "fake", ""); def == nil || def.ID != "si_Personal" {
			t.Fatalf("a switch changed her default: %+v", def)
		}
		if _, ok := r.m.Info(other.ID); !ok {
			t.Fatal("a switch ended her other session")
		}
		id = info.ID
	}
	if got := r.whoami(t, other.ID); got != "account: token …9f3e" {
		t.Fatalf("her other session moved to %q", got)
	}
	r.endSession(t, id)
}

// What a session may switch to (SigninSwitchOf, the menu's source): every
// saved sign-in of the person's for its coding agent — the one in use
// marked, a refused and an expired one not offered, one that waits for
// the tile's trust with the question — the CLI's own login in the home it
// mounts once a session saw it, the workspace's models where they can
// serve it; whether the conversation resumes; a turn at work; D360's
// snapshot of each source. The restart refuses what the menu doesn't
// offer, and the session keeps running.
func TestSigninSwitchOptions(t *testing.T) {
	r, f, _ := signinRig(t, "--require-login --persist --account")
	f.put("alice", "fake", "Personal", "CLAUDE_CODE_OAUTH_TOKEN", signins.KindSetupToken, fakeSavedToken)
	f.add("alice", "fake", "Work", "CLAUDE_CODE_OAUTH_TOKEN", signins.KindSetupToken, fakeWorkToken)
	f.add("alice", "fake", "Old", "CLAUDE_CODE_OAUTH_TOKEN", signins.KindSetupToken, fakeRefusedToken)
	f.add("alice", "fake", "Gone", "CLAUDE_CODE_OAUTH_TOKEN", signins.KindSetupToken, fakeInvalidToken)
	f.set(func() {
		for _, c := range f.others["alice\x00fake"] {
			switch c.Name {
			case "Old":
				c.RefusedAt = time.Now().UnixMilli()
			case "Gone":
				c.ExpiresAt = time.Now().Add(-time.Hour).UnixMilli()
			}
		}
	})
	signIn(t, r.root, "alice")
	r.m.LLM = newFakeLLM()
	r.m.Env = func() []string { return []string{"XBIN_URL=http://127.0.0.1:1"} }
	alice := termAdmin("alice")
	sess := r.openLLM(t, alice, AgentOpen{})
	sw := func(id string) *SigninSwitch {
		t.Helper()
		got, code, err := r.m.SigninSwitchOf(alice, id)
		if err != nil || code != 0 {
			t.Fatalf("switch options: %d %v", code, err)
		}
		return got
	}
	opt := func(s *SigninSwitch, use string) SwitchOption {
		t.Helper()
		for _, o := range s.Options {
			if o.Use == use {
				return o
			}
		}
		t.Fatalf("no option %q in %+v", use, s.Options)
		return SwitchOption{}
	}
	got := sw(sess.ID)
	if got.Current != "si_Personal" || got.Conversation != "none" || got.Busy || got.Harness != "fake" {
		t.Fatalf("before a turn: %+v", got)
	}
	_ = r.whoami(t, sess.ID)
	deadline := time.Now().Add(10 * time.Second)
	// (the adapter reports its account and its usage separately: wait for the account itself)
	for got = sw(sess.ID); (opt(got, "si_Personal").Usage == nil || opt(got, "si_Personal").Usage.Account == nil) && time.Now().Before(deadline); got = sw(sess.ID) {
		time.Sleep(5 * time.Millisecond)
	}
	if p := opt(got, "si_Personal"); !p.Current || !p.Default || p.Usage == nil || p.Usage.Account == nil {
		t.Fatalf("the one in use: %+v", p)
	}
	if got.Conversation != "resumes" {
		t.Fatalf("a conversation the agent can reopen: %+v", got)
	}
	if w := opt(got, "si_Work"); !w.OK || w.Current || w.Name != "Work" || w.Kind != signins.KindSetupToken {
		t.Fatalf("a second saved sign-in: %+v", w)
	}
	for use, state := range map[string]string{"si_Old": "refused", "si_Gone": "expired"} {
		if o := opt(got, use); o.OK || o.State != state {
			t.Fatalf("%s: %+v", use, o)
		}
		if _, _, code, err := r.m.RestartAgentSignin(alice, sess.ID, "", "", true, nil, "", use); err == nil || code != 409 {
			t.Fatalf("a switch to %s: %d %v", use, code, err)
		}
	}
	if h := opt(got, SwitchHome); !h.OK || h.Source != SigninHome {
		t.Fatalf("her own login in this home: %+v", h)
	}
	if c := opt(got, SwitchConnector); !c.OK || c.Source != SigninConnector {
		t.Fatalf("the workspace's models: %+v", c)
	}
	// a turn at work: one that waits for her answer to its question, until she stops it
	if _, err := r.m.AgentPrompt(context.Background(), sess.ID, "ask me"); err != nil {
		t.Fatal(err)
	}
	r.until(t, func(e SessionEvent) bool { return e.ID == sess.ID && e.Type == agent.EvElicitRequest })
	if !sw(sess.ID).Busy {
		t.Fatal("a turn at work isn't said")
	}
	if err := r.m.AgentCancel(sess.ID); err != nil {
		t.Fatal(err)
	}
	r.idleRow(t, sess.ID)
	_, st, _ := r.m.agentOf(sess.ID)
	st.mu.Lock()
	st.loadable = false
	st.mu.Unlock()
	if g := sw(sess.ID); g.Conversation != "new" || !strings.Contains(g.Why, "Recent sessions") {
		t.Fatalf("a conversation the agent can't reopen: %+v", g)
	}
	st.mu.Lock()
	st.loadable = true
	st.mu.Unlock()
	// a tile that isn't only hers: her other sign-ins wait for her trust, asked first
	f.set(func() { f.owner = "org:sales" })
	if w := opt(sw(sess.ID), "si_Work"); w.OK || w.State != "trust" || w.Trust == nil || w.Trust.Tile == "" {
		t.Fatalf("on a tile she hasn't trusted: %+v", w)
	}
	if _, _, code, err := r.m.RestartAgentSignin(alice, sess.ID, "", "", true, nil, "", "si_Work"); err == nil || code != 409 || !strings.Contains(err.Error(), "trust") {
		t.Fatalf("a switch on a tile she hasn't trusted: %d %v", code, err)
	}
	if _, ok := r.m.Info(sess.ID); !ok {
		t.Fatal("a refused switch ended the session")
	}
	f.set(func() { f.owner = "" })
	// the switch resumes the conversation, and the header's snapshot follows the new source
	info, resumed, code, err := r.m.RestartAgentSignin(alice, sess.ID, "", "", true, nil, "", "si_Work")
	if err != nil || code != 200 || !resumed {
		t.Fatalf("switch: %d %v resumed %v", code, err, resumed)
	}
	r.idleRow(t, info.ID)
	if key, _ := r.m.AccountOf("alice", info.ID); key != "saved:si_Work" {
		t.Fatalf("the header's snapshot after the switch: %q", key)
	}
	if all := seen(t, r.m, info.ID); !bytes.Contains(all, []byte("Now signed in with Work.")) {
		t.Fatalf("the switch's notice:\n%s", all)
	}
	if g := sw(info.ID); g.Current != "si_Work" || !opt(g, "si_Personal").OK {
		t.Fatalf("after the switch: %+v", g)
	}
	r.endSession(t, info.ID)
}

// Only the session's own person switches it — and anyone else learns
// nothing: another person (an admin too) gets the answer a made-up id
// gets; view-as, a tile's frame or backend, a terminal's or an agent
// session's token, the root token and her workspace agent are refused
// before anything of the session is looked at — the same words for her
// session and for none. Nothing they send ends it.
func TestSigninSwitchOnlyItsPerson(t *testing.T) {
	r, f, _ := signinRig(t, "--require-login")
	f.put("alice", "fake", "Personal", "CLAUDE_CODE_OAUTH_TOKEN", signins.KindSetupToken, fakeSavedToken)
	f.add("alice", "fake", "Work", "CLAUDE_CODE_OAUTH_TOKEN", signins.KindSetupToken, fakeWorkToken)
	alice := termAdmin("alice")
	sess := r.openLLM(t, alice, AgentOpen{})
	defer r.endSession(t, sess.ID)
	for what, p := range map[string]auth.Principal{
		"another person, an admin": termAdmin("bob"),
		"view-as":                  {UserID: "alice", User: alice.User, Via: "session", Impersonator: "root"},
		"a frame":                  {UserID: "alice", User: alice.User, Via: "frame", Component: "apps/x"},
		"a tile's token":           {Component: "apps/x", Via: "instance"},
		"a terminal's token":       {UserID: "alice", User: alice.User, Via: "terminal", Component: "apps/x"},
		"her workspace agent":      {UserID: "alice", User: alice.User, Via: "delegate", Agent: "xbin/wsagent"},
		"the root token":           {Owner: true},
	} {
		_, c1, e1 := r.m.SigninSwitchOf(p, sess.ID)
		_, c2, e2 := r.m.SigninSwitchOf(p, "0123456789abcdef")
		if e1 == nil || c1 == 0 || c1 != c2 || e1.Error() != e2.Error() {
			t.Errorf("%s: her session's options %d %v, none's %d %v", what, c1, e1, c2, e2)
		}
		for _, use := range []string{"si_Work", SwitchHome, SwitchConnector} {
			_, _, c1, e1 := r.m.RestartAgentSignin(p, sess.ID, "", "", true, nil, "", use)
			_, _, c2, e2 := r.m.RestartAgentSignin(p, "0123456789abcdef", "", "", true, nil, "", use)
			if e1 == nil || c1 != c2 || e1.Error() != e2.Error() || bytes.Contains([]byte(e1.Error()), []byte("Work")) {
				t.Errorf("%s switching to %s: her session %d %v, none %d %v", what, use, c1, e1, c2, e2)
			}
		}
		if _, ok := r.m.Info(sess.ID); !ok {
			t.Fatalf("%s ended her session", what)
		}
	}
	if got := r.whoami(t, sess.ID); got != "account: token …9f3e" {
		t.Fatalf("her session moved to %q", got)
	}
}

// A session her workspace agent started keeps D267's bound — never more
// than its approval put in — and its person's switch is the one way past
// it: the agent can't reach it (its own principal, above), her switch puts
// the sign-in she chose in, the row the agent reads names none, and a
// later restart keeps it.
func TestSigninSwitchAnAgentStartedSession(t *testing.T) {
	r, f, _ := signinRig(t, "--require-login")
	f.put("alice", "fake", "Personal", "CLAUDE_CODE_OAUTH_TOKEN", signins.KindSetupToken, fakeSavedToken)
	f.add("alice", "fake", "Work", "CLAUDE_CODE_OAUTH_TOKEN", signins.KindSetupToken, fakeWorkToken)
	alice := termAdmin("alice")
	wsagent := auth.Principal{UserID: "alice", User: alice.User, Via: "delegate", Agent: "xbin/wsagent"}
	ag, code, err := r.m.OpenAgentWith(alice, AgentOpen{Cwd: "apps/x", Provider: "fake", Signin: SigninNone, origin: "xbin/wsagent"})
	if err != nil || code != 200 {
		t.Fatalf("open: %d %v", code, err)
	}
	r.idleRow(t, ag.ID)
	if _, _, code, err := r.m.RestartAgentSignin(wsagent, ag.ID, "", "", true, nil, "", "si_Work"); err == nil || code != 403 {
		t.Fatalf("her agent switched the session it started: %d %v", code, err)
	}
	// a restart nobody chose for keeps it without (D267)
	plain, _, _, err := r.m.RestartAgent(alice, ag.ID, "", "", true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if row := r.idleRow(t, plain.ID); row.Signin != nil && row.Signin.Source == SigninSaved {
		t.Fatalf("widened without her: %+v", row.Signin)
	}
	sw, _, _ := r.m.SigninSwitchOf(alice, plain.ID)
	if sw == nil || sw.Current != SigninNoneYet {
		t.Fatalf("her view of it: %+v", sw)
	}
	info, _, code, err := r.m.RestartAgentSignin(alice, plain.ID, "", "", true, nil, "", "si_Work")
	if err != nil || code != 200 {
		t.Fatalf("her switch: %d %v", code, err)
	}
	row := r.idleRow(t, info.ID)
	if row.Origin != OriginAgent || row.Signin == nil || row.Signin.Source != SigninSaved || row.Signin.Name != "" || row.Signin.ID != "" {
		t.Fatalf("the row her agent reads: %+v", row.Signin)
	}
	if got := r.whoami(t, info.ID); got != "account: token …41b7" {
		t.Fatalf("signed in with %q", got)
	}
	all := seen(t, r.m, info.ID)
	if bytes.Contains(all, []byte("Work")) || !bytes.Contains(all, []byte("Now signed in with your saved sign-in, as you chose for this session.")) {
		t.Fatalf("what the session says (her agent reads it):\n%s", all)
	}
	again, _, _, err := r.m.RestartAgent(alice, info.ID, "", "", true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := r.whoami(t, again.ID); got != "account: token …41b7" {
		t.Fatalf("a later restart lost her choice: %q", got)
	}
	r.endSession(t, again.ID)
}

// The old credential is gone from the session after a switch: the adapter
// that held it ended, Codex's key file in its private key home is removed
// with it, and what the old process printed — replayed into the new
// session when the conversation resumes — stays masked there, though the
// new session never held that secret. (The secret here has no
// credential's shape, so only its own value can mask it.)
func TestSigninSwitchLeavesTheOldCredentialBehind(t *testing.T) {
	const plain = "PLAINFAKEVALUEFORTHEOLDSIGNIN0042"
	r, f, _ := signinRig(t, "--require-login --persist")
	f.put("alice", "fake", "Personal", "CLAUDE_CODE_OAUTH_TOKEN", signins.KindSetupToken, plain)
	f.add("alice", "fake", "Work", "CLAUDE_CODE_OAUTH_TOKEN", signins.KindSetupToken, fakeWorkToken)
	alice := termAdmin("alice")
	sess := r.openLLM(t, alice, AgentOpen{})
	if got := r.agentEnv(t, sess.ID, "CLAUDE_CODE_OAUTH_TOKEN"); got != signinMask {
		t.Fatalf("the old session's own word on its variable: %q", got)
	}
	old, _, _ := r.m.agentOf(sess.ID)
	info, resumed, code, err := r.m.RestartAgentSignin(alice, sess.ID, "", "", true, nil, "", "si_Work")
	if err != nil || code != 200 || !resumed {
		t.Fatalf("switch: %d %v resumed %v", code, err, resumed)
	}
	r.idleRow(t, info.ID)
	if old.cmd.ProcessState == nil {
		t.Fatal("the old adapter's process is still running")
	}
	if old.sig().carries() {
		t.Fatal("the old session kept its copy of the secret")
	}
	all := seen(t, r.m, info.ID)
	if bytes.Contains(all, []byte(plain)) || !bytes.Contains(all, []byte(signinMask)) {
		t.Fatalf("the resumed replay in the new session:\n%s", all)
	}
	if got := r.whoami(t, info.ID); got != "account: token …41b7" {
		t.Fatalf("signed in with %q", got)
	}
	r.endSession(t, info.ID)
}

// Codex's way: a saved key lives in a private key home the old session's
// host made; a switch to another key ends that one — the directory and its
// auth.json gone — and the new session has its own.
func TestSigninSwitchRemovesCodexKeyFile(t *testing.T) {
	r, f, _ := signinRig(t, "--require-login --codex-auth")
	f.put("alice", "fake", "Work key", "CODEX_API_KEY", signins.KindAPIKey, fakeSavedKey)
	f.add("alice", "fake", "Other key", "CODEX_API_KEY", signins.KindAPIKey, "sk-proj-FAKEFAKEFAKEFAKEFAKE-other-key-5e5e")
	alice := termAdmin("alice")
	if err := os.MkdirAll(filepath.Join(HomeDir(r.root, "alice"), ".codex"), 0o700); err != nil {
		t.Fatal(err)
	}
	sess := r.openLLM(t, alice, AgentOpen{})
	private := r.agentEnv(t, sess.ID, "CODEX_HOME")
	if _, err := os.Stat(filepath.Join(private, "auth.json")); err != nil {
		t.Fatalf("the key file: %v", err)
	}
	info, _, code, err := r.m.RestartAgentSignin(alice, sess.ID, "", "", true, nil, "", "si_Other key")
	if err != nil || code != 200 {
		t.Fatalf("switch: %d %v", code, err)
	}
	r.idleRow(t, info.ID)
	if _, err := os.Stat(private); !os.IsNotExist(err) {
		t.Fatalf("the old private key home outlived the switch (%v)", err)
	}
	if got := r.whoami(t, info.ID); got != "account: key …5e5e" {
		t.Fatalf("signed in with %q", got)
	}
	r.endSession(t, info.ID)
}

// A sub-agent's sign-in follows its person's sub-agent setting (D345), a
// scheduled job's run its job's rules (D346): neither is switched by a path
// that skips them — no options, and the restart naming one is refused with
// the session running.
func TestSigninSwitchNotForASubagentOrAJobRun(t *testing.T) {
	s, f := subSigninRig(t)
	f.add("alice", "fake", "Work", "CLAUDE_CODE_OAUTH_TOKEN", signins.KindSetupToken, fakeWorkToken)
	alice := termAdmin("alice")
	p := s.alicesParent(t)
	child := childID(t, s.tool(t, p, "agent_spawn", map[string]any{"task": "whoami", "label": "Who", "wait_seconds": 20}))
	job := s.openLLM(t, alice, AgentOpen{Signin: SigninNone, Job: "j1"})
	defer s.endSession(t, job.ID)
	for what, id := range map[string]string{"a sub-agent": child, "a job's run": job.ID} {
		sw, code, err := s.m.SigninSwitchOf(alice, id)
		if err != nil || code != 0 || sw.Fixed == "" || len(sw.Options) != 0 {
			t.Fatalf("%s's options: %d %v %+v", what, code, err, sw)
		}
		if _, _, code, err := s.m.RestartAgentSignin(alice, id, "", "", true, nil, "", "si_Work"); err == nil || code != 409 {
			t.Fatalf("%s switched: %d %v", what, code, err)
		}
		if _, ok := s.m.Info(id); !ok {
			t.Fatalf("a refused switch ended %s", what)
		}
	}
}
