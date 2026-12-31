package broker

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	bolt "go.etcd.io/bbolt"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/tiledelete"
	"github.com/xbin-dev/xbin/internal/users"
	"github.com/xbin-dev/xbin/internal/util"
)

const (
	delTile  = "apps/x"
	delTwin  = "apps/xy" // a neighbour whose keys share delTile's beginnings: nothing of it may move
	delJobID = "aaaaaaaa"
	delKeyID = "bk-0123456789abcdef0123456789abcdef"
)

// fakeJobs stands in for the agent jobs service: a job of delTile whose
// file is on disk.
type fakeJobs struct {
	mu   sync.Mutex
	root string
	jobs map[string]string // id → tile
	gone map[string]bool
}

func (f *fakeJobs) JobsOf(tile string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for id, t := range f.jobs {
		if t == tile && !f.gone[id] {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

func (f *fakeJobs) Forget(ids []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, id := range ids {
		f.gone[id] = true
	}
}

func (f *fakeJobs) Adopt(ids []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, id := range ids {
		if _, err := os.Lstat(filepath.Join(f.root, "data", "agent-jobs", id+".json")); err != nil {
			return err
		}
		delete(f.gone, id)
	}
	return nil
}

// delFx is a workspace with delTile holding something in every store a
// delete moves, rows in every shared file, and delTwin beside it.
type delFx struct {
	t       *testing.T
	root    string
	b       *Broker
	st      *users.Store
	dp      *deployments.Plane
	jobs    *fakeJobs
	planted map[string]string // delTile's stores: workspace-relative path → content
	twin    map[string]string // delTwin's
}

func delFiles(tile, job string) map[string]string {
	ck, tk, sk, es := util.CompKey(tile), util.TileKey(tile), util.ScopeKey(tile), escS(tile)
	dk := util.DirKey(tile, "sub")
	return map[string]string{
		"data/vault/" + ck + ".json":                                 `{"a":"sealed"}`,
		"data/vault/.deployments/" + tk + "/dev.json":                `{"b":"sealed"}`,
		"data/vault/.partitions/" + tk + "/main/u-1.json":            `{"c":"sealed"}`,
		"data/resources-enc/" + sk + "/files/gocryptfs.conf":         "conf",
		"data/resources-enc/" + sk + "/files/ciphertext":             "cipher",
		"data/resources/" + sk + "/legacy.txt":                       "plain",
		"data/resource-types/" + sk + "/files.json":                  `{"type":"filesystem"}`,
		"data/resources-enc/.deployments/" + es + "/dev/ns.json":     `{"state":"active"}`,
		"data/resources-enc/.partitions/" + es + "/main/u-1/ns.json": `{"state":"active"}`,
		".xbin/resenc-left/" + sk + "/files/20261230-1/note":         "plain files found at main's view",
		".xbin/resenc-left/.deployments/" + es + "/dev/fs/files/1/a": "at dev's",
		".xbin/resenc-left/.partitions/" + es + "/main/u-1/fs/f/1/a": "at a person's",
		"data/deployments/" + tk + "/pending.json":                   `{"next":2}`,
		"data/deployments/" + tk + "/dev/cron.json":                  `{"jobs":[]}`,
		"data/checkpoints/" + tk + ".git/HEAD":                       "ref: refs/heads/main\n",
		".xbin/deploy/" + tk + "/tree1/index.html":                   "pinned",
		"data/partitions/" + tk + "/main/u-1/partition.json":         `{}`,
		".xbin/partition/" + tk + "/main/u-1/backend.log":            "log",
		".xbin/term-part/" + tk + "/u-1/upper/x":                     "layer",
		"data/agent-history/alice/" + ck + "/s1.json":                `{"meta":{}}`,
		"data/agent-history/.partitions/u-1/" + tk + "/s2.json":      `{"meta":{}}`,
		"data/agent-jobs/" + job + ".json":                           `{"id":"` + job + `"}`,
		"data/prefs/alice/" + ck + ".json":                           `{"layout":1}`,
		"data/prefs/alice/" + dk + ".json":                           `{"layout":2}`,
		"data/prefs/alice/.deployments/" + tk + "/dev.json":          `{"layout":3}`,
		"data/prs/" + ck + "/1/meta.json":                            `{"target":"` + tile + `"}`,
		"data/backup-refs/" + ck + ".json":                           `{}`,
		"data/backup-refs/partitions/" + ck + ".json":                `{}`,
		"data/imports/" + tk + ".json":                               `{}`,
		".xbin/imports/" + tk + ".git/HEAD":                          "ref\n",
		".xbin/term/" + ck + "/upper/etc/motd":                       "its layer",
		".xbin/term/" + dk + "/upper/etc/motd":                       "its sub-directory's layer",
		".xbin/env/" + ck + "/h1/x":                                  "env",
		".xbin/build/" + ck + "/bin":                                 "binary",
		".xbin/cache/tile/" + ck + "/go-build/x":                     "cache",
		".xbin/log/" + ck + ".log":                                   "its log",
		tile + "/index.html":                                         "<html>" + tile + "</html>",
		tile + "/scope.json":                                         `{"resources":{"db":{"type":"kv"},"files":{"type":"filesystem"}}}`,
		tile + "/.git/HEAD":                                          "ref: refs/heads/main\n",
	}
}

func newDelFx(t *testing.T) *delFx {
	t.Helper()
	root := t.TempDir()
	f := &delFx{t: t, root: root, planted: delFiles(delTile, delJobID), twin: delFiles(delTwin, "bbbbbbbb")}
	files := map[string]string{
		"xbin.json":                  `{"schema":1}`,
		"apps/y/index.html":          "y",
		"apps/z/index.html":          "z",
		"data/partition-limits.json": `{"schema":1,"workspace":{},"tiles":{"` + delTile + `":{"maxRunning":2}}}`,
		"data/deployments/" + util.TileKey(delTile) + ".json": fmt.Sprintf(`{"schema":1,"tile":%q,"owner":"user:alice","created":"2026-12-01T00:00:00Z","seq":1,"liveReload":"main","primary":"main","nextDeploy":1,"deployments":{"main":{"checkpoint":null},"dev":{"checkpoint":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}}}`, delTile),
		"data/vault/.backup-keys/" + delKeyID + ".json": fmt.Sprintf(`{"schema":1,"id":%q,"subject":"tile:%s","tile":%q,"gen":1,"created":"2026-12-01T00:00:00Z","wrapped":"AA=="}`,
			delKeyID, util.TileKey(delTile), delTile),
	}
	for k, v := range f.planted {
		files[k] = v
	}
	for k, v := range f.twin {
		files[k] = v
	}
	nsWrite(t, root, files)
	f.planted["data/deployments/"+util.TileKey(delTile)+".json"] = files["data/deployments/"+util.TileKey(delTile)+".json"]
	f.planted["data/vault/.backup-keys/"+delKeyID+".json"] = files["data/vault/.backup-keys/"+delKeyID+".json"]
	f.open()
	b, st := f.b, f.st
	for _, u := range []users.User{{ID: "admin", Role: users.RoleAdmin}, {ID: "alice", Role: users.RoleUser}, {ID: "bob", Role: users.RoleUser}, {ID: "carol", Role: users.RoleUser}} {
		if _, err := st.Upsert(u, "password"); err != nil {
			t.Fatal(err)
		}
	}
	must(t, st.SetOwner(delTile, "user:alice"))
	must(t, st.SetOwner(delTwin, "user:alice"))
	must(t, st.SetUserTile("bob", delTile, users.LevelRead))
	must(t, b.Reg.MutateWorkspace(func(ws *registry.WorkspaceManifest) {
		ws.Grants = append(ws.Grants,
			registry.Grant{From: delTile, Target: "apps/y", Role: "reader"},
			registry.Grant{From: "apps/z", Target: delTile, Role: "reader"},
			registry.Grant{From: "apps/z", Target: "code:" + delTile, Role: "reader"},
			registry.Grant{From: "apps/z", Target: "res:" + delTile + "/db", Role: "reader"},
			registry.Grant{From: delTwin, Target: "apps/y", Role: "reader"})
		ws.Bindings = map[string]map[string]registry.Binding{
			delTile:  {"store": {{Ref: "apps/y"}}},
			"apps/z": {"x": {{Ref: delTile}}, "y": {{Ref: "apps/y"}}},
			"*":      {"@archive": {{Ref: delTile}}},
			delTwin:  {"store": {{Ref: "apps/y"}}},
		}
		ws.IfaceInstances = map[string]map[string]string{delTile: {"i1": "/i1"}}
		ws.IngressHosts = map[string][]string{delTile: {"a.example"}}
	}))
	must(t, b.cron.add(cronJob{Name: "tick", Resource: "res:" + delTile + "/cron", Schedule: "@every 1h", Component: delTile, Path: "/tick"}))
	b.cron.persist()
	must(t, b.bus.put(busSub{Name: "s", Resource: "res:" + delTile + "/bus", Component: delTile, Path: "/bus", Role: "writer"}))
	b.bus.persist()
	must(t, b.cron.addBackup(backupSchedule{Component: delTile, Schedule: "@every 24h", Retention: 3}))
	b.cron.persistBackups()
	b.agentLv.mu.Lock()
	lv := b.levelsLocked()
	lv.tiles[delTile] = agentLevelRec{Level: "read", At: 1, By: "manifest"}
	must(t, b.saveLevelsLocked(lv))
	b.agentLv.mu.Unlock()
	db, err := b.scopeKV(delTile, "main", true)
	must(t, err)
	must(t, db.Update(func(tx *bolt.Tx) error {
		for _, name := range []string{"res:" + delTile + "/db", "res:" + delTwin + "/db"} {
			bk, err := tx.CreateBucketIfNotExists([]byte(name))
			if err != nil {
				return err
			}
			if err := bk.Put([]byte("k"), []byte("sealed value of "+name)); err != nil {
				return err
			}
		}
		return nil
	}))
	// read again from disk, as a boot reads it (the deployment record now
	// names its tile's owner)
	b.Close()
	f.open()
	if _, ok := f.b.Reg.Component(delTile); !ok {
		t.Fatal("premise: no tile")
	}
	if f.dp.Lookup(delTile).State != deployments.RecordActive {
		t.Fatalf("premise: the deployment record is %v", f.dp.Lookup(delTile).State)
	}
	return f
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// open makes the broker, as a boot of the workspace would (again after a
// "crash": close first).
func (f *delFx) open() {
	t := f.t
	reg, err := registry.Open(f.root)
	must(t, err)
	b, err := New(reg, events.NewHub(), false)
	must(t, err)
	st, err := users.Open(filepath.Join(f.root, "data"))
	must(t, err)
	b.Users, b.AllowInsecureVault = st, true
	dp := &deployments.Plane{Root: f.root, OwnerRef: st.Owner}
	must(t, dp.Boot())
	b.DeploymentHooks = DeploymentHooks{ResetDeploymentState: dp.ResetDeploymentState, SetAsideDeploymentState: dp.SetAsideDeploymentState,
		DeploymentLeftovers: dp.DeploymentLeftovers}
	if f.jobs == nil {
		f.jobs = &fakeJobs{root: f.root, jobs: map[string]string{delJobID: delTile, "bbbbbbbb": delTwin}, gone: map[string]bool{}}
	}
	b.SetTileDeleteHooks(TileDeleteHooks{JobsOf: f.jobs.JobsOf, ForgetJobs: f.jobs.Forget, AdoptJobs: f.jobs.Adopt,
		JobFile:           func(id string) string { return "data/agent-jobs/" + id + ".json" },
		ForgetDeployments: dp.ForgetForDelete, ReadmitDeployments: dp.ReadmitAfterDelete, DeploymentPaths: deployments.Paths})
	_ = b.Reg.Rescan()
	f.b, f.st, f.dp = b, st, dp
	t.Cleanup(b.Close)
}

// restart is a crash and a boot: the broker goes, a new one is made and
// settles the open records.
func (f *delFx) restart() {
	f.b.Close()
	f.jobs.mu.Lock()
	f.jobs.gone = map[string]bool{} // in memory: a boot reads the job files again
	for id := range f.jobs.jobs {
		if _, err := os.Lstat(filepath.Join(f.root, "data", "agent-jobs", id+".json")); err != nil {
			f.jobs.gone[id] = true
		}
	}
	f.jobs.mu.Unlock()
	f.open()
	f.b.RecoverTileDeletes()
}

func (f *delFx) exists(rel string) bool {
	_, err := os.Lstat(filepath.Join(f.root, filepath.FromSlash(rel)))
	return err == nil
}

func (f *delFx) read(rel string) string {
	b, _ := os.ReadFile(filepath.Join(f.root, filepath.FromSlash(rel)))
	return string(b)
}

func (f *delFx) admin() auth.Principal { return principalFor(f.t, f.st, "admin") }

// wsNames lists the workspace manifest's rows naming delTile.
func (f *delFx) wsNames(tile string) []string {
	ws := f.b.Reg.Workspace()
	r := wsRowsOf(&ws, tile, true)
	var out []string
	for _, g := range r.Grants {
		out = append(out, "grant "+g.From+"→"+g.Target)
	}
	for _, bd := range r.Bindings {
		out = append(out, "binding "+bd.Consumer+"."+bd.Slot+"→"+bd.Provider)
	}
	if len(r.Instances) > 0 {
		out = append(out, "instances")
	}
	if len(r.Hosts) > 0 {
		out = append(out, "hosts")
	}
	if r.Lifecycle[0] != "" {
		out = append(out, "lifecycle "+r.Lifecycle[0])
	}
	return out
}

func (f *delFx) kvHas(bucket string) bool {
	db, err := f.b.scopeKV(delTile, "main", false)
	if err != nil || db == nil {
		return false
	}
	has := false
	_ = db.View(func(tx *bolt.Tx) error { has = tx.Bucket([]byte(bucket)) != nil; return nil })
	return has
}

func (f *delFx) delete(p auth.Principal, body string) (int, map[string]any) {
	w := call(f.t, f.b.apiTileDelete, p, "POST", "/tiles/delete", body, nil)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func (f *delFx) restore(p auth.Principal, id string) (int, map[string]any) {
	w := call(f.t, f.b.apiTileRestore, p, "POST", "/tiles/deleted/"+id+"/restore", "", map[string]string{"id": id})
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

// assertHeld checks every store of delTile left its place (and nothing of
// its rows or names is left for a new tile there to inherit), and delTwin
// kept all of its own.
func (f *delFx) assertHeld(rec *tiledelete.Record) {
	t := f.t
	t.Helper()
	for rel := range f.planted {
		if f.exists(rel) {
			t.Errorf("still at its place: %s", rel)
		}
		if rec != nil && rel != "data/vault/.backup-keys/"+delKeyID+".json" {
			held := tiledelete.TreeRel(rec.Holds[0], rel)
			if strings.HasPrefix(rel, ".xbin/") {
				held = tiledelete.TreeRel(rec.Holds[len(rec.Holds)-1], rel)
			}
			if got := f.read(held); got != f.planted[rel] && !strings.HasPrefix(rel, delTile+"/") {
				t.Errorf("not held as it was: %s (%q)", held, got)
			}
		}
	}
	for rel, body := range f.twin {
		if f.read(rel) != body {
			t.Errorf("the neighbour lost %s", rel)
		}
	}
	if names := f.wsNames(delTile); len(names) > 0 {
		t.Errorf("rows naming it left in xbin.json: %v", names)
	}
	if e := f.st.TileEntriesOf(delTile); !e.Empty() {
		t.Errorf("people's entries left: %+v", e)
	}
	if f.kvHas("res:" + delTile + "/db") {
		t.Error("its kv bucket is left in data/kv.db")
	}
	if !f.kvHas("res:" + delTwin + "/db") {
		t.Error("the neighbour's kv bucket went")
	}
	if left := f.b.pathLeftovers(delTile, "user:carol", "carol"); len(left) > 0 {
		t.Errorf("leftovers a new tile there would inherit: %v", left)
	}
	if mv, kept := f.b.Reg.RuntimeStoresOf(delTile); len(mv)+len(kept) > 0 {
		t.Errorf("runtime stores left under its names: %v %v", mv, kept)
	}
	if left := f.b.Reg.StoresUnder(delTile); len(left) > 0 {
		t.Errorf("stores under its names: %v", left)
	}
	if f.jobs.JobsOf(delTile) != nil {
		t.Error("its job is still held")
	}
	if f.b.Reg.LifecycleState(delTile) != registry.StateEnabled {
		t.Error("a lifecycle row is left: a new tile there would be born off")
	}
}

// covers D351 — a delete moves every store of the tile into the holding
// area and takes every row naming it out (recorded), its neighbour keeps
// all of its own, the path is free: a new tile there is registered at once
// and inherits nothing (no store, row, name, kv bucket, backup key or
// lifecycle); a restore is refused while the path is taken; once the new
// tile is deleted, the first is restored in place — every store back as it
// was, its rows back (bindings and grants offered, not applied), its names
// claimed, its job and deployment record taken back.
func TestDeleteHoldsEverythingAndRestoreBringsItBack(t *testing.T) {
	f := newDelFx(t)
	alice := principalFor(t, f.st, "alice")
	code, out := f.delete(alice, `{"tile":"`+delTile+`","confirm":"`+delTile+`"}`)
	if code != 200 {
		t.Fatalf("delete: %d %v", code, out)
	}
	id, _ := out["id"].(string)
	rec, err := f.b.tdel().area.Load(id)
	if err != nil || rec.State != tiledelete.Deleted || rec.WipeAt.Sub(rec.Committed) != tiledelete.Hold {
		t.Fatalf("record: %+v %v", rec, err)
	}
	if !slices.Contains(rec.Managers, "alice") || rec.Owner != "user:alice" || rec.Archiver != delTile {
		t.Errorf("record names: managers %v owner %q archiver %q", rec.Managers, rec.Owner, rec.Archiver)
	}
	if len(rec.Unbound.Bindings) != 3 || len(rec.Unbound.Grants) != 4 {
		t.Errorf("unbound: %+v", rec.Unbound)
	}
	f.assertHeld(rec)
	if !f.exists(rec.Holds[0] + "/tree/data/vault/.backup-keys/" + delKeyID + ".json") {
		t.Error("its backup key isn't held")
	}
	if held := f.b.heldBackupKeys(); !held[delKeyID] {
		t.Error("the held key isn't known to the backups listing")
	}
	if _, ok := f.b.Reg.Component(delTile); ok {
		t.Fatal("still registered")
	}

	// the path is free: a new tile there is registered (no name refused,
	// nothing unexplained under its names) and inherits nothing
	nsWrite(t, f.root, map[string]string{delTile + "/index.html": "<html>new</html>"})
	_ = f.b.Reg.Rescan()
	if _, ok := f.b.Reg.Component(delTile); !ok {
		nr, _ := f.b.Reg.NameRefusalOf(delTile)
		t.Fatalf("a new tile there isn't registered: %+v", nr)
	}
	if code, out := f.restore(f.admin(), id); code != 409 || !strings.Contains(fmt.Sprint(out["error"]), "taken") {
		t.Fatalf("restore over a new tile: %d %v", code, out)
	}
	if got, _ := f.b.tdel().area.Load(id); got.State != tiledelete.Deleted {
		t.Fatalf("a refused restore left it %s", got.State)
	}
	// the new tile goes the same way; the first comes back
	code, out = f.delete(f.admin(), `{"tile":"`+delTile+`","confirm":"`+delTile+`"}`)
	if code != 200 {
		t.Fatalf("deleting the new tile: %d %v", code, out)
	}
	code, out = f.restore(alice, id)
	if code != 200 {
		t.Fatalf("restore: %d %v", code, out)
	}
	for rel, body := range f.planted {
		if got := f.read(rel); got != body {
			t.Errorf("not back as it was: %s (%q)", rel, got)
		}
	}
	if _, ok := f.b.Reg.Component(delTile); !ok {
		t.Fatal("not registered again")
	}
	if !f.kvHas("res:" + delTile + "/db") {
		t.Error("its kv bucket isn't back")
	}
	if e := f.st.TileEntriesOf(delTile); e.Owner != "user:alice" || e.Users["bob"] != users.LevelRead {
		t.Errorf("people's entries: %+v", e)
	}
	if ids := f.jobs.JobsOf(delTile); !slices.Equal(ids, []string{delJobID}) {
		t.Errorf("its job: %v", ids)
	}
	if f.dp.Lookup(delTile).State != deployments.RecordActive {
		t.Errorf("its deployment record isn't read again: %v", f.dp.Lookup(delTile).State)
	}
	ws := f.b.Reg.Workspace()
	if ws.IfaceInstances[delTile]["i1"] != "/i1" || len(ws.IngressHosts[delTile]) != 1 {
		t.Error("its own registrations aren't back")
	}
	if len(ws.Bindings[delTile]) != 0 || len(ws.Grants) != 1 {
		t.Errorf("bindings and grants were put back instead of offered: %v %v", ws.Bindings, ws.Grants)
	}
	offer, _ := out["offer"].(map[string]any)
	if bs, _ := offer["bindings"].([]any); len(bs) != 3 {
		t.Errorf("offer: %v", offer)
	}
	if f.exists(tiledelete.Dir + "/" + id) {
		t.Error("the restored record stays")
	}
	if !strings.Contains(f.read(tiledelete.Dir+"/"+tiledelete.LogFile), `"op":"restored"`) {
		t.Error("no log line")
	}
}

// covers D351 — a kill at every journal step, before or after the step's
// act, then a boot: before the commit everything is back where it was and
// the tile stands (its record gone, the rollback said); a kill after the
// commit leaves the record deleted and whole.
func TestDeleteKilledAtEveryStep(t *testing.T) {
	probe := newDelFx(t)
	code, out := probe.delete(probe.admin(), `{"tile":"`+delTile+`","confirm":"`+delTile+`"}`)
	if code != 200 {
		t.Fatalf("premise: %d %v", code, out)
	}
	rec, _ := probe.b.tdel().area.Load(out["id"].(string))
	steps := len(rec.Journal)
	if steps < 30 {
		t.Fatalf("premise: only %d steps", steps)
	}
	for n := 0; n < steps; n++ {
		for _, phase := range []string{"begun", "done"} {
			t.Run(fmt.Sprintf("%d-%s-%s", n, rec.Journal[n].Op, phase), func(t *testing.T) {
				f := newDelFx(t)
				before := wsSnapshot(t, f.root)
				testDeleteCrash = func(m int, ph string) bool { return m == n && ph == phase }
				code, _ := f.delete(f.admin(), `{"tile":"`+delTile+`","confirm":"`+delTile+`"}`)
				testDeleteCrash = nil
				if code != 500 {
					t.Fatalf("killed: %d", code)
				}
				f.restart()
				if _, ok := f.b.Reg.Component(delTile); !ok {
					t.Fatal("the tile doesn't stand after the boot")
				}
				after := wsSnapshot(t, f.root)
				var diff []string
				for _, d := range snapshotDiff(before, after) {
					if !strings.Contains(d, tiledelete.Dir+"/") /* the area and its log stay; records are checked below */ && !strings.Contains(d, "xbin.json") &&
						!strings.Contains(d, "data/cron-jobs.json") && !strings.Contains(d, "data/bus-subscriptions.json") &&
						!strings.Contains(d, "data/backup-schedule.json") && !strings.Contains(d, "data/agent-levels.json") &&
						!strings.Contains(d, "data/partition-limits.json") && !strings.Contains(d, "data/users.json") &&
						!strings.Contains(d, "data/kv.db") && !strings.Contains(d, "data/tile-names.json") {
						diff = append(diff, d)
					}
				}
				if len(diff) > 0 {
					t.Errorf("not as it was:\n  %s", strings.Join(diff, "\n  "))
				}
				for rel, body := range f.planted {
					if f.read(rel) != body {
						t.Errorf("not back: %s", rel)
					}
				}
				if got := f.wsNames(delTile); len(got) != 9 {
					t.Errorf("rows naming it: %v", got)
				}
				if e := f.st.TileEntriesOf(delTile); e.Owner != "user:alice" || e.Users["bob"] == "" {
					t.Errorf("people's entries: %+v", e)
				}
				if !f.kvHas("res:" + delTile + "/db") {
					t.Error("its kv bucket isn't back")
				}
				if f.b.Reg.LifecycleState(delTile) != registry.StateEnabled {
					t.Errorf("left %s", f.b.Reg.LifecycleState(delTile))
				}
				recs, _ := f.b.tdel().area.List()
				if len(recs) != 0 {
					t.Errorf("records left: %d (%s)", len(recs), recs[0].State)
				}
				if alerts := f.b.deleteAlerts(true); len(alerts) != 1 || !strings.Contains(alerts[0].Message, "interrupted and undone") {
					t.Errorf("not said: %+v", alerts)
				}
			})
		}
	}
	// after the commit: the record stands, deleted
	t.Run("after-commit", func(t *testing.T) {
		f := newDelFx(t)
		code, out := f.delete(f.admin(), `{"tile":"`+delTile+`","confirm":"`+delTile+`"}`)
		if code != 200 {
			t.Fatal(code)
		}
		f.restart()
		got, err := f.b.tdel().area.Load(out["id"].(string))
		if err != nil || got.State != tiledelete.Deleted {
			t.Fatalf("%+v %v", got, err)
		}
		f.assertHeld(got)
	})
}

// covers D351 — who may delete: a tile manager in their own session; never
// a tile's backend, frame (the admin console's included), terminal or
// agent session, cron, bus, view-as or the workspace agent; a member who
// isn't its manager is refused; the typed path is required; wiping at once
// is a workspace admin's, with the path typed again.
func TestDeleteWhoMay(t *testing.T) {
	f := newDelFx(t)
	alice, bob := principalFor(t, f.st, "alice"), principalFor(t, f.st, "bob")
	adm := f.admin()
	body := `{"tile":"` + delTile + `","confirm":"` + delTile + `"}`
	for _, c := range []struct {
		name string
		p    auth.Principal
		want int
	}{
		{"a tile's backend", auth.Principal{Component: delTile, Via: "instance"}, 403},
		{"its own frame", auth.Principal{Component: delTile, Via: "frame", UserID: "alice", Gen: "s.x"}, 403},
		{"the admin console's frame under an admin's login", auth.Principal{Component: "tiles/admin", Via: "frame", UserID: "admin", Gen: "s.x"}, 403},
		{"a terminal's token", auth.Principal{Component: delTile, Via: "terminal", UserID: "alice", TermRef: "t1"}, 403},
		{"an agent session's token", auth.Principal{Component: delTile, Via: "terminal", UserID: "alice", TermRef: "a1"}, 403},
		{"cron", auth.Principal{Component: CronPrincipal, Via: "cron"}, 403},
		{"a bus delivery", auth.Principal{Component: delTile, Via: "bus"}, 403},
		{"view-as", auth.Principal{UserID: "alice", User: alice.User, Access: alice.Access, Impersonator: "admin"}, 403},
		{"alice's workspace agent", auth.Principal{UserID: "alice", User: alice.User, Access: alice.Access, Via: "delegate", Agent: "xbin/wsagent"}, 403},
		{"no person", auth.Principal{Via: "cookie"}, 403},
		{"a terminal's token naming no tile", auth.Principal{Via: "terminal", UserID: "alice", User: alice.User, Access: alice.Access}, 403},
		{"an instance credential naming no tile", auth.Principal{Via: "instance", UserID: "admin", User: adm.User, Access: adm.Access}, 403},
		{"bob, who reads it", bob, 403},
	} {
		if code, out := f.delete(c.p, body); code != c.want {
			t.Errorf("%s: %d %v", c.name, code, out)
		}
	}
	if code, out := f.delete(alice, `{"tile":"`+delTile+`","confirm":"apps/other"}`); code != 409 || out["confirm"] != delTile {
		t.Errorf("a wrong confirmation: %d %v", code, out)
	}
	if code, _ := f.delete(alice, `{"tile":"`+delTile+`","confirm":"`+delTile+`","wipe":"now","confirmWipe":"`+delTile+`"}`); code != 403 {
		t.Errorf("a manager's wipe now: %d", code)
	}
	if code, out := f.delete(adm, `{"tile":"`+delTile+`","confirm":"`+delTile+`","wipe":"now"}`); code != 409 || out["confirmWipe"] != delTile {
		t.Errorf("wipe now without the second confirmation: %d %v", code, out)
	}
	if _, ok := f.b.Reg.Component(delTile); !ok {
		t.Fatal("a refused call deleted it")
	}
	code, out := f.delete(adm, `{"tile":"`+delTile+`","confirm":"`+delTile+`","wipe":"now","confirmWipe":"`+delTile+`"}`)
	if code != 200 || out["wipeNow"] != true {
		t.Fatalf("an admin's wipe now: %d %v", code, out)
	}
	rec, _ := f.b.tdel().area.Load(out["id"].(string))
	if rec.WipeNow == nil || !rec.WipeAt.Equal(rec.Committed) {
		t.Errorf("wipe now not recorded due at once: %+v", rec)
	}
	// restore: a recorded manager or an admin; never bob, a frame not the
	// admin console's, or the workspace agent
	for _, c := range []struct {
		name string
		p    auth.Principal
	}{
		{"bob", bob},
		{"a tile's frame", auth.Principal{Component: "apps/y", Via: "frame", UserID: "alice", Gen: "s.x"}},
		{"alice's workspace agent", auth.Principal{UserID: "alice", User: alice.User, Access: alice.Access, Via: "delegate", Agent: "xbin/wsagent"}},
	} {
		if code, _ := f.restore(c.p, rec.ID); code != 403 && code != 404 {
			t.Errorf("restore by %s: %d", c.name, code)
		}
	}
	// a wipe asked at once began in the delete (D352): nothing restores it
	if code, out := f.restore(alice, rec.ID); code != 409 || out["state"] != string(tiledelete.Wiping) {
		t.Errorf("restore by a recorded manager of a tile whose wipe began: %d %v", code, out)
	}
	// a delete without it: the recorded manager restores
	f2 := newDelFx(t)
	code, out = f2.delete(principalFor(t, f2.st, "alice"), `{"tile":"`+delTile+`","confirm":"`+delTile+`"}`)
	if code != 200 {
		t.Fatalf("delete: %d %v", code, out)
	}
	if code, out := f2.restore(principalFor(t, f2.st, "alice"), out["id"].(string)); code != 200 {
		t.Errorf("restore by a recorded manager: %d %v", code, out)
	}
}

// covers D351 — what v1 refuses up front, nothing done: a system
// component, the chrome and essential tiles, a tile holding another, an
// act in flight on it, a store on another filesystem than the holding
// area.
func TestDeleteRefusals(t *testing.T) {
	quickActs(t)
	cutWait = 20 * time.Millisecond // (nothing below lets go)
	f := newDelFx(t)
	adm := f.admin()
	try := func(tile string) (int, string) {
		code, out := f.delete(adm, `{"tile":"`+tile+`","confirm":"`+tile+`"}`)
		return code, fmt.Sprint(out["error"])
	}
	for _, c := range []struct{ tile, why string }{
		{"xbin/wsagent", "system component"}, {"shell", "chrome"}, {"tiles/admin", "essential"}, {"apps/nope", "no such tile"},
	} {
		if code, msg := try(c.tile); code < 400 || !strings.Contains(msg, c.why) {
			t.Errorf("%s: %d %s", c.tile, code, msg)
		}
	}
	nsWrite(t, f.root, map[string]string{delTile + "/inner/index.html": "inner"})
	_ = f.b.Reg.Rescan()
	if code, msg := try(delTile); code != 409 || !strings.Contains(msg, "inner") {
		t.Errorf("a tile holding another: %d %s", code, msg)
	}
	must(t, os.RemoveAll(filepath.Join(f.root, delTile, "inner")))
	_ = f.b.Reg.Rescan()
	before := wsSnapshot(t, f.root)
	release, _ := f.b.claimCreation(delTile)
	if code, msg := try(delTile); code != 409 || !strings.Contains(msg, "under way") {
		t.Errorf("a creation in flight: %d %s", code, msg)
	}
	release()
	end, _ := f.b.beginSwitch(delTile, "is switching")
	if code, msg := try(delTile); code != 409 || !strings.Contains(msg, "switch") {
		t.Errorf("a switch in flight: %d %s", code, msg)
	}
	end()
	unlock := f.b.holdBackups(delTile)
	if code, msg := try(delTile); code != 409 || !strings.Contains(msg, "backup") {
		t.Errorf("a backup in flight that can't be ended: %d %s", code, msg)
	}
	unlock()
	// another filesystem: the device probe answers another device for its log
	testDeviceOf = func(root, rel string) (uint64, bool) {
		if rel == ".xbin/log/"+util.CompKey(delTile)+".log" {
			return 4242, true
		}
		return tiledelete.Device(root, rel)
	}
	if code, msg := try(delTile); code != 409 || !strings.Contains(msg, "another filesystem") {
		t.Errorf("another filesystem: %d %s", code, msg)
	}
	testDeviceOf = nil
	if d := snapshotDiff(before, wsSnapshot(t, f.root)); len(d) > 0 {
		t.Errorf("a refusal changed:\n  %s", strings.Join(d, "\n  "))
	}
	if recs, _ := f.b.tdel().area.List(); len(recs) > 0 {
		t.Error("a refusal left a record")
	}
}

// covers D351 — no mover leaves the workspace: a store of the tile reached
// through a planted link (its log directory pointing outside) refuses the
// delete, which is rolled back, and nothing outside moved.
func TestDeleteNeverFollowsALinkOut(t *testing.T) {
	f := newDelFx(t)
	outside := t.TempDir()
	ck := util.CompKey(delTile)
	nsWrite(t, outside, map[string]string{ck + ".log": "outside", util.CompKey(delTwin) + ".log": "outside too"})
	must(t, os.RemoveAll(filepath.Join(f.root, ".xbin", "log")))
	must(t, os.Symlink(outside, filepath.Join(f.root, ".xbin", "log")))
	code, out := f.delete(f.admin(), `{"tile":"`+delTile+`","confirm":"`+delTile+`"}`)
	if code < 400 {
		t.Fatalf("a link out was moved through: %d %v", code, out)
	}
	if b, _ := os.ReadFile(filepath.Join(outside, ck+".log")); string(b) != "outside" {
		t.Fatal("the file outside moved")
	}
	if _, ok := f.b.Reg.Component(delTile); !ok {
		t.Fatal("the tile doesn't stand")
	}
	for rel, body := range f.planted {
		if strings.HasPrefix(rel, ".xbin/log/") {
			continue
		}
		if f.read(rel) != body {
			t.Errorf("not back: %s", rel)
		}
	}
}

// covers D351 — of restores racing for one record exactly one wins; the
// others are told its state, or that the path is held.
func TestRestoreRaceOneWins(t *testing.T) {
	f := newDelFx(t)
	code, out := f.delete(f.admin(), `{"tile":"`+delTile+`","confirm":"`+delTile+`"}`)
	if code != 200 {
		t.Fatal(code)
	}
	id := out["id"].(string)
	var wg sync.WaitGroup
	var mu sync.Mutex
	codes := map[int]int{}
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			code, _ := f.restore(f.admin(), id)
			mu.Lock()
			codes[code]++
			mu.Unlock()
		}()
	}
	wg.Wait()
	if codes[200] != 1 || codes[200]+codes[409]+codes[404] != 8 {
		t.Fatalf("answers: %v", codes)
	}
	if _, ok := f.b.Reg.Component(delTile); !ok {
		t.Fatal("not restored")
	}
}

// covers D351 — the store registry covers every store xbind names after a
// tile: the registry's name stores, the stores a create moves aside or
// keeps, a scope's data, and the study's inventory (§4). A store added to
// any of those lists without an entry here fails this test.
func TestDeleteStoresCoverEveryStore(t *testing.T) {
	covered := map[string]bool{}
	for _, s := range deleteStores {
		for _, c := range s.covers {
			covered[strings.TrimSuffix(c, "/")] = true
		}
	}
	want := []string{}
	for _, pat := range registry.NameStorePatterns() {
		want = append(want, pat)
	}
	want = append(want, registry.RuntimeStorePatterns()...)
	want = append(want,
		// the study's §4 inventory, beyond the registry's lists
		"data/vault/.deployments/<TK>", "data/vault/.partitions/<TK>", "data/resource-types/<SK>",
		"data/resources-enc/.deployments/<escS>", "data/resources-enc/.partitions/<escS>",
		"data/deployments/<TK>.json", "data/deployments/<TK>", "data/checkpoints/<TK>.git", "data/checkpoints/<TK>.view.git",
		".xbin/deploy/<TK>", "data/partitions/<TK>", ".xbin/partition/<TK>", ".xbin/term-part/<TK>",
		"data/agent-history/<home>/<CK>", "data/agent-history/.partitions/<pk>/<TK>",
		"data/imports/<TK>.json", ".xbin/imports/<TK>.git")
	for _, w := range want {
		w = strings.TrimSuffix(w, "/")
		if !covered[w] && !slices.ContainsFunc(deleteStepStores, func(s string) bool { return strings.HasPrefix(s, w) }) {
			t.Errorf("no delete store covers %s: a new tile at the path would find it — add it to deleteStores", w)
		}
	}
	// every per-tile store a partition switch wipes is one a delete moves
	for _, h := range wipeHooks {
		if !slices.Contains(wipeHookCovered, h.name) {
			t.Errorf("the switch wipes %q, which no delete store names: add it, or say in wipeHookCovered which store holds it", h.name)
		}
	}
	// every path the deployments plane names is moved
	for _, p := range deployments.Paths(delTile) {
		k := strings.ReplaceAll(strings.ReplaceAll(p, util.TileKey(delTile), "<TK>"), "<TK>.view.tmp", "<TK>.view.git")
		k = strings.ReplaceAll(k, "<TK>.view.old", "<TK>.view.git")
		if !covered[k] {
			t.Errorf("the deployments plane names %s, which no delete store covers", p)
		}
	}
}

// covers D351 — the preview says what a delete does without doing it: the
// bindings both ways, the grants, the people, the job, the backup key, the
// archiver warning; nothing changes. The listing shows a record to admins
// and its recorded managers only.
func TestDeletePreviewAndListing(t *testing.T) {
	f := newDelFx(t)
	alice, bob := principalFor(t, f.st, "alice"), principalFor(t, f.st, "bob")
	before := wsSnapshot(t, f.root)
	w := call(t, f.b.apiTileDeletePreview, alice, "GET", "/tiles/delete-preview?tile="+delTile, "", nil)
	var pv DeletePreview
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &pv) != nil {
		t.Fatalf("preview: %d %s", w.Code, w.Body)
	}
	if pv.Refusal != "" || len(pv.Consumers) != 2 || len(pv.Own) != 1 || len(pv.Grants) != 4 || pv.People != 1 || pv.Jobs != 1 ||
		pv.BackupKeys != 1 || pv.Stores < 30 || !slices.ContainsFunc(pv.Warnings, func(s string) bool { return strings.HasPrefix(s, "ARCHIVER") }) {
		t.Errorf("preview: %+v", pv)
	}
	if w := call(t, f.b.apiTileDeletePreview, bob, "GET", "/tiles/delete-preview?tile="+delTile, "", nil); w.Code != 403 {
		t.Errorf("bob's preview: %d", w.Code)
	}
	if d := snapshotDiff(before, wsSnapshot(t, f.root)); len(d) > 0 {
		t.Errorf("a preview changed: %v", d)
	}
	code, out := f.delete(alice, `{"tile":"`+delTile+`","confirm":"`+delTile+`"}`)
	if code != 200 {
		t.Fatal(code)
	}
	list := func(p auth.Principal) int {
		w := call(t, f.b.apiTilesDeleted, p, "GET", "/tiles/deleted", "", nil)
		var l struct{ Deleted []map[string]any }
		_ = json.Unmarshal(w.Body.Bytes(), &l)
		return len(l.Deleted)
	}
	if list(f.admin()) != 1 || list(alice) != 1 || list(bob) != 0 {
		t.Errorf("listing: admin %d alice %d bob %d", list(f.admin()), list(alice), list(bob))
	}
	if w := call(t, f.b.apiTileDeleted, bob, "GET", "/tiles/deleted/x", "", map[string]string{"id": out["id"].(string)}); w.Code != 404 {
		t.Errorf("bob reads the record: %d", w.Code)
	}
}

// covers D351 — the backups listing leaves out the versions a deleted
// tile's held keys sealed, and says how many; a list without any is passed
// through as it came.
func TestHideHeldVersions(t *testing.T) {
	body := []byte(`{"versions":[{"version":"v2","subkey":"bk-held"},{"version":"v1","subkey":"bk-new"},{"version":"v0"}],"x":1}`)
	if got := hideHeldVersions(body, nil); string(got) != string(body) {
		t.Fatal("changed with nothing held")
	}
	if got := hideHeldVersions(body, map[string]bool{"bk-other": true}); string(got) != string(body) {
		t.Fatal("changed with none of its keys held")
	}
	var out struct {
		Versions []map[string]any
		Hidden   int
		X        int
	}
	if err := json.Unmarshal(hideHeldVersions(body, map[string]bool{"bk-held": true}), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Versions) != 2 || out.Hidden != 1 || out.X != 1 || out.Versions[0]["version"] != "v1" {
		t.Fatalf("%+v", out)
	}
}

// covers D351 — POST /restore of a path whose tile was deleted, with no
// tile there since, is refused, naming the record: what is held is newer.
func TestBackupRestoreRefusedWhileHeld(t *testing.T) {
	f := newDelFx(t)
	code, out := f.delete(f.admin(), `{"tile":"`+delTile+`","confirm":"`+delTile+`"}`)
	if code != 200 {
		t.Fatal(code)
	}
	w := call(t, f.b.apiRestore, auth.Principal{Owner: true}, "POST", "/restore", `{"component":"`+delTile+`"}`, nil)
	if w.Code != 409 || !strings.Contains(w.Body.String(), out["id"].(string)) {
		t.Fatalf("restore of a held tile from a backup: %d %s", w.Code, w.Body)
	}
}

// covers D351 — every undo is idempotent: a crash after a rollback undid
// every step but before it wrote one of them down (the acts done twice at
// the next boot) leaves the workspace as it was before the delete.
func TestRollbackUndoesTwice(t *testing.T) {
	f := newDelFx(t)
	before := wsSnapshot(t, f.root)
	probe := newDelFx(t)
	_, out := probe.delete(probe.admin(), `{"tile":"`+delTile+`","confirm":"`+delTile+`"}`)
	rec, _ := probe.b.tdel().area.Load(out["id"].(string))
	last := len(rec.Journal) - 1
	testDeleteCrash = func(n int, ph string) bool { return n == last && ph == "done" }
	code, _ := f.delete(f.admin(), `{"tile":"`+delTile+`","confirm":"`+delTile+`"}`)
	testDeleteCrash = nil
	if code != 500 {
		t.Fatalf("killed: %d", code)
	}
	f.b.Close()
	f.open()
	recs, _ := f.b.tdel().area.List()
	if len(recs) != 1 {
		t.Fatalf("records: %d", len(recs))
	}
	open := recs[0]
	c := &delCtx{b: f.b, area: f.b.tdel().area, rec: open, t: f.b.targetOfRecord(open)}
	for i := len(open.Journal) - 1; i >= 0; i-- {
		if err := c.undo(&open.Journal[i]); err != nil { // the acts, none written down
			t.Fatalf("first undo of %s %s: %v", open.Journal[i].Op, open.Journal[i].From, err)
		}
	}
	c.release()              // what it held in memory went with the crash
	f.b.RecoverTileDeletes() // the boot: every step undone again
	if recs, _ := f.b.tdel().area.List(); len(recs) != 0 {
		t.Fatalf("records left: %+v", recs[0].Error)
	}
	for rel, body := range f.planted {
		if f.read(rel) != body {
			t.Errorf("not back: %s", rel)
		}
	}
	if got := f.wsNames(delTile); len(got) != 9 {
		t.Errorf("rows naming it: %v", got)
	}
	var diff []string
	for _, d := range snapshotDiff(before, wsSnapshot(t, f.root)) {
		if !strings.Contains(d, tiledelete.Dir+"/") && !strings.Contains(d, "xbin.json") && !strings.Contains(d, "data/") {
			diff = append(diff, d)
		}
	}
	if len(diff) > 0 {
		t.Errorf("not as it was:\n  %s", strings.Join(diff, "\n  "))
	}
}

// covers D351 — a restore that finds the place of one of its stores taken
// midway (a file made there by hand since) moves everything it took back
// into the holding area: the record is deleted again, saying why, and
// the file in the way is untouched; once it is gone, the restore works.
func TestRestoreMidwayTakenPutsBack(t *testing.T) {
	f := newDelFx(t)
	code, out := f.delete(f.admin(), `{"tile":"`+delTile+`","confirm":"`+delTile+`"}`)
	if code != 200 {
		t.Fatal(code)
	}
	id := out["id"].(string)
	in := "data/vault/" + util.CompKey(delTile) + ".json"
	nsWrite(t, f.root, map[string]string{in: "made by hand since"})
	code, out = f.restore(f.admin(), id)
	if code != 409 || !strings.Contains(fmt.Sprint(out["error"]), "taken") {
		t.Fatalf("restore over a taken place: %d %v", code, out)
	}
	rec, _ := f.b.tdel().area.Load(id)
	if rec.State != tiledelete.Deleted || rec.Restore == nil || !strings.Contains(rec.Restore.Error, "taken") {
		t.Fatalf("record after the failed restore: %s %+v", rec.State, rec.Restore)
	}
	if f.read(in) != "made by hand since" {
		t.Fatal("the file in the way was touched")
	}
	for _, s := range rec.Journal {
		if s.Undone {
			t.Errorf("a step left undone: %s %s", s.Op, s.From)
		}
	}
	must(t, os.Remove(filepath.Join(f.root, filepath.FromSlash(in))))
	f.assertHeld(nil) // everything the failed restore took is back in the area
	if code, out := f.restore(f.admin(), id); code != 200 {
		t.Fatalf("restore once the place is free: %d %v", code, out)
	}
	for rel, body := range f.planted {
		if f.read(rel) != body {
			t.Errorf("not back: %s", rel)
		}
	}
}
