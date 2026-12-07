package gitsrc

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/cgroup"
	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/gitsrc/gittest"
)

// noise is n random bytes as hex text: content no pack compresses much.
func noise(t *testing.T, n int) string {
	t.Helper()
	b := make([]byte, n/2)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(b)
}

// stageLeft lists what is in the workspace's .xbin/imports besides the
// directory ls-remote runs in.
func stageLeft(t *testing.T, r *Remote) []string {
	t.Helper()
	ents, _ := os.ReadDir(r.importsDir())
	var out []string
	for _, e := range ents {
		if e.Name() != ".none" {
			out = append(out, e.Name())
		}
	}
	return out
}

// bigRepo is a tile whose folder holds about 2 MiB that doesn't compress.
func bigRepo(t *testing.T, srv *gittest.Server) (*gittest.Repo, string) {
	t.Helper()
	repo := srv.Repo(t, "acme/big")
	files := map[string]string{"tile/xbin.json": "{}\n"}
	for i := range 8 {
		files["tile/data/"+string(rune('a'+i))+".bin"] = noise(t, 256<<10)
	}
	return repo, repo.Commit(t, files)
}

// covers D293 — a fetch that is cut off leaves nothing (the hostile-remote
// review's finding 1, its probe p2): the remote sends part of a pack and
// then holds the connection; the fetch's time runs out and git is killed
// mid-receive, which leaves the pack it was writing (objects/pack/tmp_pack_*)
// and its lock files. Nothing of it stays: the stage is gone, and so is
// every other operation's that fails — and the next fetch, from a remote
// that answers, works.
func TestFetchCutOffLeavesNothing(t *testing.T) {
	t.Parallel()
	r, srv := newRemote(t, gittest.Options{})
	repo, c := bigRepo(t, srv)
	s := src(repo.URL, "tile", branch("main"))
	st := stage(t, r, key1)

	srv.Set(gittest.Options{StallAfter: 300 << 10})
	short, cancel := context.WithTimeout(ctx(t), 3*time.Second)
	defer cancel()
	began := time.Now()
	_, err := r.Fetch(short, st, s, c)
	if err == nil {
		t.Fatal("a fetch from a remote that stopped sending went through")
	}
	if took := time.Since(began); took > 20*time.Second {
		t.Errorf("the cut-off fetch took %v", took)
	}
	if left := stageLeft(t, r); len(left) != 0 {
		t.Fatalf("the cut-off fetch (%v) left %v", err, left)
	}

	// the same for a history Publishes asks for
	old := repo.Commit(t, map[string]string{"tile/note": "1"})
	repo.Commit(t, map[string]string{"tile/note": "2"})
	short2, cancel2 := context.WithTimeout(ctx(t), 3*time.Second)
	defer cancel2()
	srv.Set(gittest.Options{StallAfter: 64})
	if ok, err := r.Publishes(short2, st, s, old); ok || err == nil {
		t.Errorf("Publishes from a remote that stopped sending: %v %v", ok, err)
	}
	if left := stageLeft(t, r); len(left) != 0 {
		t.Errorf("the cut-off Publishes left %v", left)
	}

	// a remote that answers again: the stage is made anew
	srv.Set(gittest.Options{})
	f, err := r.Fetch(ctx(t), st, s, c)
	if err != nil || f.Tree != repo.Tree(t, c, "tile") || complete(t, st) != f.Tree {
		t.Fatalf("the fetch after: %+v %v", f, err)
	}
}

