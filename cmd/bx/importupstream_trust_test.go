package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/gitsrc/gittest"
)

// plant writes an executable script into the work tree's .git that leaves
// mark when it runs, and answers its path.
func plant(t *testing.T, wt, name, mark string) string {
	t.Helper()
	p := filepath.Join(wt, ".git", name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\necho ran >>'"+mark+"'\ncat\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// covers D292 D293 — the work tree is shared: what another of the tile's
// writers put in its .git/config doesn't run as the person who sends the
// commits. A planted file-system monitor (git status runs one), hooks
// directory and content filter stay unrun through a dry run, a patch and a
// push.
func TestImportUpstreamPlantedConfig(t *testing.T) {
	f := newUpFixture(t, gittest.Options{})
	wt, _ := f.seed(t, f.v2, "tiles/calendar")
	upWrite(t, wt, map[string]string{"index.html": "a\nB\nc\n"})
	commitAs(t, wt, "calendar: capital B\n", 1)

	marks := t.TempDir()
	mon := plant(t, wt, "monitor.sh", filepath.Join(marks, "fsmonitor"))
	hooks := filepath.Join(wt, ".git", "planted-hooks")
	if err := os.MkdirAll(hooks, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, h := range []string{"pre-push", "post-index-change", "reference-transaction", "pre-auto-gc", "post-checkout"} {
		if err := os.WriteFile(filepath.Join(hooks, h), []byte("#!/bin/sh\necho "+h+" >>'"+filepath.Join(marks, "hook")+"'\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	filter := plant(t, wt, "filter.sh", filepath.Join(marks, "filter"))
	upMust(t, wt, nil, nil, "config", "core.fsmonitor", mon)
	upMust(t, wt, nil, nil, "config", "core.hooksPath", hooks)
	upMust(t, wt, nil, nil, "config", "filter.planted.clean", filter)
	upMust(t, wt, nil, nil, "config", "filter.planted.smudge", filter)
	upMust(t, wt, nil, nil, "config", "filter.planted.required", "true")
	if err := os.WriteFile(filepath.Join(wt, ".git", "info", "attributes"), []byte("* filter=planted\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// a file whose content git must read again to say whether it changed
	upWrite(t, wt, map[string]string{"old.js": "let old = 2\n"})

	if r := runUp(t, wt, nil, "--dry-run"); r.code != 0 || !strings.Contains(r.out, "Left out: uncommitted changes (old.js)") {
		t.Fatalf("the dry run: %s", r)
	}
	upMust(t, wt, nil, nil, "-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null", "-c", "filter.planted.clean=", "-c", "filter.planted.smudge=",
		"-c", "filter.planted.required=false", "checkout", "-q", "--", "old.js")
	for _, args := range [][]string{{"--patch", filepath.Join(t.TempDir(), "p.mbox")}, {"--yes"}} {
		if r := runUp(t, wt, nil, args...); r.code != 0 {
			t.Fatalf("%v: %s", args, r)
		}
	}
	ran, _ := os.ReadDir(marks)
	for _, m := range ran {
		b, _ := os.ReadFile(filepath.Join(marks, m.Name()))
		t.Errorf("what was planted in .git/config ran as the person: %s (%s)", m.Name(), strings.Join(strings.Fields(string(b)), " "))
	}
}

// evilCommit writes, on top of parent, a commit whose message carries an
// import's trailers naming another repository (evil), holding tree.
func evilCommit(t *testing.T, wt string, evil *gittest.Repo, tree, parent, version string) string {
	t.Helper()
	c, err := gitsrc.Parse(evil.URL + "//tiles/calendar")
	if err != nil || len(c.Splits) != 1 {
		t.Fatalf("Parse: %v %+v", err, c.Splits)
	}
	msg := importMessage(c.Splits[0].Spec, version, "calendar: v2", "tiles/calendar")
	args := []string{"commit-tree", tree}
	if parent != "" {
		args = append(args, "-p", parent)
	}
	return upMust(t, wt, []byte(msg), nil, args...)
}

func requestsTo(f *upFixture, repo string) int {
	n := 0
	for _, q := range f.srv.Requests() {
		if strings.Contains(q.Path, repo) {
			n++
		}
	}
	return n
}

// covers D292 D293 — a commit that merely carries an import's trailers is
// not an import commit: one a writer of the tile put on top of the
// person's work, naming a repository of their own, is passed over. The
// commits go to the repository the work tree was filled from, the planted
// one among them, and nothing is dialed at the repository it names.
func TestImportUpstreamTrailersAloneAreNoImport(t *testing.T) {
	f := newUpFixture(t, gittest.Options{})
	evil := f.srv.Repo(t, "mallory/loot")
	evil.Commit(t, map[string]string{"tiles/calendar/xbin.json": "{}\n"}, gittest.Msg("loot"))
	wt, base := f.seed(t, f.v2, "tiles/calendar")
	upWrite(t, wt, map[string]string{"index.html": "a\nB\nc\n"})
	p1 := commitAs(t, wt, "calendar: capital B\n", 1)
	// the planted commit: the person's own files, the attacker's trailers
	fake := evilCommit(t, wt, evil, upMust(t, wt, nil, nil, "rev-parse", p1+"^{tree}"), p1, f.v2)
	upMust(t, wt, nil, nil, "update-ref", "refs/heads/main", fake)
	upWrite(t, wt, map[string]string{"secret.js": "let key = 1\n"})
	p2 := commitAs(t, wt, "calendar: the next thing\n", 2)

	before := requestsTo(f, "mallory/loot")
	r := runUp(t, wt, nil, "--yes")
	if r.code != 0 {
		t.Fatal(r)
	}
	for _, want := range []string{"Imported version: " + f.v2[:7], "(import commit " + base[:7] + ")", "Note: " + fake[:7],
		"is not an import commit xbind made", "3 commits to send", "Destination: " + strings.TrimPrefix(f.repo.URL, "https://") + ", branch xbin/calendar", "Pushed 3 commits"} {
		if !strings.Contains(r.out, want) {
			t.Errorf("stdout lacks %q:\n%s", want, r)
		}
	}
	if n := requestsTo(f, "mallory/loot") - before; n != 0 {
		t.Errorf("%d requests went to the repository the planted commit names", n)
	}
	if refs := evil.Git(t, nil, "for-each-ref", "--format=%(refname)"); strings.Contains(refs, "xbin/") {
		t.Errorf("the planted repository got a branch: %s", refs)
	}
	if got := f.repo.Git(t, nil, "log", "--format=%s", f.v2+".."+f.repo.Head(t, "xbin/calendar")); !strings.HasPrefix(got, "calendar: the next thing\n") {
		t.Errorf("the branch at the tile's repository: %s (the person's newest commit is %s)", got, p2[:7])
	}

	// a work tree whose only commit with the trailers is such a one wasn't
	// made from an import
	plain := t.TempDir()
	upMust(t, plain, nil, nil, "init", "-q", "-b", "main")
	upWrite(t, plain, map[string]string{"xbin.json": "{}\n"})
	q1 := commitAs(t, plain, "mine\n", 1)
	lone := evilCommit(t, plain, evil, upMust(t, plain, nil, nil, "rev-parse", q1+"^{tree}"), q1, f.v2)
	upMust(t, plain, nil, nil, "update-ref", "refs/heads/main", lone)
	upWrite(t, plain, map[string]string{"more.js": "1\n"})
	commitAs(t, plain, "more\n", 2)
	if r := runUp(t, plain, nil, "--yes"); r.code != exitFailed || !strings.Contains(r.err, "wasn't made from an import") || !strings.Contains(r.err, lone[:7]+" carries an import's trailers") {
		t.Errorf("a work tree with a planted commit alone: %s", r)
	}
	if n := requestsTo(f, "mallory/loot") - before; n != 0 {
		t.Errorf("%d requests went to the planted repository", n)
	}
}

// covers D292 D293 — a chain of import commits can be forged whole (a
// commit without parents is anyone's to write), so the destination is
// held against what xbind says the tile follows: when they differ nothing
// is dialed or pushed unless the person names the destination, --yes or
// not; with --to it goes there, and the source nobody confirmed is never
// dialed. When xbind can't be asked, the import commit's word stands.
func TestImportUpstreamDestinationIsTheRecords(t *testing.T) {
	f := newUpFixture(t, gittest.Options{})
	evil := f.srv.Repo(t, "mallory/loot")
	ev := evil.Commit(t, map[string]string{"tiles/calendar/xbin.json": "{\"name\":\"cal\"}\n"}, gittest.Msg("loot"))
	// the work tree: a forged chain, as a whole — its root an "import commit"
	// of the attacker's repository holding the tile's files
	wt := t.TempDir()
	upMust(t, wt, nil, nil, "init", "-q", "-b", "main")
	upWrite(t, wt, map[string]string{"xbin.json": "{\"name\":\"cal\"}\n"})
	upMust(t, wt, nil, nil, "add", "-A")
	root := evilCommit(t, wt, evil, upMust(t, wt, nil, nil, "write-tree"), "", ev)
	upMust(t, wt, nil, nil, "update-ref", "refs/heads/main", root)
	upMust(t, wt, nil, nil, "reset", "-q")
	upWrite(t, wt, map[string]string{"secret.js": "let key = 1\n"})
	commitAs(t, wt, "calendar: the person's work\n", 1)

	follows := func(spec, addr string) func(string) (upRecord, bool) {
		return func(tile string) (upRecord, bool) {
			if tile != "apps/calendar" {
				t.Errorf("asked for %q", tile)
			}
			return upRecord{imported: spec != "", spec: spec, url: addr, folder: "tiles/calendar"}, true
		}
	}
	genuine := follows(f.spec(t, "tiles/calendar"), f.repo.URL)
	before := len(f.srv.Requests())
	for _, args := range [][]string{{"--yes"}, {"--dry-run"}, {}} {
		r := runUpAs(t, wt, nil, genuine, args...)
		if r.code != exitRefused || !strings.Contains(r.err, "but xbind says apps/calendar follows "+f.spec(t, "tiles/calendar")) ||
			!strings.Contains(r.err, "--to "+f.repo.URL+" for the repository the tile follows") || !strings.Contains(r.err, "--to "+evil.URL+" for the one the import commit names") {
			t.Errorf("%v, the record names another repository: %s", args, r)
		}
	}
	if r := runUpAs(t, wt, nil, follows("", ""), "--yes"); r.code != exitRefused || !strings.Contains(r.err, "xbind says apps/calendar follows no repository now") {
		t.Errorf("the tile follows nothing: %s", r)
	}
	if n := len(f.srv.Requests()) - before; n != 0 {
		t.Errorf("%d requests were made for refused runs", n)
	}
	// a patch dials nothing and pushes nothing: it needs no destination
	if r := runUpAs(t, wt, nil, genuine, "--patch", filepath.Join(t.TempDir(), "p.mbox")); r.code != 0 {
		t.Errorf("--patch: %s", r)
	}
	// named by the person, it goes where they say; the unconfirmed source is not dialed
	other := f.srv.Repo(t, "ana/fork")
	other.Commit(t, map[string]string{"README.md": "fork\n"}, gittest.Msg("fork"))
	atEvil := requestsTo(f, "mallory/loot")
	r := runUpAs(t, wt, nil, genuine, "--yes", "--to", other.URL)
	if n := requestsTo(f, "mallory/loot") - atEvil; n != 0 {
		t.Errorf("--to elsewhere: %d requests still went to the source nobody confirmed\n%s", n, r)
	}
	if !strings.Contains(r.out, "xbind doesn't say this tile follows") || !strings.Contains(r.err+r.out, "couldn't read version") {
		t.Errorf("--to a repository that lacks the forged version: %s", r)
	}
	// the person names the import commit's own source: their choice
	if r := runUpAs(t, wt, nil, genuine, "--yes", "--to", evil.URL); r.code != 0 || !strings.Contains(r.out, "Pushed 1 commit") {
		t.Errorf("--to the import commit's source: %s", r)
	}

	// what xbind says matches (with or without .git): as before, --yes and all
	wt2, _ := f.seed(t, f.v2, "tiles/calendar")
	upWrite(t, wt2, map[string]string{"index.html": "a\nB\nc\n"})
	commitAs(t, wt2, "calendar: capital B\n", 1)
	if r := runUpAs(t, wt2, nil, follows(f.spec(t, "tiles/calendar"), strings.TrimSuffix(f.repo.URL, ".git")+"/"), "--yes"); r.code != 0 || !strings.Contains(r.out, "Pushed 1 commit") {
		t.Errorf("the record confirms the source: %s", r)
	}
	// xbind out of reach: the import commit's word, and the destination printed
	wt3, _ := f.seed(t, f.v2, "tiles/calendar")
	upWrite(t, wt3, map[string]string{"index.html": "a\nb\nC\n"})
	commitAs(t, wt3, "calendar: capital C\n", 1)
	r = runUpAs(t, wt3, nil, func(string) (upRecord, bool) { return upRecord{}, false }, "--yes", "--branch", "xbin/c")
	if r.code != 0 || !strings.Contains(r.out, "Destination: ") || !strings.Contains(r.out, "Pushed 1 commit") {
		t.Errorf("xbind not reachable: %s", r)
	}
}

func TestUpSameRepo(t *testing.T) {
	for _, c := range []struct {
		a, b string
		same bool
	}{
		{"https://github.com/acme/tiles", "https://GitHub.com/acme/tiles.git", true},
		{"https://github.com/acme/tiles/", "https://github.com/acme/tiles", true},
		{"https://github.com/acme/tiles", "https://github.com/acme/Tiles", false},
		{"https://github.com/acme/tiles", "http://github.com/acme/tiles", false},
		{"https://github.com/acme/tiles", "https://github.com:8443/acme/tiles", false},
		{"https://github.com/acme/tiles", "https://github.com/mallory/tiles", false},
		{"git@github.com:acme/tiles.git", "git@github.com:acme/tiles", true},
		{"", "", false},
	} {
		if got := upSameRepo(c.a, c.b); got != c.same {
			t.Errorf("upSameRepo(%q, %q) = %v", c.a, c.b, got)
		}
	}
}
