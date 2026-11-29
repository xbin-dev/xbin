//go:build linux && integration

// Run with: go test -tags=integration -run '^TestBranchGit' ./internal/deployments/
// Needs user namespaces and an unpacked rootfs with git (XBIN_TEST_ROOTFS, or
// the repo's .rootfs from `make rootfs`); skips otherwise.
package deployments

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/checkpoint"
	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

// The test binary doubles as the sandbox's re-exec init.
func init() {
	if len(os.Args) > 2 && os.Args[1] == sandbox.InitArg {
		sandbox.RunInit(os.Args[2])
	}
}

// covers D257 (H3) — add's newBranch runs its git switch in the tile's
// directory bound from the workspace root, never through a link. It is
// xbind's one write into a tile's repository: with a directory above a
// nested tile turned into a link (its parent tile's writers own the entry),
// the nested tile's path names another tile's repository — the switch is
// refused, naming the path, and that repository keeps its branch and HEAD.
// (Bound by its path, the branch was made and checked out in the other
// tile's repository.)
func TestBranchGitNestedTileSwappedForALink(t *testing.T) {
	rootfs := os.Getenv("XBIN_TEST_ROOTFS")
	if rootfs == "" {
		rootfs, _ = filepath.Abs("../../.rootfs")
	}
	if _, err := os.Stat(filepath.Join(rootfs, "usr", "bin", "git")); err != nil || !sandbox.Available() {
		t.Skip("no rootfs with git, or no user namespaces")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no host git for the fixtures")
	}
	root := t.TempDir()
	repo := func(rel string) string {
		t.Helper()
		dir := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"-c", "user.email=t@t", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "x"}} {
			if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v %s", args, err, out)
			}
		}
		return dir
	}
	other := repo("apps/other")      // another tile's repository
	nested := repo("apps/p/x/other") // the tile nested in apps/p
	confine.Configure(rootfs)
	t.Cleanup(func() { confine.Configure("") })
	p := &Plane{Root: root}
	o := &op{tile: "apps/p/x/other", c: &registry.Component{Path: "apps/p/x/other", Dir: nested}}
	ctx := context.Background()

	if err := p.createBranch(ctx, o, "feat/own"); err != nil {
		t.Fatalf("a new branch in the nested tile: %v", err)
	}
	if b := checkpoint.WorkTreeBranch(nested, "apps/p/x/other"); b != "feat/own" {
		t.Fatalf("the nested tile is on %q", b)
	}

	// the outer tile's session: mv x x.real; ln -s <ws>/apps x
	x := filepath.Join(root, "apps", "p", "x")
	if err := os.Rename(x, x+".real"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "apps"), x); err != nil {
		t.Fatal(err)
	}
	err := p.createBranch(ctx, o, "feat/planted")
	if want := "bind sub " + x + ": a symlink is in the way"; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("the switch was not refused with %q: %v", want, err)
	}
	// read as the other tile's own: beneath the workspace, no link on the way
	if checkpoint.BranchExists(other, "apps/other", "feat/planted") || checkpoint.WorkTreeBranch(other, "apps/other") != "main" {
		t.Errorf("another tile's repository was switched: on %q, feat/planted there: %v",
			checkpoint.WorkTreeBranch(other, "apps/other"), checkpoint.BranchExists(other, "apps/other", "feat/planted"))
	}
}
