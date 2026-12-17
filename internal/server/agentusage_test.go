package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/signins"
	"github.com/xbin-dev/xbin/internal/term"
	"github.com/xbin-dev/xbin/internal/users"
	"github.com/xbin-dev/xbin/sdk/acp"
)

// covers D360 — a person's coding agents' account and plan usage: on
// GET /agent/usage and the agent-usage event to that person alone — never
// an admin (alice and dave are admins here), view-as, another person, a
// tile's credentials, a terminal's or an agent session's token, or their
// workspace agent; a removed sign-in's last word is not answered.
func TestAgentUsagePersonOnly(t *testing.T) {
	h, s, _ := signinsServer(t)
	var published []events.Event
	ch, stop := s.Hub.Subscribe(nil)
	defer stop()
	s.Term.OnAccount = s.AgentUsage

	kept, _, err := s.Signins.Save("bob", "claude", "Personal", fakeSigninToken, true)
	if err != nil {
		t.Fatal(err)
	}
	pct := 64.0
	quota := acp.QuotaStatus{Pools: []acp.QuotaPool{{PoolID: "plan", Meters: []acp.QuotaMeter{{MeterID: "five_hour", UsedPercent: &pct}}}}}
	status := acp.AccountStatus{State: "authenticated", Accounts: []acp.Account{{Label: "Claude Max", Email: "bob@example.test", Organization: "Bob's Org", Active: true}}}
	home := term.AccountSnapshot{Key: "home:claude", Harness: "claude", Source: term.AccountHome}
	s.Term.NoteAccount("bob", home, acp.AccountReport{Status: &status})
	s.Term.NoteAccount("bob", home, acp.AccountReport{Quota: &quota})
	s.Term.NoteAccount("bob", term.AccountSnapshot{Key: "saved:" + kept.ID, Harness: "claude", Source: term.AccountSaved, Signin: kept.ID},
		acp.AccountReport{Status: &acp.AccountStatus{State: "authenticated", Accounts: []acp.Account{{Label: "Claude subscription", Description: "OAuth token"}}}})
	s.Term.NoteAccount("bob", term.AccountSnapshot{Key: "saved:si_gone", Harness: "claude", Source: term.AccountSaved, Signin: "si_gone"},
		acp.AccountReport{Quota: &quota})
	for range 4 {
		published = append(published, <-ch)
	}

	get := func(r *http.Request) (int, string) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	bob, alice := s.Auth.NewSession("bob", ""), s.Auth.NewSession("alice", "")
	c, b := get(withCookie("GET", "/api/xbin/agent/usage", "", bob))
	var view struct{ Usage []term.AccountSnapshot }
	if c != 200 || json.Unmarshal([]byte(b), &view) != nil || len(view.Usage) != 2 {
		t.Fatalf("bob's own: %d %s", c, b)
	}
	if view.Usage[0].Key != "home:claude" || view.Usage[0].Account.Email != "bob@example.test" || view.Usage[1].Key != "saved:"+kept.ID || strings.Contains(b, "si_gone") {
		t.Fatalf("bob's snapshots: %s", b)
	}
	// an admin who isn't bob: their own (none), never his
	if c, b := get(withCookie("GET", "/api/xbin/agent/usage", "", alice)); c != 200 || strings.Contains(b, "bob@example.test") || strings.Contains(b, "five_hour") {
		t.Fatalf("an admin read another person's: %d %s", c, b)
	}
	// someone else's session answers nothing
	if c, b := get(withCookie("GET", "/api/xbin/agent/usage?session=t-bob", "", alice)); c != 200 || !strings.Contains(b, `"key":""`) {
		t.Fatalf("another's session: %d %s", c, b)
	}
	// a terminal's (a session's) token naming bob, the root token (its own home: not bob's)
	for name, tok := range map[string]string{
		"a tile terminal's token":      s.Auth.MintTerminal("apps/x", "bob"),
		"a workspace terminal's token": s.Auth.MintTerminal("", "bob"),
		"the root token":               s.Auth.OwnerTokenValue(),
	} {
		r := httptest.NewRequest("GET", "/api/xbin/agent/usage", nil)
		r.Header.Set("Authorization", "Bearer "+tok)
		c, b := get(r)
		if strings.Contains(b, "bob@example.test") || (name != "the root token" && c != 403) {
			t.Errorf("%s: %d %s", name, c, b)
		}
	}
	// the handler holds on its own (were it reached past the route table)
	for name, p := range map[string]auth.Principal{
		"a frame":       {Component: "apps/x", Via: "frame", UserID: "bob"},
		"a tile's code": {Component: "apps/x", Via: "instance", UserID: "bob"},
		"view-as":       {UserID: "bob", Impersonator: "dave"},
		"a preview":     {UserID: "bob", Impersonator: auth.PreviewViewer},
		"a ws pty":      {Via: "terminal", UserID: "bob"},
		"their agent":   {UserID: "bob", Via: "delegate", Agent: "xbin/wsagent"},
	} {
		w := httptest.NewRecorder()
		s.apiAgentUsage(w, httptest.NewRequest("GET", "/agent/usage", nil).WithContext(auth.WithPrincipal(context.Background(), p)))
		if w.Code != 403 || strings.Contains(w.Body.String(), "bob@") {
			t.Errorf("%s reached the usage: %d %s", name, w.Code, w.Body.String())
		}
	}

	// the event: bob's own sockets alone
	ev := published[0]
	if ev.Type != "agent-usage" || ev.Component != "" {
		t.Fatalf("the event: %+v", ev)
	}
	if raw, _ := json.Marshal(ev); !strings.Contains(string(raw), "bob@example.test") || strings.Contains(string(raw), `"person"`) {
		t.Fatalf("the event's bytes: %s", raw)
	}
	bobP := auth.Principal{UserID: "bob", Via: "session", User: &users.User{ID: "bob", Role: users.RoleUser}}
	for name, p := range map[string]auth.Principal{
		"an admin":       {UserID: "dave", Via: "session", User: &users.User{ID: "dave", Role: users.RoleAdmin}},
		"the root token": {Owner: true},
		"view-as":        {UserID: "bob", Impersonator: "dave", User: bobP.User},
		"a preview":      {UserID: "bob", Impersonator: auth.PreviewViewer, User: bobP.User},
		"bob's frame":    {UserID: "bob", Component: "apps/x", Via: "frame", User: bobP.User},
		"bob's terminal": {UserID: "bob", Component: "apps/x", Via: "terminal", User: bobP.User},
		"a ws pty":       {UserID: "bob", Via: "terminal", User: bobP.User},
		"his agent":      {UserID: "bob", Via: "delegate", Agent: "xbin/wsagent", User: bobP.User},
		"another person": {UserID: "carol", Via: "session", User: &users.User{ID: "carol", Role: users.RoleUser}},
	} {
		if s.eventFilter(p)(ev) {
			t.Errorf("%s receives bob's agent-usage event", name)
		}
	}
	if !s.eventFilter(bobP)(ev) {
		t.Error("bob doesn't receive his own")
	}
	if !s.eventFilter(auth.Principal{Owner: true})(events.Event{Type: "agent-usage", Data: usageEvent{person: term.HomeKeyOf(signins.RootTokenUser)}}) {
		t.Error("the root token doesn't receive its own home's")
	}
}
