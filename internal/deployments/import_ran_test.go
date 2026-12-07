package deployments

import (
	"context"
	"reflect"
	"testing"

	"github.com/xbin-dev/xbin/internal/checkpoint"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/util"
)

func ranCommits(vs []gitsrc.Version) []string {
	out := make([]string, len(vs))
	for i, v := range vs {
		out[i] = v.Commit
	}
	return out
}

// covers D289 D293 — the versions a tile may be rolled back to are those it
// ran from the source it follows now. A tile that stopped following one
// repository and follows another keeps the first one's installs in its
// deploy log; they are no versions of the second — its host may still hand
// those commits out (a fork shares its parent's) — and are not offered.
// Following the first one again offers them again.
func TestImportRanIsOfTheSourceItFollowsNow(t *testing.T) {
	ctx := context.Background()
	f := newImportFx(t, false)
	a1 := f.imported(map[string]string{"xbin.json": `{}`, "index.html": "<h1>a1</h1>\n"})
	a2 := f.update(2, map[string]string{"index.html": "<h1>a2</h1>\n"})
	if got := ranCommits(f.p.ImportRan(ctx, calTile)); len(got) != 2 || got[0] != a2.Commit || got[1] != a1.Commit {
		t.Fatalf("the versions it ran: %v, want %s then %s", got, a2.Commit[:7], a1.Commit[:7])
	}

	// stop following; follow another repository
	if err := f.p.DetachImport(ctx, calTile, "user:ana"); err != nil {
		t.Fatal(err)
	}
	other := gitsrc.Source{Spec: "example.com/fork/tiles/calendar", URL: "https://example.com/fork/tiles", Follow: gitsrc.Follow{Kind: gitsrc.FollowBranch, Name: "main"}}
	n := f.repoFor(calTile, 3, map[string]string{"index.html": "<h1>b1</h1>\n"})
	n.Source = other
	ans, err := f.attach(ownerP, n)
	if err != nil {
		t.Fatalf("following the other repository: %v", err)
	}
	if ans.Deploy != 0 {
		f.wait(calTile, ans.Deploy)
	}
	if rec := f.rec(calTile); rec.Import == nil || rec.Import.Spec != other.Spec {
		t.Fatalf("premise: it follows the other repository: %+v", rec.Import)
	}
	if got := ranCommits(f.p.ImportRan(ctx, calTile)); len(got) != 1 || got[0] != n.Fetched.Commit {
		t.Errorf("following %s, the versions it ran are %v, want its own %s alone", other.Spec, got, n.Fetched.Commit[:7])
	}

	// back to the first: its versions are its own again
	if err := f.p.DetachImport(ctx, calTile, "user:ana"); err != nil {
		t.Fatal(err)
	}
	back := f.repoFor(calTile, 4, map[string]string{"index.html": "<h1>a3</h1>\n"})
	ans, err = f.attach(ownerP, back)
	if err != nil {
		t.Fatal(err)
	}
	if ans.Deploy != 0 {
		f.wait(calTile, ans.Deploy)
	}
	if got := ranCommits(f.p.ImportRan(ctx, calTile)); len(got) != 3 || got[0] != back.Fetched.Commit || got[1] != a2.Commit || got[2] != a1.Commit {
		t.Errorf("following %s again, the versions it ran are %v", calSpec, got)
	}
}

// restage is what a fetch of v, a version fetched before, leaves in tile's
// stage: its commit's tree (the stage holds it) under a carrier of its own.
func (f *opsFx) restage(tile string, v gitsrc.Version) (gitsrc.Fetched, gitsrc.Stage) {
	f.t.Helper()
	st := ImportStage(f.root, tile)
	out := gitsrc.Fetched{Version: v, Ref: gitsrc.RefNext}
	out.Tree = f.git(st.Dir, "rev-parse", v.Commit+"^{tree}")
	carrier := f.git(st.Dir, "-c", "user.email=import@xbin.invalid", "-c", "user.name=xbin import", "commit-tree", out.Tree, "-m", "Import "+calSpec+"@"+v.Commit[:7])
	f.git(st.Dir, "update-ref", gitsrc.RefNext, carrier)
	return out, st
}

// loggedImports is the version each import entry of tile's main names in
// its deploy log, newest first ("" for one that names none).
func loggedImports(f *opsFx, tile string) []string {
	f.t.Helper()
	var out []string
	entries, _ := f.p.Log(context.Background(), tile, util.MainDeployment, 0, 0)
	for _, e := range entries {
		switch {
		case e.How != checkpoint.HowImport:
		case e.Import == nil:
			out = append(out, "")
		default:
			out = append(out, e.Import.Commit)
		}
	}
	return out
}

