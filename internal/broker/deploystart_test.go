package broker

import (
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/users"
	"github.com/xbin-dev/xbin/internal/util"
)

// version is a materialized checkpoint whose xbin.json uses each name of
// scope's resources as writer, and more.
func version(t *testing.T, tile, scope string, uses []string, more ...registry.Use) string {
	t.Helper()
	root := t.TempDir()
	var u []string
	for _, name := range uses {
		u = append(u, `{"target":"res:`+tile+`/`+name+`","role":"writer"}`)
	}
	for _, m := range more {
		u = append(u, `{"target":"`+m.Target+`","role":"`+m.Role+`"}`)
	}
	files := map[string]string{"xbin.json": `{"runtime":"go","uses":[` + strings.Join(u, ",") + `]}`}
	if scope != "" {
		files["scope.json"] = `{"resources":{` + scope + `}}`
	}
	nsWrite(t, root, files)
	return root
}

// starting is the view tile's deployment dep starts the checkpoint at root
// from, and the principal its backend is by its token. dep "" is the primary.
func starting(t *testing.T, b *Broker, tile, dep, root string) (*registry.Component, auth.Principal) {
	t.Helper()
	c, ok := b.Reg.Component(tile)
	if !ok {
		t.Fatalf("no tile %s", tile)
	}
	v, err := b.Reg.View(c, registry.ViewCode{Deployment: dep, Tree: "tree-" + filepath.Base(filepath.Dir(root)) + filepath.Base(root), Root: root})
	if err != nil {
		t.Fatal(err)
	}
	return v, auth.Principal{Component: tile, Via: "instance", Deployment: dep, CodeRoot: root}
}

