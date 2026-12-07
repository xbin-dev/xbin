package gitsrc

import (
	"errors"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/gitsrc/gittest"
)

// A monorepo whose tiles are released by each tag convention: with no @ref
// an import follows its own tile's releases, and the default branch only
// where there are none.
func TestResolveReleases(t *testing.T) {
	t.Parallel()
	r, srv := newRemote(t, gittest.Options{})
	repo := srv.Repo(t, "acme/mono")
	files := map[string]string{}
	for _, tile := range []string{"calendar", "notes", "clock", "memo", "todo"} {
		files["tools/"+tile+"/xbin.json"] = "{}\n"
	}
	c1 := repo.Commit(t, files)
	c2 := repo.Commit(t, map[string]string{"tools/clock/index.html": "two\n"})
	c3 := repo.Commit(t, map[string]string{"tools/clock/index.html": "three\n"})
	for tag, c := range map[string]string{
		"tools/calendar/v1.0.0": c1, "tools/calendar/v1.1.0": c2, // Go's convention
		"notes/v2.0.0": c1,                                             // <last segment>/
		"clock-v3.0.0": c1, "clock-v3.1.0": c2, "clock-v4.0.0-rc1": c3, // release-please; a pre-release
		"memo@1.0.0": c2,                      // changesets
		"v0.5.0":     c1, "v0.6.0-beta.1": c3, // the repository's own
	} {
		repo.Tag(t, tag, c)
	}
	u := repo.URL
	for _, tc := range []struct {
		text, ref   string
		follow      Follow
		commit, tag string
		prefix      string
		tags        string
	}{
		{text: u + "//tools/calendar", follow: Follow{FollowTags, "tools/calendar/"}, commit: c2, tag: "tools/calendar/v1.1.0",
			prefix: "tools/calendar/", tags: "tools/calendar/v1.1.0 tools/calendar/v1.0.0"},
		{text: u + "//tools/notes", follow: Follow{FollowTags, "notes/"}, commit: c1, tag: "notes/v2.0.0", prefix: "notes/", tags: "notes/v2.0.0"},
		{text: u + "//tools/clock", follow: Follow{FollowTags, "clock-"}, commit: c2, tag: "clock-v3.1.0", prefix: "clock-", tags: "clock-v3.1.0 clock-v3.0.0"},
		{text: u + "//tools/memo", follow: Follow{FollowTags, "memo@"}, commit: c2, tag: "memo@1.0.0", prefix: "memo@", tags: "memo@1.0.0"},
		{text: u + "//tools/todo", follow: Follow{FollowTags, ""}, commit: c1, tag: "v0.5.0", prefix: "", tags: "v0.5.0"},
		{text: u, follow: Follow{FollowTags, ""}, commit: c1, tag: "v0.5.0", prefix: "", tags: "v0.5.0"},
		{text: u + "//tools/clock@latest", follow: Follow{FollowTags, "clock-"}, commit: c2, tag: "clock-v3.1.0", prefix: "clock-", tags: "clock-v3.1.0 clock-v3.0.0"},
		// a branch named: the branch, tags or not; the UI still gets the releases to offer
		{text: u + "//tools/clock@main", follow: Follow{FollowBranch, "main"}, commit: c3, prefix: "clock-", tags: "clock-v3.1.0 clock-v3.0.0"},
		{text: u + "//tools/clock", ref: "main", follow: Follow{FollowBranch, "main"}, commit: c3, prefix: "clock-", tags: "clock-v3.1.0 clock-v3.0.0"},
		// a prefix named
		{text: u + "//tools/clock@clock-v*", follow: Follow{FollowTags, "clock-"}, commit: c2, tag: "clock-v3.1.0", prefix: "clock-", tags: "clock-v3.1.0 clock-v3.0.0"},
		{text: u + "//tools/clock@notes/v*", follow: Follow{FollowTags, "notes/"}, commit: c1, tag: "notes/v2.0.0", prefix: "notes/", tags: "notes/v2.0.0"},
		{text: u + "//tools/clock@tools/calendar/*", follow: Follow{FollowTags, "tools/calendar/"}, commit: c2, tag: "tools/calendar/v1.1.0",
			prefix: "tools/calendar/", tags: "tools/calendar/v1.1.0 tools/calendar/v1.0.0"},
		{text: u + "//tools/clock", ref: "clock-*", follow: Follow{FollowTags, "clock-"}, commit: c2, tag: "clock-v3.1.0", prefix: "clock-", tags: "clock-v3.1.0 clock-v3.0.0"},
		{text: u + "//tools/clock@v*", follow: Follow{FollowTags, ""}, commit: c1, tag: "v0.5.0", prefix: "", tags: "v0.5.0"},
		// a release pinned
		{text: u + "//tools/clock@clock-v3.0.0", follow: Follow{FollowPin, "clock-v3.0.0"}, commit: c1, tag: "clock-v3.0.0", prefix: "clock-", tags: "clock-v3.1.0 clock-v3.0.0"},
	} {
		res, err := r.Resolve(ctx(t), tc.text, tc.ref)
		if err != nil {
			t.Errorf("%s %s: %v", tc.text, tc.ref, err)
			continue
		}
		if res.Source.Follow != tc.follow || res.Version.Commit != tc.commit || res.Version.Tag != tc.tag ||
			res.TagPrefix != tc.prefix || strings.Join(res.Tags, " ") != tc.tags || res.DefaultBranch != "main" {
			t.Errorf("%s %s:\n got follow %+v version %+v prefix %q tags %v\nwant follow %+v commit %s tag %q prefix %q tags %s",
				tc.text, tc.ref, res.Source.Follow, res.Version, res.TagPrefix, res.Tags, tc.follow, tc.commit[:7], tc.tag, tc.prefix, tc.tags)
		}
		// what it resolved to, typed again, resolves to it again
		if again, err := r.Resolve(ctx(t), res.Source.Text(), ""); err != nil || again.Source != res.Source {
			t.Errorf("%s: %s resolves to %+v %v", tc.text, res.Source.Text(), again.Source, err)
		}
	}

	// a prefix with no version tag, and @latest where there are none
	if _, err := r.Resolve(ctx(t), u+"//tools/clock@nope-v*", ""); !errors.Is(err, ErrNoRef) || !strings.Contains(err.Error(), "nope-v1.2.3") {
		t.Errorf("%v", err)
	}
	plain := srv.Repo(t, "acme/plain")
	pc := plain.Commit(t, map[string]string{"cal/xbin.json": "{}\n"})
	plain.Tag(t, "v1.0.0-rc1", pc)
	plain.Tag(t, "release", pc)
	res, err := r.Resolve(ctx(t), plain.URL+"//cal", "")
	if err != nil || res.Source.Follow != (Follow{FollowBranch, "main"}) || res.Version.Commit != pc || res.TagPrefix != "" || len(res.Tags) != 0 {
		t.Errorf("no releases: %+v %v", res, err)
	}
	if _, err := r.Resolve(ctx(t), plain.URL+"//cal@latest", ""); !errors.Is(err, ErrNoRef) || !strings.Contains(err.Error(), "cal-v1.2.3") {
		t.Errorf("@latest: %v", err)
	}

	// checks follow the prefix: its tags alone, newest first; a pin's newer
	// tags are its own prefix's
	clock := Source{Spec: u + "//tools/clock", URL: u, Folder: "tools/clock", Follow: Follow{FollowTags, "clock-"}}
	h, err := r.Heads(ctx(t), clock)
	if err != nil || tagNames(h.Versions) != "clock-v3.1.0 clock-v3.0.0" || h.Versions[0].Commit != c2 {
		t.Errorf("heads: %+v %v", h, err)
	}
	pin := clock
	pin.Follow = Follow{FollowPin, "clock-v3.0.0"}
	if h, err := r.Heads(ctx(t), pin); err != nil || strings.Join(h.NewerTags, " ") != "clock-v3.1.0" {
		t.Errorf("pin: %+v %v", h, err)
	}
	pin.Follow = Follow{FollowPin, "tools/calendar/v1.0.0"}
	if h, err := r.Heads(ctx(t), pin); err != nil || strings.Join(h.NewerTags, " ") != "tools/calendar/v1.1.0" {
		t.Errorf("pin on another prefix: %+v %v", h, err)
	}
	st := stage(t, r, key1)
	for c, want := range map[string]bool{c2: true, c1: true, c3: false} { // c3 is a pre-release's
		if got, err := r.Publishes(ctx(t), st, clock, c); err != nil || got != want {
			t.Errorf("publishes %s: %v %v", c[:7], got, err)
		}
	}
	gone := clock
	gone.Follow.Name = "gone-"
	if _, err := r.Heads(ctx(t), gone); !errors.Is(err, ErrNoRef) || !strings.Contains(err.Error(), "gone-v1") {
		t.Errorf("gone prefix: %v", err)
	}
}
