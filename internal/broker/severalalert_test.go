package broker

import (
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/users"
)

// An alert about a session on several tiles comes once. Whoever reads all of
// them, and an admin, is told which; another reader of its first tile how
// many; a reader of another of them alone, nothing, as of any alert on a
// tile they don't read.
func TestSeveralTilesAlert(t *testing.T) {
	b := testBroker(t)
	b.disk = &diskMon{alerts: []Alert{{Level: "warn", Kind: "oom", Tile: "apps/a", Message: "bob's on apps/a and 1 more tile",
		Several: &SeveralAlert{Tiles: []string{"apps/a", "apps/b"}, Message: "bob's on apps/a and apps/b"}}}}
	reads := func(id string, tiles ...string) auth.Principal {
		lv := map[string]string{}
		for _, x := range tiles {
			lv[x] = users.LevelRead
		}
		return auth.Principal{UserID: id, User: &users.User{ID: id, Role: users.RoleUser, Tiles: lv}, Via: "session"}
	}
	b.delegateHides = func(auth.Principal, string) bool { return false }
	agent := reads("bob", "apps/a", "apps/b")
	agent.Agent, agent.Via = "xbin/agent", "delegate"
	for who, c := range map[string]struct {
		p    auth.Principal
		want string
	}{
		"an admin":                     {auth.Principal{Owner: true}, "bob's on apps/a and apps/b"},
		"its person":                   {reads("bob", "apps/a", "apps/b"), "bob's on apps/a and apps/b"},
		"a reader of the first":        {reads("cy", "apps/a"), "bob's on apps/a and 1 more tile"},
		"a reader of the other":        {reads("dee", "apps/b"), ""},
		"the first tile's own backend": {auth.Principal{Component: "apps/a", Via: "instance"}, "bob's on apps/a and 1 more tile"},
		"its person's workspace agent": {agent, "bob's on apps/a and 1 more tile"},
	} {
		var got []string
		for _, a := range alertsFor(t, b, c.p) {
			if a.Kind == "oom" {
				got = append(got, a.Message)
			}
		}
		if c.want == "" && len(got) == 0 {
			continue
		}
		if len(got) != 1 || got[0] != c.want {
			t.Errorf("%s: %q, want %q once", who, got, c.want)
		}
	}
	if b.disk.alerts[0].Message != "bob's on apps/a and 1 more tile" {
		t.Error("the kept alert was changed")
	}
}