// covers D440 D127n — a pinned main starts a version that declares more: it is
// started with those resources, its volumes made and mounted before that, and
// its own calls reach them, while the version that runs, everybody else and the
// registry see what they saw.
func TestStartingVersionHasWhatItDeclares(t *testing.T) {
	b, f := newNSBroker(t)
	log := nsFakeVolumes(t, b)
	a := version(t, fxCalendar, `"events":{"type":"kv"},"db":{"type":"sqlite"}`, []string{"events", "db"})
	f.set(t, b, fxCalendar, util.MainDeployment, map[string]string{util.MainDeployment: a})
	b.Provision()
	old, oldP := starting(t, b, fxCalendar, "", a)
	before := b.EnvFor(old)

	next := version(t, fxCalendar, `"events":{"type":"kv"},"db":{"type":"sqlite"},"extra":{"type":"sqlite"},"dir":{"type":"filesystem"},
		"notes":{"type":"kv"},"shots":{"type":"blob"},"jobs":{"type":"cron"},"news":{"type":"bus"}`,
		[]string{"events", "db", "extra", "dir", "notes", "shots", "jobs", "news"})
	v, p := starting(t, b, fxCalendar, "", next)
	ended, err := b.PrepareStart(v, util.MainDeployment)
	if err != nil {
		t.Fatalf("PrepareStart: %v", err)
	}
	if log() != "" {
		t.Errorf("preparing the start mounted:\n%s", log())
	}
	hold := startOf(t, b, fxCalendar, v, "", "")
	defer hold.Release()
	mount := func(name string) string {
		return filepath.Join(b.Reg.Root, ".xbin", "resenc", "apps~calendar", name)
	}
	env, remap := b.DeploymentEnv(v, util.MainDeployment)
	got := nsEnv(env)
	for k, want := range map[string]string{
		"XBIN_RES_DB": filepath.Join(mount("db"), "db.sqlite"), "XBIN_RES_EVENTS": "res:apps/calendar/events",
		"XBIN_RES_EXTRA": filepath.Join(mount("extra"), "extra.sqlite"), "XBIN_RES_DIR": mount("dir"), "XBIN_RES_NOTES": "res:apps/calendar/notes",
		"XBIN_RES_SHOTS": "res:apps/calendar/shots", "XBIN_RES_JOBS": "res:apps/calendar/jobs", "XBIN_RES_NEWS": "res:apps/calendar/news",
	} {
		if got[k] != want {
			t.Errorf("the starting version's %s = %q, want %q", k, got[k], want)
		}
	}
	if remap != nil {
		t.Errorf("main's remap %v, want none: every path at itself", remap)
	}
	for _, name := range []string{"db", "extra", "dir"} { // (shots is a blob: mounted at its first write)
		if _, bound := hold.Binds[mount(name)]; !bound || !strings.Contains(log(), "mount "+filepath.Join(b.Reg.Root, "data", "resources-enc", "apps~calendar", name)+"\n") {
			t.Errorf("the start doesn't have %s, mounted: %v\n%s", name, hold.Binds, log())
		}
	}

	if c, body := nsKV(t, b, "PUT", p, "res:apps/calendar/notes/k", "v"); c != 200 {
		t.Errorf("the starting version writes its new kv: %d %s", c, body)
	}
	if rec := zeroDataCall(t, b.apiBlobPut, "PUT", "res:apps/calendar/shots/a.png", "png", p); rec.Code != 200 {
		t.Errorf("the starting version writes its new blob: %d %s", rec.Code, rec.Body)
	}
	job := map[string]any{"name": "tick", "resource": "res:apps/calendar/jobs", "schedule": "@every 1h", "path": "/t"}
	sub := map[string]any{"name": "on", "resource": "res:apps/calendar/news", "path": "/on"}
	for what, rec := range map[string]*httptest.ResponseRecorder{
		"job": regCall(t, b.apiCronPut, p, "PUT", "/cron/jobs", "", job), "subscription": regCall(t, b.apiBusSubsPut, p, "PUT", "/bus/subscriptions", "", sub),
	} {
		if out := mustCode(t, rec, 200, "the starting version's "+what); out["dormant"] != true {
			t.Errorf("the starting version's %s answers %v, want dormant: it counts once the version runs", what, out)
		}
	}
	mustCode(t, regCall(t, b.apiBusPublish, p, "POST", "/bus/publish", "", map[string]any{"resource": "res:apps/calendar/news", "topic": "t"}), 200, "its publish")

	// whoever isn't that version sees what runs
	if now := b.EnvFor(old); !slices.Equal(now, before) {
		t.Errorf("the running version's env became %q, was %q", now, before)
	}
	page := auth.Principal{Component: fxCalendar, Via: "frame"}
	for who, other := range map[string]auth.Principal{"the running version": oldP, "a page": page, "another tile": {Component: fxEmail, Via: "instance"}, "an admin": {Owner: true}} {
		if c, body := nsKV(t, b, "GET", other, "res:apps/calendar/notes/k", ""); c != 404 {
			t.Errorf("%s reads the kv of a version that isn't up: %d %s", who, c, body)
		}
	}
	mustCode(t, regCall(t, b.apiCronPut, page, "PUT", "/cron/jobs", "", job), 404, "a page's job on it")
	if res, _ := b.declaredIn(fxCalendar, util.MainDeployment); len(res) != 2 {
		t.Errorf("the registry declares %v, want the running version's two", res)
	}
	if got := mainRegs(b, fxCalendar); len(got) != 0 {
		t.Errorf("registered while the version starts: %v", got)
	}
	f.set(t, b, fxCalendar, util.MainDeployment, map[string]string{util.MainDeployment: next})
	ended(true)
	if got := mainRegs(b, fxCalendar); !slices.Equal(got, []string{"cron tick /t", "bus on /on"}) {
		t.Errorf("registered once it runs: %v, want its job and its subscription", got)
	}
}

// mainRegs lists main's cron jobs and bus subscriptions of tile, by type,
// name and path.
func mainRegs(b *Broker, tile string) (out []string) {
	for _, r := range b.DeploymentRegistrations(tile, util.MainDeployment) {
		out = append(out, r.Kind+" "+r.Name+" "+r.Path)
	}
	return out
}

