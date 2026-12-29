package server

import (
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/agentprefs"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/signins"
	"github.com/xbin-dev/xbin/internal/term"
)

// An agent-started session defaults to a harness that can run (the
// journey's G8, D300): with no saved choice, a preferred harness the
// connector can't serve and nobody is signed in to gives way to the one the
// connector serves first (OpenCode); a sign-in a session saw keeps the
// preferred one; the person's saved choice always wins; and the answer says
// which run with no sign-in. Without a connector offered to sessions,
// nothing changes.
func TestDelegateStartDefaultsRunnable(t *testing.T) {
	w := delegateWorld(t)
	alice := delegateCred("d-alice")
	yes := true
	// what term's AgentLLM answers on a workspace whose connector serves
	// the OpenAI wire: Claude Code and Gemini need their own sign-in, Codex
	// and OpenCode run on the connector
	rows := func(claudeSignedIn *bool) map[string]*term.ProviderLLM {
		return map[string]*term.ProviderLLM{
			"claude":   {Use: "own", SignedIn: claudeSignedIn},
			"gemini":   {Use: "own"},
			"codex":    {Use: "own-first", Connector: true},
			"opencode": {Use: "connector", Connector: true},
		}
	}
	var llm map[string]*term.ProviderLLM
	saved := startLLMOf
	startLLMOf = func(_ *Server, _ auth.Principal, _ string, _ []agent.Provider, _ ...string) map[string]*term.ProviderLLM {
		return llm
	}
	t.Cleanup(func() { startLLMOf = saved })
	get := func() startDefaultsView {
		t.Helper()
		rec := w.do(w.full, "GET", "/api/xbin/delegate/start-defaults?tile=apps/x", "", alice)
		if rec.Code != 200 {
			t.Fatalf("start-defaults: %d %s", rec.Code, rec.Body.String())
		}
		return decode[startDefaultsView](t, rec)
	}
	first := get().Harnesses[0].ID // the catalog's preferred, as the rules allow it

	// no connector offered to sessions: today's default, and nothing runs without a sign-in
	if d := get(); d.Harness != first || anyNoSignIn(d) {
		t.Fatalf("without a connector: %+v", d)
	}

	// the connector serves Codex and OpenCode; nobody signed in to Claude Code
	llm = rows(nil)
	d := get()
	if first == "claude" && d.Harness != "opencode" {
		t.Fatalf("the default with Claude Code unusable: %q (%+v)", d.Harness, d.Harnesses)
	}
	for _, h := range d.Harnesses {
		if want := h.ID == "codex" || h.ID == "opencode"; h.NoSignIn != want {
			t.Errorf("%s: noSignIn %v, want %v", h.ID, h.NoSignIn, want)
		}
	}
	// a start that names no harness opens on it too (the request's preview)
	req := w.ask(alice, "POST", "/api/xbin/term/sessions", `{"cwd":"apps/x","kind":"agent","prompt":"p"}`)
	if sess, _ := req.Preview["session"].(map[string]any); sess["provider"] != d.Harness {
		t.Fatalf("an unnamed start opens on %v, the default is %s", sess["provider"], d.Harness)
	}

	// a session saw alice signed in to Claude Code: the preferred one runs
	// (the row says so, as the home a session there mounts does)
	key := w.s.Term.LoginKey(auth.Principal{UserID: "alice"}, "apps/x")
	llm = rows(&yes)
	w.s.Term.NoteHomeLogin(key, "claude", true)
	if d := get(); d.Harness != first {
		t.Fatalf("signed in to the preferred one: %q", d.Harness)
	}
	w.s.Term.NoteHomeLogin(key, "claude", false)

	// her saved choice (starts unasked, in Claude Code's asking mode she named) wins, even unusable
	llm = rows(nil)
	w.policy.set(func(p *dPolicy) { p.prefs["alice"] = delegation.StartPrefs{Mode: "default", API: true} })
	t.Cleanup(func() { w.policy.set(func(p *dPolicy) { delete(p.prefs, "alice") }) })
	if d := get(); d.Harness != first {
		t.Fatalf("her saved choice: %q", d.Harness)
	}

	// no harness the connector serves: the preferred one, as today
	w.policy.set(func(p *dPolicy) { delete(p.prefs, "alice") })
	llm = map[string]*term.ProviderLLM{"claude": {Use: "own"}, "gemini": {Use: "own"}, "codex": {Use: "own"}, "opencode": {Use: "own"}}
	if d := get(); d.Harness != first || anyNoSignIn(d) {
		t.Fatalf("nothing runs on the connector: %+v", d)
	}
}