// covers D289 — each install's deploy-log entry names the version it
// installed, not its checkpoint's: versions A (files T1), B (T2), C (T2
// again: a commit, tagged v3, that leaves the folder as it was) and D (T1
// again) are two checkpoints, whose facts name A and B. C changes no file,
// so nothing is built or restarted, and it has an entry all the same.
// xbind restarts after D's swap and before its end: the journal keeps the
// version, and the entry written at boot names D. The versions it ran are
// D, C, B, A; a roll back by C's tag and one by A's commit id both go
// through, hold there, and their own entries name C and A.
func TestImportRanNamesEachInstallsVersion(t *testing.T) {
	ctx := context.Background()
	f := newImportFx(t, true)
	a := f.imported(map[string]string{"xbin.json": `{"runtime":"go"}`, "main.go": "package main\n"})
	b := f.update(2, map[string]string{"main.go": "package main\n\n// b\n"})

	deploys, changed := f.run.counts()
	c, st := f.realFetch(calTile, 3, nil)
	c.Tag = "v3"
	id, err := f.p.InstallImport(ctx, calTile, c, st, ImportInstall{})
	if err != nil || id == 0 || c.Tree != b.Tree {
		t.Fatalf("installing C, B's files at another commit: deploy %d, %v", id, err)
	}
	if e := f.wait(calTile, id); e.Result != resultOK || e.Import == nil || e.Import.Commit != c.Commit || e.Import.Tag != "v3" {
		t.Errorf("C's deploy: %+v import %+v", e, e.Import)
	}
	if d, ch := f.run.counts(); d != deploys || ch != changed {
		t.Errorf("the same files were built or restarted: %d deploys and %d restarts, were %d and %d", d, ch, deploys, changed)
	}
	if im := f.rec(calTile).Import; im.Current.Commit != c.Commit || f.mainTree(calTile) != b.Tree {
		t.Errorf("after C: current %s, main %s", im.Current.Commit, f.mainTree(calTile))
	}

	committed := make(chan error, 1)
	f.run.set(func(r *fakeRunner) { r.after, r.committed = make(chan struct{}), committed })
	d, st := f.realFetch(calTile, 4, map[string]string{"main.go": "package main\n"})
	if id, err = f.p.InstallImport(ctx, calTile, d, st, ImportInstall{}); err != nil || d.Tree != a.Tree {
		t.Fatalf("installing D, A's files again: %v", err)
	}
	if err := <-committed; err != nil {
		t.Fatalf("D's swap: %v", err)
	}
	// xbind stops here; the dead one's worker stays parked on its gate
	f.run.set(func(r *fakeRunner) { r.after, r.committed = nil, nil })
	f.bootReal()
	if e := f.wait(calTile, id); e.Result != resultOK || e.Import == nil || e.Import.Commit != d.Commit {
		t.Errorf("D's deploy, logged at boot: %+v import %+v", e, e.Import)
	}

	f.bootReal() // every entry read back from the log
	want := []string{d.Commit, c.Commit, b.Commit, a.Commit}
	if got := loggedImports(f, calTile); !reflect.DeepEqual(got, want) {
		t.Errorf("the log names %v, want D C B A %v", got, want)
	}
	if got := ranCommits(f.p.ImportRan(ctx, calTile)); !reflect.DeepEqual(got, want) {
		t.Errorf("the versions it ran: %v, want D C B A %v", got, want)
	}

	for _, rb := range []struct {
		to   string
		v    gitsrc.Fetched
		tree string
	}{{"v3", c, b.Tree}, {a.Commit, a, a.Tree}} {
		var v *gitsrc.Version
		for _, r := range f.p.ImportRan(ctx, calTile) {
			if r.Tag == rb.to || r.Commit == rb.to {
				v = &r
				break
			}
		}
		if v == nil || v.Commit != rb.v.Commit {
			t.Fatalf("roll back to %s: the version it ran is %+v, want %s", rb.to, v, rb.v.Commit[:7])
		}
		fetched, st := f.restage(calTile, *v)
		id, err := f.p.InstallImport(ctx, calTile, fetched, st, ImportInstall{By: "user:ana", Reviewed: true, Hold: &ImportHold{Why: "rolled back"}})
		if err != nil {
			t.Fatalf("roll back to %s: %v", rb.to, err)
		}
		if e := f.wait(calTile, id); e.Result != resultOK || e.Import == nil || e.Import.Commit != v.Commit || e.Import.Tag != v.Tag {
			t.Errorf("roll back to %s: %+v import %+v", rb.to, e, e.Import)
		}
		im := f.rec(calTile).Import
		if im.Current.Commit != v.Commit || im.Hold == nil || im.Hold.Commit != v.Commit || f.mainTree(calTile) != rb.tree {
			t.Errorf("after the roll back to %s: current %s hold %+v main %s", rb.to, im.Current.Commit, im.Hold, f.mainTree(calTile))
		}
		if got := loggedImports(f, calTile); len(got) == 0 || got[0] != v.Commit {
			t.Errorf("after the roll back to %s the log names %v", rb.to, got)
		}
	}
}

