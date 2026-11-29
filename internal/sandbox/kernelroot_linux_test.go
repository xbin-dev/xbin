//go:build linux && integration

package sandbox

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

// The init of these tests is this binary (TestMain), so what the kernel
// answers a throwaway root's overlay mount can be set from the test: with
// this in the environment it refuses, as a kernel before 5.11 does in a
// user namespace.
const kernelRootRefusedEnv = "XBIN_TEST_KERNEL_ROOT_REFUSED"

func init() {
	if os.Getenv(kernelRootRefusedEnv) != "" {
		kernelRootMount = func(string, string) error { return unix.EINVAL }
	}
}

// rootFSType is the filesystem type of the mount at / in a mountinfo.
func rootFSType(mountinfo string) string {
	typ := ""
	for _, l := range strings.Split(mountinfo, "\n") {
		f := strings.Fields(l)
		if len(f) < 7 || f[4] != "/" {
			continue
		}
		for i, v := range f {
			if v == "-" && i+1 < len(f) {
				typ = f[i+1] // the last such line is the mount on top
			}
		}
	}
	return typ
}

// Spec.KernelRoot: a throwaway root is the kernel's own overlay even where
// fuse-overlayfs is installed — and fuse-overlayfs's where the kernel
// refuses the mount, where the spec does not ask, and for a root with an
// upper of its own (a kept layer is mounted by the driver that wrote it).
// Whichever mounts it, the root takes a write.
func TestKernelRoot(t *testing.T) {
	if !Available() {
		t.Skip("unprivileged user namespaces unavailable")
	}
	fuse := os.Getenv("XBIN_FUSE_OVERLAYFS")
	if !isExecutable(fuse) {
		fuse, _ = filepath.Abs("../../bin/fuse-overlayfs")
	}
	if !isExecutable(fuse) {
		fuse, _ = exec.LookPath("fuse-overlayfs")
	}
	if !isExecutable(fuse) {
		t.Skip("no fuse-overlayfs (make fuse-overlayfs, XBIN_FUSE_OVERLAYFS or PATH)")
	}
	t.Setenv("XBIN_FUSE_OVERLAYFS", fuse)
	const kernel, fused = "overlay", "fuse.fuse-overlayfs"
	for _, c := range []struct {
		name            string
		ask, kept, deny bool
		want            string
	}{
		{"asked for", true, false, false, kernel},
		{"the kernel refuses", true, false, true, fused},
		{"not asked for", false, false, false, fused},
		{"a root with an upper of its own", true, true, false, fused},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.deny {
				t.Setenv(kernelRootRefusedEnv, "1")
			}
			_, lower, upper, work := probeRoot(t)
			if !c.kept {
				upper, work = "", ""
			}
			spec := probeSpec(lower, upper, work, "read:/proc/self/mountinfo", "write:/x", "read:/x")
			spec.KernelRoot = c.ask
			r, out, err := runProbe(t, spec)
			if err != nil {
				t.Fatalf("the sandbox did not run: %v\n%s", err, out)
			}
			if got := rootFSType(r.Ops["read:/proc/self/mountinfo"]); got != c.want {
				t.Errorf("the root's filesystem is %q, want %q", got, c.want)
			}
			if r.Ops["write:/x"] != "ok" || r.Ops["read:/x"] != "w" {
				t.Errorf("a file written at the root's top: write %q, read back %q", r.Ops["write:/x"], r.Ops["read:/x"])
			}
		})
	}
}
