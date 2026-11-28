//go:build linux && integration

// Run with: go test -tags=integration -run 'SwappedForALink' ./internal/checkpoint/
// Needs user namespaces and an unpacked rootfs with git (XBIN_TEST_ROOTFS, or
// the repo's .rootfs from `make rootfs`); skips otherwise.
package checkpoint

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// covers D257 (H3) — a capture, an estimate and a drift count read the
// tile's work tree bound from the workspace root, never through a link. A
// tile nested in another has every directory entry on its path owned by
// the outer tile's writers: they turn x, above the nested tile
// apps/p/x/data, into a link to the workspace root, and the nested tile's
// path names xbind's data/. Each run is refused, naming the path, and no
// checkpoint holds a file of data/. (Bound by its path, the capture
// checkpointed data/ — users.json with it — as the nested tile's code,
// which its pinned backend then ran with and its diff showed.)
func TestCaptureNestedTileSwappedForALink(t *testing.T) {
	needGit(t)
	confined(t)
	s := New(filepath.Join(t.TempDir(), "ws"))
	const nested = "apps/p/x/data"
	for f, body := range map[string]string{"data/users.json": "USERS-FILE-SECRET\n", "data/vault/dek": "VAULT-SECRET\n"} {
		p := filepath.Join(s.Root, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	src := tile(t, s, nested, map[string]string{"code.txt": "the nested tile's code\n"})
	ctx := context.Background()

	first := capture(t, s, src, true)
	if got := treeOf(t, s, nested, first.Hash); len(got) != 1 || got["code.txt"].body != "the nested tile's code\n" {
		t.Fatalf("the nested tile's first checkpoint: %v", got)
	}
	if n, err := s.Drift(ctx, src, first.Hash); err != nil || n != 0 {
		t.Fatalf("drift of an unchanged tree: %d %v", n, err)
	}

	// the outer tile's session: mv x x.real; ln -s <ws> x
	x := filepath.Join(s.Root, "apps", "p", "x")
	if err := os.Rename(x, x+".real"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(s.Root, x); err != nil {
		t.Fatal(err)
	}
	want := "bind sub " + x + ": a symlink is in the way"
	refused := func(what string, err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s was not refused with %q: %v", what, want, err)
		}
		if err != nil && (strings.Contains(err.Error(), "USERS-FILE-SECRET") || strings.Contains(err.Error(), "VAULT-SECRET")) {
			t.Errorf("%s: the refusal carries data/'s content: %v", what, err)
		}
	}
	s.Caps.Every = 0 // (no rate limit between this test's captures)
	res, err := s.Capture(ctx, CaptureRequest{Source: src, By: "user:ana"})
	refused("the capture", err)
	if err == nil {
		for path, e := range treeOf(t, s, nested, res.Hash) {
			if strings.Contains(e.body, "SECRET") {
				t.Errorf("the checkpoint holds %s of xbind's data/: %q", path, e.body)
			}
		}
	}
	_, err = s.Estimate(ctx, src)
	refused("the estimate", err)
	_, err = s.Drift(ctx, src, first.Hash)
	refused("the drift count", err)

	// every object the store holds is the tile's own
	if out := storeGit(t, s, nested, "log", "--all", "--format=%T"); strings.Count(strings.TrimSpace(out), "\n") > 4 {
		t.Logf("trees in the store:\n%s", out)
	}
	for _, tree := range strings.Fields(storeGit(t, s, nested, "log", "--all", "--format=%T")) {
		for path, e := range treeOf(t, s, nested, tree) {
			if strings.Contains(e.body, "SECRET") || path == "users.json" || strings.HasPrefix(path, "vault/") {
				t.Errorf("tree %s of the store holds %s", tree, path)
			}
		}
	}
	if ents, _ := os.ReadDir(filepath.Join(s.Root, "data")); len(ents) != 3 { // users.json, vault, checkpoints
		t.Errorf("xbind's data/ holds %v", ents)
	}
}
