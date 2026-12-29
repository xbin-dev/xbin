package broker

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/sesslimits"
	"github.com/xbin-dev/xbin/internal/term"
	"github.com/xbin-dev/xbin/internal/users"
)

// sessFx is orgFixture's workspace (org sales owns apps/email: carol
// admins it, bob is a member, alice reads; root2 is a workspace admin)
// plus org ops (dave admins it, owns apps/ops), the admin console, and
// the sessions open now (set by a test).
type sessFx struct {
	t    *testing.T
	b    *Broker
	st   *users.Store
	open []term.OpenSession
}

func sessFixture(t *testing.T) *sessFx {
	t.Helper()
	lfx := limitsFixture(t) // (+ dave, the admin console)
	fx := &sessFx{t: t, b: lfx.b, st: lfx.st}
	if _, err := fx.st.UpsertOrg(users.Org{ID: "ops", Name: "Ops", Members: []users.Member{{ID: "dave", Level: users.LevelTerminal, Admin: true}}}); err != nil {
		t.Fatal(err)
	}
	sales, _ := fx.st.Org("sales")
	sales.Name = "Sales"
	if _, err := fx.st.UpsertOrg(*sales); err != nil {
		t.Fatal(err)
	}
	if err := fx.st.SetOwner("apps/ops", "org:ops"); err != nil {
		t.Fatal(err)
	}
	fx.b.OpenSessions = func() []term.OpenSession { return fx.open }
	return fx
}

func (fx *sessFx) do(p auth.Principal, method, url, body string) (int, map[string]any) {
	fx.t.Helper()
	h := map[string]http.HandlerFunc{"GET": fx.b.apiSessLimitsGet, "PUT": fx.b.apiSessLimitsPut}[method]
	var pv map[string]string
	switch {
	case strings.HasPrefix(url, "/limits/sessions/mine"):
		h = fx.b.apiSessLimitsMine
	case strings.HasPrefix(url, "/limits/sessions/people/"):
		h, pv = fx.b.apiSessLimitsPerson, map[string]string{"user": strings.TrimPrefix(url, "/limits/sessions/people/")}
	}
	w := call(fx.t, h, p, method, url, body, pv)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	if out == nil {
		out = map[string]any{"raw": w.Body.String()}
	}
	return w.Code, out
}

func (fx *sessFx) principals() map[string]auth.Principal {
	ps := (&limitsFx{t: fx.t, b: fx.b, st: fx.st}).principals()
	ps["dave"] = principalFor(fx.t, fx.st, "dave") // (ops's admin now)
	carol := principalFor(fx.t, fx.st, "carol")
	ps["carol"] = carol
	ps["shellC"] = auth.Principal{Component: "shell", Via: "frame", UserID: "carol", Gen: "s.1", Access: carol.Access}
	root2 := principalFor(fx.t, fx.st, "root2")
	ps["delegate"] = auth.Principal{UserID: "root2", User: root2.User, Access: root2.Access, Agent: "xbin/agent", Via: "delegate"}
	ps["delegateCarol"] = auth.Principal{UserID: "carol", User: carol.User, Access: carol.Access, Agent: "xbin/agent", Via: "delegate"}
	return ps
}