// covers D300 — the coding agent a start that names none opens on: one the
// person is signed in to (a login a session saw, or a saved sign-in the
// approval offers), in the catalog's order; else one the workspace's
// connector serves, OpenCode first; else the catalog's first. The tile's
// rules filter first, a rule that gives a harness the connector makes its
// login not the person's, and their own choices win over all of it.
func TestDelegateStartDefaultRule(t *testing.T) {
	type tc struct {
		name      string
		connector []string // the harnesses the workspace's connector serves (nil: none is offered to sessions)
		forced    bool     // the tile's rules give every harness the connector alone
		signedIn  []string // a session saw the person's own login of these
		saved     string   // a saved sign-in the approval would offer, for this harness
		deny      []string // the tile's orgs keep these out
		remember  string   // the person's choice remembered for the tile
		prefer    string   // the person's preference for the sessions their agent starts
		unasked   bool     // their preference lets Claude Code start unasked (the policy's StartPrefs)
		want      string
	}
	openAI := []string{"codex", "opencode"} // a connector of the OpenAI wire
	for _, c := range []tc{
		{name: "connector only", connector: openAI, want: "opencode"},
		{name: "connector serving Claude Code too", connector: []string{"claude", "codex", "opencode"}, want: "opencode"},
		{name: "connector, own Claude Code login", connector: openAI, signedIn: []string{"claude"}, want: "claude"},
		{name: "connector, own Codex login", connector: openAI, signedIn: []string{"codex"}, want: "codex"},
		{name: "no connector, own Codex login", signedIn: []string{"codex"}, want: "codex"},
		{name: "no connector, nobody signed in", want: "claude"},
		{name: "connector, opencode kept off the tile", connector: openAI, deny: []string{"opencode"}, want: "codex"},
		{name: "connector, own login of one kept off the tile", connector: openAI, signedIn: []string{"claude"}, deny: []string{"claude"}, want: "opencode"},
		{name: "the connector forced: a login is not the person's", connector: openAI, forced: true, signedIn: []string{"codex"}, want: "opencode"},
		{name: "the connector forced, which can't serve the one signed in to", connector: openAI, forced: true, signedIn: []string{"claude"}, want: "opencode"},
		{name: "connector, a saved Claude Code sign-in offered", connector: openAI, saved: "claude", want: "claude"},
		{name: "remembered for the tile wins", connector: openAI, signedIn: []string{"codex"}, remember: "gemini", want: "gemini"},
		{name: "the preference wins", connector: openAI, signedIn: []string{"codex"}, prefer: "gemini", want: "gemini"},
		{name: "the remembered choice outranks the preference", connector: openAI, remember: "claude", prefer: "gemini", want: "claude"},
		{name: "a harness that starts unasked wins", connector: openAI, signedIn: []string{"codex"}, unasked: true, want: "claude"},
		{name: "a preference the tile doesn't allow: the rule", connector: openAI, prefer: "gemini", deny: []string{"gemini"}, want: "opencode"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := delegateWorld(t)
			alice := delegateCred("d-alice")
			if c.saved != "" {
				w.s.Signins = signins.New(signins.Options{Dir: filepath.Join(t.TempDir(), "signins"), AllowPlaintext: true})
				owner, others := "", []string(nil)
				w.s.Term.Signins, w.s.Term.SigninDev = w.s.Signins, true
				w.s.Term.SigninSource = testSource(&owner, &others)
				if _, _, err := w.s.Signins.Save("alice", c.saved, "Personal", fakeSigninToken, false); err != nil {
					t.Fatal(err)
				}
			}
			// what term's AgentLLM answers: the rows the connector serves, and what a session saw of each home
			var llm map[string]*term.ProviderLLM
			if c.connector != nil {
				llm = map[string]*term.ProviderLLM{}
				for _, id := range []string{"claude", "codex", "gemini", "opencode"} {
					row := &term.ProviderLLM{Connector: slices.Contains(c.connector, id), Rule: "own-first", Forced: c.forced}
					in := slices.Contains(c.signedIn, id)
					if in {
						row.SignedIn = &in
					}
					switch {
					case !row.Connector && c.forced:
						row.Use = "unavailable"
					case c.forced:
						row.Use, row.Rule = "connector", "connector"
					case !row.Connector, in:
						row.Use = "own"
					default:
						row.Use = "own-first"
					}
					llm[id] = row
				}
			}
			saved := startLLMOf
			startLLMOf = func(_ *Server, _ auth.Principal, _ string, _ []agent.Provider, _ ...string) map[string]*term.ProviderLLM {
				return llm
			}
			t.Cleanup(func() { startLLMOf = saved })
			key := w.s.Term.LoginKey(auth.Principal{UserID: "alice"}, "apps/x")
			for _, id := range c.signedIn {
				w.s.Term.NoteHomeLogin(key, id, true)
			}
			w.policy.set(func(p *dPolicy) {
				p.denyHarness = map[string]bool{}
				for _, id := range c.deny {
					p.denyHarness[id] = true
				}
				if c.unasked {
					p.prefs["alice"] = delegation.StartPrefs{Mode: "default", API: true}
				}
			})
			if c.remember != "" {
				if err := w.s.AgentPrefs.RememberTile("alice", "apps/x", agentprefs.TileStart{Harness: c.remember}, 1); err != nil {
					t.Fatal(err)
				}
			}
			if c.prefer != "" {
				if _, err := w.s.AgentPrefs.Update("alice", []byte(`{"agentSessions":{"harness":"`+c.prefer+`"}}`)); err != nil {
					t.Fatal(err)
				}
			}
			rec := w.do(w.full, "GET", "/api/xbin/delegate/start-defaults?tile=apps/x", "", alice)
			if rec.Code != 200 {
				t.Fatalf("start-defaults: %d %s", rec.Code, rec.Body.String())
			}
			d := decode[startDefaultsView](t, rec)
			if d.Harness != c.want {
				t.Fatalf("the default: %q, want %q (%+v)", d.Harness, c.want, d.Harnesses)
			}
			// what an approval preselects and a start that names none opens on agree
			if d.Chosen == nil || d.Chosen.Harness != c.want {
				t.Fatalf("chosen: %+v, want %q", d.Chosen, c.want)
			}
			if strings.Contains(rec.Body.String(), "Personal") || strings.Contains(rec.Body.String(), "si_") {
				t.Fatalf("start-defaults names a sign-in: %s", rec.Body.String())
			}
		})
	}
}

