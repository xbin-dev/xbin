package gitsrc

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/gitsrc/gittest"
)

func TestPublishes(t *testing.T) {
	t.Parallel()
	for _, mode := range []struct {
		name string
		opt  gittest.Options
	}{
		{"filters", gittest.Options{}},
		{"no filter", gittest.Options{NoFilter: true}},
		{"no commit by id", gittest.Options{NoByID: true}},
		{"dumb", gittest.Options{Dumb: true}},
	} {
		t.Run(mode.name, func(t *testing.T) {
			t.Parallel()
			r, srv := newRemote(t, mode.opt)
			repo := srv.Repo(t, "acme/p")
			var cs []string
			for i := range 10 {
				cs = append(cs, repo.Commit(t, map[string]string{"tile/f": strconv.Itoa(i)}))
			}
			s := src(repo.URL, "tile", branch("main"))
			st := stage(t, r, key1)
			yes := func(c string, want bool) {
				t.Helper()
				got, err := r.Publishes(ctx(t), st, s, c)
				if err != nil || got != want {
					t.Errorf("%s: %v %v, want %v", c[:7], got, err, want)
				}
			}
			srv.ResetRequests()
			yes(cs[9], true) // the head: one ls-remote, nothing fetched
			for _, q := range srv.Requests() {
				if strings.HasSuffix(q.Path, "upload-pack") && strings.Contains(string(q.Body), "deepen") {
					t.Errorf("the head was fetched: %s", q.Body)
				}
			}
			yes(cs[6], true) // 3 back
			r.publishDepth = 5
			yes(cs[4], true)  // 5 back: the bound
			yes(cs[3], false) // 6 back
			r.publishDepth = 0

			// a version fetched, then retracted by a force-push
			if _, err := r.Fetch(ctx(t), st, s, cs[7]); err != nil {
				t.Fatal(err)
			}
			repo.ForcePush(t, "main", cs[5])
			c10 := repo.Commit(t, map[string]string{"tile/f": "rewritten"})
			yes(cs[7], false)
			yes(cs[5], true)
			yes(c10, true)
			if _, err := inStage(t, st, nil, "rev-parse", "--verify", refPublishes); err == nil {
				t.Error("Publishes left its ref")
			}
			// what Publishes fetched (commits without trees, where the host
			// filters) doesn't stop a later fetch of one of them
			f, err := r.Fetch(ctx(t), st, s, cs[4])
			if err != nil || f.Tree != repo.Tree(t, cs[4], "tile") || complete(t, st) != f.Tree {
				t.Errorf("fetch after Publishes: %+v %v", f, err)
			}

			// version tags: a tag that moved no longer publishes what it named
			repo.Tag(t, "v1", cs[2])
			repo.Tag(t, "v2", cs[4])
			tags := src(repo.URL, "tile", Follow{Kind: FollowTags})
			for c, want := range map[string]bool{cs[4]: true, cs[2]: true, cs[3]: false} {
				if got, err := r.Publishes(ctx(t), st, tags, c); err != nil || got != want {
					t.Errorf("tags %s: %v %v", c[:7], got, err)
				}
			}
			repo.Tag(t, "v2", cs[6])
			if got, _ := r.Publishes(ctx(t), st, tags, cs[4]); got {
				t.Error("a moved tag still publishes its old commit")
			}
			pin := src(repo.URL, "tile", Follow{Kind: FollowPin, Name: "v1"})
			if got, err := r.Publishes(ctx(t), st, pin, cs[2]); !got || err != nil {
				t.Errorf("pin: %v %v", got, err)
			}
			if got, _ := r.Publishes(ctx(t), st, src(repo.URL, "tile", Follow{Kind: FollowPin, Name: cs[1]}), cs[1]); !got {
				t.Error("a pin on a commit")
			}
			repo.DeleteRef(t, "refs/tags/v1")
			if _, err := r.Publishes(ctx(t), st, pin, cs[2]); !errors.Is(err, ErrNoRef) {
				t.Errorf("gone tag: %v", err)
			}
			if _, err := r.Publishes(ctx(t), st, src(repo.URL, "tile", branch("gone")), cs[2]); !errors.Is(err, ErrNoRef) {
				t.Errorf("gone branch: %v", err)
			}
		})
	}
}

// A history shorter than the first look is all there is: no second fetch.
func TestPublishesShortHistory(t *testing.T) {
	t.Parallel()
	r, srv := newRemote(t, gittest.Options{})
	repo := srv.Repo(t, "acme/p")
	a := repo.Commit(t, map[string]string{"f": "a"})
	repo.Commit(t, map[string]string{"f": "b"})
	other := srv.Repo(t, "acme/q").Commit(t, map[string]string{"f": "elsewhere"})
	st := stage(t, r, key1)
	s := src(repo.URL, "", branch("main"))
	if ok, err := r.Publishes(ctx(t), st, s, a); !ok || err != nil {
		t.Errorf("%v %v", ok, err)
	}
	srv.ResetRequests()
	if ok, err := r.Publishes(ctx(t), st, s, other); ok || err != nil {
		t.Errorf("%v %v", ok, err)
	}
	fetches := 0
	for _, q := range srv.Requests() {
		if strings.Contains(string(q.Body), "command=fetch") {
			fetches++
		}
	}
	if fetches != 1 {
		t.Errorf("%d fetches for a history of two commits", fetches)
	}
}
