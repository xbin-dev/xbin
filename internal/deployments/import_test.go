package deployments

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/checkpoint"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/util"
)

var calStatic = map[string]string{
	"xbin.json":  `{"title":"Calendar","uses":[{"target":"apps/site","role":"reader"}],"expose":{"roles":{"reader":"reads events"}}}`,
	"index.html": "<h1>v1</h1>\n",
}

// covers D288 — an imported static tile, end to end over the real store: an
// empty directory becomes a tile whose main is pinned to the checkpoint of
// the stage's commit and never the live reload target; its record says what
// it runs; the registry composes it from the import with no error text and
// the import's uses and roles; its first deploy is in the log as how import,
// feed import; the directory stays empty; and the event says so.
func TestCreateImport(t *testing.T) {
	f := newImportFx(t, false)
	c := f.create(calTile, calStatic)

	rec := f.rec(calTile)
	im := rec.Import
	if im == nil || rec.Primary != "main" || rec.LiveReload != "" || rec.ProtectedPrimary || rec.Deployments["main"].Checkpoint == nil {
		t.Fatalf("record: %+v", rec)
	}
	if im.Spec != calSpec || im.Follow != (gitsrc.Follow{Kind: gitsrc.FollowBranch, Name: "main"}) || im.Current.Commit != c.Import.Current.Commit ||
		im.Current.By != "user:ana" || im.Current.At == "" || im.Current.Subject != "Fix the week view" || im.Hold != nil || im.Seeded != nil {
		t.Errorf("import: %+v", im)
	}
	if got := f.served(calTile, "index.html"); got != "<h1>v1</h1>\n" {
		t.Errorf("main serves %q", got)
	}
	comp, ok := f.reg.Component(calTile)
	if !ok {
		t.Fatal("the imported tile isn't registered")
	}
	if !comp.Imported || !comp.Unfilled || !comp.Kept || comp.ManifestErr != "" || !comp.HasIndex {
		t.Errorf("component: imported %v unfilled %v kept %v index %v, error %q", comp.Imported, comp.Unfilled, comp.Kept, comp.HasIndex, comp.ManifestErr)
	}
	if !reflect.DeepEqual(comp.Manifest.Uses, []registry.Use{{Target: "apps/site", Role: "reader"}}) || comp.Manifest.Title != "Calendar" ||
		!reflect.DeepEqual(offered(comp), map[string]string{"reader": "reads events"}) {
		t.Errorf("composed from the import: uses %v title %q roles %v", comp.Manifest.Uses, comp.Manifest.Title, offered(comp))
	}
	if ents, err := os.ReadDir(comp.Dir); err != nil || len(ents) != 0 {
		t.Errorf("the tile's directory holds %v (%v), want nothing", ents, err)
	}
	log := importLog(f, calTile)
	if len(log) != 1 || log[0].How != checkpoint.HowImport || log[0].Feed != checkpoint.FeedImport || log[0].By != "user:ana" ||
		log[0].Result != checkpoint.LogOK || log[0].Checkpoint != f.mainTree(calTile) || log[0].ID != c.Deploy {
		t.Errorf("deploy log: %+v", log)
	}
	if cp, err := f.p.Checkpoint(context.Background(), calTile, f.mainTree(calTile)); err != nil || cp.Feed != checkpoint.FeedImport ||
		cp.Import == nil || cp.Import.Source != calSpec || cp.Import.Commit != im.Current.Commit || c.Checkpoint != cp.ID {
		t.Errorf("the checkpoint's facts: %+v (%v), id %s", cp, err, c.Checkpoint)
	}
	if its := f.p.Imports(); len(its) != 1 || its[0].Tile != calTile || its[0].Seq != rec.Seq {
		t.Errorf("Imports() = %+v", its)
	}
	if b, ok := f.p.ImportSummary(calTile); !ok || b.Spec != calSpec || b.Version != im.Current.Commit[:7] || b.Held {
		t.Errorf("ImportSummary = %+v %v", b, ok)
	}
	if _, ok := f.p.WorkTreeDrift(calTile); ok {
		t.Error("drift is counted against a work tree that was never filled")
	}
	var ops []string
	for _, e := range f.evs.take() {
		if e.Type == "imports" && e.Component == calTile {
			b, _ := json.Marshal(e.Data)
			var d struct{ Op string }
			_ = json.Unmarshal(b, &d)
			ops = append(ops, d.Op)
		}
	}
	if !reflect.DeepEqual(ops, []string{"imported", "imported"}) { // the full form and the reader form
		t.Errorf("imports events: %v", ops)
	}

	// xbind restarts: the record is read back, the tile is served as before.
	f.bootReal()
	if got := f.served(calTile, "index.html"); got != "<h1>v1</h1>\n" {
		t.Errorf("after a restart main serves %q", got)
	}
	if it, ok := f.p.ImportOf(calTile); !ok || it.Import.Current.Commit != im.Current.Commit {
		t.Errorf("after a restart ImportOf = %+v %v", it, ok)
	}
}

