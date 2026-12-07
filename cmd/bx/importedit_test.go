package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/checkpoint"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/gitsrc/gittest"
)

// realImport is xbind's side of an imported tile, without a daemon: the
// source fetched over HTTP by internal/gitsrc into a stage, each version
// recorded in the checkpoint store, the import's head moved to it and the
// view repository refreshed — what an install does (deployments), so the
// commits a work tree gets are the ones xbind really writes.
type realImport struct {
	t      *testing.T
	root   string
	tile   string
	remote *gitsrc.Remote
	store  *checkpoint.Store
	src    gitsrc.Source
	stage  gitsrc.Stage
}

func newRealImport(t *testing.T, f *upFixture, tile, folder string) *realImport {
	t.Helper()
	root := filepath.Join(t.TempDir(), "ws")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	ri := &realImport{t: t, root: root, tile: tile, remote: gitsrc.New(root), store: checkpoint.New(root)}
	ri.remote.PrivateHosts = func() bool { return true } // the test's repository is served from this machine
	res, err := ri.remote.Resolve(context.Background(), f.repo.URL+"//"+folder, "")
	if err != nil {
		t.Fatalf("resolving the source: %v", err)
	}
	ri.src = res.Source
	if ri.stage, err = ri.remote.NewStage("tile"); err != nil {
		t.Fatal(err)
	}
	return ri
}

// install fetches commit, records it, and answers its import commit: the
// one the view repository serves as import/main from then on.
func (ri *realImport) install(commit string) string {
	ri.t.Helper()
	ctx := context.Background()
	fetched, err := ri.remote.Fetch(ctx, ri.stage, ri.src, commit)
	if err != nil {
		ri.t.Fatalf("fetching %s: %v", commit[:7], err)
	}
	_, err = ri.store.RecordImport(ctx, checkpoint.ImportRequest{Tile: ri.tile, Stage: ri.stage.Dir, Ref: fetched.Ref, Tree: fetched.Tree, By: "xbind", Create: true,
		ImportFacts: checkpoint.ImportFacts{Source: ri.src.Spec, Commit: fetched.Commit, Folder: ri.src.Folder, Subject: fetched.Subject}})
	if err != nil {
		ri.t.Fatalf("recording %s: %v", commit[:7], err)
	}
	head, err := ri.store.ImportHead(ctx, ri.tile, fetched.Commit)
	if err != nil {
		ri.t.Fatal(err)
	}
	if err := ri.store.RefreshView(ctx, ri.tile, checkpoint.Pins{Primary: "main", Trees: map[string]string{"main": fetched.Tree}, Import: head}); err != nil {
		ri.t.Fatal(err)
	}
	return head
}

// dir is the tile's directory in the workspace.
func (ri *realImport) dir() string { return filepath.Join(ri.root, filepath.FromSlash(ri.tile)) }

// fetchImport is `git fetch xbin-deploy` in the tile's directory: the
// session's refspec, from the view repository the remote serves.
func (ri *realImport) fetchImport() {
	ri.t.Helper()
	upMust(ri.t, ri.dir(), nil, nil, "fetch", "-q", ri.store.ViewDir(ri.tile), "+refs/heads/import/*:refs/import/*")
}

