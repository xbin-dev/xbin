package gitsrc

import (
	"errors"
	"strings"
	"testing"
)

// sameRepo: two addresses of one repository — the same, or a known host's
// with and without "www." and ".git".
func sameRepo(a, b string) bool {
	norm := func(u string) string {
		u = strings.TrimSuffix(strings.Replace(u, "://www.", "://", 1), ".git")
		return u
	}
	if a == b {
		return true
	}
	for h := range knownHosts {
		if strings.Contains(a, h) {
			return norm(a) == norm(b)
		}
	}
	return false
}

// split is a wanted Split, "url | folder | spec".
func wantSplit(s string) Split {
	f := strings.Split(s, " | ")
	return Split{URL: f[0], Folder: f[1], Spec: f[2]}
}

func TestParseAccepts(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in, ref, tree string
		splits        []string
	}{
		{in: "github.com/acme/tiles", splits: []string{"https://github.com/acme/tiles |  | github.com/acme/tiles"}},
		{in: "github.com/acme/tiles/calendar", splits: []string{"https://github.com/acme/tiles | calendar | github.com/acme/tiles/calendar"}},
		{in: "github.com/acme/calendar@v1.2.0", ref: "v1.2.0", splits: []string{"https://github.com/acme/calendar |  | github.com/acme/calendar"}},
		{in: "gitlab.example.com/group/sub/repo.git/tiles/calendar@main", ref: "main",
			splits: []string{"https://gitlab.example.com/group/sub/repo.git | tiles/calendar | gitlab.example.com/group/sub/repo.git/tiles/calendar"}},
		{in: "  github.com/acme/tiles \t", splits: []string{"https://github.com/acme/tiles |  | github.com/acme/tiles"}},
		{in: "https://github.com/acme/tiles", splits: []string{"https://github.com/acme/tiles |  | github.com/acme/tiles"}},
		{in: "https://github.com/acme/tiles.git", splits: []string{"https://github.com/acme/tiles.git |  | github.com/acme/tiles"}},
		{in: "https://github.com/acme/tiles.git/calendar", splits: []string{"https://github.com/acme/tiles.git | calendar | github.com/acme/tiles/calendar"}},
		{in: "https://example.com/x/repo.git//tiles/calendar",
			splits: []string{"https://example.com/x/repo.git | tiles/calendar | example.com/x/repo.git/tiles/calendar"}},
		{in: "https://example.com/x/repo//tiles/calendar",
			splits: []string{"https://example.com/x/repo | tiles/calendar | example.com/x/repo//tiles/calendar"}},
		{in: "http://example.com/x/repo.git//tiles@dev", ref: "dev",
			splits: []string{"http://example.com/x/repo.git | tiles | http://example.com/x/repo.git//tiles"}},
		{in: "ssh://git@example.com/x/repo.git", splits: []string{"ssh://git@example.com/x/repo.git |  | ssh://git@example.com/x/repo.git"}},
		{in: "ssh://git@example.com:2200/x/repo.git//cal@v1", ref: "v1",
			splits: []string{"ssh://git@example.com:2200/x/repo.git | cal | ssh://git@example.com:2200/x/repo.git//cal"}},
		{in: "git://example.com/x/repo.git", splits: []string{"git://example.com/x/repo.git |  | git://example.com/x/repo.git"}},
		{in: "git@github.com:acme/tiles.git", splits: []string{"git@github.com:acme/tiles.git |  | git@github.com:acme/tiles.git"}},
		{in: "git@github.com:acme/tiles.git//calendar@v2", ref: "v2",
			splits: []string{"git@github.com:acme/tiles.git | calendar | git@github.com:acme/tiles.git//calendar"}},
		{in: "git@github.com:acme/tiles/calendar", splits: []string{"git@github.com:acme/tiles | calendar | git@github.com:acme/tiles//calendar"}},
		{in: "git@example.com:/srv/git/repo.git", splits: []string{"git@example.com:/srv/git/repo.git |  | git@example.com:/srv/git/repo.git"}},
		{in: "git@[::1]:x/repo.git", splits: []string{"git@[::1]:x/repo.git |  | git@[::1]:x/repo.git"}},
		{in: "https://github.com/acme/tiles/tree/main/calendar", tree: "main/calendar", splits: []string{"https://github.com/acme/tiles |  | github.com/acme/tiles"}},
		{in: "https://github.com/acme/tiles/tree/feature/x/calendar", tree: "feature/x/calendar", splits: []string{"https://github.com/acme/tiles |  | github.com/acme/tiles"}},
		{in: "https://github.com/acme/tiles/blob/main/calendar/xbin.json", tree: "main/calendar", splits: []string{"https://github.com/acme/tiles |  | github.com/acme/tiles"}},
		{in: "https://github.com/acme/tiles/blob/main/xbin.json", tree: "main", splits: []string{"https://github.com/acme/tiles |  | github.com/acme/tiles"}},
		{in: "https://github.com/acme/tiles/tree/v1.2.0", tree: "v1.2.0", splits: []string{"https://github.com/acme/tiles |  | github.com/acme/tiles"}},
		{in: "https://github.com/acme/tiles.git/tree/main/x", tree: "main/x", splits: []string{"https://github.com/acme/tiles |  | github.com/acme/tiles"}},
		{in: "https://github.com/acme/tiles/commit/0123456789ABCDEF0123456789abcdef01234567", ref: "0123456789abcdef0123456789abcdef01234567",
			splits: []string{"https://github.com/acme/tiles |  | github.com/acme/tiles"}},
		{in: "https://gitlab.com/group/repo/-/tree/main/tiles/calendar", tree: "main/tiles/calendar",
			splits: []string{"https://gitlab.com/group/repo |  | gitlab.com/group/repo"}},
		{in: "https://gitlab.com/group/sub/repo/-/blob/main/tiles/calendar/xbin.json?ref_type=heads", tree: "main/tiles/calendar",
			splits: []string{"https://gitlab.com/group/sub/repo |  | gitlab.com/group/sub/repo"}},
		{in: "https://git.example.org/a/b/c/-/tree/dev", tree: "dev", splits: []string{"https://git.example.org/a/b/c |  | git.example.org/a/b/c"}},
		{in: "https://www.github.com/acme/tiles", splits: []string{"https://www.github.com/acme/tiles |  | github.com/acme/tiles"}},
		{in: "github.com/acme/tiles/tree/main/calendar", tree: "main/calendar", splits: []string{"https://github.com/acme/tiles |  | github.com/acme/tiles"}},
		{in: "https://github.com/acme/tiles/tree/main/my%20tile", tree: "main/my tile", splits: []string{"https://github.com/acme/tiles |  | github.com/acme/tiles"}},
		{in: "https://github.com/acme/tiles#readme", splits: []string{"https://github.com/acme/tiles |  | github.com/acme/tiles"}},
		{in: "https://codeberg.org/acme/tiles/src/branch/main/calendar", tree: "main/calendar",
			splits: []string{"https://codeberg.org/acme/tiles |  | codeberg.org/acme/tiles"}},
		{in: "https://bitbucket.org/acme/tiles/src/main/calendar", tree: "main/calendar",
			splits: []string{"https://bitbucket.org/acme/tiles |  | bitbucket.org/acme/tiles"}},
		{in: "gitlab.example.com/group/sub/repo/tiles/calendar", splits: []string{
			"https://gitlab.example.com/group/sub | repo/tiles/calendar | gitlab.example.com/group/sub//repo/tiles/calendar",
			"https://gitlab.example.com/group/sub/repo | tiles/calendar | gitlab.example.com/group/sub/repo//tiles/calendar",
			"https://gitlab.example.com/group/sub/repo/tiles | calendar | gitlab.example.com/group/sub/repo/tiles//calendar",
			"https://gitlab.example.com/group/sub/repo/tiles/calendar |  | gitlab.example.com/group/sub/repo/tiles/calendar",
		}},
		{in: "gitlab.example.com/a/b/c/d/e/f/g", splits: []string{
			"https://gitlab.example.com/a/b | c/d/e/f/g | gitlab.example.com/a/b//c/d/e/f/g",
			"https://gitlab.example.com/a/b/c | d/e/f/g | gitlab.example.com/a/b/c//d/e/f/g",
			"https://gitlab.example.com/a/b/c/d | e/f/g | gitlab.example.com/a/b/c/d//e/f/g",
			"https://gitlab.example.com/a/b/c/d/e | f/g | gitlab.example.com/a/b/c/d/e//f/g",
		}},
		{in: "gitlab.example.com/a/b", splits: []string{"https://gitlab.example.com/a/b |  | gitlab.example.com/a/b"}},
		{in: "git.example.com/repo", splits: []string{"https://git.example.com/repo |  | git.example.com/repo"}},
		{in: "localhost:8080/acme/tiles", splits: []string{"https://localhost:8080/acme/tiles |  | localhost:8080/acme/tiles"}},
		{in: "127.0.0.1:38211/acme/tiles.git//cal", splits: []string{"https://127.0.0.1:38211/acme/tiles.git | cal | 127.0.0.1:38211/acme/tiles.git/cal"}},
		{in: "github.com/acme/tiles@latest", ref: "latest", splits: []string{"https://github.com/acme/tiles |  | github.com/acme/tiles"}},
		{in: "github.com/acme/tiles@0123abc", ref: "0123abc", splits: []string{"https://github.com/acme/tiles |  | github.com/acme/tiles"}},
		{in: "github.com/acme/tiles/packages/@acme/ui", splits: []string{"https://github.com/acme/tiles | packages/@acme/ui | github.com/acme/tiles/packages/@acme/ui"}},
		{in: "github.com/acme/tiles/x@feature/y", ref: "feature/y", splits: []string{"https://github.com/acme/tiles | x | github.com/acme/tiles/x"}},
		{in: "HTTPS://GitHub.com/acme/tiles", splits: []string{"https://github.com/acme/tiles |  | github.com/acme/tiles"}},
		{in: "github.com/acme/tiles/calendar/", splits: []string{"https://github.com/acme/tiles | calendar | github.com/acme/tiles/calendar"}},
		{in: "ssh://[::1]:2200/x/repo.git", splits: []string{"ssh://[::1]:2200/x/repo.git |  | ssh://[::1]:2200/x/repo.git"}},
		{in: "https://example.com/repo.git", splits: []string{"https://example.com/repo.git |  | example.com/repo.git"}},
		{in: "https://example.com/repo.git/tiles", splits: []string{"https://example.com/repo.git | tiles | example.com/repo.git/tiles"}},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			c, err := Parse(tc.in)
			if err != nil {
				t.Fatalf("refused: %v", err)
			}
			if c.Ref != tc.ref || c.TreePath != tc.tree {
				t.Errorf("ref %q tree %q, want %q %q", c.Ref, c.TreePath, tc.ref, tc.tree)
			}
			if len(c.Splits) != len(tc.splits) {
				t.Fatalf("%d splits %+v, want %d", len(c.Splits), c.Splits, len(tc.splits))
			}
			for i, w := range tc.splits {
				want, got := wantSplit(w), c.Splits[i]
				if got.URL != want.URL || got.Folder != want.Folder || got.Spec != want.Spec {
					t.Errorf("split %d = %s | %s | %s\n          want %s", i, got.URL, got.Folder, got.Spec, w)
				}
				// the canonical spec reads back as this split: the same
				// repository (a known host's by either name) and folder
				back, err := Parse(got.Spec)
				if err != nil {
					t.Errorf("spec %q refused: %v", got.Spec, err)
					continue
				}
				found := false
				for _, b := range back.Splits {
					found = found || sameRepo(b.URL, got.URL) && b.Folder == got.Folder && b.Spec == got.Spec
				}
				if !found || len(back.Splits) > 1 && got.Folder != "" {
					t.Errorf("spec %q reads back as %+v", got.Spec, back.Splits)
				}
			}
		})
	}
}

