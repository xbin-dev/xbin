package gitsrc

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/xbin-dev/xbin/internal/confine"
)

// The stage's refs besides RefNext. Each keeps what it names, and is what
// the next fetch tells the remote it has (so that fetch is incremental).
const (
	refUpstream  = "refs/xbin/import/upstream"  // the last version fetched
	refBranch    = "refs/xbin/import/branch"    // a deepened branch fetch's tip (a host that refuses a commit by id)
	refPublishes = "refs/xbin/import/publishes" // Publishes' history, while it looks (removed after)
)

// errIncomplete: a fetch answered, and the stage still lacks objects of
// the folder — the next way is tried.
var errIncomplete = errors.New("the fetch left objects of the folder out")

// Fetch brings one commit of src into the stage and leaves at RefNext the
// carrier commit (§2.2): tree the folder's tree, no parent, author and
// committer "xbin import <import@xbin.invalid>" at the upstream commit's
// committer date, message "Import <spec>@<short>", the upstream subject,
// and the trailers Xbin-Import-Source, Xbin-Import-Commit and
// Xbin-Import-Folder ("." for the repository's root). Every blob of that
// tree is in the stage, so a local fetch of RefNext from it is complete.
//
// The commit comes shallow, and for a folder import only that folder's
// files where the host allows a partial fetch; failing that, a shallow
// fetch of everything; failing that (a host that hands out no commit by
// its id), the branch the import follows, deepened until the commit is in
// it. A host that serves only files (dumb HTTP) is refused: git checks
// nothing of what such a host hands out. Nothing else is ever fetched: no
// tags, no submodules.
//
// commit is a full id (from Heads or Resolve). A folder that isn't there
// at that commit is ErrNoFolder; a commit the remote doesn't have is
// ErrNoRef, and so is the commit of a pin that the repository doesn't
// publish (pinned.go). Fetched.Tag is set for a pin on a tag; for a version of the
// version tags the caller knows the tag (from Heads) and sets it.
func (r *Remote) Fetch(ctx context.Context, st Stage, src Source, commit string) (Fetched, error) {
	if err := checkSource(src); err != nil {
		return Fetched{}, err
	}
	if !fullID(commit) {
		return Fetched{}, noRef("\"" + commit + "\" is not a full commit id.")
	}
	ctx, _ = withMoves(ctx) // a moved repository is followed once for all of the fetch's runs
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	release, err := r.open(ctx, st)
	if err != nil {
		return Fetched{}, err
	}
	defer release()
	out, err := r.fetchHeld(ctx, st, src, commit)
	if err != nil {
		r.discard(st) // a fetch that didn't make it leaves no stage (budget.go)
	}
	return out, err
}

// fetchHeld is Fetch with the stage open.
func (r *Remote) fetchHeld(ctx context.Context, st Stage, src Source, commit string) (Fetched, error) {
	if src.Follow.Kind == FollowPin && fullID(src.Follow.Name) {
		// a pin on a commit: that commit alone, and only while the
		// repository publishes it (pinned.go) — a host hands out commits by
		// id that are nobody's version
		if commit != src.Follow.Name {
			return Fetched{}, noRef(src.Spec + " is pinned to commit " + src.Follow.Name[:7] + ": " + commit[:7] + " is another commit.")
		}
		rf, err := r.tips(ctx, src.URL)
		if err != nil {
			return Fetched{}, err
		}
		if ok, err := r.pinPublished(ctx, &st, src, rf, commit); err != nil {
			return Fetched{}, err
		} else if !ok {
			return Fetched{}, r.unpublished(src.Spec, commit, rf.head)
		}
	}
	f := &fetcher{r: r, st: st, src: src, commit: commit}
	if err := f.bring(ctx); err != nil {
		return Fetched{}, err
	}
	return f.carry(ctx)
}

// fetcher is one Fetch's state.
type fetcher struct {
	r      *Remote
	st     Stage
	src    Source
	commit string
}

