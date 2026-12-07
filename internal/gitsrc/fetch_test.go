package gitsrc

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/gitsrc/gittest"
)

const key1 = "0123456789abcdef0123456789abcdef"

// complete reports whether a plain local fetch of RefNext from the stage
// is complete — what the checkpoint store does with it (§2.2) — and
// answers the tree it got.
func complete(t *testing.T, st Stage) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(gittest.Env(), "GIT_NO_LAZY_FETCH=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-q", "--bare", ".")
	run("-c", "protocol.file.allow=always", "fetch", "-q", "file://"+st.Dir, RefNext+":refs/heads/x")
	if missing := run("rev-list", "--objects", "--missing=print", "refs/heads/x"); strings.Contains(missing, "\n?") || strings.HasPrefix(missing, "?") {
		t.Fatalf("the carrier's objects aren't all there:\n%s", missing)
	}
	run("fsck", "--no-dangling", "--strict")
	return run("rev-parse", "refs/heads/x^{tree}")
}

func TestFetchFolder(t *testing.T) {
	t.Parallel()
	r, srv := newRemote(t, gittest.Options{})
	tr := newTileRepo(t, srv, "acme/tiles")
	s := src(tr.URL, "tiles/cal", branch("main"))
	st := stage(t, r, key1)
	srv.ResetRequests()
	f, err := r.Fetch(ctx(t), st, s, tr.c3)
	if err != nil {
		t.Fatal(err)
	}
	want := Fetched{Version: Version{Commit: tr.c3, Subject: "third", Committed: "2026-01-01T00:03:00Z"},
		Tree: tr.Tree(t, tr.c3, "tiles/cal"), Ref: RefNext, Carrier: f.Carrier}
	if f.Version != want.Version || f.Tree != want.Tree || f.Ref != RefNext || len(f.Notes) != 0 {
		t.Errorf("got  %+v\nwant %+v", f, want)
	}
	// only the folder's files: the big blob and the other tile never came
	for _, path := range []string{"big/blob.bin", "tiles/other/index.html", "README.md"} {
		if has(t, st, tr.Tree(t, tr.c3, path)) {
			t.Errorf("%s was fetched", path)
		}
	}
	filtered := false
	for _, q := range srv.Requests() {
		filtered = filtered || bytes.Contains(q.Body, []byte("filter blob:none"))
	}
	if !filtered {
		t.Error("no partial fetch was asked for")
	}
	if got := complete(t, st); got != f.Tree {
		t.Errorf("the carrier's tree %s, want %s", got, f.Tree)
	}
	raw, _ := inStage(t, st, nil, "cat-file", "commit", RefNext)
	wantRaw := "tree " + f.Tree + "\n" +
		"author xbin import <import@xbin.invalid> 1767225780 +0000\n" +
		"committer xbin import <import@xbin.invalid> 1767225780 +0000\n\n" +
		"Import " + s.Spec + "@" + tr.c3[:7] + "\n\nthird\n\n" +
		"Xbin-Import-Source: " + s.Spec + "\nXbin-Import-Commit: " + tr.c3 + "\nXbin-Import-Folder: tiles/cal"
	if raw != wantRaw {
		t.Errorf("carrier:\n%s\nwant:\n%s", raw, wantRaw)
	}
	if id, _ := inStage(t, st, nil, "rev-parse", RefNext); id != f.Carrier {
		t.Errorf("RefNext %s, Carrier %s", id, f.Carrier)
	}
}