func TestParseRefuses(t *testing.T) {
	t.Parallel()
	cases := []struct{ in, says string }{
		{"", "Type a repository"},
		{"   ", "Type a repository"},
		{"-oProxyCommand=evil", "can't start with \"-\""},
		{"--upload-pack=touch", "can't start with \"-\""},
		{"-@host:x", "can't start with \"-\""},
		{"ext::sh", "ext:: addresses run a command"},
		{"EXT::sh", "ext:: addresses run a command"},
		{"fd::17", "fd:: addresses"},
		{"foo::https://example.com/x.git", "remote helper"},
		{"file:///etc/passwd", "file:// addresses"},
		{"FILE:///etc", "file:// addresses"},
		{"ftp://example.com/x.git", "not ftp://"},
		{"rsync://example.com/x", "not rsync://"},
		{"git+ssh://example.com/x", "not git+ssh://"},
		{"/home/user/repo", "path on this machine"},
		{"./repo", "path on this machine"},
		{"../repo", "path on this machine"},
		{"~/repo", "path on this machine"},
		{"C:\\repo", "path on this machine"},
		{"\\\\server\\share", "path on this machine"},
		{"https://user:secret@github.com/acme/tiles", "holds a credential"},
		{"https://ghp_0123456789@github.com/acme/tiles", "holds a credential"},
		{"http://user@example.com/x.git", "holds a credential"},
		{"ssh://git:pw@example.com/x.git", "holds a credential"},
		{"git:pw@example.com:x.git", "holds a credential"},
		{"token@github.com/acme/tiles", "credential or an ssh user"},
		{"user:pass@github.com/acme/tiles", "credential or an ssh user"},
		{"github.com/acme/tiles/../etc", "can't hold \"..\""},
		{"github.com/acme/tiles/x/..", "can't hold \"..\""},
		{"github.com/acme/tiles/./x", "can't hold \".\""},
		{"github.com/acme/tiles/%2e%2e/etc", "encoded"},
		{"github.com/acme/tiles/%2E%2E/etc", "encoded"},
		{"github.com/acme/tiles/a%2fb", "encoded"},
		{"https://github.com/acme/tiles/tree/main/%2e%2e/x", "can't hold \"..\""},
		{"https://github.com/acme/tiles/tree/main/a%2Fb", "encoded character"},
		{"https://github.com/acme/tiles/tree/main/a%00b", "encoded character"},
		{"github.com/acme/tiles/.git/config", "\".git\""},
		{"github.com/acme/tiles/x/.GIT", "\".git\""},
		{"github.com/acme/tiles/x/.git.", "\".git\""},
		{"https://example.com/x/repo.git//a/git~1/b", "\".git\""},
		{"https://example.com/x/repo.git///etc", "empty part"},
		{"https://example.com/x/repo.git//a//b", "empty part"},
		{"git@github.com:acme/tiles.git/../../x", "can't hold \"..\""},
		{"github.com/acme/tiles\nevil", "control character"},
		{"github.com/acme/ti\x00les", "control character"},
		{"github.com/acme/tiles\u202e", "invisible"},
		{"github.com/acme/ti les", "space"},
		{"github.com/acme/\xff", "UTF-8"},
		{"github.com/" + strings.Repeat("a", 3000), "longer than 2048"},
		{"github.com/acme/tiles/" + strings.Repeat("a/", 70) + "b", "deep"},
		{"acme/tiles", "doesn't name a host"},
		{"github.com", "no repository"},
		{"https://github.com/", "no repository"},
		{"github.com/acme", "github.com/owner/repo"},
		{"github.com:acme/tiles", "not an address git can reach"},
		{"github.com/acme/tiles@a..b", "not a branch, tag or commit"},
		{"github.com/acme/tiles@HEAD", "Leave out @HEAD"},
		{"github.com/acme/tiles@refs/heads/main", "not its refs/ path"},
		{"github.com/acme/tiles@-x", "not a branch, tag or commit"},
		{"github.com/acme/tiles@x.lock", "not a branch, tag or commit"},
		{"github.com/acme/tiles@x~1", "not a branch, tag or commit"},
		{"github.com/acme/tiles@x:y", "not a branch, tag or commit"},
		{"github.com/acme/tiles@" + strings.Repeat("b", 300), "longer than 255"},
		{"https://example.com/x/repo?x=1", "query or a fragment"},
		{"https://github.com/acme/tiles/tree/main/x@v1", "names its branch itself"},
		{"https://gitlab.com/group/repo/-/merge_requests/3", "a page of the repository"},
		{"https://github.com/acme/tiles/tree/", "ends before the branch"},
		{"https://github.com/acme/tiles/commit/nothex", "not a commit id"},
		{"https://-evil.example.com/x/y.git", "not a host name"},
		{"https://evil_.example.com/x/y.git", "not a host name"},
		{"ssh://-oProxyCommand=x/y", "not a host name"},
		{"git@-oProxyCommand=x:y", "not a host name"},
		{"ssh://-u@example.com/x.git", "not a user name"},
		{"https://example.com/x/%2e%2e/y.git", "encoded"},
		{"https://example.com/x/../y.git", "\"..\""},
		{"https://example.com/-x/y.git", "can't start with \"-\""},
		{"ssh://git@example.com:99999/x.git", "not a port"},
		{"https://example.com:/x.git", "not a host name"},
		{"https://example.com/.git", "\".git\" alone"},
	}
	for _, tc := range cases {
		name := tc.in
		if len(name) > 60 {
			name = name[:60]
		}
		t.Run(name, func(t *testing.T) {
			c, err := Parse(tc.in)
			if err == nil {
				t.Fatalf("accepted: %+v", c)
			}
			if !errors.Is(err, ErrAddress) {
				t.Errorf("not ErrAddress: %v", err)
			}
			if !strings.Contains(err.Error(), tc.says) {
				t.Errorf("said %q, want it to hold %q", err, tc.says)
			}
			if strings.ContainsAny(err.Error(), "\x00\n") {
				t.Errorf("the sentence holds a control character: %q", err)
			}
		})
	}
	if n := 0; true {
		n = len(cases)
		if n < 60 {
			t.Errorf("only %d refusals", n)
		}
	}
}

