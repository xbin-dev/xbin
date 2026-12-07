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
// version tags: a version tag of the follow's prefix names it; for a pin on
// a tag: the tag still
// names it; for a pin on a commit: it is that commit, and the repository
// still publishes it — a branch or a tag names it, or it is in the default
// branch's last 1000 commits (pinned.go): a force-push takes a pinned commit
// away as it does a branch's. A branch or a pinned tag that is gone is
// ErrNoRef (false).
func (r *Remote) Publishes(ctx context.Context, st Stage, src Source, commit string) (bool, error) {
	if err := checkSource(src); err != nil {
		return false, err
	}
	if !fullID(commit) {
		return false, noRef("\"" + commit + "\" is not a full commit id.")
	}
	switch src.Follow.Kind {
	case FollowTags:
		rf, err := r.lsRemote(ctx, src.URL, false, "refs/tags/"+src.Follow.Name+"*")
		if err != nil {
			return false, err
		}
		return tagOf(versionTags(rf.ids, src.Follow.Name), commit) != "", nil
	case FollowPin:
		if fullID(src.Follow.Name) {
			if src.Follow.Name != commit {
				return false, nil
			}
			rf, err := r.tips(ctx, src.URL)
			if err != nil || named(rf, commit) || rf.head == "" {
				return err == nil && named(rf, commit), err
			}
			ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
			defer cancel()
			release, err := r.open(ctx, st)
			if err != nil {
				return false, err
			}
			defer release()
			ok, err := r.pinPublished(ctx, &st, src, rf, commit)
			if err != nil {
				r.discard(st) // (budget.go)
			}
			return ok, err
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
	ok, err := r.within(ctx, st, src, ref, commit)
	if err != nil {
		r.discard(st) // a history that didn't come leaves no stage (budget.go)
	}
	return ok, err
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
		if err := r.history(ctx, st, src.URL, ref, d); dumbHTTP(err) {
			if err := r.history(ctx, st, src.URL, ref, 0); err != nil {
				return false, unreachable(src.URL, err)
			}
			d = 0
		} else if err != nil {
			return false, unreachable(src.URL, err)
		}
		ok, whole, err := r.behind(ctx, st, commit, depth, d)
		if ok || err != nil || whole {
			return ok, err
		}
	}
	return false, nil
}

// history fetches ref's last d commits (0: all of them, for a host that
// serves only files) into refPublishes: commits alone where the host
// allows the filter; with their trees where the filter fails (a server's
// pack-objects can trip over it: git 2.56's does, BUG at
// pack-objects.c:5098, for a shallow protocol v0 fetch).
func (r *Remote) history(ctx context.Context, st Stage, url, ref string, d int) error {
	if d == 0 {
		_, err := r.fetch(ctx, st, url, nil, "--no-filter", "+"+ref+":"+refPublishes)
		return err
	}
	depth := "--depth=" + strconv.Itoa(d)
	_, err := r.fetch(ctx, st, url, nil, depth, "--filter=tree:0", "+"+ref+":"+refPublishes)
	if err != nil && !dumbHTTP(err) && !stop(err) {
		// (without any filter: a filter that keeps the trees trips the same
		// server bug. What this brings is the operation's budget's to bound,
		// budget.go: the remote's words choose the way, never how much.)
		_, err = r.fetch(ctx, st, url, nil, depth, "--no-filter", "+"+ref+":"+refPublishes)
	}
	return err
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
// the last depth commits of ref ("" when none does), fetched — commits only
// where the host allows — into st, which the caller holds open.
func (r *Remote) expandInHistory(ctx context.Context, st Stage, src Source, ref, hex string) (string, error) {
	err := r.history(ctx, st, src.URL, ref, r.depth()+1)
	if dumbHTTP(err) {
		err = r.history(ctx, st, src.URL, ref, 0)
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
