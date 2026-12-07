package gitsrc

import (
	"errors"
	"sort"
	"strings"
	"testing"
)

func TestTagVersion(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		prefix, tag, version string
		ok                   bool
	}{
		{"", "v1.2.3", "1.2.3", true},
		{"", "1.2.3", "1.2.3", true},
		{"", "v1", "1", true},
		{"", "v1.2", "1.2", true},
		{"", "v01.002.3", "01.002.3", true},
		{"", "v1.2.3.4", "", false},
		{"", "v1.3.0-rc1", "", false},
		{"", "v1.2.3+build.5", "", false},
		{"", "v", "", false},
		{"", "vv1", "", false},
		{"", "v1..2", "", false},
		{"", "v1.", "", false},
		{"", "v1234567890", "", false}, // a number of more than 9 digits
		{"", "calendar-v1.2.0", "", false},
		{"", "tiles/calendar/v1.2.0", "", false},
		{"calendar-", "calendar-v1.2.0", "1.2.0", true},
		{"calendar-", "calendar-1.2.0", "1.2.0", true},
		{"calendar-", "calendar-v2.0.0-beta.1", "", false},
		{"calendar-", "calendar-pro-v1.0.0", "", false},
		{"calendar-", "notes-v1.0.0", "", false},
		{"calendar@", "calendar@1.2.0", "1.2.0", true},
		{"calendar@", "calendar@v1.2.0", "1.2.0", true},
		{"tiles/calendar/", "tiles/calendar/v1.2.0", "1.2.0", true},
		{"tiles/calendar/", "tiles/calendar/x/v1.2.0", "", false},
		{"calendar/", "calendar/v3", "3", true},
		{"calendar-", "calendar-", "", false},
	} {
		v, ok := TagVersion(tc.prefix, tc.tag)
		if v != tc.version || ok != tc.ok {
			t.Errorf("TagVersion(%q, %q) = %q %v, want %q %v", tc.prefix, tc.tag, v, ok, tc.version, tc.ok)
		}
	}
}

func TestTagLess(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		prefix, a, b string
		less         bool
	}{
		{"", "v1.9.0", "v1.10.0", true},
		{"", "v1.10.0", "v1.9.0", false},
		{"", "v2", "v10", true},
		{"", "v1.2", "v1.2.0", true},
		{"", "1.2", "v1.2", true}, // one version written two ways: by name
		{"", "v1.2", "1.2", false},
		{"", "v1.0.0", "v1.0.0", false},
		{"", "release", "v0.0.1", true}, // not a version tag: below every one that is
		{"", "v0.0.1", "release", false},
		{"", "a", "b", true},
		{"calendar-", "calendar-v1.9.0", "calendar-v1.10.0", true},
		{"calendar-", "v9.9.9", "calendar-v0.1", true},
		{"calendar@", "calendar@1.2.0", "calendar@v1.3", true},
	} {
		if got := TagLess(tc.prefix, tc.a, tc.b); got != tc.less {
			t.Errorf("TagLess(%q, %q, %q) = %v", tc.prefix, tc.a, tc.b, got)
		}
	}
	tags := []string{"v1.10.0", "v2", "v1.9.0", "1.5", "v1.0.0", "v1.3.0-rc1", "release"}
	sort.Slice(tags, func(i, j int) bool { return TagLess("", tags[i], tags[j]) })
	if strings.Join(tags, " ") != "release v1.3.0-rc1 v1.0.0 1.5 v1.9.0 v1.10.0 v2" {
		t.Errorf("%v", tags)
	}
}

func ids(tags ...string) map[string]string {
	m := map[string]string{"refs/heads/main": strings.Repeat("f", 40)}
	for i, t := range tags {
		m["refs/tags/"+t] = strings.Repeat(string(rune('a'+i%6)), 40)
	}
	return m
}

