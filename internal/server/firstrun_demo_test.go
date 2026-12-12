package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/tempdemo"
	"github.com/xbin-dev/xbin/internal/users"
)

// demoServer: frServer as a temporary demo (XBIN_TEMP_DEMO) — the state in
// a directory of its own, as boot keeps it under .xbin/.
func demoServer(t *testing.T) (http.Handler, *Server, *users.Store, string) {
	t.Helper()
	h, s, st := frServer(t)
	dir := t.TempDir()
	d, err := tempdemo.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	s.TempDemo = d
	return h, s, st, dir
}

type frState struct{ Bootstrap, Demo bool }

func firstRunOf(t *testing.T, h http.Handler, sid string) frState {
	t.Helper()
	w := serve(h, frReq("GET", "/api/xbin/first-run", "", sid))
	var v frState
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &v) != nil {
		t.Fatalf("GET /first-run: %d %s", w.Code, w.Body.String())
	}
	return v
}

type probed struct {
	User  string
	Owner bool
	Admin bool
	Via   string
}

func probe(t *testing.T, h http.Handler, sid string) probed {
	t.Helper()
	var p probed
	w := serve(h, frReq("GET", "/api/xbin/probe", "", sid))
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &p) != nil {
		t.Fatalf("probe: %d %s", w.Code, w.Body.String())
	}
	return p
}

// link opens the sign-in link and answers the cookie it set.
func link(t *testing.T, h http.Handler, tok string) string {
	t.Helper()
	w := serve(h, httptest.NewRequest("GET", "/login?token="+tok, nil))
	if w.Code != http.StatusFound {
		t.Fatalf("the sign-in link: %d %s", w.Code, w.Body.String())
	}
	return sessionCookie(t, w)
}

// A temporary demo's first run is one call with nothing in it: the token's
// browser becomes an admin account that the call made, whose password
// nobody was told.
func TestDemoFirstRun(t *testing.T) {
	h, s, st, dir := demoServer(t)
	tok := s.Auth.OwnerTokenValue()
	if got := firstRunOf(t, h, tok); !got.Bootstrap || !got.Demo {
		t.Fatalf("the token's browser, no accounts, a demo: %+v", got)
	}
	w := serve(h, frReq("POST", "/api/xbin/first-run/demo", "", tok))
	if w.Code != http.StatusOK {
		t.Fatalf("the demo's first run: %d %s", w.Code, w.Body.String())
	}
	var out struct {
		User struct{ ID, Name, Role string }
	}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	if out.User.ID != "admin" || out.User.Role != users.RoleAdmin {
		t.Fatalf("answer: %s", w.Body.String())
	}
	sid := sessionCookie(t, w)
	if p := probe(t, h, sid); sid == tok || p.User != "admin" || p.Owner || !p.Admin || p.Via != "session" {
		t.Fatalf("the cookie is the account's own session: %+v", p)
	}
	u, ok := st.Get("admin")
	if !ok || !u.IsAdmin() || u.LastLoginVia != "demo" || u.LastLogin == 0 {
		t.Fatalf("the account: %+v", u)
	}
	// its password is nobody's: not answered, not kept, not a guessable one
	b, err := os.ReadFile(filepath.Join(dir, tempdemo.File))
	if err != nil {
		t.Fatal(err)
	}
	var kept map[string]string
	if err := json.Unmarshal(b, &kept); err != nil || len(kept) != 2 || kept["account"] != "admin" || kept["accountUid"] == "" || kept["accountUid"] != u.UID {
		t.Fatalf("the demo's state keeps which account is its own (id, uid) and nothing else here: %s", b)
	}
	for _, guess := range []string{"admin", "", "password", "demo"} {
		if _, ok := st.Verify("admin", guess); ok {
			t.Fatalf("the demo's account opens with %q", guess)
		}
	}
	if strings.Contains(w.Body.String(), "pass") {
		t.Fatalf("the answer names a password: %s", w.Body.String())
	}
	// the token stays what it was for bx
	br := httptest.NewRequest("GET", "/api/xbin/probe", nil)
	br.Header.Set("Authorization", "Bearer "+tok)
	if pw := serve(h, br); !strings.Contains(pw.Body.String(), `"owner":true`) {
		t.Fatalf("the owner token still works as a bearer: %s", pw.Body.String())
	}
}