// covers D440 — what a starting version gets is what a save would give it: a
// name nobody uses, another scope's resource and the workspace's wait as ever;
// a grant made by hand decides the role; an allow-list of call targets never
// cuts a tile off from its own scope.
func TestStartingVersionGetsNoMoreThanASave(t *testing.T) {
	b, f := newNSBroker(t)
	nsFakeVolumes(t, b)
	a := version(t, fxCalendar, `"events":{"type":"kv"}`, []string{"events"})
	f.set(t, b, fxCalendar, util.MainDeployment, map[string]string{util.MainDeployment: a})
	next := version(t, fxCalendar, `"events":{"type":"kv"},"unused":{"type":"kv"},"mine":{"type":"kv"},"held":{"type":"kv"}`, []string{"mine", "held"},
		registry.Use{Target: "res:apps/shop/orders", Role: "writer"}, registry.Use{Target: "res:workspace/wsfiles", Role: "writer"})
	if err := b.Reg.MutateWorkspace(func(ws *registry.WorkspaceManifest) {
		ws.Grants = append(ws.Grants, registry.Grant{From: fxCalendar, Target: "res:apps/calendar/held", Role: "reader"})
	}); err != nil {
		t.Fatal(err)
	}
	if err := b.Users.SetPolicy([]users.PolicyRow{{Tiles: "apps/*", MayCall: []string{"nothing/*"}}}); err != nil {
		t.Fatal(err)
	}
	v, p := starting(t, b, fxCalendar, "", next)
	if _, err := b.PrepareStart(v, util.MainDeployment); err != nil {
		t.Fatal(err)
	}
	env := nsEnv(b.EnvFor(v))
	for k, want := range map[string]bool{"XBIN_RES_MINE": true, "XBIN_RES_UNUSED": false, "XBIN_RES_ORDERS": false, "XBIN_RES_WSFILES": false} {
		if _, has := env[k]; has != want {
			t.Errorf("%s in the env: %v, want %v (%v)", k, has, want, env)
		}
	}
	for rest, want := range map[string]int{
		"res:apps/calendar/mine/k": 200, "res:apps/calendar/unused/k": 403, "res:apps/calendar/held/k": 403,
		"res:apps/shop/orders/k": 403, "res:apps/calendar/nowhere/k": 404,
	} {
		if c, body := nsKV(t, b, "PUT", p, rest, "v"); c != want {
			t.Errorf("a write to %s: %d %s, want %d", rest, c, body, want)
		}
	}
	if c, body := nsKV(t, b, "GET", p, "res:apps/calendar/held/k", ""); c != 404 || !strings.Contains(body, "no such key") {
		t.Errorf("a read of the resource granted as reader: %d %s", c, body)
	}
}

// covers D440 — a resource whose type changed: the starting version has the
// new type's value and API, the running one its own.
func TestStartingVersionChangedType(t *testing.T) {
	b, f := newNSBroker(t)
	nsFakeVolumes(t, b)
	a := version(t, fxCalendar, `"data":{"type":"kv"},"store":{"type":"sqlite"}`, []string{"data", "store"})
	f.set(t, b, fxCalendar, util.MainDeployment, map[string]string{util.MainDeployment: a})
	b.Provision()
	old, oldP := starting(t, b, fxCalendar, "", a)
	next := version(t, fxCalendar, `"data":{"type":"filesystem"},"store":{"type":"kv"}`, []string{"data", "store"})
	v, p := starting(t, b, fxCalendar, "", next)
	if _, err := b.PrepareStart(v, util.MainDeployment); err != nil {
		t.Fatal(err)
	}
	env := nsEnv(b.EnvFor(v))
	if want := filepath.Join(b.Reg.Root, ".xbin", "resenc", "apps~calendar", "data"); env["XBIN_RES_DATA"] != want || env["XBIN_RES_STORE"] != "res:apps/calendar/store" {
		t.Errorf("the starting version's env %v, want a directory for data and an id for store", env)
	}
	if c, body := nsKV(t, b, "PUT", p, "res:apps/calendar/store/k", "v"); c != 200 {
		t.Errorf("the starting version's store, a kv now: %d %s", c, body)
	}
	if c, _ := nsKV(t, b, "PUT", p, "res:apps/calendar/data/k", "v"); c != 404 {
		t.Errorf("the starting version's data, no kv any more: %d", c)
	}
	if env := nsEnv(b.EnvFor(old)); env["XBIN_RES_DATA"] != "res:apps/calendar/data" {
		t.Errorf("the running version's env %v", env)
	}
	if c, body := nsKV(t, b, "PUT", oldP, "res:apps/calendar/data/k", "v"); c != 200 {
		t.Errorf("the running version's data, still its kv: %d %s", c, body)
	}
}

// covers D440 D127n — a version whose encrypted resource can't be made isn't
// started, and the reason names the resource and the vault; one that uses
// none of those starts all the same.
func TestStartingVersionSealed(t *testing.T) {
	b, f := newNSBroker(t)
	nsFakeVolumes(t, b)
	a := version(t, fxCalendar, `"events":{"type":"bus"}`, []string{"events"})
	f.set(t, b, fxCalendar, util.MainDeployment, map[string]string{util.MainDeployment: a, "dev": a})
	b.barrier.Seal()
	next := version(t, fxCalendar, `"events":{"type":"bus"},"vaulted":{"type":"sqlite"}`, []string{"events", "vaulted"})
	idle := version(t, fxCalendar, `"events":{"type":"bus"},"vaulted":{"type":"sqlite"}`, []string{"events"})
	for _, dep := range []string{util.MainDeployment, "dev"} {
		view := map[bool]string{true: "", false: dep}[dep == util.MainDeployment]
		v, _ := starting(t, b, fxCalendar, view, next)
		_, err := b.PrepareStart(v, dep)
		if err == nil || !strings.Contains(err.Error(), "res:apps/calendar/vaulted") || !strings.Contains(err.Error(), "the vault is sealed") {
			t.Errorf("%s with a database, sealed: %v", dep, err)
		}
		v, _ = starting(t, b, fxCalendar, view, idle)
		if _, err := b.PrepareStart(v, dep); err != nil {
			t.Errorf("%s with a database it doesn't use, sealed: %v", dep, err)
		}
	}
}

