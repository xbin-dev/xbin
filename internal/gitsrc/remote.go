package gitsrc

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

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
// the text's own @ref — the default branch, the version tags (their
// prefix, and the tags newest first, at most 50) and the commit the follow
// names now. With no ref, or "latest", the import follows the source's
// version tags — their prefix detected (prefixes) — when it has any; with
// no ref and none, the default branch. It asks the remote with ls-remote
// alone, except that a short commit id no ref names is looked for in the
// default branch's last 1000 commits (a fetch of commits only, into a
// stage of its own). Version holds Commit and Tag; Subject and Committed
// come with Fetch.
//
// Where the text doesn't say where its repository ends (a path on a host
// that isn't a known one, without ".git" or "//"), the host is asked first
// as `go get` asks it (discover.go), then the probes. A repository that
// moved is followed (moved.go) and the answer is where it ends: Source is
// that address in its canonical form, MovedFrom the source as typed — but
// for a host that only puts ".git" on the address, whose address with
// ".git" is the source's, with no MovedFrom.
//
// One look-up is bounded as a whole: lookupTimeout, and maxAsks requests
// of xbind's own, shared by discovery, every hop and the git runs they
// lead to; past either, the sentence says the host answers with too many
// redirects or too slowly.
func (r *Remote) Resolve(ctx context.Context, text, ref string) (Resolved, error) {
	c, err := Parse(text)
	if err != nil {
		return Resolved{}, err
	}
	look, cancel := context.WithTimeout(asLook(ctx), r.lookupTimeout())
	defer cancel()
	res, err := r.resolve(look, c, ref)
	if err != nil && ctx.Err() == nil && (errors.Is(err, errTooMany) || look.Err() != nil) {
		host := c.Text
		if len(c.Splits) > 0 {
			host = hostOf(c.Splits[0].URL)
		}
		return Resolved{}, &Error{Kind: ErrUnreachable, err: err,
			Msg: host + " answers with too many redirects or too slowly: xbind stopped looking after " + strconv.Itoa(maxAsks) +
				" requests of its own, or " + strconv.Itoa(int(r.lookupTimeout()/time.Second)) + " s. Check the address, or try again later."}
	}
	return res, err
}

// lookupTimeout is one look-up's time, whatever it asks (Resolve).
const lookupTimeout = 90 * time.Second

func (r *Remote) lookupTimeout() time.Duration {
	if s := r.webSeams(); s != nil && s.lookup > 0 {
		return s.lookup
	}
	return lookupTimeout
}

