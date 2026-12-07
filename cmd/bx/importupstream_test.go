package main

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"io"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/gitsrc/gittest"
	"github.com/xbin-dev/xbin/test/gitenv"
)

func init() { gitenv.Isolate() }

// upGitEnv is the environment of a test's own git in a work tree: none of
// the developer's configuration, and the person "Ana" as author.
func upGitEnv() []string {
	return append(gittest.Env(), "GIT_AUTHOR_NAME=Ana", "GIT_AUTHOR_EMAIL=ana@example.invalid",
		"GIT_COMMITTER_NAME=Ana", "GIT_COMMITTER_EMAIL=ana@example.invalid")
}

// upMust runs git in dir as the test's person and answers its trimmed
// stdout; env is added.
func upMust(t *testing.T, dir string, stdin []byte, env []string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(upGitEnv(), env...)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, errb.String())
	}
	return strings.TrimSpace(out.String())
}

// upFixture is a repository on a test server with a calendar tile in a
// folder: v1, then v2 (the version the tests import), then later commits on
// main, so v2 is no ref's tip.
type upFixture struct {
	srv    *gittest.Server
	repo   *gittest.Repo
	v1, v2 string
}

func newUpFixture(t *testing.T, opt gittest.Options) *upFixture {
	t.Helper()
	opt.Push = true
	srv := gittest.NewServer(t, opt)
	r := srv.Repo(t, "acme/tiles")
	f := &upFixture{srv: srv, repo: r}
	f.v1 = r.Commit(t, map[string]string{
		"README.md":                  "tiles\n",
		"other/f":                    "x\n",
		"tiles/calendar/xbin.json":   "{\"name\":\"cal\"}\n",
		"tiles/calendar/index.html":  "a\nb\nc\n",
		"tiles/calendar/old.js":      "let old = 1\n",
		"tiles/calendar/gone.txt":    "bye\n",
		"tiles/calendar/run.sh":      gittest.Exec("#!/bin/sh\n"),
		"tiles/calendar/img/dot.bin": "\x00\x01\x02\xff",
	}, gittest.Msg("calendar: first"))
	f.v2 = r.Commit(t, map[string]string{"tiles/calendar/notes.md": "v2 notes\n"}, gittest.Msg("calendar: v2"))
	r.Commit(t, map[string]string{"other/f": "y\n"}, gittest.Msg("other: later"))
	return f
}

// spec is the source as xbind stores it for folder ("" = the root).
func (f *upFixture) spec(t *testing.T, folder string) string {
	t.Helper()
	text := f.repo.URL
	if folder != "" {
		text += "//" + folder
	}
	c, err := gitsrc.Parse(text)
	if err != nil || len(c.Splits) != 1 {
		t.Fatalf("Parse(%q): %v %+v", text, err, c.Splits)
	}
	return c.Splits[0].Spec
}

// importMessage is an import commit's message (notes-A "Carrier").
func importMessage(spec, commit, subject, folder string) string {
	if folder == "" {
		folder = "."
	}
	return "Import " + spec + "@" + commit[:7] + "\n\n" + subject + "\n\n" +
		upTrailerSource + ": " + spec + "\n" + upTrailerCommit + ": " + commit + "\n" + upTrailerFolder + ": " + folder + "\n"
}

