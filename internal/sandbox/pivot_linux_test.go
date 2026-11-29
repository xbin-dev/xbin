//go:build linux && integration

package sandbox

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// Sessions of one tile share a root layer, each through a fuse-overlayfs
// of its own. Starts at once must all start, and a start leaves nothing of
// its pivot in the layer: the old root is stacked on the new one's own
// mount point and detached there (init_linux.go pivotInto). It used to be
// pivoted to /.oldroot, made and removed in the layer at every start — a
// whiteout there after the first, which this test's last check finds —
// and two starts at once could lose the name to each other.
func TestStartsAtOnceOnOneRootLayer(t *testing.T) {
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
		t.Skip("no fuse-overlayfs (make fuse-overlayfs, XBIN_FUSE_OVERLAYFS or PATH): two kernel overlays never share an upper")
	}
	t.Setenv("XBIN_FUSE_OVERLAYFS", fuse)
	for _, noFollow := range []bool{true, false} {
		name := "a terminal's root"
		if noFollow {
			name = "a root whose mount points are walked"
		}
		t.Run(name, func(t *testing.T) {
			_, lower, upper, work := probeRoot(t)
			// the layer's first start, alone, makes its mount points (/proc,
			// /dev, /tmp): what this is about is every start after it
			first := probeSpec(lower, upper, work)
			first.NoFollow = noFollow
			if _, out, err := runProbe(t, first); err != nil {
				t.Fatalf("the layer's first start: %v\n%s", err, out)
			}
			const starts, rounds = 4, 6
			for round := 0; round < rounds; round++ {
				errs := make([]error, starts)
				outs := make([]string, starts)
				var wg sync.WaitGroup
				for i := range errs {
					wg.Add(1)
					go func(i int) {
						defer wg.Done()
						spec := probeSpec(lower, upper, work, "write:/tmp/x", "read:/tmp/x")
						spec.NoFollow = noFollow
						var r agentReport
						r, outs[i], errs[i] = runProbe(t, spec)
						if errs[i] == nil && r.Ops["read:/tmp/x"] != "w" {
							outs[i] += "\n(/tmp/x read back " + r.Ops["read:/tmp/x"] + ")"
						}
					}(i)
				}
				wg.Wait()
				for i, err := range errs {
					if err != nil {
						t.Fatalf("round %d: start %d of %d at once failed: %v\n%s", round+1, i+1, starts, err, outs[i])
					}
				}
			}
			ents, err := os.ReadDir(upper)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range ents {
				if strings.HasPrefix(e.Name(), ".oldroot") {
					fi, _ := e.Info()
					t.Errorf("a start left %s in the root layer (%v): its pivot made and removed a name there", e.Name(), fi.Mode())
				}
			}
		})
	}
}
