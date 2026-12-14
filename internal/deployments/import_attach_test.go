package deployments

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/checkpoint"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/users"
)

// The fixture's own static tile, as its files stand in the workspace.
var siteFiles = map[string]string{"xbin.json": `{}`, "index.html": "<h1>site</h1>"}

// repoFor is what a fetch of a repository holding files leaves in tile's
// stage, with a real carrier: version n of the fixture's source.
func (f *opsFx) repoFor(tile string, n int, files map[string]string) ImportAttach {
	f.t.Helper()
	fetched, st := f.realFetch(tile, n, files)
	return ImportAttach{Tile: tile, Source: impSource(""), Fetched: fetched, Stage: st}
}

func diffSnap(before, after map[string]string) []string {
	var out []string
	for p, v := range after {
		if w, ok := before[p]; !ok {
			out = append(out, "+"+p)
		} else if w != v {
			out = append(out, "~"+p)
		}
	}
	for p := range before {
		if _, ok := after[p]; !ok {
			out = append(out, "-"+p)
		}
	}
	return out
}

func (f *opsFx) attach(pr auth.Principal, n ImportAttach) (*AttachAnswer, error) {
	f.t.Helper()
	return f.p.AttachImport(context.Background(), pr, n)
}

// reloads counts main's reloads published since the tape was last taken.
func reloads(f *opsFx) int {
	n := 0
	for _, e := range f.evs.take() {
		if e.Type == "reload" { // the primary's: the bare reload
			n++
		}
	}
	return n
}