// covers D300 — start-defaults with no tile: the workspace's view, by the
// same rule (the workspace's lists, the person's own home, a saved sign-in
// as a tile of their own would offer it); no chosen, nothing of the sign-in
// but that one is offered; a tile's own rules still narrow its answer.
func TestDelegateStartDefaultsNoTile(t *testing.T) {
	w := delegateWorld(t)
	alice := delegateCred("d-alice")
	llm := map[string]*term.ProviderLLM{
		"claude": {Use: "own"}, "gemini": {Use: "own"},
		"codex": {Use: "own-first", Connector: true}, "opencode": {Use: "own-first", Connector: true},
	}
	var asked []string
	saved := startLLMOf
	startLLMOf = func(_ *Server, _ auth.Principal, tile string, _ []agent.Provider, _ ...string) map[string]*term.ProviderLLM {
		asked = append(asked, tile)
		return llm
	}
	t.Cleanup(func() { startLLMOf = saved })
	get := func(path string) (startDefaultsView, string) {
		t.Helper()
		rec := w.do(w.full, "GET", path, "", alice)
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
		return decode[startDefaultsView](t, rec), rec.Body.String()
	}
	d, body := get("/api/xbin/delegate/start-defaults")
	if d.Tile != "" || d.Harness != "opencode" || d.Chosen != nil || len(d.Harnesses) != 4 || strings.Contains(body, `"chosen"`) {
		t.Fatalf("no tile: %s", body)
	}
	if asked[len(asked)-1] != "" {
		t.Fatalf("the connector was asked about %q", asked[len(asked)-1])
	}
	// a login a session saw in her own home
	w.s.Term.NoteHomeLogin(w.s.Term.LoginKey(auth.Principal{UserID: "alice"}, ""), "codex", true)
	if d, _ := get("/api/xbin/delegate/start-defaults"); d.Harness != "codex" {
		t.Fatalf("her own Codex login: %+v", d)
	}
	// a tile's orgs can narrow it: here, their agent may not reach apps/x at all
	w.policy.set(func(p *dPolicy) { p.deny["apps/x"] = fmt.Errorf("Finance keeps coding agents off its tiles") })
	if rec := w.do(w.full, "GET", "/api/xbin/delegate/start-defaults?tile=apps/x", "", alice); rec.Code != 403 {
		t.Fatalf("the tile's rules: %d %s", rec.Code, rec.Body.String())
	}
	if d, _ := get("/api/xbin/delegate/start-defaults"); len(d.Harnesses) != 4 {
		t.Fatalf("no tile, under the workspace's rules alone: %+v", d)
	}
	w.policy.set(func(p *dPolicy) { delete(p.deny, "apps/x") })

	// a saved sign-in: offered as a tile of her own would — that one exists, nothing of it
	w2 := delegateWorld(t)
	w2.s.Signins = signins.New(signins.Options{Dir: filepath.Join(t.TempDir(), "signins"), AllowPlaintext: true})
	owner, others := "", []string(nil)
	w2.s.Term.Signins, w2.s.Term.SigninDev = w2.s.Signins, true
	w2.s.Term.SigninSource = testSource(&owner, &others)
	if _, _, err := w2.s.Signins.Save("alice", "claude", "Personal", fakeSigninToken, false); err != nil {
		t.Fatal(err)
	}
	rec := w2.do(w2.full, "GET", "/api/xbin/delegate/start-defaults", "", alice)
	d2 := decode[startDefaultsView](t, rec)
	if c, _ := d2.of("claude"); rec.Code != 200 || d2.Harness != "claude" || !c.SignInOffered ||
		strings.Contains(rec.Body.String(), "Personal") || strings.Contains(rec.Body.String(), "si_") || strings.Contains(rec.Body.String(), "FAKEFAKE") {
		t.Fatalf("no tile, a saved sign-in: %d %s", rec.Code, rec.Body.String())
	}
}

