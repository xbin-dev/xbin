//go:build linux && integration

package tiledelete

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

// TestMain lets the test binary be a sandbox's init (sandbox.Launch
// re-executes it with __sandbox-init).
func TestMain(m *testing.M) {
	if len(os.Args) > 2 && os.Args[1] == sandbox.InitArg {
		sandbox.RunInit(os.Args[2])
	}
	os.Exit(m.Run())
}

// covers D352 — the overwrite and the unlink in a real confined sandbox
// over the base image (its own find, stat, dd, chmod — uutils coreutils on
// today's image), the holding root its only writable view: every file with
// one link is overwritten, a hard link to a file outside is not, links out
// are never followed, a read-only file and a locked directory are dealt
// with, and everything but the record goes.
func TestOverwriteAndUnlinkConfined(t *testing.T) {
	rootfs := os.Getenv("XBIN_TEST_ROOTFS")
	if rootfs == "" || !sandbox.Available() {
		t.Skip("no XBIN_TEST_ROOTFS, or no user namespaces")
	}
	root, r := wipeRecord(t)
	outside := outsideWorld(t, root, r)
	hold := HoldRel(Dir, r.ID)
	held := filepath.Join(root, filepath.FromSlash(hold), "tree", "apps", "x")
	write(t, filepath.Join(held, "locked"), map[string]string{"ro": "read only"})
	if err := os.Chmod(filepath.Join(held, "locked", "ro"), 0o400); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(held, "locked"), 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(held, "locked"), 0o700) })
	confine.Configure(rootfs)
	defer confine.Configure("")
	defer SetTestViability(func(string) (bool, string) { return true, "a test's disk" })()
	n, skipped, err := Overwrite(context.Background(), root, hold)
	if err != nil {
		t.Fatal(err)
	}
	if skipped != 1 || n < 6 {
		t.Errorf("overwritten %d, skipped %d", n, skipped)
	}
	for _, rel := range []string{"index.html", "sub/deep.txt", "locked/ro"} {
		got, _ := os.ReadFile(filepath.Join(held, filepath.FromSlash(rel)))
		if len(got) == 0 || strings.Trim(string(got), "\x00") != "" {
			t.Errorf("%s wasn't overwritten: %q", rel, got)
		}
	}
	assertOutside(t, outside)
	if err := Unlink(context.Background(), root, hold); err != nil {
		t.Fatal(err)
	}
	if left, err := HoldLeft(root, hold); err != nil || len(left) > 0 {
		t.Fatalf("left: %v %v", left, err)
	}
	assertOutside(t, outside)
	if !exists(root, hold+"/"+RecordFile) {
		t.Error("the record went")
	}
}
