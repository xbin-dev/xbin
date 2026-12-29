package server

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/signins"
	"github.com/xbin-dev/xbin/internal/term"
)

// covers D255 — a start the person's workspace agent asks for carries the
// Home line: on a tile that isn't theirs and that they haven't trusted, the
// question, with the fresh home preselected. Approved as it was drawn, the
// fresh home is remembered; "Trust this tile" is their trust (basis-bound,
// what was shown, no sign-in tick needed); a body without the line answers
// nothing; the agent can't answer it. (What the agent reads of the
// session's home — the mode alone — is term's TestHomeQuestion.)
func TestApprovalHomeLine(t *testing.T) {
	w := delegateWorld(t)
	alice := delegateCred("d-alice")
	w.s.Signins = signins.New(signins.Options{Dir: filepath.Join(t.TempDir(), "signins"), AllowPlaintext: true})
	owner, others := "user:bob", []string(nil)
	w.s.Term.Signins, w.s.Term.SigninDev = w.s.Signins, true
	w.s.Term.SigninSource = testSource(&owner, &others)
	w.s.Term.Isolate = true // the home rule judges (nothing starts here)
	saved := startLLMOf
	startLLMOf = func(_ *Server, _ auth.Principal, _ string, provs []agent.Provider, _ ...string) map[string]*term.ProviderLLM {
		out := map[string]*term.ProviderLLM{}
		for _, p := range provs {
			out[p.ID] = &term.ProviderLLM{Use: "own"}
		}
		return out
	}
	t.Cleanup(func() { startLLMOf = saved })
	sid := w.s.Auth.NewSession("alice", "")
	own := func(r *http.Request) { r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: sid}) }
	ask := func() delegation.Request {
		return w.ask(alice, "POST", "/api/xbin/term/sessions", `{"cwd":"apps/x","kind":"agent","provider":"claude","prompt":"p"}`)
	}
	approve := func(id, body string, who cred) (int, string) {
		rec := w.do(w.full, "POST", "/api/xbin/delegate/requests/"+id+"/approve", w.seen("alice", id, body), who)
		return rec.Code, rec.Body.String()
	}
	stored := func(id string) delegation.Request { r, _ := w.store.Request("alice", id); return r }
	homeOf := func(r delegation.Request) (mode, basis string) {
		sess, _ := r.Preview["session"].(map[string]any)
		h, _ := sess["home"].(map[string]any)
		mode, _ = h["mode"].(string)
		if q, ok := h["trust"].(map[string]any); ok {
			basis, _ = q["basis"].(string)
		}
		return mode, basis
	}
	src := func() signins.Source { s, _ := w.s.Term.SigninSource("alice", "apps/x"); return s }
	chose := func() bool {
		v := w.s.Term.HomeRule(auth.Principal{UserID: "alice", Via: "session"}, "apps/x")
		return v != nil && v.Choice == term.HomeChoseFresh
	}

	// bob's tile: the line, with the question — fresh preselected on the sheet
	req := ask()
	mode, basis := homeOf(req)
	if mode != term.HomeFresh || !strings.HasPrefix(basis, "tb2_") || basis != src().Basis() {
		t.Fatalf("the Home line on bob's tile: %v", req.Preview["session"])
	}
	// an older client's approval (no home): nothing answered, the session will have the fresh home
	if c, b := approve(req.ID, `{"grant":"once"}`, own); c != 200 || strings.Contains(b, `"home":"fresh"`) || chose() || len(w.s.Signins.Trusted("alice")) != 0 {
		t.Fatalf("approved by a client that drew no Home line: %d %s (chose %v)", c, b, chose())
	}
	// her agent can't answer the line
	req = ask()
	if c, _ := approve(req.ID, `{"grant":"once","home":"trust","shown":"signin+home"}`, alice); c == 200 || len(w.s.Signins.Trusted("alice")) != 0 {
		t.Fatalf("her agent trusted the tile on her approval: %d", c)
	}
	if c, b := approve(req.ID, `{"grant":"once","home":"copy"}`, own); c != 400 || stored(req.ID).State != delegation.Pending {
		t.Fatalf("a Home line answer that isn't one: %d %s", c, b)
	}
	// approved as drawn: the fresh home is remembered
	if c, b := approve(req.ID, `{"grant":"once","home":"fresh"}`, own); c != 200 || !strings.Contains(b, `"home":"fresh"`) || !chose() {
		t.Fatalf("approved with the fresh home: %d %s (chose %v)", c, b, chose())
	}
	// "Trust this tile": her armed pick — what was shown, for the tile as shown; no sign-in tick needed
	req = ask()
	_, basis = homeOf(req)
	if c, b := approve(req.ID, `{"grant":"once","home":"trust"}`, own); c != 409 || !strings.Contains(b, `"reload":true`) || stored(req.ID).State != delegation.Pending {
		t.Fatalf("trust without what was shown: %d %s", c, b)
	}
	others = []string{"mallory"}
	if c, b := approve(req.ID, `{"grant":"once","home":"trust","shown":"signin+home"}`, own); c != 409 || !strings.Contains(b, `"changed":true`) || len(w.s.Signins.Trusted("alice")) != 0 {
		t.Fatalf("trust for a tile that changed since the sheet: %d %s", c, b)
	}
	req = ask()
	if _, b2 := homeOf(req); b2 == basis {
		t.Fatal("the redrawn line has the old basis")
	}
	c, b := approve(req.ID, `{"grant":"once","home":"trust","shown":"signin+home"}`, own)
	tr := w.s.Signins.Trusted("alice")
	if c != 200 || len(tr) != 1 || tr[0].Via != "approval" || tr[0].Tile != "apps/x" || !strings.Contains(b, `"trust":"tr_`) {
		t.Fatalf("approved with Trust this tile: %d %s — %+v", c, b, tr)
	}
	if d, why := ticketStart(stored(req.ID)); why != "" || d.Signin != "" {
		t.Fatalf("the ticket's start carries a sign-in nobody ticked: %+v %q", d, why)
	}
	// trusted: the line says the real home because she trusts the tile (the app's fact row), and asks nothing
	trusted := func(r delegation.Request) bool {
		sess, _ := r.Preview["session"].(map[string]any)
		h, _ := sess["home"].(map[string]any)
		v, _ := h["trusted"].(bool)
		return v
	}
	req = ask()
	if mode, basis := homeOf(req); mode != term.HomeOwn || basis != "" || !trusted(req) {
		t.Fatalf("the Home line on a tile she trusts: %q %q %v", mode, basis, req.Preview["session"])
	}
	// her own tile: no question, and not "trusted" (it is hers)
	owner, others = "user:alice", nil
	req = ask()
	if mode, basis := homeOf(req); mode != term.HomeOwn || basis != "" || trusted(req) {
		t.Fatalf("the Home line on her own tile: %q %q %v", mode, basis, req.Preview["session"])
	}
}

