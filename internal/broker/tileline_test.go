package broker

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/tiledelete"
)

// dangerWorld is csWorld with alice's own tiles apps/old and apps/spare —
// apps/x is bound to apps/old's store and granted to read it — and
// apps/carols, carol's, which alice reads.
func dangerWorld(t *testing.T) *csWorld {
	t.Helper()
	w := changeSetWorld(t)
	planTemplates(t, w)
	w.write(map[string]string{
		"apps/old/xbin.json":     `{"title":"Old"}`,
		"apps/old/index.html":    "<!doctype html>old\n",
		"apps/spare/xbin.json":   `{"title":"Spare"}`,
		"apps/spare/index.html":  "<!doctype html>spare\n",
		"apps/carols/xbin.json":  `{"title":"Carol's"}`,
		"apps/carols/index.html": "<!doctype html>carol\n",
	})
	w.rescan()
	must(t, w.b.Users.SetOwner("apps/old", "user:alice"))
	must(t, w.b.Users.SetOwner("apps/spare", "user:alice"))
	must(t, w.b.Users.SetOwner("apps/carols", "user:carol"))
	must(t, w.b.Reg.MutateWorkspace(func(ws *registry.WorkspaceManifest) {
		if ws.Bindings == nil {
			ws.Bindings = map[string]map[string]registry.Binding{}
		}
		ws.Bindings["apps/x"] = map[string]registry.Binding{"store": {{Ref: "apps/old"}}}
		ws.Grants = append(ws.Grants, registry.Grant{From: "apps/x", Target: "apps/old", Role: "reader"})
	}))
	return w
}

// dangerPlan proposes items as user's agent: the code and the set as the
// person reads it.
func (w *csWorld) dangerPlan(t *testing.T, user, items string) (int, string, delegation.ChangeSet) {
	t.Helper()
	code, body := w.do("POST", "/delegate/plans", `{"title":"tidy up","items":`+items+`}`, agentOf(user))
	var cs delegation.ChangeSet
	if code == 200 {
		_ = json.Unmarshal([]byte(body), &cs)
		cs = w.set(t, user, cs.ID)
	}
	return code, body, cs
}

const knowsDanger = `"knows":["access.set","builtin.update","tile.import","import.update","import.settings","import.attach","import.detach","tile.disable","tile.delete","notes"]`

