package broker

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/gitsrc/gittest"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/users"
)

// covers D288 D289 D291 D292 D293 — who may do what to an imported tile,
// through the whole server (its read-only gate, the delegation cap, the
// route tables) and the real routes. Every /imports route — the listing,
// the look, the check, update, fetch, settings, detach, resolve, a dry run
// of an import, and following a repository — called as each kind of
// caller there is:
//
//   - people in their own session: a workspace admin, the tile's owner, a
//     person with terminal level who doesn't manage it, a writer, a reader,
//     a stranger, an admin of an organisation that doesn't own it;
//   - the tile's own credentials: its backend token, its frame's token, a
//     terminal session's token of its owner's and one of a person who only
//     holds terminal level (a coding agent's session is such a token);
//   - other tiles' credentials: another tile's backend and frame, the admin
//     tile's frame under an admin's login, the frame of a tile that holds
//     the workspace-management grant;
//   - the owner's workspace agent, and a read-only (view-as) session.
//
// A refusal leaves everything as it was: the record, the update checker's
// state, the deploy log, the stages, the alerts, and no event or push went
// out. A caller who may not read a tile learns nothing from the answers:
// an imported tile, a tile that isn't imported and a path where nothing is
// answer alike. No spelling of the tile's path gets past its gate. A check
// by a tile's own session, like the agent's, only looks. An organisation's
// admin manages the organisation's import; a member doesn't.
func TestImportRoutesWhoMay(t *testing.T) {
	w := accessWorld(t)
	gittest.HTTPBackend(t)
	ensureImports(t, w.b)
	dp := w.b.ImportPlane.(*deployments.Plane)
	w.b.DeploymentHooks = DeploymentHooks{ResetDeploymentState: dp.ResetDeploymentState, SetAsideDeploymentState: dp.SetAsideDeploymentState,
		DeploymentLeftovers: dp.DeploymentLeftovers, RewriteDeploymentOwner: dp.RewriteDeploymentOwner, DeploymentSummary: dp.PrimarySummary}
	dp.AdminFrameDriver = w.b.AdminFrameDriver // as boot wires it: the admin tile's frame stands in for its person
	st := w.b.Users
	x := newE2EOn(t, w.b, st, dp)
	const (
		tile    = "apps/imp"  // alice's imported tile
		orgTile = "apps/fimp" // the organisation fin's imported tile
		plain   = "apps/site" // alice's static tile, not imported
		admTile = "apps/adm"  // holds the xbin admin grant: the admin tile
		mgrTile = "apps/mgr"  // holds the workspace-management grant (xbin writer)
	)
	x.importAs("alice", "calendar", tile, "")
	x.importAs("admin", "calendar", orgTile, `,"owner":"org:fin"`)
	for rel, body := range map[string]string{plain + "/index.html": "<h1>site</h1>\n", plain + "/xbin.json": `{"title":"Site"}`,
		admTile + "/index.html": "<h1>admin</h1>\n", mgrTile + "/index.html": "<h1>manager</h1>\n"} {
		p := filepath.Join(w.b.Reg.Root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.b.Reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	if err := st.SetOwner(plain, "user:alice"); err != nil {
		t.Fatal(err)
	}
	for id, level := range map[string]string{"tom": users.LevelTerminal, "wes": users.LevelWrite, "rob": users.LevelRead, "sam": ""} {
		if _, err := st.Upsert(users.User{ID: id, Role: users.RoleUser}, "password1"); err != nil {
			t.Fatal(err)
		}
		if level != "" {
			if err := st.SetUserTile(id, tile, level); err != nil {
				t.Fatal(err)
			}
		}
	}
	if st.Owner(tile) != "user:alice" || st.Owner(orgTile) != "org:fin" {
		t.Fatalf("premise: alice owns %s (%q), fin owns %s (%q)", tile, st.Owner(tile), orgTile, st.Owner(orgTile))
	}
	// two tiles with grants on xbin: the admin tile, and one that may manage the workspace's tiles
	if err := w.b.Reg.MutateWorkspace(func(ws *registry.WorkspaceManifest) {
		ws.Grants = append(ws.Grants, registry.Grant{From: admTile, Target: "xbin", Role: "admin"}, registry.Grant{From: mgrTile, Target: "xbin", Role: "writer"})
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetUserTile("sam", mgrTile, users.LevelRead); err != nil {
		t.Fatal(err)
	}
	c2 := x.repo.Commit(t, map[string]string{"calendar/index.html": "<h1>week 2</h1>\n"}, gittest.Msg("Add the week view"))

	// page is a browser session as the workspace's own pages use it: the
	// cookie, and the Fetch Metadata of a same-origin fetch (a GET that dials
	// out answers no cookie without it, dialgate.go)
	page := func(cred func(*http.Request)) func(*http.Request) {
		return func(r *http.Request) {
			cred(r)
			r.Header.Set("Sec-Fetch-Site", "same-origin")
			r.Header.Set("Sec-Fetch-Mode", "cors")
		}
	}
	sessionOf := func(user string) func(*http.Request) { _, c := w.session(user); return c }
	principalOf := func(cred func(*http.Request)) auth.Principal {
		r := httptest.NewRequest("GET", "/", nil)
		cred(r)
		p, _ := w.a.FromRequest(r)
		return p
	}
	bearer := func(tok string) func(*http.Request) {
		return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+tok) }
	}
	frameOf := func(user, comp string) func(*http.Request) {
		tok := w.a.MintFrameTokenFor(principalOf(sessionOf(user)), comp, time.Hour)
		return func(r *http.Request) { r.Header.Set(auth.FrameTokenHeader, tok) }
	}
	w.a.RegisterInstance("inst-imp", tile)
	w.a.RegisterInstance("inst-x", "apps/x")
	tk, err := w.a.NewImpersonationTicket(auth.Principal{UserID: "bob", Via: "cookie"}, "alice")
	if err != nil {
		t.Fatal(err)
	}
	viewSID, err := w.a.RedeemImpersonation(tk, auth.Principal{UserID: "bob", Via: "cookie"}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	who := map[string]func(*http.Request){
		"admin":        page(sessionOf("bob")),
		"owner":        page(sessionOf("alice")),
		"terminal":     page(sessionOf("tom")),
		"writer":       page(sessionOf("wes")),
		"reader":       page(sessionOf("rob")),
		"stranger":     page(sessionOf("sam")),
		"org-admin":    page(sessionOf("erin")), // of fin, which doesn't own the tile
		"backend":      bearer("inst-imp"),
		"frame":        frameOf("alice", tile),
		"own-terminal": bearer(w.a.MintTerminal(tile, "alice")), // the owner's shell in the tile
		"own-agent":    bearer(w.a.MintTerminal(tile, "tom")),   // a coding agent's session there, driven by someone with terminal level
		"other-tile":   bearer("inst-x"),
		"other-frame":  frameOf("alice", "apps/x"),
		"admin-frame":  frameOf("bob", admTile), // the admin tile's frame, under an admin's login
		"writer-frame": frameOf("sam", mgrTile), // a tile holding the workspace-management grant, a stranger driving it
		"delegate":     agentOf("alice"),
		"view-as":      page(func(r *http.Request) { r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: viewSID}) }),
	}
	names := make([]string, 0, len(who))
	for id := range who {
		names = append(names, id)
	}
	sort.Strings(names)

	// what a refusal must leave as it was
	var published atomic.Int64
	_, stop := w.b.Hub.Subscribe(func(e events.Event) bool {
		if e.Type == "imports" || e.Type == "deployments" || e.Type == "components" {
			published.Add(1)
		}
		return false
	})
	defer stop()
	ls := func(rel string) string {
		ents, _ := os.ReadDir(filepath.Join(w.b.Reg.Root, filepath.FromSlash(rel)))
		var out []string
		for _, e := range ents {
			out = append(out, e.Name())
		}
		return strings.Join(out, " ")
	}
	snapshot := func() string {
		var b strings.Builder
		for _, tl := range []string{tile, orgTile, plain} {
			rec, _ := json.Marshal(dp.Lookup(tl).Record)
			state, _ := os.ReadFile(x.svc.Store().Path(tl))
			entries, _ := dp.Log(context.Background(), tl, "", 200, 0)
			ids, _ := json.Marshal(entries)
			fmt.Fprintf(&b, "%s\nrecord %s\nstate %s\nlog %s\n", tl, rec, state, ids)
		}
		w.b.importAlerts.mu.Lock()
		alerts, _ := json.Marshal(w.b.importAlerts.alerts)
		w.b.importAlerts.mu.Unlock()
		owners, _ := json.Marshal(st.Owners())
		fmt.Fprintf(&b, "stages %s\nrecords %s\nstates %s\napps %s\nalerts %s\npushes %v\nevents %d\nowners %s\n",
			ls(".xbin/imports"), ls("data/deployments"), ls("data/imports"), ls("apps"), alerts, x.pushes.all(), published.Load(), owners)
		return b.String()
	}
	call := func(id, method, path, body string) (int, string) {
		t.Helper()
		w.b.dials = dialGate{} // (how often is another test's: every call here is a first one)
		code, out := w.do(method, path, body, who[id])
		x.settle()
		return code, out
	}
	refusedCodes := map[int]bool{http.StatusUnauthorized: true, http.StatusForbidden: true, http.StatusNotFound: true}
	// refused: the gate turned the caller away (an act's own 4xx about the
	// version or the tile's state is an answer, not a refusal of the caller)
	refused := func(code int, body string) bool {
		return refusedCodes[code] && !strings.Contains(body, `"refusal":"not-imported"`) && !strings.Contains(body, `"refusal":"unknown-version"`)
	}

	// a check by a credential that isn't a person's own session only looks,
	// whatever it asks: the version it saw isn't recorded, and nothing
	// installs (a person's would, mode auto) — the owner's workspace agent,
	// and the tile's own sessions, whose token lives in the tile's sandbox
	for _, id := range []string{"delegate", "own-terminal", "own-agent"} {
		code, body := call(id, "POST", "/imports/check", `{"tile":"`+tile+`","install":true}`)
		stt, _ := x.svc.Store().Load(tile)
		if commit, _ := x.running(tile); code != 200 || !strings.Contains(body, c2) || len(stt.Seen) != 0 || commit == c2 {
			t.Fatalf("%s's check, install true: %d %s, seen %+v, main runs %s", id, code, body, stt.Seen, commit)
		}
		if says := strings.Contains(body, `"note":"This check only looked`); says != (id != "delegate") {
			t.Errorf("%s's check says it only looked: %v", id, says)
		}
	}

	// ---- the matrix: every route as every caller ----
	type row struct{ method, path, body string }
	routes := map[string]row{
		"list":     {"GET", "/imports?tile=" + tile, ""},
		"look":     {"POST", "/imports/check", `{"tile":"` + tile + `","install":false}`},
		"check":    {"POST", "/imports/check", `{"tile":"` + tile + `"}`},
		"update":   {"POST", "/imports/update", `{"tile":"` + tile + `","to":"0123456789abcdef0123456789abcdef01234567"}`},
		"fetch":    {"POST", "/imports/fetch", `{"tile":"` + tile + `","commit":"0123456"}`},
		"settings": {"POST", "/imports/settings", `{"tile":"` + tile + `","policy":{"mode":"","wait":""}}`},
		"detach":   {"POST", "/imports/detach", `{"tile":"` + tile + `"}`},
		"moved":    {"POST", "/imports/moved", `{"tile":"` + tile + `","to":"example.com/elsewhere"}`}, // (it didn't move: 409 not-moved past the gate)
		"resolve":  {"GET", "/imports/resolve?source=" + x.source("mail"), ""},
		"import":   {"POST", "/imports", `{"source":"` + x.source("mail") + `","path":"apps/imp2","dryRun":true}`},
		"attach":   {"POST", "/imports/attach", `{"tile":"` + plain + `","source":"` + x.source("mail") + `","dryRun":true}`},
	}
	everyone := "admin owner terminal writer reader stranger org-admin"
	passes := map[string]string{ // route → who passes its gate
		// who reads the tile; its own credentials read its source, as a reader does
		"list": "admin owner terminal writer reader delegate view-as backend frame own-terminal own-agent admin-frame other-frame",
		// write access: a person, their agent, the tile's own sessions, the admin tile's frame
		"look":  "admin owner terminal writer delegate own-terminal own-agent admin-frame",
		"check": "admin owner terminal writer delegate own-terminal own-agent admin-frame",
		// a tile manager in their own session, or the admin tile's frame standing in for one
		"update":   "admin owner admin-frame",
		"fetch":    "admin owner admin-frame",
		"settings": "admin owner admin-frame",
		"detach":   "admin owner admin-frame",
		"moved":    "admin owner admin-frame",
		// whoever may create a tile: a person who can own one, an admin, a tile that manages the workspace's tiles
		"resolve": everyone + " admin-frame writer-frame",
		"import":  everyone + " admin-frame writer-frame",
		// a tile manager in their own session, and nobody's frame
		"attach": "admin owner",
	}
	routeNames := make([]string, 0, len(routes))
	for n := range routes {
		routeNames = append(routeNames, n)
	}
	sort.Strings(routeNames)
	var wrong []string
	for _, name := range routeNames {
		rt := routes[name]
		for _, id := range names {
			gate := strings.Contains(" "+passes[name]+" ", " "+id+" ")
			if name == "detach" && gate {
				continue // a manager's detach ends the import: done once, at the end
			}
			before := snapshot()
			code, body := call(id, rt.method, rt.path, rt.body)
			if refused(code, body) == gate {
				wrong = append(wrong, fmt.Sprintf("%s as %s: %d %s (want it %s)", name, id, code, strings.TrimSpace(body), map[bool]string{true: "let through", false: "refused"}[gate]))
			}
			if !gate && snapshot() != before {
				t.Errorf("%s as %s was refused (%d) and something changed:\n%s", name, id, code, firstDiff(before, snapshot()))
			}
		}
	}
	if len(wrong) > 0 {
		t.Errorf("who may:\n  %s", strings.Join(wrong, "\n  "))
	}

	// ---- what the listing says, to whom ----
	sees := map[string]string{} // caller → "source" (a reader's form), "updates" (a writer's), "" (no row)
	for _, id := range names {
		for _, path := range []string{"/imports", "/imports?tile=" + tile} {
			code, body := call(id, "GET", path, "")
			var out struct {
				Items []map[string]json.RawMessage `json:"items"`
			}
			_ = json.Unmarshal([]byte(body), &out)
			got := ""
			for _, it := range out.Items {
				if string(it["tile"]) != `"`+tile+`"` {
					continue
				}
				got = "source"
				if it["state"] != nil || strings.Contains(string(it["import"]), `"policy"`) {
					got = "updates"
				}
			}
			if code != 200 && got != "" {
				t.Errorf("%s as %s: %d with a row", path, id, code)
			}
			if prev, ok := sees[id]; ok && prev != got {
				t.Errorf("as %s the listing shows %q of %s and the tile's own row %q", id, prev, tile, got)
			}
			sees[id] = got
		}
	}
	// (a tile's frame reads what the person driving it reads, as GET
	// /components gives it: another tile's frame, driven by a reader of this
	// one, reads its source and version, and nothing of its updates)
	wantSees := map[string]string{"admin": "updates", "owner": "updates", "terminal": "updates", "writer": "updates", "admin-frame": "updates",
		"own-terminal": "updates", "own-agent": "updates", "delegate": "updates",
		"reader": "source", "view-as": "updates", "backend": "source", "frame": "source", "other-frame": "source"}
	for _, id := range names {
		if sees[id] != wantSees[id] {
			t.Errorf("as %s the listing shows %q of %s, want %q", id, sees[id], tile, wantSees[id])
		}
	}
	for _, id := range []string{"reader", "backend", "frame"} {
		if code, body := call(id, "GET", "/imports?tile="+tile, ""); code != 200 || strings.Contains(body, `"state"`) || strings.Contains(body, `"policy"`) ||
			!strings.Contains(body, `"can":{"check":false,"settings":false,"update":false}`) {
			t.Errorf("%s's item: %d %s", id, code, body)
		}
	}

	// ---- no oracle: for a caller who may not read them, an imported tile, a
	// tile that isn't imported and a path where nothing is answer alike ----
	acts := []row{
		{"GET", "/imports?tile=%s", ""},
		{"POST", "/imports/check", `{"tile":"%s","install":false}`},
		{"POST", "/imports/check", `{"tile":"%s"}`},
		{"POST", "/imports/update", `{"tile":"%s"}`},
		{"POST", "/imports/fetch", `{"tile":"%s","commit":"0123456"}`},
		{"POST", "/imports/settings", `{"tile":"%s","hold":true}`},
		{"POST", "/imports/detach", `{"tile":"%s"}`},
		{"POST", "/imports/moved", `{"tile":"%s","to":"example.com/elsewhere"}`},
		{"POST", "/imports/attach", `{"tile":"%s","source":"` + x.source("mail") + `"}`},
	}
	for _, id := range []string{"stranger", "org-admin", "other-tile", "writer-frame"} {
		for _, a := range acts {
			var first string
			for _, tl := range []string{tile, plain, "apps/none", orgTile + "x"} {
				before := snapshot()
				code, body := call(id, a.method, strings.Replace(a.path, "%s", tl, 1), strings.Replace(a.body, "%s", tl, 1))
				answer := fmt.Sprintf("%d %s", code, strings.ReplaceAll(body, tl, "<tile>"))
				switch {
				case first == "":
					first = answer
				case answer != first:
					t.Errorf("%s %s as %s tells %s apart from %s:\n  %s\n  %s", a.method, a.path, id, tl, tile, answer, first)
				}
				if code < 400 || snapshot() != before {
					t.Errorf("%s %s of %s as %s: %d %s", a.method, a.path, tl, id, code, body)
				}
			}
		}
	}

	// ---- no spelling of the tile's path gets past its gate ----
	spellings := []string{tile + "/", "/" + tile, tile + "+dev", tile + "+main", tile + "/sub", "Apps/Imp", "apps//imp", "apps/./imp", "apps/x/../imp",
		tile + "%2f", tile + " ", "xbin/agent", "xbin/../" + tile}
	plainSpelling := regexp.MustCompile(`^/?apps/imp[/ ]?$`) // what the routes read as the tile itself
	for _, sp := range spellings {
		q, _ := json.Marshal(sp)
		for _, a := range []row{
			{"POST", "/imports/settings", `{"tile":` + string(q) + `,"hold":true}`},
			{"POST", "/imports/update", `{"tile":` + string(q) + `}`},
			{"POST", "/imports/check", `{"tile":` + string(q) + `}`},
			{"POST", "/imports/detach", `{"tile":` + string(q) + `}`},
			{"POST", "/imports/moved", `{"tile":` + string(q) + `,"stay":true}`},
		} {
			before := snapshot()
			if code, body := call("stranger", a.method, a.path, a.body); code < 400 || code >= 500 || snapshot() != before {
				t.Errorf("%s of %q as a stranger: %d %s", a.path, sp, code, body)
			}
		}
		// the owner: a spelling is the tile, or it is nothing of the tile's
		before := snapshot()
		code, body := call("owner", "POST", "/imports/settings", `{"tile":`+string(q)+`,"hold":true}`)
		held := dp.Lookup(tile).Record.Import.Hold != nil
		switch {
		case plainSpelling.MatchString(sp):
			if code != 200 || !held {
				t.Errorf("the owner's hold of %q: %d %s", sp, code, body)
			}
			if code, body := call("owner", "POST", "/imports/settings", `{"tile":"`+tile+`","hold":false}`); code != 200 {
				t.Fatalf("resuming: %d %s", code, body)
			}
		case code < 400 || code >= 500 || held || snapshot() != before:
			t.Errorf("the owner's hold of %q: %d %s (held %v)", sp, code, body, held)
		}
	}

	// ---- an organisation's import: its admin manages it, a member doesn't ----
	for id, want := range map[string]bool{"org-admin": true, "admin": true, "owner": false, "stranger": false} {
		before := snapshot()
		code, body := call(id, "POST", "/imports/settings", `{"tile":"`+orgTile+`","hold":true}`)
		if want != (code == 200) {
			t.Errorf("holding %s as %s: %d %s", orgTile, id, code, body)
		}
		if !want && snapshot() != before {
			t.Errorf("the refused hold of %s as %s changed something", orgTile, id)
		}
		if code == 200 {
			call(id, "POST", "/imports/settings", `{"tile":"`+orgTile+`","hold":false}`)
		}
	}
	who["member"] = page(sessionOf("carol"))
	if code, body := call("member", "POST", "/imports/settings", `{"tile":"`+orgTile+`","hold":true}`); code != 403 {
		t.Errorf("an organisation's member holds its import: %d %s", code, body)
	}

	// ---- a view-as session reads as the person and can do nothing ----
	if code, body := call("view-as", "POST", "/imports/settings", `{"tile":"`+tile+`","hold":true}`); code != 403 {
		t.Errorf("view-as holds updates: %d %s", code, body)
	}
	// the agent's dry run says what its check would be, and refuses what the handler would
	dry := func(tile string) (int, string) {
		return w.do("POST", "/imports/check", `{"tile":"`+tile+`"}`, func(r *http.Request) {
			agentOf("alice")(r)
			r.Header.Set(server.HeaderDryRun, "1")
		})
	}
	if code, body := dry(tile); code != 200 || !strings.Contains(body, `"allowed":true`) || !strings.Contains(body, `"install":false`) {
		t.Errorf("the agent's dry run of its check: %d %s", code, body)
	}
	if code, body := dry("apps/pu"); code != 200 || !strings.Contains(body, `"allowed":false`) {
		t.Errorf("the agent's dry run of a check of a tile alice doesn't import: %d %s", code, body)
	}

	// ---- an import for real: whoever may not makes nothing ----
	made := map[string]bool{}
	for _, id := range names {
		path := "apps/n-" + id
		before := snapshot()
		code, body := call(id, "POST", "/imports", `{"source":"`+x.source("mail")+`","path":"`+path+`"}`)
		_, registered := w.b.Reg.Component(path)
		_, imported := dp.ImportOf(path)
		switch {
		case code == 200:
			made[id] = true
			var out struct {
				Deploy int64  `json:"deploy"`
				Owner  string `json:"owner"`
			}
			_ = json.Unmarshal([]byte(body), &out)
			x.waitDeploy(path, out.Deploy)
			if !registered || !imported || st.Owner(path) != out.Owner {
				t.Errorf("the import as %s: registered %v imported %v owner %q (answered %q)", id, registered, imported, st.Owner(path), out.Owner)
			}
		case registered || imported || st.Owner(path) != "" || snapshot() != before:
			t.Errorf("the refused import as %s (%d %s) made something:\n%s", id, code, body, firstDiff(before, snapshot()))
		}
		if _, err := os.Lstat(filepath.Join(w.b.Reg.Root, filepath.FromSlash(path))); (err == nil) != (code == 200) {
			t.Errorf("the import as %s answered %d and its directory: %v", id, code, err)
		}
	}
	var makers []string
	for _, id := range names {
		if made[id] {
			makers = append(makers, id)
		}
	}
	if got, want := strings.Join(makers, " "), "admin admin-frame org-admin owner reader stranger terminal writer writer-frame"; got != want {
		t.Errorf("an import was made by: %s\n                    want: %s", got, want)
	}

	// ---- last: the owner stops following ----
	if code, body := call("owner", "POST", "/imports/detach", `{"tile":"`+tile+`"}`); code != 200 {
		t.Errorf("the owner's detach: %d %s", code, body)
	}
}

// firstDiff is the first line two snapshots differ in.
func firstDiff(a, b string) string {
	la, lb := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := range min(len(la), len(lb)) {
		if la[i] != lb[i] {
			return "- " + la[i] + "\n+ " + lb[i]
		}
	}
	return fmt.Sprintf("(%d lines, then %d)", len(la), len(lb))
}
