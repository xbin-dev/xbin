package gitsrc

import (
	"sort"
	"strings"

	"github.com/xbin-dev/xbin/internal/util"
)

// A release is a version tag (spec §1a, §2.1): <prefix> + v1, v1.2 or
// v1.2.3 — the "v" optional, no pre-release or build suffix. The prefix
// says whose release it is in a repository that holds several tiles:
// "tiles/calendar/" (Go's convention for a module in a folder),
// "calendar-" (release-please), "calendar@" (changesets), "" for the
// repository's own. An import that follows version tags records its
// prefix as Follow.Name.

// TagVersion reads tag as a version tag of prefix: the version without its
// "v" ("1.2.3"), ok false when tag isn't prefix + v1 | v1.2 | v1.2.3 (each
// number at most 9 digits). The one reading of a tag: the policy uses it
// too.
func TagVersion(prefix, tag string) (version string, ok bool) {
	rest, ok := strings.CutPrefix(tag, prefix)
	if !ok {
		return "", false
	}
	n := strings.TrimPrefix(rest, "v")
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

// TagLess orders tags of prefix by version, oldest first: a tag that is no
// version tag of prefix before every one that is; v1.2 before v1.2.0; one
// version written two ways (v1.2, 1.2) by name, so the order is total.
func TagLess(prefix, a, b string) bool {
	va, okA := TagVersion(prefix, a)
	vb, okB := TagVersion(prefix, b)
	switch {
	case okA != okB:
		return !okA
	case !okA:
		return a < b
	case util.VersionLess(va, vb):
		return true
	case util.VersionLess(vb, va):
		return false
	}
	return a < b
}

// newer: a's version is above b's (both version tags of prefix).
func newer(prefix, a, b string) bool {
	va, _ := TagVersion(prefix, a)
	vb, _ := TagVersion(prefix, b)
	return util.VersionLess(vb, va)
}

// versionTags are the version tags of prefix among a remote's refs, newest
// first, Tag the full tag name.
func versionTags(ids map[string]string, prefix string) []Version {
	var vs []Version
	for ref, id := range ids {
		if name, ok := strings.CutPrefix(ref, "refs/tags/"); ok {
			if _, ok := TagVersion(prefix, name); ok {
				vs = append(vs, Version{Commit: id, Tag: name})
			}
		}
	}
	sort.Slice(vs, func(i, j int) bool { return TagLess(prefix, vs[j].Tag, vs[i].Tag) })
	return vs
}

// prefixes are the prefixes a source's version tags may have, in the order
// they are tried: for a folder import <folder>/, <last segment>/, <last
// segment>-, <last segment>@, then the repository's own; for a whole
// repository its own alone.
func prefixes(folder string) []string {
	if folder == "" {
		return []string{""}
	}
	last := folder[strings.LastIndexByte(folder, '/')+1:]
	out := []string{folder + "/"}
	if last != folder {
		out = append(out, last+"/")
	}
	return append(out, last+"-", last+"@", "")
}

// detectPrefix is the first of the source's prefixes that has a version
// tag, with those tags (newest first); found false when none has one.
func detectPrefix(ids map[string]string, folder string) (prefix string, vt []Version, found bool) {
	for _, p := range prefixes(folder) {
		if vt := versionTags(ids, p); len(vt) > 0 {
			return p, vt, true
		}
	}
	return "", nil, false
}

// tagPrefix is a version tag's prefix: the tag without its version (the
// "v" counted as the version's); ok false when tag ends in no version.
func tagPrefix(tag string) (string, bool) {
	for k := 0; k < len(tag); k++ {
		if _, ok := TagVersion(tag[:k], tag); ok {
			return tag[:k], true
		}
	}
	return "", false
}

// newerTags are the version tags of vt whose version is above tag's,
// newest first.
func newerTags(vt []Version, prefix, tag string) []string {
	if _, ok := TagVersion(prefix, tag); !ok {
		return nil
	}
	var out []string
	for _, v := range vt {
		if newer(prefix, v.Tag, tag) {
			out = append(out, v.Tag)
		}
	}
	return out
}

// checkPrefix refuses a tag prefix that can't begin a tag git accepts: it
// is checked as the tag <prefix>v1 would be (checkRef), and holds no "*".
func checkPrefix(p string) error {
	if strings.Contains(p, "*") || p != "" && checkRef(p+"v1") != nil {
		return addrErr("\"" + p + "\" can't begin a tag name: write a prefix as @calendar-v*, @tiles/calendar/v* or @v*.")
	}
	return nil
}

// prefixRef reads a ref of the form <prefix>* — with one "v" before the
// "*" taken off, so calendar-v* and calendar-* are one prefix — as the
// normal form "<prefix>*"; ok false for any other ref.
func prefixRef(r string) (string, bool, error) {
	p, ok := strings.CutSuffix(r, "*")
	if !ok {
		return "", false, nil
	}
	p = strings.TrimSuffix(p, "v")
	if err := checkPrefix(p); err != nil {
		return "", true, err
	}
	return p + "*", true, nil
}

// Text is what a person types to get this source again — its spec and its
// follow: @<branch>, @<tag or commit>, @<prefix>v* for version tags (@v*
// for the repository's own). Parse and Resolve read it back to this
// Source.
func (s Source) Text() string {
	switch s.Follow.Kind {
	case FollowTags:
		return s.Spec + "@" + s.Follow.Name + "v*"
	case FollowBranch, FollowPin:
		return s.Spec + "@" + s.Follow.Name
	}
	return s.Spec
}
