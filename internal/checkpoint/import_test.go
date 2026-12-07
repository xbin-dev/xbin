package checkpoint

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// staged is one version in a stage: what a fetch leaves there.
type staged struct {
	dir      string // the stage, a bare repository under the workspace root
	tree     string // the folder's tree
	commit   string // the upstream commit
	carrier  string // the stage's carrier commit, at refs/xbin/import/next
	upstream string // the repository the version came from (a work tree)
}

// stage builds a stage for tile under s.Root as a fetch does, with host git:
// files are committed in a repository of their own (the upstream), that
// commit is fetched into a bare repository at .xbin/imports/<name>.git, and
// a parentless carrier commit of folder's tree ("" is the root) is put at
// refs/xbin/import/next. An existing stage and upstream are reused: a second
// call is the next version.
func stage(t *testing.T, s *Store, name string, files map[string]string, folder string) staged {
	t.Helper()
	up := filepath.Join(s.Root, "..", "upstream-"+name)
	fresh := false
	if _, err := os.Stat(up); err != nil {
		fresh = true
	}
	for rel, body := range files {
		p := filepath.Join(up, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if fresh {
		hostGit(t, up, "init", "-q", "-b", "main")
	}
	hostGit(t, up, "add", "-A")
	hostGit(t, up, "-c", "user.email=a@example.com", "-c", "user.name=Ana", "commit", "-q", "--allow-empty", "-m", "Version "+fmt.Sprint(len(files)))
	st := staged{dir: filepath.Join(s.Root, ".xbin", "imports", name+".git"), upstream: up}
	st.commit = strings.TrimSpace(hostGit(t, up, "rev-parse", "HEAD"))
	if _, err := os.Stat(st.dir); err != nil {
		if err := os.MkdirAll(st.dir, 0o755); err != nil {
			t.Fatal(err)
		}
		hostGit(t, st.dir, "init", "-q", "--bare")
	}
	hostGit(t, st.dir, "fetch", "-q", up, "HEAD")
	spec := "FETCH_HEAD^{tree}"
	if folder != "" {
		spec = "FETCH_HEAD:" + folder
	}
	st.tree = strings.TrimSpace(hostGit(t, st.dir, "rev-parse", spec))
	st.carrier = strings.TrimSpace(hostGit(t, st.dir, "-c", "user.email=import@xbin.invalid", "-c", "user.name=xbin import",
		"commit-tree", st.tree, "-m", "Import example.com/acme/"+name+"@"+st.commit[:7]))
	hostGit(t, st.dir, "update-ref", "refs/xbin/import/next", st.carrier)
	return st
}

func (st staged) request(tilePath string) ImportRequest {
	return ImportRequest{Tile: tilePath, Stage: st.dir, Ref: "refs/xbin/import/next", Tree: st.tree, By: "xbind", Create: true,
		ImportFacts: ImportFacts{Source: "example.com/acme/tiles", Commit: st.commit, Subject: "Fix the week view",
			Committed: time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)}}
}

func storeRefs(t *testing.T, s *Store, tilePath, prefix string) []string {
	t.Helper()
	return strings.Fields(storeGit(t, s, tilePath, "for-each-ref", "--format=%(refname)", prefix))
}

// covers D288 — a checkpoint recorded from a stage: the tree of the stage's
// commit, admitted as a capture's is, feed import, with what it was recorded
// from read back from the store; its git view is the tree itself; the
// stage's commit is kept per version. Neither the store's persistent index
// nor the tile's capture rate is touched, and nothing of the tile's
// directory is read: it doesn't exist here.
func TestRecordImport(t *testing.T) {
	needGit(t)
	s, _ := testStore(t)
	const tilePath = "apps/cal"
	st := stage(t, s, "cal", map[string]string{"xbin.json": `{"runtime":"static"}`, "index.html": "<h1>v1</h1>\n", "lib/a.js": "export {}\n"}, "")
	req := st.request(tilePath)
	req.Tag, req.Subject = "v1.2.0", "Fix the week view\nand a body\x07"
	res, err := s.RecordImport(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if !res.New || res.Hash != st.tree || res.Feed != FeedImport || res.By != "xbind" || res.ID != "c:"+st.tree[:7] {
		t.Fatalf("result: %+v", res.Checkpoint)
	}
	want := map[string]entry{
		"xbin.json":  {"100644", `{"runtime":"static"}`},
		"index.html": {"100644", "<h1>v1</h1>\n"},
		"lib/a.js":   {"100644", "export {}\n"},
	}
	if got := treeOf(t, s, tilePath, res.Hash); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("the checkpoint holds %v, want %v", got, want)
	}
	if view := strings.TrimSpace(storeGit(t, s, tilePath, "rev-parse", "refs/xbin/views/"+st.tree+"^{tree}")); view != st.tree {
		t.Errorf("the git view's tree is %s, want the checkpoint's own %s", view, st.tree)
	}
	if got := strings.TrimSpace(storeGit(t, s, tilePath, "rev-parse", ImportVersionRef(st.commit))); got != st.carrier {
		t.Errorf("the version's ref names %s, want the stage's commit %s", got, st.carrier)
	}
	if _, err := os.Lstat(filepath.Join(s.Dir(tilePath), "index")); err == nil {
		t.Error("an import wrote the store's persistent index, which is the work tree's")
	}
	if _, err := os.Lstat(filepath.Join(s.Dir(tilePath), "quarantine")); err == nil {
		t.Error("the quarantine stayed")
	}
	if _, err := os.Lstat(filepath.Join(s.Root, filepath.FromSlash(tilePath))); err == nil {
		t.Error("recording an import made the tile's directory")
	}

	// read back by a store that never recorded it
	s.forget(tilePath)
	cp, err := s.Get(context.Background(), tilePath, st.tree)
	if err != nil {
		t.Fatal(err)
	}
	wantFacts := ImportFacts{Source: "example.com/acme/tiles", Commit: st.commit, Tag: "v1.2.0", Subject: "Fix the week view",
		Committed: time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)}
	if cp.Feed != FeedImport || cp.Import == nil || *cp.Import != wantFacts {
		t.Errorf("read back: feed %q, facts %+v, want %+v", cp.Feed, cp.Import, wantFacts)
	}

	// the same version again: nothing new, nothing refused, and far past the
	// capture rate's burst
	for i := 0; i < 2*s.Caps.Burst; i++ {
		again, err := s.RecordImport(context.Background(), req)
		if err != nil || again.New || again.Hash != st.tree {
			t.Fatalf("recording it again (%d): %+v, %v", i, again, err)
		}
	}
	if _, ok := s.take(tilePath, s.Caps, false); !ok {
		t.Error("imports spent the tile's capture rate")
	}

	// it materializes and is served as any checkpoint
	root, err := s.Materialize(tilePath, st.tree)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(root, "lib", "a.js")); err != nil || string(b) != "export {}\n" {
		t.Errorf("materialized lib/a.js: %q, %v", b, err)
	}
	if err := s.RefreshView(context.Background(), tilePath, Pins{Primary: "main", Trees: map[string]string{"main": st.tree}}); err != nil {
		t.Errorf("the view repository of an import: %v", err)
	}
}

