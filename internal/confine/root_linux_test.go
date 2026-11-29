//go:build linux && integration

package confine

import (
	"context"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/sandbox"
)

// rootScript says what a confined tool finds: the filesystem type of its
// root, whether the root takes what a tool does to it (a file in /tmp, a
// directory made at the top), and what the tool itself may do — the lines
// of its status that say it has no capability and can gain none, and a
// mount it tries.
const rootScript = `awk '$5=="/"{for(i=7;i<NF;i++) if($i=="-") {t=$(i+1); o=$(i+3)}} END{print "root", t; print "opts", o}' /proc/self/mountinfo
touch /tmp/x && mkdir /made-here && echo writable yes
grep -E '^(NoNewPrivs|Seccomp|CapEff|CapPrm|CapBnd|CapAmb):' /proc/self/status | tr -d '\t'
mount -t tmpfs none /mnt 2>/dev/null; echo mount $?
`

func runRootScript(t *testing.T) map[string]string {
	t.Helper()
	res, err := Run(context.Background(), Cmd{Argv: []string{"sh", "-c", rootScript}, Dir: t.TempDir()})
	if err != nil {
		t.Fatalf("%v: %s", err, res.Stderr)
	}
	said := map[string]string{}
	for _, l := range strings.Split(strings.TrimSpace(string(res.Stdout)), "\n") {
		k, v, _ := strings.Cut(l, " ")
		if c, cv, ok := strings.Cut(l, ":"); ok {
			k, v = c, cv
		}
		said[k] = v
	}
	return said
}

// A confined run's root is thrown away with the run, so it is the kernel's
// own overlay (sandbox.Spec.KernelRoot) even where fuse-overlayfs is there
// for terminals and backends: a FUSE server started and torn down for every
// git, du and go run was what bounded how many a machine launches a second
// (about fifty on 192 threads; over two hundred with the kernel's). The
// root still takes what a tool does to it.
//
// What the tool may do is the same on either root, and is what makes the
// choice of root no security decision: no capability in any set, none to
// gain (no_new_privs), the syscall filter on, a mount refused. And the
// operator's way back — XBIN_CONFINE_ROOT=fuse — gives the root tool runs
// had up to v0.3.85.
func TestConfinedRunRootIsTheKernelsOverlay(t *testing.T) {
	Configure(testRootfs(t))
	t.Cleanup(func() { Configure("") })
	if sandbox.FuseOverlayfs() == "" {
		t.Skip("no fuse-overlayfs: every root is the kernel's overlay here, with nothing to choose")
	}
	for _, c := range []struct{ name, env, root string }{
		{"by default", "", "overlay"},
		{"XBIN_CONFINE_ROOT=fuse", "fuse", "fuse.fuse-overlayfs"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("XBIN_CONFINE_ROOT", c.env)
			said := runRootScript(t)
			if said["root"] != c.root {
				// (a kernel that mounts no overlay in a user namespace falls
				// back to fuse-overlayfs: nothing this suite's machines run on;
				// the fallback itself is sandbox's TestKernelRoot)
				t.Errorf("the root's filesystem is %q, want %q (fuse-overlayfs at %q)", said["root"], c.root, sandbox.FuseOverlayfs())
			}
			// the kernel's overlay is mounted userxattr: without it every
			// mount writes seven lines into the kernel log
			if c.root == "overlay" && !strings.Contains(","+said["opts"]+",", ",userxattr,") {
				t.Errorf("the kernel's overlay is mounted without userxattr (%s): each mount fills the kernel log", said["opts"])
			}
			if said["writable"] != "yes" {
				t.Errorf("the root did not take a file in /tmp and a directory at its top: %v", said)
			}
			for _, set := range []string{"CapEff", "CapPrm", "CapBnd", "CapAmb"} {
				if v, ok := said[set]; !ok || strings.Trim(v, "0") != "" {
					t.Errorf("%s is %q: the tool holds a capability", set, v)
				}
			}
			if said["NoNewPrivs"] != "1" {
				t.Errorf("NoNewPrivs is %q: a setuid file of the rootfs could give the tool privileges", said["NoNewPrivs"])
			}
			if said["Seccomp"] != "2" {
				t.Errorf("Seccomp is %q: no syscall filter on the tool", said["Seccomp"])
			}
			if said["mount"] == "0" || said["mount"] == "" {
				t.Errorf("the tool mounted a filesystem (mount said %q)", said["mount"])
			}
		})
	}
}