func tagNames(vt []Version) string {
	var out []string
	for _, v := range vt {
		out = append(out, v.Tag)
	}
	return strings.Join(out, " ")
}

// The prefix of a source's version tags is detected in a fixed order: for a
// folder <folder>/, <last>/, <last>-, <last>@, then the repository's own.
func TestDetectPrefix(t *testing.T) {
	t.Parallel()
	all := []string{"tiles/calendar/v1.2.0", "calendar/v1.3.0", "calendar-v1.4.0", "calendar@1.5.0", "v1.6.0"}
	wants := []string{"tiles/calendar/", "calendar/", "calendar-", "calendar@", ""}
	for i := range all {
		// each position wins over every later one, and is found when it is first
		p, vt, found := detectPrefix(ids(all[i:]...), "tiles/calendar")
		if !found || p != wants[i] || tagNames(vt) != all[i] {
			t.Errorf("from %v: %q %v %v", all[i:], p, tagNames(vt), found)
		}
	}
	// a whole repository: its own tags alone
	if p, vt, found := detectPrefix(ids(all...), ""); !found || p != "" || tagNames(vt) != "v1.6.0" {
		t.Errorf("repository: %q %v", p, tagNames(vt))
	}
	if _, _, found := detectPrefix(ids("calendar-v1.0.0"), ""); found {
		t.Error("a repository found a folder's tags")
	}
	// a folder of one segment: calendar/ once
	if got := prefixes("calendar"); strings.Join(got, "|") != "calendar/|calendar-|calendar@|" {
		t.Errorf("%q", got)
	}
	// two tiles side by side: each sees its own; pre-releases never count
	m := ids("calendar-v1.0.0", "calendar-v1.1.0", "calendar-v2.0.0-beta.1", "notes-v2.0.0", "v1.3.0-rc1", "v0.9.0")
	if p, vt, _ := detectPrefix(m, "apps/calendar"); p != "calendar-" || tagNames(vt) != "calendar-v1.1.0 calendar-v1.0.0" {
		t.Errorf("calendar: %q %s", p, tagNames(vt))
	}
	if p, vt, _ := detectPrefix(m, "apps/notes"); p != "notes-" || tagNames(vt) != "notes-v2.0.0" {
		t.Errorf("notes: %q %s", p, tagNames(vt))
	}
	if p, vt, _ := detectPrefix(m, "apps/clock"); p != "" || tagNames(vt) != "v0.9.0" {
		t.Errorf("a folder with no tags of its own: %q %s", p, tagNames(vt))
	}
	if _, _, found := detectPrefix(ids("v1.3.0-rc1", "calendar-v2.0.0-beta.1", "release"), "calendar"); found {
		t.Error("pre-releases detected")
	}
	// a pin's own prefix, and what is above it in it alone
	for tag, want := range map[string]string{"calendar-v1.0.0": "calendar-", "v2": "", "tiles/calendar/1.2": "tiles/calendar/", "calendar@1.0": "calendar@", "abc12.3": "abc"} {
		if p, ok := tagPrefix(tag); !ok || p != want {
			t.Errorf("tagPrefix(%q) = %q %v", tag, p, ok)
		}
	}
	if _, ok := tagPrefix("release"); ok {
		t.Error("release has a version")
	}
	if n := newerTags(versionTags(m, "calendar-"), "calendar-", "calendar-v1.0.0"); strings.Join(n, " ") != "calendar-v1.1.0" {
		t.Errorf("newer: %v", n)
	}
}