// covers D292 — an existing tile follows a repository, from the zero state.
// The dry run names the version's checkpoint, can't say whether it is what
// main runs (a tile without deployments has no checkpoint of that, and a dry
// run makes none), and writes nothing. The act deploys the version to main
// and writes the record once: main pinned, live reload off main, and the
// import, with the tile's own files adopted. The repository's copy is
// identical here, so nobody's page reloads. Then the lock holds, the work
// tree is linked once by hand, and stop following and a resume make the
// tile plain again.
func TestAttachFromTheZeroState(t *testing.T) {
	ctx := context.Background()
	f := newImportFx(t, false)
	n := f.repoFor(opSite, 1, siteFiles)
	n.Declares = nil
	before := snapshot(t, f.root)

	dry := n
	dry.DryRun = true
	ans, err := f.attach(ownerP, dry)
	if err != nil {
		t.Fatal(err)
	}
	pv := ans.Preview
	if pv == nil || pv.Same != nil || pv.Note != noCompareNote || pv.Checkpoint != "c:"+n.Fetched.Tree[:7] || pv.Seq != 0 ||
		pv.Impact.Code == nil || pv.Impact.Code.From != "work-tree" || !pv.Impact.PausesLiveReload || pv.Impact.Affects != "everyone" {
		t.Fatalf("the dry run on a tile without deployments: %+v", pv)
	}
	if d := diffSnap(before, snapshot(t, f.root)); len(d) != 0 {
		t.Fatalf("the dry run wrote: %v", d)
	}
	if f.rec(opSite) != nil || f.p.store().Exists(opSite) {
		t.Fatal("the dry run opted the tile in")
	}
	f.evs.take()

	ans, err = f.attach(ownerP, n)
	if err != nil {
		t.Fatal(err)
	}
	if ans.Deploy == 0 || !ans.Imported {
		t.Fatalf("the act: %+v", ans)
	}
	f.drained(opSite)
	rec := f.rec(opSite)
	if rec == nil || rec.Seq != 1 || rec.Primary != "main" || rec.LiveReload != "" || rec.LastLiveReload != "main" || f.mainTree(opSite) != n.Fetched.Tree {
		t.Fatalf("the record: %+v", rec)
	}
	im := rec.Import
	if im == nil || im.Spec != calSpec || im.Current.Commit != n.Fetched.Commit || im.Current.By != "owner" || im.Current.At == "" ||
		im.Seeded == nil || im.Seeded.Commit != "" || im.Seeded.By != "owner" || im.Seeded.At == "" {
		t.Fatalf("the import: %+v (seeded %+v)", im, im.Seeded)
	}
	// identical files: a deploy the people looking at the tile don't notice
	if n := reloads(f); n != 0 {
		t.Errorf("%d reload events for a version identical to what main ran", n)
	}
	log := importLog(f, opSite)
	if len(log) != 1 || log[0].How != checkpoint.HowImport || log[0].Feed != checkpoint.FeedImport || log[0].Result != "ok" ||
		log[0].Checkpoint != n.Fetched.Tree || log[0].Previous != n.Fetched.Tree {
		t.Errorf("the deploy log: %+v", log)
	}
	comp := mustComp(t, f, opSite)
	if !comp.Imported || comp.Unfilled || comp.Kept || comp.ManifestErr != "" {
		t.Errorf("the component: imported %v unfilled %v kept %v error %q", comp.Imported, comp.Unfilled, comp.Kept, comp.ManifestErr)
	}
	if b, _ := os.ReadFile(filepath.Join(f.root, opSite, "index.html")); string(b) != "<h1>site</h1>" {
		t.Errorf("the tile's own file: %q", b)
	}
	if got := f.viewHead(opSite); got != n.Fetched.Carrier {
		t.Errorf("import/main is %q, want the version's carrier %s", got, n.Fetched.Carrier)
	}
	if it, ok := f.p.ImportOf(opSite); !ok || it.Import.Spec != calSpec {
		t.Errorf("ImportOf: %+v, %v", it, ok)
	}

	// the lock, from the first moment
	if _, err := f.do(ownerP, OpDeploy, &DeployRequest{Tile: opSite}); errStatusOf(err) != http.StatusConflict || !strings.Contains(err.Error(), "its code changes by updating the import") {
		t.Errorf("a deploy of the work tree onto main after following: %v", err)
	}
	if _, err := f.do(ownerP, OpResume, &ResumeRequest{Tile: opSite}); errStatusOf(err) != http.StatusConflict {
		t.Errorf("resuming live reload on main after following: %v", err)
	}
	// following twice is refused by it too
	if _, err := f.attach(ownerP, n); errStatusOf(err) != http.StatusConflict || !strings.Contains(err.Error(), "its code changes by updating the import") {
		t.Errorf("following a repository twice: %v", err)
	}
	// an editable deployment needs no filling: the files are the tile's own
	f.add(&AddRequest{Tile: opSite, Deployment: "dev", Attach: true})
	if got := dirList(t, filepath.Join(f.root, opSite)); got != "index.html xbin.json" {
		t.Errorf("adding an editable deployment wrote into an adopted folder: %s", got)
	}

	// the work tree: adopted, and not linked until the person merges once
	f.tileGit(opSite, "init", "-q", "-b", "main")
	f.tileGit(opSite, "add", "-A")
	f.tileGit(opSite, "commit", "-q", "-m", "mine")
	wt, _ := f.p.ImportWorkTree(ctx, opSite, true)
	if !wt.Seeded || !wt.Adopted || wt.Linked == nil || *wt.Linked || wt.Base != nil || wt.Error != "" {
		t.Errorf("an adopted work tree's standing: %+v", wt)
	}
	f.fetchImport(opSite)
	if wt, _ := f.p.ImportWorkTree(ctx, opSite, true); *wt.Linked {
		t.Errorf("fetched and not merged reads as linked: %+v", wt)
	}
	f.tileGit(opSite, "merge", "-q", "--no-edit", "--allow-unrelated-histories", "import/main")
	wt, _ = f.p.ImportWorkTree(ctx, opSite, true)
	if !*wt.Linked || *wt.Behind != 0 || *wt.Ahead != 2 || wt.Base == nil || wt.Base.Commit != n.Fetched.Commit {
		t.Errorf("after the link: %+v", wt)
	}

	// stop following, remove the editable deployment, resume: a plain tile
	if err := f.p.DetachImport(ctx, opSite, "owner"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.do(ownerP, OpPause, &PauseRequest{Tile: opSite}); err != nil {
		t.Fatal(err)
	}
	f.drained(opSite)
	if _, err := f.do(ownerP, OpRemove, &RemoveRequest{Tile: opSite, Deployment: "dev", Confirm: ConfirmErase}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.do(ownerP, OpResume, &ResumeRequest{Tile: opSite, Deployment: "main"}); err != nil {
		t.Fatalf("resuming live reload on main after stop following: %v", err)
	}
	if f.rec(opSite) != nil {
		t.Errorf("the tile kept a record: %+v", f.rec(opSite))
	}
	if dep, on := f.p.LiveReload(opSite); dep != "main" || !on {
		t.Errorf("live reload after the round trip: %q %v", dep, on)
	}
}

// covers D292 — a tile with deployments. Once it has a checkpoint store the
// dry run says whether the repository's version is what main runs: the same
// (then the act moves the record alone, no deploy) or how many files differ
// (then the act deploys, and pages reload). A deployment that follows the
// work tree keeps following it, untouched; main's own settings stay.
func TestAttachWithDeployments(t *testing.T) {
	t.Run("identical to a pinned main: the record alone moves", func(t *testing.T) {
		f := newImportFx(t, false)
		if _, err := f.do(ownerP, OpPause, &PauseRequest{Tile: opSite}); err != nil {
			t.Fatal(err)
		}
		f.drained(opSite)
		on := true
		if _, err := f.do(ownerP, OpProtect, &ProtectRequest{Tile: opSite, On: &on}); err != nil {
			t.Fatal(err)
		}
		before := f.rec(opSite)
		n := f.repoFor(opSite, 1, siteFiles)
		dry := n
		dry.DryRun = true
		ans, err := f.attach(ownerP, dry)
		if err != nil {
			t.Fatal(err)
		}
		pv := ans.Preview
		if pv.Same == nil || !*pv.Same || pv.Changed != nil || pv.Note != "" || pv.Seq != before.Seq || len(pv.Impact.Reloads) != 0 || pv.Impact.PausesLiveReload {
			t.Fatalf("the dry run: %+v", pv)
		}
		if f.rec(opSite).Seq != before.Seq {
			t.Fatal("the dry run moved the record")
		}
		// a protected primary: the act names what was reviewed
		if _, err := f.attach(ownerP, n); errStatusOf(err) != http.StatusBadRequest || !strings.Contains(err.Error(), "name the commit you reviewed") {
			t.Fatalf("an unreviewed act on a protected primary: %v", err)
		}
		// the dry run's short checkpoint id and its seq don't bind the review
		// (D293): a host can serve another tree whose id starts the same
		n.Expect, n.Seq = pv.Checkpoint, &pv.Seq
		if _, err := f.attach(ownerP, n); errStatusOf(err) != http.StatusBadRequest || !strings.Contains(err.Error(), "send commit and seq") {
			t.Fatalf("an act on a protected primary that names only the checkpoint: %v", err)
		}
		n.Commit = strings.Repeat("d", 40) // another commit than the one fetched
		if _, err := f.attach(ownerP, n); errStatusOf(err) != http.StatusConflict || !strings.Contains(err.Error(), "changed since you reviewed ddddddd") {
			t.Fatalf("an act naming another commit than the one fetched: %v", err)
		}
		if f.rec(opSite).Seq != before.Seq || f.rec(opSite).Import != nil {
			t.Fatal("a refused act moved the record")
		}
		n.Commit = n.Fetched.Commit
		deploys, changed := f.run.counts()
		ans, err = f.attach(ownerP, n)
		if err != nil || ans.Deploy == 0 || !ans.Imported {
			t.Fatalf("the act: %+v, %v", ans, err)
		}
		rec := f.rec(opSite)
		if rec.Seq != before.Seq+1 || rec.Import == nil || !rec.ProtectedPrimary || f.mainTree(opSite) != n.Fetched.Tree || rec.LastLiveReload != before.LastLiveReload {
			t.Fatalf("the record: %+v", rec)
		}
		// D289 — nothing was built or restarted, and the deploy log names the
		// version all the same: the first version a tile followed is one it
		// ran, so a later roll back may name it
		if d, ch := f.run.counts(); d != deploys || ch != changed {
			t.Errorf("an identical version went through the runner: %d deploys and %d restarts, were %d and %d", d, ch, deploys, changed)
		}
		if e := f.wait(opSite, ans.Deploy); e.How != "import" || e.Result != resultOK || e.Import == nil || e.Import.Commit != n.Fetched.Commit {
			t.Errorf("the follow's entry in the deploy log: %+v import %+v", e, e.Import)
		}
		if got := ranCommits(f.p.ImportRan(context.Background(), opSite)); len(got) != 1 || got[0] != n.Fetched.Commit {
			t.Errorf("the versions the tile ran: %v, want the one it follows (%s)", got, n.Fetched.Commit)
		}
		f.bootReal() // read back from the log, as after a restart
		if got := ranCommits(f.p.ImportRan(context.Background(), opSite)); len(got) != 1 || got[0] != n.Fetched.Commit {
			t.Errorf("the versions the tile ran, after a restart: %v", got)
		}
	})

	t.Run("it differs: a deploy, a reload, and dev untouched", func(t *testing.T) {
		f := newImportFx(t, false)
		f.add(&AddRequest{Tile: opSite, Deployment: "dev", Attach: true}) // main is pinned to what it ran; dev follows the work tree
		before := f.rec(opSite)
		was := f.mainTree(opSite)
		n := f.repoFor(opSite, 1, map[string]string{"xbin.json": `{}`, "index.html": "<h1>from the repository</h1>", "more.js": "export {}\n"})
		dry := n
		dry.DryRun = true
		ans, err := f.attach(ownerP, dry)
		if err != nil {
			t.Fatal(err)
		}
		pv := ans.Preview
		if pv.Same == nil || *pv.Same || pv.Changed == nil || *pv.Changed != 2 || !reflect.DeepEqual(pv.Impact.Reloads, []string{"main"}) || pv.Impact.Code.Files != 2 {
			t.Fatalf("the dry run: %+v (code %+v)", pv, pv.Impact.Code)
		}
		// the checkpoint is there for the diff view
		if cp, err := f.p.store().Resolve(context.Background(), opSite, pv.Checkpoint); err != nil || cp.Hash != n.Fetched.Tree {
			t.Errorf("the dry run's checkpoint: %+v, %v", cp, err)
		}
		// a record that moved since the dry run refuses the act
		stale := before.Seq - 1
		n.Seq = &stale
		if _, err := f.attach(ownerP, n); errStatusOf(err) != http.StatusConflict {
			t.Errorf("an act on a stale seq: %v", err)
		}
		n.Seq, n.Expect = &pv.Seq, "c:0000000"
		if _, err := f.attach(ownerP, n); errStatusOf(err) != http.StatusConflict || !strings.Contains(err.Error(), "changed since you reviewed") {
			t.Errorf("an act expecting another checkpoint: %v", err)
		}
		n.Expect = pv.Checkpoint
		f.evs.take()
		ans, err = f.attach(ownerP, n)
		if err != nil || ans.Deploy == 0 || !ans.Imported {
			t.Fatalf("the act: %+v, %v", ans, err)
		}
		f.drained(opSite)
		rec := f.rec(opSite)
		if rec.Import == nil || f.mainTree(opSite) != n.Fetched.Tree || rec.LiveReload != "dev" || rec.Deployments["dev"].Checkpoint != nil {
			t.Fatalf("the record: %+v (dev %+v)", rec, rec.Deployments["dev"])
		}
		if got := f.served(opSite, "index.html"); got != "<h1>from the repository</h1>" {
			t.Errorf("main serves %q", got)
		}
		if b, _ := os.ReadFile(filepath.Join(f.root, opSite, "index.html")); string(b) != "<h1>site</h1>" {
			t.Errorf("the work tree was rewritten: %q", b)
		}
		if n := reloads(f); n != 1 {
			t.Errorf("%d reload events for a version that differs, want 1", n)
		}
		log := importLog(f, opSite)
		if log[0].How != checkpoint.HowImport || log[0].Previous != was || log[0].Checkpoint != n.Fetched.Tree {
			t.Errorf("the deploy log's newest entry: %+v", log[0])
		}
	})

	t.Run("main follows the work tree, with a record", func(t *testing.T) {
		f := newImportFx(t, false)
		f.add(&AddRequest{Tile: opSite, Deployment: "staging"}) // a record; live reload stays on main
		if f.rec(opSite).LiveReload != "main" {
			t.Fatalf("the fixture: %+v", f.rec(opSite))
		}
		n := f.repoFor(opSite, 1, siteFiles)
		dry := n
		dry.DryRun = true
		ans, err := f.attach(ownerP, dry)
		if err != nil || ans.Preview.Same == nil || !*ans.Preview.Same || !ans.Preview.Impact.PausesLiveReload {
			t.Fatalf("the dry run: %+v, %v", ans, err)
		}
		if ans, err = f.attach(ownerP, n); err != nil || !ans.Imported {
			t.Fatalf("the act: %+v, %v", ans, err)
		}
		rec := f.rec(opSite)
		if rec.LiveReload != "" || rec.LastLiveReload != "main" || rec.Import == nil || rec.Deployments["staging"] == nil {
			t.Fatalf("the record: %+v", rec)
		}
	})
}

// goTile gives the fixture a tile with a Go backend, in the zero state.
func (f *opsFx) goTile() {
	f.t.Helper()
	f.write(opAPI+"/xbin.json", `{"runtime":"go"}`)
	f.write(opAPI+"/main.go", "package main\n")
	if err := f.reg.Rescan(); err != nil {
		f.t.Fatal(err)
	}
}

// covers D292 — a deploy that doesn't go through leaves the tile exactly as
// it was. For a tile without deployments that is the zero state, byte for
// byte: no record, no checkpoint store, no stage, live reload on main, and
// the saves held off during the build caught up. For a tile with a record,
// the record as it stood. And a record that moved while the version built
// refuses the swap the same way.
func TestAttachThatFails(t *testing.T) {
	apiRepo := map[string]string{"xbin.json": `{"runtime":"go"}`, "main.go": "package main\n\n// from the repository\n"}

	t.Run("a build that fails, from the zero state", func(t *testing.T) {
		f := newImportFx(t, true)
		f.goTile()
		before := snapshot(t, f.root)
		n := f.repoFor(opAPI, 1, apiRepo)
		f.run.set(func(r *fakeRunner) { r.fail = errors.New("go build: exit status 1") })
		ans, err := f.attach(ownerP, n)
		if err != nil || ans.Deploy == 0 || ans.Imported {
			t.Fatalf("the act: %+v, %v", ans, err)
		}
		e := f.wait(opAPI, ans.Deploy)
		if e.Result != "failed" || !strings.Contains(e.Error, "go build") {
			t.Fatalf("the deploy: %+v", e)
		}
		// The attach's own tidying follows the attempt's end, and its last
		// step is the catch-up of the saves it held off — made once the undo
		// has returned. That is what to wait for: the store reads as gone
		// from the moment its HEAD is, while its materialized trees and
		// .xbin/deploy are still being removed, and a walk of the workspace
		// then meets a directory that goes under it.
		waitFor(t, "the failed attach to be taken back", func() bool {
			_, changed := f.run.counts()
			return changed > 0 && !f.p.pausing.has(opAPI) && !f.p.store().Exists(opAPI)
		})
		if f.rec(opAPI) != nil {
			t.Fatalf("a failed attach left a record: %+v", f.rec(opAPI))
		}
		if _, ok := f.p.ImportOf(opAPI); ok {
			t.Error("the tile lists as imported")
		}
		if d := diffSnap(before, snapshot(t, f.root)); len(d) != 0 {
			t.Errorf("a failed attach left: %v", d)
		}
		if dep, on := f.p.LiveReload(opAPI); dep != "main" || !on {
			t.Errorf("live reload after the failure: %q %v", dep, on)
		}
		if _, changed := f.run.counts(); changed != 1 {
			t.Errorf("the work tree was caught up %d times, want once", changed)
		}
		if _, err := f.p.Materialize(opAPI, n.Fetched.Tree); err == nil {
			t.Error("a tile without a record materializes a checkpoint after the attach ended")
		}
		// whoever asked still learns how it ended, by the deploy's id
		if ent, err := f.p.Entry(context.Background(), opAPI, ans.Deploy, 0); err != nil || ent.Result != "failed" || !f.p.AttachDeploy(opAPI, ans.Deploy) {
			t.Errorf("the failed attach's deploy, asked for by id: %+v, %v", ent, err)
		}
		if f.p.AttachDeploy(opAPI, ans.Deploy+1) || f.p.AttachDeploy(opSite, ans.Deploy) {
			t.Error("AttachDeploy answers for a deploy that isn't the tile's attach")
		}
		// and it can be tried again
		f.run.set(func(r *fakeRunner) { r.fail = nil })
		n = f.repoFor(opAPI, 2, apiRepo)
		ans, err = f.attach(ownerP, n)
		if err != nil {
			t.Fatal(err)
		}
		if e := f.wait(opAPI, ans.Deploy); e.Result != "ok" {
			t.Fatalf("the second try: %+v", e)
		}
		waitFor(t, "the attach to land", func() bool { _, ok := f.p.ImportOf(opAPI); return ok && !f.p.pausing.has(opAPI) })
		if rec := f.rec(opAPI); rec.Import == nil || rec.LiveReload != "" || f.mainTree(opAPI) != n.Fetched.Tree {
			t.Errorf("after the second try: %+v", rec)
		}
	})

	t.Run("a build that fails, with a record", func(t *testing.T) {
		f := newImportFx(t, true)
		f.goTile()
		if _, err := f.do(ownerP, OpPause, &PauseRequest{Tile: opAPI}); err != nil {
			t.Fatal(err)
		}
		f.drained(opAPI)
		before, tree := f.rec(opAPI), f.mainTree(opAPI)
		n := f.repoFor(opAPI, 1, apiRepo)
		f.run.set(func(r *fakeRunner) { r.fail = errors.New("go build: exit status 1") })
		ans, err := f.attach(ownerP, n)
		if err != nil {
			t.Fatal(err)
		}
		if e := f.wait(opAPI, ans.Deploy); e.Result != "failed" {
			t.Fatalf("the deploy: %+v", e)
		}
		waitFor(t, "the stage to go", func() bool { _, err := os.Lstat(n.Stage.Dir); return err != nil })
		rec := f.rec(opAPI)
		if rec.Import != nil || rec.Seq != before.Seq || f.mainTree(opAPI) != tree || rec.Deployments["main"].State != "" {
			t.Errorf("the record after a failed attach: %+v (main %+v)", rec, rec.Deployments["main"])
		}
		if !f.p.store().Exists(opAPI) {
			t.Error("the failed attach removed a store it didn't make")
		}
	})

	t.Run("the record moved while it built", func(t *testing.T) {
		f := newImportFx(t, true)
		f.goTile()
		hold := make(chan struct{})
		started := make(chan string, 1)
		f.run.set(func(r *fakeRunner) { r.before, r.started = hold, started })
		n := f.repoFor(opAPI, 1, apiRepo)
		ans, err := f.attach(ownerP, n)
		if err != nil {
			t.Fatal(err)
		}
		<-started
		// somebody else makes the tile follow another repository first
		other := &ImportRecord{Source: gitsrc.Source{Spec: "example.com/other", URL: "https://example.com/other", Follow: gitsrc.Follow{Kind: gitsrc.FollowTags}},
			Current: ImportVersion{Version: gitsrc.Version{Commit: n.Fetched.Commit}}}
		tree := n.Fetched.Tree
		if _, err := f.p.idx.commit(opAPI, -1, func(r *Record) error {
			r.Deployments["main"].Checkpoint, r.LiveReload, r.LastLiveReload, r.Import = &tree, "", "main", other
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		f.run.set(func(r *fakeRunner) { r.before, r.started = nil, nil })
		close(hold)
		e := f.wait(opAPI, ans.Deploy)
		if e.Result != "failed" || !strings.Contains(e.Error, "apps/api runs example.com/other") {
			t.Fatalf("the deploy: %+v", e)
		}
		if got := f.rec(opAPI).Import.Spec; got != "example.com/other" {
			t.Errorf("the losing attach wrote its import: %s", got)
		}
	})
}

// covers D292 — who may make a tile follow a repository, and which tiles
// can: a tile manager in their own session, never a terminal or agent
// token; not while tile deployments are switched off; not a tile that must
// keep one deployment, or whose primary isn't main; and only code that is a
// tile this host can pin.
func TestAttachRefusals(t *testing.T) {
	f := newImportFx(t, false)
	n := f.repoFor(opSite, 1, siteFiles)
	before := snapshot(t, f.root)

	for name, pr := range map[string]auth.Principal{
		"a person with terminal access who doesn't manage the tile": userP("bob", opSite, users.LevelTerminal),
		"the tile's terminal token, driven by an admin":             {Component: opSite, UserID: "ada", User: azAda.User, Via: "terminal"},
		"a reader": userP("rita", opSite, users.LevelRead),
	} {
		for _, dry := range []bool{true, false} {
			n.DryRun = dry
			if _, err := f.attach(pr, n); errStatusOf(err) != http.StatusForbidden {
				t.Errorf("%s (dry %v): %v, want a 403", name, dry, err)
			}
		}
		if err := f.p.MayAttachImport(pr, opSite); errStatusOf(err) != http.StatusForbidden {
			t.Errorf("MayAttachImport for %s: %v", name, err)
		}
	}
	n.DryRun = false
	view := azAda
	view.Impersonator = "owner"
	if _, err := f.attach(view, n); errStatusOf(err) != http.StatusForbidden || !strings.Contains(err.Error(), "read-only") {
		t.Errorf("a view-as session: %v", err)
	}
	if err := f.p.MayAttachImport(ownerP, "apps/none"); errStatusOf(err) != http.StatusNotFound {
		t.Errorf("a tile that doesn't exist: %v", err)
	}
	if err := f.p.MayAttachImport(azAda, opSite); err != nil {
		t.Errorf("a workspace admin in their own session: %v", err)
	}

	// the switch
	f.p.OptInClosed = true
	if _, err := f.attach(ownerP, n); errStatusOf(err) != http.StatusConflict || !strings.Contains(err.Error(), "--tile-deployments=off") {
		t.Errorf("with tile deployments switched off: %v", err)
	}
	f.p.OptInClosed = false

	// workspace chrome keeps one deployment: it could never be edited
	f.write("shell/index.html", "<h1>shell</h1>")
	if err := f.reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	if err := f.p.MayAttachImport(ownerP, "shell"); errStatusOf(err) != http.StatusConflict || !strings.Contains(err.Error(), "shell can't follow a git repository: it is the workspace's chrome") {
		t.Errorf("the shell: %v", err)
	}
	if err := f.p.attachable(opSite, &Record{Primary: "dev"}); errStatusOf(err) != http.StatusConflict || !strings.Contains(err.Error(), "an imported tile's primary is main") {
		t.Errorf("a tile whose primary isn't main: %v", err)
	}

	// code that isn't a tile; a backend where nothing runs isolated
	bad := f.repoFor(opSite, 2, map[string]string{"xbin.json": `{not json`})
	if _, err := f.attach(ownerP, bad); errStatusOf(err) != http.StatusBadRequest || !strings.Contains(err.Error(), "doesn't parse") {
		t.Errorf("an xbin.json that doesn't parse: %v", err)
	}
	backend := f.repoFor(opSite, 3, map[string]string{"xbin.json": `{"runtime":"go"}`, "main.go": "package main\n"})
	if _, err := f.attach(ownerP, backend); errStatusOf(err) != http.StatusConflict || err.Error() != ImportIsolationMsg {
		t.Errorf("a backend on a host without isolation: %v", err)
	}
	if f.rec(opSite) != nil || f.p.store().Exists(opSite) {
		t.Fatalf("a refused attach left a record or a store: %+v", f.rec(opSite))
	}
	// (the stages are the caller's fetches; everything else is as it was)
	after := snapshot(t, f.root)
	var left []string
	for _, d := range diffSnap(before, after) {
		if p := d[1:]; p != ".xbin/" && !strings.HasPrefix(p, ".xbin/imports/") && !strings.HasPrefix(p, "shell/") && p != "data/tile-names.json" {
			left = append(left, d)
		}
	}
	if len(left) != 0 {
		t.Errorf("the refused attaches left: %v", left)
	}
}