// covers D440 D127n — a deployment beside the primary: its next version has
// its own new resources in dev's data, a cron job and a push subscription on
// what only dev declares are dev's to make, and its events reach it.
func TestStartingVersionBesideThePrimary(t *testing.T) {
	b, f := newNSBroker(t)
	nsFakeVolumes(t, b)
	a := version(t, fxCalendar, `"events":{"type":"kv"}`, []string{"events"})
	f.set(t, b, fxCalendar, util.MainDeployment, map[string]string{util.MainDeployment: a, "dev": a})
	next := version(t, fxCalendar, `"events":{"type":"kv"},"extra":{"type":"sqlite"},"notes":{"type":"kv"},"jobs":{"type":"cron"},"news":{"type":"bus"}`,
		[]string{"events", "extra", "notes", "jobs", "news"})
	v, p := starting(t, b, fxCalendar, "dev", next)
	ended, err := b.PrepareStart(v, "dev")
	if err != nil {
		t.Fatal(err)
	}
	env, remap := b.DeploymentEnv(v, "dev")
	canon := filepath.Join(b.Reg.Root, ".xbin", "resenc", "apps~calendar", "extra")
	own := filepath.Join(b.Reg.Root, ".xbin", "resenc", ".deployments", "apps~calendar", "dev", "fs", "extra")
	if nsEnv(env)["XBIN_RES_EXTRA"] != filepath.Join(canon, "extra.sqlite") || remap[canon].Src != own {
		t.Errorf("dev's extra: env %v, remap %v; want the same path, bound from dev's own volume", env, remap)
	}
	if c, body := nsKV(t, b, "PUT", p, "res:apps/calendar/notes/k", "v"); c != 200 {
		t.Errorf("dev's new kv: %d %s", c, body)
	}

	files := map[string][]byte{}
	b.ReadDeploymentFile = func(tile, dep, file string) ([]byte, error) {
		if data, ok := files[dep+"/"+file]; ok {
			return data, nil
		}
		return nil, fs.ErrNotExist
	}
	b.WriteDeploymentFile = func(tile, dep, file string, data []byte) error { files[dep+"/"+file] = data; return nil }
	b.RegistrationsActive = func(tile, dep string) (bool, bool) { return true, dep == util.MainDeployment }
	job := map[string]any{"name": "tick", "resource": "res:apps/calendar/jobs", "schedule": "@every 1h", "path": "/t"}
	sub := map[string]any{"name": "on", "resource": "res:apps/calendar/news", "path": "/on"}
	mustCode(t, regCall(t, b.apiCronPut, p, "PUT", "/cron/jobs", "", job), 200, "the job of dev's starting version")
	mustCode(t, regCall(t, b.apiBusSubsPut, p, "PUT", "/bus/subscriptions", "", sub), 200, "its subscription")
	if len(files) != 0 {
		t.Errorf("dev has %v while the version starts", files)
	}
	f.set(t, b, fxCalendar, util.MainDeployment, map[string]string{util.MainDeployment: a, "dev": next})
	ended(true)
	if regs := b.DeploymentRegistrations(fxCalendar, "dev"); len(regs) != 2 {
		t.Errorf("dev's registrations once it runs: %v, want both", regs)
	}

	// dev runs it now: what only its code declares is dev's to register on,
	// also with the credential of its terminal
	term := auth.Principal{Component: fxCalendar, Via: "terminal", Deployment: "dev"}
	for who, q := range map[string]auth.Principal{"dev's backend": p, "dev's terminal": term} {
		mustCode(t, regCall(t, b.apiCronPut, q, "PUT", "/cron/jobs", "", job), 200, who+"'s job")
		mustCode(t, regCall(t, b.apiBusSubsPut, q, "PUT", "/bus/subscriptions", "", sub), 200, who+"'s subscription")
	}
	mustCode(t, regCall(t, b.apiCronPut, calMain, "PUT", "/cron/jobs", "", job), 404, "main's job on what only dev declares")
	if err := b.busOwnerMayRead(fxCalendar, "dev", "res:apps/calendar/news"); err != nil {
		t.Errorf("a delivery to dev from its own bus: %v", err)
	}
	if err := b.busOwnerMayRead(fxCalendar, "", "res:apps/calendar/news"); err == nil {
		t.Error("main may read a bus only dev declares")
	}
	st := &busSubState{owner: "dev", sub: busSub{Component: fxCalendar}}
	if !b.busNamespace("res:apps/calendar/news", "dev").reaches(st) || b.busNamespace("res:apps/calendar/news", util.MainDeployment).reaches(st) {
		t.Error("an event on a bus only dev declares must reach dev's subscription from dev's data, and from no other")
	}
}

