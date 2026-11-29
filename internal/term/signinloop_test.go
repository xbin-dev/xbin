package term

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/signins"
)

// The owner's loop, case (b): a session HE opened, with no saved sign-in
// at all yet, comes up signed out; he saves one on its card and the card
// restarts the session (POST …/restart, no sign-in named — what the page
// sent up to v0.3.86). The restarted session runs on it, its resumed
// transcript brings back no "signed out" status, and nothing waits.
func TestSigninLoopPersonsSessionNoneSavedBefore(t *testing.T) {
	r, f, _ := signinRig(t, "--require-login")
	alice := termAdmin("alice")
	own := r.openLLM(t, alice, AgentOpen{})
	if _, err := r.m.AgentPrompt(context.Background(), own.ID, "whoami"); err != nil {
		t.Fatal(err)
	}
	r.until(t, func(e SessionEvent) bool {
		return e.ID == own.ID && e.Type == agent.EvStatus && edata(e.Event)["status"] == agent.StatusError && edata(e.Event)["login"] != nil
	})
	f.put("alice", "fake", "Claude Code", "CLAUDE_CODE_OAUTH_TOKEN", signins.KindSetupToken, fakeSavedToken) // the card's save
	info, resumed, code, err := r.m.RestartAgent(alice, own.ID, "", "", true, nil)
	if err != nil || code != 200 {
		t.Fatalf("the card's restart: %d %v", code, err)
	}
	if got := r.turnSaidAfterIdle(t, info.ID); got != "account: token …9f3e" {
		t.Fatalf("the restarted session (resumed %v) signed in with %q", resumed, got)
	}
	if login := lastLogin(t, r.m, info.ID); login {
		t.Fatal("the restarted session's last status still says it is signed out")
	}
	r.endSession(t, info.ID)
}

// Case (b) with an older default that can't serve — expired: the new one he
// saves on the card is not the default (a second one never is), and a
// restart that names nothing asks for the default again. Up to v0.3.86 it
// came back signed out, the card again, and each round minted another
// sign-in ("Claude Code 2", "Claude Code 3"). Named on the restart — what
// the card does now — the one he just saved goes in.
func TestSigninLoopPersonsSessionStaleDefault(t *testing.T) {
	r, f, _ := signinRig(t, "--require-login")
	f.put("alice", "fake", "Claude Code", "CLAUDE_CODE_OAUTH_TOKEN", signins.KindSetupToken, fakeRefusedToken)
	f.set(func() { f.by["alice\x00fake"].ExpiresAt = time.Now().Add(-time.Hour).UnixMilli() })
	alice := termAdmin("alice")
	own := r.openLLM(t, alice, AgentOpen{})
	if row, _ := r.m.Info(own.ID); row.Signin == nil || row.Signin.Source == SigninSaved {
		t.Fatalf("an expired default went in: %+v", row.Signin)
	}
	f.add("alice", "fake", "Claude Code 2", "CLAUDE_CODE_OAUTH_TOKEN", signins.KindSetupToken, fakeSavedToken) // the card's save: not the default
	plain, _, code, err := r.m.RestartAgent(alice, own.ID, "", "", true, nil)
	if err != nil || code != 200 {
		t.Fatalf("restart: %d %v", code, err)
	}
	r.until(t, func(e SessionEvent) bool {
		return e.ID == plain.ID && e.Type == agent.EvStatus && edata(e.Event)["status"] == agent.StatusIdle
	})
	if row, _ := r.m.Info(plain.ID); row.Signin != nil && row.Signin.Source == SigninSaved {
		t.Fatalf("a restart naming nothing used a sign-in that isn't the default: %+v", row.Signin)
	}
	// what the card sends now: the one just saved, by name
	named, _, code, err := r.m.RestartAgentSignin(alice, plain.ID, "", "", true, nil, "", "si_Claude Code 2")
	if err != nil || code != 200 {
		t.Fatalf("the card's restart naming it: %d %v", code, err)
	}
	if got := r.turnSaidAfterIdle(t, named.ID); got != "account: token …9f3e" {
		t.Fatalf("the restart naming the new sign-in signed in with %q", got)
	}
	r.endSession(t, named.ID)
}

// turnSaidAfterIdle waits for session id's first idle, asks it whoami and
// answers what it said of its account.
func (r *agentRig) turnSaidAfterIdle(t *testing.T, id string) string {
	t.Helper()
	r.until(t, func(e SessionEvent) bool {
		return e.ID == id && e.Type == agent.EvStatus && edata(e.Event)["status"] == agent.StatusIdle
	})
	return r.whoami(t, id)
}

// lastLogin reports whether the last status session id logged carries the
// sign-in a client draws its card from.
func lastLogin(t *testing.T, m *Manager, id string) bool {
	t.Helper()
	evs, _, _, err := m.AgentEvents(id, 0)
	if err != nil {
		t.Fatal(err)
	}
	for i := len(evs) - 1; i >= 0; i-- {
		if evs[i].Type != agent.EvStatus {
			continue
		}
		var d struct {
			Login *struct{ Needed bool } `json:"login"`
		}
		_ = json.Unmarshal(evs[i].Data, &d)
		return d.Login != nil && d.Login.Needed
	}
	return false
}
