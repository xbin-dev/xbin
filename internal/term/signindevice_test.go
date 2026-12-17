package term

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/signins"
	"github.com/xbin-dev/xbin/internal/users"
	"github.com/xbin-dev/xbin/sdk/acp/acptest"
)

// openSignedOut opens a session of the codex-shaped fake for p that its
// adapter refuses to open signed out: it stays (AwaitDevice), its status an
// error carrying the login with the device offer.
func (r *agentRig) openSignedOut(t *testing.T, p auth.Principal) SessionInfo {
	t.Helper()
	info, code, err := r.m.OpenAgentWith(p, AgentOpen{Cwd: "apps/x", Provider: "fake"})
	if err != nil || code != 200 {
		t.Fatalf("open: %d %v", code, err)
	}
	r.until(t, func(e SessionEvent) bool {
		return e.ID == info.ID && e.Type == agent.EvStatus && bytes.Contains(e.Data, []byte(`"device":{"method":"fake-device"`))
	})
	return info
}

// A Codex session signed out: its card's "Sign in with ChatGPT" runs the
// adapter's device code for the session's own person alone. The page and
// the code are in their answer and nowhere else — not the session's events,
// its log, another person's or an admin's answer, the workspace agent's;
// the login lands in the person's home as Codex writes it; the session the
// adapter refused opens, and a turn works.
func TestDeviceSigninGate(t *testing.T) {
	r, _, _ := signinRig(t, "--require-login --codex-auth --device-ms=300")
	alice := termAdmin("alice")
	info := r.openSignedOut(t, alice)

	// nobody but alice herself, and nothing about the code in the refusal
	bob := termAdmin("bob") // an admin, another person
	viewAs := alice
	viewAs.Via = "frame"
	byAgent := alice
	byAgent.Agent = "wsagent-1"
	owner := auth.Principal{Owner: true}
	for name, p := range map[string]auth.Principal{"an admin": bob, "a frame": viewAs, "her workspace agent": byAgent, "the root token": owner,
		"another person": {UserID: "carol", Via: "session", User: &users.User{ID: "carol", Role: users.RoleUser}}} {
		if _, code, err := r.m.DeviceSignin(p, info.ID); code != 403 || err == nil || strings.Contains(err.Error(), "FAKE") {
			t.Fatalf("%s started it: %d %v", name, code, err)
		}
	}

	_, as, _ := r.m.agentOf(info.ID)
	as.logf("the CLI printed, before xbin had it: FAKE-12345") // an adapter's stderr that names the code (the text log an admin may read)
	st, code, err := r.m.DeviceSignin(alice, info.ID)
	if err != nil || code != 202 || st.State != "waiting" || st.Device == nil {
		t.Fatalf("start: %d %v %+v", code, err, st)
	}
	as.logf("and again while it waits: FAKE-12345")
	if l, _ := r.m.AgentLog(info.ID); strings.Contains(l, "FAKE-12345") || strings.Count(l, deviceMask) != 2 {
		t.Fatalf("the session's text log holds the code:\n%s", l)
	}
	if st.Device.Code != "FAKE-12345" || st.Device.URL != "https://example.invalid/device" || !st.Device.Link || st.Until == 0 {
		t.Fatalf("the device code: %+v", st.Device)
	}
	if again, _, _ := r.m.DeviceSignin(alice, info.ID); again.Device == nil || again.Device.Code != "FAKE-12345" {
		t.Fatalf("asked again: %+v", again)
	}
	if _, code, _ := r.m.DeviceSigninState(bob, info.ID); code != 403 {
		t.Fatalf("an admin read it: %d", code)
	}

	waitFor(t, "the sign-in completes", func() bool {
		st, _, _ := r.m.DeviceSigninState(alice, info.ID)
		return st.State == "done"
	})
	if st, _, _ := r.m.DeviceSigninState(alice, info.ID); st.Device != nil {
		t.Fatal("the code outlived its sign-in")
	}
	b, err := os.ReadFile(filepath.Join(HomeDir(r.root, "alice"), ".codex", "auth.json"))
	if err != nil || !bytes.Contains(b, []byte(`"auth_mode": "chatgpt"`)) {
		t.Fatalf("the login in her home: %q %v", b, err)
	}
	r.until(t, func(e SessionEvent) bool {
		return e.ID == info.ID && e.Type == agent.EvStatus && edata(e.Event)["status"] == agent.StatusIdle
	})
	if ol := r.m.OwnLoginOf(HomeKey(alice), "fake"); ol == nil || ol.Via != "chatgpt" || ol.Tile != "apps/x" {
		t.Fatalf("Settings' word on her home login: %+v", ol)
	}
	if ol := r.m.OwnLoginOf(HomeKey(termAdmin("bob")), "fake"); ol != nil {
		t.Fatalf("bob's home: %+v", ol)
	}
	if _, err := r.m.AgentPrompt(context.Background(), info.ID, "hello"); err != nil {
		t.Fatalf("a turn after the sign-in: %v", err)
	}
	r.until(t, func(e SessionEvent) bool { return e.ID == info.ID && e.Type == agent.EvTurnEnd })

	all := seen(t, r.m, info.ID)
	if bytes.Contains(all, []byte("FAKE-12345")) || bytes.Contains(all, []byte(acptest.FakeJWT)) {
		t.Fatalf("an event holds the code or the token:\n%s", all)
	}
	if bytes.Contains(all, []byte(agent.EvElicitRequest)) {
		t.Fatal("the device code became a question in the session")
	}
	if l, _ := r.m.AgentLog(info.ID); strings.Contains(l, "FAKE-12345") {
		t.Fatal("the session's log holds the code")
	}
	r.endSession(t, info.ID)
}