// From then on the link leads to the same account, from any browser — and a
// browser still on the token is taken there by the sheet's call. Nothing
// makes a second account.
func TestDemoLinkSignsInAsTheAccount(t *testing.T) {
	h, s, st, _ := demoServer(t)
	tok := s.Auth.OwnerTokenValue()
	// before the account exists the link is the token's, as in any workspace
	if sid := link(t, h, tok); sid != tok {
		t.Fatal("no account yet: the link's cookie is the token (the sheet makes the account)")
	}
	if len(st.List()) != 0 {
		t.Fatal("opening the link made an account: only the sheet's call does")
	}
	if w := serve(h, frReq("POST", "/api/xbin/first-run/demo", "", tok)); w.Code != http.StatusOK {
		t.Fatalf("first run: %d %s", w.Code, w.Body.String())
	}
	// another browser, the same link
	sid := link(t, h, tok)
	if p := probe(t, h, sid); sid == tok || p.User != "admin" || p.Owner {
		t.Fatalf("the link signs in as the demo's account: %+v", p)
	}
	// a browser that still holds the token's cookie (another tab from before)
	if got := firstRunOf(t, h, tok); !got.Bootstrap || !got.Demo {
		t.Fatalf("a token cookie in a demo whose account exists goes through the sheet: %+v", got)
	}
	w := serve(h, frReq("POST", "/api/xbin/first-run/demo", "", tok))
	if w.Code != http.StatusOK {
		t.Fatalf("the sheet's call again: %d %s", w.Code, w.Body.String())
	}
	if p := probe(t, h, sessionCookie(t, w)); p.User != "admin" {
		t.Fatalf("…and ends as the same account: %+v", p)
	}
	if n := len(st.List()); n != 1 {
		t.Fatalf("%d accounts: the demo has one", n)
	}
	// the account's own session is in no bootstrap state
	if got := firstRunOf(t, h, sid); got.Bootstrap || !got.Demo {
		t.Fatalf("the account's session: %+v", got)
	}
}

// Who may: the owner token's browser session from this origin's own page,
// in a demo — as for the sheet's ordinary swap.
func TestDemoFirstRunCallers(t *testing.T) {
	h, s, st, _ := demoServer(t)
	tok := s.Auth.OwnerTokenValue()
	check := func(name string, r *http.Request, want int) {
		t.Helper()
		if w := serve(h, r); w.Code != want {
			t.Fatalf("%s: %d %s (want %d)", name, w.Code, w.Body.String(), want)
		} else if len(w.Result().Cookies()) > 0 {
			t.Fatalf("%s: a refusal sets no cookie", name)
		}
	}
	bearer := frReq("POST", "/api/xbin/first-run/demo", "", "")
	bearer.Header.Set("Authorization", "Bearer "+tok)
	check("bx's bearer", bearer, http.StatusForbidden)
	check("no credential", frReq("POST", "/api/xbin/first-run/demo", "", ""), http.StatusUnauthorized)
	for _, site := range []string{"cross-site", "same-site", "none"} {
		r := frReq("POST", "/api/xbin/first-run/demo", "", tok)
		r.Header.Set("Sec-Fetch-Site", site)
		want := http.StatusForbidden
		if site != "none" {
			want = http.StatusUnauthorized // a cross- or same-site fetch carrying the cookie reads as a tile's: the cookie is dropped first
		}
		check("Sec-Fetch-Site "+site, r, want)
	}
	for _, origin := range []string{"", "https://evil.example", "null"} {
		r := withCookie("POST", "/api/xbin/first-run/demo", "", tok)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		check("no Fetch Metadata, Origin "+origin, r, http.StatusForbidden)
	}
	if len(st.List()) != 0 {
		t.Fatal("a refused call made an account")
	}
	// a person's session is not the token's
	if w := serve(h, frReq("POST", "/api/xbin/first-run/demo", "", tok)); w.Code != http.StatusOK {
		t.Fatalf("first run: %d", w.Code)
	}
	if w := serve(h, frReq("POST", "/api/xbin/first-run/demo", "", s.Auth.NewSession("admin", "10.0.0.1"))); w.Code != http.StatusForbidden {
		t.Fatalf("an account's session: %d %s", w.Code, w.Body.String())
	}

	// not a demo: the route makes nothing, the link is the token's, and the
	// first-run answer says nothing of demos
	h2, s2, st2 := frServer(t)
	tok2 := s2.Auth.OwnerTokenValue()
	if w := serve(h2, frReq("POST", "/api/xbin/first-run/demo", "", tok2)); w.Code != http.StatusConflict {
		t.Fatalf("no demo: %d %s", w.Code, w.Body.String())
	}
	if len(st2.List()) != 0 {
		t.Fatal("no demo: an account was made")
	}
	if w := serve(h2, frReq("GET", "/api/xbin/first-run", "", tok2)); strings.Contains(w.Body.String(), "demo") {
		t.Fatalf("no demo: %s", w.Body.String())
	}
	makeAda(t, st2, users.User{ID: "admin"})
	if sid := link(t, h2, tok2); sid != tok2 {
		t.Fatal("no demo: the link never signs in as an account, whatever its name")
	}
}