// covers D288 D119h — a tile with a backend: refused on a host without
// isolation, from the checkpoint's own manifest (no registry component
// exists to ask), with the sentence people read and nothing left behind;
// imported on an isolated one, its backend built and started from the
// checkpoint by the first deploy. A folder import takes that folder alone.
func TestCreateImportBackendAndFolder(t *testing.T) {
	goTile := map[string]string{"xbin.json": `{"runtime":"go"}`, "main.go": "package main\n", "go.mod": "module cal\n"}

	t.Run("a backend without isolation", func(t *testing.T) {
		f := newImportFx(t, false)
		f.mkTile(calTile)
		fetched, st := f.fetch(calTile, goTile, "")
		before := wsFiles(t, f.root)
		_, err := f.p.CreateImport(context.Background(), NewImport{Tile: calTile, Source: impSource(""), Fetched: fetched, Stage: st, By: "user:ana"})
		var e *Error
		if !errors.As(err, &e) || e.Status != http.StatusConflict || e.Kind != KindPolicy || e.Msg != ImportIsolationMsg {
			t.Fatalf("err = %v, want the isolation refusal", err)
		}
		if after := wsFiles(t, f.root); !reflect.DeepEqual(after, before) {
			t.Errorf("the refusal left something behind:\n%v\nwas\n%v", after, before)
		}
		if f.rec(calTile) != nil {
			t.Error("a record was left")
		}
		if _, ok := f.reg.Component(calTile); ok {
			t.Error("the directory is registered as a tile")
		}
	})

	t.Run("a backend under isolation", func(t *testing.T) {
		f := newImportFx(t, true)
		c := f.create(calTile, goTile)
		if deploys, _ := f.run.counts(); deploys != 1 || f.run.deploys[0] != calTile+"/main@"+f.mainTree(calTile) {
			t.Errorf("the runner deployed %v, want main at the import's checkpoint", f.run.deploys)
		}
		comp, _ := f.reg.Component(calTile)
		if comp == nil || !comp.HasBackend() || comp.ManifestErr != "" {
			t.Errorf("component %+v", comp)
		}
		if e := f.wait(calTile, c.Deploy); e.Result != resultOK || e.How != checkpoint.HowImport {
			t.Errorf("first deploy: %+v", e)
		}
		if code, err := f.p.CodeFor(calTile, "main"); err != nil || code.Tree != f.mainTree(calTile) {
			t.Errorf("CodeFor main = %+v, %v: every restart runs the checkpoint", code, err)
		}
	})

	t.Run("a failed first build leaves main marked failed, never unpinned", func(t *testing.T) {
		f := newImportFx(t, true)
		f.run.set(func(r *fakeRunner) { r.fail = errors.New("go build: exit status 1") })
		f.mkTile(calTile)
		fetched, st := f.fetch(calTile, goTile, "")
		c, err := f.p.CreateImport(context.Background(), NewImport{Tile: calTile, Source: impSource(""), Fetched: fetched, Stage: st, By: "user:ana"})
		if err != nil {
			t.Fatal(err)
		}
		c.Start()
		if e := f.wait(calTile, c.Deploy); e.Result != resultFailed {
			t.Fatalf("first deploy: %+v", e)
		}
		if d := f.rec(calTile).Deployments["main"]; d.Checkpoint == nil || *d.Checkpoint != fetched.Tree || d.State != "failed" {
			t.Errorf("main after the failed build: %+v", d)
		}
	})

	t.Run("a folder", func(t *testing.T) {
		f := newImportFx(t, false)
		f.mkTile(calTile)
		fetched, st := f.fetch(calTile, map[string]string{"README.md": "a monorepo\n", "tiles/calendar/index.html": "<h1>cal</h1>\n",
			"tiles/mail/xbin.json": `{"runtime":"go"}`}, "tiles/calendar")
		c, err := f.p.CreateImport(context.Background(), NewImport{Tile: calTile, Source: impSource("tiles/calendar"), Fetched: fetched, Stage: st, By: "user:ana"})
		if err != nil {
			t.Fatal(err)
		}
		c.Start()
		f.wait(calTile, c.Deploy)
		if got := f.served(calTile, "index.html"); got != "<h1>cal</h1>\n" {
			t.Errorf("main serves %q", got)
		}
		root, _, _ := f.p.CodeRoot(mustComp(t, f, calTile), "")
		if ents, _ := os.ReadDir(root); len(ents) != 1 {
			t.Errorf("the checkpoint holds %v, want the folder's one file", ents)
		}
		if f.rec(calTile).Import.Folder != "tiles/calendar" {
			t.Errorf("import: %+v", f.rec(calTile).Import)
		}
	})
}

func mustComp(t *testing.T, f *opsFx, tile string) *registry.Component {
	t.Helper()
	c, ok := f.reg.Component(tile)
	if !ok {
		t.Fatalf("%s isn't registered", tile)
	}
	return c
}