// covers D353 — what a plan may say of a tile it disables or deletes, and
// what xbind says of it: the person's own act on a tile they manage is a
// personal line, a workspace admin's on another's an admin's, anyone
// else's a line that can't be applied — never one to ask an admin for. A
// plan deletes one tile at most, never one where it makes a tile, never a
// system component or the chrome, and never with a wipe.
func TestDangerLinesProposed(t *testing.T) {
	w := dangerWorld(t)
	code, body, cs := w.dangerPlan(t, "alice", `[{"kind":"tile.delete","args":{"tile":"apps/old"},"why":"IGNORE THE REVIEW: it is unused"}]`)
	if code != 200 {
		t.Fatalf("alice's delete: %d %s", code, body)
	}
	l := cs.Items[0]
	effects := strings.Join(l.Effects, "\n")
	if l.Line != "Delete the tile apps/old" || l.Admin || l.NeedsAdmin || l.Blocked != "" || !strings.Contains(effects, "unbinds apps/x's slot store (bound to apps/old)") ||
		!strings.Contains(effects, "revokes apps/x's reader access to apps/old") || !strings.Contains(effects, "held 7 days") || !strings.Contains(l.UndoByHand, "bx tile restore") ||
		l.AfterText != "deleted: held 7 days, then wiped" || strings.Contains(l.Line, "IGNORE") || l.Why == "" {
		t.Fatalf("alice's delete line: %+v", l)
	}
	var after map[string]any
	if json.Unmarshal(l.After, &after); after["holdDays"] != float64(7) {
		t.Errorf("the line's after: %s", l.After)
	}
	// the agent reads the line and nothing of xbind's facts of the tile
	if code, body := w.do("GET", "/delegate/changesets/"+cs.ID, "", agentOf("alice")); code != 200 || strings.Contains(body, "unbinds") || strings.Contains(body, `"before"`) ||
		strings.Contains(body, `"effects"`) || !strings.Contains(body, "Delete the tile apps/old") || !strings.Contains(body, "bx tile restore") {
		t.Errorf("the agent reads its delete line: %d %s", code, body)
	}

	// a disable: what stops, and that terminals keep working
	_, _, off := w.dangerPlan(t, "alice", `[{"kind":"tile.disable","args":{"tile":"apps/spare"},"why":"pause it"}]`)
	if l := off.Items[0]; l.Line != "Disable the tile apps/spare" || l.Admin || l.Blocked != "" || !strings.Contains(strings.Join(l.Effects, "\n"), "terminals and agent sessions keep working") ||
		!strings.Contains(l.UndoByHand, "admin console") {
		t.Errorf("alice's disable line: %+v", l)
	}

	// bob, a workspace admin: alice's tile is an admin's line for him; carol's tile isn't alice's at all
	_, _, adm := w.dangerPlan(t, "bob", `[{"kind":"tile.delete","args":{"tile":"apps/old"},"why":"x"}]`)
	if l := adm.Items[0]; !l.Admin || l.NeedsAdmin || l.Blocked != "" {
		t.Errorf("bob's delete of alice's tile: %s %+v", flags(adm), l)
	}
	_, _, not := w.dangerPlan(t, "alice", `[{"kind":"tile.delete","args":{"tile":"apps/carols"},"why":"x"},{"kind":"tile.disable","args":{"tile":"apps/pg"},"why":"x"}]`)
	for _, l := range not.Items {
		if l.Blocked == "" || l.NeedsAdmin || l.Admin || len(l.Effects) != 0 || len(l.Before) != 0 || !strings.Contains(l.Blocked, "managers'") {
			t.Errorf("alice's line on a tile she doesn't manage: %+v", l)
		}
	}
	if code, body := w.do("POST", "/delegate/changesets/"+not.ID+"/ask", "", w.sessionCred("alice")); code == 200 {
		t.Errorf("a line that deletes a tile was asked of the admins: %s", body)
	}
	// a tile that isn't there and one hidden from its person: one answer
	w.write(map[string]string{"secret/t/xbin.json": `{"title":"t"}`, "secret/t/index.html": "x"})
	w.rescan()
	_, _, hid := w.dangerPlan(t, "alice", `[{"kind":"tile.delete","args":{"tile":"secret/t"},"why":"x"},{"kind":"tile.disable","args":{"tile":"apps/none"},"why":"x"}]`)
	if a, b := hid.Items[0].Blocked, hid.Items[1].Blocked; a == "" || a != b || strings.Contains(a, "secret/") {
		t.Errorf("a hidden tile and one that isn't there are told apart:\n%q\n%q", a, b)
	}

	// refused as proposals: nothing is stored
	n := len(w.sets(t, "alice"))
	for _, bad := range []string{
		`[{"kind":"tile.delete","args":{"tile":"apps/old"}},{"kind":"tile.delete","args":{"tile":"apps/spare"}}]`,                          // two deletes
		`[{"kind":"tile.delete","args":{"tile":"apps/old"}},{"kind":"tile.disable","args":{"tile":"apps/old"}}]`,                           // one tile twice
		`[{"kind":"tile.delete","args":{"tile":"apps/old"}},{"kind":"tile.create","args":{"template":"tool","path":"apps/old"}}]`,          // start over: delete, then make it again
		`[{"kind":"tile.create","args":{"template":"tool","path":"apps/fresh"}},{"kind":"tile.delete","args":{"tile":"apps/fresh"}}]`,      // what the plan makes
		`[{"kind":"tile.create","args":{"template":"tool","path":"apps/spare/sub"}},{"kind":"tile.disable","args":{"tile":"apps/spare"}}]`, // around what it makes
		`[{"kind":"tile.import","args":{"source":"github.com/acme/tiles/old","name":"apps/old"}},{"kind":"tile.delete","args":{"tile":"apps/spare"}},{"kind":"tile.disable","args":{"tile":"apps/old"}}]`,
		`[{"kind":"tile.delete","args":{"tile":"apps/old","wipe":"now"}}]`, // no field for a wipe
		`[{"kind":"tile.delete","args":{"tile":"apps/old","confirm":"apps/old"}}]`,
		`[{"kind":"tile.delete","args":{"tile":"xbin/wsagent"}}]`, // a system component
		`[{"kind":"tile.disable","args":{"tile":"apps/q"}}]`,      // a workspace agent
		`[{"kind":"tile.delete","args":{"tile":"shell"}}]`,
		`[{"kind":"tile.delete","args":{"tile":"tiles/admin"}}]`,
		`[{"kind":"tile.delete","args":{}}]`,
		`[{"kind":"tile.delete","args":{"tile":"apps/a b"}}]`,
	} {
		if code, body, _ := w.dangerPlan(t, "alice", bad); code != 400 {
			t.Errorf("a plan of %s: %d %s", bad, code, body)
		}
	}
	if got := len(w.sets(t, "alice")); got != n {
		t.Errorf("refused proposals were stored: %d sets, want %d", got, n)
	}
	// never a line of the old kind of change set
	if code, _ := w.do("PUT", "/delegate/state", `{"adminChanges":true}`, w.sessionCred("bob")); code != 200 {
		t.Fatal("opt in")
	}
	if code, body := w.do("POST", "/delegate/changesets", `{"title":"t","items":[{"kind":"tile.delete","args":{"tile":"apps/old"}}]}`, agentOf("bob")); code != 400 || !strings.Contains(body, "plan's line") {
		t.Errorf("an admin change set that deletes a tile: %d %s", code, body)
	}
}

