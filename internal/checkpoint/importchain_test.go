package checkpoint

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// carried is stage with the carrier commit a real fetch writes (internal/
// gitsrc, carrier.go): `xbin import <import@xbin.invalid>` at a date of the
// version's own, the message `Import <spec>@<short>`, the subject, and the
// three trailers. n numbers the version: its date and its subject.
func carried(t *testing.T, s *Store, name string, n int, files map[string]string) staged {
	t.Helper()
	st := stage(t, s, name, files, "")
	date := fmt.Sprintf("@%d +0100", 1767225600+n*60)
	msg := fmt.Sprintf("Import example.com/acme/%s@%s\n\nVersion %d\n\nXbin-Import-Source: example.com/acme/%s\nXbin-Import-Commit: %s\nXbin-Import-Folder: .\n",
		name, st.commit[:7], n, name, st.commit)
	cmd := exec.Command("git", "commit-tree", st.tree)
	cmd.Dir = st.dir
	cmd.Stdin = strings.NewReader(msg)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=xbin import", "GIT_AUTHOR_EMAIL=import@xbin.invalid", "GIT_AUTHOR_DATE="+date,
		"GIT_COMMITTER_NAME=xbin import", "GIT_COMMITTER_EMAIL=import@xbin.invalid", "GIT_COMMITTER_DATE="+date)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("carrier commit: %v", err)
	}
	st.carrier = strings.TrimSpace(string(out))
	hostGit(t, st.dir, "update-ref", "refs/xbin/import/next", st.carrier)
	return st
}

// install records st as a version of tilePath and moves the import's head to
// it, as an install does.
func install(t *testing.T, s *Store, tilePath string, st staged) string {
	t.Helper()
	hostGit(t, st.dir, "update-ref", "refs/xbin/import/next", st.carrier) // the stage as that version's fetch left it
	if _, err := s.RecordImport(context.Background(), st.request(tilePath)); err != nil {
		t.Fatal(err)
	}
	head, err := s.ImportHead(context.Background(), tilePath, st.commit)
	if err != nil {
		t.Fatal(err)
	}
	return head
}

func rawCommit(t *testing.T, s *Store, tilePath, id string) string {
	t.Helper()
	return storeGit(t, s, tilePath, "cat-file", "commit", id)
}