func (r *Remote) resolve(ctx context.Context, c Candidate, ref string) (Resolved, error) {
	var err error
	ctx, mv := withMoves(ctx)
	name := c.Ref
	if ref = strings.TrimSpace(ref); ref != "" {
		if name, err = normRef(ref); err != nil {
			return Resolved{}, err
		}
	}
	patterns := []string{"HEAD", "refs/tags/*"}
	if name != "" && name != "latest" && !strings.HasSuffix(name, "*") {
		patterns = append(patterns, "refs/heads/"+name)
	}
	var treeSegs []string
	if c.TreePath != "" {
		treeSegs = strings.Split(c.TreePath, "/")
		for k := 1; k <= len(treeSegs) && k <= maxTreeRefs; k++ {
			patterns = append(patterns, "refs/heads/"+strings.Join(treeSegs[:k], "/"))
		}
	}
	sp, found, err := r.discover(ctx, c)
	if err != nil {
		return Resolved{}, err // the page names a repository imports may not reach: that is the answer
	}
	var rf refs
	if found {
		rf, err = r.lsRemote(ctx, sp.URL, true, patterns...)
	} else {
		sp, rf, err = r.probe(ctx, c, patterns)
	}
	if err != nil {
		return Resolved{}, err
	}
	var movedTo string
	if to := mv.of(sp.URL); to == sp.URL+".git" {
		// the host puts ".git" on the address (GitLab does): the source is
		// the repository by that name, read back without a redirect
		sp = withDotGit(sp, found)
	} else {
		movedTo = to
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
	var movedFrom string
	if movedTo != "" {
		// it moved: the answer is where it is — the record an import makes
		// never keeps an address that redirects (moved.go)
		c2, err := Parse(movedTo + "//x")
		if err != nil || len(c2.Splits) != 1 {
			return Resolved{}, &Error{Kind: ErrUnreachable, Msg: sp.Spec + " answers at an address xbind can't record: type the address it has now."}
		}
		movedFrom, sp = sp.Spec, c2.Splits[0].WithFolder(folder)
		if movedFrom == sp.Spec {
			// the same repository by its canonical name (a www. host, a path
			// the host only adds ".git" to): the record takes the address
			// that answers, and there is no move to tell a person about
			movedFrom = ""
		}
	}
	prefix, vt, found := detectPrefix(rf.ids, folder)
	if p, ok := strings.CutSuffix(name, "*"); ok {
		prefix, vt, found = p, versionTags(rf.ids, p), true
	}
	res := Resolved{Source: Source{Spec: sp.Spec, URL: sp.URL, Folder: folder}, DefaultBranch: rf.head, TagPrefix: prefix, MovedFrom: movedFrom}
	for _, v := range vt {
		if len(res.Tags) == maxTags {
			break
		}
		res.Tags = append(res.Tags, v.Tag)
	}
	switch {
	case (name == "" || name == "latest" || strings.HasSuffix(name, "*")) && len(vt) > 0:
		res.Source.Follow = Follow{Kind: FollowTags, Name: prefix}
		res.Version = vt[0]
	case strings.HasSuffix(name, "*"):
		return Resolved{}, noRef(sp.Spec + " has no version tags " + prefix + "v1, " + prefix + "v1.2 or " + prefix + "v1.2.3 to follow: check the prefix, or name a branch instead.")
	case name == "latest":
		return Resolved{}, noRef(sp.Spec + " has no version tags (" + strings.Join(tagForms(folder), ", ") + ") to follow: name a branch instead.")
	case name == "":
		if rf.head == "" || rf.headID == "" {
			if len(rf.ids) == 0 && rf.headID == "" {
				return Resolved{}, noRef(sp.Spec + " has no commits yet: there is nothing to import.")
			}
			return Resolved{}, noRef(sp.Spec + " has no version tags and names no default branch: add @<branch> to name the one to follow.")
		}
		res.Source.Follow = Follow{Kind: FollowBranch, Name: rf.head}
		res.Version = Version{Commit: rf.headID}
	case rf.ids["refs/heads/"+name] != "": // a branch and a tag of one name: the branch
		res.Source.Follow = Follow{Kind: FollowBranch, Name: name}
		res.Version = Version{Commit: rf.ids["refs/heads/"+name]}
	case rf.ids["refs/tags/"+name] != "":
		res.Source.Follow = Follow{Kind: FollowPin, Name: name}
		res.Version = Version{Commit: rf.ids["refs/tags/"+name], Tag: name}
	case hexRef(name):
		id, err := r.pinCommit(ctx, sp, strings.ToLower(name))
		if err != nil {
			return Resolved{}, err
		}
		res.Source.Follow = Follow{Kind: FollowPin, Name: id}
		res.Version = Version{Commit: id}
	default:
		return Resolved{}, noRef(sp.Spec + " has no branch or tag named \"" + name + "\".")
	}
	if res.Version.Tag == "" && found {
		res.Version.Tag = tagOf(vt, res.Version.Commit)
	}
	return res, nil
}

// tagForms are examples of the version tags a source's prefixes allow, for
// a sentence: v1.2.3 for a whole repository; tiles/calendar/v1.2.3,
// calendar-v1.2.3, … for a folder.
func tagForms(folder string) []string {
	var out []string
	for _, p := range prefixes(folder) {
		out = append(out, p+"v1.2.3")
	}
	return out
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
		if hostRefused(err) || errors.Is(err, errTooMany) {
			return Split{}, refs{}, err // the host itself is refused, or the look-up spent its requests: no longer path fares better
		}
		// (a redirect — a host that puts ".git" on the address, a repository
		// that moved — was followed in lsRemote, each hop judged: moved.go)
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
		e.SignIn, e.HostKey = ge.SignIn, ge.HostKey // (D296)
		if ge.NeedsSignIn != nil {
			e.NeedsSignIn = needsSignIn(tried[0]) // the shortest: a sign-in there covers every longer one
		}
	}
	e.Msg = "No repository answered at " + strings.Join(tried, ", ") + ": there is none there, or it is private and this workspace has no access to it. Add .git or // where the repository's address ends to name it exactly." + signInOffer(e.NeedsSignIn)
	if e.Git != "" {
		e.Msg += " (git said: " + e.Git + ")"
	}
	return Split{}, refs{}, e
}

