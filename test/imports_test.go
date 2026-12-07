//go:build integration

package test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/gitsrc/gittest"
)

// Imported tiles (D288, D289) on the isolated daemon: a folder of a
// repository served over smart HTTP on 127.0.0.1 (gitsrc/gittest) holding a
// Go backend tile, which only a host that runs tiles isolated imports. The
// broker's suite (internal/broker/imports_e2e*_test.go) drives the same
// routes over the plane with a clock of its own and static tiles; these run
// the daemon whole — the build in the sandbox, the lock over HTTP, a stop
// in the middle of an install — and skip, saying why, where the host can't
// run an isolated xbind (isolationOrSkip) or serve a repository
// (gittest.HTTPBackend).

const impTile = "apps/cal"

// impFiles is the folder calendar/ as a Go backend tile whose GET /v
// answers marker.
func impFiles(marker string) map[string]string {
	return map[string]string{
		"calendar/xbin.json":       `{"title":"Calendar","runtime":"go"}` + "\n",
		"calendar/go.mod":          "module acme/calendar\n\ngo 1.24\n\nrequire github.com/xbin-dev/xbin/sdk v0.0.0\n",
		"calendar/backend/main.go": impMain(marker, 0),
	}
}

// impMain is the backend's main.go: GET /v answers marker, and it starts
// serving after delay — within the runner's health wait (5 s), so a deploy
// of it is in flight at least that long.
func impMain(marker string, delay time.Duration) string {
	return strings.NewReplacer("__MARKER__", strconv.Quote(marker), "__DELAY__", strconv.FormatInt(delay.Milliseconds(), 10)).Replace(impSource)
}

const impSource = `package main

import (
	"io"
	"net/http"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

func main() {
	time.Sleep(__DELAY__ * time.Millisecond)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, __MARKER__) })
	xbin.Serve(mux)
}
`

// impFx is an isolated xbind with apps/cal imported from the folder
// calendar/ of acme/tiles, at commit c1, whose main serves "v1".
type impFx struct {
	d    *isoDaemon
	a    dlAPI
	repo *gittest.Repo
	c1   string
}

// startImported starts the daemon and the repository, imports the folder
// and waits until main serves v1. The tile's own wait is none: these tests
// are about installing, and a version found by a check installs at once
// (the default's day, D294, is internal/imports' TestServiceDefaultWaitsADay).
func startImported(t *testing.T) *impFx {
	t.Helper()
	d := startIsolatedDaemon(t, isoOpts{})
	srv := gittest.NewServer(t, gittest.Options{})
	x := &impFx{d: d, a: d.dl(), repo: srv.Repo(t, "acme/tiles")}
	allowPrivateHosts(t, x.a)
	x.c1 = x.repo.Commit(t, impFiles("v1"), gittest.Msg("First release"))
	code, body := x.a.do("POST", "/api/xbin/imports", `{"source":"`+x.repo.URL+`/calendar","path":"`+impTile+`","policy":{"mode":"auto","wait":"0s"}}`)
	var out struct {
		Path   string
		Deploy int64
		Import struct{ Current struct{ Commit string } }
	}
	if code != 200 || json.Unmarshal([]byte(body), &out) != nil || out.Deploy == 0 {
		t.Fatalf("POST /imports: %d %s", code, body)
	}
	if out.Path != impTile || out.Import.Current.Commit != x.c1 {
		t.Fatalf("POST /imports answered path %q, current %q; want %s at %s: %s", out.Path, out.Import.Current.Commit, impTile, x.c1, body)
	}
	if e := x.deploy(t, out.Deploy); e.Result != "ok" || e.How != "import" {
		t.Fatalf("the import's first deploy: %+v", e)
	}
	x.serves(t, "v1", time.Minute)
	return x
}

// impEntry is a deploy log entry with the import's fields.
type impEntry struct {
	dlEntry
	Feed   string                            `json:"feed"`
	Import *struct{ Commit, Subject string } `json:"import"`
}

// deploy waits for deploy id of apps/cal to end and returns its entry.
func (x *impFx) deploy(t *testing.T, id int64) impEntry {
	t.Helper()
	x.a.entry(t, impTile, id, 5*time.Minute)
	return x.entry(t, id)
}