// Every way of fetching gives the same tree and the same carrier commit:
// what a fallback fetched is never visible in the result.
func TestFetchFallbacks(t *testing.T) {
	t.Parallel()
	r, srv := newRemote(t, gittest.Options{})
	tr := newTileRepo(t, srv, "acme/tiles")
	behind := tr.Commit(t, map[string]string{"tiles/cal/index.html": "<h1>four</h1>\n"}, gittest.Msg("fourth: no ref names it"))
	tr.Commit(t, map[string]string{"tiles/cal/index.html": "<h1>five</h1>\n"})
	modes := []struct {
		name   string
		opt    gittest.Options
		commit string
		folder string
		ref    string // a ref only that way leaves in the stage
	}{
		{"partial", gittest.Options{}, behind, "tiles/cal", ""},
		{"partial, a tag's commit", gittest.Options{}, tr.c1, "tiles/cal", ""},
		{"root", gittest.Options{}, behind, "", ""},
		{"no filter", gittest.Options{NoFilter: true}, behind, "tiles/cal", ""},
		{"no commit by id, behind the tip", gittest.Options{NoByID: true}, behind, "tiles/cal", refBranch},
		{"no commit by id, a tag's commit", gittest.Options{NoByID: true}, tr.c1, "tiles/cal", ""},
		{"no commit by id, root", gittest.Options{NoByID: true}, behind, "", refBranch},
		{"no commit by id nor filter", gittest.Options{NoByID: true, NoFilter: true}, behind, "tiles/cal", refBranch},
	}
	carriers := map[string]string{}
	for i, m := range modes {
		t.Run(m.name, func(t *testing.T) {
			srv.Set(m.opt)
			t.Cleanup(func() { srv.Set(gittest.Options{}) })
			st := stage(t, r, strings.Repeat(string(rune('a'+i)), 32))
			s := src(tr.URL, m.folder, branch("main"))
			f, err := r.Fetch(ctx(t), st, s, m.commit)
			if err != nil {
				t.Fatal(err)
			}
			if f.Tree != tr.Tree(t, m.commit, m.folder) || f.Commit != m.commit {
				t.Errorf("%+v", f)
			}
			if complete(t, st) != f.Tree {
				t.Error("incomplete")
			}
			k := m.commit + m.folder
			if c, seen := carriers[k]; seen && c != f.Carrier {
				t.Errorf("carrier %s, another way made %s", f.Carrier, c)
			}
			carriers[k] = f.Carrier
			if m.ref != "" {
				if _, err := inStage(t, st, nil, "rev-parse", "--verify", m.ref); err != nil {
					t.Errorf("%s isn't there: the way wasn't taken", m.ref)
				}
			}
		})
	}
}

func TestFetchErrors(t *testing.T) {
	t.Parallel()
	r, srv := newRemote(t, gittest.Options{})
	tr := newTileRepo(t, srv, "acme/tiles")
	linked := tr.Commit(t, map[string]string{"link": gittest.Link("tiles")})
	st := stage(t, r, key1)
	for _, tc := range []struct {
		name, folder, commit string
		kind                 error
		says                 string
	}{
		{"no folder", "tiles/nope", tr.c3, ErrNoFolder, "has no folder tiles/nope at " + tr.c3[:7]},
		{"a file", "README.md", tr.c3, ErrNoFolder, "README.md is a file, a link or a submodule"},
		{"through a link", "link/cal", linked, ErrNoFolder, "has no folder link/cal"},
		{"the link itself", "link", linked, ErrNoFolder, "link is a file, a link or a submodule"},
		{"no commit", "tiles/cal", strings.Repeat("e", 40), ErrNoRef, "eeeeeee"},
		{"not an id", "tiles/cal", "main", ErrNoRef, "not a full commit id"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := r.Fetch(ctx(t), st, src(tr.URL, tc.folder, branch("main")), tc.commit)
			if !errors.Is(err, tc.kind) || !strings.Contains(err.Error(), tc.says) {
				t.Errorf("%v, want %v saying %q", err, tc.kind, tc.says)
			}
		})
	}
	t.Run("no repository", func(t *testing.T) {
		_, err := r.Fetch(ctx(t), st, src(srv.URL+"/acme/gone.git", "", branch("main")), tr.c3)
		if !errors.Is(err, ErrUnreachable) || !strings.Contains(err.Error(), "private") {
			t.Errorf("%v", err)
		}
	})
	t.Run("not a stage", func(t *testing.T) {
		if _, err := r.Fetch(ctx(t), Stage{Dir: t.TempDir()}, src(tr.URL, "", branch("main")), tr.c3); err == nil || !strings.Contains(err.Error(), "not a stage") {
			t.Errorf("%v", err)
		}
	})
	t.Run("deeper than the bound, no commit by id", func(t *testing.T) {
		srv.Set(gittest.Options{NoByID: true})
		defer srv.Set(gittest.Options{})
		old := tr.Commit(t, map[string]string{"tiles/cal/x": "old"})
		for i := range 5 {
			tr.Commit(t, map[string]string{"tiles/cal/x": strings.Repeat("y", i+1)})
		}
		r.publishDepth = 3
		defer func() { r.publishDepth = 0 }()
		_, err := r.Fetch(ctx(t), stage(t, r, strings.Repeat("d", 32)), src(tr.URL, "tiles/cal", branch("main")), old)
		if !errors.Is(err, ErrNoRef) || !strings.Contains(err.Error(), "hands out no commit by its id") {
			t.Errorf("%v", err)
		}
	})
}