// bring makes the stage hold the commit and every object of its folder,
// trying each way in turn.
func (f *fetcher) bring(ctx context.Context) error {
	if _, missing, err := f.missing(ctx); err != nil {
		return err
	} else if len(missing) == 0 {
		return f.keep(ctx) // fetched before: nothing to ask the remote
	}
	// The ways, each only for what it is for. The remote chooses what git
	// says of a failed fetch, so its words pick no more than they must: the
	// shallow fetch follows a partial one that didn't do (a host without
	// filters, objects left out); the deepened one, which downloads a
	// branch's history with every file in it, follows only "this host hands
	// out no commit by its id". Any other failure is the answer.
	var err error
	if f.src.Folder != "" {
		if err = f.partial(ctx); err == nil {
			return nil
		}
		if stop(err) {
			return f.fail(err)
		}
	}
	if err == nil || !refusedByID(err) { // (refused by id: the shallow fetch would be refused the same)
		if err = f.shallow(ctx); err == nil {
			return nil
		}
		if stop(err) {
			return f.fail(err)
		}
	}
	if !refusedByID(err) {
		return f.fail(err)
	}
	if err = f.deepened(ctx); err != nil {
		return f.fail(err)
	}
	return nil
}

// partial fetches the commit and its trees without their blobs, then the
// blobs of the folder alone, by id. A host that doesn't allow the filter
// sends everything instead (git warns and carries on); one that refuses
// objects by id fails here, and the next way is tried.
func (f *fetcher) partial(ctx context.Context) error {
	if !f.present(ctx, f.commit) {
		if _, err := f.fetch(ctx, nil, "--depth=1", "--filter=blob:none", "+"+f.commit+":"+refUpstream); err != nil {
			return err
		}
	}
	for range 4 { // the commit's trees, then the folder's blobs: two rounds unless the host sends less than asked
		_, missing, err := f.missing(ctx)
		if err != nil || len(missing) == 0 {
			if err == nil {
				err = f.keep(ctx)
			}
			return err
		}
		if _, err := f.fetch(ctx, []byte(strings.Join(missing, "\n")+"\n"), "--depth=1", "--filter=blob:none", "--stdin"); err != nil {
			return err
		}
	}
	return errIncomplete
}

// shallow fetches the commit and everything in it at depth 1. A commit
// the stage holds already in part (history Publishes fetched without
// trees) is fetched again whole: a plain fetch would find it there and
// ask for nothing.
func (f *fetcher) shallow(ctx context.Context) error {
	for _, again := range []bool{f.present(ctx, f.commit), true} {
		args := []string{"--depth=1", "--no-filter"}
		if again {
			args = append(args, "--refetch")
		}
		if _, err := f.fetch(ctx, nil, append(args, "+"+f.commit+":"+refUpstream)...); err != nil {
			return err
		}
		if _, missing, err := f.missing(ctx); err != nil || len(missing) == 0 {
			if err == nil {
				err = f.keep(ctx)
			}
			return err
		}
		if again {
			break
		}
	}
	return errIncomplete
}

// deepened fetches the ref the import follows — its branch, its tag, or
// the ref that names the commit (else the default branch) — deeper until
// the commit is in it: for a host that refuses a commit by its id (a
// protocol v0 server; a commit no ref names).
func (f *fetcher) deepened(ctx context.Context) error {
	ref := "HEAD"
	switch {
	case f.src.Follow.Kind == FollowBranch:
		ref = "refs/heads/" + f.src.Follow.Name
	case f.src.Follow.Kind == FollowPin && !fullID(f.src.Follow.Name):
		ref = "refs/tags/" + f.src.Follow.Name
	default:
		if rf, err := f.r.lsRemote(ctx, f.src.URL, false, "refs/heads/*", "refs/tags/*"); err == nil {
			for name, id := range rf.ids {
				if id == f.commit {
					ref = name
					break
				}
			}
		}
	}
	depth := f.r.depth() + 1
	for _, d := range []int{min(16, depth), depth} {
		if _, err := f.fetch(ctx, nil, "--depth="+strconv.Itoa(d), "--no-filter", "--refetch", "+"+ref+":"+refBranch); err != nil {
			return err
		}
		if f.present(ctx, f.commit) {
			if _, missing, err := f.missing(ctx); err != nil || len(missing) == 0 {
				if err == nil {
					err = f.keep(ctx)
				}
				return err
			}
		}
	}
	of := strings.TrimPrefix(strings.TrimPrefix(ref, "refs/heads/"), "refs/tags/")
	if ref == "HEAD" {
		of = "the default branch"
	}
	return noRef(f.src.Spec + " has no commit " + f.commit[:7] + " that xbind can fetch: its server hands out no commit by its id that no branch or tag names, and " +
		f.commit[:7] + " is not in the last " + strconv.Itoa(depth) + " commits of " + of + ".")
}

