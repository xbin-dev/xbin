package gitsrc

import (
	"context"
	"strconv"
	"strings"
)

// pinned.go — a pin on a commit named by its id.
//
// A host hands out more commits by id than its repository publishes: on the
// large hosts every commit of a repository's forks, and the head of every
// pull request (refs the host keeps outside refs/heads and refs/tags), can
// be fetched through the repository's own address. Such a commit is nobody's
// release: whoever can open a pull request can make one. So a commit named
// by its id — typed after "@", sent as a pin, or kept in a record — is a
// version of the source only while the repository publishes it: a branch or
// a tag names it, or it is the default branch's head or at most publishDepth
// commits behind it (the bound Publishes uses for a branch). The question is
// asked wherever such a commit is named — Resolve, Heads, Publishes and the
// fetch itself — so no caller can install one by forgetting to ask.

// tips asks url for HEAD and every branch and tag: what the repository
// names. (Refs of other namespaces — a host's pull requests, its reviews —
// are never asked for.)
func (r *Remote) tips(ctx context.Context, url string) (refs, error) {
	return r.lsRemote(ctx, url, true, "HEAD", "refs/heads/*", "refs/tags/*")
}

// named: HEAD, a branch or a tag of rf names commit.
func named(rf refs, commit string) bool {
	if commit == "" {
		return false
	}
	if rf.headID == commit {
		return true
	}
	for _, id := range rf.ids {
		if id == commit {
			return true
		}
	}
	return false
}

// unpublished refuses a commit the repository doesn't publish
// (ErrNoRef, and ErrUnpublished), saying what can be pinned instead. commit
// is as the person named it (whole, or its first digits); head is the
// default branch ("" when the repository names none).
func (r *Remote) unpublished(spec, commit, head string) error {
	if fullID(commit) {
		commit = commit[:7]
	}
	e := &Error{Kind: ErrNoRef, err: ErrUnpublished}
	if head == "" {
		e.Msg = spec + " doesn't publish commit " + commit + ": no branch or tag names it. Pin a tag, or follow a branch."
		return e
	}
	e.Msg = spec + " doesn't publish commit " + commit + ": no branch or tag names it, and it isn't in the last " + strconv.Itoa(r.depth()) +
		" commits of " + head + ". Pin a tag or a commit of " + head + ", or follow the branch it is on."
	return e
}

// pinPublished: does the repository at src publish commit, a full id? rf is
// what it names now (tips). A commit no ref names is looked for in the
// default branch's history, fetched — commits only where the host allows —
// into st, which the caller holds open; with st nil, into a stage of its
// own, removed after.
func (r *Remote) pinPublished(ctx context.Context, st *Stage, src Source, rf refs, commit string) (bool, error) {
	if named(rf, commit) {
		return true, nil
	}
	if rf.head == "" {
		return false, nil
	}
	if st == nil {
		tmp, err := r.TempStage()
		if err != nil {
			return false, err
		}
		defer r.RemoveStage(context.WithoutCancel(ctx), tmp)
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, fetchTimeout)
		defer cancel()
		release, err := r.open(ctx, tmp)
		if err != nil {
			return false, err
		}
		defer release()
		st = &tmp
	}
	of := Source{Spec: src.Spec, URL: src.URL, Folder: src.Folder, Follow: Follow{Kind: FollowBranch, Name: rf.head}}
	return r.within(ctx, *st, of, "refs/heads/"+rf.head, commit)
}

// pinCommit is the full id of the commit hex names at sp — whole, or its
// first digits — when the repository publishes it: the one branch or tag tip
// it names or abbreviates, else the one commit among the default branch's
// last publishDepth it names or abbreviates. Any other commit is refused
// (unpublished), whether or not the host would hand it out.
func (r *Remote) pinCommit(ctx context.Context, sp Split, hex string) (string, error) {
	rf, err := r.tips(ctx, sp.URL)
	if err != nil {
		return "", err
	}
	found := ""
	for _, id := range append(mapValues(rf.ids), rf.headID) {
		if id != "" && strings.HasPrefix(id, hex) {
			if found != "" && found != id {
				return "", noRef("\"" + hex + "\" is the start of more than one commit of " + sp.Spec + ": give more of its digits.")
			}
			found = id
		}
	}
	if found != "" {
		return found, nil
	}
	if rf.head == "" {
		return "", r.unpublished(sp.Spec, hex, "")
	}
	st, err := r.TempStage()
	if err != nil {
		return "", err
	}
	defer r.RemoveStage(context.WithoutCancel(ctx), st)
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	release, err := r.open(ctx, st)
	if err != nil {
		return "", err
	}
	defer release()
	src := Source{Spec: sp.Spec, URL: sp.URL, Folder: sp.Folder, Follow: Follow{Kind: FollowBranch, Name: rf.head}}
	ref := "refs/heads/" + rf.head
	if fullID(hex) {
		ok, err := r.within(ctx, st, src, ref, hex)
		if err != nil {
			return "", err
		}
		if !ok {
			return "", r.unpublished(sp.Spec, hex, rf.head)
		}
		return hex, nil
	}
	id, err := r.expandInHistory(ctx, st, src, ref, hex)
	if err != nil {
		return "", err
	}
	if id != "" {
		// what the history holds is within the bound by commits fetched; by
		// commits behind the head it may not be (a merge's other side)
		depth := r.depth()
		if ok, _, err := r.behind(ctx, st, id, depth, depth+1); err != nil {
			return "", err
		} else if ok {
			return id, nil
		}
	}
	return "", r.unpublished(sp.Spec, hex, rf.head)
}