// fsck refuses a tree git would write outside the tile: an entry named
// ".git" or "..", anywhere in what was fetched.
func TestFetchHostileTree(t *testing.T) {
	t.Parallel()
	r, srv := newRemote(t, gittest.Options{})
	for i, name := range []string{".git", "..", ".GIT"} {
		repo := srv.Repo(t, "acme/hostile"+string(rune('a'+i)))
		blob := repo.Git(t, []byte("[core]\n\tfsmonitor = touch /tmp/pwned\n"), "hash-object", "-w", "--stdin")
		raw, _ := hex.DecodeString(blob)
		inner := append([]byte("100644 config\x00"), raw...)
		innerID := repo.Git(t, inner, "hash-object", "-t", "tree", "-w", "--literally", "--stdin")
		rawInner, _ := hex.DecodeString(innerID)
		// the hostile entry beside the tile's folder (names sort: "." before "t")
		root := append(append(append([]byte("40000 "+name+"\x00"), rawInner...), []byte("40000 tile\x00")...), rawInner...)
		rootID := repo.Git(t, root, "hash-object", "-t", "tree", "-w", "--literally", "--stdin")
		c := repo.CommitTree(t, rootID)
		for j, folder := range []string{"", "tile"} { // a folder import fetches every tree of the commit: refused too
			_, err := r.Fetch(ctx(t), stage(t, r, strings.Repeat(string(rune('a'+i)), 31)+strconv.Itoa(j)), src(repo.URL, folder, branch("main")), c)
			if err == nil {
				t.Errorf("folder %q: a tree with %q was fetched", folder, name)
			} else if !strings.Contains(err.Error(), "refuses") {
				t.Errorf("folder %q, %q: %v", folder, name, err)
			}
		}
	}
}

func TestCarrierDeterministic(t *testing.T) {
	t.Parallel()
	r, srv := newRemote(t, gittest.Options{})
	tr := newTileRepo(t, srv, "acme/tiles")
	s := src(tr.URL, "", Follow{Kind: FollowPin, Name: "v1.0.0"})
	a, b := stage(t, r, strings.Repeat("a", 32)), stage(t, r, strings.Repeat("b", 32))
	fa, err := r.Fetch(ctx(t), a, s, tr.c1)
	if err != nil {
		t.Fatal(err)
	}
	fb, err := r.Fetch(ctx(t), b, s, tr.c1)
	if err != nil {
		t.Fatal(err)
	}
	again, err := r.Fetch(ctx(t), a, s, tr.c1)
	if err != nil {
		t.Fatal(err)
	}
	if fa.Carrier != fb.Carrier || fa.Carrier != again.Carrier || fa.Tag != "v1.0.0" || fa.Subject != "first" {
		t.Errorf("%+v\n%+v\n%+v", fa, fb, again)
	}
	msg, _ := inStage(t, a, nil, "log", "-1", "--format=%B", RefNext)
	if !strings.HasSuffix(msg, "Xbin-Import-Folder: .") || !strings.HasPrefix(msg, "Import "+s.Spec+"@"+tr.c1[:7]+"\n\nfirst\n\n") {
		t.Errorf("%q", msg)
	}
	// another version moves RefNext; the first one's carrier is the same again
	if f2, _ := r.Fetch(ctx(t), a, src(tr.URL, "", branch("main")), tr.c3); f2.Carrier == fa.Carrier {
		t.Error("two versions, one carrier")
	}
}

