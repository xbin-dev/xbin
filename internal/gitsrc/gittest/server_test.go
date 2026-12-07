package gittest

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"
)

// client runs the host's git as a test's client of the server: no
// configuration of the developer's, file:// irrelevant (every fetch here is
// over HTTP).
func client(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(Env(), "GIT_SSL_NO_VERIFY=true")
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	return out.String(), err
}

func bare(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if out, err := client(t, dir, "init", "-q", "--bare", "."); err != nil {
		t.Fatal(out)
	}
	return dir
}

func TestServerModes(t *testing.T) {
	s := NewServer(t, Options{})
	r := s.Repo(t, "acme/tiles")
	c1 := r.Commit(t, map[string]string{"a.txt": "one\n", "tiles/cal/xbin.json": "{}\n"})
	c2 := r.Commit(t, map[string]string{"a.txt": "two\n"})
	r.Tag(t, "v1.0.0", c1)

	out, err := client(t, t.TempDir(), "ls-remote", "--symref", r.URL)
	if err != nil || !strings.Contains(out, "ref: refs/heads/main\tHEAD") || !strings.Contains(out, c2+"\trefs/heads/main") {
		t.Fatalf("ls-remote: %v\n%s", err, out)
	}
	// the address without .git names it too
	if out, err := client(t, t.TempDir(), "ls-remote", s.URL+"/acme/tiles"); err != nil || !strings.Contains(out, c2) {
		t.Fatalf("ls-remote without .git: %v\n%s", err, out)
	}
	if out, err := client(t, t.TempDir(), "ls-remote", s.URL+"/acme/nope.git"); err == nil {
		t.Fatalf("a repository that isn't there answered:\n%s", out)
	}

	// by id: protocol v2 serves a commit no ref names
	st := bare(t)
	if out, err := client(t, st, "fetch", "--depth=1", r.URL, c1); err != nil {
		t.Fatalf("by id: %v\n%s", err, out)
	}
	if got := s.Requests(); len(got) == 0 || got[len(got)-1].Protocol != "version=2" {
		t.Fatalf("not protocol v2: %+v", got)
	}

	s.Set(Options{NoByID: true})
	r.Commit(t, map[string]string{"a.txt": "three\n"})
	if out, err := client(t, bare(t), "fetch", "--depth=1", r.URL, c2); err == nil || !strings.Contains(out, "unadvertised") {
		t.Fatalf("NoByID served an unadvertised commit: %v\n%s", err, out)
	}
	if out, err := client(t, bare(t), "fetch", "--depth=1", r.URL, "refs/heads/main"); err != nil {
		t.Fatalf("NoByID refused a branch: %v\n%s", err, out)
	}

	s.Set(Options{NoFilter: true})
	st = bare(t)
	if out, err := client(t, st, "fetch", "--depth=1", "--filter=blob:none", r.URL, c2); err != nil || !strings.Contains(out, "filtering not recognized") {
		t.Fatalf("NoFilter: %v\n%s", err, out)
	}
	s.Set(Options{})
	s.ResetRequests()
	if out, err := client(t, bare(t), "fetch", "--depth=1", "--filter=blob:none", r.URL, c2); err != nil || strings.Contains(out, "filtering not recognized") {
		t.Fatalf("filters: %v\n%s", err, out)
	}
	sawFilter := false
	for _, q := range s.Requests() {
		sawFilter = sawFilter || bytes.Contains(q.Body, []byte("filter blob:none"))
	}
	if !sawFilter {
		t.Fatal("the request log holds no filter line")
	}

	s.Set(Options{Dumb: true})
	if out, err := client(t, bare(t), "fetch", "--depth=1", r.URL, "refs/heads/main"); err == nil || !strings.Contains(out, "dumb http") {
		t.Fatalf("Dumb served a shallow fetch: %v\n%s", err, out)
	}
	if out, err := client(t, bare(t), "fetch", r.URL, "refs/heads/main:refs/heads/main"); err != nil {
		t.Fatalf("Dumb: %v\n%s", err, out)
	}
}

// Pushing is off unless Push says so; on, a pushed branch lands in the
// repository, and the other switches still apply to fetches.
func TestServerPush(t *testing.T) {
	s := NewServer(t, Options{})
	r := s.Repo(t, "acme/tiles")
	c1 := r.Commit(t, map[string]string{"a.txt": "one\n"})
	c2 := r.Commit(t, map[string]string{"a.txt": "two\n"})
	work := t.TempDir()
	if out, err := client(t, work, "clone", "-q", r.URL, "."); err != nil {
		t.Fatalf("clone: %v\n%s", err, out)
	}
	if out, err := client(t, work, "commit", "-q", "--allow-empty", "-m", "two"); err != nil {
		t.Fatalf("commit: %v\n%s", err, out)
	}
	if out, err := client(t, work, "push", "-q", "origin", "HEAD:refs/heads/topic"); err == nil {
		t.Fatalf("a push was accepted with Push off:\n%s", out)
	}
	s.Set(Options{Push: true, NoByID: true})
	if out, err := client(t, work, "push", "-q", "origin", "HEAD:refs/heads/topic"); err != nil {
		t.Fatalf("Push on: %v\n%s", err, out)
	}
	if got := r.Head(t, "topic"); got == c2 || got == "" {
		t.Fatalf("topic is %q after the push", got)
	}
	if out, err := client(t, bare(t), "fetch", "--depth=1", r.URL, c1); err == nil {
		t.Fatalf("NoByID with Push served an unadvertised commit:\n%s", out)
	}
}

func TestTLSServer(t *testing.T) {
	s := NewTLSServer(t, Options{})
	r := s.Repo(t, "acme/tiles")
	c := r.Commit(t, map[string]string{"x": "y"})
	if !strings.HasPrefix(s.URL, "https://") {
		t.Fatal(s.URL)
	}
	if out, err := client(t, t.TempDir(), "ls-remote", r.URL); err != nil || !strings.Contains(out, c) {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestCommitFiles(t *testing.T) {
	s := NewServer(t, Options{})
	r := s.Repo(t, "group/sub/repo")
	base := r.Commit(t, map[string]string{"a": "1", "d/b": "2"})
	c := r.Commit(t, map[string]string{"a": Delete, "l": Link("d/b"), "x": Exec("#!/bin/sh\n"), "m": Gitlink(base)})
	ls := r.Git(t, nil, "ls-tree", "-r", c)
	for _, want := range []string{"120000 blob", "100755 blob", "160000 commit " + base, "d/b"} {
		if !strings.Contains(ls, want) {
			t.Errorf("tree lacks %q:\n%s", want, ls)
		}
	}
	if strings.Contains(ls, "\ta\n") {
		t.Errorf("a was not deleted:\n%s", ls)
	}
	// deterministic: the same files on the same parent at the same date
	other := s.Repo(t, "other")
	again := other.Commit(t, map[string]string{"a": "1", "d/b": "2"})
	if again != base {
		t.Errorf("not deterministic: %s vs %s", again, base)
	}
}
