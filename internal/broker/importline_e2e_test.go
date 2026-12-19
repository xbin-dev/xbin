package broker

// importline_e2e_test.go — a person's workspace agent and imported tiles,
// end to end (D291): the agent's plan lines described by the real broker
// from the real records, approved by the person, and applied through the
// real routes over the real plane, the real source (gitsrc, against a
// repository on a smart-HTTP host of the test's) and the real update
// service — boot's wiring (ImportFactsOf) included.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/gitsrc/gittest"
	"github.com/xbin-dev/xbin/internal/users"
)

// agentImportWorld is accessWorld with imported tiles wired as boot wires
// them, and a folder agenda in the test's repository whose tile uses
// apps/pg.
func agentImportWorld(t *testing.T) (*csWorld, *e2e) {
	t.Helper()
	w := accessWorld(t)
	gittest.HTTPBackend(t)
	ensureImports(t, w.b)
	dp := w.b.ImportPlane.(*deployments.Plane)
	w.b.DeploymentHooks = DeploymentHooks{ResetDeploymentState: dp.ResetDeploymentState, SetAsideDeploymentState: dp.SetAsideDeploymentState,
		DeploymentLeftovers: dp.DeploymentLeftovers, RewriteDeploymentOwner: dp.RewriteDeploymentOwner, DeploymentSummary: dp.PrimarySummary}
	x := newE2EOn(t, w.b, w.b.Users, dp)
	x.svc.Close() // again, on a plane that can hold back the record of an install's end
	x.late = newRecordLate()
	x.start()
	t.Cleanup(x.late.release) // before the service's Close
	w.b.SetImportFacts(ImportFactsOf(dp, x.svc))
	x.repo.Commit(t, map[string]string{"agenda/xbin.json": `{"title":"Agenda","uses":[{"target":"apps/pg","role":"reader"}]}`,
		"agenda/index.html": "<h1>agenda 1</h1>\n"}, gittest.Msg("The agenda"))
	return w, x
}