// entry is deploy id of apps/cal as the log has it now.
func (x *impFx) entry(t *testing.T, id int64) impEntry {
	t.Helper()
	code, body := x.a.do("GET", fmt.Sprintf("/api/xbin/deployments/log?tile=%s&id=%d", impTile, id), "")
	var ans struct{ Entry impEntry }
	if code != 200 || json.Unmarshal([]byte(body), &ans) != nil {
		t.Fatalf("deploy %d of %s: %d %s", id, impTile, code, body)
	}
	return ans.Entry
}

// log is apps/cal's deploy log, newest first.
func (x *impFx) log(t *testing.T) []impEntry {
	t.Helper()
	code, body := x.a.do("GET", "/api/xbin/deployments/log?tile="+impTile+"&limit=200", "")
	var ans struct{ Entries []impEntry }
	if code != 200 || json.Unmarshal([]byte(body), &ans) != nil {
		t.Fatalf("the deploy log of %s: %d %s", impTile, code, body)
	}
	return ans.Entries
}

// serves waits (bounded by max) until apps/cal's backend answers marker.
func (x *impFx) serves(t *testing.T, marker string, max time.Duration) {
	t.Helper()
	var code int
	var body string
	if !waitFor(func() bool {
		code, body = x.a.do("GET", "/api/"+impTile+"/v", "")
		return code == 200 && body == marker
	}, max) {
		t.Fatalf("%s never served %q: %d %.300s", impTile, marker, code, body)
	}
}

// impItem is a GET /imports item, or a check's answer (which adds deploy).
type impItem struct {
	Import struct {
		Current struct{ Commit, By string }
	}
	State struct {
		Failed *struct {
			Commit, Error string
			Deploy        int64
		}
	}
	Next       *struct{ Commit string }
	Installing *struct {
		Commit string
		Deploy int64
	}
	Deploy int64 // a check's: the deploy an update started
	raw    string
}

func decodeItem(t *testing.T, what string, code int, body string) impItem {
	t.Helper()
	var it impItem
	if code != 200 || json.Unmarshal([]byte(body), &it) != nil {
		t.Fatalf("%s: %d %s", what, code, body)
	}
	it.raw = body
	return it
}

// item is GET /imports?tile=apps/cal's item.
func (x *impFx) item(t *testing.T) impItem {
	t.Helper()
	code, body := x.a.do("GET", "/api/xbin/imports?tile="+impTile, "")
	var out struct{ Items []json.RawMessage }
	if code != 200 || json.Unmarshal([]byte(body), &out) != nil || len(out.Items) != 1 {
		t.Fatalf("GET /imports?tile=%s: %d %s", impTile, code, body)
	}
	return decodeItem(t, "GET /imports", code, string(out.Items[0]))
}

// check is POST /imports/check for apps/cal (install: the policy applies).
func (x *impFx) check(t *testing.T) impItem {
	t.Helper()
	code, body := x.a.do("POST", "/api/xbin/imports/check", `{"tile":"`+impTile+`"}`)
	return decodeItem(t, "POST /imports/check", code, body)
}

// checkFor is a check once commit was pushed: an answer that knows it (an
// install started, or it is what runs, waits or failed). A check that ran
// less than 30 s before answers for this one without asking the repository
// (one check per tile, its answer shared): the import's regular check, at
// an instant of the day the workspace's seed picks, once fell 3 s after
// the import and hid the push. Then this asks again, past those 30 s.
func (x *impFx) checkFor(t *testing.T, commit string) impItem {
	t.Helper()
	for deadline := time.Now().Add(45 * time.Second); ; time.Sleep(time.Second) {
		it := x.check(t)
		knows := it.Deploy != 0 || it.Import.Current.Commit == commit || it.Next != nil && it.Next.Commit == commit ||
			it.State.Failed != nil && it.State.Failed.Commit == commit
		if knows || time.Now().After(deadline) {
			return it
		}
	}
}

// impRefusal is an error answer's refusal word.
func impRefusal(body string) string {
	var e struct{ Refusal string }
	_ = json.Unmarshal([]byte(body), &e)
	return e.Refusal
}

