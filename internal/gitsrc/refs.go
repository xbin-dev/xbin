package gitsrc

import (
	"context"
	"errors"
	"strings"

	"github.com/xbin-dev/xbin/internal/confine"
)

// refs is what one ls-remote said: the branch HEAD names, and each ref
// with the commit it names (an annotated tag peeled to its commit).
type refs struct {
	head   string            // the default branch ("" when HEAD names none, or one git wouldn't accept)
	headID string            // the commit HEAD names
	ids    map[string]string // full ref name → commit id
}

// lsRemote asks url for the refs patterns name, once, bounded in time and
// output — at the address it answers at now, when it moved (talk). The
// answer is the remote's word: ids and names that aren't what git writes
// are dropped, never passed on.
func (r *Remote) lsRemote(ctx context.Context, url string, symref bool, patterns ...string) (refs, error) {
	max := r.lsRemoteMax
	if max == 0 {
		max = lsRemoteMax
	}
	out, url, err := r.talk(ctx, url, func(ctx context.Context, at string) ([]byte, error) {
		args := []string{"ls-remote"}
		if symref {
			args = append(args, "--symref")
		}
		args = append(append(args, "--", at), patterns...)
		return r.git(ctx, run{net: at, timeout: lsRemoteTimeout, max: max}, args...)
	})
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
