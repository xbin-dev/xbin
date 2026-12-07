package broker

import (
	"strings"
	"testing"
)

// covers D291 — a line's source is gitsrc's reading of it (spec §2.1), with
// no network: the canonical spec and what was named after '@'; an address
// whose repository only the host can tell is sent as its whole path, which
// probes as the text would; what gitsrc refuses, refused in its sentence
// without repeating the text (a password may be in it).
func TestImportSourceIsGitsrcs(t *testing.T) {
	for _, c := range []struct{ in, spec, ref, base string }{
		{"github.com/acme/tiles/calendar", "github.com/acme/tiles/calendar", "", "calendar"},
		{" github.com/acme/calendar@v1.2.0 ", "github.com/acme/calendar", "v1.2.0", "calendar"},
		{"GitHub.com/acme/calendar.git", "github.com/acme/calendar", "", "calendar"},
		{"gitlab.example.com/group/sub/repo.git/tiles/calendar@main", "gitlab.example.com/group/sub/repo.git/tiles/calendar", "main", "calendar"},
		{"gitlab.example.com/group/sub/repo", "gitlab.example.com/group/sub/repo", "", "repo"},
		{"https://gitlab.example.com/group/sub/repo@calendar-v*", "gitlab.example.com/group/sub/repo", "calendar-*", "repo"},
		{"https://github.com/acme/tiles", "github.com/acme/tiles", "", "tiles"},
		{"https://github.com/acme/tiles.git@latest", "github.com/acme/tiles", "latest", "tiles"},
		{"github.com/acme/tiles@v*", "github.com/acme/tiles", "*", "tiles"},
		{"https://github.com/acme/tiles/tree/main/calendar", "github.com/acme/tiles/calendar", "main", "calendar"},
		{"https://github.com/acme/tiles/blob/v2/apps/calendar/xbin.json", "github.com/acme/tiles/apps/calendar", "v2", "calendar"},
		{"https://gitlab.com/group/repo/-/tree/main/tiles/calendar", "gitlab.com/group/repo//tiles/calendar", "main", "calendar"},
		{"https://codeberg.org/acme/tiles/src/branch/main/calendar", "codeberg.org/acme/tiles/calendar", "main", "calendar"},
		{"https://github.com/acme/tiles/commit/8c1d2aa", "github.com/acme/tiles", "8c1d2aa", "tiles"},
		{"https://example.com/x/repo.git//tiles/calendar", "example.com/x/repo.git/tiles/calendar", "", "calendar"},
		{"ssh://git@example.com/acme/repo.git@3f2a1c9", "ssh://git@example.com/acme/repo.git", "3f2a1c9", "repo"},
		{"git@github.com:acme/repo.git", "git@github.com:acme/repo.git", "", "repo"},
		{"git@github.com:acme/repo.git//cal@v1", "git@github.com:acme/repo.git//cal", "v1", "cal"},
		{"http://git.lan/acme/repo", "http://git.lan/acme/repo", "", "repo"},
	} {
		got, err := parseImportSource(c.in)
		if err != nil || got.Spec != c.spec || got.Ref != c.ref || importSourceBase(got.Spec) != c.base {
			t.Errorf("%q: %+v %v (base %q)", c.in, got, err, importSourceBase(got.Spec))
		}
	}
	for _, in := range []string{"", "/srv/repo", "./repo", "../repo", "~/repo", "file:///srv/repo", "ext::sh", "fd::3", "-uhoh",
		"https://ann:hunter2@github.com/a/b", "github.com/acme", "github.com/acme/repo/../x", "https://example.com/x/repo.git//.git",
		"ftp://example.com/a/b", "acme/repo", "https://example.com/a/b?x=1", "github.com/a/b\x00", "https://github.com/a/b/tree/main/c@v1",
		"example.com/a/b/c/d/e/f/g", "hunter2secret/acme/repo", "github.com/a/b@refs/heads/x"} {
		got, err := parseImportSource(in)
		if err == nil {
			t.Errorf("%q read as %+v", in, got)
			continue
		}
		if msg := err.Error(); strings.Contains(msg, "hunter2") || len(in) > 3 && strings.Contains(msg, in) || strings.Contains(msg, `""`) {
			t.Errorf("%q: the refusal repeats the text: %s", in, msg)
		}
	}
	for ref, want := range map[string]string{"": "<nil>", "*": "own", "latest": "tags:", "calendar-*": "tags:calendar-", "8c1d2aa": "pin:8c1d2aa", "v1.2.0": "pin:v1.2.0",
		"1.2": "pin:1.2", "calendar-v1.2.0": "pin:calendar-v1.2.0", "tiles/cal/v2": "pin:tiles/cal/v2", "main": "branch:main", "feature-x": "branch:feature-x", "release-1": "branch:release-1"} {
		f, own := followOf(ref)
		got := "<nil>"
		switch {
		case own:
			got = "own"
		case f != nil:
			got = f.Kind + ":" + f.Name
		}
		if got != want {
			t.Errorf("@%s follows %s, want %s", ref, got, want)
		}
	}
}
