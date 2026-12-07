package gitsrc

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/xbin-dev/xbin/internal/confine"
)

// maxTags is how many version tags Resolve answers.
const maxTags = 50

// maxTreeRefs bounds how many readings of a browser address's
// "<ref>/<folder>" one ls-remote asks about (a branch of that many
// segments is the longest found).
const maxTreeRefs = 12

// Resolve makes text exact: the repository it names (probing, when only
// the remote can tell where the repository ends and the folder starts),
// the folder, what the import follows — ref, when not empty, in place of
// the text's own @ref — the default branch, the version tags (newest
// first, at most 50) and the commit the follow names now. It asks the
// remote with ls-remote alone, except that a short commit id no ref names
// is looked for in the default branch's last 1000 commits (a fetch of
// commits only, into a stage of its own). Version holds Commit and Tag;
// Subject and Committed come with Fetch.
func (r *Remote) Resolve(ctx context.Context, text, ref string) (Resolved, error) {
	c, err := Parse(text)
	if err != nil {
		return Resolved{}, err
	}
	if ref = strings.TrimSpace(ref); ref != "" {
		if err := checkRef(ref); err != nil {
			return Resolved{}, err
		}
	}
	name := c.Ref
	if ref != "" {
		name = ref
	}
	patterns := []string{"HEAD", "refs/tags/*"}
	if name != "" && name != "latest" {
		patterns = append(patterns, "refs/heads/"+name)
	}
	var treeSegs []string
	if c.TreePath != "" {
		treeSegs = strings.Split(c.TreePath, "/")
		for k := 1; k <= len(treeSegs) && k <= maxTreeRefs; k++ {
			patterns = append(patterns, "refs/heads/"+strings.Join(treeSegs[:k], "/"))
		}
	}
	sp, rf, err := r.probe(ctx, c, patterns)
	if err != nil {
		return Resolved{}, err
	}
	folder := sp.Folder
	if treeSegs != nil {
		tname, tfolder, err := matchTree(sp, rf, treeSegs)
		if err != nil {
			return Resolved{}, err
		}
		if name == "" {
			name = tname
		}
		folder = tfolder
		sp = sp.WithFolder(folder)
	}
	vt := versionTags(rf.ids, folder)
	res := Resolved{Source: Source{Spec: sp.Spec, URL: sp.URL, Folder: folder}, DefaultBranch: rf.head}
	for _, v := range vt {
		if len(res.Tags) == maxTags {
			break
		}
		res.Tags = append(res.Tags, v.Tag)
	}
	switch {
	case name == "":
		if rf.head == "" || rf.headID == "" {
			if len(rf.ids) == 0 && rf.headID == "" {
				return Resolved{}, noRef(sp.Spec + " has no commits yet: there is nothing to import.")
			}
			return Resolved{}, noRef(sp.Spec + " names no default branch: add @<branch> to name the one to follow.")
		}
		res.Source.Follow = Follow{Kind: FollowBranch, Name: rf.head}
		res.Version = Version{Commit: rf.headID}
	case name == "latest":
		if len(vt) == 0 {
			return Resolved{}, noRef(sp.Spec + " has no version tags (v1, v1.2, v1.2.3) to follow: name a branch instead.")
		}
		res.Source.Follow = Follow{Kind: FollowTags}
		res.Version = vt[0]
	case rf.ids["refs/heads/"+name] != "": // a branch and a tag of one name: the branch
		res.Source.Follow = Follow{Kind: FollowBranch, Name: name}
		res.Version = Version{Commit: rf.ids["refs/heads/"+name]}
	case rf.ids["refs/tags/"+name] != "":
		res.Source.Follow = Follow{Kind: FollowPin, Name: name}
		res.Version = Version{Commit: rf.ids["refs/tags/"+name], Tag: name}
	case hexRef(name):
		id, err := r.commitID(ctx, sp, rf, strings.ToLower(name))
		if err != nil {
			return Resolved{}, err
		}
		res.Source.Follow = Follow{Kind: FollowPin, Name: id}
		res.Version = Version{Commit: id}
	default:
		return Resolved{}, noRef(sp.Spec + " has no branch or tag named \"" + name + "\".")
	}
	if res.Version.Tag == "" {
		res.Version.Tag = tagOf(vt, res.Version.Commit)
	}
	return res, nil
}

