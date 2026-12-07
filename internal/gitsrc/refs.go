package gitsrc

import (
	"context"
	"errors"
	"sort"
	"strings"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/util"
)

// refs is what one ls-remote said: the branch HEAD names, and each ref
// with the commit it names (an annotated tag peeled to its commit).
type refs struct {
	head   string            // the default branch ("" when HEAD names none, or one git wouldn't accept)
	headID string            // the commit HEAD names
	ids    map[string]string // full ref name → commit id
}

// lsRemote asks url for the refs patterns name, once, bounded in time and
// output. The answer is the remote's word: ids and names that aren't what
// git writes are dropped, never passed on.
func (r *Remote) lsRemote(ctx context.Context, url string, symref bool, patterns ...string) (refs, error) {
	max := r.lsRemoteMax
	if max == 0 {
		max = lsRemoteMax
	}
	args := []string{"ls-remote"}
	if symref {
		args = append(args, "--symref")
	}
	args = append(append(args, "--", url), patterns...)
	out, err := r.git(ctx, run{net: true, timeout: lsRemoteTimeout, max: max}, args...)
	if errors.Is(err, confine.ErrOutputCap) {
		return refs{}, &Error{Kind: ErrUnreachable, err: err,
			Msg: url + " lists more branches and tags than xbind reads (over " + confine.SizeWords(max) + " from git ls-remote): it can't be imported as it is."}
	}
	if err != nil {
		return refs{}, unreachable(url, err)
	}
	return parseRefs(string(out)), nil
}

// parseRefs reads ls-remote's lines: "<id>\t<ref>", "<id>\t<tag>^{}" (the
// tag's commit), "ref: <target>\tHEAD".
func parseRefs(out string) refs {
	rf := refs{ids: map[string]string{}}
	peeled := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if s, ok := strings.CutPrefix(line, "ref: "); ok {
			target, name, _ := strings.Cut(s, "\t")
			if b, ok := strings.CutPrefix(target, "refs/heads/"); ok && name == "HEAD" && checkRef(b) == nil && !hexRef(b) && b != "latest" {
				rf.head = b
			}
			continue
		}
		id, name, ok := strings.Cut(line, "\t")
		if !ok || !fullID(id) || name == "" || hasControl(name) || strings.ContainsAny(name, " ") {
			continue
		}
		if name == "HEAD" {
			rf.headID = id
			continue
		}
		t, isPeeled := strings.CutSuffix(name, "^{}")
		if !refName(t) {
			continue // what a branch or tag can't be named: never reaches a refspec
		}
		if isPeeled {
			peeled[t] = id
			continue
		}
		rf.ids[name] = id
	}
	for t, id := range peeled {
		if _, ok := rf.ids[t]; ok {
			rf.ids[t] = id
		}
	}
	if rf.head != "" && rf.headID == "" {
		rf.headID = rf.ids["refs/heads/"+rf.head]
	}
	return rf
}

// refName: a branch or a tag whose name git would accept (checkRef).
func refName(full string) bool {
	for _, p := range []string{"refs/heads/", "refs/tags/"} {
		if s, ok := strings.CutPrefix(full, p); ok {
			return checkRef(s) == nil
		}
	}
	return false
}

// tagOf is the newest version tag that names commit, or "".
func tagOf(vt []Version, commit string) string {
	for _, v := range vt {
		if v.Commit == commit {
			return v.Tag
		}
	}
	return ""
}

// versionNumber is a version tag's number ("1.2.3": the "v" and a folder
// prefix taken off), when name is one: v1, v1.2, v1.2.3 (the "v"
// optional, numbers of at most 9 digits, no pre-release suffix).
func versionNumber(name, prefix string) (string, bool) {
	if prefix != "" {
		var ok bool
		if name, ok = strings.CutPrefix(name, prefix+"/"); !ok {
			return "", false
		}
	}
	n := strings.TrimPrefix(name, "v")
	parts := strings.Split(n, ".")
	if len(parts) > 3 {
		return "", false
	}
	for _, p := range parts {
		if p == "" || len(p) > 9 || !digits(p) {
			return "", false
		}
	}
	return n, true
}

// versionTags are the source's version tags, newest first: for a folder
// import the tags named <folder>/v… when there are any (Go's convention for
// a module in a folder), else the repository's own.
func versionTags(ids map[string]string, folder string) []Version {
	collect := func(prefix string) []Version {
		var vs []Version
		for ref, id := range ids {
			name, ok := strings.CutPrefix(ref, "refs/tags/")
			if !ok {
				continue
			}
			if _, ok := versionNumber(name, prefix); ok {
				vs = append(vs, Version{Commit: id, Tag: name})
			}
		}
		return vs
	}
	var vs []Version
	if folder != "" {
		vs = collect(folder)
	}
	prefix := folder
	if len(vs) == 0 {
		vs, prefix = collect(""), ""
	}
	num := func(t string) string { n, _ := versionNumber(t, prefix); return n }
	sort.Slice(vs, func(i, j int) bool {
		a, b := num(vs[i].Tag), num(vs[j].Tag)
		if util.VersionLess(b, a) {
			return true
		}
		if util.VersionLess(a, b) {
			return false
		}
		return vs[i].Tag > vs[j].Tag // v1.2 and 1.2: one order, always
	})
	return vs
}

// newerTags are the version tags above tag, newest first; nil when tag is
// not a version tag of the source.
func newerTags(vt []Version, tag string) []string {
	at := -1
	for i, v := range vt {
		if v.Tag == tag {
			at = i
			break
		}
	}
	if at < 0 {
		return nil
	}
	var out []string
	for _, v := range vt[:at] {
		out = append(out, v.Tag)
	}
	return out
}