func anyNoSignIn(d startDefaultsView) bool {
	for _, h := range d.Harnesses {
		if h.NoSignIn {
			return true
		}
	}
	return false
}

// covers D230 — a brief's card is truthful about sign-ins: with a saved
// sign-in the preferred harness is usable and named as running on it;
// where the shared-tile rule leaves it out, the connector-served harness is
// the default again; a harness nobody is signed in to says "needed". The
// agent is refused the sign-ins themselves.
func TestDelegateStartDefaultsSavedSignIn(t *testing.T) {
	w := delegateWorld(t)
	alice := delegateCred("d-alice")
	w.s.Signins = signins.New(signins.Options{Dir: filepath.Join(t.TempDir(), "signins"), AllowPlaintext: true})
	var others []string
	owner := ""
	w.s.Term.Signins, w.s.Term.SigninDev = w.s.Signins, true
	w.s.Term.SigninSource = testSource(&owner, &others)
	llm := map[string]*term.ProviderLLM{
		"claude": {Use: "own"}, "gemini": {Use: "own"},
		"codex": {Use: "own-first", Connector: true}, "opencode": {Use: "connector", Connector: true},
	}
	saved := startLLMOf
	startLLMOf = func(_ *Server, _ auth.Principal, _ string, _ []agent.Provider, _ ...string) map[string]*term.ProviderLLM {
		out := map[string]*term.ProviderLLM{}
		for k, v := range llm {
			c := *v
			out[k] = &c
		}
		return out
	}
	t.Cleanup(func() { startLLMOf = saved })
	get := func() startDefaultsView {
		t.Helper()
		rec := w.do(w.full, "GET", "/api/xbin/delegate/start-defaults?tile=apps/x", "", alice)
		if rec.Code != 200 {
			t.Fatalf("start-defaults: %d %s", rec.Code, rec.Body.String())
		}
		return decode[startDefaultsView](t, rec)
	}
	first := get().Harnesses[0].ID
	if first != "claude" {
		t.Skipf("the catalog's preferred harness here is %s", first)
	}
	// none saved: Claude Code can't run, the harness the connector serves first is the default
	d := get()
	if c, _ := d.of("claude"); d.Harness != "opencode" || c.SignIn == "saved" {
		t.Fatalf("nothing saved: %q %+v", d.Harness, c)
	}
	if x, _ := d.of("codex"); x.SignIn != "connector" || !x.NoSignIn {
		t.Fatalf("codex on the connector: %+v", x)
	}

	if _, _, err := w.s.Signins.Save("alice", "claude", "Personal", fakeSigninToken, false); err != nil {
		t.Fatal(err)
	}
	// her workspace agent directs the sessions it starts, so a saved sign-in
	// is never what one runs on by itself (decision A) — but the start's
	// approval offers it, so Claude Code is the default again (D300): one
	// she is signed in to. start-defaults says nothing of the sign-in beyond
	// that one is offered — not its label, not its id
	d = get()
	c, _ := d.of("claude")
	if d.Harness != "claude" || c.SignIn == "saved" || c.NoSignIn || !c.SignInOffered {
		t.Fatalf("with a saved sign-in: %q %+v", d.Harness, c)
	}
	if b := w.do(w.full, "GET", "/api/xbin/delegate/start-defaults?tile=apps/x", "", alice).Body.String(); strings.Contains(b, "Personal") || strings.Contains(b, "si_") || strings.Contains(b, `"saved"`) {
		t.Fatalf("start-defaults speaks of the sign-in: %s", b)
	}
	// …nor does the providers list, which her agent may read: that one exists, nothing of it
	if b := w.do(w.full, "GET", "/api/xbin/agent/providers?cwd=apps/x", "", alice).Body.String(); strings.Contains(b, "Personal") || strings.Contains(b, "si_") || strings.Contains(b, "setup-token") ||
		strings.Contains(b, `"trust"`) || !strings.Contains(b, `"saved":{"inject":false}`) {
		t.Fatalf("GET /agent/providers, read by her agent: %s", b)
	}
	// a start she is asked to approve OFFERS the sign-in, by id — the sheet
	// draws the label from her own list and its own line, unticked. Approved
	// without the tick, the ticket's start has none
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
	mine, _, _ := w.s.Signins.List("alice")
	req := ask()
	sess, _ := req.Preview["session"].(map[string]any)
	if sess["signIn"] == "saved" || sess["signInId"] != mine[0].ID || sess["savedSignIn"] != nil || sess["signInTrust"] != nil {
		t.Fatalf("the approval's preview on her own tile: %v", sess)
	}
	if c, b := approve(req.ID, `{"grant":"once"}`, own); c != 200 {
		t.Fatalf("approve: %d %s", c, b)
	}
	if d, why := ticketStart(stored(req.ID)); why != "" || d.Signin != "" || d.TrustAsked || !d.Approved {
		t.Fatalf("approved without the tick: the ticket's start %+v %q", d, why)
	}
	// ticked — by her, in her own session; never by the agent, never from a notification
	req = ask()
	if c, _ := approve(req.ID, `{"grant":"once","signin":true}`, alice); c == 200 || stored(req.ID).UseSignin {
		t.Fatalf("her agent approved its own start with the sign-in ticked: %d", c)
	}
	if c, b := approve(req.ID, `{"grant":"once","signin":true,"via":"notification"}`, own); c != 409 || stored(req.ID).State != delegation.Pending {
		t.Fatalf("the sign-in's line from a notification: %d %s", c, b)
	}
	if c, b := approve(req.ID, `{"grant":"once","trust":true,"shown":"signin+home"}`, own); c != 400 || stored(req.ID).State != delegation.Pending {
		t.Fatalf("the trust line without the sign-in's: %d %s", c, b)
	}
	if c, b := approve(req.ID, `{"grant":"once","signin":true,"trust":true,"shown":"signin+home"}`, own); c != 400 || stored(req.ID).State != delegation.Pending {
		t.Fatalf("a trust tick where the sheet carried no trust line: %d %s", c, b)
	}
	if c, b := approve(req.ID, `{"grant":"once","signin":true}`, own); c != 200 {
		t.Fatalf("approve with the sign-in ticked: %d %s", c, b)
	}
	if d, _ := ticketStart(stored(req.ID)); d == nil || d.Signin != mine[0].ID || d.TrustAsked {
		t.Fatalf("approved with the tick: the ticket's start %+v", d)
	}
	// the tick is this start's: her preference to start unasked changes nothing of it
	w.policy.set(func(p *dPolicy) { p.prefs["alice"] = delegation.StartPrefs{Mode: "default", API: true} })
	if c2, _ := get().of("claude"); c2.SignIn == "saved" || c2.NeedsTicket {
		t.Fatalf("an unasked start was promised her sign-in: %+v", c2)
	}
	w.policy.set(func(p *dPolicy) { delete(p.prefs, "alice") })

	// a tile whose source isn't only hers: the sheet carries the trust line
	// too — xbind's question, with the basis of what it shows
	others = []string{"bob"}
	req = ask()
	sess, _ = req.Preview["session"].(map[string]any)
	line, _ := sess["signInTrust"].(map[string]any)
	basis, _ := line["basis"].(string)
	if sess["signInId"] != mine[0].ID || line == nil || line["ownerKind"] != "you" || line["allowed"] != true || fmt.Sprint(line["editors"]) != "[bob]" || !strings.HasPrefix(basis, "tb2_") {
		t.Fatalf("the approval's preview on a tile bob can change: %v", sess)
	}
	// the sign-in ticked, the trust line not: approved, no trust recorded — the start is one that asked
	if c, b := approve(req.ID, `{"grant":"once","signin":true}`, own); c != 200 {
		t.Fatalf("approve: %d %s", c, b)
	}
	if d, _ := ticketStart(stored(req.ID)); d == nil || !d.TrustAsked || d.Signin != mine[0].ID || len(w.s.Signins.Trusted("alice")) != 0 {
		t.Fatalf("the ticket's start: %+v; trusted %+v", d, w.s.Signins.Trusted("alice"))
	}
	// the tile changes between the question and her answer: the tick is for
	// what the sheet showed — refused, nothing decided, nothing recorded
	req = ask()
	others = []string{"bob", "mallory"}
	if c, b := approve(req.ID, `{"grant":"once","signin":true,"trust":true,"shown":"signin+home"}`, own); c != 409 || !strings.Contains(b, "look again") || !strings.Contains(b, `"changed":true`) ||
		stored(req.ID).State != delegation.Pending || len(w.s.Signins.Trusted("alice")) != 0 {
		t.Fatalf("trusting a tile that changed since the sheet was drawn: %d %s (state %s, trusted %+v)", c, b, stored(req.ID).State, w.s.Signins.Trusted("alice"))
	}
	// both ticked, the tile as shown: her trust is on record — for that tile, as it stands — and the start carries the sign-in
	req = ask()
	// a sheet that doesn't say what its trust line showed (a page from before trusting meant the home too): refused, told to reload
	if c, b := approve(req.ID, `{"grant":"once","signin":true,"trust":true}`, own); c != 409 || !strings.Contains(b, `"reload":true`) || stored(req.ID).State != delegation.Pending {
		t.Fatalf("a ticked trust line without what was shown: %d %s", c, b)
	}
	c0, b0 := approve(req.ID, `{"grant":"once","signin":true,"trust":true,"shown":"signin+home"}`, own)
	if tr := w.s.Signins.Trusted("alice"); c0 != 200 || len(tr) != 1 || tr[0].Tile != "apps/x" || tr[0].Via != "approval" || len(tr[0].Editors) != 2 || !stored(req.ID).UseSignin {
		t.Fatalf("approved with both lines ticked: %d %s — %+v", c0, b0, tr)
	}
	// her trust in the tile is no tick: the next start offers the line again, unticked, without the trust line
	if sess, _ = ask().Preview["session"].(map[string]any); sess["signInId"] != mine[0].ID || sess["signInTrust"] != nil || sess["signIn"] == "saved" {
		t.Fatalf("a start on the tile she trusts: %v", sess)
	}
	// a tile whose source she may not trust (the workspace's switch): the sheet offers no sign-in at all
	if _, err := w.s.Signins.SetTrustPolicy(false); err != nil {
		t.Fatal(err)
	}
	if sess, _ = ask().Preview["session"].(map[string]any); sess["signInId"] != "" || sess["signInTrust"] != nil {
		t.Fatalf("trusting forbidden: %v", sess)
	}
	// the answer never carries the sign-in's id or anything of its secret
	rec := w.do(w.full, "GET", "/api/xbin/delegate/start-defaults?tile=apps/x", "", alice)
	if b := rec.Body.String(); strings.Contains(b, "FAKEFAKE") || strings.Contains(b, "si_") {
		t.Fatalf("start-defaults says too much: %s", b)
	}
	// …and the agent is refused the sign-ins themselves
	for _, try := range [][3]string{{"GET", "/api/xbin/agent/signins", ""}, {"GET", "/api/xbin/agent/signins/uses", ""},
		{"POST", "/api/xbin/agent/signins", `{"harness":"claude","secret":"` + fakeSigninKey + `"}`}, {"POST", "/api/xbin/agent/signins/guided", `{"harness":"claude"}`}} {
		if rec := w.do(w.full, try[0], try[1], try[2], alice); rec.Code != 403 {
			t.Errorf("her agent, %s %s: %d %s", try[0], try[1], rec.Code, rec.Body.String())
		}
	}
}
