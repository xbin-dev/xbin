package term

import (
	"errors"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
)

// Who may end a session: its person in their own login, whatever level they
// still have on the tile; an admin; and through a tile's credential only a
// session of that very tile, while its person may still open a terminal
// there — never one of theirs on another tile.
func TestWhoMayEndASession(t *testing.T) {
	m := NewManager(t.TempDir(), nil)
	stub(m, "x1", "ana", "apps/x", time.Now())
	as := func(p auth.Principal, via, comp string) auth.Principal {
		p.Via, p.Component, p.TermRef = via, comp, map[string]string{"terminal": "ref"}[via]
		return p
	}
	ana, lost := termPerson("ana", "apps/x", "apps/y"), termPerson("ana", "apps/y")
	agent := lost
	agent.Agent = "tok"
	for _, tc := range []struct {
		name string
		p    auth.Principal
		may  bool
	}{
		{"ana", ana, true},
		{"ana, who lost the tile", lost, true},
		{"ana's workspace agent, after that", agent, false},
		{"a session of hers on the tile", as(ana, "terminal", "apps/x"), true},
		{"that session, after she lost the tile", as(lost, "terminal", "apps/x"), false},
		{"a session of hers on another tile", as(ana, "terminal", "apps/y"), false},
		{"the tile's page she has open", as(ana, "frame", "apps/x"), false},
		{"another tile's page she has open", as(ana, "frame", "apps/y"), false},
		{"another tile's backend", auth.Principal{Component: "apps/y", Via: "instance"}, false},
		{"bob, who may open the tile", termPerson("bob", "apps/x"), false},
		{"an admin", termAdmin("root"), true},
		{"a session of the admin's on the tile", as(termPerson("root", "apps/x"), "terminal", "apps/x"), false},
	} {
		if err := m.MayKill("x1", tc.p); (err == nil) != tc.may || err != nil && !errors.Is(err, ErrForbidden) {
			t.Errorf("%s: %v, want may=%v", tc.name, err, tc.may)
		}
	}
	if err := m.MayKill("nope", ana); !errors.Is(err, ErrNoSession) {
		t.Errorf("an unknown id: %v", err)
	}
}