// What git leaves when it is killed while it receives is removed by the
// next holder of the stage too (xbind itself killed mid-fetch).
func TestStageLeftoversOfADeadHolder(t *testing.T) {
	t.Parallel()
	r, srv := newRemote(t, gittest.Options{})
	tr := newTileRepo(t, srv, "acme/tiles")
	s := src(tr.URL, "tiles/cal", branch("main"))
	st := stage(t, r, key1)
	if _, err := r.Fetch(ctx(t), st, s, tr.c2); err != nil {
		t.Fatal(err)
	}
	pack := filepath.Join(st.Dir, "objects", "pack")
	for _, rel := range []string{"objects/pack/tmp_pack_Abc123", "objects/pack/tmp_idx_Abc123", "shallow.lock", busyName} {
		if err := os.WriteFile(filepath.Join(st.Dir, filepath.FromSlash(rel)), []byte("half"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(st.Dir, "objects", "incoming-xyz", "pack"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Fetch(ctx(t), st, s, tr.c3); err != nil {
		t.Fatal(err)
	}
	ents, _ := os.ReadDir(pack)
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), "tmp_") {
			t.Errorf("a dead holder's %s is still in the stage", e.Name())
		}
	}
	for _, rel := range []string{"shallow.lock", "objects/incoming-xyz"} {
		if _, err := os.Lstat(filepath.Join(st.Dir, filepath.FromSlash(rel))); err == nil {
			t.Errorf("a dead holder's %s is still in the stage", rel)
		}
	}
}

// covers D293 — one fetch brings no more than a tile may be: the stage is
// measured while the fetch runs, and a remote that sends more is cut off
// there, long before its time is up, with a sentence that says so; nothing
// is kept. The same when the whole of it arrived between two measurements.
func TestFetchBudget(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		stall int64
		every time.Duration
	}{
		{"cut off while it is received", 1 << 20, 10 * time.Millisecond},
		{"found when it has arrived", 0, time.Hour},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r, srv := newRemote(t, gittest.Options{StallAfter: tc.stall})
			r.MaxBytes, r.watchEvery = 256<<10, tc.every
			repo, c := bigRepo(t, srv)
			s := src(repo.URL, "tile", branch("main"))
			st := stage(t, r, key1)
			began := time.Now()
			_, err := r.Fetch(ctx(t), st, s, c)
			if !errors.Is(err, ErrTooLarge) || !errors.Is(err, ErrUnreachable) ||
				!strings.Contains(err.Error(), "is larger than a tile may be (256 KiB)") || !strings.Contains(err.Error(), repo.URL) {
				t.Fatalf("a fetch past its budget: %v", err)
			}
			if took := time.Since(began); took > 30*time.Second {
				t.Errorf("it took %v to notice", took)
			}
			if left := stageLeft(t, r); len(left) != 0 {
				t.Errorf("the fetch past its budget left %v", left)
			}
			// within the budget: fetched, and what the stage keeps counts for
			// the next operation only as what that one adds
			srv.Set(gittest.Options{})
			r.MaxBytes = 8 << 20
			if _, err := r.Fetch(ctx(t), st, s, c); err != nil {
				t.Fatal(err)
			}
			c2 := repo.Commit(t, map[string]string{"tile/note": "a small change"})
			r.MaxBytes = 3 << 20 // more than the stage holds, less than twice it: a small version fits
			if _, err := r.Fetch(ctx(t), st, s, c2); err != nil {
				t.Errorf("a small version after a large one: %v", err)
			}
			// a stage that outgrew the budget is emptied before it is used:
			// the version then comes whole, and is more than the budget
			r.MaxBytes = 1 << 20
			c3 := repo.Commit(t, map[string]string{"tile/note": "another"})
			if _, err := r.Fetch(ctx(t), st, s, c3); !errors.Is(err, ErrTooLarge) {
				t.Errorf("a version larger than the budget, into a stage that outgrew it: %v", err)
			}
			if left := stageLeft(t, r); len(left) != 0 {
				t.Errorf("it left %v", left)
			}
		})
	}
}

// covers D293 — the remote's words don't choose the expensive way. The
// deepened fetch downloads a branch's history with every file in it; it is
// for a host that hands out no commit by its id, and for nothing else: a
// fetch that fails with any other words ends there.
func TestFetchFallbackIsNotTheRemotesChoice(t *testing.T) {
	t.Parallel()
	for text, deepens := range map[string]bool{
		"internal server error, try the long way":                           false,
		"upload-pack: not our ref 0000000000000000000000000000000000000000": true,
	} {
		r, srv := newRemote(t, gittest.Options{})
		tr := newTileRepo(t, srv, "acme/tiles")
		srv.Set(gittest.Options{FetchError: text})
		srv.ResetRequests()
		_, err := r.Fetch(ctx(t), stage(t, r, key1), src(tr.URL, "tiles/cal", branch("main")), tr.c2)
		if err == nil {
			t.Fatalf("%q: the fetch went through", text)
		}
		deepened := false
		for _, q := range srv.Requests() {
			// (whole packet lines: "deepen 1" is followed by the next line's length)
			deepened = deepened || strings.Contains(string(q.Body), "000ddeepen 16") || strings.Contains(string(q.Body), "000fdeepen 1001")
		}
		if deepened != deepens {
			t.Errorf("after %q the branch's history was asked for: %v, want %v (%v)", text, deepened, deepens, err)
		}
		if left := stageLeft(t, r); len(left) != 0 {
			t.Errorf("after %q the failed fetch left %v", text, left)
		}
	}
}