// covers D292 — the import commits. The first version's is its carrier
// itself; each later one is its carrier with one parent line more and not a
// byte else; asking again changes nothing; a roll back moves the head to the
// commit the chain already holds, and the next version's parent is that one;
// the same versions in the same order make the same ids in another store.
func TestImportChain(t *testing.T) {
	needGit(t)
	s, _ := testStore(t)
	const tilePath = "apps/cal"
	ctx := context.Background()
	v1 := carried(t, s, "cal", 1, map[string]string{"index.html": "<h1>v1</h1>\n"})
	v2 := carried(t, s, "cal", 2, map[string]string{"index.html": "<h1>v2</h1>\n"})
	v3 := carried(t, s, "cal", 3, map[string]string{"index.html": "<h1>v3</h1>\n", "a.js": "export {}\n"})

	i1 := install(t, s, tilePath, v1)
	if i1 != v1.carrier {
		t.Fatalf("the first import commit is %s, want the carrier itself %s", i1, v1.carrier)
	}
	i2 := install(t, s, tilePath, v2)
	want := strings.Replace(rawCommit(t, s, tilePath, v2.carrier), "\n", "\nparent "+i1+"\n", 1)
	if got := rawCommit(t, s, tilePath, i2); got != want {
		t.Fatalf("the second import commit:\n%s\nwant the carrier with one parent line:\n%s", got, want)
	}
	i3 := install(t, s, tilePath, v3)
	if p := strings.TrimSpace(storeGit(t, s, tilePath, "rev-parse", i3+"^")); p != i2 {
		t.Fatalf("the third's parent is %s, want %s", p, i2)
	}
	if tr := strings.TrimSpace(storeGit(t, s, tilePath, "rev-parse", i3+"^{tree}")); tr != v3.tree {
		t.Fatalf("the third's tree is %s, want the folder's %s", tr, v3.tree)
	}

	// asked again: the same commit, and nothing written
	loose := looseObjects(t, s.Dir(tilePath))
	if again, err := s.ImportHead(ctx, tilePath, v3.commit); err != nil || again != i3 {
		t.Fatalf("asked again: %s, %v", again, err)
	}
	if now := looseObjects(t, s.Dir(tilePath)); now != loose {
		t.Errorf("asking for the head's own version wrote %d objects", now-loose)
	}
	chain, err := s.ImportChain(ctx, tilePath, 0)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(chain) != fmt.Sprint([]ImportCommit{{i3, v3.commit}, {i2, v2.commit}, {i1, v1.commit}}) {
		t.Fatalf("the chain reads %v", chain)
	}
	if short, _ := s.ImportChain(ctx, tilePath, 2); len(short) != 2 || short[0].ID != i3 {
		t.Errorf("a chain read of two: %v", short)
	}

	// a roll back: the head moves to the commit the chain holds
	if back, err := s.ImportHead(ctx, tilePath, v1.commit); err != nil || back != i1 {
		t.Fatalf("rolled back to the first version: %s, %v, want %s", back, err, i1)
	}
	// the next install's parent is what main ran: the second version on the
	// first is the commit it always was, the third on the first a new one
	if again, err := s.ImportHead(ctx, tilePath, v2.commit); err != nil || again != i2 {
		t.Fatalf("the second version again: %s, %v, want %s", again, err, i2)
	}
	if _, err := s.ImportHead(ctx, tilePath, v1.commit); err != nil {
		t.Fatal(err)
	}
	i3b, err := s.ImportHead(ctx, tilePath, v3.commit)
	if err != nil || i3b == i3 {
		t.Fatalf("the third version on the first: %s, %v", i3b, err)
	}
	if p := strings.TrimSpace(storeGit(t, s, tilePath, "rev-parse", i3b+"^")); p != i1 {
		t.Errorf("its parent is %s, want the first import commit %s", p, i1)
	}

	// another store, the same versions in the same order: the same ids
	o, _ := testStore(t)
	for i, st := range []staged{v1, v2, v3} {
		req := st.request(tilePath)
		req.Stage = filepath.Join(o.Root, ".xbin", "imports", "cal.git")
		if i == 0 {
			if err := os.MkdirAll(filepath.Dir(req.Stage), 0o755); err != nil {
				t.Fatal(err)
			}
			hostGit(t, filepath.Dir(req.Stage), "clone", "-q", "--bare", st.dir, req.Stage)
		}
		hostGit(t, req.Stage, "update-ref", "refs/xbin/import/next", st.carrier)
		if _, err := o.RecordImport(ctx, req); err != nil {
			t.Fatal(err)
		}
		head, err := o.ImportHead(ctx, tilePath, st.commit)
		if err != nil || head != []string{i1, i2, i3}[i] {
			t.Fatalf("another store's import commit %d: %s, %v, want %s", i+1, head, err, []string{i1, i2, i3}[i])
		}
	}

	// refused: a version the store never recorded, a tile without a store
	if _, err := s.ImportHead(ctx, tilePath, strings.Repeat("ab", 20)); err == nil || !strings.Contains(err.Error(), "doesn't keep that version") {
		t.Errorf("an unknown version: %v", err)
	}
	if _, err := s.ImportHead(ctx, "apps/none", v1.commit); !errors.Is(err, ErrNoStore) {
		t.Errorf("a tile without a store: %v", err)
	}
	if got, err := s.ImportChain(ctx, "apps/none", 0); err != nil || got != nil {
		t.Errorf("the chain of a tile without a store: %v, %v", got, err)
	}

	// stop following: the head goes, and a tile that follows again starts over
	if err := s.DropImportHead(ctx, tilePath); err != nil {
		t.Fatal(err)
	}
	if refs := storeRefs(t, s, tilePath, importMain); len(refs) != 0 {
		t.Errorf("the head stayed: %v", refs)
	}
	if err := s.DropImportHead(ctx, tilePath); err != nil {
		t.Errorf("dropping no head: %v", err)
	}
	if fresh, err := s.ImportHead(ctx, tilePath, v3.commit); err != nil || fresh != v3.carrier {
		t.Errorf("a chain started again: %s, %v, want the carrier %s", fresh, err, v3.carrier)
	}
}

