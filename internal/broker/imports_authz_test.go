package broker

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/gitsrc/gittest"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/users"
)

// covers D288 D289 D291 — who may do what to an imported tile, through the
// whole server (its read-only gate, the delegation cap, the route tables)
// and the real routes: every /imports route called as a workspace admin,
// the tile's owner, a person with terminal level who doesn't manage it, a
// writer, a reader, a stranger, the tile's own backend token, a frame
// token, the owner's workspace agent and a read-only (view-as) session.
// Each refusal leaves the record, the update checker's state and the
// deploy log as they were. The agent's check only looks, whatever it asks.
func TestImportRoutesWhoMay(t *testing.T) {
	w := accessWorld(t)
	gittest.HTTPBackend(t)
	ensureImports(t, w.b)
	dp := w.b.ImportPlane.(*deployments.Plane)
	w.b.DeploymentHooks = DeploymentHooks{ResetDeploymentState: dp.ResetDeploymentState, SetAsideDeploymentState: dp.SetAsideDeploymentState,
		DeploymentLeftovers: dp.DeploymentLeftovers, RewriteDeploymentOwner: dp.RewriteDeploymentOwner, DeploymentSummary: dp.PrimarySummary}
	st := w.b.Users
	x := newE2EOn(t, w.b, st, dp)
	const tile = "apps/imp"
	x.importAs("alice", "calendar", tile, "")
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
	if st.Owner(tile) != "user:alice" {
		t.Fatalf("premise: alice owns %s (%q)", tile, st.Owner(tile))
	}
	c2 := x.repo.Commit(t, map[string]string{"calendar/index.html": "<h1>week 2</h1>\n"}, gittest.Msg("Add the week view"))

	_, bob := w.session("bob")
	_, alice := w.session("alice")
	alicePrincipal := func() auth.Principal {
		r := httptest.NewRequest("GET", "/", nil)
		alice(r)
		p, _ := w.a.FromRequest(r)
		return p
	}()
	w.a.RegisterInstance("inst-imp", tile)
	frame := w.a.MintFrameTokenFor(alicePrincipal, tile, time.Hour)
	tk, err := w.a.NewImpersonationTicket(auth.Principal{UserID: "bob", Via: "cookie"}, "alice")
	if err != nil {
		t.Fatal(err)
	}
	viewSID, err := w.a.RedeemImpersonation(tk, auth.Principal{UserID: "bob", Via: "cookie"}, "", "")
	if err != nil {
		t.Fatal(err)
	}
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
	who := map[string]func(*http.Request){
		"admin":    page(bob),
		"owner":    page(alice),
		"terminal": page(func(r *http.Request) { _, c := w.session("tom"); c(r) }),
		"writer":   page(func(r *http.Request) { _, c := w.session("wes"); c(r) }),
		"reader":   page(func(r *http.Request) { _, c := w.session("rob"); c(r) }),
		"stranger": page(func(r *http.Request) { _, c := w.session("sam"); c(r) }),
		"backend":  func(r *http.Request) { r.Header.Set("Authorization", "Bearer inst-imp") },
		"frame":    func(r *http.Request) { r.Header.Set(auth.FrameTokenHeader, frame) },
		"delegate": agentOf("alice"),
		"view-as":  page(func(r *http.Request) { r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: viewSID}) }),
	}
	// the agent's check only looks, whatever it asks: the version it saw
	// isn't recorded, and nothing installs (a person's would, mode auto)
	code, body := w.do("POST", "/imports/check", `{"tile":"`+tile+`","install":true}`, agentOf("alice"))
	x.settle()
	stt, _ := x.svc.Store().Load(tile)
	if commit, _ := x.running(tile); code != 200 || !strings.Contains(body, c2) || len(stt.Seen) != 0 || commit == c2 {
		t.Fatalf("the agent's check, install true: %d %s, seen %+v, main runs %s", code, body, stt.Seen, commit)
	}

	snapshot := func() string {
		rec, _ := json.Marshal(dp.Lookup(tile).Record)
		state, _ := os.ReadFile(x.svc.Store().Path(tile))
		entries, _ := dp.Log(context.Background(), tile, "", 200, 0)
		ids, _ := json.Marshal(entries)
		return string(rec) + "\n" + string(state) + "\n" + string(ids)
	}
	// passes: the gate let it through (whatever the act answered then)
	type row struct{ method, path, body string }
	routes := map[string]row{
		"list":     {"GET", "/imports?tile=" + tile, ""},
		"look":     {"POST", "/imports/check", `{"tile":"` + tile + `","install":false}`},
		"check":    {"POST", "/imports/check", `{"tile":"` + tile + `"}`},
		"update":   {"POST", "/imports/update", `{"tile":"` + tile + `","to":"0123456789abcdef0123456789abcdef01234567"}`},
		"fetch":    {"POST", "/imports/fetch", `{"tile":"` + tile + `","commit":"0123456"}`},
		"settings": {"POST", "/imports/settings", `{"tile":"` + tile + `","policy":{"mode":"","wait":""}}`},
		"detach":   {"POST", "/imports/detach", `{"tile":"` + tile + `"}`},
		"resolve":  {"GET", "/imports/resolve?source=" + x.source("mail"), ""},
		"import":   {"POST", "/imports", `{"source":"` + x.source("mail") + `","path":"apps/imp2","dryRun":true}`},
	}
	passes := map[string]string{ // route → who passes its gate, as a set of names
		"list":     "admin owner terminal writer reader delegate view-as backend frame", // the tile's own credentials read its source, as a reader
		"look":     "admin owner terminal writer delegate",
		"check":    "admin owner terminal writer delegate",
		"update":   "admin owner",
		"fetch":    "admin owner",
		"settings": "admin owner",
		"detach":   "admin owner",
		"resolve":  "admin owner terminal writer reader stranger",
		"import":   "admin owner terminal writer reader stranger",
	}
	refusedCodes := map[int]bool{http.StatusUnauthorized: true, http.StatusForbidden: true, http.StatusNotFound: true}
	for name, rt := range routes {
		for id, cred := range who {
			if rt.path == "/imports/detach" && strings.Contains(passes[name], id) {
				continue // a manager's detach ends the import: done once, at the end
			}
			before := snapshot()
			code, body := w.do(rt.method, rt.path, rt.body, cred)
			x.settle()
			gate := strings.Contains(" "+passes[name]+" ", " "+id+" ")
			if refused := refusedCodes[code] && !strings.Contains(body, `"refusal":"not-imported"`) && !strings.Contains(body, `"refusal":"unknown-version"`); refused == gate {
				t.Errorf("%s as %s: %d %s (want it %s)", name, id, code, body, map[bool]string{true: "let through", false: "refused"}[gate])
			}
			if !gate && snapshot() != before {
				t.Errorf("%s as %s was refused (%d) and changed the import", name, id, code)
			}
		}
	}
	// a reader's listing: the source and what runs, nothing of the update
	code, body = w.do("GET", "/imports?tile="+tile, "", who["reader"])
	if code != 200 || strings.Contains(body, `"state"`) || strings.Contains(body, `"policy"`) || !strings.Contains(body, `"can":{"check":false,"settings":false,"update":false}`) {
		t.Errorf("a reader's item: %d %s", code, body)
	}
	for _, id := range []string{"backend", "frame"} {
		if code, body := w.do("GET", "/imports?tile="+tile, "", who[id]); code != 200 || strings.Contains(body, `"state"`) || strings.Contains(body, `"check":true`) {
			t.Errorf("the tile's own %s credential reads more than the source: %d %s", id, code, body)
		}
	}
	// a view-as session reads as the person and can do nothing
	if code, body := w.do("POST", "/imports/settings", `{"tile":"`+tile+`","hold":true}`, who["view-as"]); code != 403 {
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
	// last: the owner stops following
	if code, body := w.do("POST", "/imports/detach", `{"tile":"`+tile+`"}`, alice); code != 200 {
		t.Errorf("the owner's detach: %d %s", code, body)
	}
}