// covers D440 05-model §6 — while main is pinned a save that drops a use, or
// asks for less, takes nothing from the code that runs, at its next start or
// in its calls; back on the work tree, the work tree's word stands.
func TestSaveStripsNothingFromAPinnedMain(t *testing.T) {
	b, f := newNSBroker(t)
	nsFakeVolumes(t, b)
	a := version(t, fxCalendar, `"events":{"type":"kv"},"db":{"type":"sqlite"},"keys":{"type":"kv"}`, []string{"events", "db", "keys"},
		registry.Use{Target: "apps/chat", Role: "writer"})
	f.set(t, b, fxCalendar, util.MainDeployment, map[string]string{util.MainDeployment: a})
	nsWrite(t, b.Reg.Root, map[string]string{"apps/calendar/xbin.json": `{"runtime":"go","uses":[{"target":"res:apps/calendar/keys","role":"reader"}]}`})
	if err := b.Reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	b.Provision()
	v, p := starting(t, b, fxCalendar, "", a)
	env := nsEnv(b.EnvFor(v))
	for _, k := range []string{"XBIN_RES_EVENTS", "XBIN_RES_DB", "XBIN_RES_KEYS"} {
		if env[k] == "" {
			t.Errorf("the pinned main restarts without %s (%v)", k, env)
		}
	}
	for who, q := range map[string]auth.Principal{"its backend": p, "its page": {Component: fxCalendar, Via: "frame"}} {
		for _, name := range []string{"events", "keys"} {
			if c, body := nsKV(t, b, "PUT", q, "res:apps/calendar/"+name+"/k", "v"); c != 200 {
				t.Errorf("%s writes %s: %d %s", who, name, c, body)
			}
		}
	}
	if role, ok := b.grantedRole(fxCalendar, "apps/chat"); ok {
		t.Errorf("a use of another tile in the pinned code granted %q", role)
	}
	f.set(t, b, fxCalendar, util.MainDeployment, map[string]string{util.MainDeployment: ""})
	if c, _ := nsKV(t, b, "PUT", calMain, "res:apps/calendar/keys/k", "v"); c != 403 && c != 404 {
		t.Errorf("following the work tree, which uses keys as reader: a write answers %d", c)
	}
}

