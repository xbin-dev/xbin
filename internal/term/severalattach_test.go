package term

import (
	"net/http/httptest"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
)

// A terminal's socket is its person's: no token of the session's own, nor of
// the one that opened it, attaches to it — on several tiles as on one. What
// else such a token does with its session, on the session's routes, it still
// does.
func TestNoTokenAttachesToATerminal(t *testing.T) {
	r := newSeveralRig(t, "apps/x", "apps/a")
	m := r.m
	ana := terminalOn("ana", "apps/x", "apps/a")
	hers := func(tok string) auth.Principal {
		p, ok := r.toks.TerminalPrincipal(tok)
		if !ok {
			t.Fatal("no such token")
		}
		p.User = ana.User
		return p
	}
	one, both := fakeSession(t, m, "ana", "apps/x"), fakeSession(t, m, "ana", "apps/x")
	m.mu.Lock()
	one.token = r.toks.MintTerminal("apps/x", "ana")
	both.token, both.others = r.toks.MintTerminal("apps/x", "ana"), []otherTile{{tile: "apps/a", token: r.toks.MintTerminal("apps/a", "ana")}}
	m.mu.Unlock()
	for name, s := range map[string]*Session{"on one tile": one, "on several": both} {
		for _, tok := range s.tokens() {
			p := hers(tok)
			w := httptest.NewRecorder()
			req := httptest.NewRequest("GET", "/ws/term?session="+s.ID, nil)
			m.ServeWS(w, req.WithContext(auth.WithPrincipal(req.Context(), p)))
			if w.Code != 403 {
				t.Errorf("%s, its token of %s attaches: %d %s", name, p.Component, w.Code, w.Body.String())
			}
			if err := m.MayDrive(s.ID, p); err != nil {
				t.Errorf("%s, its token of %s on the session's routes: %v", name, p.Component, err)
			}
		}
		if why := m.mayReattach(s, ana); why != "" {
			t.Errorf("%s, its person: %s", name, why)
		}
	}
}