// covers D320's authority: a workspace admin sets the workspace's and
// every org's; an org's admin their org's alone (never another org's, nor
// the workspace's); a member sets nothing and reads their own; a tile's
// credentials (its backend, frame, terminal) read and set nothing; the
// admin console sets as its driver (an admin's) or not at all; the shell's
// frame as its person; view-as and a person's workspace agent set nothing.
func TestSessionLimitsAuthority(t *testing.T) {
	fx := sessFixture(t)
	ps := fx.principals()
	ws, org := `{"perPerson": 20}`, `{"org": "sales", "perPerson": 4}`
	person, personOrg := `{"limit": 5}`, `{"org": "sales", "limit": 2}`
	cases := []struct {
		who, method, url, body string
		want                   int
	}{
		{"root", "PUT", "/limits/sessions", ws, 200},
		{"root2", "PUT", "/limits/sessions", `{"total": 80}`, 200},
		{"consoleA", "PUT", "/limits/sessions", ws, 200},
		{"consoleB", "PUT", "/limits/sessions", ws, 403},
		{"carol", "PUT", "/limits/sessions", ws, 403},
		{"carol", "PUT", "/limits/sessions", org, 200},
		{"carol", "PUT", "/limits/sessions/people/bob", personOrg, 200},
		{"carol", "PUT", "/limits/sessions/people/bob", person, 403},
		{"shellC", "PUT", "/limits/sessions", org, 200},
		{"carol", "PUT", "/limits/sessions", `{"org": "ops", "perPerson": 4}`, 403},
		{"carol", "PUT", "/limits/sessions", `{"org": "nope", "perPerson": 4}`, 403},
		{"root2", "PUT", "/limits/sessions", `{"org": "nope", "perPerson": 4}`, 404},
		{"dave", "PUT", "/limits/sessions", `{"org": "ops", "perPerson": 4}`, 200},
		{"dave", "PUT", "/limits/sessions", org, 403},
		{"root2", "PUT", "/limits/sessions", `{"org": "ops", "perPerson": 6}`, 200},
		{"root2", "PUT", "/limits/sessions/people/alice", person, 200},
		{"bob", "PUT", "/limits/sessions", org, 403},
		{"bob", "PUT", "/limits/sessions/people/bob", person, 403},
		{"alice", "PUT", "/limits/sessions", ws, 403},
		{"instance", "PUT", "/limits/sessions", ws, 403},
		{"frame", "PUT", "/limits/sessions", org, 403},
		{"terminal", "PUT", "/limits/sessions", org, 403},
		{"agent", "PUT", "/limits/sessions", ws, 403},
		{"viewAs", "PUT", "/limits/sessions", org, 403},
		{"delegate", "PUT", "/limits/sessions", ws, 403},
		{"delegate", "PUT", "/limits/sessions/people/alice", person, 403},
		{"delegateCarol", "PUT", "/limits/sessions", org, 403},
		// reads
		{"alice", "GET", "/limits/sessions", "", 200},
		{"alice", "GET", "/limits/sessions/mine", "", 200},
		{"viewAs", "GET", "/limits/sessions/mine", "", 200},
		{"delegate", "GET", "/limits/sessions/mine", "", 200},
		{"instance", "GET", "/limits/sessions", "", 403},
		{"instance", "GET", "/limits/sessions/mine", "", 403},
		{"terminal", "GET", "/limits/sessions/mine", "", 403},
		{"frame", "GET", "/limits/sessions", "", 403},
		// bounds and shapes
		{"root2", "PUT", "/limits/sessions", `{"perPerson": 0}`, 400},
		{"root2", "PUT", "/limits/sessions", `{"perPerson": 1025}`, 400},
		{"root2", "PUT", "/limits/sessions", `{"perPerson": 2.5}`, 400},
		{"root2", "PUT", "/limits/sessions", `{"perPerson": "8"}`, 400},
		{"root2", "PUT", "/limits/sessions", `{}`, 400},
		{"root2", "PUT", "/limits/sessions", `{"org": "sales", "total": 9}`, 400},
		{"root2", "PUT", "/limits/sessions", `{"perPerson": 1024, "total": 1}`, 200}, // allowed; the UI says the total wins
		{"root2", "PUT", "/limits/sessions/people/nobody", person, 404},
		{"root2", "PUT", "/limits/sessions/people/owner", person, 404},
		{"root2", "PUT", "/limits/sessions/people/alice", `{}`, 400},
		{"root2", "PUT", "/limits/sessions/people/alice", `{"limit": null}`, 200},
		{"root2", "PUT", "/limits/sessions", `{"perPerson": null, "total": null}`, 200},
	}
	for _, c := range cases {
		code, out := fx.do(ps[c.who], c.method, c.url, c.body)
		if code != c.want {
			t.Errorf("%s %s %s %s: %d %v, want %d", c.who, c.method, c.url, c.body, code, out, c.want)
		}
	}
	doc := fx.b.sessLimits().Doc()
	if doc.Workspace.PerPerson != nil || doc.Workspace.Total != nil || doc.Workspace.People != nil {
		t.Errorf("the workspace's after nulls: %+v", doc.Workspace)
	}
	if o := doc.Orgs["sales"]; o == nil || o.PerPerson.Value != 4 || o.People["bob"].Value != 2 || o.PerPerson.By != "user:carol" {
		t.Errorf("sales: %+v", o)
	}
	if o := doc.Orgs["ops"]; o == nil || o.PerPerson.Value != 6 || o.PerPerson.By != "user:root2" {
		t.Errorf("ops: %+v", o)
	}
}

func scopeOf(out map[string]any, org string) map[string]any {
	if org == "" {
		m, _ := out["workspace"].(map[string]any)
		return m
	}
	l, _ := out["orgs"].([]any)
	for _, s := range l {
		if m, _ := s.(map[string]any); m["org"] == org {
			return m
		}
	}
	return nil
}

