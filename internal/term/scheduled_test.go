package term

import (
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/users"
)

// covers D346 — the owner as a scheduled act (auth.ScheduledPrincipal: Via
// cron, a person, no component) is never a person's own session to the
// sign-in rule: no saved sign-in goes into a scheduled job's run, whatever
// the person allows for sessions they open themselves.
func TestScheduledActCarriesNoSignin(t *testing.T) {
	u := &users.User{ID: "alice", Tiles: map[string]string{"apps/x": "terminal"}}
	sched := auth.Principal{UserID: "alice", User: u, Via: auth.ViaScheduled}
	if signinPerson(sched) {
		t.Fatal("a scheduled act passes for the person's own session")
	}
	if !signinPerson(auth.Principal{UserID: "alice", User: u, Via: "session"}) {
		t.Fatal("the person's own session doesn't")
	}
	var m Manager
	if why := m.signinBefore(sched, "apps/x", false, false); why != "a saved sign-in goes only into a session its person opened themselves" {
		t.Fatalf("the rule says %q", why)
	}
}

// covers D346 with D345 — a scheduled job's run: the session the
// scheduler opens (the owner as a scheduled act, the job's mark, xbin
// Agent hands-off, no sign-in) is no parent whose children carry the
// person's saved sign-in — whatever she chose for her own sessions'
// sub-agents — and it is no sub-agent itself.
func TestScheduledRunsChildrenCarryNoSignin(t *testing.T) {
	s, f := subSigninRig(t)
	alice := termAdmin("alice")
	sched := auth.Principal{UserID: "alice", User: alice.User, Via: auth.ViaScheduled}
	p := s.openXbin(t, sched, AgentOpen{Mode: "auto", Signin: SigninNone, Job: "j1"})
	row, _ := s.m.Info(p)
	if row.Job != "j1" || row.Parent != "" || row.Mode != "auto" || (row.Signin != nil && row.Signin.Source == SigninSaved) {
		t.Fatalf("the run's row: %+v", row)
	}
	parent, _, _ := s.m.agentOf(p)
	if why := subParentWhy(parent); why == "" {
		t.Fatal("a scheduled run passes for a session its person opened themselves")
	}
	before := len(f.used())
	text := s.tool(t, p, "agent_spawn", map[string]any{"task": "whoami", "wait_seconds": 20})
	id := childID(t, text)
	if !strings.Contains(text, "Runs on: the workspace's models (the person's sign-in isn't used: ") || strings.Contains(text, "account: token") || len(f.used()) != before {
		t.Fatalf("the child of a scheduled run: %q, uses %+v", text, f.used())
	}
	if crow, _ := s.m.Info(id); crow.Parent != p || (crow.Signin != nil && crow.Signin.Source == SigninSaved) || crow.Job != "" {
		t.Fatalf("the child's row: %+v", crow)
	}
}