// probeOn: after this failure, is a longer path on the same host worth a
// try? Not when the host itself didn't answer.
func probeOn(err error) bool {
	if errors.Is(err, confine.ErrOutputCap) || errors.Is(err, confine.ErrUnavailable) || errors.Is(err, ErrNoAddress) || errors.Is(err, ErrAddress) {
		return false // (the host, or the address itself, is refused: no longer path fares better)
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

// Heads is a check (§4.1): one ls-remote of what src follows. For a branch,
// its head; for version tags, every one of the follow's prefix with its
// commit, newest first; for a pin, the pinned version, and the version tags
// of the same prefix above it (for
// information: a pin never moves). A branch or tag that is gone is
// ErrNoRef; so is a pinned commit the repository no longer publishes
// (pinned.go) — one no branch or tag names is looked for in the default
// branch's history, which is a fetch of commits into a stage of its own.
func (r *Remote) Heads(ctx context.Context, src Source) (h Heads, err error) {
	if err := checkSource(src); err != nil {
		return Heads{}, err
	}
	// an address that redirects ends the check with ErrMoved (moved.go):
	// looked at, nothing asked there
	ctx, _ = withMoves(ctx)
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
		_, vt, _ := detectPrefix(rf.ids, src.Folder)
		h.Versions = []Version{{Commit: id, Tag: tagOf(vt, id)}}
	case FollowTags:
		rf, err := r.lsRemote(ctx, src.URL, false, "refs/tags/"+src.Follow.Name+"*")
		if err != nil {
			return Heads{}, err
		}
		h.Versions = versionTags(rf.ids, src.Follow.Name)
		if len(h.Versions) == 0 {
			p := src.Follow.Name
			return Heads{}, noRef(src.Spec + " has no version tags " + p + "v1, " + p + "v1.2 or " + p + "v1.2.3 any more: follow a branch instead.")
		}
	case FollowPin:
		if fullID(src.Follow.Name) {
			rf, err := r.tips(ctx, src.URL)
			if err != nil {
				return Heads{}, err
			}
			if ok, err := r.pinPublished(ctx, nil, src, rf, src.Follow.Name); err != nil {
				return Heads{}, err
			} else if !ok {
				return Heads{}, r.unpublished(src.Spec, src.Follow.Name, rf.head)
			}
			prefix, vt, _ := detectPrefix(rf.ids, src.Folder)
			tag := tagOf(vt, src.Follow.Name)
			h.Versions = []Version{{Commit: src.Follow.Name, Tag: tag}}
			h.NewerTags = newerTags(vt, prefix, tag)
			break
		}
		rf, err := r.lsRemote(ctx, src.URL, false, "refs/tags/*")
		if err != nil {
			return Heads{}, err
		}
		id := rf.ids["refs/tags/"+src.Follow.Name]
		if id == "" {
			return Heads{}, noRef("The tag " + src.Follow.Name + " is gone from " + src.Spec + ".")
		}
		h.Versions = []Version{{Commit: id, Tag: src.Follow.Name}}
		if prefix, ok := tagPrefix(src.Follow.Name); ok { // the pin's own prefix: calendar-v1.0.0's is calendar-
			h.NewerTags = newerTags(versionTags(rf.ids, prefix), prefix, src.Follow.Name)
		}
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
		if err := checkPrefix(src.Follow.Name); err != nil {
			return err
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

// withDotGit is sp at its address with ".git", which the host redirected
// it to: the split Parse makes of that address (its spec with the marker),
// or — for a source the host's page named (discovered) — the same spec, as
// typed.
func withDotGit(sp Split, discovered bool) Split {
	c, err := Parse(sp.URL + ".git//x")
	if err != nil || len(c.Splits) != 1 {
		return sp
	}
	if discovered {
		sp.URL = c.Splits[0].URL
		return sp
	}
	return c.Splits[0].WithFolder(sp.Folder)
}
