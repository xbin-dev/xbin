package broker

import "testing"

// covers D291 — the stand-in reading of a source (until gitsrc.Parse is
// wired, notes-E.md): spec §2.1's forms, read with no network, to their
// canonical spec and ref; what §2.1 refuses, refused.
func TestImportSourceStandIn(t *testing.T) {
	for _, c := range []struct{ in, spec, ref, base string }{
		{"github.com/acme/tiles/calendar", "github.com/acme/tiles/calendar", "", "calendar"},
		{" github.com/acme/calendar@v1.2.0 ", "github.com/acme/calendar", "v1.2.0", "calendar"},
		{"GitHub.com/acme/calendar.git", "github.com/acme/calendar", "", "calendar"},
		{"gitlab.example.com/group/sub/repo.git/tiles/calendar@main", "gitlab.example.com/group/sub/repo.git/tiles/calendar", "main", "calendar"},
		{"https://github.com/acme/tiles", "github.com/acme/tiles", "", "tiles"},
		{"https://github.com/acme/tiles.git@latest", "github.com/acme/tiles", "latest", "tiles"},
		{"https://github.com/acme/tiles/tree/main/calendar", "github.com/acme/tiles/calendar", "main", "calendar"},
		{"https://github.com/acme/tiles/blob/v2/apps/calendar/xbin.json", "github.com/acme/tiles/apps/calendar", "v2", "calendar"},
		{"https://gitlab.com/group/repo/-/tree/main/tiles/calendar", "gitlab.com/group/repo/tiles/calendar", "main", "calendar"},
		{"https://gitlab.com/group/sub/repo/-/blob/main/tiles/calendar/index.html", "gitlab.com/group/sub/repo/tiles/calendar", "main", "calendar"},
		{"https://codeberg.org/acme/tiles/src/branch/main/calendar", "codeberg.org/acme/tiles/calendar", "main", "calendar"},
		{"https://example.com/x/repo.git//tiles/calendar", "https://example.com/x/repo.git//tiles/calendar", "", "calendar"},
		{"ssh://git@example.com/acme/repo.git@3f2a1c9", "ssh://git@example.com/acme/repo.git", "3f2a1c9", "repo"},
		{"git@github.com:acme/repo.git", "git@github.com:acme/repo.git", "", "repo"},
		{"git@github.com:acme/repo.git//cal@v1", "git@github.com:acme/repo.git//cal", "v1", "cal"},
		{"http://git.lan/acme/repo", "http://git.lan/acme/repo", "", "repo"},
	} {
		got, err := standInImportSource(c.in)
		if err != nil || got.Spec != c.spec || got.Ref != c.ref || importSourceBase(got.Spec) != c.base {
			t.Errorf("%q: %+v %v (base %q)", c.in, got, err, importSourceBase(got.Spec))
		}
	}
	for _, in := range []string{"", "/srv/repo", "./repo", "../repo", "~/repo", "file:///srv/repo", "ext::sh", "fd::3", "-uhoh",
		"https://ann:secret@github.com/a/b", "github.com/acme", "github.com/acme/repo/../x", "https://example.com/x/repo.git//.git", "https://example.com/x/repo.git//",
		"github.com/a//b", "ftp://example.com/a/b", "acme/repo", "https://example.com/a/b?x=1", "github.com/a/b\x00", "https://github.com/a/b/tree/main/c@v1"} {
		if got, err := standInImportSource(in); err == nil {
			t.Errorf("%q read as %+v", in, got)
		}
	}
	for ref, want := range map[string]string{"": "<nil>", "latest": "tags:", "8c1d2aa": "pin:8c1d2aa", "v1.2.0": "pin:v1.2.0", "1.2": "pin:1.2", "main": "branch:main", "feature-x": "branch:feature-x"} {
		f := followOf(ref)
		got := "<nil>"
		if f != nil {
			got = f.Kind + ":" + f.Name
		}
		if got != want {
			t.Errorf("@%s follows %s, want %s", ref, got, want)
		}
	}
}