// covers D255's fix round (gap b) — a plan's start line on a tile that is
// there says, among its effects, that the session gets a fresh home where
// the person hasn't trusted the tile (and, for an admin, that it is
// confined); on their own tile it says nothing of the home.
func TestPlanStartSaysTheFreshHome(t *testing.T) {
	w := delegateWorld(t)
	w.s.AgentWorld = fakeWorld{}
	w.s.ChangeSets = planStub{}
	alice := delegateCred("d-alice")
	w.s.Signins = signins.New(signins.Options{Dir: filepath.Join(t.TempDir(), "signins"), AllowPlaintext: true})
	owner, others := "user:bob", []string(nil)
	w.s.Term.Signins, w.s.Term.SigninDev = w.s.Signins, true
	w.s.Term.SigninSource = testSource(&owner, &others)
	w.s.Term.Isolate = true
	effects := func() []string {
		t.Helper()
		rec := w.do(w.full, "POST", "/api/xbin/delegate/plans", `{"title":"t","items":[{"kind":"agent.start","args":{"tile":"apps/x","brief":"go","harness":"claude"}}]}`, alice)
		var cs delegation.ChangeSet
		_ = json.Unmarshal(rec.Body.Bytes(), &cs)
		full, ok := w.store.ChangeSet("alice", cs.ID)
		if rec.Code != 200 || !ok || len(full.Items) != 1 {
			t.Fatalf("a plan that starts a tile agent: %d %s", rec.Code, rec.Body.String())
		}
		return full.Items[0].Effects
	}
	said := func(es []string) string {
		for _, e := range es {
			if strings.HasPrefix(e, "It gets a fresh home on apps/x") {
				return e
			}
		}
		return ""
	}
	// (alice administers this world: her session there is confined too, and the line says so)
	if e := said(effects()); e != "It gets a fresh home on apps/x, as you have not trusted the tile: nothing of your home is visible to it, and what it sets up there stays there. Its sandbox is confined like a member's, as an admin's session on a tile not trusted is." {
		t.Fatalf("a plan's start line on bob's tile: %q", e)
	}
	owner = "user:alice"
	if e := said(effects()); e != "" {
		t.Fatalf("a plan's start line on her own tile says a fresh home: %q", e)
	}
}