// A Source read back from a record: what Parse would have made passes,
// nothing else reaches git.
func TestCheckSource(t *testing.T) {
	ok := []string{"https://github.com/acme/tiles", "https://github.com/acme/tiles.git", "https://example.com/a/b/c/d/e/f/g",
		"http://127.0.0.1:8080/acme/tiles", "ssh://git@example.com:2200/x.git", "git@github.com:acme/tiles.git", "git@example.com:/srv/r.git",
		"git://example.com/x"}
	for _, u := range ok {
		if err := checkSource(Source{URL: u, Spec: u, Follow: branch("main")}); err != nil {
			t.Errorf("%s: %v", u, err)
		}
	}
	bad := []string{"", "file:///etc", "/etc", "https://github.com/acme/tiles@v1", "https://github.com/acme/tiles//cal",
		"https://u:p@github.com/a/b", "ext::sh", "-x", "https://github.com/acme/tiles/", "https://github.com/acme/tiles\n"}
	for _, u := range bad {
		if err := checkSource(Source{URL: u, Spec: u, Follow: branch("main")}); !errors.Is(err, ErrAddress) {
			t.Errorf("%q: %v", u, err)
		}
	}
	for _, s := range []Source{
		{URL: ok[0], Spec: ok[0], Folder: "/x", Follow: branch("main")},
		{URL: ok[0], Spec: ok[0], Folder: "x/", Follow: branch("main")},
		{URL: ok[0], Spec: "a\nb", Follow: branch("main")},
		{URL: ok[0], Spec: ok[0], Follow: Follow{Kind: FollowPin}},
		{URL: ok[0], Spec: ok[0], Follow: Follow{Kind: FollowBranch, Name: "a b"}},
	} {
		if err := checkSource(s); !errors.Is(err, ErrAddress) {
			t.Errorf("%+v: %v", s, err)
		}
	}
	rf := parseRefs(strings.Join([]string{
		strings.Repeat("a", 40) + "\trefs/heads/main",
		strings.Repeat("b", 40) + "\trefs/heads/a:refs/heads/evil",
		strings.Repeat("c", 40) + "\trefs/tags/--upload-pack=x",
		strings.Repeat("d", 40) + "\trefs/changes/01/1/1",
		"zzzz\trefs/heads/bad-id",
		"ref: refs/heads/-x\tHEAD",
	}, "\n"))
	if len(rf.ids) != 1 || rf.ids["refs/heads/main"] == "" || rf.head != "" {
		t.Errorf("%+v", rf)
	}
}

