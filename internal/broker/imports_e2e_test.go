package broker

// imports_e2e_test.go — imported tiles end to end (D288, D289): the real
// routes over the real plane, the real source (internal/gitsrc, its git
// confined as everywhere) against a repository served over smart HTTP on
// 127.0.0.1 (gitsrc/gittest), and the real update service with a clock of
// the test's — wired as boot wires them (boot/imports.go).

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/gitsrc/gittest"
	"github.com/xbin-dev/xbin/internal/imports"
	"github.com/xbin-dev/xbin/internal/imports/importstest"
	"github.com/xbin-dev/xbin/internal/users"
	"github.com/xbin-dev/xbin/internal/wssettings"
)

var e2eStart = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

// e2e is one workspace with imported tiles wired: mallory may create tiles
// (and manages what she imports), wendy writes apps/cal, rita reads it,
// olly reads nothing of it.
type e2e struct {
	t      *testing.T
	b      *Broker
	st     *users.Store
	dp     *deployments.Plane
	src    *gitsrc.Remote
	svc    *imports.Service
	clk    *importstest.Clock
	set    *wssettings.Store
	git    *gittest.Server
	repo   *gittest.Repo
	pushes *pushTape
	late   *recordLate // nil: the service talks to dp itself
}

// recordLate is the plane as the update service sees it, which can hold
// back the service's record of an install's end — its "updated" event,
// published just before it frees the tile's install slot — until release.
// On a busy machine that record came after the plane's deploy had ended,
// and a step that took the deploy's end for the install's met "an update
// … is being installed" (TestAgentImportLinesEndToEnd's detach, 2 of 81
// runs); held, it comes after every time.
type recordLate struct {
	imports.Plane
	arm  atomic.Bool // hold the next "updated"
	gate chan struct{}
	once sync.Once
}

func newRecordLate() *recordLate { return &recordLate{gate: make(chan struct{})} }

func (p *recordLate) PublishImport(tile, op string, data map[string]any) {
	if op == imports.OpUpdated && p.arm.CompareAndSwap(true, false) {
		<-p.gate
	}
	p.Plane.PublishImport(tile, op, data)
}

func (p *recordLate) release() { p.once.Do(func() { close(p.gate) }) }

// pushTape keeps the push notices the broker sent.
type pushTape struct {
	mu  sync.Mutex
	got []string // "<user> <kind> <title>"
}

func (p *pushTape) push(user, kind, title, _, _, _ string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.got = append(p.got, user+" "+kind+" "+title)
}

func (p *pushTape) all() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.got)
}

func newE2E(t *testing.T) *e2e {
	t.Helper()
	gittest.HTTPBackend(t) // skips, saying why, without git or its http-backend
	b, st, dp, _ := importFx(t)
	return newE2EOn(t, b, st, dp)
}

// newE2EOn wires imported tiles into b as boot does, with a repository on a
// smart-HTTP host of the test's.
func newE2EOn(t *testing.T, b *Broker, st *users.Store, dp *deployments.Plane) *e2e {
	t.Helper()
	gittest.HTTPBackend(t)
	x := &e2e{t: t, b: b, st: st, dp: dp, clk: importstest.NewClock(e2eStart), pushes: &pushTape{}}
	x.src = gitsrc.New(b.Reg.Root)
	x.src.PrivateHosts = func() bool { return true } // the test's repository is served from this machine (gitsrc net.go)
	b.ImportSource = x.src
	x.set = wssettings.New(filepath.Join(b.Reg.Root, "data", "workspace-settings.json"))
	// this workspace installs a version as soon as it is seen: these tests
	// are about installing, and the default's day (D294) is
	// internal/imports' TestServiceDefaultWaitsADay
	if _, _, err := x.set.Apply(wssettings.Patch{Imports: &wssettings.ImportDefaults{Wait: "0s"}}); err != nil {
		t.Fatal(err)
	}
	b.SetPartitionPush(x.pushes.push)
	for _, u := range []string{"mallory", "wendy", "rita", "olly"} {
		if _, ok := st.Get(u); ok {
			continue
		}
		if _, err := st.Upsert(users.User{ID: u, Role: users.RoleUser}, "password"); err != nil {
			t.Fatal(err)
		}
	}
	x.git = gittest.NewServer(t, gittest.Options{})
	x.repo = x.git.Repo(t, "acme/tiles")
	x.repo.Commit(t, map[string]string{
		"README.md":           "several tiles\n",
		"calendar/xbin.json":  `{"title":"Calendar"}`,
		"calendar/index.html": "<h1>week 1</h1>\n",
		"mail/xbin.json":      `{"title":"Mail"}`,
		"mail/index.html":     "<h1>inbox</h1>\n",
	}, gittest.Msg("First release"))
	x.start()
	return x
}