// probe asks each split of c, shortest repository first, until one
// answers. A host that can't be reached at all, or a run that couldn't
// start, ends the probing: a longer path on the same host would fare no
// better.
func (r *Remote) probe(ctx context.Context, c Candidate, patterns []string) (Split, refs, error) {
	var tried []string
	var last error
	for _, sp := range c.Splits {
		rf, err := r.lsRemote(ctx, sp.URL, true, patterns...)
		if err == nil {
			return sp, rf, nil
		}
		tried = append(tried, sp.URL)
		last = err
		if !probeOn(err) {
			break
		}
	}
	if len(tried) < 2 {
		return Split{}, refs{}, last
	}
	e := &Error{Kind: ErrUnreachable, err: last}
	var ge *Error
	if errors.As(last, &ge) {
		e.Git = ge.Git
	}
	e.Msg = "No repository answered at " + strings.Join(tried, ", ") + ": there is none there, or it is private and this workspace has no access to it. Add .git or // where the repository's address ends to name it exactly."
	if e.Git != "" {
		e.Msg += " (git said: " + e.Git + ")"
	}
	return Split{}, refs{}, e
}

// probeOn: after this failure, is a longer path on the same host worth a
// try? Not when the host itself didn't answer.
func probeOn(err error) bool {
	if errors.Is(err, confine.ErrOutputCap) || errors.Is(err, confine.ErrUnavailable) {
		return false
	}
	low := strings.ToLower(err.Error())
	for _, s := range []string{"timed out", "didn't answer", "could not resolve", "failed to connect", "connection refused",
		"no route to host", "network is unreachable", "ssl", "certificate", "host key", "publickey"} {
		if strings.Contains(low, s) {
			return false
		}
	}
	return true
}

// matchTree reads a browser address's "<ref>/<folder>": the longest run of
// leading segments that is a branch (or else a tag) of the repository is
// the ref, the rest the folder; with none, a leading commit id.
func matchTree(sp Split, rf refs, segs []string) (name, folder string, err error) {
	for k := min(len(segs), maxTreeRefs); k >= 1; k-- {
		n := strings.Join(segs[:k], "/")
		if rf.ids["refs/heads/"+n] != "" || rf.ids["refs/tags/"+n] != "" {
			name, folder = n, strings.Join(segs[k:], "/")
			break
		}
	}
	if name == "" {
		if !hexRef(segs[0]) {
			return "", "", noRef(sp.Spec + " has no branch or tag named \"" + segs[0] + "\" (nor any longer name the address could hold).")
		}
		name, folder = strings.ToLower(segs[0]), strings.Join(segs[1:], "/")
	}
	if err := checkRef(name); err != nil {
		return "", "", err
	}
	f, err := cleanFolder(folder, true)
	return name, f, err
}

