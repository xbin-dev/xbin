package deployments

import (
	"context"
	"testing"

	"github.com/xbin-dev/xbin/internal/gitsrc"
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