// covers D289 D293 — the source and folder a version was run from are the
// entry's, not its checkpoint's: the same files imported from two sources
// are one checkpoint, whose facts name the first source. A tile follows
// one repository at version v1, then another whose w2 has v1's very files:
// following the second, its versions are w2 and w1, and v1 is none of them;
// following the first again, w2 is no version of it.
func TestImportRanIsOfTheSourceItsEntryNames(t *testing.T) {
	ctx := context.Background()
	f := newImportFx(t, false)
	same := map[string]string{"xbin.json": `{}`, "index.html": "<h1>a</h1>\n"}
	v1 := f.imported(same)
	if err := f.p.DetachImport(ctx, calTile, "user:ana"); err != nil {
		t.Fatal(err)
	}
	other := gitsrc.Source{Spec: "example.com/fork/tiles/calendar", URL: "https://example.com/fork/tiles", Follow: gitsrc.Follow{Kind: gitsrc.FollowBranch, Name: "main"}}
	n := f.repoFor(calTile, 2, map[string]string{"index.html": "<h1>b</h1>\n"})
	n.Source = other
	ans, err := f.attach(ownerP, n)
	if err != nil || ans.Deploy == 0 {
		t.Fatalf("following the other repository: %+v, %v", ans, err)
	}
	f.wait(calTile, ans.Deploy)
	w2 := f.update(3, same)
	if w2.Tree != v1.Tree {
		t.Fatalf("premise: w2 has v1's files (%s, %s)", w2.Tree, v1.Tree)
	}
	if got := ranCommits(f.p.ImportRan(ctx, calTile)); len(got) != 2 || got[0] != w2.Commit || got[1] != n.Fetched.Commit {
		t.Errorf("following %s, the versions it ran are %v, want w2 %s and w1 %s", other.Spec, got, w2.Commit[:7], n.Fetched.Commit[:7])
	}

	if err := f.p.DetachImport(ctx, calTile, "user:ana"); err != nil {
		t.Fatal(err)
	}
	back := f.repoFor(calTile, 4, map[string]string{"index.html": "<h1>c</h1>\n"})
	if ans, err = f.attach(ownerP, back); err != nil || ans.Deploy == 0 {
		t.Fatalf("following the first again: %+v, %v", ans, err)
	}
	f.wait(calTile, ans.Deploy)
	if got := ranCommits(f.p.ImportRan(ctx, calTile)); len(got) != 2 || got[0] != back.Fetched.Commit || got[1] != v1.Commit {
		t.Errorf("following %s again, the versions it ran are %v, want %s and v1 %s", calSpec, got, back.Fetched.Commit[:7], v1.Commit[:7])
	}
}

// The review of 2026-12-07: a tile whose repository moved, followed there
// by a manager (MoveImport), keeps the versions it ran at the old address
// as its own — a roll back still reaches them — and nothing else: the
// record keeps its folder, what it follows, its policy and its hold, the
// old spec in movedFrom. A record that changed meanwhile isn't moved.
func TestMoveImportKeepsWhatItRanThere(t *testing.T) {
	ctx := context.Background()
	f := newImportFx(t, false)
	a1 := f.imported(map[string]string{"xbin.json": `{}`, "index.html": "<h1>a1</h1>\n"})
	a2 := f.update(2, map[string]string{"index.html": "<h1>a2</h1>\n"})
	before := f.rec(calTile).Import
	to := before.Source
	to.Spec, to.URL = "example.com/acme/renamed/calendar", "https://example.com/acme/renamed"
	if _, err := f.p.MoveImport(ctx, calTile, "user:ana", "https://example.com/elsewhere", to); err == nil {
		t.Fatal("moved a record that is at another address")
	}
	it, err := f.p.MoveImport(ctx, calTile, "user:ana", before.URL, to)
	if err != nil {
		t.Fatal(err)
	}
	im := it.Import
	if im.Spec != to.Spec || im.URL != to.URL || im.Folder != before.Folder || im.Follow != before.Follow || im.Current != before.Current ||
		!reflect.DeepEqual(im.MovedFrom, []string{before.Spec}) {
		t.Fatalf("%+v", im)
	}
	if got := ranCommits(f.p.ImportRan(ctx, calTile)); len(got) != 2 || got[0] != a2.Commit || got[1] != a1.Commit {
		t.Errorf("the versions it ran at the old address: %v", got)
	}
	// a settings change can't move it: only MoveImport does
	if _, err := f.p.SetImport(ctx, calTile, "user:ana", func(r *ImportRecord) error { r.URL = before.URL; return nil }); err == nil {
		t.Error("SetImport moved the source")
	}
	// a spec it was never at is no version of it (the record's movedFrom, nothing else)
	if _, err := f.p.SetImport(ctx, calTile, "user:ana", func(r *ImportRecord) error { r.MovedFrom = append(r.MovedFrom, "example.com/fork/tiles"); return nil }); err == nil {
		t.Error("SetImport wrote movedFrom: MoveImport alone does")
	}
}