// commitID is the full id of a commit named by hex digits that name no
// ref: itself when it is whole; else the one ref tip it abbreviates, or
// the one commit in the default branch's last 1000 it abbreviates.
func (r *Remote) commitID(ctx context.Context, sp Split, rf refs, hex string) (string, error) {
	if fullID(hex) {
		return hex, nil
	}
	found := ""
	for _, id := range append(mapValues(rf.ids), rf.headID) {
		if strings.HasPrefix(id, hex) {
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
		return "", noRef(sp.Spec + " has no commit \"" + hex + "\" that xbind can find: give all its digits.")
	}
	st, err := r.TempStage()
	if err != nil {
		return "", err
	}
	defer r.RemoveStage(context.WithoutCancel(ctx), st)
	src := Source{Spec: sp.Spec, URL: sp.URL, Folder: sp.Folder, Follow: Follow{Kind: FollowBranch, Name: rf.head}}
	id, err := r.expandInHistory(ctx, st, src, hex)
	if err != nil {
		return "", err
	}
	if id == "" {
		return "", noRef(sp.Spec + " has no commit \"" + hex + "\" in the last " + strconv.Itoa(publishDepth) + " commits of " + rf.head + ": give all its digits for an older one.")
	}
	return id, nil
}

// Heads is a check (§4.1): one ls-remote of what src follows. For a branch,
// its head; for version tags, every one with its commit, newest first; for
// a pin, the pinned version, and the version tags above it (for
// information: a pin never moves). A branch or tag that is gone is
// ErrNoRef.
func (r *Remote) Heads(ctx context.Context, src Source) (Heads, error) {
	if err := checkSource(src); err != nil {
		return Heads{}, err
	}
	var h Heads
	switch src.Follow.Kind {
	case FollowBranch:
		rf, err := r.lsRemote(ctx, src.URL, false, "refs/heads/"+src.Follow.Name, "refs/tags/*")
		if err != nil {
			return Heads{}, err
		}
		id := rf.ids["refs/heads/"+src.Follow.Name]
		if id == "" {
			return Heads{}, noRef("The branch " + src.Follow.Name + " is gone from " + src.Spec + ": follow another branch, or stop following.")
		}
		h.Versions = []Version{{Commit: id, Tag: tagOf(versionTags(rf.ids, src.Folder), id)}}
	case FollowTags:
		rf, err := r.lsRemote(ctx, src.URL, false, "refs/tags/*")
		if err != nil {
			return Heads{}, err
		}
		h.Versions = versionTags(rf.ids, src.Folder)
		if len(h.Versions) == 0 {
			return Heads{}, noRef(src.Spec + " has no version tags (v1, v1.2, v1.2.3) any more: follow a branch instead.")
		}
	case FollowPin:
		rf, err := r.lsRemote(ctx, src.URL, false, "refs/tags/*")
		if err != nil {
			return Heads{}, err
		}
		vt := versionTags(rf.ids, src.Folder)
		if fullID(src.Follow.Name) {
			tag := tagOf(vt, src.Follow.Name)
			h.Versions = []Version{{Commit: src.Follow.Name, Tag: tag}}
			h.NewerTags = newerTags(vt, tag)
			break
		}
		id := rf.ids["refs/tags/"+src.Follow.Name]
		if id == "" {
			return Heads{}, noRef("The tag " + src.Follow.Name + " is gone from " + src.Spec + ".")
		}
		h.Versions = []Version{{Commit: id, Tag: src.Follow.Name}}
		h.NewerTags = newerTags(vt, src.Follow.Name)
	}
	return h, nil
}

// checkSource refuses a Source that Parse would not have made: whatever a
// record says, nothing else reaches an argv.
func checkSource(src Source) error {
	// read as Parse reads a repository whose end "//" marks: one split,
	// its address URL itself
	c, err := Parse(src.URL + "//x")
	if err != nil || c.Ref != "" || c.TreePath != "" || len(c.Splits) != 1 || c.Splits[0].URL != src.URL {
		return addrErr("\"" + src.URL + "\" is not a repository address xbind would have recorded.")
	}
	if f, err := cleanFolder(src.Folder, true); err != nil || f != src.Folder {
		return addrErr("\"" + src.Folder + "\" is not a folder xbind would have recorded.")
	}
	if hasControl(src.Spec) {
		return addrErr("The source's spec holds a control character.")
	}
	switch src.Follow.Kind {
	case FollowTags:
		if src.Follow.Name != "" {
			return addrErr("An import that follows version tags names no tag.")
		}
	case FollowBranch, FollowPin:
		// (a pin's name is a full commit id, or a tag: hex digits that are
		// no full id name a tag)
		if src.Follow.Name == "" || checkRef(src.Follow.Name) != nil {
			return addrErr("\"" + src.Follow.Name + "\" is not a branch, tag or commit an import can follow.")
		}
	default:
		return addrErr("An import follows a branch, the version tags, or a pin: not \"" + src.Follow.Kind + "\".")
	}
	return nil
}

func mapValues(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	return out
}
