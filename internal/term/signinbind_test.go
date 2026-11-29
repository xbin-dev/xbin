package term

import (
	"bytes"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/signins"
	"github.com/xbin-dev/xbin/internal/users"
)

// The loop the owner hit (D267): a session his workspace agent started,
// signed out, shows the sign-in card; he signs in there, the card restarts
// the session "to use your saved sign-in" — and the restart, giving it
// exactly what it carried, brings it back without one: signed out, the
// card again. His own act on that card names the sign-in for the restart,
// and then it goes in — judged by the rule, kept by a later restart, and
// named nowhere the agent reads. Nobody else can name one.
func TestSigninCardBindsAnAgentStartedSession(t *testing.T) {
	r, f, _ := signinRig(t, "--require-login")
	f.put("alice", "fake", "Personal", "CLAUDE_CODE_OAUTH_TOKEN", signins.KindSetupToken, fakeSavedToken)
	alice := termAdmin("alice")
	ag, code, err := r.m.OpenAgentWith(alice, AgentOpen{Cwd: "apps/x", Provider: "fake", Signin: SigninNone, origin: "xbin/wsagent"})
	if err != nil || code != 200 {
		t.Fatalf("open: %d %v", code, err)
	}
	idle := func(id string) SessionInfo {
		t.Helper()
		r.until(t, func(e SessionEvent) bool {
			return e.ID == id && e.Type == agent.EvStatus && edata(e.Event)["status"] == agent.StatusIdle
		})
		row, _ := r.m.Info(id)
		return row
	}
	idle(ag.ID)
	running := func(id string) {
		t.Helper()
		if _, ok := r.m.Info(id); !ok {
			t.Fatalf("a refused restart ended the session")
		}
	}
	// what used to happen: the card's restart named nothing, and none went in
	info, _, code, err := r.m.RestartAgent(alice, ag.ID, "", "", true, nil)
	if err != nil || code != 200 {
		t.Fatalf("restart: %d %v", code, err)
	}
	if row := idle(info.ID); row.Signin != nil && row.Signin.Source == SigninSaved {
		t.Fatalf("a restart nobody named a sign-in for got one: %+v", row.Signin)
	}
	// nobody but her names one: refused before the session ends
	for what, p := range map[string]auth.Principal{
		"her workspace agent": {UserID: "alice", User: alice.User, Via: "delegate", Agent: "xbin/wsagent"},
		"a terminal's token":  {UserID: "alice", User: alice.User, Via: "terminal", Component: "apps/x"},
		"view-as":             {UserID: "alice", User: alice.User, Via: "session", Impersonator: "root"},
	} {
		if _, _, code, err := r.m.RestartAgentSignin(p, info.ID, "", "", true, nil, "", "si_Personal"); err == nil || code != 403 {
			t.Errorf("%s named her sign-in for the restart: %d %v", what, code, err)
		}
		running(info.ID)
	}
	if _, _, code, err := r.m.RestartAgentSignin(alice, info.ID, "", "", true, nil, "", "si_gone"); err == nil || code != 404 {
		t.Fatalf("a sign-in she doesn't have: %d %v", code, err)
	}
	running(info.ID)
	// a tile that needs her trust: the card asks that first — the restart is refused, the session runs on
	f.set(func() { f.owner = "org:sales" })
	if _, _, code, err := r.m.RestartAgentSignin(alice, info.ID, "", "", true, nil, "", "si_Personal"); err == nil || code != 409 || !strings.Contains(err.Error(), "trust") {
		t.Fatalf("on a tile she hasn't trusted: %d %v", code, err)
	}
	running(info.ID)
	f.set(func() { f.owner = "" })

	// her act on the card: the sign-in goes in
	bound, _, code, err := r.m.RestartAgentSignin(alice, info.ID, "", "", true, nil, "", "si_Personal")
	if err != nil || code != 200 {
		t.Fatalf("restart naming her sign-in: %d %v", code, err)
	}
	row := idle(bound.ID)
	if row.Origin != OriginAgent || row.Signin == nil || row.Signin.Source != SigninSaved || row.Signin.Name != "" || row.Signin.ID != "" || row.Signin.Trust != nil {
		t.Fatalf("the bound session's row (her agent reads it): %+v", row.Signin)
	}
	if got := r.whoami(t, bound.ID); got != "account: token …9f3e" {
		t.Fatalf("the agent signed in with %q", got)
	}
	all := seen(t, r.m, bound.ID)
	if bytes.Contains(all, []byte("Personal")) || !bytes.Contains(all, []byte("as you chose for this session on its sign-in card")) {
		t.Fatalf("what the session says of its sign-in:\n%s", all)
	}
	if uses := f.used(); len(uses) != 1 || uses[0].Origin != "agent" || uses[0].Session != bound.ID {
		t.Fatalf("the use log: %+v", uses)
	}
	// a later restart nobody named one for keeps what it carried
	again, _, code, err := r.m.RestartAgent(alice, bound.ID, "", "", true, nil)
	if err != nil || code != 200 {
		t.Fatalf("restart: %d %v", code, err)
	}
	if row := idle(again.ID); row.Signin == nil || row.Signin.Source != SigninSaved || row.Signin.Name != "" {
		t.Fatalf("a later restart lost the sign-in she chose: %+v", row.Signin)
	}
	if all := seen(t, r.m, again.ID); !bytes.Contains(all, []byte("as you chose for this session on its sign-in card")) {
		t.Fatalf("the later restart's notice:\n%s", all)
	}
	r.endSession(t, again.ID)
}

