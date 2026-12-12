package server

// What an independent review of D304's first form broke, kept as tests:
// the demo knew its account by id alone, made it with an Upsert that
// replaces, opened a session per hit of the link, and handed out sessions
// that outlived the link.

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/tempdemo"
	"github.com/xbin-dev/xbin/internal/users"
)

func demoFirstRun(t *testing.T, h http.Handler, tok string) string {
	t.Helper()
	w := serve(h, frReq("POST", "/api/xbin/first-run/demo", "", tok))
	if w.Code != http.StatusOK {
		t.Fatalf("first run: %d %s", w.Code, w.Body.String())
	}
	return sessionCookie(t, w)
}

// An id is given out again. An `admin` that a person makes after the
// demo's was removed is theirs: the link is the token's, the sheet's call
// refuses, and nothing is signed in to it — with other accounts around, or
// with none.
func TestDemoNeverTakesARemadeAccount(t *testing.T) {
	for _, others := range []bool{true, false} {
		h, s, st, _ := demoServer(t)
		tok := s.Auth.OwnerTokenValue()
		demoFirstRun(t, h, tok)
		if others {
			makeAda(t, st, users.User{ID: "bob"}) // a second admin, who then does the rest
		}
		if _, err := st.Delete("admin"); err != nil {
			t.Fatal(err)
		}
		const theirs = "a-person-chose-this-one"
		if _, err := st.Upsert(users.User{ID: "admin", Name: "a person's", Role: users.RoleAdmin}, theirs); err != nil {
			t.Fatalf("re-making admin: %v", err)
		}
		if sid := link(t, h, tok); sid != tok {
			t.Fatalf("others=%v: the link signed in as an account a person made (%+v)", others, probe(t, h, sid))
		}
		if got := firstRunOf(t, h, tok); got.Bootstrap {
			t.Fatalf("others=%v: the sheet is offered for a person's account: %+v", others, got)
		}
		if w := serve(h, frReq("POST", "/api/xbin/first-run/demo", "", tok)); w.Code != http.StatusConflict {
			t.Fatalf("others=%v: the sheet's call for a re-made admin: %d %s", others, w.Code, w.Body.String())
		}
		if _, ok := st.Verify("admin", theirs); !ok {
			t.Fatalf("others=%v: the person's password was changed", others)
		}
	}
}

// …while the demo's own account, removed with nothing left, is the
// bootstrap state again: the next visit makes a new one, with a new uid.
func TestDemoAccountRemadeWhenNoneIsLeft(t *testing.T) {
	h, s, st, _ := demoServer(t)
	tok := s.Auth.OwnerTokenValue()
	demoFirstRun(t, h, tok)
	_, first := s.TempDemo.Account()
	if _, err := st.Delete("admin"); err != nil {
		t.Fatal(err)
	}
	if sid := link(t, h, tok); sid != tok {
		t.Fatal("no account: the link is the token's")
	}
	if got := firstRunOf(t, h, tok); !got.Bootstrap {
		t.Fatalf("no accounts at all: the bootstrap state: %+v", got)
	}
	demoFirstRun(t, h, tok)
	if id, second := s.TempDemo.Account(); id != "admin" || second == "" || second == first {
		t.Fatalf("the new account is recorded as the demo's, by its own uid: %q %q (was %q)", id, second, first)
	}
}

// The demo's account is the workspace's first account or nothing: an
// `admin` that somebody makes at the very moment the demo does is never
// written over.
func TestDemoFirstAccountReplacesNobodys(t *testing.T) {
	for i := 0; i < 100; i++ {
		h, s, st, dir := demoServer(t)
		tok := s.Auth.OwnerTokenValue()
		file := filepath.Join(dir, tempdemo.File)
		var wg sync.WaitGroup
		wg.Add(1)
		go func() { // a person: makes `admin` the moment the demo has recorded that it is making one
			defer wg.Done()
			for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); {
				if _, err := os.Stat(file); err == nil {
					_, _ = st.Upsert(users.User{ID: "admin", Role: users.RoleAdmin, Name: "a person"}, adaPass)
					return
				}
			}
		}()
		w := serve(h, frReq("POST", "/api/xbin/first-run/demo", "", tok))
		wg.Wait()
		u, _ := st.Get("admin")
		_, persons := st.Verify("admin", adaPass)
		switch {
		case u == nil:
			t.Fatalf("try %d: no account at all (%d)", i, w.Code)
		case w.Code == http.StatusConflict && (u.Name != "a person" || !persons):
			t.Fatalf("try %d: the demo stood back, and the person's account is not theirs: %+v", i, u)
		case w.Code == http.StatusOK && u.Name == "admin" && persons:
			t.Fatalf("try %d: the demo's account opens with a person's password", i)
		case w.Code != http.StatusOK && w.Code != http.StatusConflict:
			t.Fatalf("try %d: %d %s", i, w.Code, w.Body.String())
		}
		// 200 and the person's Upsert landed after: an update of the demo's
		// account by someone who may (they hold the store) — not a takeover
		// by the demo
	}
}