// covers D288 D289 — a Go backend tile imported from a folder of a
// repository under isolation: its first deploy builds the folder in the
// sandbox and main serves it; a commit pushed and found by a person's check
// installs at once (mode auto, no wait) and main serves the new code; the
// item's current names that commit, installed by xbind, and the deploy
// log's entry says how (import) and which version.
func TestImportedGoTileUpdates(t *testing.T) {
	t.Parallel()
	x := startImported(t)
	c2 := x.repo.Commit(t, map[string]string{"calendar/backend/main.go": impMain("v2", 0)}, gittest.Msg("Serve v2"))
	it := x.checkFor(t, c2)
	if it.Deploy == 0 {
		t.Fatalf("a check after a push started no install: %s", it.raw)
	}
	e := x.deploy(t, it.Deploy)
	if e.Result != "ok" || e.How != "import" || e.Feed != "import" || e.Deployment != "main" || e.Import == nil || e.Import.Commit != c2 || e.Import.Subject != "Serve v2" {
		t.Fatalf("the update's deploy: %+v (import %+v)", e, e.Import)
	}
	x.serves(t, "v2", time.Minute)
	if got := x.item(t); got.Import.Current.Commit != c2 || got.Import.Current.By != "xbind" || got.Next != nil || got.Installing != nil || got.State.Failed != nil {
		t.Errorf("the item after the update: %s", got.raw)
	}
}

// covers D288 D289 — a version whose Go doesn't compile: the install's
// deploy fails, main goes on serving the version it ran, the item's
// state.failed names the commit, and the tile's managers (here the root
// principal, a workspace admin) have an import-failed alert that says the
// backend didn't build. A check within 30 s shares the first check's
// answer, and names no deploy: the one it started is over.
func TestImportedBuildFails(t *testing.T) {
	t.Parallel()
	x := startImported(t)
	bad := x.repo.Commit(t, map[string]string{"calendar/backend/main.go": "package main\n\nthis is not Go\n"}, gittest.Msg("Break the build"))
	it := x.checkFor(t, bad)
	if it.Deploy == 0 {
		t.Fatalf("a check after a push started no install: %s", it.raw)
	}
	e := x.deploy(t, it.Deploy)
	if e.Result != "failed" || e.How != "import" || e.Deployment != "main" {
		t.Fatalf("the install of a version that doesn't compile: %+v", e)
	}
	x.serves(t, "v1", 10*time.Second)
	var got impItem
	if !waitFor(func() bool { got = x.item(t); return got.State.Failed != nil }, 30*time.Second) {
		t.Fatalf("the item never said the install failed: %s", got.raw)
	}
	if f := got.State.Failed; f.Commit != bad || f.Deploy != e.ID || f.Error == "" || got.Import.Current.Commit != x.c1 || got.Installing != nil {
		t.Errorf("the item after the failed install: %s", got.raw)
	}
	var alerts string
	if !waitFor(func() bool {
		var code int
		code, alerts = x.a.do("GET", "/api/xbin/alerts", "")
		var out struct {
			Alerts []struct{ Kind, Tile, Message string }
		}
		_ = json.Unmarshal([]byte(alerts), &out)
		for _, a := range out.Alerts {
			if code == 200 && a.Kind == "import-failed" && a.Tile == impTile && a.Message != "" {
				return true
			}
		}
		return false
	}, 30*time.Second) {
		t.Errorf("no import-failed alert for %s: %s", impTile, alerts)
	}

	if !strings.Contains(alerts, "the backend didn't build") {
		t.Errorf("the alert doesn't say what failed: %s", alerts)
	}
	// within 30 s of the first check: its answer, and no deploy (the one it
	// started is over); that xbind doesn't try the version again by itself
	// later is the unit suite's (broker TestImportE2EFailedInstallTellsManagers)
	again := x.check(t)
	if again.Deploy != 0 || again.State.Failed == nil || again.State.Failed.Commit != bad {
		t.Errorf("a second check: %s", again.raw)
	}
	if l := x.log(t); len(l) == 0 || l[0].ID != e.ID {
		t.Errorf("a deploy after the failed one: %+v", l[0])
	}
	x.serves(t, "v1", 10*time.Second)
}

