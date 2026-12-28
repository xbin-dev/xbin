package broker

import (
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"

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
// started with those resources, made and mounted first, and its own calls
// reach them, while the version that runs, everybody else and the registry
// see what they saw.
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
	if err := b.PrepareStart(v, util.MainDeployment); err != nil {
		t.Fatalf("PrepareStart: %v", err)
	}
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
	for _, name := range []string{"extra", "dir", "shots"} {
		if !strings.Contains(log(), " "+mount(name)+"\n") {
			t.Errorf("%s wasn't mounted before the start:\n%s", name, log())
		}
	}

	if c, body := nsKV(t, b, "PUT", p, "res:apps/calendar/notes/k", "v"); c != 200 {
		t.Errorf("the starting version writes its new kv: %d %s", c, body)
	}
	if rec := zeroDataCall(t, b.apiBlobPut, "PUT", "res:apps/calendar/shots/a.png", "png", p); rec.Code != 200 {
		t.Errorf("the starting version writes its new blob: %d %s", rec.Code, rec.Body)
	}
	job := map[string]any{"name": "tick", "resource": "res:apps/calendar/jobs", "schedule": "@every 1h", "path": "/t"}
	mustCode(t, regCall(t, b.apiCronPut, p, "PUT", "/cron/jobs", "", job), 200, "the starting version's job")
	sub := map[string]any{"name": "on", "resource": "res:apps/calendar/news", "path": "/on"}
	mustCode(t, regCall(t, b.apiBusSubsPut, p, "PUT", "/bus/subscriptions", "", sub), 200, "the starting version's subscription")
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
	if err := b.PrepareStart(v, util.MainDeployment); err != nil {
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
	if err := b.PrepareStart(v, util.MainDeployment); err != nil {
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
		err := b.PrepareStart(v, dep)
		if err == nil || !strings.Contains(err.Error(), "res:apps/calendar/vaulted") || !strings.Contains(err.Error(), "the vault is sealed") {
			t.Errorf("%s with a database, sealed: %v", dep, err)
		}
		v, _ = starting(t, b, fxCalendar, view, idle)
		if err := b.PrepareStart(v, dep); err != nil {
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
	if err := b.PrepareStart(v, "dev"); err != nil {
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

	// dev runs it now: what only its code declares is dev's to register on,
	// also with the credential of its terminal
	files := map[string][]byte{}
	b.ReadDeploymentFile = func(tile, dep, file string) ([]byte, error) {
		if data, ok := files[dep+"/"+file]; ok {
			return data, nil
		}
		return nil, fs.ErrNotExist
	}
	b.WriteDeploymentFile = func(tile, dep, file string, data []byte) error { files[dep+"/"+file] = data; return nil }
	b.RegistrationsActive = func(tile, dep string) (bool, bool) { return true, dep == util.MainDeployment }
	f.set(t, b, fxCalendar, util.MainDeployment, map[string]string{util.MainDeployment: a, "dev": next})
	term := auth.Principal{Component: fxCalendar, Via: "terminal", Deployment: "dev"}
	job := map[string]any{"name": "tick", "resource": "res:apps/calendar/jobs", "schedule": "@every 1h", "path": "/t"}
	sub := map[string]any{"name": "on", "resource": "res:apps/calendar/news", "path": "/on"}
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
