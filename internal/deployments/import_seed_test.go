package deployments

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/checkpoint"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/util"
)

// realFetch is fetch with the carrier commit a real fetch writes (internal/
// gitsrc): `xbin import` at a date of the version's own, the subject, and
// the three trailers. n numbers the version.
func (f *opsFx) realFetch(tile string, n int, files map[string]string) (gitsrc.Fetched, gitsrc.Stage) {
	f.t.Helper()
	fetched, st := f.fetch(tile, files, "")
	date := fmt.Sprintf("@%d +0000", 1767225600+n*60)
	msg := fmt.Sprintf("Import %s@%s\n\nVersion %d\n\nXbin-Import-Source: %s\nXbin-Import-Commit: %s\nXbin-Import-Folder: .\n",
		calSpec, fetched.Commit[:7], n, calSpec, fetched.Commit)
	cmd := exec.Command("git", "commit-tree", fetched.Tree)
	cmd.Dir, cmd.Stdin = st.Dir, strings.NewReader(msg)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=xbin import", "GIT_AUTHOR_EMAIL=import@xbin.invalid", "GIT_AUTHOR_DATE="+date,
		"GIT_COMMITTER_NAME=xbin import", "GIT_COMMITTER_EMAIL=import@xbin.invalid", "GIT_COMMITTER_DATE="+date)
	out, err := cmd.Output()
	if err != nil {
		f.t.Fatalf("carrier commit: %v", err)
	}
	fetched.Carrier, fetched.Subject = strings.TrimSpace(string(out)), fmt.Sprintf("Version %d", n)
	f.git(st.Dir, "update-ref", gitsrc.RefNext, fetched.Carrier)
	return fetched, st
}

// imported makes calTile an imported tile at version 1 of files, with a real
// carrier, and waits for its first deploy.
func (f *opsFx) imported(files map[string]string) gitsrc.Fetched {
	f.t.Helper()
	f.mkTile(calTile)
	fetched, st := f.realFetch(calTile, 1, files)
	c, err := f.p.CreateImport(context.Background(), NewImport{Tile: calTile, Source: impSource(""), Fetched: fetched, Stage: st, By: "user:ana", Via: "session"})
	if err != nil {
		f.t.Fatalf("CreateImport: %v", err)
	}
	c.Start()
	f.wait(calTile, c.Deploy)
	return fetched
}

// update installs files as calTile's version n and waits for the deploy.
func (f *opsFx) update(n int, files map[string]string) gitsrc.Fetched {
	f.t.Helper()
	fetched, st := f.realFetch(calTile, n, files)
	id, err := f.p.InstallImport(context.Background(), calTile, fetched, st, ImportInstall{})
	if err != nil {
		f.t.Fatalf("InstallImport: %v", err)
	}
	if id != 0 {
		f.wait(calTile, id)
	}
	return fetched
}

// add adds a deployment as the owner and waits for its deploys.
func (f *opsFx) add(r *AddRequest) {
	f.t.Helper()
	res, err := f.do(ownerP, OpAdd, r)
	if err != nil {
		f.t.Fatalf("add %+v: %v", r, err)
	}
	a, ok := res.(AddAnswer)
	if !ok {
		f.t.Fatalf("add answered %T", res)
	}
	f.settle(r.Tile, a.Answer)
	f.drained(r.Tile)
}

// tileGit runs the person's git in tile's directory.
func (f *opsFx) tileGit(tile string, args ...string) string {
	f.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = filepath.Join(f.root, filepath.FromSlash(tile))
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "LC_ALL=C",
		"GIT_AUTHOR_NAME=Ana", "GIT_AUTHOR_EMAIL=ana@example.com", "GIT_COMMITTER_NAME=Ana", "GIT_COMMITTER_EMAIL=ana@example.com")
	out, err := cmd.CombinedOutput()
	if err != nil {
		f.t.Fatalf("git %v in %s: %v\n%s", args, tile, err, out)
	}
	return strings.TrimSpace(string(out))
}

