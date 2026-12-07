package gitsrc

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/xbin-dev/xbin/internal/confine"
)

// Publishes answers whether src still publishes commit (§4.3), so that a
// retracted version — a force-push took it off the branch, a tag moved —
// is never installed. For a branch: the commit is its head, or an ancestor
// of it at most 1000 commits behind (which fetches the branch's history,
// commits only where the host allows a filter, into the stage); for the
// version tags: a version tag names it; for a pin on a tag: the tag still
// names it; for a pin on a commit: it is that commit. A branch or a pinned
// tag that is gone is ErrNoRef (false).
func (r *Remote) Publishes(ctx context.Context, st Stage, src Source, commit string) (bool, error) {
	if err := checkSource(src); err != nil {
		return false, err
	}
	if !fullID(commit) {
		return false, noRef("\"" + commit + "\" is not a full commit id.")
	}
	switch src.Follow.Kind {
	case FollowTags:
		rf, err := r.lsRemote(ctx, src.URL, false, "refs/tags/*")
		if err != nil {
			return false, err
		}
		return tagOf(versionTags(rf.ids, src.Folder), commit) != "", nil
	case FollowPin:
		if fullID(src.Follow.Name) {
			return src.Follow.Name == commit, nil
		}
		rf, err := r.lsRemote(ctx, src.URL, false, "refs/tags/"+src.Follow.Name)
		if err != nil {
			return false, err
		}
		id := rf.ids["refs/tags/"+src.Follow.Name]
		if id == "" {
			return false, noRef("The tag " + src.Follow.Name + " is gone from " + src.Spec + ".")
		}
		return id == commit, nil
	}
	ref := "refs/heads/" + src.Follow.Name
	rf, err := r.lsRemote(ctx, src.URL, false, ref)
	if err != nil {
		return false, err
	}
	head := rf.ids[ref]
	if head == "" {
		return false, noRef("The branch " + src.Follow.Name + " is gone from " + src.Spec + ".")
	}
	if head == commit {
		return true, nil
	}
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	release, err := r.open(ctx, st)
	if err != nil {
		return false, err
	}
	defer release()
	return r.within(ctx, st, src, ref, commit)
}

// within: is commit at most depth commits behind ref's tip? The branch's
// history is fetched, shallow — 64 commits first, then depth+1 (the tip
// and depth behind it) — of commits alone where the host allows the
// filter; a host that serves only files sends it whole. The ref it lands
// in is removed after: what it fetched holds no trees, and must not be
// what a later fetch tells the remote it has.
func (r *Remote) within(ctx context.Context, st Stage, src Source, ref, commit string) (bool, error) {
	defer func() {
		_, _ = r.git(context.WithoutCancel(ctx), run{stage: st.Dir}, "update-ref", "-d", refPublishes)
	}()
	depth := r.depth()
	for _, d := range []int{min(64, depth+1), depth + 1} {
		_, err := r.fetch(ctx, st, src.URL, nil, "--depth="+strconv.Itoa(d), "--filter=tree:0", "+"+ref+":"+refPublishes)
		if dumbHTTP(err) {
			_, err = r.fetch(ctx, st, src.URL, nil, "--no-filter", "+"+ref+":"+refPublishes)
			d = 0
		}
		if err != nil {
			return false, unreachable(src.URL, err)
		}
		ok, whole, err := r.behind(ctx, st, commit, depth, d)
		if ok || err != nil || whole {
			return ok, err
		}
	}
	return false, nil
}

// behind: is commit an ancestor of refPublishes at most depth commits
// behind it? whole: the history fetched (d commits deep; 0 for all of
// it) is all there is, so a deeper fetch would find nothing more.
func (r *Remote) behind(ctx context.Context, st Stage, commit string, depth, d int) (ok, whole bool, err error) {
	ro := run{stage: st.Dir, readOnly: true}
	out, err := r.git(ctx, ro, "rev-list", "--count", refPublishes, "--")
	if err != nil {
		return false, false, err
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	whole = d == 0 || n < d
	if _, err := r.git(ctx, ro, "cat-file", "-e", commit); err != nil {
		return false, whole, nil
	}
	if _, err := r.git(ctx, ro, "merge-base", "--is-ancestor", commit, refPublishes); err != nil {
		if code, isExit := confine.ExitCode(err); isExit && code == 1 {
			return false, whole, nil
		}
		return false, whole, err
	}
	out, err = r.git(ctx, ro, "rev-list", "--count", commit+".."+refPublishes, "--")
	if err != nil {
		return false, whole, err
	}
	behind, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		return false, whole, errors.New("gitsrc: rev-list said " + strings.TrimSpace(string(out)))
	}
	return behind <= depth, whole, nil
}

// expandInHistory is the full id of the commit that hex abbreviates among
// the last depth commits of src's branch ("" when none does), fetched —
// commits only where the host allows — into st.
func (r *Remote) expandInHistory(ctx context.Context, st Stage, src Source, hex string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	release, err := r.open(ctx, st)
	if err != nil {
		return "", err
	}
	defer release()
	ref := "refs/heads/" + src.Follow.Name
	_, err = r.fetch(ctx, st, src.URL, nil, "--depth="+strconv.Itoa(r.depth()+1), "--filter=tree:0", "+"+ref+":"+refPublishes)
	if dumbHTTP(err) {
		_, err = r.fetch(ctx, st, src.URL, nil, "--no-filter", "+"+ref+":"+refPublishes)
	}
	if err != nil {
		return "", unreachable(src.URL, err)
	}
	out, err := r.git(ctx, run{stage: st.Dir, readOnly: true}, "rev-parse", "--verify", "--quiet", hex+"^{commit}")
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "ambiguous") {
			return "", noRef("\"" + hex + "\" is the start of more than one commit of " + src.Spec + ": give more of its digits.")
		}
		return "", nil
	}
	return strings.TrimSpace(string(out)), nil
}
