package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/gitsrc/gittest"
)

// newMono is a monorepo on a test server: other folders on main, and a
// branch release without tiles/calendar where main has one when withCal.
func newMono(t *testing.T, withCal bool) (*gittest.Server, *gittest.Repo) {
	t.Helper()
	srv := gittest.NewServer(t, gittest.Options{Push: true})
	r := srv.Repo(t, "acme/mono")
	first := r.Commit(t, map[string]string{"README.md": "mono\n", "tiles/other/xbin.json": "{}\n", "lib/x.go": "package x\n"},
		gittest.Msg("mono: first"))
	r.Branch(t, "release", first)
	if withCal {
		r.Commit(t, map[string]string{"tiles/calendar/xbin.json": "{}\n"}, gittest.Msg("someone else's calendar"))
	} else {
		r.Commit(t, map[string]string{"lib/y.go": "package x\n"}, gittest.Msg("mono: y"))
	}
	return srv, r
}

// newTileRepo is an ordinary tile's work tree: two commits by Ana (files
// added; then a change, a rename and a deletion), a file git doesn't track
// and a folder it ignores.
func newTileRepo(t *testing.T) (dir string, c1, c2 string) {
	t.Helper()
	dir = filepath.Join(t.TempDir(), "calendar")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	upMust(t, dir, nil, nil, "init", "-q", "-b", "main")
	upWrite(t, dir, map[string]string{".gitignore": "build/\n", "xbin.json": "{\"title\":\"Calendar\"}\n",
		"index.html": "a\nb\n", "old.js": "let o = 1\n", "gone.txt": "bye\n"})
	c1 = commitAs(t, dir, "calendar: start\n\nThe first version.\n", 1)
	upWrite(t, dir, map[string]string{"index.html": "a\nB\n", "gone.txt": gittest.Delete})
	upMust(t, dir, nil, nil, "mv", "old.js", "new.js")
	c2 = commitAs(t, dir, "calendar: capital B, rename\n", 2)
	upWrite(t, dir, map[string]string{"notes.txt": "mine\n", "build/out.bin": "x"})
	return dir, c1, c2
}

func repoGit(t *testing.T, r *gittest.Repo, args ...string) string {
	t.Helper()
	return r.Git(t, nil, args...)
}

// covers D292 §1a — a tile's linear history becomes a new folder of a
// monorepo: one commit per commit, authors and messages kept, on top of
// the default branch, nothing else of the repository changed; what isn't
// sent is said, and the next steps are printed.
func TestNewFolderLinear(t *testing.T) {
	_, mono := newMono(t, false)
	wt, c1, _ := newTileRepo(t)
	mainTip := mono.Head(t, "main")
	r := runUp(t, wt, nil, "--new-folder", "tiles/calendar/", "--to", mono.URL, "--yes")
	if r.code != 0 {
		t.Fatal(r)
	}
	for _, want := range []string{"New folder tiles/calendar in " + mono.URL + ", on main at " + mainTip[:7], "2 commits to send:",
		c1[:7] + " calendar: start", "Left out: 1 file git doesn't track (notes.txt)", "Left out: what git ignores (build/)",
		"Pushed 2 commits", "Next: merge xbin/calendar into main at " + mono.URL,
		"tiles/calendar/v1.0.0 or v1.0.0", "bx import attach " + mono.URL + "//tiles/calendar"} {
		if !strings.Contains(r.out, want) {
			t.Errorf("stdout lacks %q:\n%s", want, r)
		}
	}
	head := mono.Head(t, "xbin/calendar")
	if p := repoGit(t, mono, "rev-parse", head+"~2"); p != mainTip {
		t.Errorf("not on main's tip: %s", p)
	}
	if got, want := mono.Tree(t, head, "tiles/calendar"), upMust(t, wt, nil, nil, "rev-parse", "HEAD^{tree}"); got != want {
		t.Errorf("the folder at the tip is %s, the tile's HEAD %s", got, want)
	}
	for _, other := range []string{"tiles/other", "lib", "README.md"} {
		if mono.Tree(t, head, other) != mono.Tree(t, mainTip, other) {
			t.Errorf("%s changed", other)
		}
	}
	if ns := repoGit(t, mono, "diff", "--name-status", mainTip, head+"~1"); ns != "A\ttiles/calendar/.gitignore\nA\ttiles/calendar/gone.txt\nA\ttiles/calendar/index.html\nA\ttiles/calendar/old.js\nA\ttiles/calendar/xbin.json" {
		t.Errorf("the first commit:\n%s", ns)
	}
	log := repoGit(t, mono, "log", "--format=%an %s%n%b", mainTip+".."+head)
	if !strings.Contains(log, "Ana calendar: capital B, rename") || !strings.Contains(log, "Ana calendar: start\nThe first version.") {
		t.Errorf("history:\n%s", log)
	}
	if ns := repoGit(t, mono, "diff", "-M", "--name-status", head+"~1", head); !strings.Contains(ns, "R100\ttiles/calendar/old.js\ttiles/calendar/new.js") {
		t.Errorf("rename:\n%s", ns)
	}
	// again: already there, and the steps again
	if r := runUp(t, wt, nil, "--new-folder", "tiles/calendar", "--to", mono.URL, "--yes"); r.code != 0 || !strings.Contains(r.out, "nothing to push") {
		t.Error(r)
	}
}