// fail is the error a person reads when no way brought the commit.
func (f *fetcher) fail(err error) error {
	var e *Error
	if errors.As(err, &e) {
		return err
	}
	if dumbHTTP(err) {
		return servesFiles(f.src.URL, err)
	}
	if errors.Is(err, errIncomplete) {
		return &Error{Kind: ErrUnreachable, err: err, Msg: f.src.URL + " answered, but left objects of the folder out: try again later."}
	}
	if fsckRefused(err) {
		return &Error{Kind: ErrUnreachable, err: err, Git: gitLineOf(f.src.URL, err),
			Msg: "git refuses what " + f.src.URL + " sent: it holds a path no tile may have (\".git\", \"..\") or an object that isn't well formed, so it can't be imported. (git said: " + gitLineOf(f.src.URL, err) + ")"}
	}
	if refusedByID(err) {
		return noRef(f.src.Spec + " has no commit " + f.commit[:7] + ", or its server doesn't hand it out.")
	}
	return unreachable(f.src.URL, err)
}

// keep points refUpstream at the commit: the stage keeps its objects, and
// the next fetch tells the remote it has them.
func (f *fetcher) keep(ctx context.Context) error {
	_, err := f.r.git(ctx, run{stage: f.st.Dir}, "update-ref", refUpstream, f.commit)
	return err
}

// fetch runs one git fetch from the source into the stage. The address is
// the stage's "origin" (its partial clone's promisor), given as config:
// never an argv word git could read as an option.
func (f *fetcher) fetch(ctx context.Context, stdin []byte, args ...string) (string, error) {
	return f.r.fetch(ctx, f.st, f.src.URL, stdin, args...)
}

func (r *Remote) fetch(ctx context.Context, st Stage, url string, stdin []byte, args ...string) (string, error) {
	// (at the address the repository answers at now, when it moved: talk)
	// Every fetch is a shallow one. A host that serves a repository as
	// plain files (git's "dumb" HTTP transport) can't answer a shallow
	// fetch, and git says so before it asks for an object; any other fetch
	// it would answer file by file, with nothing checked on the way in
	// (fetch.fsckObjects is the smart transports'). So no fetch here may be
	// one it could answer.
	if !slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "--depth=") }) {
		return "", errors.New("gitsrc: a fetch that isn't shallow")
	}
	if err := promised(st.Dir); err != nil {
		return "", fmt.Errorf("gitsrc: the stage's packs: %w", err)
	}
	out, _, err := r.talk(ctx, url, func(ctx context.Context, at string) ([]byte, error) {
		argv := append([]string{"-c", "remote.origin.url=" + at, "-c", "fetch.negotiationAlgorithm=consecutive",
			"fetch", "--no-tags", "--no-write-fetch-head", "--recurse-submodules=no", "--no-auto-gc", "origin"}, args...)
		if stdin != nil {
			// objects by id: tell the remote nothing it could leave out
			argv[3] = "fetch.negotiationAlgorithm=noop"
		}
		// (origin before the refspecs: --stdin's are read after them)
		out, err := r.watched(ctx, st, at, func(ctx context.Context) ([]byte, error) {
			return r.git(ctx, run{stage: st.Dir, net: at, max: 1 << 20, stdin: stdin}, argv...)
		})
		if err != nil {
			// A git that dies of a BUG() aborts without removing its lock
			// files: git 2.56's `fetch --refetch --depth=1 <id>` in a shallow
			// partial stage does (shallow.c:339) and leaves shallow.lock, on
			// which every later fetch fails; one that is killed — its time or
			// its budget over — leaves the pack it was receiving. The stage is
			// this operation's alone (its lock), so whatever git left is stale.
			clearLeftovers(st.Dir)
		}
		return out, err
	})
	return string(out), err
}

