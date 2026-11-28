//go:build linux && integration

package confine

import (
	"context"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/sandbox"
)

// A confined run's root is thrown away with the run, so it is the kernel's
// own overlay (sandbox.Spec.KernelRoot) even where fuse-overlayfs is there
// for terminals and backends: a FUSE server started and torn down for every
// git, du and go run was what bounded how many a machine launches a second
// (about fifty on 192 threads; over two hundred with the kernel's). The
// root still takes what a tool does to it: a file in /tmp, a directory made
// at the top.
func TestConfinedRunRootIsTheKernelsOverlay(t *testing.T) {
	Configure(testRootfs(t))
	t.Cleanup(func() { Configure("") })
	res, err := Run(context.Background(), Cmd{
		Argv: []string{"sh", "-c", `awk '$5=="/"{t=$9} END{print t}' /proc/self/mountinfo; touch /tmp/x && mkdir /made-here && echo writable`},
		Dir:  t.TempDir(),
	})
	if err != nil {
		t.Fatalf("%v: %s", err, res.Stderr)
	}
	out := strings.Fields(string(res.Stdout))
	if len(out) != 2 || out[1] != "writable" {
		t.Fatalf("the run said %q", res.Stdout)
	}
	if out[0] != "overlay" {
		// (a kernel that mounts no overlay in a user namespace falls back
		// to fuse-overlayfs: nothing this suite's machines run on)
		t.Errorf("the root's filesystem is %q, want the kernel's overlay (fuse-overlayfs at %q)", out[0], sandbox.FuseOverlayfs())
	}
}
