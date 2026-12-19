package gittest

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/test/gitenv"
)

// Repo is a bare repository the server serves.
type Repo struct {
	Path string // its name on the server: "acme/tiles"
	Dir  string // the bare repository: <Root>/acme/tiles.git
	URL  string // its address: <server URL>/acme/tiles.git

	mu sync.Mutex
	n  int // commits made, for the next one's date and message
}

// Repo makes an empty bare repository at name (owner/repo, or deeper for
// nested groups: group/sub/repo) whose HEAD names main. It is served at
// URL/<name>.git, and at URL/<name> as large hosts do.
func (s *Server) Repo(t testing.TB, name string) *Repo {
	t.Helper()
	name = strings.TrimSuffix(strings.Trim(name, "/"), ".git")
	dir := filepath.Join(s.Root, filepath.FromSlash(name)+".git")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	r := &Repo{Path: name, Dir: dir, URL: s.URL + "/" + name + ".git"}
	r.Git(t, nil, "init", "-q", "--bare", "-b", "main", ".")
	for _, kv := range gitenv.NoMaintenance() { // what a push's receive-pack reads: its own configuration
		r.Git(t, nil, "config", kv[0], kv[1])
	}
	r.Git(t, nil, "update-server-info")
	return r
}

// Env is the environment the helpers run git with: none of the caller's
// GIT_* variables, no global or system configuration, a fixed identity, and
// no maintenance left running once a command returned (test/gitenv).
func Env() []string {
	var env []string
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "GIT_") {
			env = append(env, e)
		}
	}
	env = append(env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_TERMINAL_PROMPT=0",
		"GIT_AUTHOR_NAME=gittest", "GIT_AUTHOR_EMAIL=gittest@example.invalid",
		"GIT_COMMITTER_NAME=gittest", "GIT_COMMITTER_EMAIL=gittest@example.invalid")
	return append(env, gitenv.NoMaintenanceEnv()...)
}

// Git runs git in the repository with stdin (nil for none) and answers its
// trimmed stdout; a failure fails t.
func (r *Repo) Git(t testing.TB, stdin []byte, args ...string) string {
	t.Helper()
	out, err := r.git(stdin, nil, args...)
	if err != nil {
		t.Fatalf("gittest: git %s: %v", strings.Join(args, " "), err)
	}
	return out
}

func (r *Repo) git(stdin []byte, env []string, args ...string) (string, error) {
	cmd := exec.Command("git", args...) // exec-ok: test helper: git on a repository a test made, never daemon code
	cmd.Dir = r.Dir
	cmd.Env = append(Env(), env...)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%v: %s", err, strings.TrimSpace(errb.String()))
	}
	return strings.TrimSpace(out.String()), nil
}

// The file values Commit takes besides plain content.
const (
	markLink    = "\x00gittest:link\x00"
	markExec    = "\x00gittest:exec\x00"
	markGitlink = "\x00gittest:gitlink\x00"
	// Delete removes the path from the commit's tree.
	Delete = "\x00gittest:delete\x00"
)

// Link is a symbolic link to target, as a value for Commit.
func Link(target string) string { return markLink + target }

// Exec is an executable file, as a value for Commit.
func Exec(body string) string { return markExec + body }

// Gitlink is a submodule entry naming commit (which need not exist), as a
// value for Commit.
func Gitlink(commit string) string { return markGitlink + commit }

// Opt changes one thing about a commit Commit makes.
type Opt func(*commitOpts)

type commitOpts struct {
	branch  string
	msg     string
	at      time.Time
	parents []string
	noTip   bool
}

// On commits on branch (default: the branch HEAD names), from its tip.
func On(branch string) Opt { return func(o *commitOpts) { o.branch = branch } }

// Msg is the commit's message (default "commit <n>").
func Msg(m string) Opt { return func(o *commitOpts) { o.msg = m } }

// At is the commit's author and committer date (default: 2026-01-01 UTC
// plus one minute per commit the repository has had: deterministic).
func At(t time.Time) Opt { return func(o *commitOpts) { o.at = t } }

// Parents are the commit's parents, in place of the branch's tip; its
// tree starts from the first one's. None at all: Parents() makes a root.
func Parents(ids ...string) Opt {
	return func(o *commitOpts) { o.parents, o.noTip = ids, true }
}

// Commit makes a commit whose tree is its first parent's with files
// applied (path → content, or Link, Exec, Gitlink, Delete), moves the
// branch to it and answers its id. Paths are slash-separated.
func (r *Repo) Commit(t testing.TB, files map[string]string, opts ...Opt) string {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	o := commitOpts{}
	for _, f := range opts {
		f(&o)
	}
	r.n++
	if o.branch == "" {
		o.branch = r.headBranch(t)
	}
	if o.msg == "" {
		o.msg = "commit " + strconv.Itoa(r.n)
	}
	if o.at.IsZero() {
		o.at = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(r.n) * time.Minute)
	}
	if !o.noTip {
		if tip, err := r.git(nil, nil, "rev-parse", "--verify", "-q", "refs/heads/"+o.branch); err == nil && tip != "" {
			o.parents = []string{tip}
		}
	}
	index := filepath.Join(r.Dir, "gittest-index")
	defer os.Remove(index)
	ienv := []string{"GIT_INDEX_FILE=" + index}
	run := func(stdin []byte, args ...string) string {
		out, err := r.git(stdin, ienv, args...)
		if err != nil {
			t.Fatalf("gittest: git %s: %v", strings.Join(args, " "), err)
		}
		return out
	}
	if len(o.parents) > 0 {
		run(nil, "read-tree", o.parents[0])
	} else {
		run(nil, "read-tree", "--empty")
	}
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		v := files[p]
		mode := "100644"
		switch {
		case v == Delete:
			// mode 0 removes the path (update-index --index-info); --force-remove
			// would want a work tree, which a bare repository has none of
			run([]byte("0 "+strings.Repeat("0", 40)+"\t"+p+"\n"), "update-index", "--index-info")
			continue
		case strings.HasPrefix(v, markGitlink):
			run(nil, "update-index", "--add", "--cacheinfo", "160000,"+strings.TrimPrefix(v, markGitlink)+","+p)
			continue
		case strings.HasPrefix(v, markLink):
			mode, v = "120000", strings.TrimPrefix(v, markLink)
		case strings.HasPrefix(v, markExec):
			mode, v = "100755", strings.TrimPrefix(v, markExec)
		}
		oid := run([]byte(v), "hash-object", "-w", "--stdin")
		run(nil, "update-index", "--add", "--cacheinfo", mode+","+oid+","+p)
	}
	tree := run(nil, "write-tree")
	return r.commitTree(t, tree, o)
}