// extract writes the tar git archive made into dir.
func extract(t *testing.T, dir string, tarball []byte) {
	t.Helper()
	tr := tar.NewReader(bytes.NewReader(tarball))
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, filepath.FromSlash(h.Name))
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(p, 0o755); err != nil {
				t.Fatal(err)
			}
		case tar.TypeSymlink:
			if err := os.Symlink(h.Linkname, p); err != nil {
				t.Fatal(err)
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(tr)
			if err := os.WriteFile(p, b, os.FileMode(h.Mode)&0o777); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// importCommitOf writes, in the work tree wt, the import commit of commit
// of the fixture's repository at folder, as xbind writes one (the carrier's
// identity, date and message; parent the previous import commit, if any),
// with the files of that version in wt's index and work tree, and answers
// its id. Nothing of the repository's objects but those files reaches wt.
func (f *upFixture) importCommitOf(t *testing.T, wt, commit, folder, parent string) string {
	t.Helper()
	treeish := commit
	if folder != "" {
		treeish += ":" + folder
	}
	cmd := exec.Command("git", "archive", "--format=tar", treeish)
	cmd.Dir, cmd.Env = f.repo.Dir, gittest.Env()
	raw, err := cmd.Output()
	if err != nil {
		t.Fatalf("archive: %v", err)
	}
	ents, _ := os.ReadDir(wt)
	for _, e := range ents {
		if e.Name() != ".git" {
			if err := os.RemoveAll(filepath.Join(wt, e.Name())); err != nil {
				t.Fatal(err)
			}
		}
	}
	extract(t, wt, raw)
	upMust(t, wt, nil, nil, "add", "-A")
	tree := upMust(t, wt, nil, nil, "write-tree")
	if want := f.repo.Tree(t, commit, folder); tree != want {
		t.Fatalf("seeded tree %s, the repository's %s", tree, want)
	}
	date := f.repo.Git(t, nil, "log", "-1", "--format=%ct %cz", commit)
	subject := f.repo.Git(t, nil, "log", "-1", "--format=%s", commit)
	env := []string{"GIT_AUTHOR_NAME=xbin import", "GIT_AUTHOR_EMAIL=import@xbin.invalid", "GIT_AUTHOR_DATE=@" + date,
		"GIT_COMMITTER_NAME=xbin import", "GIT_COMMITTER_EMAIL=import@xbin.invalid", "GIT_COMMITTER_DATE=@" + date}
	args := []string{"commit-tree", tree}
	if parent != "" {
		args = append(args, "-p", parent)
	}
	return upMust(t, wt, []byte(importMessage(f.spec(t, folder), commit, subject, folder)), env, args...)
}

// seed is a work tree filled from version commit of folder, as xbind
// seeds one: branch main, whose only commit is the import commit.
func (f *upFixture) seed(t *testing.T, commit, folder string) (wt, base string) {
	t.Helper()
	wt = t.TempDir()
	upMust(t, wt, nil, nil, "init", "-q", "-b", "main")
	base = f.importCommitOf(t, wt, commit, folder, "")
	upMust(t, wt, nil, nil, "update-ref", "refs/heads/main", base)
	upMust(t, wt, nil, nil, "reset", "-q")
	return wt, base
}

// commitAs commits every change in wt as Ana, at a fixed date.
func commitAs(t *testing.T, wt, msg string, at int) string {
	t.Helper()
	upMust(t, wt, nil, nil, "add", "-A")
	d := "@" + strconv.Itoa(1767300000+at*60) + " +0100"
	upMust(t, wt, []byte(msg), []string{"GIT_AUTHOR_DATE=" + d, "GIT_COMMITTER_DATE=" + d}, "commit", "-q", "--cleanup=verbatim", "-F", "-")
	return upMust(t, wt, nil, nil, "rev-parse", "HEAD")
}

func upWrite(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for rel, s := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if s == gittest.Delete {
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

type upResult struct {
	code     int
	out, err string
}

// runUp runs bx import upstream in dir, with no terminal unless answer is
// given (then a terminal that answers it), and checks the temporary
// repository is gone afterwards.
func runUp(t *testing.T, dir string, answer *string, args ...string) upResult {
	t.Helper()
	return runUpAs(t, dir, answer, nil, args...)
}

// runUpAs is runUp where xbind answers for the tile's record: follows is
// what record says the tile follows (nil: xbind isn't reachable).
func runUpAs(t *testing.T, dir string, answer *string, follows func(tile string) (upRecord, bool), args ...string) upResult {
	t.Helper()
	var out, errb bytes.Buffer
	tmp := t.TempDir()
	e := upstreamEnv{dir: dir, tmp: tmp, tile: "apps/calendar", out: &out, err: &errb, in: strings.NewReader(""), record: follows}
	if answer != nil {
		e.terminal, e.in = true, strings.NewReader(*answer)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	code := e.exit(importUpstream(ctx, e, args))
	if left, _ := os.ReadDir(tmp); len(left) > 0 {
		t.Errorf("the temporary directory was left behind: %v", left)
	}
	return upResult{code, out.String(), errb.String()}
}

func (r upResult) String() string {
	return "exit " + strconv.Itoa(r.code) + "\nstdout:\n" + r.out + "stderr:\n" + r.err
}

func pushedRefs(t *testing.T, f *upFixture) string {
	t.Helper()
	return f.repo.Git(t, nil, "for-each-ref", "--format=%(refname) %(objectname)")
}

func receivePacks(f *upFixture) int {
	n := 0
	for _, q := range f.srv.Requests() {
		if strings.Contains(q.Path, "receive-pack") || strings.Contains(q.Query, "receive-pack") {
			n++
		}
	}
	return n
}

// covers D292 — a folder import sends two commits (a change, an added
// file; a rename and a deleted file), replayed under the folder onto the
// imported commit with authors, dates and messages kept; a second run
// finds them pushed; a third commit extends the branch.
func TestImportUpstreamFolder(t *testing.T) {
	f := newUpFixture(t, gittest.Options{})
	wt, base := f.seed(t, f.v2, "tiles/calendar")
	if got := upMust(t, wt, nil, nil, "rev-list", "--all"); got != base {
		t.Fatalf("the seeded work tree holds more than its import commit:\n%s", got)
	}
	upWrite(t, wt, map[string]string{"index.html": "a\nB\nc\n", "extra.js": "export const x = 1\n"})
	c1 := commitAs(t, wt, "calendar: capital B\n\nAnd an extra module.\n", 1)
	upMust(t, wt, nil, nil, "mv", "old.js", "renamed.js")
	upWrite(t, wt, map[string]string{"gone.txt": gittest.Delete})
	c2 := commitAs(t, wt, "calendar: rename old.js, drop gone.txt\n", 2)
	if r := runUp(t, wt, nil, "--dry-run"); r.code != 0 || !strings.Contains(r.out, c2[:7]+" calendar: rename old.js") {
		t.Fatal(r)
	}

	r := runUp(t, wt, nil, "--yes")
	if r.code != 0 {
		t.Fatal(r)
	}
	for _, want := range []string{"Imported version: " + f.v2[:7], "the folder tiles/calendar", "2 commits to send:",
		c1[:7] + " calendar: capital B", "Pushed 2 commits to", "as xbin/calendar", "Open a pull request (a merge request) from the branch xbin/calendar"} {
		if !strings.Contains(r.out, want) {
			t.Errorf("stdout lacks %q:\n%s", want, r)
		}
	}
	head := f.repo.Head(t, "xbin/calendar")
	log := f.repo.Git(t, nil, "log", "--format=%an <%ae> %ad %cn %cd%n%B%x00", "--date=raw", f.v2+".."+head)
	if strings.Count(log, "\x00") != 2 || !strings.Contains(log, "Ana <ana@example.invalid> 1767300060 +0100 Ana 1767300060 +0100\ncalendar: capital B\n\nAnd an extra module.") {
		t.Errorf("authors, dates or messages not kept:\n%s", log)
	}
	if p := f.repo.Git(t, nil, "rev-parse", head+"~2"); p != f.v2 {
		t.Errorf("replayed onto %s, not the imported %s", p, f.v2)
	}
	if got, want := f.repo.Tree(t, head, "tiles/calendar"), upMust(t, wt, nil, nil, "rev-parse", "HEAD^{tree}"); got != want {
		t.Errorf("the folder at the branch is %s, the work tree's %s", got, want)
	}
	if got, want := f.repo.Tree(t, head, "other"), f.repo.Tree(t, f.v2, "other"); got != want {
		t.Errorf("a file outside the folder changed: %s vs %s", got, want)
	}
	ns := f.repo.Git(t, nil, "diff", "-M", "--name-status", head+"~1", head)
	for _, want := range []string{"R100\ttiles/calendar/old.js\ttiles/calendar/renamed.js", "D\ttiles/calendar/gone.txt"} {
		if !strings.Contains(ns, want) {
			t.Errorf("the second commit lacks %q:\n%s", want, ns)
		}
	}
	if ns := f.repo.Git(t, nil, "diff", "--name-status", f.v2, head+"~1"); !strings.Contains(ns, "A\ttiles/calendar/extra.js") || !strings.Contains(ns, "M\ttiles/calendar/index.html") {
		t.Errorf("the first commit:\n%s", ns)
	}
	if mode := f.repo.Git(t, nil, "ls-tree", head, "tiles/calendar/run.sh"); !strings.HasPrefix(mode, "100755") {
		t.Errorf("the executable lost its mode: %s", mode)
	}

	// again: the same commits, already there
	r = runUp(t, wt, nil, "--yes")
	if r.code != 0 || !strings.Contains(r.out, "already has these commits as xbin/calendar: nothing to push") {
		t.Fatal(r)
	}
	// one more commit: the branch moves on, without force
	upWrite(t, wt, map[string]string{"index.html": "a\nB\nC\n"})
	commitAs(t, wt, "calendar: capital C\n", 3)
	r = runUp(t, wt, nil, "--yes")
	if r.code != 0 || !strings.Contains(r.out, "Pushed 3 commits") {
		t.Fatal(r)
	}
	next := f.repo.Head(t, "xbin/calendar")
	if f.repo.Git(t, nil, "rev-parse", next+"~1") != head {
		t.Errorf("the third run didn't extend the branch")
	}
}

// covers D292 — a whole-repository import (folder "."): the commits are the
// work tree's, on the imported commit; --branch names the branch; a source
// that can't be read is read from --to.
func TestImportUpstreamRoot(t *testing.T) {
	f := newUpFixture(t, gittest.Options{})
	wt, _ := f.seed(t, f.v2, "")
	upWrite(t, wt, map[string]string{"README.md": "tiles!\n", "new/file.txt": "n\n"})
	commitAs(t, wt, "readme: louder\n", 1)
	upMust(t, wt, nil, nil, "mv", "other/f", "other/g")
	upWrite(t, wt, map[string]string{"tiles/calendar/gone.txt": gittest.Delete})
	commitAs(t, wt, "move f, drop gone\n", 2)

	r := runUp(t, wt, nil, "--yes", "--branch", "ana/readme")
	if r.code != 0 || !strings.Contains(r.out, "the repository's root") {
		t.Fatal(r)
	}
	head := f.repo.Head(t, "ana/readme")
	if got, want := f.repo.Git(t, nil, "rev-parse", head+"^{tree}"), upMust(t, wt, nil, nil, "rev-parse", "HEAD^{tree}"); got != want {
		t.Errorf("tree %s, the work tree's %s", got, want)
	}
	if f.repo.Git(t, nil, "rev-parse", head+"~2") != f.v2 {
		t.Error("not on the imported commit")
	}
	if ns := f.repo.Git(t, nil, "diff", "-M", "--name-status", head+"~1", head); !strings.Contains(ns, "R100\tother/f\tother/g") {
		t.Errorf("rename:\n%s", ns)
	}

	// the repository moved: the source can't be read, --to has the version
	moved := filepath.Join(f.srv.Root, "acme", "moved.git")
	if err := os.Rename(f.repo.Dir, moved); err != nil {
		t.Fatal(err)
	}
	to := f.srv.URL + "/acme/moved.git"
	r = runUp(t, wt, nil, "--yes", "--to", to, "--branch", "ana/again")
	if r.code != 0 || !strings.Contains(r.out, "didn't give it") {
		t.Fatal(r)
	}
	cmd := exec.Command("git", "rev-parse", "ana/again~2")
	cmd.Dir, cmd.Env = moved, gittest.Env()
	if out, err := cmd.Output(); err != nil || strings.TrimSpace(string(out)) != f.v2 {
		t.Errorf("ana/again: %v %s", err, out)
	}
}

// covers D292 — a history with a merge (a newer import merged in, as `git
// fetch xbin-deploy && git merge import/main` does) goes as one commit on
// the newer import's commit, holding only the person's changes, and says
// so.
func TestImportUpstreamSquash(t *testing.T) {
	f := newUpFixture(t, gittest.Options{})
	wt, base := f.seed(t, f.v1, "tiles/calendar")
	upWrite(t, wt, map[string]string{"index.html": "a\nB\nc\n"})
	p1 := commitAs(t, wt, "calendar: capital B\n", 1)
	// the newer version's import commit, its parent the older one's
	upMust(t, wt, nil, nil, "checkout", "-q", "-b", "imp", base)
	next := f.importCommitOf(t, wt, f.v2, "tiles/calendar", base)
	upMust(t, wt, nil, nil, "update-ref", "refs/remotes/xbin-deploy/import/main", next)
	upMust(t, wt, nil, nil, "reset", "-q", "--hard", next)
	upMust(t, wt, nil, nil, "checkout", "-q", "main")
	upMust(t, wt, nil, []string{"GIT_AUTHOR_DATE=@1767300200 +0100", "GIT_COMMITTER_DATE=@1767300200 +0100"},
		"merge", "-q", "--no-edit", "xbin-deploy/import/main")
	upWrite(t, wt, map[string]string{"extra.js": "x\n"})
	commitAs(t, wt, "calendar: extra\n", 5)

	r := runUp(t, wt, nil, "--yes")
	if r.code != 0 {
		t.Fatal(r)
	}
	for _, want := range []string{"Imported version: " + f.v2[:7], "has a merge", "2 commits go as one commit", p1[:7] + " calendar: capital B", "Pushed 1 commit"} {
		if !strings.Contains(r.out, want) {
			t.Errorf("stdout lacks %q:\n%s", want, r)
		}
	}
	head := f.repo.Head(t, "xbin/calendar")
	if p := f.repo.Git(t, nil, "rev-parse", head+"^"); p != f.v2 {
		t.Errorf("squashed onto %s, not the newer import's %s", p, f.v2)
	}
	ns := f.repo.Git(t, nil, "diff", "--name-status", f.v2, head)
	if ns != "A\ttiles/calendar/extra.js\nM\ttiles/calendar/index.html" {
		t.Errorf("the squashed commit holds more than the person's changes:\n%s", ns)
	}
	msg := f.repo.Git(t, nil, "log", "-1", "--format=%B", head)
	if !strings.HasPrefix(msg, "calendar: 2 changes made in xbin") || !strings.Contains(msg, "- calendar: capital B\n- calendar: extra") {
		t.Errorf("message:\n%s", msg)
	}
}

// covers D292 — a host that refuses a commit by its id: the default branch
// is fetched deeper until the imported commit is there.
func TestImportUpstreamNoByID(t *testing.T) {
	f := newUpFixture(t, gittest.Options{NoByID: true})
	wt, _ := f.seed(t, f.v2, "tiles/calendar")
	upWrite(t, wt, map[string]string{"index.html": "z\n"})
	commitAs(t, wt, "calendar: z\n", 1)
	r := runUp(t, wt, nil, "--yes")
	if r.code != 0 {
		t.Fatal(r)
	}
	if f.repo.Git(t, nil, "rev-parse", f.repo.Head(t, "xbin/calendar")+"^") != f.v2 {
		t.Error("not on the imported commit")
	}
	deep := false
	for _, q := range f.srv.Requests() {
		deep = deep || bytes.Contains(q.Body, []byte("deepen 100"))
	}
	if !deep {
		t.Error("no deepened fetch in the request log")
	}
}

// covers D292 — the refusals before anything is fetched: nothing to send,
// uncommitted changes (a dry run goes on and says what is left out), not a
// work tree made from an import, not a git work tree at all.
func TestImportUpstreamRefusals(t *testing.T) {
	f := newUpFixture(t, gittest.Options{})
	wt, _ := f.seed(t, f.v2, "tiles/calendar")
	f.srv.ResetRequests()
	if r := runUp(t, wt, nil, "--yes"); r.code != 1 || !strings.Contains(r.err, "nothing to send: the work tree has no commits beyond the imported version") {
		t.Error(r)
	}
	upWrite(t, wt, map[string]string{"index.html": "q\n"})
	commitAs(t, wt, "calendar: q\n", 1)
	upWrite(t, wt, map[string]string{"index.html": "dirty\n", "scratch.txt": "s\n"})
	if r := runUp(t, wt, nil, "--yes"); r.code != 1 || !strings.Contains(r.err, "uncommitted changes (index.html)") || !strings.Contains(r.err, "they would be left out") {
		t.Error(r)
	}
	if n := len(f.srv.Requests()); n != 0 {
		t.Errorf("%d requests before any refusal", n)
	}
	r := runUp(t, wt, nil, "--dry-run")
	if r.code != 0 || !strings.Contains(r.out, "Left out: uncommitted changes (index.html)") || !strings.Contains(r.out, "Left out: 1 file git doesn't track (scratch.txt)") ||
		!strings.Contains(r.out, "dry run: would push 1 commit to") {
		t.Error(r)
	}

	plain := t.TempDir()
	upMust(t, plain, nil, nil, "init", "-q", "-b", "main")
	upWrite(t, plain, map[string]string{"a": "1"})
	commitAs(t, plain, "mine\n\n"+upTrailerCommit+": not-an-id\n", 1)
	if r := runUp(t, plain, nil); r.code != 1 || !strings.Contains(r.err, "this work tree wasn't made from an import") {
		t.Error(r)
	}
	if r := runUp(t, t.TempDir(), nil); r.code != 1 || !strings.Contains(r.err, "is not in a git work tree") {
		t.Error(r)
	}
}

// covers D292 — a branch of that name at the repository that these commits
// don't extend is never replaced: refused, with --branch suggested; and a
// push nobody confirmed doesn't happen.
func TestImportUpstreamBranchExistsAndConfirm(t *testing.T) {
	f := newUpFixture(t, gittest.Options{})
	wt, _ := f.seed(t, f.v2, "tiles/calendar")
	upWrite(t, wt, map[string]string{"index.html": "q\n"})
	commitAs(t, wt, "calendar: q\n", 1)

	r := runUp(t, wt, nil)
	if r.code != exitNotConfirmed || !strings.Contains(r.err, "not confirmed: Push 1 commit to") || !strings.Contains(r.err, "add --yes") {
		t.Error(r)
	}
	no := "n\n"
	if r := runUp(t, wt, &no); r.code != exitNotConfirmed || !strings.Contains(r.err, "as xbin/calendar? [y/N] ") {
		t.Error(r)
	}
	if receivePacks(f) != 0 {
		t.Error("a push went out unconfirmed")
	}

	f.repo.Branch(t, "xbin/calendar", f.v1)
	before := pushedRefs(t, f)
	yes := "y\n"
	r = runUp(t, wt, &yes)
	if r.code != exitRefused || !strings.Contains(r.err, "already has a branch xbin/calendar") || !strings.Contains(r.err, "--branch <name>") {
		t.Error(r)
	}
	if after := pushedRefs(t, f); after != before {
		t.Errorf("refs changed:\n%s\n→\n%s", before, after)
	}
	r = runUp(t, wt, nil, "--dry-run")
	if r.code != 0 || !strings.Contains(r.out, "it has that branch already, at "+f.v1[:7]) {
		t.Error(r)
	}
	if r := runUp(t, wt, &yes, "--branch", "xbin/calendar-2"); r.code != 0 || f.repo.Head(t, "xbin/calendar-2") == "" {
		t.Error(r)
	}
}

// covers D292 — --dry-run replays and says where it would push, touching
// nothing at the repository; --patch writes a series that applies with
// plain git am in a clone of the repository, without reaching it.
func TestImportUpstreamDryRunAndPatch(t *testing.T) {
	f := newUpFixture(t, gittest.Options{})
	wt, _ := f.seed(t, f.v2, "tiles/calendar")
	upWrite(t, wt, map[string]string{"index.html": "a\nB\nc\n", "img/dot.bin": "\x00\x01\x03\xff"})
	commitAs(t, wt, "calendar: capital B, new dot\n", 1)
	upMust(t, wt, nil, nil, "mv", "old.js", "renamed.js")
	commitAs(t, wt, "calendar: rename\n", 2)

	before := pushedRefs(t, f)
	r := runUp(t, wt, nil, "--dry-run")
	if r.code != 0 || !strings.Contains(r.out, "dry run: would push 2 commits to "+strings.TrimPrefix(f.repo.URL, "https://")+" as xbin/calendar (a new branch there); nothing pushed") {
		t.Error(r)
	}
	if after := pushedRefs(t, f); after != before || receivePacks(f) != 0 {
		t.Errorf("a dry run changed the repository:\n%s\n→\n%s", before, after)
	}

	f.srv.ResetRequests()
	r = runUp(t, wt, nil, "--patch", "series.mbox", "--dry-run")
	if _, err := os.Stat(filepath.Join(wt, "series.mbox")); r.code != 0 || err == nil || !strings.Contains(r.out, "dry run: would write 2 commits as a patch series to series.mbox; nothing written") {
		t.Error(r)
	}
	r = runUp(t, wt, nil, "--patch", "series.mbox")
	if r.code != 0 || !strings.Contains(r.out, "Wrote 2 commits to series.mbox") {
		t.Fatal(r)
	}
	if n := len(f.srv.Requests()); n != 0 {
		t.Errorf("--patch reached the repository (%d requests)", n)
	}
	r = runUp(t, wt, nil, "--patch")
	if r.code != 0 || !strings.HasPrefix(r.out, "From ") || !strings.Contains(r.err, "Wrote 2 commits to stdout") {
		t.Fatalf("--patch to stdout: %s", r)
	}
	series, err := os.ReadFile(filepath.Join(wt, "series.mbox"))
	if err != nil || !bytes.Equal(series, []byte(r.out)) {
		t.Fatalf("the file and stdout differ: %v", err)
	}
	if !strings.Contains(r.out, "diff --git a/tiles/calendar/index.html b/tiles/calendar/index.html") {
		t.Errorf("paths aren't the repository's:\n%s", r.out)
	}
	clone := t.TempDir()
	upMust(t, clone, nil, nil, "clone", "-q", f.repo.URL, ".")
	upMust(t, clone, nil, nil, "checkout", "-q", "-b", "applied", f.v2)
	upMust(t, clone, series, nil, "am", "-q")
	if got, want := upMust(t, clone, nil, nil, "rev-parse", "HEAD:tiles/calendar"), upMust(t, wt, nil, nil, "rev-parse", "HEAD^{tree}"); got != want {
		t.Errorf("after git am the folder is %s, the work tree's %s", got, want)
	}
	if subj := upMust(t, clone, nil, nil, "log", "-2", "--format=%an %s"); subj != "Ana calendar: rename\nAna calendar: capital B, new dot" {
		t.Errorf("applied commits:\n%s", subj)
	}
}

// covers D292 — a hostile commit message travels as data, byte for byte,
// and reaches the terminal without its control characters; a branch name
// starting with "-" and an address with a credential are refused.
func TestImportUpstreamHostile(t *testing.T) {
	f := newUpFixture(t, gittest.Options{})
	wt, _ := f.seed(t, f.v2, "tiles/calendar")
	marker := filepath.Join(t.TempDir(), "pwned")
	msg := "calendar: $(touch " + marker + ") `touch " + marker + "` \x1b[31mred\x1b[0m \u202egnp.exe\n\n" +
		"From: Mallory <m@example.invalid>\n---\ndiff --git a/x b/x\n'; touch " + marker + "; '\n"
	upWrite(t, wt, map[string]string{"index.html": "h\n"})
	c := commitAs(t, wt, msg, 1)

	for _, args := range [][]string{{"--yes", "--branch", "-x"}, {"--yes", "--branch=--force"}, {"--yes", "--branch", "a..b"}} {
		if r := runUp(t, wt, nil, args...); r.code != exitUsage || !strings.Contains(r.err, "branch name") {
			t.Errorf("%v: %s", args, r)
		}
	}
	if r := runUp(t, wt, nil, "--yes", "--to", "https://ana:tok@example.invalid/x.git"); r.code != exitUsage || !strings.Contains(r.err, "credential") || strings.Contains(r.err, "tok") {
		t.Errorf("credential: %s", r)
	}
	r := runUp(t, wt, nil, "--yes")
	if r.code != 0 {
		t.Fatal(r)
	}
	if strings.ContainsAny(r.out+r.err, "\x1b\u202e") {
		t.Errorf("an escape sequence reached the terminal:\n%q", r.out)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a commit message ran a command")
	}
	want := upMust(t, wt, nil, nil, "cat-file", "commit", c)
	got := f.repo.Git(t, nil, "cat-file", "commit", f.repo.Head(t, "xbin/calendar"))
	_, wantMsg, _ := strings.Cut(want, "\n\n")
	_, gotMsg, _ := strings.Cut(got, "\n\n")
	if gotMsg != wantMsg {
		t.Errorf("message changed:\n%q\n%q", wantMsg, gotMsg)
	}
}

// covers D292 — a fork that doesn't have the imported version yet: the
// push can't build on it, and the person is told to bring the fork up to
// date; the source is still where the version is read from.
func TestImportUpstreamForkBehind(t *testing.T) {
	f := newUpFixture(t, gittest.Options{})
	wt, _ := f.seed(t, f.v2, "tiles/calendar")
	upWrite(t, wt, map[string]string{"index.html": "q\n"})
	commitAs(t, wt, "calendar: q\n", 1)
	fork := f.srv.Repo(t, "ana/tiles")
	fork.Git(t, nil, "fetch", "-q", f.repo.Dir, f.v1+":refs/heads/main")
	r := runUp(t, wt, nil, "--yes", "--to", fork.URL)
	if r.code != 1 || !strings.Contains(r.err, "doesn't have version "+f.v2[:7]+" yet") {
		t.Fatal(r)
	}
	fork.Git(t, nil, "fetch", "-q", f.repo.Dir, f.v2+":refs/heads/main")
	r = runUp(t, wt, nil, "--yes", "--to", fork.URL)
	if r.code != 0 || fork.Git(t, nil, "rev-parse", "xbin/calendar^") != f.v2 {
		t.Fatal(r)
	}
}

func TestPullRequestURL(t *testing.T) {
	for _, c := range []struct{ src, to, base, branch, want string }{
		{"https://github.com/acme/tiles", "https://github.com/acme/tiles", "main", "xbin/calendar",
			"https://github.com/acme/tiles/compare/main...xbin/calendar?expand=1"},
		{"https://github.com/acme/tiles", "git@github.com:acme/tiles.git", "main", "xbin/calendar",
			"https://github.com/acme/tiles/compare/main...xbin/calendar?expand=1"},
		{"https://github.com/acme/tiles", "git@github.com:ana/tiles.git", "main", "xbin/calendar",
			"https://github.com/acme/tiles/compare/main...ana:xbin/calendar?expand=1"},
		{"https://github.com/acme/tiles", "ssh://git@github.com/ana/my-tiles.git", "dev", "xbin/c#1",
			"https://github.com/acme/tiles/compare/dev...ana:my-tiles:xbin/c%231?expand=1"},
		{"https://github.com/acme/tiles", "https://github.com/acme/tiles", "", "xbin/calendar",
			"https://github.com/acme/tiles/compare/xbin/calendar?expand=1"},
		{"https://gitlab.com/group/sub/repo", "git@gitlab.com:group/sub/repo.git", "main", "xbin/calendar",
			"https://gitlab.com/group/sub/repo/-/merge_requests/new?merge_request[source_branch]=xbin%2Fcalendar&merge_request[target_branch]=main"},
		{"https://gitlab.example.com/g/repo.git", "https://gitlab.example.com/ana/repo.git", "", "x",
			"https://gitlab.example.com/ana/repo/-/merge_requests/new?merge_request[source_branch]=x"},
		{"https://codeberg.org/acme/tiles", "https://codeberg.org/acme/tiles.git", "main", "xbin/calendar",
			"https://codeberg.org/acme/tiles/compare/main...xbin/calendar"},
		{"https://codeberg.org/acme/tiles", "git@codeberg.org:ana/tiles.git", "main", "xbin/calendar",
			"https://codeberg.org/acme/tiles/compare/main...ana/tiles:xbin/calendar"},
		{"https://gitea.example.org/acme/tiles", "https://gitea.example.org/acme/tiles", "main", "b",
			"https://gitea.example.org/acme/tiles/compare/main...b"},
		{"https://bitbucket.org/acme/tiles", "https://bitbucket.org/acme/tiles", "main", "b", ""},
		{"https://git.example.com/acme/tiles.git", "https://git.example.com/acme/tiles.git", "main", "b", ""},
		{"https://github.com/acme/tiles", "https://gitlab.com/ana/tiles", "main", "b", ""},
		{"https://github.com/acme/tiles", "/srv/git/tiles.git", "main", "b", ""},
	} {
		got, ok := pullRequestURL(c.src, c.to, c.base, c.branch)
		if got != c.want || ok != (c.want != "") {
			t.Errorf("pullRequestURL(%q, %q, %q, %q) = %q, %v; want %q", c.src, c.to, c.base, c.branch, got, ok, c.want)
		}
	}
}

func TestCheckPushAddress(t *testing.T) {
	for _, c := range []struct{ in, want, err string }{
		{"git@github.com:ana/tiles.git", "git@github.com:ana/tiles.git", ""},
		{"ssh://git@github.com/ana/tiles.git", "ssh://git@github.com/ana/tiles.git", ""},
		{"https://github.com/ana/tiles", "https://github.com/ana/tiles", ""},
		{"../fork.git", "/w/fork.git", ""},
		{"https://ana@github.com/ana/tiles", "", "credential"},
		{"https://ana:tok@github.com/ana/tiles", "", "credential"},
		{"ssh://git:pw@host/x.git", "", "credential"},
		{"git:pw@host:x.git", "", "credential"},
		{"-uhost", "", "can't start"},
		{"ext::sh -c touch% /tmp/x", "", "space"},
		{"ext::true", "", "remote helper"},
		{"", "", "needs an address"},
	} {
		got, err := checkPushAddress(c.in, "/w/tile")
		if c.err == "" && (err != nil || got != c.want) || c.err != "" && (err == nil || !strings.Contains(err.Error(), c.err)) {
			t.Errorf("checkPushAddress(%q) = %q, %v", c.in, got, err)
		}
	}
}

func TestSourceAddress(t *testing.T) {
	for _, c := range []struct{ spec, folder, addr, show string }{
		{"github.com/acme/tiles/calendar", "calendar", "https://github.com/acme/tiles", "github.com/acme/tiles"},
		{"github.com/acme/calendar", ".", "https://github.com/acme/calendar", "github.com/acme/calendar"},
		{"gitlab.example.com/g/sub/repo//tiles/cal", "tiles/cal", "https://gitlab.example.com/g/sub/repo", "gitlab.example.com/g/sub/repo"},
		{"gitlab.example.com/g/sub/repo", ".", "https://gitlab.example.com/g/sub/repo", "gitlab.example.com/g/sub/repo"},
		{"git@host.example:x/repo.git//cal", "cal", "git@host.example:x/repo.git", "git@host.example:x/repo.git"},
	} {
		addr, show, err := sourceAddress(c.spec, c.folder)
		if err != nil || addr != c.addr || show != c.show {
			t.Errorf("sourceAddress(%q, %q) = %q, %q, %v", c.spec, c.folder, addr, show, err)
		}
	}
	if _, _, err := sourceAddress("github.com/acme/tiles/calendar", "other"); err == nil {
		t.Error("a folder the spec doesn't end with was taken")
	}
	if _, _, err := sourceAddress("/srv/repo", "."); err == nil {
		t.Error("a local path was taken")
	}
}

// covers D292 D293 — `bx import upstream` through bx's own dispatch
// (moreCmds), with its exit codes. xbind is asked one thing, and only by a
// run that would dial a repository: what the tile follows (a read).
func TestImportUpstreamCommand(t *testing.T) {
	f := newUpFixture(t, gittest.Options{})
	wt, _ := f.seed(t, f.v2, "tiles/calendar")
	upWrite(t, wt, map[string]string{"index.html": "q\n"})
	commitAs(t, wt, "calendar: q\n", 1)
	x := &zsXbind{}
	srv := httptest.NewServer(x)
	defer srv.Close()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (int, string) {
		cmd := exec.Command(exe, args...)
		cmd.Dir = wt
		cmd.Env = append(gittest.Env(), zsBxMain+"=1", "XBIN_URL="+srv.URL, "XBIN_TOKEN=zs-token", "XBIN_COMPONENT=apps/calendar",
			"TMPDIR="+t.TempDir())
		var out bytes.Buffer
		cmd.Stdout, cmd.Stderr, cmd.Stdin = &out, &out, strings.NewReader("")
		err := cmd.Run()
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return ee.ExitCode(), out.String()
		} else if err != nil {
			t.Fatal(err)
		}
		return 0, out.String()
	}
	for _, c := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"import"}, exitUsage, "usage: bx import"},
		{[]string{"import", "nope"}, exitUsage, "usage: bx import"},
		{[]string{"import", "upstream", "--help"}, 0, "send the commits"},
		{[]string{"import", "upstream", "--frob"}, exitUsage, "unknown flag --frob"},
		{[]string{"import", "upstream"}, exitNotConfirmed, "without a terminal, add --yes"},
		{[]string{"import", "upstream", "--yes"}, 0, "Pushed 1 commit"},
	} {
		code, out := run(c.args...)
		if code != c.code || !strings.Contains(out, c.want) {
			t.Errorf("bx %v: exit %d\n%s", c.args, code, out)
		}
	}
	reqs := x.take()
	for _, q := range reqs {
		if q != "GET /api/xbin/imports?tile=apps%2Fcalendar" {
			t.Errorf("bx import upstream asked xbind: %s", q)
		}
	}
	if len(reqs) != 2 { // the run that wasn't confirmed, and the one that pushed
		t.Errorf("bx import upstream asked xbind %d times: %v", len(reqs), reqs)
	}
}