// covers D440 — a version that fails at its start leaves no job and no
// subscription behind on a resource only it declares, not even in the place
// of the running version's of the same name, and what it still sends then is
// refused; one that runs has its latest word.
func TestFailedStartLeavesNoRegistration(t *testing.T) {
	b, f := newNSBroker(t)
	nsFakeVolumes(t, b)
	a := version(t, fxCalendar, `"old":{"type":"cron"},"both":{"type":"cron"},"was":{"type":"bus"}`, []string{"old", "both", "was"})
	next := version(t, fxCalendar, `"new":{"type":"cron"},"both":{"type":"cron"},"is":{"type":"bus"}`, []string{"new", "both", "is"})
	f.set(t, b, fxCalendar, util.MainDeployment, map[string]string{util.MainDeployment: a})
	cron := func(p auth.Principal, res, name, path, schedule string) *httptest.ResponseRecorder {
		return regCall(t, b.apiCronPut, p, "PUT", "/cron/jobs", "", map[string]any{"name": name, "resource": "res:apps/calendar/" + res, "schedule": schedule, "path": path})
	}
	bus := func(p auth.Principal, res, name, path string) *httptest.ResponseRecorder {
		return regCall(t, b.apiBusSubsPut, p, "PUT", "/bus/subscriptions", "", map[string]any{"name": name, "resource": "res:apps/calendar/" + res, "path": path})
	}
	want := func(when string, regs ...string) {
		t.Helper()
		if got := mainRegs(b, fxCalendar); !slices.Equal(got, regs) {
			t.Errorf("%s: %q, want %q", when, got, regs)
		}
	}
	_, runs := starting(t, b, fxCalendar, "", a)
	mustCode(t, cron(runs, "old", "tick", "/a", "@every 1h"), 200, "the running version's job")
	mustCode(t, bus(runs, "was", "on", "/a"), 200, "its subscription")

	v, p := starting(t, b, fxCalendar, "", next)
	ended, err := b.PrepareStart(v, util.MainDeployment)
	if err != nil {
		t.Fatal(err)
	}
	mustCode(t, cron(p, "new", "tick", "/b", "@every 1h"), 200, "the starting version's job of the same name")
	mustCode(t, bus(p, "is", "on", "/b"), 200, "its subscription of the same name")
	mustCode(t, cron(p, "new", "bad", "/b", "now and then"), 400, "a bad schedule")
	want("while it starts", "cron tick /a", "bus on /a")
	ended(false)
	want("after the failed start", "cron tick /a", "bus on /a")
	mustCode(t, cron(p, "new", "tick", "/b", "@every 1h"), 404, "a job it sends after its start failed")
	mustCode(t, bus(p, "is", "on", "/b"), 404, "a subscription it sends then")
	want("after that", "cron tick /a", "bus on /a")
	rt := resTarget{Scope: fxCalendar, Name: "new"} // one that was let in just before the end, and stores just after
	if _, err := b.register(p, fxCalendar, util.MainDeployment, rt, "cron", "tick", func() error { t.Error("stored"); return nil }); err == nil {
		t.Error("a registration that crossed the end of a failed start answers no error")
	}

	if ended, err = b.PrepareStart(v, util.MainDeployment); err != nil {
		t.Fatal(err)
	}
	mustCode(t, cron(p, "new", "tick", "/b", "@every 1h"), 200, "the job again")
	mustCode(t, cron(p, "new", "tick", "/c", "@every 1h"), 200, "the job, changed")
	mustCode(t, cron(p, "new", "gone", "/b", "@every 1h"), 200, "a job it takes back")
	mustCode(t, regCall(t, b.apiCronDelete, p, "DELETE", "/cron/jobs/gone", "gone", nil), 200, "taking it back")
	mustCode(t, bus(p, "is", "on", "/b"), 200, "the subscription again")
	mustCode(t, cron(p, "both", "sweep", "/b", "@every 1h"), 200, "a job on a resource both declare")
	want("a resource both declare counts at once", "cron sweep /b", "cron tick /a", "bus on /a")
	f.set(t, b, fxCalendar, util.MainDeployment, map[string]string{util.MainDeployment: next})
	ended(true)
	want("once it runs", "cron sweep /b", "cron tick /c", "bus on /b")

	// one that wouldn't fit is refused when it is made, not when it is stored
	for i := range busSubsPerComp - 1 {
		mustCode(t, bus(p, "is", "s"+strconv.Itoa(i), "/b"), 200, "filling up")
	}
	v, p = starting(t, b, fxCalendar, "", version(t, fxCalendar, `"more":{"type":"bus"}`, []string{"more"}))
	if ended, err = b.PrepareStart(v, util.MainDeployment); err != nil {
		t.Fatal(err)
	}
	mustCode(t, bus(p, "more", "over", "/c"), 409, "a subscription over the limit")
	mustCode(t, bus(p, "more", "on", "/c"), 200, "one that takes another's place")
	ended(false)
}