// Only the account the demo made: accounts people made are theirs — the
// link stays the token's, and the knob signs nobody in as them.
func TestDemoNeverTakesAPersonsAccount(t *testing.T) {
	h, s, st, _ := demoServer(t)
	tok := s.Auth.OwnerTokenValue()
	makeAda(t, st, users.User{ID: "admin"}) // a person's account, with the very id a demo would make
	if got := firstRunOf(t, h, tok); got.Bootstrap {
		t.Fatalf("accounts the demo didn't make: no bootstrap state: %+v", got)
	}
	if w := serve(h, frReq("POST", "/api/xbin/first-run/demo", "", tok)); w.Code != http.StatusConflict {
		t.Fatalf("the sheet's call: %d %s", w.Code, w.Body.String())
	}
	if sid := link(t, h, tok); sid != tok {
		t.Fatal("the link signed in as a person's account")
	}
	if _, ok := st.Verify("admin", adaPass); !ok {
		t.Fatal("the person's password was changed")
	}
}

// The demo's account can stop being it: disabled, demoted or removed, the
// link is the token's again and nothing is made in its place while other
// accounts exist.
func TestDemoAccountGone(t *testing.T) {
	for _, c := range []struct {
		name string
		do   func(t *testing.T, st *users.Store)
	}{
		{"disabled", func(t *testing.T, st *users.Store) {
			u, _ := st.Get("admin")
			nu := *u
			nu.Disabled = true
			if _, err := st.Upsert(nu, ""); err != nil {
				t.Fatal(err)
			}
		}},
		{"demoted", func(t *testing.T, st *users.Store) {
			makeAda(t, st, users.User{}) // another admin first: the last one can't be demoted
			u, _ := st.Get("admin")
			nu := *u
			nu.Role = users.RoleUser
			if _, err := st.Upsert(nu, ""); err != nil {
				t.Fatal(err)
			}
		}},
		{"removed", func(t *testing.T, st *users.Store) {
			makeAda(t, st, users.User{})
			if _, err := st.Delete("admin"); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, s, st, _ := demoServer(t)
			tok := s.Auth.OwnerTokenValue()
			if w := serve(h, frReq("POST", "/api/xbin/first-run/demo", "", tok)); w.Code != http.StatusOK {
				t.Fatalf("first run: %d", w.Code)
			}
			c.do(t, st)
			before := len(st.List())
			if sid := link(t, h, tok); sid != tok {
				t.Fatal("the link signed in as an account that is no longer the demo's")
			}
			if got := firstRunOf(t, h, tok); got.Bootstrap {
				t.Fatalf("no bootstrap state: %+v", got)
			}
			if w := serve(h, frReq("POST", "/api/xbin/first-run/demo", "", tok)); w.Code != http.StatusConflict {
				t.Fatalf("the sheet's call: %d %s", w.Code, w.Body.String())
			}
			if len(st.List()) != before {
				t.Fatal("an account was made in its place")
			}
		})
	}
}

// A stop between recording the account and making it is picked up: the
// next call makes it.
func TestDemoRecordedButNotMade(t *testing.T) {
	h, s, st, _ := demoServer(t)
	tok := s.Auth.OwnerTokenValue()
	if err := s.TempDemo.SetAccount("admin", ""); err != nil {
		t.Fatal(err)
	}
	if sid := link(t, h, tok); sid != tok {
		t.Fatal("nothing to sign in as yet: the link is the token's")
	}
	if got := firstRunOf(t, h, tok); !got.Bootstrap {
		t.Fatalf("no accounts: the bootstrap state: %+v", got)
	}
	if w := serve(h, frReq("POST", "/api/xbin/first-run/demo", "", tok)); w.Code != http.StatusOK {
		t.Fatalf("the sheet's call: %d %s", w.Code, w.Body.String())
	}
	if _, ok := st.Get("admin"); !ok || len(st.List()) != 1 {
		t.Fatal("the account was not made")
	}
}

// With token sign-in turned off the link is refused in a demo as anywhere.
func TestDemoLinkRespectsTokenSignInOff(t *testing.T) {
	h, s, st, _ := demoServer(t)
	tok := s.Auth.OwnerTokenValue()
	if w := serve(h, frReq("POST", "/api/xbin/first-run/demo", "", tok)); w.Code != http.StatusOK {
		t.Fatalf("first run: %d", w.Code)
	}
	if err := st.SetTokenLoginDisabled(true); err != nil {
		t.Fatal(err)
	}
	if w := serve(h, httptest.NewRequest("GET", "/login?token="+tok, nil)); w.Code != http.StatusForbidden {
		t.Fatalf("the link with token sign-in off: %d", w.Code)
	}
	if w := serve(h, frReq("POST", "/api/xbin/first-run/demo", "", tok)); w.Code == http.StatusOK {
		t.Fatal("a token cookie signed in with token sign-in off")
	}
}