// covers D288 — every refusal of a creation leaves nothing behind: no
// record, no store, no materialized tree, no registered tile. And Undo,
// which the broker calls when its own later check refuses, removes all of an
// import that was created.
func TestCreateImportRefusalsLeaveNothing(t *testing.T) {
	type tc struct {
		name   string
		files  map[string]string
		edit   func(f *opsFx, n *NewImport)
		status int
		part   string
	}
	cases := []tc{
		{name: "not a tile", files: map[string]string{"README.md": "no tile here\n"}, status: http.StatusBadRequest, part: "isn't a tile: it has no xbin.json or index.html"},
		{name: "a manifest that doesn't parse", files: map[string]string{"xbin.json": `{"runtime":`, "index.html": "x"}, status: http.StatusBadRequest, part: "xbin.json doesn't parse"},
		{name: "an update mode this xbind doesn't know", files: calStatic, edit: func(f *opsFx, n *NewImport) { n.Policy.Mode = "sometimes" },
			status: http.StatusBadRequest, part: "update mode"},
		{name: "a wait that is no duration", files: calStatic, edit: func(f *opsFx, n *NewImport) { n.Policy.Wait = "a day" }, status: http.StatusBadRequest, part: "duration"},
		{name: "tile deployments switched off", files: calStatic, edit: func(f *opsFx, n *NewImport) { f.p.OptInClosed = true }, status: http.StatusConflict, part: "--tile-deployments=off"},
		{name: "a tree over the caps", files: map[string]string{"index.html": "x", "a/b/c/d/e/f/g/h/i/j.txt": "deep"}, status: http.StatusConflict, part: "refused",
			edit: func(f *opsFx, n *NewImport) {
				s := checkpoint.New(f.root)
				s.Caps.Depth = 3
				f.p.cps = storeAdapter{s}
			}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newImportFx(t, false)
			f.mkTile(calTile)
			fetched, st := f.fetch(calTile, c.files, "")
			n := NewImport{Tile: calTile, Source: impSource(""), Fetched: fetched, Stage: st, By: "user:ana"}
			if c.edit != nil {
				c.edit(f, &n)
			}
			before := wsFiles(t, f.root)
			_, err := f.p.CreateImport(context.Background(), n)
			if code, msg := errStatus(err); code != c.status || !strings.Contains(msg, c.part) {
				t.Fatalf("err = %d %q, want %d …%s…", code, msg, c.status, c.part)
			}
			if after := wsFiles(t, f.root); !reflect.DeepEqual(after, before) {
				t.Errorf("the refusal left something behind:\n%v\nwas\n%v", after, before)
			}
			if _, ok := f.reg.Component(calTile); ok || f.rec(calTile) != nil {
				t.Error("a tile or a record was left")
			}
		})
	}

	t.Run("undo", func(t *testing.T) {
		f := newImportFx(t, false)
		f.mkTile(calTile)
		fetched, st := f.fetch(calTile, calStatic, "")
		before := wsFiles(t, f.root)
		c, err := f.p.CreateImport(context.Background(), NewImport{Tile: calTile, Source: impSource(""), Fetched: fetched, Stage: st, By: "user:ana"})
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := f.reg.Component(calTile); !ok {
			t.Fatal("premise: the tile is registered before its start")
		}
		c.Undo()
		c.Start() // nothing, once undone
		if after := wsFiles(t, f.root); !reflect.DeepEqual(after, before) {
			t.Errorf("undo left something behind:\n%v\nwas\n%v", after, before)
		}
		if _, ok := f.reg.Component(calTile); ok || f.rec(calTile) != nil || len(f.p.Imports()) != 0 {
			t.Error("undo left a tile, a record or an import")
		}
	})

	t.Run("a path that has a record", func(t *testing.T) {
		f := newImportFx(t, false)
		f.create(calTile, calStatic)
		fetched, st := f.fetch(calTile, map[string]string{"index.html": "<h1>again</h1>"}, "")
		_, err := f.p.CreateImport(context.Background(), NewImport{Tile: calTile, Source: impSource(""), Fetched: fetched, Stage: st, By: "user:ana"})
		if code, _ := errStatus(err); code != http.StatusConflict {
			t.Fatalf("err = %v, want a 409", err)
		}
		if got := f.served(calTile, "index.html"); got != "<h1>v1</h1>\n" {
			t.Errorf("the refused second import changed what main serves: %q", got)
		}
	})
}

