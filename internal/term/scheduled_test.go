package term

import (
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
