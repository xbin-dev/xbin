package gitsrc

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/gitsrc/gittest"
)

func TestResolveForms(t *testing.T) {
	t.Parallel()
	r, srv := newRemote(t, gittest.Options{})
	tr := newTileRepo(t, srv, "acme/tiles")
	fx := tr.Commit(t, map[string]string{"cal2/xbin.json": "{}\n"}, gittest.On("feature/x"), gittest.Parents(tr.c2))
	tr.Tag(t, "feature", tr.c1) // "feature" is a tag, "feature/x" a branch: the longer one wins
	tr.Branch(t, "both", tr.c3)
	tr.Tag(t, "both", tr.c1)

	cases := []struct {
		text, ref  string
		spec, fold string
		follow     Follow
		commit     string
		tag        string
	}{
		{text: tr.URL, spec: tr.URL, follow: Follow{Kind: FollowTags}, commit: tr.c2, tag: "v1.1.0"}, // releases first
		{text: tr.URL + "@main", spec: tr.URL, follow: branch("main"), commit: tr.c3},
		{text: tr.URL + "//tiles/cal@v1.0.0", spec: tr.URL + "//tiles/cal", fold: "tiles/cal",
			follow: Follow{Kind: FollowPin, Name: "v1.0.0"}, commit: tr.c1, tag: "v1.0.0"},
		{text: tr.URL + "@latest", spec: tr.URL, follow: Follow{Kind: FollowTags}, commit: tr.c2, tag: "v1.1.0"},
		{text: tr.URL, ref: "feature/x", spec: tr.URL, follow: branch("feature/x"), commit: fx},
		{text: tr.URL + "@both", spec: tr.URL, follow: branch("both"), commit: tr.c3},
		{text: tr.URL + "@" + tr.c2[:9], spec: tr.URL, follow: Follow{Kind: FollowPin, Name: tr.c2}, commit: tr.c2, tag: "v1.1.0"},
		{text: tr.URL + "@" + strings.ToUpper(tr.c1), spec: tr.URL, follow: Follow{Kind: FollowPin, Name: tr.c1}, commit: tr.c1, tag: "v1.0.0"},
		// a GitLab browser address on any host: the slashed branch, matched longest first
		{text: srv.URL + "/acme/tiles/-/tree/feature/x/cal2", spec: srv.URL + "/acme/tiles//cal2", fold: "cal2",
			follow: branch("feature/x"), commit: fx},
		{text: srv.URL + "/acme/tiles/-/blob/main/tiles/cal/xbin.json", spec: srv.URL + "/acme/tiles//tiles/cal", fold: "tiles/cal",
			follow: branch("main"), commit: tr.c3},
		{text: srv.URL + "/acme/tiles/-/tree/" + tr.c1 + "/tiles", spec: srv.URL + "/acme/tiles//tiles", fold: "tiles",
			follow: Follow{Kind: FollowPin, Name: tr.c1}, commit: tr.c1, tag: "v1.0.0"},
	}
	for _, tc := range cases {
		t.Run(tc.text+" "+tc.ref, func(t *testing.T) {
			res, err := r.Resolve(ctx(t), tc.text, tc.ref)
			if err != nil {
				t.Fatal(err)
			}
			if res.Source.Spec != tc.spec || res.Source.Folder != tc.fold || res.Source.Follow != tc.follow {
				t.Errorf("source %+v, want spec %s folder %q follow %+v", res.Source, tc.spec, tc.fold, tc.follow)
			}
			if res.Version.Commit != tc.commit || res.Version.Tag != tc.tag {
				t.Errorf("version %+v, want %s %q", res.Version, tc.commit, tc.tag)
			}
			if res.DefaultBranch != "main" || strings.Join(res.Tags, " ") != "v1.1.0 v1.0.0" {
				t.Errorf("default %q tags %v", res.DefaultBranch, res.Tags)
			}
		})
	}

	t.Run("a short commit no ref names", func(t *testing.T) {
		old := tr.Commit(t, map[string]string{"x": "1"})
		tr.Commit(t, map[string]string{"x": "2"})
		res, err := r.Resolve(ctx(t), tr.URL+"@"+old[:8], "")
		if err != nil {
			t.Fatal(err)
		}
		if res.Source.Follow != (Follow{Kind: FollowPin, Name: old}) || res.Version.Commit != old {
			t.Errorf("%+v", res)
		}
		if ents, _ := os.ReadDir(r.importsDir()); len(ents) != 1 { // .none alone: the look's stage is gone
			t.Errorf("left in .xbin/imports: %v", ents)
		}
	})

	t.Run("refusals", func(t *testing.T) {
		for _, tc := range []struct {
			text string
			kind error
			says string
		}{
			{tr.URL + "@nope", ErrNoRef, "has no branch or tag named \"nope\""},
			{tr.URL + "@" + strings.Repeat("e", 12), ErrNoRef, "doesn't publish commit eeeeeeeeeeee"},
			{srv.URL + "/acme/tiles/-/tree/nope/x", ErrNoRef, "has no branch or tag named \"nope\""},
			{srv.URL + "/acme/nothere.git", ErrUnreachable, "there is no repository there, or it is private"},
			{"file:///etc", ErrAddress, "file://"},
		} {
			_, err := r.Resolve(ctx(t), tc.text, "")
			if !errors.Is(err, tc.kind) || !strings.Contains(err.Error(), tc.says) {
				t.Errorf("%s: %v, want %v saying %q", tc.text, err, tc.kind, tc.says)
			}
		}
		empty := srv.Repo(t, "acme/empty")
		if _, err := r.Resolve(ctx(t), empty.URL, ""); !errors.Is(err, ErrNoRef) || !strings.Contains(err.Error(), "no commits yet") {
			t.Errorf("empty: %v", err)
		}
		if _, err := r.Resolve(ctx(t), tr.URL, "a..b"); !errors.Is(err, ErrAddress) {
			t.Errorf("bad ref param: %v", err)
		}
	})
}