// covers D288 — a folder import's checkpoint is that folder's tree alone,
// and a later commit that leaves the folder as it was is the same
// checkpoint: nothing new is recorded but that version's commit.
func TestRecordImportFolder(t *testing.T) {
	needGit(t)
	s, _ := testStore(t)
	const tilePath = "apps/cal"
	files := map[string]string{"README.md": "a monorepo\n", "tiles/calendar/index.html": "<h1>cal</h1>\n", "tiles/mail/index.html": "<h1>mail</h1>\n"}
	v1 := stage(t, s, "mono", files, "tiles/calendar")
	req := v1.request(tilePath)
	req.Folder = "tiles/calendar"
	res, err := s.RecordImport(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if got := treeOf(t, s, tilePath, res.Hash); len(got) != 1 || got["index.html"].body != "<h1>cal</h1>\n" {
		t.Fatalf("the checkpoint holds %v, want the folder's one file", got)
	}
	if res.Import == nil || res.Import.Folder != "tiles/calendar" {
		t.Errorf("facts %+v, want the folder", res.Import)
	}

	v2 := stage(t, s, "mono", map[string]string{"tiles/mail/index.html": "<h1>mail 2</h1>\n"}, "tiles/calendar")
	if v2.tree != v1.tree || v2.commit == v1.commit {
		t.Fatalf("premise: the second version changes another folder only (%s %s)", v1.tree, v2.tree)
	}
	req2 := v2.request(tilePath)
	req2.Folder = "tiles/calendar"
	res2, err := s.RecordImport(context.Background(), req2)
	if err != nil || res2.New || res2.Hash != v1.tree {
		t.Fatalf("the unchanged folder at the next commit: %+v, %v", res2, err)
	}
	if res2.Import == nil || res2.Import.Commit != v1.commit {
		t.Errorf("the checkpoint's facts %+v, want its first version's (%s)", res2.Import, v1.commit)
	}
	refs := storeRefs(t, s, tilePath, importVersions)
	if len(refs) != 2 {
		t.Errorf("version refs %v, want both commits'", refs)
	}
	// nothing of the other folders reached the store
	if out := storeGit(t, s, tilePath, "cat-file", "--batch-all-objects", "--batch-check"); strings.Count(out, " blob ") != 1 {
		t.Errorf("the store holds blobs beyond the folder's:\n%s", out)
	}
}

// covers D288 — what an import record refuses, each leaving the store as it
// was (a first record: no store at all): a tree other than the one named, a
// commit with a parent, a submodule, a tree over the caps, a stage outside
// the workspace; and no store is made without Create.
func TestRecordImportRefusals(t *testing.T) {
	needGit(t)
	ctx := context.Background()
	const tilePath = "apps/cal"
	files := map[string]string{"index.html": "<h1>v1</h1>\n", "a/b.txt": "b\n"}
	noStore := func(t *testing.T, s *Store) {
		t.Helper()
		if s.Exists(tilePath) {
			t.Error("a refused first import left a store")
		}
		if _, err := os.Lstat(filepath.Join(s.Root, "data", "checkpoints")); err == nil {
			t.Error("a refused first import left data/checkpoints")
		}
	}
	t.Run("another tree", func(t *testing.T) {
		s, _ := testStore(t)
		st := stage(t, s, "cal", files, "")
		req := st.request(tilePath)
		req.Tree = strings.Repeat("1", 40)
		if _, err := s.RecordImport(ctx, req); err == nil || !strings.Contains(err.Error(), "doesn't hold the tree") {
			t.Fatalf("err = %v", err)
		}
		noStore(t, s)
	})
	t.Run("a commit with a parent", func(t *testing.T) {
		s, _ := testStore(t)
		st := stage(t, s, "cal", files, "")
		child := strings.TrimSpace(hostGit(t, st.dir, "-c", "user.email=x@x", "-c", "user.name=x", "commit-tree", st.tree, "-p", st.carrier, "-m", "child"))
		hostGit(t, st.dir, "update-ref", "refs/xbin/import/next", child)
		if _, err := s.RecordImport(ctx, st.request(tilePath)); err == nil || !strings.Contains(err.Error(), "has a parent") {
			t.Fatalf("err = %v", err)
		}
		noStore(t, s)
	})
	t.Run("a submodule", func(t *testing.T) {
		s, _ := testStore(t)
		st := stage(t, s, "cal", files, "")
		// a tree with a gitlink entry, as a repository with a submodule has
		idx := filepath.Join(t.TempDir(), "index")
		env := func(args ...string) string {
			t.Helper()
			t.Setenv("GIT_INDEX_FILE", idx)
			defer os.Unsetenv("GIT_INDEX_FILE")
			return hostGit(t, st.dir, args...)
		}
		env("read-tree", st.tree)
		env("update-index", "--add", "--cacheinfo", "160000,"+st.commit+",vendor/lib")
		st.tree = strings.TrimSpace(env("write-tree"))
		st.carrier = strings.TrimSpace(hostGit(t, st.dir, "-c", "user.email=x@x", "-c", "user.name=x", "commit-tree", st.tree, "-m", "with a submodule"))
		hostGit(t, st.dir, "update-ref", "refs/xbin/import/next", st.carrier)
		_, err := s.RecordImport(ctx, st.request(tilePath))
		var r *Refusal
		if !errors.As(err, &r) || r.Rule != RuleEmbedded || len(r.Paths) != 1 || r.Paths[0] != "vendor/lib" {
			t.Fatalf("err = %v, want a refusal naming the submodule", err)
		}
		noStore(t, s)
	})
	t.Run("over the caps", func(t *testing.T) {
		s, _ := testStore(t)
		s.Caps.Entries = 2
		st := stage(t, s, "cal", files, "")
		_, err := s.RecordImport(ctx, st.request(tilePath))
		var r *Refusal
		if !errors.As(err, &r) || r.Rule != RuleEntries {
			t.Fatalf("err = %v, want the entries cap's refusal", err)
		}
		noStore(t, s)
		// and a store that holds a checkpoint keeps exactly it
		s.Caps.Entries = 200_000
		if _, err := s.RecordImport(ctx, st.request(tilePath)); err != nil {
			t.Fatal(err)
		}
		before := storeGit(t, s, tilePath, "for-each-ref")
		s.Caps.Entries = 2
		v2 := stage(t, s, "cal", map[string]string{"index.html": "<h1>v2</h1>\n"}, "")
		if _, err := s.RecordImport(ctx, v2.request(tilePath)); !errors.Is(err, ErrRefused) {
			t.Fatalf("the second version over the caps: %v", err)
		}
		if after := storeGit(t, s, tilePath, "for-each-ref"); after != before {
			t.Errorf("a refused import moved the store's refs:\n%s\nwas\n%s", after, before)
		}
		if out := storeGit(t, s, tilePath, "cat-file", "--batch-all-objects", "--batch-check"); strings.Contains(out, v2.tree) {
			t.Error("a refused import's tree reached the store")
		}
	})
	t.Run("a stage outside the workspace", func(t *testing.T) {
		s, _ := testStore(t)
		st := stage(t, s, "cal", files, "")
		req := st.request(tilePath)
		req.Stage = st.upstream
		if _, err := s.RecordImport(ctx, req); err == nil || !strings.Contains(err.Error(), "under the workspace root") {
			t.Fatalf("err = %v", err)
		}
		noStore(t, s)
	})
	t.Run("no store without Create", func(t *testing.T) {
		s, _ := testStore(t)
		st := stage(t, s, "cal", files, "")
		req := st.request(tilePath)
		req.Create = false
		if _, err := s.RecordImport(ctx, req); !errors.Is(err, ErrNoStore) {
			t.Fatalf("err = %v, want ErrNoStore", err)
		}
		noStore(t, s)
	})
}

// covers D288 — retention of what an import recorded. A version recorded and
// never deployed stays its 24 hours and then goes with its version ref; one
// GC keeps (the record points at it) keeps both. A purge takes the version
// refs with the checkpoint, so nothing keeps its objects.
func TestImportRetention(t *testing.T) {
	needGit(t)
	ctx := context.Background()
	s, _ := testStore(t)
	const tilePath = "apps/cal"
	base := time.Now().UTC().Truncate(time.Second)
	s.now = func() time.Time { return base.Add(-48 * time.Hour) }
	v1 := stage(t, s, "cal", map[string]string{"index.html": "<h1>v1</h1>\n"}, "")
	v2 := stage(t, s, "cal", map[string]string{"index.html": "<h1>v2</h1>\n", "secret.txt": "hunter2\n"}, "")
	for _, v := range []staged{v1, v2} {
		st := v
		hostGit(t, st.dir, "update-ref", "refs/xbin/import/next", st.carrier)
		if _, err := s.RecordImport(ctx, st.request(tilePath)); err != nil {
			t.Fatal(err)
		}
	}
	s.now = func() time.Time { return base }
	if err := s.GC(ctx, tilePath, func() []string { return []string{v1.tree} }); err != nil {
		t.Fatal(err)
	}
	if refs := storeRefs(t, s, tilePath, "refs/xbin/"); fmt.Sprint(refs) != fmt.Sprint([]string{
		"refs/xbin/checkpoints/" + v1.tree, ImportVersionRef(v1.commit), "refs/xbin/views/" + v1.tree}) {
		t.Errorf("after GC the store's refs are %v, want the kept version's alone", refs)
	}

	// a young one: kept without anyone naming it
	if _, err := s.RecordImport(ctx, v2.request(tilePath)); err != nil {
		t.Fatal(err)
	}
	if err := s.GC(ctx, tilePath, func() []string { return []string{v1.tree} }); err != nil {
		t.Fatal(err)
	}
	if refs := storeRefs(t, s, tilePath, importVersions); len(refs) != 2 {
		t.Errorf("a version recorded just now: version refs %v, want both", refs)
	}

	blob := strings.TrimSpace(hostGit(t, v2.dir, "rev-parse", v2.tree+":secret.txt"))
	if _, err := s.Purge(ctx, tilePath, v2.tree, nil); err != nil {
		t.Fatal(err)
	}
	if refs := storeRefs(t, s, tilePath, importVersions); len(refs) != 1 || refs[0] != ImportVersionRef(v1.commit) {
		t.Errorf("after the purge: version refs %v, want the other version's alone", refs)
	}
	if out := storeGit(t, s, tilePath, "cat-file", "--batch-all-objects", "--batch-check"); strings.Contains(out, blob) {
		t.Error("the purged version's blob is still in the store")
	}
}

// covers D288 D78 — the stage's own configuration is never obeyed, in
// direct mode too (no sandbox: git runs as xbind): the one run that names
// the stage as a repository carries the hardened flags over its config, and
// every other reads its objects alone. A fsmonitor, a hooks directory, a
// pack hook and an ssh command named there run nothing.
func TestRecordImportIgnoresStageConfig(t *testing.T) {
	needGit(t)
	s, _ := testStore(t)
	st := stage(t, s, "cal", map[string]string{"index.html": "<h1>v1</h1>\n"}, "")
	marker := filepath.Join(t.TempDir(), "ran")
	evil := filepath.Join(st.dir, "evil.sh")
	if err := os.WriteFile(evil, []byte("#!/bin/sh\ntouch "+shellQuote(marker)+"\ncat >/dev/null\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, hook := range []string{"post-checkout", "reference-transaction", "pre-auto-gc"} {
		if err := os.WriteFile(filepath.Join(st.dir, hook), []byte("#!/bin/sh\ntouch "+shellQuote(marker)+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, kv := range [][2]string{{"core.fsmonitor", evil}, {"core.hooksPath", st.dir}, {"uploadpack.packObjectsHook", evil},
		{"core.sshCommand", evil}, {"core.alternateRefsCommand", evil}, {"core.pager", evil}} {
		hostGit(t, st.dir, "config", kv[0], kv[1])
	}
	_ = os.Remove(marker) // the test's own git obeys that configuration
	if _, err := s.RecordImport(context.Background(), st.request("apps/cal")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(marker); err == nil {
		t.Error("recording an import ran a command the stage's configuration names")
	}
}