func TestCheckRefAndVersions(t *testing.T) {
	for _, ok := range []string{"main", "feature/x", "v1.2.3", "release-1.0", "0123abc", "latest", "a.b"} {
		if err := checkRef(ok); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "a..b", "-a", "/a", "a/", "a//b", "a.lock", "a/.b", "a@{1}", "@", "a b", "a^", "a\\b", "a.", "HEAD", "refs/heads/x"} {
		if err := checkRef(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	ids := map[string]string{}
	id := func(n int) string { return strings.Repeat(string(rune('a'+n)), 40) }
	for i, tag := range []string{"v1.0.0", "v1.10.0", "v1.9.0", "v2", "1.5", "v1.2.3-rc1", "release", "cal/v3.0.0", "cal/v0.1", "other/v9"} {
		ids["refs/tags/"+tag] = id(i)
	}
	ids["refs/heads/v4.0.0"] = id(20)
	var got []string
	for _, v := range versionTags(ids, "") {
		got = append(got, v.Tag)
	}
	if strings.Join(got, " ") != "v2 v1.10.0 v1.9.0 1.5 v1.0.0" {
		t.Errorf("repository tags: %v", got)
	}
	got = nil
	for _, v := range versionTags(ids, "cal") {
		got = append(got, v.Tag)
	}
	if strings.Join(got, " ") != "cal/v3.0.0 cal/v0.1" {
		t.Errorf("folder tags: %v", got)
	}
	got = nil
	for _, v := range versionTags(ids, "nothere") {
		got = append(got, v.Tag)
	}
	if len(got) != 5 {
		t.Errorf("a folder with no tags of its own uses the repository's: %v", got)
	}
	if n := newerTags(versionTags(ids, ""), "v1.9.0"); strings.Join(n, " ") != "v2 v1.10.0" {
		t.Errorf("newer than v1.9.0: %v", n)
	}
}

func TestCommitFacts(t *testing.T) {
	raw := []byte("tree 4b825dc642cb6eb9a060e54bf8d69288fbee4904\nauthor A <a@b> 1700000000 +0100\ncommitter C <c@d> 1733400000 -0230\n\n" +
		"  Fix\tthe \x1b[31mthing\u202e  \nbody\n")
	when, zone, subject := commitFacts(raw)
	if when != 1733400000 || zone != "-0230" || subject != "Fix the  [31mthing" {
		t.Errorf("%d %q %q", when, zone, subject)
	}
	long := strings.Repeat("é", 150)
	if s := cleanSubject(long); len(s) > maxSubject || !strings.HasPrefix(long, s) {
		t.Errorf("cut %d bytes: %q", len(s), s)
	}
	if w, z, _ := commitFacts([]byte("committer x <y> nope +zz\n\nmsg")); w != -1 || z != "+0000" {
		t.Errorf("a bad date read as %d %s", w, z)
	}
}
