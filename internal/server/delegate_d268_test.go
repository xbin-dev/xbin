package server

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/signins"
	"github.com/xbin-dev/xbin/internal/term"
	sdkacp "github.com/xbin-dev/xbin/sdk/acp"
)

// d268World is a world where alice has a saved Claude Code sign-in and the
// connector's rule is rule for every harness: a start of hers that her
// agent files, and the approve route as her own session.
func d268World(t *testing.T, rule string) (w *dWorld, ask func() delegation.Request, approve func(id, body string) (int, string), stored func(id string) delegation.Request, signin string, others *[]string) {
	t.Helper()
	w = delegateWorld(t)
	alice := delegateCred("d-alice")
	w.s.Signins = signins.New(signins.Options{Dir: filepath.Join(t.TempDir(), "signins"), AllowPlaintext: true})
	var editors []string
	owner := ""
	w.s.Term.Signins, w.s.Term.SigninDev = w.s.Signins, true
	w.s.Term.SigninSource = testSource(&owner, &editors)
	saved := startLLMOf
	startLLMOf = func(_ *Server, _ auth.Principal, _ string, provs []agent.Provider, _ ...string) map[string]*term.ProviderLLM {
		out := map[string]*term.ProviderLLM{}
		for _, p := range provs {
			// the home was seen signed out: under own-first the row says the connector serves, though a
			// person's own session would run on their saved sign-in
			use := map[string]string{sdkacp.UseConnector: "connector", sdkacp.UseOwnFirst: "connector", sdkacp.UseOwn: "own"}[rule]
			f := false
			out[p.ID] = &term.ProviderLLM{Use: use, Connector: true, Rule: rule, SignedIn: &f}
		}
		return out
	}
	t.Cleanup(func() { startLLMOf = saved })
	sg, _, err := w.s.Signins.Save("alice", "claude", "Personal", fakeSigninToken, false)
	if err != nil {
		t.Fatal(err)
	}
	sid := w.s.Auth.NewSession("alice", "")
	own := func(r *http.Request) { r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: sid}) }
	ask = func() delegation.Request {
		return w.ask(alice, "POST", "/api/xbin/term/sessions", `{"cwd":"apps/x","kind":"agent","provider":"claude","prompt":"p"}`)
	}
	approve = func(id, body string) (int, string) {
		rec := w.do(w.full, "POST", "/api/xbin/delegate/requests/"+id+"/approve", body, own)
		return rec.Code, rec.Body.String()
	}
	stored = func(id string) delegation.Request { r, _ := w.store.Request("alice", id); return r }
	return w, ask, approve, stored, sg.ID, &editors
}

// seenOf is the seen an approval from this version's sheet says: the sign-in
// it showed and the network.
func seenOf(r delegation.Request) string {
	s, _ := r.Preview["session"].(map[string]any)
	id, _ := s["signInId"].(string)
	net, _ := s["net"].(string)
	b, _ := json.Marshal(map[string]any{"signInId": id, "net": net, "textLen": 1})
	return string(b)
}