// Her own session, signed in again on its card while an older default
// exists: the restart uses the sign-in she just saved, not the default.
func TestSigninCardNamesTheSavedOneOnHerOwnSession(t *testing.T) {
	r, f, _ := signinRig(t, "--require-login")
	f.put("alice", "fake", "Personal", "CLAUDE_CODE_OAUTH_TOKEN", signins.KindSetupToken, fakeSavedToken)
	alice := termAdmin("alice")
	own := r.openLLM(t, alice, AgentOpen{Signin: SigninNone})
	info, _, code, err := r.m.RestartAgentSignin(alice, own.ID, "", "", true, nil, "", "si_Personal")
	if err != nil || code != 200 {
		t.Fatalf("restart: %d %v", code, err)
	}
	r.until(t, func(e SessionEvent) bool {
		return e.ID == info.ID && e.Type == agent.EvStatus && edata(e.Event)["status"] == agent.StatusIdle
	})
	if row, _ := r.m.Info(info.ID); row.Signin == nil || row.Signin.Source != SigninSaved || row.Signin.Name != "Personal" {
		t.Fatalf("her own session's row: %+v", row.Signin)
	}
	r.endSession(t, info.ID)
}

// "Sign in on this tile only" runs the CLI's own sign-in in a shell of its
// own, and its login lands in that shell's $HOME. The agent session it is
// for stays on the home it started on (a restart keeps a tile's fresh
// home): judged anew — she trusted the tile meanwhile — the shell got her
// real home, the login went there, and the session never found it. The
// shell takes the session's home (?for=), read from the session, never a
// client's word; for nobody else's session, on no other tile. So does the
// ordinary shell the card's "Use a terminal instead" opens to run the
// CLI's login (no purpose): the same bug, the same rule.
func TestSigninShellTakesItsSessionsHome(t *testing.T) {
	m, tiles, store := homeRig(t)
	tiles.set("apps/bob", func(x *homeTile) { x.owner = "user:bob" })
	tiles.set("apps/other", func(x *homeTile) { x.owner = "user:bob" })
	alice := person("alice")
	alice.User.Tiles = map[string]string{"apps/*": users.LevelTerminal}
	s := fakeSession(t, m, "alice", "apps/bob")
	s.kind, s.home.plan = KindAgent, m.homePlanFor(alice, "apps/bob", false)
	if s.home.plan.mode != HomeFresh {
		t.Fatalf("the agent session's home on a tile she hasn't trusted: %q", s.home.plan.mode)
	}
	trustNow(t, store, tiles, "alice", "apps/bob")
	o := m.openOptsFor(alice, "apps/bob", "apps/bob", "", "", false)
	if o.home.mode != HomeOwn {
		t.Fatalf("a new shell on the tile she trusts since: %q", o.home.mode)
	}
	if code, err := m.signinShellFor(alice, &o, "apps/bob", s.ID); err != nil || o.home.mode != HomeFresh || !o.home.kept {
		t.Fatalf("the sign-in's shell for her session: %d %v, home %q", code, err, o.home.mode)
	}
	if loginKey("alice", o.home) != s.loginKey() || s.loginKey() == "alice" {
		t.Fatalf("the shell's login hint is kept under %q, the session's under %q", loginKey("alice", o.home), s.loginKey())
	}
	// "Use a terminal instead": an ordinary shell (no purpose) for her session — the same home, by the same rule
	sh := m.openOptsFor(alice, "apps/bob", "apps/bob", "", "", false)
	if code, err := m.signinShellFor(alice, &sh, "apps/bob", s.ID); err != nil || sh.home.mode != HomeFresh || !sh.home.kept || sh.purpose != "" {
		t.Fatalf("the terminal for her session's login: %d %v, home %q, purpose %q", code, err, sh.home.mode, sh.purpose)
	}
	// …only ever narrower: a session on her real home leaves a shell to the rule
	own := fakeSession(t, m, "alice", "apps/bob")
	own.kind, own.home.plan = KindAgent, m.homePlanFor(alice, "apps/bob", false)
	if own.home.plan.mode != HomeOwn {
		t.Fatalf("an agent session on the tile she trusts: %q", own.home.plan.mode)
	}
	wide := m.openOptsFor(alice, "apps/bob", "apps/bob", "", "", false)
	if code, err := m.signinShellFor(alice, &wide, "apps/bob", own.ID); err != nil || wide.home.mode != HomeOwn || wide.home.kept {
		t.Fatalf("a shell for a session on her real home: %d %v, home %q (kept %v)", code, err, wide.home.mode, wide.home.kept)
	}
	dial := func(q string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/ws/term?"+q, nil)
		r = r.WithContext(auth.WithPrincipal(r.Context(), alice))
		w := httptest.NewRecorder()
		m.ServeWS(w, r)
		return w
	}
	bobs := fakeSession(t, m, "bob", "apps/bob")
	bobs.kind = KindAgent
	shell := fakeSession(t, m, "alice", "apps/bob") // hers, a shell
	for q, want := range map[string]int{
		"cwd=apps/bob&purpose=signin&for=" + bobs.ID: 404, // someone else's session
		"cwd=apps/bob&for=" + bobs.ID:                404, // …an ordinary shell's too
		"cwd=apps/bob&purpose=signin&for=nosuch":     404,
		"cwd=apps/bob&for=" + shell.ID:               404, // not an agent session
		"cwd=apps/other&purpose=signin&for=" + s.ID:  400, // on another tile
		"cwd=apps/other&for=" + s.ID:                 400,
	} {
		if w := dial(q); w.Code != want {
			t.Errorf("%s: %d %s, want %d", q, w.Code, strings.TrimSpace(w.Body.String()), want)
		}
	}
	if n := len(m.sorted()); n != 4 {
		t.Fatalf("%d sessions: a refused dial started one", n)
	}
}