func personIn(scope map[string]any, user string) map[string]any {
	l, _ := scope["people"].([]any)
	for _, r := range l {
		if m, _ := r.(map[string]any); m["user"] == user {
			return m
		}
	}
	return nil
}

func limitOf(m map[string]any, key string) (float64, string) {
	l, _ := m[key].(map[string]any)
	v, _ := l["value"].(float64)
	s, _ := l["source"].(string)
	return v, s
}

// covers D320's views: a workspace admin sees the workspace's scope — the
// default and the total with the use beside them, each person with
// sessions open (or an own limit) with their count, the limit that
// applies and its source — and every org's; an org admin their org's
// alone; a member only their own (mine: their counts, the orgs that cap
// them, and what a new session on a tile would meet, in the refusal's
// words). Counts follow the org that owns a session's tile now.
func TestSessionLimitsViews(t *testing.T) {
	fx := sessFixture(t)
	ps := fx.principals()
	fx.open = []term.OpenSession{
		{HomeKey: "bob", Tile: "apps/email"}, {HomeKey: "bob", Tile: "apps/email"}, {HomeKey: "bob", Tile: "apps/notes"},
		{HomeKey: "alice", Tile: "apps/notes"}, {HomeKey: "owner", Tile: "apps/notes"}, {HomeKey: "ghost", Tile: "apps/ops"},
	}
	for _, c := range []struct{ who, url, body string }{
		{"root2", "/limits/sessions/people/alice", `{"limit": 50}`},
		{"carol", "/limits/sessions", `{"org": "sales", "perPerson": 2}`},
		{"root2", "/limits/sessions/people/dave", `{"org": "sales", "limit": 1}`},
	} {
		if code, out := fx.do(ps[c.who], "PUT", c.url, c.body); code != 200 {
			t.Fatalf("%s %s: %d %v", c.who, c.url, code, out)
		}
	}

	code, out := fx.do(ps["root2"], "GET", "/limits/sessions", "")
	if code != 200 || out["canSetWorkspace"] != true || out["unreadable"] != nil {
		t.Fatalf("root2: %d %v", code, out)
	}
	ws := scopeOf(out, "")
	if v, s := limitOf(ws, "perPerson"); v != 32 || s != "default" || ws["perPerson"].(map[string]any)["open"] != 3.0 {
		t.Errorf("the default: %v", ws["perPerson"])
	}
	if v, _ := limitOf(ws, "total"); v != 64 || ws["total"].(map[string]any)["open"] != 6.0 {
		t.Errorf("the total: %v", ws["total"])
	}
	for user, want := range map[string]struct {
		open, limit float64
		source      string
	}{"bob": {3, 32, "default"}, "alice": {1, 50, "own"}, "": {1, 32, "default"}, "ghost": {1, 32, "default"}} {
		row := personIn(ws, user)
		if v, s := limitOf(row, "limit"); row == nil || row["open"] != want.open || v != want.limit || s != want.source {
			t.Errorf("workspace row %q: %v", user, row)
		}
	}
	if personIn(ws, "ghost")["gone"] != true || personIn(ws, "")["name"] != nil {
		t.Errorf("a deleted account's sessions, the root token's: %v %v", personIn(ws, "ghost"), personIn(ws, ""))
	}
	if c, _ := ws["candidates"].([]any); len(c) < 5 {
		t.Errorf("candidates: %v", ws["candidates"])
	}
	sales := scopeOf(out, "sales")
	if v, s := limitOf(sales, "perPerson"); v != 2 || s != "org" || sales["perPerson"].(map[string]any)["open"] != 2.0 || sales["name"] != "Sales" {
		t.Errorf("sales: %v", sales)
	}
	if row := personIn(sales, "bob"); row == nil || row["open"] != 2.0 {
		t.Errorf("bob on sales's tiles: %v", row)
	} else if v, s := limitOf(row, "limit"); v != 2 || s != "org" {
		t.Errorf("bob's limit there: %v", row)
	} else if w, _ := limitOf(row, "workspace"); w != 32 {
		t.Errorf("bob's workspace limit beside it: %v", row)
	}
	if row := personIn(sales, "dave"); row == nil || row["open"] != 0.0 {
		t.Errorf("dave, an own limit and nothing open: %v", row)
	} else if v, s := limitOf(row, "limit"); v != 1 || s != "own" {
		t.Errorf("dave's: %v", row)
	}
	if personIn(sales, "alice") != nil {
		t.Errorf("alice has nothing on sales's tiles: %v", sales["people"])
	}
	if ops := scopeOf(out, "ops"); ops == nil || personIn(ops, "ghost") == nil {
		t.Errorf("ops: %v", ops)
	}

	// carol: sales's alone
	_, out = fx.do(ps["carol"], "GET", "/limits/sessions", "")
	if out["workspace"] != nil || out["canSetWorkspace"] != false || scopeOf(out, "sales") == nil || scopeOf(out, "ops") != nil || scopeOf(out, "sales")["canSet"] != true {
		t.Errorf("carol: %v", out)
	}
	if c, _ := scopeOf(out, "sales")["candidates"].([]any); len(c) != 3 {
		t.Errorf("carol's candidates (sales's members): %v", c)
	}
	// alice: only her own
	_, out = fx.do(ps["alice"], "GET", "/limits/sessions", "")
	if out["workspace"] != nil || len(out["orgs"].([]any)) != 0 {
		t.Errorf("alice: %v", out)
	}
	mine := out["mine"].(map[string]any)
	if v, s := limitOf(mine, "limit"); mine["open"] != 1.0 || v != 50 || s != "own" || len(mine["orgs"].([]any)) != 1 {
		t.Errorf("alice's own: %v", mine)
	}

	// mine?tile: bob at sales's 2 on apps/email (a directory in it too), room on apps/notes
	_, mine = fx.do(ps["bob"], "GET", "/limits/sessions/mine?tile=apps/email/sub", "")
	tile, _ := mine["tile"].(map[string]any)
	if tile["tile"] != "apps/email" || tile["org"] != "sales" || tile["cap"] != "org" ||
		!strings.Contains(tile["refusal"].(string), "you have 2 terminals and agent sessions open on Sales's tiles, Sales's limit for each person") {
		t.Errorf("bob on apps/email: %v", mine)
	}
	_, mine = fx.do(ps["bob"], "GET", "/limits/sessions/mine?tile=apps/notes", "")
	if tile, _ := mine["tile"].(map[string]any); tile["refusal"] != nil || tile["org"] != nil {
		t.Errorf("bob on apps/notes: %v", mine)
	}
	// the same answer the terminal manager gets
	if c := fx.b.SessionCaps("bob", "apps/email"); c.Org.ID != "sales" || c.InOrg.Value != 2 || c.Person.Value != 32 {
		t.Errorf("SessionCaps: %+v", c)
	}
	// apps/notes moves to sales: its sessions count there now
	if err := fx.st.SetOwner("apps/notes", "org:sales"); err != nil {
		t.Fatal(err)
	}
	_, out = fx.do(ps["root2"], "GET", "/limits/sessions", "")
	if row := personIn(scopeOf(out, "sales"), "bob"); row == nil || row["open"] != 3.0 {
		t.Errorf("bob on sales's tiles after the move: %v", row)
	}
}