// viewHead is what tile's view repository serves as import/main ("" when it
// serves none).
func (f *opsFx) viewHead(tile string) string {
	f.t.Helper()
	view := checkpoint.New(f.root).ViewDir(tile)
	cmd := exec.Command("git", "--git-dir="+view, "rev-parse", "-q", "--verify", "refs/heads/import/main")
	out, _ := cmd.Output()
	return strings.TrimSpace(string(out))
}

// fetchImport is `git fetch xbin-deploy` as a session of the tile does it:
// the same refspecs, from the view repository the remote serves.
func (f *opsFx) fetchImport(tile string) {
	f.t.Helper()
	f.tileGit(tile, "fetch", "-q", checkpoint.New(f.root).ViewDir(tile), "+refs/heads/deploy/*:refs/deploy/*", "+refs/heads/import/*:refs/import/*")
}

func dirList(t *testing.T, dir string) string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range ents {
		names = append(names, e.Name())
	}
	return strings.Join(names, " ")
}

func refusalOf(err error) (int, string, string) {
	var e *Error
	if errors.As(err, &e) {
		return e.Status, e.Refusal, e.Msg
	}
	return 0, "", fmt.Sprint(err)
}

// covers D292 — the editable deployment: adding a deployment that follows
// the work tree of a never-filled imported tile fills its folder from the
// version main runs — a git repository whose only commit is that version's
// import commit, the one the remote serves as import/main — records the
// seeding, and then adds the deployment as on any tile. A dry run says so
// and writes nothing. Nothing dials out: there is no source here at all.
func TestAddFillsAnImportedTile(t *testing.T) {
	f := newImportFx(t, false)
	v1 := f.imported(calStatic)
	dir := filepath.Join(f.root, calTile)
	tree := f.mainTree(calTile)
	if got := f.viewHead(calTile); got != v1.Carrier {
		t.Fatalf("import/main is %q, want the first version's carrier %s", got, v1.Carrier)
	}

	// the dry run: what it would do, and nothing done
	res, err := f.do(ownerP, OpAdd, &AddRequest{Tile: calTile, Deployment: "dev", Attach: true, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	dry, ok := res.(DryRunAnswer)
	if !ok || dry.Impact.Fills != calSpec+"@"+v1.Commit[:7] || dry.Impact.Code == nil || dry.Impact.Code.To != "c:"+tree[:7] || dry.Impact.Code.From != "work-tree" {
		t.Fatalf("the dry run: %+v", res)
	}
	if got := dirList(t, dir); got != "" || f.rec(calTile).Import.Seeded != nil {
		t.Fatalf("the dry run wrote: %q, seeded %+v", got, f.rec(calTile).Import.Seeded)
	}
	seq := f.rec(calTile).Seq
	f.evs.take()

	f.add(&AddRequest{Tile: calTile, Deployment: "dev", Attach: true, Seq: &seq})
	if got := dirList(t, dir); got != ".git index.html xbin.json" {
		t.Fatalf("the folder holds: %s", got)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "index.html")); string(b) != "<h1>v1</h1>\n" {
		t.Errorf("index.html: %q", b)
	}
	if got := f.tileGit(calTile, "rev-list", "HEAD"); got != v1.Carrier {
		t.Errorf("the repository's history is %q, want the one import commit %s", got, v1.Carrier)
	}
	if got := f.tileGit(calTile, "status", "--porcelain"); got != "" {
		t.Errorf("git finds changes: %s", got)
	}
	rec := f.rec(calTile)
	if s := rec.Import.Seeded; s == nil || s.Commit != v1.Commit || s.By != "owner" || s.At == "" {
		t.Fatalf("seeded: %+v", s)
	}
	if rec.LiveReload != "dev" || rec.Deployments["dev"] == nil || rec.Deployments["dev"].Checkpoint != nil || f.mainTree(calTile) != tree {
		t.Fatalf("after the add: %+v", rec)
	}
	comp := mustComp(t, f, calTile)
	if !comp.Imported || comp.Unfilled || comp.Kept || comp.ManifestErr != "" || comp.WorkTree == nil {
		t.Errorf("the component of a filled import: imported %v unfilled %v kept %v error %q", comp.Imported, comp.Unfilled, comp.Kept, comp.ManifestErr)
	}
	if _, _, _, ok, _ := f.p.UnfilledRoot(calTile); ok {
		t.Error("the code API still reads the checkpoint of a filled import")
	}
	// the work tree feeds a deployment like any tile's now
	f.add(&AddRequest{Tile: calTile, Deployment: "snap"})
	if d := f.rec(calTile).Deployments["snap"]; d == nil || d.Checkpoint == nil || *d.Checkpoint != tree {
		t.Errorf("a deployment from the filled work tree runs %+v, want main's checkpoint: the files are the same", d)
	}
	if got := dirList(t, dir); got != ".git index.html xbin.json" {
		t.Errorf("a second add wrote into the folder: %s", got)
	}
	wt, ok := f.p.ImportWorkTree(context.Background(), calTile, true)
	if !ok || !wt.Seeded || wt.Adopted || wt.Linked == nil || !*wt.Linked || *wt.Ahead != 0 || *wt.Behind != 0 || *wt.Dirty || wt.Base == nil || wt.Base.Commit != v1.Commit || wt.Error != "" {
		t.Errorf("the work tree's standing: %+v", wt)
	}
}

// covers D292 — a folder that holds somebody's files is never written
// around: the add is refused, naming up to five of them, for a dry run too,
// and nothing changed. A branch the filled tree won't be on is refused
// before anything is written.
func TestFillRefusals(t *testing.T) {
	f := newImportFx(t, false)
	f.imported(calStatic)
	dir := filepath.Join(f.root, calTile)
	for _, name := range []string{"a.md", "b.md", "c.md", "d.md", "e.md", "f.md", "g.md"} {
		f.write(calTile+"/"+name, "mine\n")
	}
	seq := f.rec(calTile).Seq
	for _, dry := range []bool{true, false} {
		_, err := f.do(ownerP, OpAdd, &AddRequest{Tile: calTile, Deployment: "dev", Attach: true, DryRun: dry})
		status, refusal, msg := refusalOf(err)
		if status != http.StatusConflict || refusal != RefusalNotEmpty ||
			msg != "apps/cal's folder must be empty to be filled with the files it runs, and it holds a.md, b.md, c.md, d.md, e.md and more. Move that out of the folder, then try again." {
			t.Errorf("add into a folder with files (dry %v): %d %q %q", dry, status, refusal, msg)
		}
	}
	if rec := f.rec(calTile); rec.Seq != seq || rec.Import.Seeded != nil || rec.Deployments["dev"] != nil {
		t.Fatalf("a refused fill changed the record: %+v", rec)
	}
	if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
		t.Fatal("a refused fill made a repository")
	}
	for _, name := range []string{"a.md", "b.md", "c.md", "d.md", "e.md", "f.md", "g.md"} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}

	// assigned a branch the filled tree isn't on: refused before the fill
	_, err := f.do(ownerP, OpAdd, &AddRequest{Tile: calTile, Deployment: "dev", Attach: true, Branch: "feature"})
	if status, _, msg := refusalOf(err); status != http.StatusConflict || !strings.Contains(msg, "is filled on branch main") {
		t.Errorf("a branch the filled tree isn't on: %d %q", status, msg)
	}
	if got := dirList(t, dir); got != "" {
		t.Fatalf("the refused add filled the folder: %s", got)
	}
	// a deployment that reads nothing of the work tree fills nothing
	f.add(&AddRequest{Tile: calTile, Deployment: "staging", From: FromPrimary})
	if got := dirList(t, dir); got != "" || f.rec(calTile).Import.Seeded != nil {
		t.Fatalf("an add from the primary's code filled the folder: %q", got)
	}

	// a new branch: filled, then the branch is made and assigned
	res, err := f.do(ownerP, OpAdd, &AddRequest{Tile: calTile, Deployment: "dev", Attach: true, NewBranch: "feature", DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if b := res.(DryRunAnswer).Impact.Branch; b == nil || b.Assigned != "feature" || b.WorkTree != "feature" || b.Other {
		t.Errorf("the dry run's branch: %+v", b)
	}
	f.add(&AddRequest{Tile: calTile, Deployment: "dev", Attach: true, NewBranch: "feature"})
	if got := f.tileGit(calTile, "symbolic-ref", "--short", "HEAD"); got != "feature" {
		t.Errorf("the work tree is on %s", got)
	}
	if rec := f.rec(calTile); rec.Deployments["dev"] == nil || rec.Deployments["dev"].Branch != "feature" || rec.LiveReload != "dev" {
		t.Errorf("after the add: %+v", rec.Deployments["dev"])
	}
}

// covers D292 — an add that fails once the folder is filled leaves it
// filled, records the seeding, and says so; trying again adds the
// deployment without filling anything.
func TestAddFailsAfterTheFill(t *testing.T) {
	f := newImportFx(t, false)
	v1 := f.imported(calStatic)
	dir := filepath.Join(f.root, calTile)
	f.p.DropDeploymentFiles = func(tile, dep string) error { return errors.New("disk on fire") }
	_, err := f.do(ownerP, OpAdd, &AddRequest{Tile: calTile, Deployment: "dev", Attach: true})
	status, _, msg := refusalOf(err)
	want := " apps/cal's folder was filled from " + calSpec + "@" + v1.Commit[:7] + " first and stays filled: the files are yours to change."
	if status != http.StatusInternalServerError || !strings.Contains(msg, "disk on fire") || !strings.HasSuffix(msg, want) {
		t.Fatalf("the failed add: %d %q", status, msg)
	}
	rec := f.rec(calTile)
	if rec.Import.Seeded == nil || rec.Deployments["dev"] != nil || rec.LiveReload != "" {
		t.Fatalf("after the failed add: seeded %+v, dev %+v", rec.Import.Seeded, rec.Deployments["dev"])
	}
	if got := dirList(t, dir); got != ".git index.html xbin.json" {
		t.Fatalf("the folder: %s", got)
	}
	f.p.DropDeploymentFiles = nil
	f.add(&AddRequest{Tile: calTile, Deployment: "dev", Attach: true})
	if f.rec(calTile).LiveReload != "dev" {
		t.Errorf("the second add: %+v", f.rec(calTile))
	}
}

// covers D292 — the import's history after updates: import/main moves with
// every version main runs, each import commit the child of the one before; a
// work tree filled then has that history, takes a later version as a
// fast-forward while nobody changed anything and as an ordinary merge once
// somebody did; and its standing says how far each side is ahead.
func TestImportMainFollowsUpdates(t *testing.T) {
	ctx := context.Background()
	f := newImportFx(t, false)
	v1 := f.imported(calStatic)
	v2 := f.update(2, map[string]string{"index.html": "<h1>v2</h1>\n"})
	i2 := f.viewHead(calTile)
	store := checkpoint.New(f.root)
	chain, err := store.ImportChain(ctx, calTile, 0)
	if err != nil || len(chain) != 2 || chain[0].ID != i2 || chain[0].Upstream != v2.Commit || chain[1].ID != v1.Carrier {
		t.Fatalf("the chain after one update: %+v, %v (the view serves %s)", chain, err, i2)
	}

	f.add(&AddRequest{Tile: calTile, Deployment: "dev", Attach: true})
	if got := f.tileGit(calTile, "rev-list", "HEAD"); got != i2+"\n"+v1.Carrier {
		t.Fatalf("the filled repository's history: %q", got)
	}
	standing := func() ImportWorkTree {
		t.Helper()
		wt, ok := f.p.ImportWorkTree(ctx, calTile, true)
		if !ok || wt.Error != "" || wt.Linked == nil {
			t.Fatalf("the standing: %+v", wt)
		}
		return wt
	}

	// a third version: the import is one ahead, whether fetched or not
	v3 := f.update(3, map[string]string{"lib.js": "export {}\n"})
	i3 := f.viewHead(calTile)
	if wt := standing(); !*wt.Linked || *wt.Behind != 1 || *wt.Ahead != 0 || wt.Base.Commit != v2.Commit || *wt.Dirty {
		t.Errorf("one version behind, not fetched: %+v (base %+v)", wt, wt.Base)
	}
	f.fetchImport(calTile)
	if wt := standing(); *wt.Behind != 1 || *wt.Ahead != 0 || wt.Base.Commit != v2.Commit {
		t.Errorf("one version behind, fetched: %+v", wt)
	}
	f.tileGit(calTile, "merge", "-q", "--ff-only", "import/main")
	if got := f.tileGit(calTile, "rev-parse", "HEAD"); got != i3 {
		t.Fatalf("the fast-forward landed on %s, want %s", got, i3)
	}
	if wt := standing(); *wt.Behind != 0 || *wt.Ahead != 0 || wt.Base.Commit != v3.Commit || wt.Base.Subject != "Version 3" {
		t.Errorf("up to date: %+v (base %+v)", wt, wt.Base)
	}

	// the person commits twice; a file git doesn't track counts for nothing,
	// an edit to one it tracks does; a fourth version arrives
	f.write(calTile+"/mine.js", "export const mine = 1\n")
	f.tileGit(calTile, "add", "mine.js")
	f.tileGit(calTile, "commit", "-q", "-m", "Mine")
	f.write(calTile+"/mine.js", "export const mine = 2\n")
	f.tileGit(calTile, "commit", "-q", "-am", "Mine again")
	f.write(calTile+"/build.out", "not tracked\n")
	if wt := standing(); *wt.Dirty {
		t.Errorf("a file git doesn't track makes the work tree dirty: %+v", wt)
	}
	f.write(calTile+"/mine.js", "export const mine = 3\n")
	v4 := f.update(4, map[string]string{"index.html": "<h1>v4</h1>\n"})
	if wt := standing(); *wt.Behind != 1 || *wt.Ahead != 2 || wt.Base.Commit != v3.Commit || !*wt.Dirty {
		t.Errorf("two commits ahead, one version behind, an edit not committed: %+v", wt)
	}
	f.tileGit(calTile, "checkout", "-q", "--", "mine.js")
	if err := os.Remove(filepath.Join(f.root, calTile, "build.out")); err != nil {
		t.Fatal(err)
	}
	f.fetchImport(calTile)
	f.tileGit(calTile, "merge", "-q", "--no-edit", "import/main")
	if b, _ := os.ReadFile(filepath.Join(f.root, calTile, "index.html")); string(b) != "<h1>v4</h1>\n" {
		t.Errorf("the merge didn't bring the fourth version: %q", b)
	}
	if wt := standing(); *wt.Behind != 0 || *wt.Ahead != 3 || wt.Base.Commit != v4.Commit || *wt.Dirty {
		t.Errorf("after the merge: %+v", wt)
	}

	// main rolled back to the third version: the head moves back to that
	// version's commit, and the next version's parent is that one
	st := ImportStage(f.root, calTile)
	f.git(st.Dir, "update-ref", gitsrc.RefNext, v3.Carrier)
	id, err := f.p.InstallImport(ctx, calTile, v3, st, ImportInstall{Hold: &ImportHold{Why: "rolled back"}})
	if err != nil {
		t.Fatal(err)
	}
	f.wait(calTile, id)
	if got := f.viewHead(calTile); got != i3 {
		t.Fatalf("after the roll back import/main is %s, want the third version's commit %s", got, i3)
	}
	f.update(5, map[string]string{"index.html": "<h1>v5</h1>\n"})
	i5 := f.viewHead(calTile)
	view := checkpoint.New(f.root).ViewDir(calTile)
	if got := f.git(view, "rev-parse", i5+"^"); got != i3 {
		t.Errorf("the fifth version's parent is %s, want what main ran, %s", got, i3)
	}
	// the work tree merged the fourth version, which main left: the import
	// is one version ahead of it, and what it has beyond the third counts
	if wt := standing(); !*wt.Linked || *wt.Behind != 1 || *wt.Ahead != 4 || wt.Base.Commit != v3.Commit {
		t.Errorf("after a roll back and a fifth version: %+v (base %+v)", wt, wt.Base)
	}
	// the listing form reads nothing: the record's word alone
	if wt, ok := f.p.ImportWorkTree(ctx, calTile, false); !ok || !wt.Seeded || wt.Linked != nil || wt.Dirty != nil {
		t.Errorf("the standing without a look: %+v", wt)
	}
	if _, ok := f.p.ImportWorkTree(ctx, opSite, true); ok {
		t.Error("a tile that isn't imported has a standing")
	}
}

// covers D292, D288 — the lock with a real work tree behind it. Once an
// imported tile's folder is filled and an editable deployment follows it,
// every way of making main run the work tree is still refused, for the
// owner and for a workspace admin: resuming or attaching live reload onto
// main, reloading now, deploying the work tree, promoting the editable
// deployment. The same acts on the editable deployment go through.
func TestLockWithAFilledWorkTree(t *testing.T) {
	f := newImportFx(t, false)
	f.imported(calStatic)
	// filled without live reload: main is what "reload now" would feed
	f.add(&AddRequest{Tile: calTile, Deployment: "snap"})
	f.write(calTile+"/index.html", "<h1>edited here</h1>\n")
	tree := f.mainTree(calTile)
	locked := func(name string, op Op, req any) {
		t.Helper()
		for who, pr := range map[string]auth.Principal{"the owner": ownerP, "a workspace admin": azAda} {
			_, err := f.do(pr, op, req)
			if status, refusal, msg := refusalOf(err); status != http.StatusConflict || refusal != RefusalImported || msg != ImportedMsg(calTile, calSpec) {
				t.Errorf("%s by %s: %d %q %q, want the lock's 409", name, who, status, refusal, msg)
			}
		}
	}
	locked("reload now", OpReloadNow, &ReloadNowRequest{Tile: calTile})
	locked("reload now (dry run)", OpReloadNow, &ReloadNowRequest{Tile: calTile, DryRun: true})
	locked("deploy the work tree", OpDeploy, &DeployRequest{Tile: calTile})
	locked("deploy the work tree, naming main", OpDeploy, &DeployRequest{Tile: calTile, Deployment: "main"})
	locked("resume live reload", OpResume, &ResumeRequest{Tile: calTile})
	locked("resume live reload onto main", OpResume, &ResumeRequest{Tile: calTile + "+main"})
	locked("promote onto main", OpPromote, &PromoteRequest{Tile: calTile, From: "snap", To: "main"})

	// an editable deployment follows the work tree
	f.add(&AddRequest{Tile: calTile, Deployment: "dev", Attach: true})
	f.drained(calTile)
	if f.rec(calTile).LiveReload != "dev" {
		t.Fatalf("dev doesn't follow the work tree: %+v", f.rec(calTile))
	}
	locked("attach live reload to main", OpAttach, &AttachRequest{Tile: calTile, Deployment: "main"})
	locked("promote the editable deployment", OpPromote, &PromoteRequest{Tile: calTile, From: "dev", To: "main"})
	locked("promote it (dry run)", OpPromote, &PromoteRequest{Tile: calTile, From: "dev", To: "main", DryRun: true})
	locked("deploy the work tree", OpDeploy, &DeployRequest{Tile: calTile, Deployment: "main"})
	locked("reassign the primary", OpPrimary, &PrimaryRequest{Tile: calTile, Deployment: "dev", Confirm: ConfirmDataStays})
	if f.mainTree(calTile) != tree || f.rec(calTile).Primary != util.MainDeployment {
		t.Fatal("a refused request moved main")
	}
	if got := f.served(calTile, "index.html"); got != "<h1>v1</h1>\n" {
		t.Errorf("main serves %q, the work tree's edit", got)
	}

	// the same acts where they belong: the editable deployment's
	if _, err := f.do(ownerP, OpPause, &PauseRequest{Tile: calTile}); err != nil {
		t.Errorf("pausing live reload on dev: %v", err)
	}
	f.drained(calTile)
	if _, err := f.do(ownerP, OpReloadNow, &ReloadNowRequest{Tile: calTile}); err != nil {
		t.Errorf("reload now, where live reload last followed dev: %v", err)
	}
	f.drained(calTile)
	if _, err := f.do(ownerP, OpResume, &ResumeRequest{Tile: calTile, Deployment: "dev"}); err != nil {
		t.Errorf("resuming onto dev: %v", err)
	}
	if f.mainTree(calTile) != tree {
		t.Error("an act on the editable deployment moved main")
	}
}

// covers D292 — stop following. An import that never had files gets them
// first, so the tile it becomes is one somebody can edit; the import's head
// goes, and nothing is served as import/main; a folder with somebody's
// files in it refuses the detach and keeps the import; a folder that was
// filled is left as the person has it.
func TestDetachFillsAnEmptyImport(t *testing.T) {
	ctx := context.Background()
	f := newImportFx(t, false)
	v1 := f.imported(calStatic)
	dir := filepath.Join(f.root, calTile)
	tree := f.mainTree(calTile)

	f.write(calTile+"/notes.md", "mine\n")
	err := f.p.DetachImport(ctx, calTile, "user:ana")
	if status, refusal, msg := refusalOf(err); status != http.StatusConflict || refusal != RefusalNotEmpty || !strings.Contains(msg, "it holds notes.md") {
		t.Fatalf("detaching with a stranger's file in the folder: %d %q %q", status, refusal, msg)
	}
	if rec := f.rec(calTile); rec.Import == nil || rec.Import.Seeded != nil {
		t.Fatalf("the refused detach changed the import: %+v", rec.Import)
	}
	if err := os.Remove(filepath.Join(dir, "notes.md")); err != nil {
		t.Fatal(err)
	}

	if err := f.p.DetachImport(ctx, calTile, "user:ana"); err != nil {
		t.Fatal(err)
	}
	rec := f.rec(calTile)
	if rec.Import != nil || f.mainTree(calTile) != tree || rec.LiveReload != "" {
		t.Fatalf("after detaching: %+v", rec)
	}
	if got := dirList(t, dir); got != ".git index.html xbin.json" {
		t.Fatalf("the folder after detaching: %s", got)
	}
	if got := f.tileGit(calTile, "rev-parse", "HEAD"); got != v1.Carrier {
		t.Errorf("the repository's HEAD is %s, want the import commit %s", got, v1.Carrier)
	}
	if got := f.viewHead(calTile); got != "" {
		t.Errorf("the view still serves import/main: %s", got)
	}
	if chain, _ := checkpoint.New(f.root).ImportChain(ctx, calTile, 0); len(chain) != 0 {
		t.Errorf("the store kept the import's head: %v", chain)
	}
	// an ordinary tile from here on: resume live reload on main, and no record is left
	if _, err := f.do(ownerP, OpResume, &ResumeRequest{Tile: calTile, Deployment: "main"}); err != nil {
		t.Fatalf("resuming live reload on main after detaching: %v", err)
	}
	if f.rec(calTile) != nil {
		t.Errorf("the tile kept a record: %+v", f.rec(calTile))
	}

	t.Run("a filled folder is the person's", func(t *testing.T) {
		f := newImportFx(t, false)
		f.imported(calStatic)
		f.add(&AddRequest{Tile: calTile, Deployment: "dev", Attach: true})
		f.write(calTile+"/mine.txt", "mine\n")
		f.write(calTile+"/index.html", "<h1>edited</h1>\n")
		head := f.tileGit(calTile, "rev-parse", "HEAD")
		if err := f.p.DetachImport(ctx, calTile, "user:ana"); err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(f.root, calTile)
		if b, _ := os.ReadFile(filepath.Join(dir, "index.html")); string(b) != "<h1>edited</h1>\n" {
			t.Errorf("detaching rewrote the person's file: %q", b)
		}
		if got := dirList(t, dir); got != ".git index.html mine.txt xbin.json" || f.tileGit(calTile, "rev-parse", "HEAD") != head {
			t.Errorf("detaching touched the folder: %s", got)
		}
		if rec := f.rec(calTile); rec.Import != nil || rec.LiveReload != "dev" {
			t.Errorf("after detaching: %+v", rec)
		}
	})
}