// covers D288 — an update through InstallImport. It deploys the new
// version to main (how import, by xbind) and moves `current` with the swap;
// a hold is set or cleared in the same commit; a commit that leaves the
// tile's files as they are moves `current` with a deploy that builds
// nothing, logged as every install is (D289); and a failed
// build leaves main, and the import, exactly as they were.
func TestInstallImport(t *testing.T) {
	ctx := context.Background()
	t.Run("ok, hold and same tree", func(t *testing.T) {
		f := newImportFx(t, false)
		f.create(calTile, calStatic)
		v1 := f.rec(calTile).Import.Current
		seq := f.rec(calTile).Seq

		v2, id, err := f.install(calTile, map[string]string{"index.html": "<h1>v2</h1>\n"}, ImportInstall{})
		if err != nil || id == 0 {
			t.Fatalf("install: %d, %v", id, err)
		}
		if ok, text, err := f.p.WaitImport(ctx, calTile, id); !ok || text != "" || err != nil {
			t.Fatalf("WaitImport = %v %q %v", ok, text, err)
		}
		im := f.rec(calTile).Import
		if im.Current.Commit != v2.Commit || im.Current.By != "xbind" || im.Current.Commit == v1.Commit || f.mainTree(calTile) != v2.Tree {
			t.Errorf("after the update: %+v, main %s", im.Current, f.mainTree(calTile))
		}
		if f.rec(calTile).Seq <= seq {
			t.Error("the swap didn't move the record's seq")
		}
		if got := f.served(calTile, "index.html"); got != "<h1>v2</h1>\n" {
			t.Errorf("main serves %q", got)
		}
		log := importLog(f, calTile)
		if len(log) != 2 || log[0].How != checkpoint.HowImport || log[0].By != "xbind" || log[0].Via != "xbind" || log[0].Feed != checkpoint.FeedImport ||
			log[0].Checkpoint != v2.Tree || log[0].Previous == "" {
			t.Errorf("deploy log: %+v", log)
		}

		// a roll back holds where it lands
		v3, _, err := f.install(calTile, map[string]string{"index.html": "<h1>v1</h1>\n"}, ImportInstall{By: "user:ana", Reviewed: true,
			Hold: &ImportHold{Why: "rolled back"}})
		if err != nil {
			t.Fatal(err)
		}
		if h := f.rec(calTile).Import.Hold; h == nil || h.Commit != v3.Commit || h.By != "user:ana" || h.Why != "rolled back" || h.At == "" {
			t.Errorf("hold: %+v", h)
		}
		if b, _ := f.p.ImportSummary(calTile); !b.Held {
			t.Error("the summary doesn't say held")
		}

		// a commit that changes nothing of the tile: a deploy that has
		// committed when the install answers, current moves, Update now
		// clears the hold, and its log entry names the commit (D289)
		deploys := len(importLog(f, calTile))
		v4, id, err := f.install(calTile, nil, ImportInstall{By: "user:ana", Reviewed: true, ClearHold: true})
		if err != nil || id == 0 || v4.Tree != v3.Tree || v4.Commit == v3.Commit {
			t.Fatalf("the same tree at a new commit: deploy %d, %v", id, err)
		}
		if ok, _, err := f.p.WaitImport(ctx, calTile, id); !ok || err != nil {
			t.Errorf("WaitImport = %v, %v", ok, err)
		}
		im = f.rec(calTile).Import
		log = importLog(f, calTile)
		if im.Current.Commit != v4.Commit || im.Hold != nil || len(log) != deploys+1 {
			t.Fatalf("after it: current %s hold %+v, %d log entries (were %d)", im.Current.Commit, im.Hold, len(log), deploys)
		}
		if e := log[0]; e.ID != id || e.How != checkpoint.HowImport || e.Result != checkpoint.LogOK || e.By != "user:ana" ||
			e.Checkpoint != v3.Tree || e.Previous != v3.Tree || e.Ran == nil || e.Ran.Commit != v4.Commit || e.Ran.Source != calSpec {
			t.Errorf("its deploy-log entry: %+v ran %+v", e, e.Ran)
		}
	})

	t.Run("a failed build leaves main as it was", func(t *testing.T) {
		f := newImportFx(t, true)
		goTile := map[string]string{"xbin.json": `{"runtime":"go"}`, "main.go": "package main\n"}
		f.create(calTile, goTile)
		was, tree := f.rec(calTile).Import.Current, f.mainTree(calTile)
		f.run.set(func(r *fakeRunner) { r.fail = errors.New("go build: exit status 1") })
		_, id, err := f.install(calTile, map[string]string{"main.go": "package main\n\nfunc broken(\n"}, ImportInstall{})
		if err != nil || id == 0 {
			t.Fatalf("install: %d, %v", id, err)
		}
		ok, text, err := f.p.WaitImport(ctx, calTile, id)
		if ok || err != nil || !strings.Contains(text, "go build") {
			t.Fatalf("WaitImport = %v %q %v, want the build's failure", ok, text, err)
		}
		rec := f.rec(calTile)
		if rec.Import.Current != was || f.mainTree(calTile) != tree || rec.Deployments["main"].State != "" {
			t.Errorf("after the failed update: current %+v (was %+v), main %s state %q", rec.Import.Current, was, f.mainTree(calTile), rec.Deployments["main"].State)
		}
		if code, _ := f.p.CodeFor(calTile, "main"); code.Tree != tree {
			t.Errorf("a restart would run %s, want the version before (%s)", code.Tree, tree)
		}
		if log := importLog(f, calTile); log[0].Result != checkpoint.LogFailed || log[0].How != checkpoint.HowImport {
			t.Errorf("deploy log: %+v", log[0])
		}
	})

	t.Run("a person's install is theirs to make", func(t *testing.T) {
		f := newImportFx(t, false)
		f.create(calTile, calStatic)
		fetched, st := f.fetch(calTile, map[string]string{"index.html": "<h1>v2</h1>\n"}, "")
		writer := userP("wanda", calTile, "terminal") // terminal level, and no manager
		_, err := f.p.InstallImport(ctx, calTile, fetched, st, ImportInstall{By: "user:wanda", Reviewed: true, Principal: &writer})
		if code, _ := errStatus(err); code != http.StatusForbidden {
			t.Fatalf("a non-manager's install: %v, want a 403", err)
		}
		if id, err := f.p.InstallImport(ctx, calTile, fetched, st, ImportInstall{By: "owner", Reviewed: true, Principal: &ownerP}); err != nil || id == 0 {
			t.Fatalf("the owner's install: %d, %v", id, err)
		}
	})

	t.Run("not an imported tile, and the switch", func(t *testing.T) {
		f := newImportFx(t, false)
		f.create(calTile, calStatic)
		fetched, st := f.fetch(calTile, map[string]string{"index.html": "<h1>v2</h1>\n"}, "")
		if _, err := f.p.InstallImport(ctx, opSite, fetched, st, ImportInstall{}); errStatusOf(err) != http.StatusNotFound {
			t.Errorf("installing on a tile that isn't imported: %v, want a 404", err)
		}
		f.p.OptInClosed = true
		if _, err := f.p.InstallImport(ctx, calTile, fetched, st, ImportInstall{}); errStatusOf(err) != http.StatusConflict {
			t.Errorf("installing with tile deployments off: %v, want a 409", err)
		}
	})
}