// covers D292 §1a — a history with a merge goes as one commit holding the
// tile's files, and says why; --squash does it for a linear one.
func TestNewFolderSquash(t *testing.T) {
	_, mono := newMono(t, false)
	wt, _, _ := newTileRepo(t)
	r := runUp(t, wt, nil, "--new-folder", "tiles/calendar", "--to", mono.URL, "--yes", "--squash", "--branch", "sq")
	if r.code != 0 || !strings.Contains(r.out, "--squash: the tile's 2 commits go as one commit holding its files") || !strings.Contains(r.out, "Pushed 1 commit") {
		t.Fatal(r)
	}
	head := mono.Head(t, "sq")
	if mono.Tree(t, head, "tiles/calendar") != upMust(t, wt, nil, nil, "rev-parse", "HEAD^{tree}") || repoGit(t, mono, "rev-parse", head+"^") != mono.Head(t, "main") {
		t.Error("the squashed commit")
	}
	if msg := repoGit(t, mono, "log", "-1", "--format=%B", head); !strings.HasPrefix(msg, "Add tiles/calendar\n") || !strings.Contains(msg, "- calendar: start\n- calendar: capital B, rename") {
		t.Errorf("message:\n%s", msg)
	}

	upMust(t, wt, nil, nil, "checkout", "-q", "-b", "side", "HEAD~1")
	upWrite(t, wt, map[string]string{"side.js": "s\n"})
	commitAs(t, wt, "calendar: side\n", 3)
	upMust(t, wt, nil, nil, "checkout", "-q", "main")
	upMust(t, wt, nil, []string{"GIT_AUTHOR_DATE=@1767300500 +0100", "GIT_COMMITTER_DATE=@1767300500 +0100"}, "merge", "-q", "--no-edit", "side")
	r = runUp(t, wt, nil, "--new-folder", "tiles/calendar", "--to", mono.URL, "--yes")
	if r.code != 0 || !strings.Contains(r.out, "The tile's history has a merge (") || !strings.Contains(r.out, "its 3 commits go as one commit holding its files") {
		t.Fatal(r)
	}
	head = mono.Head(t, "xbin/calendar")
	if mono.Tree(t, head, "tiles/calendar") != upMust(t, wt, nil, nil, "rev-parse", "HEAD^{tree}") || repoGit(t, mono, "rev-list", "--count", mono.Head(t, "main")+".."+head) != "1" {
		t.Error("the merged history's commit")
	}
}

// covers D292 §1a — --onto puts the folder on another branch (the
// default branch has the folder already, which is refused); an empty
// repository's history starts with the tile's.
func TestNewFolderOntoAndEmpty(t *testing.T) {
	srv, mono := newMono(t, true)
	wt, _, _ := newTileRepo(t)
	r := runUp(t, wt, nil, "--new-folder", "tiles/calendar", "--to", mono.URL, "--yes")
	if r.code != 1 || !strings.Contains(r.err, "already has tiles/calendar on main: to send changes to it, the tile must follow that repository first (bx import attach "+mono.URL+"//tiles/calendar)") {
		t.Error(r)
	}
	if r := runUp(t, wt, nil, "--new-folder", "tiles/calendar", "--to", mono.URL, "--onto", "nope", "--yes"); r.code != 1 || !strings.Contains(r.err, "has no branch nope") {
		t.Error(r)
	}
	r = runUp(t, wt, nil, "--new-folder", "tiles/calendar", "--to", mono.URL, "--onto", "release", "--yes")
	if r.code != 0 || !strings.Contains(r.out, "on release at") || !strings.Contains(r.out, "Next: merge xbin/calendar into release") {
		t.Fatal(r)
	}
	if repoGit(t, mono, "rev-parse", mono.Head(t, "xbin/calendar")+"~2") != mono.Head(t, "release") {
		t.Error("not on release")
	}

	empty := srv.Repo(t, "acme/empty")
	r = runUp(t, wt, nil, "--new-folder", "apps/cal", "--to", empty.URL, "--yes")
	if r.code != 0 || !strings.Contains(r.out, "which has no commits yet") || !strings.Contains(r.out, "Next: make xbin/calendar the default branch of") || strings.Contains(r.out, "pull request") {
		t.Fatal(r)
	}
	if roots := repoGit(t, empty, "rev-list", "--max-parents=0", "xbin/calendar"); strings.Count(roots, "\n") != 0 {
		t.Errorf("roots: %s", roots)
	}
}