// start makes and starts the update service, as boot does; it stops at the
// test's end.
func (x *e2e) start() {
	x.t.Helper()
	var plane imports.Plane = x.dp
	if x.late != nil {
		x.late.Plane, plane = x.dp, x.late
	}
	svc, err := imports.New(imports.Config{Root: x.b.Reg.Root, WorkspaceID: "ws-e2e", Plane: plane, Remote: imports.GitRemote(x.src),
		Notifier: x.b.ImportNotifier(), Settings: x.set, Clock: x.clk})
	if err != nil {
		x.t.Fatal(err)
	}
	x.b.SetImportService(svc)
	x.dp.ImportGone = svc.Reset
	x.svc = svc
	svc.Start()
	x.t.Cleanup(svc.Close)
	x.settle()
}

// settle waits until the service has done what is due by its clock.
func (x *e2e) settle() {
	x.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := x.svc.Settle(ctx); err != nil {
		x.t.Fatalf("the update service didn't settle at %v: %v", x.clk.Now(), err)
	}
}

// advance moves the service's clock by d, timer by timer.
func (x *e2e) advance(d time.Duration) {
	x.t.Helper()
	end := x.clk.Now().Add(d)
	for {
		x.settle()
		next, ok := x.clk.Next()
		if !ok || next.After(end) {
			x.clk.Set(end)
			x.settle()
			return
		}
		x.clk.Set(next)
	}
}

func (x *e2e) who(id string) auth.Principal {
	if id == "admin" {
		return auth.Principal{Owner: true}
	}
	return principalFor(x.t, x.st, id)
}

// source is the folder's address as a person types it.
func (x *e2e) source(folder string) string { return x.repo.URL + "/" + folder }

// do serves one request through h as id; the status and the answer.
func (x *e2e) do(h http.HandlerFunc, id, method, target, body string) (int, map[string]any) {
	x.t.Helper()
	w := call(x.t, h, x.who(id), method, target, body, nil)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	if out == nil {
		out = map[string]any{"body": w.Body.String()}
	}
	return w.Code, out
}

// importAs imports folder at path as id, and waits for its first deploy.
func (x *e2e) importAs(id, folder, path, extra string) map[string]any {
	x.t.Helper()
	code, out := x.do(x.b.apiImportsCreate, id, "POST", "/imports", `{"source":"`+x.source(folder)+`","path":"`+path+`"`+extra+`}`)
	if code != 200 {
		x.t.Fatalf("POST /imports %s as %s: %d %v", folder, id, code, out)
	}
	x.waitDeploy(path, int64(out["deploy"].(float64)))
	x.b.ImportChecker.Kick()
	x.settle()
	return out
}

// waitDeploy waits for the install deploy of tile to end ok — as the
// update service has it, not only the plane: the deploy's end is the
// plane's, and the service then records it and frees the tile's install
// slot, so an act a step after the deploy alone met "an update … is being
// installed" on a busy machine (x.late holds that record back until now).
func (x *e2e) waitDeploy(tile string, deploy int64) {
	x.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	ok, text, err := x.dp.WaitImport(ctx, tile, deploy)
	if !ok || err != nil {
		x.t.Fatalf("deploy %d of %s: %v %q %v", deploy, tile, ok, text, err)
	}
	if x.late != nil {
		x.late.release()
	}
	x.settle()
}

