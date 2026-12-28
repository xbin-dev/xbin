package gitsrc

import (
	"errors"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/gitsrc/gittest"
)

// pinRepo is a repository whose host hands out any commit by its id (as the
// large hosts do: a fork's commit, a pull request's head), with commits that
// stand differently to what it publishes.
type pinRepo struct {
	*gittest.Repo
	old, anc, head string // main: an old commit, a later ancestor, the head
	tagged         string // a tag's commit, on no branch
	sideTip, side  string // a branch that isn't the default: its tip, and a commit behind it
	pull, hidden   string // refs/pull/1/head alone; refs/changes/01/1/1 alone
}

func newPinRepo(t *testing.T, srv *gittest.Server) pinRepo {
	t.Helper()
	r := srv.Repo(t, "acme/pins")
	p := pinRepo{Repo: r}
	p.old = r.Commit(t, map[string]string{"xbin.json": "{}\n", "index.html": "old\n"})
	r.Commit(t, map[string]string{"index.html": "2\n"})
	p.anc = r.Commit(t, map[string]string{"index.html": "3\n"})
	r.Commit(t, map[string]string{"index.html": "4\n"})
	p.head = r.Commit(t, map[string]string{"index.html": "head\n"})
	p.side = r.Commit(t, map[string]string{"index.html": "side 1\n"}, gittest.On("side"), gittest.Parents(p.anc))
	p.sideTip = r.Commit(t, map[string]string{"index.html": "side 2\n"}, gittest.On("side"))
	p.tagged = r.Commit(t, map[string]string{"index.html": "tagged\n"}, gittest.On("tmp-tag"), gittest.Parents(p.anc))
	r.Tag(t, "rc1", p.tagged)
	r.DeleteRef(t, "refs/heads/tmp-tag")
	p.pull = r.Commit(t, map[string]string{"index.html": "<h1>from a fork</h1>\n"}, gittest.On("tmp-pull"), gittest.Parents(p.head))
	r.Git(t, nil, "update-ref", "refs/pull/1/head", p.pull)
	r.DeleteRef(t, "refs/heads/tmp-pull")
	p.hidden = r.Commit(t, map[string]string{"index.html": "a review\n"}, gittest.On("tmp-hidden"), gittest.Parents(p.head))
	r.Git(t, nil, "update-ref", "refs/changes/01/1/1", p.hidden)
	r.DeleteRef(t, "refs/heads/tmp-hidden")
	return p
}

func pin(name string) Follow { return Follow{Kind: FollowPin, Name: name} }

// A commit named by its id is a version of the repository only when the
// repository publishes it: a branch or a tag names it, or it is among the
// default branch's last commits. A commit the host merely hands out — a pull
// request's head, a review ref's, a fork's — is refused wherever it is
// named: typed (Resolve, whole or abbreviated), as a recorded follow (Heads,
// Publishes), and at the fetch itself.
func TestPinCommitMustBePublished(t *testing.T) {
	t.Parallel()
	r, srv := newRemote(t, gittest.Options{})
	r.publishDepth = 3
	p := newPinRepo(t, srv)
	st := stage(t, r, key1)

	for _, tc := range []struct {
		name, commit string
		published    bool
	}{
		{"the default branch's head", p.head, true},
		{"an ancestor on the default branch", p.anc, true},
		{"a commit past the bound on the default branch", p.old, false},
		{"a tag's commit", p.tagged, true},
		{"another branch's tip", p.sideTip, true},
		{"a commit behind another branch's tip", p.side, false},
		{"a commit only refs/pull/1/head names", p.pull, false},
		{"a commit only a ref of another namespace names", p.hidden, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := src(p.URL, "", pin(tc.commit))
			refused := func(what string, err error) {
				t.Helper()
				if !errors.Is(err, ErrNoRef) {
					t.Errorf("%s: %s, want ErrNoRef", what, said(err))
					return
				}
				for _, want := range []string{tc.commit[:7], "Pin a tag", "main"} {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("%s says %q, missing %q", what, err, want)
					}
				}
			}
			for _, typed := range []string{tc.commit, tc.commit[:10]} {
				res, err := r.Resolve(ctx(t), p.URL+"@"+typed, "")
				switch {
				case tc.published && (err != nil || res.Source.Follow != pin(tc.commit) || res.Version.Commit != tc.commit):
					t.Errorf("Resolve @%s: %+v %v", typed, res, err)
				case !tc.published:
					refused("Resolve @"+typed, err)
				}
			}
			h, err := r.Heads(ctx(t), s)
			switch {
			case tc.published && (err != nil || len(h.Versions) != 1 || h.Versions[0].Commit != tc.commit):
				t.Errorf("Heads: %+v %v", h, err)
			case !tc.published:
				refused("Heads", err)
			}
			if ok, err := r.Publishes(ctx(t), st, s, tc.commit); err != nil || ok != tc.published {
				t.Errorf("Publishes: %v %v, want %v", ok, err, tc.published)
			}
			f, err := r.Fetch(ctx(t), st, s, tc.commit)
			switch {
			case tc.published && (err != nil || f.Commit != tc.commit):
				t.Errorf("Fetch: %+v %v", f, err)
			case !tc.published:
				refused("Fetch", err)
				if has(t, st, tc.commit+"^{tree}") {
					t.Error("the refused commit's tree is in the stage")
				}
			}
		})
	}

	t.Run("a pin fetches its own commit alone", func(t *testing.T) {
		if _, err := r.Fetch(ctx(t), st, src(p.URL, "", pin(p.head)), p.pull); !errors.Is(err, ErrNoRef) {
			t.Errorf("a pin on %s fetched %s: %v", p.head[:7], p.pull[:7], err)
		}
	})

	t.Run("a pinned commit a force-push took away", func(t *testing.T) {
		s := src(p.URL, "", pin(p.head))
		if ok, err := r.Publishes(ctx(t), st, s, p.head); !ok || err != nil {
			t.Fatalf("premise: %v %v", ok, err)
		}
		p.ForcePush(t, "main", p.anc)
		p.Commit(t, map[string]string{"index.html": "rewritten\n"})
		if ok, err := r.Publishes(ctx(t), st, s, p.head); ok || err != nil {
			t.Errorf("Publishes after the force-push: %v %v", ok, err)
		}
		if _, err := r.Heads(ctx(t), s); !errors.Is(err, ErrNoRef) || !strings.Contains(err.Error(), p.head[:7]) {
			t.Errorf("Heads after the force-push: %v", err)
		}
		if ok, err := r.Publishes(ctx(t), st, s, p.anc); ok || err != nil {
			t.Errorf("a pin publishes another commit: %v %v", ok, err)
		}
	})
}

// The same on a host that hands out no commit by its id (protocol v0): what
// it publishes is found the same way.
func TestPinCommitNoByID(t *testing.T) {
	t.Parallel()
	r, srv := newRemote(t, gittest.Options{NoByID: true})
	p := newPinRepo(t, srv)
	st := stage(t, r, key1)
	for commit, want := range map[string]bool{p.anc: true, p.tagged: true, p.pull: false} {
		res, err := r.Resolve(ctx(t), p.URL+"@"+commit, "")
		if want != (err == nil) || (want && res.Version.Commit != commit) {
			t.Errorf("Resolve @%s: %+v %v", commit[:7], res, err)
		}
		if ok, err := r.Publishes(ctx(t), st, src(p.URL, "", pin(commit)), commit); err != nil || ok != want {
			t.Errorf("Publishes %s: %v %v", commit[:7], ok, err)
		}
	}
}
