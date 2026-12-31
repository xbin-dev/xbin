package runner

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/xbin-dev/xbin/internal/kerneluse"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/util"
)

// A start whose log can't be opened (a full disk, no room for another open
// file) leaves nothing of the launch behind. What waited for the filter's
// listener stayed for good, with two descriptors at each try: in an xbind that
// was short of them already.
func TestStartWithoutALogLeavesNothing(t *testing.T) {
	if err := sandbox.SurfaceWatchable(); err != nil {
		t.Skipf("xbind can't be asked here: %v", err)
	}
	f := newLaunchFixture(t) // (it has no directory for logs)
	r := f.runner()
	r.RunDir = t.TempDir()
	r.KernelUse = kerneluse.Open(filepath.Join(t.TempDir(), "kernel-use.json"))
	c := f.comp(t, `{"runtime":"go"}`)
	start := func() (open int) {
		t.Helper()
		if _, err := r.startDeployment(c, util.MainDeployment, f.bin(c), 1, nil); !os.IsNotExist(err) {
			t.Fatalf("a start without a log: %v", err)
		}
		fds, err := os.ReadDir("/proc/self/fd")
		if err != nil {
			t.Fatal(err)
		}
		return len(fds)
	}
	before, after := start(), 0 // (what is opened once and stays is there after the first)
	for range 5 {
		after = start()
	}
	if after > before {
		t.Errorf("five starts without a log left %d descriptors open", after-before)
	}
}
