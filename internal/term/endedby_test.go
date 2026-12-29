package term

// covers D441 — endedby.go: a session that somebody else than its person
// ends says who in its last words, an agent's and a terminal's, on one tile
// and on several; its person hears of it once. Their own end says nothing
// more than that it is over, where an agent that ended by itself says so.

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/users"
)

func TestAnAgentSessionSaysWhoEndedIt(t *testing.T) {
	admin := adminPerson("root")
	admin.User.Name = "Ada Admin"
	for name, c := range map[string]struct {
		p    auth.Principal
		says string
	}{
		"an admin":               {admin, "Ada Admin, an admin, ended this session."},
		"the console's page":     {auth.Principal{Component: "tiles/admin", Via: "frame", UserID: "root"}, "root, an admin, ended this session."},
		"a tile with xbin:admin": {auth.Principal{Component: "tiles/admin", Via: "instance"}, "tiles/admin ended this session."},
		"its own person":         {auth.Principal{UserID: "owner"}, ""},
		"nobody":                 {},
	} {
		t.Run(name, func(t *testing.T) {
			r := newAgentRig(t)
			var heard []EndedBy
			r.m.OnEndedBy = func(e EndedBy) { heard = append(heard, e) }
			id := openFake(t, r, "")
			s, _, err := r.m.agentOf(id)
			if err != nil {
				t.Fatal(err)
			}
			if name == "a tile with xbin:admin" { // (a session of the root token's is that home's own)
				s.homeKey = "bob"
			}
			owner := s.homeKey
			if name == "nobody" {
				s.kill() // (its process ends)
			} else if !r.m.KillBy(id, c.p) {
				t.Fatal("there is no such session")
			}
			<-s.agent.gone
			var last struct{ Status, Detail, Why string }
			evs, _ := s.agent.log.Since(0)
			for _, e := range evs {
				if e.Type == agent.EvStatus {
					last.Detail, last.Why = "", ""
					_ = json.Unmarshal(e.Data, &last)
				}
			}
			if c.says == "" {
				crash := strings.HasPrefix(last.Detail, "the agent process ended")
				if last.Status != agent.StatusExited || last.Why != "" || crash != (name == "nobody") || !crash && last.Detail != "" || len(heard) != 0 {
					t.Fatalf("its last status %+v, told of %+v", last, heard)
				}
				return
			}
			if last.Status != agent.StatusExited || last.Why != c.says || last.Detail != "" {
				t.Errorf("its last status is %+v", last)
			}
			if len(heard) != 1 || heard[0].User != owner || heard[0].ID != id || heard[0].Tile != "apps/x" || heard[0].Kind != KindAgent || heard[0].Why != c.says {
				t.Errorf("told of %+v", heard)
			}
			r.m.KillBy(id, c.p)
			if len(heard) != 1 {
				t.Errorf("a second press told it again: %+v", heard)
			}
		})
	}
}

func TestATerminalSaysWhoEndedIt(t *testing.T) {
	m := NewManager(t.TempDir(), nil)
	var heard []EndedBy
	m.OnEndedBy = func(e EndedBy) { heard = append(heard, e) }
	s := fakeSession(t, m, "bob", "apps/a")
	s.others = []otherTile{{tile: "apps/b"}}
	m.KillBy(s.ID, auth.Principal{UserID: "root", User: &users.User{ID: "root", Role: users.RoleAdmin}})
	waitGone(t, m, s.ID)
	out := s.hub.Tail(4096)
	if !strings.Contains(string(out), "[xbin] root, an admin, ended this session.") {
		t.Errorf("the terminal ends with %q", out)
	}
	if len(heard) != 1 || heard[0].User != "bob" || strings.Join(heard[0].Others, " ") != "apps/b" || heard[0].Watched {
		t.Errorf("told of %+v", heard)
	}
	mine := fakeSession(t, m, "bob", "apps/a")
	m.KillBy(mine.ID, person("bob"))
	waitGone(t, m, mine.ID)
	if len(heard) != 1 {
		t.Errorf("their own end is told: %+v", heard)
	}
}