// covers D320's lifecycle: a deleted account's rules and a deleted org's
// leave the file, and a later account or org of the same id inherits
// nothing; every change is audited, old → new.
func TestSessionLimitsForgetAndAudit(t *testing.T) {
	fx := sessFixture(t)
	ps := fx.principals()
	logs := captureLog(t)
	for _, c := range []struct{ url, body string }{
		{"/limits/sessions/people/alice", `{"limit": 9}`},
		{"/limits/sessions/people/alice", `{"org": "ops", "limit": 3}`},
		{"/limits/sessions", `{"org": "ops", "perPerson": 4}`},
		{"/limits/sessions", `{"perPerson": 20}`},
	} {
		if code, out := fx.do(ps["root2"], "PUT", c.url, c.body); code != 200 {
			t.Fatalf("%s: %d %v", c.url, code, out)
		}
	}
	for range 2 { // (the second changes nothing, and says nothing)
		if code, _ := fx.do(ps["root2"], "PUT", "/limits/sessions", `{"perPerson": 24}`); code != 200 {
			t.Fatal(code)
		}
	}
	if n := strings.Count(logs.String(), "setting=perPerson old=24 new=24"); n != 0 {
		t.Errorf("a write that changed nothing was audited as a change (%d)", n)
	}
	for _, want := range []string{
		`path=/limits/sessions/people/alice status=200 scope=workspace user=alice old=default new=9`,
		`scope=org:ops user=alice old="the org's" new=3`,
		`scope=org:ops setting=perPerson old=none new=4`,
		`scope=workspace setting=perPerson old=default new=20`,
		`who=user:root2 method=PUT path=/limits/sessions status=200 scope=workspace setting=perPerson old=20 new=24`,
	} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("no audit line %q in:\n%s", want, logs.String())
		}
	}

	if _, err := fx.b.deleteAccount(fx.st, "alice"); err != nil {
		t.Fatal(err)
	}
	doc := fx.b.sessLimits().Doc()
	if doc.Workspace.People != nil || doc.Orgs["ops"].People != nil {
		t.Fatalf("alice's rules after her account went: %+v %+v", doc.Workspace, doc.Orgs["ops"])
	}
	if _, err := fx.st.Upsert(users.User{ID: "alice", Role: users.RoleUser}, "password"); err != nil {
		t.Fatal(err)
	}
	if c := fx.b.SessionCaps("alice", "apps/ops"); c.Person.Value != 24 || c.Person.Source != sesslimits.SourceDefault || c.InOrg.Value != 4 || c.InOrg.Source != sesslimits.SourceOrg {
		t.Fatalf("a new alice: %+v", c)
	}
	// a rule the delete didn't reach (an older xbind deleted her) holds for no later alice
	raw, _ := os.ReadFile(filepath.Join(fx.b.Reg.Root, sesslimits.FileRel))
	var f map[string]any
	_ = json.Unmarshal(raw, &f)
	f["workspace"].(map[string]any)["people"] = map[string]any{"alice": map[string]any{"value": 2, "created": 1}}
	raw, _ = json.Marshal(f)
	if err := os.WriteFile(filepath.Join(fx.b.Reg.Root, sesslimits.FileRel), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	fx.b.sl.store = sesslimits.Open(fx.b.Reg.Root) // a fresh xbind
	if c := fx.b.SessionCaps("alice", ""); c.Person.Value != 24 {
		t.Fatalf("a stale rule held for a new alice: %+v", c)
	}

	if err := fx.st.SetOwner("apps/ops", ""); err != nil {
		t.Fatal(err)
	}
	if w := call(t, fx.b.apiOrgDelete, ps["root"], "DELETE", "/orgs/ops", "", map[string]string{"org": "ops"}); w.Code != 200 {
		t.Fatalf("delete ops: %d %s", w.Code, w.Body)
	}
	if doc := fx.b.sessLimits().Doc(); doc.Orgs["ops"] != nil {
		t.Fatalf("ops's rules after it went: %+v", doc.Orgs)
	}
	if _, err := fx.st.UpsertOrg(users.Org{ID: "ops"}); err != nil {
		t.Fatal(err)
	}
	if err := fx.st.SetOwner("apps/ops", "org:ops"); err != nil {
		t.Fatal(err)
	}
	if c := fx.b.SessionCaps("dave", "apps/ops"); c.InOrg.Value != 0 {
		t.Fatalf("a new ops inherited: %+v", c)
	}
}

