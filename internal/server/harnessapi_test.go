package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/agentprefs"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/harness"
	"github.com/xbin-dev/xbin/internal/users"
)

// harnessServer is termServer with a store: available (a rootfs that
// says its versions, a bx), its index a local server answering 404, and
// carol — an org's admin who is not the workspace's.
func harnessServer(t *testing.T) (http.Handler, *Server) {
	t.Helper()
	h, s := termServer(t)
	rootfs := t.TempDir()
	if err := os.MkdirAll(filepath.Join(rootfs, "etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootfs, harness.ManifestPath), []byte("@anthropic-ai/claude-code 2.1.280\n@agentclientprotocol/claude-agent-acp 0.81.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	reg := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(reg.Close)
	s.Harnesses = harness.New(harness.Config{Dir: filepath.Join(t.TempDir(), "h"), Rootfs: rootfs, Bx: "/x/bx", Isolated: true,
		Index: harness.Index{NPM: reg.URL, GitHub: reg.URL, Client: reg.Client()}})
	t.Cleanup(s.Harnesses.Close)
	if _, err := s.Auth.Users.Upsert(users.User{ID: "carol", Role: users.RoleUser}, "pw"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Auth.Users.UpsertOrg(users.Org{ID: "fin", Name: "Finance", Members: []users.Member{{ID: "carol", Level: "terminal", Admin: true}}}); err != nil {
		t.Fatal(err)
	}
	return h, s
}

// covers D339 — the routes are a workspace admin's in their own session:
// a person who isn't one, an org's admin, a tile's credentials, view-as
// and a delegate are refused, on every route.
func TestHarnessRoutesAuth(t *testing.T) {
	h, s := harnessServer(t)
	alice, bob, carol := s.Auth.NewSession("alice", ""), s.Auth.NewSession("bob", ""), s.Auth.NewSession("carol", "")
	routes := []struct{ method, path, body string }{
		{"GET", "/api/xbin/agent/harnesses", ""},
		{"POST", "/api/xbin/agent/harnesses/check", ""},
		{"POST", "/api/xbin/agent/harnesses/claude/update", ""},
		{"POST", "/api/xbin/agent/harnesses/claude/use", `{"release":"builtin"}`},
		{"POST", "/api/xbin/agent/harnesses/alert/dismiss", ""},
	}
	bearer := func(tok, method, path, body string) *http.Request {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+tok)
		return r
	}
	for _, rt := range routes {
		for name, req := range map[string]*http.Request{
			"a person who isn't an admin":    withCookie(rt.method, rt.path, rt.body, bob),
			"an org's admin":                 withCookie(rt.method, rt.path, rt.body, carol),
			"an admin's tile terminal token": bearer(s.Auth.MintTerminal("apps/x", "alice"), rt.method, rt.path, rt.body),
			"an admin's workspace terminal":  bearer(s.Auth.MintTerminal("", "alice"), rt.method, rt.path, rt.body),
			"nobody":                         httptest.NewRequest(rt.method, rt.path, strings.NewReader(rt.body)),
		} {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != http.StatusForbidden && w.Code != http.StatusUnauthorized {
				t.Errorf("%s %s as %s: %d %s", rt.method, rt.path, name, w.Code, w.Body.String())
			}
		}
	}
	// the handlers hold on their own too: a frame, view-as, a delegate
	handlers := []http.HandlerFunc{s.apiHarnesses, s.apiHarnessesCheck, s.apiHarnessUpdate, s.apiHarnessUse, s.apiHarnessAlertDismiss}
	admin, _ := s.Auth.Users.Get("alice")
	for name, p := range map[string]auth.Principal{
		"a frame of an admin's":        {Component: "apps/x", Via: "frame", UserID: "alice", User: admin},
		"an admin viewing as an admin": {UserID: "dave", User: admin, Impersonator: "alice"},
		"an admin's workspace agent":   {UserID: "alice", User: admin, Via: "delegate", Agent: "xbin/wsagent"},
	} {
		for i, hf := range handlers {
			if w := callAs(hf, p, "POST", "/agent/harnesses/x/use", `{"release":"builtin"}`); w.Code != http.StatusForbidden {
				t.Errorf("%s reached handler %d: %d %s", name, i, w.Code, w.Body.String())
			}
		}
	}
	// a workspace admin: her session, and the root token
	for name, req := range map[string]*http.Request{
		"an admin's session": withCookie("GET", "/api/xbin/agent/harnesses", "", alice),
		"the root token":     bearer(s.Auth.OwnerTokenValue(), "GET", "/api/xbin/agent/harnesses", ""),
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Errorf("%s: %d %s", name, w.Code, w.Body.String())
		}
	}
}

// The view's shape, a switch, the refusals' statuses.
func TestHarnessRoutes(t *testing.T) {
	h, s := harnessServer(t)
	alice := s.Auth.NewSession("alice", "")
	do := func(method, path, body string) (int, string) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, withCookie(method, "/api/xbin/agent/harnesses"+path, body, alice))
		return w.Code, strings.TrimSpace(w.Body.String())
	}
	c, b := do("GET", "", "")
	var v harness.View
	if err := json.Unmarshal([]byte(b), &v); c != 200 || err != nil || !v.Available || len(v.Harnesses) != 5 || v.Harnesses[0].PartOf != harness.PartOfXbin {
		t.Fatalf("GET: %d %s", c, b)
	}
	if c, b := do("POST", "/xbin/update", ""); c != 409 || !strings.Contains(b, "part of xbin") { // xbin Agent (D342)
		t.Fatalf("update xbin Agent: %d %s", c, b)
	}
	if c, b := do("POST", "/xbin/use", `{"release":"builtin"}`); c != 409 || !strings.Contains(b, "part of xbin") {
		t.Fatalf("switch xbin Agent: %d %s", c, b)
	}
	cl := v.Harnesses[1]
	if cl.ID != "claude" || cl.Name != "Claude Code" || !cl.Shown || cl.Active.Source != "builtin" ||
		cl.Builtin.Packages[1] != (harness.PkgVer{Name: "@anthropic-ai/claude-code", Version: "2.1.280"}) || cl.Releases == nil {
		t.Fatalf("claude: %+v", cl)
	}
	for _, key := range []string{`"available":true`, `"reason":""`, `"autoUpdate":false`, `"busy":""`, `"releases":[]`, `"latest":{"packages":[]`} {
		if !strings.Contains(b, key) {
			t.Errorf("GET lacks %s: %s", key, b)
		}
	}
	for _, c := range []struct {
		method, path, body string
		code               int
		want               string
	}{
		{"POST", "/claude/use", `{"release":"builtin"}`, 200, `"available":true`},
		{"POST", "/claude/use", `{"release":"r123"}`, 404, "no such release"},
		{"POST", "/claude/use", `{}`, 400, "release"},
		{"POST", "/claude/use", `{"release":"builtin","x":1}`, 400, "release"},
		{"POST", "/nope/use", `{"release":"builtin"}`, 404, "no such coding agent"},
		{"POST", "/nope/update", ``, 404, "no such coding agent"},
		{"POST", "/alert/dismiss", ``, 200, `{"dismissed":false}`},
	} {
		if code, body := do(c.method, c.path, c.body); code != c.code || !strings.Contains(body, c.want) {
			t.Errorf("%s %s %s: %d %s, want %d %q", c.method, c.path, c.body, code, body, c.code, c.want)
		}
	}
	// a check that can't read the registry: 200, each harness's latest says why
	c, b = do("POST", "/check", "")
	if c != 200 || !strings.Contains(b, `answered 404 Not Found`) || !strings.Contains(b, `"checkedAt":"20`) {
		t.Fatalf("check: %d %s", c, b)
	}
	// unavailable: GET says why, the actions are 503 with it
	s.Harnesses = harness.New(harness.Config{Dir: filepath.Join(t.TempDir(), "h")})
	if c, b := do("GET", "", ""); c != 200 || !strings.Contains(b, `"available":false`) || !strings.Contains(b, "need isolation") {
		t.Fatalf("unavailable GET: %d %s", c, b)
	}
	for _, p := range []string{"/check", "/claude/update"} {
		if c, b := do("POST", p, ""); c != 503 || !strings.Contains(b, "need isolation") {
			t.Errorf("unavailable %s: %d %s", p, c, b)
		}
	}
	s.Harnesses = nil // no store at all: as unavailable
	if c, b := do("GET", "", ""); c != 200 || !strings.Contains(b, `"available":false`) {
		t.Fatalf("nil GET: %d %s", c, b)
	}
}