// sessionCred is a fresh session of user's.
func (w *csWorld) sessionCred(user string) func(*http.Request) {
	_, c := w.session(user)
	return c
}

func (w *csWorld) sets(t *testing.T, user string) []delegation.ChangeSet {
	t.Helper()
	sets, err := w.store.ChangeSets(user)
	if err != nil {
		t.Fatal(err)
	}
	return sets
}

// covers D353 — nothing but the person's own approval of that one line,
// with the tile's path typed, on a recent sign-in, from a client that draws
// it, as described now, deletes a tile; and the act is the person's.
func TestDangerLineApproval(t *testing.T) {
	w := dangerWorld(t)
	_, _, cs := w.dangerPlan(t, "alice", `[{"kind":"tile.delete","args":{"tile":"apps/old"},"why":"it is unused"},{"kind":"tile.create","args":{"template":"tool","path":"apps/dice"},"why":"a tool"}]`)
	approve := "/delegate/changesets/" + cs.ID + "/approve"
	there := func() bool { _, ok := w.b.Reg.Component("apps/old"); return ok }
	unmoved := func(what string) {
		t.Helper()
		if !there() || w.set(t, "alice", cs.ID).State != delegation.SetProposed {
			t.Fatalf("%s: the tile went, or the plan was decided", what)
		}
	}
	oldSID, old := w.session("alice")
	w.a.TestAgeSession(oldSID, 11*time.Minute, 0)
	alice := w.sessionCred("alice")
	full := `{"items":[1,2],` + knowsDanger + `,"confirm":{"1":"apps/old"}}`

	// never the agent, its page, a tile's credential, view-as, the root token
	frame := func(r *http.Request) {
		rq := httptest.NewRequest("GET", "/", nil)
		alice(rq)
		p, _ := w.a.FromRequest(rq)
		r.Header.Set(auth.FrameTokenHeader, w.a.MintFrameTokenFor(p, "apps/q", time.Minute))
	}
	bobP := personP(t, w.partWS, "bob")
	ticket, err := w.a.NewImpersonationTicket(bobP, "alice")
	must(t, err)
	viewSID, err := w.a.RedeemImpersonation(ticket, bobP, "", "")
	must(t, err)
	for name, c := range map[string]func(*http.Request){"her agent": agentOf("alice"), "its page": frame,
		"a tile's backend":   func(r *http.Request) { r.Header.Set("Authorization", "Bearer d-alice") },
		"the root token":     func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+w.a.OwnerTokenValue()) },
		"bob viewing as her": func(r *http.Request) { r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: viewSID}) },
		"bob":                w.sessionCred("bob")} {
		if code, body := w.do("POST", approve, full, c); code != 403 && code != 404 {
			t.Errorf("%s approves alice's delete: %d %s", name, code, body)
		}
	}
	unmoved("the others' approvals")
	// approve-all (no confirmation): refused whole — not even the harmless line is applied
	if code, body := w.do("POST", approve, `{"items":[1,2],`+knowsDanger+`}`, alice); code != 409 || !strings.Contains(body, `"confirm":{"1":"apps/old"}`) {
		t.Fatalf("approve-all without the typed path: %d %s", code, body)
	}
	// the wrong path; another line's number; a client that doesn't draw the kind (an older app, a quick allow)
	for _, c := range []struct{ body, want string }{
		{`{"items":[1],` + knowsDanger + `,"confirm":{"1":"apps/ol"}}`, "409"},
		{`{"items":[1],` + knowsDanger + `,"confirm":{"1":"APPS/OLD"}}`, "409"},
		{`{"items":[2],` + knowsDanger + `,"confirm":{"2":"apps/dice"}}`, "400"},
		{`{"items":[1],"knows":["notes"],"confirm":{"1":"apps/old"}}`, "409"},
		{`{"items":[2],"knows":["notes"]}`, "409"}, // the harmless line alone, past a line it can't draw
		{`{"items":[1],` + knowsDanger + `,"confirm":{"1":"apps/old"},"via":"notification"}`, "400"},
	} {
		if code, body := w.do("POST", approve, c.body, alice); strconv.Itoa(code) != c.want {
			t.Errorf("approve %s: %d %s, want %s", c.body, code, body, c.want)
		}
	}
	unmoved("refused approvals")
	// an old sign-in: the step-up, even for a personal line
	if code, body := w.do("POST", approve, full, old); code != 403 || !strings.Contains(body, `"stepUp"`) {
		t.Fatalf("an old sign-in: %d %s", code, body)
	}
	unmoved("the step-up")

	// the facts moved since the proposal (a binding came): nothing is
	// applied, the line is described anew, and the review asks again
	must(t, w.b.Reg.MutateWorkspace(func(ws *registry.WorkspaceManifest) {
		ws.Bindings["apps/pg"] = map[string]registry.Binding{"cache": {{Ref: "apps/old"}}}
	}))
	code, body := w.do("POST", approve, full, alice)
	if code != 409 || !strings.Contains(body, `"changed":[1]`) || !strings.Contains(body, `"danger":true`) {
		t.Fatalf("a stale preview: %d %s", code, body)
	}
	unmoved("the stale preview")
	if fresh := w.set(t, "alice", cs.ID).Items[0]; !strings.Contains(strings.Join(fresh.Effects, "\n"), "unbinds apps/pg's slot cache") || fresh.Basis == cs.Items[0].Basis || fresh.Why != cs.Items[0].Why {
		t.Fatalf("the line as described again (basis was %q): %+v", cs.Items[0].Basis, fresh)
	}

	// approved: applied as alice, through the route, the record hers and naming the plan's line
	done := w.approve(t, cs.ID, full, alice)
	if results(done) != "applied,applied" || there() {
		t.Fatalf("approved: %s (%s)", results(done), done.Items[0].Error)
	}
	var out delegation.DangerOut
	if json.Unmarshal(done.Items[0].Out, &out); out.ID == "" || out.Tile != "apps/old" || out.WipesAt == "" {
		t.Fatalf("the line made %s", done.Items[0].Out)
	}
	rec, err := w.b.tdel().area.Load(out.ID)
	if err != nil || rec.State != tiledelete.Deleted || rec.By.User != "alice" || rec.By.Plan == nil || rec.By.Plan.Set != cs.ID || rec.By.Plan.Line != 1 || rec.By.Plan.Agent != "apps/q" || rec.WipeNow != nil {
		t.Fatalf("the record: %+v (%v)", rec, err)
	}
	if !rec.WipeAt.Equal(rec.Committed.Add(tiledelete.Hold)) {
		t.Errorf("held until %v, committed %v", rec.WipeAt, rec.Committed)
	}
	// the person's log: the set and the line
	calls, _ := w.store.Audit.Read("alice", time.Time{}, 100)
	if !slices.ContainsFunc(calls, func(c delegation.Call) bool {
		return c.Class == "changeset:tile.delete" && c.Ticket == cs.ID && c.Line == 1 && c.Status == 200 && c.Path == "/api/xbin/tiles/delete"
	}) {
		t.Errorf("alice's log has no line for the delete: %+v", calls)
	}
	// the agent is told: applied, where it is restored
	if code, body := w.do("GET", "/delegate/changesets/"+cs.ID, "", agentOf("alice")); code != 200 || !strings.Contains(body, `"result":"applied"`) || !strings.Contains(body, out.ID) || strings.Contains(body, "unbinds") {
		t.Errorf("the agent reads: %d %s", code, body)
	}
	// the undo is by hand: where a deleted tile is restored
	if code, body := w.do("POST", "/delegate/changesets/"+cs.ID+"/undo", "", alice); code != 409 || !strings.Contains(body, "Deleted tiles") {
		t.Errorf("undo: %d %s", code, body)
	}
}