// covers D288 D289 — the lock over HTTP: deploy, roll back, reload now and
// resume onto an imported tile's main answer 409 refusal imported to the
// root principal (a workspace admin), and change nothing; a restart is
// allowed and runs the same version. Stop following (detach) ends the lock:
// the same deploy is no longer refused as imported.
func TestImportedLockOverHTTP(t *testing.T) {
	t.Parallel()
	x := startImported(t)
	before := x.log(t)
	for _, op := range []struct{ route, body string }{
		{"deploy", dlBody(impTile, "deployment", "main")},
		{"rollback", dlBody(impTile, "deployment", "main")},
		{"live-reload/now", dlBody(impTile)},
		{"live-reload/resume", dlBody(impTile)},
	} {
		if code, _, raw := x.a.post(t, op.route, op.body); code != 409 || impRefusal(raw) != "imported" || !strings.Contains(raw, "stop following it") {
			t.Errorf("%s onto the imported tile's main: %d %s", op.route, code, raw)
		}
	}
	if after := x.log(t); len(after) != len(before) {
		t.Errorf("a refused act logged a deploy: %+v", after[0])
	}
	if _, e := x.a.op(t, "deploy", impTile, "deployment", "main", "restart", true); e.Result != "ok" || e.How != "restart" {
		t.Errorf("a restart of the imported tile's main: %+v", e)
	}
	x.serves(t, "v1", time.Minute)

	if code, body := x.a.do("POST", "/api/xbin/imports/detach", `{"tile":"`+impTile+`"}`); code != 200 {
		t.Fatalf("detach: %d %s", code, body)
	}
	// A dry run: the lock refuses it as it refuses the deploy itself. The
	// deploy itself, on this branch, captures the tile's directory, which
	// detach leaves empty (seeding it is brief-F's item 6): it answers 200
	// and puts the empty tree (c:4b825dc) on main, whose backend is then
	// gone ("component apps/cal has no backend").
	code, _, raw := x.a.post(t, "deploy", dlBody(impTile, "deployment", "main", "dryRun", true))
	if code != 200 || impRefusal(raw) == "imported" {
		t.Errorf("a dry run of a deploy of main after detach: %d %s", code, raw)
	}
	if code, body := x.a.do("GET", "/api/xbin/imports?tile="+impTile, ""); code != 404 {
		t.Errorf("GET /imports?tile= after detach: %d %s", code, body)
	}
	x.serves(t, "v1", time.Minute) // it keeps running the version it ran
}

// covers D288 D289 — xbind stopped in the middle of an install: a check
// starts the install of a pushed commit and xbind restarts while its deploy
// builds. After the start nothing says it still installs, main runs one
// version as a whole — its checkpoint, the record's current, the deploy log
// entry that put that checkpoint there and the backend's answer agree — and
// main gets to the new version by itself, the interrupted install being no
// failure.
func TestImportedStopMidInstall(t *testing.T) {
	t.Parallel()
	x := startImported(t)
	marker := map[string]string{x.c1: "v1"}
	// v2 starts serving 2 s after it is spawned: its deploy builds, then
	// waits that long in its start phase, so the stop lands inside the
	// install whatever the build takes
	c2 := x.repo.Commit(t, map[string]string{"calendar/backend/main.go": impMain("v2", 2*time.Second)}, gittest.Msg("Serve v2"))
	marker[c2] = "v2"
	it := x.checkFor(t, c2)
	if it.Deploy == 0 {
		t.Fatalf("a check after a push started no install: %s", it.raw)
	}
	e := x.entry(t, it.Deploy)
	if e.final() {
		t.Fatalf("the install ended before xbind was stopped: %+v", e)
	}
	t.Logf("stopping xbind while deploy %d is %s, phase %q", e.ID, e.Result, e.Phase)
	x.d.restart(t)

	// No install claimed, and main runs one version as a whole. An install
	// the start's pass begins by itself may swap while this reads, so a
	// reading that moved is taken again (bounded): a mismatch that lasts
	// fails.
	var got impItem
	var why string
	if !waitFor(func() bool {
		if got = x.item(t); got.Installing != nil {
			why = "it still installs"
			return false
		}
		if why = x.mismatch(t, marker); why != "" {
			return false
		}
		again := x.item(t)
		why = "main moved while it was read"
		return again.Installing == nil && again.Import.Current.Commit == got.Import.Current.Commit
	}, 2*time.Minute) {
		t.Fatalf("after the restart: %s: %s", why, got.raw)
	}
	stopped := x.entry(t, it.Deploy)
	if !stopped.final() {
		t.Errorf("the stopped deploy is still %s after the restart: %+v", stopped.Result, stopped)
	}
	t.Logf("after the restart: the stopped deploy %d is %s (%s); main runs %s", stopped.ID, stopped.Result, stopped.Error, marker[got.Import.Current.Commit])

	// The version the stop interrupted isn't marked failed and still waits
	// with its wait over (mode auto, no wait), so the start's pass installs
	// it by itself: no check is needed. In every run here xbind's stop took
	// ~50 ms without waiting for the deploy, the start logged it failed
	// ("interrupted: xbind restarted mid-deploy; main runs checkpoint
	// c:…"), and main ran v1 until that pass put v2 on it seconds later —
	// once already before the first reading above.
	if !waitFor(func() bool { got = x.item(t); return got.Import.Current.Commit == c2 && got.Installing == nil }, 2*time.Minute) {
		t.Fatalf("main never got to %s by itself after the restart: %s", c2, got.raw)
	}
	if got.State.Failed != nil {
		t.Errorf("the interrupted install is marked failed: %s", got.raw)
	}
	x.serves(t, "v2", time.Minute)
	if why := x.mismatch(t, marker); why != "" {
		t.Fatalf("at v2: %s", why)
	}
}