// covers D292 §1a — the refusals: no --to, folders that aren't clean, an
// imported tile's work tree, an empty history, uncommitted changes.
func TestNewFolderRefusals(t *testing.T) {
	_, mono := newMono(t, false)
	wt, _, _ := newTileRepo(t)
	for _, c := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"--new-folder", "tiles/calendar"}, exitUsage, "--new-folder needs --to <address>"},
		{[]string{"--onto", "main"}, exitUsage, "it goes with --new-folder"},
		{[]string{"--new-folder", "x", "--patch", "--to", mono.URL}, exitUsage, "it takes no --to"},
		{[]string{"--new-folder", "../x", "--to", mono.URL}, exitUsage, "is not a folder to put the tile in"},
		{[]string{"--new-folder", "/abs/x", "--to", mono.URL}, exitUsage, "is not a folder"},
		{[]string{"--new-folder", "a/.git/b", "--to", mono.URL}, exitUsage, "is not a folder"},
		{[]string{"--new-folder", "a//b", "--to", mono.URL}, exitUsage, "is not a folder"},
		{[]string{"--new-folder", ".", "--to", mono.URL}, exitUsage, "is not a folder"},
	} {
		if r := runUp(t, wt, nil, append(c.args, "--yes")...); r.code != c.code || !strings.Contains(r.err, c.want) {
			t.Errorf("%v: %s", c.args, r)
		}
	}

	f := newUpFixture(t, gittest.Options{})
	seeded, _ := f.seed(t, f.v2, "tiles/calendar")
	if r := runUp(t, seeded, nil, "--new-folder", "x", "--to", mono.URL, "--yes"); r.code != 1 || !strings.Contains(r.err, "was made from an import") || !strings.Contains(r.err, "without --new-folder") {
		t.Error(r)
	}
	bare := t.TempDir()
	upMust(t, bare, nil, nil, "init", "-q", "-b", "main")
	if r := runUp(t, bare, nil, "--new-folder", "x", "--to", mono.URL, "--yes"); r.code != 1 || !strings.Contains(r.err, "has no commits: commit the tile's files first") {
		t.Error(r)
	}
	upWrite(t, wt, map[string]string{"index.html": "dirty\n"})
	if r := runUp(t, wt, nil, "--new-folder", "x", "--to", mono.URL, "--yes"); r.code != 1 || !strings.Contains(r.err, "uncommitted changes (index.html)") {
		t.Error(r)
	}
	if receivePacks(&upFixture{srv: f.srv}) != 0 {
		t.Error("a refusal pushed")
	}
}

// covers D292 §1a — --dry-run leaves the repository as it was; --patch
// writes a series that plain git am applies in a clone of it, without
// reaching it.
func TestNewFolderDryRunAndPatch(t *testing.T) {
	srv, mono := newMono(t, false)
	wt, _, _ := newTileRepo(t)
	before := repoGit(t, mono, "for-each-ref", "--format=%(refname) %(objectname)")
	r := runUp(t, wt, nil, "--new-folder", "tiles/calendar", "--to", mono.URL, "--dry-run")
	if r.code != 0 || !strings.Contains(r.out, "dry run: would push 2 commits to "+mono.URL+" as xbin/calendar (a new branch there); nothing pushed") || strings.Contains(r.out, "Next:") {
		t.Error(r)
	}
	if after := repoGit(t, mono, "for-each-ref", "--format=%(refname) %(objectname)"); after != before {
		t.Errorf("a dry run changed the repository:\n%s\n→\n%s", before, after)
	}
	srv.ResetRequests()
	r = runUp(t, wt, nil, "--new-folder", "tiles/calendar", "--patch", "cal.mbox")
	if r.code != 0 || !strings.Contains(r.out, "Wrote 2 commits to cal.mbox") || len(srv.Requests()) != 0 {
		t.Fatal(r)
	}
	series, err := os.ReadFile(filepath.Join(wt, "cal.mbox"))
	if err != nil {
		t.Fatal(err)
	}
	clone := t.TempDir()
	upMust(t, clone, nil, nil, "clone", "-q", mono.URL, ".")
	upMust(t, clone, series, nil, "am", "-q")
	if got, want := upMust(t, clone, nil, nil, "rev-parse", "HEAD:tiles/calendar"), upMust(t, wt, nil, nil, "rev-parse", "HEAD^{tree}"); got != want {
		t.Errorf("after git am the folder is %s, the tile's %s", got, want)
	}
	if upMust(t, clone, nil, nil, "rev-parse", "HEAD:lib") != mono.Tree(t, mono.Head(t, "main"), "lib") {
		t.Error("git am changed another folder")
	}
}

func TestAttachSpec(t *testing.T) {
	for _, c := range []struct{ addr, want string }{
		{"https://github.com/acme/mono", "github.com/acme/mono/tiles/calendar"},
		{"git@github.com:acme/mono.git", "github.com/acme/mono/tiles/calendar"},
		{"ssh://git@codeberg.org/acme/mono.git", "codeberg.org/acme/mono/tiles/calendar"},
		{"https://gitlab.example.com/g/mono", "gitlab.example.com/g/mono//tiles/calendar"},
		{"git@host.example:g/mono.git", "git@host.example:g/mono.git//tiles/calendar"},
	} {
		if got := upAttachSpec(c.addr, "tiles/calendar"); got != c.want {
			t.Errorf("upAttachSpec(%q) = %q, want %q", c.addr, got, c.want)
		}
	}
}
