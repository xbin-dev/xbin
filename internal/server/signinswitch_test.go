package server

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/signins"
	"github.com/xbin-dev/xbin/internal/term"
	"github.com/xbin-dev/xbin/internal/users"
)

// covers D361 — the switch's two routes check who asks FIRST: GET
// /agent/signins?session= and POST /term/sessions/{id}/restart {signin}
// answer anyone but the session's own person exactly as they answer a
// made-up id — 403 with the same words for a credential that isn't a
// person's own (view-as, a frame, a tile's or a terminal's token, the root
// token, her workspace agent), 404 for another person (an admin too) — so
// knowing an id teaches nothing of the session or its sign-in; nothing
// they send ends it. Her own asks get the switch.
func TestSigninSwitchRoutesAskWhoFirst(t *testing.T) {
	bx, fake := realAgentBins(t)
	t.Setenv(agent.FakeEnv, fake)
	_, s := impServer(t)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "apps", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := term.NewManager(root, nil)
	m.BxPath = bx
	s.Term, s.Hub = m, events.NewHub()
	s.Signins = signins.New(signins.Options{Dir: filepath.Join(t.TempDir(), "signins"), AllowPlaintext: true})
	m.Signins, m.SigninDev = s.Signins, true
	if _, err := s.Auth.Users.Upsert(users.User{ID: "bob", Role: users.RoleAdmin}, "pw-bob-1"); err != nil {
		t.Fatal(err)
	}
	alice := auth.Principal{UserID: "alice", User: &users.User{ID: "alice", Role: users.RoleAdmin}}
	info, code, err := m.OpenAgentWith(alice, term.AgentOpen{Cwd: "apps/x", Provider: "fake"})
	if err != nil || code != 200 {
		t.Fatalf("open: %d %v", code, err)
	}
	defer func() {
		m.Kill(info.ID)
		for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			if _, ok := m.Info(info.ID); !ok {
				return
			}
		}
	}()
	get := func(p auth.Principal, id string) (int, string) {
		r := httptest.NewRequest("GET", "/agent/signins?session="+id, nil)
		w := httptest.NewRecorder()
		s.apiSigninsGet(w, r.WithContext(auth.WithPrincipal(context.Background(), p)))
		return w.Code, w.Body.String()
	}
	restart := func(p auth.Principal, id, use string) (int, string) {
		r := httptest.NewRequest("POST", "/term/sessions/"+id+"/restart", strings.NewReader(`{"signin":"`+use+`"}`))
		r.SetPathValue("id", id)
		w := httptest.NewRecorder()
		s.apiAgentRestart(w, r.WithContext(auth.WithPrincipal(context.Background(), p)))
		return w.Code, w.Body.String()
	}
	for what, c := range map[string]struct {
		p    auth.Principal
		want int
	}{
		"another person, an admin": {auth.Principal{UserID: "bob", User: &users.User{ID: "bob", Role: users.RoleAdmin}}, 404},
		"view-as":                  {auth.Principal{UserID: "alice", User: alice.User, Impersonator: "bob"}, 403},
		"a frame":                  {auth.Principal{UserID: "alice", User: alice.User, Via: "frame", Component: "apps/x"}, 403},
		"a tile's token":           {auth.Principal{Component: "apps/x", Via: "instance"}, 403},
		"a terminal's token":       {auth.Principal{UserID: "alice", User: alice.User, Via: "terminal", Component: "apps/x"}, 403},
		"the root token":           {auth.Principal{Owner: true}, 403},
		"her workspace agent":      {auth.Principal{UserID: "alice", User: alice.User, Via: "delegate", Agent: "xbin/wsagent"}, 403},
	} {
		c1, b1 := get(c.p, info.ID)
		c2, b2 := get(c.p, "0123456789abcdef")
		if c1 != c.want || c1 != c2 || b1 != b2 {
			t.Errorf("%s, GET ?session=: hers %d %s, none's %d %s", what, c1, b1, c2, b2)
		}
		for _, use := range []string{"si_0123", "home", "connector"} {
			c1, b1 := restart(c.p, info.ID, use)
			c2, b2 := restart(c.p, "0123456789abcdef", use)
			if c1 != c.want || c1 != c2 || b1 != b2 {
				t.Errorf("%s, restart {signin: %s}: hers %d %s, none's %d %s", what, use, c1, b1, c2, b2)
			}
		}
		if _, ok := m.Info(info.ID); !ok {
			t.Fatalf("%s ended her session", what)
		}
	}
	// hers: the switch, for that session
	c, b := get(alice, info.ID)
	var v struct {
		Switch *term.SigninSwitch `json:"switch"`
	}
	if c != 200 || json.Unmarshal([]byte(b), &v) != nil || v.Switch == nil || v.Switch.Session != info.ID || v.Switch.Harness != "fake" {
		t.Fatalf("her own: %d %s", c, b)
	}
	if c, _ := get(alice, "0123456789abcdef"); c != 404 {
		t.Fatalf("a session she doesn't have: %d", c)
	}
	// without ?session= the list is as it was (no switch)
	r := httptest.NewRequest("GET", "/agent/signins", nil)
	w := httptest.NewRecorder()
	s.apiSigninsGet(w, r.WithContext(auth.WithPrincipal(context.Background(), alice)))
	if w.Code != 200 || strings.Contains(w.Body.String(), `"switch"`) {
		t.Fatalf("the plain list: %d %s", w.Code, w.Body.String())
	}
}