// The `harnesses` event reaches workspace admins' own sockets only.
func TestHarnessesEventAudience(t *testing.T) {
	_, s := harnessServer(t)
	admin, _ := s.Auth.Users.Get("alice")
	bob, _ := s.Auth.Users.Get("bob")
	for name, c := range map[string]struct {
		p    auth.Principal
		want bool
	}{
		"an admin":         {auth.Principal{UserID: "alice", User: admin}, true},
		"the root token":   {auth.Principal{Owner: true}, true},
		"a person":         {auth.Principal{UserID: "bob", User: bob}, false},
		"an admin's frame": {auth.Principal{UserID: "alice", User: admin, Component: "apps/x", Via: "frame"}, false},
		"a delegate":       {auth.Principal{UserID: "alice", User: admin, Agent: "xbin/wsagent"}, false},
	} {
		if got := (harnessesEvent{}).VisibleTo(c.p); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	if b, _ := json.Marshal(harnessesEvent{}); string(b) != `{}` {
		t.Fatalf("event data %s", b)
	}
}

// covers D339/D340 — a provider row's version (the store's) and, for a
// person in their own session, hidden; a row with neither is as before.
func TestProvidersVersionAndHidden(t *testing.T) {
	h, s := harnessServer(t)
	s.AgentPrefs = agentprefs.New(t.TempDir())
	bob := s.Auth.NewSession("bob", "")
	get := func(req *http.Request) []map[string]any {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		var rows []map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &rows); w.Code != 200 || err != nil {
			t.Fatalf("providers: %d %s", w.Code, w.Body.String())
		}
		return rows
	}
	of := func(rows []map[string]any, id string) map[string]any {
		for _, r := range rows {
			if r["id"] == id {
				return r
			}
		}
		return nil
	}
	rows := get(withCookie("GET", "/api/xbin/agent/providers", "", bob))
	if c := of(rows, "claude"); c["version"] != "2.1.280" || c["hidden"] != nil {
		t.Fatalf("claude: %v", c)
	}
	if _, has := of(rows, "codex")["version"]; has { // codex: the base says nothing
		t.Fatalf("codex: %v", of(rows, "codex"))
	}
	if _, err := s.AgentPrefs.Update("bob", []byte(`{"harness":"gemini","harnesses":{"gemini":{"hidden":true}}}`)); err != nil {
		t.Fatal(err)
	}
	if p := s.AgentPrefs.Get("bob"); p.Harness != "" || !p.Harnesses["gemini"].Hidden {
		t.Fatalf("hiding the default: %+v", p)
	}
	rows = get(withCookie("GET", "/api/xbin/agent/providers", "", bob))
	if g, c := of(rows, "gemini"), of(rows, "claude"); g["hidden"] != true || c["hidden"] != nil {
		t.Fatalf("hidden: %v / %v", g, c)
	}
	// the tile window's launcher and the Agent tab (web/frame-launcher.js,
	// web/bx-agent.js) call it with the page's own fetch from the shell —
	// the person's session cookie, as for GET /agent/prefs — and with
	// ?cwd=<tile>&all=1: they get hidden too
	s.Term.TileAt = func(rel string) (string, bool) { return "apps/x", rel == "apps/x" }
	rows = get(withCookie("GET", "/api/xbin/agent/providers?cwd=apps/x&all=1", "", bob))
	if g := of(rows, "gemini"); g == nil || g["hidden"] != true {
		t.Fatalf("the launcher's call: %v", rows)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, withCookie("GET", "/api/xbin/agent/prefs", "", bob))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"hidden":true`) {
		t.Fatalf("the same credential's prefs: %d %s", w.Code, w.Body.String())
	}
	// not for his terminal's token, nor anyone else
	r := httptest.NewRequest("GET", "/api/xbin/agent/providers", nil)
	r.Header.Set("Authorization", "Bearer "+s.Auth.MintTerminal("apps/x", "bob"))
	if rows := get(r); rows[2]["hidden"] != nil {
		t.Fatalf("a terminal sees hidden: %v", rows[2])
	}
	if rows := get(withCookie("GET", "/api/xbin/agent/providers", "", s.Auth.NewSession("alice", ""))); rows[2]["hidden"] != nil {
		t.Fatalf("another person sees bob's hidden: %v", rows[2])
	}
}