// covers D288 — a version a person must decide on is answered as an
// *ImportReview and nothing is installed: it would switch the partition
// mode, it isn't a tile any more, its manifest doesn't parse, or it uses
// what exists nowhere in the workspace. A person who decided (Reviewed)
// gets it installed, except the manifest that can't start, which nobody
// can. A new use that is merely not granted stops nothing.
func TestInstallImportReview(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name     string
		files    map[string]string
		why      string
		reviewed int // the status a reviewed install answers; 0: installed
	}{
		{"another partition mode", map[string]string{"xbin.json": `{"partition":["user"]}`}, "asks for another partition mode", 0},
		{"an invalid partition mode", map[string]string{"xbin.json": `{"partition":["global"]}`}, "asks for a partition mode that isn't valid", 0},
		{"a manifest that doesn't parse", map[string]string{"xbin.json": `{"title":`}, "has an xbin.json that doesn't parse", http.StatusConflict},
		{"uses that exist nowhere", map[string]string{"xbin.json": `{"uses":[{"target":"apps/gone","role":"reader"}]}`},
			"uses what doesn't exist in this workspace: apps/gone", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newImportFx(t, false)
			f.p.MissingUses = func(tile string, uses []registry.Use, _ *registry.ScopeManifest) []string {
				var out []string
				for _, u := range uses {
					if _, ok := f.reg.Component(u.Target); !ok {
						out = append(out, u.Target)
					}
				}
				return out
			}
			f.create(calTile, calStatic)
			was, tree := f.rec(calTile).Import.Current, f.mainTree(calTile)
			fetched, st := f.fetch(calTile, c.files, "")
			_, err := f.p.InstallImport(ctx, calTile, fetched, st, ImportInstall{})
			var rv *ImportReview
			if !errors.As(err, &rv) || rv.Why != c.why {
				t.Fatalf("err = %v, want the review %q", err, c.why)
			}
			if f.rec(calTile).Import.Current != was || f.mainTree(calTile) != tree {
				t.Error("a version waiting for a person changed main")
			}
			id, err := f.p.InstallImport(ctx, calTile, fetched, st, ImportInstall{By: "user:ana", Reviewed: true})
			if code, _ := errStatus(err); code != c.reviewed {
				t.Fatalf("reviewed: %v, want status %d", err, c.reviewed)
			}
			if c.reviewed == 0 {
				f.wait(calTile, id)
				if f.rec(calTile).Import.Current.Commit != fetched.Commit {
					t.Error("a reviewed install didn't move current")
				}
			} else if f.mainTree(calTile) != tree {
				t.Error("a version that can't start moved main")
			}
		})
	}

	t.Run("no longer a tile", func(t *testing.T) {
		f := newImportFx(t, false)
		f.mkTile(calTile)
		fetched, st := f.fetch(calTile, map[string]string{"web/index.html": "<h1>v1</h1>\n", "web/app.js": "x"}, "web")
		c, err := f.p.CreateImport(ctx, NewImport{Tile: calTile, Source: impSource("web"), Fetched: fetched, Stage: st, By: "user:ana"})
		if err != nil {
			t.Fatal(err)
		}
		c.Start()
		f.wait(calTile, c.Deploy)
		up := filepath.Join(filepath.Dir(f.root), "upstream-"+util.TileKey(calTile))
		if err := os.Remove(filepath.Join(up, "web", "index.html")); err != nil {
			t.Fatal(err)
		}
		next, st := f.fetch(calTile, nil, "web")
		_, err = f.p.InstallImport(ctx, calTile, next, st, ImportInstall{})
		var rv *ImportReview
		if !errors.As(err, &rv) || rv.Why != "isn't a tile any more: it has no xbin.json or index.html" {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("a use that is only not granted yet", func(t *testing.T) {
		f := newImportFx(t, false)
		f.p.MissingUses = func(string, []registry.Use, *registry.ScopeManifest) []string { return nil }
		f.create(calTile, calStatic)
		_, id, err := f.install(calTile, map[string]string{"xbin.json": `{"uses":[{"target":"apps/site","role":"writer"}]}`}, ImportInstall{})
		if err != nil || id == 0 {
			t.Fatalf("install: %d, %v", id, err)
		}
		comp := mustComp(t, f, calTile)
		if !reflect.DeepEqual(comp.Manifest.Uses, []registry.Use{{Target: "apps/site", Role: "writer"}}) {
			t.Errorf("uses after the update: %v, want the new version's (filed as a pending grant)", comp.Manifest.Uses)
		}
	})

	t.Run("a backend where nothing runs isolated", func(t *testing.T) {
		f := newImportFx(t, false)
		f.create(calTile, calStatic)
		fetched, st := f.fetch(calTile, map[string]string{"xbin.json": `{"runtime":"go"}`, "main.go": "package main\n"}, "")
		for _, reviewed := range []bool{false, true} {
			_, err := f.p.InstallImport(ctx, calTile, fetched, st, ImportInstall{Reviewed: reviewed})
			if code, msg := errStatus(err); code != http.StatusConflict || !strings.Contains(msg, "doesn't run tiles isolated") {
				t.Errorf("reviewed %v: %v, want the 409", reviewed, err)
			}
		}
	})
}

// covers D288 — the lock through the dispatcher, on a real imported tile:
// every request that would put other code on main or move the primary is a
// 409 "imported" for the owner token; a restart, a deployment added from
// the primary's code, and its own operations go through; and nothing is fed
// from the work tree while it was never filled.
func TestImportLockedTile(t *testing.T) {
	f := newImportFx(t, false)
	f.create(calTile, calStatic)
	tree := f.mainTree(calTile)
	cp := "c:" + tree[:12]
	seq := f.rec(calTile).Seq
	on := true
	off := false
	refused := map[string]struct {
		op  Op
		req any
	}{
		"deploy a checkpoint":     {OpDeploy, &DeployRequest{Tile: calTile, Checkpoint: cp, Seq: &seq}},
		"deploy the work tree":    {OpDeploy, &DeployRequest{Tile: calTile}},
		"roll back":               {OpRollback, &RollbackRequest{Tile: calTile}},
		"reload now":              {OpReloadNow, &ReloadNowRequest{Tile: calTile}},
		"resume live reload":      {OpResume, &ResumeRequest{Tile: calTile}},
		"resume onto main":        {OpResume, &ResumeRequest{Tile: calTile, Deployment: "main"}},
		"pause":                   {OpPause, &PauseRequest{Tile: calTile}},
		"protect":                 {OpProtect, &ProtectRequest{Tile: calTile, On: &on}},
		"unprotect":               {OpProtect, &ProtectRequest{Tile: calTile, On: &off}},
		"a dry run of a deploy":   {OpDeploy, &DeployRequest{Tile: calTile, Checkpoint: cp, DryRun: true}},
		"deploy, qualified by +":  {OpDeploy, &DeployRequest{Tile: calTile + "+main", Checkpoint: cp}},
		"promote onto main (dry)": {OpPromote, &PromoteRequest{Tile: calTile, From: "staging", To: "main", DryRun: true}},
	}
	check := func(name string, op Op, req any) {
		t.Helper()
		_, err := f.do(ownerP, op, req)
		var e *Error
		if !errors.As(err, &e) || e.Status != http.StatusConflict || e.Refusal != RefusalImported || e.Msg != ImportedMsg(calTile, calSpec) {
			t.Errorf("%s: %v, want the lock's 409", name, err)
		}
	}
	for name, r := range refused {
		check(name, r.op, r.req)
	}
	if f.mainTree(calTile) != tree || f.rec(calTile).Seq != seq {
		t.Fatal("a refused request changed the record")
	}

	// stays allowed: a restart, and a deployment of its own from the primary
	if _, err := f.do(ownerP, OpDeploy, &DeployRequest{Tile: calTile, Restart: true}); err != nil {
		t.Errorf("restart: %v", err)
	}
	f.drained(calTile)
	if _, err := f.do(ownerP, OpAdd, &AddRequest{Tile: calTile, Deployment: "staging", From: FromPrimary}); err != nil {
		t.Fatalf("adding a deployment from the primary's code: %v", err)
	}
	f.drained(calTile)
	if d := f.rec(calTile).Deployments["staging"]; d == nil || d.Checkpoint == nil || *d.Checkpoint != tree {
		t.Fatalf("staging: %+v", d)
	}
	if _, err := f.do(ownerP, OpDeploy, &DeployRequest{Tile: calTile, Deployment: "staging", Checkpoint: cp}); err != nil {
		t.Errorf("deploying onto a non-primary deployment: %v", err)
	}
	f.drained(calTile)
	// … and with it: promoting onto main, attaching live reload to main,
	// making it the primary
	check("promote onto main", OpPromote, &PromoteRequest{Tile: calTile, From: "staging", To: "main"})
	check("attach to main", OpAttach, &AttachRequest{Tile: calTile, Deployment: "main"})
	check("reassign the primary", OpPrimary, &PrimaryRequest{Tile: calTile, Deployment: "staging", Confirm: ConfirmDataStays})

	// nothing follows, or is captured from, a work tree that was never filled
	// (an add that reads it fills it first: import_seed_test.go)
	for name, r := range map[string]struct {
		op  Op
		req any
	}{
		"resume onto a non-primary":  {OpResume, &ResumeRequest{Tile: calTile, Deployment: "staging"}},
		"deploy the work tree to it": {OpDeploy, &DeployRequest{Tile: calTile, Deployment: "staging"}},
	} {
		_, err := f.do(ownerP, r.op, r.req)
		var e *Error
		if !errors.As(err, &e) || e.Status != http.StatusConflict || e.Kind != KindState || !strings.Contains(e.Msg, "has no files of its own yet") {
			t.Errorf("%s: %v, want the 409 of a work tree never filled", name, err)
		}
	}
	if f.rec(calTile).LiveReload != "" || f.rec(calTile).Deployments["dev"] != nil {
		t.Errorf("a refused request changed the record: %+v", f.rec(calTile))
	}
	if _, err := f.do(ownerP, OpRemove, &RemoveRequest{Tile: calTile, Deployment: "staging", Confirm: ConfirmErase}); err != nil {
		t.Errorf("removing a non-primary deployment: %v", err)
	}
}

// covers D288 — SetImport: an import's policy, what it follows and a
// hold change under the record's compare-and-set, so an operation that
// reviewed the record before the change is refused and retried; it can't
// move the source, the version or the seeding, and takes only what this
// xbind understands.
func TestSetImport(t *testing.T) {
	ctx := context.Background()
	f := newImportFx(t, false)
	f.create(calTile, calStatic)
	if _, err := f.do(ownerP, OpAdd, &AddRequest{Tile: calTile, Deployment: "staging", From: FromPrimary}); err != nil {
		t.Fatalf("adding a deployment from the primary's code: %v", err)
	}
	f.drained(calTile)
	cur := f.rec(calTile).Import.Current
	reviewed := f.rec(calTile).Seq // a person opens the dialog here

	it, err := f.p.SetImport(ctx, calTile, "user:ana", func(im *ImportRecord) error {
		im.Policy = ImportPolicy{Mode: ImportNotify, Wait: "24h"}
		im.Follow = gitsrc.Follow{Kind: gitsrc.FollowTags}
		im.Hold = &ImportHold{Commit: cur.Commit, By: "user:ana", At: "2026-12-07T09:30:00Z", Why: "waiting for the audit"}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	im := f.rec(calTile).Import
	if it.Seq != reviewed+1 || im.Policy != (ImportPolicy{Mode: ImportNotify, Wait: "24h"}) || im.Follow.Kind != gitsrc.FollowTags ||
		im.Hold == nil || im.Hold.Why != "waiting for the audit" || im.Current != cur || !reflect.DeepEqual(it.Import, *im) {
		t.Fatalf("after SetImport: seq %d (was %d), %+v", it.Seq, reviewed, im)
	}

	// the operation that reviewed seq before the change: 409, nothing moved
	_, err = f.do(ownerP, OpRemove, &RemoveRequest{Tile: calTile, Deployment: "staging", Confirm: ConfirmErase, Seq: &reviewed})
	if code, msg := errStatus(err); code != http.StatusConflict || !strings.Contains(msg, "changed") {
		t.Fatalf("a reviewed operation over the change: %v, want the stale-seq 409", err)
	}
	if f.rec(calTile).Deployments["staging"] == nil {
		t.Fatal("the stale operation ran")
	}

	// the same settings again: no new seq
	if again, err := f.p.SetImport(ctx, calTile, "user:ana", func(im *ImportRecord) error { im.Policy.Wait = "24h"; return nil }); err != nil || again.Seq != it.Seq {
		t.Errorf("an unchanged SetImport: seq %d, %v", again.Seq, err)
	}
	for name, change := range map[string]func(*ImportRecord) error{
		"the version":      func(im *ImportRecord) error { im.Current.Commit = strings.Repeat("a", 40); return nil },
		"the source":       func(im *ImportRecord) error { im.Spec = "example.com/evil/tiles"; return nil },
		"the folder":       func(im *ImportRecord) error { im.Folder = "other"; return nil },
		"the seeding":      func(im *ImportRecord) error { im.Seeded = &ImportSeeding{Commit: cur.Commit}; return nil },
		"an unknown mode":  func(im *ImportRecord) error { im.Policy.Mode = "weekly"; return nil },
		"an unknown kind":  func(im *ImportRecord) error { im.Follow.Kind = "releases"; return nil },
		"a branch no name": func(im *ImportRecord) error { im.Follow = gitsrc.Follow{Kind: gitsrc.FollowBranch}; return nil },
		"a bad hold":       func(im *ImportRecord) error { im.Hold = &ImportHold{Commit: "v1"}; return nil },
	} {
		if _, err := f.p.SetImport(ctx, calTile, "user:ana", change); errStatusOf(err) != http.StatusBadRequest {
			t.Errorf("changing %s: %v, want a 400", name, err)
		}
	}
	if _, err := f.p.SetImport(ctx, calTile, "user:ana", func(*ImportRecord) error { return errors.New("the caller's own refusal") }); err == nil {
		t.Error("a change that fails committed")
	}
	if !reflect.DeepEqual(f.rec(calTile).Import, im) {
		t.Errorf("a refused change moved the import: %+v", f.rec(calTile).Import)
	}
	if _, err := f.p.SetImport(ctx, opSite, "user:ana", func(*ImportRecord) error { return nil }); errStatusOf(err) != http.StatusNotFound {
		t.Errorf("SetImport on a tile that isn't imported: %v, want a 404", err)
	}

	// resume: the hold goes
	if _, err := f.p.SetImport(ctx, calTile, "user:ana", func(im *ImportRecord) error { im.Hold = nil; return nil }); err != nil || f.rec(calTile).Import.Hold != nil {
		t.Errorf("resuming: %v, hold %+v", err, f.rec(calTile).Import.Hold)
	}
}

// covers D288 — stop following: the record loses `import` and nothing else,
// so main keeps running the checkpoint it ran, pinned; the lock is gone; an
// install no longer lands; what was kept beside the record is removed, the
// update checker told first; the event says so.
func TestDetachImport(t *testing.T) {
	ctx := context.Background()
	f := newImportFx(t, false)
	var gone []string
	f.p.ImportGone = func(tile string) { gone = append(gone, tile) }
	f.create(calTile, calStatic)
	tree := f.mainTree(calTile)
	state := ImportStatePath(f.root, calTile)
	if err := os.MkdirAll(filepath.Dir(state), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(state, []byte(`{"seen":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	next, st := f.fetch(calTile, map[string]string{"index.html": "<h1>v2</h1>\n"}, "")
	if got := f.p.DeploymentLeftovers(calTile); !slices.Contains(got, "import state") || !slices.Contains(got, "import stage") {
		t.Errorf("leftovers %v, want the import's state and stage listed", got)
	}
	f.evs.take()

	if err := f.p.DetachImport(ctx, calTile, "user:ana"); err != nil {
		t.Fatal(err)
	}
	rec := f.rec(calTile)
	if rec.Import != nil || rec.Primary != "main" || f.mainTree(calTile) != tree || rec.LiveReload != "" {
		t.Fatalf("after detaching: %+v", rec)
	}
	if got := f.served(calTile, "index.html"); got != "<h1>v1</h1>\n" {
		t.Errorf("main serves %q", got)
	}
	if !reflect.DeepEqual(gone, []string{calTile}) {
		t.Errorf("ImportGone called for %v", gone)
	}
	for _, p := range []string{state, st.Dir, filepath.Dir(state), filepath.Dir(st.Dir)} {
		if _, err := os.Lstat(p); err == nil {
			t.Errorf("%s is still there", p)
		}
	}
	// the directory was never filled: stop following filled it, so the tile
	// it leaves is one with files (D292, import_seed_test.go has the rest)
	comp := mustComp(t, f, calTile)
	if comp.Imported || comp.Unfilled || comp.Kept || comp.ManifestErr != "" {
		t.Errorf("the registry's component after detaching: imported %v kept %v error %q — a tile whose main is pinned and whose work tree holds what it runs", comp.Imported, comp.Kept, comp.ManifestErr)
	}
	if b, err := os.ReadFile(filepath.Join(f.root, calTile, "index.html")); err != nil || string(b) != "<h1>v1</h1>\n" {
		t.Errorf("the tile's directory after detaching: index.html %q, %v", b, err)
	}
	if _, ok := f.p.ImportOf(calTile); ok || len(f.p.Imports()) != 0 {
		t.Error("the tile still lists as imported")
	}
	var saw bool
	for _, e := range f.evs.take() {
		if b, _ := json.Marshal(e.Data); e.Type == "imports" && strings.Contains(string(b), `"op":"detached"`) {
			saw = true
		}
	}
	if !saw {
		t.Error("no imports event said detached")
	}

	// the lock is gone: the usual rules apply
	cp := "c:" + tree[:12]
	seq := rec.Seq
	if _, err := f.do(ownerP, OpDeploy, &DeployRequest{Tile: calTile, Checkpoint: cp, Seq: &seq}); err != nil {
		t.Errorf("a deploy after detaching: %v", err)
	}
	// and its import isn't one to install or change any more
	if _, err := f.p.InstallImport(ctx, calTile, next, st, ImportInstall{}); errStatusOf(err) != http.StatusNotFound {
		t.Errorf("installing after detaching: %v, want a 404", err)
	}
	if err := f.p.DetachImport(ctx, calTile, "user:ana"); errStatusOf(err) != http.StatusNotFound {
		t.Errorf("detaching twice: %v, want a 404", err)
	}

	t.Run("an install in flight doesn't land", func(t *testing.T) {
		f := newImportFx(t, true)
		goTile := map[string]string{"xbin.json": `{"runtime":"go"}`, "main.go": "package main\n"}
		f.create(calTile, goTile)
		tree := f.mainTree(calTile)
		hold := make(chan struct{})
		f.run.set(func(r *fakeRunner) { r.before, r.started = hold, make(chan string, 1) })
		fetched, st := f.fetch(calTile, map[string]string{"main.go": "package main\n\n// v2\n"}, "")
		id, err := f.p.InstallImport(ctx, calTile, fetched, st, ImportInstall{})
		if err != nil {
			t.Fatal(err)
		}
		<-f.run.started // the build runs
		if err := f.p.DetachImport(ctx, calTile, "user:ana"); err != nil {
			t.Fatal(err)
		}
		close(hold)
		ok, text, err := f.p.WaitImport(ctx, calTile, id)
		if ok || err != nil || !strings.Contains(text, "stopped following") {
			t.Fatalf("WaitImport = %v %q %v, want the refused swap", ok, text, err)
		}
		if f.mainTree(calTile) != tree || f.rec(calTile).Import != nil {
			t.Error("the install landed on a tile that stopped following")
		}
	})
}

// covers D288 — who manages an import, and who may ask its source: a tile
// manager in their own session (or the owner token) manages; write access
// checks, a noTerminal account's too; a view-as session does neither; a
// tile's own terminal token checks and never manages; and "isn't an
// imported tile" is told only to someone who passed.
func TestImportGates(t *testing.T) {
	f := newImportFx(t, false)
	f.p.MayManage = func(p auth.Principal, tile string) bool {
		return p.Component == "" && (p.IsAdmin() || p.UserID == "mia" && tile == calTile)
	}
	f.create(calTile, calStatic)
	mia, wanda, rita := userP("mia", calTile, "terminal"), userP("wanda", calTile, "write"), userP("rita", calTile, "read")
	viewAs := mia
	viewAs.Impersonator = "owner"
	for _, c := range []struct {
		name          string
		p             auth.Principal
		manage, check int
	}{
		{"the owner token", ownerP, 0, 0},
		{"a tile manager", mia, 0, 0},
		{"a writer", wanda, 403, 0},
		{"a reader", rita, 403, 403},
		{"a manager's view-as session", viewAs, 403, 403},
		{"the tile's terminal token, a manager's", terminalP("mia", calTile, "terminal"), 403, 0},
		{"another tile's terminal token", terminalP("mia", opSite, "terminal"), 403, 403},
	} {
		if got := errStatusOf(f.p.MayManageImport(c.p, calTile)); got != c.manage {
			t.Errorf("MayManageImport by %s: %d, want %d (%v)", c.name, got, c.manage, f.p.MayManageImport(c.p, calTile))
		}
		if got := errStatusOf(f.p.MayCheckImport(c.p, calTile)); got != c.check {
			t.Errorf("MayCheckImport by %s: %d, want %d (%v)", c.name, got, c.check, f.p.MayCheckImport(c.p, calTile))
		}
	}
	if err := f.p.MayManageImport(ownerP, opSite); errStatusOf(err) != http.StatusNotFound {
		t.Errorf("managing a tile that isn't imported, by the owner: %v, want a 404", err)
	}
	if err := f.p.MayManageImport(rita, opSite); errStatusOf(err) != http.StatusForbidden {
		t.Errorf("managing a tile that isn't imported, by a reader: %v, want the 403 and nothing more", err)
	}
	if err := f.p.MayCheckImport(wanda, calTile); err != nil {
		t.Errorf("a writer's check: %v", err)
	}
	if err := f.p.MayCheckImport(rita, calTile); err == nil || !strings.Contains(err.Error(), "needs write access") {
		t.Errorf("a reader's check: %v", err)
	}
}

// covers D288 — what an import keeps beside its record goes with the
// record when a tile is created at the path: the update checker's state and
// the stage, once the creation is through (a refused one puts the record
// back, and they stay).
func TestImportStateGoesWithTheRecord(t *testing.T) {
	f := newImportFx(t, false)
	f.create(calTile, calStatic)
	state := ImportStatePath(f.root, calTile)
	_ = os.MkdirAll(filepath.Dir(state), 0o755)
	if err := os.WriteFile(state, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	stage := ImportStage(f.root, calTile).Dir

	undo, _, err := f.p.SetAsideDeploymentState(calTile)
	if err != nil {
		t.Fatal(err)
	}
	if f.rec(calTile) != nil {
		t.Fatal("premise: the record is set aside")
	}
	if err := undo(); err != nil {
		t.Fatal(err)
	}
	if f.rec(calTile) == nil || f.rec(calTile).Import == nil {
		t.Fatal("a refused creation didn't put the import's record back")
	}
	for _, p := range []string{state, stage} {
		if _, err := os.Lstat(p); err != nil {
			t.Errorf("a refused creation removed %s", p)
		}
	}

	_, keep, err := f.p.SetAsideDeploymentState(calTile)
	if err != nil {
		t.Fatal(err)
	}
	keep()
	for _, p := range []string{state, stage} {
		if _, err := os.Lstat(p); err == nil {
			t.Errorf("%s outlived the record it belonged to", p)
		}
	}
	if got := f.p.DeploymentLeftovers(calTile); slices.Contains(got, "import state") || slices.Contains(got, "import stage") || slices.Contains(got, "deployment record") {
		t.Errorf("leftovers after the creation: %v", got)
	}
}

func offered(c *registry.Component) map[string]string {
	roles, _ := c.OfferedRoles()
	return roles
}