// covers D292 — the editable deployment's road back to the repository, with
// the commits xbind itself makes. A folder of a repository is imported at
// v1 (fetched over HTTP), the tile's folder is filled from it, v2 is
// installed and merged in as a fast-forward, the person changes a file and
// commits, and `bx import upstream` finds the import commit — the second of
// the chain, a carrier with a parent — replays the commit onto the upstream
// commit it names and pushes a branch.
func TestImportUpstreamFromAFilledWorkTree(t *testing.T) {
	f := newUpFixture(t, gittest.Options{})
	ri := newRealImport(t, f, "apps/calendar", "tiles/calendar")
	i1 := ri.install(f.v1)
	wt := ri.dir()
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := ri.store.Seed(context.Background(), checkpoint.SeedRequest{Tile: ri.tile, WorkTree: wt, Commit: i1}); err != nil {
		t.Fatal(err)
	}
	if got := upMust(t, wt, nil, nil, "rev-list", "--all"); got != i1 {
		t.Fatalf("the filled work tree holds more than its import commit:\n%s", got)
	}
	if got, want := upMust(t, wt, nil, nil, "rev-parse", "HEAD^{tree}"), f.repo.Tree(t, f.v1, "tiles/calendar"); got != want {
		t.Fatalf("the import commit's tree is %s, the folder's at that commit %s", got, want)
	}
	// nothing to send yet, and the command says so from the trailers alone
	if r := runUp(t, wt, nil, "--yes"); r.code == 0 || !strings.Contains(r.err, "nothing to send") {
		t.Fatalf("a work tree with no commits of its own: %s", r)
	}

	i2 := ri.install(f.v2)
	ri.fetchImport()
	upMust(t, wt, nil, nil, "merge", "-q", "--ff-only", "import/main")
	if got := upMust(t, wt, nil, nil, "rev-parse", "HEAD"); got != i2 {
		t.Fatalf("the fast-forward landed on %s, want %s", got, i2)
	}
	if got := upMust(t, wt, nil, nil, "rev-parse", "HEAD^"); got != i1 {
		t.Fatalf("the second import commit's parent is %s, want the first %s", got, i1)
	}

	upWrite(t, wt, map[string]string{"index.html": "a\nB\nc\n"})
	c1 := commitAs(t, wt, "calendar: capital B\n", 1)
	r := runUp(t, wt, nil, "--yes")
	if r.code != 0 || !strings.Contains(r.out, "Imported version: "+f.v2[:7]) || !strings.Contains(r.out, c1[:7]+" calendar: capital B") || !strings.Contains(r.out, "Pushed 1 commit") {
		t.Fatal(r)
	}
	head := f.repo.Head(t, "xbin/calendar")
	if p := f.repo.Git(t, nil, "rev-parse", head+"~1"); p != f.v2 {
		t.Errorf("replayed onto %s, not the imported %s", p, f.v2)
	}
	if got, want := f.repo.Tree(t, head, "tiles/calendar"), upMust(t, wt, nil, nil, "rev-parse", "HEAD^{tree}"); got != want {
		t.Errorf("the folder at the pushed branch is %s, the work tree's %s", got, want)
	}
}

// covers D292 — a tile that existed before it followed the repository. Its
// own repository shares no history with the import, so there is nothing to
// send from; one merge that allows unrelated histories links it, and from
// then on its commits go to the repository as a filled tree's do.
func TestImportUpstreamFromAnAdoptedWorkTree(t *testing.T) {
	f := newUpFixture(t, gittest.Options{})
	ri := newRealImport(t, f, "apps/calendar", "tiles/calendar")
	wt := ri.dir()
	// the tile as it stood: the files the repository has at v2, in a
	// repository of its own with two commits
	upWrite(t, wt, map[string]string{"xbin.json": "{\"name\":\"cal\"}\n", "index.html": "a\nb\nc\n", "old.js": "let old = 1\n", "gone.txt": "bye\n",
		"img/dot.bin": "\x00\x01\x02\xff", "notes.md": "v2 notes\n"})
	if err := os.WriteFile(filepath.Join(wt, "run.sh"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	upMust(t, wt, nil, nil, "init", "-q", "-b", "main")
	commitAs(t, wt, "initial commit\n", 1)
	upWrite(t, wt, map[string]string{"own.js": "export const own = 1\n"})
	commitAs(t, wt, "calendar: a module of its own\n", 2)

	ri.install(f.v2) // it follows the repository now
	if r := runUp(t, wt, nil, "--yes"); r.code == 0 || !strings.Contains(r.err, "wasn't made from an import") {
		t.Fatalf("an adopted work tree before it is linked: %s", r)
	}
	ri.fetchImport()
	cmdEnv := []string{"GIT_AUTHOR_DATE=@1767300300 +0100", "GIT_COMMITTER_DATE=@1767300300 +0100"}
	upMust(t, wt, nil, cmdEnv, "merge", "-q", "--no-edit", "--allow-unrelated-histories", "import/main")
	upWrite(t, wt, map[string]string{"index.html": "a\nB\nc\n"})
	commitAs(t, wt, "calendar: capital B\n", 6)

	r := runUp(t, wt, nil, "--yes", "--branch", "xbin/own")
	if r.code != 0 || !strings.Contains(r.out, "Imported version: "+f.v2[:7]) {
		t.Fatal(r)
	}
	head := f.repo.Head(t, "xbin/own")
	if p := f.repo.Git(t, nil, "rev-parse", head+"~1"); p != f.v2 {
		t.Errorf("the tile's changes were put onto %s, not the imported %s", p, f.v2)
	}
	if got, want := f.repo.Tree(t, head, "tiles/calendar"), upMust(t, wt, nil, nil, "rev-parse", "HEAD^{tree}"); got != want {
		t.Errorf("the folder at the pushed branch is %s, the work tree's %s", got, want)
	}
	ns := f.repo.Git(t, nil, "diff", "--name-status", f.v2, head)
	if !strings.Contains(ns, "A\ttiles/calendar/own.js") || !strings.Contains(ns, "M\ttiles/calendar/index.html") {
		t.Errorf("what the branch changes:\n%s", ns)
	}
}
