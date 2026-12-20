package server

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/agentpolicy"
	"github.com/xbin-dev/xbin/internal/agentprefs"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/term"
	"github.com/xbin-dev/xbin/internal/users"
	"github.com/xbin-dev/xbin/internal/xbinagent"
	sdkacp "github.com/xbin-dev/xbin/sdk/acp"
)

// covers D342 — the pick of a start that names no coding agent, as the
// providers route says it (`default`): the person's saved default where it
// can start, else xbin Agent where it can start and isn't hidden, else the
// first offered and not hidden (what launchers picked before), else the
// first offered.
func TestDefaultProviderRule(t *testing.T) {
	row := func(id string, unavailable string, hidden bool) providerRow {
		return providerRow{Provider: agent.Provider{ID: id}, Unavailable: unavailable, Hidden: hidden}
	}
	all := func(mod func(rs []providerRow)) []providerRow {
		rs := []providerRow{row("xbin", "", false), row("claude", "", false), row("codex", "", false), row("gemini", "", false), row("opencode", "", false)}
		if mod != nil {
			mod(rs)
		}
		return rs
	}
	for _, c := range []struct {
		name  string
		rows  []providerRow
		saved string
		want  string
	}{
		{"nothing saved: xbin Agent", all(nil), "", "xbin"},
		{"a saved default wins", all(nil), "opencode", "opencode"},
		{"a saved default that can't start here: xbin Agent", all(func(rs []providerRow) { rs[4].Unavailable = "kept off the tile" }), "opencode", "xbin"},
		{"a saved default the person hid still wins", all(func(rs []providerRow) { rs[2].Hidden = true }), "codex", "codex"},
		{"a saved id nobody knows: xbin Agent", all(nil), "nosuch", "xbin"},
		{"xbin Agent unavailable: the first offered, as before", all(func(rs []providerRow) { rs[0].Unavailable = "no model" }), "", "claude"},
		{"xbin Agent unavailable, the first hidden: the next", all(func(rs []providerRow) { rs[0].Unavailable = "no model"; rs[1].Hidden = true }), "", "codex"},
		{"xbin Agent hidden by the person: the first not hidden", all(func(rs []providerRow) { rs[0].Hidden = true }), "", "claude"},
		{"xbin Agent left out of the listing (a tile's rules)", all(func([]providerRow) {})[1:], "", "claude"},
		{"every one hidden: the first offered", all(func(rs []providerRow) {
			for i := range rs {
				rs[i].Hidden = true
			}
		}), "", "xbin"},
		{"nothing can start", []providerRow{row("xbin", "no model", false), row("claude", "kept off", false)}, "claude", ""},
		{"no rows", nil, "", ""},
	} {
		if got := defaultProvider(c.rows, c.saved); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// covers D342 — the workspace agent's default: xbin Agent wherever it is
// among the harnesses a start may run (startDefaults leaves an xbin Agent
// out where it can't start), after a harness the person's preference lets
// start unasked and before everything else; without it, D300's rule.
func TestDefaultHarnessXbin(t *testing.T) {
	h := func(id string, mods ...func(*startHarness)) startHarness {
		x := startHarness{ID: id, NeedsTicket: true}
		for _, m := range mods {
			m(&x)
		}
		return x
	}
	unasked := func(x *startHarness) { x.NeedsTicket = false }
	own := func(x *startHarness) { x.SignIn = "own" }
	conn := func(x *startHarness) { x.NoSignIn = true }
	for _, c := range []struct {
		name string
		hs   []startHarness
		want string
	}{
		{"xbin Agent there: it", []startHarness{h("xbin", conn), h("claude"), h("codex", conn), h("opencode", conn)}, "xbin"},
		{"before a login of the person's own", []startHarness{h("xbin", conn), h("claude", own), h("opencode", conn)}, "xbin"},
		{"before a saved sign-in the approval offers", []startHarness{h("xbin", conn), h("claude", func(x *startHarness) { x.SignInOffered = true })}, "xbin"},
		{"after one the preference lets start unasked", []startHarness{h("xbin", conn), h("claude", unasked)}, "claude"},
		{"xbin Agent itself unasked", []startHarness{h("xbin", conn, unasked), h("claude", unasked)}, "xbin"},
		{"not there: an own login, as D300", []startHarness{h("claude", own), h("opencode", conn)}, "claude"},
		{"not there: the connector's, OpenCode first, as D300", []startHarness{h("claude"), h("codex", conn), h("opencode", conn)}, "opencode"},
		{"not there, nothing runs: the first", []startHarness{h("claude"), h("gemini")}, "claude"},
		{"nothing", nil, ""},
	} {
		if got := defaultHarness(c.hs, nil); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// xbinTerm gives s's terminals xbin Agent's program (a stand-in) and a
// connector that offers a model to agent sessions.
func xbinTerm(s *Server) {
	s.Term.XbinProgram = xbinagent.New(xbinagent.Options{StandIn: []string{"/bin/true"}})
	s.Term.LLM = offerLLM{term.LLMOffer{Agents: true, Terminals: true, Wires: []string{sdkacp.WireChat, sdkacp.WireResponses}, Model: "up/m1"}, true}
}

type provRow struct {
	ID          string            `json:"id"`
	DefaultMode string            `json:"defaultMode"`
	Unavailable string            `json:"unavailable"`
	Default     bool              `json:"default"`
	Hidden      bool              `json:"hidden"`
	Connector   bool              `json:"connectorOnly"`
	Host        bool              `json:"hostProgram"`
	LLM         *term.ProviderLLM `json:"llm"`
}

// covers D342 — GET /agent/providers and POST /term/sessions for xbin
// Agent: available where its program is there and the connector serves
// the person, listed unavailable with one sentence (what an admin does)
// where not, the default wherever it can start and nothing the person
// chose says otherwise; a start that names none opens on the default, a
// start of an unavailable one is refused with the same sentence.
func TestXbinAgentProvidersRoute(t *testing.T) {
	h, s := termServer(t)
	t.Setenv(agent.FakeEnv, "")
	s.AgentPrefs = agentprefs.New(t.TempDir())
	s.AgentPrefs.Person = func(string) (int64, bool) { return 1, true }
	alice := s.Auth.NewSession("alice", "")
	get := func(q string) []provRow {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, withCookie("GET", "/api/xbin/agent/providers"+q, "", alice))
		if w.Code != 200 {
			t.Fatalf("providers%s: %d %s", q, w.Code, w.Body.String())
		}
		var rows []provRow
		if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil {
			t.Fatal(err)
		}
		return rows
	}
	of := func(rows []provRow, id string) (provRow, bool) {
		for _, r := range rows {
			if r.ID == id {
				return r, true
			}
		}
		return provRow{}, false
	}
	def := func(rows []provRow) string {
		n, id := 0, ""
		for _, r := range rows {
			if r.Default {
				n++
				id = r.ID
			}
		}
		if n > 1 {
			t.Fatalf("%d rows say default", n)
		}
		return id
	}
	xbinTerm(s)
	for _, q := range []string{"", "?cwd=apps/x", "?cwd=apps/x&all=1"} {
		rows := get(q)
		x, ok := of(rows, "xbin")
		if !ok || x.Unavailable != "" || !x.Connector || !x.Host || def(rows) != "xbin" || rows[0].ID != "xbin" {
			t.Fatalf("%s: xbin Agent %+v (default %q)", q, x, def(rows))
		}
		if x.DefaultMode != "ask" { // no sandbox here: it asks (D312's hands-off is a confined sandbox's)
			t.Errorf("%s: default mode %q", q, x.DefaultMode)
		}
		if l := x.LLM; l == nil || l.Use != "connector" || !l.Connector || !l.Forced {
			t.Errorf("%s: what it runs on: %+v", q, l)
		}
	}
	// the person's own choices
	if _, err := s.AgentPrefs.Update("alice", []byte(`{"harness":"codex","lastKind":"agent"}`)); err != nil {
		t.Fatal(err)
	}
	if d := def(get("?cwd=apps/x&all=1")); d != "codex" {
		t.Fatalf("a saved default: %q", d)
	}
	if _, err := s.AgentPrefs.Update("alice", []byte(`{"harness":null,"harnesses":{"xbin":{"hidden":true}}}`)); err != nil {
		t.Fatal(err)
	}
	if rows := get(""); def(rows) != "claude" || !rows[0].Hidden {
		t.Fatalf("hidden by the person: default %q", def(rows))
	}
	if _, err := s.AgentPrefs.Update("alice", []byte(`{"harnesses":{"xbin":null}}`)); err != nil {
		t.Fatal(err)
	}

	// unavailable: one sentence, what an admin does — and the default falls back
	s.Term.BxPath = "/bin/true" // a start is judged before anything is spawned
	post := func(body string) (int, string) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, withCookie("POST", "/api/xbin/term/sessions", body, alice))
		return w.Code, w.Body.String()
	}
	for _, c := range []struct {
		name string
		set  func()
		want string
	}{
		{"no connector", func() { s.Term.LLM = nil }, "runs on the workspace's language models, and none is connected: an admin connects one in the admin console"},
		{"the connector not ready", func() { s.Term.LLM = offerLLM{ok: false} }, "runs on the workspace's language models, and none is connected: an admin connects one"},
		{"the connector off for coding agents", func() { s.Term.LLM = offerLLM{term.LLMOffer{Terminals: true}, true} }, "switched off for coding agents: an admin switches it on with bx llm sessions agents=on"},
		{"no model for the person", func() {
			s.Term.LLM = offerLLM{term.LLMOffer{Agents: true, Wires: []string{sdkacp.WireChat}}, true}
		}, "has no model to run on, as the workspace's LLM connector offers none you may use here: an admin sets one"},
		{"no program", func() { s.Term.XbinProgram = nil }, "xbin Agent isn't available: this xbind has no program for xbin Agent."},
		{"no build in the install", func() {
			s.Term.XbinProgram = xbinagent.New(xbinagent.Options{Missing: "this xbin install has no build of it (/p/bin/sealed/wsagent-1 is missing) — reinstall the release bundle"})
		}, "xbin Agent isn't available: this xbin install has no build of it (/p/bin/sealed/wsagent-1 is missing) — reinstall the release bundle."},
	} {
		xbinTerm(s)
		c.set()
		for _, q := range []string{"", "?cwd=apps/x&all=1"} {
			rows := get(q)
			x, _ := of(rows, "xbin")
			if !strings.Contains(x.Unavailable, c.want) || def(rows) != "claude" {
				t.Errorf("%s%s: %+v (default %q)", c.name, q, x, def(rows))
			}
		}
		if _, ok := of(get("?cwd=apps/x"), "xbin"); ok {
			t.Errorf("%s: an unavailable xbin Agent offered on a tile", c.name)
		}
		if code, body := post(`{"cwd":"apps/x","kind":"agent","provider":"xbin"}`); code != 409 || !strings.Contains(body, c.want) {
			t.Errorf("%s: its start: %d %s", c.name, code, body)
		}
	}

	// the tile's rules keep it out: as any coding agent
	xbinTerm(s)
	why := errors.New("Finance allows these coding agents only: claude, codex (not xbin)")
	s.Term.AgentGate = func(_ auth.Principal, tile, harness string) error {
		if tile == "apps/x" && harness == "xbin" {
			return why
		}
		return nil
	}
	rows := get("?cwd=apps/x&all=1")
	if x, _ := of(rows, "xbin"); x.Unavailable != why.Error() || def(rows) != "claude" {
		t.Fatalf("kept off the tile: %+v (default %q)", x, def(rows))
	}
	s.Term.AgentGate = nil

	// a start that names none opens on the default; xbin Agent's sign-in of its own is refused
	if err := os.MkdirAll(filepath.Join(s.Term.Root, "apps", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if code, body := post(`{"cwd":"apps/x","kind":"agent"}`); code != 200 || !strings.Contains(body, `"provider":"xbin"`) {
		t.Fatalf("a start that names none: %d %s", code, body)
	}
	if code, body := post(`{"cwd":"apps/x","kind":"agent","provider":"xbin","llm":"own"}`); code != 409 || !strings.Contains(body, "no sign-in of its own") {
		t.Fatalf("xbin Agent on an own sign-in: %d %s", code, body)
	}
	// xbin Agent unavailable: on a manager of its own. The session just started reads its manager's program from
	// its start's goroutine (waitProgram), so that manager's is never swapped under it (a data race the race
	// detector found: the field is set once before serving, in xbind)
	h2, s2 := termServer(t)
	s2.AgentPrefs = s.AgentPrefs
	s2.Term.BxPath, s2.Term.LLM = "/bin/true", s.Term.LLM
	if err := os.MkdirAll(filepath.Join(s2.Term.Root, "apps", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	h2.ServeHTTP(w, withCookie("POST", "/api/xbin/term/sessions", `{"cwd":"apps/x","kind":"agent"}`, s2.Auth.NewSession("alice", "")))
	if code, body := w.Code, w.Body.String(); code != 200 || !strings.Contains(body, `"provider":"claude"`) {
		t.Fatalf("a start that names none, xbin Agent unavailable: %d %s", code, body)
	}
}

// covers D342 — start-defaults (what a start by the person's agent opens
// on): xbin Agent where it can start; the person's choices win; where it
// can't start it is not among the harnesses at all and the pick is D300's.
func TestDelegateStartDefaultsXbin(t *testing.T) {
	w := delegateWorld(t)
	alice := delegateCred("d-alice")
	get := func() startDefaultsView {
		t.Helper()
		rec := w.do(w.full, "GET", "/api/xbin/delegate/start-defaults?tile=apps/x", "", alice)
		if rec.Code != 200 {
			t.Fatalf("start-defaults: %d %s", rec.Code, rec.Body.String())
		}
		return decode[startDefaultsView](t, rec)
	}
	has := func(d startDefaultsView, id string) bool { _, ok := d.of(id); return ok }
	if d := get(); has(d, "xbin") || d.Harness == "xbin" {
		t.Fatalf("no program, no connector: %+v", d)
	}
	xbinTerm(w.s)
	d := get()
	if !has(d, "xbin") || d.Harness != "xbin" || d.Chosen == nil || d.Chosen.Harness != "xbin" || d.Chosen.Mode != "auto" {
		t.Fatalf("xbin Agent there: %+v %+v", d, d.Chosen)
	}
	// the person's preference for the sessions their agent starts wins
	if _, err := w.s.AgentPrefs.Update("alice", []byte(`{"agentSessions":{"harness":"opencode"}}`)); err != nil {
		t.Fatal(err)
	}
	if d := get(); d.Harness != "opencode" {
		t.Fatalf("the preference: %q", d.Harness)
	}
	if _, err := w.s.AgentPrefs.Update("alice", []byte(`{"agentSessions":{"harness":null}}`)); err != nil {
		t.Fatal(err)
	}
	// …and one their preference lets start unasked
	w.policy.set(func(p *dPolicy) { p.prefs["alice"] = delegation.StartPrefs{Mode: "default", API: true} })
	if d := get(); d.Harness == "xbin" {
		t.Fatalf("a harness that starts unasked: %q", d.Harness)
	}
	w.policy.set(func(p *dPolicy) { delete(p.prefs, "alice") })
	// the tile's rules keep it out: D300's pick
	w.policy.set(func(p *dPolicy) { p.denyHarness = map[string]bool{"xbin": true} })
	if d := get(); has(d, "xbin") || d.Harness == "xbin" {
		t.Fatalf("kept off: %+v", d)
	}
	w.policy.set(func(p *dPolicy) { p.denyHarness = nil })
	// the connector can't serve the person: not among them
	w.s.Term.LLM = nil
	if d := get(); has(d, "xbin") || d.Harness == "xbin" {
		t.Fatalf("no connector: %+v", d)
	}
}

// covers D342 — an admin who left xbin Agent out of the workspace's harness
// list keeps it out across a downgrade cycle: an older xbind rewrites
// users.json (dropping what it doesn't know, the record of the catalog the
// list knew among it) and this xbind reads it again — xbin Agent is neither
// offered on a tile nor the default there.
func TestXbinAgentLeftOutSurvivesADowngrade(t *testing.T) {
	h, s := termServer(t)
	t.Setenv(agent.FakeEnv, "")
	s.AgentPrefs = agentprefs.New(t.TempDir())
	s.AgentPrefs.Person = func(string) (int64, bool) { return 1, true }
	xbinTerm(s)
	alice := s.Auth.NewSession("alice", "")
	data := t.TempDir()
	gate := func(us *users.Store) {
		s.Term.AgentGate = func(_ auth.Principal, tile, harness string) error {
			return agentpolicy.Check(us.AgentLayers(tile), agentpolicy.Ask{Harness: harness}).Err()
		}
	}
	check := func(when string) {
		t.Helper()
		for _, q := range []string{"?cwd=apps/x", "?cwd=apps/x&all=1"} {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, withCookie("GET", "/api/xbin/agent/providers"+q, "", alice))
			var rows []provRow
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &rows) != nil {
				t.Fatalf("%s: providers%s: %d %s", when, q, w.Code, w.Body.String())
			}
			def := ""
			for _, r := range rows {
				if r.Default {
					def = r.ID
				}
				if r.ID == sdkacp.XbinAgentID && r.Unavailable == "" {
					t.Errorf("%s: providers%s offers xbin Agent: %+v", when, q, r)
				}
			}
			if def != "claude" {
				t.Errorf("%s: providers%s: the default is %q, want claude", when, q, def)
			}
		}
	}
	us, err := users.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := us.Upsert(users.User{ID: "alice", Role: users.RoleUser}, "password1"); err != nil {
		t.Fatal(err)
	}
	p, err := agentpolicy.ParsePatch(map[string]json.RawMessage{"harnesses": json.RawMessage(`["claude","codex","gemini","opencode"]`)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := us.SetWorkspaceAgents(p, "", nil); err != nil {
		t.Fatal(err)
	}
	gate(us)
	check("the admin left it out")

	// an older xbind adds a user: it writes users.json with the keys it knows
	path := filepath.Join(data, "users.json")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	delete(doc, "agentCatalog")
	var people []json.RawMessage
	_ = json.Unmarshal(doc["users"], &people)
	doc["users"], _ = json.Marshal(append(people, json.RawMessage(`{"id":"dave","role":"user","tiles":{},"passHash":"x","created":1}`)))
	b, _ = json.MarshalIndent(doc, "", "  ")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if us, err = users.Open(data); err != nil {
		t.Fatal(err)
	}
	if _, ok := us.Get("dave"); !ok {
		t.Fatal("the premise: the older xbind's users.json wasn't read")
	}
	gate(us)
	check("after a downgrade cycle")
}