// covers D292 — two versions with one tree (a commit that changed another
// folder of the repository) are two import commits; a carrier that isn't the
// plain commit a fetch writes never enters a chain; the fixture's carrier
// without trailers still makes one, and asking twice makes it once.
func TestImportChainOddCarriers(t *testing.T) {
	needGit(t)
	s, _ := testStore(t)
	const tilePath = "apps/cal"
	ctx := context.Background()
	v1 := carried(t, s, "cal", 1, map[string]string{"index.html": "<h1>v1</h1>\n"})
	v2 := carried(t, s, "cal", 2, map[string]string{}) // the upstream's next commit, the folder unchanged
	if v1.tree != v2.tree || v1.commit == v2.commit {
		t.Fatalf("the fixture: trees %s %s, commits %s %s", v1.tree, v2.tree, v1.commit, v2.commit)
	}
	i1, i2 := install(t, s, tilePath, v1), install(t, s, tilePath, v2)
	if i1 == i2 || strings.TrimSpace(storeGit(t, s, tilePath, "rev-parse", i2+"^")) != i1 {
		t.Fatalf("the same tree at a later commit: %s then %s", i1, i2)
	}

	// no trailers: found by its bytes at the head, so made once
	plain := stage(t, s, "cal", map[string]string{"index.html": "<h1>v3</h1>\n"}, "")
	p1 := install(t, s, tilePath, plain)
	if again, err := s.ImportHead(ctx, tilePath, plain.commit); err != nil || again != p1 {
		t.Fatalf("a carrier without trailers, asked twice: %s then %s, %v", p1, again, err)
	}

	// a signed, or otherwise decorated, commit is no carrier
	odd := carried(t, s, "cal", 4, map[string]string{"index.html": "<h1>v4</h1>\n"})
	raw := hostGit(t, odd.dir, "cat-file", "commit", odd.carrier)
	raw = strings.Replace(raw, "\n\n", "\nencoding latin1\n\n", 1)
	cmd := exec.Command("git", "hash-object", "-t", "commit", "-w", "--stdin")
	cmd.Dir, cmd.Stdin = odd.dir, strings.NewReader(raw)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	hostGit(t, odd.dir, "update-ref", "refs/xbin/import/next", strings.TrimSpace(string(out)))
	if _, err := s.RecordImport(ctx, odd.request(tilePath)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ImportHead(ctx, tilePath, odd.commit); err == nil || !strings.Contains(err.Error(), "isn't a carrier commit") {
		t.Fatalf("a commit with another header joined the chain: %v", err)
	}
	if head := strings.TrimSpace(storeGit(t, s, tilePath, "rev-parse", importMain)); head != p1 {
		t.Errorf("the refused version moved the head to %s", head)
	}
}

// covers D292 — the chain outlives the collection of its versions'
// checkpoints (one ref keeps it), the view repository serves its head as
// import/main with the versions behind it, and a purge of a checkpoint the
// chain holds drops the head, so the purged tree's objects go.
func TestImportChainRetentionViewAndPurge(t *testing.T) {
	needGit(t)
	s, _ := testStore(t)
	const tilePath = "apps/cal"
	ctx := context.Background()
	now := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	v1 := carried(t, s, "cal", 1, map[string]string{"index.html": "<h1>v1</h1>\n", "old.txt": "only in the first version\n"})
	v2 := carried(t, s, "cal", 2, map[string]string{"index.html": "<h1>v2</h1>\n", "old.txt": "changed\n"})
	i1, i2 := install(t, s, tilePath, v1), install(t, s, tilePath, v2)

	// the view: import/main is the head, its history the chain; no other ref
	pins := Pins{Primary: "main", Trees: map[string]string{"main": v2.tree}, Import: i2}
	if err := s.RefreshView(ctx, tilePath, pins); err != nil {
		t.Fatal(err)
	}
	view := s.ViewDir(tilePath)
	if got := strings.Fields(hostGit(t, view, "for-each-ref", "--format=%(refname)")); strings.Join(got, " ") != "refs/heads/deploy/main refs/heads/import/main" {
		t.Fatalf("the view's refs: %v", got)
	}
	if got := strings.Fields(hostGit(t, view, "rev-list", "refs/heads/import/main")); strings.Join(got, " ") != i2+" "+i1 {
		t.Fatalf("import/main's history in the view: %v", got)
	}
	if info, err := os.ReadFile(filepath.Join(view, "info", "refs")); err != nil || !strings.Contains(string(info), i2+"\trefs/heads/import/main") {
		t.Errorf("info/refs doesn't list import/main: %q, %v", info, err)
	}
	// a head that isn't the one asked for fails the refresh, and the view stays
	bad := pins
	bad.Import = i1
	if err := s.RefreshView(ctx, tilePath, bad); err == nil || !strings.Contains(err.Error(), "isn't the commit the view was asked to show") {
		t.Errorf("a refresh for another head: %v", err)
	}
	if got := strings.TrimSpace(hostGit(t, view, "rev-parse", "refs/heads/import/main")); got != i2 {
		t.Errorf("the failed refresh moved the view's import/main to %s", got)
	}
	// without Import: no such ref
	if err := s.RefreshView(ctx, tilePath, Pins{Primary: "main", Trees: pins.Trees}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Fields(hostGit(t, view, "for-each-ref", "--format=%(refname)")); strings.Join(got, " ") != "refs/heads/deploy/main" {
		t.Errorf("a view without an import shows %v", got)
	}

	// two days on, GC takes the first version's checkpoint; the chain stays whole
	now = now.Add(48 * time.Hour)
	if err := s.GC(ctx, tilePath, func() []string { return []string{v2.tree} }); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, tilePath, v1.tree); !errors.Is(err, ErrUnknownCheckpoint) {
		t.Fatalf("the first version's checkpoint after GC: %v", err)
	}
	if got := strings.Fields(storeGit(t, s, tilePath, "rev-list", importMain)); strings.Join(got, " ") != i2+" "+i1 {
		t.Fatalf("the chain after GC: %v", got)
	}
	storeGit(t, s, tilePath, "cat-file", "-e", i1+":old.txt") // its files too
	storeGit(t, s, tilePath, "fsck", "--connectivity-only", importMain)

	// a purge of a tree the chain holds: recorded again (as a diff does),
	// then purged — the head goes with it, and so do the tree's own objects
	hostGit(t, v1.dir, "update-ref", "refs/xbin/import/next", v1.carrier)
	if _, err := s.RecordImport(ctx, v1.request(tilePath)); err != nil {
		t.Fatal(err)
	}
	blob := strings.TrimSpace(storeGit(t, s, tilePath, "rev-parse", i1+":old.txt"))
	if _, err := s.Purge(ctx, tilePath, v1.tree, func() []string { return []string{v2.tree} }); err != nil {
		t.Fatal(err)
	}
	if refs := storeRefs(t, s, tilePath, importMain); len(refs) != 0 {
		t.Fatalf("the head stayed after a purge of a tree in its history: %v", refs)
	}
	cmd := exec.Command("git", "--git-dir="+s.Dir(tilePath), "cat-file", "-e", blob)
	if cmd.Run() == nil {
		t.Error("the purged version's file is still in the store")
	}
	// the chain starts again from what main runs
	if head, err := s.ImportHead(ctx, tilePath, v2.commit); err != nil || head != v2.carrier {
		t.Errorf("the chain after the purge: %s, %v, want the carrier %s", head, err, v2.carrier)
	}
	// a purge of a tree the chain doesn't hold leaves the head
	src := tile(t, s, tilePath, map[string]string{"index.html": "<h1>mine</h1>\n"})
	mine := capture(t, s, src, false)
	if _, err := s.Purge(ctx, tilePath, mine.Hash, nil); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(storeGit(t, s, tilePath, "rev-parse", importMain)); got != v2.carrier {
		t.Errorf("a purge of another checkpoint moved the head to %q", got)
	}
}
