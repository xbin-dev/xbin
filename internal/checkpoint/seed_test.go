package checkpoint

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/confine"
)

// seeded installs versions of the fixture's import as tilePath, refreshes
// its view and seeds its (empty) directory from the last one.
func seededTile(t *testing.T, s *Store, tilePath string, versions ...staged) (dir, head string) {
	t.Helper()
	for _, v := range versions {
		head = install(t, s, tilePath, v)
	}
	last := versions[len(versions)-1]
	if err := s.RefreshView(context.Background(), tilePath, Pins{Primary: "main", Trees: map[string]string{"main": last.tree}, Import: head}); err != nil {
		t.Fatal(err)
	}
	dir = filepath.Join(s.Root, filepath.FromSlash(tilePath))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := s.Seed(context.Background(), SeedRequest{Tile: tilePath, WorkTree: dir, Commit: head}); err != nil {
		t.Fatal(err)
	}
	return dir, head
}

func dirNamesOf(t *testing.T, dir string) string {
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

// covers D292 — seeding: the tile's empty directory gets the files of the
// version main runs, byte for byte, as a git repository on branch main whose
// tip is that version's import commit, with the earlier versions behind it;
// git finds nothing changed; and a later version comes in as a fast-forward
// of import/main, or as an ordinary merge once the person committed.
func TestSeed(t *testing.T) {
	needGit(t)
	s, rec := testStore(t)
	const tilePath = "apps/cal"
	ctx := context.Background()
	v1 := carried(t, s, "cal", 1, map[string]string{"index.html": "<h1>v1</h1>\n"})
	// the upstream of the second version: an attributes file that would
	// rewrite line ends at a checkout, an executable, a link, a dot file
	up := v1.upstream
	if err := os.WriteFile(filepath.Join(up, "run.sh"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("index.html", filepath.Join(up, "home")); err != nil {
		t.Fatal(err)
	}
	v2 := carried(t, s, "cal", 2, map[string]string{"index.html": "<h1>v2</h1>\n", ".gitattributes": "*.txt text eol=crlf\n",
		"notes.txt": "one\ntwo\n", "lib/a.js": "export {}\n", ".hidden/x": "x\n", "..odd": "odd\n", "xbin.json": "{}\n"})
	before := rec.count()
	dir, head := seededTile(t, s, tilePath, v1, v2)

	// the run saw the tile's directory and the view repository, never the store
	for _, c := range rec.cmds[before:] {
		if c.Dir != dir {
			continue
		}
		if c.Root != s.Root || len(c.Binds) != 1 || c.Binds[0].Src != s.ViewDir(tilePath) || !c.Binds[0].RO {
			t.Errorf("the seeding ran with root %q and binds %+v", c.Root, c.Binds)
		}
		if strings.Contains(strings.Join(c.Argv, " "), s.Dir(tilePath)) {
			t.Error("the seeding was handed the store")
		}
	}

	if got := dirNamesOf(t, dir); got != "..odd .git .gitattributes .hidden home index.html lib notes.txt run.sh xbin.json" {
		t.Fatalf("the seeded directory holds: %s", got)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "notes.txt")); string(b) != "one\ntwo\n" {
		t.Errorf("notes.txt was rewritten at the checkout: %q", b)
	}
	if fi, err := os.Stat(filepath.Join(dir, "run.sh")); err != nil || fi.Mode().Perm()&0o111 == 0 {
		t.Errorf("run.sh lost its exec bit: %v, %v", fi, err)
	}
	if to, err := os.Readlink(filepath.Join(dir, "home")); err != nil || to != "index.html" {
		t.Errorf("the link: %q, %v", to, err)
	}
	if _, err := os.Lstat(filepath.Join(dir, ".git", "info", "attributes")); err == nil {
		t.Error("the checkout's attributes override stayed in the person's repository")
	}
	if _, err := os.Lstat(filepath.Join(dir, ".git", "hooks")); err == nil {
		t.Error("the repository was made with hooks")
	}
	if got := strings.TrimSpace(hostGit(t, dir, "rev-parse", "HEAD")); got != head {
		t.Fatalf("HEAD is %s, want the import commit %s", got, head)
	}
	if got := strings.TrimSpace(hostGit(t, dir, "symbolic-ref", "HEAD")); got != "refs/heads/main" {
		t.Errorf("the repository is on %s", got)
	}
	if got := strings.Fields(hostGit(t, dir, "rev-list", "HEAD")); len(got) != 2 || got[1] != v1.carrier {
		t.Errorf("the history: %v, want the two import commits", got)
	}
	if got := strings.TrimSpace(hostGit(t, dir, "rev-parse", "HEAD^{tree}")); got != v2.tree {
		t.Errorf("HEAD's tree is %s, want the version's %s", got, v2.tree)
	}
	if got := hostGit(t, dir, "status", "--porcelain"); got != "" {
		t.Errorf("git finds changes in a fresh seeding:\n%s", got)
	}
	// what a capture of it makes is the checkpoint main runs
	if res := capture(t, s, Source{Tile: tilePath, WorkTree: dir}, false); res.Hash != v2.tree {
		t.Errorf("a capture of the seeded work tree is %s, want main's checkpoint %s", res.Hash, v2.tree)
	}

	// a later version, nothing changed here: a fast-forward
	v3 := carried(t, s, "cal", 3, map[string]string{"index.html": "<h1>v3</h1>\n"})
	i3 := install(t, s, tilePath, v3)
	if err := s.RefreshView(ctx, tilePath, Pins{Primary: "main", Trees: map[string]string{"main": v3.tree}, Import: i3}); err != nil {
		t.Fatal(err)
	}
	view := s.ViewDir(tilePath)
	fetch := func() { hostGit(t, dir, "fetch", "-q", view, "+refs/heads/import/*:refs/import/*") }
	fetch()
	hostGit(t, dir, "merge", "-q", "--ff-only", "import/main")
	if got := strings.TrimSpace(hostGit(t, dir, "rev-parse", "HEAD")); got != i3 {
		t.Fatalf("after the fast-forward HEAD is %s, want %s", got, i3)
	}
	// the person commits, a fourth version arrives: an ordinary merge
	if err := os.WriteFile(filepath.Join(dir, "mine.txt"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	hostGit(t, dir, "add", "mine.txt")
	hostGit(t, dir, "-c", "user.email=ana@example.com", "-c", "user.name=Ana", "commit", "-q", "-m", "Mine")
	v4 := carried(t, s, "cal", 4, map[string]string{"lib/a.js": "export const a = 1\n"})
	i4 := install(t, s, tilePath, v4)
	if err := s.RefreshView(ctx, tilePath, Pins{Primary: "main", Trees: map[string]string{"main": v4.tree}, Import: i4}); err != nil {
		t.Fatal(err)
	}
	fetch()
	hostGit(t, dir, "-c", "user.email=ana@example.com", "-c", "user.name=Ana", "merge", "-q", "--no-edit", "import/main")
	if got := strings.Fields(hostGit(t, dir, "rev-parse", "HEAD^2")); len(got) != 1 || got[0] != i4 {
		t.Errorf("the merge's second parent: %v, want %s", got, i4)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "lib", "a.js")); string(b) != "export const a = 1\n" {
		t.Errorf("the merge didn't bring the new version's file: %q", b)
	}
	if _, err := os.Stat(filepath.Join(dir, "mine.txt")); err != nil {
		t.Errorf("the merge lost the person's file: %v", err)
	}
}

// covers D292 — what a seeding refuses and what it leaves: a directory that
// holds anything is left as it is; a killed seeding's own directory is
// removed and the seeding goes on; a run that can't finish leaves the
// directory empty again.
func TestSeedRefusals(t *testing.T) {
	needGit(t)
	s, _ := testStore(t)
	const tilePath = "apps/cal"
	ctx := context.Background()
	v1 := carried(t, s, "cal", 1, map[string]string{"index.html": "<h1>v1</h1>\n", "xbin.json": "{}\n"})
	head := install(t, s, tilePath, v1)
	dir := filepath.Join(s.Root, filepath.FromSlash(tilePath))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	req := SeedRequest{Tile: tilePath, WorkTree: dir, Commit: head}

	// no view repository yet
	if err := s.Seed(ctx, req); err == nil || !strings.Contains(err.Error(), "no view repository") {
		t.Fatalf("seeding without a view: %v", err)
	}
	// a view that doesn't serve the import: the run fails, the directory stays empty
	pins := Pins{Primary: "main", Trees: map[string]string{"main": v1.tree}}
	if err := s.RefreshView(ctx, tilePath, pins); err != nil {
		t.Fatal(err)
	}
	if err := s.Seed(ctx, req); err == nil || !strings.Contains(err.Error(), "fetching the import's commits") {
		t.Fatalf("seeding from a view without import/main: %v", err)
	}
	if got := dirNamesOf(t, dir); got != "" {
		t.Fatalf("a failed seeding left: %s", got)
	}
	pins.Import = head
	if err := s.RefreshView(ctx, tilePath, pins); err != nil {
		t.Fatal(err)
	}

	// a stranger's file
	if err := os.WriteFile(filepath.Join(dir, "notes.md"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := s.Seed(ctx, req); !errors.Is(err, ErrNotEmpty) {
		t.Fatalf("seeding a directory with files in it: %v", err)
	}
	if got := dirNamesOf(t, dir); got != "notes.md sub" {
		t.Fatalf("the refused seeding changed the directory: %s", got)
	}
	names, more, err := s.Strangers(tilePath, 1)
	if err != nil || strings.Join(names, " ") != "notes.md" || !more {
		t.Errorf("Strangers(1): %v, %v, %v", names, more, err)
	}
	if names, more, _ := s.Strangers(tilePath, 5); strings.Join(names, " ") != "notes.md sub" || more {
		t.Errorf("Strangers(5): %v, %v", names, more)
	}
	if err := os.Remove(filepath.Join(dir, "notes.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "sub")); err != nil {
		t.Fatal(err)
	}

	// a killed seeding's leftovers are xbind's own: not strangers, and removed
	old := filepath.Join(dir, seedPrefix+"killed")
	if err := os.MkdirAll(filepath.Join(old, "half"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, "half", "index.html"), []byte("half\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if names, more, err := s.Strangers(tilePath, 5); err != nil || len(names) != 0 || more {
		t.Errorf("a killed seeding's directory reads as a stranger's: %v, %v, %v", names, more, err)
	}
	if err := s.Seed(ctx, req); err != nil {
		t.Fatal(err)
	}
	if got := dirNamesOf(t, dir); got != ".git index.html xbin.json" {
		t.Errorf("after seeding over a killed one: %s", got)
	}
	// and a second seeding finds the first one's files
	if err := s.Seed(ctx, req); !errors.Is(err, ErrNotEmpty) {
		t.Errorf("seeding twice: %v", err)
	}

	// not the tile's directory
	if err := s.Seed(ctx, SeedRequest{Tile: tilePath, WorkTree: filepath.Join(s.Root, "apps"), Commit: head}); err == nil {
		t.Error("seeding another directory than the tile's passed")
	}
	if _, _, err := s.Strangers("apps/none", 5); err == nil {
		t.Error("Strangers of a directory that doesn't exist passed")
	}
}

// racing makes the store's next filling of dir meet what a racer does at the
// one moment that matters: after the folder was found empty and the files
// were made, before they are moved into place. racer is shell, run in the
// tile's folder.
func racing(t *testing.T, s *Store, dir, racer string) {
	t.Helper()
	inner := s.run
	s.run = func(ctx context.Context, c confine.Cmd) (confine.Result, error) {
		if c.Dir == dir && len(c.Argv) > 2 && strings.Contains(c.Argv[2], seedPlaceMark) {
			c.Argv = append([]string(nil), c.Argv...)
			c.Argv[2] = strings.Replace(c.Argv[2], seedPlaceMark, racer+"\n"+seedPlaceMark, 1)
		}
		return inner(ctx, c)
	}
	t.Cleanup(func() { s.run = inner })
}

// covers D292 D293 — a filling that can't finish takes back what it wrote,
// and only that. Someone writes into the folder while it is being filled (a
// terminal on the tile, or on the folder above it): a name the version has
// too is theirs and stays, every file the filling had already put in place
// goes again, and so does its own directory — so the folder holds what the
// other one put there and nothing else, the next attempt names it, and once
// it is moved away the folder fills. A name the version doesn't have is no
// conflict: the filling completes beside it. A filling killed while it moved
// files is cleaned up the same way by the next one.
func TestSeedRacedName(t *testing.T) {
	needGit(t)
	seedRacedName(t)
}

func seedRacedName(t *testing.T) {
	const tilePath = "apps/cal"
	ctx := context.Background()
	files := map[string]string{"index.html": "<h1>v1</h1>\n", "lib/a.js": "export {}\n", "xbin.json": "{}\n", ".env.example": "X=1\n"}
	fresh := func(t *testing.T) (*Store, string, SeedRequest) {
		s, _ := testStore(t)
		v1 := carried(t, s, "cal", 1, files)
		head := install(t, s, tilePath, v1)
		if err := s.RefreshView(ctx, tilePath, Pins{Primary: "main", Trees: map[string]string{"main": v1.tree}, Import: head}); err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(s.Root, filepath.FromSlash(tilePath))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		return s, dir, SeedRequest{Tile: tilePath, WorkTree: dir, Commit: head}
	}
	const filled = ".env.example .git index.html lib xbin.json"

	for _, tc := range []struct {
		name, racer, left string
	}{
		{"a folder the version has too, after files were already in place", `mkdir lib && printf 'theirs\n' >lib/their.txt`, "lib"},
		{"the first name", `printf 'theirs\n' >index.html`, "index.html"},
		{"a dot name", `printf 'theirs\n' >.env.example`, ".env.example"},
		{"a repository of their own", `mkdir .git && printf 'theirs\n' >.git/HEAD`, ".git"},
		{"a link where a file goes", `ln -s /etc/passwd xbin.json`, "xbin.json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, dir, req := fresh(t)
			racing(t, s, dir, tc.racer)
			err := s.Seed(ctx, req)
			if !errors.Is(err, ErrNotEmpty) || !strings.Contains(err.Error(), "something else wrote into the folder meanwhile") {
				t.Fatalf("a raced filling: %v", err)
			}
			if got := dirNamesOf(t, dir); got != tc.left {
				t.Fatalf("after the raced filling the folder holds %q, want what the other one put there: %q", got, tc.left)
			}
			if tc.left == "lib" {
				if b, _ := os.ReadFile(filepath.Join(dir, "lib", "their.txt")); string(b) != "theirs\n" {
					t.Errorf("the other one's file: %q", b)
				}
				if _, err := os.Lstat(filepath.Join(dir, "lib", "a.js")); err == nil {
					t.Error("the filling wrote into the other one's folder")
				}
			}
			// the next attempt starts clean: it names what is there, and fills once that is gone
			s.run = (&recorder{}).run
			if err := s.Seed(ctx, req); !errors.Is(err, ErrNotEmpty) {
				t.Fatalf("the next attempt: %v", err)
			}
			if names, _, err := s.Strangers(tilePath, 5); err != nil || strings.Join(names, " ") != tc.left {
				t.Errorf("Strangers: %v, %v", names, err)
			}
			if err := os.RemoveAll(filepath.Join(dir, tc.left)); err != nil {
				t.Fatal(err)
			}
			if err := s.Seed(ctx, req); err != nil {
				t.Fatalf("filling the folder once it is empty again: %v", err)
			}
			if got := dirNamesOf(t, dir); got != filled {
				t.Errorf("the filled folder holds %q", got)
			}
		})
	}

	t.Run("a name the version doesn't have", func(t *testing.T) {
		s, dir, req := fresh(t)
		racing(t, s, dir, `printf 'mine\n' >notes.md`)
		if err := s.Seed(ctx, req); err != nil {
			t.Fatal(err)
		}
		if got := dirNamesOf(t, dir); got != ".env.example .git index.html lib notes.md xbin.json" {
			t.Errorf("the folder holds %q", got)
		}
	})

	t.Run("killed while it moved files", func(t *testing.T) {
		s, dir, req := fresh(t)
		// what such a run leaves: one file in place, its mark, the rest in its own directory
		work := filepath.Join(dir, seedPrefix+"killed")
		for rel, body := range map[string]string{"index.html": "<h1>v1</h1>\n", seedPrefix + "killed/xbin.json": "{}\n", seedPrefix + "killed.m/index.html": ""} {
			p := filepath.Join(dir, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		_ = work
		if names, more, err := s.Strangers(tilePath, 5); err != nil || len(names) != 0 || more {
			t.Fatalf("what a killed filling moved into place reads as a stranger's: %v, %v, %v", names, more, err)
		}
		if err := s.Seed(ctx, req); err != nil {
			t.Fatal(err)
		}
		if got := dirNamesOf(t, dir); got != filled {
			t.Errorf("after filling over a killed one the folder holds %q", got)
		}
	})
}