// An unreadable file: xbin's defaults hold (never "no limit"), the views
// say so, writes are refused with the reason and the file is kept.
func TestSessionLimitsUnreadable(t *testing.T) {
	fx := sessFixture(t)
	ps := fx.principals()
	path := filepath.Join(fx.b.Reg.Root, sesslimits.FileRel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"schema": 1, "workspace": `), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out := fx.do(ps["root2"], "GET", "/limits/sessions", "")
	if code != 200 || !strings.Contains(out["unreadable"].(string), "xbin's default limits apply") {
		t.Fatalf("GET: %d %v", code, out)
	}
	if v, _ := limitOf(scopeOf(out, ""), "perPerson"); v != 32 {
		t.Fatalf("the default while unreadable: %v", v)
	}
	if c := fx.b.SessionCaps("bob", "apps/email"); c.Person.Value != 32 || c.Total.Value != 64 {
		t.Fatalf("the caps while unreadable: %+v", c)
	}
	if code, out := fx.do(ps["root2"], "PUT", "/limits/sessions", `{"perPerson": 5}`); code != 500 || !strings.Contains(out["error"].(string), "can't be read") {
		t.Fatalf("PUT: %d %v", code, out)
	}
	if b, _ := os.ReadFile(path); string(b) != `{"schema": 1, "workspace": ` {
		t.Fatalf("overwritten: %s", b)
	}
}

// A session on several tiles is one session of its person's and of the
// workspace's, and one on each org's tiles, however many of the org's it has.
func TestSessionCountsOfSeveralTiles(t *testing.T) {
	fx := sessFixture(t)
	fx.open = []term.OpenSession{{HomeKey: "bob", Tile: "apps/notes", Others: []string{"apps/email", "apps/ops", "apps/email"}}}
	if c := fx.b.sessCount(); c.total != 1 || c.person["bob"] != 1 || c.inOrg["sales"]["bob"] != 1 || c.inOrg["ops"]["bob"] != 1 {
		t.Errorf("counted %+v", c)
	}
}