// mismatch says how apps/cal's main doesn't run one version as a whole
// ("" when it does): the checkpoint main is pinned to must be the one the
// deploy log's newest ok install put there, of the record's current, and
// the backend must answer that version's marker.
func (x *impFx) mismatch(t *testing.T, marker map[string]string) string {
	t.Helper()
	code, body := x.a.do("GET", "/api/xbin/deployments?tile="+impTile, "")
	var st struct {
		dlState
		Import struct{ Current struct{ Commit string } }
	}
	if code != 200 || json.Unmarshal([]byte(body), &st) != nil {
		t.Fatalf("GET /deployments?tile=%s: %d %s", impTile, code, body)
	}
	cur, cp := st.Import.Current.Commit, st.pinned("main")
	if marker[cur] == "" || cp == "" {
		return fmt.Sprintf("main runs commit %q at checkpoint %q", cur, cp)
	}
	var put *impEntry
	l := x.log(t)
	for i := range l {
		if l[i].Deployment == "main" && l[i].Result == "ok" && l[i].Import != nil {
			put = &l[i]
			break
		}
	}
	if put == nil || put.Checkpoint != cp || put.Import.Commit != cur {
		return fmt.Sprintf("main's checkpoint %s and current %s aren't the newest install's: %+v", cp, cur, put)
	}
	if code, v := x.a.do("GET", "/api/"+impTile+"/v", ""); code != 200 || v != marker[cur] {
		return fmt.Sprintf("main runs %s (%s) and its backend answers %d %.200s", cur, marker[cur], code, v)
	}
	return ""
}

// allowPrivateHosts sets the workspace's imports.privateHosts, as an admin
// does for a repository on the server's own network: the tests' repository
// is served from this machine, and imports reach public hosts only until
// then (D293).
func allowPrivateHosts(t *testing.T, a dlAPI) {
	t.Helper()
	if code, body := a.do("PUT", "/api/xbin/workspace-settings", `{"imports":{"privateHosts":true}}`); code != 200 {
		t.Fatalf("allowing imports from private hosts: %d %s", code, body)
	}
}

// covers D293, D295 — on a real, isolated xbind an import from this machine
// is refused until an admin allows the host, with the sentence that names
// the setting and the marker a dialog acts on, and nothing is made; once
// the admin lists 127.0.0.1 (the one click of the dialog), it goes through.
func TestImportFromThisServerNeedsTheSetting(t *testing.T) {
	t.Parallel()
	d := startIsolatedDaemon(t, isoOpts{})
	a := d.dl()
	srv := gittest.NewServer(t, gittest.Options{})
	repo := srv.Repo(t, "acme/tiles")
	repo.Commit(t, impFiles("v1"), gittest.Msg("First release"))
	body := `{"source":"` + repo.URL + `/calendar","path":"apps/local"}`
	code, out := a.do("POST", "/api/xbin/imports", body)
	if code != 502 || !strings.Contains(out, "imports.allowHosts") || !strings.Contains(out, "this server itself") ||
		!strings.Contains(out, `"marker":"private-host"`) || !strings.Contains(out, `"host":"127.0.0.1"`) {
		t.Fatalf("an import from this machine, private hosts not allowed: %d %s", code, out)
	}
	if n := len(srv.Requests()); n != 0 {
		t.Errorf("%d requests reached the repository", n)
	}
	if _, err := os.Lstat(filepath.Join(d.WS, "apps", "local")); err == nil {
		t.Error("the refused import left its directory")
	}
	if code, out := a.do("PUT", "/api/xbin/workspace-settings", `{"imports":{"allowHosts":["127.0.0.1"]}}`); code != 200 {
		t.Fatalf("allowing imports from 127.0.0.1: %d %s", code, out)
	}
	if code, out := a.do("POST", "/api/xbin/imports", body); code != 200 {
		t.Fatalf("the same import once the host is allowed: %d %s", code, out)
	}
}