// present: the stage holds the object (never fetched for the asking).
func (f *fetcher) present(ctx context.Context, id string) bool {
	_, err := f.r.git(ctx, run{stage: f.st.Dir, readOnly: true}, "cat-file", "-e", id)
	return err == nil
}

// missing is what the stage lacks of the commit's folder: the commit
// itself; else the trees (the folder found through them); else the
// folder's blobs. tree is the folder's tree once the trees are there. A
// folder that isn't there, with every tree present, is ErrNoFolder.
func (f *fetcher) missing(ctx context.Context) (tree string, ids []string, err error) {
	if !f.present(ctx, f.commit) {
		return "", []string{f.commit}, nil
	}
	root, err := f.r.treeOf(ctx, f.st, f.commit)
	if err != nil {
		return "", nil, err
	}
	out, err := f.r.git(ctx, run{stage: f.st.Dir, readOnly: true}, "rev-list", "--objects", "--no-object-names",
		"--missing=print", "--filter=blob:none", root, "--")
	if err != nil {
		return "", nil, fmt.Errorf("gitsrc: listing the commit's trees: %w", err)
	}
	if ids = missingIDs(out); len(ids) > 0 {
		return "", ids, nil
	}
	tree, err = f.r.folderTree(ctx, f.st, f.commit, f.src)
	if err != nil {
		return "", nil, err
	}
	out, err = f.r.git(ctx, run{stage: f.st.Dir, readOnly: true}, "rev-list", "--objects", "--no-object-names",
		"--missing=print", tree, "--")
	if err != nil {
		return "", nil, fmt.Errorf("gitsrc: listing the folder: %w", err)
	}
	return tree, missingIDs(out), nil
}

// missingIDs reads rev-list --missing=print's "?<id>" lines.
func missingIDs(out []byte) []string {
	var ids []string
	for _, l := range strings.Split(string(out), "\n") {
		if id, ok := strings.CutPrefix(l, "?"); ok && fullID(id) {
			ids = append(ids, id)
		}
	}
	return ids
}

// folderTree is the id of src's folder at commit, its trees in the stage.
// The path is read through trees alone: a symbolic link on the way is an
// entry like any other, never followed, so a folder reached through one is
// no folder. (The entry's mode says what it is: after a partial fetch a
// file's own object isn't there to ask.)
func (r *Remote) folderTree(ctx context.Context, st Stage, commit string, src Source) (string, error) {
	ro := run{stage: st.Dir, readOnly: true}
	name := commit + "^{tree}"
	if src.Folder == "" {
		return r.treeOf(ctx, st, commit)
	}
	at := " at " + shortName(commit)
	none := noFolder(src.Spec + " has no folder " + src.Folder + at + ": check the folder's name, or the version.")
	parent, base := path.Split(src.Folder)
	if parent = strings.TrimSuffix(parent, "/"); parent != "" {
		name = commit + ":" + parent
	}
	ro.stdin = []byte(name + "\n")
	out, err := r.git(ctx, ro, "cat-file", "--batch-check=%(objectname) %(objecttype)")
	if err != nil {
		return "", fmt.Errorf("gitsrc: finding the folder: %w", err)
	}
	f := strings.Fields(string(out))
	if len(f) != 2 || f[1] != "tree" || !fullID(f[0]) {
		return "", none // missing, or a file or a link on the way
	}
	ro.stdin = nil
	out, err = r.git(ctx, ro, "ls-tree", "-z", f[0])
	if err != nil {
		return "", fmt.Errorf("gitsrc: finding the folder: %w", err)
	}
	for _, rec := range strings.Split(string(out), "\x00") {
		meta, entry, ok := strings.Cut(rec, "\t")
		if f := strings.Fields(meta); ok && entry == base && len(f) == 3 {
			if f[0] == "040000" && fullID(f[2]) {
				return f[2], nil
			}
			return "", noFolder(src.Folder + " is a file, a link or a submodule in " + src.Spec + at + ", not a folder.")
		}
	}
	return "", none
}

