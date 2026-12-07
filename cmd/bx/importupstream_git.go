package main

// importupstream_git.go — the git side of `bx import upstream` (D292): what
// the work tree holds (its import commit, the commits since, their state),
// and the temporary repository the commits are replayed in, fetched into
// and pushed from.
//
// Everything is plain git in the person's own environment — their
// configuration, ssh agent and credential helper — as for templatemerge.go:
// this runs in a terminal for the person, never in the daemon, so the
// confine rule (D78) is not this file's. Nothing from a commit reaches a
// shell: git is given argv and stdin, and every address comes after "--".
// The work tree's own .git/config is another writer's to change, so what
// it names is not run (importupstream_trust.go).
//
// The replay rebuilds each commit with git commit-tree rather than through
// format-patch and git am: the tree is the repository's at the imported
// commit with the folder's subtree swapped for the commit's own tree (the
// work tree is the folder), and author, committer, dates and message are
// the commit's, byte for byte. So no message is parsed as mail (a "---" or
// "diff --git" line in it is kept), binary files, modes and links travel
// as they are, and the same commits replayed again are the same commits: a
// second run after more work extends the branch the first one pushed.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode"
)

// The trailers an import commit carries (internal/gitsrc carrier.go).
const (
	upTrailerSource = "Xbin-Import-Source"
	upTrailerCommit = "Xbin-Import-Commit"
	upTrailerFolder = "Xbin-Import-Folder"
)

var upInterrupted = errors.New("interrupted")

// upGit runs git for one bx import upstream.
type upGit struct {
	ctx  context.Context
	env  []string // the person's environment, and what the tests add
	repo string   // the temporary bare repository, once made
}

// upGitError is a git run that failed: what was run and the last lines git
// wrote on stderr.
type upGitError struct {
	what string
	msg  string
}

func (e *upGitError) Error() string {
	if e.msg == "" {
		return "git " + e.what + " failed"
	}
	return e.msg
}

func (g *upGit) exec(dir string, env []string, stdin []byte, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(g.ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = env
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		if g.ctx.Err() != nil {
			return nil, upInterrupted
		}
		what := args[0]
		for i, a := range args {
			if a != "-c" && (i == 0 || args[i-1] != "-c") && !strings.HasPrefix(a, "-") {
				what = a
				break
			}
		}
		if errors.Is(err, exec.ErrNotFound) {
			return nil, &upGitError{what: what, msg: "git is not on PATH: bx import upstream runs git"}
		}
		return out.Bytes(), &upGitError{what: what, msg: upLastLines(errb.String(), 4)}
	}
	return out.Bytes(), nil
}

// wt runs git in the work tree (dir), reading only: no optional locks, so
// not even git status refreshes the index, and nothing the work tree's
// .git/config names as a monitor or as hooks runs (upSafe).
func (g *upGit) wt(dir string, args ...string) ([]byte, error) {
	return g.exec(dir, g.env, nil, append(append([]string{}, upSafe...), args...)...)
}

// tmp runs git in the temporary repository.
func (g *upGit) tmp(stdin []byte, extra []string, args ...string) ([]byte, error) {
	env := append(append(g.ownEnv(), extra...), "GIT_DIR="+g.repo)
	return g.exec(g.repo, env, stdin, args...)
}

// ownEnv is the person's environment without anything that would point
// git at another repository than the temporary one.
func (g *upGit) ownEnv() []string {
	env := make([]string, 0, len(g.env)+8)
	for _, e := range g.env {
		k, _, _ := strings.Cut(e, "=")
		switch k {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_IMPLICIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY",
			"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_COMMON_DIR", "GIT_GRAFT_FILE", "GIT_SHALLOW_FILE",
			"GIT_NAMESPACE", "GIT_PREFIX", "GIT_REPLACE_REF_BASE":
			continue
		}
		env = append(env, e)
	}
	return env
}

func upTrim(b []byte) string { return strings.TrimSpace(string(b)) }