// covers D268 — approving a start is accepting that it uses the sign-in its
// sheet named: an approval that knows "signin-with-start" carries the
// offered sign-in unless it says signin: false, held to the sign-in the
// sheet showed; an older client's approval (absent: no sign-in) means what
// it meant.
func TestApprovingAStartAcceptsItsSignin(t *testing.T) {
	w, ask, approve, stored, si, others := d268World(t, sdkacp.UseOwnFirst)
	if !slices.Contains(approveTakes, knowsSigninStart) {
		t.Fatalf("GET /delegate/state's takes doesn't name %q: %v", knowsSigninStart, approveTakes)
	}
	// own-first, the home seen signed out: her own session there would run on her saved sign-in, so the start offers it
	req := ask()
	sess, _ := req.Preview["session"].(map[string]any)
	if sess["signInId"] != si || sess["signInWithStart"] != true {
		t.Fatalf("own-first: the start's preview %v", sess)
	}
	// an older client's approval (v0.3.87's sheet, the released app): no tick, no sign-in — as before
	if c, b := approve(req.ID, `{"grant":"once","knows":["continue","seen-text"],"seen":`+seenOf(req)+`}`); c != 200 {
		t.Fatalf("an older client's approval: %d %s", c, b)
	}
	if r := stored(req.ID); r.UseSignin {
		t.Fatalf("an older client's approval without the tick carried the sign-in")
	}
	if d, _ := ticketStart(stored(req.ID)); d == nil || d.Signin != "" {
		t.Fatalf("an older client's approval: the ticket's start %+v", d)
	}
	// this version's: Start is the acceptance — the sign-in the sheet named goes in
	req = ask()
	if c, b := approve(req.ID, `{"grant":"once","knows":["continue","seen-text","signin-with-start"],"seen":`+seenOf(req)+`}`); c != 200 {
		t.Fatalf("this version's approval: %d %s", c, b)
	}
	if d, _ := ticketStart(stored(req.ID)); d == nil || d.Signin != si || !stored(req.ID).UseSignin {
		t.Fatalf("Start with the sign-in named: the ticket's start %+v", d)
	}
	// …and "Start without my sign-in" says so
	req = ask()
	if c, b := approve(req.ID, `{"grant":"once","signin":false,"knows":["continue","seen-text","signin-with-start"],"seen":`+seenOf(req)+`}`); c != 200 {
		t.Fatalf("opted out: %d %s", c, b)
	}
	if d, _ := ticketStart(stored(req.ID)); d == nil || d.Signin != "" || stored(req.ID).UseSignin {
		t.Fatalf("opted out: the ticket's start %+v", d)
	}
	// the word without saying which sign-in the sheet showed: 400, nothing decided
	req = ask()
	if c, b := approve(req.ID, `{"grant":"once","knows":["signin-with-start"]}`); c != 400 || !strings.Contains(b, "signInId") || stored(req.ID).State != delegation.Pending {
		t.Fatalf("the word without seen: %d %s", c, b)
	}
	// the sheet named no sign-in, xbind offers one now (or another): refused as changed, nothing decided
	for _, shown := range []string{"", "si_another"} {
		seen := strings.Replace(seenOf(req), `"signInId":"`+si+`"`, `"signInId":"`+shown+`"`, 1)
		if c, b := approve(req.ID, `{"grant":"once","knows":["continue","seen-text","signin-with-start"],"seen":`+seen+`}`); c != 409 || !strings.Contains(b, `"changed":"signin"`) || stored(req.ID).State != delegation.Pending {
			t.Fatalf("seen %q: %d %s", shown, c, b)
		}
	}
	// a tile whose source isn't only hers: trust stays a separate answer — Start alone carries no sign-in there
	*others = []string{"bob"}
	req = ask()
	sess, _ = req.Preview["session"].(map[string]any)
	if sess["signInId"] != si || sess["signInTrust"] == nil {
		t.Fatalf("a shared tile's start: %v", sess)
	}
	if c, b := approve(req.ID, `{"grant":"once","knows":["continue","seen-text","signin-with-start"],"seen":`+seenOf(req)+`}`); c != 200 {
		t.Fatalf("Start without the trust line: %d %s", c, b)
	}
	if d, _ := ticketStart(stored(req.ID)); d == nil || !d.TrustAsked || len(w.s.Signins.Trusted("alice")) != 0 {
		t.Fatalf("Start without trust: %+v, trusted %v", d, w.s.Signins.Trusted("alice"))
	}
	// with the trust line ticked: her trust on record, the sign-in goes in
	req = ask()
	if c, b := approve(req.ID, `{"grant":"once","trust":true,"shown":"signin+home","knows":["continue","seen-text","signin-with-start"],"seen":`+seenOf(req)+`}`); c != 200 {
		t.Fatalf("Start with the trust line: %d %s", c, b)
	}
	if d, _ := ticketStart(stored(req.ID)); d == nil || d.Signin != si || len(w.s.Signins.Trusted("alice")) != 1 {
		t.Fatalf("Start with trust: %+v", d)
	}
	// opting out and trusting at once is no answer
	req = ask()
	if c, b := approve(req.ID, `{"grant":"once","signin":false,"trust":true,"shown":"signin+home","knows":["continue","seen-text","signin-with-start"],"seen":`+seenOf(req)+`}`); c != 400 && c != 200 {
		t.Fatalf("opted out with trust: %d %s", c, b)
	}
}

// covers D268 — where the connector serves the coding agent by the
// workspace's rule (or the person's choice), a person's own session there
// runs on no saved sign-in: the start offers none, so its sheet names none
// and Start carries none.
func TestConnectorServedStartOffersNoSignin(t *testing.T) {
	_, ask, approve, stored, _, _ := d268World(t, sdkacp.UseConnector)
	req := ask()
	sess, _ := req.Preview["session"].(map[string]any)
	if sess["signInId"] != "" {
		t.Fatalf("connector-served: the start offers %v", sess["signInId"])
	}
	if c, b := approve(req.ID, `{"grant":"once","knows":["continue","seen-text","signin-with-start"],"seen":`+seenOf(req)+`}`); c != 200 {
		t.Fatalf("approve: %d %s", c, b)
	}
	if d, _ := ticketStart(stored(req.ID)); d == nil || d.Signin != "" {
		t.Fatalf("connector-served: the ticket's start %+v", d)
	}
}

// covers D268 — a Try again is a decision like an approval: with the word
// it carries the sign-in its sheet named; without, only a tick did.
func TestTryAgainAcceptsItsSignin(t *testing.T) {
	w, ask, approve, stored, si, _ := d268World(t, sdkacp.UseOwnFirst)
	req := ask()
	if c, b := approve(req.ID, `{"grant":"once","signin":false,"knows":["continue","seen-text","signin-with-start"],"seen":`+seenOf(req)+`}`); c != 200 {
		t.Fatalf("approve: %d %s", c, b)
	}
	got := stored(req.ID)
	if _, err := w.store.Redeem("alice", req.ID, got.Method, got.Target, got.Tile, got.ContentType, []byte(got.Body)); err != nil {
		t.Fatal(err)
	}
	if _, err := w.store.MarkFailed("alice", req.ID, "the sandbox didn't start", true); err != nil {
		t.Fatal(err)
	}
	sid := w.s.Auth.NewSession("alice", "")
	own := func(r *http.Request) { r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: sid}) }
	cur := stored(req.ID)
	rec := w.do(w.full, "POST", "/api/xbin/delegate/requests/"+req.ID+"/retry", `{"knows":["continue","seen-text","signin-with-start"],"seen":`+seenOf(cur)+`}`, own)
	if rec.Code != 200 {
		t.Fatalf("retry: %d %s", rec.Code, rec.Body.String())
	}
	if d, _ := ticketStart(stored(req.ID)); d == nil || d.Signin != si {
		t.Fatalf("Try again with the sign-in named: %+v", d)
	}
}