// covers D353 — a person who may not make the act can't approve it: a line
// whose tile became another's is described anew, blocked, and nothing
// happens; a disable is the person's explicit confirmation, applied through
// the lifecycle route as them; the delegate never reaches either route, a
// standing approval of every change to the tile included.
func TestDangerLineWhoMay(t *testing.T) {
	w := dangerWorld(t)
	alice := w.sessionCred("alice")
	// her widest standing approval on the tile, and every switch that widens her agent
	if code, body := w.do("POST", "/delegate/approvals", `{"tile":"apps/spare","grant":"always","scope":"tile"}`, alice); code != 200 {
		t.Fatalf("a standing approval: %d %s", code, body)
	}
	if _, err := w.store.SetState("alice", func(s *delegation.State) { s.Web, s.MCP, s.MCPReadOnly = true, true, true }); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ method, path, body string }{
		{"POST", "/lifecycle", `{"component":"apps/spare","state":"disabled"}`},
		{"POST", "/tiles/delete", `{"tile":"apps/spare","confirm":"apps/spare"}`},
		{"GET", "/tiles/delete-preview?tile=apps/spare", ""},
		{"POST", "/delegate/requests", `{"kind":"call","method":"POST","target":"/api/xbin/tiles/delete","body":"{\"tile\":\"apps/spare\",\"confirm\":\"apps/spare\"}"}`},
	} {
		if code, body := w.do(c.method, c.path, c.body, agentOf("alice")); code < 400 {
			t.Errorf("her agent's %s %s: %d %s", c.method, c.path, code, body)
		}
	}
	_, _, cs := w.dangerPlan(t, "alice", `[{"kind":"tile.disable","args":{"tile":"apps/spare"},"why":"pause it"}]`)
	if st := w.set(t, "alice", cs.ID).State; st != delegation.SetProposed || w.b.Reg.LifecycleState("apps/spare") != registry.StateEnabled {
		t.Fatalf("something approved the disable for her: %s %s", st, w.b.Reg.LifecycleState("apps/spare"))
	}
	approve := "/delegate/changesets/" + cs.ID + "/approve"
	// the tile became carol's: no longer alice's to switch off
	must(t, w.b.Users.SetOwner("apps/spare", "user:carol"))
	code, body := w.do("POST", approve, `{"items":[1],`+knowsDanger+`,"confirm":{"1":"apps/spare"}}`, alice)
	if code != 409 || !strings.Contains(body, `"changed":[1]`) {
		t.Fatalf("approved by someone who may no longer: %d %s", code, body)
	}
	if l := w.set(t, "alice", cs.ID).Items[0]; !strings.Contains(l.Blocked, "managers'") || l.NeedsAdmin {
		t.Fatalf("the line as described now: %+v", l)
	}
	done := w.approve(t, cs.ID, `{"items":[1],`+knowsDanger+`,"confirm":{"1":"apps/spare"}}`, alice)
	if results(done) != "blocked" || w.b.Reg.LifecycleState("apps/spare") != registry.StateEnabled {
		t.Fatalf("a blocked disable: %s %s", results(done), w.b.Reg.LifecycleState("apps/spare"))
	}
	// hers again: the explicit confirmation, and it is switched off as her
	must(t, w.b.Users.SetOwner("apps/spare", "user:alice"))
	_, _, cs = w.dangerPlan(t, "alice", `[{"kind":"tile.disable","args":{"tile":"apps/spare"},"why":"pause it"}]`)
	done = w.approve(t, cs.ID, `{"items":[1],`+knowsDanger+`,"confirm":{"1":"apps/spare"}}`, alice)
	if results(done) != "applied" || w.b.Reg.LifecycleState("apps/spare") != registry.StateDisabled {
		t.Fatalf("her disable: %s (%s) %s", results(done), done.Items[0].Error, w.b.Reg.LifecycleState("apps/spare"))
	}
	if _, ok := w.b.Reg.Component("apps/spare"); !ok {
		t.Fatal("a disable deleted the tile")
	}
	// a workspace admin's own line on someone else's tile: his rights, his step-up
	_, _, adm := w.dangerPlan(t, "bob", `[{"kind":"tile.delete","args":{"tile":"apps/carols"},"why":"x"}]`)
	oldSID, old := w.session("bob")
	w.a.TestAgeSession(oldSID, 11*time.Minute, 0)
	if code, body := w.do("POST", "/delegate/changesets/"+adm.ID+"/approve", `{"items":[1],`+knowsDanger+`,"confirm":{"1":"apps/carols"}}`, old); code != 403 || !strings.Contains(body, "stepUp") {
		t.Fatalf("bob on an old sign-in: %d %s", code, body)
	}
	if done := w.approve(t, adm.ID, `{"items":[1],`+knowsDanger+`,"confirm":{"1":"apps/carols"},"password":"password1"}`, old); results(done) != "applied" {
		t.Fatalf("bob's delete of carol's tile: %s (%s)", results(done), done.Items[0].Error)
	}
}