// CommitTree makes a commit of a tree the test built itself (git mktree
// through Git: a tree Commit's index would refuse), on the branch, and
// answers its id.
func (r *Repo) CommitTree(t testing.TB, tree string, opts ...Opt) string {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	o := commitOpts{}
	for _, f := range opts {
		f(&o)
	}
	r.n++
	if o.branch == "" {
		o.branch = r.headBranch(t)
	}
	if o.msg == "" {
		o.msg = "commit " + strconv.Itoa(r.n)
	}
	if o.at.IsZero() {
		o.at = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(r.n) * time.Minute)
	}
	if !o.noTip {
		if tip, err := r.git(nil, nil, "rev-parse", "--verify", "-q", "refs/heads/"+o.branch); err == nil && tip != "" {
			o.parents = []string{tip}
		}
	}
	return r.commitTree(t, tree, o)
}

func (r *Repo) commitTree(t testing.TB, tree string, o commitOpts) string {
	t.Helper()
	args := []string{"commit-tree", tree}
	for _, p := range o.parents {
		args = append(args, "-p", p)
	}
	date := strconv.FormatInt(o.at.Unix(), 10) + " +0000"
	id, err := r.git([]byte(o.msg), []string{"GIT_AUTHOR_DATE=" + date, "GIT_COMMITTER_DATE=" + date}, args...)
	if err != nil {
		t.Fatalf("gittest: commit-tree: %v", err)
	}
	r.Git(t, nil, "update-ref", "refs/heads/"+o.branch, id)
	r.Git(t, nil, "update-server-info")
	return id
}

func (r *Repo) headBranch(t testing.TB) string {
	t.Helper()
	ref, err := r.git(nil, nil, "symbolic-ref", "HEAD")
	if err != nil {
		t.Fatalf("gittest: HEAD names no branch: %v", err)
	}
	return strings.TrimPrefix(ref, "refs/heads/")
}

// Tag makes (or moves) a lightweight tag at commit.
func (r *Repo) Tag(t testing.TB, name, commit string) {
	t.Helper()
	r.Git(t, nil, "update-ref", "refs/tags/"+name, commit)
	r.Git(t, nil, "update-server-info")
}

// AnnotatedTag makes (or replaces) an annotated tag of commit.
func (r *Repo) AnnotatedTag(t testing.TB, name, commit, msg string) {
	t.Helper()
	obj := fmt.Sprintf("object %s\ntype commit\ntag %s\ntagger gittest <gittest@example.invalid> 1767225600 +0000\n\n%s\n", commit, name, msg)
	id := r.Git(t, []byte(obj), "mktag")
	r.Git(t, nil, "update-ref", "refs/tags/"+name, id)
	r.Git(t, nil, "update-server-info")
}

// Branch makes branch point at commit, whatever it pointed at.
func (r *Repo) Branch(t testing.TB, branch, commit string) {
	t.Helper()
	r.Git(t, nil, "update-ref", "refs/heads/"+branch, commit)
	r.Git(t, nil, "update-server-info")
}

// ForcePush moves branch to commit as a forced push does — to a commit that
// need not descend from where it was (a retraction, a rewritten history).
func (r *Repo) ForcePush(t testing.TB, branch, commit string) {
	t.Helper()
	r.Branch(t, branch, commit)
}

// DeleteRef removes a ref (refs/heads/x, refs/tags/v1).
func (r *Repo) DeleteRef(t testing.TB, ref string) {
	t.Helper()
	r.Git(t, nil, "update-ref", "-d", ref)
	r.Git(t, nil, "update-server-info")
}

// SetHEAD makes HEAD (the default branch) name branch.
func (r *Repo) SetHEAD(t testing.TB, branch string) {
	t.Helper()
	r.Git(t, nil, "symbolic-ref", "HEAD", "refs/heads/"+branch)
	r.Git(t, nil, "update-server-info")
}

// Head is branch's tip.
func (r *Repo) Head(t testing.TB, branch string) string {
	t.Helper()
	return r.Git(t, nil, "rev-parse", "--verify", "refs/heads/"+branch)
}

// Tree is commit:path's object id ("" for the root tree).
func (r *Repo) Tree(t testing.TB, commit, path string) string {
	t.Helper()
	return r.Git(t, nil, "rev-parse", "--verify", commit+":"+path)
}