// Many first calls and link hits at once: one account, every call signed
// in as it (run with -race).
func TestDemoConcurrentFirstCalls(t *testing.T) {
	h, s, st, _ := demoServer(t)
	tok := s.Auth.OwnerTokenValue()
	var wg sync.WaitGroup
	codes := make(chan int, 64)
	for i := 0; i < 32; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			codes <- serve(h, frReq("POST", "/api/xbin/first-run/demo", "", tok)).Code
		}()
		go func() {
			defer wg.Done()
			_ = serve(h, httptest.NewRequest("GET", "/login?token="+tok, nil))
			_ = serve(h, frReq("GET", "/api/xbin/first-run", "", tok))
		}()
	}
	wg.Wait()
	close(codes)
	for c := range codes {
		if c != http.StatusOK {
			t.Fatalf("a concurrent first call: %d", c)
		}
	}
	if n := len(st.List()); n != 1 {
		t.Fatalf("%d accounts after concurrent first calls", n)
	}
}

// The link, opened again in a browser it already signed in, keeps that
// session: no second one, no new sign-in stamp.
func TestDemoLinkKeepsItsSession(t *testing.T) {
	h, s, st, _ := demoServer(t)
	tok := s.Auth.OwnerTokenValue()
	demoFirstRun(t, h, tok)
	sid := link(t, h, tok)
	u, _ := st.Get("admin")
	stamp, before := u.LastLogin, len(s.Auth.Sessions())
	for i := 0; i < 50; i++ {
		r := httptest.NewRequest("GET", "/login?token="+tok, nil)
		r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: sid})
		w := serve(h, r)
		if w.Code != http.StatusFound || sessionCookie(t, w) != sid {
			t.Fatalf("hit %d: %d, a different session", i, w.Code)
		}
	}
	if n := len(s.Auth.Sessions()); n != before {
		t.Fatalf("%d sessions after 50 more opens of the link in the same browser, %d before", n, before)
	}
	if u, _ := st.Get("admin"); u.LastLogin != stamp {
		t.Fatal("the sign-in was stamped again")
	}
	// the account's own session (a password) is not the link's: the link signs in beside it
	own := s.Auth.NewSession("admin", "10.0.0.9")
	r := httptest.NewRequest("GET", "/login?token="+tok, nil)
	r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: own})
	if w := serve(h, r); sessionCookie(t, w) == own || sessionCookie(t, w) == tok {
		t.Fatal("the link reused a session it did not open")
	}
}

// What the link signed in ends when the link does. Elsewhere the link's
// cookie IS the token, so rotating it or turning token sign-in off cuts
// off every browser a leaked link reached; a demo keeps that.
func TestDemoSessionsEndWithTheLink(t *testing.T) {
	// the baseline, no demo: the link's cookie dies with the token
	h0, s0, _ := frServer(t)
	c0 := link(t, h0, s0.Auth.OwnerTokenValue())
	if _, err := s0.Auth.RotateOwnerToken(); err != nil {
		t.Fatal(err)
	}
	if w := serve(h0, frReq("GET", "/api/xbin/probe", "", c0)); w.Code != http.StatusUnauthorized {
		t.Fatalf("baseline: a link cookie after rotation: %d", w.Code)
	}

	for _, how := range []string{"rotate", "token sign-in off"} {
		h, s, st, _ := demoServer(t)
		tok := s.Auth.OwnerTokenValue()
		sheet := demoFirstRun(t, h, tok)      // the browser the sheet signed in
		leaked := link(t, h, tok)             // whoever else got hold of the link
		own := s.Auth.NewSession("admin", "") // the account, signed in with a password of its own
		switch how {
		case "rotate":
			if _, err := s.Auth.RotateOwnerToken(); err != nil {
				t.Fatal(err)
			}
		default:
			if err := st.SetTokenLoginDisabled(true); err != nil {
				t.Fatal(err)
			}
		}
		for name, sid := range map[string]string{"the sheet's session": sheet, "the link's session": leaked} {
			if w := serve(h, frReq("GET", "/api/xbin/probe", "", sid)); w.Code != http.StatusUnauthorized {
				t.Fatalf("%s: %s is still the demo's admin: %d %s", how, name, w.Code, w.Body.String())
			}
		}
		if p := probe(t, h, own); p.User != "admin" {
			t.Fatalf("%s: the account's own session ended too: %+v", how, p)
		}
	}
}

// The sign-in page says how a demo's person gets back in — they have no
// password to type there — and says it only where that is true.
func TestDemoSignInPageNamesTheLink(t *testing.T) {
	page := func(h http.Handler) string {
		w := serve(h, httptest.NewRequest("GET", "/login", nil))
		if w.Code != http.StatusOK {
			t.Fatalf("the sign-in page: %d", w.Code)
		}
		return w.Body.String()
	}
	const words = "temporary demo workspace"
	h, s, st, _ := demoServer(t)
	tok := s.Auth.OwnerTokenValue()
	if strings.Contains(page(h), words) {
		t.Fatal("no account yet: nothing to get back in to")
	}
	demoFirstRun(t, h, tok)
	if !strings.Contains(page(h), words) {
		t.Fatal("a demo whose account the link signs in to: the page names the link")
	}
	if strings.Contains(page(h), tok) {
		t.Fatal("the sign-in page shows the token")
	}
	if err := st.SetTokenLoginDisabled(true); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(page(h), words) {
		t.Fatal("token sign-in is off: the link it names would be refused")
	}
	// an ordinary workspace says nothing of demos
	h2, _, st2 := frServer(t)
	makeAda(t, st2, users.User{})
	if strings.Contains(page(h2), words) {
		t.Fatal("no demo: the page speaks of one")
	}
}