// covers D440 — a version isn't started when it would take a volume from the
// running one, whether it starts or dies: a blob that becomes a directory,
// and in a scope that hosts containers a filesystem that becomes a database,
// or the reverse. Nothing is mounted or recorded for it. What takes nothing
// away goes on: another change of a file type, and a blob whose volume a
// backend has had already.
func TestStartTakesNoVolumeFromTheRunningVersion(t *testing.T) {
	type change struct {
		was, now     string
		had, refused bool // had: a backend had the blob's volume before
	}
	plain := []change{{"blob", "filesystem", false, true}, {"blob", "sqlite", false, true}, {"blob", "filesystem", true, false},
		{"blob", "blob", false, false}, {"filesystem", "sqlite", false, false}, {"sqlite", "filesystem", false, false}}
	host := []change{{"filesystem", "sqlite", false, true}, {"sqlite", "filesystem", false, true}, {"filesystem", "blob", false, true},
		{"filesystem", "filesystem", false, false}, {"filesystem", "kv", false, false}}
	for _, dep := range []string{util.MainDeployment, "dev"} {
		for name, changes := range map[string][]change{"a tile": plain, "a tile that hosts containers": host} {
			t.Run(name+", "+dep, func(t *testing.T) {
				b, f := newNSBroker(t)
				log := nsFakeVolumes(t, b)
				if name != "a tile" {
					if err := b.Reg.MutateWorkspace(func(ws *registry.WorkspaceManifest) {
						ws.Grants = append(ws.Grants, registry.Grant{From: fxCalendar, Target: ContainersCap, Role: "writer"})
					}); err != nil {
						t.Fatal(err)
					}
				}
				// one resource a change, each with a version that makes it alone
				var names []string
				declares := func(changed int) string {
					var out []string
					for i, c := range changes {
						out = append(out, `"`+names[i]+`":{"type":"`+map[bool]string{true: c.now, false: c.was}[i == changed]+`"}`)
					}
					return strings.Join(out, ",")
				}
				for i := range changes {
					names = append(names, "r"+strconv.Itoa(i))
				}
				runs := version(t, fxCalendar, declares(-1), names)
				f.set(t, b, fxCalendar, util.MainDeployment, map[string]string{util.MainDeployment: runs, dep: runs})
				b.Provision()
				running, _ := starting(t, b, fxCalendar, map[bool]string{true: "", false: dep}[dep == util.MainDeployment], runs)
				startOf(t, b, fxCalendar, running, dep, "").Release() // it ran: its volumes were made, and recorded as its
				b.eachMainVolume(func(scope, typ string, k resKeys) {
					if kk, err := b.resKeys(resTarget{Scope: scope, Name: k.Name}, dep); err == nil && typ == "blob" && scope == fxCalendar {
						if !b.ensureVolume(kk, scope, typ) { // …and its blobs were written
							t.Fatal("fixture: ", kk)
						}
					}
				})
				for i, c := range changes {
					what := c.was + " to " + c.now
					k, err := b.resKeys(resTarget{Scope: fxCalendar, Name: names[i]}, dep)
					if err != nil {
						t.Fatal(err)
					}
					if c.had {
						if err := b.noteVolumeType(k, fxCalendar, "sqlite"); err != nil {
							t.Fatal(err)
						}
					}
					ran, typ := log(), b.volumeType(k)
					v, _ := starting(t, b, fxCalendar, map[bool]string{true: "", false: dep}[dep == util.MainDeployment],
						version(t, fxCalendar, declares(i)+`,"more":{"type":"sqlite"}`, append(names, "more")))
					_, err = b.PrepareStart(v, dep)
					switch {
					case !c.refused && err != nil:
						t.Errorf("%s: not started: %v", what, err)
					case !c.refused:
					case err == nil || !strings.Contains(err.Error(), "res:apps/calendar/"+names[i]+" as "+c.now) || !strings.Contains(err.Error(), "a new name"):
						t.Errorf("%s: %v, want it refused with the resource, its type and the advice", what, err)
					case log() != ran || b.volumeType(k) != typ:
						t.Errorf("%s: refused, but the volume is recorded as %q (was %q) and gocryptfs ran:\n%s", what, b.volumeType(k), typ, strings.TrimPrefix(log(), ran))
					}
				}
			})
		}
	}
}