// Cancel ends it: the adapter cancels its login, no login is written, the
// code is gone; a session's end ends one under way; a provider that has
// device codes switched off says so (refused).
func TestDeviceSigninCancelRefuse(t *testing.T) {
	r, _, _ := signinRig(t, "--require-login --codex-auth --device-ms=600000")
	alice := termAdmin("alice")
	info := r.openSignedOut(t, alice)
	if st, code, err := r.m.DeviceSignin(alice, info.ID); err != nil || code != 202 || st.Device == nil {
		t.Fatalf("start: %d %v", code, err)
	}
	if code, err := r.m.DeviceSigninCancel(alice, info.ID); err != nil || code != 0 {
		t.Fatalf("cancel: %d %v", code, err)
	}
	home := HomeDir(r.root, "alice")
	waitFor(t, "the adapter cancels its login", func() bool {
		_, err := os.Stat(filepath.Join(home, ".fakeacp", "login-cancelled"))
		return err == nil
	})
	if st, _, _ := r.m.DeviceSigninState(alice, info.ID); st.State != "none" || st.Device != nil {
		t.Fatalf("after cancel: %+v", st)
	}
	if _, err := os.Stat(filepath.Join(home, ".codex", "auth.json")); err == nil {
		t.Fatal("a cancelled sign-in wrote a login")
	}
	// again, then the session ends under it
	if st, _, _ := r.m.DeviceSignin(alice, info.ID); st.State != "waiting" {
		t.Fatalf("a second start: %+v", st)
	}
	_, as, _ := r.m.agentOf(info.ID)
	r.endSession(t, info.ID)
	waitFor(t, "the sign-in ends with its session", func() bool {
		v := deviceView(as, as.dev, "alice")
		return v.State == "failed" && v.Device == nil
	})

	t.Setenv(agent.FakeEnv, fakeBin+" --require-login --codex-auth --device-refuse")
	info = r.openSignedOut(t, alice)
	st, code, err := r.m.DeviceSignin(alice, info.ID)
	if err != nil || code != 202 && code != 200 || st.State != "failed" || !st.Refused || st.Device != nil {
		t.Fatalf("refused: %d %v %+v", code, err, st)
	}
	r.endSession(t, info.ID)
}