// upLastLines is the last n non-empty lines of git's stderr, joined: what it
// said went wrong, without its hints (advice for a person typing git).
func upLastLines(s string, n int) string {
	var keep []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "hint:") {
			keep = append(keep, upClean(l))
		}
	}
	if len(keep) > n {
		keep = keep[len(keep)-n:]
	}
	return strings.Join(keep, "\n")
}

// upClean is text from a commit or a remote made fit for a terminal:
// control and format characters (an escape sequence, a bidi override in a
// commit subject) become spaces.
func upClean(s string) string {
	s = strings.ToValidUTF8(s, "\uFFFD")
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ' '
		}
		return r
	}, s))
}

// upImport is the newest import commit HEAD descends from: the version
// the work tree was filled with, or the newer one merged into it since.
type upImport struct {
	id, tree, subject string
	source            string // Xbin-Import-Source: the spec
	commit            string // Xbin-Import-Commit: the repository's commit
	folder            string // Xbin-Import-Folder: "." for the repository's root
}

// findImport walks HEAD's history, newest first in topological order (a
// commit before its ancestors, so a newer import merged in comes before
// the one it follows), for the first import commit: one whose trailers name
// a version and whose own history is import commits alone, as xbind makes
// them (upChainOf) — the trailers by themselves are anyone's to write. ok
// is false when there is none. passed are the commits that name a version
// in their trailers and were passed over, newest first: they come after the
// import commit found, so they are among the commits to send.
func (g *upGit) findImport(dir string) (found upImport, passed []upCand, ok bool, err error) {
	format := "%H%x1f%T%x1f%P%x1f" +
		"%(trailers:key=" + upTrailerSource + ",valueonly,separator=%x1e)%x1f" +
		"%(trailers:key=" + upTrailerCommit + ",valueonly,separator=%x1e)%x1f" +
		"%(trailers:key=" + upTrailerFolder + ",valueonly,separator=%x1e)%x1f%s"
	out, err := g.wt(dir, "log", "--topo-order", "-z", "--no-show-signature", "--grep=^"+upTrailerCommit+": ", "--format="+format, "HEAD", "--")
	if err != nil {
		return upImport{}, nil, false, err
	}
	var order []*upCand
	set := map[string]*upCand{}
	for _, rec := range strings.Split(string(out), "\x00") {
		f := strings.SplitN(rec, "\x1f", 7)
		if len(f) != 7 {
			continue
		}
		c := &upCand{parents: strings.Fields(f[2]), upImport: upImport{id: f[0], tree: f[1], source: strings.TrimSpace(f[3]),
			commit: strings.TrimSpace(f[4]), folder: strings.TrimSpace(f[5]), subject: f[6]}}
		c.named = upObjectID(c.commit) && upValidFolder(c.folder) && c.source != "" && !strings.ContainsAny(c.source, "\x1e\n")
		order, set[c.id] = append(order, c), c
	}
	for _, c := range order {
		switch {
		case !c.named:
		case upChainOf(c, set):
			return c.upImport, passed, true, nil
		default:
			passed = append(passed, *c)
		}
	}
	return upImport{}, passed, false, nil
}