// covers D440 — a deployment is held, and stopped by a seal, by what the code
// it runs uses, also where a save dropped the use or only that deployment's
// code ever had it; back on the work tree, by the work tree's.
func TestHoldFollowsTheCodeThatRuns(t *testing.T) {
	b, f := newNSBroker(t)
	nsFakeVolumes(t, b)
	nsWrite(t, b.Reg.Root, map[string]string{"apps/calendar/xbin.json": `{"runtime":"go"}`, "apps/shop/xbin.json": `{"runtime":"go"}`})
	db := `"db":{"type":"sqlite"},"dir":{"type":"filesystem"}`
	uses, none := version(t, fxCalendar, db, []string{"db", "dir"}), version(t, fxCalendar, db, nil)
	f.set(t, b, fxCalendar, util.MainDeployment, map[string]string{util.MainDeployment: uses})
	f.set(t, b, fxShop, util.MainDeployment, map[string]string{
		util.MainDeployment: version(t, fxShop, "", nil), "dev": version(t, fxShop, `"extra":{"type":"sqlite"}`, []string{"extra"})})
	b.Provision()
	for _, at := range [][2]string{{fxCalendar, util.MainDeployment}, {fxShop, util.MainDeployment}, {fxShop, "dev"}} {
		if why := b.deploymentHoldReason(at[0], at[1]); why != "" {
			t.Errorf("%s+%s, unsealed: %s", at[0], at[1], why)
		}
	}
	if _, err := b.ResourceMount(fxCalendar, "res:apps/calendar/dir"); err != nil {
		t.Errorf("a sandbox of the pinned main: %v", err)
	}

	var mu sync.Mutex // (all at once)
	var stopped []string
	b.StopBackend = func(tile string) { mu.Lock(); defer mu.Unlock(); stopped = append(stopped, tile) }
	b.barrier.Seal()
	if err := b.SealResources(); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(stopped, fxCalendar) || !slices.Contains(stopped, fxShop) || slices.Contains(stopped, fxEmail) {
		t.Errorf("the seal stopped %v, want the pinned main and the tile whose dev has a database among them", stopped)
	}
	for at, res := range map[[2]string]string{{fxCalendar, util.MainDeployment}: "res:apps/calendar/db", {fxShop, "dev"}: "res:apps/shop/extra", {fxShop, util.MainDeployment}: ""} {
		if why := b.deploymentHoldReason(at[0], at[1]); (why == "") != (res == "") || !strings.Contains(why, res) || res != "" && !strings.Contains(why, "the vault is sealed") {
			t.Errorf("%s+%s, sealed: %q, want it held for %q", at[0], at[1], why, res)
		}
	}

	// main isn't the primary: by its own code, not the primary's
	f.set(t, b, fxCalendar, "dev", map[string]string{util.MainDeployment: none, "dev": uses})
	if why := b.deploymentHoldReason(fxCalendar, util.MainDeployment); why != "" {
		t.Errorf("main, whose code uses none, beside a primary that does: %q", why)
	}
	f.set(t, b, fxCalendar, util.MainDeployment, map[string]string{util.MainDeployment: ""})
	if why := b.EncryptionHoldReason(fxCalendar); why != "" {
		t.Errorf("following a work tree that uses nothing: %q", why)
	}
}

// covers D440 PD-48 — a person's volume that only the pinned code uses is hers
// when she starts, and goes with her instance when xbind puts that out.
func TestPinnedCodesPersonVolumes(t *testing.T) {
	w := partFx(t)
	b := w.b
	nsFakeVolumes(t, b)
	root := t.TempDir()
	nsWrite(t, root, map[string]string{"xbin.json": partFxFiles["apps/docs/xbin.json"], "scope.json": partFxFiles["apps/docs/scope.json"]})
	pc, err := registry.ReadCheckpoint(root)
	if err != nil {
		t.Fatal(err)
	}
	b.Reg.PinnedPrimary = func(rel string) (*registry.PinnedCode, bool) { return pc, rel == "apps/docs" }
	dir := filepath.Join(b.Reg.Root, "apps", "docs")
	raw, err := os.ReadFile(filepath.Join(dir, "xbin.json"))
	if err != nil {
		t.Fatal(err)
	}
	dropped := strings.ReplaceAll(string(raw), "res:apps/docs/", "res:apps/docs/no-")
	nsWrite(t, dir, map[string]string{"xbin.json": dropped})
	if err := b.Reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	if why := b.PartitionEncryptionHoldReason("apps/docs", util.MainDeployment, "user:alice"); why != "" {
		t.Fatalf("alice may not start: %q", why)
	}
	v, _ := starting(t, b, "apps/docs", "", root)
	h := startOf(t, b, "apps/docs", v, util.MainDeployment, "user:alice")
	k, err := b.resKeysIn(resTarget{Scope: "apps/docs", Name: "notes"}, util.MainDeployment, util.PartitionKey("alice", "uid-alice"))
	if err != nil {
		t.Fatal(err)
	}
	if h.Binds[b.fsResPath("apps/docs", "notes", false)].Src != b.resMount(k, false) || !b.resenc.Mounted(k.DirKey, k.Name) {
		t.Fatalf("alice's notes, which the pinned code uses, aren't hers: %v", h.Binds)
	}
	h.Release()
	b.IdlePartitionVolumes("apps/docs", "", "user:alice")
	b.resenc.CloseIdle(time.Now())
	if b.resenc.Mounted(k.DirKey, k.Name) {
		t.Error("alice's notes stay mounted after her instance was put out")
	}
}