// treeOf is a commit's tree id, read from the commit object alone: the
// tree itself may not be in the stage yet (history Publishes fetched
// without trees), and git's ^{tree} would want it.
func (r *Remote) treeOf(ctx context.Context, st Stage, commit string) (string, error) {
	out, err := r.git(ctx, run{stage: st.Dir, readOnly: true, max: 4 << 10, truncate: true}, "cat-file", "commit", commit)
	if err != nil {
		return "", fmt.Errorf("gitsrc: reading %s: %w", shortName(commit), err)
	}
	if id, ok := strings.CutPrefix(string(out), "tree "); ok && len(id) > 40 {
		if id, _, _ = strings.Cut(id, "\n"); fullID(id) {
			return id, nil
		}
	}
	return "", fmt.Errorf("gitsrc: %s is not a commit git wrote", shortName(commit))
}

// stop: no other way of fetching will fare better — the host can't be
// reached at all, the run ran out of time or couldn't start, the folder or
// the commit isn't there.
func stop(err error) bool {
	if errors.Is(err, ErrNoFolder) || errors.Is(err, ErrNoRef) || errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, context.Canceled) || errors.Is(err, confine.ErrUnavailable) || errors.Is(err, confine.ErrOutputCap) ||
		errors.Is(err, ErrTooLarge) || fsckRefused(err) || dumbHTTP(err) {
		return true
	}
	if refusedByID(err) || errors.Is(err, errIncomplete) {
		return false
	}
	var ee *confine.ExitError
	if !errors.As(err, &ee) {
		return true // not git's word: xbind's own (a stage it couldn't write)
	}
	if !probeOn(err) {
		return true
	}
	low := strings.ToLower(ee.Stderr)
	for _, s := range []string{"not found", "could not read username", "authentication failed", "error: 401", "error: 403",
		"does not appear to be a git repository", "access denied"} {
		if strings.Contains(low, s) {
			return true
		}
	}
	return false
}

// fsckRefused: git's checks of the objects fetched (fetch.fsckObjects)
// refused them — another way of fetching would fetch the same objects.
func fsckRefused(err error) bool {
	if err == nil {
		return false
	}
	low := strings.ToLower(err.Error())
	return strings.Contains(low, "fsck error") || strings.Contains(low, "fsck: ")
}

// dumbHTTP: the host serves files only, which git says when it is asked for
// a shallow fetch — as every fetch here is.
func dumbHTTP(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "dumb http transport")
}

// servesFiles refuses a host that serves its repository as plain files. Go
// fetches from such a host; xbind doesn't (D297): git checks nothing of
// what it sends. What to do instead names no transport the person may not
// have (an ssh key is the server's admin's to give).
func servesFiles(url string, err error) error {
	return &Error{Kind: ErrUnreachable, err: err, Msg: url + " serves its repository as plain files, not through a git server: xbind doesn't import from such an address, because nothing there checks what is sent. " +
		"Import it from an address where a git server answers for it (GitHub, GitLab, Gitea and the like), or ask whoever runs " + hostOf(url) + " to serve it through git."}
}

// refusedByID: the host won't hand out an object by its id.
func refusedByID(err error) bool {
	if err == nil {
		return false
	}
	low := strings.ToLower(err.Error())
	for _, s := range []string{"not our ref", "unadvertised object", "couldn't find remote ref", "no such remote ref",
		"upload-pack: not our", "did not receive expected object"} {
		if strings.Contains(low, s) {
			return true
		}
	}
	return false
}

func (r *Remote) depth() int {
	if r.publishDepth > 0 {
		return r.publishDepth
	}
	return publishDepth
}