func TestPrefixRefs(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ in, ref, folder string }{
		{"github.com/acme/tiles/calendar@calendar-v*", "calendar-*", "calendar"},
		{"github.com/acme/tiles/calendar@calendar-*", "calendar-*", "calendar"},
		{"github.com/acme/tiles/tools/calendar@tools/calendar/*", "tools/calendar/*", "tools/calendar"},
		{"github.com/acme/tiles/tools/calendar@tools/calendar/v*", "tools/calendar/*", "tools/calendar"},
		{"github.com/acme/tiles/calendar@calendar@v*", "calendar@*", "calendar"}, // changesets: an "@" in the prefix
		{"github.com/acme/tiles/calendar@calendar@*", "calendar@*", "calendar"},
		{"github.com/acme/tiles/calendar@@acme/calendar@*", "@acme/calendar@*", "calendar"}, // a scoped package's changesets tags
		{"github.com/acme/tiles/packages/@acme/ui@ui-v*", "ui-*", "packages/@acme/ui"},
		{"github.com/acme/tiles@v*", "*", ""},
		{"github.com/acme/tiles@*", "*", ""},
		{"github.com/acme/tiles@latest", "latest", ""},
		{"git@github.com:acme/tiles.git//calendar@calendar-v*", "calendar-*", "calendar"},
		{"https://example.com/x/repo.git//calendar@release/calendar-v*", "release/calendar-*", "calendar"},
	} {
		c, err := Parse(tc.in)
		if err != nil {
			t.Errorf("%s: %v", tc.in, err)
			continue
		}
		if c.Ref != tc.ref || len(c.Splits) != 1 || c.Splits[0].Folder != tc.folder {
			t.Errorf("%s: ref %q splits %+v", tc.in, c.Ref, c.Splits)
		}
	}
	for _, bad := range []string{"github.com/acme/tiles@a*b*", "github.com/acme/tiles@-x*", "github.com/acme/tiles@a..*",
		"github.com/acme/tiles@x/*/v*", "github.com/acme/tiles@.x-*", "github.com/acme/tiles@a~*", "github.com/acme/tiles@refs/tags/*"} {
		if _, err := Parse(bad); !errors.Is(err, ErrAddress) {
			t.Errorf("%s: %v", bad, err)
		}
	}
	// a recorded source as typed again: Parse reads back its follow
	for _, s := range []Source{
		{Spec: "github.com/acme/tiles/calendar", Folder: "calendar", Follow: Follow{Kind: FollowTags, Name: "calendar-"}},
		{Spec: "github.com/acme/tiles/calendar", Folder: "calendar", Follow: Follow{Kind: FollowTags, Name: "calendar@"}},
		{Spec: "github.com/acme/tiles/tiles/calendar", Folder: "tiles/calendar", Follow: Follow{Kind: FollowTags, Name: "tiles/calendar/"}},
		{Spec: "github.com/acme/tiles", Follow: Follow{Kind: FollowTags}},
		{Spec: "example.com/x/repo.git/cal", Folder: "cal", Follow: Follow{Kind: FollowBranch, Name: "feature/x"}},
		{Spec: "git@example.com:x/repo.git//cal", Folder: "cal", Follow: Follow{Kind: FollowPin, Name: "v1.2.0"}},
	} {
		c, err := Parse(s.Text())
		if err != nil {
			t.Errorf("%s: %v", s.Text(), err)
			continue
		}
		want := s.Follow.Name
		if s.Follow.Kind == FollowTags {
			want += "*"
		}
		if c.Ref != want || c.Splits[0].Folder != s.Folder || c.Splits[0].Spec != s.Spec {
			t.Errorf("%s reads back as %q %+v", s.Text(), c.Ref, c.Splits[0])
		}
	}
	if err := checkSource(Source{URL: "https://github.com/acme/tiles", Spec: "github.com/acme/tiles", Follow: Follow{Kind: FollowTags, Name: "calendar@"}}); err != nil {
		t.Error(err)
	}
	for _, p := range []string{"a*", "-x", "a..", "x~"} {
		if err := checkSource(Source{URL: "https://github.com/acme/tiles", Spec: "github.com/acme/tiles", Follow: Follow{Kind: FollowTags, Name: p}}); !errors.Is(err, ErrAddress) {
			t.Errorf("prefix %q: %v", p, err)
		}
	}
}