// running is the commit tile's main runs, as its record says, and the
// checkpoint main is pinned to.
func (x *e2e) running(tile string) (commit, checkpoint string) {
	x.t.Helper()
	rec := x.dp.Lookup(tile).Record
	if rec == nil || rec.Import == nil {
		x.t.Fatalf("%s isn't imported", tile)
	}
	d := rec.Deployments["main"]
	if d == nil || d.Checkpoint == nil {
		x.t.Fatalf("%s's main isn't pinned", tile)
	}
	return rec.Import.Current.Commit, *d.Checkpoint
}

// served is the content main serves of file of tile: the pinned
// checkpoint's.
func (x *e2e) served(tile, file string) string {
	x.t.Helper()
	_, out := x.do(x.b.apiCodeFile, "admin", "GET", "/code/file?component="+tile+"&file="+file, "")
	s, _ := out["content"].(string)
	return s
}

// item is GET /imports?tile=…'s item for id.
func (x *e2e) item(id, tile string) (int, map[string]any) {
	x.t.Helper()
	code, out := x.do(x.b.apiImportsList, id, "GET", "/imports?tile="+tile, "")
	if code != 200 {
		return code, out
	}
	return code, out["items"].([]any)[0].(map[string]any)
}

// check is POST /imports/check as id.
func (x *e2e) check(id, tile string, install bool) (int, map[string]any) {
	x.t.Helper()
	code, out := x.do(x.b.apiImportsCheck, id, "POST", "/imports/check", fmt.Sprintf(`{"tile":%q,"install":%v}`, tile, install))
	x.settle()
	return code, out
}

// finish waits for the install an answer started, when it did.
func (x *e2e) finish(tile string, out map[string]any) {
	x.t.Helper()
	if d, ok := out["deploy"].(float64); ok && d != 0 {
		x.waitDeploy(tile, int64(d))
	}
	x.settle()
}

func short(commit string) string { return commit[:7] }

// covers D288 D289 — the road in, end to end: a folder of a repository on
// a smart-HTTP host is imported as a tile (its directory stays empty, main
// runs the folder at that commit), a commit pushed to the repository is
// found by a person's check and installed at once (mode auto, no wait),
// main serves it, the record's current and the deploy log say which
// version, and GET /imports and /components say what runs.
func TestImportE2EPushCheckInstalled(t *testing.T) {
	x := newE2E(t)
	out := x.importAs("mallory", "calendar", "apps/cal", "")
	first := out["import"].(map[string]any)["current"].(map[string]any)["commit"].(string)
	if got := x.served("apps/cal", "index.html"); got != "<h1>week 1</h1>\n" {
		t.Fatalf("main serves %q", got)
	}
	if x.st.Owner("apps/cal") != "user:mallory" {
		t.Errorf("owner %q", x.st.Owner("apps/cal"))
	}

	c2 := x.repo.Commit(t, map[string]string{"calendar/index.html": "<h1>week 2</h1>\n"}, gittest.Msg("Add the week view"))
	code, item := x.check("mallory", "apps/cal", true)
	if code != 200 {
		t.Fatalf("check: %d %v", code, item)
	}
	x.finish("apps/cal", item)
	if commit, _ := x.running("apps/cal"); commit != c2 {
		t.Fatalf("after the check main runs %s, want %s (first %s): %v", commit, c2, first, item)
	}
	if got := x.served("apps/cal", "index.html"); got != "<h1>week 2</h1>\n" {
		t.Errorf("main serves %q after the update", got)
	}
	_, it := x.item("mallory", "apps/cal")
	cur := it["import"].(map[string]any)["current"].(map[string]any)
	if cur["commit"] != c2 || cur["by"] != "xbind" || cur["subject"] != "Add the week view" || it["next"] != nil || len(it["state"].(map[string]any)["seen"].([]any)) != 0 {
		t.Errorf("the item after the update: %v", it)
	}
	ran := x.dp.ImportRan(context.Background(), "apps/cal")
	if len(ran) != 2 || ran[0].Commit != c2 || ran[1].Commit != first {
		t.Errorf("the versions it ran: %+v", ran)
	}
	if info := x.b.importInfo("apps/cal"); info == nil || info.Version != short(c2) || info.Update || info.Held {
		t.Errorf("/components' import: %+v", info)
	}
	if len(x.pushes.all()) != 0 {
		t.Errorf("an automatic update pushed: %v", x.pushes.all())
	}
}
