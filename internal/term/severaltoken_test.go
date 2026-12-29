package term

import (
	"path/filepath"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/users"
)

// A session's token that asks for a tile the session isn't on is told that,
// not that its person's account lacks a right it may well have; whether it
// does isn't said. On a tile of the session's own the account is what is
// missing, and so it is for whoever is signed in.
func TestATokenRefusedATileOfAnotherSession(t *testing.T) {
	r := newSeveralRig(t, "apps/x", "apps/a", "apps/b", "apps/r")
	m := r.m
	access := func(tiles map[string]string) *users.Access {
		t.Helper()
		st, err := users.Open(filepath.Join(t.TempDir(), "users.json"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.Upsert(users.User{ID: "ana", Role: users.RoleUser, TermAPI: true, Tiles: tiles}, "password1"); err != nil {
			t.Fatal(err)
		}
		acc, _ := st.Access("ana")
		return acc
	}
	const T, R = users.LevelTerminal, users.LevelRead
	hers := access(map[string]string{"apps/x": T, "apps/a": T, "apps/b": T, "apps/r": R})
	ana := auth.Principal{UserID: "ana", Via: "session", Access: hers}
	of := func(s *Session, tile string) auth.Principal {
		t.Helper()
		p, ok := r.toks.TerminalPrincipal(s.tokenOn(tile))
		if !ok {
			t.Fatalf("no token on %s", tile)
		}
		p.Access = hers
		return p
	}
	one, both := fakeSession(t, m, "ana", "apps/x"), fakeSession(t, m, "ana", "apps/x")
	m.mu.Lock()
	one.token = r.toks.MintTerminal("apps/x", "ana")
	both.token, both.others = r.toks.MintTerminal("apps/x", "ana"), []otherTile{{tile: "apps/a", token: r.toks.MintTerminal("apps/a", "ana")}}
	m.mu.Unlock()
	lost := of(both, "apps/x")
	lost.Access = access(map[string]string{"apps/x": T, "apps/a": R}) // her level on apps/a was taken
	for _, c := range []struct {
		name  string
		p     auth.Principal
		tiles []string
		want  string
	}{
		{"a tile beside its own", of(one, "apps/x"), []string{"apps/x", "apps/a"}, "apps/a: " + notOnIts},
		{"another tile alone", of(one, "apps/x"), []string{"apps/a"}, notOnIts},
		{"another tile first", of(one, "apps/x"), []string{"apps/a", "apps/x"}, "apps/a: " + notOnIts},
		{"one its person only reads", of(one, "apps/x"), []string{"apps/x", "apps/r"}, "apps/r: " + notOnIts},
		{"a third for a session on two", of(both, "apps/a"), []string{"apps/x", "apps/a", "apps/b"}, "apps/b: " + notOnIts},
		{"one of its own that was taken from its person", lost, []string{"apps/x", "apps/a"}, "apps/a: " + noTerminalLevel},
		{"its person, signed in, on one they only read", ana, []string{"apps/x", "apps/r"}, "apps/r: " + noTerminalLevel},
	} {
		info, code, err := m.OpenAgentWith(c.p, AgentOpen{Cwd: c.tiles[0], Tiles: c.tiles, Provider: "fake"})
		if err == nil {
			r.end(t, info.ID)
		}
		if code != 403 || err == nil || err.Error() != c.want {
			t.Errorf("%s: %d %v, want %q", c.name, code, err, c.want)
		}
	}
}
