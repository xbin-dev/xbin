package term

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/signins"
)

// A session her workspace agent started comes up signed out (D267): the
// brief she approved is refused, and that is not the end of it — the
// session's row and its status change say it waits for her sign-in, the
// brief is held, and once she signs it in (her act on its card: the
// restart names her sign-in) the brief goes in, and the session works.
func TestSigninWaitHoldsTheBrief(t *testing.T) {
	r, f, _ := signinRig(t, "--require-login")
	f.put("alice", "fake", "Personal", "CLAUDE_CODE_OAUTH_TOKEN", signins.KindSetupToken, fakeSavedToken)
	alice := termAdmin("alice")
	t.Cleanup(auth.TestSealDelegate("xbin/wsagent"))
	r.m.AgentPolicy = delegation.OpenPolicy{}
	agentP := auth.Principal{UserID: "alice", User: alice.User, Via: "delegate", Agent: "xbin/wsagent"}
	const brief = "whoami — the brief she approved"
	info, _, code, err := r.m.OpenAgentPrompted(context.Background(), agentP, AgentOpen{Cwd: "apps/x", Provider: "fake", Mode: "ask",
		Delegate: &DelegateStart{Approved: true, Provider: "fake", Mode: "ask"}}, brief)
	if err != nil || code != 200 {
		t.Fatalf("the start: %d %v", code, err)
	}
	waiting := func(id string, want bool) SessionInfo {
		t.Helper()
		deadline := time.Now().Add(8 * time.Second)
		for {
			row, ok := r.m.Info(id)
			if ok && row.NeedsSignin == want {
				return row
			}
			if time.Now().After(deadline) {
				t.Fatalf("session %s: needsSignin never %v (%+v)", id, want, row)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	waiting(info.ID, true)
	// …and its status change says it, for whoever follows the session (the dock, the agent's backend)
	for deadline := time.After(8 * time.Second); ; {
		select {
		case st := <-r.status:
			if st.ID != info.ID || !st.NeedsSignin {
				continue
			}
		case <-deadline:
			t.Fatal("no status change said the session waits for her sign-in")
		}
		break
	}
	if held := r.m.sessionOf(info.ID).heldBrief(); held == nil || held.Text != brief {
		t.Fatalf("the brief, held: %+v", held)
	}
	// a session she opened herself shows her the card, and waits for nothing
	own := r.openLLM(t, alice, AgentOpen{Signin: SigninNone})
	if _, err := r.m.AgentPrompt(context.Background(), own.ID, "whoami"); err != nil {
		t.Fatal(err)
	}
	r.until(t, func(e SessionEvent) bool { return e.ID == own.ID && e.Type == agent.EvTurnEnd })
	time.Sleep(50 * time.Millisecond)
	if row, _ := r.m.Info(own.ID); row.NeedsSignin {
		t.Fatalf("her own session waits for her: %+v", row)
	}
	r.endSession(t, own.ID)

	// she signs it in on its card: the restart takes the brief along and sends it
	bound, _, code, err := r.m.RestartAgentSignin(alice, info.ID, "", "", true, nil, "", "si_Personal")
	if err != nil || code != 200 {
		t.Fatalf("her restart: %d %v", code, err)
	}
	said := r.turnSaid(t, bound.ID, "account: ")
	if !strings.Contains(said, "token …9f3e") {
		t.Fatalf("the brief's turn in the signed-in session said %q", said)
	}
	waiting(bound.ID, false)
	evs, _, _, _ := r.m.AgentEvents(bound.ID, 0)
	n := 0
	for _, e := range evs {
		if d := edata(e); e.Type == agent.EvMessageDelta && d["role"] == "user" && d["text"] == brief {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("the brief went into the signed-in session %d times", n)
	}
	if r.m.sessionOf(bound.ID).heldBrief() != nil {
		t.Fatal("the brief is still held after its turn ran")
	}
	r.endSession(t, bound.ID)
}

// sessionOf is the live session id (nil: none).
func (m *Manager) sessionOf(id string) *Session {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sessions[id]
}
