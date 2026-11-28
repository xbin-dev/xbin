package checkpoint

import (
	"os"
	"path/filepath"
	"testing"
)

// S2 : a parent tile's writer swaps a directory on a nested
// tile's path for a link to another tile; the nested tile's branch must not
// be read from the other tile's .git.
func TestWorkTreeBranchNotThroughSwappedPath(t *testing.T) {
	root := t.TempDir()
	for rel, body := range map[string]string{
		"apps/p/a/n/.git/HEAD":                       "ref: refs/heads/mine\n",
		"apps/q/n/.git/HEAD":                         "ref: refs/heads/secret-plan-for-q\n",
		"apps/q/n/.git/refs/heads/secret-plan-for-q": "0123456789abcdef0123456789abcdef01234567\n",
	} {
		p := filepath.Join(root, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Rename(filepath.Join(root, "apps/p/a"), filepath.Join(root, "apps/p/a.real")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../q", filepath.Join(root, "apps/p/a")); err != nil {
		t.Fatal(err)
	}
	wt := filepath.Join(root, "apps/p/a/n")
	if b := WorkTreeBranch(wt, "apps/p/a/n"); b == "secret-plan-for-q" {
		t.Fatalf("the nested tile's branch was read from another tile: %q", b)
	}
	if BranchExists(wt, "apps/p/a/n", "secret-plan-for-q") {
		t.Fatal("BranchExists answered from another tile's repository")
	}
}

// The same tile, no link on its path: its own branch is read.
func TestWorkTreeBranchOwnRepository(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "apps", "p", "a", "n", ".git", "HEAD")
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte("ref: refs/heads/mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if b := WorkTreeBranch(filepath.Join(root, "apps/p/a/n"), "apps/p/a/n"); b != "mine" {
		t.Fatalf("own branch: %q", b)
	}
	if b := WorkTreeBranch(filepath.Join(root, "apps/p/a/n"), "apps/other"); b != "" {
		t.Fatalf("a work tree that isn't the tile's directory: %q", b)
	}
}