// upObjectID: a full commit id, SHA-1 or SHA-256, lowercase.
func upObjectID(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for _, r := range s {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

// upValidFolder: "." or a clean relative path, as xbind writes one — no "..",
// ".", empty or ".git" segment, no leading "/", no control character.
func upValidFolder(f string) bool {
	if f == "." {
		return true
	}
	if f == "" || len(f) > 1024 {
		return false
	}
	for _, seg := range strings.Split(f, "/") {
		if seg == "" || seg == "." || seg == ".." || strings.EqualFold(seg, ".git") {
			return false
		}
		for _, r := range seg {
			if r < 0x20 || r == 0x7f {
				return false
			}
		}
	}
	return true
}

// upCommit is one commit after the import commit.
type upCommit struct {
	id, tree, subject string
	parents           []string
}

// since lists base..HEAD, oldest first (parents before children); base ""
// for HEAD's whole history.
func (g *upGit) since(dir, base string) ([]upCommit, error) {
	rev := "HEAD"
	if base != "" {
		rev = base + "..HEAD"
	}
	out, err := g.wt(dir, "log", "--topo-order", "--reverse", "-z", "--no-show-signature", "--format=%H%x1f%T%x1f%P%x1f%s", rev, "--")
	if err != nil {
		return nil, err
	}
	var cs []upCommit
	for _, rec := range strings.Split(string(out), "\x00") {
		f := strings.SplitN(strings.TrimPrefix(rec, "\n"), "\x1f", 4)
		if len(f) != 4 {
			continue
		}
		cs = append(cs, upCommit{id: f[0], tree: f[1], parents: strings.Fields(f[2]), subject: f[3]})
	}
	return cs, nil
}

// upState is what `git status` says of the work tree: tracked files with
// changes not committed (staged or not), files git doesn't track, and what
// it ignores (a directory it ignores as one entry, never walked).
type upState struct{ changed, untracked, ignored []string }

func (g *upGit) state(dir string) (upState, error) {
	// the one run that reads the work tree's files: without the content
	// filters its own configuration defines (localFilters)
	args := append(append([]string{}, upSafe...), "status", "--porcelain=v1", "-z", "--untracked-files=all", "--ignored=matching", "--ignore-submodules=none")
	out, err := g.exec(dir, append(append([]string{}, g.env...), g.localFilters(dir)...), nil, args...)
	if err != nil {
		return upState{}, err
	}
	var st upState
	recs := strings.Split(string(out), "\x00")
	for i := 0; i < len(recs); i++ {
		r := recs[i]
		if len(r) < 4 {
			continue
		}
		xy, path := r[:2], r[3:]
		switch {
		case xy == "??":
			st.untracked = append(st.untracked, path)
		case xy == "!!":
			st.ignored = append(st.ignored, path)
		default:
			st.changed = append(st.changed, path)
			if xy[0] == 'R' || xy[0] == 'C' {
				i++ // the path it was renamed or copied from
			}
		}
	}
	return st, nil
}

// upIdent is a commit's author or committer.
type upIdent struct{ name, email, date string } // date: "<seconds> <zone>"

func (i upIdent) env(who string) []string {
	return []string{"GIT_" + who + "_NAME=" + i.name, "GIT_" + who + "_EMAIL=" + i.email, "GIT_" + who + "_DATE=@" + i.date}
}

// upParseIdent reads "Name <email> 1700000000 +0000".
func upParseIdent(s string) (upIdent, bool) {
	lt, gt := strings.IndexByte(s, '<'), strings.LastIndexByte(s, '>')
	if lt < 0 || gt < lt {
		return upIdent{}, false
	}
	return upIdent{name: strings.TrimSpace(s[:lt]), email: s[lt+1 : gt], date: strings.TrimSpace(s[gt+1:])}, true
}

// upRaw is a commit object as git stores it.
type upRaw struct {
	tree              string
	author, committer upIdent
	encoding          string
	msg               []byte
}

func (g *upGit) readCommit(dir, id string) (upRaw, error) {
	raw, err := g.wt(dir, "cat-file", "commit", id)
	if err != nil {
		return upRaw{}, err
	}
	head, msg, _ := bytes.Cut(raw, []byte("\n\n"))
	c := upRaw{msg: msg}
	var okA, okC bool
	for _, l := range strings.Split(string(head), "\n") {
		k, v, _ := strings.Cut(l, " ")
		switch k {
		case "tree":
			c.tree = v
		case "author":
			c.author, okA = upParseIdent(v)
		case "committer":
			c.committer, okC = upParseIdent(v)
		case "encoding":
			c.encoding = v
		}
	}
	if !upObjectID(c.tree) || !okA || !okC {
		return upRaw{}, fmt.Errorf("commit %s can't be read (git cat-file shows no tree, author or committer)", upShort(id))
	}
	return c, nil
}

// newRepo makes the temporary bare repository under dir: no templates (so
// no hooks), and the work tree's objects as an alternate, read in place —
// nothing is copied out of the work tree and nothing is written into it.
func (g *upGit) newRepo(dir, objects string) error {
	repo := filepath.Join(dir, "replay.git")
	if _, err := g.exec(dir, g.ownEnv(), nil, "init", "-q", "--bare", "--template=", repo); err != nil {
		return err
	}
	g.repo = repo
	if err := os.MkdirAll(filepath.Join(repo, "objects", "info"), 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(repo, "objects", "info", "alternates"), []byte(objects+"\n"), 0o644)
}

func (g *upGit) hasCommit(id string) bool {
	_, err := g.tmp(nil, nil, "cat-file", "-e", id+"^{commit}")
	return err == nil
}

// Depths the default branch is fetched to, in turn, when a host refuses a
// commit by its id (a protocol v0 host without allowReachableSHA1InWant).
var upDeepen = []string{"100", "1000"}

// fetchCommit brings one commit, shallow, from addr: by its id, and where
// the host refuses that, the default branch, deeper at each of upDeepen,
// until it is there.
func (g *upGit) fetchCommit(addr, id string) error {
	if g.hasCommit(id) {
		return nil
	}
	fetch := []string{"fetch", "--quiet", "--no-tags", "--no-write-fetch-head", "--recurse-submodules=no"}
	_, first := g.tmp(nil, nil, append(fetch, "--depth=1", "--", addr, id)...)
	if first == upInterrupted {
		return first
	}
	if first == nil && g.hasCommit(id) {
		return nil
	}
	for _, d := range upDeepen {
		if _, err := g.tmp(nil, nil, append(fetch, "--depth="+d, "--", addr, "HEAD")...); err != nil {
			if err == upInterrupted || first == nil {
				return err
			}
			return first
		}
		if g.hasCommit(id) {
			return nil
		}
	}
	return fmt.Errorf("it isn't among the last %s commits of the default branch, and the host doesn't serve a commit by its id", upDeepen[len(upDeepen)-1])
}

// upGrafter swaps the tree at a folder inside a root tree: the listing of
// every tree on the way to the folder is read once, and each graft writes
// one tree per level (git mktree).
type upGrafter struct {
	g      *upGit
	segs   []string // the folder's segments; none for the root
	levels [][]byte // ls-tree -z of the tree at segs[:i]; nil where root lacks it
}

// newGrafter reads root's trees down to folder ("." for the root itself;
// root "" for an empty tree) and answers the folder's own tree there (""
// when root lacks it).
func (g *upGit) newGrafter(root, folder string) (*upGrafter, string, error) {
	gr := &upGrafter{g: g}
	if folder != "." {
		gr.segs = strings.Split(folder, "/")
	}
	gr.levels = make([][]byte, len(gr.segs))
	cur := root
	if root != "" {
		out, err := g.tmp(nil, nil, "rev-parse", "--verify", "-q", root+"^{tree}")
		if err != nil {
			return nil, "", err
		}
		cur = upTrim(out)
	}
	for i, seg := range gr.segs {
		if cur == "" {
			break
		}
		ls, err := g.tmp(nil, nil, "ls-tree", "-z", cur)
		if err != nil {
			return nil, "", err
		}
		gr.levels[i] = ls
		next := ""
		for _, e := range bytes.Split(ls, []byte{0}) {
			meta, name, ok := bytes.Cut(e, []byte("\t"))
			if !ok || string(name) != seg {
				continue
			}
			f := strings.Fields(string(meta))
			if len(f) != 3 || f[1] != "tree" {
				return nil, "", fmt.Errorf("%s is a file in the repository at that commit, not a folder", strings.Join(gr.segs[:i+1], "/"))
			}
			next = f[2]
		}
		cur = next
	}
	return gr, cur, nil
}

// graft is the root tree with sub at the folder.
func (gr *upGrafter) graft(sub string) (string, error) {
	cur := sub
	for i := len(gr.segs) - 1; i >= 0; i-- {
		var in bytes.Buffer
		for _, e := range bytes.Split(gr.levels[i], []byte{0}) {
			if _, name, ok := bytes.Cut(e, []byte("\t")); ok && string(name) != gr.segs[i] {
				in.Write(e)
				in.WriteByte(0)
			}
		}
		in.WriteString("040000 tree " + cur + "\t" + gr.segs[i] + "\x00")
		out, err := gr.g.tmp(in.Bytes(), nil, "mktree", "-z")
		if err != nil {
			return "", err
		}
		cur = upTrim(out)
	}
	return cur, nil
}

// commitTree writes a commit in the temporary repository. A commit written
// in another encoding keeps its encoding header.
func (g *upGit) commitTree(tree, parent string, author, committer upIdent, encoding string, msg []byte) (string, error) {
	args := []string{}
	if encoding != "" && !strings.EqualFold(encoding, "utf-8") && !strings.EqualFold(encoding, "utf8") {
		args = append(args, "-c", "i18n.commitEncoding="+encoding)
	}
	args = append(args, "commit-tree", tree)
	if parent != "" {
		args = append(args, "-p", parent)
	}
	env := append(author.env("AUTHOR"), committer.env("COMMITTER")...)
	out, err := g.tmp(msg, env, args...)
	if err != nil {
		return "", err
	}
	id := upTrim(out)
	if !upObjectID(id) {
		return "", fmt.Errorf("git commit-tree answered %q", upClean(id))
	}
	return id, nil
}

// upRefs is what ls-remote says of an address: its default branch, and
// the tips of the refs asked for that it has (full names).
type upRefs struct {
	defaultBranch string
	tips          map[string]string
}

func (g *upGit) lsRemote(addr string, refs ...string) (upRefs, error) {
	out, err := g.tmp(nil, nil, append([]string{"ls-remote", "--symref", "--", addr, "HEAD"}, refs...)...)
	if err != nil {
		return upRefs{}, err
	}
	r := upRefs{tips: map[string]string{}}
	for _, l := range strings.Split(string(out), "\n") {
		a, ref, ok := strings.Cut(l, "\t")
		switch {
		case !ok:
		case ref == "HEAD" && strings.HasPrefix(a, "ref: refs/heads/"):
			r.defaultBranch = strings.TrimPrefix(a, "ref: refs/heads/")
		case upObjectID(a):
			r.tips[ref] = a
		}
	}
	return r, nil
}

// fetchBranch brings a branch's head from addr, shallow, and answers it.
func (g *upGit) fetchBranch(addr, branch string) (string, error) {
	const ref = "refs/xbin/onto"
	if _, err := g.tmp(nil, nil, "fetch", "--quiet", "--no-tags", "--no-write-fetch-head", "--recurse-submodules=no",
		"--depth=1", "--", addr, "+refs/heads/"+branch+":"+ref); err != nil {
		return "", err
	}
	out, err := g.tmp(nil, nil, "rev-parse", "--verify", "-q", ref+"^{commit}")
	if err != nil {
		return "", err
	}
	return upTrim(out), nil
}

// emptyCommit is a commit of the empty tree, by who: what a patch series
// for a new folder is made on.
func (g *upGit) emptyCommit(who upIdent) (string, error) {
	tree, err := g.tmp([]byte{}, nil, "mktree")
	if err != nil {
		return "", err
	}
	return g.commitTree(upTrim(tree), "", who, who, "", []byte("empty\n"))
}

// push sends head to addr as branch: never forced, no hooks (the temporary
// repository has none of the work tree's), and with push negotiation so a
// host that already has the imported commit isn't sent its files again.
func (g *upGit) push(addr, head, branch string) error {
	_, err := g.tmp(nil, nil, "-c", "push.negotiate=true", "push", "--quiet", "--no-verify", "--", addr, head+":refs/heads/"+branch)
	return err
}

func upShort(id string) string {
	if len(id) > 7 {
		return id[:7]
	}
	return id
}