// ran waits until tile's main ran a version of its import (an ok deploy of
// how import), and answers how many it ran.
func (x *e2e) ran(tile string, n int) {
	x.t.Helper()
	deadline := time.Now().Add(time.Minute)
	for len(x.dp.ImportRan(context.Background(), tile)) < n {
		if time.Now().After(deadline) {
			x.t.Fatalf("%s's main didn't run %d versions of its import in a minute", tile, n)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// mainFile is file of the checkpoint tile's main runs (the folder is the
// person's own once it was filled: /code/file reads that).
func (x *e2e) mainFile(tile, file string) string {
	x.t.Helper()
	_, cp := x.running(tile)
	dir, err := x.dp.Materialize(tile, strings.TrimPrefix(cp, "c:"))
	if err != nil {
		x.t.Fatalf("materialize %s's main: %v", tile, err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, file))
	return string(b)
}

// covers D291 — the road a person's agent takes: it proposes importing a
// folder of a repository as ONE warned line; the person approves it; xbind
// imports it as the person, the tile exists and runs, and the line's out
// says where and which grants wait. Its updates are then the person's
// lines too: tell instead of install (settings), the newer version the
// agent's updates read shows with xbind's next step, the update it
// proposes is applied through the route and main runs the new version;
// stop following keeps what runs and fills the folder; following a
// repository again — on a protected main — deploys that repository's code.
// The agent's own credential is refused on every route that creates or
// changes an import; a person who doesn't manage the tile applies none of
// its lines.
func TestAgentImportLinesEndToEnd(t *testing.T) {
	w, x := agentImportWorld(t)
	_, alice := w.session("alice")
	const tile = "apps/agenda"
	read := func(folder string) importSource {
		src, err := parseImportSource(x.source(folder))
		if err != nil {
			t.Fatal(err)
		}
		return src
	}
	spec := func(folder string) string { return read(folder).Spec }   // the canonical spec the line sends and the record keeps
	shown := func(folder string) string { return read(folder).Shown } // …as an import or attach line shows it: the host first
	approve := func(cs delegation.ChangeSet) delegation.ChangeSet {
		t.Helper()
		ns := make([]string, len(cs.Items))
		for i := range cs.Items {
			ns[i] = fmt.Sprint(i + 1)
		}
		return w.approve(t, cs.ID, `{"items":[`+strings.Join(ns, ",")+`],`+knowsAll+`}`, alice)
	}

	// the import: one line with its CODE: note (no warning: it starts ticked, D294), the person's own
	cs := w.plan(t, "alice", `[{"kind":"tile.import","args":{"source":"`+x.source("agenda")+`","name":"`+tile+`"},"why":"your agenda"}]`)
	it := cs.Items[0]
	if flags(cs) != "n[]" || it.Line != "Import the tile "+tile+" from "+shown("agenda")+" — it follows the repository's version tags, or its default branch when it has none" {
		t.Fatalf("the import's line: %s %+v", flags(cs), it)
	}
	done := approve(cs)
	if results(done) != "applied" {
		t.Fatalf("the import: %s %+v", results(done), done.Items[0])
	}
	out := importOutOf(t, done.Items[0])
	if out.Path != tile || len(out.PendingGrants) != 1 || out.PendingGrants[0].Target != "apps/pg" || out.PendingGrants[0].Role != "reader" {
		t.Errorf("the import's out: %+v", out)
	}
	x.ran(tile, 1)
	if got := x.served(tile, "index.html"); got != "<h1>agenda 1</h1>\n" || w.b.Users.Owner(tile) != "user:alice" {
		t.Fatalf("main serves %q, owner %q", got, w.b.Users.Owner(tile))
	}
	first, _ := x.running(tile)
	if rec := x.dp.Lookup(tile).Record; rec.Import.Current.By != "user:alice" || rec.Import.Follow.Kind != "branch" || rec.Import.Follow.Name != "main" {
		t.Errorf("the record: %+v", rec.Import)
	}
	// the agent reads where it stands
	var standing struct {
		Import *struct {
			Spec, Version string
			Follow        struct{ Kind, Name string }
			Policy        *struct{ Mode, Wait string }
		} `json:"import"`
	}
	if code := w.getJSON(t, "/delegate/tile?tile="+tile, agentOf("alice"), &standing); code != 200 || standing.Import == nil ||
		standing.Import.Spec != spec("agenda") || standing.Import.Version != short(first) || standing.Import.Follow.Name != "main" || standing.Import.Policy == nil {
		t.Fatalf("GET /delegate/tile's import: %d %+v", code, standing.Import)
	}

	// tell instead of install
	done = approve(w.plan(t, "alice", `[{"kind":"import.settings","args":{"tile":"`+tile+`","mode":"notify"}}]`))
	if results(done) != "applied" || x.dp.Lookup(tile).Record.Import.Policy.Mode != "notify" {
		t.Fatalf("the settings: %s %+v", results(done), done.Items[0])
	}

	// a newer version: the person's check sees it, nothing installs (notify)
	c2 := x.repo.Commit(t, map[string]string{"agenda/index.html": "<h1>agenda 2</h1>\n"}, gittest.Msg("The second week"))
	if code, item := x.check("alice", tile, true); code != 200 {
		t.Fatalf("check: %d %v", code, item)
	}
	if commit, _ := x.running(tile); commit != first {
		t.Fatalf("mode notify installed %s", commit)
	}
	var updates struct {
		Imports []struct {
			Tile, Version, Next, Why string
			Newer                    *struct{ Version string }
			Line                     *delegation.ChangeOp
		} `json:"imports"`
	}
	if code := w.getJSON(t, "/delegate/updates", agentOf("alice"), &updates); code != 200 || len(updates.Imports) != 1 {
		t.Fatalf("GET /delegate/updates: %d %+v", code, updates)
	}
	if r := updates.Imports[0]; r.Tile != tile || r.Newer == nil || r.Newer.Version != short(c2) || r.Next != "propose" || r.Line == nil ||
		r.Line.Kind != delegation.KindImportUpdate || string(r.Line.Args) != `{"tile":"`+tile+`"}` || r.Why != "" {
		t.Errorf("the imports row: %+v %+v", r, r.Line)
	}

	// the update the row names
	cs = w.plan(t, "alice", `[{"kind":"import.update","args":{"tile":"`+tile+`"}}]`)
	if it := cs.Items[0]; flags(cs) != "[]" || it.Line != "Update "+tile+" to "+short(c2) || it.BeforeText != "runs "+short(first) {
		t.Fatalf("the update's line: %s %+v", flags(cs), it)
	}
	x.late.arm.Store(true) // its install's end is recorded late
	done = approve(cs)
	o := importOutOf(t, done.Items[0])
	if results(done) != "applied" || o.Tile != tile || o.Version != short(c2) || o.Deploy == 0 {
		t.Fatalf("the update: %s %+v", results(done), o)
	}
	x.waitDeploy(tile, o.Deploy)
	if commit, _ := x.running(tile); commit != c2 || x.served(tile, "index.html") != "<h1>agenda 2</h1>\n" {
		t.Fatalf("after the update main runs %s and serves %q", commit, x.served(tile, "index.html"))
	}
	if code := w.getJSON(t, "/delegate/updates", agentOf("alice"), &updates); code != 200 || len(updates.Imports) != 0 {
		t.Errorf("nothing waits any more: %d %+v", code, updates)
	}

	// the agent's own credential: refused on every route that creates or
	// changes an import, whatever it sends — and nothing changes
	before, _ := json.Marshal(x.dp.Lookup(tile).Record)
	for _, rt := range []struct{ method, path, body string }{
		{"POST", "/imports", `{"source":"` + x.source("mail") + `","path":"apps/mail2"}`},
		{"POST", "/imports/update", `{"tile":"` + tile + `","to":"` + first + `"}`},
		{"POST", "/imports/settings", `{"tile":"` + tile + `","hold":true}`},
		{"POST", "/imports/fetch", `{"tile":"` + tile + `","commit":"` + first + `"}`},
		{"POST", "/imports/detach", `{"tile":"` + tile + `"}`},
		{"POST", "/imports/attach", `{"tile":"apps/x","source":"` + x.source("mail") + `"}`},
		{"GET", "/imports/resolve?source=" + x.source("mail"), ""},
	} {
		if code, body := w.do(rt.method, rt.path, rt.body, agentOf("alice")); code != http.StatusForbidden {
			t.Errorf("the agent's own %s %s: %d %s", rt.method, rt.path, code, body)
		}
	}
	if after, _ := json.Marshal(x.dp.Lookup(tile).Record); string(after) != string(before) {
		t.Errorf("a refused call changed the record")
	}
	if _, err := os.Stat(filepath.Join(w.b.Reg.Root, "apps", "mail2")); err == nil {
		t.Errorf("the agent's own POST /imports made a tile")
	}

	// a person who writes the tiles and manages neither applies none of these
	for tl, level := range map[string]string{tile: users.LevelWrite, "apps/x": users.LevelWrite} {
		if err := w.b.Users.SetUserTile("carol", tl, level); err != nil {
			t.Fatal(err)
		}
	}
	_, carol := w.session("carol")
	cs = w.plan(t, "carol", `[{"kind":"import.update","args":{"tile":"`+tile+`","to":"`+short(first)+`"}},{"kind":"import.settings","args":{"tile":"`+tile+`","hold":true}},
		{"kind":"import.detach","args":{"tile":"`+tile+`"}},{"kind":"import.attach","args":{"tile":"apps/x","source":"`+x.source("mail")+`"}}]`)
	if got := flags(cs); got != "AN[] AN[] AN[] AN[]" {
		t.Errorf("carol's lines: %s %+v", got, cs.Items)
	}
	for n := 1; n <= 4; n++ {
		if code, body := w.do("POST", "/delegate/changesets/"+cs.ID+"/approve", fmt.Sprintf(`{"items":[%d],%s}`, n, knowsAll), carol); code != 400 || !strings.Contains(body, "needs an admin") {
			t.Errorf("carol applies line %d: %d %s", n, code, body)
		}
	}
	if after, _ := json.Marshal(x.dp.Lookup(tile).Record); string(after) != string(before) {
		t.Errorf("carol's lines changed the record")
	}

	// stop following: it keeps what it runs, and its folder is filled
	cs = w.plan(t, "alice", `[{"kind":"import.detach","args":{"tile":"`+tile+`"}}]`)
	if it := cs.Items[0]; flags(cs) != "[]" || it.Line != tile+" stops following "+spec("agenda")+"; it keeps running "+short(c2) {
		t.Fatalf("the detach's line: %s %+v", flags(cs), it)
	}
	if done = approve(cs); results(done) != "applied" || importOutOf(t, done.Items[0]).Tile != tile {
		t.Fatalf("the detach: %s %+v", results(done), done.Items[0])
	}
	rec := x.dp.Lookup(tile).Record
	if rec == nil || rec.Import != nil || rec.Deployments["main"] == nil || rec.Deployments["main"].Checkpoint == nil {
		t.Fatalf("after the detach: %+v", rec)
	}
	if b, err := os.ReadFile(filepath.Join(w.b.Reg.Root, "apps", "agenda", "index.html")); err != nil || string(b) != "<h1>agenda 2</h1>\n" {
		t.Errorf("the filled folder's index.html: %q %v", b, err)
	}

	// follow a repository again, on a protected main: the line's apply looks
	// first and names what it saw, as a protected main asks
	on := true
	if _, err := x.dp.Do(context.Background(), x.who("alice"), deployments.OpProtect, &deployments.ProtectRequest{Tile: tile, On: &on}); err != nil {
		t.Fatal(err)
	}
	if !x.dp.Lookup(tile).Record.ProtectedPrimary {
		t.Fatal("premise: main is protected")
	}
	if code, body := w.do("POST", "/imports/attach", `{"tile":"`+tile+`","source":"`+x.source("mail")+`"}`, alice); code != 400 {
		t.Fatalf("premise: an attach that names nothing it saw is refused on a protected main: %d %s", code, body)
	}
	cs = w.plan(t, "alice", `[{"kind":"import.attach","args":{"tile":"`+tile+`","source":"`+x.source("mail")+`"},"why":"the mail tile's code"}]`)
	if it := cs.Items[0]; flags(cs) != "n[]" || it.Line != tile+" follows "+shown("mail")+" from now on: main runs that repository's code, and updates with it" {
		t.Fatalf("the attach's line: %s %+v", flags(cs), it)
	}
	done = approve(cs)
	o = importOutOf(t, done.Items[0])
	if results(done) != "applied" || o.Tile != tile {
		t.Fatalf("the attach: %s %+v", results(done), done.Items[0])
	}
	if o.Deploy != 0 {
		x.waitDeploy(tile, o.Deploy)
	}
	rec = x.dp.Lookup(tile).Record
	if got := x.mainFile(tile, "index.html"); rec.Import == nil || rec.Import.Spec != spec("mail") || rec.Import.Seeded == nil || got != "<h1>inbox</h1>\n" {
		t.Fatalf("after the attach: %+v main runs index.html %q", rec.Import, got)
	}
	if b, _ := os.ReadFile(filepath.Join(w.b.Reg.Root, "apps", "agenda", "index.html")); string(b) != "<h1>agenda 2</h1>\n" {
		t.Errorf("the attach changed the tile's own files: %q", b)
	}
}

// covers D291 — the one import route a person's agent's credential calls:
// a check, which only looks whatever it sends (the version it saw isn't
// recorded, nothing installs, though the person's policy would), is an act
// — audited as the agent's, on its tile, and counted in the agent's rate
// limit — and its dry run asks the repository nothing.
func TestAgentImportCheckIsAnAuditedLimitedLook(t *testing.T) {
	w, x := agentImportWorld(t)
	const tile = "apps/cal"
	x.importAs("alice", "calendar", tile, "")
	first, _ := x.running(tile)
	c2 := x.repo.Commit(t, map[string]string{"calendar/index.html": "<h1>week 2</h1>\n"}, gittest.Msg("Week two"))
	before := len(x.git.Requests())
	dry := func(r *http.Request) { agentOf("alice")(r); r.Header.Set("X-XBin-Dry-Run", "1") }
	if code, body := w.do("POST", "/imports/check", `{"tile":"`+tile+`"}`, dry); code != 200 || !strings.Contains(body, `"allowed":true`) || len(x.git.Requests()) != before {
		t.Fatalf("the dry run: %d %s (%d requests to the host)", code, body, len(x.git.Requests())-before)
	}
	code, body := w.do("POST", "/imports/check", `{"tile":"`+tile+`","install":true}`, agentOf("alice"))
	x.settle()
	st, _ := x.svc.Store().Load(tile)
	if commit, _ := x.running(tile); code != 200 || !strings.Contains(body, c2) || len(st.Seen) != 0 || commit != first {
		t.Fatalf("the agent's check: %d %s; seen %+v, main runs %s", code, body, st.Seen, commit)
	}
	rows, err := w.store.Audit.Read("alice", time.Time{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range rows {
		if r.Path == "/api/xbin/imports/check" && r.Agent != "" && r.Effect && !r.DryRun && r.Status == 200 && r.Class == "act" {
			found = true
		}
	}
	if !found {
		t.Errorf("no audit row of the agent's check: %+v", rows)
	}
	// counted in the agent's acts: past its limit, a check is refused
	limited := false
	for i := 0; i < 40 && !limited; i++ {
		code, body := w.do("POST", "/imports/check", `{"tile":"`+tile+`","install":false}`, agentOf("alice"))
		limited = code == http.StatusTooManyRequests && strings.Contains(body, `"refusal":"rate-limited"`)
	}
	if !limited {
		t.Errorf("forty checks in a row and the agent was never limited")
	}
}

// covers D291 — the imports rows of an agent's updates read are its
// person's GET /imports items of tiles they may write, held to the agent's
// gates: held updates name the line that resumes them; a person who writes
// the tile and doesn't manage it reads why its line needs an admin; a
// reader gets no row, and GET /delegate/tile tells them the source and the
// version alone; a tile outside the conversation's scope is left out.
func TestAgentImportRowsAreThePersonsItems(t *testing.T) {
	w, x := agentImportWorld(t)
	const tile = "apps/cal"
	x.importAs("alice", "calendar", tile, "")
	_, alice := w.session("alice")
	if code, body := w.do("POST", "/imports/settings", `{"tile":"`+tile+`","hold":true}`, alice); code != 200 {
		t.Fatalf("hold: %d %s", code, body)
	}
	type row struct {
		Tile, Held, Next, Why string
		Line                  *delegation.ChangeOp
	}
	var u struct {
		Imports []row `json:"imports"`
		LeftOut struct {
			HiddenByYou int `json:"hiddenByYou"`
		} `json:"leftOut"`
	}
	if code := w.getJSON(t, "/delegate/updates", agentOf("alice"), &u); code != 200 || len(u.Imports) != 1 {
		t.Fatalf("alice's rows: %d %+v", code, u)
	}
	if r := u.Imports[0]; r.Tile != tile || r.Held == "" || r.Next != "propose" || r.Line == nil || r.Line.Kind != delegation.KindImportSettings ||
		string(r.Line.Args) != `{"hold":false,"tile":"`+tile+`"}` || r.Why != "" {
		t.Errorf("a held import's row: %+v %s", r, r.Line.Args)
	}
	// carol writes it, manages nothing of it; erin reads it
	if err := w.b.Users.SetUserTile("carol", tile, users.LevelWrite); err != nil {
		t.Fatal(err)
	}
	if err := w.b.Users.SetUserTile("erin", tile, users.LevelRead); err != nil {
		t.Fatal(err)
	}
	if code := w.getJSON(t, "/delegate/updates", agentOf("carol"), &u); code != 200 || len(u.Imports) != 1 || !strings.Contains(u.Imports[0].Why, "needs an admin") {
		t.Errorf("carol's rows: %d %+v", code, u.Imports)
	}
	if code := w.getJSON(t, "/delegate/updates", agentOf("erin"), &u); code != 200 || len(u.Imports) != 0 {
		t.Errorf("a reader's rows: %d %+v", code, u.Imports)
	}
	var st struct {
		Import map[string]any `json:"import"`
	}
	if code := w.getJSON(t, "/delegate/tile?tile="+tile, agentOf("erin"), &st); code != 200 || st.Import == nil || st.Import["spec"] == nil ||
		st.Import["policy"] != nil || st.Import["held"] != nil {
		t.Errorf("a reader's tile read: %d %+v", code, st.Import)
	}
	// a conversation scoped to another tile: left out, and counted
	scoped, _ := w.freshAgent(t, "alice", &delegation.SessionScope{Tiles: []string{"apps/x"}})
	if code := w.getJSON(t, "/delegate/updates", scoped, &u); code != 200 || len(u.Imports) != 0 || u.LeftOut.HiddenByYou == 0 {
		t.Errorf("a scoped conversation's rows: %d %+v", code, u)
	}
}