// A stage kept between updates makes the next fetch incremental: what is
// unchanged isn't downloaded again.
func TestFetchIncremental(t *testing.T) {
	t.Parallel()
	for _, folder := range []string{"tile", ""} {
		t.Run("folder="+folder, func(t *testing.T) {
			r, srv := newRemote(t, gittest.Options{})
			repo := srv.Repo(t, "acme/big")
			noise := make([]byte, 1<<20)
			_, _ = rand.Read(noise)
			c1 := repo.Commit(t, map[string]string{"tile/big.bin": string(noise), "tile/a.txt": "one\n"})
			c2 := repo.Commit(t, map[string]string{"tile/a.txt": "two\n"})
			st := stage(t, r, key1)
			s := src(repo.URL, folder, branch("main"))
			if _, err := r.Fetch(ctx(t), st, s, c1); err != nil {
				t.Fatal(err)
			}
			first := srv.Served()
			srv.ResetRequests()
			f, err := r.Fetch(ctx(t), st, s, c2)
			if err != nil {
				t.Fatal(err)
			}
			if second := srv.Served(); first < 1<<20 || second > 64<<10 {
				t.Errorf("first fetch %d bytes, second %d", first, second)
			}
			if complete(t, st) != f.Tree {
				t.Error("incomplete")
			}
		})
	}
}

func TestFetchNotes(t *testing.T) {
	t.Parallel()
	r, srv := newRemote(t, gittest.Options{})
	tr := newTileRepo(t, srv, "acme/tiles")
	pointer := "version https://git-lfs.github.com/spec/v1\noid sha256:" + strings.Repeat("ab", 32) + "\nsize 123456\n"
	c := tr.Commit(t, map[string]string{
		"tiles/cal/vendor/lib": gittest.Gitlink(tr.c1),
		"tiles/cal/movie.mp4":  pointer,
		"tiles/cal/also.mp4":   pointer,
		"tiles/cal/small.txt":  strings.Repeat("not a pointer ", 10),
	})
	f, err := r.Fetch(ctx(t), stage(t, r, key1), src(tr.URL, "tiles/cal", branch("main")), c)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Notes) != 2 || !strings.Contains(f.Notes[0], "a submodule (vendor/lib)") ||
		!strings.Contains(f.Notes[1], "2 files are Git LFS pointers (also.mp4, movie.mp4)") {
		t.Errorf("%q", f.Notes)
	}
}

func TestReadFileAndList(t *testing.T) {
	t.Parallel()
	r, srv := newRemote(t, gittest.Options{})
	tr := newTileRepo(t, srv, "acme/tiles")
	c := tr.Commit(t, map[string]string{"tiles/cal/up": gittest.Link("../../README.md"), "tiles/cal/run.sh": gittest.Exec("#!/bin/sh\n")})
	st := stage(t, r, key1)
	if _, err := r.Fetch(ctx(t), st, src(tr.URL, "tiles/cal", branch("main")), c); err != nil {
		t.Fatal(err)
	}
	b, err := r.ReadFile(ctx(t), st, c, "tiles/cal/xbin.json", 1<<20)
	if err != nil || string(b) != `{"title": "Calendar"}`+"\n" {
		t.Errorf("%q %v", b, err)
	}
	if b2, err := r.ReadFile(ctx(t), st, RefNext, "xbin.json", 1<<20); err != nil || !bytes.Equal(b, b2) {
		t.Errorf("through the carrier: %q %v", b2, err)
	}
	for _, tc := range []struct{ path, says string }{
		{"README.md", "outside the folder that was fetched"},
		{"tiles/cal/up", "symbolic link"},
		{"tiles/cal/lib", "is a folder"},
		{"tiles/cal/nope", "no such file"},
		{"../etc/passwd", "not a path"},
		{"/etc/passwd", "not a path"},
		{"tiles/cal/xbin.json/", "not a path"},
	} {
		if _, err := r.ReadFile(ctx(t), st, c, tc.path, 1<<20); err == nil || !strings.Contains(err.Error(), tc.says) {
			t.Errorf("%s: %v", tc.path, err)
		}
	}
	if _, err := r.ReadFile(ctx(t), st, c, "tiles/cal/xbin.json", 5); err == nil || !strings.Contains(err.Error(), "more than the 5 read") {
		t.Errorf("max: %v", err)
	}
	if _, err := r.ReadFile(ctx(t), st, "main", "tiles/cal/xbin.json", 5); err == nil {
		t.Error("a branch name was read")
	}
	if !errors.Is(func() error { _, err := r.ReadFile(ctx(t), st, c, "README.md", 1<<20); return err }(), ErrNotFetched) {
		t.Error("not ErrNotFetched")
	}

	l, err := r.List(ctx(t), st, c, "tiles/cal", 100)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range l.Entries {
		s := e.Path + ":" + e.Type
		if e.Exec {
			s += ":x"
		}
		got = append(got, s)
	}
	if strings.Join(got, " ") != "index.html:file lib:dir lib/x.js:file run.sh:file:x up:link xbin.json:file" || l.Truncated {
		t.Errorf("%v %v", got, l.Truncated)
	}
	if l, err := r.List(ctx(t), st, c, "tiles/cal", 2); err != nil || len(l.Entries) != 2 || !l.Truncated {
		t.Errorf("bounded: %+v %v", l, err)
	}
	l, err = r.List(ctx(t), st, c, "", 1000)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range l.Entries {
		if e.Path == "big/blob.bin" && e.Size != -1 || e.Path == "tiles/cal/xbin.json" && e.Size != 22 {
			t.Errorf("%+v", e)
		}
	}
	if _, err := r.List(ctx(t), st, c, "tiles/../..", 10); err == nil {
		t.Error("a climbing folder was listed")
	}
}