// A page that isn't the provider's own is never a link.
func TestDeviceSigninForeignPage(t *testing.T) {
	r, _, _ := signinRig(t, "--require-login --codex-auth --device-ms=600000 --device-url=https://example.invalid.evil.example/device")
	alice := termAdmin("alice")
	info := r.openSignedOut(t, alice)
	st, _, err := r.m.DeviceSignin(alice, info.ID)
	if err != nil || st.Device == nil || st.Device.Link || st.Device.URL != "https://example.invalid.evil.example/device" {
		t.Fatalf("a foreign page: %v %+v", err, st.Device)
	}
	_, _ = r.m.DeviceSigninCancel(alice, info.ID)
	r.endSession(t, info.ID)
}

// A ChatGPT workspace's access token saved for Codex (the fake with
// --codex-auth; its own `login --with-access-token` stands for codex's):
// the CLI's login takes it on stdin into the session's private CODEX_HOME
// before the adapter starts, and the agent signs in from that file. Not in
// the agent's environment, not handed through authenticate, not in the
// person's own directory, not in an event; masked in what the session keeps.
func TestSigninAccessToken(t *testing.T) {
	const tok = "at-FAKEfakeFAKEfakeFAKEfake-term-9a3e"
	r, f, _ := signinRig(t, "--require-login --codex-auth")
	f.put("alice", "fake", "Work token", "CODEX_ACCESS_TOKEN", signins.KindAccessToken, tok)
	alice := termAdmin("alice")
	info := r.openLLM(t, alice, AgentOpen{})
	if got := r.whoami(t, info.ID); got != "account: key …9a3e" {
		t.Fatalf("signed in with %q", got)
	}
	if v := r.agentEnv(t, info.ID, "CODEX_ACCESS_TOKEN"); v != "" {
		t.Fatalf("the agent's environment holds the token: %q", v)
	}
	private := r.agentEnv(t, info.ID, "CODEX_HOME")
	home := HomeDir(r.root, "alice")
	if private == "" || strings.HasPrefix(private, home) {
		t.Fatalf("CODEX_HOME: %q", private)
	}
	if b, err := os.ReadFile(filepath.Join(private, "auth.json")); err != nil || !bytes.Contains(b, []byte(tok)) || !bytes.Contains(b, []byte("personalAccessToken")) {
		t.Fatalf("the login's file: %q %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(home, ".codex", "auth.json")); err == nil {
		t.Fatal("the token's login is in the shared home")
	}
	if all := seen(t, r.m, info.ID); bytes.Contains(all, []byte("FAKEfakeFAKE")) {
		t.Fatal("an event holds the token")
	}
	if got := newRedactor(nil).mask("token " + tok); strings.Contains(got, "FAKEfake") {
		t.Fatalf("the at- shape isn't masked: %q", got)
	}
	r.endSession(t, info.ID)
	if _, err := os.Stat(private); !os.IsNotExist(err) {
		t.Fatalf("the private directory outlived the session (%v)", err)
	}
}

// The refusal to anyone but the session's own person comes first: another
// person learns nothing of which coding agent the session runs. That its
// agent has no device-code sign-in (409, naming the agent) is said to its
// own person alone.
func TestDeviceSigninGateHidesTheAgent(t *testing.T) {
	r, _, _ := signinRig(t, "") // an agent with no device-code sign-in (the fake offers one only as --codex-auth)
	alice := termAdmin("alice")
	info, code, err := r.m.OpenAgentWith(alice, AgentOpen{Cwd: "apps/x", Provider: "fake"})
	if err != nil || code != 200 {
		t.Fatalf("open: %d %v", code, err)
	}
	bob := termAdmin("bob")
	if _, code, err := r.m.DeviceSigninState(bob, info.ID); code != 403 || err == nil || strings.Contains(err.Error(), "no device-code") {
		t.Fatalf("another person on a session whose agent has no device sign-in: %d %v", code, err)
	}
	if _, code, err := r.m.DeviceSignin(bob, info.ID); code != 403 || err == nil || strings.Contains(err.Error(), "no device-code") {
		t.Fatalf("another person starting one there: %d %v", code, err)
	}
	if _, code, err := r.m.DeviceSigninState(alice, info.ID); code != 409 || err == nil || !strings.Contains(err.Error(), "no device-code") {
		t.Fatalf("its own person: %d %v", code, err)
	}
}
