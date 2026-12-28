package gitsrc

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/gitsrc/gittest"
)

// crashes has r's tool runs watched: what it answers is what git said of
// every run in which a process of it died of a signal.
func crashes(r *Remote) func() []string {
	var mu sync.Mutex
	var said []string
	r.run = func(ctx context.Context, c confine.Cmd) (confine.Result, error) {
		res, err := confine.Run(ctx, c)
		if s := string(res.Stderr); strings.Contains(s, "BUG: ") || strings.Contains(s, "died of signal") {
			mu.Lock()
			said = append(said, s)
			mu.Unlock()
		}
		return res, err
	}
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return said
	}
}

// The look into a branch's history (Publishes) after a fetch of everything
// (a tile that is the repository's root; a host that hands out no commit by
// its id) crashes no git, and gets the commits alone. A pack fetched without
// a filter wasn't marked as the promisor's, and git's index-pack then had
// `git pack-objects` pack again what the history links to in it, which
// aborts (promised.go): the history came once more with every file, and
// where the host's core dump handler was slow the fetch stood still until
// its time was up ("didn't answer in time").
func TestHistoryAfterAWholeFetch(t *testing.T) {
	t.Parallel()
	for _, mode := range []struct {
		name string
		opt  gittest.Options
	}{
		{"a large host", gittest.Options{}},
		{"no commit by id", gittest.Options{NoByID: true}},
	} {
		t.Run(mode.name, func(t *testing.T) {
			t.Parallel()
			r, srv := newRemote(t, mode.opt)
			crashed := crashes(r)
			repo := srv.Repo(t, "acme/p")
			var cs []string
			commit := func(n int) {
				for range n {
					cs = append(cs, repo.Commit(t, map[string]string{"f": strconv.Itoa(len(cs))}))
				}
			}
			commit(6)
			s := src(repo.URL, "", branch("main")) // the repository's root: fetched whole
			st := stage(t, r, key1)
			if _, err := r.Fetch(ctx(t), st, s, cs[5]); err != nil {
				t.Fatal(said(err))
			}
			commit(4)
			for _, tc := range []struct {
				commit string
				depth  int
				want   bool
			}{{cs[5], 0, true}, {cs[5], 5, true}, {cs[5], 3, false}, {cs[7], 3, true}} {
				r.publishDepth = tc.depth
				srv.ResetRequests()
				got, err := r.Publishes(ctx(t), st, s, tc.commit)
				if err != nil || got != tc.want {
					t.Errorf("Publishes %s, %d deep: %v %s, want %v", tc.commit[:7], tc.depth, got, said(err), tc.want)
				}
				for _, q := range srv.Requests() {
					if strings.Contains(string(q.Body), "deepen ") && !strings.Contains(string(q.Body), "filter tree:0") {
						t.Errorf("the history of %s, %d deep, was fetched with its files", tc.commit[:7], tc.depth)
					}
				}
			}
			for _, w := range crashed() {
				t.Errorf("a git crashed: %s", w)
			}
		})
	}
}

// A stage a release before kept (packs of whole fetches, not marked) is
// marked before anything is fetched into it; what is no pack is left alone.
func TestPromised(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	pack := filepath.Join(dir, "objects", "pack")
	if err := os.MkdirAll(pack, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"pack-a.pack": "P", "pack-a.idx": "I", "pack-b.pack": "P", "pack-b.promisor": "said\n", "tmp_pack_x": "half"} {
		if err := os.WriteFile(filepath.Join(pack, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := promised(dir); err != nil {
			t.Fatal(err)
		}
	}
	ents, _ := os.ReadDir(pack)
	var names []string
	for _, e := range ents {
		names = append(names, e.Name())
	}
	if got, want := strings.Join(names, " "), "pack-a.idx pack-a.pack pack-a.promisor pack-b.pack pack-b.promisor tmp_pack_x"; got != want {
		t.Errorf("objects/pack: %s, want %s", got, want)
	}
	if b, _ := os.ReadFile(filepath.Join(pack, "pack-b.promisor")); string(b) != "said\n" {
		t.Errorf("git's own mark was written over: %q", b)
	}
	if err := promised(filepath.Join(dir, "none")); err != nil {
		t.Errorf("a stage without packs: %v", err)
	}

	// a link out of the stage where its packs are: nothing is made there
	out, bad := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(out, "pack-c.pack"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(bad, "objects"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(out, filepath.Join(bad, "objects", "pack")); err != nil {
		t.Fatal(err)
	}
	if err := promised(bad); err == nil {
		t.Error("a stage whose packs are a link out of it was followed")
	}
	if ents, _ := os.ReadDir(out); len(ents) != 1 {
		t.Errorf("made outside the stage: %v", ents)
	}
}
