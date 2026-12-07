package broker

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/gitsrc"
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

// covers D291 — what an import line shows is what the route is sent and
// dials: for hostile sources, the line is written from the same parsed
// value the call carries (the canonical spec and an explicit follow, never
// the agent's text), so the host the line names first, in full, is the
// host gitsrc reads from the call — an ssh user never passes for a host —
// the folder it shows is the folder, and what it says it follows is the
// ref the route resolves with. A source that still holds an '@' after the
// reading (a second ref, a user inside the path) is blocked.
func TestImportLineShowsWhatTheRouteDials(t *testing.T) {
	w, _, routes := importWorld(t)
	alice := principalFor(t, w.b.Users, "alice")
	long := "github.com/acme/" + strings.Repeat("a", 60) + "/" + strings.Repeat("b", 60) + "/calendar"
	for _, c := range []struct {
		source  string
		blocked bool
		host    string // the host the line names first, and the route dials
		user    string // the ssh user the line names ("" none)
		folder  string // the folder (single split)
		follows string // the line's words for it
	}{
		{source: "github.com/acme/trusted@3f2a1c9b3f2a1c9b3f2a1c9b3f2a1c9b3f2a1c9b@", blocked: true},
		{source: "github.com/acme/x@evil@", blocked: true},
		{source: "github.com/acme/x@@evil", blocked: true},
		{source: "github.com/acme/x@main:evil", blocked: true},
		{source: "git@github.com:acme/repo.git//tiles/../x", blocked: true},
		{source: "https://ann:hunter2@github.com/acme/x", blocked: true},
		{source: "github.com@evil.example:acme/x", host: "evil.example", user: "github.com", follows: "version tags, or its default branch"},
		{source: "git@example.com:/srv/git/tiles.git//cal", host: "example.com", user: "git", folder: "cal", follows: "version tags, or its default branch"},
		{source: "ssh://github.com@evil.example/acme/x.git//cal", host: "evil.example", user: "github.com", folder: "cal", follows: "version tags, or its default branch"},
		{source: "https://github.com.evil.example/acme/x", host: "github.com.evil.example", follows: "version tags, or its default branch"},
		{source: "https://github.com/acme/x#@evil.example", host: "github.com", follows: "branch evil.example"},
		{source: "github.com/acme/tiles/calendar@3f2a1c9b3f2a1c9b3f2a1c9b3f2a1c9b3f2a1c9b", host: "github.com", folder: "calendar", follows: "pinned to commit 3f2a1c9"},
		{source: "github.com/acme/tiles/calendar@v1.2.0", host: "github.com", folder: "calendar", follows: "pinned to v1.2.0"},
		{source: "github.com/acme/tiles/tree/release/calendar", host: "github.com", folder: "calendar", follows: "branch release"},
		{source: "github.com/acme/mono/tiles/crm@crm-v*", host: "github.com", folder: "tiles/crm", follows: "version tags like crm-v1.2.3"},
		{source: "github.com/acme/tiles@v*", host: "github.com", follows: "version tags like v1.2.3"},
		{source: "https://evil.example/x/y/z/w", host: "evil.example", follows: "version tags, or its default branch"},
		{source: "http://127.0.0.1:8080/acme/tiles.git/calendar", host: "127.0.0.1:8080", folder: "calendar", follows: "version tags, or its default branch"},
		{source: long, host: "github.com", folder: strings.Repeat("b", 60) + "/calendar", follows: "version tags, or its default branch"},
	} {
		pv, err := w.b.PreviewPlanned(alice, delegation.ChangeOp{Kind: ChangeTileImport, Args: mustJSON(map[string]string{"source": c.source, "name": "apps/hostile"})}, nil)
		if err != nil {
			t.Errorf("%s: %v", c.source, err)
			continue
		}
		if c.blocked {
			if pv.Blocked == "" || pv.Line != "Import a tile from a source xbin refuses" || len(pv.Call.Body) != 0 || strings.Contains(pv.Blocked, "hunter2") {
				t.Errorf("%s: not blocked: %q %q %s", c.source, pv.Line, pv.Blocked, pv.Call.Body)
			}
			continue
		}
		var body struct {
			Source string         `json:"source"`
			Follow *gitsrc.Follow `json:"follow"`
		}
		if err := json.Unmarshal(pv.Call.Body, &body); err != nil || pv.Blocked != "" {
			t.Errorf("%s: %s %q", c.source, pv.Call.Body, pv.Blocked)
			continue
		}
		// what the route reads of the call: gitsrc's reading of the source, the follow as its ref
		cand, err := gitsrc.Parse(body.Source)
		if err != nil {
			t.Errorf("%s: the route can't read what it is sent (%s): %v", c.source, body.Source, err)
			continue
		}
		ref, _ := followRef(body.Follow)
		if ref == "" {
			ref = cand.Ref
		}
		from := strings.TrimPrefix(pv.Line, "Import the tile apps/hostile from ")
		if from == pv.Line || !strings.HasPrefix(from, c.host+"/") && !(c.user != "" && strings.HasPrefix(from, c.host+":")) {
			t.Errorf("%s: the line doesn't name %s first: %q", c.source, c.host, pv.Line)
		}
		if !strings.Contains(pv.Line, "— it ") || !strings.Contains(strings.SplitN(pv.Line, "— it ", 2)[1], c.follows) {
			t.Errorf("%s: the line says it follows %q, want %q", c.source, pv.Line, c.follows)
		}
		if strings.Contains(from, "@") || c.user != "" && !strings.Contains(from, "as user "+c.user+")") {
			t.Errorf("%s: the user: %q", c.source, from)
		}
		if strings.HasPrefix(c.source, "git@example.com:/") && !strings.HasPrefix(from, "example.com:/srv/git/tiles.git//cal ") {
			t.Errorf("%s: an absolute path read as a relative one: %q", c.source, from)
		}
		for _, sp := range cand.Splits {
			host, user := urlHostUser(sp.URL)
			if host != c.host || user != c.user {
				t.Errorf("%s: the route dials %s as %q (%s), the line says %s as %q", c.source, host, user, sp.URL, c.host, c.user)
			}
		}
		if len(cand.Splits) == 1 && cand.TreePath == "" && cand.Splits[0].Folder != c.folder {
			t.Errorf("%s: the route's folder %q, want %q", c.source, cand.Splits[0].Folder, c.folder)
		}
		if c.folder != "" && !strings.Contains(strings.SplitN(from, " — ", 2)[0], c.folder) {
			t.Errorf("%s: the line doesn't show the folder %s: %q", c.source, c.folder, from)
		}
		effects := strings.Join(pv.Effects, "|")
		if len(cand.Splits) > 1 && !strings.Contains(effects, "where the repository ends in "+c.host+"/") && !strings.Contains(effects, "xbin asks "+c.host+" where the repository of "+c.host+"/") {
			t.Errorf("%s: a probed source's line doesn't say the host tells where the repository ends: %v", c.source, pv.Effects)
		}
		// a host asked as go get asks it may hand the repository elsewhere:
		// the line says so (the review of 2026-12-07)
		if cand.Discovers() != strings.Contains(effects, c.host+" may hand it to another address, and then nothing is made") {
			t.Errorf("%s: asked %v, the line says %v", c.source, cand.Discovers(), pv.Effects)
		}
		f, own := followOf(ref)
		if got := followWords(f, own); !strings.Contains(got, c.follows) {
			t.Errorf("%s: the route resolves with %q (%s), the line said %q", c.source, ref, got, c.follows)
		}
		if strings.Contains(c.follows, "pinned") && (len(pv.Notes) != 1 || pv.Notes[0] != "CODE: it runs that repository's code" || len(pv.Warnings) != 0) {
			t.Errorf("%s: a pin's note: %v (warnings %v)", c.source, pv.Notes, pv.Warnings)
		}
	}
	if n := len(routes.taken()); n != 0 {
		t.Fatalf("describing the lines called the routes %d times", n)
	}
}

// urlHostUser is the host and the ssh user of an address gitsrc gives git.
func urlHostUser(u string) (host, user string) {
	if _, rest, ok := strings.Cut(u, "://"); ok {
		host, _, _ = strings.Cut(rest, "/")
	} else {
		host, _, _ = strings.Cut(u, ":")
	}
	if at := strings.LastIndex(host, "@"); at >= 0 {
		user, host = host[:at], host[at+1:]
	}
	if _, _, scp := strings.Cut(u, "://"); !scp {
		// git@host:path: the port, if any, isn't in an scp address
		host, _, _ = strings.Cut(host, ":")
	}
	return host, user
}