// covers D293 — a host that serves a repository as plain files (git's
// "dumb" HTTP transport) is refused, with a sentence: git checks nothing of
// what such a host hands out — a tree with a .git folder in it arrives as
// it is (the hostile-remote review's probe p1) — so nothing is fetched from
// one, by any of the ways, and nothing is left behind.
func TestFetchRefusesAHostThatServesFiles(t *testing.T) {
	t.Parallel()
	r, srv := newRemote(t, gittest.Options{})
	tr := newTileRepo(t, srv, "acme/tiles")
	old := tr.Commit(t, map[string]string{"tiles/cal/index.html": "<h1>four</h1>\n"}) // no branch or tag names it
	head := tr.Commit(t, map[string]string{"tiles/cal/index.html": "<h1>five</h1>\n"})
	srv.Set(gittest.Options{Dumb: true})
	refused := func(what string, err error) {
		t.Helper()
		// (and names no transport a person may not have: D297)
		if !errors.Is(err, ErrUnreachable) || !strings.Contains(err.Error(), "serves its repository as plain files") || !strings.Contains(err.Error(), tr.URL) ||
			strings.Contains(err.Error(), "ssh") || !strings.Contains(err.Error(), "ask whoever runs 127.0.0.1:") {
			t.Errorf("%s from a host that serves files: %v", what, err)
		}
		if left := stageLeft(t, r); len(left) != 0 {
			t.Errorf("%s left %v", what, left)
		}
	}
	for _, folder := range []string{"tiles/cal", ""} {
		srv.ResetRequests()
		_, err := r.Fetch(ctx(t), stage(t, r, key1), src(tr.URL, folder, branch("main")), head)
		refused("a fetch of "+folder, err)
		for _, q := range srv.Requests() {
			if strings.Contains(q.Path, "/objects/") {
				t.Errorf("an object was asked of the host that serves files: %s", q.Path)
			}
		}
	}
	ok, err := r.Publishes(ctx(t), stage(t, r, key1), src(tr.URL, "tiles/cal", branch("main")), old)
	if ok {
		t.Error("Publishes answered yes from a host that serves files")
	}
	refused("Publishes", err)
	_, err = r.Resolve(ctx(t), tr.URL+"@"+old[:9], "")
	refused("looking a short commit id up", err)
	// what it lists is still read (one request for a file): the head is the head
	if ok, err := r.Publishes(ctx(t), stage(t, r, key1), src(tr.URL, "tiles/cal", branch("main")), head); !ok || err != nil {
		t.Errorf("the head, from the list of refs alone: %v %v", ok, err)
	}
}