// GitLab's nested groups: only the remote can tell where the repository
// ends, so the splits are probed, shortest first.
func TestResolveProbes(t *testing.T) {
	t.Parallel()
	r, srv := newRemote(t, gittest.Options{})
	repo := srv.Repo(t, "group/sub/repo")
	c := repo.Commit(t, map[string]string{"tiles/cal/xbin.json": "{}\n"})
	srv.ResetRequests()
	res, err := r.Resolve(ctx(t), srv.URL+"/group/sub/repo/tiles/cal", "")
	if err != nil {
		t.Fatal(err)
	}
	want := srv.URL + "/group/sub/repo"
	if res.Source.URL != want || res.Source.Folder != "tiles/cal" || res.Version.Commit != c || res.Source.Spec != want+"//tiles/cal" {
		t.Errorf("%+v", res)
	}
	// (one ls-remote: a GET of info/refs, then protocol v2's ls-refs)
	probes := func() (asked []string) {
		for _, q := range srv.Requests() {
			if strings.HasSuffix(q.Path, "/info/refs") {
				asked = append(asked, q.Path)
			}
		}
		return asked
	}
	if asked := probes(); len(asked) != 2 || asked[0] != "/group/sub/info/refs" || asked[1] != "/group/sub/repo/info/refs" {
		t.Errorf("probes: %v", asked)
	}
	// the canonical spec reads back without probing
	srv.ResetRequests()
	if again, err := r.Resolve(ctx(t), res.Source.Spec, ""); err != nil || again.Source != res.Source {
		t.Errorf("again: %+v %v", again, err)
	}
	if asked := probes(); len(asked) != 1 {
		t.Errorf("the spec was probed: %v", asked)
	}
	// nothing answers: every probe named, and the sentence says why
	_, err = r.Resolve(ctx(t), srv.URL+"/nobody/here/at/all", "")
	if !errors.Is(err, ErrUnreachable) || !strings.Contains(err.Error(), "No repository answered at") || !strings.Contains(err.Error(), "/nobody/here/at") {
		t.Errorf("%v", err)
	}
}