// fakeLeaves is a cgroup manager that records what it is asked.
type fakeLeaves struct {
	mu      sync.Mutex
	made    []cgroup.Limits
	names   []string
	killed  []string
	removed []string
	oom     bool
	dir     string
}

func (f *fakeLeaves) Enabled() bool { return true }
func (f *fakeLeaves) Prepare(name string, l cgroup.Limits) (*os.File, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.made, f.names = append(f.made, l), append(f.names, name)
	d, err := os.Open(f.dir)
	return d, name, err
}
func (f *fakeLeaves) OOMKills(string) int64 {
	if f.oom {
		return 1
	}
	return 0
}
func (f *fakeLeaves) Kill(name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.killed = append(f.killed, name)
	return nil
}
func (f *fakeLeaves) Remove(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removed = append(f.removed, name)
}

// covers D293 — every run that talks to a remote gets a cgroup leaf of its
// own, with a memory ceiling and a process cap, started into it and removed
// after; a run that only reads a stage gets none. A run the kernel ended
// for its memory says so.
func TestNetworkRunsAreCapped(t *testing.T) {
	t.Parallel()
	r, srv := newRemote(t, gittest.Options{})
	tr := newTileRepo(t, srv, "acme/tiles")
	leaves := &fakeLeaves{dir: t.TempDir()}
	r.Cgroup = leaves
	var netRuns, capped, localCapped int
	var mu sync.Mutex
	r.run = func(ctx context.Context, c confine.Cmd) (confine.Result, error) {
		mu.Lock()
		switch {
		case c.Net == confine.NetNone && c.Cgroup != nil:
			localCapped++
		case c.Net != confine.NetNone:
			netRuns++
			if c.Cgroup != nil {
				capped++
			}
		}
		mu.Unlock()
		return confine.Run(ctx, c)
	}
	if _, err := r.Fetch(ctx(t), stage(t, r, key1), src(tr.URL, "tiles/cal", branch("main")), tr.c2); err != nil {
		t.Fatal(err)
	}
	if netRuns == 0 || capped != netRuns || localCapped != 0 {
		t.Errorf("%d runs talked to the remote, %d of them in a leaf; %d local runs in one", netRuns, capped, localCapped)
	}
	leaves.mu.Lock()
	made, killed, removed := len(leaves.made), len(leaves.killed), len(leaves.removed)
	for _, l := range leaves.made {
		if l.MemMax != netMemMax || l.PidsMax != netPidsMax || !l.NoSwap {
			t.Errorf("a leaf's limits: %+v", l)
		}
	}
	leaves.mu.Unlock()
	if made != netRuns || killed != made || removed != made {
		t.Errorf("%d leaves made for %d runs, %d killed, %d removed", made, netRuns, killed, removed)
	}

	// a run that died at its memory cap: the sentence says so
	leaves.oom = true
	r.run = func(ctx context.Context, c confine.Cmd) (confine.Result, error) {
		if c.Net != confine.NetNone {
			return confine.Result{}, &confine.ExitError{Code: 137}
		}
		return confine.Run(ctx, c)
	}
	_, err := r.Fetch(ctx(t), stage(t, r, strings.Repeat("b", 32)), src(tr.URL, "tiles/cal", branch("main")), tr.c3)
	if !errors.Is(err, ErrTooLarge) || !strings.Contains(err.Error(), "more memory than a fetch gets (2 GiB)") {
		t.Errorf("a fetch that ran out of memory: %v", err)
	}
}