// The Go-style path means https://: against a TLS server.
func TestResolveGoStyle(t *testing.T) {
	t.Parallel()
	srv := gittest.NewTLSServer(t, gittest.Options{})
	r := New(t.TempDir())
	r.SSHDir = filepath.Join(t.TempDir(), "no-ssh")
	r.PrivateHosts = func() bool { return true }
	r.env = []string{"GIT_SSL_NO_VERIFY=true"}
	repo := srv.Repo(t, "acme/tiles")
	c := repo.Commit(t, map[string]string{"cal/xbin.json": "{}\n"})
	host := strings.TrimPrefix(srv.URL, "https://")
	res, err := r.Resolve(ctx(t), host+"/acme/tiles/cal@main", "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Source.URL != srv.URL+"/acme/tiles" || res.Source.Folder != "cal" || res.Source.Spec != host+"/acme/tiles//cal" ||
		res.Source.Follow != branch("main") || res.Version.Commit != c {
		t.Errorf("%+v", res)
	}
}

// ls-remote runs in an empty directory of xbind's, and git looks no
// further up: a workspace root that is itself a repository lends it no
// configuration (an insteadOf here would send it elsewhere).
func TestLsRemoteIgnoresTheWorkspaceRepository(t *testing.T) {
	t.Parallel()
	r, srv := newRemote(t, gittest.Options{})
	tr := newTileRepo(t, srv, "acme/tiles")
	cmd := exec.Command("git", "init", "-q", r.Root)
	cmd.Env = gittest.Env()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	cfg := "[url \"http://127.0.0.1:1/\"]\n\tinsteadOf = " + srv.URL + "/\n[core]\n\tsshCommand = false\n"
	if err := os.WriteFile(filepath.Join(r.Root, ".git", "config"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := r.Resolve(ctx(t), tr.URL+"@main", "")
	if err != nil || res.Version.Commit != tr.c3 {
		t.Fatalf("%+v %v", res, err)
	}
	st := stage(t, r, "0123456789abcdef0123456789abcdef")
	if _, err := r.Fetch(ctx(t), st, res.Source, tr.c3); err != nil {
		t.Fatal(err)
	}
}

func TestHeads(t *testing.T) {
	t.Parallel()
	r, srv := newRemote(t, gittest.Options{})
	tr := newTileRepo(t, srv, "acme/tiles")
	tr.Tag(t, "tiles/cal/v0.9.0", tr.c1) // a folder's own tags: used for that folder alone
	tr.Tag(t, "tiles/cal/v0.10.0", tr.c3)

	h, err := r.Heads(ctx(t), src(tr.URL, "", branch("main")))
	if err != nil || len(h.Versions) != 1 || h.Versions[0].Commit != tr.c3 {
		t.Errorf("branch: %+v %v", h, err)
	}
	h, err = r.Heads(ctx(t), src(tr.URL, "", Follow{Kind: FollowTags}))
	if err != nil || len(h.Versions) != 2 || h.Versions[0] != (Version{Commit: tr.c2, Tag: "v1.1.0"}) || h.Versions[1] != (Version{Commit: tr.c1, Tag: "v1.0.0"}) {
		t.Errorf("tags: %+v %v", h, err)
	}
	h, err = r.Heads(ctx(t), src(tr.URL, "tiles/cal", Follow{Kind: FollowTags, Name: "tiles/cal/"}))
	if err != nil || len(h.Versions) != 2 || h.Versions[0].Tag != "tiles/cal/v0.10.0" || h.Versions[0].Commit != tr.c3 {
		t.Errorf("folder tags: %+v %v", h, err)
	}
	h, err = r.Heads(ctx(t), src(tr.URL, "", Follow{Kind: FollowPin, Name: "v1.0.0"}))
	if err != nil || len(h.Versions) != 1 || h.Versions[0].Commit != tr.c1 || strings.Join(h.NewerTags, " ") != "v1.1.0" {
		t.Errorf("pin: %+v %v", h, err)
	}
	h, err = r.Heads(ctx(t), src(tr.URL, "", Follow{Kind: FollowPin, Name: tr.c1}))
	if err != nil || h.Versions[0].Tag != "v1.0.0" || strings.Join(h.NewerTags, " ") != "v1.1.0" {
		t.Errorf("pin on a commit: %+v %v", h, err)
	}

	// a tag that moved: the check sees where it is now
	tr.Tag(t, "v1.1.0", tr.c3)
	h, _ = r.Heads(ctx(t), src(tr.URL, "", Follow{Kind: FollowTags}))
	if h.Versions[0].Commit != tr.c3 {
		t.Errorf("moved tag: %+v", h)
	}
	// gone
	for _, f := range []Follow{branch("gone"), {Kind: FollowPin, Name: "v9"}} {
		if _, err := r.Heads(ctx(t), src(tr.URL, "", f)); !errors.Is(err, ErrNoRef) {
			t.Errorf("%+v: %v", f, err)
		}
	}
	// a source no Parse would make never reaches git
	for _, s := range []Source{
		src("file:///etc", "", branch("main")),
		src(tr.URL+"@v1", "", branch("main")),
		src(tr.URL, "../x", branch("main")),
		src(tr.URL, "", branch("-x")),
		src(tr.URL, "", Follow{Kind: "mirror"}),
		src(tr.URL, "", Follow{Kind: FollowTags, Name: "v*"}),
	} {
		if _, err := r.Heads(ctx(t), s); !errors.Is(err, ErrAddress) {
			t.Errorf("%+v: %v", s, err)
		}
	}
}

// A repository with more tags than ls-remote's bound is refused with a
// sentence, never read cut short.
func TestHugeTagList(t *testing.T) {
	t.Parallel()
	r, srv := newRemote(t, gittest.Options{})
	tr := newTileRepo(t, srv, "acme/tiles")
	var refs strings.Builder
	for i := range 400 {
		refs.WriteString("create refs/tags/v0.0." + strconv.Itoa(i) + " " + tr.c1 + "\n")
	}
	tr.Git(t, []byte(refs.String()), "update-ref", "--stdin")
	tr.Git(t, nil, "update-server-info")
	r.lsRemoteMax = 8 << 10
	_, err := r.Resolve(ctx(t), tr.URL, "")
	if !errors.Is(err, ErrUnreachable) || !errors.Is(err, confine.ErrOutputCap) || !strings.Contains(err.Error(), "more branches and tags than xbind reads (over 8 KiB") {
		t.Errorf("%v", err)
	}
	r.lsRemoteMax = 0
	res, err := r.Resolve(ctx(t), tr.URL, "")
	if err != nil || len(res.Tags) != maxTags || res.Tags[0] != "v1.1.0" {
		t.Errorf("%d tags %v", len(res.Tags), err)
	}
}
